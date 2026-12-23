// The rows of the routes: under the map in the 出口 card, or beside it.

package overview

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/view/env"
)

// routesMinH shows two routes.
const routesMinH = 136

// routeCard is the list of routes beside the globe, for the overview until
// its cards are laid out anew with exitsCard.
func (p *Page) routeCard(c *ui.Context, st model.Status, rs []route) {
	// Basis 0: the card takes the height the cards under it leave and
	// scrolls in itself, rather than pushing them out of a short window. It
	// keeps room for two routes; below that the column scrolls (side-cards).
	env.Card(c).Clip().Grow(1).Shrink(1).Basis(0).MinHeight(routesMinH).Children(func() {
		sc := ui.Scroll(c.Key("routes")).Fill()
		h := sc.Bounds().H
		sc.Children(func() {
			ui.Column(c).MinHeight(h).Justify(ui.Center).Children(func() { p.routeRows(c, st, rs, false) })
		})
	})
}

// pathNote is the line under a route about its path, and its colour. Only
// a contradiction (PathSuspicious: 「名称为台湾，实测出口在香港」) is a warning
// in orange (docs/design.md §5.1 名不副实提示); a relay (「经中转 · 入口 上海
// 电信 → 落地 洛杉矶」) or a chain (「3 跳链式代理」) is plain information in
// the muted colour (docs/exit-map.md §4A). Path notes of a measured exit
// only: a name-guessed relay is itself a guess.
func pathNote(ex model.ExitInfo, t *ui.Theme) (string, ui.Color) {
	if ex.PathNote == "" {
		return "", ui.Color{}
	}
	switch {
	case ex.Path == model.PathSuspicious:
		return ex.PathNote, t.Warning
	case ex.Source != model.LocateProbe:
		return "", ui.Color{}
	case ex.Path == model.PathRelay:
		return i18n.Tf("经中转 · %s", ex.PathNote), t.TextMuted
	default:
		return ex.PathNote, t.TextMuted
	}
}

// routeRows are the routes, the main one first, or one line that says why
// there are none; with the core stopped the switch above says it. Pointing at
// a row, or holding a finger on it, dims the other lines of the map. Under the
// map a line sets them off.
func (p *Page) routeRows(c *ui.Context, st model.Status, rs []route, underMap bool) {
	k, s := env.Tokens(c), env.Sizes(c)
	note := ""
	switch {
	case st.Core != model.CoreRunning:
		return
	case st.Mode == model.ModeDirect:
		note = i18n.T("流量不经过节点")
	case len(rs) == 0:
		note = i18n.T("暂无路由")
	}
	if note != "" {
		env.Text(c, env.TextCaption, note).TextColor(k.Muted).TextAlign(ui.Center).Padding(16, s.CardPadWide)
		return
	}
	px, chains := p.e.API.Proxies(), p.e.API.ProxyChains()
	ui.Column(c).Shrink(0).Padding(0, s.CardPadWide, 6, s.CardPadWide).Children(func() {
		if underMap {
			ui.Box(c).Height(1).Background(k.Hair)
		}
		ui.Column(c).Dividers(1, k.Hair).Children(func() {
			for _, rt := range rs {
				p.routeRow(c, rt, px.Proxies[rt.Node], profile.DisplayName(rt.Node, chains))
			}
		})
	})
}

// routeRow is one route: its region, node, groups and connections, what is
// unusual about its exit, and its latency. A click opens its group in 代理.
func (p *Page) routeRow(c *ui.Context, rt route, node model.Proxy, name string) {
	t, k := c.Theme(), env.Tokens(c)
	groups := strings.Join(rt.Groups, " · ")
	row := env.ClickableRow(c.Key("route:"+rt.Group), i18n.Tf("%s：%s，在代理页查看", groups, rt.Node)).
		MinHeight(env.Sizes(c).TableRow).Padding(8, 0).Gap(12).AlignItems(ui.Center)
	if row.Hovered() || row.Pressed() {
		p.view.lit = rt.Group
		row.Draw(func(pt *ui.Painter, r ui.Rect) {
			pt.Fill(ui.Rect{X: r.X - 8, Y: r.Y + 1, W: r.W + 16, H: r.H - 2}, k.Hover, 10)
		})
	}
	_, _, special := env.CanonicalRoute(rt.Node)
	code, sub := "–", groups
	switch {
	case rt.place != nil:
		code = rt.place.Country
	case !special:
		sub += " · " + i18n.T("位置未知")
	}
	if rt.Connections > 0 {
		sub = i18n.Tf("%s · %d 个连接", sub, rt.Connections)
	}
	if rt.Speed > 0 {
		sub += " · " + env.FmtSpeed(rt.Speed)
	}
	row.Children(func() {
		env.Tile(c, code)
		ui.Column(c).Grow(1).Shrink(1).Basis(0).MinWidth(0).Gap(2).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				title := env.OneLine(c, env.Text(c, env.TextBodyStrong, name)).Shrink(1)
				if name != rt.Node || title.Truncated() {
					title.Tooltip(rt.Node)
				}
				ui.Box(c).Size(6, 6).Shrink(0).Radius(env.RadiusFull).Background(routeColor(rt, t))
				// A measured place is as it should be, and says nothing.
				if rt.place != nil && rt.Exit.Source != model.LocateProbe {
					env.Tag(c, i18n.T("推测"), "gray")
				}
			})
			env.Num(c, env.TextCaption, sub).TextColor(k.Muted)
			if note, col := pathNote(rt.Exit, t); note != "" {
				env.Text(c, env.TextCaption, note).TextColor(env.StatusText(t, col))
			}
		})
		env.Delay(c, node.Delay, node.Testing)
	})
	if row.Clicked() {
		p.e.Navigate(env.Proxies, rt.Group)
	}
}
