package netpage

import (
	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// The 网络 page on a phone (docs/phone-ui.md): one column that scrolls under
// the shell's top bar, the three tabs at its head.

// PhoneActions puts the retest button in the phone's top bar.
func (p *Page) PhoneActions(c *ui.Context) {
	testing := p.testing()
	b := env.Btn{Kind: env.Plain, Icon: "refresh", IconOnly: true, Label: i18n.T("重新测试"), Busy: testing}
	if testing {
		b.Label = i18n.T("测试中…")
	}
	if env.Button(c.Key("retest"), b).Clicked() && !testing {
		p.retest()
	}
}

func (p *Page) phoneView(c *ui.Context, st model.Status) {
	z := env.Sizes(c)
	running := st.Core == model.CoreRunning
	p.e.Scroll(c, env.Net).Grow(1).Basis(0).MinHeight(0).Children(func() {
		ui.Column(c).Gap(z.CardGap).Padding(0, z.PagePad, 16, z.PagePad).Shrink(0).Children(func() {
			p.tabSegment(c)
			switch p.tab {
			case tabConn:
				p.phoneSites(c, running)
			case tabDNS:
				p.phoneDNS(c, running)
			default:
				net := p.e.API.NetInfo()
				main := p.mainRoute()
				p.chain(c, st, main)
				p.exitCard(c, st, main)
				p.directCard(c, net)
				p.localSection(c, net)
				p.proxySection(c, st)
			}
		})
	})
}

// phoneSites is 连通性: a row a site.
func (p *Page) phoneSites(c *ui.Context, running bool) {
	sites := p.shownSites()
	p.addButton(c)
	if len(sites) == 0 {
		return
	}
	// Scaled text leaves no room for the results beside the name.
	large := env.TextScale(c) > 1
	env.Card(c).Shrink(0).Clip().Dividers(1, env.Tokens(c).Hair).Label(i18n.T("网站连通性")).Children(func() {
		for _, s := range sites {
			p.siteRow(c, s, running, large)
		}
	})
}

// siteRow is a site as a phone lists it: its name over its host, its menu,
// and the two results between them or, under, on lines of their own.
func (p *Page) siteRow(c *ui.Context, s model.SiteCheck, running, under bool) {
	width := resultW(c)
	name := func() {
		ui.Column(c).Gap(2).Grow(1).Basis(0).MinWidth(0).Children(func() {
			env.OneLine(c, env.Text(c, env.TextBodyStrong, s.Name))
			env.OneLine(c, env.Text(c, env.TextCaption, hostOf(s.URL))).TextColor(env.Tokens(c).Muted)
		})
	}
	results := func() (via, direct ui.Element) {
		return p.siteDelay(c, s.ViaProxy, running, i18n.T("经代理")),
			p.siteDelay(c, s.Direct, true, i18n.T("直连"))
	}
	if !under {
		row := ui.Row(c.Key(s.URL)).Gap(4).MinHeight(env.Sizes(c).TableRow).Padding(8, 4, 8, 16).AlignItems(ui.Center)
		env.ContextMenu(c, row, p.siteMenu(s))
		row.Children(func() {
			name()
			via, direct := results()
			via.Width(width).Shrink(0)
			direct.Width(width).Shrink(0).Margin(0, 0, 0, 4) // with the row's gap, 8 between the two
			p.siteMore(c, s)
		})
		return
	}
	row := ui.Column(c.Key(s.URL)).Gap(4).Padding(8, 4, 8, 16)
	env.ContextMenu(c, row, p.siteMenu(s))
	row.Children(func() {
		ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
			name()
			p.siteMore(c, s)
		})
		// Side by side, or one under the other where they do not fit.
		ui.Row(c).Gap(8).Wrap().Padding(0, 12, 0, 0).Children(func() {
			via, direct := results()
			via.Grow(1).Basis(width).AlignItems(ui.Start)
			direct.Grow(1).Basis(width).AlignItems(ui.Start)
		})
	})
}

// phoneDNS is DNS 查询: the name on its own line, the record type and 查询
// sharing the next one, and the two cache flushes as rows. With the keyboard
// up, the query and its result come first.
func (p *Page) phoneDNS(c *ui.Context, running bool) {
	k, z := env.Tokens(c), env.Sizes(c)
	res, errText := p.dnsOutcome()
	env.Card(c).Shrink(0).Clip().Children(func() {
		ui.Column(c).Gap(8).Padding(12, z.CardPad).Shrink(0).Children(func() {
			p.dnsNameInput(c)
			ui.Row(c).Gap(8).Children(func() {
				p.dnsTypeSelect(c).Grow(1).Basis(0).MinWidth(0)
				p.dnsButton(c, running).Grow(1).Basis(0).MinWidth(0)
			})
		})
		p.dnsAnswer(c, res, errText)
	})
	p.currentDNS(c)
	env.Card(c).Shrink(0).Clip().Dividers(1, k.Hair).Children(func() {
		for _, f := range p.flushes() {
			if env.ActionRow(c, f.label, false, !running).Clicked() {
				p.e.Run(f.job, f.done)
			}
		}
	})
}
