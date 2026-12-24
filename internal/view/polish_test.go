package view

import (
	"image/color"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// TestConfirmDefaultsToCancel checks that Enter cancels a confirmation
// rather than running it, dangerous or not (specs/ui-redesign §5).
func TestConfirmDefaultsToCancel(t *testing.T) {
	for _, danger := range []bool{true, false} {
		_, s, tt := newSketch(t)
		ran := false
		s.askReq(&confirmReq{title: "标题", body: "说明", ok: "执行", danger: danger, onOK: func() { ran = true }})
		tt.Frame()
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if ran {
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
			_, s, tt := newPhoneSketch(t)
			ran := false
			s.askReq(&confirmReq{title: "标题", body: "说明", ok: "执行", danger: true, onOK: func() { ran = true }})
			tt.Frame()
			pass(tt, time.Second) // it comes in from smaller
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

// TestPhoneSegmentStrip checks that a segment strip is as high as a
// segmented control, in both looks, and that it scrolls to the chosen one
// without taking the strip back from a finger that scrolls on.
func TestPhoneSegmentStrip(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	labels := []string{"Domain", "Process", "Device", "Rule", "Outbound node", "Destination country"}
	last := len(labels) - 1
	for _, look := range []mobile.Look{mobile.Cupertino, mobile.Material} {
		mobile.SetLook(look)
		i := last
		var sc ui.ScrollState
		var strip, plain ui.Rect
		tt := ui.NewTester(envtest.Themed(env.FormPhone, func(c *ui.Context) {
			ui.Column(c).Fill().Children(func() {
				strip = env.SegmentStrip(c, "s", &i, &sc, labels...).LayoutBounds()
				plain = env.Segment(c, []string{"一", "二"}, 0, nil).LayoutBounds()
			})
		}), 300, 200)
		settle := func() {
			for range 5 {
				tt.Frame()
			}
		}
		// A window wide enough for all of them gives the segments' widths:
		// AccessByRole reports a box as the strip clips it.
		full := map[string]float32{}
		wide := ui.NewTester(envtest.Themed(env.FormPhone, func(c *ui.Context) { env.SegmentStrip(c, "w", new(int), new(ui.ScrollState), labels...) }), 1000, 100)
		wide.Frame()
		for _, l := range labels {
			a, ok := wide.AccessByRole(ui.RoleRadio, l)
			if !ok || a.Bounds.H < env.TouchSize || a.Bounds.W < env.TouchSize {
				t.Errorf("%v: segment %q: found %v, %+v", look, l, ok, a.Bounds)
			}
			full[l] = a.Bounds.W
		}
		visible := func(n int) {
			t.Helper()
			a, ok := tt.AccessByRole(ui.RoleRadio, labels[n])
			if !ok || a.Bounds.H < env.TouchSize || a.Bounds.W < full[labels[n]]-0.5 {
				t.Errorf("%v: segment %q out of view: found %v, %+v, %v wide", look, labels[n], ok, a.Bounds, full[labels[n]])
			}
			// Clear of the fading edges, 36 wide, but where the strip is at
			// its end.
			if sc.X > 0.5 && a.Bounds.X < strip.X+35.5 || sc.X < sc.MaxX-0.5 && a.Bounds.X+a.Bounds.W > strip.X+strip.W-35.5 {
				t.Errorf("%v: segment %q under a fade: %+v in %+v, at %v of %v", look, labels[n], a.Bounds, strip, sc.X, sc.MaxX)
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

// TestPhoneSegmentStripFades checks that a side of a strip with more to
// scroll to fades out under a chevron, that the others do not, and that a
// tap on a chevron chooses the segment under it.
func TestPhoneSegmentStripFades(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	// Dashes join into a line, so every column of a label has ink.
	long := strings.Repeat("—", 10)
	labels := []string{long + "一", long + "二", long + "三", long + "四"}
	for _, look := range []mobile.Look{mobile.Cupertino, mobile.Material} {
		for _, dark := range []bool{false, true} {
			mobile.SetLook(look)
			const inset = 3 // the track's padding
			render := func(width int, i *int, sc *ui.ScrollState, labels []string) (*ui.Tester, *ui.Rect) {
				strip := new(ui.Rect)
				tt := ui.NewTester(envtest.Themed(env.FormPhone, func(c *ui.Context) {
					*strip = env.SegmentStrip(c, "s", i, sc, labels...).LayoutBounds()
				}), width, 60)
				tt.SetDark(dark)
				for range 5 {
					tt.Frame()
				}
				return tt, strip
			}
			const plain = 80
			// ink is how much the pixels differ in the columns from x to
			// x+w of the strip's labels.
			ink := func(tt *ui.Tester, strip *ui.Rect, x, w float32) int {
				img := tt.Image()
				k := float32(img.Bounds().Dx()) / (strip.X*2 + strip.W)
				lo, hi := 1<<20, 0
				for px := int(x * k); px < int((x+w)*k); px++ {
					for py := int((strip.Y + 11) * k); py < int((strip.Y+strip.H-11)*k); py++ {
						c := img.RGBAAt(px, py)
						v := int(c.R) + int(c.G) + int(c.B)
						lo, hi = min(lo, v), max(hi, v)
					}
				}
				return hi - lo
			}
			// arrow is the ink just above the labels' lines in the columns
			// where the chevron of a side would be, 4 to 8 into its box, which
			// is 4 from the track's end.
			arrow := func(tt *ui.Tester, strip *ui.Rect, right bool) int {
				img := tt.Image()
				k := float32(img.Bounds().Dx()) / (strip.X*2 + strip.W)
				x := strip.X + 8
				if right {
					x = strip.X + strip.W - 12
				}
				mid := strip.Y + strip.H/2
				lo, hi := 1<<20, 0
				for px := int(x * k); px < int((x+4)*k); px++ {
					for py := int((mid - 4) * k); py < int((mid-2)*k); py++ {
						c := img.RGBAAt(px, py)
						v := int(c.R) + int(c.G) + int(c.B)
						lo, hi = min(lo, v), max(hi, v)
					}
				}
				return hi - lo
			}
			arrows := func(tt *ui.Tester, strip *ui.Rect, at string, left, right bool) {
				t.Helper()
				l, r := arrow(tt, strip, false), arrow(tt, strip, true)
				if (l >= plain) != left || (r >= plain) != right {
					t.Errorf("%v dark %v: chevrons %s: %d left, %d right", look, dark, at, l, r)
				}
			}

			i := 0
			var sc ui.ScrollState
			tt, strip := render(300, &i, &sc, labels)
			left, right := strip.X, strip.X+strip.W
			// The first segment's line starts 17 in; the second is cut off
			// at the right.
			if v := ink(tt, strip, left+18, 3); v < plain {
				t.Errorf("%v dark %v: faded at the left of the start: %d", look, dark, v)
			}
			// Beside the chevron, whose room the fade starts from.
			if in, edge := ink(tt, strip, right-34, 3), ink(tt, strip, right-17.5, 1.5); in < plain || edge > in/4 {
				t.Errorf("%v dark %v: no fade at the right: %d inside, %d at the edge", look, dark, in, edge)
			}

			arrows(tt, strip, "at the start", false, true)
			// No label shows through the chevron's room, looked at beside
			// the chevron itself.
			if v := ink(tt, strip, right-14.5, 1); v > 8 {
				t.Errorf("%v dark %v: a label under the right chevron: %d", look, dark, v)
			}

			tt.ClickAt(right-10, strip.Y+strip.H/2)
			for range 5 {
				tt.Frame()
			}
			if i != 1 {
				t.Errorf("%v dark %v: tapping the right chevron chose %d", look, dark, i)
			}

			sc.X = sc.MaxX
			for range 3 {
				tt.Frame()
			}
			if v := ink(tt, strip, right-21, 3); v < plain {
				t.Errorf("%v dark %v: faded at the right of the end: %d", look, dark, v)
			}
			if in, edge := ink(tt, strip, left+31, 3), ink(tt, strip, left+16, 1.5); in < plain || edge > in/4 {
				t.Errorf("%v dark %v: no fade at the left: %d inside, %d at the edge", look, dark, in, edge)
			}
			arrows(tt, strip, "at the end", true, false)
			// The chevron's round end reaches 12.03 in, and so a little into
			// the column at 12.
			if v := ink(tt, strip, left+13, 3); v > 8 {
				t.Errorf("%v dark %v: a label under the left chevron: %d", look, dark, v)
			}
			tt.ClickAt(left+10, strip.Y+strip.H/2)
			for range 5 {
				tt.Frame()
			}
			if i != 2 {
				t.Errorf("%v dark %v: tapping the left chevron chose %d", look, dark, i)
			}

			// Just wide enough for three: the lines end 17 from the edges.
			short := []string{long, "二", long}
			chosen := 1
			wide, _ := render(1000, &chosen, new(ui.ScrollState), short)
			var w float32
			for _, l := range short {
				a, _ := wide.AccessByRole(ui.RoleRadio, l)
				w += a.Bounds.W
			}
			var fit ui.ScrollState
			tt, strip = render(int(w+2*inset+0.999), &chosen, &fit, short)
			left, right = strip.X, strip.X+strip.W
			if fit.MaxX > 0 {
				t.Fatalf("%v dark %v: three segments do not fit: %v", look, dark, fit.MaxX)
			}
			if a, b := ink(tt, strip, left+18, 3), ink(tt, strip, right-21, 3); a < plain || b < plain {
				t.Errorf("%v dark %v: faded though all fits: %d, %d", look, dark, a, b)
			}
			arrows(tt, strip, "though all fits", false, false)
		}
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
