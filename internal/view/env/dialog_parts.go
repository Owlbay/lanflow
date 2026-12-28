package env

// The parts every dialog, sheet and confirmation is put together from
// (specs/dialogs/spec.md §3): the title at the top left with round buttons at
// its end, what lies between, and the buttons at the bottom.

import (
	"cmp"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
)

const (
	// What keeps the content from the title above it and from the buttons
	// under it is in part the content's own, so that what scrolls comes up to
	// the lines the two draw then.
	dialogEdge = 4

	dialogGap = 12 // between the parts of a dialog's body

	headGap  = 12 // under a title, above the line
	headRow  = TouchSize
	headTail = 14 // from a round button to the dialog's edge

	compactHeight = 280 // a phone on its side with less puts the buttons beside the title
	compactTitle  = 96  // the least a title has beside them

	layerStep = 40 // how far beside its place another layer's content comes from

	copiedTime = 1500 * time.Millisecond

	alertButtonPad = 12 // left and right in a button of a phone's confirmation
)

// motionLayer is how another layer's content comes in.
var motionLayer = ui.Animation{Duration: 240 * time.Millisecond, Ease: ui.EaseOut}

// dialogFrame is what the parts of the dialog being built know of one another.
type dialogFrame struct {
	form *rowForm // of the layer shown; nil where the page's counts

	scroll *ui.ScrollState // of what scrolls in it; nil for nothing

	fresh  bool // it opens, or shows another layer, in this build
	first  bool // the first field takes the focus then
	enter  bool // Enter in a field of one line is its OK
	submit bool // Enter was pressed so
	fields int
	field  *ui.Handle // the first of them; nil where none asks

	lift dialogLift // of what the content begins with
}

// dialogLift is how far a field at the top of the content is to reach up, to be
// in the place of a sheet's title, and what it leaves at its sides for the round
// buttons there. The field stays one of the content: elsewhere it would be
// another, without the focus and the keyboard.
type dialogLift struct{ up, left, right float32 }

// frameOf holds the dialog being built; nil outside dialogs.
func frameOf(c *ui.Context) **dialogFrame {
	type key struct{}
	return ui.Local(c.Root(), key{}, func() *dialogFrame { return nil })
}

// within has fn build what belongs to f.
func (f *dialogFrame) within(c *ui.Context, fn func()) {
	at := frameOf(c)
	was := *at
	*at = f
	fn()
	*at = was
}

// typedInDialog tells the dialog being built, if any, of its field in.
func typedInDialog(c *ui.Context, in ui.Element, oneLine bool) {
	f := *frameOf(c)
	if f == nil {
		return
	}
	if f.fields++; f.fields == 1 {
		in.Bind(f.field)
		if f.fresh && f.first {
			in.AutoFocus() // a later one of the page's own wins
		}
	}
	if oneLine && f.enter && in.Submitted() {
		f.submit = true
	}
}

// overflow reports how what scrolls goes on above and below what shows.
func (f *dialogFrame) overflow() (above, below bool) {
	if f.scroll == nil {
		return false, false
	}
	return f.scroll.Y > 0.5, f.scroll.Y < f.scroll.MaxY-0.5
}

// hairline draws the line over the whole width at y.
func hairline(p *ui.Painter, r ui.Rect, y float32, col ui.Color) {
	p.Fill(ui.Rect{X: r.X, Y: y, W: r.W, H: 1}, col, 0)
}

// headButton is a round button at the end of a title.
type headButton struct {
	key         string // where the icon and the label change; the icon if unset
	icon, label string
	turned      float32 // degrees
	plain       bool    // without a ground
	quiet       bool    // a tip for the pointer alone: the focus comes by itself, and Escape would close the tip first
	held        bool    // it cannot have the focus yet
	click       func()
	menu        func(c *ui.Context, m *ui.Menu)
	off         bool // nothing is to be done with it
}

// draw shows b: smaller than what takes the tap.
func (b headButton) draw(c *ui.Context) ui.Element {
	k, s := Tokens(c), Sizes(c)
	face, icon := float32(32), float32(16)
	if FormOf(c) == FormDesktop {
		face, icon = 28, 14
	}
	if b.key == "" {
		b.key = b.icon
	}
	el := ui.ButtonBase(c.Key("head:"+b.key)).Size(s.Control, s.Control).Shrink(0).Radius(RadiusFull).Label(b.label).
		FocusRingOffset(-(s.Control-face)/2 + focusRingGap).Cursor(ui.CursorPointer).TextColor(k.Nav).KeepFocus().Disabled(b.off)
	pressable(c, el)
	if b.held {
		el.Disabled(true).DimDisabled(false)
	}
	el.Draw(func(p *ui.Painter, r ui.Rect) {
		in := (r.H - face) / 2
		at := ui.Rect{X: r.X + in, Y: r.Y + in, W: face, H: face}
		if !b.plain {
			p.Fill(at, k.FloatTrack, face/2)
		}
		if el.Valid() && (el.Hovered() || el.Pressed()) {
			p.Fill(at, k.Hover, face/2)
		}
	})
	if FormOf(c) == FormDesktop && (!b.quiet || el.Hovered()) {
		el.Tooltip(b.label)
	}
	if b.plain {
		icon = s.Icon
	}
	el.Children(func() {
		if svg := Icon(b.icon); svg != nil {
			ui.Icon(c, svg).Size(icon, icon).Shrink(0).Rotate(b.turned)
		}
	})
	if b.menu != nil {
		Menu(c, el, func(m *ui.Menu) { b.menu(c, m) }, MenuOptions{End: true})
	} else if el.Clicked() {
		b.click()
	}
	return el
}

// headOptions are what the row of a dialog's title has.
type headOptions struct {
	title, sub string
	parted     string // title with places in it to go on in the next line, where it needs them
	icon       func()
	back       func() // an arrow before the title
	pull       bool   // a sheet's, with a handle
	busy       bool   // the form is being sent: the menu takes nothing
	copy       func() string
	menu       func(c *ui.Context, m *ui.Menu)
	expanded   *bool
	close      func() // ×
	soon       bool   // another layer has just come in
	focus      bool   // × has the focus, or without one the arrow
	beside     func() // the buttons, where there is no height for a row of them
	lone       bool   // the title does not show: they need its room
	bare       bool   // nor here, where the content reaches up into its place
	left       float32
	right      float32 // what the sheet keeps free at its sides besides
	tight      bool    // the content's own gap is all there is under it
	snug       bool    // there is little height: on one line, with little around it
}

const (
	sheetHandle  = 5  // how high a sheet's handle is
	sheetHeadGap = 2  // under a sheet's title
	headTextPad  = 8  // over and under it in its row
	snugTop      = 12 // over the title of a panel that has little height
	snugFoot     = 8  // over its buttons
	headGapIn    = 8  // between what is in its row
	headBackAt   = 8  // from the arrow's room to the sheet's edge
	headBackIn   = 4  // how much of the arrow's room is over what follows it
)

// lift is where a field goes in the place of o's title.
func (o *headOptions) lift(s *SizeSet) dialogLift {
	l := dialogLift{up: headRow + sheetHeadGap + dialogEdge}
	if o.back != nil {
		l.left = s.Control + headBackAt - s.DialogPad - headBackIn + headGapIn
	}
	if o.close != nil {
		l.right = s.Control + headTail - s.DialogPad + headGapIn
	}
	return l
}

// pads is what is free over and under the row of o's title.
func (o *headOptions) pads(s *SizeSet) (top, bottom float32) {
	switch {
	case o.pull:
		top, bottom = 8, sheetHeadGap
	case o.snug:
		return snugTop, 0
	default:
		top, bottom = s.DialogPadTop, headGap
	}
	if o.tight {
		bottom = 0
	}
	return top, bottom
}

// high is how high dialogHead is for a form, room wide, unless it is snug.
func (o *headOptions) high(c *ui.Context, room float32) float32 {
	s := Sizes(c)
	top, bottom := o.pads(s)
	if o.back != nil {
		room -= s.Control + headBackAt - s.DialogPad - headBackIn + headGapIn
	}
	if o.copy != nil || o.menu != nil || o.expanded != nil {
		for _, has := range []bool{o.copy != nil, o.menu != nil, o.expanded != nil} {
			if has {
				room -= s.Control
			}
		}
		room -= headGapIn + headTail - s.DialogPad
	}
	size, weight := TextStyle(c, TextDialog)
	_, row := c.MeasureText(max(room, 1), ui.Span{Text: o.title, Size: size, Weight: weight})
	if o.sub != "" {
		size, weight = TextStyle(c, TextCaption)
		_, h := c.MeasureText(max(room, 1), ui.Span{Text: o.sub, Size: size, Weight: weight})
		row += h
	}
	if o.pull {
		row = max(row+2*headTextPad, headRow) + sheetHandle
	}
	return top + row + bottom
}

// dialogHead is the top of a dialog: its title at the left on two lines at
// most, and round buttons at its end. Once the content is scrolled a line
// parts the two.
func dialogHead(c *ui.Context, f *dialogFrame, o headOptions) ui.Element {
	k, s := Tokens(c), Sizes(c)
	head := ui.Column(c).Shrink(0)
	if !typingOf(c).composing { // else SubmitButton must get the focus
		head.KeepFocus()
	}
	top, bottom := o.pads(s)
	row := func() ui.Element { return ui.Row(c).AlignItems(ui.Center) }
	head.Padding(top, s.DialogPad+o.right, bottom, s.DialogPad+o.left)
	head.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if above, _ := f.overflow(); above {
			hairline(p, r, r.Y+r.H-1, k.FloatHair)
		}
	})
	return head.Children(func() {
		if o.pull {
			ui.Box(c).Size(36, sheetHandle).Radius(RadiusFull).Background(k.Off).AlignSelf(ui.Center).Shrink(0)
		}
		r := row().Gap(headGapIn)
		if o.pull {
			r.MinHeight(headRow)
		}
		// The round buttons are higher than a line of the title, which they
		// leave where it is.
		size, _ := TextStyle(c, TextDialog)
		over := max(0, (s.Control-size*1.35)/2)
		r.Children(func() {
			if o.back != nil {
				el := headButton{icon: "chevron", turned: 180, label: i18n.T("返回"), plain: true, quiet: true, click: o.back}.draw(c).
					Margin(-over, -headBackIn, -over, headBackAt-s.DialogPad)
				if o.focus && o.close == nil {
					el.AutoFocus()
					if f.fresh { // the layer before may have had it too
						el.Focus()
					}
				}
			}
			if o.lone {
				o.beside()
				return
			}
			if o.icon != nil {
				ui.Box(c).Shrink(0).Children(o.icon)
			}
			says := ui.Column(c).Grow(1).Shrink(1).Basis(0).MinWidth(0)
			if o.pull && o.beside == nil && !o.snug { // on two lines it makes its row higher
				says.Padding(headTextPad, 0)
			}
			says.Children(func() {
				if o.bare {
					return
				}
				t := Text(c, TextDialog, cmp.Or(o.parted, o.title)).Role(ui.RoleHeading).Level(1)
				if o.parted != "" {
					t.Label(o.title)
				}
				switch {
				case o.beside != nil, o.snug:
					t.SingleLine()
				case TextScale(c) <= 1:
					t.MaxLines(2)
				}
				if o.sub != "" {
					Text(c, TextCaption, o.sub).TextColor(k.Muted)
				}
			})
			if o.beside != nil {
				o.beside()
				return
			}
			if o.copy == nil && o.menu == nil && o.expanded == nil && o.close == nil {
				return
			}
			// A dialog that opens without a field has the focus on the first thing
			// in it that takes it, and so has a layer one goes back to. These are
			// first, and the last that is meant: they take none then, for it to go
			// on to the content, or to 取消.
			held := f.fresh || o.soon
			if f.fresh {
				c.Invalidate()
			}
			row().Shrink(0).Margin(-over, headTail-s.DialogPad, -over, 0).Children(func() {
				if o.copy != nil {
					copyButton(c, head, o.copy, held)
				}
				if o.menu != nil {
					headButton{icon: "more", label: i18n.T("更多"), held: held, menu: o.menu, off: o.busy}.draw(c)
				}
				if o.expanded != nil {
					expandButton(c, o.expanded, held)
				}
				if o.close != nil {
					headButton{icon: "close", label: i18n.T("关闭"), quiet: true, click: o.close}.draw(c).AutoFocus()
				}
			})
		})
	})
}

// copyButton copies what text returns, and shows a tick for a moment. head
// keeps when.
func copyButton(c *ui.Context, head ui.Element, text func() string, held bool) {
	done := ui.Local(head, "copied", func() time.Time { return time.Time{} })
	b := headButton{key: "copy", icon: "copy", label: i18n.T("复制"), held: held}
	if left := copiedTime - c.Now().Sub(*done); !done.IsZero() && left > 0 {
		b.icon = "check"
		c.After(left)
	}
	b.click = func() {
		c.WriteClipboard(text())
		*done = c.Now()
		c.Announce(i18n.T("已复制"))
		c.Invalidate()
	}
	b.draw(c)
}

// expandButton enlarges a dialog and back.
func expandButton(c *ui.Context, expanded *bool, held bool) {
	b := headButton{key: "expand", icon: "expand", label: i18n.T("放大窗口"), held: held, click: func() { *expanded = !*expanded; c.Invalidate() }}
	if *expanded {
		b.icon, b.label = "restore", i18n.T("还原大小")
	}
	b.draw(c)
}

// footButton is one of a dialog's bottom buttons, w wide by itself.
type footButton struct {
	w    float32
	draw func() ui.Element
}

// footOptions are what a dialog has under its content.
type footOptions struct {
	no, yes footButton
	err     string   // why it failed, above the buttons
	extra   func()   // what else goes with the buttons, before them
	high    *float32 // of extra, as last built
	busy    bool     // extra takes nothing
	rows    func()   // buttons the page draws, in place of no and yes
	room    float32
	bottom  float32 // free under them
	snug    bool    // there is little height: little is free over them
	left    float32
	right   float32
}

// crowds reports whether a touch screen has too little height, as above its
// keyboard, for o.err and o.extra to stay under the content: high for all below
// the title leaves less than a field with its label.
func (o footOptions) crowds(c *ui.Context, high float32) bool {
	if FormOf(c) == FormDesktop || o.err == "" && o.extra == nil {
		return false
	}
	size, _ := TextStyle(c, TextBody)
	return o.leaves(c, high) < size*1.35+dialogGap+Sizes(c).Control
}

// leaves is how much of high, for all below the title, o leaves the content.
func (o footOptions) leaves(c *ui.Context, high float32) float32 {
	s, form := Sizes(c), buttonForm(c, o.room, o.no, o.yes)
	high -= 2*dialogEdge + DialogActionGap - dialogEdge + o.bottom
	if form == buttonsStack {
		high -= 2*stackedHeight + 8
	} else {
		high -= s.Control
	}
	if o.err != "" {
		size, weight := TextStyle(c, TextCaption)
		_, h := c.MeasureText(o.room-s.IconInline-6, ui.Span{Text: o.err, Size: size, Weight: weight})
		high -= min(h, failedHeight(c)) + 10
	}
	if o.extra != nil && form != buttonsEnd {
		high -= max(*o.high, s.Control) + 10
	}
	return high
}

// failedHeight is the most that why a dialog's OK failed takes above the
// buttons. Longer, as what a server answered, it scrolls by itself.
func failedHeight(c *ui.Context) float32 {
	_, h := DialogArea(c)
	return max(h/4, 44)
}

// dialogBottom is the bottom of a dialog: what went wrong, and under it the
// buttons. No content scrolls behind them without a line between the two.
func dialogBottom(c *ui.Context, f *dialogFrame, o footOptions) ui.Element {
	k, s := Tokens(c), Sizes(c)
	over := float32(DialogActionGap - dialogEdge)
	if o.snug {
		over = snugFoot
	}
	foot := ui.Column(c).Gap(10).Shrink(0).
		Padding(over, s.DialogPad+o.right, o.bottom, s.DialogPad+o.left)
	foot.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if _, below := f.overflow(); below {
			hairline(p, r, r.Y, k.FloatHair)
		}
	})
	return foot.Children(func() {
		if o.err != "" {
			ui.Scroll(c.Key("failed")).MaxHeight(failedHeight(c)).Shrink(0).Children(func() {
				drawFailed(c, o.err)
			})
		}
		if o.rows != nil {
			row := ui.Row(c).Gap(8).AlignItems(ui.Center).Justify(ui.End).Shrink(0)
			if TextScale(c) > 1 {
				row.Wrap()
			}
			dialogButtons(c, row).Children(o.rows)
			return
		}
		form := buttonForm(c, o.room, o.no, o.yes)
		if o.extra == nil {
			drawButtons(c, form, o.no, o.yes)
			return
		}
		if form != buttonsEnd { // on a row of their own
			row := ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0)
			if TextScale(c) > 1 {
				row.Wrap()
			}
			row.Disabled(o.busy).Children(o.extra)
			*o.high = row.LayoutBounds().H
			drawButtons(c, form, o.no, o.yes)
			return
		}
		row := ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0)
		if TextScale(c) > 1 {
			row.Wrap()
		}
		row.Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(1).Wrap().Disabled(o.busy).Children(o.extra)
			ui.Spacer(c)
			drawButtons(c, form, o.no, o.yes).Shrink(0)
		})
	})
}

// drawFailed says why a dialog's OK failed.
func drawFailed(c *ui.Context, err string) ui.Element {
	return ui.Row(c).Gap(6).AlignItems(ui.Start).TextColor(Tokens(c).BadText).Shrink(0).Children(func() {
		drawIcon(c, "warn", Sizes(c).IconInline)
		ErrorText(c, err).Shrink(1).MinWidth(0)
	})
}

// buttonsForm is how a dialog's two buttons lie.
type buttonsForm uint8

const (
	buttonsEnd   buttonsForm = iota // at the right
	buttonsEven                     // side by side, as wide as one another: a phone held upright
	buttonsStack                    // one above the other: no room, or text at 1.5 times its size
	buttonsTight                    // at the right whatever they need: no height for two rows
)

func buttonForm(c *ui.Context, room float32, no, yes footButton) buttonsForm {
	need := yes.w
	if no.draw != nil {
		need += no.w + 8
	}
	switch {
	case lowOnSide(c):
		return buttonsTight
	case stacks(c), need > room+0.5:
		return buttonsStack
	case sheets(c) && !onSide(c):
		return buttonsEven
	}
	return buttonsEnd
}

// drawButtons draws 取消 and what the dialog is for: that one last in a row,
// and first in a column.
func drawButtons(c *ui.Context, form buttonsForm, no, yes footButton) ui.Element {
	if form == buttonsStack {
		return dialogButtons(c, ui.Column(c)).Gap(8).Shrink(0).Children(func() {
			for _, b := range []footButton{yes, no} {
				if b.draw != nil {
					b.draw().MinHeight(stackedHeight).Justify(ui.Center)
				}
			}
		})
	}
	return dialogButtons(c, ui.Row(c)).Gap(8).AlignItems(ui.Stretch).Justify(ui.End).Shrink(0).Children(func() {
		for i, b := range []footButton{no, yes} {
			if b.draw == nil {
				continue
			}
			switch el := b.draw(); form {
			case buttonsEven:
				el.Grow(1).Basis(0).MinWidth(b.w).Justify(ui.Center)
			case buttonsTight:
				el.PaddingX(alertButtonPad).MinWidth(0)
				if i == 0 { // short as a rule, it stays whole
					el.Shrink(0).MaxWidth(sheetWidth(c)/2 - Sizes(c).DialogPad)
				} else {
					el.Shrink(1)
				}
			}
		}
	})
}

// onSide reports whether a phone is held on its side.
func onSide(c *ui.Context) bool {
	w, h := c.Size()
	return sheets(c) && w > h
}

// lowOnSide reports whether the keyboard leaves a phone on its side too little
// height for a dialog's buttons under its content.
func lowOnSide(c *ui.Context) bool {
	_, h := DialogArea(c)
	return onSide(c) && h < compactHeight
}
