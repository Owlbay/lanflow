// Package netpage is the 网络 page (docs/design.md §5.7): the passive
// state of this machine and its connection, in three tabs. 概况: the way to
// the internet, where the proxied and the direct traffic come out, the local
// network and the proxy status, each status linking to where it is
// configured; 连通性: site connectivity; DNS 查询: the effective DNS and the
// query tool. It never calls a third-party service; the on-demand checks are
// on 检测.
package netpage

import (
	"strings"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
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

	// delayRoom is the widest latency 连通性 had on a phone since the page
	// opened, its text delaySize large (phoneResultW).
	delayRoom, delaySize float32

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
}

// New returns the page.
func New(e *env.Env) *Page {
	return &Page{e: e, dnsName: "www.google.com", dnsType: "A",
		effStale: env.Watch(e.API, app.TopicSettings, app.TopicStatus)}
}

// Hidden lets go of the room the latencies took, when leaving the page.
func (p *Page) Hidden() { p.delayRoom = 0 }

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

// testing reports whether a site check is running.
func (p *Page) testing() bool {
	for _, s := range p.e.API.Sites() {
		if s.ViaProxy == -2 || s.Direct == -2 {
			return true
		}
	}
	return false
}

// View draws the whole content area including the header. On a phone the
// shell's top bar is the header (PhoneActions).
func (p *Page) View(c *ui.Context) {
	e := p.e
	p.restore()
	st := e.API.Status()
	ui.Column(c).Fill().Children(func() {
		if env.PhoneUI && e.Phone {
			p.phoneView(c, st)
			return
		}
		testing := p.testing()
		e.Kit.Header(c, i18n.T("网络"), "", func() {
			env.HeaderTools(c, env.Tools{
				Primary: &env.Btn{Icon: "refresh", Label: i18n.T("重新测试"), Busy: testing, OnClick: func() {
					if !testing {
						p.retest()
					}
				}},
				Left: func() { p.tabSegment(c) },
			})
		})
		z := env.Sizes(c)
		if p.tab == tabOverview {
			p.overviewTab(c, st)
			return
		}
		ui.Column(c).Grow(1).Padding(0, z.PagePad, 20, z.PagePad).Clip().Children(func() {
			if p.tab == tabConn {
				p.sitesSection(c, st.Core == model.CoreRunning)
			} else {
				p.dnsSection(c, st.Core == model.CoreRunning)
			}
		})
	})
	p.addDialog(c)
}

// tabSegment switches the three tabs (docs/design.md §5.7). 概况: the
// chain to the internet, the exit cards, the local network and the proxy
// status; 连通性: the sites; DNS 查询: the effective DNS and the query tool.
func (p *Page) tabSegment(c *ui.Context) {
	items := []string{i18n.T("概况"), i18n.T("连通性"), i18n.T("DNS 查询")}
	env.Segment(c.Key("tabs"), items, p.tab, func(i int) {
		p.tab = i
		p.persist()
		c.Invalidate()
	}).Label(i18n.T("网络分栏"))
}

// overviewTab is 概况 in a window that is not a phone's. It scrolls when
// the window is too short for it.
func (p *Page) overviewTab(c *ui.Context, st model.Status) {
	net := p.e.API.NetInfo()
	z := env.Sizes(c)
	gap := z.CardGap
	ui.Scroll(c.Key("overview")).Grow(1).Basis(0).MinHeight(0).Padding(0, z.PagePad, z.PagePad, z.PagePad).Gap(gap).Children(func() {
		main := p.mainRoute()
		p.chain(c, st, main)
		ui.Row(c).Gap(gap).AlignItems(ui.Stretch).Shrink(0).Children(func() {
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() { p.exitCard(c, st, main) })
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() { p.directCard(c, net) })
		})
		ui.Row(c).Gap(gap).AlignItems(ui.Stretch).Shrink(0).Children(func() {
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() { p.localSection(c, net) })
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() { p.proxySection(c, st) })
		})
	})
}

// card is a card of the page: a muted title, right at its end, then body.
func card(c *ui.Context, title string, right func(), body func()) {
	k, z := env.Tokens(c), env.Sizes(c)
	el := env.Card(c).Shrink(0).Padding(z.CardPad, z.CardPadWide).Gap(6)
	if env.FormOf(c) != env.FormPhone {
		el.Grow(1) // as tall as the card beside it
	}
	el.Children(func() {
		head := ui.Row(c).Gap(8).AlignItems(ui.Center).MinHeight(z.Control)
		if env.FormOf(c) == env.FormTablet {
			// The title is as far from the card's edge as from its sides; the
			// row, as high as a button in it, reaches into the space above.
			size, weight := env.TextStyle(c, env.TextCaption)
			_, high := c.MeasureText(0, ui.Span{Text: title, Size: size, Weight: weight})
			head.Margin(-max(0, (z.Control-high)/2), 0, 0, 0)
		}
		head.Children(func() {
			env.Text(c, env.TextCaption, title).TextColor(k.Muted).Grow(1).Shrink(1).MinWidth(0)
			if right != nil {
				right()
			}
		})
		body()
	})
}

// lines holds a card's key-value lines, a hairline between them.
func lines(c *ui.Context, body func()) {
	ui.Column(c).Dividers(1, env.Tokens(c).Hair).Children(body)
}

// lineHigh is the least height of a key-value line.
const lineHigh = 40

// line is a key-value line: the key, muted, at its start and what value
// builds at its end.
func line(c *ui.Context, key string, value func()) ui.Element {
	row := ui.Row(c).Gap(12).MinHeight(lineHigh).Padding(6, 0).AlignItems(ui.Center)
	row.Children(func() {
		env.Text(c, env.TextCaption, key).TextColor(env.Tokens(c).Muted).Shrink(0)
		ui.Row(c).Gap(8).Grow(1).Basis(0).MinWidth(0).Justify(ui.End).AlignItems(ui.Center).Children(value)
	})
	return row
}

// value is the text of a key-value line, wrapping where it is too long.
func value(c *ui.Context, s string) ui.Element {
	return env.Num(c, env.TextCaption, s).Shrink(1).MinWidth(0).TextAlign(ui.End).Selectable()
}

// ---- helpers ----

func placeName(pl *model.Place) string {
	if pl == nil {
		return i18n.T("未知")
	}
	if pl.City != "" {
		return pl.City
	}
	return pl.Country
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
