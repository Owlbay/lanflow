package view

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

const noteGap = 8 // between two notifications

// notePlace is how much room a notification has in a window.
type notePlace struct {
	width   float32 // of a card, and of a pill at most
	compact bool    // a card is one row high: there is little height
	lines   int     // of a compact card's explanation
}

// notePlaceOf has cards be one row high on a phone that lies on its side or has
// its keyboard up, and on a tablet that does both while a dialog shows: a higher
// one would be over what is typed there.
func (s *Shell) notePlaceOf(c *ui.Context, dialog bool) notePlace {
	z := env.Sizes(c)
	w, h := c.Size()
	if !env.PhoneUI || !s.env.Phone {
		return notePlace{width: z.NoteWidth, compact: env.PhoneUI && s.env.Touch && dialog && w > h && phoneKeyboard(c), lines: 2}
	}
	_, right, _, left := c.SafeArea()
	if w > h {
		// Centered in the whole screen: they stay where they are as the phone
		// is turned about.
		return notePlace{width: min(z.NoteWidth, w-2*max(left, right)-2*z.PagePad), compact: true, lines: 1}
	}
	return notePlace{width: w - left - right - 2*z.PagePad, compact: phoneKeyboard(c), lines: 2}
}

// toastView builds the window's notifications (shell_notes.go): in the bottom
// left corner of the page on a computer and a tablet, in line with what the
// page shows, and in the middle of a phone's screen above its bar of tabs,
// where the thumb reaches 撤销, or above the keyboard. On both but the computer
// they stay clear of the dialog that shows. Build it last: it is over
// everything else.
func (s *Shell) toastView(c *ui.Context) {
	q := &s.notes
	q.saidOn(s.noticePlace(), s.saidHere) // the page has drawn: it knows where it is
	phone, touch := env.PhoneUI && s.env.Phone, env.PhoneUI && s.env.Touch
	// Text being typed keeps ⌘Z for itself.
	if s.env.CanUndo() && !c.FocusTakesText() && c.Shortcut(ui.Cmd, ui.KeyZ) {
		s.env.UndoLast()
		env.Haptic(env.HapticLight)
	}
	dialog := env.DialogShows(c)
	q.count(c)
	q.under(touch && !phone && dialog)
	list, more := q.showing(touch && dialog)
	q.uncover(c, list)
	list = q.fits(c, list)
	q.putBack(list)
	place, room, z := s.notePlaceOf(c, dialog), env.NoteRoom(c), env.Sizes(c)
	var bar ui.Element // whose look the shadows leave alone
	if phone && !dialog {
		bar = c.Resolve(s.phoneBar)
	}
	ui.Overlay(c, func() {
		first := s.noteFocus(c, list)
		// Escape is also a phone's way back, which leads out of the page.
		if (!s.opts.Mobile || q.keys.held) && len(list) > 0 && !c.FocusTakesText() && c.Shortcut(0, ui.KeyEscape) {
			i := max(0, slices.IndexFunc(list, func(m *shownNote) bool { return m.id == q.keys.in }))
			s.dismiss(list[i])
			list = slices.Delete(list, i, i+1)
			c.Invalidate() // for the card under it
		}
		q.keys.in = 0

		box := ui.Column(c.Key("notes")).Absolute().Left(0).Top(0).Right(0).Bottom(0).PassThrough().Justify(ui.End).Gap(noteGap)
		hold, held := box.Hovered(), false // held: by the keyboard
		high := float32(-noteGap)          // of all of them
		wide := float32(0)                 // of the widest
		box.Children(func() {
			for i, m := range list {
				behind := 0
				if i == 0 && !m.pill() {
					behind = more
				}
				outer, root := s.noteBox(c, m, place, behind, bar)
				noteFocused(c, m, root, i == 0 && first)
				if root.FocusWithin() {
					q.keys.in = m.id
				}
				hold, held = hold || root.Pressed(), held || root.Focused() // which only F6 brings
				high += max(outer.LayoutBounds().H, z.NotePill) + noteGap
				if wide = max(wide, outer.LayoutBounds().W); !m.pill() {
					wide = place.width
				}
				s.noteTold(c, m)
			}
		})
		held = env.NoteKeyed(c) || held
		q.keys.held = held
		top, right, bottom, left := c.SafeArea()
		_, window := c.Size()
		if phone {
			if !phoneKeyboard(c) { // which covers the bar
				bottom += phoneBarHeight(bottom)
			}
			if w, h := c.Size(); w > h {
				left, right = 0, 0
			}
			bottom = room(bottom+z.NoteBottom, high, left, 0)
			if !dialog {
				bottom = env.NoteOver(c, bottom, high, left, 0)
			}
			box.AlignItems(ui.Center).Padding(0, right, bottom, left)
		} else {
			left = env.NavWidth(c) + z.PagePad
			bottom += z.NoteBottom
			if touch && dialog {
				bottom = room(bottom, high, left, wide)
			} else {
				bottom = env.NoteOver(c, bottom, high, left, wide)
			}
			box.AlignItems(ui.Start).Padding(0, z.PagePad, bottom, left)
		}
		if high > window-top-bottom {
			q.squeeze(c)
		}
		q.run(c, list, hold || held, c.WindowActive())
	})
}

// phoneBarHeight is how high the bar of tabs is above the system's, which is
// bottom high.
func phoneBarHeight(bottom float32) float32 {
	if env.Material() {
		return phoneTabHigh + 16
	}
	return phoneBarBottom + phoneBarHigh - bottom
}

// noteFocus has F6 bring the keyboard's focus to the top one of list, which it
// reports, and back to where it was. An element over the window, without a
// look, remembers that place: MyGo gives the focus back as such an element goes
// with the focus gone, be it to that element itself or with the notification
// that had it.
func (s *Shell) noteFocus(c *ui.Context, list []*shownNote) (first bool) {
	k := &s.notes.keys
	back := false
	if len(list) > 0 && c.Shortcut(0, ui.KeyF6) {
		if back = k.on && k.in != 0; !back {
			k.on, first = true, true
			k.mark++
		}
	}
	shows := slices.ContainsFunc(list, func(m *shownNote) bool { return m.id == k.in })
	if !k.on || !first && !shows { // or it went elsewhere, or its notification did
		k.on = false
		return first
	}
	mark := ui.Box(c.Key(noteMark(k.mark))).Absolute().Left(0).Top(0).Size(0, 0).PassThrough().AccessHidden(true)
	if back {
		mark.Focus()
		k.on = false
		c.Invalidate()
	}
	return first
}

// noteMark is the key of noteFocus's element.
type noteMark uint64

// noteFocused has root, m's, take the focus that F6 brings, and shows and says
// that it has it. The keyboard's Tab leads into it from there.
func noteFocused(c *ui.Context, m *shownNote, root ui.Element, now bool) {
	switch {
	case now:
		root.Focus()
	case root.Focused():
		root.Focusable()
	default:
		return // what it holds is read by itself
	}
	root.Label(m.words()).FocusRing(false)
	radius, front := env.Sizes(c).CardRadius, c.WindowActive()
	if m.pill() {
		radius = env.Sizes(c).NotePill / 2
	}
	root.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if front && root.Valid() && root.Focused() {
			radius := min(radius, r.H/2)
			p.FocusRing(r, [4]float32{radius, radius, radius, radius})
		}
	})
}

// words is what a screen reader says of m.
func (m *shownNote) words() string {
	said := []string{env.LevelWord(m.Level), m.Title}
	if m.Level == env.Deleted {
		said = said[1:]
	}
	if d := m.says(); d != "" {
		said = append(said, d)
	}
	return strings.Join(said, i18n.T("，"))
}

// says is m's explanation as it is now.
func (m *shownNote) says() string {
	if m.Says != nil {
		if now := m.Says(); now != "" {
			return now
		}
	}
	return m.Detail
}

// noteTold has a notification that has just come up read out and felt. What
// failed and what needs the user interrupts what is being read, as an alert
// (noteText); the rest waits for its end.
func (s *Shell) noteTold(c *ui.Context, m *shownNote) {
	m.seen = true
	if m.notice != nil && m.notice.Event == app.EvAgentAsks {
		s.sawAsk(m.notice.Subject)
	}
	if m.tell && !m.alert() {
		c.Announce(m.words())
	}
	if m.buzz && m.alert() {
		env.Haptic(env.HapticWarning)
	}
	m.tell, m.buzz = false, false
	if m.fresh {
		m.fresh = false
		c.Invalidate() // it knows how high it is, and whether its text is cut
	}
}

func (m *shownNote) alert() bool { return rank(m.Level) > 0 }
func (m *shownNote) pill() bool  { return m.Level == env.Deleted || isPill(m.Note) }

// noteBox builds a notification: outer is all of it, with the edge of the
// cards under it, of which there are behind, and root the notification itself.
func (s *Shell) noteBox(c *ui.Context, m *shownNote, place notePlace, behind int, bar ui.Element) (outer, root ui.Element) {
	z := env.Sizes(c)
	outer = ui.Column(c.Key(m.id)).Shrink(0).MaxWidth(place.width).PassThrough().
		Transition(ui.ElementTransition{
			Duration: env.MotionToast.Duration, Ease: env.MotionToast.Ease, ExitDuration: env.MotionToastOut.Duration, Position: true,
			Enter: &ui.Motion{Y: 16}, Exit: &ui.Motion{Y: 8},
		})
	if !m.pill() {
		outer.Width(place.width)
	}
	if behind > 0 {
		outer.Padding(env.NotePeek, 0, 0, 0)
	}
	outer.Children(func() {
		if behind > 0 {
			env.NoteBehind(c)
		}
		root = ui.Column(c.Key("note")).Role(ui.RoleGroup).FillWidth()
		if env.PhoneUI && s.env.Touch {
			s.swipeNote(c, root, m)
		}
		radius := z.CardRadius
		if m.pill() {
			radius = z.NotePill / 2
		}
		barRadius := float32(0)
		if !env.Material() {
			barRadius = phoneBarHigh / 2
		}
		env.NoteGround(c, root, radius, bar, barRadius, func() {
			// Another level under the same key, as what went on being done,
			// changes what the notification holds; the notification stays.
			face := ui.Column(c.Key(m.face)).FillWidth()
			if m.face > 0 {
				face.Transition(ui.ElementTransition{Duration: env.MotionNoteSwap.Duration, Colors: true, Enter: &ui.Motion{}})
			}
			face.Children(func() {
				if m.pill() {
					s.notePill(c, m, place)
				} else {
					s.noteCard(c, m, place, behind)
				}
			})
		})
	})
	return outer, root
}

func (s *Shell) notePill(c *ui.Context, m *shownNote, place notePlace) {
	z := env.Sizes(c)
	btn := s.noteButtons(c, m)
	row := ui.Row(c).AlignItems(ui.Center).Gap(env.NoteGap).MinHeight(z.NotePill).Padding(4, 20, 4, 6)
	if len(btn) > 0 {
		row.Padding(4, 4, 4, 6)
	}
	row.Children(func() {
		s.noteText(c, m, 2, 0) // one, where it has the room
		for _, b := range btn {
			env.NoteButton(c, b).Shrink(0)
		}
	})
}

func (s *Shell) noteCard(c *ui.Context, m *shownNote, place notePlace, behind int) {
	z := env.Sizes(c)
	btns := s.noteButtons(c, m)
	closer := func() {
		env.NoteCloser(c, func() {
			if !m.covered(c) {
				s.dismiss(m)
				c.Invalidate()
			}
		})
	}
	less := s.notes.fit.level
	if place.compact {
		s.noteLow(c, m, place, btns, closer)
		return
	}
	lines := 2
	if env.NoteStacks(c) {
		lines = 3
	}
	detail, tight := lines, tightFor{}
	if less > 0 {
		detail = 1
	}
	if env.PhoneUI && s.env.Phone { // no card is higher than half the screen, if one line will do
		if tight = tightOf(c); m.tight == tight {
			detail = 1
		}
	}
	card := ui.Column(c).Padding(z.NotePad).Gap(env.NoteActionGap).Children(func() {
		ui.Row(c).AlignItems(ui.Start).Gap(env.NoteGap).Children(func() {
			s.noteText(c, m, lines, detail)
			closer()
		})
		if len(btns) == 0 && behind == 0 {
			return
		}
		more := ""
		if behind > 0 {
			more = i18n.Tf("另有 %d 条", behind)
		}
		env.NoteButtons(c, place.width-2*z.NotePad, more, s.openMessages, btns...)
	})
	if tight.high > 0 && detail > 1 && card.LayoutBounds().H > tight.high/2 {
		m.tight = tight
		c.Invalidate()
	}
}

// noteLow is a card where there is little height: one row, with the main one
// of btns. Text so large that its title does not fit in there has the button
// in a row of its own.
func (s *Shell) noteLow(c *ui.Context, m *shownNote, place notePlace, btns []env.Btn, closer func()) {
	const padX, padY = 14, 10
	less, detail := s.notes.fit.level, place.lines
	if less > 0 {
		detail = 0
	}
	btns = btns[max(0, len(btns)-1):]
	at, scale := tightOf(c), env.TextScale(c)
	if len(btns) > 0 && (env.NoteStacks(c) || scale > 1 && m.split == at) {
		title := 2
		if less > 2 {
			title = 1
		}
		ui.Column(c).Gap(noteGap).Padding(padY, padX).Children(func() {
			ui.Row(c).AlignItems(ui.Start).Gap(env.NoteGap).Children(func() {
				s.noteText(c, m, title, detail)
				closer()
			})
			env.NoteButtons(c, place.width-2*padX, "", nil, btns...)
		})
		return
	}
	ui.Row(c).AlignItems(ui.Center).Gap(env.NoteGap).Padding(padY, padX).Children(func() {
		s.noteText(c, m, 1, detail)
		for _, b := range btns {
			env.NoteButton(c, b).Shrink(0)
		}
		closer()
	})
	if m.cutTitle && m.split != at {
		m.split = at
		c.Invalidate()
	}
}

// noteText is the icon and the texts of m, a title of so many lines at most
// and an explanation of so many.
func (s *Shell) noteText(c *ui.Context, m *shownNote, titleLines, detailLines int) {
	count := env.Countdown{Runs: func() bool { return s.notes.runs(m) }}
	switch {
	case m.Left != nil:
		count.Left, count.All = m.Left()
		if count.Runs = m.Runs; m.Runs == nil {
			count.Runs = func() bool { return true }
		}
	case m.Level == env.Deleted:
		count.Left, count.All = m.Timeout()-m.spent, m.Timeout()
	}
	row := ui.Row(c).AlignItems(ui.Start).Gap(env.NoteGap).Grow(1).Shrink(1).MinWidth(0)
	if m.alert() {
		row.Role(ui.RoleAlert)
	}
	if m.pill() || titleLines == 1 {
		row.AlignItems(ui.Center)
	}
	row.Children(func() {
		env.LevelBadge(c, m.Level, count)
		text := ui.Row(c).Grow(1).Shrink(1).MinWidth(0)
		if !m.pill() && titleLines > 1 {
			text.Margin(max(0, env.NoteTitleTop(c, env.LevelTileSize(c))), 0, 0, 0)
		}
		w := env.NoteWords{Title: m.Title, Count: m.count, TitleLines: titleLines, DetailLines: detailLines}
		if detailLines > 0 {
			w.Detail = m.says()
		}
		text.Children(func() {
			cut, cutTitle := env.NoteText(c, w)
			if m.cut != cut || m.cutTitle != cutTitle {
				m.cut, m.cutTitle = cut, cutTitle
				c.Invalidate() // for 「查看详情」
			}
		})
	})
}

// dismiss puts m away for the user, who has seen it. What needs them is still
// in 消息; the crash is not asked about again.
func (s *Shell) dismiss(m *shownNote) {
	s.notes.close(m)
	if m.notice != nil && m.notice.Event == app.EvCrashReport {
		s.forgetCrash()
	}
}

// noteButtons are m's buttons, the main one last: its own, and 「查看详情」 for
// what it does not show, in place of the lesser one when it has two.
func (s *Shell) noteButtons(c *ui.Context, m *shownNote) []env.Btn {
	btn := func(label string, do func()) env.Btn {
		return env.Btn{Kind: env.Secondary, OnCard: true, Label: label, OnClick: func() {
			if m.covered(c) {
				return
			}
			do()
			s.notes.close(m)
			c.Invalidate()
		}}
	}
	details := func() { s.showDetail(m.whole()) }
	var btns []env.Btn
	opens := false // a button of its own shows the details
	if m.Second != "" && m.OnSecond != nil {
		btns = append(btns, btn(m.Second, m.OnSecond))
	}
	if m.Action != "" {
		do := m.OnAction
		if do == nil {
			do = details
		}
		opens = m.OnAction == nil || m.Action == i18n.T("查看详情")
		btns = append(btns, btn(m.Action, do))
	}
	if !m.pill() && !opens && (m.cut || m.Raw != "" && m.Raw != m.Detail && len(btns) < 2) {
		more := btn(i18n.T("查看详情"), details)
		if len(btns) == 2 {
			btns[0] = more
		} else {
			btns = slices.Insert(btns, 0, more)
		}
	}
	return btns
}

// whole is all there is to read about m.
func (m *shownNote) whole() string {
	var lines []string
	if m.cutTitle || m.Detail == "" && m.Raw == "" {
		lines = append(lines, m.Title)
	}
	for _, l := range []string{m.Detail, m.Raw} {
		if l != "" && !slices.Contains(lines, l) {
			lines = append(lines, l)
		}
	}
	return strings.Join(lines, "\n")
}

// swipeDismiss is how far a notification is swiped before letting go puts it
// away.
const swipeDismiss = 40

// swipeNote has a finger drag root, m's, to the side or down, from its buttons
// as well, which a drag does not click. Let go past swipeDismiss it goes; short
// of it, or as the system takes the finger, back to its place.
func (s *Shell) swipeNote(c *ui.Context, root ui.Element, m *shownNote) {
	abs := func(v float32) float32 { return max(v, -v) }
	if !root.Pressed() && !m.gone {
		m.way = 0
	}
	const far = 4096 // than any window is wide
	root.Draggable(&m.off, ui.DraggableOptions{
		Axis: m.way, Bounds: &ui.Rect{X: -far, W: 2 * far, H: far}, Rigid: true, Animation: env.MotionToastOut,
		Snap: func(ui.Point) ui.Point {
			// Not PressCanceled: MyGo has no word of it for a finger.
			if _, _, up := root.DragEnded(); up && max(abs(m.off.X), m.off.Y) > swipeDismiss {
				m.gone = true
				return m.off // it fades where it was let go
			}
			return ui.Point{}
		},
	})
	root.DragOffset() // NoteGround draws anew as it moves
	if m.way == 0 && m.off != (ui.Point{}) && root.Dragging() {
		m.way = ui.Vertical // and stays so until the finger lets go
		if abs(m.off.X) > abs(m.off.Y) {
			m.way = ui.Horizontal
		}
	}
	if m.gone {
		s.dismiss(m)
		c.Invalidate()
	}
}
