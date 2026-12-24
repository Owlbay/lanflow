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
