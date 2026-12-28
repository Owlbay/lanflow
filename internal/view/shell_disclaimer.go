// The disclaimer of the first run: until the user agrees to it, it is all the
// window shows, on every form. Nothing under it is built, so that whatever else
// a first run has to say (the welcome screen) comes after it.

package view

import (
	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/applogo"
	"lanflow/internal/view/disclaimer"
	"lanflow/internal/view/env"
)

// consentGate is the state of the disclaimer; UI thread only.
type consentGate struct {
	due  bool // the user has not agreed to this version of it yet
	read bool // the checkbox
	busy bool // the answer is being saved
	err  string
	text ui.ScrollState
	more bool    // there is more of the text further down
	pill float32 // how high the button telling so is laid out
	quit func()  // leaves Lanflow; tests set another
}

const (
	disclaimerWidth = 640 // the card of a computer or a tablet
	disclaimerTop   = 48  // the room for the window's buttons

	disclaimerFade = 72 // of the text's end, under 向下滚动查看其余内容, or more
	disclaimerLift = 8  // of that button over the text's end
	disclaimerFoot = 16 // the least there is under a phone's button
)

// disclaimerView draws the disclaimer in place of the window's content: all of
// a phone's screen, and a card in the middle of a larger one. What it asks for
// stays at its bottom. Notices and toasts stay queued until it is gone;
// confirmations show, as quitting may ask one.
func (s *Shell) disclaimerView(c *ui.Context) {
	s.runPending()
	k, z, g := env.Tokens(c), env.Sizes(c), &s.gate
	phone := s.form == env.FormPhone
	desktop := s.form == env.FormDesktop

	root := ui.Column(c.Key("disclaimer")).Fill().AlignItems(ui.Center).Background(k.Bg)
	if !phone {
		root.Justify(ui.Center).Padding(z.PagePad)
		if desktop {
			root.Padding(disclaimerTop, z.PagePad, z.PagePad, z.PagePad)
		}
	}
	root.Children(func() {
		if phone {
			ui.Column(c).FillWidth().Grow(1).Basis(0).MinHeight(0).Children(func() {
				s.disclaimerText(c, k.Bg)
				s.disclaimerBottom(c)
			})
			return
		}
		env.Card(c).FillWidth().MaxWidth(disclaimerWidth).Shrink(1).MinHeight(0).Clip().Children(func() {
			s.disclaimerText(c, k.Card)
			s.disclaimerBottom(c)
		})
	})
	if desktop { // there is no header to drag the window by
		ui.Box(c).Absolute().Left(0).Top(0).Right(0).Height(disclaimerTop).DragWindow()
	}
	s.confirmDialog(c)
	s.leaveDialog(c)
	if more := g.text.Y < g.text.MaxY-1; more != g.more { // known once laid out
		g.more = more
		c.Invalidate()
	}
}

// disclaimerSides is what the card, or a phone's screen, keeps free at the
// sides of what is in it.
func (s *Shell) disclaimerSides(c *ui.Context) float32 {
	if s.form == env.FormPhone {
		return env.Sizes(c).CardPadWide
	}
	return env.Sizes(c).PagePad + 4
}

// disclaimerText is the part that scrolls: the app's icon beside the title,
// and the text. While it goes on below, it fades into ground there, under
// disclaimerMore.
func (s *Shell) disclaimerText(c *ui.Context, ground ui.Color) {
	z, g := env.Sizes(c), &s.gate
	phone, desktop := s.form == env.FormPhone, s.form == env.FormDesktop
	side := s.disclaimerSides(c)

	area := ui.Column(c).Shrink(1).MinHeight(0)
	if phone {
		area.Grow(1).Basis(0)
	}
	area.Children(func() {
		text := ui.Scroll(c.Key("text")).TrackScroll(&g.text).Shrink(1).MinHeight(0)
		switch {
		case phone:
			text.Grow(1).Padding(16, side, 24, side)
		case desktop:
			text.Padding(24, side, 14, side)
		default:
			text.Padding(side, side, 20, side)
		}
		text.Children(func() {
			ui.Column(c).Gap(12).Shrink(0).Children(func() {
				icon := float32(44)
				if desktop {
					icon = 36
				}
				ui.Row(c).Gap(14).AlignItems(ui.Center).Shrink(0).Children(func() {
					ui.Image(c, applogo.Image(applogo.Chosen(), c.Theme().Dark)).Size(icon, icon).Shrink(0).AccessHidden(true)
					title := i18n.T("免责声明")
					size, weight := env.TextStyle(c, env.TextTitle)
					w, _ := c.Size()
					room := min(w, disclaimerWidth) - 2*side - icon - 14
					if !phone {
						room = min(w-2*z.PagePad, disclaimerWidth) - 2*side - icon - 14
					}
					env.Text(c, env.TextTitle, title).FontSize(env.FitText(c, size, weight, room, title)).
						Shrink(1).MinWidth(0).Role(ui.RoleHeading).Level(1)
				})
				env.Text(c, env.TextBody, i18n.T("使用 Lanflow 前请先阅读。如果不同意，请不要使用。")).LineHeight(disclaimer.LineHeight(c))
				disclaimer.Text(c)
			})
			if g.more { // the end of a section can look like the end of it all
				s.disclaimerMore(c, &text, ground)
			}
		})
	})
}

// disclaimerMore is the button over the end of what shows of the text, which
// scrolls a page. It is inside the scrolling text, held at its bottom, for a
// wheel or a finger on it to scroll the text as anywhere else; it takes no room
// in it.
func (s *Shell) disclaimerMore(c *ui.Context, text *ui.Element, ground ui.Color) {
	k, z, g := env.Tokens(c), env.Sizes(c), &s.gate
	desktop := s.form == env.FormDesktop
	high, pad := float32(env.TouchSize), float32(18)
	if desktop {
		high, pad = z.Control, 14
	}
	// Large text puts the button on two lines: what fades goes with it.
	fade := max(disclaimerFade, g.pill+disclaimerLift)
	// The box has no height, what is in it goes up from the view's bottom.
	ui.Box(c.Key("more")).Sticky().Bottom(0).Height(0).Shrink(0).Children(func() {
		ui.Box(c).Absolute().Left(0).Top(-fade).Right(0).Height(fade).IgnoreInput(true).
			LinearGradient(ui.LinearGradient{From: ground.Alpha(0), To: ground, Angle: 180})
		// Out of the flow it is in the middle only with a width of its own.
		words := i18n.T("向下滚动查看其余内容")
		size, weight := env.TextStyle(c, env.TextSegment)
		wide, _ := c.MeasureText(0, ui.Span{Text: words, Size: size, Weight: weight})
		w, _ := c.Size()
		if !desktop {
			w = min(w, disclaimerWidth+2*z.PagePad)
		}
		more := ui.ButtonBase(c.Key("button")).Absolute().Left(0).Right(0).Bottom(disclaimerLift).Margin(0, ui.Auto).
			Width(min(wide+pad+6+z.IconInline+2*pad, w-2*s.disclaimerSides(c))).MinHeight(high).Padding(4, pad).Gap(6).Justify(ui.Center).Radius(env.RadiusFull).Background(k.Float).
			FocusRingOffset(2).Cursor(ui.CursorPointer).KeepFocus()
		env.Elevate(c, more, env.ElevPopup)
		more.Children(func() {
			env.Text(c, env.TextSegment, words).Shrink(1).MinWidth(0)
			ui.Box(c).TextColor(k.Muted).Shrink(0).Rotate(90).Children(func() { s.env.Kit.Icon(c, "chevron", z.IconInline) })
		})
		if h := more.LayoutBounds().H; h > 0 && h != g.pill {
			g.pill = h
			c.Invalidate()
		}
		if more.Clicked() {
			// A line of what showed above what fades shows again.
			body, _ := env.TextStyle(c, env.TextBody)
			line := body * disclaimer.LineHeight(c)
			page := text.LayoutBounds().H - fade - line
			g.text.ScrollTo(g.text.X, g.text.Y+max(page, line), ui.Smooth)
		}
	})
}

// disclaimerBottom is what stays at the bottom: the checkbox and the buttons,
// side by side, or one above the other on a phone held upright and where the
// text is large, and over the buttons why the answer could not be saved.
func (s *Shell) disclaimerBottom(c *ui.Context) {
	k, z, g := env.Tokens(c), env.Sizes(c), &s.gate
	phone, desktop := s.form == env.FormPhone, s.form == env.FormDesktop
	side := s.disclaimerSides(c)
	w, h := c.Size()
	upright := phone && h >= w
	stacked := upright || env.TextScale(c) >= 1.5

	foot := ui.Column(c).Gap(6).Shrink(0)
	switch {
	case phone:
		_, _, safe, _ := c.SafeArea() // the window's content ends above it
		foot.Padding(10, side, max(disclaimerFoot-safe, 0), side)
	case desktop:
		foot.Padding(10, side, 20, side)
	default:
		foot.Padding(10, side, z.PagePad, side)
	}
	more := g.more
	foot.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if more {
			p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: 1}, k.Hair, 0)
		}
	})
	why := func() {
		if g.err != "" {
			env.ErrorText(c, g.err).Shrink(0)
		}
	}
	buttons := func() {
		// The system ends a phone's apps, they cannot quit.
		if !s.opts.Mobile {
			env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("不同意并退出"), Disabled: g.busy, OnClick: g.quit}).Shrink(0)
		}
		yes := env.DialogButton(env.Button(c, env.Btn{Kind: env.Primary, Label: i18n.T("同意并继续"), Busy: g.busy, Disabled: g.busy || !g.read, OnClick: s.acceptDisclaimer}), s.env.Touch).Shrink(0)
		if upright {
			yes.Justify(ui.Center)
		}
	}
	foot.Children(func() {
		switch {
		case upright:
			s.disclaimerCheck(c)
			why()
			buttons()
		case stacked:
			s.disclaimerCheck(c)
			why()
			ui.Row(c).Gap(8).Justify(ui.End).AlignItems(ui.Center).Shrink(0).Children(buttons)
		default:
			why()
			ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
				s.disclaimerCheck(c).Grow(1).Shrink(1).MinWidth(0)
				buttons()
			})
		}
	})
}

// disclaimerCheck is the checkbox, all of its row to press, with a box larger
// than a checkbox's for a finger.
func (s *Shell) disclaimerCheck(c *ui.Context) ui.Element {
	k, g := env.Tokens(c), &s.gate
	box, high := float32(24), float32(env.TouchSize)
	if s.form == env.FormDesktop {
		box, high = 18, env.Sizes(c).Control
	}
	on := g.read
	row := ui.CheckboxBase(c.Key("read"), &g.read).Row().Gap(10).MinHeight(high).AlignItems(ui.Center).MaxWidthPercent(100)
	row.Children(func() {
		mark := ui.Row(c).Size(box, box).Shrink(0).Center().Radius(box / 3).TextColor(k.OnAccent)
		if on {
			mark.Background(k.Accent).Children(func() { s.env.Kit.Icon(c, "check", box*2/3) })
		} else {
			mark.Border(1.5, k.Muted)
		}
		env.Text(c, env.TextBody, i18n.T("我已阅读并理解以上内容")).Shrink(1).MinWidth(0)
	})
	return row
}

// acceptDisclaimer remembers that the user agreed, then lets them in. When
// that cannot be saved it stays, and says why.
func (s *Shell) acceptDisclaimer() {
	g := &s.gate
	if g.busy || !g.read {
		return
	}
	g.busy, g.err = true, ""
	s.runThen(func() error {
		return s.api.UpdateUIState(func(u *model.UIState) { u.DisclaimerAccepted = model.DisclaimerVersion })
	}, func(err error) {
		g.busy = false
		if err != nil {
			g.err = err.Error()
			return
		}
		g.due = false
		if s.gated.Swap(false) {
			s.tellFront()
		}
	})
}
