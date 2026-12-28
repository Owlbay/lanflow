package env

// What dialogs are shown in (specs/ui-redesign §5): a panel in the middle of
// a computer's or a tablet's window, a sheet at the bottom of a phone's, and
// a confirmation in the middle everywhere.

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
)

const (
	modalPad  = 20 // around what a Modal holds
	sheetFoot = 16 // free under a sheet's content, where the system's bar takes less

	// A sheet pulled further down than sheetClose goes as the finger lets
	// go, and further than sheetFlick at more than sheetSpeed a second.
	sheetClose = 90
	sheetFlick = 24
	sheetSpeed = 500

	sheetPeek   = 8   // of the page stays in sight above the tallest sheet
	keyboardMin = 120 // the system's own bars are far less tall than its keyboard
)

// motionSheetBack brings a sheet back that was not pulled far enough.
var motionSheetBack = ui.Animation{Duration: 280 * time.Millisecond, Ease: ui.EaseOut}

// phoneDialog is where the dialog on top of the page is, for NoteRoom.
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
//
// The back gesture that began beside a menu has closed that as the finger
// landed: it closes no dialog, and goes nowhere, on top.
func BackShortcut(c *ui.Context, active bool) bool {
	if p := floatPressOf(c); p.gesture && FormOf(c) != FormDesktop {
		// Escape comes first, for what is open: it is taken above that.
		ui.Overlay(c, func() {
			on := ui.Box(c.Key("back gesture")).Absolute().Width(0).Height(0).AccessHidden(true)
			escape, back := on.OverlayShortcut(0, ui.KeyEscape), on.OverlayShortcut(0, ui.KeyBack)
			if escape || back || on.PressedOutside() { // or it was given up
				p.gesture = false
				c.Invalidate()
			}
		})
		return false
	}
	if !active || modalStateOf(c).open {
		return false
	}
	return c.Root().OverlayShortcut(0, ui.KeyBack)
}

// NoteRoom returns the function that places a phone's and a tablet's
// notifications: given how far above the window's end they would end, room, how
// high they are together, where they start, left, and how wide they are, 0 for in
// the middle of a phone, it returns how far they do. Over a dialog they go above
// it, or, where it is too tall for that, above its bottom buttons, which must
// take their taps. Call NoteRoom in every build, after the dialogs.
func NoteRoom(c *ui.Context) func(room, high, left, wide float32) float32 {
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
	return func(room, high, left, wide float32) float32 {
		switch {
		case wide > 0 && (d.panel.X >= left+wide || d.panel.X+d.panel.W <= left):
			return room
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

// panelInset is what a dialog's content keeps free at its panel's edges, for
// the system's bars: of a phone's sheet alone.
type panelInset struct {
	left, right, bottom float32
	keyboard            bool // the sheet is above the keyboard
}

// panelCover darkens a dialog's panel under another over it. The scrim of the
// first has darkened the page: a second over it all would twice.
type panelCover struct {
	on    bool
	going glide
	from  float32
	to    float32
}

// paint draws it over r.
func (v *panelCover) paint(p *ui.Painter, r ui.Rect, radii [4]float32, col ui.Color, still bool) {
	to := float32(0)
	if v.on {
		to = 1
	}
	now := v.from + (v.to-v.from)*v.along(p)
	if to != v.to {
		v.from, v.to, v.going = now, to, glide{start: p.Now()}
		if still {
			v.going = glide{}
		}
		now = v.from + (v.to-v.from)*v.along(p)
	}
	if now > 0 {
		p.FillRadii(r, radii, col.Alpha(now))
	}
}

func (v *panelCover) along(p *ui.Painter) float32 {
	return v.going.paint(p, MotionDialogIn)
}

// lastPanel is the panel of the dialog built last.
func lastPanel(c *ui.Context) *ui.Element {
	type key struct{}
	return ui.Local(c.Root(), key{}, func() ui.Element { return ui.Element{} })
}

func coverOf(p ui.Element) *panelCover {
	return ui.Local(p, "cover", func() panelCover { return panelCover{} })
}

// panel shows a dialog's panel over the page while *open: in the middle, or,
// sheet, at the bottom. fn gives it its size, its padding and its content.
func panel(c *ui.Context, open *bool, sheet bool, fn func(back, panel ui.Element, in panelInset)) ui.Element {
	if !*open {
		return ui.Element{}
	}
	k, s := Tokens(c), Sizes(c)
	still := c.Preferences().ReduceMotion
	in, out := MotionDialogIn, MotionDialogOut
	if sheet {
		in, out = MotionSheetIn, MotionSheetOut
	}
	under := *lastPanel(c)
	over := under.Valid() // built in this very pass, so that it shows too
	if over {
		coverOf(under).on = true
	}
	// The scrim is apart from what is over it, which moves. It is the first
	// thing built, and so takes the key the caller gave c, for both.
	var key panelKey
	ui.Overlay(c, func() {
		scrim := ui.Box(c)
		key.scrim = scrim.ID()
		scrim.Absolute().Left(0).Top(0).Right(0).Bottom(0).IgnoreInput(true).AccessHidden(true).
			Transition(ui.ElementTransition{Duration: in.Duration, ExitDuration: out.Duration, Position: true, Enter: &ui.Motion{}, Exit: &ui.Motion{}})
		if !over {
			scrim.Background(k.Scrim)
		}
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
		*lastPanel(c) = p
		cover := coverOf(p)
		cover.on = false // unless another dialog is built over it
		move := ui.ElementTransition{
			Duration: in.Duration, Ease: ui.EaseOut, ExitDuration: out.Duration, Position: true,
			Enter: &ui.Motion{Scale: DialogScale}, Exit: &ui.Motion{Scale: DialogScale},
		}
		Elevate(c, p.Background(k.Float).TextColor(k.Text), ElevPopup)
		top, right, bottom, left := c.SafeArea()
		bottom = keepFoot(p, bottom)
		foot := dialogFoot(c)
		defer func(was float32) { *foot = was }(*foot)
		*foot = bottom
		w, h := DialogArea(c)
		if !sheet {
			back.Transition(move)
			p.Radius(s.Dialog).Margin(top, right, bottom, left).
				MaxWidth(max(w-2*sideMargin(c), 0)).MaxHeight(max(h-2*marginY(c, h), 0))
			p.DrawOver(func(pt *ui.Painter, r ui.Rect) {
				cover.paint(pt, r, [4]float32{s.Dialog, s.Dialog, s.Dialog, s.Dialog}, k.Scrim, still)
			})
			fn(back, p, panelInset{})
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
		p.Radius(SheetRadius, SheetRadius, 0, 0).Margin(0, 0, over, 0).MaxHeight(max(h+bottom-sheetPeek, 0))
		inset := panelInset{left: left, right: right, bottom: bottom, keyboard: over > 0}
		if onSide(c) { // in the middle, clear of a notch
			inset.left, inset.right = 0, 0
			p.Width(sheetWidth(c)).AlignSelf(ui.Center)
		}
		p.DrawOver(func(pt *ui.Painter, r ui.Rect) {
			cover.paint(pt, r, [4]float32{SheetRadius, SheetRadius, 0, 0}, k.Scrim, still)
		})
		m := ui.Local(p, "sheet", func() sheetMove { return sheetMove{} })
		m.held = false
		gone := ui.Local(c.Root(), key, func() sheetGone { return sheetGone{} })
		pose, by := ui.Pose{}, ui.Animation{Duration: in.Duration, Ease: ui.EaseOut}
		if m.released {
			by = motionSheetBack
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
		fn(back, p, inset)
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

// sheetWidth is how wide a phone's sheet is: as the window, or on its side as
// a form is elsewhere.
func sheetWidth(c *ui.Context) float32 {
	w, _ := c.Size()
	if onSide(c) {
		area, _ := DialogArea(c)
		return min(DialogFormWidth, area)
	}
	return w
}

// sideMargin is the room at the sides of a dialog in the middle.
func sideMargin(c *ui.Context) float32 {
	if FormOf(c) == FormPhone {
		return phoneMargin
	}
	return dialogMargin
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

// AlertOptions are what a confirmation says.
type AlertOptions struct {
	Title string
	// Name, when set, is what Title has at %s: whole where the title then has
	// two lines at most, or scrolls with the body; else cut in its middle,
	// and whole above Body.
	Name string
	Body string // what cannot be seen from the title: what comes of it
	OK   string // what it does, as 「重置」
	// Danger marks what cannot be undone.
	Danger bool
	// Cancel is 取消 unless set. With OnCancel it is the other of two
	// answers, and OK gets the focus: Enter is the button that stands out.
	Cancel   string
	OnCancel func()
}

// settleTime is how long a confirmation shows before it takes an answer but
// 取消, and another layer of a dialog before it takes a click: the second of two
// quick clicks was not meant for it.
const settleTime = 400 * time.Millisecond

// Alert asks for a confirmation in the middle of the window while *open, with
// the focus on 取消 (but see OnCancel), and reports OK chosen. One that follows another at the same
// place needs a key of its own, else it takes over its focus. Pages ask through
// Env.Confirm.
func Alert(c *ui.Context, open *bool, o AlertOptions) (ok bool) {
	panel(c, open, false, func(_, p ui.Element, _ panelInset) {
		s := Sizes(c)
		p.Role(ui.RoleAlertDialog)
		since := ui.Local(p, "since", func() time.Time { return c.Now() })
		soon := c.Now().Sub(*since) < settleTime
		w, _ := DialogArea(c)
		width := float32(DialogConfirmWidth)
		switch {
		case onSide(c):
			width = DialogFormWidth
		case FormOf(c) == FormPhone && stacks(c):
			width = w
		case FormOf(c) == FormPhone:
			width = PhoneConfirmWidth
		}
		if w > 0 {
			width = min(width, max(w-2*sideMargin(c), 0))
		}
		p.Width(width)
		// A long title in large text would push the buttons out: it scrolls too.
		whole := stacks(c) || lowOnSide(c)
		title, body, parted := o.Title, o.Body, ""
		if o.Name != "" {
			full := Shown(o.Name)
			name := full
			if !whole {
				size, weight := TextStyle(c, TextDialog)
				_, line := c.MeasureText(0, ui.Span{Text: fmt.Sprintf(o.Title, "A"), Size: size, Weight: weight})
				fits := func(n string) bool {
					_, h := c.MeasureText(width-2*s.DialogPad-2, ui.Span{Text: fmt.Sprintf(o.Title, n), Size: size, Weight: weight})
					return h < 2.5*line
				}
				// A name of parts, as com.example.app, is one word, which takes a
				// line of its own though it may not need one.
				if parts := strings.ReplaceAll(name, ".", ".\u200b"); parts != name && !fits(name) && fits(parts) {
					parted = fmt.Sprintf(o.Title, parts)
				} else {
					name = CutMiddle(name, fits)
				}
			}
			title = fmt.Sprintf(o.Title, name)
			if name != full {
				body = full + "\n" + body
			}
		}
		p.Label(title)
		f := &dialogFrame{}
		f.within(c, func() {
			gap := float32(DialogTitleGap)
			if FormOf(c) == FormDesktop {
				gap = NoteTitleGap
			}
			top := gap
			if whole {
				top = s.DialogPadTop
			} else {
				dialogHead(c, f, headOptions{title: title, parted: parted, tight: true})
			}
			if whole || body != "" {
				dialogScroll(c).Gap(gap).Padding(top, s.DialogPad, dialogEdge, s.DialogPad).Children(func() {
					if whole {
						Text(c, TextDialog, title).Role(ui.RoleHeading).Level(1).Shrink(0)
					}
					if body != "" {
						Text(c, TextBody, body).TextColor(Tokens(c).Muted).Shrink(0)
					}
				})
			}
			label, kind := o.Cancel, Primary
			if label == "" {
				label = i18n.T("取消")
			}
			if o.Danger {
				kind = Danger
			}
			dialogBottom(c, f, footOptions{
				no: alertButton(c, Btn{Kind: Secondary, OnCard: true, Label: label}, func(el ui.Element) {
					if o.OnCancel == nil {
						el.AutoFocus()
					}
					if !early(el, soon && o.OnCancel != nil) && el.Clicked() {
						*open = false
						if o.OnCancel != nil {
							o.OnCancel()
						}
					}
				}),
				yes: alertButton(c, Btn{Kind: kind, Label: o.OK}, func(el ui.Element) {
					if o.OnCancel != nil {
						el.AutoFocus()
					}
					if soon {
						el.KeepFocus() // else Enter would be its answer after such a click
					}
					if !early(el, soon) && el.Clicked() {
						ok, *open = true, false
					}
				}),
				room: width - 2*s.DialogPad, bottom: s.DialogPad,
			})
		})
	})
	return ok
}

// alertButton is one of a confirmation's buttons. A phone's have less at their
// sides: two of them fit in more languages.
func alertButton(c *ui.Context, b Btn, then func(ui.Element)) footButton {
	w, phone := buttonWidth(c, b), FormOf(c) == FormPhone
	if phone {
		w -= 2 * (Sizes(c).ButtonPad - alertButtonPad)
	}
	return footButton{w, func() ui.Element {
		el := Button(c.Key(b.Kind), b)
		if phone {
			el.PaddingX(alertButtonPad)
		}
		then(el)
		return el
	}}
}
