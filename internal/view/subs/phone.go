package subs

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// The 订阅 and 聚合订阅 pages on a phone (env.Env.Phone, docs/phone-ui.md):
// ⟳ and + in the top bar, cards a tap uses, whose ⋯ or a long press opens the
// rest and which a swipe left edits or deletes; a pull from the top updates
// them all.

// PhoneActions puts 全部更新 in the phone's top bar.
func (p *Page) PhoneActions(c *ui.Context) {
	b := p.updateButton()
	if p.aggOnly {
		b = p.updateAggregates()
	}
	b.Kind, b.IconOnly = env.Plain, true
	env.Button(c.Key("update"), b)
}

// PhonePrimary is the + after them: the import menu on 订阅, a new aggregate
// subscription on 聚合订阅. An empty page has its own buttons for it.
func (p *Page) PhonePrimary() *env.Btn {
	b := p.importButton()
	if p.aggOnly {
		b = env.Btn{Icon: "plus", Label: i18n.T("新建聚合订阅"), OnClick: func() { p.openAggregate(nil) }}
	}
	for _, s := range p.kept(p.e.API.Subscriptions()) {
		if !p.aggOnly || s.Source == model.SourceAggregate {
			return &b
		}
	}
	return nil
}

// updateAggregates updates every aggregate subscription.
func (p *Page) updateAggregates() env.Btn {
	var subs []model.Subscription
	for _, s := range p.kept(p.e.API.Subscriptions()) {
		if s.Source == model.SourceAggregate {
			subs = append(subs, s)
		}
	}
	busy := p.updatingAny(subs)
	return env.Btn{Icon: "refresh", Label: i18n.T("全部更新"), Busy: busy, Disabled: busy || len(subs) == 0, OnClick: func() {
		for _, s := range subs {
			p.update(s)
		}
	}}
}

// phoneView draws 订阅 on a phone: the cards, or the empty state.
func (p *Page) phoneView(c *ui.Context, subs []model.Subscription, switching string) {
	if len(subs) == 0 {
		if p.e.PhoneScroll != nil {
			// No list to scroll: the large title shows.
			p.e.PhoneScroll(env.Subs).Y = 0
		}
		p.empty(c)
		return
	}
	p.importAnchor(c)
	sc := p.e.Scroll(c, env.Subs).Grow(1).Basis(0).MinHeight(0)
	if sc.PullToRefresh(&p.refresh) {
		p.updateAll()
	}
	p.settleRefresh()
	sc.Children(func() {
		phoneCards(c, func() {
			for _, s := range subs {
				p.phoneCard(c, s, switching)
			}
		})
	})
}

// phoneCards lays out a phone's list of cards.
func phoneCards(c *ui.Context, fn func()) {
	s := env.Sizes(c)
	ui.Column(c).FillWidth().Gap(s.CardGap).Padding(12, s.PagePad, 12, s.PagePad).Children(fn)
}

// settleRefresh sends the pull to refresh's indicator away once 全部更新
// is done (at once when it was already running and ended, or failed to
// start).
func (p *Page) settleRefresh() {
	p.mu.Lock()
	updating := p.updating
	p.mu.Unlock()
	if p.refresh.Refreshing && !updating {
		p.refresh.Refreshing = false
	}
}

// swipeState is the swipe state of a subscription's card.
func (p *Page) swipeState(id string) *mobile.SwipeState {
	if p.swipes == nil {
		p.swipes = map[string]*mobile.SwipeState{}
	}
	st := p.swipes[id]
	if st == nil {
		st = &mobile.SwipeState{}
		p.swipes[id] = st
	}
	return st
}

// phoneCard is one subscription: a card that a tap uses, with ⋯, and a long
// press, for its menu; a swipe left shows 编辑 and 删除 (not for the only
// one) behind it.
func (p *Page) phoneCard(c *ui.Context, s model.Subscription, switching string) {
	k := env.Tokens(c)
	st := p.swipeState(s.ID)
	actions := []mobile.SwipeAction{{Label: i18n.T("编辑"), Color: &k.Accent, OnTap: func() { p.openEdit(s) }}}
	if !p.only() {
		actions = append(actions, mobile.SwipeAction{Label: i18n.T("删除"), Color: &k.BadFill, Destructive: true, OnTap: func() { p.askDelete(s) }})
	}
	if *st == (mobile.SwipeState{}) {
		// At rest the actions take the page's color: the card's rounded
		// edge, smoothed, would show theirs around it.
		for i := range actions {
			actions[i].Color = &k.Bg
		}
	}
	row := mobile.SwipeRow(c.Key("sub-swipe-"+s.ID), st, mobile.SwipeOptions{Trailing: actions}, func() {
		card := tapCard(c.Key("sub-card-"+s.ID), s.Name)
		if !s.Current {
			card.Description(i18n.T("使用此订阅"))
		}
		env.ContextMenu(c, card, func(m *ui.Menu) { p.rowMenu(c, m, s) })
		card.Children(func() { p.phoneCardBody(c, s, switching) })
		if card.Clicked() {
			if *st != (mobile.SwipeState{}) {
				st.Close() // a tap on a swiped card puts it back
			} else {
				p.use(s)
			}
		}
	}).Radius(env.Sizes(c).CardRadius)
	env.Elevate(c, row, env.ElevCard)
}

// tapCard is a phone's card that a tap acts on, named label. Its shadow is up
// to what holds it. (A button's role would hide the ⋯ inside it from a screen
// reader; a link's does not.)
func tapCard(c *ui.Context, label string) ui.Element {
	k, s := env.Tokens(c), env.Sizes(c)
	card := ui.Column(c).FillWidth().MinWidth(0).Gap(12).Padding(s.CardPad).Radius(s.CardRadius).Background(k.Card).
		Role(ui.RoleLink).Label(label)
	if card.Pressed() {
		card.Background(k.Hover.Over(k.Card))
	}
	return card
}

// phoneHead is a card's first row: the circle of the one in use, what names
// draws, and more at the end.
func (p *Page) phoneHead(c *ui.Context, s model.Subscription, switching string, names, more func()) {
	ui.Row(c).Gap(12).AlignItems(ui.Center).MinWidth(0).Children(func() {
		p.currentMark(c, s, switching)
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(names)
		more()
	})
}

// phoneCardBody is what a card shows: the name, the traffic, when the
// subscription ends and when it was updated.
func (p *Page) phoneCardBody(c *ui.Context, s model.Subscription, switching string) {
	p.phoneHead(c, s, switching, func() { names(c, s) }, func() { p.moreButton(c, s) })
	if s.Total > 0 {
		ui.Row(c).Children(func() { usage(c, s) })
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		if !s.Expire.IsZero() {
			day, col := expiry(c, s)
			text := i18n.Tf("到期 %s", day)
			if col == env.Tokens(c).BadText {
				text = i18n.T("已过期")
			}
			if col == env.Tokens(c).Text {
				col = env.Tokens(c).Muted
			}
			env.Num(c, env.TextCaption, text).TextColor(col).SingleLine()
		}
		ui.Spacer(c)
		p.updated(c, s, phoneUpdated(s))
	})
}

// phoneUpdated is 「更新于 10 分钟前」, "" for one never updated.
func phoneUpdated(s model.Subscription) string {
	if s.UpdatedAt.IsZero() {
		return ""
	}
	return i18n.Tf("更新于 %s", env.FmtAgo(s.UpdatedAt))
}

// phoneAggregates draws 聚合订阅's list on a phone: cards a tap edits,
// with ⋯, and a long press, for the rest; the + of the top bar adds one.
func (p *Page) phoneAggregates(c *ui.Context, subs []model.Subscription) {
	subs = p.kept(subs)
	if len(subs) == 0 {
		p.e.Kit.Empty(c, "layers", i18n.T("还没有聚合订阅"), i18n.T("把多个订阅和节点合成一个，自己决定节点、代理组和分流规则。"), func() {
			env.Button(c, env.Btn{Label: i18n.T("新建聚合订阅"), OnClick: func() { p.openAggregate(nil) }})
		})
		return
	}
	switching := p.switchingTo()
	p.e.Scroll(c, env.Aggregate).Grow(1).Basis(0).MinHeight(0).Children(func() {
		phoneCards(c, func() {
			for _, s := range subs {
				p.phoneAggCard(c, s, switching)
			}
		})
	})
}

// phoneAggCard is one aggregate subscription: its name, the circle of the
// one in use and a summary.
func (p *Page) phoneAggCard(c *ui.Context, s model.Subscription, switching string) {
	k := env.Tokens(c)
	menu := func(m *ui.Menu) {
		if m.Item(i18n.T("使用此订阅")).Disabled(s.Current || switching != "").Chosen() {
			p.use(s)
		}
		if m.Item(i18n.T("更新")).Disabled(s.Updating).Chosen() {
			p.update(s)
		}
		p.deleteItem(m, s)
	}
	card := env.Elevate(c, tapCard(c.Key("agg-card-"+s.ID), i18n.Tf("编辑 %s", s.Name)), env.ElevCard)
	env.ContextMenu(c, card, menu)
	card.Children(func() {
		p.phoneHead(c, s, switching, func() {
			env.Text(c, env.TextBodyStrong, s.Name).SingleLine().MinWidth(0)
			var parts []string
			if sm, ok := p.aggSum[s.ID]; ok {
				parts = append(parts, i18n.Tf("%d 个来源", sm.sources), sm.mode)
			}
			if s.Total > 0 {
				parts = append(parts, i18n.Tf("已用 %s / %s GB", env.FmtGB(s.Upload+s.Download), env.FmtGB(s.Total)))
			}
			if len(parts) > 0 {
				env.Num(c, env.TextCaption, strings.Join(parts, " · ")).TextColor(k.Muted)
			}
		}, func() {
			env.Menu(c, env.Button(c, env.Btn{Kind: env.Plain, Icon: "more", IconOnly: true, Label: i18n.Tf("更多 %s", s.Name)}).Shrink(0),
				menu, env.MenuOptions{End: true})
		})
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Spacer(c)
			p.updated(c, s, phoneUpdated(s))
		})
	})
	if card.Clicked() {
		p.openAggregate(&s)
	}
}
