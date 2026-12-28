package view

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// noteOf is the ground of the notification that shows title.
func noteOf(t *testing.T, tt *ui.Tester, title string) *laidOut {
	t.Helper()
	text := shownText(tt, title)
	if text == nil {
		t.Fatalf("no notification %q: %q", title, tt.Texts())
	}
	n := text.outer
	for n.fill.A == 0 {
		n = n.outer
	}
	return n
}

// focused is what the keyboard's focus is on.
func focused(tt *ui.Tester) (ui.AccessInfo, bool) {
	for _, a := range tt.AccessAll() {
		if a.Focused {
			return a, true
		}
	}
	return ui.AccessInfo{}, false
}

func button(t *testing.T, tt *ui.Tester, name string) ui.Rect {
	t.Helper()
	a, ok := tt.AccessByRole(ui.RoleButton, name)
	if !ok {
		t.Fatalf("no button %q: %q", name, tt.Texts())
	}
	return a.Bounds
}

// failure and news are cards of the window's own.
func failure(title string) env.Note {
	return env.Note{Level: env.Attention, Title: title, Detail: "说明。", Action: "重试", OnAction: func() {}, Second: "日志", OnSecond: func() {}}
}

func news(title string) env.Note { return env.Note{Level: env.News, Title: title, Detail: "说明。"} }

// TestNotePlaces: on a computer and a tablet the notifications start where the
// page's content does, whatever its navigation is; on a phone a card is as wide
// as the page's cards and the bar of tabs, and a pill is in the middle.
func TestNotePlaces(t *testing.T) {
	check := func(t *testing.T, name string, s *Shell, tt *ui.Tester, h int, width, up float32) {
		t.Helper()
		s.navigate(env.Overview, "")
		pass(tt, time.Second)
		pageTitle := shownText(tt, i18n.T("概览"))
		for _, e := range layoutOf(tt) { // the page's, not the navigation's
			if e.text == i18n.T("概览") && e.box.X > pageTitle.box.X {
				pageTitle = e
			}
		}
		showNote(s, tt, failure("失败了"))
		showNote(s, tt, env.Note{Title: "好了"})
		s.env.Undoable(deletionOf("A", nil).Undo)
		settleToast(tt)
		card, pill, undo := noteOf(t, tt, "失败了").box, noteOf(t, tt, "好了").box, noteOf(t, tt, "已删除「A」").box
		for what, b := range map[string]ui.Rect{"card": card, "pill": pill, "undo": undo} {
			if !near(b.X, pageTitle.box.X) {
				t.Errorf("%s: the %s starts at %v, the page's content at %v", name, what, b.X, pageTitle.box.X)
			}
		}
		if !near(card.W, width) {
			t.Errorf("%s: the card is %v wide, want %v", name, card.W, width)
		}
		if !near(undo.Y+undo.H, float32(h)-up) {
			t.Errorf("%s: the lowest ends at %v, want %v over the window's end, %v", name, undo.Y+undo.H, up, h)
		}
		if !near(card.Y+card.H+8, pill.Y) || !near(pill.Y+pill.H+8, undo.Y) {
			t.Errorf("%s: not one under another, 8 apart: %v, %v, %v", name, card, pill, undo)
		}
	}
	_, s, tt := newSketch(t)
	check(t, "computer", s, tt, DefaultHeight, 380, 20)
	_, s, tt = newSketch(t)
	tt.SetSize(MinWidth, MinHeight)
	check(t, "small window", s, tt, MinHeight, 380, 20)
	for _, w := range []int{1180, 820, 744} {
		_, s, tt = newTabletSketch(t, w, 820)
		check(t, fmt.Sprint("tablet ", w), s, tt, 820, 440, 20+24)
	}

	mobileLooks(t, func(t *testing.T) {
		_, s, tt := newPhoneSketch(t)
		tt.SetSize(390, 844)
		tt.SetInsets(47, 0, 34, 0)
		s.navigate(env.Subs, "")
		pass(tt, time.Second)
		showNote(s, tt, failure("失败了"))
		s.env.Undoable(deletionOf("A", nil).Undo)
		settleToast(tt)
		card, undo := noteOf(t, tt, "失败了").box, noteOf(t, tt, "已删除「A」").box
		if !near(card.X, 16) || !near(card.W, 390-32) {
			t.Errorf("the card is at %v, want 16 off both sides", card)
		}
		if !near(undo.X+undo.W/2, 195) || undo.W > 300 {
			t.Errorf("the deletion is at %v, want in the middle, as wide as its text", undo)
		}
		if top := barTop(t, tt); !near(undo.Y+undo.H+12, top) {
			t.Errorf("the lowest ends at %v, the bar of tabs starts at %v", undo.Y+undo.H, top)
		}
		// Above the keyboard, in one row.
		tt.SetInsets(47, 0, 336, 0)
		pass(tt, time.Second)
		card, undo = noteOf(t, tt, "失败了").box, noteOf(t, tt, "已删除「A」").box
		if !near(undo.Y+undo.H+12, 844-336) {
			t.Errorf("with the keyboard up the lowest ends at %v", undo.Y+undo.H)
		}
		if card.H > 80 || tt.HasText("日志") || !tt.HasText("重试") || !tt.HasText("说明。") {
			t.Errorf("with the keyboard up the card is %v, with %q", card, tt.Texts())
		}
		// On its side, where the island is at one end or the other.
		for _, in := range [][2]float32{{59, 0}, {0, 59}} {
			tt.SetInsets(0, in[0], 21, in[1])
			tt.SetSize(844, 390)
			pass(tt, time.Second)
			card = noteOf(t, tt, "失败了").box
			if !near(card.X, (844-440)/2) || !near(card.W, 440) || card.H > 80 {
				t.Errorf("sideways, insets %v: the card is at %v", in, card)
			}
			if tt.HasText("日志") || !tt.HasText("重试") {
				t.Errorf("sideways: %q", tt.Texts())
			}
		}
	})
}

// TestNoteTargets: everything a finger taps in a notification is 44 each way at
// least, however it is laid out, and nothing of it is outside of the screen.
func TestNoteTargets(t *testing.T) {
	check := func(t *testing.T, name string, s *Shell, tt *ui.Tester) {
		t.Helper()
		showNote(s, tt, failure("「备用机场」的新内容无法使用"))
		showNote(s, tt, failure("失败了"))
		s.openMessages = func() {}
		s.env.Undoable(deletionOf("A", nil).Undo)
		settleToast(tt)
		for _, l := range smallTargets(layoutOf(tt)) {
			t.Errorf("%s: %s", name, l)
		}
		for _, l := range overflows(layoutOf(tt)) {
			t.Errorf("%s: %s", name, l)
		}
		for _, n := range []string{"重试", i18n.T("关闭"), i18n.T("撤销|删除")} {
			if b := button(t, tt, n); b.W < 43.99 || b.H < 43.99 {
				t.Errorf("%s: %q is %v", name, n, b)
			}
		}
	}
	mobileLooks(t, func(t *testing.T) {
		for _, scale := range []float32{1, 1.5, 2} {
			for _, x := range []struct {
				name string
				w, h int
				down float32
			}{{"upright", 360, 780, 24}, {"sideways", 780, 360, 21}, {"keyboard", 360, 780, 300}} {
				_, s, tt := newPhoneSketch(t)
				tt.SetPreferences(ui.Preferences{TextScale: scale})
				tt.SetSize(x.w, x.h)
				tt.SetInsets(24, 0, x.down, 0)
				s.navigate(env.Subs, "")
				pass(tt, time.Second)
				check(t, fmt.Sprintf("%s at %v", x.name, scale), s, tt)
			}
		}
		_, s, tt := newTabletSketch(t, 1180, 820)
		check(t, "tablet", s, tt)
	})
}

// TestNoteWords: in every language, on the narrowest phone, the buttons say all
// they say, one above another where they have no room beside each other.
func TestNoteWords(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, lang := range []string{i18n.ZH, i18n.EN, i18n.JA, i18n.KO} {
		for _, scale := range []float32{1, 1.6} {
			i18n.SetLang(lang)
			_, s, tt := newPhoneSketch(t)
			tt.SetPreferences(ui.Preferences{TextScale: scale})
			tt.SetSize(360, 780)
			s.navigate(env.Subs, "")
			pass(tt, time.Second)
			for _, n := range []app.Notice{downNotice(), todoNotice(), longNotice()} {
				tell(s, tt, n)
				page := layoutOf(tt)
				for _, l := range overflows(page) {
					t.Errorf("%s at %v: %s", lang, scale, l)
				}
				card := noteOf(t, tt, n.Title).box
				for _, a := range tt.AccessAll() {
					if a.Role == ui.RoleButton && a.Bounds.Y >= card.Y && a.Bounds.Y < card.Y+card.H && (a.Bounds.X < card.X || a.Bounds.X+a.Bounds.W > card.X+card.W) {
						t.Errorf("%s at %v: %q is at %v, outside of %v", lang, scale, a.Name, a.Bounds, card)
					}
				}
			}
		}
	}
}

// TestNoteLongText: a text has two lines, and 「查看详情」 leads to all of it; at
// large text three, with the buttons one above another, the main one on top;
// and a card higher than half of the screen has one line of explanation.
func TestNoteLongText(t *testing.T) {
	long := strings.Repeat("这里写着很长的说明", 20)
	open := func(scale float32, w, h int) (*Shell, *ui.Tester) {
		_, s, tt := newPhoneSketch(t)
		tt.SetPreferences(ui.Preferences{TextScale: scale})
		tt.SetSize(w, h)
		pass(tt, time.Second)
		return s, tt
	}
	s, tt := open(1, 390, 844)
	showNote(s, tt, env.Note{Level: env.Attention, Title: "标题", Detail: long})
	if h := shownText(tt, long).box.H; h < 30 || h > 40 {
		t.Errorf("the explanation is %v high, want two lines", h)
	}
	click(t, tt, i18n.T("查看详情"))
	pass(tt, time.Second)
	if panel, _ := panelOf(tt); panel == nil || panel.label != "标题" || !strings.Contains(strings.Join(tt.Texts(), ""), long) {
		t.Errorf("the details: %q", tt.Texts())
	}
	// Short, it has no such button.
	s, tt = open(1, 390, 844)
	showNote(s, tt, news("标题"))
	if tt.HasText(i18n.T("查看详情")) {
		t.Error("details of what is all there")
	}

	s, tt = open(1.6, 390, 1600)
	n := failure("标题")
	n.Detail = strings.Repeat("说明说明", 7)
	showNote(s, tt, n)
	if lines := shownText(tt, n.Detail).box.H; lines < 80 || lines > 110 {
		t.Errorf("at large text the explanation is %v high, want three lines", lines)
	}
	retry, logs := button(t, tt, "重试"), button(t, tt, "日志")
	if retry.Y+retry.H > logs.Y || !near(retry.W, logs.W) || retry.W < 300 || retry.H < 56 {
		t.Errorf("at large text the buttons are at %v and %v, want the main one on top, across the card", retry, logs)
	}
	s, tt = open(1.6, 390, 560)
	showNote(s, tt, n)
	pass(tt, time.Second)
	if h := shownText(tt, n.Detail).box.H; h > 40 {
		t.Errorf("in half of a low screen the explanation is %v high, want one line", h)
	}
}

// TestNoteOrder: one card shows, a failure or what is to be done before news
// and the newest of its kind, with the edge and the number of those under it.
func TestNoteOrder(t *testing.T) {
	_, s, tt := newTest(t)
	more := func(n int) string { return i18n.Tf("另有 %d 条", n) }
	shows := func(title string, others int) {
		t.Helper()
		for _, x := range []string{"消息一", "失败一", "要做的", "消息二"} {
			if tt.HasText(x) != (x == title) {
				t.Fatalf("%s: want %s alone: %q", x, title, tt.Texts())
			}
		}
		if others > 0 && !tt.HasText(more(others)) || others == 0 && strings.Contains(strings.Join(tt.Texts(), ""), "另有") {
			t.Fatalf("under %s: want %d: %q", title, others, tt.Texts())
		}
	}
	showNote(s, tt, news("消息一"))
	shows("消息一", 0)
	showNote(s, tt, env.Note{Level: env.Attention, Title: "失败一"})
	shows("失败一", 1)
	showNote(s, tt, env.Note{Level: env.Todo, Title: "要做的"})
	shows("要做的", 2)
	showNote(s, tt, news("消息二"))
	shows("要做的", 3)
	// Behind its edge, 6 of it above the card.
	card := noteOf(t, tt, "要做的")
	img, edge := tt.Image(), int(card.box.Y)-3
	if img.RGBAAt(int(card.box.X)+60, edge) == img.RGBAAt(int(card.box.X)+4, edge) {
		t.Error("no edge of the cards under it")
	}
	tt.Key(0, ui.KeyEscape)
	pass(tt, time.Second)
	shows("失败一", 2)
	click(t, tt, i18n.T("关闭"))
	pass(tt, time.Second)
	shows("消息二", 1)
	// Those waiting have all their time.
	tt.Move(700, 200) // off the card, whose time it stops
	pass(tt, 6*time.Second)
	pass(tt, time.Second)
	shows("消息一", 0)
	pass(tt, 6*time.Second)
	pass(tt, time.Second)
	shows("", 0)

	opened := false
	s.openMessages = func() { opened = true }
	showNote(s, tt, news("消息一"))
	showNote(s, tt, news("消息二"))
	click(t, tt, more(1))
	if !opened {
		t.Error("it does not open the messages")
	}
}

// TestNoteTime: a notification's time stops under the pointer, with the
// keyboard's focus in it and while the window is not in front.
func TestNoteTime(t *testing.T) {
	open := func() (*Shell, *ui.Tester) {
		_, s, tt := newSketch(t)
		showNote(s, tt, failure("失败了"))
		return s, tt
	}
	gone := func(tt *ui.Tester, d time.Duration) bool {
		pass(tt, d)
		pass(tt, time.Second/2)
		return !tt.HasText("失败了")
	}
	_, tt := open()
	if gone(tt, 8*time.Second) || !gone(tt, 2*time.Second) {
		t.Error("it does not go after 10 s")
	}
	_, tt = open()
	b := noteOf(t, tt, "失败了").box
	tt.Move(b.X+4, b.Y+b.H/2)
	tt.Frame()
	if gone(tt, 30*time.Second) {
		t.Error("it goes from under the pointer")
	}
	tt.Move(600, 100)
	tt.Frame()
	if !gone(tt, 10*time.Second) {
		t.Error("it stays once the pointer left")
	}
	_, tt = open()
	tt.Key(0, ui.KeyF6)
	tt.Frame()
	if gone(tt, 30*time.Second) {
		t.Error("it goes with the focus in it")
	}
	_, tt = open()
	tt.SetWindowActive(false)
	tt.Frame()
	if gone(tt, 30*time.Second) {
		t.Error("it goes while the window is behind")
	}
	tt.SetWindowActive(true)
	tt.Frame()
	if !gone(tt, 10*time.Second) {
		t.Error("it stays once the window is in front")
	}
}

// TestAwayTime: the time the window was away is told once, and in parts.
func TestAwayTime(t *testing.T) {
	var a awayTime
	a.set(false)
	if d := a.take(); d != 0 {
		t.Fatalf("never away: %v", d)
	}
	a.set(true)
	time.Sleep(20 * time.Millisecond)
	first := a.take()
	time.Sleep(10 * time.Millisecond)
	a.set(true)
	a.set(false)
	if second := a.take(); first < 20*time.Millisecond || second < 10*time.Millisecond || a.take() != 0 {
		t.Errorf("away for %v, then %v", first, second)
	}
}

// TestNoteCount: the same thing told again counts up where it is, and has its
// time anew; the service's own count goes first.
func TestNoteCount(t *testing.T) {
	_, s, tt := newSketch(t)
	n := failure("失败了")
	n.Key = "k"
	showNote(s, tt, n)
	at := noteOf(t, tt, "失败了").box
	pass(tt, 8*time.Second)
	showNote(s, tt, n)
	if got := noteOf(t, tt, "失败了 ×2").box; got != at {
		t.Errorf("it moved from %v to %v", at, got)
	}
	pass(tt, 8*time.Second)
	n.Count = 7
	showNote(s, tt, n)
	noteOf(t, tt, "失败了 ×7")
	// What becomes of it takes its place.
	showNote(s, tt, env.Note{Key: "k", Title: "好了"})
	if tt.HasText("失败了 ×7") || !tt.HasText("好了") {
		t.Errorf("then it is done: %q", tt.Texts())
	}
}

// TestNoteDoing: what goes on stays until it is over, and becomes what came of
// it in its place.
func TestNoteDoing(t *testing.T) {
	_, s, tt := newSketch(t)
	showNote(s, tt, env.Note{Level: env.Doing, Key: "k", Title: "正在做"})
	pass(tt, time.Minute)
	at := noteOf(t, tt, "正在做").box
	showNote(s, tt, env.Note{Title: "别的"})
	if tt.HasText("正在做") {
		t.Errorf("both: %q", tt.Texts())
	}
	pass(tt, 3*time.Second)
	pass(tt, time.Second)
	noteOf(t, tt, "正在做")
	s.toast(env.Note{Key: "k", Title: "做好了"})
	tt.Frame()
	if got := noteOf(t, tt, "做好了").box; got.X != at.X || !near(got.Y, at.Y) {
		t.Errorf("it came in anew at %v, was at %v", got, at)
	}
	pass(tt, 3*time.Second)
	pass(tt, time.Second)
	if tt.HasText("做好了") || tt.HasText("正在做") {
		t.Errorf("it stays: %q", tt.Texts())
	}
}

// TestNoteKeys: F6 goes to the topmost notification and back to where the
// keyboard was, Tab goes through its buttons, and Escape closes the topmost,
// but for one who types.
func TestNoteKeys(t *testing.T) {
	_, s, tt := newSketch(t)
	s.navigate(env.Proxies, "")
	pass(tt, time.Second)
	tt.Key(0, ui.KeyTab)
	was, ok := focused(tt)
	if !ok {
		t.Fatal("nothing has the focus")
	}
	showNote(s, tt, failure("失败了"))
	in := func() bool {
		a, ok := focused(tt)
		b := noteOf(t, tt, "失败了").box
		return ok && a.Bounds.X >= b.X-1 && a.Bounds.Y >= b.Y-1 && a.Bounds.Y < b.Y+b.H
	}
	if in() {
		t.Fatal("it took the focus as it came")
	}
	tt.Key(0, ui.KeyF6)
	tt.Frame()
	if !in() {
		t.Fatal("F6 does not go to it")
	}
	for _, want := range []string{i18n.T("关闭"), "日志", "重试"} {
		tt.Key(0, ui.KeyTab)
		if a, _ := focused(tt); a.Name != want {
			t.Errorf("Tab goes to %q, want %q", a.Name, want)
		}
	}
	tt.Key(0, ui.KeyF6)
	tt.Frame()
	tt.Frame()
	if a, _ := focused(tt); a.Name != was.Name || a.Bounds != was.Bounds {
		t.Errorf("F6 goes back to %q at %v, was at %q at %v", a.Name, a.Bounds, was.Name, was.Bounds)
	}
	// Closed with the focus in it, it gives it back as well.
	tt.Key(0, ui.KeyF6)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	pass(tt, time.Second)
	if tt.HasText("失败了") {
		t.Fatal("Escape does not close it")
	}
	if a, _ := focused(tt); a.Name != was.Name {
		t.Errorf("closed, the focus is on %q, was on %q", a.Name, was.Name)
	}

	showNote(s, tt, failure("失败了"))
	click(t, tt, i18n.T("搜索节点"))
	tt.Type("a")
	for range 2 { // the first is the field's own, which it clears
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
	}
	if !tt.HasText("失败了") {
		t.Error("Escape in a text field closes it")
	}
}

// TestNoteUnderDialog: Escape is the dialog's while one shows.
func TestNoteUnderDialog(t *testing.T) {
	_, s, tt := newSketch(t)
	showNote(s, tt, failure("失败了"))
	s.showDetail("", "全文")
	pass(tt, time.Second)
	tt.Key(0, ui.KeyEscape)
	pass(tt, time.Second)
	if tt.HasText("全文") || !tt.HasText("失败了") {
		t.Errorf("Escape over a dialog: %q", tt.Texts())
	}
}

// TestNoteRead: a failure and what is to be done are alerts, read at once; the
// others are read after what is being read, with their level, once.
func TestNoteRead(t *testing.T) {
	_, s, tt := newSketch(t)
	alerts := func() (n int) {
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleAlert {
				n++
			}
		}
		return n
	}
	said := func() []string { tt.Frame(); return tt.Announcements() }
	said()
	showNote(s, tt, news("消息一"))
	if got := said(); alerts() != 0 || !slices.Equal(got, []string{"消息，消息一，说明。"}) {
		t.Errorf("news: %q, %d alerts", got, alerts())
	}
	showNote(s, tt, failure("失败了"))
	if got := said(); alerts() != 1 || len(got) != 0 {
		t.Errorf("a failure: %q, %d alerts", got, alerts())
	}
	doing := env.Note{Level: env.Doing, Key: "k", Title: "正在做"}
	showNote(s, tt, doing)
	doing.Title = "还在做"
	showNote(s, tt, doing)
	showNote(s, tt, env.Note{Key: "k", Title: "做好了"})
	if got := said(); !slices.Equal(got, []string{"进行中，正在做", "完成，做好了"}) {
		t.Errorf("what goes on: %q", got)
	}
	s.env.Undoable(deletionOf("A", nil).Undo)
	pass(tt, 5*time.Second)
	if got := said(); !slices.Equal(got, []string{"已删除「A」"}) {
		t.Errorf("a deletion: %q", got)
	}
}

// TestNoteStill: where less motion is asked for nothing moves or turns: a
// notification fades in in its place, and the time left is a number.
func TestNoteStill(t *testing.T) {
	_, s, tt := newSketch(t)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	s.toast(failure("失败了"))
	s.env.Undoable(deletionOf("A", nil).Undo)
	tt.Frame()
	tt.Frame()
	first := noteOf(t, tt, "失败了").box
	pass(tt, time.Second)
	if got := noteOf(t, tt, "失败了").box; got.Y != first.Y {
		t.Errorf("it moved from %v to %v", first, got)
	}
	if !tt.HasText("8") && !tt.HasText("7") {
		t.Errorf("no seconds left: %q", tt.Texts())
	}
	pass(tt, 3*time.Second)
	if !tt.HasText("4") {
		t.Errorf("after 4 s: %q", tt.Texts())
	}
}

// TestNoteLook: a notification is on the ground of all that floats, in the
// theme's colors, outlined under increased contrast.
func TestNoteLook(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, high := range []bool{false, true} {
			_, s, tt := newTest(t)
			tt.SetDark(dark)
			tt.SetPreferences(ui.Preferences{HighContrast: high})
			tt.Frame()
			showNote(s, tt, failure("失败了"))
			var k env.TokenSet
			view := ui.NewTesterWith(envtest.Themed(env.FormDesktop, func(c *ui.Context) { k = *env.Tokens(c) }), 10, 10, ui.TesterOptions{Dark: dark, Preferences: ui.Preferences{HighContrast: high}})
			view.Frame()
			n := noteOf(t, tt, "失败了")
			if n.fill != k.Float {
				t.Errorf("dark %v: on %v, want %v", dark, n.fill, k.Float)
			}
			x, y := int(n.box.X), int(n.box.Y+n.box.H/2)
			if edge := tt.Image().RGBAAt(x, y); high && (edge.R != k.Outline.R || edge.G != k.Outline.G) {
				t.Errorf("dark %v: its edge is %v, want %v", dark, edge, k.Outline)
			}
		}
	}
}

// TestNoteHaptics: a failure and what is to be done are felt once, and a
// deletion taken back; nothing else is.
func TestNoteHaptics(t *testing.T) {
	var felt []env.HapticKind
	t.Cleanup(env.CatchHaptics(func(h env.HapticKind) { felt = append(felt, h) }))
	_, s, tt := newPhoneSketch(t)
	check := func(what string, want ...env.HapticKind) {
		t.Helper()
		if !slices.Equal(felt, want) {
			t.Errorf("%s: felt %v, want %v", what, felt, want)
		}
		felt = nil
	}
	showNote(s, tt, news("消息一"))
	showNote(s, tt, env.Note{Title: "好了"})
	showNote(s, tt, env.Note{Level: env.Doing, Title: "正在做"})
	check("nothing wrong")
	showNote(s, tt, failure("失败了"))
	check("a failure", env.HapticWarning)
	showNote(s, tt, failure("失败了"))
	check("the same again")
	s.env.Undoable(deletionOf("A", nil).Undo)
	settleToast(tt)
	felt = nil
	click(t, tt, i18n.T("撤销|删除"))
	check("taken back", env.HapticLight)
}

// TestNoteWaits: on a phone a card that comes by itself waits for the dialog
// that shows, and news of that kind does not come over what is being typed;
// what is done, and a deletion, show at once.
func TestNoteWaits(t *testing.T) {
	_, s, tt := newPhoneSketch(t)
	s.navigate(env.Proxies, "") // 概览 says that the connection is down
	s.showDetail("", "全文")
	pass(tt, time.Second)
	tell(s, tt, downNotice())
	showNote(s, tt, env.Note{Title: "好了"})
	s.env.Undoable(deletionOf("A", nil).Undo)
	settleToast(tt)
	if tt.HasText("连接已中断") || !tt.HasText("好了") || !tt.HasText("已删除「A」") {
		t.Errorf("over a dialog: %q", tt.Texts())
	}
	pass(tt, 20*time.Second)
	s.detailOpen = false
	pass(tt, time.Second)
	settleToast(tt)
	if !tt.HasText("连接已中断") {
		t.Errorf("once it is closed: %q", tt.Texts())
	}

	_, s, tt = newPhoneSketch(t)
	s.navigate(env.Proxies, "")
	pass(tt, time.Second)
	click(t, tt, i18n.T("搜索"))
	settlePhone(tt)
	tt.Type("a")
	tell(s, tt, newsNotice())
	if tt.HasText(newsNotice().Title) {
		t.Error("news over what is being typed")
	}
	tell(s, tt, downNotice())
	if !tt.HasText("连接已中断") {
		t.Errorf("a failure does not show: %q", tt.Texts())
	}
}

// tabletWindows are a tablet's on its side and upright, without and with its
// keyboard up.
var tabletWindows = []struct {
	w, h int
	foot float32
}{{1180, 820, 20}, {1180, 820, 420}, {820, 1180, 20}, {820, 1180, 420}, {744, 1133, 20}, {744, 1133, 380}}

// TestNoteTabletDialog: a card that comes by itself waits for a tablet's dialog
// too, and so does one that was there before it; both show once it is closed.
// What answers the user and a deletion show meanwhile, off its buttons and its
// row to type in.
func TestNoteTabletDialog(t *testing.T) {
	for _, size := range tabletWindows {
		for _, first := range []bool{false, true} {
			name := fmt.Sprintf("%d×%d, %v from the end, there first %v", size.w, size.h, size.foot, first)
			_, s, tt := newTabletSketch(t, size.w, size.h)
			tt.SetInsets(24, 0, size.foot, 0)
			s.navigate(env.Subs, "")
			pass(tt, time.Second)
			down := goneNotice(s)
			if first {
				tell(s, tt, down)
				if !tt.HasText(down.Title) {
					t.Fatalf("%s: no card: %q", name, tt.Texts())
				}
			}
			click(t, tt, i18n.T("导入"))
			if err := tt.ChooseMenuItem(i18n.T("从链接导入…")); err != nil {
				t.Fatal(err)
			}
			pass(tt, time.Second)
			if !first {
				tell(s, tt, down)
			}
			showNote(s, tt, env.Note{Title: "好了"})
			s.env.Undoable(deletionOf("A", nil).Undo)
			settleToast(tt)
			if tt.HasText(down.Title) {
				t.Errorf("%s: the card shows over the dialog", name)
			}
			clear := func(titles ...string) {
				t.Helper()
				field, ok := tt.AccessByRole(ui.RoleTextField, i18n.T("订阅链接"))
				if !ok {
					t.Fatalf("%s: no dialog: %q", name, tt.Texts())
				}
				for _, title := range titles {
					note := noteOf(t, tt, title).box
					for what, b := range map[string]ui.Rect{"取消": button(t, tt, i18n.T("取消")), "导入": button(t, tt, i18n.T("导入")), "the field": field.Bounds} {
						if note.X < b.X+b.W && b.X < note.X+note.W && note.Y < b.Y+b.H && b.Y < note.Y+note.H {
							t.Errorf("%s: %s at %+v is over %s at %+v", name, title, note, what, b)
						}
					}
				}
			}
			clear("好了", "已删除「A」")
			pass(tt, 10*time.Second)
			settleToast(tt)
			showNote(s, tt, failure("失败了")) // the widest there is
			clear("失败了")
			pass(tt, 20*time.Second) // of which the card spends none
			click(t, tt, i18n.T("取消"))
			pass(tt, time.Second)
			settleToast(tt)
			if !tt.HasText(down.Title) {
				t.Errorf("%s: no card once the dialog is closed: %q", name, tt.Texts())
			}
		}
	}
}

// TestNoteDesktopDialog: on a computer a card shows while a dialog does.
func TestNoteDesktopDialog(t *testing.T) {
	_, s, tt := newSketch(t)
	s.navigate(env.Proxies, "")
	tell(s, tt, downNotice())
	s.showDetail("", "全文")
	pass(tt, time.Second)
	if !tt.HasText("连接已中断") {
		t.Errorf("the card goes as a dialog opens: %q", tt.Texts())
	}
}

// TestNoteKeepsKeyboard: a finger on a notification's button or × leaves the
// keyboard up: as it went, the notification would move from under the finger.
func TestNoteKeepsKeyboard(t *testing.T) {
	for _, tablet := range []bool{false, true} {
		for _, name := range []string{"重试", i18n.T("关闭"), i18n.T("撤销|删除"), i18n.Tf("另有 %d 条", 1)} {
			_, s, tt := newPhoneSketch(t)
			foot, search := float32(336), i18n.T("搜索")
			if tablet {
				_, s, tt = newTabletSketch(t, 820, 1180)
				foot, search = 420, i18n.T("搜索节点")
			}
			s.navigate(env.Proxies, "")
			pass(tt, time.Second)
			click(t, tt, search)
			pass(tt, time.Second)
			typing := func() bool {
				a, ok := focused(tt)
				return ok && a.Role == ui.RoleTextField
			}
			if !typing() {
				t.Fatalf("tablet %v: the search does not take the focus: %q", tablet, tt.Texts())
			}
			keyboard := func() {
				if typing() {
					tt.SetInsets(24, 0, foot, 0)
				} else {
					tt.SetInsets(24, 0, 20, 0)
				}
				pass(tt, 100*time.Millisecond)
			}
			keyboard()
			retried, opened := false, false
			s.openMessages = func() { opened = true }
			n := failure("失败了")
			n.OnAction = func() { retried = true }
			showNote(s, tt, failure("先前失败"))
			showNote(s, tt, n)
			if name == i18n.T("撤销|删除") {
				s.env.Undoable(deletionOf("A", nil).Undo)
				settleToast(tt)
			}
			a, ok := tt.AccessByRole(ui.RoleButton, name)
			if !ok {
				if !tablet && name == i18n.Tf("另有 %d 条", 1) {
					continue // a compact card has no room for it
				}
				t.Fatalf("tablet %v: no %q: %q", tablet, name, tt.Texts())
			}
			x, y := a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2
			tt.FingerDown(x, y)
			keyboard()
			tt.FingerUp(x, y)
			pass(tt, time.Second)
			settleToast(tt)
			done := false
			switch name {
			case "重试":
				done = retried
			case i18n.T("关闭"):
				done = !tt.HasText("失败了")
			case i18n.T("撤销|删除"):
				done = !tt.HasText("已删除「A」")
			default:
				done = opened
			}
			if !done {
				t.Errorf("tablet %v: the first tap on %q does nothing", tablet, name)
			}
		}
	}
}

// TestNoticeWithdrawn: a notice that holds no longer takes its card along, one
// that waits as well, and no other.
func TestNoticeWithdrawn(t *testing.T) {
	api, s, tt := newSketch(t)
	s.navigate(env.Logs, "") // 概览 says that the connection is down
	tell(s, tt, todoNotice(), downNotice())
	over := func(n app.Notice) app.Notice { n.Resolved = true; return n }
	for _, n := range []app.Notice{todoNotice(), downNotice()} {
		api.PushNotice(over(n))
		tt.Frame()
		pass(tt, time.Second)
		if n.Event == app.EvDNSNotSet {
			if !tt.HasText("连接已中断") || strings.Contains(strings.Join(tt.Texts(), ""), "另有") {
				t.Errorf("the one under it is over: %q", tt.Texts())
			}
		} else if tt.HasText("连接已中断") {
			t.Errorf("it is over: %q", tt.Texts())
		}
	}
}

// TestNoticeButtons: every button an event has does something.
func TestNoticeButtons(t *testing.T) {
	_, s, _ := newTest(t)
	s.SetRestartService(func(bool) {})
	s.versions = &ServiceVersion{Open: func() {}}
	seen := 0
	table, err := os.ReadFile("../app/events.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range regexp.MustCompile(`EventID = "([^"]+)"`).FindAllSubmatch(table, -1) {
		n := app.NewNotice(app.EventID(m[1]), "标题", "")
		for _, a := range n.Actions {
			if a == app.NoAction || a == app.ActDetails {
				continue
			}
			seen++
			if s.noticeAction(n, a) == nil {
				t.Errorf("%s: %q does nothing", n.Event, n.Label(a))
			}
		}
	}
	if seen < 10 {
		t.Errorf("only %d buttons", seen)
	}
}

// TestNoticeRetry: 重试 of what the service does itself is the service's.
func TestNoticeRetry(t *testing.T) {
	api, s, tt := newSketch(t)
	tell(s, tt, todoNotice())
	click(t, tt, i18n.T("重试"))
	for end := time.Now().Add(5 * time.Second); len(api.Retried()) == 0 && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		tt.Frame()
	}
	if got := api.Retried(); !slices.Equal(got, []string{string(app.EvDNSNotSet) + " "}) {
		t.Errorf("retried %q", got)
	}
	// Its original text is behind 「查看详情」.
	tell(s, tt, app.NewNotice(app.EvSettingsFile, "设置文件读不了", "已使用默认设置。").Because(errors.New("unexpected end")))
	click(t, tt, i18n.T("查看详情"))
	pass(tt, time.Second)
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "unexpected end") {
		t.Errorf("the details: %q", tt.Texts())
	}
}

// TestNoteBarUntouched: a phone's bar of tabs is as it is without a
// notification over it: no shadow falls on it.
func TestNoteBarUntouched(t *testing.T) {
	mobileLooks(t, func(t *testing.T) {
		_, s, tt := newPhoneTest(t)
		s.navigate(env.Settings, "")
		settlePhone(tt)
		pass(tt, time.Second)
		bar, _ := tt.AccessByRole(ui.RoleTabList, i18n.T("页面"))
		line := func() (out []ui.Color) {
			img := tt.Image()
			for x := int(bar.Bounds.X) + 40; x < int(bar.Bounds.X+bar.Bounds.W)-40; x += 7 {
				p := img.RGBAAt(x, int(bar.Bounds.Y)+4)
				out = append(out, ui.Color{R: p.R, G: p.G, B: p.B, A: p.A})
			}
			return out
		}
		before := line()
		showNote(s, tt, failure("失败了"))
		pass(tt, time.Second)
		for i, p := range line() {
			if p != before[i] {
				t.Errorf("%d in, the bar is %v, was %v", 40+7*i, p, before[i])
			}
		}
	})
}
