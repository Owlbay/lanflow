package env

// The rows of a dialog's content, and of a phone's page that takes a dialog's
// place (specs/dialogs/spec.md §3.5): blocks of rows (RowGroup), each a field
// (RowInput), a choice (RowChoice), a switch (RowSwitch) or something to do
// (RowAction), and RowOf for what is none of these.
//
//	env.RowGroup(c, func() {
//		env.RowInput(c, &d.name, env.RowInputOptions{Label: i18n.T("名称"), Err: d.nameErr})
//		env.RowChoice(c, env.RowChoiceOptions{Label: i18n.T("协议"), Value: d.proto, Options: protos,
//			OnPick: func(i int) { d.proto = protos[i] }})
//		env.RowSwitch(c, i18n.T("启用 TLS"), "", &d.tls)
//	})
//
// The body of a Dialog keeps its blocks 12 apart by itself. A row is known by
// its label: one that comes or goes above it takes nothing from it. A block
// that comes and goes needs a c.Key, as those after it do.
//
// What is wrong with a row (Err) shows from when the page says so until the
// value changes. The same error shows again, and the first one gets the focus,
// only as the form is submitted: by a dialog's OK, a SubmitButton, or by
// ShowErrors. A RowAction and the button in a RowInput submit nothing, as 粘贴
// and 删除 do not: they neither bring an old error back nor move the focus. One
// that checks the fields, as 测试连接, says so in its OnClick, once it has set
// every row's Err anew, as OK does: all that have one show it.
//
//	if !d.check() {
//		env.ShowErrors(c)
//		return
//	}
//
// A form is one layer of a dialog, or the page: submitting one does nothing to
// the rows of another.

import (
	"slices"
	"strconv"
	"sync"

	"github.com/egoist/mygo/ui"
)

const (
	rowHeight      = 52 // of a choice, a switch, something to do; for a finger
	rowHeightMouse = 44 // every row's on a computer
	rowHeightInput = 64 // a field's, whose label is over it, for a finger

	rowPad      = 16 // left and right
	rowPadMouse = 14
	rowPadY     = 8
	rowPadInput = 10 // over a field's label and under what it holds
	rowEnd      = 6  // around a computer's field, whose own ground ends the row
	rowGap      = 12 // between a row's label and what it is of
	rowNoteGap  = 2  // under a label
	rowLinesGap = 4  // under that of several lines, on a phone

	rowFieldPad = 10 // in a computer's field
	rowRing     = 3  // from a row's edge to the ring in it
	rowArrows   = 14 // the arrows of a choice

	// The labels before a computer's fields are as wide as the widest of the
	// dialog; one that needs more takes two lines.
	rowLabelMin = 92
	rowLabelMax = 168

	rowValueMost = 62 // percent of its row a value takes beside its label

	// A small button in a field's row, lower than what takes its tap.
	rowButton         = 32
	rowButtonMouse    = 24
	rowButtonPad      = 14
	rowButtonPadMouse = 10
)

// rowsState is what the rows being built know of one another.
type rowsState struct {
	in   bool           // a RowGroup is being built
	n    int            // its rows so far
	seen map[string]int // how many of them have a label

	// The labels before a computer's fields, of all blocks of a dialog.
	frame  *dialogFrame
	labels []*ui.Handle
	widest float32
}

func rowsOf(c *ui.Context) *rowsState {
	type key struct{}
	return ui.Local(c.Root(), key{}, func() rowsState { return rowsState{} })
}

// next counts a row called label, and returns the key it is known by.
func (g *rowsState) next(label string) (key string, first bool) {
	if !g.in {
		return "row:" + label, true
	}
	g.n++
	g.seen[label]++
	return "row:" + label + "#" + strconv.Itoa(g.seen[label]), g.n == 1
}

// RowGroupOptions are the texts around a RowGroup.
type RowGroupOptions struct {
	// Title is over the block: only where a dialog has three or more and it
	// does not show what each is of.
	Title string
	// Note is under it, one sentence on all of its rows.
	Note string
}

// RowGroup is a block of rows that belong together, with a line between each
// two: sunk into a dialog, and a card on a page. fn builds the rows, with the
// Row functions alone.
func RowGroup(c *ui.Context, fn func(), options ...RowGroupOptions) ui.Element {
	var o RowGroupOptions
	if len(options) > 0 {
		o = options[0]
	}
	g, f := rowsOf(c), *frameOf(c)
	if f == nil || g.frame != f { // another dialog, or another build of it
		g.frame, g.labels, g.widest = f, nil, 0
	}
	pad := rowPadX(c)
	about := func(s string) ui.Element { return Text(c, TextCaption, s).TextColor(Tokens(c).Muted) }
	return ui.Column(c).Shrink(0).MinWidth(0).Children(func() {
		if o.Title != "" {
			about(o.Title).Padding(0, pad, 6, pad).Role(ui.RoleHeading).Level(2)
		}
		Card(c.Key("rows")).MinWidth(0).Clip().Children(func() {
			was := *g
			g.in, g.n, g.seen = true, 0, map[string]int{}
			fn()
			g.in, g.n, g.seen = was.in, was.n, was.seen
		})
		if o.Note != "" {
			about(o.Note).Padding(6, pad, 0, pad)
		}
		w := max(rowLabelMin, min(g.widest, rowLabelMax))
		for _, l := range g.labels { // also those of the blocks before
			c.Resolve(*l).Width(w)
		}
	})
}

func rowPadX(c *ui.Context) float32 {
	if FormOf(c) == FormDesktop {
		return rowPadMouse
	}
	return rowPad
}

func rowMin(c *ui.Context) float32 {
	if FormOf(c) == FormDesktop {
		return rowHeightMouse
	}
	return rowHeight
}

// rowRadius is the corners of the ring in a row, which go along with those of
// its block.
func rowRadius(c *ui.Context) float32 {
	if inDialog(c) {
		return SunkRadius - rowRing
	}
	return Sizes(c).CardRadius - rowRing
}

// rowEdge draws what is over el, a row: the line between it and the one before
// it, but over the first, and, wrong, a ring in red. For a field whose row is
// all it has, in, the ring shows the focus too.
func rowEdge(c *ui.Context, el ui.Element, first, wrong bool, in ui.Element) ui.Element {
	k, hair, pad, radius := Tokens(c), CardHair(c), rowPadX(c), rowRadius(c)
	return el.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if !first {
			p.Fill(ui.Rect{X: r.X + pad, Y: r.Y, W: r.W - pad, H: 1}, hair, 0)
		}
		ring := ui.Rect{X: r.X + rowRing, Y: r.Y + rowRing, W: r.W - 2*rowRing, H: r.H - 2*rowRing}
		switch {
		case wrong:
			p.Stroke(ring, k.Bad, radius, 1.5)
		case in.Valid() && in.Focused():
			p.Stroke(ring, k.Accent, radius, 1.5)
		}
	})
}

// RowOf is an empty row for what the other rows are not: several things to
// press, a result. It lays its children out from left to right.
func RowOf(c *ui.Context, label string) ui.Element {
	key, first := rowsOf(c).next(label)
	row := ui.Row(c.Key(key)).MinHeight(rowMin(c)).Padding(rowPadY, rowPadX(c)).Gap(rowGap).AlignItems(ui.Center).MinWidth(0)
	return rowEdge(c, row, first, false, ui.Element{})
}

// pressRow is a row that is one thing to press, all of it.
func pressRow(c *ui.Context, label string) (row ui.Element, first bool) {
	key, first := rowsOf(c).next(label)
	row = tapRow(c.Key(key), label).Row().MinHeight(rowMin(c)).Padding(rowPadY, rowPadX(c)).Gap(rowGap).
		AlignItems(ui.Center).Justify(ui.Start).Radius(rowRadius(c)).FocusRingOffset(-rowRing - 2)
	if FormOf(c) != FormDesktop {
		row.KeepFocus() // the keyboard's going would move the row from under the finger
	}
	return row, first
}

// rowForm is what the rows of a form know of its errors: of a layer of a dialog,
// until the dialog closes, or of a page. It outlives a row that is folded away,
// and those of a layer another one takes the place of.
type rowForm struct {
	asked   int                  // how often it was submitted
	tries   int                  // asked, as this build of it began: its rows go by the same
	top     ui.Handle            // the first of its rows in this build
	pointed int                  // the submission whose first error got the focus last
	rows    map[uint64]*rowError // by the identity of the row

	page  bool
	shown int // how many rows a page shows
}

// formOf is the form that is being built.
func formOf(c *ui.Context) *rowForm {
	type key struct{}
	if f := *frameOf(c); f != nil && f.form != nil {
		return f.form
	}
	return ui.Local(c.Root(), key{}, func() rowForm { return rowForm{page: true, rows: map[uint64]*rowError{}} })
}

// layerForm is the form of a layer of the dialog of panel, which keeps it.
func layerForm(panel ui.Element, layer int) *rowForm {
	type key struct{ layer int }
	return ui.Local(panel, key{layer}, func() rowForm { return rowForm{rows: map[uint64]*rowError{}} })
}

// rowError is what is wrong with a row's value.
type rowError struct {
	err   string
	tries int    // when it was told so, by rowForm.tries
	value string // of what it was told
	gone  bool   // the value changed since

	came int // rowForm.tries as the row came, or came back
}

// rowShown is a row that shows. A page is left, and its form forgotten, as the
// last of its rows goes.
type rowShown struct{ form *rowForm }

func (s *rowShown) Close() error {
	if s.form.shown--; s.form.shown == 0 && s.form.page {
		clear(s.form.rows)
	}
	return nil
}

// showError reports whether row says err, what is wrong with value: from when
// the page says so, or the form is submitted again, until the value changes.
// As the form is submitted, the first such row comes into view and focus has
// the keyboard's focus go to it.
func showError(c *ui.Context, row ui.Element, value, err string, changing bool, focus func()) bool {
	f := formOf(c)
	if !c.Resolve(f.top).Valid() { // it is of another build
		row.Bind(&f.top)
		f.tries = f.asked
	}
	s := f.rows[row.ID()]
	if s == nil {
		s = &rowError{tries: f.tries, value: value}
		if !inDialog(c) {
			s.err = err // a page opens at its top
		}
		f.rows[row.ID()] = s
	}
	ui.Local(row, "shown", func() rowShown {
		f.shown++
		s.came = f.tries
		return rowShown{f}
	})
	fresh := err != "" && (err != s.err || f.tries != s.tries)
	s.err, s.tries = err, f.tries
	switch {
	case fresh:
		s.value, s.gone = value, false
	case value != s.value:
		s.gone = true
	}
	switch {
	case !fresh:
	case f.tries == s.came:
		row.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollNearest})
	case f.pointed != f.tries:
		f.pointed = f.tries
		focus()
		row.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollNearest})
	}
	return err != "" && !s.gone && !changing
}

// rowPress has a press on el run b.OnClick, as SubmitButton does its own: what
// an input method composes in a field is in its value by then, and the focus
// back in the field, where el leaves it. It submits nothing.
func rowPress(c *ui.Context, el ui.Element, b Btn) {
	type press struct {
		client noText
		due    bool   // OnClick is to run
		back   uint64 // the field that composed, until it no longer does
	}
	w := typingOf(c)
	s := ui.Local(el, "press", func() press { return press{} })
	if s.due && s.back == 0 {
		s.due = false
		if b.OnClick != nil && !b.Disabled && !b.Busy {
			b.OnClick()
			c.Invalidate() // rows are built already
		}
	}
	// Maybe it is disabled for want of the very text that is composed.
	el.Disabled(b.Disabled && !w.composing && !s.due)
	switch {
	case el.Clicked() && !b.Busy && !s.due:
		if s.due = true; w.composing {
			s.back = w.field
		}
		c.Invalidate()
	case s.back != 0 && w.composing:
		// The field loses it, which commits. The text would be lost were the
		// field built after that, in this build or as MyGo builds once more: it
		// does so at once after the build that sees the click.
		w.grab = func() {
			if el.Valid() {
				el.Focus(ui.FocusOptions{PreventScroll: true})
			}
		}
		if c.Resolve(w.in).Valid() {
			w.grab()
			w.grab = nil
		}
		c.Invalidate()
	case s.back != 0 && !w.composing:
		w.back, s.back = s.back, 0
		c.Invalidate()
	}
	if s.back != 0 { // the keyboard is to stay meanwhile
		el.HandleTextInput(&s.client).Cursor(ui.CursorPointer)
	}
}

// RowInputOptions configure RowInput.
type RowInputOptions struct {
	Label string
	// Placeholder is an example, or what an empty field means.
	Placeholder string
	// Err is why what it holds cannot be used. It takes the placeholder's place
	// and the row has a red edge, until the value changes; the page may keep it
	// longer. As the form is submitted, the first row with one gets the focus.
	Err string
	// Lines, from 2 on, has it hold several lines, and shows that many.
	Lines    int
	Disabled bool
	// Button, when set, is a small button at the row's end: 粘贴, 测试. Its
	// Label, Busy, Disabled and OnClick count.
	// The value has what an input method composed as OnClick runs. It submits
	// nothing: see ShowErrors.
	Button *Btn
}

// lineOf is how high a line of s is at level l. That goes by the font its text is
// in, so it is that very text that is measured. Shown it may be a little lower.
func lineOf(c *ui.Context, l TextLevel, s string) float32 {
	size, _ := TextStyle(c, l)
	_, h := c.MeasureText(0, ui.Span{Text: s, Size: size})
	return h
}

// fingerField is what a finger's field of one line has over its text, the label
// among it, how high its text is, and what is under that.
func fingerField(c *ui.Context, label string) (over, text, under float32) {
	line := lineOf(c, TextBody, "0"+label) // digits and the script of the language
	over = rowPadInput + lineOf(c, TextCaption, label)
	under = max(rowPadY, min(rowPadInput, rowHeightInput-over-line)) // a font of high lines takes from it
	return over, max(line, rowHeightInput-over-under), under
}

// RowInput is a row with a field editing *value. A finger gets the label over
// the field, and all of the row to tap; a computer has the label before it. It
// returns the field, which takes Password, Keyboard, Font("monospace") and
// AddressKeys. Changed reports an edit.
func RowInput(c *ui.Context, value *string, o RowInputOptions) ui.Element {
	k, mouse := Tokens(c), FormOf(c) == FormDesktop
	body, _ := TextStyle(c, TextBody)
	line := lineOf(c, TextBody, "0"+o.Label)

	// What a finger's field has over and under its text.
	over, text, under := fingerField(c, o.Label)
	labelled := over // what its label takes
	if mouse {
		over, under = 4, 4
		text = max(line, Sizes(c).Control-over-under)
	}
	if o.Lines > 1 {
		if text = line; mouse {
			over, under = rowPadY, rowPadY
		} else {
			over, under = over+rowLinesGap, rowPadInput
		}
	}
	height := over + text + float32(max(o.Lines-1, 0))*line + under

	g := rowsOf(c)
	key, first := g.next(o.Label)
	row := ui.Column(c.Key(key)).MinWidth(0).Disabled(o.Disabled)
	if mouse {
		row.Row().Gap(rowGap).MinHeight(rowHeightMouse).Padding(rowEnd, rowEnd, rowEnd, rowPadMouse).AlignItems(ui.Center)
		if o.Lines > 1 {
			row.AlignItems(ui.Start)
		}
	}
	var in, label ui.Element
	wrong := false

	name := func() {
		if !mouse {
			label = Text(c, TextCaption, o.Label).TextColor(k.Muted).Padding(rowPadInput, rowPad, over-labelled, rowPad).MinHeight(over).KeepFocus()
			return
		}
		label = Text(c, TextBody, o.Label).Shrink(0).KeepFocus()
		if o.Lines > 1 {
			label.Padding(rowPadY, 0)
		}
		size, weight := TextStyle(c, TextBody)
		w, _ := c.MeasureText(0, ui.Span{Text: o.Label, Size: size, Weight: weight})
		label.Width(max(rowLabelMin, min(w+1, rowLabelMax)))
		if g.in { // the block has them all as wide as one another
			h := ui.Local(label, "handle", func() ui.Handle { return ui.Handle{} })
			label.Bind(h)
			g.labels, g.widest = append(g.labels, h), max(g.widest, w+1)
		}
	}
	field := func() {
		c := c.Key("in")
		if o.Lines > 1 {
			in = typed(c, ui.TextArea(c, value), value, false).Lines(o.Lines, o.Lines)
		} else {
			in = Typed(c, ui.TextInput(c, value), value)
		}
		in.FontSize(body).MinHeight(height).Radius(0).Border(0, ui.Transparent).Background(ui.Transparent).
			PlaceholderColor(k.Placeholder).Grow(1).Shrink(1).Basis(0).MinWidth(0)
		wrong = showError(c, row, *value, o.Err, in.Composing(), func() { in.Focus() })
		if wrong {
			in.Error(o.Err).Placeholder("") // which it would keep
		} else {
			in.Placeholder(o.Placeholder)
		}
	}
	// why says what is wrong: in place of the placeholder, over a field that
	// holds nothing, or under it.
	why := func(top, right, bottom, left float32) {
		e := ErrorText(c.Key("err"), o.Err)
		if *value == "" {
			up := max(0, (text-lineOf(c, TextCaption, o.Err))/2)
			e.Padding(0, right, under, left).Margin(over+up-height, 0, 0, 0).MinHeight(height - over - up).IgnoreInput(true)
			return
		}
		e.Padding(top, right, bottom, left).Cursor(ui.CursorText).KeepFocus() // part of the field
		if e.Clicked() {
			in.Focus()
		}
	}

	side := func(key string) ui.Element {
		el := ui.Box(c.Key(key)).Absolute().Bottom(0).Cursor(ui.CursorText).KeepFocus()
		if el.Clicked() {
			in.Focus()
		}
		return el
	}

	row.Children(func() {
		if mouse {
			name()
			ui.Column(c).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
				box := ui.Column(c).MinWidth(0).Radius(Sizes(c).FieldRadius).Background(Groove(c))
				box.Children(func() {
					ui.Row(c).AlignItems(ui.Center).Children(func() {
						ui.Column(c).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
							end := float32(rowFieldPad)
							ui.Row(c).Children(func() {
								field()
								in.Padding(over, end, under, rowFieldPad)
								if o.Button != nil { // a long text ends before it
									end = iconGap
									in.Padding(over, 0, under, rowFieldPad).Margin(0, end, 0, 0)
								}
							})
							if wrong && *value == "" {
								why(0, end, 0, rowFieldPad)
							}
						})
						if o.Button != nil {
							drawRowButton(c, *o.Button).Margin(0, 4, 0, 0)
						}
					})
				})
				box.DrawOver(fieldEdge(in, k, Sizes(c).FieldRadius, wrong))
				if wrong && *value != "" {
					why(4, rowFieldPad, 2, rowFieldPad)
				}
			})
			return
		}
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
				name()
				ui.Row(c).Children(func() {
					field()
					bottom := under
					if wrong && *value != "" {
						bottom = rowNoteGap
					}
					// What is too long for it is cut off at its sides, not at its
					// padding: what is around it are boxes of their own, for all of
					// the row to take the tap. One line reaches under its label;
					// several, which scroll, would go over it.
					if o.Lines > 1 {
						in.Margin(0, rowPad, bottom, rowPad).Padding(0).MinHeight(height - over - under)
						side("under").Left(0).Right(0).Height(bottom)
					} else {
						in.Margin(-labelled, rowPad, 0, rowPad).Padding(over, 0, bottom, 0).MinHeight(height - under + bottom)
					}
				})
				side("left").Left(0).Top(0).Width(rowPad)
				side("right").Right(0).Top(0).Width(rowPad)
				if wrong && *value == "" {
					why(0, rowPad, 0, rowPad)
				}
			})
			if o.Button != nil {
				drawRowButton(c, *o.Button).Margin(0, rowPad, 0, 0)
			}
		})
		if wrong && *value != "" {
			why(0, rowPad, rowPadInput, rowPad)
		}
	})
	in.LabelledBy(label)
	if mouse {
		rowEdge(c, row, first, false, ui.Element{})
	} else {
		rowEdge(c, row, first, wrong, in)
	}
	return in
}

// drawRowButton is a small button in a field's row.
func drawRowButton(c *ui.Context, b Btn) ui.Element {
	k, s, mouse := Tokens(c), Sizes(c), FormOf(c) == FormDesktop
	high, pad, face := float32(rowButton), float32(rowButtonPad), k.Track
	if mouse {
		high, pad = rowButtonMouse, rowButtonPadMouse
	}
	switch {
	case inDialog(c) && mouse: // on the field's ground
		face = k.FloatTrack
	case inDialog(c):
		face = k.SunkTrack
	case mouse:
		face = k.Card
	}
	over := (s.Control - high) / 2
	el := ui.ButtonBase(c.Key("button")).MinHeight(s.Control).MinWidth(s.Control).Padding(over, pad).Gap(iconGap).Shrink(0).
		Radius(RadiusFull).FocusRingOffset(focusRingGap - over).Cursor(ui.CursorPointer).TextColor(k.Text).
		Busy(b.Busy).KeepFocus()
	rowPress(c, el, b)
	pressable(c, el)
	el.Draw(func(p *ui.Painter, r ui.Rect) {
		at := ui.Rect{X: r.X, Y: r.Y + over, W: r.W, H: r.H - 2*over}
		p.Fill(at, face, at.H/2)
		if el.Valid() && (el.Hovered() || el.Pressed()) {
			p.Fill(at, k.Hover, at.H/2)
		}
	})
	return el.Children(func() {
		if b.Busy {
			drawBusy(c, s.IconInline, k.Text)
		}
		Text(c, TextSegment, b.Label).SingleLine()
	})
}

func drawBusy(c *ui.Context, size float32, col ui.Color) {
	ui.Box(c).Size(size, size).Shrink(0).AccessHidden(true).Draw(func(p *ui.Painter, r ui.Rect) {
		paintSpinner(p, r.X+r.W/2, r.Y+r.H/2, r.W-2, col)
	})
}

// RowChoiceOptions configure RowChoice.
type RowChoiceOptions struct {
	Label string
	// Value is what is chosen, and Empty what shows in its place for "":
	// 「选择节点」.
	Value, Empty string
	// Err is why it cannot be used, as RowInputOptions' is.
	Err      string
	Disabled bool

	// Options are what there is to choose from: the row opens them in a menu, or
	// a Pick, as a Select does, and gives OnPick the index of another one chosen.
	Options []string
	OnPick  func(i int)

	// Pick, in place of Options, is the list to search that the row opens: for
	// who knows how many, or what is more than a name. It opens, closes and gives
	// the focus back by itself. Changed on the row tells of a new choice.
	Pick *PickOptions

	// Open, in place of both, is whether what the page itself builds shows, where
	// a list is not enough: another layer of the dialog with fields. A press on
	// the row sets it, and the page sets it back.
	Open *bool
}

// RowChoice is a row that shows a choice and opens what there is to choose
// from, wherever it is pressed. Changed tells of a new one.
//
// Where something over it comes and goes, key its RowGroup or what is around
// that, as env.RowGroup(c.Key("exit"), …): it is another row otherwise, whose
// list closes, and what was chosen in it is lost.
//
//	if env.RowChoice(c, env.RowChoiceOptions{Label: i18n.T("落地"), Value: p.exit, Empty: i18n.T("选择节点…"),
//		Pick: &env.PickOptions{Title: i18n.T("选择节点"), Items: nodes, Value: &p.exit}}).Changed() { … }
func RowChoice(c *ui.Context, o RowChoiceOptions) ui.Element {
	k, stack := Tokens(c), stacks(c) || longChoice(c, &o)
	row, first := pressRow(c, o.Label)
	var picked string
	many := o.Pick == nil && o.Open == nil && (len(o.Options) > MenuMost || pickingOf(c).with(row.ID()))
	if many {
		o.Pick = pickOptions(&o, &picked)
	}
	wrong := showError(c, row, o.Value, o.Err, false, func() { row.Focus() })
	rowEdge(c, row, first, wrong, ui.Element{})
	if wrong {
		row.Error(o.Err)
	}
	says := o.Value
	if says == "" {
		says = o.Empty
	}
	row.Value(says).Disabled(o.Disabled)
	pressed := false
	switch {
	case o.Pick != nil:
		rowPress(c, row, Btn{Disabled: o.Disabled, OnClick: func() { pressed = true }})
	case o.Open != nil:
		row.HasPopup(ui.PopupDialog).Expanded(*o.Open)
		// The list may take the place of the field one types in.
		rowPress(c, row, Btn{Disabled: o.Disabled, OnClick: func() { *o.Open = true }})
	}
	value := func() {
		ui.Row(c).Gap(iconGap).AlignItems(ui.Center).MinWidth(0).TextColor(k.Nav).Children(func() {
			switch {
			case o.Value != "":
				NodeName(c, Text(c, TextBody, o.Value)).Shrink(1).MinWidth(0)
			case !wrong:
				NodeName(c, Text(c, TextBody, o.Empty)).Shrink(1).MinWidth(0).TextColor(k.Muted)
			case stack:
				ErrorText(c, o.Err).Shrink(1).MinWidth(0)
			}
			ui.Icon(c, arrowsIcon()).Size(rowArrows, rowArrows).Shrink(0).TextColor(k.Muted)
		}).MaxWidthPercent(100).Shrink(1)
	}
	row.Children(func() {
		ui.Column(c).Gap(rowNoteGap).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
			Text(c, TextBody, o.Label)
			if stack {
				value()
			}
			if wrong && !(stack && o.Value == "") {
				ErrorText(c, o.Err)
			}
		})
		if !stack {
			ui.Row(c).Justify(ui.End).Shrink(0).MaxWidthPercent(rowValueMost).Children(value)
		}
	})
	switch {
	case o.Pick != nil:
		if pick(c, row, pressed, *o.Pick); many && row.Changed() && o.OnPick != nil {
			o.OnPick(slices.IndexFunc(o.Pick.Items, func(it PickItem) bool { return it.Value == picked }))
			c.Invalidate() // the row is drawn already
		}
	case o.Open == nil:
		Menu(c, row, func(m *ui.Menu) {
			for i, name := range o.Options {
				if Item(m, name).Checked(name == o.Value).Chosen() && name != o.Value && o.OnPick != nil {
					o.OnPick(i)
					row.SetChanged()
					c.Invalidate() // the row is drawn already
				}
			}
		}, MenuOptions{End: true})
	}
	return row
}

// pickOptions are o.Options for a Pick that keeps the choice in *picked. Its
// items are known by their names, whatever comes and goes while the list is
// open, and those of one name by which of them they are.
func pickOptions(o *RowChoiceOptions, picked *string) *PickOptions {
	items, seen := make([]PickItem, len(o.Options)), map[string]int{}
	for i, name := range o.Options {
		items[i] = PickItem{Value: strconv.Itoa(seen[name]) + ":" + name, Label: name}
		seen[name]++
	}
	if seen[o.Value] > 0 {
		*picked = "0:" + o.Value
	}
	return &PickOptions{Title: o.Label, Items: items, Value: picked}
}

// longChoice reports whether a menu's choice goes under the label on a phone: it
// is words, which show whole, and not a name, whose middle may go.
func longChoice(c *ui.Context, o *RowChoiceOptions) bool {
	if FormOf(c) != FormPhone || len(o.Options) == 0 {
		return false
	}
	room, _ := DialogArea(c)
	if pad := Sizes(c).PagePad; inDialog(c) {
		room = sheetWidth(c) - 2*Sizes(c).DialogPad
	} else {
		room -= 2 * pad
	}
	size, weight := TextStyle(c, TextBody)
	w, _ := c.MeasureText(0, ui.Span{Text: Shown(o.Value), Size: size, Weight: weight})
	return w+1+iconGap+rowArrows > (room-2*rowPad)*rowValueMost/100
}

var arrowsIcon = sync.OnceValue(func() *ui.SVG { return dialogSVG(`<path d="M5 6.2L8 3.4l3 2.8M5 9.8l3 2.8 3-2.8"/>`) })

// RowSwitch is a row with a switch editing *on, wherever it is pressed. note
// is a line under its label, only where it would be taken for something else
// without. Changed reports a press.
func RowSwitch(c *ui.Context, label, note string, on *bool) ui.Element {
	row, first := pressRow(c, label)
	rowEdge(c, row, first, false, ui.Element{}).Role(ui.RoleSwitch)
	if row.Clicked() {
		*on = !*on
		row.SetChanged()
	}
	row.Checked(*on)
	if note != "" {
		row.Description(note)
	}
	return row.Children(func() {
		ui.Column(c).Gap(rowNoteGap).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
			Text(c, TextBody, label)
			if note != "" {
				Text(c, TextCaption, note).TextColor(Tokens(c).Muted)
			}
		})
		// As high as a finger needs it is higher than the row; the row takes the tap.
		Switch(c, SwitchRow, SwitchOf(*on), label, nil).Shrink(0).Margin(-rowPadY, 0).IgnoreInput(true).AccessHidden(true)
	})
}

// RowResult is what came of a RowAction, a few words: 「已连上」, or with Failed
// why not. The zero value is none.
type RowResult struct {
	Text   string
	Failed bool
}

// RowAction is a row that does something: 「新建链路」, or with Kind Danger
// 「删除」, which goes last, in a block of its own. Of b its Icon, Label, Busy,
// Disabled and OnClick count besides, as they do of RowInputOptions.Button.
// result shows at the row's end, or under the label where there is no room.
// Screen readers read it with the row, and at once as it comes.
func RowAction(c *ui.Context, b Btn, result ...RowResult) ui.Element {
	k, s := Tokens(c), Sizes(c)
	col := k.AccentText
	if b.Kind == Danger {
		col = k.BadText
	}
	var r RowResult
	if len(result) > 0 {
		r = result[0]
	}
	row, first := pressRow(c, b.Label)
	rowEdge(c, row, first, false, ui.Element{}).Busy(b.Busy).Value(r.Text)
	rowPress(c, row, b)
	type said struct {
		text string
		busy bool
	}
	now := said{r.Text, b.Busy}
	was := ui.Local(row, "result", func() said { return now })
	if r.Text != "" && !b.Busy && *was != now { // the same as before, too, once it was busy
		c.Announce(r.Text)
	}
	*was = now
	return row.Children(func() {
		if b.Busy {
			drawBusy(c, s.IconInline, col)
		} else if b.Icon != "" {
			ui.Box(c).TextColor(col).Shrink(0).Children(func() { drawIcon(c, b.Icon, s.IconInline) })
		}
		ui.Row(c).Grow(1).Shrink(1).Basis(0).MinWidth(0).Gap(rowGap).GapY(rowNoteGap).Wrap().AlignItems(ui.Center).Children(func() {
			Text(c, TextBody, b.Label).TextColor(col).Grow(1).MaxWidthPercent(100)
			if r.Text != "" {
				tone := k.Muted
				if r.Failed {
					tone = k.BadText
				}
				Text(c, TextCaption, r.Text).TextColor(tone).MaxWidthPercent(100)
			}
		})
	})
}
