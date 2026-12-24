package view

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// welcomeWindows are a window of each form, sketched.
var welcomeWindows = []struct {
	name string
	open func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester)
}{
	{"desktop", newSketch},
	{"tablet", func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester) { return newTabletSketch(t, 1180, 820) }},
	{"tablet upright", func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester) { return newTabletSketch(t, 744, 1133) }},
	{"phone", newPhoneSketch},
}

// TestWelcomeInShell: in the window of every form, the link on the clipboard
// is imported on 概览, which then shows its cards with the core running.
// Without a link the import dialog opens, and says so.
func TestWelcomeInShell(t *testing.T) {
	for _, win := range welcomeWindows {
		t.Run(win.name, func(t *testing.T) {
			api, s, tt := win.open(t)
			api.ClearSubscriptions()
			tt.SetClipboard("hello")
			settlePhone(tt)
			click(t, tt, "从剪贴板导入")
			settlePhone(tt)
			if s.Page() != env.Subs || !tt.HasText("从链接导入") || !tt.HasText("剪贴板里没有订阅链接") {
				t.Fatalf("without a link: on %s, %q", s.Page(), tt.Texts())
			}
			tt.Type("https://example.com/typed") // the field has the focus
			settlePhone(tt)
			if tt.HasText("剪贴板里没有订阅链接") {
				t.Errorf("still said with a link: %q", tt.Texts())
			}
			click(t, tt, "导入")
			settlePhone(tt)
			if s.Page() != env.Overview || !tt.HasText("出口地图") || len(api.Subscriptions()) != 1 {
				t.Fatalf("after the dialog: on %s, %q", s.Page(), tt.Texts())
			}
			api.ClearSubscriptions()
			settlePhone(tt)
			tt.SetClipboard("https://example.com/sub")
			click(t, tt, "从剪贴板导入")
			settlePhone(tt)
			if s.Page() != env.Overview || tt.HasText("从剪贴板导入") || !tt.HasText("出口地图") || api.Status().Core != model.CoreRunning {
				t.Errorf("after the import: on %s, core %s, %q", s.Page(), api.Status().Core, tt.Texts())
			}
		})
	}
}

// awayImport is the fake whose user goes to another page during an import.
type awayImport struct {
	app.API
	leave func()
}

func (a awayImport) ImportSubscriptionURL(url, name, ua string, viaProxy, use bool) (model.Subscription, error) {
	a.leave()
	return a.API.ImportSubscriptionURL(url, name, ua, viaProxy, use)
}

// TestWelcomeDialogAway: an import from the dialog that 输入链接… opened does
// not take the user back to 概览 from the page they went to meanwhile; a
// notification says that it is in.
func TestWelcomeDialogAway(t *testing.T) {
	for _, win := range welcomeWindows {
		t.Run(win.name, func(t *testing.T) {
			api, s, tt := win.open(t)
			s.env.API = awayImport{s.env.API, func() { s.navigate(env.Logs, "") }}
			api.ClearSubscriptions()
			tt.SetClipboard("https://example.com/sub")
			settlePhone(tt)
			click(t, tt, "输入链接…")
			settlePhone(tt)
			click(t, tt, "导入")
			settleToast(tt)
			if s.Page() != env.Logs || len(api.Subscriptions()) != 1 || !tt.HasText("已导入并启动") {
				t.Errorf("on %s, %q", s.Page(), tt.Texts())
			}
		})
	}
}

// TestWelcomeFits: in both languages, with text up to twice as large, nothing
// of the first-run screen runs out of the window or is cut, on a phone 360
// wide neither; the last button can be scrolled to, and where all fits
// nothing scrolls.
func TestWelcomeFits(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, look := range []mobile.Look{mobile.Cupertino, mobile.Material} {
		for _, win := range welcomeWindows {
			for _, lang := range []string{i18n.ZH, i18n.EN} {
				for _, scale := range []float32{1, 2} {
					where := fmt.Sprintf("look %v, %s, %s, ×%v", look, win.name, lang, scale)
					i18n.SetLang(i18n.ZH)
					mobile.SetLook(look)
					api, _, tt := win.open(t)
					i18n.SetLang(lang)
					api.ClearSubscriptions()
					phone := win.name == "phone"
					if phone {
						tt.SetSize(360, 780)
					}
					tt.SetPreferences(ui.Preferences{TextScale: scale})
					settlePhone(tt)
					w, h := windowSize(tt)
					labels := []string{i18n.T("从剪贴板导入"), i18n.T("输入链接…"), i18n.T("选择文件…")}
					button := func(label string) ui.Rect {
						t.Helper()
						a, ok := tt.AccessByRole(ui.RoleButton, label)
						if !ok {
							t.Fatalf("%s: no button %q: %q", where, label, tt.Texts())
						}
						return a.Bounds
					}
					check := func(label string) {
						t.Helper()
						b := button(label)
						text, ok := tt.Find(label)
						if !ok || b.X < 0 || b.X+b.W > w || text.X < b.X || text.X+text.W > b.X+b.W || text.Y < b.Y-0.5 || text.Y+text.H > b.Y+b.H+0.5 {
							t.Errorf("%s: %q is %+v in %+v (%v)", where, label, text, b, ok)
						}
						size, least := float32(13), float32(32)
						switch {
						case phone:
							size, least = 17, env.TouchSize
						case win.name != "desktop":
							size, least = 15, env.TouchSize
						}
						if b.H < least-0.01 {
							t.Errorf("%s: %q is %.1f high", where, label, b.H)
						}
						if need := lineWidth(t, label, size, 500); scale == 1 && text.W < need-0.5 {
							t.Errorf("%s: %q is %.1f wide, needs %.1f", where, label, text.W, need)
						}
					}
					check(labels[0])
					for _, label := range []string{i18n.T("导入订阅"), i18n.T("先复制机场提供的订阅链接")} {
						if r, ok := tt.Find(label); !ok || r.X < 0 || r.X+r.W > w {
							t.Errorf("%s: %q is %+v (%v)", where, label, r, ok)
						}
					}
					first := button(labels[0])
					tt.Scroll(w-40, h/2, 0, 3000)
					settlePhone(tt)
					check(labels[1])
					check(labels[2])
					last := button(labels[2])
					if last.Y+last.H > h-70 && phone || last.Y+last.H > h {
						t.Errorf("%s: the last button ends at %.0f of %.0f", where, last.Y+last.H, h)
					}
					if scale == 1 && button(labels[0]) != first {
						t.Errorf("%s: scrolls by %.1f", where, first.Y-button(labels[0]).Y)
					}
				}
			}
		}
	}
}
