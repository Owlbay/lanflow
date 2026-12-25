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
		between := 0
		for i, y := range first {
			if y > 4 && y < full-4 {
				between++
			}
			if i > 0 && (show && y < first[i-1] || !show && y > first[i-1]) {
				t.Errorf("show=%v: it goes back and forth: %v", show, first)
			}
			if d := second[i] - y - other; d > 0.5 || d < -0.5 {
				t.Errorf("show=%v: the other banner changed by %v in frame %d", show, d, i)
			}
		}
		if between < 3 {
			t.Errorf("show=%v: no frames in between: %v", show, first)
		}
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
