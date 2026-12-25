package env

import (
	"strings"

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

	in   ui.Element // the field that composes, once it is built
	grab func()     // has a button take the focus from it, as soon as it is built
}

// typedField is a field's part of it, and forgets the field once it is gone.
type typedField struct {
	w      *typing
	id     uint64
	edited bool // since DropComposed last saw to what it holds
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
		if w.in = in; w.grab != nil {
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
		// Not the end of a press that turned into scrolling, or was taken.
		c.Root().ObserveInput(func(ev ui.InputEvent) {
			if ev.Kind == ui.InputPointerUp && !ev.Canceled {
				w.lifted = true
			}
		})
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

// noText takes the place of a text field for the keyboard; nothing is typed
// into it.
type noText struct{ _ byte }

func (*noText) TextForRange(ui.TextInputRange) (string, ui.TextInputRange) {
	return "", ui.TextInputRange{}
}
func (*noText) Selection() ui.TextInputSelection                            { return ui.TextInputSelection{} }
func (*noText) MarkedRange() (ui.TextInputRange, bool)                      { return ui.TextInputRange{}, false }
func (*noText) ReplaceText(*ui.TextInputRange, string)                      {}
func (*noText) SetMarkedText(*ui.TextInputRange, string, ui.TextInputRange) {}
func (*noText) UnmarkText()                                                 {}
func (*noText) IndexForPoint(ui.Point) (int, bool)                          { return 0, false }
func (*noText) BoundsForRange(ui.TextInputRange) (ui.Rect, ui.TextInputRange, bool) {
	return ui.Rect{}, ui.TextInputRange{}, false
}
