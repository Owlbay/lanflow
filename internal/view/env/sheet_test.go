package env_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

const sheetW, sheetH = 390, 844

// sheetTest is a window of a button that opens a dialog with a field and a
// long list.
type sheetTest struct {
	tt      *ui.Tester
	open    bool
	url     string
	err     string
	shown   string
	rows    int
	unsaved bool
	busy    bool
	old     bool // the buttons are the footer's
	saved   int
	button  ui.Handle
	focus   bool // whether the button has the focus
}

func newSheetTest(form env.Form, w, h int, o ui.TesterOptions) *sheetTest {
	s := &sheetTest{rows: 3}
	s.tt = ui.NewTesterWith(envtest.Themed(form, func(c *ui.Context) {
		ui.Column(c).Fill().Padding(100, 20).Children(func() {
			if env.Button(c, env.Btn{Kind: env.Primary, Label: "打开"}).Bind(&s.button).Clicked() {
				s.open = true
			}
			s.focus = s.button.Focused(c)
		})
		opt, footer := env.DialogOptions{Title: "导入订阅", Unsaved: s.unsaved}, func() {
			if env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: "关闭"}).Clicked() {
				s.open = false
			}
		}
		if !s.old {
			opt.OK, footer = &env.Btn{Label: "导入", Busy: s.busy, OnClick: func() { s.saved++; s.open = false }}, nil
		}
		env.Dialog(c, &s.open, opt, func() {
			if s.old {
				env.DialogFields(c, 12, func() { s.fields(c) })
			} else {
				s.fields(c)
			}
		}, footer)
	}), w, h, o)
	return s
}

func (s *sheetTest) fields(c *ui.Context) {
	env.Input(c, &s.url, "").Label("订阅链接")
	for i := range s.rows {
		env.Text(c, env.TextBody, fmt.Sprintf("第 %d 行", i+1))
	}
	env.DialogError(c, s.err, &s.shown)
}

// show opens the dialog by its button and waits until it is in place.
func (s *sheetTest) show(t *testing.T) {
	t.Helper()
	s.tt.Frame()
	if err := s.tt.Click("打开"); err != nil {
		t.Fatal(err)
	}
	s.settle()
	if !s.open {
		t.Fatal("the button does not open the dialog")
	}
}

func (s *sheetTest) settle() {
	s.tt.Frame()
	for range 20 {
		s.tt.Advance(50 * time.Millisecond)
	}
	s.tt.Frame() // it moves in frames that only paint
}

func (s *sheetTest) panel(t *testing.T) ui.Rect {
	t.Helper()
	a, ok := s.tt.AccessByRole(ui.RoleDialog, "导入订阅")
	if !ok {
		t.Fatalf("no dialog: %q", s.tt.Texts())
	}
	return a.Bounds
}

// pull drags a finger from (x, y) by dy in steps each taking d, and lifts it.
func (s *sheetTest) pull(x, y, dy float32, steps int, d time.Duration) {
	s.tt.FingerDown(x, y)
	for i := range steps {
		s.tt.Advance(d)
		s.tt.FingerMove(x, y+dy*float32(i+1)/float32(steps))
	}
	if d >= 16*time.Millisecond {
		s.tt.Advance(200 * time.Millisecond) // it rests before it lifts
	}
	s.tt.FingerUp(x, y+dy)
	s.tt.Frame()
}

// near reports whether a sheet at a has come to rest at b.
func near(a, b ui.Rect) bool { return a.X == b.X && a.W == b.W && max(a.Y-b.Y, b.Y-a.Y) < 0.1 }

func TestSheetDrag(t *testing.T) {
	const slow, fast = 40 * time.Millisecond, 8 * time.Millisecond
	for _, tc := range []struct {
		name   string
		dy     float32
		steps  int
		step   time.Duration
		closed bool
	}{
		{"95 slowly", 95, 10, slow, true},
		{"40 slowly", 40, 8, slow, false},
		{"40 fast", 40, 4, fast, true},
		{"20 fast", 20, 2, fast, false},
		{"up", -60, 6, slow, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newSheetTest(env.FormPhone, sheetW, sheetH, ui.TesterOptions{})
			s.show(t)
			at := s.panel(t)
			if at.X != 0 || at.W != sheetW || at.Y+at.H != sheetH {
				t.Fatalf("the sheet is at %+v", at)
			}
			s.pull(sheetW/2, at.Y+12, tc.dy, tc.steps, tc.step)
			s.settle()
			if s.open == tc.closed {
				t.Fatalf("open %v", s.open)
			}
			if s.open {
				if got := s.panel(t); !near(got, at) {
					t.Errorf("it is at %+v, not back at %+v", got, at)
				}
			}
		})
	}

	t.Run("follows the finger", func(t *testing.T) {
		felt := catchHaptics(t)
		s := newSheetTest(env.FormPhone, sheetW, sheetH, ui.TesterOptions{})
		s.show(t)
		*felt = nil
		at := s.panel(t)
		x, y := float32(sheetW/2), at.Y+12
		s.tt.FingerDown(x, y)
		for _, dy := range []float32{20, 60, 95, 80, 100, 130} {
			s.tt.FingerMove(x, y+dy)
			s.tt.Frame()
			if got := s.panel(t).Y - at.Y; got < dy-1 || got > dy+1 {
				t.Errorf("the finger is %v down, the sheet %v", dy, got)
			}
		}
		if !slices.Equal(*felt, []env.HapticKind{env.HapticSelect}) {
			t.Errorf("felt %v past the line, want one tick", *felt)
		}
		s.tt.FingerCancel() // a call comes in
		s.settle()
		if !s.open || !near(s.panel(t), at) {
			t.Errorf("a pull the system ended: open %v at %+v", s.open, s.panel(t))
		}
	})

	t.Run("the content scrolls", func(t *testing.T) {
		s := newSheetTest(env.FormPhone, sheetW, sheetH, ui.TesterOptions{})
		s.rows = 80
		s.show(t)
		at := s.panel(t)
		if at.Y < 0 || at.Y > 60 {
			t.Fatalf("a long sheet is at %+v", at)
		}
		row := func() float32 {
			r, ok := s.tt.Find("第 5 行")
			if !ok {
				t.Fatal("no row 5")
			}
			return r.Y
		}
		y := row()
		s.pull(sheetW/2, 500, -300, 10, 16*time.Millisecond)
		s.settle()
		if row() >= y-150 {
			t.Errorf("the content did not scroll: %v to %v", y, row())
		}
		for range 3 { // back to the top, and on
			s.pull(sheetW/2, 300, 400, 6, fast)
			s.settle()
		}
		if !s.open || !near(s.panel(t), at) {
			t.Fatalf("scrolling moved the sheet: open %v", s.open)
		}
		if row() != y {
			t.Errorf("the content is not back at its top: %v, want %v", row(), y)
		}
	})

	t.Run("unsaved changes", func(t *testing.T) {
		s := newSheetTest(env.FormPhone, sheetW, sheetH, ui.TesterOptions{})
		s.unsaved = true
		s.show(t)
		at := s.panel(t)
		asked := func(what string) {
			t.Helper()
			s.settle()
			if !s.open || !s.tt.HasText("放弃修改？") {
				t.Fatalf("%s: open %v, texts %q", what, s.open, s.tt.Texts())
			}
		}
		s.pull(sheetW/2, at.Y+12, 150, 10, slow)
		asked("pulled down")
		s.tt.Key(0, ui.KeyEnter) // 取消 has the focus
		s.settle()
		if !s.open || s.tt.HasText("放弃修改？") || !near(s.panel(t), at) {
			t.Fatalf("取消 does not go back to the sheet: open %v, texts %q", s.open, s.tt.Texts())
		}
		s.tt.ClickAt(sheetW/2, 40)
		asked("a tap outside")
		s.tt.Key(0, ui.KeyEscape)
		s.settle()
		if !s.open || s.tt.HasText("放弃修改？") {
			t.Fatal("Escape does not close the question alone")
		}
		s.tt.Key(0, ui.KeyEscape)
		asked("Escape")
		if err := s.tt.Click("放弃"); err != nil {
			t.Fatal(err)
		}
		s.settle()
		if s.open || s.tt.HasText("放弃修改？") {
			t.Fatal("放弃 does not close the sheet")
		}
	})

	t.Run("busy", func(t *testing.T) {
		s := newSheetTest(env.FormPhone, sheetW, sheetH, ui.TesterOptions{})
		s.show(t)
		at := s.panel(t)
		s.busy = true
		s.pull(sheetW/2, at.Y+12, 150, 10, slow)
		s.settle()
		s.tt.ClickAt(sheetW/2, 40)
		s.settle()
		if !s.open || !near(s.panel(t), at) {
			t.Fatal("a busy sheet goes")
		}
	})
}

// top is where the sheet starts in what the window shows, which has it
// while it closes too: sheetH once it is out of sight.
func (s *sheetTest) top() int {
	img := s.tt.Image()
	card := img.Bounds().Dy() / sheetH // pixels a point
	for y := range sheetH {
		if r, g, b, _ := img.At(sheetW/2*card, y*card).RGBA(); r == 0xffff && g == 0xffff && b == 0xffff {
			return y
		}
	}
	return sheetH
}

// TestSheetInterrupted: a sheet that closes while it opens or under a finger,
// or opens again while it closes, goes on from where it is.
func TestSheetInterrupted(t *testing.T) {
	const frame = 20 * time.Millisecond
	click := func(name string) func(*testing.T, *sheetTest) {
		return func(t *testing.T, s *sheetTest) {
			if err := s.tt.Click(name); err != nil {
				t.Fatal(err)
			}
		}
	}
	flick := func(t *testing.T, s *sheetTest) {
		s.pull(sheetW/2, s.panel(t).Y+12, 40, 4, 8*time.Millisecond)
	}
	// frames returns where the sheet is in n frames.
	frames := func(s *sheetTest, n int) (tops []int) {
		for range n {
			s.tt.Advance(frame)
			tops = append(tops, s.top())
		}
		return tops
	}
	for _, tc := range []struct {
		name    string
		opening int // frames
		close   func(*testing.T, *sheetTest)
		closing int // frames
	}{
		{"取消", 50, click("取消"), 4},
		{"取消, just open", 5, click("取消"), 2},
		{"Escape, just open", 5, func(_ *testing.T, s *sheetTest) { s.tt.Key(0, ui.KeyEscape) }, 2},
		{"a tap outside, just open", 3, func(_ *testing.T, s *sheetTest) { s.tt.ClickAt(sheetW/2, 10) }, 1},
		{"the page, just open", 5, func(_ *testing.T, s *sheetTest) { s.open = false; s.tt.Frame() }, 2},
		{"a flick", 50, flick, 1},
		{"nearly gone", 50, click("取消"), 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newSheetTest(env.FormPhone, sheetW, sheetH, ui.TesterOptions{})
			s.tt.Frame()
			click("打开")(t, s)
			up := append([]int{s.top()}, frames(s, tc.opening)...)
			if up[0] != sheetH || up[1] <= up[2] || !slices.IsSortedFunc(up, func(a, b int) int { return b - a }) {
				t.Errorf("it opened at %v", up)
			}
			at := up[tc.opening]
			tc.close(t, s)
			if s.open {
				t.Fatal("it does not close")
			}
			down := append([]int{s.top()}, frames(s, tc.closing)...)
			// It moves 25 points a frame at most as it turns around, and 60 as
			// it goes.
			if down[0] < at-25 || down[0] > at+60 || down[tc.closing] >= sheetH || !slices.IsSorted(down) {
				t.Errorf("open at %d, it closed at %v", at, down)
			}
			at = down[tc.closing]
			click("打开")(t, s)
			again := append([]int{s.top()}, frames(s, 10)...)
			if again[0] < at-1 || again[0] > at+25 || again[2] >= at || !slices.IsSortedFunc(again, func(a, b int) int { return b - a }) {
				t.Errorf("closing at %d, it opened again at %v", at, again)
			}
			s.settle()
			if p := s.panel(t); p.Y+p.H != sheetH || p.Y > float32(again[10]) {
				t.Errorf("it comes to rest at %+v", p)
			}
		})
	}
}

// TestDialogPlaces: a dialog with a form is a sheet on a phone alone, with
// its buttons in the title bar, and it is in the middle elsewhere.
func TestDialogPlaces(t *testing.T) {
	for _, tc := range []struct {
		form  env.Form
		w, h  int
		sheet bool
	}{{env.FormDesktop, 1000, 700, false}, {env.FormTablet, 820, 1180, false}, {env.FormPhone, sheetW, sheetH, true}} {
		for _, old := range []bool{false, true} {
			s := newSheetTest(tc.form, tc.w, tc.h, ui.TesterOptions{})
			s.old = old
			s.show(t)
			at := s.panel(t)
			if middle := at.Y+at.H/2 == float32(tc.h)/2; middle == tc.sheet {
				t.Errorf("form %v: at %+v", tc.form, at)
			}
			if old {
				continue
			}
			ok, _ := s.tt.AccessByRole(ui.RoleButton, "导入")
			no, _ := s.tt.AccessByRole(ui.RoleButton, "取消")
			head, _ := s.tt.AccessByRole(ui.RoleHeading, "导入订阅")
			title := head.Bounds
			if no.Bounds.X >= ok.Bounds.X {
				t.Errorf("form %v: 取消 at %+v, 导入 at %+v", tc.form, no.Bounds, ok.Bounds)
			}
			if inTitle := ok.Bounds.Y < title.Y+title.H; inTitle != tc.sheet {
				t.Errorf("form %v: 导入 at %+v, the title at %+v", tc.form, ok.Bounds, title)
			}
			if tc.sheet {
				if mid := title.X + title.W/2; mid < sheetW/2-1 || mid > sheetW/2+1 {
					t.Errorf("the title is at %+v", title)
				}
			}
			if err := s.tt.Click("导入"); err != nil || s.saved != 1 {
				t.Errorf("form %v: 导入: %v, %d times", tc.form, err, s.saved)
			}
		}
	}
}

// TestDialogFocus: the focus goes to a dialog's first field, and back to the
// button that opened it.
func TestDialogFocus(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormPhone} {
		s := newSheetTest(form, sheetW, sheetH, ui.TesterOptions{})
		s.tt.Frame()
		s.tt.Key(0, ui.KeyTab)
		s.tt.Key(0, ui.KeyEnter)
		s.settle()
		if !s.open || s.focus {
			t.Fatalf("form %v: open %v, the button has the focus: %v", form, s.open, s.focus)
		}
		s.tt.Key(0, ui.KeyEscape)
		s.settle()
		if s.open || !s.focus {
			t.Errorf("form %v: open %v, the button has the focus back: %v", form, s.open, s.focus)
		}
	}
}

func overlap(a, b ui.Rect) bool {
	return a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H
}

// TestSheetTitle: the title and the buttons beside it show in full, apart
// from one another, whatever the title, the width and the size of the text.
func TestSheetTitle(t *testing.T) {
	texts := map[string][3]string{
		"zh": {"导入订阅", "取消", "导入"},
		"en": {"Import Subscription", "Cancel", "Import"},
		"xl": {"Import a subscription from the clipboard", "Cancel", "Import"},
	}
	for _, lang := range []string{"zh", "en", "xl"} {
		for _, w := range []int{320, 390} {
			for _, scale := range []float32{1, 1.5, 2} {
				t.Run(fmt.Sprintf("%s/%d/%v", lang, w, scale), func(t *testing.T) {
					if lang != "zh" {
						i18n.SetLang(i18n.EN)
					}
					t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
					x := texts[lang]
					open := true
					tt := ui.NewTesterWith(envtest.Themed(env.FormPhone, func(c *ui.Context) {
						env.Dialog(c, &open, env.DialogOptions{Title: x[0], OK: &env.Btn{Label: x[2]}}, func() {
							env.Text(c, env.TextBody, "·")
						}, nil)
					}), w, sheetH, ui.TesterOptions{Preferences: ui.Preferences{TextScale: scale}})
					tt.Frame()
					tt.Advance(time.Second)
					tt.Frame()
					title, _ := tt.AccessByRole(ui.RoleHeading, x[0])
					no, _ := tt.AccessByRole(ui.RoleButton, x[1])
					yes, _ := tt.AccessByRole(ui.RoleButton, x[2])
					parts := []ui.Rect{title.Bounds, no.Bounds, yes.Bounds}
					for i, a := range parts {
						if a.W <= 0 || a.X < 20 || a.X+a.W > float32(w)-19.9 {
							t.Errorf("part %d is at %+v", i, a)
						}
						for j, b := range parts[:i] {
							if overlap(a, b) {
								t.Errorf("part %d at %+v is over part %d at %+v", i, a, j, b)
							}
						}
					}
					if lang == "zh" && scale == 1 && title.Bounds.Y > no.Bounds.Y+no.Bounds.H {
						t.Errorf("a short title at %+v is not between the buttons", title.Bounds)
					}
				})
			}
		}
	}
}

// TestTextScaleDialogs: with text twice as large and the keyboard up, what
// confirms a sheet stays in sight, inside it and apart from 取消 and the title.
func TestTextScaleDialogs(t *testing.T) {
	const keyboard = 336
	for _, old := range []bool{false, true} {
		for _, rows := range []int{1, 40} {
			t.Run(fmt.Sprintf("old=%v/%d", old, rows), func(t *testing.T) {
				s := newSheetTest(env.FormPhone, sheetW, sheetH, ui.TesterOptions{Preferences: ui.Preferences{TextScale: 2}})
				s.old, s.rows = old, rows
				s.tt.SetInsets(62, 0, keyboard, 0)
				s.show(t)
				at := s.panel(t)
				if at.Y < 62 || at.Y+at.H > sheetH-keyboard+0.01 {
					t.Errorf("the sheet is at %+v", at)
				}
				labels := []string{"取消", "导入"}
				if old {
					labels = []string{"关闭"}
				}
				head, _ := s.tt.AccessByRole(ui.RoleHeading, "导入订阅")
				last := head.Bounds
				if last.W <= 0 || last.Y < at.Y || last.Y+last.H > at.Y+at.H {
					t.Errorf("the title is at %+v", last)
				}
				for _, l := range labels {
					a, ok := s.tt.AccessByRole(ui.RoleButton, l)
					b := a.Bounds
					if !ok || b.X < at.X || b.X+b.W > at.X+at.W || b.Y < at.Y || b.Y+b.H > at.Y+at.H || b.H < env.TouchSize-0.01 {
						t.Errorf("%s at %+v in %+v (%v)", l, b, at, ok)
					}
					if overlap(b, last) || overlap(b, head.Bounds) {
						t.Errorf("%s at %+v over %+v or the title at %+v", l, b, last, head.Bounds)
					}
					last = b
				}
				// A new error comes into sight.
				s.err = "无法下载：链接返回的不是配置"
				s.settle()
				if r, ok := s.tt.Find(s.err); !ok || r.Y < at.Y || r.Y+r.H > sheetH-keyboard {
					t.Errorf("the error is at %+v (%v)", r, ok)
				}
			})
		}
	}
}

// TestDialogReduceMotion: with less motion a dialog and a sheet are in place
// from their first frame.
func TestDialogReduceMotion(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormPhone} {
		for _, still := range []bool{true, false} {
			s := newSheetTest(form, sheetW, sheetH, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: still}})
			s.tt.Frame()
			s.open = true
			s.tt.Frame()
			s.tt.Advance(16 * time.Millisecond)
			first := s.panel(t)
			s.settle()
			if last := s.panel(t); (first == last) != still {
				t.Errorf("form %v, less motion %v: from %+v to %+v", form, still, first, last)
			}
		}
	}
}

// TestAlert: a confirmation is in the middle everywhere, and Enter is 取消.
func TestAlert(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		open, ran := true, false
		tt := ui.NewTesterWith(envtest.Themed(form, func(c *ui.Context) {
			ran = env.Alert(c, &open, env.AlertOptions{Title: "重置设置？", Body: strings.Repeat("设置会恢复为默认值。", 3), OK: "重置", Danger: true}) || ran
		}), sheetW, sheetH, ui.TesterOptions{})
		tt.Frame()
		tt.Advance(time.Second)
		a, ok := tt.AccessByRole(ui.RoleAlertDialog, "重置设置？")
		if mid := a.Bounds.Y + a.Bounds.H/2; !ok || mid != sheetH/2 || a.Bounds.X < 20 {
			t.Errorf("form %v: at %+v (%v)", form, a.Bounds, ok)
		}
		if no, _ := tt.AccessByRole(ui.RoleButton, "取消"); !no.Focused {
			t.Errorf("form %v: 取消 does not have the focus", form)
		}
		tt.Key(0, ui.KeyEnter)
		tt.Advance(time.Second)
		if open || ran {
			t.Errorf("form %v: Enter: open %v, ran %v", form, open, ran)
		}
		open = true
		tt.Frame()
		tt.Advance(time.Second)
		if err := tt.Click("重置"); err != nil || open || !ran {
			t.Errorf("form %v: 重置: %v, open %v, ran %v", form, err, open, ran)
		}
	}
}

// TestBackShortcutStaysArmedOnModalClose verifies that env.BackShortcut
// suppresses back while a modal is open, ignores active=false, and remains
// registered in the runtime shortcut table on the very frame a modal closes
// so Android predictive back never drops to the launcher.
func TestBackShortcutStaysArmedOnModalClose(t *testing.T) {
	open, active := false, true
	builds, backs, handledBuild := 0, 0, -1
	tt := ui.NewTesterWith(envtest.Themed(env.FormPhone, func(c *ui.Context) {
		builds++
		env.Modal(c, &open, func() {
			if env.Button(c, env.Btn{Label: "关闭"}).Clicked() {
				open = false
			}
		})
		if env.BackShortcut(c, active) {
			backs++
			handledBuild = builds
		}
		_ = env.NoteRoom(c)
	}), sheetW, sheetH, ui.TesterOptions{})

	// Open modal: KeyBack must NOT trigger BackShortcut.
	open = true
	tt.Frame()
	tt.Key(0, ui.KeyBack)
	if !open || backs != 0 {
		t.Fatalf("while modal open: open=%v backs=%d", open, backs)
	}

	// Escape closes modal without firing BackShortcut, and BackShortcut must
	// already be armed on the very next KeyBack (first build pass).
	tt.Key(0, ui.KeyEscape)
	if open || backs != 0 {
		t.Fatalf("after Escape: open=%v backs=%d", open, backs)
	}
	before := builds
	tt.Key(0, ui.KeyBack)
	if backs != 1 || handledBuild != before+1 {
		t.Fatalf("after Escape close: backs=%d handledBuild=%d before=%d (want first pass %d)", backs, handledBuild, before, before+1)
	}

	// Re-open, close directly via state/button, call Frame() once, and verify
	// KeyBack is handled on the very first build pass after close.
	open = true
	tt.Frame()
	open = false
	tt.Frame()
	before = builds
	tt.Key(0, ui.KeyBack)
	if backs != 2 || handledBuild != before+1 {
		t.Fatalf("after direct close: backs=%d handledBuild=%d before=%d (want first pass %d)", backs, handledBuild, before, before+1)
	}

	// Strict single-frame close without NoteRoom invalidation or exit transition:
	// even on the exact frame where rt.modal is still non-zero during build
	// (only 1 build runs), BackShortcut stays armed in rt.regs because it uses
	// OverlayShortcut rather than Context.Shortcut.
	t.Run("strict single-frame close", func(t *testing.T) {
		open := false
		builds, backs, handledBuild := 0, 0, -1
		tt := ui.NewTesterWith(envtest.Themed(env.FormPhone, func(c *ui.Context) {
			builds++
			ui.DialogBase(c, &open, func(_, _ ui.Element) {
				env.Text(c, env.TextBody, "内容")
			})
			if env.BackShortcut(c, true) {
				backs++
				handledBuild = builds
			}
		}), sheetW, sheetH, ui.TesterOptions{})
		open = true
		tt.Frame()
		open = false
		prev := builds
		tt.Frame()
		if builds != prev+1 {
			t.Fatalf("strict single-frame close ran %d builds, want 1", builds-prev)
		}
		before := builds
		tt.Key(0, ui.KeyBack)
		if backs != 1 || handledBuild != before+1 {
			t.Fatalf("after strict single-frame close: backs=%d handledBuild=%d before=%d (want first pass %d)", backs, handledBuild, before, before+1)
		}
	})

	// When active is false (root page), KeyBack must not fire.
	active = false
	tt.Frame()
	tt.Key(0, ui.KeyBack)
	if backs != 2 {
		t.Fatalf("when active=false: backs=%d, want 2", backs)
	}
}
