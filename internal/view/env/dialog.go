package env

import (
	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
)

// Dialogs that hold a lot (an error's full text, a report, a config, a
// list of backups) share these helpers so that they grow with the window,
// never run off it, and can be enlarged to nearly the whole window.
//
// A dialog's panel keeps 20 DIPs inside the window (MaxWidth/MaxHeight);
// content taller than that is cut off unless a part of it shrinks and
// scrolls, which DialogFields and LongText do.

// dialogMargin is the room between a dialog's panel and the window's edges,
// on each side.
const dialogMargin = 20

// dialogRoom is what the margins and Modal's panel (20 of padding and 1 of
// border on each side) take of the window, in each direction.
const dialogRoom = 2*dialogMargin + 2*dialogPad + 2

// Modal shows what fn builds in a panel over the page while *open: in the
// middle of the window, between a tablet's system bars, and on a phone in a
// sheet at its bottom, above the keyboard. Escape, Android's back and a
// press outside close it, which Dismissed on the panel reports: a page that
// cannot let it go then sets *open again. New dialogs use Dialog, whose sheet
// a finger pulls down as well, and which asks before it loses what was typed.
func Modal(c *ui.Context, open *bool, fn func()) ui.Element {
	return panel(c, open, sheets(c), func(ui.Element) { fn() })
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
	dialogScroll(c.Key("fields")).Children(func() {
		ui.Column(c).Gap(gap).Shrink(0).Children(fn)
	})
}

// dialogScroll is the part of a dialog that scrolls. It reaches a little into
// the space around it, for the focus ring of what lies at its edge to be
// whole; what it holds stays in line with the rest of the dialog.
func dialogScroll(c *ui.Context) ui.Element {
	ring := focusRingGap + Tokens(c).RingWidth
	return ui.Scroll(c).MinHeight(0).Shrink(1).Padding(ring).Margin(-ring)
}

// DialogError draws a dialog's error err ("" for none) under its fields,
// and scrolls DialogFields to it when it is new. shown is the error drawn
// last, which the dialog keeps.
func DialogError(c *ui.Context, err string, shown *string) {
	if err != "" {
		e := Text(c, TextCaption, err).TextColor(Tokens(c).BadText).Role(ui.RoleAlert)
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

// DialogWidth returns the width of a dialog whose width at the minimum
// window size is base: it grows in proportion with the window, up to
// 1.75 × base, and never goes past the room Modal allows. Content-heavy
// dialogs use it in place of a fixed Width(base). On a phone it is as wide as
// the sheet.
//
//	ui.Column(c).Width(env.DialogWidth(c, 560)).Gap(12).Children(...)
func DialogWidth(c *ui.Context, base float32) float32 {
	w, _ := DialogArea(c)
	if sheets(c) {
		return max(w-2*dialogPad, 0)
	}
	room := w - dialogRoom
	if w <= 0 {
		return base
	}
	v := base * w / 1000
	v = max(v, base)
	v = min(v, base*1.75)
	return max(min(v, room), min(base, room))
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
	// Title is the bold heading; Icon, when set, draws before it (a
	// warning icon in its color, say).
	Title string
	Icon  func()
	// Width is the dialog's width at the minimum window size (460 when
	// 0); it grows with the window as DialogWidth says.
	Width float32
	// Expanded, when not nil, shows a 放大/还原 button at the end of the
	// title row; while *Expanded is true the dialog fills the window but
	// for a margin, and the body takes all the height.
	Expanded *bool
	// OK is what the dialog is for: 导入, 保存. With it Dialog draws the
	// buttons, 取消 and OK, in the bottom right corner, and in the title bar
	// of a phone's sheet, which has no room for Expanded then; the body
	// scrolls by itself, and footer adds what else goes at the bottom left.
	// While OK is Busy the dialog stays. OK's OnClick finds in the values of
	// the body's fields all that they show (SubmitButton).
	OK *Btn
	// Unsaved tells that the dialog holds changes: whatever closes it but
	// 取消 asks 「放弃修改？」 first.
	Unsaved bool
}

// Dialog shows a modal dialog with a title row, a body and a footer of
// buttons, sized for a lot of content: it is DialogWidth(o.Width) wide,
// as high as its content up to the window's height, and with o.Expanded
// it can be enlarged to fill the window. On a phone it is a sheet at the
// bottom of the window, which a finger pulls down by its title to close.
//
// body is laid out in a column that takes the height the window leaves
// and shrinks when the content is taller: without o.OK, put the long part in
// a LongText or a ui.Scroll with Grow(1) (and MinHeight(0)) so that it
// scrolls rather than pushing the buttons off the window. footer draws the
// buttons, laid out in a row ending at the right (a ui.Spacer splits off a
// left group); it may be nil. It returns the panel, a zero Element while
// closed; Dismissed on it reports Escape or a click outside, as Modal's does,
// but not a sheet pulled down: use o.Unsaved and o.OK's Busy to keep it.
//
//	env.Dialog(c, &d.open, env.DialogOptions{Title: "导入订阅", Unsaved: d.url != "",
//		OK: &env.Btn{Label: "导入", Busy: d.busy, OnClick: p.importLink}},
//		func() { env.Input(c, &d.url, d.err).Label("订阅链接") }, nil)
func Dialog(c *ui.Context, open *bool, o DialogOptions, body, footer func()) ui.Element {
	if !*open {
		return ui.Element{}
	}
	sheet := sheets(c)
	busy := o.OK != nil && o.OK.Busy
	pulled := false
	var asking *bool
	var no, yes Btn
	if o.OK != nil {
		no = Btn{Kind: Secondary, OnCard: true, Label: i18n.T("取消"), Disabled: busy, OnClick: func() { *open = false }}
		yes = *o.OK
		if yes.Kind != Danger {
			yes.Kind = Primary
		}
		yes.Disabled = yes.Disabled || busy
	}
	cancel := barItem{buttonWidth(c, no), func() { Button(c, no).KeepFocus() }}
	submit := barItem{buttonWidth(c, yes), func() { SubmitButton(c, yes) }}
	p := panel(c, open, sheet, func(p ui.Element) {
		p.Label(o.Title)
		asking = ui.Local(p, "asking", func() bool { return false })
		big := o.Expanded != nil && *o.Expanded
		col := ui.Column(c).Gap(12).MinHeight(0).Shrink(1)
		if w, h := DialogArea(c); big {
			// As big as the panel lets it be.
			if !sheet {
				col.Width(max(w-dialogRoom, 0))
			}
			col.Height(max(h-dialogRoom, 0))
		} else {
			base := o.Width
			if base <= 0 {
				base = 460
			}
			col.Width(DialogWidth(c, base))
		}
		col.Children(func() {
			var expand barItem
			if o.Expanded != nil {
				expand = barItem{TouchSize, func() { ExpandButton(c, o.Expanded) }}
			}
			switch {
			case sheet && o.OK != nil:
				pulled = pullSheet(c, p, sheetHead(c, o.Title, o.Icon, cancel, submit))
			case sheet:
				pulled = pullSheet(c, p, sheetHead(c, o.Title, o.Icon, barItem{}, expand))
			default:
				ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
					dialogTitle(c, o.Title, o.Icon).Shrink(1).MinWidth(0)
					ui.Spacer(c)
					if expand.draw != nil {
						expand.draw()
					}
				})
			}
			b := ui.Column(c).Gap(12).MinHeight(0).Shrink(1)
			if big {
				b.Grow(1)
			}
			if o.OK != nil {
				b.Children(func() { DialogFields(c, 12, body) })
			} else {
				b.Children(body)
			}
			row := ui.Row(c).Gap(8).AlignItems(ui.Center).Justify(ui.End).Shrink(0)
			switch {
			case o.OK == nil && footer != nil:
				dialogButtons(c, row).Children(footer)
			case o.OK == nil || sheet && footer == nil:
				row.Hidden(true)
			default:
				dialogButtons(c, row).Children(func() {
					if footer != nil {
						footer()
					}
					ui.Spacer(c)
					if !sheet {
						cancel.draw()
						submit.draw()
					}
				})
			}
		})
	})
	if gone := p.Dismissed() || pulled; gone {
		*open = busy || o.Unsaved
		*asking = !busy && o.Unsaved
		c.Invalidate()
	}
	if *asking && Alert(c, asking, AlertOptions{Title: i18n.T("放弃修改？"), OK: i18n.T("放弃"), Danger: true}) {
		*open = false
	}
	return p
}

var (
	expandIcon  = dialogSVG(`<path d="M9.5 2.5h4v4M13.5 2.5L9 7M6.5 13.5h-4v-4M2.5 13.5L7 9"/>`)
	restoreIcon = dialogSVG(`<path d="M13.5 6.5h-4v-4M9.5 6.5l4-4M2.5 9.5h4v4M6.5 9.5l-4 4"/>`)
)

func dialogSVG(shapes string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round">` + shapes + `</svg>`))
}

// ExpandButton draws a small icon button that toggles *expanded: 放大 to
// fill the window, 还原 back to the dialog's size. It reports a toggle.
// Dialog puts one in its title row; a page's own dialog or panel can use
// it too.
func ExpandButton(c *ui.Context, expanded *bool) bool {
	k := Tokens(c)
	label, icon := i18n.T("放大窗口"), expandIcon
	if *expanded {
		label, icon = i18n.T("还原大小"), restoreIcon
	}
	b := ClickableRow(c, label).Padding(4).Radius(RadiusFull).Shrink(0).TextColor(k.Muted).Tooltip(label).KeepFocus()
	if FormOf(c) != FormDesktop {
		b.Size(TouchSize, TouchSize).Center()
	}
	if b.Hovered() {
		b.Background(k.Hover).TextColor(k.Text)
	}
	b.Children(func() { ui.Icon(c, icon).Size(14, 14).Shrink(0) })
	if b.Clicked() {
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
	k, line := Tokens(c), Tokens(c).Line
	if k.OutlineWidth > 0 {
		line = k.Outline
	}
	box := ui.Scroll(c).MinHeight(0).Shrink(1).Radius(Sizes(c).FieldRadius).Background(sunk(c.Theme().Dark, k)).Border(1, line).Selectable()
	box.Children(func() {
		if mono {
			Text(c, TextCaption, text).Font("monospace").Padding(8, 10)
		} else {
			Text(c, TextBody, text).Padding(8, 10)
		}
	})
	return box
}
