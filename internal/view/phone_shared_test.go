package view

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// TestPhoneWordsWhole: with English text twice as large on a phone 360 wide,
// no word of a page's title or of a segmented control in its header breaks.
func TestPhoneWordsWhole(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	i18n.SetLang(i18n.EN)
	mobileLooks(t, func(t *testing.T) {
		api, s, tt := newPhoneSketch(t)
		set := api.Settings()
		set.Language = i18n.EN
		if err := api.SaveSettings(set); err != nil {
			t.Fatal(err)
		}
		tt.SetSize(360, 780)
		tt.SetPreferences(ui.Preferences{TextScale: 2})
		segments := 0
		for _, p := range append(phonePages, env.Settings, phoneMorePage) {
			if p == phoneMorePage {
				s.phoneShowHub()
			} else {
				s.navigate(p, "")
			}
			settlePhone(tt)

			name, size := s.phoneTitle(), float32(32)
			if s.phonePushed() {
				size = phonePushedTitle
			}
			title, ok := tt.AccessByRole(ui.RoleHeading, name)
			if !ok {
				t.Fatalf("%s: no title %q: %q", p, name, tt.Texts())
			}
			line := func(size float32) float32 { return linesHeight(t, name, size, 3000) }
			// Without room for all of it at the usual size, smaller, but never
			// than a pushed page's.
			if title.Bounds.W < lineWidth(t, name, size, 700)-0.5 {
				size = phonePushedTitle
			}
			if title.Bounds.H > line(2*size)+0.5 || title.Bounds.H < line(phonePushedTitle)-0.5 {
				t.Errorf("%s: the title is %+v, not one line", p, title.Bounds)
			} else if need := lineWidth(t, name, leastSize(t, name, title.Bounds.H, phonePushedTitle, 2*size, 3000), 700); title.Bounds.W < 0.96*need && title.Bounds.H > line(size)+0.5 { // at the size it is drawn at
				t.Errorf("%s: the title is %+v, needs %v wide, and may be smaller", p, title.Bounds, need)
			}

			all := tt.AccessAll()
			for _, group := range all {
				if group.Role != ui.RoleRadioGroup {
					continue
				}
				g := group.Bounds
				for _, a := range all {
					b := a.Bounds
					if a.Role != ui.RoleRadio || b.W == 0 || b.Y < g.Y || b.Y+b.H > g.Y+g.H+0.1 {
						continue
					}
					if b.X < g.X+1 || b.X+b.W > g.X+g.W-1 { // scrolled out in part
						continue
					}
					segments++
					drawn := a.Name
					if p == env.Rules && drawn == i18n.T("订阅") {
						drawn = i18n.T("订阅|分段")
					}
					for _, word := range strings.Fields(drawn) {
						if need := lineWidth(t, word, 30, 500, func(el ui.Element) { el.FontFeatures("") }) + 28; b.W < need-0.5 {
							t.Errorf("%s: %q is %v wide, %q needs %v", p, a.Name, b.W, word, need)
						}
					}
				}
			}
		}
		if segments < 10 {
			t.Errorf("only %d segments", segments)
		}
	})
}

// TestPhoneToastOverDialog: while a notification offers 撤销 on a phone, a
// dialog's bottom buttons take their taps, and so does 撤销, also with the
// keyboard up.
func TestPhoneToastOverDialog(t *testing.T) {
	undo := i18n.T("撤销|删除")
	for _, x := range []struct {
		name    string
		page    env.Page
		open    func(t *testing.T, s *Shell, tt *ui.Tester)
		buttons []string
	}{
		{"test rules", env.Rules, func(_ *testing.T, s *Shell, _ *ui.Tester) {
			s.navigate(env.Rules, "test")
		}, []string{"测试", "关闭"}},
		{"confirmation", env.Overview, func(_ *testing.T, s *Shell, _ *ui.Tester) {
			s.env.Confirm("断开全部连接？", "", "断开", true, func() {})
		}, []string{"取消", "断开"}},
		{"long confirmation", env.Overview, func(_ *testing.T, s *Shell, _ *ui.Tester) {
			s.env.Confirm("断开全部连接？", strings.Repeat("正在下载的文件会中断。", 200), "断开", true, func() {})
		}, []string{"取消", "断开"}},
		{"import", env.Subs, func(t *testing.T, _ *Shell, tt *ui.Tester) {
			click(t, tt, "导入")
			if err := tt.ChooseMenuItem("从链接导入…"); err != nil {
				t.Fatalf("%v: %q", err, tt.Menu())
			}
		}, []string{"导入"}},
	} {
		for _, keys := range []float32{34, 336} {
			t.Run(fmt.Sprintf("%s, %v covered", x.name, keys), func(t *testing.T) {
				mobileLooks(t, func(t *testing.T) {
					_, s, tt := newPhoneSketch(t)
					tt.SetSize(360, 780)
					s.navigate(x.page, "")
					settlePhone(tt)
					s.env.Undoable(deletionOf("办公", nil).Undo)
					settleToast(tt)
					x.open(t, s, tt)
					tt.SetInsets(47, 0, keys, 0)
					for range 4 {
						tt.Frame()
					}
					settleToast(tt)
					toast, ok := tt.AccessByRole(ui.RoleButton, undo)
					if !ok {
						t.Fatalf("no notification: %q", tt.Texts())
					}
					// It is 6 larger than its button above and below, and
					// across the screen.
					top, end := toast.Bounds.Y-6, toast.Bounds.Y+toast.Bounds.H+6
					if top < 47 || end > 780-keys {
						t.Errorf("the notification is at %v to %v", top, end)
					}
					for _, name := range x.buttons {
						found := false
						for _, a := range tt.AccessAll() {
							if a.Role != ui.RoleButton || a.Name != name || a.Bounds.H == 0 {
								continue
							}
							found = true
							if a.Bounds.Y < end && a.Bounds.Y+a.Bounds.H > top {
								t.Errorf("the notification at %v to %v covers %s at %+v", top, end, name, a.Bounds)
							}
						}
						if !found {
							t.Errorf("no %s: %q", name, tt.Texts())
						}
					}
				})
			})
		}
	}
}

// TestPhoneBarSideways: on an Android phone on its side the bar's ground
// covers the screen from edge to edge, beside the camera and the system's
// buttons too, and its tabs lie between them.
func TestPhoneBarSideways(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	mobile.SetLook(mobile.Material)
	_, _, tt := newPhoneTest(t)
	const left, right, bottom = 40, 48, 16
	tt.SetSize(780, 360)
	tt.SetInsets(0, right, bottom, left)
	tt.Frame()
	bar, _ := tt.AccessByRole(ui.RoleTabList, i18n.T("页面"))
	if want := (ui.Rect{X: 0, Y: 360 - bottom - 70, W: 780, H: 70 + bottom}); bar.Bounds != want {
		t.Errorf("the bar is at %+v, want %+v", bar.Bounds, want)
	}
	img := tt.Image()
	for _, x := range []int{1, 778} {
		if got, want := img.RGBAAt(x, 340), img.RGBAAt(left+4, 340); got != want {
			t.Errorf("at %d the bar's ground is %v, want %v", x, got, want)
		}
	}
	var tabs []ui.Rect
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleTab && a.Bounds.Y >= bar.Bounds.Y {
			tabs = append(tabs, a.Bounds)
		}
	}
	if len(tabs) != 5 {
		t.Fatalf("%d tabs", len(tabs))
	}
	if first, last := tabs[0], tabs[4]; first.X != left+8 || last.X+last.W != 780-right-8 {
		t.Errorf("the tabs go from %v to %v, want %v to %v", first.X, last.X+last.W, left+8, 780-right-8)
	}
}
