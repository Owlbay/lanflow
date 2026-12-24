package view

import (
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
)

// sketchScale is how many pixels a DIP is in a sketched window.
const sketchScale = 0.1

// sketched are the testers that sketch has draw small.
var sketched = map[*ui.Tester]bool{}

// sketch has tt draw its frames with a hundredth of the pixels. Filling them
// is most of what a frame costs under the race detector, and nothing that a
// Tester tells of but its Image depends on them: the layout is in DIPs, and
// the pages and what they paint run as at any scale. It is for the tests that
// draw many frames or large windows; one that looks at the Image does so in
// drawnFull.
func sketch(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if !sketched[tt] {
		sketched[tt] = true
		t.Cleanup(func() { delete(sketched, tt) })
	}
	tt.SetScale(sketchScale)
	leap(t, tt)
}

// leaping are the testers that leap has skip what moves.
var leaping = map[*ui.Tester]bool{}

// leap has what moves in tt come to its end without the frames on its way.
// While something moves, a Tester draws 20 frames after every input and every
// Frame, all of the same moment as its clock stands still, and one for each
// 60th of a second of Advance: most of the frames of a test, which does not
// look at them. With the window out of sight, what moves asks for none; an
// input and Frame still draw the one that the test sees, and the app does not
// ask whether its window shows (TestLeapShowsTheSame).
//
// Advance would draw nothing at all, and leave the test to read what was there
// before: time goes by with pass (TestTimePasses).
func leap(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if !leaping[tt] {
		leaping[tt] = true
		t.Cleanup(func() { delete(leaping, tt) })
	}
	tt.SetWindowHidden(true)
}

// pass is tt.Advance(d). In a tester that leaps it draws what is there half-way
// and at the end, so that what the first frame starts, as a dialog coming in
// after a timer, is over in the second; a movement of d drawn step by step, as
// of a finger, only at the end.
func pass(tt *ui.Tester, d time.Duration) {
	if !leaping[tt] {
		tt.Advance(d)
		return
	}
	if d > 50*time.Millisecond {
		tt.Advance(d / 2)
		tt.Frame()
		d -= d / 2
	}
	tt.Advance(d)
	tt.Frame()
}

// drawnFull runs fn with tt drawing a pixel per DIP, sketched or not.
func drawnFull(tt *ui.Tester, fn func()) {
	if !sketched[tt] {
		fn()
		return
	}
	tt.SetScale(1)
	defer tt.SetScale(sketchScale)
	fn()
}

// drawn is what tt shows, a pixel per DIP.
func drawn(tt *ui.Tester) (img *image.RGBA) {
	drawnFull(tt, func() { img = tt.Image() })
	return img
}

// windowSize is the size of tt's window.
func windowSize(tt *ui.Tester) (w, h float32) {
	drawnFull(tt, func() {
		b := tt.Image().Bounds()
		w, h = float32(b.Dx()), float32(b.Dy())
	})
	return w, h
}

// newTester is ui.NewTester, or one whose window is sketched.
type newTester func(view func(c *ui.Context), w, h int) *ui.Tester

// newSketchTester is ui.NewTester with a sketched window. The view first
// shows in it when it is: ui.NewTester draws at a pixel per DIP.
func newSketchTester(t *testing.T, view func(c *ui.Context), w, h int) *ui.Tester {
	t.Helper()
	small := false
	tt := ui.NewTester(func(c *ui.Context) {
		if small {
			view(c)
		}
	}, w, h)
	sketch(t, tt)
	small = true
	tt.Frame()
	return tt
}

func sketcher(t *testing.T) newTester {
	return func(view func(c *ui.Context), w, h int) *ui.Tester { return newSketchTester(t, view, w, h) }
}

// newSketch is newTest with a sketched window.
func newSketch(t *testing.T) (*fake.Fake, *Shell, *ui.Tester) {
	t.Helper()
	return newShell(t, sketcher(t))
}

// newPhoneSketch is newPhoneTest with a sketched window.
func newPhoneSketch(t *testing.T) (*fake.Fake, *Shell, *ui.Tester) {
	t.Helper()
	return newPhoneShell(t, sketcher(t))
}

// newTabletSketch is newTabletTest with a sketched window.
func newTabletSketch(t *testing.T, w, h int) (*fake.Fake, *Shell, *ui.Tester) {
	t.Helper()
	return newTabletShell(t, sketcher(t), w, h)
}
