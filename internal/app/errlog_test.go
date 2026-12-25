package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lanflow/internal/applog"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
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
	h.s.notify(Notice{Kind: "error", Title: "订阅更新失败", Detail: "https://a.example/s?token=abc 超时"})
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
		if n.Kind == "crash-report" && strings.Contains(n.Detail, "loop broke") {
			found = true
		}
	}
	if !found {
		t.Fatal("no crash-report notice at the next start")
	}
}
