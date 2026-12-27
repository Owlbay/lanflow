package env

// What dialogs are shown in (specs/ui-redesign §5): a panel in the middle of
// a computer's or a tablet's window, a sheet at the bottom of a phone's, and
// a confirmation in the middle everywhere.

import (
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
)

const (
	dialogPad = 20 // around what a dialog holds

	// A sheet pulled further down than sheetClose goes as the finger lets
	// go, and further than sheetFlick at more than sheetSpeed a second.
	sheetClose = 90
	sheetFlick = 24
	sheetSpeed = 500

	sheetPeek   = 8   // of the page stays in sight above the tallest sheet
	keyboardMin = 120 // the system's own bars are far less tall than its keyboard
)

// phoneDialog is where the dialog on top of a phone's page is, for NoteRoom.
type phoneDialog struct {
	panel   ui.Rect // as the last frame had it; empty for no dialog
	buttons float32 // where its bottom buttons begin; 0 for none
}

func phoneDialogOf(c *ui.Context) *phoneDialog {
	type key struct{}
	return ui.Local(c.Root(), key{}, func() phoneDialog { return phoneDialog{} })
}

type modalKey struct{}

type modalState struct {
	open    bool
	wasOpen bool
}

func modalStateOf(c *ui.Context) *modalState {
	return ui.Local(c.Root(), modalKey{}, func() modalState { return modalState{} })
}

func beginModalPass(c *ui.Context) {
	modalStateOf(c).open = false
}

// BackShortcut reports whether Android's system back key was pressed while
// active and no modal dialog or sheet is open in the current build pass.
// Unlike Context.Shortcut, it uses an overlay shortcut on the root so it stays
// armed on the exact frame a modal closes and predictive back does not drop
// straight to the launcher.
func BackShortcut(c *ui.Context, active bool) bool {
	if !active || modalStateOf(c).open {
		return false
	}
	return c.Root().OverlayShortcut(0, ui.KeyBack)
}

// NoteRoom returns the function that places a phone's notifications: given how
// far above the window's end they would end, room, and how high they are
// together, it returns how far they do. Over a dialog they go above it, or,
// where it is too tall for that, above its bottom buttons, which must take
// their taps. Call NoteRoom in every build, after the dialogs.
func NoteRoom(c *ui.Context) func(room, high float32) float32 {
	const gap = 12
	ms := modalStateOf(c)
	was := ms.wasOpen
	ms.wasOpen = ms.open
	if was && !ms.open {
		c.Invalidate()
	}
	at := phoneDialogOf(c)
	d := *at
	*at = phoneDialog{}
	_, window := c.Size()
	top, _, _, _ := c.SafeArea()
	return func(room, high float32) float32 {
		switch {
		case d.panel.H == 0, window-room <= d.panel.Y, window-room-high >= d.panel.Y+d.panel.H:
			return room
		case d.panel.Y-gap-high >= top:
			return window - d.panel.Y + gap
		case d.buttons > 0:
			return max(room, window-d.buttons+gap)
		}
		return room
	}
}

// dialogButtons tells NoteRoom that row holds the buttons at a dialog's end.
func dialogButtons(c *ui.Context, row ui.Element) ui.Element {
	phoneDialogOf(c).buttons = row.LayoutBounds().Y
	return row
}

// dialogDepth is how many dialogs what is being built is in.
func dialogDepth(c *ui.Context) *int {
	type key struct{}
	return ui.Local(c.Root(), key{}, func() int { return 0 })
}

// inDialog reports whether what is being built is in a dialog or a sheet.
func inDialog(c *ui.Context) bool { return *dialogDepth(c) > 0 }

// dialogFoot is how much of the window's end the dialog that is being built
// leaves free, for DialogArea; 0 outside dialogs.
func dialogFoot(c *ui.Context) *float32 {
	type key struct{}
	return ui.Local(c.Root(), key{}, func() float32 { return 0 })
}

// panelPress is the press on a dialog's panel. One that takes the focus from a
// field sends the keyboard away. If the panel took its room at once, what is
// pressed would move from under the finger, and the tap be lost.
type panelPress struct {
	on   bool
	foot float32 // what the dialog leaves free of the window's end
}

// keepFoot returns how much of the window's end a dialog of panel p leaves
// free: the system's bar or keyboard, bottom high, and while p is pressed no
// less than when that began.
func keepFoot(p ui.Element, bottom float32) float32 {
	press := ui.Local(p, "press", func() panelPress { return panelPress{} })
	p.ObserveInput(func(ev ui.InputEvent) {
		switch ev.Kind {
		case ui.InputPointerDown:
			press.on = true
		case ui.InputPointerUp:
			press.on = false
		}
	})
	// A finger that scrolls hovers no more, and its end is not observed.
	press.on = press.on && p.Hovered()
	if press.on {
		bottom = max(bottom, press.foot)
	}
	press.foot = bottom
	return bottom
}

// panelKey is the key of the dialog over a scrim.
type panelKey struct{ scrim uint64 }

// panel shows a dialog's panel over the page while *open: in the middle, or,
// sheet, at the bottom.
func panel(c *ui.Context, open *bool, sheet bool, fn func(panel ui.Element)) ui.Element {
	if !*open {
		return ui.Element{}
	}
	k, s := Tokens(c), Sizes(c)
	still := c.Preferences().ReduceMotion
	in, out := MotionDialogIn, MotionDialogOut
	if sheet {
		in, out = MotionSheetIn, MotionSheetOut
	}
	// The scrim is apart from what is over it, which moves. It is the first
	// thing built, and so takes the key the caller gave c, for both.
	var key panelKey
	ui.Overlay(c, func() {
		scrim := ui.Box(c)
		key.scrim = scrim.ID()
		scrim.Absolute().Left(0).Top(0).Right(0).Bottom(0).Background(k.Scrim).IgnoreInput(true).AccessHidden(true).
			Transition(ui.ElementTransition{Duration: in.Duration, ExitDuration: out.Duration, Position: true, Enter: &ui.Motion{}, Exit: &ui.Motion{}})
	})
	return ui.DialogBase(c.Key(key), open, func(back, p ui.Element) {
		defer func() {
			if *open {
				modalStateOf(c).open = true
			}
		}()
		depth := dialogDepth(c)
		*depth++
		defer func() { *depth-- }()
		*phoneDialogOf(c) = phoneDialog{panel: p.LayoutBounds()}
		move := ui.ElementTransition{
			Duration: in.Duration, Ease: ui.EaseOut, ExitDuration: out.Duration, Position: true,
			Enter: &ui.Motion{Scale: DialogScale}, Exit: &ui.Motion{Scale: DialogScale},
		}
		Elevate(c, p.Gap(12).Background(k.Card).TextColor(k.Text), ElevPopup)
		top, right, bottom, left := c.SafeArea()
		bottom = keepFoot(p, bottom)
		foot := dialogFoot(c)
		defer func(was float32) { *foot = was }(*foot)
		*foot = bottom
		w, h := DialogArea(c)
		if !sheet {
			back.Transition(move)
			p.Padding(dialogPad).Radius(s.Dialog).Margin(top, right, bottom, left).
				MaxWidth(max(w-2*dialogMargin, 0)).MaxHeight(max(h-2*dialogMargin, 0))
			fn(p)
			return
		}
		// It moves with the backdrop, which nothing shows: up by its pose, and
		// down as it exits. Of a sheet that closes in the build that a tap or
		// Escape changed, MyGo keeps the place of what exits alone, so that a
		// pose of p's own would be lost.
		move.Enter, move.Exit = nil, &ui.Motion{Y: p.LayoutBounds().H, Opacity: 1}
		if still {
			move.Enter, move.Exit = &ui.Motion{}, &ui.Motion{}
		}
		// Moved down it still takes the presses above the sheet.
		_, window := c.Size()
		back.Top(-window).Justify(ui.End).AlignItems(ui.Stretch).Transition(move)
		over := float32(0) // the keyboard, which the whole sheet stays above
		if bottom >= keyboardMin {
			over, bottom = bottom, 0
		}
		p.Padding(dialogPad, dialogPad+right, dialogPad+bottom, dialogPad+left).
			Radius(SheetRadius, SheetRadius, 0, 0).
			Margin(0, 0, over, 0).MaxHeight(max(h+bottom-sheetPeek, 0))
		m := ui.Local(p, "sheet", func() sheetMove { return sheetMove{} })
		m.held = false
		gone := ui.Local(c.Root(), key, func() sheetGone { return sheetGone{} })
		pose, by := ui.Pose{}, ui.Animation{Duration: in.Duration, Ease: ui.EaseOut}
		if m.released {
			by = ui.Snappy
		}
		entered, tall := true, p.LayoutBounds().H // 0 in its first frame
		switch {
		case still:
		case tall == 0 && !gone.since.IsZero() && c.Now().Sub(gone.since) < out.Duration:
			// Opened again on its way out: the backdrop turns around where it
			// is, and its pose goes on from what it was.
			pose.Y = gone.off
			c.Invalidate()
		case tall == 0:
			entered = false
			p.TranslatePercent(0, 100) // the pose has no height to go by yet
			c.Invalidate()
		case !m.entered:
			pose.Y = tall
			c.Invalidate()
		}
		// A frame may build the sheet more than once: what it shows counts.
		back.Draw(func(pt *ui.Painter, _ ui.Rect) {
			switch {
			case back.Valid():
				m.entered = entered
				gone.off, gone.since = back.Bounds().Y-back.LayoutBounds().Y, time.Time{}
			case gone.since.IsZero():
				gone.since = pt.Now() // this is its copy, leaving
			}
		})
		fn(p)
		if m.held {
			pose, by = ui.Pose{Y: m.off}, ui.Snappy
		}
		if entered {
			back.AnimatePose(pose, by) // there at once the first time
		}
	})
}

// sheetGone is what is left of a sheet that closes, for one that opens again
// before it is out of sight.
type sheetGone struct {
	off   float32   // how far down its pose had it
	since time.Time // when it began to go; zero while it is open
}

// sheetMove is how a sheet moves: up as it opens, and with the finger that
// pulls it.
type sheetMove struct {
	entered  bool // it is on its way up, or there
	pulled   bool
	released bool    // it was pulled before
	held     bool    // this build has it at off
	off      float32 // how far down
	past     bool    // past where it closes, which was felt
}

// pullSheet has sheet follow a finger that pulls head, its handle and title,
// down, and reports whether it was let go to close.
func pullSheet(c *ui.Context, sheet, head ui.Element) (closed bool) {
	m := ui.Local(sheet, "sheet", func() sheetMove { return sheetMove{} })
	if _, dy, held := head.Dragged(); held {
		if !m.pulled {
			if dy == 0 {
				return false
			}
			// From where it is, if it was moving.
			m.pulled, m.past = true, false
			m.off = sheet.Bounds().Y - sheet.LayoutBounds().Y
		}
		m.off = max(0, m.off+dy)
		if m.off > sheetClose && !m.past {
			m.past = true
			Haptic(HapticSelect)
		}
		c.DisableAnimations() // under the finger, not after it
		m.held = true
		return false
	}
	if !m.pulled {
		return false
	}
	m.pulled, m.released = false, true
	_, speed, ended := head.DragEnded()
	if ended && (m.off > sheetClose || m.off > sheetFlick && speed > sheetSpeed) {
		m.held = true // where the finger left it, to go on from there
		return true
	}
	return false
}

// barItem is what a sheet's title bar has at an end, w wide.
type barItem struct {
	w    float32
	draw func()
}

// sheetHead is the top of a phone's sheet: its handle and its title bar, by
// which it is pulled down. A title that has no room between start and end, as
// with large text, goes on a line of its own under them.
func sheetHead(c *ui.Context, title string, icon func(), start, end barItem) ui.Element {
	const gap = 8
	size, weight := TextStyle(c, TextDialog)
	need, _ := c.MeasureText(0, ui.Span{Text: title, Size: size, Weight: weight})
	if icon != nil {
		need += Sizes(c).Icon + gap
	}
	w, _ := DialogArea(c)
	w -= 2 * dialogPad
	inBar := need+1 <= w-start.w-end.w-2*gap

	head := ui.Column(c).Gap(6).Shrink(0).Margin(-dialogPad+8, 0, 0, 0)
	if !typingOf(c).composing { // else SubmitButton must get the focus
		head.KeepFocus()
	}
	return head.Children(func() {
		ui.Box(c).Size(36, 5).Radius(RadiusFull).Background(Tokens(c).Off).AlignSelf(ui.Center)
		side := func(j ui.Align, it barItem) {
			ui.Row(c).Grow(1).Basis(0).MinWidth(min(it.w, w)).Justify(j).AlignItems(ui.Center).Children(func() {
				if it.draw != nil {
					it.draw()
				}
			})
		}
		if inBar || start.w+end.w > 0 {
			bar := ui.Row(c).Gap(gap).MinHeight(TouchSize).AlignItems(ui.Center)
			if !inBar {
				bar.Wrap() // two long labels
			}
			bar.Children(func() {
				side(ui.Start, start)
				if inBar {
					dialogTitle(c, title, icon)
				}
				side(ui.End, end)
			})
		}
		if !inBar {
			dialogTitle(c, title, icon).Justify(ui.Center).TextAlign(ui.Center)
		}
	})
}

// AlertOptions are what a confirmation says.
type AlertOptions struct {
	Title string
	Body  string // what cannot be seen from the title: what comes of it
	OK    string // what it does, as 「重置」
	// Danger marks what cannot be undone.
	Danger bool
	Icon   func()
	// Cancel is 取消 unless set. With OnCancel it is the other of two
	// answers, and does not get the focus.
	Cancel   string
	OnCancel func()
}

// Alert asks for a confirmation in the middle of the window while *open, with
// the focus on 取消, and reports OK chosen. Pages ask through Env.Confirm.
func Alert(c *ui.Context, open *bool, o AlertOptions) (ok bool) {
	touch := FormOf(c) != FormDesktop
	width := float32(380)
	if FormOf(c) == FormPhone {
		width = 320
	}
	panel(c, open, false, func(p ui.Element) {
		p.Role(ui.RoleAlertDialog).Label(o.Title)
		w, _ := DialogArea(c)
		ui.Column(c).Width(max(0, min(width, w-dialogRoom))).Gap(8).MinHeight(0).Shrink(1).Children(func() {
			dialogTitle(c, o.Title, o.Icon)
			if o.Body != "" {
				dialogScroll(c).Children(func() {
					Text(c, TextBody, o.Body).TextColor(Tokens(c).Muted)
				})
			}
			dialogButtons(c, ui.Row(c)).Gap(8).Wrap().Justify(ui.End).Margin(12, 0, 0, 0).Shrink(0).Children(func() {
				label, kind := o.Cancel, Primary
				if label == "" {
					label = i18n.T("取消")
				}
				if o.Danger {
					kind = Danger
				}
				no := Button(c, Btn{Kind: Secondary, OnCard: true, Label: label})
				yes := Button(c, Btn{Kind: kind, Label: o.OK})
				if o.OnCancel == nil {
					no.AutoFocus()
				}
				if touch {
					no.Grow(1).Justify(ui.Center)
					yes.Grow(1).Justify(ui.Center)
				}
				if no.Clicked() {
					*open = false
					if o.OnCancel != nil {
						o.OnCancel()
					}
				}
				if yes.Clicked() {
					ok, *open = true, false
				}
			})
		})
	})
	return ok
}

func dialogTitle(c *ui.Context, title string, icon func()) ui.Element {
	return ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
		if icon != nil {
			ui.Box(c).Shrink(0).Children(icon)
		}
		Text(c, TextDialog, title).Shrink(1).Role(ui.RoleHeading).Level(1)
	})
}
