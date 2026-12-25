package env

import (
	"sync/atomic"

	"github.com/egoist/mygo/ui"
)

// The least and the most that text is scaled by.
const (
	MinTextScale = 0.8
	MaxTextScale = 2
)

// TextChoice is how the user wants the app's text (设置 › 主题配置).
type TextChoice struct {
	Scale float32 // times the usual size; 0 = as the system asks
	Font  string  // a font family; "" = the system's
}

var textChoice atomic.Pointer[TextChoice]

func init() { textChoice.Store(&TextChoice{}) }

// SetText has the app's text follow t, in every window from its next frame on.
// From any goroutine.
func SetText(t TextChoice) { textChoice.Store(&t) }

// TextChosen returns what SetText was given last.
func TextChosen() TextChoice { return *textChoice.Load() }

// Slider is a slider that sets *value between lo and hi, in steps of step,
// each with a tick. Changed reports a new value, PressedButton that it is
// still being dragged.
func Slider(c *ui.Context, value *float64, lo, hi, step float64, label string) ui.Element {
	k, s := Tokens(c), Sizes(c)
	const knob, track, tick = 20, 6, 3
	el := ui.SliderBase(c, value, lo, hi).Step(step).Label(label).Height(s.Control).PaddingX(knob / 2).
		MinWidth(4 * knob).Radius(RadiusFull).Cursor(ui.CursorPointer)
	steps := int((hi-lo)/step + 0.5)
	return el.Draw(func(p *ui.Painter, r ui.Rect) {
		left, w, mid := r.X+knob/2, r.W-knob, r.Y+r.H/2
		at := left + w*float32(max(0, min(1, (*value-lo)/(hi-lo))))
		groove := ui.Rect{X: r.X, Y: mid - track/2, W: r.W, H: track}
		p.Fill(groove, k.Track, track/2)
		if k.OutlineWidth > 0 {
			p.Stroke(groove, k.Outline, track/2, k.OutlineWidth)
		}
		p.Fill(ui.Rect{X: r.X, Y: groove.Y, W: at - r.X, H: track}, k.Accent, track/2)
		for i := range steps + 1 {
			x := left + w*float32(i)/float32(steps)
			color := k.Muted
			if x < at {
				color = k.OnAccent
			}
			p.Fill(ui.Rect{X: x - tick/2.0, Y: mid - tick/2.0, W: tick, H: tick}, color, tick/2.0)
		}
		ball := ui.Rect{X: at - knob/2, Y: mid - knob/2, W: knob, H: knob}
		k.knobShadow.paint(p, ball, knob/2)
		p.Fill(ball, k.Knob, knob/2)
		p.Stroke(ball, k.Accent, knob/2, 2)
	})
}
