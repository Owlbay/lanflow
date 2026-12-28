// The navigation beside the page: the sidebar, on a tablet held upright the
// rail in its place — the search button and the bell (messages.go), the page
// groups, the status under them — and the page shortcuts.

package view

import (
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/capture"
	"lanflow/internal/view/env"
)

// sidebarGroups are the sidebar's groups of destinations
// (specs/ui-redesign §9.1): daily use, what the core is doing, and
// diagnosis; 设置 sits apart at the bottom.
var sidebarGroups = [][]env.Page{
	{env.Overview, env.Proxies, env.Subs, env.Aggregate},
	{env.Conns, env.Capture, env.Logs, env.Rules},
	{env.Net, env.Stats, env.Probe},
}

// sidebarState refreshes the sidebar's cached reads on their topics
// (onChange sets the flags), so that a frame does not read the settings
// and the capture status again.
func (s *Shell) sidebarState() {
	if s.sbSetDirty.Swap(false) {
		s.sbCapOn = s.api.Settings().CaptureEnabled
	}
	if s.sbCapDirty.Swap(false) {
		s.sbCap = s.api.CaptureStatus()
	}
}

// What the items keep from the window's edge, and the sidebar's and the
// rail's from the page.
const (
	navStart   = 14
	sidebarEnd = 12
	// Narrow, for the longest name ("Subscriptions") to be whole.
	railStart = 6
	railEnd   = 2
	// The room for the text in one of the rail's items, and beside its icon.
	railText  = env.RailWidth - railStart - railEnd - 2
	railCount = 24
	// A sidebar's item's padding, and the gaps between its parts, on a tablet;
	// the other on a computer, and for a name too long for the first, as
	// "サブスクリプション" where a font's kana are as wide as its Han.
	navPad      = 12
	navPadTight = 10
	// Between a sidebar's item's name and what is beside it.
	navTagGap = 4
	// Between the groups of pages, at least: more than between two pages.
	navGroupGap = 8
	statusDot   = 8 + 8 // the dot of the status (env.StatusDot), and the gap after it
)

// navFit is the size of texts at level l in lines room wide: the one the
// system asks for, or as much smaller, though never under the usual one, as
// the longest word needs. The navigation keeps its width when text is
// enlarged, and a word that does not fit into a line would be cut on both
// sides. Chinese breaks anywhere.
func navFit(c *ui.Context, l env.TextLevel, room float32, texts ...string) float32 {
	size, weight := env.TextStyle(c, l)
	usual := size / env.TextScale(c)
	// Again, as the letters of a smaller font are not narrower in proportion.
	for range 3 {
		if size <= usual {
			break
		}
		widest := float32(0)
		for _, text := range texts {
			for _, word := range strings.Fields(text) {
				if strings.ContainsFunc(word, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
					continue
				}
				w, _ := c.MeasureText(0, ui.Span{Text: word, Size: size, Weight: weight, Features: "tnum"})
				widest = max(widest, w)
			}
		}
		if widest <= room {
			break
		}
		size = max(usual, size*(room-0.5)/widest)
	}
	return size
}

// navTitles are the names of all the pages the navigation may have.
func navTitles() []string {
	out := []string{env.Title(env.Settings)}
	for _, group := range sidebarGroups {
		for _, p := range group {
			out = append(out, env.Title(p))
		}
	}
	return out
}

// sideNav draws the navigation beside the page: the sidebar, or the rail
// (env.NavRail).
func (s *Shell) sideNav(c *ui.Context, st model.Status) {
	rail, tablet := s.nav == env.NavRail, s.form == env.FormTablet
	start, end := float32(navStart), float32(sidebarEnd)
	if rail {
		start, end = railStart, railEnd
	}
	ui.Column(c.Key("sb")).Width(env.NavWidth(c)).Shrink(0).Children(func() {
		s.navTop(c, tablet)
		ui.Column(c).Grow(1).Basis(0).MinHeight(0).PaddingStart(start).PaddingEnd(end).Children(func() {
			if rail {
				s.searchButton(c, rail)
				ui.Row(c).Shrink(0).Justify(ui.Center).PaddingTop(4).Children(func() { s.bellButton(c) })
			} else {
				ui.Row(c).Shrink(0).Gap(4).AlignItems(ui.Center).Children(func() {
					s.searchButton(c, rail)
					s.bellButton(c)
				})
			}
			// One stop of Tab, in which the arrows move the focus.
			ui.Column(c).Grow(1).Basis(0).MinHeight(0).Gap(8).PaddingTop(12).Role(ui.RoleNavigation).Label(i18n.T("页面")).
				FocusGroup(ui.Vertical).Children(func() { s.navItems(c, st) })
			s.statusBar(c, st, rail)
		})
	})
}

// navTop is what lies above the search button. The strip around the window's
// controls drags the window, as a title bar does (double-click zooms or
// minimizes per the system), and has NEW, once a newer version was found, at
// its end, level with the controls; the badge takes its own clicks. In a
// window without a title bar of its own drawn there it is a gap, and NEW a
// line under it.
func (s *Shell) navTop(c *ui.Context, tablet bool) {
	bar, version := c.TitleBar(), s.newVersion()
	switch {
	case tablet:
		// Level with the page's header.
		top := ui.Row(c).MinHeight(20).Shrink(0).Justify(ui.End).AlignItems(ui.Center)
		if version == "" {
			return
		}
		if s.nav == env.NavRail {
			top.Justify(ui.Center)
		}
		top.Children(func() {
			ui.Row(c).Size(56, env.TouchSize).Center().Children(func() {
				s.updateBadge(c, version)
				// A finger's target around the small badge.
				hit := ui.ButtonBase(c.Key("new")).Absolute().Left(0).Top(0).Right(0).Bottom(0).AccessHidden(true).TabStop(false)
				if hit.Clicked() {
					s.showUpdateNotes()
				}
			})
		})
	case bar.Height > 0:
		strip := ui.Row(c).Height(max(bar.Height, 48)).Shrink(0).DragWindow().Label(i18n.T("标题栏")).Justify(ui.End).AlignItems(ui.Start)
		if version != "" {
			strip.Children(func() {
				ui.Row(c).Height(bar.Height).AlignItems(ui.Center).PaddingEnd(sidebarEnd).Children(func() { s.updateBadge(c, version) })
			})
		}
	default:
		ui.Box(c).Height(10).Shrink(0)
		if version != "" {
			ui.Row(c).Shrink(0).Justify(ui.End).Padding(0, sidebarEnd, 6, 0).Children(func() { s.updateBadge(c, version) })
		}
	}
}

// searchButton opens the global search (⌘K): drawn as a search field at the
// top of the sidebar, an icon on the rail.
func (s *Shell) searchButton(c *ui.Context, rail bool) {
	k, sz := env.Tokens(c), env.Sizes(c)
	if rail {
		ui.Row(c).Shrink(0).Justify(ui.Center).Children(func() {
			env.Button(c.Key("sb:search"), env.Btn{Kind: env.Plain, Icon: "search", IconOnly: true, Label: i18n.T("全局搜索"), OnClick: s.OpenSearch})
		})
		return
	}
	btn := ui.ButtonBase(c.Key("sb:search")).Row().MinHeight(sz.Control).Padding(4, 12).Gap(8).
		Radius(env.RadiusFull).AlignItems(ui.Center).Grow(1).Shrink(1).Basis(0).MinWidth(0).Label(i18n.T("全局搜索")).Cursor(ui.CursorPointer).
		Background(k.Track).TextColor(k.Muted).OnClick(s.OpenSearch)
	hoverGround(c, btn, env.RadiusFull)
	btn.Children(func() {
		s.env.Kit.Icon(c, "search", sz.IconInline)
		env.OneLine(c, env.Text(c, env.TextBody, i18n.T("搜索"))).Grow(1)
		if s.opts.Mobile {
			return
		}
		hint, tip := "⌘K", i18n.T("全局搜索 (⌘K)")
		if !s.opts.Mac {
			hint, tip = "Ctrl+K", i18n.T("全局搜索 (Ctrl+K)")
		}
		btn.Tooltip(tip)
		if env.TextScale(c) < 1.5 { // no room for both
			env.Text(c, env.TextMini, hint).SingleLine().Shrink(0)
		}
	})
}

// hoverGround lays Hover over el, whose corners are radius, while the
// pointer is on it.
func hoverGround(c *ui.Context, el ui.Element, radius float32) {
	hover := env.Tokens(c).Hover
	el.Draw(func(p *ui.Painter, r ui.Rect) {
		if el.Valid() && el.Hovered() {
			p.Fill(r, hover, min(radius, r.H/2))
		}
	})
}

// captureShown reports whether the sidebar has 抓包: once it is turned on in
// 设置 › 常规, or while it runs. Android has no such page, though a synced
// configuration may turn it on (phoneToolsShown).
func (s *Shell) captureShown() bool {
	if s.opts.Mobile && env.Material() {
		return false
	}
	return s.sbCapOn || s.sbCap.Enabled
}

// sidebarVisibleOrder returns the main sidebar's destinations in their
// displayed order, omitting 抓包 while it is hidden.
func (s *Shell) sidebarVisibleOrder() []env.Page {
	s.sidebarState()
	capVisible := s.captureShown()
	out := make([]env.Page, 0, 11)
	for _, group := range sidebarGroups {
		for _, p := range group {
			if p == env.Capture && !capVisible {
				continue
			}
			out = append(out, p)
		}
	}
	return out
}

// navItems draws the pages, in groups set apart by the space between them,
// and 设置 under them. Where the window is too low for all of them, the
// groups come closer together (navGroupGap), and scroll where that is not
// enough.
func (s *Shell) navItems(c *ui.Context, st model.Status) {
	visible := s.sidebarVisibleOrder()
	hints := map[env.Page]string{env.Settings: s.env.KeyTip(",")}
	for i, p := range visible[:min(len(visible), 9)] {
		hints[p] = s.env.KeyTip(strconv.Itoa(i + 1))
	}
	between := float32(16)
	if s.form == env.FormTablet {
		between = 12
	}
	s.sbPad = navPad
	level, room := env.TextBodyStrong, float32(railText)
	if s.nav == env.NavRail {
		level = env.TextMini
	} else {
		if s.form != env.FormTablet || !s.navNamesFit(c) {
			s.sbPad = navPadTight
		}
		room = s.navRoom(c)
	}
	size := navFit(c, level, room, navTitles()...)
	pages := ui.Scroll(c.Key("sb:pages")).Grow(1).Basis(0).MinHeight(0)
	pages.Children(func() {
		list := ui.Column(c).Shrink(0)
		gap := ui.Local(list, "gap", func() float32 { return between })
		list.Gap(*gap).Children(func() {
			for _, group := range sidebarGroups {
				ui.Column(c).Gap(2).Shrink(0).Children(func() {
					for _, p := range group {
						if p != env.Capture || s.captureShown() {
							s.navItem(c, p, st, hints[p], size)
						}
					}
				})
			}
		})
		pages.Draw(func(_ *ui.Painter, r ui.Rect) {
			if !list.Valid() {
				return
			}
			n, fit := float32(len(sidebarGroups)-1), between
			if over := list.LayoutBounds().H + n*(between-*gap) - r.H; over > 0 && over <= n*(between-navGroupGap) {
				fit -= over / n
			}
			if d := fit - *gap; d > 0.01 || d < -0.01 { // less is rounding
				*gap = fit
				c.Invalidate()
			}
		})
	})
	s.navItem(c, env.Settings, st, hints[env.Settings], size)
}

// navInset is a sidebar's item's padding, and the gaps between its parts.
func (s *Shell) navInset() float32 { return s.sbPad }

// navNamesFit reports whether the sidebar has room for each page's name in one
// line, at its usual size.
func (s *Shell) navNamesFit(c *ui.Context) bool {
	size, weight := env.TextStyle(c, env.TextBodyStrong)
	size /= env.TextScale(c)
	room := s.navRoom(c)
	return !slices.ContainsFunc(navTitles(), func(name string) bool {
		w, _ := c.MeasureText(0, ui.Span{Text: name, Size: size, Weight: weight})
		return w > room
	})
}

// navRoom is how wide the text in a sidebar's item can be, beside its icon.
func (s *Shell) navRoom(c *ui.Context) float32 {
	return env.NavWidth(c) - navStart - sidebarEnd - 3*s.navInset() - env.Sizes(c).Icon
}

// navItem is page p's item: a row of the sidebar, on the rail its icon over
// its name, which is of the given size.
func (s *Shell) navItem(c *ui.Context, p env.Page, st model.Status, hint string, size float32) {
	k, sz := env.Tokens(c), env.Sizes(c)
	rail, on := s.nav == env.NavRail, p == s.page
	name, icon := env.Title(p), pageIcons[string(p)]
	fg, note, level := k.Nav, k.Muted, env.TextBody
	if on {
		// Muted is too faint on Selected.
		fg, note, level = k.Text, k.Text, env.TextBodyStrong
	}
	count := ""
	if p == env.Conns && st.Connections > 0 && st.Core == model.CoreRunning {
		count = strconv.Itoa(st.Connections)
	}
	decrypting := p == env.Capture && s.sbCap.Enabled // docs/capture.md §7.2 指示

	item, radius := ui.Row(c.Key("sb:"+string(p))), float32(10)
	switch {
	case rail:
		radius = 16
		item.Column().Center().MinHeight(56).Padding(4, 0).Gap(4)
	case s.form == env.FormTablet:
		radius = 14
		item.AlignItems(ui.Center).MinHeight(env.TouchSize).Padding(4, s.navInset()).Gap(s.navInset())
	default:
		item.AlignItems(ui.Center).MinHeight(sz.Control).Padding(4, s.navInset()).Gap(s.navInset())
	}
	// The count and 解密中 are said after the name, not as part of it.
	more := count
	if decrypting {
		more = i18n.T("解密中")
	}
	item.Label(name).Description(more)
	item.Shrink(0).Radius(radius).TextColor(fg).Focusable().FocusRingOffset(-2).Role(ui.RoleLink).Cursor(ui.CursorPointer)
	hoverGround(c, item, radius)
	if on {
		item.Background(k.Selected).Current(ui.CurrentPage)
		if k.OutlineWidth > 0 {
			item.Border(k.OutlineWidth, k.Outline)
		}
	}
	if !s.opts.Mobile {
		tip := name
		if hint != "" {
			tip += " (" + hint + ")"
		}
		item.Tooltip(tip)
	}
	item.Children(func() {
		if !rail {
			s.env.Kit.Icon(c, icon, sz.Icon)
			row := ui.Row(c).Grow(1).Shrink(1).Basis(0).MinWidth(0).AlignItems(ui.Center).GapX(navTagGap)
			row.Children(func() {
				label := env.OneLine(c, env.Text(c, level, name)).FontSize(size).Grow(1).Shrink(1)
				if env.TextScale(c) > 1 { // what does not fit beside the name goes under it
					_, weight := env.TextStyle(c, level)
					w, _ := c.MeasureText(0, ui.Span{Text: name, Size: size, Weight: weight})
					label.Basis(w + 0.5)
					row.Wrap()
				}
				switch {
				case decrypting && !s.tagFits(c, name, size, level):
					env.StatusDot(c, k.Warn, false) // the status under the pages says it in words
				case decrypting:
					env.Tag(c, i18n.T("解密中"), "orange")
				case count != "":
					caption, _ := env.TextStyle(c, env.TextCaption)
					env.Num(c, env.TextCaption, count).FontSize(min(caption, size)).TextColor(note).SingleLine().Shrink(0)
				}
			})
			return
		}
		ui.Row(c).Shrink(0).Children(func() {
			s.env.Kit.Icon(c, icon, sz.Icon)
			switch {
			case decrypting: // the status under the pages says it in words
				ui.Row(c).Absolute().Top(-2).Left(20).Children(func() { env.StatusDot(c, k.Warn, false) })
			case count != "":
				// A width of its own: the icon's, which it would have, cuts it.
				if st.Connections > 99 {
					count = "99+"
				}
				env.Num(c, env.TextMini, count).FontSize(navFit(c, env.TextMini, railCount, "99+")).TextColor(note).
					SingleLine().Width(railCount).Absolute().Top(-4).Left(24)
			}
		})
		env.Text(c, env.TextMini, name).FontSize(size).MaxLines(2).TextAlign(ui.Center)
	})
	if item.Clicked() {
		s.navigate(p, "")
	}
}

// tagFits reports whether the sidebar has room for 解密中 beside the whole of
// an item's name. Where text is enlarged it goes under the name.
func (s *Shell) tagFits(c *ui.Context, name string, size float32, level env.TextLevel) bool {
	if env.TextScale(c) > 1 {
		return true
	}
	_, weight := env.TextStyle(c, level)
	mini, bold := env.TextStyle(c, env.TextMini)
	w, _ := c.MeasureText(0, ui.Span{Text: name, Size: size, Weight: weight})
	tag, _ := c.MeasureText(0, ui.Span{Text: i18n.T("解密中"), Size: mini, Weight: bold})
	return w+navTagGap+tag+2*8 <= s.navRoom(c)
}

// statusBar is the last line of the navigation: how the connection is
// (env.ConnState), and, while the core runs, the mode. A click goes to 概览.
func (s *Shell) statusBar(c *ui.Context, st model.Status, rail bool) {
	k := env.Tokens(c)
	conn := env.ConnStateOf(st, s.opts.Mobile)
	text, color, why := conn.Label(), k.Text, ""
	mode := ""
	if st.Core == model.CoreRunning {
		mode = i18n.Tf("%s模式", env.ModeName(st.Mode))
	}
	if conn == env.ConnError {
		// What went wrong has the line to itself.
		color, why, mode = k.BadText, env.ConnReason(st), ""
		if !rail {
			text = why
		}
	}
	capText := ""
	if s.sbCap.Enabled {
		// HTTPS decryption on: impossible to miss (docs/capture.md §7.2)
		capText = capture.StatusText(s.sbCap)
	}
	var said []string
	for _, x := range []string{text, why, mode, capText} {
		if x != "" && (len(said) == 0 || said[len(said)-1] != x) {
			said = append(said, x)
		}
	}
	bar := env.ClickableColumn(c.Key("sb:status"), i18n.T("状态：回到概览")).Description(strings.Join(said, " · ")).
		Shrink(0).Justify(ui.Center).Gap(4).FocusRingOffset(-2)
	radius := float32(10)
	if s.opts.Mobile {
		radius = 14
		bar.MinHeight(env.TouchSize)
	}
	bar.Radius(radius)
	hoverGround(c, bar, radius)
	bar.OnClick(func() { s.navigate(env.Overview, "") })
	dot := env.ToneOf(c, conn.Kind()).Dot
	if rail {
		// As large as the names above.
		size := navFit(c, env.TextMini, railText, append(navTitles(), text, mode, i18n.T("解密中"))...)
		bar.Padding(8, 2).MarginBottom(8).AlignItems(ui.Center).Children(func() {
			line := func(s string, col ui.Color) {
				env.Text(c, env.TextMini, s).FontSize(size).TextColor(col).MaxLines(2).TextAlign(ui.Center)
			}
			env.StatusDot(c, dot, conn == env.ConnStarting)
			line(text, color)
			if mode != "" {
				line(mode, k.Muted)
			}
			if capText != "" {
				line(i18n.T("解密中"), k.WarnText)
			}
		})
		return
	}
	// A reason, or the state in English, may take a second line; enlarged,
	// more, with the mode under it.
	const textsGap = 8 // between the state and the mode beside it
	large, lines := env.TextScale(c) > 1, 2
	if large {
		lines = 4
	}
	padX := float32(10)
	if large {
		padX = 8
	}
	size, weight := env.TextStyle(c, env.TextCaption)
	room := env.NavWidth(c) - navStart - sidebarEnd - 2*padX - statusDot
	if why == "" { // a reason may hold a word of any length
		size = navFit(c, env.TextCaption, room, text, mode)
	}
	under := large
	if mode != "" && !large { // also where the mode leaves the state too little of its two lines
		w, _ := c.MeasureText(0, ui.Span{Text: mode, Size: size, Weight: weight})
		state := ui.Span{Text: text, Size: size, Weight: weight}
		_, line := c.MeasureText(0, state)
		_, h := c.MeasureText(max(room-w-textsGap, 1), state)
		under = h > float32(lines)*line+0.5
	}
	bar.Padding(6, padX).MarginBottom(8).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			env.StatusDot(c, dot, conn == env.ConnStarting)
			texts := ui.Row(c).Gap(textsGap).AlignItems(ui.Center).Grow(1).Shrink(1).Basis(0).MinWidth(0)
			if under {
				texts.Column().Gap(2).AlignItems(ui.Stretch)
			}
			texts.Children(func() {
				label := env.Text(c, env.TextCaption, text).FontSize(size).TextColor(color).MaxLines(lines)
				if !under {
					label.Grow(1).Shrink(1).Basis(0).MinWidth(0)
				}
				if why != "" {
					label.Tooltip(st.CoreError)
				}
				if mode != "" {
					env.OneLine(c, env.Text(c, env.TextCaption, mode)).FontSize(size).TextColor(k.Muted).Shrink(0)
				}
			})
		})
		if capText != "" {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				env.StatusDot(c, k.Warn, false)
				// Paused with a reason, hosts, apps and time left run past
				// the sidebar (more so in English): two lines, and the whole
				// text on hover.
				env.Text(c, env.TextMini, capText).TextColor(k.WarnText).MaxLines(lines).Shrink(1).Tooltip(capText)
			})
		}
	})
}

// shortcuts are ⌘1–⌘9 for the first nine visible sidebar pages, ⌘, for
// settings and ⌘K for the global search.
func (s *Shell) shortcuts(c *ui.Context) {
	if c.Shortcut(ui.Cmd, ui.KeyK) && !s.pal.open {
		s.OpenSearch()
	}
	visible := s.sidebarVisibleOrder()
	if len(visible) > 9 {
		visible = visible[:9]
	}
	for i, p := range visible {
		if c.Shortcut(ui.Cmd, ui.Key1+ui.Key(i)) {
			s.navigate(p, "")
		}
	}
	if c.Shortcut(ui.Cmd, ui.KeyComma) {
		s.navigate(env.Settings, "")
	}
}
