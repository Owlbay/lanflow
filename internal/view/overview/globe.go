package overview

import (
	"math"
	"slices"
	"time"

	"lanflow/internal/geo"
	"lanflow/internal/model"
)

// The 出口地图 is an orthographic globe seen as from a low orbit
// (docs/design.md §5.1 「出口地图规则」): its upper edge is the map's horizon,
// near the top of the box, and most of it lies below the box. This file holds
// the geometry (unit vectors, great circles, the projection), the coastlines,
// the framing of 「你」 and the exits, and the view state the user rotates.
const (
	// maxLat is how far toward a pole the ground in the middle of the map
	// may turn.
	maxLat = 72.0
	// globeMargin is how far the horizon keeps from the top of the box, room
	// for the rim around the globe. At a zoom of 1 the whole sphere shows,
	// as far from the smaller side of the box.
	globeMargin = 8.0
	// focusY is where the view's point stands, down the height of the box:
	// low enough for the horizon and the arcs over it.
	focusY = 0.6
	// maxTilt keeps the ground in the middle of the map off the horizon.
	maxTilt = 0.95
	// The framing brings 「你」 and the exits as close as they fit fitW of
	// the box's width and fitH of its height, and no closer than fitNear
	// (fitNearH) times its width (height).
	fitW, fitH        = 0.64, 0.42
	fitNear, fitNearH = 1.5, 4.0
	// fitStep is the step of the search for that radius.
	fitStep = 0.96
	// fitFront is how far a framed place keeps from the horizon, 0 to 1.
	fitFront = 0.1
	// The wheel, a pinch and the buttons zoom between the whole sphere and a
	// radius maxRadius times the box's width, where the coastlines' corners
	// begin to show; a double click or the reset button brings the framing
	// back.
	maxRadius  = 2.5
	buttonZoom = 1.35
	// wheelZoom is how much a notch of the wheel, or a DIP of a touchpad's
	// scroll, zooms.
	wheelZoom = 0.0025
	// Inertia after a fling: the angular speed halves about every
	// inertiaTau and stops under inertiaStop degrees a second.
	inertiaTau  = 450 * time.Millisecond
	inertiaStop = 0.6
	inertiaMax  = 240.0
	// dragSlop is how far a press may move and still count as a click.
	dragSlop = 4.0
	// swipeSlop is how far a finger moves before it turns the globe: just past
	// the toolkit's touch slop of 8, by which it has taken the finger from the
	// map if it scrolls the page (leaveScrolling).
	swipeSlop = 8.5
)

// vec3 is a point in the globe's frame: x toward (0°N, 0°E), y toward
// (0°N, 90°E), z toward the north pole; a surface point is a unit vector.
type vec3 struct{ x, y, z float64 }

func unitVec(lat, lon float64) vec3 {
	la, lo := lat*math.Pi/180, lon*math.Pi/180
	c := math.Cos(la)
	return vec3{c * math.Cos(lo), c * math.Sin(lo), math.Sin(la)}
}

func placeVec(p model.Place) vec3 { return unitVec(p.Lat, p.Lon) }

func (v vec3) latLon() (lat, lon float64) {
	return math.Atan2(v.z, math.Hypot(v.x, v.y)) * 180 / math.Pi, math.Atan2(v.y, v.x) * 180 / math.Pi
}

func (v vec3) add(o vec3) vec3      { return vec3{v.x + o.x, v.y + o.y, v.z + o.z} }
func (v vec3) scale(k float64) vec3 { return vec3{v.x * k, v.y * k, v.z * k} }
func (v vec3) dot(o vec3) float64   { return v.x*o.x + v.y*o.y + v.z*o.z }
func (v vec3) norm() float64        { return math.Sqrt(v.dot(v)) }
func (v vec3) cross(o vec3) vec3 {
	return vec3{v.y*o.z - v.z*o.y, v.z*o.x - v.x*o.z, v.x*o.y - v.y*o.x}
}
func angleBetween(a, b vec3) float64  { return math.Acos(clamp(a.dot(b), -1, 1)) }
func clamp(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }

func (v vec3) unit() vec3 {
	n := v.norm()
	if n == 0 {
		return vec3{1, 0, 0}
	}
	return v.scale(1 / n)
}

// slerp returns the point a fraction t along the great circle from a to b
// (unit vectors), the shorter way round.
func slerp(a, b vec3, t float64) vec3 {
	ang := angleBetween(a, b)
	if ang < 1e-9 {
		return a
	}
	s := math.Sin(ang)
	if s < 1e-6 {
		// Antipodes: every great circle between them is as short; go
		// over a pole-ish perpendicular.
		axis := a.cross(vec3{0, 0, 1})
		if axis.norm() < 1e-6 {
			axis = a.cross(vec3{0, 1, 0})
		}
		m := axis.unit()
		return slerp(a, m, 2*t).unit()
	}
	return a.scale(math.Sin((1-t)*ang) / s).add(b.scale(math.Sin(t*ang) / s))
}

// globeProj is the orthographic projection of a globe of radius R DIPs
// centred on (cx, cy), the point (lat0, lon0) facing the viewer.
type globeProj struct {
	cx, cy, R  float32
	lat0, lon0 float64
	sl, cl     float64 // sin, cos of lat0
	sn, cn     float64 // sin, cos of lon0
}

func newGlobeProj(lat0, lon0 float64, cx, cy, R float32) globeProj {
	la, lo := lat0*math.Pi/180, lon0*math.Pi/180
	return globeProj{cx: cx, cy: cy, R: R, lat0: lat0, lon0: lon0, sl: math.Sin(la), cl: math.Cos(la), sn: math.Sin(lo), cn: math.Cos(lo)}
}

// rotate brings v into the viewer's frame: x right, y up, z toward the
// viewer, all in radii.
func (g globeProj) rotate(v vec3) (x, y, z float64) {
	a := g.cn*v.x + g.sn*v.y
	return -g.sn*v.x + g.cn*v.y, g.cl*v.z - g.sl*a, g.cl*a + g.sl*v.z
}

// project returns where v (a unit vector, or one lifted above the surface)
// lands on the screen and how visible it is: 0 behind the globe, rising
// to 1 as it turns to face the viewer, so that what nears the limb fades.
// What is lifted past the limb stands against the sky, in plain sight.
func (g globeProj) project(v vec3) (sx, sy, vis float32) {
	x, y, z := g.rotate(v)
	sx, sy = g.cx+float32(x)*g.R, g.cy-float32(y)*g.R
	rho2 := x*x + y*y
	if rho2 >= 1 {
		return sx, sy, 1
	}
	if z < math.Sqrt(1-rho2)-1e-6 {
		return sx, sy, 0 // behind the front surface
	}
	return sx, sy, float32(clamp(z/0.3, 0, 1))
}

// front reports whether a surface point faces the viewer at all.
func (g globeProj) front(v vec3) bool {
	_, _, z := g.rotate(v)
	return z > 0
}

// unproject returns the surface point under the screen point (sx, sy),
// and false when the point is off the disc.
func (g globeProj) unproject(sx, sy float32) (vec3, bool) {
	x, y := float64(sx-g.cx)/float64(g.R), -float64(sy-g.cy)/float64(g.R)
	rho2 := x*x + y*y
	if rho2 > 1 {
		return vec3{}, false
	}
	z := math.Sqrt(1 - rho2)
	a := g.cl*z - g.sl*y
	return vec3{g.cn*a - g.sn*x, g.sn*a + g.cn*x, g.sl*z + g.cl*y}, true
}

// ---- land ----

// landCache keeps the coastlines as rings of unit vectors.
type landCache struct{ rings [][]vec3 }

// outline returns the coastlines, decoded once.
func (lc *landCache) outline() [][]vec3 {
	if lc.rings == nil {
		for _, ring := range geo.LandOutline() {
			vs := make([]vec3, len(ring))
			for i, p := range ring {
				vs[i] = unitVec(p.Lat, p.Lon)
			}
			lc.rings = append(lc.rings, vs)
		}
	}
	return lc.rings
}

// Two points of the open sea, at least one of them far from any point and
// from its antipode.
var seaA, seaB = unitVec(0, -140), unitVec(-30, 80)

// onLand reports whether v lies on land by rings, to the last digit: by how
// many edges the great circle from the open sea to v crosses.
func onLand(rings [][]vec3, v vec3) bool {
	from := seaA
	if math.Abs(from.dot(v)) > 0.9 {
		from = seaB
	}
	n := from.cross(v)
	odd := false
	for _, ring := range rings {
		a := ring[len(ring)-1]
		da := n.dot(a)
		for _, b := range ring {
			db := n.dot(b)
			if (da >= 0) != (db >= 0) {
				// Where the edge meets the plane of the great circle.
				x := a.scale(math.Abs(db)).add(b.scale(math.Abs(da)))
				if from.cross(x).dot(n) > 0 && x.cross(v).dot(n) > 0 {
					odd = !odd
				}
			}
			a, da = b, db
		}
	}
	return odd
}

// ---- framing ----

// globeFit is a framing of the globe in a box of W×H: the ground at the
// view's point (focusY down the middle of the box), the radius of the whole
// sphere and the zoom to start at.
type globeFit struct {
	lat, lon, R float64
	W, H        float32
	zoom        float64
}

// seat returns how the globe stands in a box of W×H at a radius of R: how far
// down its centre is, and how far the view's point is above the middle of the
// disc, as a sine. The horizon stays at the top while the globe grows past
// the bottom of the box.
func seat(W, H float32, R float64) (cy, tilt float64) {
	cy = math.Max(globeMargin+R, float64(H)/2)
	return cy, clamp((cy-focusY*float64(H))/R, -maxTilt, maxTilt)
}

// proj is the projection of the framing at a radius of R, in a box whose
// upper left corner is at (x, y).
func (f globeFit) proj(x, y float32, R float64) globeProj {
	cy, tilt := seat(f.W, f.H, R)
	return newGlobeProj(f.lat-math.Asin(tilt)*180/math.Pi, f.lon, x+f.W/2, y+float32(cy), float32(R))
}

// maxZoom is the closest zoom.
func (f globeFit) maxZoom() float64 { return math.Max(maxRadius*float64(f.W)/f.R, 1) }

// fitKey is a framing rounded to what shows: a tenth of a degree, a
// whole DIP.
type fitKey struct{ lat, lon, R, W, H, radius int64 }

func (f globeFit) key() fitKey {
	r := func(x float64, by float64) int64 { return int64(math.Round(x * by)) }
	return fitKey{r(f.lat, 10), r(f.lon, 10), r(f.R, 1), r(float64(f.W), 1), r(float64(f.H), 1), r(f.R*f.zoom, 1)}
}

// fitMemo keeps the last fitGlobe, which only changes with its inputs:
// the places and the box, not the frame.
type fitMemo struct {
	you   model.Place
	exits []model.Place
	W, H  float32
	out   globeFit
	ok    bool
}

// fit is fitGlobe, computed again only when an input changed.
func (m *fitMemo) fit(you model.Place, exits []model.Place, W, H float32) globeFit {
	if m.ok && m.you == you && m.W == W && m.H == H && slices.Equal(m.exits, exits) {
		return m.out
	}
	m.out = fitGlobe(you, exits, W, H)
	m.you, m.W, m.H, m.ok = you, W, H, true
	m.exits = append(m.exits[:0], exits...)
	return m.out
}

// globeRadius is the radius that shows the whole sphere in a box of W×H.
func globeRadius(W, H float32) float64 {
	return math.Max(float64(min(W, H))/2-globeMargin, 10)
}

// fitGlobe frames 「你」 and the exits: as close as all of them fit their part
// of the map, the horizon above them. With no exit 「你」 stands at the view's
// point. Places too far apart to be seen from one side, as antipodes, show on
// the whole sphere, turned to their spherical mean (you counting double).
func fitGlobe(you model.Place, exits []model.Place, W, H float32) globeFit {
	yv := placeVec(you)
	pts := []vec3{yv}
	sum := yv.scale(2)
	for _, p := range exits {
		v := placeVec(p)
		pts = append(pts, v)
		sum = sum.add(v)
	}
	lat, lon := sum.unit().latLon()
	R := globeRadius(W, H)
	f := globeFit{lat: clamp(lat, -maxLat, maxLat), lon: lon, R: R, W: W, H: H, zoom: 1}
	near := math.Max(math.Min(fitNear*float64(W), fitNearH*float64(H)), R)
	if len(exits) == 0 {
		f.zoom = near / R
		return f
	}
	for r := near; r > R; r *= fitStep {
		if g, ok := f.framing(pts, r); ok {
			return g
		}
	}
	return f
}

// framing turns f so that the middle of pts, 「你」 first, is at the view's
// point at a radius of r, and reports whether they, and the arcs to them, fit.
func (f globeFit) framing(pts []vec3, r float64) (globeFit, bool) {
	f.zoom = r / f.R
	W, H := float64(f.W), float64(f.H)
	for i := 0; ; i++ {
		g := f.proj(0, 0, r)
		x0, x1, y0, y1 := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
		for _, v := range pts {
			if _, _, z := g.rotate(v); z < fitFront {
				return f, false
			}
			x, y, _ := g.project(v)
			x0, x1 = math.Min(x0, float64(x)), math.Max(x1, float64(x))
			y0, y1 = math.Min(y0, float64(y)), math.Max(y1, float64(y))
		}
		if x1-x0 > fitW*W || y1-y0 > fitH*H {
			return f, false
		}
		if i == 6 {
			for _, v := range pts[1:] {
				x, y, _ := g.project(arcPoint(pts[0], v, arcLift(pts[0], v, 0), 0.5))
				if x < 0 || float64(x) > W || y < 2 {
					return f, false
				}
			}
			return f, true
		}
		mid, ok := g.unproject(float32((x0+x1)/2), float32((y0+y1)/2))
		if !ok {
			return f, false
		}
		lat, lon := mid.latLon()
		f.lat, f.lon = clamp(lat, -maxLat, maxLat), lon
	}
}

func lerpFit(a, b globeFit, k float64) globeFit {
	l := func(x, y float64) float64 { return x + (y-x)*k }
	return globeFit{lat: l(a.lat, b.lat), lon: normLon(l(a.lon, unwrap(b.lon, a.lon))), R: l(a.R, b.R), W: b.W, H: b.H, zoom: b.zoom}
}

// ---- the view the user rotates ----

// viewState is where the globe is turned to. The framing glides when the
// set of places changes (fit), the user drags it round (drag, fling),
// zooms with the wheel (zoomBy) and double-clicks to come back (recenter).
type viewState struct {
	target   globeFit // the last framing asked for
	cur      globeFit // where the globe is
	from, to globeFit // the glide in progress
	start    time.Time
	has      bool

	zoom     float64 // the user's zoom, 1 (the whole sphere) to maxZoom
	dragDist float32 // how far the press moved
	// How far a finger is from where it landed, and whether it got past
	// swipeSlop and turns the globe (across).
	swipeX, swipeY float32
	swiping        bool
	vLat           float64 // inertia, degrees a second
	vLon           float64
	tick           time.Time // the last inertia step

	runs flowRuns // when the dots last left 「你」
	lit  string   // the route whose row the pointer or a finger is on, "" for none

	buf globeBuffers // per-frame scratch, reused
}

// fit takes the framing of this frame's places and returns the view to
// draw and whether it is gliding. The first framing and size changes
// jump, a new size keeping how far the user zoomed from the framing; a new
// framing glides from where the globe is, interrupting a
// drag's inertia; the same framing leaves a user's rotation alone.
func (v *viewState) fit(target globeFit, now time.Time, reduce bool) (globeFit, bool) {
	if !v.has || v.cur.W != target.W || v.cur.H != target.H {
		if v.has {
			v.zoom = clamp(v.zoomFactor()/v.target.zoom*target.zoom, 1, target.maxZoom())
		} else {
			v.zoom = target.zoom
		}
		v.target, v.cur, v.to, v.has = target, target, target, true
		v.start, v.vLat, v.vLon = time.Time{}, 0, 0
		return v.cur, false
	}
	if target.key() != v.target.key() {
		// New routes: frame them afresh, zoom included.
		v.target = target
		v.vLat, v.vLon = 0, 0
		if reduce {
			v.cur, v.zoom, v.start = target, target.zoom, time.Time{}
			return v.cur, false
		}
		v.from, v.to, v.start = v.cur, target, now
		v.from.zoom = v.zoomFactor()
	}
	return v.glide(now)
}

// glide advances the glide in progress, the zoom along with the turn.
func (v *viewState) glide(now time.Time) (globeFit, bool) {
	if v.start.IsZero() {
		return v.cur, false
	}
	el := now.Sub(v.start)
	if el >= glideDur {
		v.cur, v.zoom, v.start = v.to, v.to.zoom, time.Time{}
		return v.cur, false
	}
	k := float64(easeInOut(float32(el) / float32(glideDur)))
	v.cur = lerpFit(v.from, v.to, k)
	v.zoom = v.from.zoom + (v.to.zoom-v.from.zoom)*k
	return v.cur, true
}

// radius is the radius drawn: the whole sphere's, zoomed by the user.
func (v *viewState) radius() float64 {
	return v.cur.R * v.zoomFactor()
}

func (v *viewState) zoomFactor() float64 {
	if v.zoom < 1 {
		return 1
	}
	return v.zoom
}

// proj is the projection of where the globe is, in a box at (x, y).
func (v *viewState) proj(x, y float32) globeProj { return v.cur.proj(x, y, v.radius()) }

// zoomBy zooms by a factor about the view's point, within 1 and maxZoom;
// the user's zoom stays until a reset or new routes.
func (v *viewState) zoomBy(factor float64) {
	if !v.has || factor <= 0 || math.IsNaN(factor) || math.IsInf(factor, 0) {
		return
	}
	v.zoomTo(v.zoomFactor() * factor)
}

// zoomTo sets the zoom, within 1 and maxZoom, ending any glide.
func (v *viewState) zoomTo(zoom float64) {
	if !v.has || math.IsNaN(zoom) {
		return
	}
	v.zoom = clamp(zoom, 1, v.cur.maxZoom())
	v.start, v.vLat, v.vLon = time.Time{}, 0, 0
}

// zoomAt zooms by a factor about the point (px, py) of the box, so that
// the ground under the pointer stays under it: the globe turns as it
// grows. Off the disc it zooms about the view's point.
func (v *viewState) zoomAt(factor float64, px, py float32) {
	if !v.has {
		return
	}
	under, on := v.proj(0, 0).unproject(px, py)
	v.zoomBy(factor)
	if !on {
		return
	}
	// Turn the globe so that the point comes back under the pointer:
	// moving the centre by the two points' difference is close, and a
	// few rounds make it exact.
	lat0, lon0 := under.latLon()
	for i := 0; i < 8; i++ {
		there, ok := v.proj(0, 0).unproject(px, py)
		if !ok {
			break
		}
		lat1, lon1 := there.latLon()
		v.cur.lat = clamp(v.cur.lat+lat0-lat1, -maxLat, maxLat)
		v.cur.lon = normLon(v.cur.lon + unwrap(lon0, lon1) - lon1)
	}
}

// turnRate is how many degrees a DIP of the pointer turns the globe, down and
// across, for the ground at the view's point to follow it.
func (v *viewState) turnRate() (lat, lon float64) {
	R := math.Max(v.radius(), 1)
	_, tilt := seat(v.cur.W, v.cur.H, R)
	k := 180 / math.Pi / R
	return k / math.Sqrt(1-tilt*tilt), k / math.Cos(v.cur.lat*math.Pi/180)
}

// across takes a move of a finger that holds the map and returns how much of it
// turns the globe: what goes across, once it is past the slop and until it lifts
// (letGo). Which way the finger set out is not judged here again: one that went
// up or down holds the map no more (leaveScrolling), and a quick one that stopped
// the page's fling may be given to the map as it sets out across and be further
// down than across by the next frame.
func (v *viewState) across(dx, dy float32) float32 {
	if v.swiping {
		return dx
	}
	v.swipeX, v.swipeY = v.swipeX+dx, v.swipeY+dy
	v.swiping = math.Hypot(float64(v.swipeX), float64(v.swipeY)) >= swipeSlop
	return 0 // so that the globe does not jump as the finger gets past the slop
}

// letGo forgets the press that is over.
func (v *viewState) letGo() { v.dragDist, v.swipeX, v.swipeY, v.swiping = 0, 0, 0, false }

// drag turns the globe under a pointer that moved dx, dy DIPs.
func (v *viewState) drag(dx, dy float32) {
	if !v.has {
		return
	}
	v.start, v.vLat, v.vLon = time.Time{}, 0, 0
	v.dragDist += float32(math.Abs(float64(dx)) + math.Abs(float64(dy)))
	kLat, kLon := v.turnRate()
	v.cur.lon = normLon(v.cur.lon - float64(dx)*kLon)
	v.cur.lat = clamp(v.cur.lat+float64(dy)*kLat, -maxLat, maxLat)
}

// fling keeps the globe turning after the pointer let go at vx, vy DIPs a
// second, slowing down; reduced motion stops it at once.
func (v *viewState) fling(vx, vy float32, now time.Time, reduce bool) {
	if reduce || !v.has {
		return
	}
	kLat, kLon := v.turnRate()
	v.vLon = clamp(-float64(vx)*kLon, -inertiaMax, inertiaMax)
	v.vLat = clamp(float64(vy)*kLat, -inertiaMax, inertiaMax)
	v.tick = now
}

// recenter glides back to the framing of the places.
func (v *viewState) recenter(now time.Time, reduce bool) {
	if !v.has {
		return
	}
	v.vLat, v.vLon = 0, 0
	if reduce {
		v.cur, v.zoom, v.start = v.target, v.target.zoom, time.Time{}
		return
	}
	v.from, v.to, v.start = v.cur, v.target, now
	v.from.zoom = v.zoomFactor()
}

// coast turns the globe on after a fling, following the frame's fit, and
// reports whether it still turns.
func (v *viewState) coast(now time.Time) bool {
	if v.vLat == 0 && v.vLon == 0 {
		return false
	}
	dt := now.Sub(v.tick).Seconds()
	v.tick = now
	if dt > 0 {
		v.cur.lat = clamp(v.cur.lat+v.vLat*dt, -maxLat, maxLat)
		v.cur.lon = normLon(v.cur.lon + v.vLon*dt)
		decay := math.Exp(-dt / inertiaTau.Seconds())
		v.vLat, v.vLon = v.vLat*decay, v.vLon*decay
		if math.Hypot(v.vLat, v.vLon) < inertiaStop {
			v.vLat, v.vLon = 0, 0
		}
	}
	return true
}
