package settings

import (
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// What the dialogs of 设置 share beyond env's rows (env.RowGroup…), and the
// phone's pages that take a dialog's place with them.

// dialogNote is what a dialog says over its rows.
func dialogNote(c *ui.Context, text string) {
	env.Text(c, env.TextCaption, text).TextColor(env.Tokens(c).Muted)
}

// dialogStatus is a dialog's line on what is going on.
func dialogStatus(c *ui.Context, text string) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		env.Spinner(c, 14, text)
		dialogNote(c, text)
	})
}

// radioOption is one of the choices of radioRows, with what it does.
type radioOption struct{ value, label, note string }

// radioRows is a block of rows of which one can be chosen into *chosen; none
// is while it has no option's value.
func radioRows(c *ui.Context, label string, chosen *string, options []radioOption) {
	const mark, dot = 18, 8
	k := env.Tokens(c)
	pad := float32(16)
	if env.FormOf(c) == env.FormDesktop {
		pad = 14
	}
	corners := float32(env.SunkRadius)
	if env.FormOf(c) == env.FormPhone { // on its page
		corners = env.Sizes(c).CardRadius
	}
	radius := corners - 3 // the focus ring goes along with the block's
	ui.RadioGroup(c, func() {
		env.RowGroup(c, func() {
			for _, o := range options {
				env.RowOf(c, o.label).Padding(0).AlignItems(ui.Stretch).Children(func() {
					on := *chosen == o.value
					row := ui.RadioBase(c, chosen, o.value).Grow(1).Shrink(1).Basis(0).MinWidth(0).Padding(10, pad).Gap(12).
						AlignItems(ui.Center).Label(o.label).Description(o.note).Cursor(ui.CursorPointer).Radius(radius).FocusRingOffset(-5)
					hoverGround(c, row, 0)
					row.Children(func() {
						ui.Box(c).Size(mark, mark).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
							if !on {
								p.Stroke(r, k.Muted, mark/2, 1.5)
								return
							}
							p.Fill(r, k.Accent, mark/2)
							p.Fill(ui.Rect{X: r.X + (r.W-dot)/2, Y: r.Y + (r.H-dot)/2, W: dot, H: dot}, k.OnAccent, dot/2)
						})
						ui.Column(c).Gap(2).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
							env.Text(c, env.TextBody, o.label)
							if o.note != "" {
								dialogNote(c, o.note)
							}
						})
					})
				})
			}
		})
	}).Label(label).Gap(0)
}

// savingFields are the fields of a dialog whose changes count at once: each saves
// as it commits, and what is still in one as the dialog closes, for × leaves the
// focus there.
//
// What an input method composes is not in the field's value until the focus
// leaves it. The dialog then stays for the builds in which another field takes
// the focus. It is lost where MyGo builds the field once more in the same frame,
// which it does if a field asked FocusLeft before the focus moved: while one
// composes none does. A button of the dialog takes the focus the same way.
type savingFields struct {
	fields    []*field
	rest      []func()  // saves what is still in each
	to        ui.Handle // takes the focus
	none      string
	composing bool // a field composes, in this build
	composed  bool // one did in the build before
	leaving   int  // builds since the dialog was to close
}

// view is the content of the dialog, as env.DialogFields has it.
func (l *savingFields) view(c *ui.Context, fn func()) {
	l.composed = l.composing
	l.fields, l.rest, l.composing = nil, nil, false
	env.DialogFields(c, 12, func() {
		ui.Box(c).Absolute().Size(1, 1).Opacity(0).Children(func() { // always, for what is after it to stay itself
			if l.leaving > 0 {
				ui.TextInput(c, &l.none).PlaceholderColor(env.Tokens(c).Muted).Fill().TabStop(false).AccessHidden(true).Bind(&l.to)
			}
		})
		fn()
	})
}

// row is an env.RowInput of f that saves with set, which returns what is wrong
// with the text if it cannot be. The row then says so, and keeps what was typed,
// until it changes.
func (l *savingFields) row(c *ui.Context, f *field, current string, o env.RowInputOptions, set func(string) string) ui.Element {
	if f.err == "" && f.again == "" {
		f.show(current)
	}
	o.Err = f.err
	in := env.RowInput(c, &f.text, o)
	changed := in.Changed()
	switch { // before it commits, which may be in the build that sees the change
	case changed:
		f.err, f.again = "", ""
	case f.again != "":
		f.err, f.again = f.again, ""
		c.Invalidate()
	}
	save := func() {
		f.err = ""
		if v := strings.TrimSpace(f.text); v != current {
			f.err = set(v)
		}
	}
	l.fields = append(l.fields, f)
	l.rest = append(l.rest, func() {
		if f.take() {
			save()
		}
	})
	defer func() {
		// The row has just shown this very error of another text: it shows it
		// anew only after a build without.
		if changed && f.err != "" && f.err == o.Err {
			f.err, f.again = "", f.err
			c.Invalidate()
		}
	}()
	if in.Composing() {
		l.composing = true
	}
	switch {
	case !l.composed:
		if f.commit(in) {
			save()
		}
	case in.Focused():
		f.editing = true
		if to := c.Resolve(l.to); to.Valid() {
			to.Focus(ui.FocusOptions{PreventScroll: true})
		}
	case f.take(): // it lost the focus, with what was composed
		save()
	}
	return in
}

// save saves what is still in the fields, for a button of the dialog, and
// reports whether nothing is wrong with any. If something is, the button calls
// env.ShowErrors and does nothing else.
func (l *savingFields) save() bool {
	for _, rest := range l.rest {
		rest()
	}
	return !slices.ContainsFunc(l.fields, func(f *field) bool { return f.err != "" || f.again != "" })
}

// closing goes after the dialog, which open has: it saves what is left.
func (l *savingFields) closing(c *ui.Context, open *bool) {
	switch {
	case *open && l.leaving == 0:
	case l.composing && l.leaving < 4:
		l.leaving++
		*open = true
		c.Invalidate()
	default:
		*open, l.leaving = false, 0
		l.save()
		for _, f := range l.fields { // it opens with what is saved
			f.err, f.again = "", ""
		}
	}
}

// secretRow is a row for a password or a token that is kept elsewhere and never
// shown again: dots stand for one that is set, and 保存 at its end stores a new
// one. session keys it, for it to start anew once one is stored.
func secretRow(c *ui.Context, label, placeholder string, session int, value *string, set bool, save func()) {
	if set {
		placeholder = "••••••••"
	}
	ui.Column(c.Key(label + "#" + strconv.Itoa(session))).Children(func() {
		in := env.RowInput(c, value, env.RowInputOptions{Label: label, Placeholder: placeholder,
			Button: &env.Btn{Label: i18n.T("保存"), Disabled: strings.TrimSpace(*value) == "", OnClick: save}}).Password()
		if in.Submitted() && strings.TrimSpace(*value) != "" {
			save()
		}
	})
}

// lost reports whether the password name of model.Unreadable is stored but
// cannot be read. It can be removed like one that is set: else it would have to
// be entered again before there is a new key.
func (p *Page) lost(name string) bool {
	return slices.Contains(p.e.API.Unreadable().Passwords, name)
}

// planRow is an item of a data bundle's plan: its name, what it is, what is
// wrong with it, and at the end what is to be done with it, one of options.
// Without options it has nothing to choose.
func planRow(c *ui.Context, name, desc string, problems []string, value string, options []string, pick func(string)) {
	env.RowOf(c, name).Wrap().GapY(8).Children(func() {
		ui.Column(c).Gap(2).Grow(1).Shrink(1).Basis(wrapRowLabel).MinWidth(0).Children(func() {
			env.Text(c, env.TextBody, name)
			dialogNote(c, desc)
			for _, p := range problems {
				errorText(c, p)
			}
		})
		if len(options) > 0 {
			selectOf(c, "choice", name, value, options, pick).Shrink(0).MaxWidthPercent(100)
		}
	})
}

// codeHeight is how high a dialog's one long text (覆写 YAML, 运行时配置) is:
// high in a window of the default height, more in a taller one, and all that
// rest, what else the dialog has, leaves when full. On a phone the room is what
// the system's bars and the keyboard leave.
func codeHeight(c *ui.Context, high, rest float32, full bool) float32 {
	_, h := env.DialogArea(c)
	if h <= 0 { // no window yet
		return high
	}
	room := max(h-rest, 120)
	if full && env.FormOf(c) != env.FormPhone {
		return room
	}
	return min(max(high, high*h/780), room)
}
