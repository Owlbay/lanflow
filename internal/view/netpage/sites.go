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

// siteCols are the titles of the site list's columns.
var siteCols = [...]string{"网站", "地址", "经代理", "直连"}

// The widths of the site list's columns: the name's, and the least of a
// result's, but on a phone.
const (
	siteNameW  = 140
	siteDelayW = 76
)

// resultW is the width of a column of results: whatever it may say, and its
// title, is whole. A phone, short of room for the address, has no least.
func resultW(c *ui.Context) float32 {
	w := float32(siteDelayW)
	if env.FormOf(c) == env.FormPhone {
		w = 0
	}
	for _, s := range []string{i18n.T("无法访问"), env.FmtDelay(9999, false), i18n.T(siteCols[2]), i18n.T(siteCols[3])} {
		w = max(w, textW(c, env.TextCaption, s))
	}
	return w
}

func siteKey(url string) string { return "site:" + url }

// shownSites are the sites less those being deleted.
func (p *Page) shownSites() []model.SiteCheck {
	var out []model.SiteCheck
	for _, s := range p.e.API.Sites() {
		if !p.e.Undoing(siteKey(s.URL)) {
			out = append(out, s)
		}
	}
	return out
}

// firstSite is the first site of the list, which the chain reports.
func (p *Page) firstSite() (model.SiteCheck, bool) {
	if s := p.shownSites(); len(s) > 0 {
		return s[0], true
	}
	return model.SiteCheck{}, false
}

// openAdd opens the 添加网站 dialog.
func (p *Page) openAdd() {
	p.addName, p.addURL, p.addErr = "", "https://", ""
	p.addSession++
	p.addOpen = true
}

// addButton adds a site.
func (p *Page) addButton(c *ui.Context) {
	ui.Row(c).Justify(ui.End).Shrink(0).Children(func() {
		if env.Button(c, env.Btn{Kind: env.Secondary, Label: i18n.T("＋ 添加网站")}).Clicked() {
			p.openAdd()
		}
	})
}

// siteDelay draws one of a site's results in a column, under label when it
// has one. The caller sizes it.
func (p *Page) siteDelay(c *ui.Context, ms int, ran bool, label string) ui.Element {
	col := ui.Column(c).Gap(2).AlignItems(ui.End)
	col.Children(func() {
		if label != "" {
			env.Text(c, env.TextMini, label).TextColor(env.Tokens(c).Muted).SingleLine()
		}
		switch {
		case !ran:
			env.Text(c, env.TextCaption, "—").TextColor(env.Tokens(c).Muted)
		case ms == -1: // any failure, not only a timeout
			env.Num(c, env.TextCaption, i18n.T("无法访问")).TextColor(env.ToneOf(c, "red").Text).SingleLine().Shrink(0)
		default: // -2 is a test running: no result yet
			p.e.Kit.Delay(c, max(ms, 0), ms == -2)
		}
	})
	return col
}

// siteMenu fills the menu of a site's ⋯ and of its row.
func (p *Page) siteMenu(s model.SiteCheck) func(m *ui.Menu) {
	return func(m *ui.Menu) {
		if m.Item(i18n.Tf("删除「%s」", s.Name)).Danger().Chosen() {
			p.removeSite(s.URL, s.Name)
		}
	}
}

// siteMore is a site row's ⋯.
func (p *Page) siteMore(c *ui.Context, s model.SiteCheck) {
	b := env.Button(c, env.Btn{Kind: env.Plain, Icon: "more", IconOnly: true, Label: i18n.Tf("「%s」的操作", s.Name)})
	env.Menu(c, b, p.siteMenu(s), env.MenuOptions{End: true})
}

// sitesSection is 连通性 in a window that is not a phone's: a table that
// takes the height left and scrolls inside. Enlarged text leaves the address
// no room there: the sites are then listed as on a phone.
func (p *Page) sitesSection(c *ui.Context, running bool) {
	k, z := env.Tokens(c), env.Sizes(c)
	sites := p.shownSites()
	delayW := resultW(c)
	ui.Column(c).Gap(z.CardGap).Grow(1).Basis(0).MinHeight(0).Children(func() {
		p.addButton(c)
		if len(sites) == 0 {
			return
		}
		env.Card(c).Shrink(1).MinHeight(0).Clip().Label(i18n.T("网站连通性")).Children(func() {
			if env.TextScale(c) > sideBySide {
				ui.Scroll(c.Key("sites")).Shrink(1).MinHeight(0).Dividers(1, k.Hair).Children(func() {
					for _, s := range sites {
						p.siteRow(c, s, running, true)
					}
				})
				return
			}
			row := func(key any) ui.Element {
				return ui.Row(c.Key(key)).Gap(12).MinHeight(z.TableRow).Padding(0, 8, 0, 16).AlignItems(ui.Center).Shrink(0)
			}
			row("head").Children(func() {
				head := func(title string) ui.Element {
					return env.Text(c, env.TextCaption, title).TextColor(k.Muted).SingleLine()
				}
				head(i18n.T(siteCols[0])).Width(siteNameW).Shrink(0)
				head(i18n.T(siteCols[1])).Grow(1).Basis(0).MinWidth(0)
				head(i18n.T(siteCols[2])).Width(delayW).Shrink(0).TextAlign(ui.End)
				head(i18n.T(siteCols[3])).Width(delayW).Shrink(0).TextAlign(ui.End)
				ui.Box(c).Width(z.Control).Shrink(0)
			})
			ui.Scroll(c.Key("sites")).Shrink(1).MinHeight(0).Dividers(1, k.Hair).Children(func() {
				for _, s := range sites {
					r := row(s.URL)
					env.ContextMenu(c, r, p.siteMenu(s))
					r.Children(func() {
						env.OneLine(c, env.Text(c, env.TextBodyStrong, s.Name)).Width(siteNameW).Shrink(0)
						env.OneLine(c, env.Text(c, env.TextBody, hostOf(s.URL))).TextColor(k.Muted).Grow(1).Basis(0).MinWidth(0)
						p.siteDelay(c, s.ViaProxy, running, "").Width(delayW).Shrink(0)
						p.siteDelay(c, s.Direct, true, "").Width(delayW).Shrink(0)
						p.siteMore(c, s)
					})
				}
			})
		})
	})
}

func (p *Page) removeSite(url, name string) {
	e := p.e
	// The list is read at commit time, right before it is saved, and only the
	// list is saved (app.EditSettings): other settings saved meanwhile stay.
	e.Undoable(env.Undo{
		Key:   siteKey(url),
		Title: i18n.Tf("已删除「%s」", name),
		Commit: func() error {
			return app.EditSettings(e.API, func(s *model.Settings) {
				var keep []model.Site
				for _, x := range s.Sites {
					if x.URL != url {
						keep = append(keep, x)
					}
				}
				s.Sites = keep
			})
		},
	})
}

func (p *Page) addDialog(c *ui.Context) {
	env.Dialog(c, &p.addOpen, env.DialogOptions{
		Title:   i18n.T("添加网站"),
		Width:   380,
		Unsaved: p.addName != "" || p.addURL != "https://",
		OK:      &env.Btn{Label: i18n.T("添加"), OnClick: p.addSite},
	}, func() {
		ui.Column(c.Key(p.addSession)).Gap(12).Children(func() {
			field := func(label, err string, v *string) ui.Element {
				var in ui.Element
				ui.Column(c.Key(label)).Gap(6).Children(func() {
					env.Text(c, env.TextCaption, label).TextColor(env.Tokens(c).Muted)
					in = env.Input(c, v, err).Label(label)
					if in.Submitted() {
						p.addSite()
					}
				})
				return in
			}
			field(i18n.T("名称"), "", &p.addName).Placeholder(i18n.T("留空则用域名")).AutoFocus()
			field(i18n.T("地址"), p.addErr, &p.addURL).Placeholder("https://www.netflix.com").Font("monospace")
		})
	}, nil)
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
		if x.URL == url && !e.Undoing(siteKey(url)) {
			p.addErr = i18n.T("这个网址已经在列表中")
			return
		}
	}
	p.addOpen = false
	// A site being deleted goes first, so that it can be added again.
	e.FlushUndo()
	e.Run(func() error {
		return app.EditSettings(e.API, func(s *model.Settings) {
			for _, x := range s.Sites {
				if x.URL == url {
					return // added elsewhere since the check above
				}
			}
			s.Sites = append(s.Sites, model.Site{Name: name, URL: url})
		})
	}, "")
}
