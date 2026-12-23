package netpage

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// ---- sites ----

var siteCols = []ui.TableColumn{
	{Title: "网站", ID: "name", Width: 100},
	{Title: "地址", ID: "url", MinWidth: 120},
	{Title: "经代理", ID: "proxy", Width: 76, Align: ui.End},
	{Title: "直连", ID: "direct", Width: 76, Align: ui.End, Fixed: true},
}

// openAdd opens the 添加网站 dialog.
func (p *Page) openAdd() {
	p.addName, p.addURL, p.addErr = "", "https://", ""
	p.addSession++
	p.addOpen = true
}

// phoneSites is 连通性 on a phone: one row a site, its name over its host
// and the two delays after them, each row's menu deleting it.
func (p *Page) phoneSites(c *ui.Context, t *ui.Theme, sites []model.SiteCheck, running bool) {
	e := p.e
	ui.Scroll(c.Key("sites")).Grow(1).Gap(6).Children(func() {
		sectionTitle(c, t, i18n.T("网站连通性"), "", func() {
			if env.LinkText(c, i18n.T("＋ 添加网站"), "").Clicked() {
				p.openAdd()
			}
		})
		ui.Text(c, i18n.T("分别经代理和直连访问一次")).FontSize(11).TextColor(t.TextMuted).Padding(0, 4)
		if len(sites) == 0 {
			return
		}
		delay := func(label string, body func()) {
			ui.Column(c).Gap(2).AlignItems(ui.End).Width(64).Shrink(0).Children(func() {
				ui.Text(c, label).FontSize(10).TextColor(t.TextMuted).SingleLine()
				body()
			})
		}
		ui.Column(c).Shrink(0).Radius(10).Background(t.Surface).Border(1, t.Border).Clip().Dividers(1, t.Border).Children(func() {
			for _, s := range sites {
				ui.Row(c.Key(s.URL)).Gap(8).MinHeight(env.TouchSize).Padding(6, 4, 6, 12).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Gap(2).Grow(1).Basis(0).Children(func() {
						ui.Text(c, s.Name).FontSize(13).SingleLine()
						ui.Text(c, hostOf(s.URL)).FontSize(11).TextColor(t.TextMuted).SingleLine()
					})
					delay(i18n.T("经代理"), func() {
						if !running {
							ui.Text(c, "—").FontSize(12).TextColor(t.TextMuted)
						} else {
							e.Kit.Delay(c, max(s.ViaProxy, -1), s.ViaProxy == -2)
						}
					})
					delay(i18n.T("直连"), func() { e.Kit.Delay(c, max(s.Direct, -1), s.Direct == -2) })
					url, name := s.URL, s.Name
					ui.Box(c).Size(env.TouchSize, env.TouchSize).Center().TextColor(t.TextMuted).Shrink(0).
						Label(i18n.Tf("「%s」的操作", name)).
						Children(func() { e.Kit.Icon(c, "more", 16) }).
						PopoverMenuButton(func(m *ui.Menu) {
							if m.Item(i18n.Tf("删除「%s」", name)).Danger().Chosen() {
								p.removeSite(url)
							}
						})
				})
			}
		})
	})
}

func (p *Page) sitesSection(c *ui.Context, t *ui.Theme, sites []model.SiteCheck, running bool) {
	e := p.e
	if e.Phone {
		p.phoneSites(c, t, sites, running)
		return
	}
	// The table takes the height left in its column and scrolls inside.
	ui.Column(c).Gap(6).Grow(1).Basis(0).MinHeight(120).Children(func() {
		sectionTitle(c, t, i18n.T("网站连通性"), i18n.T("分别经代理和直连访问一次"), func() {
			add := env.LinkText(c, i18n.T("＋ 添加网站"), "")
			if add.Clicked() {
				p.openAdd()
			}
		})
		p.sites.Key = func(i int) any { return sites[i].URL }
		p.sites.CellMenu = func(m *ui.Menu, row, col int) {
			s := sites[row]
			if m.Item(i18n.Tf("删除「%s」", s.Name)).Danger().Chosen() {
				p.removeSite(s.URL)
			}
		}
		cols := p.sitesCols.Get(c, func() []ui.TableColumn { return env.I18nColumns(siteCols) })
		p.sites.RowHeight = 28 // DESIGN.md §4.3
		ui.Table(c.Key("sites"), &p.sites, cols, len(sites), func(row, col int) {
			s := sites[row]
			switch siteCols[col].ID {
			case "name":
				ui.Text(c, s.Name).SingleLine()
			case "url":
				ui.Text(c, hostOf(s.URL)).TextColor(t.TextMuted).SingleLine()
			case "proxy":
				if !running {
					ui.Text(c, "—").TextColor(t.TextMuted)
				} else {
					e.Kit.Delay(c, max(s.ViaProxy, -1), s.ViaProxy == -2)
				}
			case "direct":
				e.Kit.Delay(c, max(s.Direct, -1), s.Direct == -2)
			}
		}).FillWidth().Grow(1).Radius(8).Border(1, t.Border).Label(i18n.T("网站连通性"))
	})
}

func (p *Page) removeSite(url string) {
	e := p.e
	// The list is read in the job, right before it is saved, and only the
	// list is saved (app.EditSettings): other settings saved meanwhile stay.
	e.Run(func() error {
		return app.EditSettings(e.API, func(s *model.Settings) {
			var keep []model.Site
			for _, x := range s.Sites {
				if x.URL != url {
					keep = append(keep, x)
				}
			}
			s.Sites = keep
		})
	}, i18n.T("已删除网站"))
}

func (p *Page) addDialog(c *ui.Context, t *ui.Theme) {
	if !p.addOpen {
		return
	}
	width := float32(380)
	if p.e.Phone {
		// Within the narrow screen (the desktop keeps its fixed width).
		width = env.DialogWidth(c, 380)
	}
	env.Modal(c, &p.addOpen, func() {
		ui.Column(c.Key(p.addSession)).Width(width).Gap(12).Children(func() {
			ui.Text(c, i18n.T("添加网站")).FontSize(15).FontWeight(600)
			ui.Form(c, func() {
				ui.Field(c, i18n.T("名称"), func() {
					ui.TextInput(c.Key("name"), &p.addName).Placeholder(i18n.T("例如 Netflix")).FillWidth().AutoFocus()
				})
				ui.Field(c, i18n.T("地址"), func() {
					if ui.TextInput(c.Key("url"), &p.addURL).Placeholder("https://www.netflix.com").Font("monospace").FillWidth().Invalid(p.addErr != "").Submitted() {
						p.addSite()
					}
				})
			})
			if p.addErr != "" {
				ui.Text(c, p.addErr).FontSize(12).TextColor(t.Danger)
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if env.DialogButton(ui.Button(c, i18n.T("取消")), p.e.Phone).Clicked() {
					p.addOpen = false
				}
				env.DialogButton(ui.PrimaryButton(c, i18n.T("添加")), p.e.Phone).OnClick(p.addSite)
			})
		})
	})
}

func (p *Page) addSite() {
	e := p.e
	name, url := strings.TrimSpace(p.addName), strings.TrimSpace(p.addURL)
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") || hostOf(url) == "" {
		p.addErr = i18n.T("请输入以 http:// 或 https:// 开头的网址")
		return
	}
	if name == "" {
		name = hostOf(url)
	}
	for _, x := range e.API.Settings().Sites {
		if x.URL == url {
			p.addErr = i18n.T("这个网址已经在列表中")
			return
		}
	}
	p.addOpen = false
	e.Run(func() error {
		return app.EditSettings(e.API, func(s *model.Settings) {
			for _, x := range s.Sites {
				if x.URL == url {
					return // added elsewhere since the check above
				}
			}
			s.Sites = append(s.Sites, model.Site{Name: name, URL: url})
		})
	}, i18n.Tf("已添加「%s」", name))
}
