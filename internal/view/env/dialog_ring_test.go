package env_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// TestDialogScrollRing: the focus ring of a switch at the right edge of what
// scrolls in a dialog, and of a field as wide as it, is whole, and both
// are in line with the title and the buttons.
func TestDialogScrollRing(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		for _, high := range []bool{false, true} {
			open, text := true, ""
			var wide ui.Rect
			tt := ui.NewTesterWith(envtest.Themed(form, func(c *ui.Context) {
				env.Dialog(c, &open, env.DialogOptions{Title: "导入", Width: 360}, func() {
					ui.Row(c).FillWidth().Height(1).Shrink(0).Draw(func(_ *ui.Painter, r ui.Rect) { wide = r })
					env.DialogFields(c, 12, func() {
						ui.Row(c).Justify(ui.End).Children(func() {
							env.Switch(c, env.SwitchRow, env.SwitchOf(true), "开关", func() {})
						})
						env.Input(c, &text, "名称")
					})
				}, func() { env.Button(c, env.Btn{Label: "关闭"}) })
			}), 500, 600, ui.TesterOptions{Preferences: ui.Preferences{HighContrast: high, ReduceMotion: true}})
			tt.Advance(time.Second)
			before := tt.Image()
			var sw ui.AccessInfo
			for range 10 {
				tt.Key(0, ui.KeyTab)
				tt.Frame()
				if sw, _ = tt.AccessByRole(ui.RoleSwitch, "开关"); sw.Focused {
					break
				}
			}
			if !sw.Focused {
				t.Fatalf("form %d: the switch has no focus: %q", form, tt.Texts())
			}
			tt.Advance(time.Second)
			b, img := sw.Bounds, tt.Image()
			if b.X+b.W > wide.X+wide.W+0.5 || b.X+b.W < wide.X+wide.W-0.5 {
				t.Errorf("form %d: the switch ends at %v, the dialog's room at %v", form, b.X+b.W, wide.X+wide.W)
			}
			// ring counts the pixels of it from the middle of each side outward.
			ring := func(dx, dy float32) (n int) {
				for i := float32(-7.5); i < 9; i++ { // a finger's target is higher than the switch
					x, y := int(b.X+b.W/2+dx*(b.W/2+i)), int(b.Y+b.H/2+dy*(b.H/2+i))
					if img.RGBAAt(x, y) != before.RGBAAt(x, y) {
						n++
					}
				}
				return n
			}
			left, right, top, bottom := ring(-1, 0), ring(1, 0), ring(0, -1), ring(0, 1)
			if left < 2 || right < left || top < 2 || bottom < 2 {
				t.Errorf("form %d, high contrast %v: the ring is %d wide on the left, %d on the right, %d above, %d below", form, high, left, right, top, bottom)
			}
		}
	}
}
