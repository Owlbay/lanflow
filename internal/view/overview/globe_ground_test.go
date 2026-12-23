package overview

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/geo"
)

// inland reports whether the ground at v is land, by the 1° bitmap that is
// made from the same coastlines on its own; sure is false near a coast, where
// a cell cannot tell.
func inland(v vec3) (land, sure bool) {
	lat, lon := v.latLon()
	land = geo.OnLand(lat, lon)
	for dy := -1.0; dy <= 1; dy++ {
		for dx := -1.0; dx <= 1; dx++ {
			if geo.OnLand(clamp(lat+dy, -89.5, 89.5), lon+dx) != land {
				return land, false
			}
		}
	}
	return land, true
}

// TestLandPathMatchesGround: from wherever the globe is seen, the filled land
// is land and the rest is not, right up to the horizon. A coast that is cut
// wrongly there, a straight line across the disc, or land and sea swapped
// would each show as a region on the wrong side.
func TestLandPathMatchesGround(t *testing.T) {
	rings := new(landCache).outline()
	if len(rings) < 100 {
		t.Fatalf("%d coastlines", len(rings))
	}
	const W, H = 460, 260
	view := ui.Rect{W: W, H: H}
	var b globeBuffers
	checked := 0
	// From -180° the far side of some of these views is right on the meridian
	// where the land is cut in two; land and sea came out swapped there.
	for _, R := range []float64{122, 400, 801.36, 1150} {
		for lat := -72.0; lat <= 72; lat += 18 {
			for lon := -180.0; lon < 180; lon += 36 {
				f := globeFit{lat: lat, lon: lon, R: R, W: W, H: H, zoom: 1}
				g := f.proj(0, 0, R)
				p := landPath(&b.path, &b, g, rings, view)
				wrong, total := 0, 0
				for y := float32(3); y < H; y += 17 {
					for x := float32(3); x < W; x += 17 {
						v, ok := g.unproject(x, y)
						if !ok {
							if p.Contains(x, y) && math.Hypot(float64(x-g.cx), float64(y-g.cy)) > R+1 {
								t.Fatalf("land off the globe at %v,%v, seen from %v,%v R=%v", x, y, lat, lon, R)
							}
							continue
						}
						land, sure := inland(v)
						if !sure {
							continue
						}
						total++
						if p.Contains(x, y) != land {
							wrong++
						}
					}
				}
				checked += total
				// The straits of the Canadian Arctic are finer than the bitmap.
				if wrong > 1+total/100 {
					t.Errorf("%d of %d points on the wrong side, seen from %v,%v R=%v", wrong, total, lat, lon, R)
				}
			}
		}
	}
	if checked < 15000 {
		t.Fatalf("only %d points checked", checked)
	}
}

// TestLandPathKeepsToView: the mask of the land is no larger than the map,
// however large the globe.
func TestLandPathKeepsToView(t *testing.T) {
	view := ui.Rect{W: 460, H: 260}
	var b globeBuffers
	f := globeFit{lat: 50, lon: 90, R: 1150, W: 460, H: 260, zoom: 1}
	box := landPath(&b.path, &b, f.proj(0, 0, 1150), new(landCache).outline(), view).Bounds()
	if box.W < 100 || box.X < -0.1 || box.Y < -0.1 || box.X+box.W > 460.1 || box.Y+box.H > 260.1 {
		t.Errorf("land bounds %+v", box)
	}
}

func BenchmarkLandPath(b *testing.B) {
	rings := new(landCache).outline()
	var buf globeBuffers
	view := ui.Rect{W: 920, H: 520}
	b.ReportAllocs()
	for i := range b.N {
		f := globeFit{lat: 33, lon: float64(i % 360), R: 1430, W: 920, H: 520, zoom: 1}
		landPath(&buf.path, &buf, f.proj(0, 0, 1430), rings, view)
	}
}
