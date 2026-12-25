package env_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
)

// TestSegmentEnlarged: enlarged texts wrap between words where they do not
// all fit into lines, scroll sideways where not even the words do, and are
// whole lines again in a wider window.
func TestSegmentEnlarged(t *testing.T) {
	items := []string{"Overview", "Last 30 days", "Connectivity"}
	pref := ui.Preferences{TextScale: 2}
	for _, fill := range []bool{false, true} {
		sel := 0
		tt := frame(env.FormPhone, false, pref, func(c *ui.Context) {
			ui.Row(c).Padding(20).Children(func() {
				seg := env.Segment(c, items, sel, func(i int) { sel = i }).Label("范围")
				if fill {
					seg.FillWidth()
				}
			})
		})
		look := func(name string) ui.AccessInfo {
			t.Helper()
			a, ok := tt.AccessByRole(ui.RoleRadio, name)
			if !ok {
				t.Fatalf("no %s", name)
			}
			return a
		}
		for _, w := range []int{1000, 560, 340, 560, 340, 1000} {
			tt.SetSize(w, 200)
			for range 4 {
				tt.Frame()
			}
			if tt.FramePending() {
				t.Errorf("%d wide, fill %v: still asks for frames", w, fill)
			}
			group, _ := tt.AccessByRole(ui.RoleRadioGroup, "范围")
			if g := group.Bounds; g.X < 20 || g.X+g.W > float32(w)-20+0.1 {
				t.Errorf("%d wide, fill %v: the control is at %+v", w, fill, g)
			}
			first, last := look(items[0]).Bounds, look(items[2]).Bounds
			if need := textWidth(env.FormPhone, pref, items[0]) + 28; first.W < need-0.5 {
				t.Errorf("%d wide, fill %v: %s is %v wide, needs %v", w, fill, items[0], first.W, need)
			}
			if tall := first.H > 60; tall != (w == 560) {
				t.Errorf("%d wide, fill %v: the segments are %v high", w, fill, first.H)
			}
			if whole := last.W >= textWidth(env.FormPhone, pref, items[2])+27.5; whole != (w != 340) {
				t.Errorf("%d wide, fill %v: %s shows whole: %v", w, fill, items[2], whole)
			}
		}
		// The arrows choose one that is scrolled out, and bring it into view.
		tt.SetSize(340, 200)
		for range 4 {
			tt.Frame()
		}
		first := look(items[0]).Bounds
		tt.ClickAt(first.X+10, first.Y+10)
		for range 2 {
			tt.Key(0, ui.KeyRight)
			for range 4 {
				tt.Frame()
			}
		}
		if last := look(items[2]).Bounds; sel != 2 || last.W < textWidth(env.FormPhone, pref, items[2])+27.5 {
			t.Errorf("fill %v: %d is chosen, the last is at %+v", fill, sel, last)
		}
	}
}

// TestSegmentScrolledTaps: of three enlarged segments that scroll sideways,
// each shows enough of itself for a finger, or nothing, whichever is chosen and
// however wide the window is and its font. The chosen one is inside the control
// with its slider's margins, where it has the room.
func TestSegmentScrolledTaps(t *testing.T) {
	pref := ui.Preferences{TextScale: 2, ReduceMotion: true} // the slider is there at once
	for _, items := range [][]string{
		{"ルール", "グローバル", "直接接続"},
		{"Rules", "Everything", "Directly"},
		{"Everything", "Rules", "Directly"},
		{"Subscriptionwide", "Rules"},
	} {
		sel, scrolled := 0, false
		tt := frame(env.FormPhone, false, pref, func(c *ui.Context) {
			ui.Row(c).Padding(20).Children(func() {
				env.Segment(c, items, sel, func(i int) { sel = i }).Label("范围").FillWidth()
			})
		})
		for w := 330; w <= 520; w += 5 {
			tt.SetSize(w, 200)
			for sel = range items {
				for range 6 {
					tt.Frame()
				}
				if tt.FramePending() {
					t.Errorf("%d wide, %s chosen: still asks for frames", w, items[sel])
				}
				for i, item := range items {
					a, ok := tt.AccessByRole(ui.RoleRadio, item)
					if !ok {
						t.Fatalf("no %s", item)
					}
					b := a.Bounds
					if b.W > 0 && b.W < env.TouchSize-0.01 {
						t.Errorf("%d wide, %s chosen: %s shows %v of itself", w, items[sel], item, b.W)
					}
					scrolled = scrolled || b.W == 0
					if need := textWidth(env.FormPhone, pref, item); i == sel && b.W < need {
						t.Errorf("%d wide: the chosen %s is %v wide, its text %v", w, item, b.W, need)
					} else if left, right := float32(20+3), float32(w-20-3); i == sel && need+28 <= right-left && (b.X < left-0.1 || b.X+b.W > right+0.1) {
						t.Errorf("%d wide: the chosen %s is at %+v, not in %v to %v", w, item, b, left, right)
					}
				}
			}
		}
		if !scrolled {
			t.Errorf("%q: never scrolled", items)
		}
	}
}
