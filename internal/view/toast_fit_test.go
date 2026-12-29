package view

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

var noteLangs = []string{i18n.ZH, i18n.EN, i18n.JA, i18n.KO}

// spoken opens a phone's window in lang.
func spoken(t *testing.T, lang string, scale float32, w, h int) (*Shell, *ui.Tester) {
	t.Helper()
	i18n.SetLang(lang)
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	api, s, tt := newPhoneSketch(t)
	speak(t, api, lang)
	tt.SetPreferences(ui.Preferences{TextScale: scale})
	tt.SetSize(w, h)
	s.navigate(env.Subs, "")
	tt.Frame()
	return s, tt
}

// TestNoteButtonsRow: with cards under it, a card's buttons are in one row at
// its end, the main one last, or one above another, the main one on top; what
// is under it is said in full.
func TestNoteButtonsRow(t *testing.T) {
	mobile.SetLook(mobile.Cupertino)
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	for li, lang := range noteLangs {
		widths := []int{320, 360, 390}
		scales := []float32{1, 1.5}
		if li == 0 {
			scales = []float32{1, 1.2, 1.5}
		}
		for _, w := range widths {
			for _, scale := range scales {
				s, tt := spoken(t, lang, scale, w, 844)
				s.openMessages = func() {}
				tell(s, tt, newsNotice())
				n := failure(downNotice().Title)
				n.Second, n.Action = i18n.T("查看详情"), i18n.T("重新启动")
				showNote(s, tt, n)
				name := fmt.Sprintf("%s, %d wide, text %v", lang, w, scale)
				card := noteOf(t, tt, n.Title).box
				a, b := button(t, tt, i18n.T("查看详情")), button(t, tt, i18n.T("重新启动"))
				const pad = 16
				end := card.X + card.W - pad
				switch {
				case near(a.Y, b.Y):
					if !near(b.X+b.W, end) || a.X+a.W > b.X {
						t.Errorf("%s: the buttons are at %v and %v, want them to end at %v", name, a, b, end)
					}
				case b.Y+b.H > a.Y || !near(b.W, card.W-2*pad):
					t.Errorf("%s: the main one is at %v, the other at %v", name, b, a)
				}
				more := shownText(tt, i18n.Tf("另有 %d 条", 1))
				if more == nil || more.cut || !holds(card, more.box) {
					t.Errorf("%s: what is under it: %v", name, more)
				}
				if w < 360 {
					continue // the page is not made for it
				}
				for _, l := range append(smallTargets(layoutOf(tt)), overflows(layoutOf(tt))...) {
					t.Errorf("%s: %s", name, l)
				}
			}
		}
	}
}

// TestNoteLowLarge: with the keyboard up and the phone on its side, large text
// leaves a card its title in full, a button and the ×.
func TestNoteLowLarge(t *testing.T) {
	mobileLooks(t, func(t *testing.T) {
		for _, lang := range noteLangs {
			for _, scale := range []float32{1.2, 1.4, 1.5, 1.7, 2} {
				for _, x := range []struct{ w, h, down int }{{360, 780, 300}, {390, 844, 336}, {780, 360, 21}} {
					s, tt := spoken(t, lang, scale, x.w, x.h)
					tt.SetInsets(24, 0, float32(x.down), 0)
					tt.Frame()
					tell(s, tt, downNotice())
					name := fmt.Sprintf("%s, %d wide, text %v", lang, x.w, scale)
					title := shownText(tt, downNotice().Title)
					if title == nil || s.notes.cards[0].cutTitle {
						t.Errorf("%s: the title is cut: %v", name, title)
					}
					card := noteOf(t, tt, downNotice().Title).box
					for _, b := range []string{i18n.T("重新启动"), i18n.T("关闭")} {
						if b := button(t, tt, b); !holds(card, b) || b.H < 43.99 {
							t.Errorf("%s: a button at %v, the card at %v", name, b, card)
						}
					}
				}
			}
		}
		// Text of the usual size keeps the one row, whatever its title.
		s, tt := spoken(t, i18n.ZH, 1, 360, 780)
		tt.SetInsets(24, 0, 300, 0)
		tt.Frame()
		showNote(s, tt, failure("「一个名字很长很长的备用机场」的新内容无法使用"))
		if h := noteOf(t, tt, "「一个名字很长很长的备用机场」的新内容无法使用").box.H; h > 80 {
			t.Errorf("at the usual size it is %v high", h)
		}
	})
}

// TestNoteFits: however large the text and long the names, the notifications end
// 12 above a phone's bar of tabs and start in the window: they leave out the
// explanation, then the pill, which comes back once there is room.
func TestNoteFits(t *testing.T) {
	const long = "HK 香港 IPLC 专线 03 [x2] 备用机场 Premium"
	mobileLooks(t, func(t *testing.T) {
		for _, lang := range noteLangs {
			for _, scale := range []float32{1, 1.5, 2} {
				for _, name := range []string{"备用机场", long} {
					for _, size := range [][2]int{{780, 360}, {844, 390}, {360, 780}} {
						s, tt := spoken(t, lang, scale, size[0], size[1])
						tt.SetInsets(0, 50, 21, 0)
						tt.Frame()
						snapDelete(s, name)
						tell(s, tt, downNotice())
						showNote(s, tt, env.Note{Title: i18n.Tf("已切换到「%s」", name)})
						pass(tt, time.Second)
						what := fmt.Sprintf("%s, %v, text %v, %q", lang, size, scale, name)
						undo := noteOf(t, tt, i18n.Tf("已删除「%s」", name)).box
						card := noteOf(t, tt, downNotice().Title).box
						if top := barTop(t, tt); !near(undo.Y+undo.H+12, top) {
							t.Errorf("%s: the lowest ends at %v, the bar starts at %v", what, undo.Y+undo.H, top)
						}
						if card.Y < 0 || card.Y+card.H+8 > undo.Y+0.5 {
							t.Errorf("%s: the card is at %v, the deletion at %v", what, card, undo)
						}
						pill := shownText(tt, i18n.Tf("已切换到「%s」", name))
						if scale == 1 && (pill == nil || !tt.HasText(downNotice().Detail)) {
							t.Errorf("%s: something is left out: %q", what, tt.Texts())
						}
						if pill == nil && name != long && card.Y >= 70 {
							t.Errorf("%s: the pill is left out over a room of %v", what, card.Y)
						}
						if pill == nil && size[0] == 780 {
							tt.SetSize(360, 780)
							pass(tt, time.Second)
							pass(tt, time.Second)
							if shownText(tt, i18n.Tf("已切换到「%s」", name)) == nil {
								t.Errorf("%s: turned upright the pill does not come back", what)
							}
						}
					}
				}
			}
		}
	})
}

// TestNoteClearOfJump: the notifications are above 「回到底部」 of the logs
// where they would be over it, and at their usual place otherwise.
func TestNoteClearOfJump(t *testing.T) {
	check := func(t *testing.T, name string, s *Shell, tt *ui.Tester, h float32, over bool) {
		t.Helper()
		s.navigate(env.Logs, "")
		pass(tt, time.Second)
		s.env.Undoable(deletionOf("A", nil).Undo)
		tell(s, tt, downNotice())
		pass(tt, time.Second)
		at := noteOf(t, tt, "已删除「A」").box
		for range 5 {
			tt.Scroll(at.X+at.W/2, h/3, 0, -300)
			tt.Frame()
		}
		pass(tt, time.Second)
		jump, ok := tt.AccessByRole(ui.RoleButton, i18n.T("回到底部"))
		if !ok {
			t.Fatalf("%s: no button: %q", name, tt.Texts())
		}
		for _, title := range []string{"已删除「A」", "连接已中断"} {
			b := noteOf(t, tt, title).box
			j := jump.Bounds
			if b.X < j.X+j.W && j.X < b.X+b.W && b.Y < j.Y+j.H && j.Y < b.Y+b.H {
				t.Errorf("%s: %s, at %v, is over the button, at %v", name, title, b, j)
			}
		}
		if now := noteOf(t, tt, "已删除「A」").box; over && !near(now.Y+now.H+12, jump.Bounds.Y) || !over && !near(now.Y, at.Y) {
			t.Errorf("%s: the lowest is at %v, was at %v, the button at %v", name, now, at, jump.Bounds)
		}
		tt.ClickAt(jump.Bounds.X+jump.Bounds.W/2, jump.Bounds.Y+jump.Bounds.H/2)
		pass(tt, time.Second)
		pass(tt, time.Second)
		if now := noteOf(t, tt, "已删除「A」").box; !near(now.Y, at.Y) {
			t.Errorf("%s: at the end of the logs it is at %v, was at %v", name, now, at)
		}
	}
	_, s, tt := newSketch(t)
	tt.SetSize(MinWidth, MinHeight)
	check(t, "small window", s, tt, MinHeight, true)
	_, s, tt = newSketch(t)
	check(t, "usual window", s, tt, DefaultHeight, false)
	mobileLooks(t, func(t *testing.T) {
		_, s, tt := newTabletSketch(t, 820, 1180)
		check(t, "tablet", s, tt, 1180, true)
		_, s, tt = newPhoneSketch(t)
		check(t, "phone", s, tt, 844, true)
	})
}
