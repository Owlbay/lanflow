// 概览 on a phone (specs/ui-redesign §9.2): the cards of page.go in one
// column, the same on iOS and Android. The shell draws the large title and,
// in its bar, the actions PhoneActions puts there.

package overview

import (
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"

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
	if !p.takenOver(st) {
		t := p.tools(c, st)
		for i, b := range t.Buttons {
			b.Kind, b.IconOnly = env.Plain, true
			env.Button(c.Key("tool:"+strconv.Itoa(i)), b)
		}
		more = t.More
	}
	if env.Material() {
		more = func(m *ui.Menu) {
			p.appearanceMenu(c, m)
			if p.hasCustomOrder(true) {
				m.Separator()
				if env.Item(m, i18n.T("恢复默认排列")).Chosen() {
					p.resetOrder()
				}
			}
		}
	}
	if more != nil {
		b := env.Button(c.Key("more"), env.Btn{Kind: env.Plain, Icon: "more", IconOnly: true, Label: i18n.T("更多")})
		env.Menu(c, b, more, env.MenuOptions{End: true})
	}
}

// PhoneUntitled has the top bar leave out the large title over the first-run
// screen and the guide, whose own takes its place.
func (p *Page) PhoneUntitled() bool { return p.takenOver(p.e.API.Status()) }

// appearanceMenu picks light, dark or what the system says.
func (p *Page) appearanceMenu(c *ui.Context, m *ui.Menu) {
	cur, key := p.e.Appearance(), env.ByKey(c.Root()) // while the menu is open
	for _, o := range []struct{ val, label string }{
		{"system", i18n.T("跟随系统")},
		{"light", i18n.T("浅色")},
		{"dark", i18n.T("深色")},
	} {
		if env.Item(m, o.label).Checked(cur == o.val).Chosen() && cur != o.val {
			p.e.ChangeLook(c, env.LookFrom{Key: key, Out: env.MotionMenu.Duration}, o.val)
		}
	}
}

// phoneView lays the cards out in a scrollable 2-column grid matching the
// desktop/tablet drag-and-drop card model.
func (p *Page) phoneView(c *ui.Context, st model.Status) {
	z := env.Sizes(c)
	rs := p.routes(time.Now())
	up, down := p.e.API.TrafficHistory()
	w, _ := c.Size()
	half := (w - 2*z.PagePad - z.CardGap) / 2
	p.e.Scroll(c, env.Overview).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).Padding(0, z.PagePad, z.PagePad, z.PagePad).Gap(z.CardGap).Children(func() {
			p.coreBanners(c, st)
			p.notifyCard(c, st)
			p.restoreOrder()
			p.baseOrder = defaultOrderPhone
			p.syncOrderTransition(c, false)
			specs := []cardSpec{
				{id: cardConnection, title: i18n.T("连接状态"), span: 2, build: func() ui.Element { return p.heroCard(c, st, rs) }},
				{id: cardMode, title: i18n.T("模式"), span: 2, build: func() ui.Element { return p.modeCard(c, st) }},
				{id: cardDown, title: i18n.T("下载"), span: 1, build: func() ui.Element { return p.speedCard(c, st, false, down) }},
				{id: cardUp, title: i18n.T("上传"), span: 1, build: func() ui.Element { return p.speedCard(c, st, true, up) }},
			}
			if st.Core == model.CoreRunning {
				specs = append(specs, cardSpec{id: cardSplit, title: i18n.T("分流速率"), span: 2, build: func() ui.Element { return p.splitCard(c, st) }})
			}
			specs = append(specs,
				cardSpec{id: cardSub, title: i18n.T("订阅"), span: 1, build: func() ui.Element { return p.subscriptionCard(c) }},
				cardSpec{id: cardConns, title: i18n.T("连接"), span: 1, build: func() ui.Element { return p.connectionsCard(c) }},
				cardSpec{id: cardMemory, title: i18n.T("内存"), span: 1, build: func() ui.Element { return p.memoryCard(c, st) }},
				cardSpec{id: cardNodes, title: i18n.T("节点|概览"), span: 1, build: func() ui.Element { return p.nodesCard(c) }},
				cardSpec{id: cardExits, title: i18n.T("出口"), span: 2, build: func() ui.Element { return p.exitsCard(c, st, rs) }},
				cardSpec{id: cardToday, title: i18n.T("今天的流量"), span: 2, build: func() ui.Element { return p.trafficCard(c, false) }},
			)
			ordered := orderCards(specs, effectiveOrder(p.order, p.baseOrder))
			p.layoutPhone(c, ordered, half)
		})
	})
}

// splitCard is how much of the speed goes through nodes and how much direct.
func (p *Page) splitCard(c *ui.Context, st model.Status) ui.Element {
	k, z := env.Tokens(c), env.Sizes(c)
	// Each way's speeds are a column, as wide as the wider of the two; they
	// wrap with enlarged text, and are none.
	column := func(a, b string) (w float32) {
		if env.TextScale(c) > 1 {
			return 0
		}
		size, weight := env.TextStyle(c, env.TextCaption)
		for _, s := range []string{a, b} {
			own, _ := c.MeasureText(0, ui.Span{Text: s, Size: size, Weight: weight, Features: "tnum"})
			w = max(w, own+1)
		}
		return w
	}
	down := func(b int64) string { return "↓ " + env.FmtSpeed(b) }
	up := func(b int64) string { return "↑ " + env.FmtSpeed(b) }
	downW, upW := column(down(st.ProxyDown), down(st.DirectDown)), column(up(st.ProxyUp), up(st.DirectUp))
	line := func(col ui.Color, label, down, up string) {
		ui.Row(c).Gap(12).GapY(2).Wrap().Justify(ui.SpaceBetween).AlignItems(ui.Center).Children(func() {
			legend(c, col, label, "")
			ui.Row(c).Gap(12).GapY(2).Wrap().Children(func() {
				env.Num(c, env.TextCaption, down).SingleLine().Shrink(0).MinWidth(downW).TextAlign(ui.End)
				env.Num(c, env.TextCaption, up).TextColor(k.Muted).SingleLine().Shrink(0).MinWidth(upW).TextAlign(ui.End)
			})
		})
	}
	return env.Card(c.Key("split")).Padding(12, z.CardPad).Gap(8).Children(func() {
		line(k.Main, i18n.T("代理"), down(st.ProxyDown), up(st.ProxyUp))
		line(k.Direct, i18n.T("直连"), down(st.DirectDown), up(st.DirectUp))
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
