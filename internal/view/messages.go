// 消息 (specs/notifications/spec.md §6): what the service told while the user
// was not looking. A computer and a tablet have it in a panel at the bell
// beside the search, a phone as a page that 更多 pushes.

package view

import (
	"log"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
	"lanflow/internal/view/settings"
)

// phoneMsgsPage is 消息 on a phone, which is no env.Page: the name is the key
// of its scroll state and its container.
const phoneMsgsPage env.Page = "phone-messages"

const (
	// The panel is at most this high, and stays this far from the window's
	// edges.
	panelHigh       = 600
	panelHighTablet = 640
	panelEdge       = 12

	ignoreWidth = 96  // 忽略, which a row swiped to the left leaves in sight
	unreadDot   = 7   // the dot of what is unread
	largeText   = 1.5 // from this scale on, the time and the buttons go under the text
)

// messageView is the state of 消息. UI thread.
type messageView struct {
	open bool // the panel shows
	page bool // the page shows, on a phone: over 更多's list (phoneHub)

	list app.Messages // as of the last TopicMessages
	// fresh are those that came unread since 消息 was opened. Showing them
	// makes them read, and their dots stay until it closes.
	fresh   map[uint64]bool
	through uint64 // up to where ReadMessages was called since then
	swiped  uint64 // the row whose 忽略 is in sight; 0 for none
	// edge is how far the page was pulled from the screen's edge, and side
	// from beyond the page's own, where a phone on its side has its camera.
	edge, side ui.Point
	aside      float32 // how far side is on its way

	// from is what a phone's page took the place of, for the panel it turns
	// into on a wider window.
	from struct {
		page env.Page
		hub  bool
	}

	// The keyboard's focus in the panel, for as its row goes (keepFocus).
	rows  []uint64 // what is pending, as last built
	at    uint64   // the row with the focus, 0 for none
	next  uint64   // the row to have it
	menu  uint64   // the row whose menu it was in as 忽略 was chosen there
	reset bool     // the panel is to have it
}

// clearing is a 清除 that can still be taken back: 最近 up to through is left
// out, and goes once that is over (env.Undoable).
type clearing struct {
	key     string
	through uint64
	counts  map[uint64]int // how often what was there had happened, by Message.ID
	back    atomic.Bool    // it was taken back, or an earlier one was
}

// left is what of recent is not cleared: what came since, and of what happened
// again only that.
func (x *clearing) left(recent []app.Message) (out []app.Message) {
	for _, m := range recent {
		if m.Seq <= x.through {
			continue
		}
		if n := x.counts[m.ID]; n > 0 && m.Until() == app.UntilNever { // the others go on, and count from their start
			m.Count = max(1, m.Count-n)
		}
		out = append(out, m)
	}
	return out
}

// messages is what 消息 has, read again only once it changed.
func (s *Shell) messages() app.Messages {
	if s.msgsDirty.Swap(false) {
		s.msgs.list = s.api.Messages()
		if through := s.readFailed.Swap(0); through > 0 {
			s.readMessages(through) // once more, now that the service has news
		}
	}
	m := s.msgs.list
	s.clears = slices.DeleteFunc(s.clears, func(x *clearing) bool { return !s.env.Undoing(x.key) })
	for _, x := range slices.Backward(s.clears) {
		if !x.back.Load() {
			m.Recent = x.left(m.Recent)
			break // the latest goes the furthest
		}
	}
	return m
}

// seeMessages is messages for what shows them, which makes them read.
func (s *Shell) seeMessages() app.Messages {
	m, v := s.messages(), &s.msgs
	s.notes.listed(m)
	unread := false
	for _, list := range [][]app.Message{m.Pending, m.Recent} {
		for _, x := range list {
			if x.Read {
				continue
			}
			unread = true
			if v.fresh == nil {
				v.fresh = map[uint64]bool{}
			}
			v.fresh[x.ID] = true
		}
	}
	if unread && m.Through > v.through {
		v.through = m.Through
		s.readMessages(m.Through)
	}
	return m
}

// readMessages marks the messages up to through as read. What fails is tried
// again as the service has news, as when it is connected again, whether 消息
// is still open or not, but not for what came since.
func (s *Shell) readMessages(through uint64) {
	s.env.Go(func() {
		err := s.api.ReadMessages(through)
		if err == nil {
			return
		}
		log.Printf("lanflow: read messages: %v", err)
		for {
			old := s.readFailed.Load()
			if old >= through || s.readFailed.CompareAndSwap(old, through) {
				return
			}
		}
	})
}

// OpenMessages opens 消息: the panel, or on a phone the page. UI thread.
func (s *Shell) OpenMessages() {
	from := s.msgs.from
	if !s.msgs.page {
		from.page, from.hub = s.page, s.phoneHub
	}
	s.closeMessages()
	if env.PhoneUI && s.env.Phone {
		s.phoneShowHub()
		s.msgs.page, s.msgs.from = true, from
	} else {
		s.msgs.open = true
	}
	s.Redraw()
}

func (s *Shell) closeMessages() {
	s.msgs = messageView{list: s.msgs.list}
}

// messagesShown reports whether 消息 is in sight, where what comes shows
// without a card.
func (s *Shell) messagesShown() bool { return s.msgs.open || s.msgs.page }

// moveMessages keeps 消息 open as a phone's layout turns into a tablet's, or
// back: a page in the one, a panel in the other, over the same page.
func (s *Shell) moveMessages() {
	if phone := env.PhoneUI && s.env.Phone; phone && s.msgs.open || !phone && s.msgs.page {
		v := s.msgs
		if v.page { // the page it lay over
			s.page, s.phoneHub = v.from.page, v.from.hub
			s.shown.Store(s.page)
		}
		s.OpenMessages()
		s.msgs.fresh, s.msgs.through = v.fresh, v.through
	}
}

// pendingText says how many messages wait for the user, "" for none.
func pendingText(m app.Messages) string {
	if n := len(m.Pending); n > 0 {
		return i18n.Tn(n, "%d 条待处理", n)
	}
	return ""
}

// bellButton opens the panel. On its corner is how many messages wait for the
// user or, with none, a dot while there is something new.
func (s *Shell) bellButton(c *ui.Context) {
	k, m, v := env.Tokens(c), s.messages(), &s.msgs
	n, note := len(m.Pending), pendingText(m)
	unread := n == 0 && m.UnreadRecent()
	if unread {
		note = i18n.T("未读")
	}
	ui.Row(c.Key("sb:bell")).Shrink(0).Children(func() {
		btn := env.Button(c.Key("btn"), env.Btn{Kind: env.Plain, Icon: "bell", IconOnly: true, Label: i18n.T("消息|页"), OnClick: func() {
			if v.open {
				s.closeMessages()
			} else {
				s.OpenMessages()
			}
		}}).Description(note).Expanded(v.open)
		if v.open {
			btn.Background(k.Track)
		}
		control := env.Sizes(c).Control
		switch {
		case n > 0:
			label := strconv.Itoa(n)
			if n > 99 {
				label = "99+"
			}
			// The page's color around it sets it apart from the bell.
			ui.Row(c).Absolute().Top(-4).Left(control/2 + 2).Padding(2).Radius(env.RadiusFull).Background(k.Bg).IgnoreInput(true).AccessHidden(true).Children(func() {
				env.Num(c, env.TextCode, label).MinWidth(16).PaddingX(4).TextAlign(ui.Center).Radius(env.RadiusFull).
					Background(k.BadFill).TextColor(k.OnDanger).NoWrap()
			})
		case unread:
			ui.Row(c).Absolute().Top(control/2 - 12).Left(control/2 + 2).Padding(2).Radius(env.RadiusFull).Background(k.Bg).IgnoreInput(true).AccessHidden(true).Children(func() {
				ui.Box(c).Size(unreadDot, unreadDot).Radius(env.RadiusFull).Background(k.Accent)
			})
		}
		was := v.open
		ui.PopoverBase(c, btn, &v.open, func(p ui.Element) { s.messagePanel(c, btn, p) })
		if was && !v.open {
			s.closeMessages()
		}
	})
}

// messagePanel is the panel p at the bell.
func (s *Shell) messagePanel(c *ui.Context, bell, p ui.Element) {
	k, z := env.Tokens(c), env.Sizes(c)
	m := s.seeMessages()
	w, h := c.Size()
	_, right, bottom, left := c.SafeArea()
	w = min(z.PanelWidth, w-left-right-2*panelEdge)
	high := float32(panelHigh)
	if s.form == env.FormTablet {
		high = panelHighTablet
	}
	at := bell.LayoutBounds()
	high = min(high, h-bottom-panelEdge-at.Y-at.H-8)
	env.Elevate(c, p.Column().Width(w).MaxHeight(high).Clip().Radius(z.CardRadius).Background(k.Float).TextColor(k.Text), env.ElevPopup).
		MarginTop(8).AttachEdgeMargin(panelEdge).AttachedOrigin().
		Role(ui.RoleDialog).Label(i18n.T("消息|页")).TabStop(false).FocusRing(false).AutoFocus().
		Transition(ui.ElementTransition{
			Duration: env.MotionMenu.Duration, Ease: ui.EaseOut, Position: true,
			Enter: &ui.Motion{Scale: env.MenuScale}, Exit: &ui.Motion{Scale: env.MenuScale},
		})
	s.keepFocus(c, p, m.Pending)
	ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(8).Padding(8, 8, 4, z.CardPad).Children(func() {
		env.OneLine(c, env.Text(c, env.TextSection, i18n.T("消息|页"))).Grow(1).Shrink(1).MinWidth(0).Role(ui.RoleHeading).Level(1)
		env.Button(c.Key("clear"), env.Btn{Kind: env.Plain, Label: i18n.T("清除"), Disabled: len(m.Recent) == 0, OnClick: s.clearMessages})
	})
	look := messageLook{pad: z.CardPad, ground: k.Float, hair: k.FloatHair, button: k.FloatTrack}
	look.room = w - 2*look.pad - z.LevelTile - env.NoteGap
	list := ui.Scroll(c.Key("list")).Shrink(1).MinHeight(0)
	list.Children(func() {
		ui.Column(c).Shrink(0).FillWidth().PaddingBottom(8).Children(func() {
			if len(m.Pending)+len(m.Recent) == 0 {
				ui.Column(c).Padding(40, 0).Children(func() { s.env.Kit.Empty(c, "bell", i18n.T("没有消息"), "", nil) })
				return
			}
			part := func(title string, rows []app.Message, pending bool) {
				if len(rows) == 0 {
					return
				}
				env.Text(c, env.TextCaption, title).TextColor(k.Muted).Padding(8, z.CardPad, 4, z.CardPad).Role(ui.RoleHeading).Level(2)
				for i, x := range rows {
					s.messageRow(c, x, pending, i == 0, look)
				}
			}
			part(i18n.T("待处理"), m.Pending, true)
			part(i18n.T("最近"), m.Recent, false)
		})
	})
}

// keepFocus keeps the keyboard's focus in the panel p as what has it goes: a
// row that was ignored or is resolved leaves it to the one after it, or else
// the one before.
func (s *Shell) keepFocus(c *ui.Context, p ui.Element, pending []app.Message) {
	v := &s.msgs
	ids := make([]uint64, len(pending))
	for i, m := range pending {
		ids[i] = m.ID
	}
	within := p.FocusWithin()
	if v.at != 0 && !slices.Contains(ids, v.at) && (within || v.at == v.menu || !c.Root().FocusWithin()) {
		i := slices.Index(v.rows, v.at)
		near := slices.Clone(v.rows[:i])
		slices.Reverse(near)
		for _, id := range append(slices.Clone(v.rows[i+1:]), near...) {
			if slices.Contains(ids, id) && !s.opts.Mobile { // whose rows do not take it
				v.next = id
				break
			}
		}
		v.reset = v.next == 0
	}
	if v.at != 0 && (within || !slices.Contains(ids, v.at)) {
		v.at, v.menu = 0, 0 // the row says so if it still has it
	}
	if v.rows = ids; v.reset {
		v.reset = false
		p.Focus()
	}
}

// phoneMessages is the page of a phone.
func (s *Shell) phoneMessages(c *ui.Context) {
	k, z := env.Tokens(c), env.Sizes(c)
	m := s.seeMessages()
	w, _ := c.Size()
	_, right, _, left := c.SafeArea()
	look := messageLook{pad: z.CardPad, ground: k.Card, hair: k.Hair, button: k.Track}
	look.room = w - left - right - 2*z.PagePad - 2*look.pad - z.LevelTile - env.NoteGap
	sc := s.env.Scroll(c, phoneMsgsPage).Fill()
	high := sc.LayoutBounds().H - env.BarRoom(c) // what shows of it above the bar
	sc.Children(func() {
		ui.Column(c).Shrink(0).FillWidth().MinHeight(max(0, high)).Children(func() {
			page := ui.Column(c).FillWidth().Gap(z.CardGap).Padding(0, z.PagePad, 12, z.PagePad)
			page.Children(func() { s.phoneMessageList(c, m, look) })
			if env.Material() { // whose system has a gesture of its own
				return
			}
			// In what scrolls, and as long, so that a finger there scrolls it too.
			edge := pullStrip(c, "edge", &s.msgs.edge, w)
			page.Translate(max(edge.DragOffset().X, s.msgs.aside), 0)
			if s.msgs.edge.X >= w && !edge.Dragging() {
				s.phoneBack()
			}
		})
	})
}

// phoneMessageList is what the page of a phone has.
func (s *Shell) phoneMessageList(c *ui.Context, m app.Messages, look messageLook) {
	k := env.Tokens(c)
	if len(m.Pending)+len(m.Recent) == 0 {
		ui.Column(c).Padding(64, 0).Children(func() { s.env.Kit.Empty(c, "bell", i18n.T("没有消息"), "", nil) })
		return
	}
	part := func(title string, rows []app.Message, pending bool) {
		if len(rows) == 0 {
			return
		}
		ui.Row(c).MinHeight(env.TouchSize).Padding(0, 4).Gap(12).AlignItems(ui.Center).Margin(0, 0, -8, 0).Children(func() {
			env.Text(c, env.TextSection, title).Grow(1).Role(ui.RoleHeading).Level(2)
			if !pending {
				env.Button(c.Key("clear"), env.Btn{Kind: env.Plain, Label: i18n.T("清除"), OnClick: s.clearMessages}).
					MinWidth(env.TouchSize).PaddingX(4).TextColor(k.AccentText)
			}
		})
		env.Card(c).Clip().Children(func() {
			for i, x := range rows {
				s.messageRow(c, x, pending, i == 0, look)
			}
		})
	}
	part(i18n.T("待处理"), m.Pending, true)
	part(i18n.T("最近"), m.Recent, false)
}

// messagesSide has a finger pull the page aside from the left edge of the
// screen where that is not the page's own: with the phone on its side.
func (s *Shell) messagesSide(c *ui.Context) {
	w, _ := c.Size()
	_, _, _, left := c.SafeArea()
	s.msgs.aside = 0
	if left <= 0 || env.Material() {
		return
	}
	side := pullStrip(c, "side", &s.msgs.side, w).Left(-left).Width(left)
	s.msgs.aside = side.DragOffset().X
	if s.msgs.side.X >= w && !side.Dragging() {
		s.phoneBack()
	}
}

// pullStrip is the left edge of what it is in, from which a finger pulls the
// page aside. What goes over a third of w, the window's width, goes all the
// way, which goes back.
func pullStrip(c *ui.Context, key string, by *ui.Point, w float32) ui.Element {
	return ui.Box(c.Key(key)).Absolute().Left(0).Top(0).Bottom(0).Width(env.Sizes(c).PagePad).AccessHidden(true).
		Draggable(by, ui.DraggableOptions{
			Axis: ui.Horizontal, Bounds: &ui.Rect{W: w}, Rigid: true,
			Snap: func(p ui.Point) ui.Point {
				if p.X > w/3 {
					return ui.Point{X: w}
				}
				return ui.Point{}
			},
		})
}

// messageLook is how messageRow looks where it lies.
type messageLook struct {
	pad, room            float32 // at the row's sides, and what is left for its text
	ground, hair, button ui.Color
}

// messageRow is a message: with its buttons, and 忽略, while it is pending.
func (s *Shell) messageRow(c *ui.Context, m app.Message, pending, first bool, look messageLook) {
	k, z, v := env.Tokens(c), env.Sizes(c), &s.msgs
	if pending && m.Event == app.EvAgentAsks {
		s.sawAsk(m.Subject)
	}
	type swipe struct {
		off   ui.Point
		shown float32 // where the row was drawn last
	}
	box := ui.Column(c.Key(strconv.FormatUint(m.ID, 10))).Shrink(0).Clip()
	sw := ui.Local(box, "swipe", func() swipe { return swipe{} })
	box.Children(func() {
		touch := pending && s.opts.Mobile
		if touch && sw.shown < 0 {
			s.ignoreButton(c, m.ID)
		}
		row := ui.Row(c.Key("row")).AlignItems(ui.Start).Gap(env.NoteGap).Padding(12, look.pad).Role(ui.RoleGroup).Label(s.messageSays(m))
		row.Draw(func(p *ui.Painter, r ui.Rect) {
			if !first {
				from := look.pad + z.LevelTile + env.NoteGap
				p.Fill(ui.Rect{X: r.X + from, Y: r.Y, W: r.W - from, H: 1}, look.hair, 0)
			}
		})
		if touch {
			if v.swiped != m.ID {
				sw.off = ui.Point{} // one at a time
			}
			row.Background(look.ground).Draggable(&sw.off, ui.DraggableOptions{
				Axis: ui.Horizontal, Bounds: &ui.Rect{X: -ignoreWidth, W: ignoreWidth},
				Snap: ui.Nearest(ui.Point{}, ui.Point{X: -ignoreWidth}),
			})
			if row.Dragging() {
				v.swiped = m.ID
			}
			was := sw.shown < 0
			if sw.shown = row.DragOffset().X; was != (sw.shown < 0) {
				c.Invalidate() // for the button
			}
		}
		if pending {
			if !s.opts.Mobile {
				row.Focusable().FocusRingOffset(-2) // for the keyboard to reach its menu
			}
			if v.next == m.ID {
				v.next = 0
				row.Focus()
			}
			if row.FocusWithin() {
				v.at = m.ID
			}
			env.ContextMenu(c, row, func(menu *ui.Menu) {
				if env.Item(menu, i18n.T("忽略")).Chosen() {
					v.menu = v.at
					s.ignoreMessage(m.ID)
				}
			})
		}
		row.Children(func() {
			messageTile(c, m.Notice, look)
			size, weight := env.TextStyle(c, env.TextBodyStrong)
			_, line := c.MeasureText(0, ui.Span{Text: "X", Size: size, Weight: weight})
			text := ui.Column(c).Grow(1).Shrink(1).Basis(0).MinWidth(0).Gap(env.NoteTitleGap)
			text.PaddingTop(max(0, (z.LevelTile-line)/2)) // the first line is level with the icon
			text.Children(func() {
				large := env.TextScale(c) >= largeText
				ui.Row(c).Gap(8).AlignItems(ui.Baseline).Children(func() {
					spans := []ui.Span{{Text: env.Shown(m.Title)}}
					if m.Count > 1 {
						_, plain := env.TextStyle(c, env.TextBody)
						spans = append(spans, ui.Span{Text: " ×" + strconv.Itoa(m.Count), Weight: plain, Color: k.Muted})
					}
					ui.RichText(c, spans...).FontSize(size).FontWeight(weight).Grow(1).Shrink(1).Basis(0).MinWidth(0)
					if !large {
						s.messageTime(c, m)
					}
				})
				if large {
					s.messageTime(c, m)
				}
				if m.Detail != "" {
					env.Text(c, env.TextCaption, m.Detail).TextColor(k.Muted)
				}
				if pending {
					s.messageButtons(c, m.Notice, look)
				}
			})
		})
	})
}

// messageTime is when m was, after the dot of one that is new.
func (s *Shell) messageTime(c *ui.Context, m app.Message) {
	k := env.Tokens(c)
	when := ui.Row(c).Shrink(0)
	when.Children(func() {
		if s.isNew(m) {
			// Out of the row's flow, whose baseline is to be the text's.
			when.PaddingLeft(16)
			ui.Row(c).Absolute().Left(0).Top(0).Bottom(0).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(unreadDot, unreadDot).Radius(env.RadiusFull).Background(k.Accent).Role(ui.RoleImage).Label(i18n.T("未读"))
			})
		}
		env.Num(c, env.TextCaption, messageWhen(m.At, time.Now())).TextColor(k.Muted).NoWrap()
	})
}

// messageWhen words t as of now: the time of today's and yesterday's, the
// date of what is older.
func messageWhen(t, now time.Time) string {
	t, now = t.Local(), now.Local()
	day := func(d time.Time) string { return d.Format(time.DateOnly) }
	switch {
	case day(t) == day(now):
		return t.Format("15:04")
	case day(t) == day(now.AddDate(0, 0, -1)):
		return i18n.Tf("昨天 %s", t.Format("15:04"))
	case t.Year() == now.Year():
		return t.Format(i18n.T("1月2日"))
	}
	return env.FmtDate(t)
}

// messageSays is what a screen reader calls the row of m.
func (s *Shell) messageSays(m app.Message) string {
	var said []string
	add := func(text string) {
		if text != "" {
			said = append(said, text)
		}
	}
	_, _, level := messageLevel(m.Notice)
	add(level)
	if m.Count > 1 {
		add(m.Title + " ×" + strconv.Itoa(m.Count))
	} else {
		add(m.Title)
	}
	add(m.Detail)
	if s.isNew(m) {
		add(i18n.T("未读"))
	}
	return strings.Join(said, i18n.T("，|句中"))
}

// isNew reports whether m has its dot.
func (s *Shell) isNew(m app.Message) bool { return !m.Read || s.msgs.fresh[m.ID] }

// messageLevel is how the level of n looks, and what it is called where that
// says more than being there does.
func messageLevel(n app.Notice) (shape, kind, said string) {
	switch n.Level {
	case app.NoticeAttention, app.NoticeDecide:
		return "todo", "orange", env.LevelWord(env.Todo)
	case app.NoticeFailed:
		return "fail", "red", i18n.T("失败")
	case app.NoticeRecord:
		// Only kept: without a color. What can be tried again went wrong.
		switch {
		case slices.Contains(n.Actions[:], app.ActRetry):
			return "fail", "red", i18n.T("失败")
		case n.Until() != app.UntilNever: // it still goes on
			return "info", "gray", ""
		}
		return "done", "gray", ""
	}
	return "info", "accent", ""
}

// messageTile is the icon of n's level on its round ground.
func messageTile(c *ui.Context, n app.Notice, look messageLook) {
	z := env.Sizes(c)
	shape, kind, _ := messageLevel(n)
	tone := env.ToneOf(c, kind)
	if kind == "gray" {
		tone.Soft = look.button // Track, that of gray, is the panel's color in the dark
	}
	// The row's name says it.
	tile := ui.Row(c).Center().Size(z.LevelTile, z.LevelTile).Shrink(0).Radius(env.RadiusFull).Background(tone.Soft).TextColor(tone.Text).AccessHidden(true)
	tile.Children(func() {
		ui.Icon(c, env.LevelSVG(shape, z.LevelIcon, false)).Size(z.LevelIcon, z.LevelIcon)
	})
}

// messageButtons are the buttons of n, the main one last: on the right, or,
// with large text or too little room, one above the other from the main one.
func (s *Shell) messageButtons(c *ui.Context, n app.Notice, look messageLook) {
	type button struct {
		act   app.NoticeAction
		label string
		do    func()
	}
	var buttons []button
	for _, a := range n.Actions {
		b := button{act: a, label: n.Label(a)}
		if a == app.ActDetails {
			if text := noticeText(n); text != "" {
				b.do = func() { s.showDetail(n.Title, text) }
			}
		} else {
			b.do = s.noticeAction(n, a)
		}
		if b.do != nil && b.label != "" {
			buttons = append(buttons, b)
		}
	}
	if len(buttons) == 0 {
		return
	}
	z := env.Sizes(c)
	size, weight := env.TextStyle(c, env.TextControl)
	large, wide := env.TextScale(c) >= largeText, float32(-8)
	for _, b := range buttons {
		w, _ := c.MeasureText(0, ui.Span{Text: b.label, Size: size, Weight: weight})
		wide += w + 2*z.ButtonPad + 8
	}
	row := ui.Row(c).Gap(8).Justify(ui.End).AlignItems(ui.Center)
	if large || wide > look.room {
		row.Column().Justify(ui.Start).AlignItems(ui.Stretch)
		slices.Reverse(buttons)
	}
	row.MarginTop(env.NoteActionGap - env.NoteTitleGap).Children(func() {
		for _, b := range buttons {
			el := env.Button(c.Key(string(b.act)), env.Btn{Kind: env.Secondary, OnCard: true, Label: b.label, OnClick: func() {
				if messageLeaves(b.act) {
					s.msgs.open = false
				}
				b.do()
			}}).Background(look.button)
			if large {
				el.MinHeight(56)
			}
		}
	})
}

// messageLeaves reports whether a takes the user elsewhere, which closes the
// panel; the others run where they are, and their message goes once it is so.
func messageLeaves(a app.NoticeAction) bool {
	switch a {
	case app.ActOpen, app.ActDetails, app.ActViewLogs, app.ActTailscale, app.ActReinstall, app.ActReveal, app.ActRemoveCert:
		return true
	}
	return false
}

// ignoreButton is what a row swiped to the left leaves in sight: it lies under
// the row, which has its buttons there again as soon as it moves back.
func (s *Shell) ignoreButton(c *ui.Context, id uint64) {
	k := env.Tokens(c)
	size, weight := env.TextStyle(c, env.TextControl)
	label := i18n.T("忽略")
	ui.ButtonBase(c.Key("ignore")).Absolute().Top(0).Right(0).Bottom(0).Width(ignoreWidth).ZIndex(-1).Center().
		Background(k.Nav).Label(label).FocusRingOffset(-2).
		OnClick(func() { s.ignoreMessage(id) }).
		Children(func() {
			env.Text(c, env.TextControl, label).FontSize(env.FitText(c, size, weight, ignoreWidth-16, label)).SingleLine().
				TextColor(k.Bg) // design-ok: on Nav, a text's color, the ground is the one that reads
		})
}

func (s *Shell) ignoreMessage(id uint64) {
	s.msgs.swiped = 0
	s.env.Try(i18n.T("没能忽略这条消息"), func() error { return s.api.IgnoreMessage(id) }, nil)
}

// clearMessages empties 最近, with 撤销 (env.Undoable): the service drops what
// there is now once the notification goes, and what comes meanwhile stays.
func (s *Shell) clearMessages() {
	m := s.messages()
	if len(m.Recent) == 0 {
		return
	}
	s.msgs.reset = s.msgs.open // the button goes, and the focus with it
	x := &clearing{key: "messages:" + strconv.FormatUint(m.Through, 10), through: m.Through, counts: map[uint64]int{}}
	for _, m := range s.msgs.list.Recent {
		x.counts[m.ID] = m.Count
	}
	s.clears = append(s.clears, x)
	s.env.Undoable(env.Undo{Key: x.key, Title: i18n.T("已清除"),
		Revert: func() {
			// Those after it, which reach over it, are over as well.
			for _, y := range s.clears {
				if y.through >= x.through {
					y.back.Store(true)
				}
			}
		},
		Commit: func() error {
			if x.back.Load() {
				return nil
			}
			defer s.msgsDirty.Store(true) // before the page goes by the list again
			return s.api.ClearMessages(x.through)
		},
	})
}

// ---- the window opens ----

// missedNotice picks the card the window opens with: of what holds, what asks
// the most of the user, and of those the latest. The others are in 消息, not
// one card after another. missed are the notices that came while the window
// was not there; first says that it opens anew, when what is pending from
// before counts too. ok is false for none.
func (s *Shell) missedNotice(missed []app.Notice, first bool) (best app.Notice, ok bool) {
	from := slices.Clone(missed)
	if first {
		for _, m := range s.messages().Pending {
			from = append(from, m.Notice)
		}
	}
	for _, n := range from {
		switch {
		case n.Resolved || n.Event == app.EvRecovery: // it has a dialog of its own (dialogs)
			continue
		case n.Event == app.EvAgentAsks: // askCards
			continue
		case n.Form != app.FormCard && n.Form != app.FormDialog || n.Record == app.RecordNone: // it shows beside (openWith)
			continue
		case n.Level == app.NoticeNews && n.Until() == app.UntilNever:
			continue // over, and kept
		case s.saidHere(n):
			continue
		}
		if a, b := noticeRank(n), noticeRank(best); !ok || a > b || a == b && !n.At.Before(best.At) {
			best, ok = n, true
		}
	}
	best.Form = app.FormCard // no dialog for what was asked for some time ago
	return best, ok
}

// noticeRank orders notices by what they ask of the user.
func noticeRank(n app.Notice) int {
	switch n.Level {
	case app.NoticeDecide:
		return 3
	case app.NoticeFailed, app.NoticeAttention:
		return 2
	case app.NoticeNews:
		return 1
	}
	return 0
}

// noticePlace is the page shown as the notices name it, NoPlace for one that
// says none of them.
func (s *Shell) noticePlace() app.NoticePlace {
	if env.PhoneUI && s.env.Phone && s.phoneHub {
		return app.NoPlace
	}
	switch s.page {
	case env.Overview:
		return app.PlaceOverview
	case env.Logs:
		return app.PlaceLogs
	case env.Proxies:
		return app.PlaceProxies
	case env.Subs:
		return app.PlaceSubs
	case env.Capture:
		return app.PlaceCapture
	case env.Settings:
		if p, ok := s.pageIfCreated(env.Settings).(*settings.Page); ok {
			switch p.Tab() {
			case "sync":
				return app.PlaceSync
			case "tun":
				return app.PlaceTUN
			case "kernel":
				return app.PlaceCores
			}
		}
	}
	return app.NoPlace
}
