package proxies

import (
	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// providers draws the collapsed 代理集合 section at the bottom of the page:
// one row per proxy-provider with its source, node count, update time,
// subscription usage, and buttons to re-download and health-check it.
func (p *Page) providers(c *ui.Context, provs []model.ProxyProvider, px model.ProxySnapshot) {
	t := c.Theme()
	k := p.e.Kit
	box := ui.Column(c.Key("providers")).Radius(10).Background(t.Surface).Border(1, t.Border).Clip()
	if p.e.Phone { // as the node cards: the surface, a hairline on Material only
		box.Border(0, ui.Transparent).Radius(env.PhoneRadius)
		if env.Material() {
			box.Border(1, materialCardBorder(t)).Radius(materialCardRadius)
		}
	}
	box.Children(func() {
		var parts ui.CollapsibleParts
		wasOpen := p.provOpen
		anyUpdating := false
		anyUpdatable := false
		for _, pv := range provs {
			if pv.VehicleType == "HTTP" || pv.VehicleType == "File" {
				anyUpdatable = true
			}
			if pv.Updating {
				anyUpdating = true
			}
		}
		ui.Row(c).AlignItems(ui.Center).Gap(4).Padding(0, 8, 0, 0).Children(func() {
			parts = ui.CollapsibleBase(c.Key("coll"), &p.provOpen)
			parts.Trigger.Grow(1).MinHeight(40).Padding(6, 12).Gap(8).AlignItems(ui.Center).Label(i18n.T("代理集合"))
			if p.e.Phone {
				parts.Trigger.MinHeight(env.TouchSize+8).Padding(8, 12)
			}
			parts.Trigger.Children(func() {
				ui.Box(c).TextColor(t.TextMuted).Children(func() { k.Icon(c, "chevron", 12) }).Rotate(90 * parts.Progress())
				ui.Text(c, i18n.T("代理集合")).FontSize(13).FontWeight(600).SingleLine()
				ui.Text(c, i18n.Tf("%d 个代理集合", len(provs))).FontSize(12).TextColor(t.TextMuted).SingleLine().
					Tooltip(i18n.Tn(len(provs), "%d 个 proxy-provider", len(provs)))
			})
			if anyUpdatable {
				drawUpAll := func() {
					var upAll ui.Element
					if p.e.Phone {
						upAll = ui.ButtonBase(c.Key("update-all-provs")).Size(env.TouchSize, env.TouchSize).
							Radius(env.TouchSize / 2).Center().TextColor(t.Accent).Cursor(ui.CursorPointer)
					} else {
						upAll = ui.Button(c.Key("update-all-provs"), "")
					}
					upAll.Label(i18n.T("更新全部代理集合")).Tooltip(i18n.T("更新全部代理集合")).Disabled(anyUpdating).Children(func() {
						if anyUpdating {
							ui.Spinner(c).Size(12, 12)
						} else {
							k.Icon(c, "refresh", 14)
						}
						if !p.e.Phone {
							ui.Text(c, i18n.T("更新全部代理集合")).FontSize(12).SingleLine()
						}
					})
					if upAll.Clicked() {
						p.e.Run(p.e.API.UpdateAllProxyProviders, i18n.T("已更新全部代理集合"))
					}
				}
				if p.e.Phone {
					drawUpAll()
				} else { // a group's title row: a light button (DESIGN.md §5.1)
					env.Actions(c, drawUpAll)
				}
			}
		})
		if p.provOpen != wasOpen {
			p.persist()
		}
		parts.Panel(func() {
			ui.Column(c).Padding(0, 6, 6, 6).Children(func() {
				ui.Box(c).Height(1).Background(t.Border).Margin(0, 6, 4, 6)
				for _, pv := range provs {
					p.provider(c, pv, px)
				}
			})
		})
	})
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

// provider draws one proxy-provider row.
func (p *Page) provider(c *ui.Context, pv model.ProxyProvider, px model.ProxySnapshot) {
	t := c.Theme()
	k := p.e.Kit
	checking := pv.Checking
	for _, n := range pv.Proxies {
		if px.Proxies[n].Testing {
			checking = true
			break
		}
	}
	ui.Row(c.Key("prov:"+pv.Name)).MinHeight(44).Padding(4, 4, 4, 12).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Gap(2).Grow(1).Shrink(1).Children(func() {
			ui.Text(c, pv.Name).FontSize(13).FontWeight(500).SingleLine().Tooltip(pv.Name)
			meta := providerMeta(pv)
			ui.Text(c, meta).FontSize(11).TextColor(t.TextMuted).SingleLine().Tooltip(meta)
		})
		canUpdate := pv.VehicleType == "HTTP" || pv.VehicleType == "File"
		btn := func(key string) ui.Element { return ui.Button(c.Key(key), "") }
		if p.e.Phone { // borderless, a finger's size
			btn = func(key string) ui.Element {
				t := c.Theme()
				return ui.ButtonBase(c.Key(key)).Size(env.TouchSize, env.TouchSize).Radius(env.TouchSize / 2).Center().TextColor(t.Accent).Cursor(ui.CursorPointer)
			}
		}
		up := btn("up").Label(i18n.Tf("更新 %s", pv.Name)).Tooltip(i18n.T("重新下载该代理集合")).Disabled(!canUpdate || pv.Updating).Children(func() {
			if pv.Updating {
				ui.Spinner(c).Size(12, 12)
			} else {
				k.Icon(c, "refresh", 14)
			}
		})
		if up.Clicked() {
			name := pv.Name
			p.e.Run(func() error { return p.e.API.UpdateProxyProvider(name) }, i18n.Tf("已更新「%s」", name))
		}
		hc := btn("hc").Label(i18n.Tf("健康检查 %s", pv.Name)).Tooltip(i18n.T("测试该集合中所有节点的延迟")).Disabled(checking || pv.TestURL == "").Children(func() {
			if checking {
				ui.Spinner(c).Size(12, 12)
			} else {
				k.Icon(c, "bolt", 14)
			}
		})
		if hc.Clicked() {
			name := pv.Name
			p.e.Run(func() error { return p.e.API.HealthCheckProvider(name) }, "")
		}
	})
}
