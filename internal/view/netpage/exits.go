package netpage

import (
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/geo"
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

// noAddress is what a card shows in place of its address, and why.
func noAddress(c *ui.Context, address, why string, col ui.Color) {
	env.Text(c, env.TextNumber, address).TextColor(env.Tokens(c).Muted)
	env.Text(c, env.TextCaption, why).TextColor(col)
}

func (p *Page) directCard(c *ui.Context, n model.NetInfo) {
	e := p.e
	k := env.Tokens(c)
	you := e.API.You()
	if you != nil && you.BoundIface == "" {
		you = nil // not measured over the physical interface: may be a proxy's exit
	}
	fetching := n.PublicIPStatus == "fetching"
	card(c, i18n.T("直连出口"), func() {
		if fetching {
			env.Spinner(c, env.Sizes(c).IconInline, i18n.T("正在获取"))
			return
		}
		if env.Button(c.Key("refetch"), env.Btn{Kind: env.Plain, Icon: "refresh", IconOnly: true, Label: i18n.T("重新获取公网地址")}).Clicked() {
			e.Run(e.API.RefreshNetwork, "")
		}
	}, func() {
		if you == nil {
			switch n.PublicIPStatus {
			case "failed":
				noAddress(c, i18n.T("未知"), i18n.T("获取本机公网地址失败，稍后自动重试"), k.WarnText)
				if n.PublicIPError != "" {
					env.Text(c, env.TextCaption, n.PublicIPError).TextColor(k.Muted).Selectable()
				}
			default:
				noAddress(c, "—", i18n.T("正在获取…"), k.Muted)
			}
			return
		}
		ip := env.Num(c, env.TextNumber, you.IP).Selectable()
		if !e.Mobile {
			ip.Tooltip(i18n.Tf("已绑定物理网卡 %s 实测，不经过 TUN", you.BoundIface))
		}
		lines(c, func() {
			line(c, i18n.T("位置"), func() { value(c, placeText(e.Mac, you.Place)) })
			line(c, i18n.T("运营商"), func() { value(c, ispText(*you)) })
		})
	})
}

// mainRoute is the main group's route, or else the first; nil when there is
// none.
func (p *Page) mainRoute() *model.ExitRoute {
	routes := p.e.API.ExitRoutes()
	for i := range routes {
		if routes[i].Main {
			return &routes[i]
		}
	}
	if len(routes) > 0 {
		return &routes[0]
	}
	return nil
}

func (p *Page) exitCard(c *ui.Context, st model.Status, main *model.ExitRoute) {
	e := p.e
	k := env.Tokens(c)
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
	card(c, title, func() {
		if main != nil {
			link := env.LinkText(c, i18n.T("在地图中查看"), "")
			if e.Touch {
				link.Padding(14, 0)
			}
			if link.Clicked() {
				e.Navigate(env.Overview, "")
			}
		}
	}, func() {
		switch {
		case st.Core != model.CoreRunning:
			noAddress(c, "—", i18n.T("内核未启动"), k.Muted)
			return
		case st.Mode == model.ModeDirect:
			noAddress(c, "—", i18n.T("直连模式下流量不经过代理"), k.Muted)
			return
		case main == nil:
			noAddress(c, "—", i18n.T("没有可用的代理组"), k.Muted)
			return
		}
		x := main.Exit
		env.Num(c, env.TextNumber, env.Dash(x.Exit.IP)).Selectable()
		// A measurement just taken says nothing of its age.
		if x.Source == model.LocateProbe && !x.MeasuredAt.IsZero() && time.Since(x.MeasuredAt) >= time.Minute {
			env.Text(c, env.TextCaption, testedText(x.MeasuredAt, time.Now())).TextColor(k.Muted)
		}
		lines(c, func() {
			line(c, i18n.T("位置"), func() {
				value(c, placeName(x.Place))
				// A measured place says nothing; a guessed one is marked.
				if x.Source == model.LocateName {
					e.Kit.Tag(c, i18n.T("推测"), "gray")
				}
			})
			if x.Source == model.LocateProbe {
				line(c, i18n.T("运营商"), func() { value(c, ispText(x.Exit)) })
				if city := coloElsewhere(x); city != "" {
					line(c, i18n.T("CF 机房"), func() { value(c, city) })
				}
			}
			p.pathLine(c, x)
		})
	})
}

// testedText says when a measurement was made, seen from now, in the
// words of env.FmtAgo set inside a phrase.
func testedText(at, now time.Time) string {
	day := func(t time.Time) string { return t.Format(time.DateOnly) }
	switch {
	case now.Sub(at) < time.Hour:
		return i18n.Tf("%d 分钟前测试", int(now.Sub(at).Minutes()))
	case day(at) == day(now):
		return i18n.Tf("今天 %s 测试", at.Format("15:04"))
	case day(at) == day(now.AddDate(0, 0, -1)):
		return i18n.T("昨天测试")
	}
	return i18n.Tf("%s 测试", env.FmtDate(at))
}

// coloElsewhere is the city of the Cloudflare data centre that answered the
// probe, when it is not the exit's; "" when it is, or either is unknown.
func coloElsewhere(x model.ExitInfo) string {
	colo, ok := geo.FromTrace("", x.Colo)
	if !ok || x.Place == nil || colo.City == x.Place.City && colo.Country == x.Place.Country {
		return ""
	}
	return colo.City
}

// pathLine is the exit card's 路径 line: the kind of path and, muted under
// it, the entry and landing or the note (exit-map.md 4A).
func (p *Page) pathLine(c *ui.Context, x model.ExitInfo) {
	k := env.Tokens(c)
	kind, note := "—", ""
	warn := false
	switch x.Path {
	case model.PathDirect:
		kind = i18n.T("直连落地")
	case model.PathRelay:
		kind = i18n.T("经中转")
		if x.Entry != nil {
			entry := placeName(x.Entry.Place)
			if x.Entry.ISP != "" {
				entry += " · " + x.Entry.ISP
			}
			if x.Entry.IP != "" {
				entry += i18n.Tf("（%s）", x.Entry.IP)
			}
			note = i18n.Tf("入口 %s → 落地 %s", entry, placeName(x.Place))
		}
	case model.PathChain:
		kind = i18n.Tn(x.ChainHops, "链式代理 · %d 跳", x.ChainHops)
	case model.PathSuspicious:
		kind, note, warn = i18n.T("⚠ 位置存疑"), x.PathNote, true
	}
	// The note has the card's width, under the kind: in the value's column
	// it wrapped past the line's height.
	ui.Column(c).Padding(0, 0, 6, 0).Children(func() {
		line(c, i18n.T("路径"), func() {
			v := value(c, kind)
			if warn {
				v.TextColor(k.WarnText)
			}
		})
		if note != "" {
			value(c, note).TextColor(k.Muted)
		}
	})
}
