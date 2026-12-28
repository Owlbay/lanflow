package view

import (
	"fmt"
	"testing"
	"time"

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

// typeLink types a link into the import dialog, whose field has the focus but
// on a phone, where a form brings no keyboard by itself.
func typeLink(t *testing.T, tt *ui.Tester) {
	t.Helper()
	in, ok := tt.AccessByRole(ui.RoleTextField, "订阅链接")
	if !ok {
		t.Fatalf("no field for a link: %q", tt.Texts())
	}
	if !in.Focused {
		tt.ClickAt(in.Bounds.X+in.Bounds.W/2, in.Bounds.Y+in.Bounds.H/2)
	}
	tt.Type("https://example.com/typed")
}

// TestWelcomeInShell: in the window of every form, the link on the clipboard
// is imported on 概览, which then shows its cards, with the core running but
// on a phone or a tablet, where only connecting starts it.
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
			typeLink(t, tt)
			settlePhone(tt)
			if tt.HasText("剪贴板里没有订阅链接") {
				t.Errorf("still said with a link: %q", tt.Texts())
			}
			click(t, tt, "导入")
			settlePhone(tt)
			click(t, tt, "跳过") // the guide goes on from the import
			settlePhone(tt)
			if s.Page() != env.Overview || !tt.HasText("出口地图") || len(api.Subscriptions()) != 1 {
				t.Fatalf("after the dialog: on %s, %q", s.Page(), tt.Texts())
			}
			api.ClearSubscriptions()
			settlePhone(tt)
			tt.SetClipboard("https://example.com/sub")
			click(t, tt, "从剪贴板导入")
			settlePhone(tt)
			want := model.CoreRunning
			if s.env.Mobile {
				want = model.CoreStopped
			}
			if s.Page() != env.Overview || tt.HasText("从剪贴板导入") || !tt.HasText("出口地图") || api.Status().Core != want {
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
			click(t, tt, "粘贴")
			settlePhone(tt)
			click(t, tt, "导入")
			settleToast(tt)
			in, said := api.Subscriptions(), "已导入并启动"
			if s.env.Mobile && len(in) == 1 {
				said = "已导入并切换到 " + in[0].Name
			}
			if s.Page() != env.Logs || len(in) != 1 || !tt.HasText(said) {
				t.Errorf("on %s, %q", s.Page(), tt.Texts())
			}
		})
	}
}

// importOpen reports whether the import dialog shows.
func importOpen(tt *ui.Tester) bool {
	_, ok := tt.AccessByRole(ui.RoleDialog, i18n.T("从链接导入"))
	return ok
}

// dialogExit is a way out of the import dialog.
type dialogExit struct {
	name string
	do   func(t *testing.T, tt *ui.Tester)
	asks bool // whether it asks first about what was typed
}

// dialogExits are the ways out of the import dialog in a window of
// welcomeWindows.
func dialogExits(window string) []dialogExit {
	exits := []dialogExit{
		{"cancel", func(t *testing.T, tt *ui.Tester) { click(t, tt, "取消") }, false},
		// What Android's back is to a dialog too, which leaves none of it.
		{"escape", func(_ *testing.T, tt *ui.Tester) { tt.Key(0, ui.KeyEscape) }, true},
		{"outside", func(_ *testing.T, tt *ui.Tester) {
			w, _ := windowSize(tt)
			tt.ClickAt(w-8, 8)
		}, true},
	}
	if window == "phone" {
		exits = append(exits, dialogExit{"pull", func(t *testing.T, tt *ui.Tester) {
			t.Helper()
			a, ok := tt.AccessByRole(ui.RoleDialog, i18n.T("从链接导入"))
			if !ok {
				t.Fatalf("no dialog to pull: %q", tt.Texts())
			}
			x, y := a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+12
			tt.FingerDown(x, y)
			for i := range 10 {
				pass(tt, 40*time.Millisecond)
				tt.FingerMove(x, y+15*float32(i+1))
			}
			pass(tt, 200*time.Millisecond)
			tt.FingerUp(x, y+150)
			tt.Frame()
		}, true})
	}
	return exits
}

// TestWelcomeDialogClosed: the import dialog that the first-run screen opened
// goes back there however it is closed, with the focus on the button that
// opened it, and asks first about what was typed as any dialog does. One
// opened on 订阅 leaves the user there.
func TestWelcomeDialogClosed(t *testing.T) {
	for _, win := range welcomeWindows {
		t.Run(win.name, func(t *testing.T) {
			api, s, tt := win.open(t)
			api.ClearSubscriptions()
			settlePhone(tt)
			// What 概览 finds the button by (overview.TestWelcomeBack): MyGo
			// alone gives it the focus back too, when both pages are built in
			// one frame.
			back, navigate := "", s.env.Navigate
			s.env.Navigate = func(p env.Page, arg string) {
				if p == env.Overview {
					back = arg
				}
				navigate(p, arg)
			}
			// closed checks where the user is once the dialog is closed.
			closed := func(t *testing.T, page env.Page, opener string) {
				t.Helper()
				settlePhone(tt)
				if s.Page() != page || importOpen(tt) || tt.HasText("放弃修改？") || len(api.Subscriptions()) != 0 {
					t.Fatalf("on %s: %q", s.Page(), tt.Texts())
				}
				if page != env.Overview {
					return
				}
				if a, ok := tt.AccessByRole(ui.RoleButton, opener); !ok || !a.Focused {
					t.Errorf("%s has no focus: %+v (%v)", opener, a, ok)
				}
			}
			for _, exit := range dialogExits(win.name) {
				for _, from := range []struct {
					name, button string
					page         env.Page
					back         string
				}{
					{"link", "输入链接…", env.Overview, env.ImportFirst},
					{"clipboard", "从剪贴板导入", env.Overview, env.ImportNoLink},
					{"subs", "从链接导入", env.Subs, ""},
				} {
					t.Run(exit.name+" "+from.name, func(t *testing.T) {
						for _, typed := range []bool{false, true} {
							back = ""
							tt.SetClipboard("")
							s.navigate(from.page, "")
							settlePhone(tt)
							click(t, tt, from.button)
							settlePhone(tt)
							if s.Page() != env.Subs || !importOpen(tt) {
								t.Fatalf("no dialog: on %s, %q", s.Page(), tt.Texts())
							}
							if typed {
								typeLink(t, tt)
								settlePhone(tt)
							}
							exit.do(t, tt)
							if typed && exit.asks {
								settlePhone(tt)
								if s.Page() != env.Subs || !tt.HasText("放弃修改？") {
									t.Fatalf("does not ask: on %s, %q", s.Page(), tt.Texts())
								}
								click(t, tt, "放弃")
							}
							closed(t, from.page, from.button)
							if back != from.back {
								t.Errorf("goes back with %q, want %q", back, from.back)
							}
						}
					})
				}
			}
		})
	}
}

// TestWelcomeDialogImporting: while the import from the dialog runs nothing
// closes it, and with the subscription in 概览 shows. After one that failed the
// dialog stays with the reason, and goes back to the first-run screen.
func TestWelcomeDialogImporting(t *testing.T) {
	for _, win := range welcomeWindows {
		t.Run(win.name, func(t *testing.T) {
			api, s, tt := win.open(t)
			api.ClearSubscriptions()
			var download func()
			run := s.env.RunThen
			s.env.RunThen = func(job func() error, done func(error)) {
				if job == nil {
					run(job, done)
					return
				}
				download = func() { run(job, done) }
			}
			start := func(url string) {
				t.Helper()
				tt.SetClipboard(url)
				settlePhone(tt)
				click(t, tt, "输入链接…")
				settlePhone(tt)
				click(t, tt, "粘贴")
				settlePhone(tt)
				click(t, tt, "导入")
				settlePhone(tt)
			}
			start("https://example.com/fail")
			for _, exit := range dialogExits(win.name) {
				exit.do(t, tt)
				settlePhone(tt)
				if s.Page() != env.Subs || !importOpen(tt) || tt.HasText("放弃修改？") {
					t.Fatalf("%s closes it: on %s, %q", exit.name, s.Page(), tt.Texts())
				}
			}
			download()
			settlePhone(tt)
			if s.Page() != env.Subs || !importOpen(tt) || !tt.HasText("下载失败：HTTP 403。链接可能已失效、被服务商拒绝，或需要特定的 User-Agent，请到服务商处重新复制订阅链接") {
				t.Fatalf("after it failed: on %s, %q", s.Page(), tt.Texts())
			}
			click(t, tt, "取消")
			settlePhone(tt)
			if s.Page() != env.Overview || importOpen(tt) || !tt.HasText("输入链接…") {
				t.Fatalf("given up: on %s, %q", s.Page(), tt.Texts())
			}
			start("https://example.com/sub")
			download()
			settlePhone(tt)
			click(t, tt, "跳过")
			settlePhone(tt)
			if s.Page() != env.Overview || importOpen(tt) || !tt.HasText("出口地图") || len(api.Subscriptions()) != 1 {
				t.Errorf("after the import: on %s, %q", s.Page(), tt.Texts())
			}
			s.navigate(env.Subs, "")
			settlePhone(tt)
			if s.Page() != env.Subs || importOpen(tt) {
				t.Errorf("订阅 after it: on %s, %q", s.Page(), tt.Texts())
			}
		})
	}
}

// blank reports whether tt shows one color at r.
func blank(tt *ui.Tester, r ui.Rect) (yes bool) {
	drawnFull(tt, func() {
		img, x0, y0 := tt.Image(), int(r.X), int(r.Y)
		for y := y0; y < int(r.Y+r.H); y++ {
			for x := x0; x < int(r.X+r.W); x++ {
				if img.At(x, y) != img.At(x0, y0) {
					return
				}
			}
		}
		yes = true
	})
	return yes
}

// TestPhoneWelcomeTitle: on a phone the first-run screen has its own title and
// not 概览's, large or, scrolled, small, but screen readers are told the page.
// With a subscription, and on other pages, the large title is there.
func TestPhoneWelcomeTitle(t *testing.T) {
	mobileLooks(t, func(t *testing.T) {
		api, s, tt := newPhoneSketch(t)
		check := func(when string, page env.Page, shows bool) {
			t.Helper()
			settlePhone(tt)
			a, ok := tt.AccessByRole(ui.RoleHeading, env.Title(page))
			if s.Page() != page || !ok || a.Bounds.W < 20 || a.Bounds.H < 10 {
				t.Fatalf("%s: on %s, no heading for screen readers: %+v (%v)", when, s.Page(), a, ok)
			}
			if blank(tt, a.Bounds) == shows {
				t.Errorf("%s: the title shows %v", when, !shows)
			}
		}
		check("with subscriptions", env.Overview, true)
		api.ClearSubscriptions()
		check("first run", env.Overview, false)
		tapTab(t, tt, env.Title(env.Subs))
		check("another page", env.Subs, true)
		tapTab(t, tt, env.Title(env.Overview))

		tt.SetSize(360, 500)
		tt.SetPreferences(ui.Preferences{TextScale: 2})
		settlePhone(tt)
		tt.Scroll(180, 250, 0, 300)
		check("scrolled", env.Overview, false)
		if y := s.phoneScroll(env.Overview).Y; y < env.LargeTitleHeight {
			t.Fatalf("scrolled by %v only", y)
		}
		tt.SetPreferences(ui.Preferences{TextScale: 1})
		tt.SetSize(390, 844)
		settlePhone(tt)
		tt.SetClipboard("https://example.com/sub")
		click(t, tt, "从剪贴板导入")
		check("the guide", env.Overview, false)
		click(t, tt, "跳过")
		check("after the guide", env.Overview, true)
	})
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
					if phone { // no word runs out of the title's lines
						r, _ := tt.Find(i18n.T("导入订阅"))
						if !blank(tt, ui.Rect{X: 0, Y: r.Y, W: 22, H: r.H}) {
							t.Errorf("%s: the title is cut", where)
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
