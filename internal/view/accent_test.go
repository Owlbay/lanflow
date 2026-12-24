package view

import (
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/view/env"
)

// The two accents of TestAccentLeavesNothingBehind, unlike any color of the
// app: the first one's all lie within a band of yellow-green. The default blue
// does not do, as Main has the same value.
var (
	limeAccent = [4]ui.Color{ui.Hex("#7FA800"), ui.Hex("#EEFF99"), ui.Hex("#A6D916"), ui.Hex("#D6F56B")}
	cyanAccent = [4]ui.Color{ui.Hex("#0093AD"), ui.Hex("#D0F9FF"), ui.Hex("#00B7D6"), ui.Hex("#8DEBFA")}
)

// limes counts the pixels of img whose hue is that of limeAccent: its colors,
// and what is mixed or made translucent of them.
func limes(img *image.RGBA) (n int, at image.Point) {
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			px := img.RGBAAt(x, y)
			r, g, b := int(px.R), int(px.G), int(px.B)
			// Hues of 69° to 87°, but for near grays.
			if g > r && r > b && g-b >= 40 && 100*(g-r) >= 15*(g-b) && 100*(g-r) <= 45*(g-b) {
				if n == 0 {
					at = image.Pt(x, y)
				}
				n++
			}
		}
	}
	return n, at
}

// plainAPI has no programs' icons, which are of any color.
type plainAPI struct{ *fake.Fake }

func (plainAPI) ProcessIcon(string) []byte { return nil }

// TestAccentLeavesNothingBehind: once the accent changes, while the app runs,
// nothing on any page is in the one before.
func TestAccentLeavesNothingBehind(t *testing.T) {
	type place struct {
		page env.Page
		arg  string
	}
	places := []place{{env.Overview, ""}, {env.Proxies, ""}, {env.Subs, ""}, {env.Aggregate, ""}, {env.Conns, ""}, {env.Capture, ""}, {env.Logs, ""},
		{env.Rules, ""}, {env.Net, ""}, {env.Stats, ""}, {env.Probe, ""}, {env.Settings, "general"}, {env.Settings, "proxy"}, {env.Settings, "dns"},
		{env.Settings, "sniffer"}, {env.Settings, "override"}, {env.Settings, "sync"}, {env.Settings, "kernel"}, {env.Settings, "advanced"}}
	for _, form := range []struct {
		name string
		opts Options
		w, h int
	}{{"desktop", Options{Mac: true, Sync: true}, DefaultWidth, DefaultHeight}, {"phone", Options{Mobile: true, Sync: true}, 390, 844}} {
		for _, dark := range []bool{false, true} {
			shown := false
			for _, pl := range places {
				name := form.name + " " + string(pl.page) + " " + pl.arg
				if dark {
					name += " dark"
				}
				t.Run(name, func(t *testing.T) {
					show := func(tt *ui.Tester) (int, image.Point) {
						tt.Frame()
						pass(tt, time.Second)
						tt.Frame()
						return limes(tt.Image())
					}
					defer env.TryAccent("lime", limeAccent, limeAccent)()
					s := New(plainAPI{fake.NewInstant()}, form.opts)
					t.Cleanup(s.Close)
					s.navigate(pl.page, pl.arg)
					tt := ui.NewTesterWith(s.View, form.w, form.h, ui.TesterOptions{Dark: dark})
					before, _ := show(tt)
					shown = shown || before > 0
					defer env.TryAccent("cyan", cyanAccent, cyanAccent)()
					if n, at := show(tt); n > 0 {
						t.Errorf("%d pixels of the accent before are left, from %v on, of %d", n, at, before)
					}
				})
			}
			if !shown {
				t.Errorf("%s, dark=%v: no page shows the accent: the test sees nothing", form.name, dark)
			}
		}
	}
}
