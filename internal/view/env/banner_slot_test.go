package env_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
)

// slots draws two banners as a page does, a line of text under each: what a
// line's place says is how high the banner above it is.
type slots struct {
	first, second bool
	tt            *ui.Tester
}

func newSlots(first, second, still bool) *slots {
	s := &slots{first: first, second: second}
	s.tt = frame(env.FormDesktop, false, ui.Preferences{ReduceMotion: still}, func(c *ui.Context) {
		place := env.BannerPlace{Gap: 10}
		ui.Column(c).Fill().Gap(10).Children(func() {
			env.BannerSlot(c.Key("first"), s.first, place, "warn", "甲说明", nil)
			ui.Text(c, "甲下")
			env.BannerSlot(c.Key("second"), s.second, place, "info", "乙说明", nil)
			ui.Text(c, "乙下")
		})
	})
	s.tt.Advance(time.Second)
	return s
}

func (s *slots) y(t *testing.T, text string) float32 {
	t.Helper()
	r, ok := s.tt.Find(text)
	if !ok {
		t.Fatalf("no %q: %v", text, s.tt.Texts())
	}
	return r.Y
}

// run returns where the two lines are in the frames after a change.
func (s *slots) run(t *testing.T) (first, second []float32) {
	t.Helper()
	s.tt.Frame()
	for range 20 {
		s.tt.Advance(16 * time.Millisecond)
		first = append(first, s.y(t, "甲下"))
		second = append(second, s.y(t, "乙下"))
	}
	return first, second
}

// TestBannerSlotMoves: a banner opens its height and closes it, what lies
// under it moving along, and the banner that stays as it is does not move
// within the column.
func TestBannerSlotMoves(t *testing.T) {
	s := newSlots(false, true, false)
	at := s.y(t, "甲下")
	other := s.y(t, "乙下") - at
	shown := float32(0) // the room the first takes once open
	if at != 0 {
		t.Fatalf("a banner not shown takes room: %v", at)
	}
	for _, show := range []bool{true, false} {
		s.first = show
		first, second := s.run(t)
		end := first[len(first)-1]
		full := end
		if !show {
			full = first[0]
			if end != 0 {
				t.Errorf("closed, it still takes %v", end)
			}
		}
		was := float32(0)
		if !show {
			was = shown
		} else {
			shown = end
		}
		low, between := false, 0
		for i, y := range first {
			if y > 0 && y < shown/2 {
				low = true
			}
			if y > 4 && y < shown-4 {
				between++
			}
			step := y - was
			if !show {
				step = -step
			}
			if step < 0 {
				t.Errorf("show=%v: it goes back and forth: %v", show, first)
			}
			// No jump, and the last step, to rest, is a small one.
			if step > 0.35*shown || !show && y == 0 && was > 4 {
				t.Errorf("show=%v: it jumps from %v to %v in frame %d of %v", show, was, y, i, first)
			}
			was = y
			if d := second[i] - y - other; d > 0.5 || d < -0.5 {
				t.Errorf("show=%v: the other banner changed by %v in frame %d", show, d, i)
			}
		}
		if !low || between < 3 || full < 20 {
			t.Errorf("show=%v: no frames in between: %v", show, first)
		}
	}
}

// TestBannerSlotClosingInert: a button of a banner on its way out does
// nothing.
func TestBannerSlotClosingInert(t *testing.T) {
	show, clicks := true, 0
	tt := frame(env.FormDesktop, false, ui.Preferences{}, func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			env.BannerSlot(c.Key("b"), show, env.BannerPlace{}, "info", "说明", func() {
				env.Button(c, env.Btn{Kind: env.Secondary, Label: "按钮", OnClick: func() { clicks++ }})
			})
		})
	})
	tt.Advance(time.Second)
	b, ok := tt.AccessByRole(ui.RoleButton, "按钮")
	if !ok {
		t.Fatal("no button")
	}
	// Near its top, which the closing banner still shows.
	x, y := b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+4
	tt.ClickAt(x, y)
	if clicks != 1 {
		t.Fatalf("shown, %d clicks", clicks)
	}
	show = false
	tt.Frame()
	tt.Advance(16 * time.Millisecond)
	if !tt.HasText("按钮") {
		t.Fatal("it closed at once")
	}
	tt.ClickAt(x, y)
	if clicks != 1 {
		t.Errorf("closing, its button was pressed: %d clicks", clicks)
	}
}

// TestBannerSlotTurns: turned back halfway, it goes on from where it is.
func TestBannerSlotTurns(t *testing.T) {
	s := newSlots(false, false, false)
	s.first = true
	s.tt.Frame()
	s.tt.Advance(16 * time.Millisecond)
	s.tt.Advance(48 * time.Millisecond)
	half := s.y(t, "甲下")
	s.first = false
	s.tt.Frame()
	if y := s.y(t, "甲下"); half <= 0 || y > half+8 || y < half-8 {
		t.Errorf("turned at %v, then at %v", half, y)
	}
	s.tt.Advance(time.Second)
	if y := s.y(t, "甲下"); y != 0 {
		t.Errorf("closed at %v", y)
	}
}

// TestBannerSlotKeeps: closing, a banner says what it said last.
func TestBannerSlotKeeps(t *testing.T) {
	msg := "原来的说明"
	tt := frame(env.FormDesktop, false, ui.Preferences{}, func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			env.BannerSlot(c.Key("b"), msg != "", env.BannerPlace{}, "info", msg, nil)
		})
	})
	tt.Advance(time.Second)
	msg = ""
	tt.Frame()
	tt.Advance(48 * time.Millisecond)
	if !tt.HasText("原来的说明") {
		t.Errorf("closing, it is empty: %v", tt.Texts())
	}
	tt.Advance(time.Second)
	if tt.HasText("原来的说明") {
		t.Error("it did not close")
	}
}

// TestBannerSlotStill: with less motion asked for, the room comes and goes at
// once and the banner fades; one there from the start is just there.
func TestBannerSlotStill(t *testing.T) {
	s := newSlots(false, true, true)
	other := s.y(t, "乙下") - s.y(t, "甲下")
	ground := func() uint8 { return s.tt.Image().RGBAAt(200, 6).B }
	blank := ground()
	s.first = true
	s.tt.Frame()
	s.tt.Advance(48 * time.Millisecond)
	full, mid := s.y(t, "甲下"), ground()
	s.tt.Advance(time.Second)
	if y := s.y(t, "甲下"); full != y || full < 20 {
		t.Errorf("it opened its height: %v, then %v", full, y)
	}
	if end := ground(); mid == blank || mid == end {
		t.Errorf("it did not fade in: %d, %d, %d", blank, mid, end)
	}
	s.first = false
	s.tt.Frame()
	s.tt.Advance(48 * time.Millisecond)
	if y := s.y(t, "甲下"); y != full {
		t.Errorf("its room went before it faded: %v, was %v", y, full)
	}
	s.tt.Advance(time.Second)
	if y := s.y(t, "甲下"); y != 0 {
		t.Errorf("closed, it takes %v", y)
	}
	if d := s.y(t, "乙下") - other; d != 0 {
		t.Errorf("the other banner changed by %v", d)
	}

	s = newSlots(true, false, false)
	before := s.y(t, "甲下")
	s.tt.Frame()
	s.tt.Advance(time.Second)
	fresh := frame(env.FormDesktop, false, ui.Preferences{}, func(c *ui.Context) {
		ui.Column(c).Fill().Gap(10).Children(func() {
			env.BannerSlot(c.Key("first"), true, env.BannerPlace{Gap: 10}, "warn", "甲说明", nil)
			ui.Text(c, "甲下")
		})
	})
	if r, _ := fresh.Find("甲下"); r.Y != before {
		t.Errorf("there from the start, it opened: %v, want %v", r.Y, before)
	}
}

// The banner goes with the keyboard focus on its button: Tab goes on from
// where it was, both ways, and nothing of it is left in the layout.
func TestBannerSlotKeepsThePlaceOfTab(t *testing.T) {
	for _, still := range []bool{false, true} {
		for _, back := range []bool{false, true} {
			show := true
			tt := frame(env.FormDesktop, false, ui.Preferences{ReduceMotion: still}, func(c *ui.Context) {
				ui.Column(c).Fill().Gap(10).Children(func() {
					env.Button(c, env.Btn{Kind: env.Secondary, Label: "前"})
					env.BannerSlot(c, show, env.BannerPlace{Gap: 10}, "warn", "说明", func() {
						env.Button(c, env.Btn{Kind: env.Secondary, Label: "关掉", OnClick: func() { show = false }})
					})
					env.Button(c, env.Btn{Kind: env.Secondary, Label: "后"})
					env.Button(c, env.Btn{Kind: env.Secondary, Label: "最后"})
				})
			})
			tt.Frame()
			focused := func() string {
				for _, a := range tt.AccessAll() {
					if a.Focused {
						return a.Name
					}
				}
				return ""
			}
			y := func(name string) float32 {
				a, ok := tt.AccessByRole(ui.RoleButton, name)
				if !ok {
					t.Fatalf("no %q", name)
				}
				return a.Bounds.Y
			}
			for range 2 {
				tt.Key(0, ui.KeyTab)
				tt.Frame()
			}
			if got := focused(); got != "关掉" {
				t.Fatalf("Tab came to %q", got)
			}
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			tt.Advance(time.Second)
			tt.Frame()
			if _, ok := tt.AccessByRole(ui.RoleButton, "关掉"); ok {
				t.Fatal("the banner is still there")
			}
			first, _ := tt.AccessByRole(ui.RoleButton, "前")
			if got, want := y("后"), first.Bounds.Y+first.Bounds.H+10; abs32(got-want) > 0.5 {
				t.Errorf("still=%v: what is under the banner is at %v, want %v", still, got, want)
			}
			mods, want := ui.Modifiers(0), "后"
			if back {
				mods, want = ui.Shift, "前"
			}
			tt.Key(mods, ui.KeyTab)
			tt.Frame()
			if got := focused(); got != want {
				t.Errorf("still=%v back=%v: Tab went on to %q, want %q", still, back, got, want)
			}
			tt.Advance(time.Second)
			if got := y("后"); abs32(got-(first.Bounds.Y+first.Bounds.H+10)) > 0.5 {
				t.Errorf("still=%v: it moved to %v once the focus left", still, got)
			}
		}
	}
}

func abs32(f float32) float32 { return max(f, -f) }
