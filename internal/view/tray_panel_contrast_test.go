package view

import (
	"testing"

	"github.com/egoist/mygo/ui"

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
