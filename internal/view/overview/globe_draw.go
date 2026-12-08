package overview

import (
	"math"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// Drawing helpers of the globe: great-circle arcs sampled to screen
// polylines, strokes that fade toward the limb, the graticule and the
// labels that avoid each other. They draw with the buffers of
// globeBuffers, reused frame after frame.

const (
	// destSamples is how finely a destination line is sampled; the request
	// arcs use arcSamples.
	destSamples = 24
	// arcLiftBase and arcLiftSpan lift an arc above the surface, in radii:
	// a little for any arc, more the farther it goes (an antipodal arc
	// rises arcLiftBase+arcLiftSpan), and arcLiftStack more for each
	// further route to the same city: just enough for the arcs to run
	// side by side as separate lines, not a stack towering over the
	// globe. Routes through one node are already merged into one arc.
	arcLiftBase  = 0.06
	arcLiftSpan  = 0.30
	arcLiftStack = 0.025
	// fadeLevels is how many opacity steps a fading stroke is cut into.
	fadeLevels = 3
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
	labels   []ui.Rect
	cands    []ui.Rect // labelBeside's candidate boxes
	destArcs []arc     // one cached arc per destination country drawn this frame

	// What drawMap gathers each frame, emptied and refilled.
	fit, fitDests []model.Place
	fitMemo       fitMemo
	exits         []exitDraw
	seen          map[string]int
	cities        map[string]bool
	destMarks     []destMark
	arrivals      []arrival
	speeds        []speedLabel
	speedIn       map[string]string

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
	text string
	font string
	size float32
	bold bool
	lang string
}

type labelExtent struct{ w, h float32 }

// reset empties the per-frame gatherings, keeping their memory.
func (b *globeBuffers) reset() {
	b.fit, b.fitDests, b.exits = b.fit[:0], b.fitDests[:0], b.exits[:0]
	b.destMarks, b.arrivals, b.speeds = b.destMarks[:0], b.arrivals[:0], b.speeds[:0]
	if b.seen == nil {
		b.seen, b.cities, b.speedIn = map[string]int{}, map[string]bool{}, map[string]string{}
	}
	clear(b.seen)
	clear(b.cities)
	clear(b.speedIn)
}

// release drops transient per-frame scratch buffers and cached geometry
// when the window is hidden; the next frame reallocates them on demand.
func (b *globeBuffers) release() {
	b.path = ui.Path{}
	b.line = nil
	b.labels = nil
	b.cands = nil
	b.destArcs = nil
	b.fit = nil
	b.fitDests = nil
	b.exits = nil
	b.seen = nil
	b.cities = nil
	b.destMarks = nil
	b.arrivals = nil
	b.speeds = nil
	b.speedIn = nil
	b.youLabelKey = youLabelKey{}
	b.youLabel = ""
	b.youLabelOK = false
	b.labelSizes = nil
}

// formatYouLabel caches the formatted 「你 · <city>」 label keyed by
// city, guessed state and language so 60 fps frames never allocate.
func (b *globeBuffers) formatYouLabel(city string, guessed bool) string {
	k := youLabelKey{city: city, guessed: guessed, lang: i18n.Lang()}
	if b.youLabelOK && b.youLabelKey == k {
		return b.youLabel
	}
	if guessed {
		b.youLabel = i18n.Tf("你 · %s（推测）", city)
	} else {
		b.youLabel = i18n.Tf("你 · %s", city)
	}
	b.youLabelKey, b.youLabelOK = k, true
	return b.youLabel
}

// measureLabel returns the measured DIP bounds of span, cached by
// (text, font, size, bold, lang) so unchanged labels skip text layout
// even when their fade opacity changes frame to frame.
func (b *globeBuffers) measureLabel(pt *ui.Painter, span ui.Span, bold bool) (w, h float32) {
	var font string
	if th := pt.Theme(); th != nil {
		font = th.Font
	}
	k := labelMeasureKey{text: span.Text, font: font, size: span.Size, bold: bold, lang: i18n.Lang()}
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
	group     string
	live      bool
}

// arrival is a request arriving at its exit this frame.
type arrival struct {
	group string
	o, fp float32
}

// speedLabel is a route's speed beside the middle of its arc.
type speedLabel struct {
	x, y, nx, ny, w, vis float32
	txt                  string
	col                  ui.Color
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
	return arcLiftBase + arcLiftSpan*angleBetween(from, to)/math.Pi + arcLiftStack*float64(n)
}

// pointAt returns the point a fraction f along the arc's length and how
// visible it is there.
func (a *arc) pointAt(f float32) (x, y, vis float32) {
	n := len(a.pts) - 1
	if n < 1 {
		return 0, 0, 0
	}
	target := f * a.length
	for i := 1; i <= n; i++ {
		if a.cum[i] >= target {
			seg := a.cum[i] - a.cum[i-1]
			t := float32(0)
			if seg > 0 {
				t = (target - a.cum[i-1]) / seg
			}
			p0, p1 := a.pts[i-1], a.pts[i]
			return p0[0] + (p1[0]-p0[0])*t, p0[1] + (p1[1]-p0[1])*t, a.vis[i-1] + (a.vis[i]-a.vis[i-1])*t
		}
	}
	p := a.pts[n]
	return p[0], p[1], a.vis[n]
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

// stroke draws the arc up to a fraction of its length, width DIPs wide,
// fading where it nears the limb: the samples are cut into runs of about
// the same visibility, each stroked at its opacity, joined end to end
// with butt caps so that the runs do not overlap.
func (a *arc) stroke(pt *ui.Painter, b *globeBuffers, upto, width float32, col ui.Color) {
	n := len(a.pts) - 1
	if n < 1 || upto <= 0 {
		return
	}
	end := upto * a.length
	level := func(vis float32) int { return int(math.Ceil(float64(vis) * fadeLevels)) }
	path := &b.path
	path.Reset().Cap(ui.ButtCap)
	cur, count := 0, 0
	flush := func() {
		if count > 1 && cur > 0 {
			pt.StrokePath(path, width, col.Alpha(float32(cur)/fadeLevels))
		}
		path.Reset().Cap(ui.ButtCap)
		count = 0
	}
	for i := 0; i <= n; i++ {
		p := a.pts[i]
		if a.cum[i] > end && i > 0 {
			// Cut the last segment at the fraction.
			seg := a.cum[i] - a.cum[i-1]
			t := float32(1)
			if seg > 0 {
				t = (end - a.cum[i-1]) / seg
			}
			q := a.pts[i-1]
			p = [2]float32{q[0] + (p[0]-q[0])*t, q[1] + (p[1]-q[1])*t}
		}
		lv := level(a.vis[i])
		if b.clip.W > 0 && !inRect(b.clip, p) {
			lv = 0
		}
		if lv != cur {
			// Close the run at this point and start the next one here.
			if count > 0 {
				path.LineTo(p[0], p[1])
				count++
			}
			flush()
			cur = lv
		}
		if lv == 0 {
			if a.cum[i] > end {
				break
			}
			continue
		}
		if count == 0 {
			path.MoveTo(p[0], p[1])
		} else {
			path.LineTo(p[0], p[1])
		}
		count++
		if a.cum[i] > end {
			break
		}
	}
	flush()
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

// Precomputed static unit vectors for the graticule (12 meridians + 5 parallels)
// so rotating the globe never recomputes 809 sin/cos pairs.
var graticuleLines = func() [][]vec3 {
	const step = 5.0
	lines := make([][]vec3, 0, 17)
	for lon := -180.0; lon < 180; lon += 30 {
		pts := make([]vec3, 0, 37)
		for lat := -90.0; lat <= 90; lat += step {
			pts = append(pts, unitVec(lat, lon))
		}
		lines = append(lines, pts)
	}
	for lat := -60.0; lat <= 60; lat += 30 {
		pts := make([]vec3, 0, 73)
		for lon := -180.0; lon <= 180; lon += step {
			pts = append(pts, unitVec(lat, lon))
		}
		lines = append(lines, pts)
	}
	return lines
}()

// graticule draws meridians and parallels every 30° over the front of the
// globe, width wide in the painter's units. Each circle is stroked on its
// own: on the GPU an opaque polyline draws as segments, and a mask, where
// one is needed, then covers a circle rather than the whole disc.
func graticule(pt *ui.Painter, b *globeBuffers, g globeProj, col ui.Color, width float32) {
	for _, pts := range graticuleLines {
		b.line = b.line[:0]
		for _, v := range pts {
			x, y, vis := g.project(v)
			if vis <= 0 {
				b.line = append(b.line, hidden)
				continue
			}
			b.line = append(b.line, [2]float32{x, y})
		}
		if len(b.line) > 1 {
			pt.StrokePolyline(b.line, width, col)
		}
	}
}

// placeLabel draws a label beside the mark at (x, y): to its right, else
// to its left, below or above, wherever it stays inside r and clear of
// the labels and marks placed before it this frame. A label that fits
// nowhere is drawn to the right when must is set, and skipped otherwise.
// It returns whether the label was drawn.
func placeLabel(pt *ui.Painter, b *globeBuffers, r ui.Rect, x, y, gap float32, s string, col, back ui.Color, size float32, bold, must bool) bool {
	span := labelSpan(s, col, back, size, bold)
	w, h := b.measureLabel(pt, span, bold)
	cands := [4]ui.Rect{
		{X: x + gap, Y: y - h/2, W: w, H: h},
		{X: x - gap - w, Y: y - h/2, W: w, H: h},
		{X: x - w/2, Y: y + gap, W: w, H: h},
		{X: x - w/2, Y: y - gap - h, W: w, H: h},
	}
	if tryLabel(pt, b, r, span, cands[:]) {
		return true
	}
	if !must {
		return false
	}
	c := cands[0]
	if c.X+c.W > r.X+r.W-2 {
		c = cands[1]
	}
	b.labels = append(b.labels, c)
	pt.RichText(c.X, c.Y, 0, span)
	return true
}

// labelBeside draws a label centred along the normal (nx, ny) from the
// point (x, y), at least gap away, on whichever side is clear of the
// labels and marks placed before, nearer first; it returns whether it
// was drawn.
func labelBeside(pt *ui.Painter, b *globeBuffers, r ui.Rect, x, y, nx, ny, gap float32, s string, col, back ui.Color, size float32, bold bool) bool {
	span := labelSpan(s, col, back, size, bold)
	w, h := b.measureLabel(pt, span, bold)
	// The candidates go in the frame's buffer: one slice per label per
	// frame added up at 60 frames a second.
	cands := b.cands[:0]
	for _, d := range [...]float32{gap + 8, gap + 16, gap + 26} {
		for _, sign := range [...]float32{1, -1} {
			cx, cy := x+nx*sign*(d+w/2), y+ny*sign*(d+h/2)
			cands = append(cands, ui.Rect{X: cx - w/2, Y: cy - h/2, W: w, H: h})
		}
	}
	b.cands = cands
	return tryLabel(pt, b, r, span, cands)
}

// labelSpan is a label's text over a pill of the backing colour.
func labelSpan(s string, col, back ui.Color, size float32, bold bool) ui.Span {
	span := ui.Span{Text: s, Size: size, Color: col, Background: back, Radius: 4, PaddingX: 3, PaddingY: 1}
	if bold {
		span.Weight = 600
	}
	return span
}

// tryLabel draws the span in the first candidate box that lies inside r
// and clear of what was placed before, and keeps the box.
func tryLabel(pt *ui.Painter, b *globeBuffers, r ui.Rect, span ui.Span, cands []ui.Rect) bool {
	inner := ui.Rect{X: r.X + 2, Y: r.Y + 2, W: r.W - 4, H: r.H - 4}
	for _, c := range cands {
		if !contains(inner, c) || overlapsAny(b.labels, c) {
			continue
		}
		b.labels = append(b.labels, c)
		pt.RichText(c.X, c.Y, 0, span)
		return true
	}
	return false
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
