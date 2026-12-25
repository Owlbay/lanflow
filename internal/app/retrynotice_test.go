package app

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"lanflow/internal/model"
)

// 重试 of a notice does the work again: what works withdraws it, what fails
// says so in the notice, which counts, so that the caller need not.

// retryTwice retries the notice of ev while it still fails, then once mend was
// called.
func retryTwice(t *testing.T, h *harness, ev EventID, mend func()) {
	t.Helper()
	before := stands(t, h, ev)
	err := h.s.RetryNotice(ev, before.Subject)
	if err == nil {
		t.Fatalf("%s: it failed again, but no error", ev)
	}
	after, ok := h.s.standing(ev)
	if !ok || after.Count <= before.Count || !Told(err) {
		t.Fatalf("%s: standing %v, count %d, then %d; told %v: %v", ev, ok, before.Count, after.Count, Told(err), err)
	}
	h.s.TakeNotices()
	mend()
	must(t, h.s.RetryNotice(ev, before.Subject))
	withdrawn(t, h, ev)
}

func TestRetryDNSNotSet(t *testing.T) {
	h := tunHarness(t, []string{"192.168.1.1"})
	dns := &refusingDNS{sysDNS: h.s.d.dns}
	h.s.d.dns = dns
	dns.set.Store(true)
	must(t, h.s.SetTUN(true))
	retryTwice(t, h, EvDNSNotSet, func() { dns.set.Store(false) })
}

func TestRetryDNSNotRestored(t *testing.T) {
	h := tunHarness(t, []string{"192.168.1.1"})
	dns := &refusingDNS{sysDNS: h.s.d.dns}
	h.s.d.dns = dns
	must(t, h.s.SetTUN(true))
	dns.restore.Store(true)
	must(t, h.s.SetTUN(false))
	retryTwice(t, h, EvDNSNotRestored, func() { dns.restore.Store(false) })
	if got := h.dns.get(); len(got) != 1 || got[0] != "192.168.1.1" {
		t.Errorf("the system's DNS is %v", got)
	}
}

func TestRetryApplyLayer(t *testing.T) {
	h := newHarness(t, nil)
	enableATrust(t, h)
	must(t, h.s.StartCore())
	reload := func(fn func(string) error) {
		h.ctrl.mu.Lock()
		defer h.ctrl.mu.Unlock()
		h.ctrl.reloadFn = fn
	}
	reload(func(string) error { return errors.New("boom") })
	h.vpn.set(sampleATrust)
	h.s.recheckCoexist()
	retryTwice(t, h, EvApplyLayer, func() { reload(nil) })

	// Without a core there is nothing to apply it to, nor to say about it in
	// another notice.
	reload(func(string) error { return errors.New("boom") })
	h.s.opMu.Lock()
	h.s.reapplyLayers("标题")
	h.s.opMu.Unlock()
	stands(t, h, EvApplyLayer)
	h.s.mu.Lock()
	h.s.state.st.Core = model.CoreStopped
	h.s.mu.Unlock()
	if err := h.s.RetryNotice(EvApplyLayer, ""); !errors.Is(err, errCoreNotRunning) || Told(err) {
		t.Errorf("without a core: %v, told %v", err, Told(err))
	}
}

func TestRetrySyncData(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a folder that cannot be written")
	}
	_, b, dir, _, sb := syncedPair(t)
	items := filepath.Join(dir, dataDirName, dataItemsDir)
	must(t, os.Chmod(items, 0o500))
	t.Cleanup(func() { _ = os.Chmod(items, 0o700) })
	must(t, sb.SetContent(dataLocalID, []byte("proxies: [from-b]\n")))
	b.s.markDataDirty()
	dataStep(b)
	retryTwice(t, b, EvSyncDataFailed, func() {
		must(t, os.Chmod(items, 0o700))
		// Even where the same plan was tried a moment ago.
		rec, _, err := b.s.dataSyncPlan()
		must(t, err)
		b.s.cs.mu.Lock()
		b.s.cs.data.appliedFP, b.s.cs.data.appliedAt = rec.fp, b.s.d.now()
		b.s.cs.mu.Unlock()
	})

	// Synchronized by hand, it goes by what the user looks at first.
	save(t, b, func(s *model.Settings) { s.Sync.Manual = true })
	b.s.Raise(NewNotice(EvSyncDataFailed, "订阅数据没有同步", "").Because(errors.New("read-only")))
	if err := b.s.RetryNotice(EvSyncDataFailed, ""); err == nil || !strings.Contains(err.Error(), "手动同步") || Told(err) {
		t.Errorf("by hand: %v", err)
	}
}

// TestRetryNoticeRefuses: a notice that is over, or of another subject, needs
// nothing done, and one with a way of its own is not retried here.
func TestRetryNoticeRefuses(t *testing.T) {
	h := newHarness(t, nil)
	must(t, h.s.RetryNotice(EvDNSNotSet, ""))
	h.s.Raise(NewNotice(EvDNSNotSet, "标题", ""))
	must(t, h.s.RetryNotice(EvDNSNotSet, "another"))
	if _, ok := h.s.standing(EvDNSNotSet); !ok {
		t.Error("a notice of another subject was withdrawn")
	}
	for _, ev := range []EventID{EvTUNFailed, EvBackupFailed, "no such event"} {
		if err := h.s.RetryNotice(ev, ""); err == nil {
			t.Errorf("%s: retried", ev)
		}
	}
}
