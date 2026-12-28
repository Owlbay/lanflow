package subs

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"gopkg.in/yaml.v3"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// The 聚合订阅 page (env.Aggregate): the aggregate subscriptions built and
// maintained here, each opening the editor, with 新建 for another, and a
// picture of how the chosen one is made (aggregate_graph.go). It is a Page of
// its own (NewAggregates) sharing the 订阅 page's code.

// NewAggregates returns the 聚合订阅 page.
func NewAggregates(e *env.Env) *Page {
	p := New(e)
	p.aggOnly = true
	return p
}

// aggSummary is what the page shows of a subscription's spec and of the
// profile built from it.
type aggSummary struct {
	spec   model.AggregateSpec
	nodes  int // in the profile
	groups []aggGroupSum
}

// aggGroupSum is a proxy group of the profile.
type aggGroupSum struct {
	name, typ string
	nodes     int // members that are nodes
}

// summarize reads what the built profile holds; text that is no profile
// gives nothing.
func (sm *aggSummary) summarize(text string) {
	var doc struct {
		Proxies []struct {
			Name string `yaml:"name"`
		} `yaml:"proxies"`
		Groups []struct {
			Name    string   `yaml:"name"`
			Type    string   `yaml:"type"`
			Proxies []string `yaml:"proxies"`
		} `yaml:"proxy-groups"`
	}
	if yaml.Unmarshal([]byte(text), &doc) != nil {
		return
	}
	node := map[string]bool{}
	for _, n := range doc.Proxies {
		node[n.Name] = true
	}
	sm.nodes, sm.groups = len(doc.Proxies), nil
	for _, g := range doc.Groups {
		sum := aggGroupSum{name: g.Name, typ: g.Type}
		for _, m := range g.Proxies {
			if node[m] {
				sum.nodes++
			}
		}
		sm.groups = append(sm.groups, sum)
	}
}

// aggregatesView draws the 聚合订阅 page: the editor while it is open,
// else the list.
func (p *Page) aggregatesView(c *ui.Context) {
	p.shown = true
	all := p.e.API.Subscriptions()
	wasOpen := p.agg.open
	switch arg := p.e.Arg(env.Aggregate); arg {
	case "":
	case "new":
		p.openAggregate(nil)
	default:
		for _, s := range all {
			if s.ID == arg && s.Source == model.SourceAggregate {
				p.openAggregate(&s)
			}
		}
	}
	if p.agg.open {
		if env.PhoneUI && p.e.Phone && !wasOpen {
			c.AnimationFrame() // the shell drew its top bar before the editor opened
		}
		p.aggregateView(c)
		p.dialogs(c)
		return
	}
	var subs []model.Subscription
	for _, s := range p.kept(all) {
		if s.Source == model.SourceAggregate {
			subs = append(subs, s)
		}
	}
	p.loadSummaries(subs)
	if p.e.Phone {
		if len(subs) == 0 {
			p.phoneAggregates(c) // the empty state
		} else {
			p.phoneAggList(c, subs, all)
		}
		p.dialogs(c)
		return
	}

	p.e.Kit.Header(c, i18n.T("聚合订阅|页"), "", func() {
		var tools env.Tools
		if len(subs) > 0 { // the empty state has its own
			tools.Buttons = []env.Btn{p.updateAggregates()}
			tools.Primary = &env.Btn{Icon: "plus", Label: i18n.T("新建"), OnClick: func() { p.openAggregate(nil) }}
		}
		env.HeaderTools(c, tools)
	})
	if len(subs) == 0 {
		p.e.Kit.Empty(c, "layers", i18n.T("还没有聚合订阅"), i18n.T("把多个订阅和节点合成一个，自己决定节点、代理组和分流规则。"), func() {
			env.Button(c, env.Btn{Label: i18n.T("新建聚合订阅"), OnClick: func() { p.openAggregate(nil) }})
		})
		p.dialogs(c)
		return
	}
	switching := p.switchingTo()
	s := env.Sizes(c)
	p.e.Scroll(c, env.Aggregate).Grow(1).Shrink(1).Basis(0).MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().Gap(s.CardGap).Padding(0, s.PagePad, s.PagePad, s.PagePad).Children(func() {
			p.aggCards(c, subs, switching)
			p.aggFlow(c, chosenAggregate(subs), all)
		})
	})
	p.dialogs(c)
}

// chosenAggregate is the one the picture is of: the one in use, else the
// first.
func chosenAggregate(subs []model.Subscription) model.Subscription {
	for _, s := range subs {
		if s.Current {
			return s
		}
	}
	return subs[0]
}

// phoneAggList is the list on a phone: the cards, then the picture.
func (p *Page) phoneAggList(c *ui.Context, subs, all []model.Subscription) {
	switching := p.switchingTo()
	p.e.Scroll(c, env.Aggregate).Grow(1).Basis(0).MinHeight(0).Children(func() {
		phoneCards(c, func() {
			for _, s := range subs {
				p.phoneAggCard(c, s, switching)
			}
			p.aggFlow(c, chosenAggregate(subs), all)
		})
	})
}

// aggCardMin is the narrowest a card of the list is beside another.
const aggCardMin = 300

// aggCards lays the cards out in two columns where there is room.
func (p *Page) aggCards(c *ui.Context, subs []model.Subscription, switching string) {
	gap := env.Sizes(c).CardGap
	box := ui.Column(c).FillWidth().Gap(gap).Shrink(0)
	room := box.Bounds().W // of the last frame
	if room == 0 {
		window, _ := c.Size()
		room = window - env.NavWidth(c) - 2*env.Sizes(c).PagePad
		c.Invalidate()
	}
	cols := 1
	if room >= 2*aggCardMin+gap && env.TextScale(c) == 1 {
		cols = 2
	}
	box.Children(func() {
		for i := 0; i < len(subs); i += cols {
			ui.Row(c.Key("row-" + subs[i].ID)).FillWidth().Gap(gap).AlignItems(ui.Stretch).Children(func() {
				for j := i; j < i+cols; j++ {
					if j < len(subs) {
						p.aggCard(c, subs[j], subs, switching)
					} else {
						ui.Box(c).Grow(1).Basis(0)
					}
				}
			})
		}
	})
}

// aggCard is one aggregate subscription on a computer or a tablet: a click
// edits it, ⋯ and a secondary click have the rest.
func (p *Page) aggCard(c *ui.Context, s model.Subscription, subs []model.Subscription, switching string) {
	menu := func(m *ui.Menu) { p.aggMenu(m, s, switching) }
	card := env.Elevate(c, tapCard(c.Key("agg-card-"+s.ID), i18n.Tf("编辑 %s", s.Name)), env.ElevCard)
	card.Grow(1).Basis(0).Focusable().Cursor(ui.CursorPointer)
	env.ContextMenu(c, card, menu)
	card.Children(func() { p.aggCardBody(c, s, switching, menu) })
	if card.Clicked() {
		p.openAggregate(&s)
	}
}

// aggCardBody is what a card shows, the same on a phone: the name, how many
// nodes and proxy groups the profile has, where they come from and when it was
// updated.
func (p *Page) aggCardBody(c *ui.Context, s model.Subscription, switching string, menu func(m *ui.Menu)) {
	k := env.Tokens(c)
	sm := p.aggSum[s.ID] // nothing until it is read
	p.phoneHead(c, s, switching, func() {
		env.OneLine(c, env.Text(c, env.TextBodyStrong, s.Name)).MinWidth(0).Tooltip(env.Shown(s.Name))
		var parts []string
		if sm.nodes > 0 {
			parts = append(parts, i18n.Tf("%d 个节点", sm.nodes))
		}
		if len(sm.groups) > 0 {
			parts = append(parts, i18n.Tf("%d 个代理组", len(sm.groups)))
		}
		used := ""
		if s.Total > 0 {
			used = i18n.Tf("已用 %s / %s GB", env.FmtGB(s.Upload+s.Download), env.FmtGB(s.Total))
		}
		if env.FormOf(c) == env.FormPhone {
			// No pointer shows the rest of a line cut short, and one that
			// wraps would break between the two numbers.
			for _, line := range []string{strings.Join(parts, " · "), used} {
				if line != "" {
					env.Num(c, env.TextCaption, line).TextColor(k.Muted)
				}
			}
			return
		}
		env.Facts(c, append(parts, used)...)
	}, func() {
		b := env.Button(c, env.Btn{Kind: env.Plain, Icon: "more", IconOnly: true, Label: i18n.Tf("更多 %s", s.Name)}).Shrink(0)
		env.Menu(c, b, menu, env.MenuOptions{End: true})
	})
	foot := ui.Row(c).Gap(12).AlignItems(ui.Center)
	if env.FormOf(c) != env.FormPhone {
		foot.PaddingLeft(markSize + 12) // under the name
	}
	foot.Children(func() {
		var names []string
		for _, src := range sm.spec.Sources {
			if !src.Disabled {
				names = append(names, aggSourceName(src, p.e.API.Subscriptions()))
			}
		}
		all := strings.Join(names, i18n.T("、"))
		env.OneLine(c, env.Text(c, env.TextCaption, all)).TextColor(k.Muted).Grow(1).Shrink(1).MinWidth(0).Tooltip(env.Shown(all))
		when := ""
		if !s.UpdatedAt.IsZero() {
			when = env.FmtAgo(s.UpdatedAt)
		}
		p.updated(c, s, when)
	})
}

// aggMenu is the ⋯ menu of an aggregate subscription's card.
func (p *Page) aggMenu(m *ui.Menu, sub model.Subscription, switching string) {
	if env.Item(m, i18n.T("使用此订阅")).Disabled(sub.Current || switching != "").Chosen() {
		p.use(sub)
	}
	if env.Item(m, i18n.T("更新")).Disabled(sub.Updating).Chosen() {
		p.update(sub)
	}
	if env.Item(m, i18n.T("编辑聚合…")).Chosen() {
		p.openAggregate(&sub)
	}
	if env.Item(m, i18n.T("编辑覆写…")).Chosen() {
		p.e.Navigate(env.Settings, "override:"+sub.ID)
	}
	if env.Item(m, i18n.T("查看配置")).Chosen() {
		p.openRaw(sub)
	}
	p.deleteItem(m, sub)
}

// updatingAny reports whether one of subs is updating.
func (p *Page) updatingAny(subs []model.Subscription) bool {
	for _, s := range subs {
		if s.Updating {
			return true
		}
	}
	return false
}

// loadSummaries reads the specs and the profiles of subs in the background
// when the list or an update time changed since the last read.
func (p *Page) loadSummaries(subs []model.Subscription) {
	var sig strings.Builder
	ids := make([]string, len(subs))
	for i, s := range subs {
		ids[i] = s.ID
		sig.WriteString(s.ID + "@" + strconv.FormatInt(s.UpdatedAt.UnixNano(), 10) + ";")
		if p.sourcesLocked(s) {
			sig.WriteString("locked;")
		}
	}
	if sig.String() == p.aggSumSig || p.aggSumBusy {
		return
	}
	p.aggSumBusy = true
	want := sig.String()
	out := map[string]aggSummary{}
	p.e.Then(func() error {
		for _, id := range ids {
			spec, err := p.e.API.AggregateSpec(id)
			if err != nil {
				continue
			}
			sm := aggSummary{spec: spec}
			if text, err := p.e.API.SubscriptionRaw(id); err == nil {
				sm.summarize(text)
			}
			out[id] = sm
		}
		return nil
	}, func(error) {
		p.aggSumBusy = false
		p.aggSum, p.aggSumSig = out, want
	})
}
