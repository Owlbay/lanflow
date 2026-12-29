package trayart

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"testing"

	"lanflow/internal/model"
)

func TestRate(t *testing.T) {
	cases := map[int64]string{0: "  0B", 512: "512B", 1536: "1.5K", 12 * 1024: " 12K", 1300 * 1024: "1.3M", 45 << 20: " 45M", 1 << 30: "1.0G"}
	for b, want := range cases {
		if got := Rate(b); got != want {
			t.Errorf("Rate(%d) = %q, want %q", b, got, want)
		}
	}
	if got := Speed(12*1024, 1300*1024); got != "↓1.3M ↑ 12K" {
		t.Errorf("Speed = %q", got)
	}
}

func TestPNGStates(t *testing.T) {
	for _, ink := range []Ink{{}, {Dark: true}, {Windows: true}, {Windows: true, Dark: true}} {
		for st := Off; st <= Error; st++ {
			for _, l := range []Look{{State: st}, {State: st, TUN: true}, {State: st, Capture: true}, {State: st, Graph: make([]float64, GraphBars)}} {
				b := PNG(l, ink)
				img, err := png.Decode(bytes.NewReader(b))
				if err != nil {
					t.Fatalf("%+v: %v", l, err)
				}
				if h := img.Bounds().Dy(); h != 36 {
					t.Errorf("%+v: height %d", l, h)
				}
				if l.Graph != nil && img.Bounds().Dx() <= 36 {
					t.Errorf("graph icon not wider: %d", img.Bounds().Dx())
				}
			}
		}
	}
}

func TestPNGTUNColor(t *testing.T) {
	if (Look{State: On}).Key() == (Look{State: On, TUN: true}).Key() {
		t.Fatal("Look.Key() must distinguish TUN on vs off")
	}
	for _, ink := range []Ink{{}, {Dark: true}, {Windows: true}, {Windows: true, Dark: true}} {
		normal := PNG(Look{State: On}, ink)
		tun := PNG(Look{State: On, TUN: true}, ink)
		if bytes.Equal(normal, tun) {
			t.Fatalf("ink=%+v: TUN icon bytes identical to non-TUN icon", ink)
		}
		img, err := png.Decode(bytes.NewReader(tun))
		if err != nil {
			t.Fatalf("ink=%+v: decode tun png: %v", ink, err)
		}
		want := tunColor(ink.Dark)
		matched := false
		b := img.Bounds()
		for y := b.Min.Y; y < b.Max.Y && !matched; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
				if c.A == 255 && c.R == want.R && c.G == want.G && c.B == want.B {
					matched = true
					break
				}
			}
		}
		if !matched {
			t.Errorf("ink=%+v: expected TUN colour %v in rendered icon", ink, want)
		}
		// Stopped state must not use the TUN colour even if TUN flag is set.
		off := PNG(Look{State: Off}, ink)
		offTUN := PNG(Look{State: Off, TUN: true}, ink)
		if !bytes.Equal(off, offTUN) {
			t.Errorf("ink=%+v: Off state should not change colour when TUN=true", ink)
		}
	}
}

// TestWindowsMark: the solid part of the mark shows on both taskbars at 3:1,
// whatever the system's accent is.
func TestWindowsMark(t *testing.T) {
	lum := func(c color.NRGBA) float64 {
		f := func(v uint8) float64 {
			s := float64(v) / 255
			if s <= 0.04045 {
				return s / 12.92
			}
			return math.Pow((s+0.055)/1.055, 2.4)
		}
		return 0.2126*f(c.R) + 0.7152*f(c.G) + 0.0722*f(c.B)
	}
	for _, dark := range []bool{false, true} {
		bar := color.NRGBA{0xF3, 0xF3, 0xF3, 255}
		if dark {
			bar = color.NRGBA{0x20, 0x20, 0x20, 255}
		}
		for _, l := range []Look{{State: On}, {State: Half}, {State: On, TUN: true}} {
			img := Render(l, Ink{Windows: true, Dark: dark})
			var mark color.NRGBA // the body, solid in all three
			for y := 16; y < 21; y++ {
				if c := color.NRGBAModel.Convert(img.At(18, y)).(color.NRGBA); c.A > mark.A {
					mark = c
				}
			}
			a, b := lum(mark), lum(bar)
			if r := (max(a, b) + 0.05) / (min(a, b) + 0.05); mark.A != 255 || r < 3 {
				t.Errorf("dark=%v %+v: %v on the taskbar is %.2f:1", dark, l, mark, r)
			}
		}
	}
}

// TestFaintByBar: the waves of a stopped icon are more opaque on a dark bar
// than on a light one.
func TestFaintByBar(t *testing.T) {
	for _, windows := range []bool{false, true} {
		var seen [2]int // the most opaque pixel: light bar, dark bar
		for i, dark := range []bool{false, true} {
			img := Render(Look{State: Off}, Ink{Windows: windows, Dark: dark})
			for y := range 36 {
				for x := range 36 {
					_, _, _, a := img.At(x, y).RGBA()
					seen[i] = max(seen[i], int(a>>8))
				}
			}
		}
		// 0.34 and 0.38 of 255, give or take the rasterizer's rounding.
		if seen[1] <= seen[0] || math.Abs(float64(seen[0])-0.34*255) > 1 || math.Abs(float64(seen[1])-0.38*255) > 1 {
			t.Errorf("windows=%v: alpha %d on a light bar, %d on a dark one", windows, seen[0], seen[1])
		}
	}
}

// TestSpeedIsPlain: the speeds beside the icon are black or white, also while
// TUN colors the mark.
func TestSpeedIsPlain(t *testing.T) {
	for _, dark := range []bool{false, true} {
		l := Look{State: On, TUN: true, SpeedLines: [2]string{"9.75 KB/s", "1.32 MB/s"}}
		img := Render(l, Ink{Dark: dark})
		want, seen := plainColor(dark), false
		b := img.Bounds()
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Max.X - int(speedW*2); x < b.Max.X; x++ {
				c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
				if c.A == 0 {
					continue
				}
				seen = true
				if c.R != want.R || c.G != want.G || c.B != want.B {
					t.Fatalf("dark=%v: the speed has %v at %d,%d", dark, c, x, y)
				}
			}
		}
		if !seen {
			t.Errorf("dark=%v: no speed drawn", dark)
		}
	}
}

func TestStateOf(t *testing.T) {
	run := model.CoreRunning
	for _, c := range []struct {
		st   model.Status
		want State
	}{
		{model.Status{Core: run, SystemProxy: true}, On},
		{model.Status{Core: run, TUN: true}, On}, // TUN takes traffic over too
		{model.Status{Core: run}, Half},
		{model.Status{Core: model.CoreStarting}, Half},
		{model.Status{Core: model.CoreError}, Error},
		{model.Status{}, Off},
	} {
		if got := StateOf(c.st); got != c.want {
			t.Errorf("%+v: %v, want %v", c.st, got, c.want)
		}
	}
}

func TestGraph(t *testing.T) {
	g := Graph(nil, nil)
	if len(g) != GraphBars {
		t.Fatalf("len %d", len(g))
	}
	for _, v := range g {
		if v != 0 {
			t.Fatalf("idle graph %v", g)
		}
	}
	g = Graph([]int64{0, 0, 0}, []int64{100 << 10, 0, 400 << 10})
	if g[GraphBars-1] != 1 || g[GraphBars-3] != 0.5 || g[GraphBars-2] != 0 {
		t.Fatalf("%v", g)
	}
	// tiny traffic stays low against the 32 KiB floor
	if g := Graph(nil, []int64{1 << 10}); g[GraphBars-1] > 0.2 {
		t.Fatalf("noise %v", g)
	}
}

func TestTitle(t *testing.T) {
	st := model.Status{Core: model.CoreRunning, Mode: model.ModeGlobal, Up: 12 << 10, Down: 1300 << 10}
	set := model.Settings{TraySpeed: model.TraySpeedBoth}
	if got := Title(st, "香港 01", set); got != "↓1.3M ↑ 12K" {
		t.Errorf("default %q", got)
	}
	set.TraySpeed = model.TraySpeedDown
	if got := Title(st, "", set); got != "↓1.3M" {
		t.Errorf("down %q", got)
	}
	set = model.Settings{TraySpeed: model.TraySpeedOff, TrayNode: true, TrayMode: true}
	if got := Title(st, "一个非常非常长的节点名称超过十二个字", set); got != "全局  一个非常非…超过十二个字" {
		t.Errorf("mode+node %q", got)
	}
	st.Mode = model.ModeRule
	if got := Title(st, "HK", set); got != "HK" {
		t.Errorf("rule mode hidden %q", got)
	}
	if got := Title(model.Status{}, "HK", set); got != "" {
		t.Errorf("stopped %q", got)
	}
}

// TestPreview writes a contact sheet of the icons to $TRAY_PREVIEW.
func TestPreview(t *testing.T) {
	out := os.Getenv("TRAY_PREVIEW")
	if out == "" {
		t.Skip("set TRAY_PREVIEW to a .png path")
	}
	g := Graph([]int64{0, 0, 1e3, 5e3, 2e4, 8e4, 2e5, 4e5, 3e5, 9e4, 3e4, 1e5, 6e5, 2e5}, []int64{0, 1e3, 3e4, 9e4, 3e5, 9e5, 2e6, 1.5e6, 8e5, 2e5, 9e4, 5e5, 2.4e6, 1e6})
	looks := []Look{
		{State: Off},
		{State: Half},
		{State: On},
		{State: Error},
		{State: On, Capture: true},
		{State: Half, Capture: true},
		{State: On, TUN: true},
		{State: On, SpeedLines: [2]string{"0 B/s", "0 B/s"}},
		{State: On, SpeedLines: [2]string{"9.8 KB/s", "1.3 MB/s"}},
		{State: On, SpeedLines: [2]string{"512 B/s", "45 MB/s"}},
		{State: On, Graph: g},
	}
	W := 1100
	canvas := image.NewNRGBA(image.Rect(0, 0, W, 160))
	for i, dark := range []bool{false, true} {
		bg := color.NRGBA{236, 236, 236, 255}
		if dark {
			bg = color.NRGBA{40, 40, 42, 255}
		}
		draw.Draw(canvas, image.Rect(0, i*80, W, i*80+80), &image.Uniform{bg}, image.Point{}, draw.Src)
		x := 20
		for _, l := range looks {
			im, err := png.Decode(bytes.NewReader(PNG(l, Ink{Dark: dark})))
			if err != nil {
				t.Fatal(err)
			}
			w := im.Bounds().Dx()
			draw.Draw(canvas, image.Rect(x, i*80+22, x+w, i*80+58), im, image.Point{}, draw.Over)
			x += w + 24
		}
	}
	var buf bytes.Buffer
	png.Encode(&buf, canvas)
	if err := os.WriteFile(out, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}
