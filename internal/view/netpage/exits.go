package netpage

import (
	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// ---- exit cards ----

// retest refreshes everything on the page: network info and public IP
// (RefreshNetwork also re-measures the main exit), then the sites.
func (p *Page) retest() {
	e := p.e
	e.Run(func() error {
		if err := e.API.RefreshNetwork(); err != nil {
			return err
		}
		return e.API.TestSites()
	}, "")
}

func (p *Page) directCard(c *ui.Context, t *ui.Theme, n model.NetInfo) {
	e := p.e
	you := e.API.You()
	if you != nil && you.BoundIface == "" {
		you = nil // not measured over the physical interface: may be a proxy's exit
	}
	fetching := n.PublicIPStatus == "fetching"
	env.InfoCard(c, i18n.T("直连 · 本机公网"), func() {
		if you != nil && !fetching {
			ui.Box(c).Tooltip(i18n.Tf("已绑定物理网卡 %s 实测，不经过 TUN", you.BoundIface)).Children(func() {
				e.Kit.Tag(c, i18n.T("实测"), "green")
			})
		}
		if fetching {
			ui.Spinner(c).Size(12, 12).Label(i18n.T("正在获取"))
		} else {
			b := env.Clickable(ui.Box(c), i18n.T("重新获取公网地址")).Padding(2).Radius(4).TextColor(t.TextMuted).
				Tooltip(i18n.T("重新获取公网地址"))
			b.Children(func() { e.Kit.Icon(c, "refresh", 13) })
			if b.Clicked() {
				e.Run(e.API.RefreshNetwork, "")
			}
		}
	}, func() {
		if you == nil {
			switch n.PublicIPStatus {
			case "failed":
				ui.Text(c, i18n.T("未知")).FontSize(20).TextColor(t.TextMuted).Tooltip(n.PublicIPError)
				ui.Text(c, i18n.T("获取本机公网地址失败，稍后自动重试")).FontSize(11).TextColor(t.Warning)
				if n.PublicIPError != "" {
					ui.Text(c, n.PublicIPError).FontSize(11).TextColor(t.TextMuted).Selectable()
				}
			default:
				ui.Text(c, "—").FontSize(20).TextColor(t.TextMuted)
				ui.Text(c, i18n.T("正在获取本机公网地址…")).FontSize(11).TextColor(t.TextMuted)
			}
			return
		}
		ui.Text(c, you.IP).FontSize(20).FontFeatures("tnum").Selectable()
		p.kvGrid(c, func() {
			p.kvCell(c, t, i18n.T("位置"), placeText(e.Mac, you.Place), nil)
			p.kvCell(c, t, i18n.T("运营商"), ispText(*you), nil)
		})
	})
}

func (p *Page) exitCard(c *ui.Context, t *ui.Theme, st model.Status) {
	e := p.e
	routes := e.API.ExitRoutes()
	var main *model.ExitRoute
	for i := range routes {
		if routes[i].Main {
			main = &routes[i]
			break
		}
	}
	if main == nil && len(routes) > 0 {
		main = &routes[0]
	}
	group := e.API.Proxies().MainGroup
	if st.Mode == model.ModeGlobal {
		group = "GLOBAL"
	}
	if main != nil {
		group = main.Group
	}
	title := i18n.T("代理出口")
	if group != "" {
		title += " · " + group
	}
	env.InfoCard(c, title, func() {
		if main != nil {
			link := env.LinkText(c, i18n.T("在地图中查看"), "").FontSize(11)
			if link.Clicked() {
				e.Navigate(env.Overview, "")
			}
		}
	}, func() {
		switch {
		case st.Core != model.CoreRunning:
			ui.Text(c, "—").FontSize(20).TextColor(t.TextMuted)
			ui.Text(c, i18n.T("内核未启动")).FontSize(11).TextColor(t.TextMuted)
			return
		case st.Mode == model.ModeDirect:
			ui.Text(c, "—").FontSize(20).TextColor(t.TextMuted)
			ui.Text(c, i18n.T("直连模式下流量不经过代理")).FontSize(11).TextColor(t.TextMuted)
			return
		case main == nil:
			ui.Text(c, "—").FontSize(20).TextColor(t.TextMuted)
			ui.Text(c, i18n.T("没有可用的代理组")).FontSize(11).TextColor(t.TextMuted)
			return
		}
		x := main.Exit
		ip := x.Exit.IP
		if ip == "" {
			ip = "—"
		}
		ui.Text(c, ip).FontSize(20).FontFeatures("tnum").Selectable()
		p.kvGrid(c, func() {
			p.kvCell(c, t, i18n.T("节点"), flagOf(e.Mac, x.Place)+main.Node, nil)
			p.kvCell(c, t, i18n.T("位置"), placeName(x.Place), func() {
				switch x.Source {
				case model.LocateProbe:
					e.Kit.Tag(c, i18n.T("实测"), "green")
				case model.LocateName:
					e.Kit.Tag(c, i18n.T("推测"), "gray")
				}
			})
			if x.Source == model.LocateProbe {
				p.kvCell(c, t, i18n.T("运营商"), ispText(x.Exit), nil)
				p.kvCell(c, t, i18n.T("CF 机房"), env.Dash(x.Colo), nil)
			}
		})
		p.pathRow(c, t, x)
	})
}

// pathRow is the exit card's 路径 line: the kind of path and, muted after
// it, the entry and landing or the note (exit-map.md 4A).
func (p *Page) pathRow(c *ui.Context, t *ui.Theme, x model.ExitInfo) {
	row := ui.Row(c).Gap(8).AlignItems(ui.Center)
	if p.e.Phone {
		row.Wrap()
	}
	row.Children(func() {
		ui.Text(c, i18n.T("路径")).FontSize(12).TextColor(t.TextMuted).Shrink(0)
		switch x.Path {
		case model.PathDirect:
			ui.Text(c, i18n.T("直连落地")).FontSize(12).SingleLine()
		case model.PathRelay:
			ui.Text(c, i18n.T("经中转")).FontSize(12).SingleLine().Shrink(0)
			if x.Entry != nil {
				entry := placeName(x.Entry.Place)
				if x.Entry.ISP != "" {
					entry += " · " + x.Entry.ISP
				}
				if x.Entry.IP != "" {
					entry += i18n.Tf("（%s）", x.Entry.IP)
				}
				text := i18n.Tf("入口 %s → 落地 %s", entry, placeName(x.Place))
				p.note(c, t, text)
			}
		case model.PathChain:
			ui.Text(c, i18n.Tn(x.ChainHops, "链式代理 · %d 跳", x.ChainHops)).FontSize(12).SingleLine()
		case model.PathSuspicious:
			ui.Text(c, i18n.T("⚠ 位置存疑")).FontSize(12).TextColor(t.Warning).SingleLine().Shrink(0)
			if x.PathNote != "" {
				p.note(c, t, x.PathNote)
			}
		default:
			ui.Text(c, "—").FontSize(12).TextColor(t.TextMuted)
		}
	})
}

// note is a muted note after a value: cut to one line on the desktop,
// wrapping on a phone.
func (p *Page) note(c *ui.Context, t *ui.Theme, text string) {
	tx := ui.Text(c, text).FontSize(11).TextColor(t.TextMuted).Shrink(1)
	if !p.e.Phone {
		tx.SingleLine().Tooltip(text)
	}
}
