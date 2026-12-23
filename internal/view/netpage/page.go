// Package netpage is the 网络 page (docs/design.md §5.7): the passive
// state of this machine and its connection, in three tabs. 概况: where
// the direct and the proxied traffic come out, the local network and the
// proxy status, each status linking to where it is configured; 连通性:
// site connectivity; DNS: the effective DNS and the query tool. It never
// calls a third-party service; the on-demand checks are on 检测.
package netpage

import (
	"strings"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/colwidth"
	"lanflow/internal/view/env"
)

// Tabs of the page.
const (
	tabOverview = iota
	tabConn
	tabDNS
)

// tabKeys are the stored names of the tabs (model.UIState.NetTab), by tab.
var tabKeys = []string{"overview", "connectivity", "dns"}

// tabFromKey is the tab stored as k; the first one for "" or a key it
// does not know.
func tabFromKey(k string) int {
	for i, v := range tabKeys {
		if v == k {
			return i
		}
	}
	return tabOverview
}

// Page holds page-local UI state.
type Page struct {
	e *env.Env

	tab    int
	loaded bool // tab restored from API.UIState

	dnsName string
	dnsType string
	// querying is set by query on the UI thread and cleared by its job.
	querying atomic.Bool

	addOpen         bool
	addName, addURL string
	addErr          string
	addSession      int
	sites           ui.ListState
	sitesCols       colwidth.FittedCols

	// The effective DNS and sniffer settings (the service parses the
	// subscription's YAML for them) are read again only when the
	// settings or the status change.
	effStale   *env.Stale
	effDNS     model.EffectiveDNS
	effSniffer model.EffectiveSniffer
	snifferOn  bool

	mu     sync.Mutex // guards the fields below, written by jobs
	dnsRes *model.DNSResult
	dnsErr string
	toast  string
}

// New returns the page.
func New(e *env.Env) *Page {
	return &Page{e: e, dnsName: "www.google.com", dnsType: "A",
		effStale: env.Watch(e.API, app.TopicSettings, app.TopicStatus)}
}

// restore loads the remembered tab once.
func (p *Page) restore() {
	if p.loaded {
		return
	}
	p.loaded = true
	p.tab = tabFromKey(p.e.API.UIState().NetTab)
}

// persist remembers the tab across restarts.
func (p *Page) persist() {
	key := tabKeys[p.tab]
	p.e.SaveUIState("net", func(u *model.UIState) { u.NetTab = key })
}

// PhoneActions puts the retest icon button in the phone top bar on Android Material.
func (p *Page) PhoneActions(c *ui.Context) {
	e := p.e
	if !e.Phone || !env.Material() {
		return
	}
	for _, s := range e.API.Sites() {
		if s.ViaProxy == -2 || s.Direct == -2 {
			ui.Box(c).Size(env.TouchSize, env.TouchSize).Center().Children(func() {
				ui.Spinner(c).Label(i18n.T("测试中…"))
			})
			return
		}
	}
	if env.IconButton(c, e.Kit, "refresh", i18n.T("重新测试")).Clicked() {
		p.retest()
	}
}

// View draws the whole content area including the header.
func (p *Page) View(c *ui.Context) {
	e, t := p.e, c.Theme()
	p.flushToast()
	p.restore()
	st := e.API.Status()
	running := st.Core == model.CoreRunning
	sites := e.API.Sites()
	testing := false
	for _, s := range sites {
		if s.ViaProxy == -2 || s.Direct == -2 {
			testing = true
		}
	}
	ui.Column(c).Fill().Children(func() {
		if !(e.Phone && env.Material()) {
			e.Kit.Header(c, i18n.T("网络"), "", func() {
				if testing {
					ui.Row(c).Gap(6).Children(func() {
						ui.Spinner(c)
						ui.Text(c, i18n.T("测试中…")).TextColor(t.TextMuted)
					})
					return
				}
				retest := ui.Button(c, "").Label(i18n.T("重新测试")).Tooltip(i18n.T("重新读取本机网络、公网地址和网站连通性")).Children(func() {
					e.Kit.Icon(c, "refresh", 13)
					ui.Text(c, i18n.T("重新测试"))
				}).OnClick(p.retest)
				if env.PhoneUI && e.Phone {
					retest.MinHeight(env.TouchSize)
				}
			})
		}
		// Three tabs (docs/design.md §5.7). 概况: the exit cards on top,
		// the local network and the proxy status side by side below;
		// 连通性: the site table taking the whole height; DNS: the
		// effective DNS and the query tool.
		body := ui.Column(c).Grow(1).Padding(0, 24, 20, 24).Gap(12).Clip()
		if e.Phone {
			body.Padding(0, 16, 16, 16)
			if env.Material() {
				body.Padding(4, 16, 16, 16)
			}
		}
		body.Children(func() {
			if env.PhoneUI && e.Phone {
				if env.Segmented(c, "net-tabs", &p.tab, i18n.T("概况"), i18n.T("连通性"), "DNS").Label(i18n.T("网络分栏")).Changed() {
					p.persist()
				}
			} else {
				tabs := ui.Segmented(c.Key("tabs"), &p.tab, i18n.T("概况"), i18n.T("连通性"), "DNS").Label(i18n.T("网络分栏"))
				if !e.Phone {
					tabs.AlignSelf(ui.Start)
				}
				if tabs.Changed() {
					p.persist()
				}
			}
			switch p.tab {
			case tabConn:
				p.sitesSection(c, t, sites, running)
			case tabDNS:
				p.dnsTab(c, t, running)
			default:
				p.overviewTab(c, t, st)
			}
		})
	})
	p.addDialog(c, t)
}

// overviewTab is 概况: the two exit cards, then 本机网络 and 代理状态
// side by side. It scrolls when the window is too short for it.
func (p *Page) overviewTab(c *ui.Context, t *ui.Theme, st model.Status) {
	net := p.e.API.NetInfo()
	if p.e.Phone {
		p.phoneOverview(c, t, st, net)
		return
	}
	ui.Scroll(c.Key("overview")).Grow(1).Gap(16).Children(func() {
		ui.Row(c).Gap(16).AlignItems(ui.Stretch).Shrink(0).Children(func() {
			p.directCard(c, t, net)
			p.exitCard(c, t, st)
		})
		ui.Row(c).Gap(16).AlignItems(ui.Stretch).Shrink(0).Children(func() {
			ui.Column(c).Grow(1).Basis(0).Children(func() { p.localSection(c, t, net) })
			ui.Column(c).Grow(1).Basis(0).Children(func() { p.proxySection(c, t, st) })
		})
	})
}

// phoneOverview is 概况 on a phone: the exit cards and the two groups in
// one column that scrolls.
func (p *Page) phoneOverview(c *ui.Context, t *ui.Theme, st model.Status, net model.NetInfo) {
	ui.Scroll(c.Key("overview")).Grow(1).Gap(16).Children(func() {
		// In a row a card's basis is its width; its height follows its
		// content.
		ui.Row(c).AlignItems(ui.Stretch).Shrink(0).Children(func() { p.directCard(c, t, net) })
		ui.Row(c).AlignItems(ui.Stretch).Shrink(0).Children(func() { p.exitCard(c, t, st) })
		ui.Column(c).Shrink(0).Children(func() { p.localSection(c, t, net) })
		ui.Column(c).Shrink(0).Children(func() { p.proxySection(c, t, st) })
	})
}

// dnsTab is the DNS tab: the DNS in effect, linking to Settings › DNS,
// and the query tool.
func (p *Page) dnsTab(c *ui.Context, t *ui.Theme, running bool) {
	p.effective()
	ui.Column(c).Grow(1).Gap(16).Children(func() {
		cur := ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(0, 4).Shrink(0)
		if p.e.Phone {
			cur.Wrap()
		}
		cur.Children(func() {
			ui.Text(c, i18n.T("当前 DNS")).FontSize(12).TextColor(t.TextMuted).SingleLine().Shrink(0)
			val := ui.Text(c, dnsStatusText(p.effDNS)).FontSize(12).Shrink(1)
			if !p.e.Phone {
				val.SingleLine()
			}
			if l := p.e.GoLink(c, i18n.T("更改"), i18n.Tf("更改%s", "DNS"), env.Settings, "dns"); p.e.Phone {
				l.Padding(16, 12)
			}
		})
		p.dnsSection(c, t, running)
	})
}

// sectionTitle is a group heading: bold title, muted note and, right
// aligned, what tools builds.
func sectionTitle(c *ui.Context, t *ui.Theme, title, note string, tools func()) {
	ui.Row(c).Gap(6).AlignItems(ui.Baseline).Padding(0, 4).Shrink(0).Children(func() {
		ui.Text(c, title).FontWeight(600).SingleLine().Shrink(0)
		if note != "" {
			ui.Text(c, note).FontSize(11).TextColor(t.TextMuted).SingleLine().Shrink(1)
		}
		ui.Spacer(c)
		if tools != nil {
			ui.Row(c).Gap(6).AlignItems(ui.Baseline).Shrink(0).Children(tools)
		}
	})
}

// panel is a rounded surface holding compact key-value lines: the
// 本机网络 and 代理状态 groups (docs/design.md §5.7 wireframe). It fills
// the height of its column, so the two side by side end level.
func (p *Page) panel(c *ui.Context, t *ui.Theme, title string, body func()) {
	ui.Column(c).Gap(6).Grow(1).Children(func() {
		sectionTitle(c, t, title, "", nil)
		ui.Column(c).Grow(1).Padding(10, 12).Gap(6).Radius(10).Background(t.Surface).Border(1, t.Border).Children(body)
	})
}

// kvGrid lays key-value pairs out two per line: the labels as wide as
// their text, the values sharing the rest. body builds them with kvCell.
func (p *Page) kvGrid(c *ui.Context, body func()) {
	if p.e.Phone {
		// One pair per line on a phone, the values wrapping.
		ui.Grid(c).ColumnTracks(ui.FitContent(), ui.Fr(1)).GapX(12).GapY(6).AlignItems(ui.Center).Children(body)
		return
	}
	ui.Grid(c).ColumnTracks(ui.FitContent(), ui.Fr(1), ui.FitContent(), ui.Fr(1)).GapX(8).GapY(6).AlignItems(ui.Center).Children(body)
}

// kvCell is one pair of a kvGrid: the label and the value as two cells;
// extra, if given, follows the value in its cell.
func (p *Page) kvCell(c *ui.Context, t *ui.Theme, k, v string, extra func()) {
	ui.Text(c, k).FontSize(12).TextColor(t.TextMuted).SingleLine()
	if p.e.Phone {
		ui.Row(c).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
			ui.Text(c, v).FontSize(12).FontFeatures("tnum").Selectable().Shrink(1)
			if extra != nil {
				extra()
			}
		})
		return
	}
	cell := ui.Row(c).Gap(6).AlignItems(ui.Center)
	if extra == nil {
		// Off the next pair; a cell with an extra ends its line and needs
		// the room (an English 实测 tag beside a city's name).
		cell.MarginEnd(8)
	}
	cell.Children(func() {
		ui.Text(c, v).FontSize(12).FontFeatures("tnum").Selectable().SingleLine().Shrink(1).Tooltip(v)
		if extra != nil {
			extra()
		}
	})
}

func (p *Page) flushToast() {
	p.mu.Lock()
	msg := p.toast
	p.toast = ""
	p.mu.Unlock()
	if msg != "" {
		p.e.Toast(msg, false)
	}
}

// ---- helpers ----

// flagOf is the flag of a place's country and a space, "" when unknown.
func flagOf(mac bool, pl *model.Place) string {
	if pl == nil {
		return ""
	}
	return env.FlagPrefixFor(mac, pl.Country)
}

func placeName(pl *model.Place) string {
	if pl == nil {
		return i18n.T("未知")
	}
	if pl.City != "" {
		return pl.City
	}
	return pl.Country
}

func placeText(mac bool, pl *model.Place) string {
	if pl == nil {
		return i18n.T("未知")
	}
	return flagOf(mac, pl) + placeName(pl)
}

func ispText(ep model.EndpointInfo) string {
	switch {
	case ep.ISP == "" && ep.ASN == "":
		return "—"
	case ep.ISP == "":
		return ep.ASN
	case ep.ASN == "":
		return ep.ISP
	}
	return ep.ISP + " " + ep.ASN
}

func hostOf(url string) string {
	u := url
	if i := strings.Index(u, "://"); i >= 0 {
		u = u[i+3:]
	}
	if i := strings.IndexAny(u, "/?#"); i >= 0 {
		u = u[:i]
	}
	return u
}

// Topics are the service topics this page's view reads; the shell
// rebuilds it only for these (and its own).
func (p *Page) Topics() []app.Topic {
	return []app.Topic{app.TopicStatus, app.TopicNet, app.TopicSettings, app.TopicExits, app.TopicProxies}
}
