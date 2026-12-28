package view

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

const moreWords = "向下滚动查看其余内容"

// moreForms are windows the disclaimer goes on below in.
var moreForms = []struct {
	name string
	opts Options
	w, h int
}{
	{"desktop", Options{Windows: true, Sync: true}, MinWidth, MinHeightWindows},
	{"tablet", Options{Mobile: true, Sync: true}, 744, 600},
	{"phone", Options{Mobile: true, Sync: true}, 390, 844},
}

// TestDisclaimerScrollsUnderButton: a wheel, a touchpad and a finger on the
// button over the text, or just beside it, scroll the text as anywhere else,
// and go on doing so after a press on it.
func TestDisclaimerScrollsUnderButton(t *testing.T) {
	for _, form := range moreForms {
		t.Run(form.name, func(t *testing.T) {
			s := New(newUser(t), form.opts)
			t.Cleanup(s.Close)
			tt := newSketchTester(t, s.View, form.w, form.h)
			settlePhone(tt)
			n, ok := tt.AccessByRole(ui.RoleButton, moreWords)
			if !ok {
				t.Fatalf("no button: %q", tt.Texts())
			}
			b := n.Bounds
			cx, cy := b.X+b.W/2, b.Y+b.H/2
			// reset lets what still moves come to rest and goes back to the top.
			reset := func() {
				t.Helper()
				still := func() {
					for range 100 { // a fling takes as many frames as it takes
						pass(tt, 50*time.Millisecond)
						tt.Frame()
					}
				}
				still()
				s.gate.text.ScrollTo(0, 0, ui.Animation{})
				still()
				if s.gate.text.Y != 0 {
					t.Fatalf("not back at the top: %v", s.gate.text.Y)
				}
			}
			moved := func(how string, at [2]float32, move func(x, y float32)) {
				t.Helper()
				reset()
				move(at[0], at[1])
				settlePhone(tt)
				if s.gate.text.Y < 20 {
					t.Errorf("%s at %v of the button %v: at %v", how, at, b, s.gate.text.Y)
				}
			}
			for _, at := range [][2]float32{{cx, cy}, {cx, b.Y - 10}, {b.X - 10, cy}, {b.X + b.W + 10, cy}, {cx, b.Y + b.H + 4}} {
				moved("a wheel", at, func(x, y float32) {
					tt.Move(x, y)
					tt.Frame()
					tt.Wheel(x, y, 0, 60)
				})
				moved("a touchpad", at, func(x, y float32) {
					tt.Move(x, y)
					tt.Frame()
					tt.Scroll(x, y, 0, 60)
				})
				if form.name == "desktop" {
					continue
				}
				moved("a finger", at, func(x, y float32) {
					tt.FingerDown(x, y)
					for i := range 8 {
						pass(tt, 16*time.Millisecond)
						tt.FingerMove(x, y-float32(i+1)*10)
						tt.Frame()
					}
					tt.FingerUp(x, y-80)
					lifted := s.gate.text.Y
					pass(tt, 100*time.Millisecond)
					tt.Frame()
					if s.gate.text.Y <= lifted && lifted < s.gate.text.MaxY-1 {
						t.Errorf("a finger at %v: it stops as it lifts, at %v", [2]float32{x, y}, lifted)
					}
				})
			}
			// The keyboard's focus coming to the button leaves the text where
			// it is.
			reset()
			focused := false
			for range 8 {
				tt.Key(0, ui.KeyTab)
				settlePhone(tt)
				if a, ok := tt.AccessByRole(ui.RoleButton, moreWords); ok && a.Focused {
					focused = true
					break
				}
			}
			if !focused || s.gate.text.Y != 0 {
				t.Errorf("Tab to the button (%v) scrolled to %v", focused, s.gate.text.Y)
			}
			// A press, and then a wheel without the pointer moving.
			reset()
			click(t, tt, moreWords)
			for range 10 {
				pass(tt, 100*time.Millisecond)
			}
			at := s.gate.text.Y
			if at < 20 {
				t.Fatalf("a press scrolled to %v", at)
			}
			if at < s.gate.text.MaxY-1 {
				tt.Wheel(cx, cy, 0, 60)
				settlePhone(tt)
				if s.gate.text.Y <= at {
					t.Errorf("after a press the wheel leaves it at %v of %v", s.gate.text.Y, s.gate.text.MaxY)
				}
			}
		})
	}
}

// TestDisclaimerPagesOverlap: a press on the button scrolls on so that a line
// of what showed above it shows again, with large text too.
func TestDisclaimerPagesOverlap(t *testing.T) {
	words := map[string]string{i18n.ZH: moreWords, "ja": "下にスクロールして続きを読む", "ko": "아래로 스크롤하여 나머지 내용 보기"}
	for _, lang := range []string{i18n.ZH, "ja", "ko"} {
		for _, scale := range []float32{1, 1.6, 2} {
			t.Run(fmt.Sprintf("%v x%v", lang, scale), func(t *testing.T) {
				api := newUser(t)
				speak(t, api, lang)
				i18n.SetLang(lang)
				t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
				s := New(api, Options{Mobile: true, Sync: true})
				t.Cleanup(s.Close)
				tt := newSketchTester(t, s.View, 360, 780)
				tt.SetPreferences(ui.Preferences{TextScale: scale})
				settlePhone(tt)
				word := i18n.T(moreWords)
				if lang != i18n.ZH && word == moreWords {
					t.Fatalf("%v is not in %v", words[lang], lang)
				}
				press := func() (ui.Rect, bool) {
					n, ok := tt.AccessByRole(ui.RoleButton, word)
					return n.Bounds, ok
				}
				top := float32(-1)
				title := i18n.T("免责声明")
				for _, e := range layoutOf(tt) {
					if e.text == title {
						top = e.top // of what it scrolls in
						break
					}
				}
				line := 17 * scale * 1.6
				pages := 0
				for ; pages < 40; pages++ {
					b, ok := press()
					if !ok {
						break
					}
					from := s.gate.text.Y
					click(t, tt, word)
					for range 10 {
						pass(tt, 100*time.Millisecond)
					}
					settlePhone(tt)
					to := s.gate.text.Y
					if to <= from || to > from+(b.Y-top)-line+1 {
						t.Errorf("page %d: from %v to %v, %v of it was above the button, a line is %v", pages, from, to, b.Y-top, line)
					}
				}
				if top < 0 || pages == 0 || pages == 40 {
					t.Errorf("top %v, %d pages", top, pages)
				}
			})
		}
	}
}

// TestUpdateNotesFocus: however long the notes, the dialog opens with what has
// the focus in view, and that is not what opens a browser.
func TestUpdateNotesFocus(t *testing.T) {
	long := "## 新增\n\n" + strings.Repeat("- 一项很长的更新说明\n", 60)
	for _, form := range dialogForms[:3] {
		t.Run(form.name, func(t *testing.T) {
			s := New(newUser(t), form.opts)
			t.Cleanup(s.Close)
			var opened []string
			s.openURL = func(u string) { opened = append(opened, u) }
			tt := newSketchTester(t, s.View, form.w, form.h)
			s.gate.due = false
			withUpdate(s, &fakeAppUpdate{version: "0.2.0", notes: long}, nil).CheckAppUpdate(true, nil)
			s.showUpdateNotes()
			settlePhone(tt)
			var focused []string
			for _, a := range tt.AccessAll() {
				if !a.Focused {
					continue
				}
				focused = append(focused, a.Name)
				if a.Bounds.H < 1 || a.Bounds.Y+a.Bounds.H > float32(form.h) {
					t.Errorf("the focus is out of view: %q %v", a.Name, a.Bounds)
				}
			}
			if form.name != "phone" && (len(focused) != 1 || focused[0] != "稍后") {
				t.Errorf("focused %q, want 稍后", focused)
			}
			answer(t, tt, "当前为 "+currentAppVersion()) // past the layer's coming in
			tt.Key(0, ui.KeyEnter)
			settlePhone(tt)
			if len(opened) > 0 {
				t.Errorf("Enter opened %q", opened)
			}
		})
	}
}

// TestFeedbackPlaceholderFits: the contact field's placeholder shows whole on a
// narrow phone, in every language.
func TestFeedbackPlaceholderFits(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, lang := range []string{i18n.ZH, "en", "ja", "ko"} {
		api := newUser(t)
		speak(t, api, lang)
		i18n.SetLang(lang)
		s := New(api, Options{Mobile: true, Sync: true})
		tt := newSketchTester(t, s.View, 360, 780)
		s.gate.due = false
		s.OpenFeedback("")
		settlePhone(tt)
		var room float32
		var fields int
		for _, e := range layoutOf(tt) {
			if e.field {
				fields++
				room = e.box.W // the contact field is the last
			}
		}
		words := i18n.T("邮箱等（可选）")
		var wide float32
		ui.NewTester(envtest.Themed(env.FormPhone, func(c *ui.Context) {
			size, _ := env.TextStyle(c, env.TextBody)
			wide, _ = c.MeasureText(0, ui.Span{Text: words, Size: size * 1.6}) // enlarged
		}), 360, 780)
		if fields != 2 || wide == 0 || wide > room {
			t.Errorf("%v: %q is %v wide, its field %v (%d fields)", lang, words, wide, room, fields)
		}
		s.Close()
	}
}

// TestFeedbackExample: the example of a problem is one a phone or a tablet can
// have, which has no TUN to turn on, and shows whole in its field, on a small
// phone with enlarged text too.
func TestFeedbackExample(t *testing.T) {
	const desktop, mobile = "例如：开启 TUN 后部分网站打不开，重启内核后恢复", "例如：连接 VPN 后部分网站打不开"
	for _, x := range []struct {
		name string
		opts Options
		w, h int
		want string
	}{
		{"desktop", Options{Sync: true}, MinWidth, MinHeight, desktop},
		{"tablet", Options{Mobile: true, Sync: true}, 744, 1100, mobile},
		{"phone", Options{Mobile: true, Sync: true}, 360, 780, mobile},
	} {
		t.Run(x.name, func(t *testing.T) {
			s := New(newUser(t), x.opts)
			t.Cleanup(s.Close)
			tt := newSketchTester(t, s.View, x.w, x.h)
			s.gate.due = false
			s.OpenFeedback("")
			settlePhone(tt)
			if a, ok := tt.AccessByRole(ui.RoleTextField, "问题描述"); !ok || a.Placeholder != x.want {
				t.Errorf("the field %v shows %q, want %q", ok, a.Placeholder, x.want)
			}
		})
	}
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, lang := range []string{i18n.ZH, "en", "ja", "ko"} {
		i18n.SetLang(lang)
		words := i18n.T(mobile)
		if strings.Contains(words, "TUN") || !strings.Contains(words, "VPN") {
			t.Errorf("%s: %q", lang, words)
		}
		ui.NewTester(envtest.Themed(env.FormPhone, func(c *ui.Context) {
			size, _ := env.TextStyle(c, env.TextBody)
			enlarged := ui.Span{Text: words, Size: size * 1.6}
			_, line := c.MeasureText(0, enlarged)
			const room = 360 - 2*36 // the field on the narrowest phone, or less
			_, tall := c.MeasureText(room, enlarged)
			if line == 0 || tall > 4*line { // its lines
				t.Errorf("%s: %q is %v tall, more than 4 lines of %v", lang, words, tall, line)
			}
		}), 360, 780)
	}
}
