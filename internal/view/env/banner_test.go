package env_test

import (
	"bytes"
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

// TestNoteBanner: a banner of a title and what explains it has them one under
// the other, the title the heavier, beside the icon and clear of the buttons,
// whatever the window and the text's size; of one text alone it is as Banner
// draws it.
func TestNoteBanner(t *testing.T) {
	const title, detail = "TUN 模式未开启", "Lanflow 更新后，TUN 模式要用新版组件。需要管理员密码。"
	for _, tc := range []struct {
		name  string
		form  env.Form
		w, h  int
		scale float32
		below bool // the buttons are under the texts
	}{
		{"desktop", env.FormDesktop, 1000, 600, 1, false},
		{"tablet", env.FormTablet, 1000, 600, 1, false},
		{"phone", env.FormPhone, 360, 800, 1, true},
		{"phone sideways", env.FormPhone, 800, 390, 1, false},
		{"desktop, large text", env.FormDesktop, 800, 600, 2, true},
		{"tablet, large text", env.FormTablet, 800, 600, 2, true},
		{"phone, large text", env.FormPhone, 360, 800, 2, true},
	} {
		for _, dark := range []bool{false, true} {
			var k env.TokenSet
			draw := func(title, detail string) *ui.Tester {
				tt := frame(tc.form, dark, ui.Preferences{TextScale: tc.scale, ReduceMotion: true}, func(c *ui.Context) {
					k = *env.Tokens(c)
					ui.Column(c).Fill().Padding(10).Children(func() {
						env.NoteBannerSlot(c, true, env.BannerPlace{}, "warn", title, detail, func() {
							env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: "重新安装"})
						})
					})
				})
				tt.SetSize(tc.w, tc.h)
				tt.Frame()
				tt.Advance(time.Second)
				return tt
			}
			tt := draw(title, detail)
			a, ok1 := tt.Find(title)
			b, ok2 := tt.Find(detail)
			btn, ok3 := tt.AccessByRole(ui.RoleButton, "重新安装")
			if !ok1 || !ok2 || !ok3 {
				t.Fatalf("%s: %q", tc.name, tt.Texts())
			}
			if a.X != b.X || b.Y < a.Y+a.H+1 || b.Y > a.Y+a.H+3 {
				t.Errorf("%s: the title is at %v, what explains it at %v", tc.name, a, b)
			}
			if right := float32(tc.w) - 10; b.X+b.W > right || b.X < 30 || btn.Bounds.X+btn.Bounds.W > right {
				t.Errorf("%s: out of the banner: %v, %v", tc.name, b, btn.Bounds)
			}
			if below := btn.Bounds.Y >= b.Y+b.H; below != tc.below || !below && btn.Bounds.X < b.X+b.W {
				t.Errorf("%s: the button is at %v, the texts end at %v", tc.name, btn.Bounds, b)
			}
			for what, ink := range map[string]ui.Color{"title": k.Text, "explanation": k.Muted} {
				if r := contrastOf(ink, k.WarnSoft); r < 4.5 {
					t.Errorf("%s dark=%v: the %s has a contrast of %.2f", tc.name, dark, what, r)
				}
			}

			// One text, wherever it is given, looks as it did.
			one := draw("", detail).Image()
			if other := draw(detail, "").Image(); !bytes.Equal(one.Pix, other.Pix) {
				t.Errorf("%s: a title alone looks other than one text", tc.name)
			}
			tt = frame(tc.form, dark, ui.Preferences{TextScale: tc.scale, ReduceMotion: true}, func(c *ui.Context) {
				ui.Column(c).Fill().Padding(10).Children(func() {
					env.Banner(c, "warn", detail, func() {
						env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: "重新安装"})
					})
				})
			})
			tt.SetSize(tc.w, tc.h)
			tt.Frame()
			tt.Advance(time.Second)
			if !bytes.Equal(one.Pix, tt.Image().Pix) {
				t.Errorf("%s: one text in a slot looks other than Banner", tc.name)
			}
		}
	}
}
