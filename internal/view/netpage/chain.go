package netpage

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// ---- the chain to the internet ----

// hop is a stretch of the chain: the latency measured over it and what was
// measured. ms is 0 where there is nothing to show, -1 where the node, or
// every site, did not answer.
type hop struct {
	ms   int
	what string
}

// hops are the chain's stretches: 本机 → 路由器, then on to the node and the
// internet, or straight to the internet when node is "" (no node in the
// way). Only what the service has already is shown: nothing is measured to
// the router; the node's delay; and the connectivity results, through the
// proxy or direct.
func (p *Page) hops(node string) []hop {
	// The stretch to the internet, read with the site it was measured to.
	internet := func(ms int, to, way string) hop {
		if ms < 0 {
			to = way
		}
		return hop{ms, to}
	}
	sites := p.shownSites()
	if node == "" {
		site, ms := quickest(sites, func(s model.SiteCheck) int { return s.Direct })
		return []hop{{}, internet(ms, i18n.Tf("直连访问 %s", site), i18n.T("直连"))}
	}
	site, ms := quickest(sites, func(s model.SiteCheck) int { return s.ViaProxy })
	return []hop{{}, {p.e.API.Proxies().Proxies[node].Delay, i18n.T("节点延迟")},
		internet(ms, i18n.Tf("经代理访问 %s", site), i18n.T("经代理"))}
}

// quickest is the site that answered first and the latency to it. One that
// does not answer says nothing of the way to the internet: ms is -1 only when
// none does, and 0 while none has but some has no result yet.
func quickest(sites []model.SiteCheck, result func(model.SiteCheck) int) (name string, ms int) {
	failed := 0
	for _, s := range sites {
		switch r := result(s); {
		case r > 0 && (ms == 0 || r < ms):
			name, ms = s.Name, r
		case r == -1:
			failed++
		}
	}
	if ms == 0 && failed > 0 && failed == len(sites) {
		ms = -1
	}
	return name, ms
}

// chain is the card on top of 概况: names and latencies only, the addresses
// being in the cards under it.
func (p *Page) chain(c *ui.Context, st model.Status, main *model.ExitRoute) {
	node := ""
	if main != nil && st.Core == model.CoreRunning && st.Mode != model.ModeDirect {
		node = main.Node
	}
	hops := p.hops(node)
	// A name of our own is not broken inside a word; a node's, of any
	// length, gives way.
	type stop struct {
		icon, name string
		accent     bool
		least      float32
	}
	own := func(icon, name string) stop {
		s := stop{icon: icon, name: name}
		for _, word := range strings.Fields(name) {
			s.least = max(s.least, textW(c, env.TextMini, word))
		}
		return s
	}
	stops := []stop{own("sidebar", i18n.T("本机")), own("net", i18n.T("路由器"))}
	if node != "" {
		stops = append(stops, stop{icon: "server", name: node, accent: true})
	}
	stops = append(stops, own("proxies", i18n.T("互联网")))

	k, z := env.Tokens(c), env.Sizes(c)
	tile, widest, pad, gap := float32(52), float32(120), z.CardPadWide, float32(6)
	if p.e.Phone {
		tile, widest, pad, gap = 40, 72, 12, 0
	}
	// Where the names and the numbers do not fit side by side, the chain
	// runs down the card.
	down := env.TextScale(c) > sideBySide
	if p.e.Phone {
		_, right, _, left := c.SafeArea()
		room, _ := c.Size()
		room -= left + right + 2*z.PagePad + 2*pad
		for _, s := range stops {
			room -= max(tile, s.least)
		}
		for _, h := range hops {
			room -= hopW(c, h)
		}
		down = down || room < 0
	}
	face := func(s stop) {
		bg, fg := k.Track, k.Nav
		if s.accent {
			bg, fg = k.AccentSoft, k.AccentText
		}
		ui.Box(c).Size(tile, tile).Shrink(0).Center().Radius(z.FieldRadius).Background(bg).TextColor(fg).
			AccessHidden(true).Children(func() { p.e.Kit.Icon(c, s.icon, env.TabIcon) })
	}
	env.Card(c).Shrink(0).Padding(pad).Children(func() {
		if down {
			ui.Column(c).Gap(4).Children(func() {
				for i, s := range stops {
					if i > 0 {
						p.drop(c, hops[i-1], tile)
					}
					ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
						face(s)
						env.Text(c, env.TextMini, s.name).Grow(1).Basis(0).MinWidth(0)
					})
				}
			})
			return
		}
		ui.Row(c).Gap(gap).AlignItems(ui.Start).Justify(ui.Center).Children(func() {
			for i, s := range stops {
				if i > 0 {
					p.stretch(c, hops[i-1], tile)
				}
				ui.Column(c).Gap(8).AlignItems(ui.Center).MinWidth(max(tile, s.least)).MaxWidth(max(widest, s.least)).Shrink(1).Children(func() {
					face(s)
					name := env.Text(c, env.TextMini, s.name).MaxWidthPercent(100).TextAlign(ui.Center)
					if p.e.Phone { // it wraps: there is no pointer for a tip
						name.MaxLines(2).TruncateMiddle()
					} else {
						env.NodeName(c, name).Tooltip(env.Shown(s.name))
					}
				})
			}
		})
	})
}

// sideBySide is the largest text scale at which the chain runs across its
// card and the sites are a table; above it both are laid out downwards.
const sideBySide = 1.2

// textW is the width s takes on one line at level l, digits as env.Num sets
// them, and a little for rounding.
func textW(c *ui.Context, l env.TextLevel, s string) float32 {
	size, weight := env.TextStyle(c, l)
	w, _ := c.MeasureText(0, ui.Span{Text: s, Size: size, Weight: weight, Features: "tnum"})
	return w + 1
}

// hopW is the least width of a hop drawn across: its number is whole.
func hopW(c *ui.Context, h hop) float32 {
	if h.ms == 0 {
		return 16
	}
	return max(16, textW(c, env.TextMini, hopText(h)))
}

// latency draws a hop's number in the tone of its delay, and returns the
// colour of its line.
func latency(c *ui.Context, h hop) ui.Color {
	if h.ms == 0 {
		return env.Tokens(c).Line
	}
	tone := env.ToneOf(c, env.DelayKind(h.ms))
	text := hopText(h)
	env.Num(c, env.TextMini, text).TextColor(tone.Text).SingleLine().Shrink(0).
		Label(i18n.Tf("%s：%s", h.what, text)).Tooltip(h.what)
	return tone.Dot
}

// hopText is a hop's number as written.
func hopText(h hop) string {
	if h.ms < 0 {
		return i18n.T("无法访问")
	}
	return env.FmtDelay(h.ms, false)
}

// stretch draws a hop: a line, and over it its latency, if it has one. It is
// never narrower than the number: the names give way.
func (p *Page) stretch(c *ui.Context, h hop, high float32) {
	ui.Column(c).Grow(1).Basis(0).MinWidth(hopW(c, h)).Height(high).Gap(4).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
		if h.ms == 0 {
			ui.Box(c).Height(14)
		}
		col := latency(c, h)
		ui.Box(c).Height(2).AlignSelf(ui.Stretch).Radius(env.RadiusFull).Background(col)
	})
}

// drop is a hop of the chain that runs down: the line under the icons, its
// latency beside it.
func (p *Page) drop(c *ui.Context, h hop, tile float32) {
	ui.Row(c).Gap(12).AlignItems(ui.Center).MinHeight(24).Children(func() {
		var line ui.Element
		ui.Column(c).Width(tile).AlignSelf(ui.Stretch).AlignItems(ui.Center).Shrink(0).Children(func() {
			line = ui.Box(c).Width(2).Grow(1).Radius(env.RadiusFull)
		})
		line.Background(latency(c, h))
	})
}
