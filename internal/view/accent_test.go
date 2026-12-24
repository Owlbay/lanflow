package view

import (
	"fmt"
	"image"
	"regexp"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/view/env"
	"lanflow/internal/view/subs"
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
					leap(t, tt)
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

// TestAccentLeavesNothingOver is TestAccentLeavesNothingBehind for what lies
// over a page, as it stays open while the accent changes, and for the tray's
// panel.
func TestAccentLeavesNothingOver(t *testing.T) {
	if raceEnabled {
		t.Skip("many whole windows; TestAccentLeavesNothingBehind runs the same code")
	}
	over := regexp.MustCompile(`dialog-|menu|palette|toast-|-add$|-new$|-edit|-export$|-test$|more$|capture-detail|capture-editor|conns-detail`)
	frame := func(tt *ui.Tester) *image.RGBA {
		tt.Frame()
		pass(tt, time.Second)
		tt.Frame()
		return tt.Image()
	}
	// change shows open's window in the first accent, then in the second.
	change := func(t *testing.T, open func(t *testing.T) *ui.Tester) (before int) {
		defer env.TryAccent("lime", limeAccent, limeAccent)()
		tt := open(t)
		before, _ = limes(frame(tt))
		defer env.TryAccent("cyan", cyanAccent, cyanAccent)()
		if n, at := limes(frame(tt)); n > 0 {
			// The edge of a letter may mix such a color of others.
			if own, _ := limes(frame(open(t))); n > own {
				t.Errorf("%d pixels of the accent before are left, from %v on, of %d", n-own, at, before)
			}
		}
		return before
	}
	for _, form := range []struct {
		name string
		list []snapshot
		opts Options
		w, h int
	}{{"desktop", snapshots, Options{Mac: true, Sync: true}, DefaultWidth, DefaultHeight}, {"phone", phoneSnapshots, Options{Mobile: true, Sync: true}, 390, 844}} {
		for _, dark := range []bool{false, true} {
			opened, shown := 0, 0
			for _, sh := range form.list {
				if sh.prep == nil || !over.MatchString(sh.name) {
					continue
				}
				t.Run(fmt.Sprintf("%s %s dark=%v", form.name, sh.name, dark), func(t *testing.T) {
					opened++
					before := change(t, func(t *testing.T) *ui.Tester {
						api := fake.NewInstant()
						s := New(plainAPI{api}, form.opts)
						t.Cleanup(s.Close)
						s.getPage(env.Subs).(*subs.Page).SetAsync(func(fn func()) { fn() }, func() (string, bool) { return "/tmp/test-config.yaml", true })
						tt := ui.NewTesterWith(s.View, form.w, form.h, ui.TesterOptions{Dark: dark})
						s.navigate(sh.page, sh.arg)
						tt.Frame()
						sh.prep(t, api, s, tt)
						return tt
					})
					if before > 0 {
						shown++
					}
				})
			}
			if opened > 0 && shown == 0 {
				t.Errorf("%s, dark=%v: nothing shows the accent: the test sees nothing", form.name, dark)
			}
		}
	}
	for name, prep := range map[string]func(p *trayPanel){
		"nodes":  func(*trayPanel) {},
		"groups": func(p *trayPanel) { p.groupView = true },
	} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("tray %s dark=%v", name, dark), func(t *testing.T) {
				before := change(t, func(t *testing.T) *ui.Tester {
					api := fake.NewInstant()
					if err := api.StartCore(); err != nil {
						t.Fatal(err)
					}
					_, p, tt := newTrayPanelTester(t, api, true)
					tt.SetDark(dark)
					prep(p)
					return tt
				})
				if before == 0 {
					t.Error("the panel does not show the accent: the test sees nothing")
				}
			})
		}
	}
}
