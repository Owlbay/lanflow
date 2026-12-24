package view

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// TestMapSwipe: on 概览's map a finger that goes up or down scrolls the page and
// leaves the globe alone; one that goes across turns the globe and leaves the
// page alone, and keeps doing so when it then goes down.
func TestMapSwipe(t *testing.T) {
	for _, form := range []struct {
		name string
		open func(t *testing.T) *ui.Tester
	}{
		{"phone", func(t *testing.T) *ui.Tester { _, _, tt := newPhoneSketch(t); return tt }},
		{"tablet", func(t *testing.T) *ui.Tester { _, _, tt := newTabletSketch(t, 744, 700); return tt }},
	} {
		t.Run(form.name, func(t *testing.T) {
			tt := form.open(t)
			// The globe is there at once, without dots, and stops as it is let go.
			tt.SetPreferences(ui.Preferences{ReduceMotion: true, TextScale: 1})
			w, h := windowSize(tt)
			mapAt := func() ui.Rect {
				t.Helper()
				for _, a := range tt.AccessAll() {
					if a.Name == i18n.T("出口地图") {
						return a.Bounds
					}
				}
				t.Fatalf("no map: %q", tt.Texts())
				return ui.Rect{}
			}
			// The page moves until the map is in the middle of the window.
			toMap := func() {
				t.Helper()
				for range 3 { // the large title goes as the page moves
					m := mapAt()
					tt.Scroll(w/2, h/2, 0, m.Y+m.H/2-h/2)
				}
			}
			globe := func() []uint8 {
				t.Helper()
				toMap()
				// Its middle: no edges of the card, nor the tablet's buttons.
				m := mapAt()
				px := func(dip float32) int { return int(dip * sketchScale) }
				img := tt.Image()
				var pix []uint8
				for y := px(m.Y + m.H/4); y < px(m.Y+3*m.H/4); y++ {
					pix = append(pix, img.Pix[img.PixOffset(px(m.X+m.W/4), y):img.PixOffset(px(m.X+3*m.W/4), y)]...)
				}
				return pix
			}
			// swipe puts a finger on the map and moves it by each of steps, and
			// returns how far the page went with it.
			swipe := func(steps ...[2]float32) float32 {
				t.Helper()
				m := mapAt()
				x, y := m.X+m.W/2, m.Y+m.H/2
				tt.FingerDown(x, y)
				for _, s := range steps {
					for range 4 {
						pass(tt, 16*time.Millisecond)
						x, y = x+s[0]/4, y+s[1]/4
						tt.FingerMove(x, y)
					}
				}
				pass(tt, 200*time.Millisecond) // held still: no fling
				tt.FingerUp(x, y)
				pass(tt, time.Second)
				return mapAt().Y - m.Y
			}

			still := globe()
			for _, down := range []float32{-120, 120} {
				if went := swipe([2]float32{0, down}); went*down < 0 || math.Abs(float64(went)) < 80 {
					t.Errorf("a finger going %v down the map scrolled the page by %v", down, went)
				}
				if !slices.Equal(globe(), still) {
					t.Errorf("a finger going %v down the map changed the globe", down)
					still = globe()
				}
			}
			// Down first, then across: it goes on scrolling.
			if went := swipe([2]float32{0, -60}, [2]float32{100, -30}); went > -60 {
				t.Errorf("down, then across: the page went by %v", went)
			}
			if !slices.Equal(globe(), still) {
				t.Error("down, then across: the globe changed")
				still = globe()
			}
			for _, steps := range [][][2]float32{{{100, 0}}, {{-100, 20}}, {{60, 0}, {0, 150}}} {
				if went := swipe(steps...); went != 0 {
					t.Errorf("a finger going across the map, %v, scrolled the page by %v", steps, went)
				}
				turned := globe()
				if slices.Equal(turned, still) {
					t.Errorf("a finger going across the map, %v, did not turn the globe", steps)
				}
				still = turned
			}
		})
	}
}

// TestMapLetsPageFling: a page flung by a finger goes on as the map comes under
// where the finger was, and the globe neither zooms nor stops it.
func TestMapLetsPageFling(t *testing.T) {
	_, s, tt := newPhoneSketch(t)
	sc := s.phoneScroll(env.Overview)
	tt.FingerDown(195, 700)
	for y := float32(700); y > 300; y -= 40 {
		pass(tt, 16*time.Millisecond)
		tt.FingerMove(195, y)
	}
	tt.FingerUp(195, 300)
	at := sc.Y
	for range 20 {
		pass(tt, 50*time.Millisecond)
	}
	if sc.Y < at+100 {
		t.Errorf("flung at %v, the page stopped at %v", at, sc.Y)
	}
}
