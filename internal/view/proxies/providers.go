package proxies

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// nameWidth is the least width the head's name keeps beside its button, in
// enlarged text.
const nameWidth = 220

// providers is the card of the 代理集合 under the groups, folded at first:
// one row per proxy-provider with its source, node count, update time,
// subscription usage, and buttons to re-download and health-check it.
func (p *Page) providers(c *ui.Context, provs []model.ProxyProvider, px model.ProxySnapshot) {
	k, s := env.Tokens(c), env.Sizes(c)
	updating, updatable := false, false
	for _, pv := range provs {
		updatable = updatable || canUpdate(pv)
		updating = updating || pv.Updating
	}
	env.Card(c).Children(func() {
		var parts ui.CollapsibleParts
		wasOpen := p.provOpen
		head := ui.Row(c).AlignItems(ui.Center).PaddingRight(6)
		if env.TextScale(c) > 1 {
			head.Wrap().Justify(ui.End) // the button goes under the name
		}
		head.Children(func() {
			parts = ui.CollapsibleBase(c.Key("coll"), &p.provOpen)
			parts.Trigger.Column().Grow(1).Shrink(1).MinWidth(0).MinHeight(s.TableRow+10).Padding(8, 8, 8, 20).Gap(2).AlignItems(ui.Start).
				Justify(ui.Center).Radius(s.CardRadius).Label(i18n.T("代理集合")).Description(i18n.Tn(len(provs), "%d 个 proxy-provider", len(provs)))
			parts.Trigger.Children(func() {
				env.Text(c, env.TextBodyStrong, i18n.T("代理集合")) // wraps: in English it does not fit beside the button on a tablet
				env.Num(c, env.TextCaption, i18n.Tf("%d 个", len(provs))).TextColor(k.Muted)
			})
			if env.TextScale(c) > 1 {
				parts.Trigger.Basis(nameWidth)
			}
			if updatable {
				env.Button(c.Key("update-all"), env.Btn{Kind: env.Plain, Label: i18n.T("全部更新"),
					Busy: updating, Disabled: updating,
					OnClick: func() {
						p.e.Try(i18n.T("有代理集合没有更新"), p.e.API.UpdateAllProxyProviders, func() {
							if !p.provOpen || p.e.Unseen(env.Proxies) { // else each says when it was
								p.e.Toast(i18n.T("已更新全部代理集合"), false)
							}
						})
					}}).Shrink(0).Label(i18n.T("更新全部代理集合"))
			}
		})
		if p.provOpen != wasOpen {
			p.persist()
		}
		parts.Panel(func() {
			for _, pv := range provs {
				ui.Box(c).Height(1).Background(k.Hair).MarginX(s.CardPad)
				p.provider(c, pv, px)
			}
		})
	})
}

func canUpdate(pv model.ProxyProvider) bool {
	return pv.VehicleType == "HTTP" || pv.VehicleType == "File"
}

// providerSource names a provider's vehicle type.
func providerSource(vehicle string) string {
	switch vehicle {
	case "HTTP":
		return i18n.T("链接")
	case "File":
		return i18n.T("文件")
	case "Inline":
		return i18n.T("内联")
	case "Compatible":
		return i18n.T("配置内")
	default:
		return vehicle
	}
}

// providerMeta is the muted summary line under a provider's name.
func providerMeta(pv model.ProxyProvider) string {
	meta := i18n.Tn(len(pv.Proxies), "%s · %d 个节点", providerSource(pv.VehicleType), len(pv.Proxies))
	if !pv.UpdatedAt.IsZero() {
		meta += i18n.Tf(" · 更新于 %s", env.FmtAgo(pv.UpdatedAt))
	}
	if pv.Total > 0 {
		meta += i18n.Tf(" · 已用 %s / %s GB", env.FmtGB(pv.Upload+pv.Download), env.FmtGB(pv.Total))
	}
	if !pv.Expire.IsZero() {
		meta += i18n.Tf(" · 到期 %s", env.FmtDate(pv.Expire))
	}
	return meta
}

// provider draws one proxy-provider: its name and buttons, and under them what
// there is to know of it.
func (p *Page) provider(c *ui.Context, pv model.ProxyProvider, px model.ProxySnapshot) {
	k := env.Tokens(c)
	checking := pv.Checking || slices.ContainsFunc(pv.Proxies, func(n string) bool { return px.Proxies[n].Testing })
	ui.Column(c.Key("prov:"+pv.Name)).Padding(4, 6, 12, 20).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			name := env.OneLine(c, env.Text(c, env.TextBodyStrong, pv.Name)).Grow(1).Shrink(1).MinWidth(0)
			if name.Truncated() {
				name.Tooltip(env.Shown(pv.Name))
			}
			up := env.Button(c.Key("up"), env.Btn{Kind: env.Plain, Icon: "refresh", IconOnly: true, Label: i18n.Tf("更新 %s", pv.Name),
				Busy: pv.Updating, Disabled: !canUpdate(pv) || pv.Updating,
				OnClick: func() {
					p.e.Try(i18n.Tf("「%s」没有更新", pv.Name), func() error { return p.e.API.UpdateProxyProvider(pv.Name) }, nil)
				}})
			hc := env.Button(c.Key("hc"), env.Btn{Kind: env.Plain, Icon: "bolt", IconOnly: true, Label: i18n.Tf("健康检查 %s", pv.Name),
				Busy: checking, Disabled: checking || pv.TestURL == "",
				OnClick: func() {
					p.e.Try(i18n.Tf("「%s」健康检查失败", pv.Name), func() error { return p.e.API.HealthCheckProvider(pv.Name) }, nil)
				}})
			if !p.onPhone() {
				up.Tooltip(i18n.T("更新"))
				hc.Tooltip(i18n.T("测速"))
			}
		})
		// A line breaks between two facts, not amid one.
		ui.Row(c).Wrap().GapX(4).PaddingRight(10).Children(func() {
			facts := strings.Split(providerMeta(pv), " · ")
			for i, s := range facts {
				if i < len(facts)-1 {
					s += " ·"
				}
				env.OneLine(c, env.Num(c, env.TextCaption, s)).TextColor(k.Muted).Shrink(1)
			}
		})
	})
}
