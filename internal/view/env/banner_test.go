package env_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
)

// TestBannerButtons: a banner's buttons are at the end of its message's line
// on a computer, a tablet and a phone held sideways, under it on an upright
// phone, and one above another, the main one on top, with much larger text.
// They have the ground of a banner's buttons.
func TestBannerButtons(t *testing.T) {
	for _, tc := range []struct {
		name          string
		form          env.Form
		w, h          int
		scale         float32
		below, stacks bool
	}{
		{"desktop", env.FormDesktop, 800, 600, 1, false, false},
		{"tablet", env.FormTablet, 800, 600, 1, false, false},
		{"phone", env.FormPhone, 390, 800, 1, true, false},
		{"phone sideways", env.FormPhone, 800, 390, 1, false, false},
		{"large text", env.FormDesktop, 800, 600, 1.5, true, true},
	} {
		for _, dark := range []bool{false, true} {
			var k env.TokenSet
			tt := frame(tc.form, dark, ui.Preferences{TextScale: tc.scale, ReduceMotion: true}, func(c *ui.Context) {
				k = *env.Tokens(c)
				ui.Column(c).Fill().Padding(10).Children(func() {
					env.Banner(c, "warn", "说明", func() {
						env.Button(c, env.Btn{Kind: env.Secondary, Label: "忽略"})
						env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: "重试"})
					})
				})
			})
			tt.SetSize(tc.w, tc.h)
			tt.Frame()
			tt.Advance(time.Second)
			bounds := func(role ui.Role, name string) ui.Rect {
				a, ok := tt.AccessByRole(role, name)
				if !ok {
					t.Fatalf("%s: no %q: %+v", tc.name, name, tt.AccessAll())
				}
				return a.Bounds
			}
			first, main := bounds(ui.RoleButton, "忽略"), bounds(ui.RoleButton, "重试")
			// The banner is all there is: nothing lies above it.
			if px, bg := tt.Image().RGBAAt(tc.w/2, 14), k.WarnSoft; abs(int(px.R)-int(bg.R)) > 1 || abs(int(px.B)-int(bg.B)) > 1 {
				t.Errorf("%s dark=%v: the banner does not start at the top: %v", tc.name, dark, px)
			}
			if a := bounds(ui.RoleStatus, ""); a.Y > 10.5 {
				t.Errorf("%s: the banner is at %v", tc.name, a)
			}
			msg, ok := tt.Find("说明")
			if !ok {
				t.Fatalf("%s: no message", tc.name)
			}
			if below := first.Y >= msg.Y+msg.H; below != tc.below {
				t.Errorf("%s: buttons under the message %v, want %v: %v, %v", tc.name, below, tc.below, msg, first)
			}
			if tc.stacks {
				if main.Y+main.H > first.Y || main.W != first.W || main.H < 56 {
					t.Errorf("%s: buttons are not stacked, main on top: %v, %v", tc.name, main, first)
				}
			} else if main.Y != first.Y || main.X < first.X+first.W || main.X+main.W < float32(tc.w)-40 {
				t.Errorf("%s: buttons are not at the end, main last: %v, %v", tc.name, first, main)
			}
			px := tt.Image().RGBAAt(int(main.X+8), int(main.Y+main.H/2))
			got, want := ui.Color{R: px.R, G: px.G, B: px.B, A: px.A}, k.BannerTrack.Over(k.WarnSoft)
			if abs(int(got.R)-int(want.R)) > 1 || abs(int(got.G)-int(want.G)) > 1 || abs(int(got.B)-int(want.B)) > 1 {
				t.Errorf("%s dark=%v: a banner's button is %v, want %v", tc.name, dark, got, want)
			}
		}
	}
}
