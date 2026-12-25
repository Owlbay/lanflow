package view

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/view/env"
)

func isColor(tt *ui.Tester, x, y int, col ui.Color) bool {
	px := tt.Image().RGBAAt(x, y)
	return px.R == col.R && px.G == col.G && px.B == col.B
}

// Under increased contrast the chosen item of the sidebar has an outline.
func TestSidebarSelectedOutline(t *testing.T) {
	_, s, tt := newTest(t)
	s.navigate(env.Rules, "")
	tt.SetPreferences(ui.Preferences{HighContrast: true})
	tt.Frame()
	pass(tt, time.Second)
	tt.Frame()
	a, ok := tt.Access(env.Title(env.Rules))
	if !ok {
		t.Fatal("no item")
	}
	b := a.Bounds
	if !isColor(tt, int(b.X), int(b.Y+b.H/2), env.TokensFor(false, true).Outline) {
		t.Errorf("no outline at the edge of %+v", b)
	}
}

// Under increased contrast the lists of a phone are cards with an outline.
func TestPhoneListOutline(t *testing.T) {
	api, s, tt := newPhoneTest(t)
	if err := api.SetCapture(true); err != nil {
		t.Fatal(err)
	}
	tt.SetPreferences(ui.Preferences{HighContrast: true})
	line := env.TokensFor(false, true).Outline
	for _, at := range []struct {
		page env.Page
		row  func() string
	}{
		{env.Capture, func() string { return api.CaptureFlows()[0].Host }},
		{env.Conns, func() string {
			for _, cn := range api.Connections() {
				if r, ok := tt.Find(cn.Host); ok && r.Y < 700 {
					return cn.Host
				}
			}
			return ""
		}},
		{env.Rules, func() string { return api.CustomRules()[0].Payload }},
	} {
		s.navigate(at.page, "")
		tt.Frame()
		pass(tt, time.Second)
		tt.Frame()
		name := at.row()
		r, ok := tt.Find(name)
		if !ok || r.Y > 800 {
			t.Errorf("%s: %q not shown at %v: %q", at.page, name, r, tt.Texts())
			continue
		}
		// At a phone page's padding, somewhere beside the row: a corner's
		// curve blends the outline where it is not straight.
		best := 255
		for y := int(r.Y); y < int(r.Y)+40; y++ {
			px := tt.Image().RGBAAt(16, y)
			best = min(best, max(abs(int(px.R)-int(line.R)), abs(int(px.B)-int(line.B))))
		}
		if best > 8 {
			t.Errorf("%s: no outline beside %q (off by %d)", at.page, name, best)
		}
	}
}

// Under increased contrast the tray panel's switches that are on can be told
// from those that are off, and so can a chosen node's circle from the others.
func TestTrayPanelContrast(t *testing.T) {
	api := fake.NewInstant()
	if err := api.StartCore(); err != nil {
		t.Fatal(err)
	}
	_, _, tt := newTrayPanelTester(t, api, true)
	tt.SetPreferences(ui.Preferences{HighContrast: true})
	tt.Frame()
	k := env.TokensFor(false, true)
	pass(tt, time.Second) // the switches are where they go
	// The end of a pill is a curve, whose outermost pixel is not quite full.
	outlined := func(x, y int) bool {
		px, line := tt.Image().RGBAAt(x, y), k.SwitchOutline
		return max(abs(int(px.R)-int(line.R)), abs(int(px.G)-int(line.G)), abs(int(px.B)-int(line.B))) < 16
	}
	for _, sw := range []struct {
		label string
		on    bool
	}{{"内核开关", true}, {"系统代理", true}, {"TUN 模式", false}} {
		b := traySwitch(t, tt, sw.label).Bounds
		mid := int(b.Y + b.H/2)
		if !outlined(int(b.X), mid) || !outlined(int(b.X+b.W)-1, mid) {
			t.Errorf("%s has no outline", sw.label)
		}
		// The end its knob is not at.
		x := int(b.X+b.W) - 6
		if sw.on {
			x = int(b.X) + 6
		}
		if isColor(tt, x, mid, k.Accent) != sw.on {
			t.Errorf("%s: its groove does not say that on is %v", sw.label, sw.on)
		}
	}
	a, ok := tt.Access("香港 01")
	if !ok {
		t.Fatalf("no node: %q", tt.Texts())
	}
	b, ring := a.Bounds, 0
	for x := int(b.X); x < int(b.X)+10; x++ {
		for y := int(b.Y + b.H/2 - 5); y < int(b.Y+b.H/2+5); y++ {
			if isColor(tt, x, y, k.Off) {
				ring++
			}
		}
	}
	if ring < 4 {
		t.Errorf("%d pixels of the circle of a node not chosen are in Off", ring)
	}
}

func abs(n int) int { return max(n, -n) }
