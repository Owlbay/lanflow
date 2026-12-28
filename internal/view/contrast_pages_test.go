package view

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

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

// The tray panel, in light and dark: its texts can be read, and the row the keys
// are at has a ring. Under increased contrast its card and its switches have an
// outline, and those that are on can be told from those that are off.
func TestTrayPanelContrast(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, more := range []bool{false, true} {
			t.Run(fmt.Sprintf("dark=%v,more=%v", dark, more), func(t *testing.T) { trayContrast(t, dark, more) })
		}
	}
}

func trayContrast(t *testing.T, dark, more bool) {
	k := env.TokensFor(dark, more)
	near := func(tt *ui.Tester, x, y int, col ui.Color) bool {
		px := tt.Image().RGBAAt(x, y)
		return max(abs(int(px.R)-int(col.R)), abs(int(px.G)-int(col.G)), abs(int(px.B)-int(col.B))) < 16
	}
	for _, tc := range []struct {
		state string
		scale float32
	}{
		{"running", 1}, {"direct", 1}, {"groups", 1}, {"auto-fixed-down", 1}, {"search-none", 1}, {"keys", 1},
		{"keys", 1.03}, // the list ends between two pixels, as with the fonts of Windows
	} {
		state := tc.state
		sh := trayState(state)
		sh.os = "windows" // without the material what is under a text is known
		sh.pref = ui.Preferences{HighContrast: more, TextScale: tc.scale}
		tt := sh.open(t, dark)
		all := tt.AccessAll()
		at := func(role ui.Role, name string) ui.Rect {
			t.Helper()
			a, ok := tt.AccessByRole(role, name)
			if !ok {
				t.Fatalf("%s: no %q: %q", state, name, tt.Texts())
			}
			return a.Bounds
		}
		top := at(ui.RoleRadio, "规则")
		seen := 0
		for _, e := range layoutOf(tt) { // what is on the card of the nodes
			if e.text == "" || e.box.Y < top.Y+top.H+20 || e.box.Y > float32(tt.Image().Bounds().Dy())-50 || e.box.W < 1 {
				continue
			}
			ground := k.Card
			if e.ink == k.MarkText || e.text == "不可用" {
				ground = k.WarnSoft
			}
			if state == "keys" && e.text == "Tokyo 072" {
				ground = k.Track
			}
			seen++
			if got := contrastOf(e.ink, ground); got < 4.5 {
				t.Errorf("%s: %q has a contrast of %.1f", state, e.text, got)
			}
		}
		if seen < 1 {
			t.Errorf("%s: no text on the card", state)
		}
		switch state {
		case "running":
			// The card's edge, beside the first row.
			b := at(ui.RoleButton, "香港 01")
			if got := near(tt, trayPanelPad, int(b.Y+b.H/2), k.Outline); got != more {
				t.Errorf("the card has an outline: %v", got)
			}
			for _, sw := range []struct {
				label string
				on    bool
			}{{"内核开关", true}, {"系统代理", true}, {"TUN 模式", false}} {
				b := at(ui.RoleSwitch, sw.label)
				mid := int(b.Y + b.H/2)
				if more && (!near(tt, int(b.X), mid, k.SwitchOutline) || !near(tt, int(b.X+b.W)-1, mid, k.SwitchOutline)) {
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
		case "keys":
			b := at(ui.RoleButton, "Tokyo 072")
			x, y := int(b.X)+20, int(b.Y+0.5)
			if !near(tt, x, y, k.Focus) && !near(tt, x, y+1, k.Focus) {
				t.Errorf("no ring around the row of the keys: %v", tt.Image().RGBAAt(x, y))
			}
			if !isColor(tt, x, y+5, k.Track) {
				t.Errorf("no ground under the row of the keys: %v", tt.Image().RGBAAt(x, y+5))
			}
			b = at(ui.RoleButton, "Tokyo 070")
			if isColor(tt, int(b.X)+20, int(b.Y)+5, k.Track) {
				t.Error("the node in use has the ground of the keys")
			}
			// More lies below: the last row fades, or a line says so.
			i := slices.IndexFunc(all, func(a ui.AccessInfo) bool { return a.Role == ui.RoleList })
			list := all[i].Bounds
			if got := near(tt, int(list.X)+100, int(list.Y+list.H+0.5)-1, k.Outline); got != more {
				t.Errorf("a line under the list: %v", got)
			}
		}
	}
}

func abs(n int) int { return max(n, -n) }
