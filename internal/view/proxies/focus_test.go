package proxies

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// TestChosenCardFocus: the keyboard's ring on the card of the node in use is
// drawn outside the ring that says it is.
func TestChosenCardFocus(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, high := range []bool{false, true} {
			t.Run(fmt.Sprintf("dark=%v high=%v", dark, high), func(t *testing.T) {
				f := fake.NewInstant()
				e, _ := testEnv(f)
				p := New(e)
				p.restore()
				var k env.TokenSet
				tt := ui.NewTesterWith(envtest.Themed(env.FormDesktop, func(c *ui.Context) {
					k = *env.Tokens(c)
					p.View(c)
				}), 1100, 800, ui.TesterOptions{Dark: dark, Preferences: ui.Preferences{HighContrast: high, ReduceMotion: true}})
				tt.Frame()
				before := tt.Image()
				const now = "东京 03"
				var a ui.AccessInfo
				for range 60 {
					tt.Key(0, ui.KeyTab)
					tt.Frame()
					if a, _ = tt.AccessByRole(ui.RoleButton, now); a.Focused {
						break
					}
				}
				if !a.Focused {
					t.Fatalf("no focus on %q", now)
				}
				tt.Frame()
				after := tt.Image()
				y := int(a.Bounds.Y + a.Bounds.H/2)
				at := func(out int) (was, is ui.Color) {
					x := int(a.Bounds.X) - 1 - out
					b, n := before.RGBAAt(x, y), after.RGBAAt(x, y)
					return ui.Color{R: b.R, G: b.G, B: b.B, A: b.A}, ui.Color{R: n.R, G: n.G, B: n.B, A: n.A}
				}
				ring, changed := 0, 0
				for i := range 12 {
					was, is := at(i)
					if was == k.Ring {
						ring++
						if is != was || changed > 0 {
							t.Errorf("%d outside the card the keyboard's ring covers the other", i)
						}
					}
					if was != is {
						changed++
					}
				}
				if ring != int(k.RingWidth) || changed < 2 {
					t.Errorf("the ring is %d wide, want %v; the keyboard's outside it %d, want 2", ring, k.RingWidth, changed)
				}
			})
		}
	}
}
