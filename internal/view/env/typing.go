package env

import "github.com/egoist/mygo/ui"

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
}

// typedField forgets a field that is gone.
type typedField struct {
	w  *typing
	id uint64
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

// Typed tells SubmitButton of in, a text field of a form, and returns it.
// Input does; a page's own ui.TextInput or ui.TextArea goes through it.
func Typed(c *ui.Context, in ui.Element) ui.Element {
	w, id := typingOf(c), in.ID()
	ui.Local(in, "typed", func() typedField { return typedField{w, id} })
	switch on := in.Composing(); {
	case on && !(w.composing && w.field == id):
		w.field, w.composing = id, true
		c.Invalidate() // what is built already goes by it too
	case !on && w.composing && w.field == id:
		w.composing = false
		c.Invalidate()
	}
	if w.back == id {
		w.back = 0
		in.Focus(ui.FocusOptions{PreventScroll: true})
	}
	return in
}

// ShowErrors has the fields of a form that say what is wrong with them come
// into view once more: it was submitted, and they said so before.
func ShowErrors(c *ui.Context) { typingOf(c).tries++ }

// SubmitButton is a button that submits what a form's fields hold, which go
// through Typed: b.OnClick finds in their values all that they show, also
// what an input method still composes. The focus stays in the field, and with
// it the keyboard. What is committed may move the button from under the pointer,
// as an error goes that was about the old text: a press counts by where the
// button was as it began. The button takes its clicks through b.OnClick only.
func SubmitButton(c *ui.Context, b Btn) ui.Element {
	type submit struct {
		client noText
		took   bool   // it could take the focus, as last built
		back   uint64 // the field it took it from, while it is pressed
		run    bool   // it was chosen, and OnClick is due

		held  bool    // a pointer presses it
		began ui.Rect // where it was as that began
	}
	w, do, off := typingOf(c), b.OnClick, b.Disabled || b.Busy
	b.OnClick = nil
	el := Button(c, b)
	s := ui.Local(el, "submit", func() submit { return submit{} })
	run := func() {
		if do != nil && !off {
			w.tries++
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
	if s.back != 0 && !held && !el.Pressed() {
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
