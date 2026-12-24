package view

import (
	"slices"
	"strconv"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// Toast types beyond mygo's "error": what the icon of a toast tells.
const (
	toastSuccess = "success"
	toastInfo    = "info"
)

// toastWidth is the widest a toast gets on a computer and a tablet; the page
// bounds it too.
const toastWidth = 480

const (
	toastGap = 8  // between two of them
	toastPad = 12 // above and below a toast's button, together
)

// noteLook is what a toast needs beyond ui.Toast (its Data): how many times
// the notification came while showing.
type noteLook struct{ count int }

// toastTitle is the toast's line, with ×N once the same notification came
// again while it showed (env.Note.Key).
func toastTitle(tt ui.Toast) string {
	if l, ok := tt.Data.(noteLook); ok && l.count > 1 {
		return tt.Title + " ×" + strconv.Itoa(l.count)
	}
	return tt.Title
}

// toastView builds the window's toasts (docs/notifications.md), dark in both
// appearances: in the bottom left corner of the page on a computer, at the
// bottom center on a tablet, and across a phone's screen above its bar of
// tabs, where the thumb reaches 撤销, or above the dialog that shows; with
// the phone on its side, as wide as the page's content and the bar.
func (s *Shell) toastView(c *ui.Context) {
	phone := env.PhoneUI && s.env.Phone
	touch := env.PhoneUI && s.env.Touch
	// Text being typed keeps ⌘Z for itself.
	if s.env.CanUndo() && !c.FocusTakesText() && c.Shortcut(ui.Cmd, ui.KeyZ) {
		s.env.UndoLast()
	}
	place := env.NoteRoom(c)
	var shown []ui.Toast
	ui.ToastViewportBase(c, func(viewport ui.Element, toasts []ui.Toast) {
		shown = slices.Clone(toasts)
		_, right, bottom, left := c.SafeArea()
		viewport.Justify(ui.End).Gap(toastGap)
		high := float32(-toastGap) // of all of them
		for _, tt := range toasts {
			box := s.toastBox(c, tt, touch)
			if !phone {
				box.MaxWidth(toastWidth)
			}
			h := box.LayoutBounds().H
			if phone && h == 0 { // new
				h = env.Sizes(c).Control + toastPad
				c.Invalidate()
			}
			high += h + toastGap
		}
		switch {
		case phone:
			if bottom <= 120 { // or the keyboard is up, and covers the bar
				bottom += phoneBarHeight(bottom)
			}
			side := float32(12)
			if w, h := c.Size(); w > h {
				side = env.Sizes(c).PagePad
			}
			viewport.AlignItems(ui.Stretch).Padding(0, side+right, place(bottom+12, high), side+left)
		case touch:
			viewport.AlignItems(ui.Center).Padding(0, 24, bottom+24, 24)
		default:
			// The one place pages keep free: the top of every page is its
			// header and the controls toasts mostly answer, the map's
			// controls are at its top right, the tables' last columns at the
			// bottom right, 「回到底部」 at the bottom center of 日志.
			viewport.AlignItems(ui.Start).Padding(0, 24, 20, SidebarWidth+24)
		}
	})
	s.closeToasts(c, shown)
}

// phoneBarHeight is how high the bar of tabs is above the system's, which is
// bottom high.
func phoneBarHeight(bottom float32) float32 {
	if env.Material() {
		return phoneTabHigh + 16
	}
	return phoneBarBottom + phoneBarHigh - bottom
}

// closeToasts closes the notifications of deletions that are over, and those
// newer toasts pushed out of sight, whose deletions are then final.
func (s *Shell) closeToasts(c *ui.Context, shown []ui.Toast) {
	for id, over := range s.undoToasts {
		if !over() && slices.ContainsFunc(shown, func(tt ui.Toast) bool { return tt.ID == id }) {
			continue
		}
		c.CloseToast(id)
	}
}

// toastIcon is the icon and its color for a toast's type.
func toastIcon(k *env.TokenSet, typ string) (string, ui.Color) {
	switch typ {
	case "error":
		return "warn", k.Bad
	case toastInfo:
		return "info", k.OnToast
	}
	return "check", k.Ok
}

func (s *Shell) toastBox(c *ui.Context, tt ui.Toast, touch bool) ui.Element {
	k, z := env.Tokens(c), env.Sizes(c)
	p := ui.ToastBase(c, tt)
	box := env.Elevate(c, p.Root, env.ElevPopup).Row().AlignItems(ui.Center).Gap(10).Padding(6, 6, 6, 14).
		Radius(z.NodeRadius).MinHeight(z.Control + toastPad).Background(k.Toast).TextColor(k.OnToast).
		Transition(ui.ElementTransition{
			Duration: env.MotionToast.Duration, Ease: ui.EaseOut, Position: true,
			Enter: &ui.Motion{Y: 16}, Exit: &ui.Motion{Y: 8},
		})
	if touch {
		// No close button: there is no pointer to aim at one.
		x, y := s.swipeToast(c, p.Root, tt.ID, env.Material())
		box.Translate(x, y)
	}
	return box.Children(func() {
		icon, col := toastIcon(k, tt.Type)
		ui.Box(c).TextColor(col).Shrink(0).Children(func() { s.env.Kit.Icon(c, icon, z.Icon) })
		ui.Column(c).Shrink(1).Grow(1).MinWidth(0).Gap(2).Padding(4, 8, 4, 0).Children(func() {
			level := env.TextBody
			if tt.Description != "" {
				level = env.TextBodyStrong
			}
			env.Text(c, level, toastTitle(tt))
			if tt.Description != "" {
				env.Text(c, env.TextCaption, tt.Description)
			}
		})
		if tt.Action != "" {
			b := p.ActionButton().MinHeight(z.Control).Padding(4, 14).Radius(env.RadiusFull).Shrink(0)
			toastFace(b, k)
			b.Children(func() { env.Text(c, env.TextControl, tt.Action) })
		}
		if !touch {
			x := p.CloseButton().Label(i18n.T("关闭")).Size(z.Control, z.Control).Radius(env.RadiusFull).Shrink(0)
			toastFace(x, k)
			x.Children(func() { s.env.Kit.Icon(c, "close", 12) })
		}
	})
}

// toastFace is the look of a toast's button: a light veil under the pointer.
func toastFace(b ui.Element, k *env.TokenSet) {
	b.Cursor(ui.CursorPointer).Center()
	switch {
	case b.Pressed():
		b.Background(k.OnToast.Alpha(env.FadeToastPress))
	case b.Hovered():
		b.Background(k.OnToast.Alpha(env.FadeToastHover))
	}
}

// swipeDismiss is how far a toast is swiped before letting go puts it away.
const swipeDismiss = 40

// swipeToast follows a finger dragging the toast root along one axis (side
// to side, or up and down) and returns how far it is moved. Let go past
// swipeDismiss it closes the toast; short of it the toast goes back.
func (s *Shell) swipeToast(c *ui.Context, root ui.Element, id string, sideways bool) (x, y float32) {
	if s.toastSwipe == nil {
		s.toastSwipe = map[string]float32{}
	}
	off := s.toastSwipe[id]
	if dx, dy, ok := root.Dragged(); ok {
		if sideways {
			off += dx
		} else {
			off += dy
		}
		s.toastSwipe[id] = off
	} else if off != 0 && !root.Pressed() {
		delete(s.toastSwipe, id)
		if off >= swipeDismiss || off <= -swipeDismiss {
			c.CloseToast(id)
		} else {
			off = 0
		}
	}
	if sideways {
		return off, 0
	}
	return 0, off
}
