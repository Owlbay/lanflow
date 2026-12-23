// The sidebar: the search button, the page groups, the status bar under
// them and the page shortcuts.

package view

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/capture"
	"lanflow/internal/view/env"
)

// sidebarGroups are the sidebar's groups of destinations (docs/design.md
// §4): daily use, what the core is doing, and diagnosis; 设置 sits apart
// at the bottom.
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

// searchButton opens the global search (⌘K), drawn as a search field at
// the top of the sidebar.
func (s *Shell) searchButton(c *ui.Context) {
	t := c.Theme()
	k := s.env.Kit
	hint, tip := "⌘K", i18n.T("全局搜索 (⌘K)")
	if !s.opts.Mac {
		hint, tip = "Ctrl+K", i18n.T("全局搜索 (Ctrl+K)")
	}
	btn := ui.ButtonBase(c.Key("sb:search")).Row().Height(28).Margin(0, 10, 6, 10).Padding(0, 8).Gap(6).
		Radius(8).AlignItems(ui.Center).Shrink(0).
		Label(i18n.T("全局搜索")).Tooltip(tip).Cursor(ui.CursorPointer).
		Background(t.Background.Alpha(0.6)).Border(1, t.Border.Alpha(0.6)).TextColor(t.TextMuted)
	if btn.Hovered() {
		btn.Background(t.SurfaceHover)
	}
	btn.Children(func() {
		k.Icon(c, "search", 14)
		ui.Text(c, i18n.T("搜索")).FontSize(13).TextColor(t.TextMuted).Grow(1).SingleLine()
		ui.Text(c, hint).FontSize(11).TextColor(t.TextMuted).FontFeatures("tnum")
	})
	if btn.Clicked() {
		s.OpenSearch()
	}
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

// shortcutLabel formats a page shortcut key for the current OS (⌘N vs Ctrl+N).
func (s *Shell) shortcutLabel(key string) string {
	if s.opts.Mac {
		return "⌘" + key
	}
	return "Ctrl+" + key
}

// sidebar draws the groups of destinations.
func (s *Shell) sidebar(c *ui.Context, st model.Status, vib bool) {
	t := c.Theme()
	visible := s.sidebarVisibleOrder()
	hints := make(map[env.Page]string, 10)
	for i, p := range visible {
		if i >= 9 {
			break
		}
		hints[p] = s.shortcutLabel(fmt.Sprint(i + 1))
	}
	hints[env.Settings] = s.shortcutLabel(",")
	page := string(s.page)
	item := func(p env.Page) ui.Element {
		e := ui.SidebarItem(c, string(p), Icon(pageIcons[string(p)]), env.Title(p))
		if h := hints[p]; h != "" {
			e.Tooltip(env.Title(p) + " (" + h + ")")
		}
		if p == env.Conns && st.Connections > 0 && st.Core == model.CoreRunning {
			e.Children(func() {
				ui.Badge(c, fmt.Sprint(st.Connections)).FontFeatures("tnum")
			})
		}
		if p == env.Capture && s.sbCap.Enabled {
			e.Children(func() { ui.Badge(c, i18n.T("解密中")) }) // docs/capture.md §7.2 指示
		}
		return e
	}
	// Every line spans what the items' selection does, 10 from the edges:
	// ui.Sidebar has that padding itself, its siblings do not.
	divider := func(side float32) {
		ui.Box(c).Height(1).Background(t.Border).Margin(6, side).Shrink(0)
	}
	main := ui.Sidebar(c, &page, func() {
		for i, group := range sidebarGroups {
			if i > 0 {
				divider(0)
			}
			for _, p := range group {
				if p == env.Capture && !s.captureShown() {
					continue
				}
				item(p)
			}
		}
	}).Grow(1).Label(i18n.T("页面"))
	if vib {
		main.Background(ui.Transparent)
	}
	if main.Changed() {
		s.navigate(env.Page(page), "")
	}
	divider(10)
	bottom := ui.Sidebar(c, &page, func() { item(env.Settings) }).Shrink(0).Label(i18n.T("更多"))
	if vib {
		bottom.Background(ui.Transparent)
	}
	if bottom.Changed() {
		s.navigate(env.Page(page), "")
	}
}

// statusBar is the sidebar's bottom status (docs/design.md §4 table).
func (s *Shell) statusBar(c *ui.Context, st model.Status) {
	t := c.Theme()
	k := s.env.Kit
	bar := env.ClickableColumn(c, i18n.T("状态：回到概览")).Padding(10, 16, 12, 16).Gap(4).Shrink(0)
	bar.Children(func() {
		ui.Box(c).Height(1).Background(t.Border).Margin(0, -6, 8, -6)
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			switch st.Core {
			case model.CoreRunning:
				k.Dot(c, "green")
				ui.Text(c, i18n.Tf("运行中 · %s", env.ModeName(st.Mode))).FontSize(12).SingleLine()
			case model.CoreStarting:
				ui.Spinner(c).Size(12, 12).Label(i18n.T("启动中"))
				ui.Text(c, i18n.T("启动中…")).FontSize(12)
			case model.CoreError:
				k.Dot(c, "red")
				ui.Text(c, i18n.T("内核异常")).FontSize(12).TextColor(t.Danger)
			case model.CoreMissing:
				k.Dot(c, "red")
				ui.Text(c, i18n.T("未找到内核")).FontSize(12).TextColor(t.Danger)
			default:
				k.Dot(c, "gray")
				ui.Text(c, i18n.T("未启动")).FontSize(12).TextColor(t.TextMuted)
			}
		})
		if cs := s.sbCap; cs.Enabled {
			// HTTPS decryption on: impossible to miss (docs/capture.md §7.2)
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				k.Dot(c, "orange")
				// Paused with a reason, hosts, apps and time left run past
				// the 200 pt sidebar (more so in English): two lines, and
				// the whole text on hover.
				txt := capture.StatusText(cs)
				ui.Text(c, txt).FontSize(11).TextColor(t.Warning).MaxLines(2).Shrink(1).Tooltip(txt)
			})
		}
		if st.Core == model.CoreRunning {
			if st.SystemProxy && !s.opts.Mobile { // the system VPN in its place there
				ui.Text(c, i18n.T("系统代理已开启")).FontSize(11).TextColor(t.TextMuted).Margin(0, 0, 0, 12)
			}
			// The active core on one line; a long custom build string is
			// cut there, its whole text on hover.
			if v := st.CoreVersion; v != "" {
				ui.Text(c, "Mihomo "+v).FontSize(11).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine().Margin(0, 0, 0, 12).Tooltip("Mihomo " + v)
			}
			ui.Text(c, "↑ "+env.FmtSpeed(st.Up)).FontSize(11).TextColor(t.TextMuted).FontFeatures("tnum").Margin(0, 0, 0, 12)
			ui.Text(c, "↓ "+env.FmtSpeed(st.Down)).FontSize(11).TextColor(t.TextMuted).FontFeatures("tnum").Margin(0, 0, 0, 12)
		}
	})
	if bar.Clicked() {
		s.navigate(env.Overview, "")
	}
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
