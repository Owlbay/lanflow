package stats

import (
	"image"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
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

// The parts a bar stacks have a seam of the card's color between them.
func TestBarSeams(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	p := New(e)
	var card ui.Color
	tt := ui.NewTester(envtest.Themed(env.FormDesktop, func(c *ui.Context) {
		card = env.Tokens(c).Card
		plot := ui.Box(c).Size(100, 100).Background(card)
		p.drawBars(c, plot, &routePalette{}, model.TrafficStats{Hourly: true, Series: []model.StatsPoint{{Upload: 50, Download: 50}}}, -1)
	}), 100, 100)
	tt.Frame()
	// The middle column of the bar, about its middle: blue, a line of card,
	// purple.
	if n := countColor(tt.Image(), image.Rect(50, 45, 51, 56), card); n != 1 {
		t.Errorf("%d card pixels between the parts, want the seam's one", n)
	}
	tt.SetScale(2)
	tt.Frame()
	checkSeam(t, tt.Image(), 100, 90, 110, card)
}

// checkSeam reads column x of a 2x picture about a seam: two pixels of the
// card's color, and right under them the part below, with nothing of the one
// above between.
func checkSeam(t *testing.T, img *image.RGBA, x, top, bottom int, card ui.Color) {
	t.Helper()
	var rows []int
	for y := top; y < bottom; y++ {
		if countColor(img, image.Rect(x, y, x+1, y+1), card) == 1 {
			rows = append(rows, y)
		}
	}
	if len(rows) != 2 || rows[1] != rows[0]+1 {
		t.Fatalf("card rows %v at 2x, want the seam's two", rows)
	}
	if next, below := img.RGBAAt(x, rows[1]+1), img.RGBAAt(x, bottom); next != below {
		t.Errorf("under the seam %v, want the part below's %v", next, below)
	}
}

// Reading a bar fades the dot of what it has none of, not the words.
func TestLegendFadesOnlyDot(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	p := New(e)
	var muted ui.Color
	series := []model.StatsPoint{{Download: 50, Upload: 50}, {Download: 50}}
	tt := ui.NewTester(envtest.Themed(env.FormDesktop, func(c *ui.Context) {
		muted = env.Tokens(c).Muted
		p.legend(c, &routePalette{}, series, 1)
	}), 400, 60)
	tt.SetScale(3)
	tt.Frame()
	r, ok := tt.Find("上传")
	if !ok {
		t.Fatalf("no 上传: %q", tt.Texts())
	}
	img := tt.Image()
	if countColor(img, image.Rect(int(r.X*3), int(r.Y*3), int((r.X+r.W)*3), int((r.Y+r.H)*3)), muted) == 0 {
		t.Error("the name of what the bar has none of is faded")
	}
}

// Under increased contrast a row of the phone's list has the card's outline.
func TestPhoneRowOutline(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	p := New(e)
	var line ui.Color
	tt := ui.NewTester(envtest.Themed(env.FormPhone, func(c *ui.Context) {
		line = env.Tokens(c).Outline
		ui.Column(c).Padding(0, 16).Children(func() {
			p.row(c, &routePalette{}, row{name: "a"}, true, true)
		})
	}), 390, 200)
	tt.SetPreferences(ui.Preferences{HighContrast: true})
	tt.Frame()
	a, ok := tt.Access("a")
	if !ok {
		t.Fatal("no row")
	}
	px := tt.Image().RGBAAt(16, int(a.Bounds.Y+a.Bounds.H/2))
	if int(px.R) > int(line.R)+16 {
		t.Errorf("no outline at the row's edge: %v", px)
	}
}
