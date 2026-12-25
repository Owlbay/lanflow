package env

import (
	"math"
	"runtime"
	"sync/atomic"
	"time"
	"weak"

	"github.com/egoist/mygo/ui"
)

// LookChange has a new look, light, dark or another accent, spread over the
// window from where the user chose it: a circle growing over the old look, the
// new one inside (specs/appearance §4). A change nobody chose in this window,
// the system's, a sync's or another window's, shows at once.
//
// The old look is a picture of the window, taken on the GPU as a frame is
// painted. What is built, laid out, clicked and scrolled is the new look
// alone. Only once the picture is taken is the choice carried out: the
// system's own parts, as a title bar, and the page's, as the setting's slider,
// change with the window.
//
// All of it is for the UI thread, but for Busy.
type LookChange struct {
	// Post runs fn on the UI thread, between frames.
	Post func(fn func())
	// Apply gives the app the appearance ("system", "light", "dark").
	Apply func(appearance string)
	// Bars gives the icons of a phone's bars the color for a look, until nil
	// has them follow the app's again; may be nil.
	Bars func(l *Look)
	// AtOnce tells that the look has changed by the time Apply returns, if it
	// does at all: a computer's does, a phone tells later.
	AtOnce bool
	// Stored is called, from any goroutine, once a choice was stored or could
	// not be (Env.LookUnsaved); may be nil.
	Stored func()
	// Software spreads the look where no GPU draws, too: for tests.
	Software bool

	known bool
	look  Look // the look shown
	w, h  float32
	ask   *lookAsk
	busy  atomic.Bool

	fx     *lookEffect
	until  time.Time // chosen and carried out: the look may change until then
	told   bool      // it has not by now: it does not (AtOnce)
	barsOn bool      // Bars holds them

	keyboard bool
	keysGone time.Time // when the keyboard began to go

	collect *time.Timer
}

// lookAsk is a choice not carried out yet.
type lookAsk struct {
	appearance string
	accent     *string // an accent was chosen, not an appearance
	from       ui.Point
	at         time.Time // when what it was chosen in is gone
	closes     bool      // it was chosen in something that closes
	taking     bool      // the next picture is for it
	save       func(appearance string)
}

const (
	// lookSettle is how long the system may take to change its appearance.
	lookSettle = 250 * time.Millisecond
	// lookAfter is added to the time a menu or a dialog takes to go, which
	// begins with the frame after the choice.
	lookAfter = 2 * time.Second / 60
	// keyboardOut is how long a phone's keyboard slides after its room is
	// given back, and keyboardWait the longest to wait for one.
	keyboardOut  = 250 * time.Millisecond
	keyboardWait = time.Second
	// lookCollect is when the old picture's memory is given back.
	lookCollect = time.Second
)

// is reports whether the choice is for the look l. What the system says is
// known only once it is asked.
func (a *lookAsk) is(l Look) bool {
	if a.accent != nil {
		return *a.accent == l.Accent
	}
	return a.appearance == "dark" && l.Dark || a.appearance == "light" && !l.Dark
}

// Busy reports whether a change was chosen or is on its way; from any
// goroutine.
func (l *LookChange) Busy() bool { return l.busy.Load() }

// Changing reports whether the window is painted through the change.
func (l *LookChange) Changing() bool { return l.fx != nil }

// Frame returns the look for this frame, and draws the change. It comes first
// in a window's view, before ApplyThemeAs.
func (l *LookChange) Frame(c *ui.Context) Look {
	now, is := c.Now(), LookOf(c)
	w, h := c.Size()
	if !l.known {
		l.known, l.look = true, is
	}
	resized := w != l.w || h != l.h
	l.w, l.h = w, h
	l.watchKeyboard(c, now)

	switch f := l.fx; {
	case f == nil:
	case f.done:
		l.drop()
	case resized, f.refused, f.copying && f.painted:
		// The picture no longer fits, or there is none: a window too large
		// for a layer is painted without the effect.
		l.now()
	}
	if (l.fx != nil || l.ask != nil) && c.WindowHidden() {
		l.now()
	}

	held := l.fx != nil && l.fx.stage == lookHeld
	switch {
	case held && is != l.look:
		l.fx.stage, l.fx.start = lookGrows, time.Time{}
		l.look, l.until = is, time.Time{}
	case is != l.look:
		l.look = is
		l.drop()
	case held && !l.until.IsZero():
		if left := l.until.Sub(now); left > 0 && !l.told {
			c.After(left)
		} else {
			l.drop() // the same look under another name
		}
	}

	if a := l.ask; a != nil && !a.taking {
		if left := l.left(a, now); left > 0 {
			c.After(left)
		} else {
			l.take(c)
		}
	}
	l.attach(c)
	l.busy.Store(l.fx != nil || l.ask != nil)
	return l.look
}

// watchKeyboard notes when a phone's keyboard goes.
func (l *LookChange) watchKeyboard(c *ui.Context, now time.Time) {
	_, _, bottom, _ := c.SafeArea()
	up := FormOf(c) != FormDesktop && bottom >= keyboardMin
	if l.keyboard && !up {
		l.keysGone = now
	}
	l.keyboard = up
}

// left is how long a is still to wait: for the menu or dialog it was chosen in
// to be gone, and the keyboard with it.
func (l *LookChange) left(a *lookAsk, now time.Time) time.Duration {
	left := a.at.Sub(now)
	if !a.closes || now.Sub(a.at) > keyboardWait {
		return left
	}
	if l.keyboard {
		return max(left, keyboardOut/5) // look again
	}
	return max(left, l.keysGone.Add(keyboardOut).Sub(now))
}

// choose has the look change to a's.
func (l *LookChange) choose(c *ui.Context, a *lookAsk) {
	if old := l.ask; old != nil && (old.accent == nil) != (a.accent == nil) {
		// The one of the other kind still counts: it shows at once.
		if l.fx != nil {
			l.fx.copying = false
		}
		l.now()
	}
	if old := l.ask; old != nil && old.taking {
		a.taking = true // the picture on its way is for a
		l.fx.next = a.from
		l.ask = a
		return
	}
	l.ask = a
	if a.is(l.look) || c.Preferences().ReduceMotion || !a.at.After(c.Now()) {
		l.take(c)
	} else {
		c.After(a.at.Sub(c.Now()))
	}
	l.attach(c)
	l.busy.Store(l.fx != nil || l.ask != nil)
}

// take has the picture for the choice taken as this frame is painted, or
// carries the choice out at once where nothing is to spread.
func (l *LookChange) take(c *ui.Context) {
	a := l.ask
	switch {
	case a.is(l.look):
		l.carryOut()
		if l.fx != nil && l.fx.stage == lookHeld {
			l.drop() // back before it began
		}
	case c.Preferences().ReduceMotion:
		l.now()
	case l.fx != nil && l.fx.stage == lookHeld:
		l.fx.from = a.from // the picture is the one it needs
		l.until, l.told = c.Now().Add(lookSettle), false
		l.carryOut()
	default:
		if l.fx == nil {
			l.fx = &lookEffect{l: l}
		}
		a.taking = true
		l.fx.copying, l.fx.painted, l.fx.next = true, false, a.from
		l.fx.redraw = c.Invalidate
		c.AnimationFrame()
	}
}

// attach has the window painted through the change on its way.
func (l *LookChange) attach(c *ui.Context) {
	if f := l.fx; f != nil {
		// Draw runs also where the window is painted without the effect.
		c.Root().Effect(f).Draw(func(*ui.Painter, ui.Rect) { f.painted = f.copying })
	}
}

// taken is called as the picture was taken.
func (l *LookChange) taken(now time.Time) {
	l.until, l.told = now.Add(lookSettle), false
	if !l.barsOn && l.Bars != nil {
		l.barsOn = true
		old := l.look
		l.post(func() { l.Bars(&old) }) // the system's change is not to change them
	}
	l.carryOut()
}

// carryOut applies the choice and has it saved.
func (l *LookChange) carryOut() {
	if a := l.ask; a != nil {
		l.ask = nil
		l.post(func() {
			if a.accent != nil {
				SetAccent(*a.accent)
				l.told = true
				a.save(a.appearance)
				return
			}
			if l.Apply != nil {
				l.Apply(a.appearance)
			}
			l.told = l.AtOnce
			a.save(a.appearance)
		})
	}
}

// Stop ends a change on its way, and carries out one still waiting: the new
// look shows at once, whole.
func (l *LookChange) Stop() {
	l.now()
	l.busy.Store(false)
}

func (l *LookChange) now() {
	l.carryOut()
	l.drop()
}

// drop paints the window as it is again and gives back the old picture.
func (l *LookChange) drop() {
	l.until = time.Time{}
	if l.barsOn {
		l.barsOn = false
		l.post(func() { l.Bars(nil) })
	}
	if a := l.ask; a != nil {
		a.taking = false
	}
	if l.fx == nil {
		return
	}
	old, spare := weak.Make(l.fx.old), weak.Make(l.fx.spare)
	l.fx = nil
	// The GPU's texture goes once the canvas is collected, but its few bytes
	// of Go memory do not make that happen for minutes. By then the frames
	// that showed it are gone; where they are late, it is tried again.
	if l.collect != nil {
		l.collect.Stop()
	}
	l.collect = time.AfterFunc(lookCollect, func() {
		for range 5 {
			if runtime.GC(); old.Value() == nil && spare.Value() == nil {
				return
			}
			time.Sleep(lookCollect)
		}
	})
}

func (l *LookChange) post(fn func()) {
	if l.Post == nil {
		fn()
		return
	}
	l.Post(fn)
}

// lookStage is how far a change is.
type lookStage uint8

const (
	lookOld   lookStage = iota // the window as it is, to take its picture
	lookHeld                   // the picture alone, until the look changes
	lookGrows                  // the picture, and the window in the circle
)

// lookEffect paints the window through a layer (ui.Effect).
type lookEffect struct {
	l      *LookChange
	stage  lookStage
	redraw func()

	old, spare *ui.Canvas // the picture shown; the one before it, to draw the next in
	from       ui.Point
	next       ui.Point // from of the change whose picture is to be taken

	copying bool // take the picture
	painted bool // the window was painted while copying
	refused bool // there is no GPU to take it with

	start  time.Time
	r      float32 // the circle's radius
	passed bool    // it went over a phone's status bar
	done   bool
}

func (f *lookEffect) EffectMargin() ui.Point { return ui.Point{} }

func (f *lookEffect) PaintEffect(p *ui.Painter, box ui.Rect, content *ui.Bitmap, _ ui.Point) {
	w, h := content.Size()
	s := p.Scale()
	if f.stage == lookGrows {
		f.grow(p.Now(), box)
	}
	if f.copying {
		f.copying, f.painted = false, false
		if p.Accelerated() || f.l.Software {
			// A canvas cannot be drawn into itself: one that is still growing
			// needs a second, and no change after it a third.
			cv := f.spare
			if cv == nil || !sized(cv, w, h) {
				cv = ui.NewCanvas(w, h)
			}
			cv.Draw(p, func(cp *ui.Painter) {
				at := ui.Point{X: (f.from.X - box.X) * s, Y: (f.from.Y - box.Y) * s}
				f.paint(cp, ui.Rect{W: float32(w), H: float32(h)}, content, at, f.r*s)
			})
			f.old, f.spare = cv, f.old
			f.stage, f.from, f.passed, f.done = lookHeld, f.next, false, false
			f.l.taken(p.Now())
		} else {
			f.refused = true
		}
		f.redraw()
	}
	// Pixel by pixel, where the window is not a whole number of DIPs.
	f.paint(p, ui.Rect{X: box.X, Y: box.Y, W: float32(w) / s, H: float32(h) / s}, content, f.from, f.r)
	if f.stage == lookGrows && !f.done {
		p.AnimationFrame()
	}
}

func sized(cv *ui.Canvas, w, h int) bool {
	cw, ch := cv.Size()
	return cw == w && ch == h
}

// grow sets the circle's radius for now.
func (f *lookEffect) grow(now time.Time, box ui.Rect) {
	// The clock starts with the second frame: the first, which builds
	// everything in the new look, takes longer.
	var at time.Duration
	if f.start.IsZero() {
		f.start = now
	} else {
		at = now.Sub(f.start)
	}
	v := min(max(float32(at)/float32(MotionLook.Duration), 0.02), 1)
	far := func(x, y float32) float32 {
		return float32(math.Hypot(float64(x-f.from.X), float64(y-f.from.Y)))
	}
	right, end := box.X+box.W, box.Y+box.H
	f.r = MotionLook.Ease(v) * max(far(box.X, box.Y), far(right, box.Y), far(box.X, end), far(right, end))
	if !f.passed && f.l.barsOn && f.r >= far(box.X+box.W/2, box.Y) {
		f.passed = true
		l, look := f.l, f.l.look
		l.post(func() {
			if l.barsOn {
				l.Bars(&look)
			}
		})
	}
	if v >= 1 && !f.done {
		f.done = true
		f.redraw() // without the layer
	}
}

// paint paints the window into all: content, or the picture with content in a
// circle of radius r around at.
func (f *lookEffect) paint(p *ui.Painter, all ui.Rect, content *ui.Bitmap, at ui.Point, r float32) {
	if f.stage == lookOld || f.done {
		p.ImageRegion(content, ui.Rect{}, all, ui.ImageOptions{})
		return
	}
	p.ImageRegion(f.old.Bitmap(), ui.Rect{}, all, ui.ImageOptions{})
	if f.stage == lookGrows {
		p.Clip(ui.Rect{X: at.X - r, Y: at.Y - r, W: 2 * r, H: 2 * r}, r, func() {
			p.ImageRegion(content, ui.Rect{}, all, ui.ImageOptions{})
		})
	}
}

// LookFrom is what an appearance was chosen in.
type LookFrom struct {
	// On is where the control is, its Bounds: the change starts at the pointer
	// on it, else in its middle. Without one it starts at the pointer.
	On ui.Rect
	// Key tells that a key chose it (ByKey): that starts in the window's top
	// right corner.
	Key bool
	// Out is how long the menu or dialog it was chosen in takes to go, which
	// the change waits for.
	Out time.Duration
}

// ChangeLook has the window change to the appearance ("system", "light",
// "dark") the user just chose, and stores it. Should that fail, a toast tells
// why, and the window goes by what is stored.
func (e *Env) ChangeLook(c *ui.Context, from LookFrom, appearance string) {
	e.looks.choose(appearance)
	if e.Look == nil {
		e.storeLook(appearance)
		return
	}
	e.Look.choose(c, &lookAsk{
		appearance: appearance, from: from.start(c), at: c.Now().Add(from.wait()), closes: from.Out > 0,
		save: e.storeLook,
	})
}

// ChangeAccent has the window change to the accent id the user just chose, as
// ChangeLook does, and calls save, which stores it.
func (e *Env) ChangeAccent(c *ui.Context, from LookFrom, id string, save func()) {
	if e.Look == nil {
		SetAccent(id)
		save()
		return
	}
	e.Look.choose(c, &lookAsk{
		accent: &id, from: from.start(c), at: c.Now().Add(from.wait()), closes: from.Out > 0,
		save: func(string) { save() },
	})
}

func (f LookFrom) wait() time.Duration {
	if f.Out == 0 {
		return 0
	}
	return f.Out + lookAfter
}

func (f LookFrom) start(c *ui.Context) ui.Point {
	if f.Key {
		w, _ := c.Size()
		return ui.Point{X: w}
	}
	x, y, _ := c.Root().PointerPosition()
	if b := f.On; b.W > 0 {
		if !within(b, x, y) {
			x, y = b.X+b.W/2, b.Y+b.H/2
		}
	}
	return ui.Point{X: x, Y: y}
}

// ByKey reports whether what is chosen in el is chosen by a key: that one was
// pressed there after the last press of a finger or the mouse. Call it in
// every build. FocusVisible stays true as the mouse clicks what a key gave the
// focus, and KeysDown may keep a key an input method took, whose release the
// window never gets. Each move over el draws a frame, so el is to be small, or
// open for a moment only.
func ByKey(el ui.Element) bool {
	last := ui.Local(el, "by key", func() bool { return false })
	el.ObserveInput(func(ev ui.InputEvent) {
		switch ev.Kind {
		case ui.InputPointerDown:
			*last = false
		case ui.InputKeyDown:
			*last = true
		}
	})
	return *last
}
