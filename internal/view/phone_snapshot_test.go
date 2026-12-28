package view

import (
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// Phone screen sizes in points: an iPhone's 390×844 with its status bar and
// home indicator, and a narrow Android phone's 360×780.
var phoneSizes = []struct {
	name                string
	w, h                int
	insetTop, insetDown float32
	look                mobile.Look
}{
	{"iphone", 390, 844, 47, 34, mobile.Cupertino},
	{"android", 360, 780, 24, 0, mobile.Material},
}

// phoneSnapshots are the phone's frames for review: the shell's own, and each
// page's in its phone_snapshot_<page>_test.go.
var phoneSnapshots = slices.Concat(phoneShellSnapshots, phoneDialogSnapshots, messagesSnapshots, noteSnapshots, phoneNoteSnapshots, phoneOverviewSnapshots, vpnSnapshots, phoneProxiesSnapshots, phoneSubsSnapshots, phoneAggregateSnapshots, phoneConnsSnapshots, phoneCaptureSnapshots,
	phoneLogsSnapshots, phoneRulesSnapshots, phoneNetSnapshots, phoneStatsSnapshots, phoneProbeSnapshots, phoneSettingsSnapshots, keySnapshots)

// phoneShellSnapshots are 更多, 设置 opened from it and the notifications.
var phoneShellSnapshots = []snapshot{
	{name: "disclaimer", page: env.Overview, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, _ *ui.Tester) {
		s.gate.due = true
	}},
	// 更多, at its start and its end, a search, 设置 pushed over it.
	{name: "more", page: env.Overview, prep: openMore()},
	{name: "more-scrolled", page: env.Overview, prep: func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		openMore()(t, api, s, tt)
		tt.Scroll(195, 500, 0, 1000)
		pass(tt, time.Second)
		tt.Frame()
	}},
	{name: "more-search", page: env.Overview, prep: func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		openMore()(t, api, s, tt)
		click(t, tt, i18n.T("搜索页面"))
		tt.Type("络")
	}},
	{name: "more-none", page: env.Overview, prep: func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		openMore()(t, api, s, tt)
		click(t, tt, i18n.T("搜索页面"))
		tt.Type("zzz")
	}},
	{name: "settings", page: env.Overview, prep: openMore("设置")},
	// Notifications (docs/notifications.md): a confirmation, a failure with
	// its action, the same note twice, a core crash from the service.
	{name: "toast-done", page: env.Overview, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		showNote(s, tt, env.Note{Title: i18n.Tf("已切换到 %s", "东京 03")})
	}},
	{name: "toast-error", page: env.Subs, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		s.errorToast(fmt.Errorf(i18n.T("%w。仍在使用上次的配置。"), errors.New(i18n.T("超时"))).Error(), "")
		settleToast(tt)
	}},
	{name: "toast-merged", page: env.Proxies, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		showNote(s, tt, env.Note{Title: i18n.T("已复制")})
		showNote(s, tt, env.Note{Title: i18n.T("已复制")})
		showNote(s, tt, env.Note{Level: env.News, Title: i18n.Tf("Lanflow 有新版本 %s", "0.2.0")})
	}},
	{name: "toast-core-crash", page: env.Overview, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		queueNotice(s, app.NewNotice(app.EvVPNDown, i18n.T("VPN 已断开"), i18n.T("意外停止，网络恢复直连。")))
		settleToast(tt)
	}},
}

// phoneDialogSnapshots are the shell's dialogs that a phone has too; the new
// version's is in dialog_buttons_test.go.
var phoneDialogSnapshots = slices.DeleteFunc(slices.Clone(shellSnapshots), func(sh snapshot) bool {
	return !slices.Contains([]string{"dialog-error-detail-long", "dialog-error-detail-toast", "dialog-invalid-long", "dialog-feedback", "dialog-feedback-preview"}, sh.name)
})

// openMore opens 更多, then taps the rows given.
func openMore(rows ...string) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		tapTab(t, tt, i18n.T("更多"))
		for _, r := range rows {
			phoneClick(t, tt, i18n.T(r))
		}
	}
}

// TestPhoneSnapshotSteps goes through the steps before each phone snapshot
// on one screen: TestPhoneSnapshots, which stops at the first that no longer
// works, does not run by default.
func TestPhoneSnapshotSteps(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	sz := phoneSizes[0]
	mobile.SetLook(sz.look)
	mobileSteps(t, slices.Concat(phoneSnapshots, moreSnapshots), func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester) {
		api, s, tt := newPhoneSketch(t)
		tt.SetSize(sz.w, sz.h)
		tt.SetInsets(sz.insetTop, 0, sz.insetDown, 0)
		return api, s, tt
	})
}

// TestTabletSnapshotSteps is TestPhoneSnapshotSteps for a tablet.
func TestTabletSnapshotSteps(t *testing.T) {
	if raceEnabled {
		t.Skip("hundreds of windows, one after the other")
	}
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	mobile.SetLook(mobile.Cupertino)
	list := slices.DeleteFunc(slices.Concat(snapshots, vpnSnapshots), func(sh snapshot) bool { return sh.desktop })
	mobileSteps(t, list, func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester) { return newTabletSketch(t, 1180, 820) })
}

// mobileSteps goes through the steps before each of list. None of them ends in
// words about the system proxy, which iOS and Android have not.
func mobileSteps(t *testing.T, list []snapshot, open func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester)) {
	for _, sh := range list {
		t.Run(sh.name, func(t *testing.T) {
			api, s, tt := open(t)
			// The VPN of a phone is its core's TUN, to which the fake wants a helper.
			if err := errors.Join(api.InstallTUNHelper(), api.SetTUN(true)); err != nil {
				t.Fatal(err)
			}
			s.navigate(sh.page, sh.arg)
			tt.Frame()
			if sh.prep != nil {
				sh.prep(t, api, s, tt)
			}
			tt.Frame()
			for _, text := range saidWith(tt, i18n.T("系统代理")) {
				t.Errorf("speaks of the system proxy: %q", text)
			}
		})
	}
}

// saidWith are the texts of the window, for the eyes or for a screen reader,
// that have part in them.
func saidWith(tt *ui.Tester, part string) (found []string) {
	texts := tt.Texts()
	for _, a := range tt.AccessAll() {
		texts = append(texts, a.Name, a.Description, a.Value, a.Placeholder)
	}
	for _, text := range texts {
		if strings.Contains(text, part) && !slices.Contains(found, text) {
			found = append(found, text)
		}
	}
	return found
}

// TestPhoneSnapshots renders phoneSnapshots on phone screens, light and
// dark, to LANFLOW_SNAP_DIR (skipped otherwise), as TestSnapshots does
// for the desktop; LANFLOW_SNAP_ONLY limits the run by name.
func TestPhoneSnapshots(t *testing.T) {
	dir := os.Getenv("LANFLOW_SNAP_DIR")
	if dir == "" {
		t.Skip("set LANFLOW_SNAP_DIR to write snapshots")
	}
	only := os.Getenv("LANFLOW_SNAP_ONLY")
	lang := snapLang(t)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	for _, dark := range []bool{false, true} {
		theme := "light"
		if dark {
			theme = "dark"
		}
		for _, sz := range phoneSizes {
			for _, sh := range slices.Concat(phoneSnapshots, moreSnapshots) {
				if only != "" && !strings.Contains(sh.name, only) {
					continue
				}
				mobile.SetLook(sz.look) // each system's bars, whatever runs the tests
				api, s, tt := newPhoneTest(t)
				speak(t, api, lang)
				tt.SetDark(dark)
				tt.SetSize(sz.w, sz.h)
				tt.SetInsets(sz.insetTop, 0, sz.insetDown, 0)
				s.navigate(sh.page, sh.arg)
				tt.Frame()
				if sh.prep != nil {
					sh.prep(t, api, s, tt)
					tt.Frame()
				}
				pass(tt, time.Second) // a dialog or a menu is in place
				tt.Frame()
				noChinese(t, tt, lang)
				name := filepath.Join(dir, "phone-"+sh.name+"-"+sz.name+"-"+theme+".png")
				f, err := os.Create(name)
				if err != nil {
					t.Fatal(err)
				}
				if err := png.Encode(f, tt.Image()); err != nil {
					t.Fatal(err)
				}
				f.Close()
			}
		}
	}
}
