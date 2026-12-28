package app

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"lanflow/internal/model"
	"lanflow/internal/profile"
)

// An update whose new content fails validation keeps the stored content,
// raises the dialog notice and returns ErrInvalidConfig.
func TestUpdateInvalidConfigRaisesDialogNotice(t *testing.T) {
	h := newHarness(t, nil)
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	_ = h.s.TakeNotices()
	cur, _ := h.store.Current()
	h.prof.fetched = profile.Fetched{Data: []byte("proxies: [bad]\n")}
	h.core.validateErr = errors.New("proxy 'xx' not found")
	err := h.s.UpdateSubscription(cur.ID)
	if !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("err = %v, want ErrInvalidConfig", err)
	}
	ns := h.s.TakeNotices()
	if len(ns) != 1 || ns[0].Event != EvSubInvalid || ns[0].Subject != cur.ID {
		t.Fatalf("notices = %+v", ns)
	}
	if data, _ := h.store.Content(cur.ID); string(data) != "proxies: []\n" {
		t.Fatalf("stored content replaced: %q", data)
	}
	if got, _ := h.store.Get(cur.ID); got.LastError == "" {
		t.Fatal("LastError not recorded")
	}

	// A good update afterwards clears the error and withdraws the notice.
	h.core.validateErr = nil
	if err := h.s.UpdateSubscription(cur.ID); err != nil {
		t.Fatal(err)
	}
	if ns := h.s.TakeNotices(); len(ns) != 1 || !ns[0].Resolved || !ns[0].Same(NewNotice(EvSubInvalid, "", "").About(cur.ID)) {
		t.Fatalf("notices %+v, want the withdrawal alone", ns)
	}
	if got, _ := h.store.Get(cur.ID); got.LastError != "" {
		t.Fatalf("LastError = %q", got.LastError)
	}
}

// A subscription imported without switching is validated too and dropped
// when it fails; the import phase is cleared afterwards.
func TestImportWithoutSwitchingValidates(t *testing.T) {
	h := newHarness(t, nil)
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	h.prof.fetched = profile.Fetched{Data: []byte("proxies: [a]\n"), Name: "机场 B"}
	h.core.validateErr = errors.New("bad")
	if _, err := h.s.ImportSubscriptionURL("https://example.com/b", "", "", false, false); err == nil {
		t.Fatal("invalid config must be rejected")
	}
	if n := len(h.store.List()); n != 1 {
		t.Fatalf("failed import kept: %d subscriptions", n)
	}
	if ph := h.s.Status().ImportPhase; ph != "" {
		t.Fatalf("ImportPhase = %q after import", ph)
	}
	h.core.validateErr = nil
	sub, err := h.s.ImportSubscriptionURL("https://example.com/b", "", "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if sub.Current || sub.Name != "机场 B" || len(h.store.List()) != 2 {
		t.Fatalf("sub = %+v, %d subscriptions", sub, len(h.store.List()))
	}
	// Content that is not a Clash config fails before anything is stored.
	h.prof.fetched = profile.Fetched{Data: []byte("<html>")}
	if _, err := h.s.ImportSubscriptionURL("https://example.com/c", "", "", false, false); err == nil || len(h.store.List()) != 2 {
		t.Fatalf("err = %v, %d subscriptions", err, len(h.store.List()))
	}
}

// heldStore holds the first reader up with what it has read of the nodes.
type heldStore struct {
	profileStore
	held       atomic.Bool // no sync.Once: the next readers would wait too
	read, free chan struct{}
}

func (s *heldStore) ManualNodes() []model.ManualNode {
	nodes := s.profileStore.ManualNodes()
	if !s.held.Swap(true) {
		close(s.read)
		<-s.free
	}
	return nodes
}

// A refresh that read the store before a change does not write what it read
// over the refresh that follows the change.
func TestRefreshStoreKeepsNewest(t *testing.T) {
	h := newHarness(t, nil)
	store := &heldStore{profileStore: h.store, read: make(chan struct{}), free: make(chan struct{})}
	h.s.d.store = store
	var wg sync.WaitGroup
	wg.Go(func() { h.s.refreshStore(TopicProxies) })
	<-store.read
	if _, err := h.store.SetManualNodes([]model.ManualNode{{ID: "n1", Name: "new"}}); err != nil {
		t.Fatal(err)
	}
	later := make(chan struct{})
	wg.Go(func() { h.s.refreshStore(TopicProxies); close(later) })
	select {
	case <-later: // it did not wait for the earlier one
	case <-time.After(100 * time.Millisecond):
	}
	close(store.free)
	wg.Wait()
	if n := h.s.ManualNodes(); len(n) != 1 || n[0].Name != "new" {
		t.Errorf("nodes = %+v, want the new one", n)
	}
}

// The first subscription is imported even when the core then does not start:
// an error would have the user import it again, and store a second copy.
func TestImportKeptWhenCoreDoesNotStart(t *testing.T) {
	h := newHarness(t, nil)
	cur, _ := h.store.Current()
	_ = h.store.SetCurrent("")
	_ = h.store.Delete(cur.ID)
	h.s.refreshStore(TopicSubs)
	h.prof.fetched = profile.Fetched{Data: []byte("proxies: [a]\n"), Name: "机场 B"}
	h.mgr.startErr = errors.New("permission denied")
	sub, err := h.s.ImportSubscriptionURL("https://example.com/b", "", "", false, true)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if list := h.store.List(); len(list) != 1 || !sub.Current || sub.Name != "机场 B" {
		t.Fatalf("sub = %+v, %d subscriptions", sub, len(list))
	}
	if st := h.s.Status(); st.Core != model.CoreError || !strings.Contains(st.CoreError, "permission denied") {
		t.Fatalf("core %v, error %q", st.Core, st.CoreError)
	}
}

// An import the core refuses leaves nothing behind when it was to be used
// either, so that importing again does not add a second copy.
func TestFailedImportInUseLeavesNothing(t *testing.T) {
	h := newHarness(t, nil)
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	before, _ := h.store.Current()
	h.prof.fetched = profile.Fetched{Data: []byte("proxies: [a]\n"), Name: "机场 B"}
	h.core.validateErr = errors.New("bad")
	for range 2 {
		if _, err := h.s.ImportSubscriptionURL("https://example.com/b", "", "", false, true); err == nil {
			t.Fatal("invalid config must be rejected")
		}
	}
	if cur, _ := h.store.Current(); len(h.store.List()) != 1 || cur.ID != before.ID {
		t.Fatalf("%d subscriptions, current %q", len(h.store.List()), cur.ID)
	}
}

// manualNodeOnly is a service whose core runs on a manual node, with no
// subscription.
func manualNodeOnly(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t, nil)
	cur, _ := h.store.Current()
	_ = h.store.SetCurrent("")
	_ = h.store.Delete(cur.ID)
	h.s.refreshStore(TopicSubs)
	if _, err := h.s.SaveManualNode(model.ManualNode{
		Name: "solo", Type: model.ProxyTypeSS, Server: "9.9.9.9", Port: 8388, Cipher: "aes-128-gcm", Password: "pw",
	}); err != nil {
		t.Fatal(err)
	}
	if st := h.s.Status(); st.Core != model.CoreRunning || st.CurrentSubscription != "" {
		t.Fatalf("core %v, current %q", st.Core, st.CurrentSubscription)
	}
	return h
}

// A core that runs on manual nodes and refuses the first subscription goes on
// with them: that import failed, and nothing of it stays.
func TestFirstImportRefusedByRunningCore(t *testing.T) {
	h := manualNodeOnly(t)
	h.prof.fetched = profile.Fetched{Data: []byte("proxies: [a]\n"), Name: "机场 B"}
	h.ctrl.reloadFn = func(string) error { return errors.New("refused") }
	if _, err := h.s.ImportSubscriptionURL("https://example.com/b", "", "", false, true); err == nil {
		t.Fatal("the refused configuration counts as imported")
	}
	if st := h.s.Status(); len(h.store.List()) != 0 || st.CurrentSubscription != "" || st.Core != model.CoreRunning {
		t.Fatalf("%d subscriptions, current %q, core %v", len(h.store.List()), st.CurrentSubscription, st.Core)
	}
}

// TestImportFailureWords: a failed import says once that the download failed,
// why, and what to do. What the library said is in the log, and in the details
// of an update that failed, which says it once too.
func TestImportFailureWords(t *testing.T) {
	for _, c := range []struct {
		err            error
		want, raw, why string
	}{
		{io.EOF, "下载失败：example.com 中断了连接，请检查网络后重试", "EOF", ""},
		{io.ErrUnexpectedEOF, "下载失败：example.com 中断了连接，请检查网络后重试", "unexpected EOF", "连接被中断。"},
		{noRoute(), "下载失败：无法连接到 example.com，请检查网络或链接", "no route to host", "现在没有可用的网络。"},
		{syscall.ECONNREFUSED, "下载失败：example.com 拒绝连接，请稍后重试", "connection refused", "服务器拒绝了连接。"},
		{winsock{10061, "由于目标计算机积极拒绝，无法连接。"}, "下载失败：example.com 拒绝连接，请稍后重试", "积极拒绝", "服务器拒绝了连接。"},
		{winsock{10054, "远程主机强迫关闭了一个现有的连接。"}, "下载失败：example.com 中断了连接，请检查网络后重试", "强迫关闭", "连接被中断。"},
		{&net.DNSError{Err: "no such host", Name: "example.com", IsNotFound: true}, "下载失败：无法解析域名 example.com，请检查订阅链接或网络", "no such host", "找不到服务器，请检查网络和地址。"},
		{&net.DNSError{Err: "server misbehaving", Name: "example.com", IsTemporary: true}, "下载失败：无法解析域名 example.com，请检查订阅链接或网络", "server misbehaving", "找不到服务器，请检查网络和地址。"},
	} {
		h := newHarness(t, nil)
		h.s.d.prof = downloadProf{h.prof, roundTripFunc(func(*http.Request) (*http.Response, error) { return nil, c.err })}
		_, err := h.s.ImportSubscriptionURL("https://example.com/b?token=abc", "", "", false, false)
		if err == nil || err.Error() != c.want {
			t.Errorf("import: %v, want %q", err, c.want)
		}
		if got := Reason(err); got != c.why {
			t.Errorf("%v: the reason is %q, want %q", c.err, got, c.why)
		}
		sub, _ := h.store.Put(model.Subscription{Name: "机场", Source: "url", URL: "https://example.com/c?token=abc"})
		err = h.s.UpdateSubscription(sub.ID)
		if err == nil || err.Error() != c.want+"。仍在使用上次的配置。" || !strings.Contains(errorText(err), c.raw) {
			t.Errorf("update: %v, details %q", err, errorText(err))
		}
		n := 0
		for _, e := range h.s.AppLogs() {
			if strings.Contains(e.Payload, "failed: ") && strings.Contains(e.Payload, c.raw) {
				n++
			}
			if strings.Contains(e.Payload, "token=abc") {
				t.Errorf("the link is in the log: %s", e.Payload)
			}
		}
		if n != 2 {
			t.Errorf("%q is in the log %d times, want the import's and the update's: %+v", c.raw, n, h.s.AppLogs())
		}
	}
}

// TestUpdateFailureWords: what an update says of its failed download has 失败 and
// 重试 no more than once each, and 通过代理更新 where that is off and would work.
func TestUpdateFailureWords(t *testing.T) {
	const kept = "。仍在使用上次的配置。"
	for _, c := range []struct {
		err          error
		running, via bool
		want         string
	}{
		{io.EOF, false, false, "下载失败：example.com 中断了连接，请检查网络后重试" + kept},
		{io.EOF, true, false, "下载失败：example.com 中断了连接，请检查网络后重试" + kept + "可在编辑中开启“通过代理更新”。"},
		{io.EOF, true, true, "下载失败：example.com 中断了连接，请检查网络后重试" + kept},
		{context.DeadlineExceeded, false, false, "下载超时：服务器长时间没有响应" + kept + "可稍后重试。"},
		{context.DeadlineExceeded, true, false, "下载超时：服务器长时间没有响应" + kept + "可稍后重试，或在编辑中开启“通过代理更新”。"},
		{context.DeadlineExceeded, true, true, "下载超时：服务器长时间没有响应" + kept + "可稍后重试。"},
	} {
		h := newHarness(t, nil)
		if c.running {
			if err := h.s.StartCore(); err != nil {
				t.Fatal(err)
			}
		}
		h.s.d.prof = downloadProf{h.prof, roundTripFunc(func(*http.Request) (*http.Response, error) { return nil, c.err })}
		sub, _ := h.store.Put(model.Subscription{Name: "机场", Source: "url", URL: "https://example.com/c", ViaProxy: c.via})
		err := h.s.UpdateSubscription(sub.ID)
		if cur, _ := h.store.Get(sub.ID); err == nil || err.Error() != c.want || cur.LastError != c.want {
			t.Errorf("%v, running %v, via proxy %v: %v, want %q", c.err, c.running, c.via, err, c.want)
		}
	}

	// An aggregate subscription, whose only source failed or one of them.
	h := newHarness(t, nil)
	h.s.d.prof = downloadProf{h.prof, roundTripFunc(func(*http.Request) (*http.Response, error) { return nil, io.EOF })}
	sub, _ := h.store.Put(model.Subscription{Name: "聚合", Source: model.SourceAggregate})
	link := model.AggregateSource{ID: "s1", Kind: model.AggSourceURL, URL: "https://example.com/c"}
	for want, sources := range map[string][]model.AggregateSource{
		"没有可用的节点：下载失败：example.com 中断了连接，请检查网络后重试" + kept:   {link},
		"已更新，但有 1 个来源没有并入：下载失败：example.com 中断了连接，请检查网络后重试": {link, {ID: "s2", Kind: model.AggSourceLinks, Links: "trojan://pw@1.2.3.4:443#n1"}},
	} {
		_ = h.store.SetAggregateSpec(sub.ID, model.AggregateSpec{Sources: sources})
		_ = h.s.UpdateSubscription(sub.ID)
		if cur, _ := h.store.Get(sub.ID); cur.LastError != want {
			t.Errorf("aggregate: %q, want %q", cur.LastError, want)
		}
	}
}

// TestImportTimeoutAdvice: 「通过代理下载」 is only advised where the core runs,
// as nothing can be downloaded through it before.
func TestImportTimeoutAdvice(t *testing.T) {
	for _, tc := range []struct {
		running, via bool
		want, not    string
	}{
		{false, false, "从文件导入", "打开「通过代理下载」"},
		{false, true, "从文件导入", "打开「通过代理下载」"},
		{true, false, "打开「通过代理下载」", "从文件导入"},
		{true, true, "换一个节点", "打开「通过代理下载」"},
	} {
		h := newHarness(t, nil)
		if tc.running {
			if err := h.s.StartCore(); err != nil {
				t.Fatal(err)
			}
		}
		h.prof.mu.Lock()
		h.prof.fetchErr = profile.ErrTimeout
		h.prof.mu.Unlock()
		_, err := h.s.ImportSubscriptionURL("https://example.com/b", "", "", tc.via, false)
		if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), tc.not) {
			t.Errorf("running %v, via proxy %v: %v", tc.running, tc.via, err)
		}
	}
}
