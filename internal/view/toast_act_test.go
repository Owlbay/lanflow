package view

import (
	"image"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// live has tt, a sketched window, draw the frames that the window asks for as time
// goes by, and no others, as pass draws of its own in one that leaps.
func live(tt *ui.Tester) {
	delete(leaping, tt)
	tt.SetWindowHidden(false)
	tt.Frame()
}

// after has d go by once what was just done got its frame.
func after(tt *ui.Tester, d time.Duration) {
	tt.Frame()
	pass(tt, d)
}

// dragNote drags a finger from the middle of r by dx, dy, and leaves it there.
func dragNote(tt *ui.Tester, r ui.Rect, dx, dy float32) (x, y float32) {
	x, y = r.X+r.W/2, r.Y+r.H/2
	tt.FingerDown(x, y)
	for i := float32(1); i <= 6; i++ {
		tt.FingerMove(x+dx*i/6, y+dy*i/6)
		pass(tt, 16*time.Millisecond)
	}
	return x + dx, y + dy
}

// swiped is a phone with a failure and a deletion on it.
type swiped struct {
	tt            *ui.Tester
	del           *deletion
	retried, logs int
}

func openSwiped(t *testing.T) *swiped {
	t.Helper()
	_, s, tt := newPhoneSketch(t)
	live(tt)
	s.navigate(env.Subs, "")
	after(tt, time.Second)
	w := &swiped{tt: tt, del: deletionOf("A", nil)}
	n := failure("失败了")
	n.OnAction, n.OnSecond = func() { w.retried++ }, func() { w.logs++ }
	s.env.Undoable(w.del.Undo)
	showNote(s, tt, n)
	pass(tt, time.Second)
	return w
}

// TestNoteSwipeCanceled: a finger the system takes, as for a call, lets go of
// nothing: the notification goes back to where it was, and nothing is deleted.
func TestNoteSwipeCanceled(t *testing.T) {
	mobileLooks(t, func(t *testing.T) {
		for _, title := range []string{"已删除「A」", "失败了"} {
			for _, by := range [][2]float32{{60, 20}, {-120, 0}, {-20, 60}} {
				w := openSwiped(t)
				at, _ := w.tt.Find(title)
				dragNote(w.tt, at, by[0], by[1])
				// It goes the way it set out, and not across.
				got, _ := w.tt.Find(title)
				if x, y := got.X-at.X, got.Y-at.Y; near(x, 0) == near(y, 0) || near(x, 0) != (by[1] == 60) {
					t.Fatalf("%s, dragged by %v, is %v, %v from its place", title, by, x, y)
				}
				w.tt.FingerCancel()
				pass(w.tt, time.Second)
				if w.del.committed != 0 || !w.tt.HasText(title) {
					t.Fatalf("%s, dragged by %v, is let go of: committed %d, texts %q", title, by, w.del.committed, w.tt.Texts())
				}
				if got, _ := w.tt.Find(title); !near(got.X, at.X) || !near(got.Y, at.Y) {
					t.Errorf("%s stays at %v, was at %v", title, got, at)
				}
				// And can be swiped away after it.
				x, y := dragNote(w.tt, at, by[0], by[1])
				w.tt.FingerUp(x, y)
				pass(w.tt, time.Second)
				if w.tt.HasText(title) {
					t.Errorf("%s stays, swiped by %v after that", title, by)
				}
			}
		}
	})
}

// TestNoteSwipeFromButton: a notification is swiped away from its buttons as
// from anywhere on it, without what they do; a tap still does it.
func TestNoteSwipeFromButton(t *testing.T) {
	mobileLooks(t, func(t *testing.T) {
		for _, name := range []string{"重试", "日志", i18n.T("关闭"), i18n.T("撤销|删除")} {
			title := "失败了"
			if name == i18n.T("撤销|删除") {
				title = "已删除「A」"
			}
			for _, x := range []struct {
				dx, dy float32
				gone   bool
			}{{60, 0, true}, {-60, 0, true}, {120, 10, true}, {0, 60, true}, {20, 0, false}, {0, -60, false}} {
				w := openSwiped(t)
				at := button(t, w.tt, name)
				px, py := dragNote(w.tt, at, x.dx, x.dy)
				if moved := button(t, w.tt, name); x.gone && moved.X == at.X && moved.Y == at.Y {
					t.Errorf("%s: dragged by %v, %v it does not move", name, x.dx, x.dy)
				}
				w.tt.FingerUp(px, py)
				pass(w.tt, time.Second)
				if w.retried+w.logs+w.del.reverted != 0 {
					t.Errorf("%s: dragged by %v, %v it is clicked", name, x.dx, x.dy)
				}
				if gone := !w.tt.HasText(title); gone != x.gone {
					t.Errorf("%s: dragged by %v, %v: gone %v, want %v", name, x.dx, x.dy, gone, x.gone)
				}
			}
		}
		w := openSwiped(t)
		for _, name := range []string{"重试", i18n.T("撤销|删除")} {
			b := button(t, w.tt, name)
			w.tt.FingerDown(b.X+b.W/2, b.Y+b.H/2)
			w.tt.FingerMove(b.X+b.W/2+3, b.Y+b.H/2) // no finger is still
			pass(w.tt, 50*time.Millisecond)
			w.tt.FingerUp(b.X+b.W/2+3, b.Y+b.H/2)
			pass(w.tt, time.Second)
		}
		if w.retried != 1 || w.del.reverted != 1 {
			t.Errorf("tapped: retried %d times, taken back %d times", w.retried, w.del.reverted)
		}
	})
}

// TestNoteCoveredInHand: a notification that another one covers as a finger
// drags it is in its place once it shows again.
func TestNoteCoveredInHand(t *testing.T) {
	mobileLooks(t, func(t *testing.T) {
		for _, x := range []struct {
			name        string
			under, over env.Note
			after       time.Duration // until the one over it is gone by itself; 0 to close it
		}{
			{"a card", failure("在下面"), failure("在上面"), 0},
			{"a pill", env.Note{Level: env.Doing, Title: "在下面"}, env.Note{Title: "在上面"}, 4 * time.Second},
		} {
			for _, by := range [][2]float32{{100, 0}, {-100, 0}, {0, 60}, {20, 0}} {
				for _, covered := range []bool{true, false} {
					_, s, tt := newPhoneSketch(t)
					live(tt)
					s.navigate(env.Subs, "")
					after(tt, time.Second)
					showNote(s, tt, x.under)
					pass(tt, time.Second)
					was, _ := tt.Find("在下面")
					px, py := dragNote(tt, was, by[0], by[1])
					if covered {
						s.toast(x.over)
						after(tt, 300*time.Millisecond)
						if tt.HasText("在下面") {
							t.Fatalf("%s is not covered: %q", x.name, tt.Texts())
						}
					}
					tt.FingerUp(px, py)
					after(tt, time.Second)
					if covered && x.after == 0 {
						b := button(t, tt, i18n.T("关闭"))
						tt.FingerDown(b.X+b.W/2, b.Y+b.H/2)
						tt.FingerUp(b.X+b.W/2, b.Y+b.H/2)
					}
					after(tt, x.after+time.Second)
					now, ok := tt.Find("在下面")
					if stays := covered || by[0] == 20; ok != stays {
						t.Errorf("%s dragged by %v, covered %v: shows %v, want %v", x.name, by, covered, ok, stays)
					} else if ok && (!near(now.X, was.X) || !near(now.Y, was.Y)) {
						t.Errorf("%s dragged by %v, covered %v: it is at %v, was at %v", x.name, by, covered, now, was)
					}
				}
			}
		}
	})
}

// TestUndoTimeAnew: another deletion gives all of them their whole time, also
// after a while in which nothing had the window built.
func TestUndoTimeAnew(t *testing.T) {
	check := func(t *testing.T, s *Shell, tt *ui.Tester) {
		t.Helper()
		live(tt)
		s.navigate(env.Subs, "")
		after(tt, time.Second)
		a, b := deletionOf("A", nil), deletionOf("B", nil)
		s.env.Undoable(a.Undo)
		after(tt, time.Second)
		tt.Frame()
		pass(tt, 3*time.Second)
		s.env.Undoable(b.Undo)
		after(tt, 7900*time.Millisecond)
		if a.committed+b.committed != 0 {
			t.Errorf("committed %d and %d times before 8 s", a.committed, b.committed)
		}
		pass(tt, 200*time.Millisecond)
		if a.committed != 1 || b.committed != 1 {
			t.Errorf("after 8 s committed %d and %d times", a.committed, b.committed)
		}
	}
	_, s, tt := newSketch(t)
	check(t, s, tt)
	mobileLooks(t, func(t *testing.T) {
		_, s, tt := newPhoneSketch(t)
		check(t, s, tt)
	})
}

// tapNote taps the middle of r for d.
func tapNote(tt *ui.Tester, r ui.Rect, d time.Duration) {
	tt.FingerDown(r.X+r.W/2, r.Y+r.H/2)
	pass(tt, d)
	tt.FingerUp(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
}

// TestNoteTouched: a notification waits while a finger is on it, and its time
// goes on once that is up, whatever it was on and did.
func TestNoteTouched(t *testing.T) {
	const under, top, undo = "在下面", "在上面", "已删除「A」"
	text := func(name string) func(*testing.T, *ui.Tester) ui.Rect {
		return func(_ *testing.T, tt *ui.Tester) ui.Rect { r, _ := tt.Find(name); return r }
	}
	control := func(name string) func(*testing.T, *ui.Tester) ui.Rect {
		return func(t *testing.T, tt *ui.Tester) ui.Rect { return button(t, tt, name) }
	}
	more := i18n.Tf("另有 %d 条", 1)
	opens := map[string]func(t *testing.T) (*Shell, *ui.Tester){
		"phone":  func(t *testing.T) (*Shell, *ui.Tester) { _, s, tt := newPhoneSketch(t); return s, tt },
		"tablet": func(t *testing.T) (*Shell, *ui.Tester) { _, s, tt := newTabletSketch(t, 1180, 820); return s, tt },
	}
	mobileLooks(t, func(t *testing.T) {
		for form, open := range opens {
			for _, x := range []struct {
				name string
				at   func(*testing.T, *ui.Tester) ui.Rect
				do   func(*ui.Tester, ui.Rect)
			}{
				{"a tap on its text", text(top), func(tt *ui.Tester, r ui.Rect) { tapNote(tt, r, 20*time.Millisecond) }},
				{"a long one", text(top), func(tt *ui.Tester, r ui.Rect) { tapNote(tt, r, time.Second) }},
				{"one on what is under it", control(more), func(tt *ui.Tester, r ui.Rect) { tapNote(tt, r, 20*time.Millisecond) }},
				{"one on the deletion", text(undo), func(tt *ui.Tester, r ui.Rect) { tapNote(tt, r, 20*time.Millisecond) }},
				{"a short drag of its button", control("重试"), func(tt *ui.Tester, r ui.Rect) { x, y := dragNote(tt, r, 20, 0); tt.FingerUp(x, y); tt.Frame() }},
				{"one of the ×", control(i18n.T("关闭")), func(tt *ui.Tester, r ui.Rect) { x, y := dragNote(tt, r, -20, 0); tt.FingerUp(x, y); tt.Frame() }},
				{"one of 撤销", control(i18n.T("撤销|删除")), func(tt *ui.Tester, r ui.Rect) { x, y := dragNote(tt, r, 20, 0); tt.FingerUp(x, y); tt.Frame() }},
				{"one that the system took", control("重试"), func(tt *ui.Tester, r ui.Rect) { dragNote(tt, r, 60, 0); tt.FingerCancel(); tt.Frame() }},
			} {
				s, tt := open(t)
				live(tt)
				s.openMessages = func() {}
				s.navigate(env.Subs, "")
				after(tt, time.Second)
				d := deletionOf("A", nil)
				s.toast(failure(under))
				s.toast(failure(top))
				s.env.Undoable(d.Undo)
				after(tt, time.Second)
				x.do(tt, x.at(t, tt))
				pass(tt, 6*time.Second)
				if d.committed != 0 || !tt.HasText(top) {
					t.Errorf("%s, after %s: over before its time", form, x.name)
				}
				pass(tt, 4*time.Second)
				if d.committed != 1 || tt.HasText(top) || !tt.HasText(under) {
					t.Errorf("%s, after %s: committed %d, the card shows %v, the one under it %v", form, x.name, d.committed, tt.HasText(top), tt.HasText(under))
				}
				pass(tt, 11*time.Second)
				if tt.HasText(under) {
					t.Errorf("%s, after %s: the one under it stays", form, x.name)
				}
			}

			// With the finger on it, resting or having dragged it, it waits.
			for _, dx := range []float32{0, 60} {
				s, tt := open(t)
				live(tt)
				s.navigate(env.Subs, "")
				d := deletionOf("A", nil)
				s.toast(failure(top))
				s.env.Undoable(d.Undo)
				after(tt, time.Second)
				dragNote(tt, button(t, tt, "重试"), dx, 0)
				pass(tt, time.Minute)
				if d.committed != 0 || !tt.HasText(top) {
					t.Errorf("%s: with a finger on it, dragged by %v, it goes", form, dx)
				}
			}
		}
	})
}

// TestNoteAfterDetails: the card under the one whose details were read goes in
// its time as well.
func TestNoteAfterDetails(t *testing.T) {
	mobileLooks(t, func(t *testing.T) {
		_, s, tt := newPhoneSketch(t)
		live(tt)
		s.navigate(env.Subs, "")
		after(tt, time.Second)
		s.toast(failure("在下面"))
		s.toast(env.Note{Level: env.Attention, Title: "在上面", Detail: "说明。", Raw: "原文"})
		after(tt, time.Second)
		tapNote(tt, button(t, tt, i18n.T("查看详情")), 20*time.Millisecond)
		pass(tt, time.Second)
		if !strings.Contains(strings.Join(tt.Texts(), ""), "原文") {
			t.Fatalf("no details: %q", tt.Texts())
		}
		card := noteOf(t, tt, "在下面").box
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleButton && a.Name == i18n.T("关闭") && !holds(card, a.Bounds) {
				tapNote(tt, a.Bounds, 20*time.Millisecond)
				break
			}
		}
		if s.detailOpen {
			t.Fatal("the details stay open")
		}
		after(tt, 12*time.Second)
		if tt.HasText("在下面") || tt.HasText("在上面") {
			t.Errorf("it stays: %q", tt.Texts())
		}
	})
}

// TestNoteHeldByKeys: the pointer on it and the keyboard's focus in it have a
// notification wait, on a tablet too; what a click left the focus on does not.
func TestNoteHeldByKeys(t *testing.T) {
	more := i18n.Tf("另有 %d 条", 1)
	away := func(tt *ui.Tester) { tt.Move(600, 60) }
	click := func(tt *ui.Tester) {
		b := button(t, tt, more)
		tt.ClickAt(b.X+b.W/2, b.Y+b.H/2)
	}
	tab := func(name string) func(*ui.Tester) {
		return func(tt *ui.Tester) {
			for range 40 {
				tt.Key(0, ui.KeyTab)
				if a, _ := focused(tt); a.Name == name {
					return
				}
			}
			t.Fatalf("Tab does not come to %q", name)
		}
	}
	for _, x := range []struct {
		name string
		do   func(*ui.Tester)
		held bool
	}{
		{"a click", func(tt *ui.Tester) { click(tt); away(tt) }, false},
		{"a click, with the pointer still there", click, true},
		{"F6", func(tt *ui.Tester) { tt.Key(0, ui.KeyF6) }, true},
		{"F6 after a click", func(tt *ui.Tester) { click(tt); away(tt); tt.Key(0, ui.KeyF6) }, true},
		{"F6 and back", func(tt *ui.Tester) { tt.Key(0, ui.KeyF6); tt.Frame(); tt.Key(0, ui.KeyF6) }, false},
		{"F6 and Tab", func(tt *ui.Tester) { tt.Key(0, ui.KeyF6); tt.Key(0, ui.KeyTab) }, true},
		{"Tab to what is under it", tab(more), true},
		{"Tab to its button", tab("日志"), true},
		{"Tab, and a click on the page", func(tt *ui.Tester) { tab("日志")(tt); after(tt, time.Second); tt.ClickAt(600, 60) }, false},
	} {
		for _, open := range []func() (*Shell, *ui.Tester){
			func() (*Shell, *ui.Tester) { _, s, tt := newSketch(t); return s, tt },
			func() (*Shell, *ui.Tester) { _, s, tt := newTabletSketch(t, 1180, 820); return s, tt },
		} {
			s, tt := open()
			live(tt)
			s.openMessages = func() {}
			s.navigate(env.Subs, "")
			after(tt, time.Second)
			s.toast(failure("在下面"))
			s.toast(failure("在上面"))
			after(tt, time.Second)
			x.do(tt)
			after(tt, 30*time.Second)
			if got := tt.HasText("在上面"); got != x.held {
				t.Errorf("%s, mobile %v: after 30 s it shows %v, want %v", x.name, s.opts.Mobile, got, x.held)
			}
		}
	}
}

// TestNoteBackKey: Escape, which is a phone's way back too, is the page's after a
// finger left the focus on a notification.
func TestNoteBackKey(t *testing.T) {
	w := openSwiped(t)
	x, y := dragNote(w.tt, button(t, w.tt, "重试"), 20, 0)
	w.tt.FingerUp(x, y)
	after(w.tt, time.Second)
	w.tt.Key(0, ui.KeyEscape)
	after(w.tt, time.Second)
	if !w.tt.HasText("失败了") {
		t.Error("the way back closes it")
	}
}

// TestNoteDoubleClick: the second click on a card's button is not one on the
// card that came from under it, which nobody has read; later ones are.
func TestNoteDoubleClick(t *testing.T) {
	for _, name := range []string{"重试", i18n.T("关闭")} {
		for _, wait := range []time.Duration{0, 50, 100, 200, 400, 700} {
			wait *= time.Millisecond
			_, s, tt := newSketch(t)
			live(tt)
			under, top := failure("一"), failure("二")
			var did []string
			for _, n := range []*env.Note{&under, &top} {
				n.OnAction = func() { did = append(did, n.Title) }
			}
			showNote(s, tt, under)
			showNote(s, tt, top)
			pass(tt, time.Second)
			b := button(t, tt, name)
			tt.ClickAt(b.X+b.W/2, b.Y+b.H/2)
			pass(tt, wait)
			tt.ClickAt(b.X+b.W/2, b.Y+b.H/2)
			pass(tt, 300*time.Millisecond)
			if through, want := !tt.HasText("一"), wait > 500*time.Millisecond; through != want {
				t.Errorf("%s clicked again after %v: the card under it goes %v, want %v", name, wait, through, want)
			}
			if slices.Contains(did, "一") != (wait > 500*time.Millisecond && name == "重试") {
				t.Errorf("%s clicked again after %v: did %q", name, wait, did)
			}
		}
	}
}

func restarting() app.Notice { return app.NewNotice(app.EvConnRestarting, "正在重新连接", "") }

func over(n app.Notice) app.Notice { n.Resolved = true; return n }

// TestNoteDoneInPlace: the service says that what went on is over before it says
// what came of it, which takes its place all the same; without that it goes.
func TestNoteDoneInPlace(t *testing.T) {
	recovered := app.NewNotice(app.EvConnRecovered, "连接中断过，已自动恢复", "")
	for _, apart := range []time.Duration{0, 100 * time.Millisecond} {
		api, s, tt := newSketch(t)
		live(tt)
		s.navigate(env.Logs, "") // 概览 says that it is restarting
		after(tt, time.Second)
		api.PushNotice(restarting())
		after(tt, time.Second)
		at, id := noteOf(t, tt, "正在重新连接").box, s.notes.pills[0].id
		api.PushNotice(over(restarting()))
		if apart > 0 {
			after(tt, apart)
		}
		api.PushNotice(recovered)
		tt.Frame()
		for range 10 {
			pass(tt, 16*time.Millisecond)
			if got := noteOf(t, tt, recovered.Title).box; !near(got.X, at.X) || !near(got.Y, at.Y) {
				t.Fatalf("%v apart: it came in anew at %v, was at %v", apart, got, at)
			}
		}
		if len(s.notes.pills) != 1 || s.notes.pills[0].id != id {
			t.Errorf("%v apart: another notification took its place", apart)
		}
		pass(tt, 4*time.Second)
		if tt.HasText(recovered.Title) {
			t.Errorf("%v apart: it stays: %q", apart, tt.Texts())
		}
	}
	api, s, tt := newSketch(t)
	live(tt)
	s.navigate(env.Logs, "")
	after(tt, time.Second)
	api.PushNotice(restarting())
	after(tt, time.Second)
	api.PushNotice(over(restarting()))
	after(tt, time.Second)
	if tt.HasText("正在重新连接") {
		t.Errorf("over, it stays: %q", tt.Texts())
	}
}

// TestNoteServiceGone: what went on in a service process that ended is over with
// it. What the window itself does goes on, and a failure stays to be read.
func TestNoteServiceGone(t *testing.T) {
	for _, ev := range []app.EventID{app.EvConnRestarting, app.EvPortWait} {
		api, s, tt := newSketch(t)
		live(tt)
		after(tt, time.Second)
		api.PushNotice(app.NewNotice(ev, "正在做", ""))
		after(tt, time.Second)
		s.toast(env.Note{Level: env.Doing, Title: "窗口在做"})
		after(tt, time.Second)
		s.ServiceConnection(false)
		after(tt, 2*time.Second)
		s.ServiceConnection(true)
		after(tt, time.Minute)
		if len(s.notes.pills) != 1 || s.notes.pills[0].Title != "窗口在做" {
			t.Errorf("%s: a minute after the service came back there is still %q", ev, tt.Texts())
		}
	}
}

// TestUndoWindowBehind: a deletion is final when it says, though the pointer or
// the focus was on it as the user went to another window.
func TestUndoWindowBehind(t *testing.T) {
	for _, on := range []string{"nothing", "focus", "pointer"} {
		_, s, tt := newSketch(t)
		live(tt)
		s.navigate(env.Subs, "")
		d := deletionOf("A", nil)
		s.env.Undoable(d.Undo)
		after(tt, time.Second)
		switch on {
		case "focus":
			tt.Key(0, ui.KeyF6)
		case "pointer":
			b := noteOf(t, tt, "已删除「A」").box
			tt.Move(b.X+b.W/2, b.Y+b.H/2)
		}
		pass(tt, time.Minute)
		if want := on == "nothing"; (d.committed == 1) != want {
			t.Errorf("%s on it: committed %d", on, d.committed)
			continue
		} else if want {
			continue
		}
		tt.SetWindowActive(false)
		tt.SetFocused(false)
		pass(tt, 5*time.Second)
		if d.committed != 0 {
			t.Errorf("%s on it: committed before its time", on)
		}
		pass(tt, 4*time.Second)
		if d.committed != 1 {
			t.Errorf("%s on it, and the window behind: committed %d", on, d.committed)
		}
	}
}

// TestNoteSeconds: where less motion is asked for, the seconds left go down by
// themselves, on a page where nothing else happens; a pause stops them.
func TestNoteSeconds(t *testing.T) {
	seconds := func(tt *ui.Tester, title string) string {
		in := noteOf(t, tt, title).box
		for _, e := range layoutOf(tt) {
			if _, err := strconv.Atoi(e.text); err == nil && e.box.X >= in.X && e.box.Y >= in.Y && e.box.X < in.X+in.W && e.box.Y < in.Y+in.H {
				return e.text
			}
		}
		return ""
	}
	for _, p := range []env.Page{env.Rules, env.Logs} {
		_, s, tt := newSketch(t)
		live(tt)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		s.navigate(p, "")
		after(tt, 3*time.Second)
		s.env.Undoable(deletionOf("A", nil).Undo)
		after(tt, 500*time.Millisecond)
		for want := 8; want > 0; want-- {
			if got := seconds(tt, "已删除「A」"); got != strconv.Itoa(want) {
				t.Errorf("%s: %q left, want %d", p, got, want)
			}
			if want == 4 {
				tt.Key(0, ui.KeyF6)
				pass(tt, 10*time.Second)
				if got := seconds(tt, "已删除「A」"); got != "4" {
					t.Errorf("%s: %q left with the focus in it, want 4", p, got)
				}
				tt.Key(0, ui.KeyF6)
			}
			pass(tt, time.Second)
		}
		if tt.HasText("已删除「A」") {
			t.Errorf("%s: it stays", p)
		}
	}

	// A question's time runs whatever the pointer does.
	_, s, tt := newSketch(t)
	live(tt)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	s.navigate(env.Rules, "")
	after(tt, 3*time.Second)
	ends := tt.Now().Add(20 * time.Second)
	s.toast(env.Note{Level: env.Ask, Title: "可以吗", Left: func() (time.Duration, time.Duration) {
		return ends.Sub(tt.Now()), 20 * time.Second
	}})
	after(tt, 500*time.Millisecond)
	for want := 20; want > 15; want-- {
		if got := seconds(tt, "可以吗"); got != strconv.Itoa(want) {
			t.Errorf("a question: %q left, want %d", got, want)
		}
		pass(tt, time.Second)
	}
}

// TestNoteFocusShows: the notification that F6 goes to has a ring as whatever
// has the keyboard's focus, and says what it is.
func TestNoteFocusShows(t *testing.T) {
	for _, x := range []struct {
		note env.Note
		name string
	}{{failure("失败了"), "失败，失败了，说明。"}, {env.Note{Title: "好了"}, "完成，好了"}} {
		_, s, tt := newTest(t)
		s.navigate(env.Subs, "")
		showNote(s, tt, x.note)
		pass(tt, 300*time.Millisecond)
		before := copied(tt.Image())
		tt.Key(0, ui.KeyF6)
		pass(tt, 300*time.Millisecond)
		if a, _ := focused(tt); a.Name != x.name {
			t.Errorf("F6 goes to %q, want %q", a.Name, x.name)
		}
		b := noteOf(t, tt, x.note.Title).box
		n, box := differ(before, tt.Image(), nil)
		ringed := image.Rect(int(b.X), int(b.Y), int(b.X+b.W), int(b.Y+b.H))
		if n == 0 || !ringed.In(box) || box.Dx() > int(b.W)+14 || box.Dy() > int(b.H)+14 {
			t.Errorf("F6 changes %d pixels in %v, want a ring around %v", n, box, b)
		}
		tt.Key(0, ui.KeyF6)
		pass(tt, 300*time.Millisecond)
		if n, box := differ(before, tt.Image(), nil); n != 0 {
			t.Errorf("back, %d pixels in %v are still other ones", n, box)
		}
	}
}

func copied(m *image.RGBA) *image.RGBA {
	c := *m
	c.Pix = slices.Clone(m.Pix)
	return &c
}
