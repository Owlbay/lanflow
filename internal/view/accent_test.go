package view

import (
	"fmt"
	"image"
	"image/color"
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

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
			if lime(img.RGBAAt(x, y)) {
				if n == 0 {
					at = image.Pt(x, y)
				}
				n++
			}
		}
	}
	return n, at
}

func lime(px color.RGBA) bool {
	r, g, b := int(px.R), int(px.G), int(px.B)
	// Hues of 69° to 87°, but for near grays.
	return g > r && r > b && g-b >= 40 && 100*(g-r) >= 15*(g-b) && 100*(g-r) <= 45*(g-b)
}

// closeLimes is limes without the edges of letters, which mix such a hue of
// other colors, all over a page where the system smooths text with ClearType.
// Drawn at four pixels a DIP what has the accent, be it a line or a letter, is
// at least three wide and high somewhere, and those edges are not. n counts
// squares of three by three; at is in DIPs.
func closeLimes(tt *ui.Tester) (n int, at image.Point) {
	const scale, side = 4, 3
	tt.SetScale(scale)
	defer tt.SetScale(1)
	img := tt.Image()
	b := img.Bounds()
	above, row := make([]int, b.Dx()+1), make([]int, b.Dx()+1) // the side of the largest square that ends there
	for y := range b.Dy() {
		for x := range b.Dx() {
			row[x+1] = 0
			if !lime(img.RGBAAt(x, y)) {
				continue
			}
			row[x+1] = min(row[x], above[x], above[x+1]) + 1
			if row[x+1] >= side {
				if n == 0 {
					at = image.Pt(x/scale, y/scale)
				}
				n++
			}
		}
		above, row = row, above
	}
	return n, at
}

// clearType reports whether text here has edges in color.
var clearType = sync.OnceValue(func() bool {
	img := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Background(ui.Hex("#FFFFFF")).Children(func() { ui.Text(c, "lili").TextColor(ui.Hex("#000000")) })
	}, 60, 40).Image()
	for i := 0; i < len(img.Pix); i += 4 {
		if img.Pix[i] != img.Pix[i+1] || img.Pix[i+1] != img.Pix[i+2] {
			return true
		}
	}
	return false
})

// TestCloseLimes: a line of one DIP and the smallest text in the accent are
// seen, on any system, and text in other colors is not.
func TestCloseLimes(t *testing.T) {
	lime, ink := limeAccent[0], ui.Hex("#1D1D1F")
	for _, tc := range []struct {
		name string
		draw func(c *ui.Context)
		seen bool
	}{
		{"a line", func(c *ui.Context) { ui.Box(c).Size(20, 1).Background(lime) }, true},
		{"text", func(c *ui.Context) { ui.Text(c, "lili 节点").FontSize(11).TextColor(lime) }, true},
		{"text of another color", func(c *ui.Context) { ui.Text(c, "lili 节点 WMX").FontSize(11).TextColor(ink) }, false},
	} {
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Fill().Padding(10).Background(ui.Hex("#FFFFFF")).Children(func() { tc.draw(c) })
		}, 200, 60)
		if n, at := closeLimes(tt); (n > 0) != tc.seen {
			t.Errorf("%s: %d squares, from %v on", tc.name, n, at)
		}
	}
}

// plainAPI has no programs' icons, which are of any color.
type plainAPI struct{ *fake.Fake }

func (plainAPI) ProcessIcon(string) []byte { return nil }

// TestAccentLeavesNothingBehind: once the accent changes, while the app runs,
// nothing on any page is in the one before.
func TestAccentLeavesNothingBehind(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	type place struct {
		page env.Page
		arg  string
	}
	places := []place{{env.Overview, ""}, {env.Proxies, ""}, {env.Subs, ""}, {env.Aggregate, ""}, {env.Conns, ""}, {env.Capture, ""}, {env.Logs, ""},
		{env.Rules, ""}, {env.Net, ""}, {env.Stats, ""}, {env.Probe, ""}, {env.Settings, "general"}, {env.Settings, "theme"}, {env.Settings, "proxy"}, {env.Settings, "dns"},
		{env.Settings, "sniffer"}, {env.Settings, "override"}, {env.Settings, "sync"}, {env.Settings, "kernel"}, {env.Settings, "advanced"}}
	for _, form := range []struct {
		name string
		opts Options
		w, h int
		look mobile.Look
	}{
		{"desktop", Options{Mac: true, Sync: true}, DefaultWidth, DefaultHeight, mobile.Cupertino},
		{"phone", Options{Mobile: true, Sync: true}, 390, 844, mobile.Cupertino},
		{"android phone", Options{Mobile: true, Sync: true}, 390, 844, mobile.Material},
	} {
		mobile.SetLook(form.look)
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
						n, at := limes(tt.Image())
						if n > 0 && clearType() {
							n, at = closeLimes(tt)
						}
						return n, at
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
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	mobile.SetLook(mobile.Cupertino)
	over := regexp.MustCompile(`dialog-|menu|palette|toast-|-add$|-new$|-edit|-export$|-test$|more$|capture-detail|capture-editor|conns-detail`)
	frame := func(tt *ui.Tester) *image.RGBA {
		tt.Frame()
		pass(tt, time.Second)
		tt.Frame()
		return drawn(tt)
	}
	// change shows open's window in the first accent, then in the second.
	change := func(t *testing.T, open func(t *testing.T) *ui.Tester) (before int) {
		defer env.TryAccent("lime", limeAccent, limeAccent)()
		tt := open(t)
		if before, _ = limes(frame(tt)); before > 0 && clearType() {
			before, _ = closeLimes(tt)
		}
		defer env.TryAccent("cyan", cyanAccent, cyanAccent)()
		if n, at := limes(frame(tt)); n > 0 {
			// The edge of a letter may mix such a color of others, and a picture
			// have it, as 🍏 has: what opens in the second accent has them too.
			own := 0
			if clearType() {
				if n, at = closeLimes(tt); n > 0 {
					fresh := open(t)
					frame(fresh)
					own, _ = closeLimes(fresh)
				}
			} else {
				own, _ = limes(frame(open(t)))
			}
			if n > own {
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
						ready := false
						tt := ui.NewTesterWith(func(c *ui.Context) {
							if ready {
								s.View(c)
							}
						}, form.w, form.h, ui.TesterOptions{Dark: dark})
						sketch(t, tt)
						ready = true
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
