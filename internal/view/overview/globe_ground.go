package overview

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
)

// The ground of the globe, its sea, graticule, land and rim, is the bulk of
// what a frame of the map paints and changes only when the globe turns, the
// box resizes or the theme changes. It is drawn into a canvas, a texture
// where the window draws on the GPU, and every other frame shows it for the
// price of an image: the dots and the labels over a still globe then cost
// almost nothing, and a frame that turns the globe redraws the canvas.
//
// The land is one path, a mask no larger than the box, and the graticule
// opaque lines, which the GPU draws as plain segments.

const (
	// rimWidth is the band of light around the globe, rimAlpha how much of
	// its color shows.
	rimWidth = 5.0
	rimAlpha = 0.45
	gridLine = 0.75
	// The ground fades into the card from fadeFrom to fadeTo down the box.
	fadeFrom, fadeTo = 0.55, 0.96
	// nudge, in degrees, is far below a pixel and far above rounding errors.
	nudge = 1e-9
)

// groundKey is what the canvas was drawn for.
type groundKey struct {
	lat, lon float64
	R        float32
	cx, cy   float32 // the globe's centre within the box, DIPs
	w, h     int     // canvas pixels
	scale    float32
	colors   *env.TokenSet
}

// ground holds the canvas of the globe's ground.
type ground struct {
	cv    *ui.Canvas
	key   groundKey
	valid bool
	at    time.Time // the frame it was drawn in
}

// draw shows the ground of the globe g in the box r, redrawing the canvas only
// when the view, the size, the scale or the theme changed; and when the frame
// it was drawn in is painted once more: the toolkit does so when its atlas had
// no room for a mask, as of the land, which the canvas then lacks.
func (gr *ground) draw(pt *ui.Painter, b *globeBuffers, r ui.Rect, g globeProj, land [][]vec3, k *env.TokenSet) {
	s := pt.Scale()
	if s <= 0 {
		s = 1
	}
	// On whole pixels of the window, so that the canvas shows pixel by pixel
	// rather than resampled, which blurs its lines. r's clip cuts the rest.
	x0, y0 := math.Floor(float64(r.X*s)), math.Floor(float64(r.Y*s))
	w, h := int(math.Ceil(float64((r.X+r.W)*s))-x0), int(math.Ceil(float64((r.Y+r.H)*s))-y0)
	if w <= 0 || h <= 0 {
		return
	}
	r = ui.Rect{X: float32(x0) / s, Y: float32(y0) / s, W: float32(w) / s, H: float32(h) / s}
	key := groundKey{lat: g.lat0, lon: g.lon0, R: g.R, cx: g.cx - r.X, cy: g.cy - r.Y, w: w, h: h, scale: s, colors: k}
	if gr.cv == nil || gr.key.w != w || gr.key.h != h {
		gr.cv = ui.NewCanvas(w, h)
		gr.valid = false
	}
	if now := pt.Now(); !gr.valid || gr.key != key || gr.at.Equal(now) {
		gr.key, gr.valid, gr.at = key, true, now
		// The same projection in the canvas's pixels.
		gp := newGlobeProj(g.lat0, g.lon0, key.cx*s, key.cy*s, g.R*s)
		cr := ui.Rect{W: float32(w), H: float32(h)}
		gr.cv.Draw(pt, func(cp *ui.Painter) {
			cp.Fill(circle(gp.cx, gp.cy, gp.R), k.Sea, gp.R)
			graticule(cp, b, gp, cr, k.Grid, gridLine*s)
			path := landPath(&b.path, b, gp, land, cr)
			cp.FillPath(path, k.Land)
			// Under increased contrast the coast has a line; the fill stays,
			// so that the routes still show on it.
			if k.OutlineWidth > 0 {
				cp.StrokePath(path, k.OutlineWidth*s, k.Outline)
			}
			cp.StrokePath(visibleCircle(&b.path, gp.cx, gp.cy, gp.R+rimWidth*s/2, cr, clipMargin*s), rimWidth*s, k.Rim.Alpha(rimAlpha))
			// Only a globe that goes on below the box fades.
			if below := (gp.cy + gp.R - cr.H) / cr.H; below > 0 {
				cp.FillGradient(cr, ui.LinearGradient{
					From: k.Card.Alpha(0), To: k.Card.Alpha(min(1, 4*below)), Angle: 180, Start: fadeFrom, End: fadeTo,
				}, 0)
			}
		})
	}
	pt.Image(gr.cv.Bitmap(), r, ui.FillBox)
}

// release drops the canvas, for a map that is not shown; the next frame
// draws it anew.
func (gr *ground) release() {
	gr.cv, gr.valid = nil, false
}

// over blends src over dst (straight alpha) and returns the opaque result.
func over(dst, src ui.Color) ui.Color {
	a := float32(src.A) / 255
	mix := func(d, s uint8) uint8 { return uint8(float32(d)*(1-a) + float32(s)*a + 0.5) }
	return ui.Color{R: mix(dst.R, src.R), G: mix(dst.G, src.G), B: mix(dst.B, src.B), A: 255}
}

// landPath sets p to the land on the front of the globe g, within view.
//
// What lies behind the horizon is moved straight out onto it. A coast that
// goes behind and comes back so follows the horizon in between, never a line
// across the globe, and the winding of a ring around any point of the disc
// stays what it is on the sphere without the point farthest from the viewer,
// where the horizon would tear. If that point is on land, land and sea come
// out swapped, and a circle around the disc swaps them back: the path fills
// by the even-odd rule.
//
// Which side of a coast that point is on must be clear, and it is not when the
// point is on the coast: seen from a longitude of 180°, that is where the land
// is cut in two, along the meridian. The land is therefore drawn as seen from
// nudge beside the view, too little to show.
func landPath(p *ui.Path, b *globeBuffers, g globeProj, rings [][]vec3, view ui.Rect) *ui.Path {
	p.Reset().FillRule(ui.EvenOdd)
	g = newGlobeProj(g.lat0+nudge, g.lon0+nudge, g.cx, g.cy, g.R)
	swapped := onLand(rings, vec3{-g.cl * g.cn, -g.cl * g.sn, -g.sl})
	// The horizon is followed in steps this wide, a fraction of a pixel off.
	step := 2 * math.Sqrt(0.5/math.Max(float64(g.R), 1))
	at := func(x, y float64) [2]float32 { return [2]float32{g.cx + float32(x)*g.R, g.cy - float32(y)*g.R} }
	for _, ring := range rings {
		line := b.line[:0]
		front, turned := false, 0.0
		// along follows the horizon from the direction a to b, the short way:
		// a great circle's piece behind the globe turns less than half round.
		along := func(ax, ay, bx, by float64) {
			d := math.Atan2(ax*by-ay*bx, ax*bx+ay*by)
			turned += d
			if n := int(math.Abs(d) / step); n > 0 {
				from := math.Atan2(ay, ax)
				for i := 1; i <= n; i++ {
					sin, cos := math.Sincos(from + d*float64(i)/float64(n+1))
					line = append(line, at(cos, sin))
				}
			}
		}
		x0, y0, z0 := g.rotate(ring[len(ring)-1])
		for _, v := range ring {
			x1, y1, z1 := g.rotate(v)
			// Where the edge crosses the horizon, on its great circle.
			hx, hy := outward(x0*math.Abs(z1)+x1*math.Abs(z0), y0*math.Abs(z1)+y1*math.Abs(z0))
			ox0, oy0 := outward(x0, y0)
			ox1, oy1 := outward(x1, y1)
			switch {
			case z0 > 0 && z1 > 0:
				line = append(line, at(x1, y1))
			case z0 > 0:
				line = append(line, at(hx, hy))
				along(hx, hy, ox1, oy1)
				line = append(line, at(ox1, oy1))
			case z1 > 0:
				along(ox0, oy0, hx, hy)
				line = append(line, at(hx, hy), at(x1, y1))
			default:
				along(ox0, oy0, ox1, oy1)
				line = append(line, at(ox1, oy1))
			}
			front = front || z1 > 0
			x0, y0, z0 = x1, y1, z1
		}
		b.line = line
		if !front {
			// All of it is behind: it goes round the disc, or nowhere.
			if math.Abs(turned) > math.Pi {
				swapped = !swapped
			}
			continue
		}
		b.addClosed(p, view)
	}
	if swapped {
		b.line = b.line[:0]
		for a := 0.0; a < 2*math.Pi; a += step {
			sin, cos := math.Sincos(a)
			b.line = append(b.line, at(cos, sin))
		}
		b.addClosed(p, view)
	}
	return p
}

// outward is the point of the horizon straight out from the middle of the disc
// through (x, y); any one will do for the middle itself.
func outward(x, y float64) (ox, oy float64) {
	r := math.Hypot(x, y)
	if r == 0 {
		return 1, 0
	}
	return x / r, y / r
}

// addClosed adds the closed line b.line to p, cut to view: the mask of a path
// covers its bounds, and a globe zoomed in is many times larger than the box.
func (b *globeBuffers) addClosed(p *ui.Path, view ui.Rect) {
	for side := range 4 {
		axis, sign, limit := side%2, float32(1), [...]float32{view.X, view.Y, -view.X - view.W, -view.Y - view.H}[side]
		if side >= 2 {
			sign = -1
		}
		b.cut = b.cut[:0]
		if len(b.line) == 0 {
			return
		}
		prev := b.line[len(b.line)-1]
		dp := prev[axis]*sign - limit
		for _, q := range b.line {
			dq := q[axis]*sign - limit
			if (dp >= 0) != (dq >= 0) {
				t := dp / (dp - dq)
				b.cut = append(b.cut, [2]float32{prev[0] + (q[0]-prev[0])*t, prev[1] + (q[1]-prev[1])*t})
			}
			if dq >= 0 {
				b.cut = append(b.cut, q)
			}
			prev, dp = q, dq
		}
		b.line, b.cut = b.cut, b.line
	}
	if len(b.line) < 3 {
		return
	}
	p.MoveTo(b.line[0][0], b.line[0][1])
	for _, q := range b.line[1:] {
		p.LineTo(q[0], q[1])
	}
	p.Close()
}
