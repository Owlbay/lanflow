package logs

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// The 日志 page on a phone (docs/phone-ui.md): the source and the level
// under the shell's top bar, and each line in two: the level, the type and
// the time above, the message wrapped below, so nothing runs off the narrow
// screen. The desktop's layout is in page.go.

// phoneTools is what a phone has under the title: the search field, once
// asked for in the top bar, and the two switches.
func (p *Page) phoneTools(c *ui.Context) {
	z := env.Sizes(c)
	if c.Shortcut(ui.Cmd, ui.KeyF) {
		p.searching, p.focus = true, true
	}
	ui.Column(c).Gap(8).Padding(0, z.PagePad, 12, z.PagePad).Shrink(0).Children(func() {
		if p.searching || p.query != "" {
			env.SearchBox(c.Key("search"), &p.query, i18n.T("搜索日志")).Bind(&p.search)
			if p.focus {
				p.search.Focus(c)
				p.focus = false
			}
		}
		ui.Row(c.Key("switches")).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
			p.sources(c)
			ui.Spacer(c).MarginStart(-8) // as a header's second row
			p.levelSegment(c)
		})
	})
}

// PhoneActions are the top bar's: search, 暂停 and ⋯.
func (p *Page) PhoneActions(c *ui.Context) {
	e := p.e
	var all []model.LogEntry
	if p.paused && p.frozen != nil {
		all = p.frozen
	} else {
		all = p.entries()
	}
	vis := p.visible(all, p.track[p.source].base)
	if env.IconButton(c, e.Kit, "search", i18n.T("搜索")).Expanded(p.searching).Clicked() {
		if p.searching || p.query != "" {
			p.searching, p.query = false, ""
		} else {
			p.searching, p.focus = true, true
		}
		c.Invalidate() // the page is drawn already
	}
	label, icon := p.pauseButton()
	if env.IconButton(c, e.Kit, icon, label).Clicked() {
		p.togglePause()
		c.Invalidate()
	}
	env.Menu(c, env.IconButton(c, e.Kit, "more", i18n.T("更多")), func(m *ui.Menu) {
		p.menu(c, m, all, vis)
	}, env.MenuOptions{End: true})
}

// phoneLine is one entry on a phone.
func (p *Page) phoneLine(c *ui.Context, l model.LogEntry) {
	k := env.Tokens(c)
	q := strings.TrimSpace(p.query)
	typ, msg := splitType(l.Payload)
	col := ui.Column(c).Gap(4).PaddingX(16).PaddingY(10).FillWidth()
	divider(c, col)
	col.Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			levelTag(c, l.Level)
			env.Highlight(c, typ, q, k.Muted).SingleLine().Unselectable()
			ui.Spacer(c)
			ui.Text(c, l.Time.Format("15:04:05")).TextColor(k.Muted).FontFeatures("tnum").Unselectable().Shrink(0)
		})
		env.Highlight(c, msg, q, k.Text).FillWidth().MinWidth(0)
	})
}
