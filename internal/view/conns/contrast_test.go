package conns

import (
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

func countNear(img *image.RGBA, col ui.Color) (n int) {
	for i := 0; i < len(img.Pix); i += 4 {
		if img.Pix[i] == col.R && img.Pix[i+1] == col.G && img.Pix[i+2] == col.B {
			n++
		}
	}
	return n
}

// Pointing at the graph fades bands and bars; the words stay as they are.
func TestTopologyHoverKeepsText(t *testing.T) {
	g := BuildGraph(sampleConns(), Options{Groups: sampleGroups, MainGroup: "节点选择", MainNode: "香港 01"})
	dark := func(node int) (n int) {
		tp := &topology{}
		tp.hover.node, tp.hover.link = node, -1
		tt := ui.NewTester(envtest.Themed(env.FormDesktop, func(c *ui.Context) {
			theme, k := c.Theme(), env.Tokens(c)
			ui.Box(c).Size(1100, 500).Background(k.Card).Draw(func(pt *ui.Painter, r ui.Rect) {
				nodes, links, _ := tp.smooth(g, time.Time{}, true)
				tp.draw(pt, r, theme, k, nil, topoText{13, 11}, g, nodes, links)
			})
		}), 1100, 500)
		tt.Frame()
		// The cores of letters in the text's color; faded ones are lighter.
		img := tt.Image()
		for i := 0; i < len(img.Pix); i += 4 {
			if img.Pix[i] < 45 && img.Pix[i+1] < 45 && img.Pix[i+2] < 50 {
				n++
			}
		}
		return n
	}
	if still, pointed := dark(-1), dark(g.Columns[ColSource][1]); still == 0 || pointed < still*9/10 {
		t.Errorf("%d pixels of text while pointed at, %d before", pointed, still)
	}
}

// Under increased contrast a band can be told from the card at 3:1.
func TestLegibleAlpha(t *testing.T) {
	k := env.TokensFor(false, true)
	for _, col := range []ui.Color{k.Main, k.Up, k.Routes[0], k.Routes[1], k.Routes[2], k.Text} {
		a := legibleAlpha(col, k.Card, 0.3)
		if a <= 0.3 {
			t.Errorf("%v stays at %v over the card", col, a)
		}
	}
	g := BuildGraph(sampleConns(), Options{Groups: sampleGroups, MainGroup: "节点选择", MainNode: "香港 01"})
	full := func(contrast bool) int {
		tp := &topology{}
		tp.hover.node, tp.hover.link = -1, -1
		var main ui.Color
		tt := ui.NewTester(envtest.Themed(env.FormDesktop, func(c *ui.Context) {
			theme, k := c.Theme(), env.Tokens(c)
			colors := map[string]ui.Color{}
			for _, r := range g.Routes {
				key, _, _ := env.CanonicalRoute(r)
				colors[key] = k.Main
			}
			main = k.Main.Alpha(legibleAlpha(k.Main, k.Card, 0.3)).Over(k.Card)
			ui.Box(c).Size(1100, 500).Background(k.Card).Draw(func(pt *ui.Painter, r ui.Rect) {
				nodes, links, _ := tp.smooth(g, time.Time{}, true)
				tp.draw(pt, r, theme, k, colors, topoText{13, 11}, g, nodes, links)
			})
		}), 1100, 500)
		tt.SetPreferences(ui.Preferences{HighContrast: contrast})
		tt.Frame()
		return countNear(tt.Image(), main)
	}
	if with, without := full(true), full(false); with < 500 || without > with/10 {
		t.Errorf("band pixels at 3:1: %d under increased contrast, %d without", with, without)
	}
}

// Under increased contrast the chosen connection's row has an outline.
func TestSelectedRowOutline(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := ui.NewTester(envtest.Themed(env.FormDesktop, p.View), 1200, 1000) // every row in full
	tt.SetPreferences(ui.Preferences{HighContrast: true})
	tt.Frame()
	line := env.TokensFor(false, true).Outline
	before := countNear(tt.Image(), line)
	p.sel = f.Connections()[0].ID
	tt.Frame()
	tt.Frame()
	if p.sel == "" {
		t.Fatal("nothing selected")
	}
	// Two lines the width of the table.
	if after := countNear(tt.Image(), line); after-before < 800 {
		t.Errorf("outline pixels: %d before the selection, %d after", before, after)
	}
}
