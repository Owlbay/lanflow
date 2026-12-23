package view

import (
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/view/env"
)

// TestConfirmDangerNotDefault checks that Enter cancels a dangerous
// confirmation rather than running it (docs/design.md §6.4), and runs one
// that is not dangerous.
func TestConfirmDangerNotDefault(t *testing.T) {
	for _, danger := range []bool{true, false} {
		_, s, tt := newTest(t)
		ran := false
		s.askReq(&confirmReq{title: "标题", body: "说明", ok: "执行", danger: danger, onOK: func() { ran = true }})
		tt.Frame()
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if ran == danger {
			t.Errorf("danger %v: Enter ran the action: %v", danger, ran)
		}
		if tt.HasText("说明") {
			t.Errorf("danger %v: the dialog is still open", danger)
		}
	}
}

// TestPhoneConfirm checks that a phone's confirmation has buttons of a
// finger's size, and that each does what it says.
func TestPhoneConfirm(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	for _, look := range []mobile.Look{mobile.Cupertino, mobile.Material} {
		mobile.SetLook(look)
		for _, press := range []string{"取消", "执行"} {
			_, s, tt := newPhoneTest(t)
			ran := false
			s.askReq(&confirmReq{title: "标题", body: "说明", ok: "执行", danger: true, onOK: func() { ran = true }})
			tt.Frame()
			for _, label := range []string{"取消", "执行"} {
				a, ok := tt.AccessByRole(ui.RoleButton, label)
				if !ok || a.Bounds.H < env.TouchSize {
					t.Errorf("button %q: found %v, height %v", label, ok, a.Bounds.H)
				}
			}
			click(t, tt, press)
			tt.Frame()
			if ran != (press == "执行") || tt.HasText("说明") {
				t.Errorf("%q: ran %v, open %v", press, ran, tt.HasText("说明"))
			}
		}
	}
}

// TestPhoneSegmentsFillTrack checks that a segment is as high as its track,
// not as its text.
func TestPhoneSegmentsFillTrack(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	for _, look := range []mobile.Look{mobile.Cupertino, mobile.Material} {
		mobile.SetLook(look)
		i := 0
		tt := ui.NewTester(func(c *ui.Context) { env.Segmented(c, "t", &i, "一", "二") }, 300, 100)
		tt.Frame()
		for _, label := range []string{"一", "二"} {
			if a, ok := tt.AccessByRole(ui.RoleTab, label); !ok || a.Bounds.H < 30 {
				t.Errorf("segment %q: found %v, height %v", label, ok, a.Bounds.H)
			}
		}
	}
}

// TestPhoneSegmentStrip checks that a segment strip is as high as a
// segmented control with segments of 34 at least, and that it scrolls to the
// chosen one without taking the strip back from a finger that scrolls on.
func TestPhoneSegmentStrip(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	labels := []string{"Domain", "Process", "Device", "Rule", "Outbound node", "Destination country"}
	last := len(labels) - 1
	for _, look := range []mobile.Look{mobile.Cupertino, mobile.Material} {
		mobile.SetLook(look)
		i := last
		var sc ui.ScrollState
		var strip, plain ui.Rect
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Fill().Children(func() {
				strip = env.SegmentStrip(c, "s", &i, &sc, labels...).LayoutBounds()
				plain = env.Segmented(c, "p", new(int), "一", "二").LayoutBounds()
			})
		}, 300, 200)
		settle := func() {
			for range 5 {
				tt.Frame()
			}
		}
		// A window wide enough for all of them gives the segments' widths:
		// AccessByRole reports a box as the strip clips it.
		full := map[string]float32{}
		wide := ui.NewTester(func(c *ui.Context) { env.SegmentStrip(c, "w", new(int), new(ui.ScrollState), labels...) }, 1000, 100)
		wide.Frame()
		for _, l := range labels {
			a, ok := wide.AccessByRole(ui.RoleTab, l)
			if !ok || a.Bounds.H < 34 || a.Bounds.W < 64 {
				t.Errorf("%v: segment %q: found %v, %+v", look, l, ok, a.Bounds)
			}
			full[l] = a.Bounds.W
		}
		visible := func(n int) {
			t.Helper()
			a, ok := tt.AccessByRole(ui.RoleTab, labels[n])
			if !ok || a.Bounds.H < 34 || a.Bounds.W < full[labels[n]]-0.5 {
				t.Errorf("%v: segment %q out of view: found %v, %+v, %v wide", look, labels[n], ok, a.Bounds, full[labels[n]])
			}
		}
		settle()
		if strip.H == 0 || strip.H != plain.H {
			t.Errorf("%v: strip %v high, segmented %v", look, strip.H, plain.H)
		}
		if sc.MaxX <= 0 {
			t.Fatalf("%v: the strip does not overflow", look)
		}
		visible(last)
		i = 0
		settle()
		visible(0)
		sc.X = sc.MaxX
		settle()
		if sc.X != sc.MaxX {
			t.Errorf("%v: the strip scrolled back to %v of %v", look, sc.X, sc.MaxX)
		}
		click(t, tt, labels[last])
		settle()
		if i != last {
			t.Errorf("%v: tapping chose %d", look, i)
		}
		visible(last)
	}
}

// TestMaterialBackgroundReachesEdges checks that the strip under Android's
// status bar has the page's color.
func TestMaterialBackgroundReachesEdges(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	mobile.SetLook(mobile.Material)
	for _, dark := range []bool{false, true} {
		_, _, tt := newPhoneTest(t)
		tt.SetDark(dark)
		tt.Frame()
		img := tt.Image()
		at := func(y int) color.RGBA { return img.RGBAAt(2, y) }
		if at(5) != at(60) {
			t.Errorf("dark %v: status bar strip %v, page %v", dark, at(5), at(60))
		}
	}
}
