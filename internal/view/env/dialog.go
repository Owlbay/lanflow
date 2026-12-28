package env

import (
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
)

// Dialogs (specs/dialogs/spec.md): the title at the top left, the content, and
// the buttons at the bottom, on every form alike. Dialog puts them together;
// what is here besides helps what holds a lot (an error's full text, a report,
// a config, a list of backups) to stay inside the window and to scroll.
//
// A dialog's panel keeps 20 DIPs inside the window (MaxWidth/MaxHeight);
// content taller than that is cut off unless a part of it shrinks and
// scrolls, which DialogFields and LongText do.

// dialogMargin is the room between a dialog's panel and the window's edges,
// on each side; a phone's confirmation has phoneMargin at its sides.
const (
	dialogMargin = 20
	phoneMargin  = 16
)

// Where the keyboard leaves a small tablet on its side less than lowHeight,
// large text needs what lowMargin saves over and under the panel for the row
// that is typed in, whose label is over its text, to show whole. Its buttons
// then end as far above its end as a sheet's.
const (
	lowHeight = 340
	lowMargin = 8
)

// marginY is the room over and under a dialog's panel, of h that it has.
func marginY(c *ui.Context, h float32) float32 {
	if stacks(c) && h < lowHeight {
		return lowMargin
	}
	return dialogMargin
}

// dialogRoom is what the margins and Modal's panel (20 of padding and 1 of
// border on each side) take of the window, in each direction.
const dialogRoom = 2*dialogMargin + 2*modalPad + 2

// Modal shows what fn builds in a panel over the page while *open: in the
// middle of the window, between a tablet's system bars, and on a phone in a
// sheet at its bottom, above the keyboard. Escape, Android's back and a
// press outside close it, which Dismissed on the panel reports: a page that
// cannot let it go then sets *open again. New dialogs use Dialog, whose sheet
// a finger pulls down as well, and which asks before it loses what was typed.
func Modal(c *ui.Context, open *bool, fn func()) ui.Element {
	sheet := sheets(c)
	return panel(c, open, sheet, func(_, p ui.Element, in panelInset) {
		p.Gap(dialogGap)
		if sheet {
			p.Padding(modalPad, modalPad+in.right, modalPad+in.bottom, modalPad+in.left)
		} else {
			p.Padding(modalPad)
		}
		fn()
	})
}

// sheets reports whether dialogs are sheets at the bottom of the window.
func sheets(c *ui.Context) bool { return PhoneUI && FormOf(c) == FormPhone }

// DialogArea is the part of the window a dialog has: on a phone without
// the system's bars and the keyboard. A keyboard that goes as the dialog is
// pressed counts until the press ends (keepFoot).
func DialogArea(c *ui.Context) (width, height float32) {
	w, h := c.Size()
	top, right, bottom, left := c.SafeArea()
	return w - left - right, h - top - max(bottom, *dialogFoot(c))
}

// DialogFields lays out the fields of a dialog above its buttons: a column
// that scrolls when the window, or what a phone's keyboard leaves of it, is
// too low for all of them, so that the buttons under it stay in sight. The
// column it is in needs MinHeight(0) and Shrink(1).
func DialogFields(c *ui.Context, gap float32, fn func()) {
	ring := focusRingGap + Tokens(c).RingWidth
	// It reaches a little into the space around it, for the focus ring of what
	// lies at its edge to be whole; what it holds stays in line with the rest.
	dialogScroll(c.Key("fields")).Padding(ring).Margin(-ring).Children(func() {
		ui.Column(c).Gap(gap).Shrink(0).Children(fn)
	})
}

// dialogScroll is the part of a dialog that scrolls: the lines under its title
// and above its buttons show how it goes on there.
func dialogScroll(c *ui.Context) ui.Element {
	el := ui.Scroll(c).MinHeight(0).Shrink(1)
	if f := *frameOf(c); f != nil && f.scroll == nil {
		f.scroll = ui.Local(el, "scroll", func() ui.ScrollState { return ui.ScrollState{} })
		el.TrackScroll(f.scroll)
	}
	return el
}

// DialogError draws a dialog's error err ("" for none) under its fields,
// and scrolls DialogFields to it when it is new. shown is the error drawn
// last, which the dialog keeps.
func DialogError(c *ui.Context, err string, shown *string) {
	if err != "" {
		e := ErrorText(c, err)
		if err != *shown {
			e.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollNearest})
		}
	}
	*shown = err
}

// DialogButton fits b, a button of a dialog's bottom row, to its row: as
// high as the buttons beside it (a primary button has no border and is 2
// lower by itself), and on a phone at least TouchSize high.
//
// On a phone it also leaves the focus in the field the user types in: taking
// it would send the keyboard away as the finger comes down.
//
//	if env.DialogButton(env.Button(c, env.Btn{Label: i18n.T("保存")}), e.Touch).Clicked() { … }
func DialogButton(b ui.Element, phone bool) ui.Element {
	b.AlignSelf(ui.Stretch)
	if PhoneUI && phone {
		b.MinHeight(TouchSize).MinWidth(72).Justify(ui.Center).KeepFocus()
	}
	return b
}

// DialogWidth returns how wide the content of a Modal is: base, or what the
// window has room for. On a phone it is as wide as the sheet.
//
//	ui.Column(c).Width(env.DialogWidth(c, 560)).Gap(12).Children(...)
func DialogWidth(c *ui.Context, base float32) float32 {
	w, _ := DialogArea(c)
	if sheets(c) {
		return max(sheetWidth(c)-2*modalPad, 0)
	}
	if w <= 0 {
		return base
	}
	return max(min(base, w-dialogRoom), 0)
}

// DialogMaxHeight returns the most a part of a dialog may take of the
// window's height when reserve DIPs go to the rest of it (title, text,
// buttons): what is left of the window inside Modal's margins, never
// below 120. Use it in place of a fixed MaxHeight on a dialog's Scroll so
// that it shows more on a tall window.
func DialogMaxHeight(c *ui.Context, reserve float32) float32 {
	_, h := DialogArea(c)
	return max(h-dialogRoom-reserve, 120)
}

// DialogOptions configure Dialog.
type DialogOptions struct {
	// Title is the bold heading, on two lines at most; Sub, when set, is a
	// small gray line under it: the subscription a config is of. Icon, when
	// set, draws before it (a warning icon in its color, say).
	Title string
	Sub   string
	Icon  func()
	// Width is the panel's width where there is room, whatever the window's:
	// DialogFormWidth when 0, DialogWideWidth for code and long lists. On a
	// phone the sheet is as wide as the window, and DialogFormWidth at most on
	// its side.
	Width float32
	// Expanded, when not nil, shows a 放大/还原 button at the end of the
	// title row, but not on a phone; while *Expanded is true the dialog fills
	// the window but for a margin, and the body takes all the height. For code
	// and long lists alone.
	Expanded *bool
	// Copy, when set, shows an icon that copies what it returns and turns
	// into a tick for a moment. Menu, when set, fills the menu of a ⋯.
	Copy func() string
	Menu func(c *ui.Context, m *ui.Menu)

	// OK is what the dialog is for: 导入, 保存. With it Dialog draws the
	// buttons at its bottom, 取消 and OK, and scrolls the body by itself.
	// Without it, and without a footer, the dialog is one to look at, or one
	// whose changes count at once: it has a × in place of the buttons.
	//
	// While OK is Busy it turns and says Working (「正在导入…」; its Label if
	// empty), and nothing else in the dialog can be used, nor close it. OK's
	// OnClick finds in the values of the body's fields all that they show
	// (SubmitButton). ⌘/Ctrl+Enter is OK too.
	OK      *Btn
	Working string
	// Enter has Enter in a field of one line be OK. The page then leaves the
	// fields' Submitted alone.
	Enter bool
	// Err is why OK failed and what to do next, above the buttons.
	Err string
	// FocusCancel has the cancel button take the focus as the dialog opens, on
	// a computer or a tablet: for one of no fields whose content ends in
	// something to press, which would get it and may be out of view.
	FocusCancel bool
	// Cancel is 取消 unless set. It closes the dialog, or with Back goes one
	// layer back, and never asks. OnCancel, when set, is what it does in place
	// of that: 「保存到文件…」 beside 「发送」.
	Cancel   string
	OnCancel func()
	// Answers tells that closing the dialog is an answer too. An Escape held down
	// since before it came gives none, nor does a click outside for settleTime: the
	// second of two that opened it. While Still, as it came by itself, it takes
	// no click and nothing closes it, a press that began then neither.
	Answers, Still bool
	// Unsaved tells that the dialog holds changes: whatever closes it but
	// 取消, the × too, asks 「放弃修改？」 first.
	Unsaved bool

	// Layer tells one content of the dialog from the next: 0 for the list, 1
	// for what is edited of it. The content of a higher one slides in from the
	// right, and of a lower one back from the left. Back, set on all but the
	// first, shows an arrow before the title and is what the arrow, 取消, Escape
	// and Android's back do; a press outside and pulling the sheet down close
	// all of it. Such a layer has no ×, and one to look at has the focus on the
	// arrow. With BackLoses, for what Unsaved tells of is this layer's own, Back
	// asks too, but for 取消. For settleTime a layer takes no click, nor does one
	// outside close the dialog: the second of two was meant for what was there
	// before. Escape and Android's back work at once.
	Layer     int
	Back      func()
	BackLoses bool

	// fieldFirst tells that the content, without buttons, begins with a field
	// that can take the title's place where the keyboard leaves no height.
	fieldFirst bool
}

// dialogAsk is the question before what was typed is lost.
type dialogAsk struct {
	on   bool
	back bool // it is asked for Back
}

// dialogShown is what the last build of a dialog had.
type dialogShown struct {
	layer   int
	came    time.Time // when the dialog did
	entered time.Time // when layer came
	step    float32   // from where: 1 the right, -1 the left
	outside bool      // it was dismissed by a press outside
	soon    bool      // after layer came: it takes no click yet
	low     bool      // what goes with the buttons scrolls with the content
	submit  bool      // the keyboard chose OK, which its button is to take note of
	field   ui.Handle // the first field
	err     string    // the reason shown last

	extra float32 // how high what the page adds beside the buttons is
}

// Dialog shows a modal dialog: a title at the top left, a body, and buttons at
// the bottom, in the middle of the window, and on a phone in a sheet at its
// bottom, above the keyboard, which a finger pulls down by its title to close.
// It is o.Width wide and as high as its content, up to the window's height.
//
// body is laid out in a column that takes the height the window leaves. With
// o.OK it scrolls by itself. Without, it shrinks when the content is taller:
// put the long part in DialogFields, a LongText or a ui.Scroll with Grow(1)
// (and MinHeight(0)) so that it scrolls rather than pushing the bottom off the
// window. footer may be nil. With o.OK it adds what else goes beside the
// buttons, on a phone above them; without, it draws buttons of the page's own
// in a row ending at the right, which new dialogs have no use for. Dialog
// returns the panel, a zero Element while closed; Dismissed on it reports
// Escape or a click outside, as Modal's does, but not a sheet pulled down: use
// o.Unsaved and o.OK's Busy to keep it.
//
//	env.Dialog(c, &d.open, env.DialogOptions{Title: i18n.T("导入订阅"), Unsaved: d.url != "",
//		OK: &env.Btn{Label: i18n.T("导入"), Busy: d.busy, OnClick: p.importLink},
//		Working: i18n.T("正在导入…"), Enter: true, Err: d.err},
//		func() { env.Input(c, &d.url, d.urlErr).Label(i18n.T("订阅链接")) }, nil)
func Dialog(c *ui.Context, open *bool, o DialogOptions, body, footer func()) ui.Element {
	if !*open {
		return ui.Element{}
	}
	o, body, footer = pickLayer(c, open, o, body, footer)
	sheet, s := sheets(c), Sizes(c)
	busy := o.OK != nil && o.OK.Busy
	pulled := false
	var ask *dialogAsk
	var shown *dialogShown
	goBack := func() {
		switch {
		case busy:
		case o.Unsaved && o.BackLoses:
			*ask = dialogAsk{on: true, back: true}
		default:
			o.Back()
		}
		c.Invalidate()
	}
	leave := func() { // all of it
		if o.Unsaved {
			*ask = dialogAsk{on: true}
		} else {
			*open = false
		}
		c.Invalidate()
	}
	p := panel(c, open, sheet, func(back, p ui.Element, in panelInset) {
		p.Label(o.Title)
		ask = ui.Local(p, "ask", func() dialogAsk { return dialogAsk{} })
		shown = ui.Local(p, "shown", func() dialogShown { return dialogShown{layer: o.Layer, came: c.Now()} })
		shown.outside = back.Clicked()
		fresh := p.LayoutBounds().H == 0
		if o.Layer != shown.layer {
			shown.step = 1
			if o.Layer < shown.layer {
				shown.step = -1
			}
			shown.layer, shown.entered, shown.submit, fresh = o.Layer, c.Now(), false, true
		}
		// Its height goes along with a layer, and at any other time is its
		// content's at once.
		grow := ui.ElementTransition{Duration: -1, Height: true}
		since := c.Now().Sub(shown.entered)
		if left := motionLayer.Duration - since; shown.step != 0 && left > 0 {
			grow.Duration, grow.Ease = motionLayer.Duration, ui.EaseOut
			p.Clip()
			c.After(left)
		}
		p.Transition(grow)
		soon := shown.step != 0 && since < settleTime
		if soon {
			c.After(settleTime - since)
		}
		if soon || o.Still {
			// The backdrop takes the press in place of what is in it, and the
			// focus stays where it is. The content scrolls all the same.
			back.KeepFocus().HandleInput(func(ev ui.InputEvent) bool { return ev.Kind == ui.InputPointerDown })
		}
		shown.soon = soon
		f := &dialogFrame{form: layerForm(p, o.Layer), field: &shown.field, fresh: fresh, enter: o.Enter && o.OK != nil}

		w, h := DialogArea(c)
		big := o.Expanded != nil && *o.Expanded && !sheet
		width := o.Width
		if width <= 0 {
			width = DialogFormWidth
		}
		switch {
		case sheet:
			width = sheetWidth(c)
		case big:
			width = max(w-2*dialogMargin, 0)
			p.Height(max(h-2*dialogMargin, 0))
		case w > 0:
			width = min(width, max(w-2*dialogMargin, 0))
		}
		if !sheet {
			p.Width(width)
		}
		room := width - 2*s.DialogPad - in.left - in.right

		// Too low for a row of buttons and a field, it has the buttons beside the
		// title, or in its place, and all else in what scrolls.
		compact := in.keyboard && lowOnSide(c) && o.OK != nil
		no, yes := o.buttons(c, open, shown, busy, soon, compact)
		head := headOptions{title: o.Title, sub: o.Sub, icon: o.Icon, pull: sheet, copy: o.Copy, menu: o.Menu, busy: busy, soon: soon, left: in.left, right: in.right}
		if o.Back != nil {
			head.back = func() {
				if !soon {
					goBack()
				}
			}
		}
		if !sheet {
			head.expanded = o.Expanded
		}
		looks := o.OK == nil && footer == nil
		if looks && o.Back == nil {
			head.close = leave
		}
		head.focus = looks
		if looks && o.fieldFirst && in.keyboard && lowOnSide(c) {
			head.bare = true
			f.lift = head.lift(s)
		}
		if compact {
			free := room - no.w - yes.w - 2*8 + 4*(s.ButtonPad-alertButtonPad)
			if o.Back != nil {
				free -= s.Control + 8
			}
			head.sub, head.lone = "", free < compactTitle*TextScale(c)
			head.beside = func() {
				if row := drawButtons(c, buttonsTight, no, yes); head.lone {
					row.Grow(1).Shrink(1).MinWidth(0)
				}
			}
		}
		// The first field of a form; on a phone it would bring the keyboard over
		// what is to be read first, unless it is the only one.
		phone := FormOf(c) == FormPhone
		f.first = !looks && !phone
		toPanel := func() {
			p.AutoFocus(ui.FocusOptions{PreventScroll: true})
			if o.Layer > 0 || !shown.entered.IsZero() {
				p.Focus(ui.FocusOptions{PreventScroll: true})
			}
		}
		if phone && !looks {
			p.Focusable().FocusRing(false)
			if fresh {
				toPanel()
			}
		}
		if o.OK != nil && p.Shortcut(ui.Cmd, ui.KeyEnter) && !c.ShortcutRepeated() {
			f.submit = true
		}
		f.within(c, func() {
			foot := footOptions{no: no, yes: yes, err: o.Err, extra: footer, high: &shown.extra, busy: busy, room: room, bottom: s.DialogPad, left: in.left, right: in.right}
			if sheet {
				foot.bottom = max(sheetFoot, in.bottom)
			} else if marginY(c, h) == lowMargin {
				foot.bottom = sheetFoot
			}
			low := compact
			if o.OK != nil && !compact && FormOf(c) != FormDesktop {
				high := h - 2*marginY(c, h)
				if sheet {
					high = h + in.bottom - sheetPeek
				}
				high -= head.high(c, room)
				low = foot.crowds(c, high)
				under := foot
				if low {
					under.err, under.extra = "", nil
				}
				// A field is to show whole, so what is around it takes less.
				label, text, end := fingerField(c, o.Title)
				head.snug = under.leaves(c, high) < label+text+end
				foot.snug = head.snug
			}
			top := dialogHead(c, f, head)
			if sheet && !busy {
				pulled = pullSheet(c, p, top)
			}
			// The keyboard may go as a tap ends on what the page adds, which moves
			// down under the content once that tap has been seen to.
			was := shown.low
			if shown.low = low; was && !low {
				low = true
				c.Invalidate()
			}
			var rest func()
			if low {
				rest = func() { o.rest(c, shown, busy, footer) }
				foot.err, foot.extra = "", nil
			}
			o.content(c, f, shown, big, busy, soon, in, body, rest)
			shown.err = o.Err
			if phone && fresh && !looks && f.fields > 0 {
				if f.fields == 1 && o.OK != nil {
					c.Resolve(shown.field).AutoFocus()
				} else if f.fields > 1 {
					toPanel() // also from what the page has the focus
				}
			}
			switch {
			case looks, compact:
				if sheet {
					// MyGo has what scrolls down to right above the system's bar, or
					// the keyboard, go on under it; it is to end there.
					if foot.bottom = max(foot.bottom, in.bottom+1); compact && stacks(c) {
						foot.bottom = dialogEdge + 1 // the field needs the rest
					}
				}
				ui.Box(c).Height(foot.bottom - dialogEdge).Shrink(0)
				return
			case o.OK == nil:
				foot.extra, foot.rows = nil, footer
			}
			dialogBottom(c, f, foot)
		})
		if grab := typingOf(c).grab; grab != nil {
			typingOf(c).grab = nil
			grab()
		}
		if f.submit {
			shown.submit = true
			c.Invalidate()
		}
	})
	if gone := p.Dismissed() || pulled; gone {
		*open = true
		switch {
		case busy, o.Still, shown.outside && shown.soon, o.Answers && !shown.outside && c.ShortcutRepeated(),
			o.Answers && shown.outside && c.Now().Sub(shown.came) < settleTime:
		case o.Back != nil && !pulled && !shown.outside:
			goBack()
		default:
			leave()
		}
		c.Invalidate()
	}
	if ask.on && Alert(c, &ask.on, DiscardAlert("", "")) {
		if ask.back && o.Back != nil {
			o.Back()
		} else {
			*open = false
		}
	}
	return p
}

// buttons are o's two, none without o.OK. So soon after another layer came in
// they take nothing. tight has their labels on one line.
func (o *DialogOptions) buttons(c *ui.Context, open *bool, shown *dialogShown, busy, soon, tight bool) (no, yes footButton) {
	if o.OK == nil {
		return no, yes
	}
	cancel := Btn{Kind: Secondary, OnCard: true, Label: o.Cancel, Disabled: busy, Cut: tight}
	if cancel.Label == "" {
		cancel.Label = i18n.T("取消")
	}
	leave := o.OnCancel
	switch {
	case leave != nil:
	case o.Back != nil:
		leave = o.Back
	default:
		leave = func() { *open = false }
	}
	ok := *o.OK
	ok.Cut = tight
	if ok.Kind != Danger {
		ok.Kind = Primary
	}
	if busy && o.Working != "" {
		ok.Label = o.Working
	}
	no = footButton{buttonWidth(c, cancel), func() ui.Element {
		el := Button(c.Key("cancel"), cancel).KeepFocus()
		if o.FocusCancel && FormOf(c) != FormPhone {
			el.AutoFocus()
		}
		if !early(el, soon) && el.Clicked() {
			leave()
			c.Invalidate()
		}
		return el
	}}
	yes = footButton{buttonWidth(c, ok), func() ui.Element {
		el := submitButton(c.Key("ok"), ok, &shown.submit, soon)
		if busy { // its spinner says more than a faint button
			el.Disabled(true).DimDisabled(false)
		}
		return el
	}}
	return no, yes
}

// content draws the dialog's body, which comes in from the side as another
// layer takes its place. rest, if not nil, scrolls with it, after it.
func (o *DialogOptions) content(c *ui.Context, f *dialogFrame, shown *dialogShown, big, busy, soon bool, in panelInset, body, rest func()) {
	s := Sizes(c)
	slot := ui.Column(c.Key(o.Layer)).MinHeight(0).Shrink(1)
	if shown.step != 0 {
		slot.Transition(ui.ElementTransition{Duration: motionLayer.Duration, Ease: ui.EaseOut, Position: true, Enter: &ui.Motion{X: layerStep * shown.step}})
	}
	if big {
		slot.Grow(1)
	}
	slot.Children(func() {
		if o.OK == nil {
			b := ui.Column(c).Gap(dialogGap).MinHeight(0).Shrink(1).Padding(dialogEdge, s.DialogPad+in.right, dialogEdge, s.DialogPad+in.left)
			if big {
				b.Grow(1)
			}
			b.Children(body)
			return
		}
		dialogScroll(c.Key("body")).Padding(dialogEdge, s.DialogPad+in.right, dialogEdge, s.DialogPad+in.left).Children(func() {
			ui.Column(c).Gap(dialogGap).Shrink(0).Disabled(busy).Children(body)
			if rest != nil {
				rest()
			}
			if soon { // what has a handler of its own, as a strip, lies under it
				ui.Box(c).Absolute().Left(0).Top(0).Right(0).Bottom(0)
			}
		})
	})
}

// rest is what a dialog has with its buttons where there is little height for a
// bottom: why OK failed, which comes into view, and what the page adds.
func (o *DialogOptions) rest(c *ui.Context, shown *dialogShown, busy bool, extra func()) {
	if o.Err != "" {
		why := drawFailed(c, o.Err).Margin(10, 0, 0, 0)
		if o.Err != shown.err {
			why.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollNearest})
		}
	}
	if extra != nil {
		row := ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Wrap().Margin(dialogGap, 0, 0, 0).Disabled(busy).Children(extra)
		shown.extra = row.LayoutBounds().H
	}
}

func dialogSVG(shapes string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round">` + shapes + `</svg>`))
}

// ExpandButton draws a small icon button that toggles *expanded: 放大 to
// fill the window, 还原 back to the dialog's size. It reports a toggle.
// Dialog puts one in its title row; a page's own dialog or panel can use
// it too.
func ExpandButton(c *ui.Context, expanded *bool) bool {
	b := Btn{Kind: Plain, Icon: "expand", IconOnly: true, Label: i18n.T("放大窗口")}
	if *expanded {
		b.Icon, b.Label = "restore", i18n.T("还原大小")
	}
	if Button(c, b).Shrink(0).KeepFocus().Clicked() {
		*expanded = !*expanded
		return true
	}
	return false
}

// LongText draws text the user may need to read in full and copy (an
// error with its details, a log, a report, a config) in a box sunk into the
// dialog: selectable, wrapped, and scrolling once it is taller than the room
// its parent leaves, as the box shrinks to fit (MinHeight 0). Chain
// MaxHeight(DialogMaxHeight(...)) to cap it, or Grow(1) to fill an
// expanded Dialog. mono sets it in the monospaced font, smaller.
func LongText(c *ui.Context, text string, mono bool) ui.Element {
	box := Frame(c, ui.Scroll(c)).MinHeight(0).Shrink(1).Background(Tokens(c).FloatSunk).Selectable()
	box.Children(func() {
		if mono {
			Text(c, TextCaption, text).Font("monospace").Padding(8, 10)
		} else {
			Text(c, TextBody, text).Padding(8, 10)
		}
	})
	return box
}
