// 更多, the last tab of a phone (docs/phone-ui.md): the pages without a tab of
// their own, in the sidebar's groups, under a search field.

package view

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/settings"
)

// What 更多 shows that is no env.Page: its own list, and the list of 设置's
// sections. Their names are the keys of their scroll states and containers.
const (
	phoneMorePage     env.Page = "phone-more"
	phoneSettingsPage env.Page = "phone-settings"
)

// phoneSettingsTabs are the settings sections 设置 lists: TUN (the VPN is
// the phone's TUN) and Agent (no local API on a phone) are left out.
var phoneSettingsTabs = []string{"general", "proxy", "dns", "sniffer", "override", "kernel", "advanced", "sync"}

// phoneMore is 更多. The shell keeps it among its pages (Shell.more).
type phoneMore struct {
	s     *Shell
	query string
	// settings: the list of 设置's sections shows, pushed over 更多's.
	settings bool
	// direct: the page shown lies deeper in 设置, and a row opened it at once.
	// Back leads here, past the levels between.
	direct bool
}

// more returns 更多, made on first use; its Topics have the list follow what
// its rows say.
func (s *Shell) more() *phoneMore {
	if m, ok := s.pageIfCreated(phoneMorePage).(*phoneMore); ok {
		return m
	}
	m := &phoneMore{s: s}
	s.pagesMu.Lock()
	defer s.pagesMu.Unlock()
	s.pages[phoneMorePage] = m
	s.topics[phoneMorePage] = map[app.Topic]bool{app.TopicLogs: true, app.TopicSubs: true, app.TopicNet: true, app.TopicCapture: true}
	s.topics[phoneSettingsPage] = map[app.Topic]bool{}
	return m
}

// moreRow is a row of 更多: where it leads, and, at its end, what there needs
// the user, "" for nothing.
type moreRow struct {
	key, icon, title string
	alert            string
	open             func()
}

// groups are 更多's rows, a card each.
func (m *phoneMore) groups() [][]moreRow {
	s := m.s
	page := func(p env.Page) moreRow {
		return moreRow{key: string(p), icon: pageIcons[string(p)], title: env.Title(p), alert: m.alert(p),
			open: func() { s.navigate(p, "") }}
	}
	direct := func(arg string) func() {
		return func() {
			s.navigate(env.Settings, arg)
			m.direct = true
		}
	}
	set := page(env.Settings)
	set.open = func() { s.phoneShowHub(true) }
	activity := []moreRow{page(env.Capture), page(env.Logs), page(env.Rules)}
	if !s.captureShown() {
		activity = activity[1:]
	}
	groups := [][]moreRow{
		{page(env.Aggregate)},
		activity,
		{page(env.Net), page(env.Stats), page(env.Probe)},
	}
	if env.Material() {
		battery := moreRow{key: "battery", icon: "battery", title: i18n.T("电池"),
			open: direct("general#" + i18n.T("电池策略"))}
		if b := s.api.AndroidBatteryStatus(); b.Supported && !b.IgnoringOptimizations {
			battery.alert = i18n.T("受限")
		}
		groups = append(groups, []moreRow{
			{key: "apps", icon: "apps", title: i18n.T("分应用代理"), open: direct("proxy:app-proxy")},
			battery,
		})
	}
	return append(groups, []moreRow{set})
}

// alert is what needs the user on page p, from what the service already
// knows: nothing is asked for it.
func (m *phoneMore) alert(p env.Page) string {
	api := m.s.api
	switch p {
	case env.Aggregate:
		for _, sub := range api.Subscriptions() {
			if sub.Source == model.SourceAggregate && sub.LastError != "" {
				return i18n.T("更新失败")
			}
		}
	case env.Capture:
		if m.s.sbCap.Enabled {
			return i18n.T("解密中")
		}
	case env.Logs:
		n := 0
		for _, l := range api.Logs() {
			if l.Level == "error" {
				n++
			}
		}
		if n > 0 {
			return i18n.Tn(n, "%d 个错误", n)
		}
	case env.Probe:
		leak := api.LeakCheck()
		for _, it := range leak.Items {
			if it.Status == model.LeakFail && leak.Stale == "" {
				return i18n.T("泄漏")
			}
		}
	case env.Settings:
		if m.s.newVersion() != "" {
			return i18n.T("有新版本")
		}
	}
	return ""
}

// View draws 更多's list, or what of it the search leaves.
func (m *phoneMore) View(c *ui.Context) {
	query := strings.ToLower(strings.TrimSpace(m.query))
	m.list(c, phoneMorePage, func() {
		env.SearchBox(c.Key("search"), &m.query, i18n.T("搜索页面")).FillWidth()
		found := false
		for i, rows := range m.groups() {
			shown := rows[:0:0]
			for _, r := range rows {
				if strings.Contains(strings.ToLower(r.title), query) {
					shown = append(shown, r)
				}
			}
			if len(shown) > 0 {
				found = true
				m.card(c.Key(i), shown)
			}
		}
		if !found {
			env.Text(c, env.TextBody, i18n.T("没有匹配的页面")).TextColor(env.Tokens(c).Muted).TextAlign(ui.Center).Padding(24, 0)
		}
	})
}

// sections draws the list of 设置's sections.
func (m *phoneMore) sections(c *ui.Context) {
	rows := make([]moreRow, len(phoneSettingsTabs))
	for i, key := range phoneSettingsTabs {
		rows[i] = moreRow{key: key, icon: settingsIcons[key], title: settings.TabTitleOf(key),
			open: func() { m.s.navigate(env.Settings, key) }}
	}
	m.list(c, phoneSettingsPage, func() { m.card(c, rows) })
}

// settingsIcons are the icons of 设置's sections.
var settingsIcons = map[string]string{
	"general": "settings", "proxy": "proxies", "dns": "net", "sniffer": "search",
	"override": "doc", "kernel": "power", "advanced": "bolt", "sync": "refresh",
}

// list is the scrolling column both lists are in.
func (m *phoneMore) list(c *ui.Context, key env.Page, body func()) {
	z := env.Sizes(c)
	m.s.env.Scroll(c, key).Fill().Children(func() {
		ui.Column(c).FillWidth().Gap(z.CardGap).Padding(11, z.PagePad, 12, z.PagePad).Children(body)
	})
}

// card draws a group of rows.
func (m *phoneMore) card(c *ui.Context, rows []moreRow) {
	k, z := env.Tokens(c), env.Sizes(c)
	env.Card(c).Clip().Dividers(1, k.Hair).Children(func() {
		for _, r := range rows {
			row := ui.ButtonBase(c.Key(r.key)).Row().FillWidth().MinHeight(z.SettingRow).Padding(8, z.CardPad).Gap(14).
				AlignItems(ui.Center).Justify(ui.Start).Label(r.title).Description(r.alert).Cursor(ui.CursorPointer)
			if row.Pressed() {
				row.Background(k.Hover)
			}
			row.Children(func() {
				ui.Icon(c, Icon(r.icon)).Size(z.Icon, z.Icon).Shrink(0).TextColor(k.Nav)
				// With large text, the alert goes under the title.
				ui.Row(c).Grow(1).Basis(0).MinWidth(0).Wrap().Gap(4).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
					env.Text(c, env.TextBodyStrong, r.title)
					if r.alert != "" {
						env.Text(c, env.TextCaption, r.alert).TextColor(k.Muted)
					}
				})
				ui.Icon(c, Icon("chevron")).Size(z.IconInline-6, z.IconInline-6).Shrink(0).TextColor(k.Muted)
			})
			if row.Clicked() {
				r.open()
			}
		}
	})
}
