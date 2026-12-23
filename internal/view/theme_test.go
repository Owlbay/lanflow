package view

import (
	"image"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// hasColor reports whether img shows col somewhere in r.
func hasColor(img *image.RGBA, r ui.Rect, col ui.Color) bool {
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		for x := int(r.X); x < int(r.X+r.W); x++ {
			if px := img.RGBAAt(x, y); px.R == col.R && px.G == col.G && px.B == col.B {
				return true
			}
		}
	}
	return false
}

func TestThemeIgnoresSystemAccent(t *testing.T) {
	red := ui.RGB(255, 0, 0)
	for _, dark := range []bool{false, true} {
		api := fake.NewInstant()
		s := New(api, Options{Mac: true, Sync: true})
		t.Cleanup(s.Close)
		s.navigate(env.Aggregate, "")
		var th ui.Theme
		var k env.TokenSet
		tt := ui.NewTesterWith(func(c *ui.Context) {
			s.View(c)
			th, k = *c.Theme(), *env.Tokens(c)
		}, DefaultWidth, DefaultHeight, ui.TesterOptions{Dark: dark})
		tt.SetPreferences(ui.Preferences{Accent: red})
		tt.Frame()
		btn, ok := tt.Access(i18n.T("新建聚合订阅"))
		if !ok {
			t.Fatalf("no primary button on the page: %q", tt.Texts())
		}
		if !hasColor(tt.Image(), btn.Bounds, k.Accent) || hasColor(tt.Image(), btn.Bounds, red) {
			t.Errorf("dark=%v: the primary button is not in Accent %v", dark, k.Accent)
		}
		if th.Accent != k.Accent || th.Background != k.Bg || th.Surface != k.Card || th.Dark != dark {
			t.Errorf("dark=%v: theme %+v does not follow the tokens", dark, th)
		}

		// The tray's panel is a window of its own.
		p := newTrayPanel(nil, s)
		tray := ui.NewTesterWith(func(c *ui.Context) { p.View(c); th = *c.Theme() }, trayPanelWidth, trayPanelMaxH,
			ui.TesterOptions{Dark: dark, Preferences: ui.Preferences{Accent: red}})
		tray.Frame()
		if th.Accent != k.Accent {
			t.Errorf("dark=%v: the tray panel's accent is %v, want %v", dark, th.Accent, k.Accent)
		}
	}
}

// The two phones have one look, up to the edges of the screen.
func TestPhoneTheme(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	for _, look := range []mobile.Look{mobile.Cupertino, mobile.Material} {
		mobile.SetLook(look)
		for _, dark := range []bool{false, true} {
			s := New(fake.NewInstant(), Options{Mobile: true, Sync: true})
			t.Cleanup(s.Close)
			var k env.TokenSet
			var form env.Form
			tt := ui.NewTesterWith(func(c *ui.Context) {
				s.View(c)
				k, form = *env.Tokens(c), env.FormOf(c)
			}, 390, 844, ui.TesterOptions{Dark: dark})
			tt.SetInsets(47, 0, 34, 0)
			tt.Frame()
			if form != env.FormPhone {
				t.Errorf("look %v: form %d", look, form)
			}
			if px := tt.Image().RGBAAt(4, 4); px.R != k.Bg.R || px.G != k.Bg.G || px.B != k.Bg.B {
				t.Errorf("look %v, dark=%v: the status bar's strip is %v, want %v", look, dark, px, k.Bg)
			}
		}
	}
}
