package overview

import (
	"image"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

func countColor(img *image.RGBA, r image.Rectangle, col ui.Color) (n int) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if p := img.RGBAAt(x, y); p.R == col.R && p.G == col.G && p.B == col.B {
				n++
			}
		}
	}
	return n
}

// The exits an hour's bar stacks have a seam of the card's color between them.
func TestTrafficSeams(t *testing.T) {
	var card ui.Color
	var bars [dayHours]hourBar
	bars[0] = hourBar{down: 100, parts: []int64{50, 50}}
	tt := ui.NewTester(envtest.Themed(env.FormDesktop, func(c *ui.Context) {
		k := env.Tokens(c)
		card = k.Card
		chart := ui.Box(c).Size(240, 100).Background(card)
		pal := env.RoutePalette{Entries: []env.RouteEntry{{Color: k.Accent}, {Color: k.Text}}} // two that differ
		(&Page{}).drawHours(chart, &pal, bars, 23, -1, k)
	}), 240, 100)
	tt.Frame()
	if countColor(tt.Image(), image.Rect(5, 40, 6, 60), card) != 1 {
		t.Error("no seam between the parts")
	}
	// At 2x: the seam's two pixels, and right under them the part below.
	tt.SetScale(2)
	tt.Frame()
	img := tt.Image()
	var rows []int
	for y := 80; y < 120; y++ {
		if countColor(img, image.Rect(10, y, 11, y+1), card) == 1 {
			rows = append(rows, y)
		}
	}
	if len(rows) != 2 || rows[1] != rows[0]+1 {
		t.Fatalf("card rows %v at 2x, want the seam's two", rows)
	}
	if next, below := img.RGBAAt(10, rows[1]+1), img.RGBAAt(10, 120); next != below {
		t.Errorf("under the seam %v, want the part below's %v", next, below)
	}
}

// Under increased contrast the land of the map has a coastline.
func TestCoastline(t *testing.T) {
	land := new(landCache).outline()
	line := env.TokensFor(false, true).Outline
	count := func(contrast bool) int {
		var g ground
		var b globeBuffers
		tt := ui.NewTester(envtest.Themed(env.FormDesktop, func(c *ui.Context) {
			k := env.Tokens(c)
			ui.Box(c).Size(400, 300).Draw(func(pt *ui.Painter, r ui.Rect) {
				f := globeFit{lat: 30, lon: 100, R: 140, W: r.W, H: r.H, zoom: 1}
				g.draw(pt, &b, r, f.proj(0, 0, 140), land, k)
			})
		}), 400, 300)
		tt.SetPreferences(ui.Preferences{HighContrast: contrast})
		tt.Frame()
		return countColor(tt.Image(), tt.Image().Bounds(), line)
	}
	if with, without := count(true), count(false); with < 200 || without > with/10 {
		t.Errorf("coastline pixels: %d under increased contrast, %d without", with, without)
	}
}
