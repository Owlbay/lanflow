package env

// What moves in the controls moves in their Draw, at the time of the frame
// painted, so that a frame of an animation paints the window again without
// building the view (DESIGN.md §6).

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

// glide is how far something is on its way from where it was to where it
// belongs. Set out again on the way, it goes on from where it is: the owner
// keeps that place as the new start.
type glide struct{ start time.Time }

// set starts the way at now, or skips it where nothing is to move.
func (g *glide) set(c *ui.Context) {
	g.start = c.Now()
	if c.Preferences().ReduceMotion || c.Instant() {
		g.start = time.Time{}
	}
}

// at returns how far along the way a it is at now: from 0 to 1, past 1 where
// a's curve overshoots. done tells that it arrived.
func (g glide) at(now time.Time, a ui.Animation) (v float32, done bool) {
	d := now.Sub(g.start)
	if g.start.IsZero() || d >= a.Duration {
		return 1, true
	}
	ease := a.Ease
	if ease == nil {
		ease = ui.EaseOut
	}
	return ease(max(0, float32(d)/float32(a.Duration))), false
}

// paint is at for a Draw, which it has painted again until it arrived.
func (g glide) paint(p *ui.Painter, a ui.Animation) float32 {
	if p.Preferences().ReduceMotion {
		return 1
	}
	v, done := g.at(p.Now(), a)
	if !done {
		p.AnimationFrame()
	}
	return v
}

func lerp(a, b, t float32) float32 { return a + (b-a)*t }

// What goes on until something is done, a spinner's turn or a breath, is
// painted 30 times a second.
const (
	idleFrame  = time.Second / 30
	spinTurn   = 900 * time.Millisecond
	breathTime = 1600 * time.Millisecond
)

// phase returns how far into a period p's frame is, from 0 to 1, and has it
// painted again for the next; always 0 where the system asks for less motion.
func phase(p *ui.Painter, period time.Duration) float32 {
	if p.Preferences().ReduceMotion {
		return 0
	}
	p.After(idleFrame)
	return float32(p.Now().UnixNano()%int64(period)) / float32(period)
}

// breath is the opacity of what breathes: from 1 down to 0.35 and back.
func breath(p *ui.Painter) float32 {
	return 0.675 + 0.325*float32(math.Cos(2*math.Pi*float64(phase(p, breathTime))))
}

// paintSpinner draws an open ring of diameter d around (x, y), turning.
func paintSpinner(p *ui.Painter, x, y, d float32, col ui.Color) {
	const steps, open = 28, 0.2 // of the ring's turn
	w := max(1.5, d/9)
	r := (d - w) / 2
	var path ui.Path
	for i := range steps + 1 {
		sin, cos := math.Sincos(2 * math.Pi * (1 - open) * float64(i) / steps)
		px, py := x+r*float32(sin), y-r*float32(cos)
		if i == 0 {
			path.MoveTo(px, py)
		} else {
			path.LineTo(px, py)
		}
	}
	p.Transform(ui.Rotation(360*phase(p, spinTurn)), x, y, func() { p.StrokePath(&path, w, col) })
}

// Spinner shows that something is being done, in a box of size, named label
// for screen readers. It stands still where the system asks for less motion:
// a text beside it says what is going on.
func Spinner(c *ui.Context, size float32, label string) ui.Element {
	col := Tokens(c).Muted
	return ui.Box(c).Size(size, size).Shrink(0).Role(ui.RoleProgress).Label(label).Draw(func(p *ui.Painter, r ui.Rect) {
		paintSpinner(p, r.X+r.W/2, r.Y+r.H/2, min(r.W, r.H), col)
	})
}

// breathingText is s at a level in col, growing fainter and back, as a value
// about to be replaced.
func breathingText(c *ui.Context, l TextLevel, s string, col ui.Color) ui.Element {
	size, weight := TextStyle(c, l)
	// Shaped as the text is: Painter.RichText's lines are as high as the
	// theme's text, and a smaller one lies lower in them.
	line := ui.ShapeText(s, ui.Font{Family: c.Theme().Font, Size: size, Weight: weight, Features: "tnum"}, 0)
	// The text itself only takes its room, and names the element.
	return Num(c, l, s).TextColor(ui.Transparent).Draw(func(p *ui.Painter, r ui.Rect) {
		p.TextLayout(line, r.X, r.Y, col.Alpha(breath(p)))
	})
}

// dotSize is the size of a status dot.
const dotSize = 8

// StatusDot is the dot before a status's text, breathing while it is on its
// way, as connecting.
func StatusDot(c *ui.Context, col ui.Color, breathing bool) ui.Element {
	return ui.Box(c).Size(dotSize, dotSize).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
		alpha := float32(1)
		if breathing {
			alpha = breath(p)
		}
		p.Fill(r, col.Alpha(alpha), r.H/2)
	})
}
