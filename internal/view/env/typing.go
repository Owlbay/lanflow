package env

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// What an input method composes, as Pinyin before a candidate is chosen, shows
// in the field but is not in its value until the focus leaves the field. A
// button that keeps the focus there, for the keyboard to stay, would submit
// the value without it: SubmitButton takes the focus while something is
// composed, which commits it, and hands it back.

// typing is the composing in the window's fields.
type typing struct {
	field     uint64 // the field that composes, or did last
	composing bool   // it does now
	back      uint64 // the field that gets the focus back; 0 for none
	tries     int    // how often a SubmitButton was chosen
	lifted    bool   // the pointer that pressed one let go, wherever

	in   ui.Handle // the field that composes, once it is built
	grab func()    // has a button take the focus from it, as soon as it is built

	press pressing // since a finger came down
}

type pressing uint8

const (
	pressAhead pressing = iota // not yet: what scrolls has it wait
	pressOn
	pressOver
)

// follow has w know of the presses in the window until the next build.
func (w *typing) follow(c *ui.Context) {
	c.Root().ObserveInput(func(ev ui.InputEvent) {
		switch ev.Kind {
		case ui.InputPointerDown:
			w.press = pressOn
		case ui.InputPointerUp:
			w.press = pressOver
			// Not the end of a press that turned into scrolling, or was taken.
			if !ev.Canceled {
				w.lifted = true
			}
		}
	})
}

// typedField is a field's part of it, and forgets the field once it is gone.
type typedField struct {
	w      *typing
	id     uint64
	edited bool // since DropComposed last saw to what it holds

	focused bool      // it has the focus, as last built
	landed  time.Time // when a finger came down since, and is still there
	beside  bool      // not on the field
	client  noText    // takes the field's place meanwhile
}

// pressWait is longer than MyGo has a finger wait on what scrolls before it
// presses. A mouse, which hovers, does not press in that time.
const pressWait = 150 * time.Millisecond

// besides reports whether a finger is down that landed elsewhere than on the
// field f while it had the focus.
func (f *typedField) besides(c *ui.Context, focused, on bool) bool {
	if FormOf(c) == FormDesktop {
		return false
	}
	down := c.Root().Hovered() // from when a finger lands until it lifts or scrolls
	if !focused {
		f.focused, f.landed, f.beside = false, time.Time{}, false
		return false
	}
	if !f.focused || !down {
		f.w.press = pressAhead
	}
	f.focused = true
	f.w.follow(c)
	switch {
	case !down:
		f.landed, f.beside, f.client.at = time.Time{}, false, 0
	case f.landed.IsZero():
		f.landed, f.beside = c.Now(), !on
		c.After(pressWait)
	}
	return f.beside && (f.w.press == pressOn || f.w.press == pressAhead && c.Now().Sub(f.landed) < pressWait)
}

// noEditMenu keeps the system's edit menu from coming over in, the field f, as
// a finger taps something else that leaves the focus there. MyGo takes any tap
// that changes neither the focus nor the caret for one on the caret. It asks
// the field's text client for the caret: while the finger is down another one
// takes its place, whose caret is elsewhere in every build. The focus stays, and
// with it the keyboard, which one it is and the caret that shows.
//
// Not so while an input method composes, which a change of the client ends: what
// that commits may move the thing pressed from under the finger. Nor with a
// selection, which gets no such menu but has handles, which would go.
func (f *typedField) noEditMenu(c *ui.Context, in ui.Element, value string) {
	if !f.besides(c, in.Focused(), in.Hovered()) || in.Composing() {
		return
	}
	if anchor, caret := in.TextAnchorCaret(); anchor == caret {
		// Where neither the field's can be nor this one's was in the build before,
		// in which the finger may have come down.
		f.client.at = max(f.client.at, ui.UTF16Len(value)) + 1
		in.HandleTextInput(&f.client)
	}
}

func (f *typedField) Close() error {
	if f.w.field == f.id {
		f.w.composing = false
	}
	if f.w.back == f.id {
		f.w.back = 0
	}
	return nil
}

func typingOf(c *ui.Context) *typing {
	type key struct{}
	return ui.Local(c.Root(), key{}, func() typing { return typing{} })
}

// Typed tells SubmitButton of in, a text field of a form that edits *value, and
// returns it. What an input method composed is in *value without its narrow
// spaces (DropComposed), however it ends: by the button, the focus leaving or
// Enter. Input does it; a page's own ui.TextInput goes through it.
func Typed(c *ui.Context, in ui.Element, value *string) ui.Element { return typed(c, in, value, true) }

// typed is Typed; unless all is set, a text that is only shown stays as it is,
// as the body of a request to send again.
func typed(c *ui.Context, in ui.Element, value *string, all bool) ui.Element {
	w, id := typingOf(c), in.ID()
	f := ui.Local(in, "typed", func() typedField { return typedField{w: w, id: id} })
	typedInDialog(c, in, all)
	f.noEditMenu(c, in, *value)
	inView := func() { // where a reason that came into view has taken it out
		if all && inDialog(c) {
			in.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollNearest})
		}
	}
	if in.Changed() {
		inView()
	}
	f.edited = f.edited || all || in.Changed()
	if f.edited && !in.Composing() { // to change the value then would end it
		f.edited = false
		if text := *value; strings.Contains(text, composedSpace) {
			DropComposed(value)
			// The caret stays where it is in the text.
			at := func(n int) int { return n - strings.Count(string([]rune(text)[:n]), composedSpace) }
			anchor, caret := in.TextAnchorCaret()
			in.SetTextSelection(at(anchor), at(caret))
		}
	}
	switch on := in.Composing(); {
	case on && !(w.composing && w.field == id):
		w.field, w.composing = id, true
		inView()
		c.Invalidate() // what is built already goes by it too
	case !on && w.composing && w.field == id:
		w.composing = false
		c.Invalidate()
	}
	if w.composing && w.field == id {
		if in.Bind(&w.in); w.grab != nil {
			w.grab()
			w.grab = nil
		}
	}
	if w.back == id {
		w.back = 0
		in.Focus(ui.FocusOptions{PreventScroll: true})
	}
	return in
}

// noEditMenuOver is noEditMenu for f, a SearchBox, whose text client is out of
// reach: an element beside it has the focus while the finger is down. That is
// for a field with the keyboard of any text alone, which the element has too.
// androidSearch is its own input.
func noEditMenuOver(c *ui.Context, f ui.Element, value string) {
	if android {
		ui.Local(f, "search", func() typedField { return typedField{w: typingOf(c), id: f.ID()} }).noEditMenu(c, f, value)
		return
	}
	hold := ui.Box(c.Key("hold")).Absolute().Size(0, 0).TabStop(false).AccessHidden(true).FocusRing(false)
	s := ui.Local(hold, "search", func() typedField { return typedField{w: typingOf(c), id: hold.ID()} })
	hold.HandleTextInput(&s.client)
	switch beside := s.besides(c, f.FocusWithin() || hold.Focused(), f.Hovered()); {
	case beside && !hold.Focused() && !f.Composing():
		hold.Focus(ui.FocusOptions{PreventScroll: true})
	case !beside && hold.Focused():
		f.Focus(ui.FocusOptions{PreventScroll: true})
	}
}

// ShowErrors has the fields of a form that say what is wrong with them come
// into view once more: it was submitted, and they said so before.
func ShowErrors(c *ui.Context) {
	typingOf(c).tries++
	formOf(c).asked++
}

// SubmitButton is a button that submits what a form's fields hold, which go
// through Typed: b.OnClick finds in their values all that they show, also
// what an input method still composes. The focus stays in the field, and with
// it the keyboard. What is committed may move the button from under the pointer,
// as an error goes that was about the old text: a press counts by where the
// button was as it began. The button takes its clicks through b.OnClick only.
func SubmitButton(c *ui.Context, b Btn) ui.Element { return submitButton(c, b, nil, false) }

// submitButton is SubmitButton, which *keys, if not nil, chooses as well until
// it is taken note of: by a shortcut, after what is composed is committed. Too
// soon, it takes neither.
func submitButton(c *ui.Context, b Btn, keys *bool, soon bool) ui.Element {
	type submit struct {
		client noText
		took   bool   // it could take the focus, as last built
		back   uint64 // the field it took it from, while it is pressed
		run    bool   // it was chosen, and OnClick is due
		keys   bool   // by *keys, which wait for what is composed

		held  bool    // a pointer presses it
		began ui.Rect // where it was as that began
	}
	w, do, off := typingOf(c), b.OnClick, b.Disabled || b.Busy
	b.OnClick = nil
	el := Button(c, b)
	s := ui.Local(el, "submit", func() submit { return submit{} })
	run := func() {
		if do != nil && !off && !soon {
			w.tries++
			formOf(c).asked++
			do()
		}
	}
	if s.run {
		s.run = false
		run()
	}
	el.Disabled(b.Busy)
	// Pressed and Clicked go by where the button is now.
	clicked := el.Clicked()
	button, held := el.PressedButton()
	switch held = held && button == 0; {
	case held && !s.held:
		s.began, w.lifted = el.Bounds(), false
	case s.held && !held && !clicked && w.lifted:
		x, y, _ := c.Root().PointerPosition()
		clicked = within(s.began, x, y)
	}
	if early(el, soon) {
		clicked = false
	}
	if s.held = held; held {
		w.follow(c)
	}
	if s.took && el.Focused() && (held || clicked || el.Pressed()) {
		s.back = w.field
	}
	commit := !b.Busy && (w.composing || w.back != 0 || s.back != 0)
	if commit {
		// As a text field it keeps the keyboard up. It is usable even if
		// Disabled, maybe for want of the very text that is composed.
		el.HandleTextInput(&s.client).Cursor(ui.CursorPointer)
	} else {
		el.Disabled(b.Disabled).KeepFocus()
	}
	if keys != nil && *keys {
		*keys = false
		if s.keys = !soon && !b.Busy; s.keys && w.composing {
			s.back = w.field
			// The field loses it, which commits, unless it is built after that.
			w.grab = func() { el.Focus(ui.FocusOptions{PreventScroll: true}) }
		}
		c.Invalidate()
	} else if s.keys && !w.composing {
		s.keys, clicked = false, true
	}
	if s.back != 0 && !held && !el.Pressed() && !s.keys {
		w.back, s.back = s.back, 0
		c.Invalidate()
	}
	switch s.took = commit; {
	case clicked && commit:
		s.run = true // in the next build, whose OnClick knows the new value
		c.Invalidate()
	case clicked:
		run()
	}
	return el
}

// early reports whether a click of el does not count: what el is in is too soon
// after what was there before for the click, or the press it ends, to be meant
// for it.
func early(el ui.Element, soon bool) bool {
	was := ui.Local(el, "early", func() bool { return false })
	no := soon || *was
	*was = no && el.Pressed()
	return no
}

// within reports whether x, y is in r.
func within(r ui.Rect, x, y float32) bool {
	return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H
}

// noText takes the place of a text field for the keyboard, with the caret after
// so many spaces; nothing is typed into it.
type noText struct{ at int }

func (n *noText) TextForRange(r ui.TextInputRange) (string, ui.TextInputRange) {
	r.Start = max(0, min(r.Start, n.at))
	r.End = max(r.Start, min(r.End, n.at))
	return strings.Repeat(" ", r.End-r.Start), r
}
func (n *noText) Selection() ui.TextInputSelection {
	return ui.TextInputSelection{Range: ui.TextInputRange{Start: n.at, End: n.at}}
}
func (*noText) MarkedRange() (ui.TextInputRange, bool)                      { return ui.TextInputRange{}, false }
func (*noText) ReplaceText(*ui.TextInputRange, string)                      {}
func (*noText) SetMarkedText(*ui.TextInputRange, string, ui.TextInputRange) {}
func (*noText) UnmarkText()                                                 {}
func (*noText) IndexForPoint(ui.Point) (int, bool)                          { return 0, false }
func (*noText) BoundsForRange(ui.TextInputRange) (ui.Rect, ui.TextInputRange, bool) {
	return ui.Rect{}, ui.TextInputRange{}, false
}
