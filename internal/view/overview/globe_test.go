package overview

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

func near(a, b, eps float64) bool { return math.Abs(a-b) <= eps }

// TestGlobeCentreProjectsToBoxCentre: the point facing the viewer lands on
// the centre of the globe, fully visible, and points 90° away land on the
// limb.
func TestGlobeCentreProjectsToBoxCentre(t *testing.T) {
	g := newGlobeProj(31.23, 121.47, 240, 100, 80)
	x, y, vis := g.project(unitVec(31.23, 121.47))
	if !near(float64(x), 240, 1e-3) || !near(float64(y), 100, 1e-3) || vis != 1 {
		t.Errorf("centre projected to %v,%v vis=%v", x, y, vis)
	}
	// East of the centre is to the right, north is up.
	if ex, _, _ := g.project(unitVec(31.23, 131.47)); ex <= 240 {
		t.Errorf("a point east of the centre should be right of it, x=%v", ex)
	}
	if _, ny, _ := g.project(unitVec(41.23, 121.47)); ny >= 100 {
		t.Errorf("a point north of the centre should be above it, y=%v", ny)
	}
	// 90° of longitude away, at the equator of the view, is on the limb.
	g = newGlobeProj(0, 0, 240, 100, 80)
	if lx, _, _ := g.project(unitVec(0, 90)); !near(float64(lx), 320, 1e-3) {
		t.Errorf("a point 90° east should sit on the limb at x=320, got %v", lx)
	}
}

// TestGlobeBackHemisphereHidden: what faces away from the viewer is not
// visible, and what nears the limb fades.
func TestGlobeBackHemisphereHidden(t *testing.T) {
	g := newGlobeProj(0, 0, 0, 0, 100)
	if _, _, vis := g.project(unitVec(0, 180)); vis != 0 {
		t.Errorf("the antipode should be hidden, vis=%v", vis)
	}
	if _, _, vis := g.project(unitVec(20, 120)); vis != 0 {
		t.Errorf("a point 120° away should be hidden, vis=%v", vis)
	}
	if g.front(unitVec(0, 100)) || !g.front(unitVec(0, 80)) {
		t.Error("front should split the hemispheres at 90°")
	}
	_, _, far := g.project(unitVec(0, 85))
	_, _, mid := g.project(unitVec(0, 45))
	if far <= 0 || far >= mid || mid > 1 {
		t.Errorf("visibility should fade toward the limb: 85°=%v 45°=%v", far, mid)
	}
	// A point lifted above the surface just behind the limb still shows,
	// arching over it, while one lifted well behind does not.
	if _, _, vis := g.project(unitVec(0, 95).scale(1.2)); vis <= 0 {
		t.Errorf("a lifted point over the limb should show, vis=%v", vis)
	}
	if _, _, vis := g.project(unitVec(0, 150).scale(1.2)); vis != 0 {
		t.Errorf("a lifted point far behind should be hidden, vis=%v", vis)
	}
}

// TestGreatCircleMidpoint: slerp halves the angle along the great circle,
// the shorter way round, and unit vectors round-trip to lat/lon.
func TestGreatCircleMidpoint(t *testing.T) {
	m := slerp(unitVec(0, 0), unitVec(0, 90), 0.5)
	if lat, lon := m.latLon(); !near(lat, 0, 1e-6) || !near(lon, 45, 1e-6) {
		t.Errorf("midpoint of (0,0)-(0,90) = %v,%v", lat, lon)
	}
	if !near(m.norm(), 1, 1e-9) {
		t.Errorf("slerp should stay on the sphere, |m|=%v", m.norm())
	}
	// Across the antimeridian the midpoint is at ±180, not at 0.
	m = slerp(unitVec(35, 170), unitVec(35, -170), 0.5)
	if _, lon := m.latLon(); !near(math.Abs(lon), 180, 1e-6) {
		t.Errorf("midpoint across the antimeridian at lon %v", lon)
	}
	// A great circle between two points on one latitude bows poleward.
	m = slerp(unitVec(35, 170), unitVec(35, -170), 0.5)
	if lat, _ := m.latLon(); lat <= 35 {
		t.Errorf("midpoint should bow north, lat=%v", lat)
	}
	// Ends and quarter points.
	a, b := unitVec(10, 20), unitVec(-30, 140)
	if q := slerp(a, b, 0.25); !near(angleBetween(a, q), angleBetween(a, b)/4, 1e-9) {
		t.Errorf("quarter point angle %v, want %v", angleBetween(a, q), angleBetween(a, b)/4)
	}
	if lat, lon := unitVec(-33.87, 151.21).latLon(); !near(lat, -33.87, 1e-9) || !near(lon, 151.21, 1e-9) {
		t.Errorf("round trip %v,%v", lat, lon)
	}
	// Antipodes still produce a path of the right length.
	if m := slerp(unitVec(0, 0), unitVec(0, 180), 0.5); !near(angleBetween(unitVec(0, 0), m), math.Pi/2, 1e-6) {
		t.Errorf("antipodal midpoint at %v rad from the start", angleBetween(unitVec(0, 0), m))
	}
}

// TestArcBuildAndPoint: an arc sampled to the screen is longer than its
// chord, lifted toward the viewer, and hidden behind the globe.
func TestArcBuildAndPoint(t *testing.T) {
	// Seen from 30°N the arc along the equator lies below the centre and
	// its lift, toward the viewer, leans it outward: further down.
	g := newGlobeProj(30, 45, 0, 0, 100)
	from, to := unitVec(0, 0), unitVec(0, 90)
	var a arc
	a.build(g, from, to, arcLift(from, to, 0), arcSamples)
	x0, y0 := a.pts[0][0], a.pts[0][1]
	x1, y1 := a.pts[arcSamples][0], a.pts[arcSamples][1]
	fx, fy, _ := g.project(from)
	tx, ty, _ := g.project(to)
	if !near(float64(x0), float64(fx), 1e-3) || !near(float64(y0), float64(fy), 1e-3) {
		t.Errorf("start %v,%v want %v,%v", x0, y0, fx, fy)
	}
	if !near(float64(x1), float64(tx), 1e-3) || !near(float64(y1), float64(ty), 1e-3) {
		t.Errorf("end %v,%v want %v,%v", x1, y1, tx, ty)
	}
	if chord := math.Hypot(float64(tx-fx), float64(ty-fy)); float64(a.length) <= chord {
		t.Errorf("arc length %v should exceed its chord %v", a.length, chord)
	}
	_, sy, _ := g.project(slerp(from, to, 0.5))
	if xm, ym, vis := a.pts[arcSamples/2][0], a.pts[arcSamples/2][1], a.vis[arcSamples/2]; !near(float64(xm), 0, 1) || ym <= sy || vis <= 0 {
		t.Errorf("midpoint %v,%v vis=%v should be outside the surface point at y=%v", xm, ym, vis, sy)
	}
	// The lifted midpoint projects beyond the surface point under it.
	mid := slerp(from, to, 0.5).scale(1 + arcLift(from, to, 0))
	if _, _, z := g.rotate(mid); z <= 1 {
		t.Errorf("lifted midpoint should be above the surface, z=%v", z)
	}
	// An arc to the far side is hidden in the middle.
	a.build(g, unitVec(0, 0), unitVec(0, -150), arcLift(unitVec(0, 0), unitVec(0, -150), 0), arcSamples)
	hiddenPts := 0
	for _, p := range a.hitPoints(nil) {
		if math.IsNaN(float64(p[0])) {
			hiddenPts++
		}
	}
	if hiddenPts == 0 || hiddenPts == len(a.pts) {
		t.Errorf("an arc round the back should be partly hidden, %d of %d", hiddenPts, len(a.pts))
	}
}

// TestFitGlobeFramesPlaces: the framing keeps the horizon near the top of the
// box, 「你」 and the exits on the front, in their part of the box and around
// the view's point, the arcs between them inside the box, and comes as close
// as that allows.
func TestFitGlobeFramesPlaces(t *testing.T) {
	you := model.Place{City: "上海", Lat: 31.23, Lon: 121.47}
	tokyo := model.Place{City: "东京", Lat: 35.68, Lon: 139.69}
	la := model.Place{City: "洛杉矶", Lat: 34.05, Lon: -118.24}
	for _, exits := range [][]model.Place{{tokyo}, {tokyo, {City: "香港", Lat: 22.3, Lon: 114.17}}, {la}, {tokyo, la}} {
		for _, box := range [][2]float32{{480, 260}, {600, 500}, {900, 300}, {360, 420}} {
			W, H := box[0], box[1]
			f := fitGlobe(you, exits, W, H)
			g := f.proj(0, 0, f.R*f.zoom)
			if f.zoom > 1 && !near(float64(g.cy-g.R), math.Max(globeMargin, float64(H)/2-float64(g.R)), 0.01) {
				t.Errorf("%v in %v: the horizon is %v down", exits, box, g.cy-g.R)
			}
			x0, x1, y0, y1 := float32(math.Inf(1)), float32(math.Inf(-1)), float32(math.Inf(1)), float32(math.Inf(-1))
			for _, pl := range append([]model.Place{you}, exits...) {
				x, y, vis := g.project(placeVec(pl))
				if vis <= 0 {
					t.Errorf("%s hidden in %v", pl.City, box)
				}
				x0, x1, y0, y1 = min(x0, x), max(x1, x), min(y0, y), max(y1, y)
			}
			if x1-x0 > fitW*W+1 || y1-y0 > fitH*H+1 {
				t.Errorf("%v in %v: spans %v×%v", exits, box, x1-x0, y1-y0)
			}
			if f.zoom > 1 && (!near(float64(x0+x1)/2, float64(W)/2, 3) || !near(float64(y0+y1)/2, focusY*float64(H), 3)) {
				t.Errorf("%v in %v: around %v,%v", exits, box, (x0+x1)/2, (y0+y1)/2)
			}
			for _, e := range exits {
				yv, ev := placeVec(you), placeVec(e)
				var a arc
				a.build(g, yv, ev, arcLift(yv, ev, 0), arcSamples)
				for i, p := range a.pts {
					if a.vis[i] <= 0 || p[0] < 0 || p[0] > W || p[1] < 0 || p[1] > H {
						t.Errorf("the arc to %s leaves %v at %v vis=%v", e.City, box, p, a.vis[i])
						break
					}
				}
			}
		}
	}
	// A nearby exit is seen from closer than one across the Pacific.
	close, far := fitGlobe(you, []model.Place{tokyo}, 480, 260), fitGlobe(you, []model.Place{la}, 480, 260)
	if close.zoom <= far.zoom || !near(close.R*close.zoom, fitNear*480, 1) {
		t.Errorf("zoom %v for 东京, %v for 洛杉矶", close.zoom, far.zoom)
	}
	if !(far.lon > 121.47 || far.lon < -118.24) {
		t.Errorf("centre lon %v should lie between Shanghai and Los Angeles over the Pacific", far.lon)
	}
	// Exits on both sides of the globe: the whole sphere, 「你」 on the front.
	antipode := model.Place{Lat: -31, Lon: -58}
	whole := fitGlobe(you, []model.Place{antipode}, 480, 260)
	if whole.zoom != 1 || whole.R != 130-globeMargin {
		t.Errorf("antipodes should show on the whole sphere: %+v", whole)
	}
	if g := whole.proj(0, 0, whole.R); !g.front(placeVec(you)) {
		t.Errorf("you should face the viewer, centre %v,%v", whole.lat, whole.lon)
	}
}

// TestZoom: the wheel zooms between the whole sphere and maxZoom, a drag turns
// less when zoomed in, the user's zoom stays with the same routes and through
// a resize, and recentre goes back to the framing.
func TestZoom(t *testing.T) {
	you := model.Place{City: "上海", Lat: 31.23, Lon: 121.47}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	exits := []model.Place{{Lat: 35.68, Lon: 139.69}}
	a := fitGlobe(you, exits, 600, 500)
	if alone := fitGlobe(you, nil, 600, 500); !near(alone.R*alone.zoom, fitNear*600, 1) || !near(alone.lat, 31.23, 1e-9) || !near(alone.lon, 121.47, 1e-9) {
		t.Errorf("with no exit you stand in the middle, as close as a near one: %+v", alone)
	}
	var v viewState
	v.fit(a, now, false)
	if !near(v.radius(), a.R*a.zoom, 1e-9) {
		t.Errorf("starting radius %v want %v", v.radius(), a.R*a.zoom)
	}
	v.zoomBy(0.01)
	if v.radius() != a.R {
		t.Errorf("cannot zoom out past the whole sphere, got %v", v.radius())
	}
	v.zoomBy(1.5)
	if !near(v.radius(), a.R*1.5, 1e-9) {
		t.Errorf("zoomed radius %v want %v", v.radius(), a.R*1.5)
	}
	v.zoomBy(100)
	if !near(v.radius(), maxRadius*600, 1e-6) {
		t.Errorf("zoom should cap at %v widths, got %v", maxRadius, v.radius()/600)
	}
	v.drag(40, 0)
	turned := a.lon - 40/(maxRadius*600)*180/math.Pi/math.Cos(a.lat*math.Pi/180)
	if !near(v.cur.lon, turned, 1e-6) {
		t.Errorf("a drag when zoomed turns by the zoomed radius: %v want %v", v.cur.lon, turned)
	}
	// The user's zoom stays through a refit of the same routes.
	if f, _ := v.fit(a, now.Add(time.Second), false); f.lat != v.cur.lat || !near(v.radius(), maxRadius*600, 1e-6) {
		t.Errorf("refit should keep the user's view: %+v radius %v", f, v.radius())
	}
	v.recenter(now, true)
	if !near(v.radius(), a.R*a.zoom, 1e-9) {
		t.Errorf("recentre should go back to the framing, radius %v", v.radius())
	}
	// A resize keeps how far the user went from the framing.
	v.zoomBy(0.8)
	small := fitGlobe(you, exits, 500, 400)
	v.fit(small, now.Add(time.Second), false)
	if !near(v.radius(), small.R*small.zoom*0.8, 1e-6) {
		t.Errorf("after a resize the radius is %v, want %v", v.radius(), small.R*small.zoom*0.8)
	}
	// New routes frame afresh.
	b := fitGlobe(you, []model.Place{{Lat: 34.05, Lon: -118.24}}, 500, 400)
	v.fit(b, now.Add(2*time.Second), true)
	if !near(v.radius(), b.R*b.zoom, 1e-9) {
		t.Errorf("new routes should frame afresh: radius %v want %v", v.radius(), b.R*b.zoom)
	}
}

// TestZoomAtKeepsPointer: zooming with the wheel keeps the ground under
// the pointer where it is, off the disc it zooms about the view's point.
func TestZoomAtKeepsPointer(t *testing.T) {
	you := model.Place{City: "上海", Lat: 31.23, Lon: 121.47}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var v viewState
	a := fitGlobe(you, []model.Place{{Lat: 35.68, Lon: 139.69}}, 600, 400)
	v.fit(a, now, false)
	v.zoomTo(1.5)
	px, py := float32(380), float32(150) // up and right of the centre
	g := v.proj(0, 0)
	under, ok := g.unproject(px, py)
	if !ok {
		t.Fatal("pointer should be on the disc")
	}
	if back, _, _ := g.project(under); !near(float64(back), 380, 1e-3) {
		t.Errorf("unproject should invert project, x=%v", back)
	}
	v.zoomAt(1.6, px, py)
	g = v.proj(0, 0)
	x, y, _ := g.project(under)
	if !near(float64(x), 380, 1.5) || !near(float64(y), 150, 1.5) {
		t.Errorf("the ground under the pointer moved to %v,%v", x, y)
	}
	if !near(v.radius(), a.R*1.5*1.6, 1e-9) {
		t.Errorf("radius %v", v.radius())
	}
	// Off the disc: the globe does not turn.
	v.zoomTo(1)
	lat, lon := v.cur.lat, v.cur.lon
	v.zoomAt(1.2, 2, 2)
	if v.cur.lat != lat || v.cur.lon != lon {
		t.Errorf("zoom off the disc turned the globe to %v,%v", v.cur.lat, v.cur.lon)
	}
}

// TestWheelZoomsInWindow scrolls over the rendered globe: it zooms in,
// and a double click brings the whole sphere back.
func TestWheelZoomsInWindow(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 960, 640)
	tt.Frame()
	if len(p.hits) == 0 {
		t.Fatalf("no arcs drawn")
	}
	mid := p.hits[0].pts[len(p.hits[0].pts)/2]
	base := p.view.radius()
	if base <= p.view.cur.R {
		t.Fatalf("close exits should start zoomed in: radius %v, sphere %v", base, p.view.cur.R)
	}
	tt.Scroll(mid[0], mid[1], 0, 120)
	tt.Frame()
	out := p.view.radius()
	if out >= base {
		t.Errorf("scrolling down should zoom out: %v -> %v", base, out)
	}
	tt.Pinch(mid[0], mid[1], 0.8)
	tt.Frame()
	if p.view.radius() >= out {
		t.Errorf("a pinch in should zoom out further: %v", p.view.radius()/base)
	}
	tt.ClickAt(mid[0], mid[1])
	tt.ClickAt(mid[0], mid[1])
	tt.Frame()
	tt.Advance(glideDur + 100*time.Millisecond)
	tt.Frame()
	if !near(p.view.zoomFactor(), p.view.target.zoom, 1e-6) || p.view.target.zoom <= 1 {
		t.Errorf("a double click should reset the zoom to the framing: %v vs %v", p.view.zoomFactor(), p.view.target.zoom)
	}
}

// TestViewGlide: the first framing jumps, a new framing glides from the
// old one, a size change jumps, and reduced motion jumps.
func TestViewGlide(t *testing.T) {
	you := model.Place{City: "上海", Lat: 31.23, Lon: 121.47}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var v viewState
	a := fitGlobe(you, []model.Place{{Lat: 35.68, Lon: 139.69}}, 480, 150)
	if f, moving := v.fit(a, now, false); moving || f != a {
		t.Fatalf("first fit should jump")
	}
	b := fitGlobe(you, []model.Place{{Lat: 34.05, Lon: -118.24}}, 480, 150)
	v.fit(b, now.Add(time.Second), false)
	f, moving := v.fit(b, now.Add(time.Second+glideDur/2), false)
	if !moving || f.R != a.R {
		t.Errorf("midway the view should be moving over the same sphere: %+v moving=%v", f, moving)
	}
	if lon := unwrap(f.lon, a.lon); lon <= a.lon || lon >= unwrap(b.lon, a.lon) {
		t.Errorf("midway lon %v should be between %v and %v", f.lon, a.lon, b.lon)
	}
	if f, moving := v.fit(b, now.Add(time.Second+glideDur), false); moving || f != b {
		t.Errorf("after the glide the view should be the target, got %+v", f)
	}
	c := fitGlobe(you, []model.Place{{Lat: 34.05, Lon: -118.24}}, 600, 150)
	if f, moving := v.fit(c, now.Add(2*time.Second), false); moving || f != c {
		t.Errorf("resize should jump")
	}
	if f, moving := v.fit(a, now.Add(3*time.Second), true); moving || f.lon != a.lon {
		t.Errorf("reduced motion should jump, got %+v moving=%v", f, moving)
	}
}

// TestDragRotatesGlobe: a drag turns the globe so that the ground follows
// the pointer, the latitude clamps at the poles, the framing of the same
// places leaves the rotation alone, and a double click glides back.
func TestDragRotatesGlobe(t *testing.T) {
	you := model.Place{City: "上海", Lat: 31.23, Lon: 121.47}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var v viewState
	a := fitGlobe(you, []model.Place{{Lat: 35.68, Lon: 139.69}}, 480, 150)
	v.fit(a, now, false)
	yx, yy, _ := v.proj(0, 0).project(placeVec(you))
	v.drag(40, 0)
	if x, y, _ := v.proj(0, 0).project(placeVec(you)); !near(float64(x-yx), 40, 4) || !near(float64(y-yy), 0, 6) {
		t.Errorf("dragging 40px right moved you by %v,%v", x-yx, y-yy)
	}
	if v.cur.lat != a.lat {
		t.Errorf("a horizontal drag changed lat to %v", v.cur.lat)
	}
	v.drag(0, 20)
	if v.cur.lat <= a.lat {
		t.Errorf("dragging down should raise the centre's latitude, got %v", v.cur.lat)
	}
	v.drag(0, 1e6)
	if v.cur.lat != maxLat {
		t.Errorf("lat should clamp at %v, got %v", maxLat, v.cur.lat)
	}
	// The same framing again keeps the user's rotation.
	turned := v.cur
	if f, _ := v.fit(a, now.Add(2*time.Second), false); f != turned {
		t.Errorf("refit of the same places moved the globe to %+v", f)
	}
	if v.coast(now.Add(2*time.Second)) || v.cur != turned {
		t.Errorf("a globe that was not flung should stand still, got %+v", v.cur)
	}
	// A double click glides back to the framing.
	v.recenter(now.Add(3*time.Second), false)
	if f, moving := v.glide(now.Add(3*time.Second + glideDur/2)); !moving || f.lat >= turned.lat || f.lat <= a.lat {
		t.Errorf("recentre midway lat %v should be between %v and %v", f.lat, a.lat, turned.lat)
	}
	if f, moving := v.glide(now.Add(3*time.Second + glideDur)); moving || f != a {
		t.Errorf("recentre should end at the framing, got %+v", f)
	}
	// A fling keeps turning, then slows to a stop.
	v.fling(-200, 0, now.Add(4*time.Second), false)
	moving := v.coast(now.Add(4*time.Second + 50*time.Millisecond))
	f1 := v.cur
	if !moving || f1.lon <= a.lon {
		t.Errorf("fling left should turn the globe east: %+v moving=%v", f1, moving)
	}
	v.coast(now.Add(4*time.Second + 100*time.Millisecond))
	f2 := v.cur
	if f2.lon <= f1.lon {
		t.Errorf("fling should keep turning: %v then %v", f1.lon, f2.lon)
	}
	v.coast(now.Add(10 * time.Second))
	if v.vLon != 0 || v.coast(now.Add(11*time.Second)) {
		t.Errorf("inertia should have stopped, vLon=%v", v.vLon)
	}
	// Reduced motion: no inertia.
	v.fling(-200, 0, now.Add(20*time.Second), true)
	if v.vLon != 0 {
		t.Error("reduced motion should not fling")
	}
}

// TestHitRoute: a point near a visible sample of an arc, or near the exit
// marker, hits the route; a hidden sample (NaN) and a far point miss.
func TestHitRoute(t *testing.T) {
	p := &Page{e: &env.Env{}, hitOrigin: [2]float32{10, 10}}
	pts := [][2]float32{{0, 100}, {50, 80}, {100, 70}, hidden, {150, 80}, {200, 100}}
	p.hits = []hitArc{{group: "节点选择", pts: pts, ex: 200, ey: 100}}
	if g := p.hitRoute(100-10, 70-10+3); g != "节点选择" {
		t.Errorf("point near the arc should hit, got %q", g)
	}
	if g := p.hitRoute(190, 90); g != "节点选择" {
		t.Errorf("the exit marker should hit, got %q", g)
	}
	if g := p.hitRoute(100, 150); g != "" {
		t.Errorf("far point should miss, got %q", g)
	}
	// A finger is less exact than a pointer.
	if g := p.hitRoute(100, 60+18); g != "" {
		t.Errorf("a pointer 18 px off should miss, got %q", g)
	}
	p.e.Touch = true
	if g := p.hitRoute(100, 60+18); g != "节点选择" {
		t.Errorf("a finger 18 px off should hit, got %q", g)
	}
	p.e.Touch = false
	// An exit behind the globe: its marker and the end of its arc are hidden.
	p.hits[0].ex, p.hits[0].ey = hidden[0], hidden[1]
	pts[len(pts)-1] = hidden
	if g := p.hitRoute(190, 90); g != "" {
		t.Errorf("a hidden exit marker should not hit, got %q", g)
	}
}

// TestDragInWindowRotatesAndDoesNotClick renders the overview and drags
// the globe: the view turns, and letting go after a drag opens nothing.
func TestDragInWindowRotatesAndDoesNotClick(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 960, 640)
	tt.Frame()
	if len(p.hits) == 0 {
		t.Fatalf("no arcs drawn")
	}
	before := p.view.cur
	var main hitArc
	for _, h := range p.hits {
		if h.group == "节点选择" {
			main = h
		}
	}
	mid := main.pts[len(main.pts)/2]
	tt.Press(mid[0], mid[1])
	tt.Move(mid[0]+30, mid[1])
	tt.Frame()
	tt.Move(mid[0]+60, mid[1]+10)
	tt.Frame()
	if p.view.cur.lon == before.lon || p.view.cur.lat == before.lat {
		t.Errorf("dragging should turn the globe: before %+v after %+v", before, p.view.cur)
	}
	if p.view.cur.lon >= before.lon {
		t.Errorf("dragging right should turn the centre west: %v -> %v", before.lon, p.view.cur.lon)
	}
	tt.Release(mid[0]+60, mid[1]+10)
	tt.Frame()
	tt.Frame()
	if len(r.nav) != 0 {
		t.Errorf("a drag must not count as a click on the arc, got %v", r.nav)
	}
	turned := p.view.cur
	// The same routes again leave the user's rotation alone.
	tt.Frame()
	if p.view.cur.lat != turned.lat {
		t.Errorf("refit moved the globe: %+v -> %+v", turned, p.view.cur)
	}
}

// TestSwipeKeepsItsWay: a finger the toolkit leaves to the map turns the globe
// by what it goes across until it lifts, also when it then goes down. The globe
// does not jump as the finger gets past the slop.
func TestSwipeKeepsItsWay(t *testing.T) {
	var v viewState
	sum := func(moves ...[2]float32) (turned float32) {
		for _, m := range moves {
			turned += v.across(m[0], m[1])
		}
		v.letGo()
		return turned
	}
	for _, tc := range []struct {
		what  string
		moves [][2]float32
		want  float32
	}{
		{"a tap that wavers", [][2]float32{{3, 2}, {-2, 1}}, 0},
		{"across", [][2]float32{{5, 0}, {5, 0}, {20, 3}}, 20},
		{"across, then down", [][2]float32{{10, 0}, {2, 80}, {-6, 40}}, -4},
		// Two moves in one frame, the first of which gave the map the finger.
		{"across, and further down by the next frame", [][2]float32{{9 + 3, 2 + 30}, {20, 5}}, 20},
	} {
		if got := sum(tc.moves...); got != tc.want {
			t.Errorf("%s: turns by %v, want %v", tc.what, got, tc.want)
		}
	}
}

// TestFingersOnMap: beside swiping, a finger flicks the globe round, taps a
// line to see its connections, and two pinch; a double tap brings the framing
// back.
func TestFingersOnMap(t *testing.T) {
	p, api, r, view := exitsPage(env.FormPhone)
	api.started = time.Time{} // no dots
	tt := ui.NewTester(view, 390, 500)
	tt.Frame()
	framed, radius := p.view.cur, p.view.radius()
	line := p.hits[0].pts[arcSamples/2]
	x, y := line[0], line[1]

	tt.FingerDown(x, y)
	tt.Advance(50 * time.Millisecond)
	tt.FingerUp(x, y)
	tt.Frame()
	if !slices.Equal(r.nav, []string{"conns:节点选择"}) {
		t.Errorf("a tap on the line opened %v", r.nav)
	}

	tt.FingerDown(x, y)
	for i := range 5 {
		tt.Advance(16 * time.Millisecond)
		tt.FingerMove(x-float32(i+1)*20, y+float32(i+1)*8)
		tt.Frame()
	}
	tt.FingerUp(x-100, y+40)
	at := p.view.cur
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	if at.lon <= framed.lon || p.view.cur.lon <= at.lon || p.view.cur.lat != framed.lat {
		t.Errorf("flicked across: from %v,%v by %v to %v,%v", framed.lat, framed.lon, at.lon, p.view.cur.lat, p.view.cur.lon)
	}
	if len(r.nav) != 1 {
		t.Errorf("a flick opened %v", r.nav)
	}

	// Up or down it leaves the globe alone, though this page has nothing to
	// scroll, and also when it rested on the map before.
	tt.Advance(5 * time.Second) // the flick is over
	turned := p.view.cur
	for _, rest := range []time.Duration{0, 300 * time.Millisecond} {
		tt.FingerDown(x, y)
		tt.Advance(rest)
		for i := range 5 {
			tt.Advance(16 * time.Millisecond)
			tt.FingerMove(x-float32(i+1)*6, y+float32(i+1)*20)
		}
		tt.FingerUp(x-30, y+100)
		tt.Advance(100 * time.Millisecond)
		if p.view.cur != turned {
			t.Errorf("down after %v: from %+v to %+v", rest, turned, p.view.cur)
		}
	}

	tt.Pinch(x, y, 0.8)
	tt.Frame()
	if !near(p.view.radius(), radius*0.8, 0.01) {
		t.Errorf("a pinch went from a radius of %v to %v", radius, p.view.radius())
	}
	x, y = p.hitOrigin[0]+20, p.hitOrigin[1]+20 // clear of the lines
	tt.ClickAt(x, y)
	tt.ClickAt(x, y)
	tt.Advance(glideDur + 100*time.Millisecond)
	tt.Frame()
	if p.view.cur != framed || !near(p.view.radius(), radius, 0.01) {
		t.Errorf("a double tap went to %+v, want %+v", p.view.cur, framed)
	}
}

// TestVisibleCircleKeepsToView: a circle inside the view is drawn whole;
// one far larger than it keeps to the view grown by the margin, so that
// its stroke's mask is no larger than the card (some 50 MB otherwise at a
// full zoom, kept by the renderer).
func TestVisibleCircleKeepsToView(t *testing.T) {
	view := ui.Rect{X: 10, Y: 20, W: 600, H: 400}
	var p ui.Path
	small := visibleCircle(&p, 300, 200, 100, view, 8).Bounds()
	if small.W < 199 || small.W > 201 || small.H < 199 || small.H > 201 {
		t.Fatalf("small circle bounds %+v", small)
	}
	// Around the whole card: none of it shows, nothing is stroked.
	if b := visibleCircle(&p, 300, 200, 2000, view, 8).Bounds(); b.W != 0 || b.H != 0 {
		t.Fatalf("circle around the card drew %+v", b)
	}
	big := visibleCircle(&p, 300, 2300, 2200, view, 8).Bounds()
	if big.W == 0 || big.X < view.X-8.5 || big.Y < view.Y-8.5 || big.X+big.W > view.X+view.W+8.5 || big.Y+big.H > view.Y+view.H+8.5 {
		t.Fatalf("big circle leaves the view: %+v", big)
	}
	// The globe's limb crossing the card: some of it shows.
	edge := visibleCircle(&p, 300, 1500, 1400, view, 8).Bounds()
	if edge.W < 500 {
		t.Fatalf("limb arc missing: %+v", edge)
	}
}
