package overview

import (
	"math"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// Drawing helpers of the globe: great-circle arcs sampled to screen
// polylines, their strokes, the graticule and the labels that avoid each
// other. They draw with the buffers of globeBuffers, reused frame after frame.

const (
	// destSamples is how finely a destination line is sampled; the request
	// arcs use arcSamples.
	destSamples = 24
	// An arc rises above the surface, in radii, arcLiftSlope times the angle
	// it spans, less the farther it goes (arcLiftBend), and arcLiftStack more
	// for each further route to the same city: just enough for the arcs to
	// run side by side as separate lines, not a stack towering over the
	// globe. Routes through one node are already merged into one arc.
	arcLiftSlope = 0.24
	arcLiftBend  = 0.35
	arcLiftStack = 0.025
	// arcFrom is how much of its color a route shows where it leaves 「你」; it
	// is solid at the exit.
	arcFrom = 0.35
)

var hidden = [2]float32{float32(math.NaN()), float32(math.NaN())}

// globeBuffers is the scratch memory of a frame.
type globeBuffers struct {
	path ui.Path
	// clip is the card the map draws in, grown by a few DIPs: strokes
	// keep to it (visibleCircle, arc.stroke), so that the mask of a path
	// on a globe zoomed in past the card is no larger than the card.
	clip     ui.Rect
	line     [][2]float32
	cut      [][2]float32 // addClosed's
	labels   []ui.Rect
	destArcs []arc // one cached arc per destination country drawn this frame

	// What drawMap gathers each frame, emptied and refilled.
	fit, fitDests []model.Place
	fitMemo       fitMemo
	exits         []exitDraw
	seen          map[string]int
	cities        map[string]bool
	destMarks     []destMark

	// Cached label strings and measured sizes across 60 fps frames.
	youLabelKey youLabelKey
	youLabel    string
	youLabelOK  bool
	labelSizes  map[labelMeasureKey]labelExtent
}

type youLabelKey struct {
	city    string
	guessed bool
	lang    string
}

type labelMeasureKey struct {
	text   string
	font   string
	size   float32
	weight int
	lang   string
}

type labelExtent struct{ w, h float32 }

// reset empties the per-frame gatherings, keeping their memory.
func (b *globeBuffers) reset() {
	b.fit, b.fitDests, b.exits = b.fit[:0], b.fitDests[:0], b.exits[:0]
	b.destMarks, b.labels = b.destMarks[:0], b.labels[:0]
	if b.seen == nil {
		b.seen, b.cities = map[string]int{}, map[string]bool{}
	}
	clear(b.seen)
	clear(b.cities)
}

// release drops transient per-frame scratch buffers and cached geometry
// when the window is hidden; the next frame reallocates them on demand.
func (b *globeBuffers) release() {
	b.path = ui.Path{}
	b.line = nil
	b.cut = nil
	b.labels = nil
	b.destArcs = nil
	b.fit = nil
	b.fitDests = nil
	b.exits = nil
	b.seen = nil
	b.cities = nil
	b.destMarks = nil
	b.youLabelKey = youLabelKey{}
	b.youLabel = ""
	b.youLabelOK = false
	b.labelSizes = nil
}

// formatYouLabel names the city 「你」 are in, marked when it is a guess; it is
// cached by city, guess and language so that a frame never allocates.
func (b *globeBuffers) formatYouLabel(city string, guessed bool) string {
	k := youLabelKey{city: city, guessed: guessed, lang: i18n.Lang()}
	if b.youLabelOK && b.youLabelKey == k {
		return b.youLabel
	}
	if guessed {
		b.youLabel = i18n.Tf("%s（推测）", city)
	} else {
		b.youLabel = city
	}
	b.youLabelKey, b.youLabelOK = k, true
	return b.youLabel
}

// measureLabel returns the measured DIP bounds of span, cached by
// (text, font, size, weight, lang) so unchanged labels skip text layout
// even when their fade opacity changes frame to frame.
func (b *globeBuffers) measureLabel(pt *ui.Painter, span ui.Span) (w, h float32) {
	var font string
	if th := pt.Theme(); th != nil {
		font = th.Font
	}
	k := labelMeasureKey{text: span.Text, font: font, size: span.Size, weight: span.Weight, lang: i18n.Lang()}
	if sz, ok := b.labelSizes[k]; ok {
		return sz.w, sz.h
	}
	w, h = pt.MeasureText(0, span)
	if b.labelSizes == nil {
		b.labelSizes = make(map[labelMeasureKey]labelExtent, 32)
	} else if len(b.labelSizes) >= 256 {
		clear(b.labelSizes)
	}
	b.labelSizes[k] = labelExtent{w, h}
	return w, h
}

// destMark is a destination country's marker on the screen.
type destMark struct {
	x, y, vis float32
	city      string
}

// arc is a great circle from one place to another, lifted above the
// surface and sampled to the screen: pts holds the samples (hidden ones
// are NaN, which breaks a polyline), vis how visible each is, cum the
// length along the arc so that a request travels at a steady pace.
type arcKey struct {
	lat0, lon0 float64
	cx, cy, R  float32
	from, to   vec3
	lift       float64
	n          int
}

type arc struct {
	pts      [][2]float32
	vis      []float32
	cum      []float32
	length   float32
	key      arcKey
	valid    bool
	dashes   [][2]float32 // cached dashed polyline with hidden (NaN) breaks
	dashClip ui.Rect      // clip rect dashes was built for
	dashOK   bool
}

// build samples the arc from a to b (unit vectors) with n segments,
// lifted lift radii at its middle, reusing the arc's memory.
// Returns immediately when the projection and endpoints are unchanged,
// avoiding all slerp trig on still-globe 60 fps request-dot frames.
func (a *arc) build(g globeProj, from, to vec3, lift float64, n int) {
	k := arcKey{lat0: g.lat0, lon0: g.lon0, cx: g.cx, cy: g.cy, R: g.R, from: from, to: to, lift: lift, n: n}
	if a.valid && a.key == k {
		return
	}
	a.key, a.valid, a.dashOK = k, true, false
	a.pts = grow(a.pts, n+1)
	a.vis = grow(a.vis, n+1)
	a.cum = grow(a.cum, n+1)
	a.cum[0] = 0
	ang := angleBetween(from, to)
	sinAng := math.Sin(ang)
	small := ang < 1e-4
	antipodal := !small && sinAng < 1e-6
	var invSin float64
	if !small && !antipodal {
		invSin = 1 / sinAng
	}
	invN := 1 / float64(n)
	for i := 0; i <= n; i++ {
		t := float64(i) * invN
		var u vec3
		switch {
		case small:
			u = vec3{from.x + (to.x-from.x)*t, from.y + (to.y-from.y)*t, from.z + (to.z-from.z)*t}.unit()
		case antipodal:
			u = slerp(from, to, t)
		default:
			k0 := math.Sin((1-t)*ang) * invSin
			k1 := math.Sin(t*ang) * invSin
			u = vec3{from.x*k0 + to.x*k1, from.y*k0 + to.y*k1, from.z*k0 + to.z*k1}
		}
		v := u.scale(1 + lift*math.Sin(math.Pi*t))
		x, y, vis := g.project(v)
		a.pts[i], a.vis[i] = [2]float32{x, y}, vis
		if i > 0 {
			p := a.pts[i-1]
			dx, dy := float64(x-p[0]), float64(y-p[1])
			a.cum[i] = a.cum[i-1] + float32(math.Sqrt(dx*dx+dy*dy))
		}
	}
	a.length = a.cum[n]
}

// arcLift is how high an arc from a to b rises, the n-th to its city.
func arcLift(from, to vec3, n int) float64 {
	ang := angleBetween(from, to)
	return arcLiftSlope*ang/(1+arcLiftBend*ang) + arcLiftStack*float64(n)
}

// arcPoint is the point a fraction t along the arc between two points of the
// ground that rises lift.
func arcPoint(from, to vec3, lift, t float64) vec3 {
	return slerp(from, to, t).scale(1 + lift*math.Sin(math.Pi*t))
}

// hitPoints returns the arc's visible samples for click testing: the
// hidden ones are NaN, which no distance matches.
func (a *arc) hitPoints(dst [][2]float32) [][2]float32 {
	dst = dst[:0]
	for i, p := range a.pts {
		if a.vis[i] <= 0 {
			p = hidden
		}
		dst = append(dst, p)
	}
	return dst
}

// trace sets b.path to the visible part of the arc between two fractions of
// its length, and reports whether there is any within b.clip.
func (a *arc) trace(b *globeBuffers, from, to float32) bool {
	path := b.path.Reset()
	n := len(a.pts) - 1
	from, to = max(from, 0)*a.length, min(to, 1)*a.length
	if n < 1 || from >= to {
		return false
	}
	any, open := false, false
	for i := 1; i <= n; i++ {
		s0, s1 := max(from, a.cum[i-1]), min(to, a.cum[i])
		if s0 >= s1 {
			continue
		}
		p0, p1 := a.sampleAt(i, s0), a.sampleAt(i, s1)
		if a.vis[i-1] <= 0 || a.vis[i] <= 0 || b.clip.W > 0 && !inRect(b.clip, p0) && !inRect(b.clip, p1) {
			open = false
			continue
		}
		if !open {
			path.MoveTo(p0[0], p0[1])
		}
		path.LineTo(p1[0], p1[1])
		any, open = true, true
	}
	return any
}

// stroke draws the arc width DIPs wide, from faint where it leaves 「你」 to
// solid at the exit, at an opacity of alpha.
func (a *arc) stroke(pt *ui.Painter, b *globeBuffers, width float32, col ui.Color, alpha float32) {
	if !a.trace(b, 0, 1) {
		return
	}
	// The gradient runs across the path's bounds in the direction from one
	// end to the other: Start and End are where the ends lie along it.
	p0, p1 := a.pts[0], a.pts[len(a.pts)-1]
	box := b.path.Bounds()
	dx, dy := float64(p1[0]-p0[0]), float64(p1[1]-p0[1])
	d := math.Hypot(dx, dy)
	if d < 1 {
		pt.StrokePath(&b.path, width, col.Alpha(alpha))
		return
	}
	dx, dy = dx/d, dy/d
	span := math.Abs(dx)*float64(box.W) + math.Abs(dy)*float64(box.H)
	along := func(p [2]float32) float32 {
		x, y := float64(p[0]-box.X-box.W/2), float64(p[1]-box.Y-box.H/2)
		return float32((x*dx+y*dy)/span + 0.5)
	}
	lo, hi := along(p0), along(p1)
	at := func(t float32) ui.Color { return col.Alpha(alpha * (arcFrom + (1-arcFrom)*t)) }
	// An end past the box, on a globe zoomed in, is a color on its way.
	start, end := max(lo, 0), min(hi, 1)
	pt.StrokePathGradient(&b.path, width, ui.LinearGradient{
		From: at((start - lo) / (hi - lo)), To: at((end - lo) / (hi - lo)),
		Angle: float32(math.Atan2(dx, -dy) * 180 / math.Pi), Start: start, End: end,
	})
}

// Dashes of a destination line, in DIPs.
const dashOn, dashOff = 3.0, 3.0

// sampleAt interpolates the point at distance s along segment i of the arc.
func (a *arc) sampleAt(i int, s float32) [2]float32 {
	p0, p1 := a.pts[i-1], a.pts[i]
	l := a.cum[i] - a.cum[i-1]
	t := float32(0)
	if l > 0 {
		t = (s - a.cum[i-1]) / l
	}
	return [2]float32{p0[0] + (p1[0]-p0[0])*t, p0[1] + (p1[1]-p0[1])*t}
}

// buildDashes builds (or returns the cached) dashed polyline for the arc:
// visible dashes within clip, separated by hidden (NaN) breakpoints so
// all dashes draw in one StrokePolyline call. Rebuilt only when the arc
// geometry or clip rect changed.
func (a *arc) buildDashes(clip ui.Rect) [][2]float32 {
	if a.dashOK && a.dashClip == clip {
		return a.dashes
	}
	a.dashClip, a.dashOK = clip, true
	a.dashes = a.dashes[:0]
	n := len(a.pts) - 1
	if n < 1 || a.length <= 0 {
		return a.dashes
	}
	hasClip := clip.W > 0 && clip.H > 0
	i := 1
	for s := float32(0); s < a.length; s += dashOn + dashOff {
		e := min(s+dashOn, a.length)
		for i < n && a.cum[i] < s {
			i++
		}
		j := i
		for j < n && a.cum[j] < e {
			j++
		}
		// Both ends of the dash on the visible side; a dash across a
		// sample that is hidden is left out with it.
		if a.vis[i-1] <= 0 || a.vis[i] <= 0 || a.vis[j-1] <= 0 || a.vis[j] <= 0 {
			continue
		}
		p0, p1 := a.sampleAt(i, s), a.sampleAt(j, e)
		if hasClip && !inRect(clip, p0) && !inRect(clip, p1) {
			continue
		}
		if len(a.dashes) > 0 {
			a.dashes = append(a.dashes, hidden)
		}
		a.dashes = append(a.dashes, p0, p1)
	}
	return a.dashes
}

// dashed draws the arc as a thin dashed line in one StrokePolyline call,
// hidden parts and dashes outside b.clip left out. Callers pass an opaque
// colour pre-blended over the globe's ground via over (see globe_ground.go)
// so MyGo hits the GPU fast path for every segment instead of falling back
// to CPU coverage-mask rasterization.
func (a *arc) dashed(pt *ui.Painter, b *globeBuffers, width float32, col ui.Color) {
	pts := a.buildDashes(b.clip)
	if len(pts) < 2 {
		return
	}
	pt.StrokePolyline(pts, width, col)
}

// graticuleLines are the meridians and parallels every 10°, as unit vectors.
var graticuleLines = func() [][]vec3 {
	const step, end = 2.5, 80.0
	var lines [][]vec3
	for lon := -180.0; lon < 180; lon += 10 {
		var pts []vec3
		for lat := -end; lat <= end; lat += step {
			pts = append(pts, unitVec(lat, lon))
		}
		lines = append(lines, pts)
	}
	for lat := -end; lat <= end; lat += 10 {
		var pts []vec3
		for lon := -180.0; lon <= 180; lon += step {
			pts = append(pts, unitVec(lat, lon))
		}
		lines = append(lines, pts)
	}
	return lines
}()

// graticule draws the meridians and parallels on the front of the globe within
// view, width wide in the painter's units. All of them are one opaque polyline:
// segments on the GPU, and elsewhere one mask no larger than the view, where
// one for each line would crowd the others out of the toolkit's atlas.
func graticule(pt *ui.Painter, b *globeBuffers, g globeProj, view ui.Rect, col ui.Color, width float32) {
	b.line = b.line[:0]
	for _, pts := range graticuleLines {
		prev, open := hidden, false
		for _, v := range pts {
			p := hidden
			if x, y, vis := g.project(v); vis > 0 {
				p = [2]float32{x, y}
			}
			// NaN compares false: a hidden end leaves the segment out.
			shows := max(prev[0], p[0]) >= view.X && min(prev[0], p[0]) <= view.X+view.W &&
				max(prev[1], p[1]) >= view.Y && min(prev[1], p[1]) <= view.Y+view.H
			switch {
			case shows && open:
				b.line = append(b.line, p)
			case shows:
				b.line = append(b.line, hidden, prev, p)
			}
			prev, open = p, shows
		}
	}
	if len(b.line) > 0 {
		pt.StrokePolyline(b.line[1:], width, col)
	}
}

// placeLabel draws a label by the mark at (x, y): below it, else to its
// right, its left or above, wherever it stays inside r and clear of the labels
// and marks placed before it this frame. A label that fits nowhere is drawn
// below when must is set, and skipped otherwise. It returns whether the label
// was drawn.
func placeLabel(pt *ui.Painter, b *globeBuffers, r ui.Rect, x, y, gap float32, span ui.Span, must bool) bool {
	w, h := b.measureLabel(pt, span)
	cands := [4]ui.Rect{
		{X: x - w/2, Y: y + gap, W: w, H: h},
		{X: x + gap, Y: y - h/2, W: w, H: h},
		{X: x - gap - w, Y: y - h/2, W: w, H: h},
		{X: x - w/2, Y: y - gap - h, W: w, H: h},
	}
	inner := ui.Rect{X: r.X + 2, Y: r.Y + 2, W: r.W - 4, H: r.H - 4}
	at := -1
	for i, c := range cands {
		if contains(inner, c) && !overlapsAny(b.labels, c) {
			at = i
			break
		}
	}
	if at < 0 {
		if !must {
			return false
		}
		at = 0
		cands[0].X = max(inner.X, min(cands[0].X, inner.X+inner.W-w))
	}
	b.labels = append(b.labels, cands[at])
	pt.RichText(cands[at].X, cands[at].Y, 0, span)
	return true
}

// reserve keeps a mark's box clear of labels.
func (b *globeBuffers) reserve(x, y, radius float32) {
	b.labels = append(b.labels, ui.Rect{X: x - radius, Y: y - radius, W: 2 * radius, H: 2 * radius})
}

func contains(outer, in ui.Rect) bool {
	return in.X >= outer.X && in.Y >= outer.Y && in.X+in.W <= outer.X+outer.W && in.Y+in.H <= outer.Y+outer.H
}

func overlaps(a, b ui.Rect) bool {
	return a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H
}

func overlapsAny(rs []ui.Rect, r ui.Rect) bool {
	for _, o := range rs {
		if overlaps(o, r) {
			return true
		}
	}
	return false
}

// grow returns s with length n, reusing its memory.
func grow[T any](s []T, n int) []T {
	if cap(s) >= n {
		return s[:n]
	}
	return make([]T, n)
}

// visibleCircle sets p to the circle at (cx, cy) of radius r, or, when
// the circle reaches past view by more than margin, to just the arcs of it
// inside view grown by margin, as polylines. A stroke's mask covers the
// bounds of its path: the outline of a globe zoomed in past the card
// stroked whole would rasterize a mask several times the window's size,
// which the renderer keeps (some 50 MB at a full zoom); the arcs keep it
// to the card's.
func visibleCircle(p *ui.Path, cx, cy, r float32, view ui.Rect, margin float32) *ui.Path {
	p.Reset()
	x0, y0 := view.X-margin, view.Y-margin
	x1, y1 := view.X+view.W+margin, view.Y+view.H+margin
	if cx-r >= x0 && cy-r >= y0 && cx+r <= x1 && cy+r <= y1 {
		return p.Circle(cx, cy, r)
	}
	inside := func(x, y float32) bool { return x >= x0 && x <= x1 && y >= y0 && y <= y1 }
	// A point every 2 DIPs at most along the circle, enough that the
	// polyline shows no corners at the zooms the globe reaches.
	n := int(min(max(2*math.Pi*float64(r)/2, 64), 8192))
	open := false
	for i := 0; i <= n; i++ {
		a := 2 * math.Pi * float64(i) / float64(n)
		x, y := cx+r*float32(math.Cos(a)), cy+r*float32(math.Sin(a))
		if !inside(x, y) {
			open = false
			continue
		}
		if open {
			p.LineTo(x, y)
		} else {
			p.MoveTo(x, y)
			open = true
		}
	}
	return p
}

// inRect reports whether p lies in r.
func inRect(r ui.Rect, p [2]float32) bool {
	return p[0] >= r.X && p[0] <= r.X+r.W && p[1] >= r.Y && p[1] <= r.Y+r.H
}
