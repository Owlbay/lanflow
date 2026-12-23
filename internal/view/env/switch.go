package env

import (
	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
)

// SwitchState is where a Switch's knob is. On the way it rests in the
// middle, turning, until what it switches is done.
type SwitchState uint8

const (
	SwitchOff SwitchState = iota
	SwitchTurningOn
	SwitchTurningOff
	SwitchOn
)

// SwitchOf is the state of a switch that is on or off at once.
func SwitchOf(on bool) SwitchState {
	if on {
		return SwitchOn
	}
	return SwitchOff
}

// SwitchSize is a Switch's size.
type SwitchSize uint8

const (
	SwitchRow  SwitchSize = iota // in a row: 38×23, for a finger 52×32
	SwitchHero                   // connects: 78×46, a power icon on its knob; one per page at most
)

// switchShape is a switch's size, and the gap between its edge and its knob.
type switchShape struct{ w, h, gap float32 }

func switchShapeOf(c *ui.Context, size SwitchSize) switchShape {
	switch {
	case size == SwitchHero:
		return switchShape{78, 46, 4}
	case FormOf(c) == FormDesktop:
		return switchShape{38, 23, 2}
	}
	return switchShape{52, 32, 3}
}

// switchLook is what a switch shows: where its knob is, 0 at the off end and
// 1 at the on end, and its color.
type switchLook struct {
	knob  float32
	track ui.Color
}

func (s SwitchState) look(k *TokenSet) switchLook {
	switch s {
	case SwitchOff:
		return switchLook{0, k.Off}
	case SwitchOn:
		return switchLook{1, k.Accent}
	}
	return switchLook{0.5, k.Accent.Alpha(0.75)}
}

// switchMotion is a switch on its way from a look to that of its state.
type switchMotion struct {
	state SwitchState
	from  switchLook
	way   glide
}

func (m *switchMotion) mid(k *TokenSet, v float32) switchLook {
	to := m.state.look(k)
	return switchLook{lerp(m.from.knob, to.knob, v), m.from.track.Mix(to.track, v)}
}

// Switch is a switch: its knob's place is its state. It turns nothing
// itself: onTap runs for a click, or Enter or Space, in every state, so that
// one while it is on its way cancels. The knob goes where the next build's st
// says, from where it is.
//
// label names it. On its way it reads 正在连接 or 正在断开; a switch of
// something else than the connection says so with Value. Disabled(true) on
// the element dims it.
func Switch(c *ui.Context, size SwitchSize, st SwitchState, label string, onTap func()) ui.Element {
	k, shape := Tokens(c), switchShapeOf(c, size)
	// A finger's target is at least TouchSize high; the switch is drawn in
	// its middle.
	height := shape.h
	if FormOf(c) != FormDesktop {
		height = max(height, TouchSize)
	}
	el := ui.ButtonBase(c).Size(shape.w, height).Role(ui.RoleSwitch).Label(label).Cursor(ui.CursorPointer).FocusRing(false)
	busy := st == SwitchTurningOn || st == SwitchTurningOff
	switch st {
	case SwitchTurningOn:
		el.Mixed().Value(i18n.T("正在连接"))
	case SwitchTurningOff:
		el.Mixed().Value(i18n.T("正在断开"))
	default:
		el.Checked(st == SwitchOn)
	}
	if onTap != nil {
		el.OnClick(onTap)
	}

	m := ui.Local(el, "switch", func() switchMotion { return switchMotion{state: st} })
	if m.state != st {
		v, _ := m.way.at(c.Now(), MotionSwitch)
		m.from, m.state = m.mid(k, v), st
		m.way.set(c)
	}
	return el.Draw(func(p *ui.Painter, r ui.Rect) {
		r = ui.Rect{X: r.X, Y: r.Y + (r.H-shape.h)/2, W: r.W, H: shape.h}
		look := m.mid(k, m.way.paint(p, MotionSwitch))
		p.Fill(r, look.track, r.H/2)
		if k.SwitchOutlineWidth > 0 {
			p.Stroke(r, k.SwitchOutline, r.H/2, k.SwitchOutlineWidth)
		}
		d := r.H - 2*shape.gap
		// An overshoot stays inside the switch.
		x := max(1, min(shape.gap+look.knob*(r.W-2*shape.gap-d), r.W-d-1))
		knob := ui.Rect{X: r.X + x, Y: r.Y + shape.gap, W: d, H: d}
		for _, s := range lightTokens.shadows[ElevButton] {
			p.Shadow(knob, d/2, 0, s.y, s.blur, 0, s.color)
		}
		p.Fill(knob, k.OnFill, d/2)
		cx, cy := knob.X+d/2, knob.Y+d/2
		switch {
		case busy:
			paintSpinner(p, cx, cy, d*0.5, lightTokens.Muted)
		case size == SwitchHero:
			col := lightTokens.Nav
			if st == SwitchOn {
				col = k.Accent
			}
			i := d * 0.5
			p.Icon(Icon("power"), ui.Rect{X: cx - i/2, Y: cy - i/2, W: i, H: i}, col)
		}
		// What is leaving, as a dialog closing, is drawn after it was built.
		if el.Valid() && el.FocusVisible() {
			p.FocusRing(r, [4]float32{r.H / 2, r.H / 2, r.H / 2, r.H / 2})
		}
	})
}
