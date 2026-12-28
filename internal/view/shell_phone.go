// The phone shell (docs/phone-ui.md): a top bar with the page's large title
// and its actions, the page in one column under it, and a bar of five tabs
// along the bottom — 概览, 代理, 订阅, 连接 and 更多, whose list
// (phone_more.go) pushes every other page. The desktop shell (Shell.View) is
// untouched; a mobile window of a phone's size (env.FormFor) gets this one.

package view

import (
	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// phoneTabs are the bottom bar's tabs; phoneMorePage is 更多.
var phoneTabs = []env.Page{env.Overview, env.Proxies, env.Subs, env.Conns, phoneMorePage}

// phoneTabOf returns the bottom bar's tab of page p: 更多 for every page its
// list pushes.
func phoneTabOf(p env.Page) env.Page {
	switch p {
	case env.Overview, env.Proxies, env.Subs, env.Conns:
		return p
	}
	return phoneMorePage
}

// phoneTab is the tab chosen. (While phoneHub, s.page is one of 更多's: the
// page shown last, or 设置.)
func (s *Shell) phoneTab() env.Page { return phoneTabOf(s.page) }

// phonePushed reports whether what shows was pushed over a tab's first level,
// and so has a back button.
func (s *Shell) phonePushed() bool {
	if s.msgs.page {
		return true
	}
	if s.phoneHub {
		return false
	}
	if _, ok := s.phoneSub(); ok {
		return true
	}
	return s.phoneTab() == phoneMorePage
}

// phoneSub returns the page shown when it has pushed a page of its own.
func (s *Shell) phoneSub() (env.PhoneStack, bool) {
	if s.phoneHub {
		return nil, false
	}
	st, ok := s.getPage(s.page).(env.PhoneStack)
	if !ok {
		return nil, false
	}
	if _, _, ok := st.PhoneSub(); !ok {
		return nil, false
	}
	return st, true
}

// phoneTitle is the page's title, as the top bar shows it.
func (s *Shell) phoneTitle() string {
	if sub, ok := s.phoneSub(); ok {
		title, _, _ := sub.PhoneSub()
		return title
	}
	switch {
	case s.msgs.page:
		return i18n.T("消息|页")
	case s.phoneHub:
		return i18n.T("更多")
	case s.page == env.Settings && s.args[env.Settings] == "proxy:app-proxy":
		// Asked for and not yet shown: the page takes its arg as it builds,
		// after the bar.
		return i18n.T("分应用代理")
	}
	return env.Title(s.page)
}

// phoneKey names what shows, for its scroll state and its container's key:
// each keeps its own scroll position and focus.
func (s *Shell) phoneKey() env.Page {
	if s.msgs.page {
		return phoneMsgsPage
	}
	if s.phoneHub {
		return phoneMorePage
	}
	return s.page
}

// phoneScroll is Env.PhoneScroll: the scroll state of a page's main scroll
// container, for the title to follow and a tab tapped again to reset.
func (s *Shell) phoneScroll(p env.Page) *ui.ScrollState {
	if s.scrolls == nil {
		s.scrolls = map[env.Page]*ui.ScrollState{}
	}
	st := s.scrolls[p]
	if st == nil {
		st = &ui.ScrollState{}
		s.scrolls[p] = st
	}
	return st
}

// phoneCanBack reports whether phoneBack can go back inside the app.
func (s *Shell) phoneCanBack() bool {
	if _, ok := s.phoneSub(); ok {
		return true
	}
	return s.phonePushed() || s.page != env.Overview
}

// phoneBack goes back one step: out of what the page pushed, from a pushed
// page to 更多, from there and the other tabs to 概览. It reports false on
// 概览, where the system's back leaves the app.
func (s *Shell) phoneBack() bool {
	if sub, ok := s.phoneSub(); ok {
		title, _, _ := sub.PhoneSub()
		sub.PhonePop()
		// 分应用代理 opened from 更多: 代理, which it lies in, was never shown.
		if _, still := s.phoneSub(); !still && s.more().direct && title == i18n.T("分应用代理") {
			s.phoneShowHub()
		}
		s.Redraw()
		return true
	}
	switch {
	case s.phonePushed():
		s.phoneShowHub()
	case s.page != env.Overview:
		s.navigate(env.Overview, "")
	default:
		return false
	}
	return true
}

// phoneShowHub shows 更多's list. The page under it stays the shell's page when
// it is one of 更多's, but frees what it keeps for drawing.
func (s *Shell) phoneShowHub() {
	s.closeMessages()
	// 设置 opens on its sections, not on what a row of 更多 pushed at once.
	if sub, ok := s.phoneSub(); ok && s.more().direct {
		sub.PhonePop()
	}
	if h, ok := s.pageIfCreated(s.page).(interface{ Hidden() }); ok {
		h.Hidden()
	}
	if phoneTabOf(s.page) != phoneMorePage {
		s.page = env.Settings
	}
	s.phoneHub, s.more().direct = true, false
	s.Redraw()
}

// phoneNavigate is navigate's part on a phone: the page asked for shows, not
// the list it is on, whose search starts empty the next time.
func (s *Shell) phoneNavigate(env.Page) {
	m := s.more()
	s.msgs.page = false
	s.phoneHub, m.direct, m.query = false, false, ""
}

// phonePick is a tap on a tab: its first level, and when that tab was chosen
// already, from the top. A page asked first to leave unsaved changes stays.
func (s *Shell) phonePick(tab env.Page) {
	again := tab == s.phoneTab()
	if tab == phoneMorePage {
		s.phoneShowHub()
	} else if !again {
		s.navigate(tab, "")
	}
	if !again {
		return
	}
	if sub, ok := s.phoneSub(); ok {
		sub.PhonePop()
	}
	s.phoneScroll(tab).ScrollTo(0, 0, ui.Smooth)
	s.Redraw()
}

// phoneView draws the window on a phone.
func (s *Shell) phoneView(c *ui.Context) {
	s.drain(c)
	st := s.api.Status()
	s.sidebarState()
	key := s.phoneKey()
	s.shown.Store(key)
	room := phoneBarRoom(c)
	ui.Column(c).Fill().Background(env.Tokens(c).Bg).Children(func() {
		if s.msgs.page {
			s.messagesSide(c)
		}
		s.phoneTopBar(c)
		// Keyed as the page is on a tablet (View), so that it keeps its scroll
		// position and focus as the layout changes.
		content := ui.Column(c.Key("phone:" + string(key))).Grow(1).Basis(0).MinHeight(0).FillWidth().Clip()
		if room > 0 { // down to the screen's edge
			_, _, bottom, _ := c.SafeArea()
			content.Margin(0, 0, -bottom, 0)
		}
		content.Children(func() {
			under := env.PhoneContent(c, room, func() {
				if s.msgs.page {
					s.phoneMessages(c)
				} else if s.phoneHub {
					s.more().View(c)
				} else if p := s.getPage(s.page); p != nil {
					p.View(c)
				}
			})
			if !under {
				content.Padding(0, 0, room, 0)
			}
		})
		s.phoneBottomBar(c)
	})
	s.dialogs(c, st)
	s.leaveDialog(c)
	s.consentDialog(c)
	// Android's back: only taken while there is somewhere to go back to and
	// no dialog or sheet is open, so that on 概览 it leaves the app.
	if env.BackShortcut(c, s.phoneCanBack()) {
		s.phoneBack()
	}
	s.toastView(c)
}

// phonePushedTitle is the size of a pushed page's title, beside the back
// button.
const phonePushedTitle = 22

// phoneTopBar is the bar at the top: the back button of a pushed page, the
// title and the page's actions. The large title moves away with the page as
// it scrolls (Env.Scroll) and leaves the small one in its place. The room
// under it is every page's: a page starts with its first block.
func (s *Shell) phoneTopBar(c *ui.Context) {
	z := env.Sizes(c)
	pushed := s.phonePushed()
	sub, isSub := s.phoneSub()
	scrolled := float32(0)
	if !isSub {
		scrolled = max(0, s.phoneScroll(s.phoneKey()).Y)
	}
	var page any // what shows has the bar's actions
	if !s.phoneHub {
		page = s.getPage(s.page)
	}
	un, ok := page.(phoneUntitled)
	untitled := ok && !isSub && un.PhoneUntitled()
	ui.Row(c).FillWidth().Shrink(0).Gap(12).AlignItems(ui.Center).Padding(4, z.PagePad, 12, z.PagePad).Role(ui.RoleGroup).Children(func() {
		if pushed {
			s.phoneBackButton(c)
		}
		box := ui.Row(c.Key("title")).Grow(1).Basis(0).MinWidth(0).MinHeight(z.Control).AlignItems(ui.Center).Clip()
		room := ui.Local(box, "room", func() float32 { w, _ := c.Size(); return w - 2*z.PagePad })
		box.Draw(func(_ *ui.Painter, r ui.Rect) {
			if r.W != *room { // beside this page's actions
				*room = r.W
				c.Invalidate()
			}
		})
		box.Children(func() {
			if untitled { // but for screen readers
				ui.Box(c).Grow(1).Height(z.Control).Role(ui.RoleHeading).Level(1).Label(s.phoneTitle())
				return
			}
			level := env.TextTitle
			if scrolled >= env.LargeTitleHeight {
				level, scrolled = env.TextSection, 0
			}
			size, weight := env.TextStyle(c, level)
			if pushed && level == env.TextTitle {
				size = phonePushedTitle * env.TextScale(c)
			}
			title := s.phoneTitle()
			size = env.FitText(c, size, weight, *room, title)
			if level == env.TextTitle {
				size = min(size, max(phonePushedTitle, fitTitle(c, size, weight, *room, title)))
			}
			env.Text(c, level, title).FontSize(size).SingleLine().Translate(0, -scrolled).
				Shrink(1).MinWidth(0).Role(ui.RoleHeading).Level(1)
		})
		var actions func(*ui.Context)
		if isSub {
			if b, ok := sub.(phoneSubBar); ok {
				actions = b.PhoneSubActions
			}
		} else if b, ok := page.(env.PhoneBar); ok {
			actions = b.PhoneActions
		}
		if actions != nil {
			env.IconGroup(c, func() { actions(c) })
		}
		if p, ok := page.(env.PhonePrimary); ok && !isSub {
			if b := p.PhonePrimary(); b != nil {
				b := *b
				b.Kind, b.IconOnly = env.Primary, true
				env.Button(c.Key("primary"), b)
			}
		}
	})
}

// fitTitle is the size, up to size, at which title is one line room wide.
func fitTitle(c *ui.Context, size float32, weight int, room float32, title string) float32 {
	// Again, as the letters of a smaller font are not narrower in proportion.
	for range 3 {
		w, _ := c.MeasureText(0, ui.Span{Text: title, Size: size, Weight: weight})
		if w <= room || room <= 0 {
			break
		}
		size *= (room - 0.5) / w
	}
	return size
}

// phoneBackButton is the top bar's back button.
func (s *Shell) phoneBackButton(c *ui.Context) {
	k, z := env.Tokens(c), env.Sizes(c)
	btn := ui.ButtonBase(c.Key("phone:back")).Size(z.Control, z.Control).Radius(env.RadiusFull).Center().Shrink(0).
		Label(i18n.T("返回")).Background(k.Card).TextColor(k.Text).Cursor(ui.CursorPointer)
	env.Elevate(c, btn, env.ElevButton)
	if btn.Pressed() {
		btn.Background(k.Track)
	}
	btn.Children(func() { ui.Icon(c, Icon("chevron")).Size(z.Icon, z.Icon).Rotate(180) })
	if btn.Clicked() {
		s.phoneBack()
	}
}

// phoneTabItem is a tab of the bottom bar.
type phoneTabItem struct {
	Page        env.Page
	Label, Icon string
	// Badge is a mark on the icon, and Note what it means, for screen readers.
	Badge, Note string
	// Dot is a dot in place of the Badge: orange while HTTPS decryption runs,
	// as in a tablet's sidebar, red for what waits for the user, in the accent
	// color for what is new.
	Dot phoneDot
}

type phoneDot uint8

const (
	dotNone phoneDot = iota
	dotDecrypting
	dotPending
	dotUnread
)

// phoneButtons are the bottom bar's tabs.
func (s *Shell) phoneButtons() []phoneTabItem {
	items := make([]phoneTabItem, len(phoneTabs))
	for i, p := range phoneTabs {
		items[i] = phoneTabItem{Page: p, Label: env.Title(p), Icon: pageIcons[string(p)]}
		if p != phoneMorePage {
			continue
		}
		items[i].Label, items[i].Icon = i18n.T("更多"), "apps"
		msgs := s.messages()
		switch v := s.newVersion(); {
		case s.sbCap.Enabled:
			// HTTPS decryption runs (docs/capture.md §7.2): the safety notice
			// goes before a new version's.
			items[i].Dot, items[i].Note = dotDecrypting, i18n.T("解密中")
		case len(msgs.Pending) > 0:
			items[i].Dot, items[i].Note = dotPending, pendingText(msgs)
		case v != "":
			items[i].Badge, items[i].Note = "NEW", i18n.Tf("Lanflow 有新版本 %s", v) // specs/update-notes-dialog §4
		case msgs.UnreadRecent():
			items[i].Dot, items[i].Note = dotUnread, i18n.T("未读")
		}
	}
	return items
}

// The bottom bar. On an iPhone it is a capsule floating over the page, its
// place counted from the screen's edge; on Android it spans the screen, and
// its ground reaches down under the system's bar.
const (
	phoneBarHigh   = 62
	phoneBarSide   = 16
	phoneBarBottom = 22
	phoneBarGap    = 12 // between it and the end of the page
	phoneTabHigh   = 54
)

// phoneKeyboard reports whether the on-screen keyboard is up: the system's
// own bars are far less tall. The keyboard covers the bottom bar.
func phoneKeyboard(c *ui.Context) bool {
	_, _, bottom, _ := c.SafeArea()
	return bottom > 120
}

// phoneBarRoom is how much of the screen's end the floating bar takes from
// the page; 0 where the bar has a place of its own, or does not show.
func phoneBarRoom(c *ui.Context) float32 {
	if env.Material() || phoneKeyboard(c) {
		return 0
	}
	return phoneBarBottom + phoneBarHigh + phoneBarGap
}

// phoneBottomBar draws the bar of tabs. The chosen one differs in color and
// ground alone, so that no label, icon or badge moves with the choice. Each
// tab starts from its label's width: English ones differ.
func (s *Shell) phoneBottomBar(c *ui.Context) {
	if phoneKeyboard(c) {
		return
	}
	k := env.Tokens(c)
	_, right, bottom, left := c.SafeArea()
	bar := ui.Row(c.Key("phone:tabs")).Background(k.Card).AlignItems(ui.Center).Role(ui.RoleTabList).Label(i18n.T("页面"))
	bar.Bind(&s.phoneBar)
	if env.Material() {
		// Its ground covers the screen's edges, on its side too, its tabs do not.
		env.Elevate(c, bar, env.ElevCard).Shrink(0).Padding(8, 8+right, 8+bottom, 8+left).Margin(0, -right, -bottom, -left)
	} else {
		env.Elevate(c, bar, env.ElevPopup).Absolute().Left(phoneBarSide).Right(phoneBarSide).Bottom(phoneBarBottom - bottom).
			Height(phoneBarHigh).PaddingX(4).Radius(env.RadiusFull)
	}
	tab := s.phoneTab()
	size, weight := env.TextStyle(c, env.TextTabBar)
	bar.Children(func() {
		for _, b := range s.phoneButtons() {
			color := k.Nav
			w, _ := c.MeasureText(0, ui.Span{Text: b.Label, Size: size, Weight: weight})
			item := ui.Column(c.Key(string(b.Page))).Grow(1).Basis(max(env.TouchSize, w+4)).Height(phoneTabHigh).Radius(env.RadiusFull).Center().Gap(2).
				Role(ui.RoleTab).Label(b.Label).Description(b.Note).Checked(b.Page == tab)
			if b.Page == tab {
				color = k.AccentText
				item.Background(k.Track)
			}
			item.TextColor(color).Children(func() {
				ui.Box(c).Size(env.TabIcon, env.TabIcon).Children(func() {
					ui.Icon(c, Icon(b.Icon)).Size(env.TabIcon, env.TabIcon)
					if b.Badge != "" {
						// From the icon's upper corner outward.
						env.Text(c, env.TextCode, b.Badge).Absolute().Top(-4).Left(env.TabIcon - 6).PaddingX(4).Radius(env.RadiusFull).
							Background(k.BadFill).TextColor(k.OnDanger).NoWrap()
					}
					if b.Dot != dotNone {
						color := k.BadFill
						switch b.Dot {
						case dotDecrypting:
							color = k.Warn
						case dotUnread:
							color = k.Accent
						}
						ui.Box(c).Size(unreadDot, unreadDot).Absolute().Top(-1).Left(env.TabIcon - 2).Radius(env.RadiusFull).Background(color)
					}
				})
				env.Text(c, env.TextTabBar, b.Label).NoWrap()
			})
			if item.Clicked() {
				s.phonePick(b.Page)
			}
		}
	})
}

// phoneUntitled is a page that may show without a title in the top bar, large
// or small, as what it shows has one of its own. Screen readers find the
// page's name in the bar all the same.
type phoneUntitled interface{ PhoneUntitled() bool }

// phoneSubBar is an env.PhoneStack whose pushed page has actions of its own
// in the top bar's trailing end: it is asked while the pushed page shows, as
// env.PhoneBar is for the page itself. The top bar of a page without it stays
// empty there.
type phoneSubBar interface {
	PhoneSubActions(c *ui.Context)
}
