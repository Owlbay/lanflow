package view

import (
	"errors"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/view/env"
	"lanflow/internal/view/hotkey"
	"lanflow/internal/view/logs"
	"lanflow/internal/view/settings"
	"lanflow/internal/view/subs"
)

// The global search (⌘K / Ctrl+K, docs/design.md §9): one field that
// finds every page, the actions of the tray and the shortcuts, every
// section and row of the settings, the proxy groups and nodes, the
// subscriptions and custom rules, and opens the pages with a search
// field filtered by what was typed. Enter (or a click) runs the item
// highlighted; ↑ ↓ move.

// Result groups, in the order shown.
const (
	palPages = iota
	palActions
	palSettings
	palGroups
	palNodes
	palSubs
	palRules
	palSearchIn
)

var palGroupNames = []string{"页面", "操作|搜索", "设置", "代理组", "节点|搜索", "订阅", "自定义规则", "在页面中搜索"}

// palPerGroup caps each group's results while a query is typed.
const palPerGroup = 8

type palItem struct {
	group int
	icon  string // icons.go name, "" = none
	title string
	sub   string // muted, after the title
	match string // lower-case: what a query is matched against
	run   func()
	look  string // the appearance it changes to, in place of run
	score int
}

type palette struct {
	open       bool
	query      string
	sel        int
	moved      bool      // sel changed by the keys: bring it into view
	items      []palItem // cached while the palette is open; cleared on close
	shown      []palItem // the results of the last frame, for Enter
	shownQuery string
	shownOK    bool
	enter      bool
	pressed    uint64 // the row under a finger; 0 for none
}

// OpenSearch opens the global search (the ⌘K shortcut, the sidebar's
// search button, the tray).
func (s *Shell) OpenSearch() {
	s.pal = palette{open: true}
	s.Redraw()
}

// exportDiagnostics runs the diagnostics zip save flow off the UI thread;
// replaced in tests so they never open a native file dialog.
var exportDiagnostics = func(e *env.Env) { go logs.ExportDiagnostics(e) }

// palItems builds every item for the current state.
func (s *Shell) palItems(svc ui.Services) []palItem {
	api := s.api
	st := api.Status()
	var out []palItem
	add := func(group int, icon, title, sub, match string, run func()) {
		out = append(out, palItem{group: group, icon: icon, title: title, sub: sub,
			match: strings.ToLower(title + " " + sub + " " + match), run: run})
	}

	// Pages, in the sidebar's order; their names say it all.
	for _, p := range append(s.sidebarVisibleOrder(), env.Settings) {
		page := p
		add(palPages, pageIcons[string(p)], env.Title(p), "", string(p)+" "+i18n.Both(pageTitleKeys[p]), func() { s.navigate(page, "") })
	}
	add(palPages, "bell", i18n.T("消息|页"), "", i18n.Both("消息|页")+" messages notifications", s.OpenMessages)

	// Actions: the shortcuts' (keys.go), then the rest. iOS and Android have
	// no system proxy, TUN or terminal, Android no 抓包 either, and its core
	// is started and stopped by the VPN's switch (docs/phone-ui.md).
	mobile := s.opts.Mobile
	android := mobile && env.Material()
	for _, a := range model.ShortcutActions {
		switch a {
		case model.ShortcutWindow:
			continue // the window is open
		case model.ShortcutSystemProxy, model.ShortcutTUN:
			if mobile {
				continue
			}
		}
		// The rest of ActionDesc is about pressing a global shortcut.
		action, note := a, ""
		if a == model.ShortcutCycleMode {
			note = hotkey.ActionDesc(a)
		}
		add(palActions, "bolt", hotkey.ActionName(a), note, a, func() { s.keys.run(action) })
	}
	job := func(icon, key, okMsg, match string, fn func() error) {
		add(palActions, icon, i18n.T(key), "", i18n.Both(key)+" "+match, func() { s.try(i18n.Tf("「%s」没有完成", i18n.T(key)), fn, okMsg) })
	}
	running := st.Core == model.CoreRunning
	if running {
		if !android {
			job("refresh", "重启内核", i18n.T("内核已重启"), "restart core mihomo", s.env.RestartCore)
		}
		job("power", "停止内核", "", "stop core mihomo", api.StopCore)
		job("bolt", "测试全部节点延迟", "", "delay latency test all", func() error {
			err := api.TestAllDelays()
			if errors.Is(err, app.ErrDelayTestsCancelled) {
				return nil // stopped, on a page that shows it
			}
			if err == nil {
				s.toast(env.Note{Title: i18n.T("测速完成")})
			}
			return err
		})
		if hasUpdatableProxyProviders(api.ProxyProviders()) {
			job("refresh", "批量更新代理集合", i18n.T("代理集合已更新"), i18n.Both("代理集合")+" update all proxy providers", api.UpdateAllProxyProviders)
		}
		if hasUpdatableRuleProviders(api.RuleProviders()) {
			job("refresh", "批量更新规则集", i18n.T("规则集已更新"), i18n.Both("规则集")+" update all rule providers", api.UpdateAllRuleProviders)
		}
	} else {
		job("play", "启动内核", "", "start core mihomo", func() error { return s.env.StartCore(nil) })
	}
	if subs.Updatable(api.Subscriptions()) {
		job("refresh", "更新全部订阅", i18n.T("订阅已更新"), "update subscriptions", api.UpdateAllSubscriptions)
	}
	add(palActions, "plus", i18n.T("导入订阅链接"), "", i18n.Both("导入订阅链接")+" import subscription url", func() { s.navigate(env.Subs, "import-url") })
	add(palActions, "doc", i18n.T("从文件导入订阅"), "", i18n.Both("从文件导入订阅")+" import subscription file yaml", func() { s.navigate(env.Subs, "import-file") })
	if running {
		add(palActions, "close", i18n.T("关闭全部连接"), "", i18n.Both("关闭全部连接")+" close connections", func() {
			s.ask(i18n.T("关闭全部连接？"), i18n.T("正在进行的下载、通话等会中断，应用会重新建立连接。"), i18n.T("关闭全部"), true, func() {
				s.try(i18n.T("连接没有断开"), api.CloseAllConnections, i18n.T("已关闭全部连接"))
			})
		})
		job("refresh", "清空 DNS 缓存", i18n.T("DNS 缓存已清空"), "flush dns cache", api.FlushDNSCache)
		job("refresh", "清空 Fake-IP 缓存", i18n.T("Fake-IP 缓存已清空"), "flush fake-ip cache", api.FlushFakeIPCache)
		add(palActions, "rules", i18n.T("规则测试"), "", i18n.Both("规则测试")+" rule test match domain host", func() {
			s.navigate(env.Rules, "test")
		})
		add(palActions, "probe", i18n.T("运行泄漏检查"), "", i18n.Both("运行泄漏检查")+" dns ipv6 webrtc leak", func() {
			s.navigate(env.Probe, "leak") // the page runs it
		})
		add(palActions, "net", i18n.T("检测网站连通性"), "", i18n.Both("检测网站连通性")+" sites connectivity", func() {
			s.navigate(env.Net, "")
			s.try(i18n.T("没能重新检测"), api.TestSites, "")
		})
	}
	if !mobile {
		shellCmd := env.ShellCommandFor(st.MixedPort, s.goos())
		add(palActions, "copy", i18n.T("复制终端代理命令"), shellCmd.Label,
			i18n.Both("复制终端代理命令")+" terminal proxy export shell env", func() {
				svc.WriteClipboard(shellCmd.Cmd)
				s.toast(env.Note{Title: i18n.T("已复制")})
			})
	}
	nextApp, curTheme, nextThemeName := nextTheme(s.env.Appearance())
	add(palActions, "sliders", i18n.T("切换主题"), curTheme+" → "+nextThemeName,
		i18n.Both("切换主题")+" "+i18n.Both("外观")+" theme appearance dark light system", nil)
	out[len(out)-1].look = nextApp
	switch {
	case android:
	case api.CaptureStatus().Enabled:
		add(palActions, "capture", i18n.T("关闭抓包"), "",
			i18n.Both("关闭抓包")+" "+i18n.Both("关闭解密")+" capture mitm https decrypt stop off", func() {
				s.try(i18n.Tf("「%s」没有完成", i18n.T("关闭抓包")), func() error { return api.SetCapture(false) }, i18n.T("已关闭抓包"))
			})
	default:
		add(palActions, "capture", i18n.T("开启抓包"), "",
			i18n.Both("开启抓包")+" "+i18n.Both("开启解密")+" capture mitm https decrypt start on", func() {
				s.try(i18n.T("抓包没有启用"), func() error { return api.SetCapture(true) }, i18n.T("已开启抓包"))
			})
	}
	add(palActions, "down", i18n.T("导出诊断包"), "",
		i18n.Both("导出诊断包")+" "+i18n.Both("导出诊断信息")+" export diagnostics zip bundle", func() {
			exportDiagnostics(s.env)
		})
	add(palActions, "trash", i18n.T("重置流量统计"), "",
		i18n.Both("重置流量统计")+" "+i18n.Both("重置统计")+" reset traffic stats statistics", func() {
			s.ask(i18n.T("重置统计？"), i18n.T("会删除全部流量记录，无法恢复。"), i18n.T("重置"), true, func() {
				s.try(i18n.T("统计没有重置"), api.ResetTrafficStats, i18n.T("统计已重置"))
			})
		})
	add(palActions, "doc", i18n.T("清空日志"), "", i18n.Both("清空日志")+" clear logs", func() {
		s.getPage(env.Logs).(*logs.Page).Clear()
	})
	job("down", "更新地理数据库", i18n.T("地理数据库已更新"), "geoip geosite update", api.UpdateGeoData)
	add(palActions, "doc", i18n.T("查看运行时配置"), "", i18n.Both("查看运行时配置")+" runtime config yaml", func() { s.navigate(env.Settings, "override#"+i18n.T("运行时配置")) })
	add(palActions, "info", i18n.T("反馈问题"), "", i18n.Both("反馈问题")+" feedback bug report", func() { s.OpenFeedback("") })

	// Settings.
	for _, e := range settings.SearchIndexFor(mobile) {
		entry := e
		// The tab is all it shows beside the name; the section is matched still.
		sub := e.TabName
		if sub == e.Label {
			sub = ""
		}
		add(palSettings, "settings", e.Label, sub, e.Section+" "+e.Match, func() { s.navigate(env.Settings, entry.Arg()) })
	}

	// Proxy groups and nodes.
	px := api.Proxies()
	if len(px.Groups) > 0 {
		main, _ := mainGroup(px, st)
		inMain := map[string]bool{}
		if main.Type == model.GroupSelect {
			for _, n := range main.All {
				inMain[n] = true
			}
		}
		groups := map[string]bool{}
		chains := api.ProxyChains()
		for _, g := range px.Groups {
			groups[g.Name] = true
			if g.Hidden || (g.Name == "GLOBAL" && st.Mode != model.ModeGlobal) {
				continue
			}
			name := g.Name
			sub := i18n.Tn(len(g.All), "%s · %d 个节点", env.GroupTypeName(g.Type), len(g.All))
			now := g.Now
			if profile.IsChainClone(now) { // the path it stands for, as in 代理; none where the chain is gone
				ch, _, _, _ := profile.ChainHopOf(now, chains)
				now = strings.Join(ch.Hops, " → ")
			}
			if now != "" {
				sub = env.GroupTypeName(g.Type) + " · " + now
			}
			add(palGroups, "proxies", g.Name, sub, "group "+string(g.Type), func() { s.navigate(env.Proxies, name) })
		}
		names := make([]string, 0, len(px.Proxies))
		for n := range px.Proxies {
			if !groups[n] && n != "DIRECT" && n != "REJECT" && n != "REJECT-DROP" && n != "PASS" && n != "COMPATIBLE" && !profile.IsChainClone(n) {
				names = append(names, n)
			}
		}
		sort.Strings(names)
		for _, n := range names {
			p := px.Proxies[n]
			name := n
			sub := env.ProtoName(p.Type)
			if p.Delay > 0 {
				sub += " · " + strconv.Itoa(p.Delay) + " ms"
			}
			if inMain[n] && main.Now != n {
				group := main.Name
				sub += " · " + i18n.Tf("切换「%s」到此节点", group)
				add(palNodes, "proxies", n, sub, p.Provider, func() {
					s.try(i18n.T("节点没有切换"), func() error { return api.SelectProxy(group, name) }, i18n.Tf("已切换到 %s", name))
				})
				continue
			}
			if main.Now == n {
				sub += " · " + i18n.T("当前节点")
			}
			add(palNodes, "proxies", n, sub, p.Provider, func() { s.navigate(env.Proxies, env.QueryArg(name)) })
		}
	}

	// Subscriptions.
	for _, sub := range api.Subscriptions() {
		id, name := sub.ID, sub.Name
		if sub.Current {
			add(palSubs, "subs", sub.Name, i18n.T("当前订阅"), "subscription", func() { s.navigate(env.Subs, "") })
			continue
		}
		add(palSubs, "subs", sub.Name, i18n.T("切换到此订阅"), "subscription", func() {
			s.try(switchFailed(), func() error { return api.UseSubscription(id) }, i18n.Tf("已切换到订阅「%s」", name))
		})
	}

	// Custom rules.
	for _, r := range api.CustomRules() {
		payload := r.Payload
		add(palRules, "rules", r.Type+","+r.Payload, "→ "+r.Target, "rule", func() { s.navigate(env.Rules, env.QueryArg(payload)) })
	}
	return out
}

// goos reports the OS flavor configured on the shell (defaulting to runtime.GOOS).
func (s *Shell) goos() string {
	switch {
	case s.opts.Mac:
		return "darwin"
	case s.opts.Windows:
		return "windows"
	case s.opts.Linux:
		return "linux"
	default:
		return runtime.GOOS
	}
}

// nextTheme cycles appearance: system → light → dark → system.
func nextTheme(cur string) (nextVal, curName, nextName string) {
	switch cur {
	case "light":
		return "dark", i18n.T("浅色"), i18n.T("深色")
	case "dark":
		return "system", i18n.T("深色"), i18n.T("跟随系统")
	default:
		return "light", i18n.T("跟随系统"), i18n.T("浅色")
	}
}

func hasUpdatableProxyProviders(ps []model.ProxyProvider) bool {
	for _, p := range ps {
		if !strings.EqualFold(p.VehicleType, "Inline") && !strings.EqualFold(p.VehicleType, "Compatible") {
			return true
		}
	}
	return false
}

func hasUpdatableRuleProviders(ps []model.RuleProvider) bool {
	for _, p := range ps {
		if !strings.EqualFold(p.VehicleType, "Inline") {
			return true
		}
	}
	return false
}

// pageTitleKeys are the i18n keys of env.Title, for matching the page
// names in both languages.
var pageTitleKeys = map[env.Page]string{env.Overview: "概览", env.Proxies: "代理", env.Subs: "订阅", env.Conns: "连接",
	env.Logs: "日志", env.Rules: "规则|页", env.Net: "网络", env.Stats: "统计", env.Probe: "检测", env.Capture: "抓包", env.Aggregate: "聚合订阅|页", env.Settings: "设置"}

// searchInItems are the "在…中搜索" items for query: the pages that have
// a search field, opened filtered by it.
func (s *Shell) searchInItems(query string) []palItem {
	pages := []env.Page{env.Proxies, env.Conns, env.Logs, env.Rules, env.Stats}
	if s.captureShown() {
		pages = append(pages, env.Capture)
	}
	out := make([]palItem, 0, len(pages))
	for _, p := range pages {
		page := p
		out = append(out, palItem{group: palSearchIn, icon: "search", title: i18n.Tf("在「%s」中搜索「%s」", env.Title(p), query),
			run: func() { s.navigate(page, env.QueryArg(query)) }})
	}
	return out
}

// palFilter returns the items matching query, best first within each
// group and at most palPerGroup of each; an empty query keeps the pages
// and actions.
func palFilter(items []palItem, query string) []palItem {
	q := strings.ToLower(strings.TrimSpace(query))
	words := strings.Fields(q)
	var out []palItem
	for _, it := range items {
		if len(words) == 0 {
			if it.group == palPages || it.group == palActions {
				out = append(out, it)
			}
			continue
		}
		ok := true
		for _, w := range words {
			if !strings.Contains(it.match, w) {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		title := strings.ToLower(it.title)
		switch {
		case title == q:
			it.score = 4
		case strings.HasPrefix(title, q):
			it.score = 3
		case strings.Contains(title, q):
			it.score = 2
		default:
			it.score = 1
		}
		out = append(out, it)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].group != out[j].group {
			return out[i].group < out[j].group
		}
		return out[i].score > out[j].score
	})
	if len(words) == 0 {
		return out
	}
	// Groups whose best match is the title itself come first, so that a
	// node or setting typed in full is the default (Enter) item.
	capped := out[:0:0]
	count := map[int]int{}
	for _, it := range out {
		if count[it.group] < palPerGroup {
			count[it.group]++
			capped = append(capped, it)
		}
	}
	best := map[int]int{}
	for _, it := range capped {
		best[it.group] = max(best[it.group], it.score)
	}
	sort.SliceStable(capped, func(i, j int) bool {
		bi, bj := best[capped[i].group], best[capped[j].group]
		if bi != bj {
			return bi > bj
		}
		return false
	})
	return capped
}

// What the search takes of the window's height besides its results: the room
// for its field, the gap under that, and what is free over and under the panel.
const (
	palField = 60
	palGap   = 8
	palRoom  = 21
)

// paletteDialog draws the global search while it is open.
func (s *Shell) paletteDialog(c *ui.Context) {
	if !s.pal.open {
		if s.pal.items != nil || s.pal.shown != nil || s.pal.shownOK {
			s.pal.items, s.pal.shown, s.pal.shownOK, s.pal.shownQuery = nil, nil, false, ""
		}
		return
	}
	if s.pal.items == nil {
		s.pal.items = s.palItems(c.Services())
		s.pal.shownOK = false
	}
	if !s.pal.shownOK || s.pal.shownQuery != s.pal.query {
		shown := palFilter(s.pal.items, s.pal.query)
		if q := strings.TrimSpace(s.pal.query); q != "" {
			shown = append(shown, s.searchInItems(q)...)
		}
		s.pal.shown = shown
		s.pal.shownQuery = s.pal.query
		s.pal.shownOK = true
	}
	shown := s.pal.shown
	if s.pal.sel >= len(shown) {
		s.pal.sel = max(len(shown)-1, 0)
	}

	panel := env.Modal(c, &s.pal.open, func() {
		k := env.Tokens(c)
		ui.Column(c).Width(env.DialogWidth(c, 560)).Gap(palGap).MinHeight(0).Shrink(1).Children(func() {
			field := env.SearchBox(c.Key("pal-q"), &s.pal.query, i18n.T("搜索页面、操作、设置、节点、订阅…")).
				Label(i18n.T("全局搜索")).Background(env.Groove(c)).NoShadow().AutoFocus()
			// ↑ ↓ move the highlight; the field leaves them (one line).
			if field.Shortcut(0, ui.KeyDown) {
				s.pal.sel = min(s.pal.sel+1, max(len(shown)-1, 0))
				s.pal.moved = true
			}
			if field.Shortcut(0, ui.KeyUp) {
				s.pal.sel = max(s.pal.sel-1, 0)
				s.pal.moved = true
			}
			if field.Changed() {
				s.pal.sel = 0
			}
			if field.Submitted() {
				s.pal.enter = true
			}
			list := ui.Scroll(c.Key("pal-list")).MaxHeight(env.DialogMaxHeight(c, palField)).MinHeight(0).Shrink(1)
			list.Children(func() {
				if len(shown) == 0 {
					s.env.Kit.Empty(c, "search", i18n.T("没有找到匹配的结果"), "", nil)
					return
				}
				last := -1
				for i, it := range shown {
					if it.group != last {
						last = it.group
						env.Text(c, env.TextMini, i18n.T(palGroupNames[it.group])).TextColor(k.Muted).Padding(8, 12, 4, 12)
					}
					if s.palRow(c, i, it) {
						// Not the row: other results may take its place.
						list.Focus(ui.FocusOptions{PreventScroll: true}) // the keyboard goes
					}
				}
			})
		})
	})
	if panel.Valid() && env.FormOf(c) != env.FormPhone {
		// Only its end moves with the results: its top is where it is in the
		// middle with as many as there is room for.
		top, _, _, _ := c.SafeArea()
		panel.MarginTop(top + palRoom + (palField-palGap-env.Sizes(c).Control)/2).MarginBottom(ui.Auto)
	}
	s.pal.moved = false
	if s.pal.enter {
		s.pal.enter = false
		if s.pal.sel < len(shown) {
			s.palRun(c, shown[s.pal.sel], env.LookFrom{Key: true})
		}
	}
}

// palRow draws a result, and reports whether a finger's press on it ended
// without choosing it, as one that turned into scrolling does.
func (s *Shell) palRow(c *ui.Context, i int, it palItem) (gone bool) {
	k, sz := env.Tokens(c), env.Sizes(c)
	row := env.ClickableRow(c.Key("pal:"+strconv.Itoa(it.group)+":"+it.title+"|"+it.sub), it.title).
		Gap(10).Padding(4, 12).MinHeight(sz.MenuItem).Radius(sz.FieldRadius).AlignItems(ui.Center).FocusRingOffset(-2).Description(it.sub)
	hoverGround(c, row, sz.FieldRadius)
	muted := k.Muted
	if i == s.pal.sel {
		// Muted is too faint on Selected.
		row.Background(k.FloatSelected)
		muted = k.Text
		if s.pal.moved {
			row.ScrollIntoView()
		}
	}
	row.Children(func() {
		if it.icon != "" {
			ui.Box(c).Shrink(0).TextColor(muted).Children(func() { s.env.Kit.Icon(c, it.icon, sz.IconInline) })
		}
		title := env.Text(c, env.TextBody, it.title).SingleLine().Shrink(1).MinWidth(0).Tooltip(env.Shown(it.title))
		if it.group == palNodes {
			env.NodeName(c, title)
		}
		if it.sub != "" {
			sub := env.Text(c, env.TextCaption, it.sub).TextColor(muted).SingleLine().Shrink(1).MinWidth(0).Tooltip(env.Shown(it.sub))
			if it.group == palGroups || it.group == palRules { // it ends with a node
				env.NodeName(c, sub)
			}
		}
	})
	// A finger's press leaves the focus in the field, else what an input method
	// composes there would become its value, and other results take the place
	// of the one pressed.
	touch := env.FormOf(c) != env.FormDesktop
	if touch {
		row.KeepFocus()
	}
	_, down := row.PressedButton()
	key := it.look != "" && env.ByKey(row)
	switch {
	case row.Clicked():
		s.palRun(c, it, env.LookFrom{On: row.Bounds(), Key: key})
	case down && touch:
		s.pal.pressed = row.ID()
	case s.pal.pressed == row.ID():
		s.pal.pressed = 0
		return true
	}
	return false
}

// palRun closes the search and runs it, chosen as from says.
func (s *Shell) palRun(c *ui.Context, it palItem, from env.LookFrom) {
	s.pal.open = false
	s.pal.query = ""
	if it.look != "" {
		from.Out = env.MotionDialogOut.Duration
		s.env.ChangeLook(c, from, it.look)
	}
	if it.run != nil {
		it.run()
	}
	s.Redraw()
}

// try runs a command of the search: failed is the title of one that fails, ok
// what is said of one that went through, "" for nothing.
func (s *Shell) try(failed string, job func() error, ok string) {
	var done func()
	if ok != "" {
		done = func() { s.toast(env.Note{Title: ok}) }
	}
	s.env.Try(failed, job, done)
}
