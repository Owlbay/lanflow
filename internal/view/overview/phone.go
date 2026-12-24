// 概览 on a phone (specs/ui-redesign §9.2): the cards of page.go in one
// column, the same on iOS and Android. The shell draws the large title and,
// in its bar, the actions PhoneActions puts there.

package overview

import (
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// PhoneActions puts the header's buttons in the top bar, ⋯ last. On Android,
// which starts and stops the core with the switch alone, ⋯ holds the
// appearance instead.
func (p *Page) PhoneActions(c *ui.Context) {
	st := p.e.API.Status()
	var more func(*ui.Menu)
	if !p.welcoming(st) {
		t := p.tools(c, st)
		for i, b := range t.Buttons {
			b.Kind, b.IconOnly = env.Plain, true
			env.Button(c.Key("tool:"+strconv.Itoa(i)), b)
		}
		more = t.More
	}
	if env.Material() {
		more = p.appearanceMenu
	}
	if more != nil {
		b := env.Button(c.Key("more"), env.Btn{Kind: env.Plain, Icon: "more", IconOnly: true, Label: i18n.T("更多")})
		env.Menu(c, b, more, env.MenuOptions{End: true})
	}
}

// PhoneUntitled has the top bar leave out the large title over the first-run
// screen, whose own takes its place.
func (p *Page) PhoneUntitled() bool { return p.welcoming(p.e.API.Status()) }

// appearanceMenu picks light, dark or what the system says.
func (p *Page) appearanceMenu(m *ui.Menu) {
	cur := p.e.API.Settings().Appearance
	if cur == "" {
		cur = "system"
	}
	for _, o := range []struct{ val, label string }{
		{"system", i18n.T("跟随系统")},
		{"light", i18n.T("浅色")},
		{"dark", i18n.T("深色")},
	} {
		if env.Item(m, o.label).Checked(cur == o.val).Chosen() && cur != o.val {
			p.e.Run(func() error {
				return app.EditSettings(p.e.API, func(s *model.Settings) { s.Appearance = o.val })
			}, "")
		}
	}
}

// phoneView lays the cards out in one column that scrolls. The speeds, and the
// subscription with the connections, share a row, but not with enlarged text.
func (p *Page) phoneView(c *ui.Context, st model.Status) {
	z := env.Sizes(c)
	rs := p.routes(time.Now())
	up, down := p.e.API.TrafficHistory()
	pair := func(a, b func()) {
		if env.TextScale(c) >= 1.5 {
			// A column of its own each: right in the page's, a card, which
			// grows and clips, is squeezed and cuts off its curve.
			ui.Column(c).Children(a)
			ui.Column(c).Children(b)
			return
		}
		row(c, []int{columns / 2, columns / 2}, a, b)
	}
	p.e.Scroll(c, env.Overview).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).Padding(4, z.PagePad, z.PagePad, z.PagePad).Gap(z.CardGap).Children(func() {
			p.coreBanners(c, st)
			p.heroCard(c, st, rs)
			p.phoneMode(c, st)
			pair(
				func() { p.speedCard(c, st, false, down) },
				func() { p.speedCard(c, st, true, up) },
			)
			if st.Core == model.CoreRunning {
				p.splitCard(c, st)
			}
			pair(
				func() { p.subscriptionCard(c) },
				func() { p.connectionsCard(c) },
			)
			p.exitsCard(c, st, rs).MinHeight(exitsAcross)
			p.trafficCard(c)
		})
	})
}

// phoneMode is modeCard's control on the page itself, the screen's width.
func (p *Page) phoneMode(c *ui.Context, st model.Status) {
	p.mu.Lock()
	pending := p.pendingMode
	p.mu.Unlock()
	mode := st.Mode
	if pending != nil {
		mode = *pending
	}
	env.Segment(c, []string{i18n.T("规则"), i18n.T("全局"), i18n.T("直连")}, modeIndex(mode), func(i int) { p.setMode(modes[i]) }).
		FillWidth().Label(i18n.T("模式"))
}

// splitCard is how much of the speed goes through nodes and how much direct.
func (p *Page) splitCard(c *ui.Context, st model.Status) {
	k, z := env.Tokens(c), env.Sizes(c)
	line := func(col ui.Color, label string, up, down int64) {
		ui.Row(c).Gap(12).GapY(2).Wrap().Justify(ui.SpaceBetween).AlignItems(ui.Center).Children(func() {
			legend(c, col, label, "")
			ui.Row(c).Gap(12).GapY(2).Wrap().Children(func() {
				env.Num(c, env.TextCaption, "↓ "+env.FmtSpeed(down)).SingleLine().Shrink(0)
				env.Num(c, env.TextCaption, "↑ "+env.FmtSpeed(up)).TextColor(k.Muted).SingleLine().Shrink(0)
			})
		})
	}
	env.Card(c.Key("split")).Padding(12, z.CardPad).Gap(8).Children(func() {
		line(k.Accent, i18n.T("代理"), st.ProxyUp, st.ProxyDown)
		line(k.Direct, i18n.T("直连"), st.DirectUp, st.DirectDown)
	})
}

// mainNode follows the main group's choice through the groups it picks to
// a node: the node, and the groups on the way (the main group first).
func mainNode(px model.ProxySnapshot) (string, []string) {
	groups := map[string]model.ProxyGroup{}
	for _, g := range px.Groups {
		groups[g.Name] = g
	}
	name := px.MainGroup
	var path []string
	for range 8 {
		g, ok := groups[name]
		if !ok {
			return name, path
		}
		path = append(path, g.Name)
		if g.Now == "" {
			return "", path
		}
		name = g.Now
	}
	return name, path
}
