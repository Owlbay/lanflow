// The animations of the guide: what to press, played on a small window of the
// device at hand. A computer's has its system's window buttons and a pointer,
// a phone's and a tablet's a finger and the system's question about the VPN.

package overview

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// A scene is drawn in its own coordinates, sceneW × sceneH, scaled down where
// the page is narrower. It plays sceneRuns times, then rests on its end; so it
// does from the start where the system asks for less motion.
const (
	sceneW, sceneH = 320, 176
	sceneTime      = 5 * time.Second
	sceneRuns      = 3
	sceneRate      = 60 // frames a second
	sceneEnd       = float32(sceneTime) / float32(time.Second)
)

// scene draws a moment of an animation: t is in seconds, up to sceneEnd.
type scene struct {
	p      *ui.Painter
	k      *env.TokenSet
	t      float32
	in     ui.Rect // the inside of the device
	screen ui.Rect // all of it, with corners of radius
	radius float32

	touch, phone, mac, material bool

	size float32 // of its text, which stays as it is where the system enlarges text
	bold int
}

// guideScene plays the animation of step. The title and the text beside it say
// the same: screen readers do without it.
func (p *Page) guideScene(c *ui.Context, step guideStep, wide float32) {
	size, bold := env.TextStyle(c, env.TextMini)
	s := scene{
		k: env.Tokens(c), touch: p.e.Mobile, phone: p.e.Phone, mac: p.e.Mac, material: env.Material(),
		size: size / env.TextScale(c), bold: bold,
	}
	scale := float32(1)
	if wide > 0 {
		scale = min(1, wide/sceneW)
	}
	el := ui.Box(c.Key("scene:"+string(rune('0'+step)))).Size(sceneW*scale, sceneH*scale).Shrink(0).AccessHidden(true)
	began := *ui.Local(el, "began", c.Now)
	el.Draw(func(pt *ui.Painter, r ui.Rect) {
		s.p, s.t = pt, sceneEnd
		if run := pt.Now().Sub(began); run < sceneRuns*sceneTime && !pt.Preferences().ReduceMotion {
			s.t = float32((run % sceneTime).Seconds())
			pt.AnimationFrameRate(sceneRate)
		}
		pt.Transform(ui.Translation(r.X, r.Y).Then(ui.Scaling(scale, scale)), 0, 0, func() {
			s.device(func() {
				switch step {
				case guideImport:
					s.importing()
				case guideConnect:
					s.connecting()
				case guideNode:
					s.choosing()
				}
			})
		})
	})
}

// ---- time ----

// over is how much of the time from a to b has passed, eased, from 0 to 1.
func (s *scene) over(a, b float32) float32 {
	v := max(0, min(1, (s.t-a)/(b-a)))
	return v * v * (3 - 2*v)
}

// pressing is how far down a press at t = at is, from 0 to 1.
func (s *scene) pressing(at float32) float32 {
	return max(0, 1-float32(math.Abs(float64(s.t-at)))/0.16)
}

// ---- parts ----

// device draws the device's outline and what fn draws inside it.
func (s *scene) device(fn func()) {
	k, box := s.k, ui.Rect{W: sceneW, H: sceneH}
	bar := float32(20) // the window's title bar, the status bar
	radius := float32(14)
	if s.phone { // its top
		box.X, box.W, radius = 50, 220, 28
	}
	line := k.Line
	s.p.Clip(box, 0, func() {
		whole := box
		if s.phone {
			whole.H += radius * 2 // goes on below
		}
		s.p.Fill(whole, k.Card, radius)
		s.p.Stroke(whole, line, radius, 1)
		switch {
		case s.phone:
			s.p.Fill(ui.Rect{X: box.X + box.W/2 - 22, Y: 9, W: 44, H: 8}, k.Track, 4)
			bar = 24
		case s.touch:
			s.p.Fill(ui.Rect{X: box.W/2 - 3, Y: 8, W: 6, H: 6}, k.Track, 3)
		case s.mac:
			for i := range 3 {
				s.p.Fill(ui.Rect{X: 11 + float32(i)*11, Y: 9, W: 7, H: 7}, k.Off, 3.5)
			}
		default: // minimize, maximize, close
			y := float32(12)
			s.p.Line(252, y, 260, y, 1, k.Muted)
			s.p.Stroke(ui.Rect{X: 273, Y: y - 4, W: 8, H: 8}, k.Muted, 0, 1)
			s.p.Icon(env.Icon("close"), ui.Rect{X: 292, Y: y - 6, W: 12, H: 12}, k.Muted)
		}
		s.screen, s.radius = whole, radius
		s.in = ui.Rect{X: box.X + 16, Y: bar + 8, W: box.W - 32, H: box.H - bar - 20}
		fn()
	})
}

// text draws str with its middle at the height y: from x, or centered on it.
func (s *scene) text(str string, x, y float32, col ui.Color, centered bool) {
	sp := ui.Span{Text: str, Size: s.size, Weight: s.bold, Features: "tnum"}
	sp.Color = col
	w, h := s.p.MeasureText(0, sp)
	if centered {
		x -= w / 2
	}
	s.p.RichText(x, y-h/2, 0, sp)
}

// icon draws an icon of size d around (x, y).
func (s *scene) icon(name string, x, y, d float32, col ui.Color) {
	s.p.Icon(env.Icon(name), ui.Rect{X: x - d/2, Y: y - d/2, W: d, H: d}, col)
}

// tile is a square of size d around (x, y) with an icon.
func (s *scene) tile(name string, x, y, d float32, ground, col ui.Color) {
	s.p.Fill(ui.Rect{X: x - d/2, Y: y - d/2, W: d, H: d}, ground, d/4)
	s.icon(name, x, y, d/2, col)
}

// button is a button with a label, shrinking as it is pressed.
func (s *scene) button(r ui.Rect, label string, ground, col ui.Color, pressed float32) {
	v := 1 - (1-env.PressScale)*pressed
	s.p.Transform(ui.Scaling(v, v), r.X+r.W/2, r.Y+r.H/2, func() {
		s.p.Fill(r, ground, r.H/2)
		s.text(label, r.X+r.W/2, r.Y+r.H/2, col, true)
	})
}

// toggle is a switch h high around (x, y); on is how far it is on.
func (s *scene) toggle(x, y, h, on float32) {
	w := h * 1.7
	r := ui.Rect{X: x - w/2, Y: y - h/2, W: w, H: h}
	s.p.Fill(r, s.k.Off.Mix(s.k.Accent, on), h/2)
	d := h - 4
	s.p.Fill(ui.Rect{X: r.X + 2 + on*(w-d-4), Y: r.Y + 2, W: d, H: d}, s.k.Knob, d/2)
}

// stop is where the pointer is at a moment.
type stop struct{ at, x, y float32 }

// pointer draws the pointer, or the finger, on its way along stops, pressing
// at the moments presses. It shows from the first stop to a little after the
// last.
func (s *scene) pointer(stops []stop, presses ...float32) {
	last := stops[len(stops)-1]
	shown := s.over(stops[0].at, stops[0].at+0.25) * (1 - s.over(last.at+0.5, last.at+0.8))
	if shown == 0 {
		return
	}
	x, y := stops[0].x, stops[0].y
	for i := 1; i < len(stops); i++ {
		v := s.over(stops[i-1].at, stops[i].at)
		x, y = x+(stops[i].x-x)*v, y+(stops[i].y-y)*v
	}
	press := float32(0)
	for _, at := range presses {
		press = max(press, s.pressing(at))
	}
	if s.touch {
		d := 26 - 6*press
		r := ui.Rect{X: x - d/2, Y: y - d/2, W: d, H: d}
		s.p.Fill(r, s.k.Text.Alpha(env.FadeRoutes*(1+press)*shown), d/2)
		s.p.Stroke(r, s.k.Text.Alpha(env.FadeStart*shown), d/2, 1.5)
		return
	}
	v := 1 - 0.15*press
	s.p.Transform(ui.Translation(x, y).Then(ui.Scaling(v, v)), 0, 0, func() {
		s.p.FillPath(arrow, s.k.Text.Alpha(shown))
		s.p.StrokePath(arrow, 1.2, s.k.Card.Alpha(shown))
	})
}

// arrow is a computer's pointer, its tip at 0, 0.
var arrow = ui.MustParsePath("M0 0 L0 16 L4 12.4 L6.8 18.4 L9.6 17.1 L6.9 11.2 L12 11 Z")

// ---- the scenes ----

// sceneNodes are the nodes the scenes show, and their latency.
var sceneNodes = []struct{ code, name, delay string }{
	{"HK", "HK 01", "142 ms"},
	{"JP", "JP 03", "46 ms"},
	{"SG", "SG 02", "98 ms"},
	{"US", "US 01", "187 ms"},
}

// importing: the link is copied, the button pressed, and the nodes come.
func (s *scene) importing() {
	const copied, pressed = 1.2, 2.3
	k, in := s.k, s.in
	row := ui.Rect{X: in.X, Y: in.Y + 16, W: in.W, H: 36}
	btn := ui.Rect{X: in.X + in.W/2 - 34, Y: in.Y + 78, W: 68, H: 30}
	copyX, copyY := row.X+row.W-20, row.Y+row.H/2
	if gone := s.over(pressed+0.1, pressed+0.4); gone < 1 {
		a := 1 - gone
		s.p.Fill(row, k.Track.Alpha(a), 10)
		s.icon("link", row.X+18, copyY, 14, k.AccentText.Alpha(a))
		s.text("https://…", row.X+32, copyY, k.Text.Alpha(a), false)
		if s.t < copied {
			s.icon("copy", copyX, copyY, 14, k.Nav.Alpha(a))
		} else {
			s.icon("check", copyX, copyY, 14, k.OkText.Alpha(a))
		}
		s.button(btn, i18n.T("导入"), k.Accent.Alpha(a), k.OnAccent.Alpha(a), s.pressing(pressed))
	}
	for i, n := range sceneNodes[:3] {
		at := pressed + 0.5 + float32(i)*0.18
		a := s.over(at, at+0.35)
		if a == 0 {
			continue
		}
		s.node(ui.Rect{X: in.X, Y: in.Y + 2 + float32(i)*42 + 10*(1-a), W: in.W, H: 36}, n.code, n.name, n.delay, a)
	}
	s.pointer([]stop{{0.2, in.X + in.W*0.6, in.Y + 110}, {copied - 0.1, copyX, copyY}, {copied + 0.3, copyX, copyY}, {pressed - 0.1, btn.X + btn.W/2, btn.Y + btn.H/2}}, copied, pressed)
}

// node is a node's row, or card, faded in as far as a.
func (s *scene) node(r ui.Rect, code, name, delay string, a float32) {
	k, y := s.k, r.Y+r.H/2
	s.p.Fill(r, k.Track.Alpha(a), 10)
	s.p.Fill(ui.Rect{X: r.X + 8, Y: y - 11, W: 24, H: 22}, k.Card.Alpha(a), 6)
	s.text(code, r.X+20, y, k.Nav.Alpha(a), true)
	s.text(name, r.X+40, y, k.Text.Alpha(a), false)
	if delay != "" {
		w, _ := s.p.MeasureText(0, ui.Span{Text: delay, Size: s.size, Weight: s.bold, Features: "tnum"})
		s.text(delay, r.X+r.W-w-12, y, k.OkText.Alpha(a), false)
	}
}

// connecting: the switch is turned on, on a phone or a tablet the system's
// question is answered, and the traffic starts to flow.
func (s *scene) connecting() {
	k, in := s.k, s.in
	const tapped = 1.2
	on := s.over(tapped, tapped+0.3)
	flowing := float32(tapped + 0.4)
	const asked, allowed = tapped + 0.3, 2.7
	if s.touch {
		on = s.over(allowed+0.1, allowed+0.4)
		flowing = allowed + 0.5
	}
	card := ui.Rect{X: in.X, Y: in.Y + 2, W: in.W, H: 44}
	y := card.Y + card.H/2
	s.p.Fill(card, k.Track, 12)
	name, icon := "VPN", "power"
	if !s.touch {
		name, icon = i18n.T("系统代理"), "proxies"
	}
	s.icon(icon, card.X+22, y, 16, k.Nav)
	s.text(name, card.X+38, y, k.Text, false)
	knobX := card.X + card.W - 32
	s.toggle(knobX, y, 22, on)

	// The apps, the node, the internet.
	line := in.Y + 92
	x0, x1 := in.X+22, in.X+in.W-22
	mid := (x0 + x1) / 2
	s.p.StrokePolyline([][2]float32{{x0, line}, {x1, line}}, 2, k.Line)
	lit := s.over(flowing, flowing+0.9)
	if lit > 0 {
		s.p.StrokePolyline([][2]float32{{x0, line}, {x0 + (x1-x0)*lit, line}}, 2, k.Main)
	}
	if s.t > flowing+0.9 && s.t < sceneEnd-0.1 {
		for i := range 3 {
			v := float32(math.Mod(float64((s.t-flowing)*0.7)+float64(i)/3, 1))
			s.p.Fill(ui.Rect{X: x0 + (x1-x0)*v - 3, Y: line - 3, W: 6, H: 6}, k.Main, 3)
		}
	}
	reach := func(at float32) (ground, col ui.Color) {
		v := s.over(flowing+at, flowing+at+0.25)
		return k.Track.Mix(k.AccentSoft, v), k.Nav.Mix(k.AccentText, v)
	}
	ground, col := reach(0)
	s.tile("apps", x0, line, 36, ground, col)
	ground, col = reach(0.4)
	s.tile("server", mid, line, 36, ground, col)
	ground, col = reach(0.8)
	s.tile("proxies", x1, line, 36, ground, col)
	if v := s.over(flowing+0.9, flowing+1.1); v > 0 { // it is reached
		b := ui.Rect{X: x1 + 7, Y: line - 26, W: 18, H: 18}
		s.p.Fill(b, k.OkSoft.Alpha(v), 9)
		s.icon("check", b.X+9, b.Y+9, 11, k.OkText.Alpha(v))
	}

	if !s.touch {
		s.pointer([]stop{{0.2, in.X + in.W*0.5, in.Y + 120}, {tapped - 0.1, knobX, y}}, tapped)
		return
	}
	ok := s.question(s.over(asked, asked+0.25)*(1-s.over(allowed+0.05, allowed+0.25)), s.pressing(allowed))
	s.pointer([]stop{{0.2, in.X + in.W*0.5, in.Y + 120}, {tapped - 0.1, knobX, y}, {asked + 0.4, knobX, y}, {allowed - 0.1, ok.X + ok.W/2, ok.Y + ok.H/2}}, tapped, allowed)
}

// question is the system's question whether the app may set up a VPN, faded in
// as far as a. It returns where its yes is.
func (s *scene) question(a, pressed float32) (yes ui.Rect) {
	k := s.k
	box := ui.Rect{X: sceneW/2 - 86, Y: 44, W: 172, H: 96}
	yes = ui.Rect{X: box.X + 90, Y: box.Y + 60, W: 70, H: 26}
	if a == 0 {
		return yes
	}
	s.p.Fill(s.screen, ui.Transparent.Mix(k.Scrim, a), s.radius)
	s.p.Fill(box, k.Card.Alpha(a), 16)
	s.p.Stroke(box, k.Line.Alpha(a), 16, 1)
	s.text("Lanflow · VPN", sceneW/2, box.Y+20, k.Text.Alpha(a), true)
	for i, w := range []float32{120, 84} {
		s.p.Fill(ui.Rect{X: sceneW/2 - w/2, Y: box.Y + 34 + float32(i)*9, W: w, H: 4}, k.Track.Alpha(a), 2)
	}
	no, ok := sceneAnswers(s.material)
	s.button(ui.Rect{X: box.X + 12, Y: yes.Y, W: 70, H: yes.H}, no, k.Track.Alpha(a), k.Nav.Alpha(a), 0)
	s.button(yes, ok, k.Accent.Alpha(a), k.OnAccent.Alpha(a), pressed)
	return yes
}

// choosing: another node is pressed, and is in use.
func (s *scene) choosing() {
	const pressed = 1.6
	k, in := s.k, s.in
	w, h := (in.W-10)/2, float32(56)
	at := func(i int) ui.Rect {
		return ui.Rect{X: in.X + float32(i%2)*(w+10), Y: in.Y + 2 + float32(i/2)*(h+10), W: w, H: h}
	}
	moved := s.over(pressed, pressed+0.25)
	for i, n := range sceneNodes {
		r := at(i)
		chosen := float32(0)
		switch i {
		case 0:
			chosen = 1 - moved
		case 1:
			chosen = moved
		}
		press := float32(0)
		if i == 1 {
			press = s.pressing(pressed)
		}
		v := 1 - (1-env.PressScale)*press
		s.p.Transform(ui.Scaling(v, v), r.X+r.W/2, r.Y+r.H/2, func() {
			s.p.Fill(r, k.Track, 12)
			s.text(n.name, r.X+12, r.Y+19, k.Text, false)
			s.text(n.delay, r.X+12, r.Y+38, k.OkText, false)
			if chosen > 0 {
				s.p.Stroke(r, k.Ring.Alpha(chosen), 12, k.RingWidth)
				s.icon("check", r.X+r.W-16, r.Y+19, 14, k.AccentText.Alpha(chosen))
			}
		})
	}
	to := at(1)
	s.pointer([]stop{{0.3, in.X + in.W*0.4, in.Y + 110}, {pressed - 0.1, to.X + to.W*0.6, to.Y + to.H*0.6}}, pressed)
}

// sceneAnswers are the buttons of the system's question: Android's, iOS's.
func sceneAnswers(material bool) (no, yes string) {
	if material {
		return i18n.T("取消"), i18n.T("确定")
	}
	return i18n.T("不允许"), i18n.T("允许")
}
