package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lanflow/internal/applog"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
)

// TestCoreExitRecordedByLanguage: the same with the texts a core exit has in
// the other languages, for a core of our own, one the helper runs and the
// phones' VPN, also when the interface has changed its language since.
func TestCoreExitRecordedByLanguage(t *testing.T) {
	shipped := i18n.Languages
	t.Cleanup(func() { i18n.Languages = shipped; i18n.SetLang(i18n.ZH) })
	i18n.Languages = []string{i18n.ZH, i18n.EN, i18n.JA, i18n.KO}
	const log = "level=fatal msg=\"bad config\"\nline two"
	vpnDown := map[string]string{ // the reason without the log
		i18n.ZH: "系统 VPN 已断开", i18n.EN: "The system VPN disconnected",
		i18n.JA: "システム VPN が切断されました", i18n.KO: "시스템 VPN 연결이 끊겼습니다",
	}
	h := newHarness(t, nil)
	for _, lang := range i18n.Languages {
		i18n.SetLang(lang)
		var (
			own    = i18n.Tf("Mihomo 内核意外退出（%s）", "exit status 2")
			zero   = i18n.Tf("Mihomo 内核意外退出（%s）", i18n.T("退出码 0"))
			helper = i18n.Message("Mihomo 意外退出（退出码 0）")
			recent = i18n.T("，最近日志：\n") + log
		)
		for _, c := range []struct {
			text, message string
			code          int // -1: none
			detail        string
		}{
			{own + recent, own, 2, log},
			{zero + recent, zero, 0, log},
			{helper + recent, helper, 0, log},
			{zero, zero, 0, ""},
			{i18n.Tf("系统 VPN 已断开，最近日志：\n%s", log), vpnDown[lang], -1, log},
			{i18n.Tf("系统 VPN 已断开（%s），最近日志：\n%s", "exit status 3", log), i18n.Tf("系统 VPN 已断开（%s）", "exit status 3"), 3, log},
			{own + "\n" + log, own, 2, log}, // announced by no words
		} {
			for _, shown := range i18n.Languages {
				i18n.SetLang(shown)
				h.s.recordCoreExit(errors.New(c.text))
				recs := h.s.elog.Recent(0)
				rec := recs[len(recs)-1]
				code := -1
				if rec.ExitCode != nil {
					code = *rec.ExitCode
				}
				if code != c.code || rec.Detail != c.detail || rec.Message != c.message {
					t.Errorf("%s shown in %s: %q: code %d, record = %+v; want %q", lang, shown, c.text, code, rec, c.message)
				}
			}
			i18n.SetLang(lang)
		}
	}
}

func TestCoreExitRecorded(t *testing.T) {
	h := newHarness(t, nil)
	h.s.goBackground(h.s.watchCrashes)
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	h.mgr.crash(errors.New("Mihomo 内核意外退出（exit status 2），最近日志：\nlevel=fatal msg=\"bad config\"\nline two"))
	var rec model.ErrorRecord
	if !waitFor(func() bool {
		for _, r := range h.s.elog.Recent(0) {
			if r.Kind == model.ErrorKindCoreExit {
				rec = r
				return true
			}
		}
		return false
	}) {
		t.Fatalf("no core-exit record: %+v", h.s.elog.Recent(0))
	}
	if rec.ExitCode == nil || *rec.ExitCode != 2 || !strings.Contains(rec.Message, "exit status 2") || !strings.Contains(rec.Detail, "bad config") {
		t.Fatalf("record = %+v", rec)
	}
	if strings.Contains(rec.Message, "最近日志") {
		t.Fatalf("log tail left in the message: %q", rec.Message)
	}
}

func TestErrorLogLinesRecorded(t *testing.T) {
	h := newHarness(t, nil)
	h.s.Raise(NewNotice(EvSubFailed, "订阅更新失败", "").Because(errors.New("https://a.example/s?token=abc 超时")))
	rs := h.s.elog.Recent(0)
	if len(rs) != 1 || rs[0].Kind != model.ErrorKindError || strings.Contains(rs[0].Message, "token=abc") {
		t.Fatalf("records = %+v", rs)
	}
	if _, err := os.Stat(filepath.Join(h.dir, applog.ErrorsFileName)); err != nil {
		t.Fatal(err)
	}
}

func TestBackgroundPanicRecorded(t *testing.T) {
	h := newHarness(t, nil)
	func() {
		defer func() { _ = recover() }()
		defer h.s.elog.CatchPanic("background")
		panic("loop broke")
	}()
	if rs := h.s.elog.Recent(0); len(rs) != 1 || rs[0].Kind != model.ErrorKindPanic {
		t.Fatalf("records = %+v", rs)
	}
	// the next start offers to report it
	s2, err := newServiceWith(h.s.opt, h.s.d)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Shutdown()
	var found bool
	for _, n := range s2.TakeNotices() {
		if n.Event == EvCrashReport && strings.Contains(n.Raw, "loop broke") {
			found = true
		}
	}
	if !found {
		t.Fatal("no crash-report notice at the next start")
	}
}

// Failures in the background are recorded once each, not at every retry.
func TestBackgroundFailuresRecorded(t *testing.T) {
	recorded := func(h *harness, part string) (n int) {
		for _, r := range h.s.elog.Recent(0) {
			if strings.Contains(r.Message, part) {
				n++
			}
		}
		return n
	}
	t.Run("content that does not work", func(t *testing.T) {
		h, _ := failingSub(t)
		updatesAgain(h)
		h.prof.fetched = profile.Fetched{Data: []byte("proxies: [bad]\n")}
		h.core.validateErr = errors.New("proxy 'xx' not found")
		h.s.runAutoUpdates()
		if n := recorded(h, "proxy 'xx' not found"); n != 1 {
			t.Fatalf("%d records: %+v", n, h.s.elog.Recent(0))
		}
	})
	t.Run("a synced subscription", func(t *testing.T) {
		h, _ := failingSub(t)
		cur, _ := h.store.Current()
		h.s.downloadSynced(cur.ID)
		if n := recorded(h, "connection refused"); n != 1 {
			t.Fatalf("%d records: %+v", n, h.s.elog.Recent(0))
		}
	})
	t.Run("the same at every retry", func(t *testing.T) {
		h, clock := failingSub(t)
		for i := range 3 {
			clock.pass(6 * time.Hour)
			h.s.runAutoUpdates()
			if n, _ := h.s.standing(EvSubFailed); n.Count != i+1 {
				t.Fatalf("retry %d: %+v", i, n)
			}
		}
		if n := recorded(h, "connection refused"); n != 1 {
			t.Fatalf("%d records: %+v", n, h.s.elog.Recent(0))
		}
		h.prof.mu.Lock()
		h.prof.fetchErr = errors.New("HTTP 403")
		h.prof.mu.Unlock()
		clock.pass(6 * time.Hour)
		h.s.runAutoUpdates()
		if n := recorded(h, "HTTP 403"); n != 1 {
			t.Fatalf("%d records of another failure", n)
		}
	})
	t.Run("two at times of their own", func(t *testing.T) {
		h, clock := failingSub(t)
		h.s.d.prof = failingURL{h.prof, ""}
		h.s.runAutoUpdates()
		clock.pass(30 * time.Minute)
		_, err := h.store.Put(model.Subscription{Name: "乙机场", Source: "url", URL: "https://b.example.com/b", AutoUpdateHours: 12})
		must(t, err)
		for range 6 * 24 * 3 {
			h.s.runAutoUpdates()
			clock.pass(10 * time.Minute)
		}
		stands(t, h, EvSubStale)
		for _, site := range []string{"//example.com/", "//b.example.com/"} { // the rest of a link is not recorded
			if n := recorded(h, site); n != 1 {
				t.Errorf("%d records of %s: %+v", n, site, h.s.elog.Recent(0))
			}
		}
	})
}

// failingURL fails to download url, or everything, saying which.
type failingURL struct {
	*fakeProf
	url string
}

func (p failingURL) Fetch(ctx context.Context, c *http.Client, url, ua string) (profile.Fetched, error) {
	if p.url == "" || p.url == url {
		return profile.Fetched{}, fmt.Errorf("Get %q: connection refused", url)
	}
	return p.fakeProf.Fetch(ctx, c, url, ua)
}
