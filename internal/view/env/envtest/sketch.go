package envtest

import (
	"image"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// SketchScale is how many pixels a DIP is in a sketched window.
const SketchScale = 0.1

var (
	sketchMu sync.Mutex
	sketched = map[*ui.Tester]bool{}
	leaping  = map[*ui.Tester]bool{}
)

// ScaleOnly has tt draw its frames with a hundredth of the pixels while still
// animating frame by frame. Use it for tests that observe intermediate
// animation frames.
func ScaleOnly(t testing.TB, tt *ui.Tester) {
	t.Helper()
	sketchMu.Lock()
	added := !sketched[tt]
	sketched[tt] = true
	sketchMu.Unlock()
	if added {
		t.Cleanup(func() {
			sketchMu.Lock()
			delete(sketched, tt)
			sketchMu.Unlock()
		})
	}
	tt.SetScale(SketchScale)
}

// Sketch has tt draw its frames with a hundredth of the pixels and skip
// intermediate animation frames (Leap). Layout and accessibility stay in DIPs;
// tests that inspect pixels can wrap the read in DrawnFull or Drawn.
func Sketch(t testing.TB, tt *ui.Tester) {
	t.Helper()
	ScaleOnly(t, tt)
	Leap(t, tt)
}

// Leap has animations in tt jump to their end without drawing intermediate
// frames. Advance then jumps the clock without drawing, so callers advance
// time with Pass.
func Leap(t testing.TB, tt *ui.Tester) {
	t.Helper()
	sketchMu.Lock()
	added := !leaping[tt]
	leaping[tt] = true
	sketchMu.Unlock()
	if added {
		t.Cleanup(func() {
			sketchMu.Lock()
			delete(leaping, tt)
			sketchMu.Unlock()
		})
	}
	tt.SetWindowHidden(true)
}

// IsLeaping reports whether Leap was enabled on tt.
func IsLeaping(tt *ui.Tester) bool {
	sketchMu.Lock()
	defer sketchMu.Unlock()
	return leaping[tt]
}

// Pass advances tt's clock by d. On a leaping tester it draws half-way and at
// the end so timers or transitions chained across two frames still complete.
func Pass(tt *ui.Tester, d time.Duration) {
	if !IsLeaping(tt) {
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

// DrawnFull runs fn with tt drawing a pixel per DIP, sketched or not.
func DrawnFull(tt *ui.Tester, fn func()) {
	sketchMu.Lock()
	isSketched := sketched[tt]
	sketchMu.Unlock()
	if !isSketched {
		fn()
		return
	}
	tt.SetScale(1)
	defer tt.SetScale(SketchScale)
	fn()
}

// Drawn returns tt's image rendered at 1 pixel per DIP.
func Drawn(tt *ui.Tester) (img *image.RGBA) {
	DrawnFull(tt, func() { img = tt.Image() })
	return img
}

// NewSketchTester creates a sketched and leaping ui.Tester, deferring the
// initial build until SketchScale is applied so the first frame never fills
// pixels at 1:1.
func NewSketchTester(t testing.TB, view func(c *ui.Context), w, h int) *ui.Tester {
	t.Helper()
	return NewSketchTesterWith(t, view, w, h, ui.TesterOptions{})
}

// NewSketchTesterWith is NewSketchTester with TesterOptions.
func NewSketchTesterWith(t testing.TB, view func(c *ui.Context), w, h int, opts ui.TesterOptions) *ui.Tester {
	t.Helper()
	ready := false
	tt := ui.NewTesterWith(func(c *ui.Context) {
		if ready {
			view(c)
		}
	}, w, h, opts)
	Sketch(t, tt)
	ready = true
	tt.Frame()
	return tt
}

// NewScaledTesterWith creates a ui.Tester scaled to SketchScale without hiding
// the window (animations still step normally).
func NewScaledTesterWith(t testing.TB, view func(c *ui.Context), w, h int, opts ui.TesterOptions) *ui.Tester {
	t.Helper()
	ready := false
	tt := ui.NewTesterWith(func(c *ui.Context) {
		if ready {
			view(c)
		}
	}, w, h, opts)
	ScaleOnly(t, tt)
	ready = true
	tt.Frame()
	return tt
}
