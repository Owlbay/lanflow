package proxies

import (
	"image"
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
	"lanflow/internal/view/procicon"
)

// An icon of one color that does not show on its ground is given one of the
// text's color; a colored one, or one that shows, is not.
func TestIconGround(t *testing.T) {
	square := func(colors ...color.Color) *image.RGBA {
		img := image.NewRGBA(image.Rect(0, 0, 16, 16))
		for y := 4; y < 12; y++ {
			for x := 4; x < 12; x++ {
				img.Set(x, y, colors[x*len(colors)/16])
			}
		}
		return img
	}
	black, red, green := color.NRGBA{A: 255}, color.NRGBA{R: 220, A: 255}, color.NRGBA{G: 200, A: 255}
	svg := func(fill string) *ui.SVG {
		s, err := ui.ParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><rect x="4" y="4" width="8" height="8" fill="` + fill + `"/></svg>`))
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	for _, tc := range []struct {
		name      string
		src       ui.ImageSource
		ink       [2]procicon.Ink
		dark, pad bool
	}{
		{"black in the dark", ui.NewBitmap(square(black)), [2]procicon.Ink{procicon.InkOf(square(black)), procicon.InkOf(square(black))}, true, true},
		{"black in the light", ui.NewBitmap(square(black)), [2]procicon.Ink{procicon.InkOf(square(black)), procicon.InkOf(square(black))}, false, false},
		{"two colors", ui.NewBitmap(square(red, green)), [2]procicon.Ink{procicon.InkOf(square(red, green)), procicon.InkOf(square(red, green))}, true, false},
		{"black svg", svg("#000000"), procicon.SVGInk(svg("#000000"), iconEdge), true, true},
		{"svg in the text's color", svg("currentColor"), procicon.SVGInk(svg("currentColor"), iconEdge), true, false},
	} {
		e, _ := testEnv(fake.NewInstant())
		p := New(e)
		p.icons["i"], p.iconInk["i"] = tc.src, tc.ink
		var text, ground ui.Color
		tt := ui.NewTester(envtest.Themed(env.FormDesktop, func(c *ui.Context) {
			k := env.Tokens(c)
			text, ground = k.Text, k.Card
			ui.Row(c).Padding(10).Background(ground).Children(func() { p.groupIcon(c, "i", ground) })
		}), 60, 40)
		tt.SetDark(tc.dark)
		tt.Frame()
		// Inside the ground, outside the square the icon draws.
		px := tt.Image().RGBAAt(11, 18)
		if padded := px.R == text.R && px.G == text.G && px.B == text.B; padded != tc.pad {
			t.Errorf("%s: padded %v, want %v (%v)", tc.name, padded, tc.pad, px)
		}
	}
}

// The bars of recent delays have the colors of the number beside them.
func TestSparklineColors(t *testing.T) {
	var ok, warn, bad ui.Color
	tt := ui.NewTester(envtest.Themed(env.FormDesktop, func(c *ui.Context) {
		k := env.Tokens(c)
		ok, warn, bad = k.OkText, k.WarnText, k.BadText
		for ms, want := range map[int]ui.Color{100: ok, 301: warn, 900: bad, 0: bad, -1: bad} {
			if got := delaySparkTone(c, ms); got != want {
				t.Errorf("%d ms is %v, want %v", ms, got, want)
			}
		}
		delaySparkline(c, []int{320, 320})
	}), 40, 20)
	tt.Frame()
	img := tt.Image()
	found := false
	for y := range 20 {
		for x := range 40 {
			px := img.RGBAAt(x, y)
			found = found || px.R == warn.R && px.G == warn.G && px.B == warn.B
		}
	}
	if !found {
		t.Error("no bar in the number's color")
	}
}

// Under increased contrast the chosen group has an outline.
func TestSelectedGroupOutline(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	p := New(e)
	tt := open(p, 1100, 700)
	line := env.TokensFor(false, true).Outline
	count := func() (n int) {
		img := tt.Image()
		for i := 0; i < len(img.Pix); i += 4 {
			if img.Pix[i] == line.R && img.Pix[i+1] == line.G && img.Pix[i+2] == line.B {
				n++
			}
		}
		return n
	}
	tt.SetPreferences(ui.Preferences{HighContrast: true})
	tt.Frame()
	g, ok := p.chosen(p.visibleGroups(p.px, p.e.API.Status()), p.px)
	if !ok {
		t.Fatal("no group chosen")
	}
	a, ok := tt.Access(g.Name)
	if !ok {
		t.Fatalf("no row of %q", g.Name)
	}
	b := a.Bounds
	img, found := tt.Image(), 0
	for y := int(b.Y); y < int(b.Y+b.H); y++ {
		if px := img.RGBAAt(int(b.X), y); px.R == line.R && px.G == line.G && px.B == line.B {
			found++
		}
	}
	if found < 10 {
		t.Errorf("%d of %v pixels of the row's left edge are outline (%d on the page)", found, b.H, count())
	}
}
