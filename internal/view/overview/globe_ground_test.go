package overview

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/geo"
)

// landCells are cells of 1°×1°, from 90°S 180°W: whether their middle is land,
// by the coastlines on a flat map in degrees, apart from landPath's globe.
type landCells [180][360]bool

func newLandCells() *landCells {
	var cells landCells
	for _, ring := range geo.LandOutline() {
		a := ring[len(ring)-1]
		for _, b := range ring {
			lo, hi := math.Min(a.Lat, b.Lat), math.Max(a.Lat, b.Lat)
			for y := max(0, int(lo+89)); y < 180 && float64(y)-89.5 < hi; y++ {
				lat := float64(y) - 89.5
				if (a.Lat > lat) == (b.Lat > lat) {
					continue
				}
				// Each coast east of a middle turns it from sea to land or back.
				at := a.Lon + (lat-a.Lat)/(b.Lat-a.Lat)*(b.Lon-a.Lon)
				for x := 0; x < 360 && float64(x)-179.5 < at; x++ {
					cells[y][x] = !cells[y][x]
				}
			}
			a = b
		}
	}
	return &cells
}

func (cells *landCells) at(lat, lon float64) bool {
	y := min(179, int(clamp(lat, -90, 90)+90))
	x := int(math.Mod(lon+540, 360))
	return cells[y][x]
}

// inland reports whether the ground at v is land; sure is false near a coast,
// where a cell cannot tell.
func (cells *landCells) inland(v vec3) (land, sure bool) {
	lat, lon := v.latLon()
	land = cells.at(lat, lon)
	for dy := -1.0; dy <= 1; dy++ {
		for dx := -1.0; dx <= 1; dx++ {
			if cells.at(clamp(lat+dy, -89.5, 89.5), lon+dx) != land {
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
	cells := newLandCells()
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
						land, sure := cells.inland(v)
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
				// The straits of the Canadian Arctic are finer than a cell.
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
