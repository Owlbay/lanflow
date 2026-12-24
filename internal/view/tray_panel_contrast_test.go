package view

import (
	"image/color"
	"math"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
	"lanflow/internal/view/procicon"
)

// A group's black icon in the dark has a ground of the text's color in the
// tray panel too.
func TestTrayGroupIconGround(t *testing.T) {
	s, err := ui.ParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><rect x="4" y="4" width="8" height="8" fill="#000000"/></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	p := newTrayPanel(nil, nil)
	p.icons["i"], p.iconInk["i"] = s, procicon.SVGInk(s, trayGroupIconPx)
	var text ui.Color
	tt := ui.NewTester(envtest.Themed(env.FormDesktop, func(c *ui.Context) {
		k := env.Tokens(c)
		text = k.Text
		ui.Row(c).Padding(10).Background(k.Card).Children(func() { p.groupIcon(c, "i", k.Card) })
	}), 60, 40)
	tt.SetDark(true)
	tt.Frame()
	// Inside the ground, outside the square the icon draws.
	if px := tt.Image().RGBAAt(10, 17); px.R != text.R || px.G != text.G || px.B != text.B {
		t.Errorf("no ground under the icon: %v", px)
	}
}

// Under increased contrast the chosen group has an outline, as a pill and as
// a row of the list of all groups.
func TestTraySelectedGroupOutline(t *testing.T) {
	api := fake.NewInstant()
	if err := api.StartCore(); err != nil {
		t.Fatal(err)
	}
	_, p, tt := newTrayPanelTester(t, api, true)
	tt.SetPreferences(ui.Preferences{HighContrast: true})
	tt.Frame()
	line := env.TokensFor(false, true).Outline
	name := api.Proxies().Groups[0].Name
	// top is the middle of the top edge of b, which is at the pixel nearest to
	// where the fonts put it.
	top := func(b ui.Rect) color.RGBA {
		return tt.Image().RGBAAt(int(b.X+b.W/2), int(math.Round(float64(b.Y))))
	}
	// check looks at the control named name.
	check := func(what string) {
		t.Helper()
		a, ok := tt.Access(name)
		if !ok {
			t.Fatalf("no %s of %q", what, name)
		}
		if px := top(a.Bounds); px.R != line.R || px.G != line.G || px.B != line.B {
			t.Errorf("no outline around the chosen %s: %v", what, px)
		}
	}
	check("pill")
	p.groupView = true
	p.revealGroup = false
	tt.Frame()
	tt.Frame()
	name = api.Proxies().Groups[0].Name
	var rows []ui.AccessInfo
	for _, a := range tt.AccessAll() {
		if a.Name == name {
			rows = append(rows, a)
		}
	}
	if len(rows) == 0 {
		t.Fatal("no row")
	}
	// The pill comes before it.
	if px := top(rows[len(rows)-1].Bounds); px.R != line.R || px.G != line.G || px.B != line.B {
		t.Errorf("no outline around the chosen row: %v", px)
	}
}
