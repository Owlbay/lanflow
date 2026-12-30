package proxies

// The 代理 page on a phone (Env.Phone): the groups as a strip of cards that
// scrolls sideways, then the chosen one's nodes under its title, as cards two
// to a row or as a list. The search, 全部测速 and ⋯ are in the top bar, and
// 添加节点 beside it. The whole page is one virtual list, so a group of
// hundreds of nodes builds only the rows in view.

import (
	"github.com/egoist/mygo/ui"

	"lanflow/internal/geo"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// phoneState is what the phone's layout keeps between builds.
type phoneState struct {
	searching bool // the search field shows
	list      ui.ListState
	strip     ui.ScrollState
}

// PhonePrimary is the top bar's primary button.
func (p *Page) PhonePrimary() *env.Btn {
	if !p.e.API.Status().HasSubscriptions {
		return nil // the page has the buttons that lead on
	}
	return p.addButton()
}

// PhoneActions draws the top bar's actions: the search, testing every group
// and the ⋯ menu.
func (p *Page) PhoneActions(c *ui.Context) {
	st := p.e.API.Status()
	p.restore()
	p.takeArg()
	var g model.ProxyGroup
	have := false
	if st.HasSubscriptions && st.Core == model.CoreRunning {
		p.loadLists()
		px := p.loadProxies()
		g, have = p.chosen(p.matching(p.visibleGroups(px, st), px), px)
		if env.IconButton(c, p.e.Kit, "search", i18n.T("搜索")).Expanded(p.phone.searching).Clicked() {
			if p.phone.searching {
				p.endSearch()
			} else {
				p.phone.searching = true
				p.phone.list.ScrollTo(0, ui.Start) // where the field is
				p.search.Focus(c)
			}
		}
		b := p.testAllButton(px)
		b.Kind, b.IconOnly = env.Plain, true
		env.Button(c.Key("test-all"), b)
	}
	env.Menu(c, env.IconButton(c, p.e.Kit, "more", i18n.T("更多")).Disabled(!st.HasSubscriptions),
		func(m *ui.Menu) { p.moreMenu(c, m, g, have) }, env.MenuOptions{End: true})
}

func (p *Page) endSearch() { p.phone.searching, p.query = false, "" }

// phoneView draws the page on a phone.
func (p *Page) phoneView(c *ui.Context, st model.Status, px model.ProxySnapshot, manualNodes []model.ManualNode) {
	switch {
	case !st.HasSubscriptions:
		p.phoneEmpty(c)
	case st.Core != model.CoreRunning:
		p.e.Scroll(c, env.Proxies).Grow(1).FillWidth().Children(func() {
			ui.Column(c).Padding(48, 0, env.PhoneGap, 0).Gap(32).Children(func() {
				p.chainBanner(c.Key("chains"), st, env.BannerPlace{Gap: 32, Side: env.Sizes(c).PagePad})
				p.coreStopped(c, st)
				p.stoppedManualSection(c, manualNodes)
			})
		})
	default:
		p.phoneList(c, st, px)
	}
	p.manualDialogView(c)
	if st.HasSubscriptions {
		p.chainsDialogView(c, px)
	}
}

// phoneEmpty is the page without a subscription: in the middle, and scrolling
// where a low screen has no room for it.
func (p *Page) phoneEmpty(c *ui.Context) {
	if p.e.PhoneScroll != nil {
		// The large title stays. Enlarged, it is higher than the small one, and
		// the page, a little too long for the screen, would not scroll to its
		// end: the room that the small one leaves brings the large one back.
		p.e.PhoneScroll(env.Proxies).Y = 0
	}
	room := env.BarRoom(c)
	sc := ui.Scroll(c.Key("empty")).Grow(1).Shrink(1).MinHeight(0).FillWidth().Padding(0, 0, room, 0)
	high := sc.Bounds().H
	if high == 0 { // the first frame
		c.Invalidate()
	}
	sc.Children(func() {
		page := ui.Column(c).MinHeight(max(0, high-room)).Shrink(0)
		if high == 0 {
			page.Opacity(0) // it would show at the top and jump
		}
		page.Children(func() { p.noSubscriptions(c) })
	})
}

// phoneList is the page while there are groups: a list of the head (down to
// the title over the nodes), the rows of nodes, and the foot.
func (p *Page) phoneList(c *ui.Context, st model.Status, px model.ProxySnapshot) {
	s := env.Sizes(c)
	groups := p.matching(p.visibleGroups(px, st), px)
	v := &groupView{}
	g, have := p.chosen(groups, px)
	if have {
		v = p.groupView(g, px)
	}
	cols := 1
	if w, _ := c.Size(); p.view == viewGrid {
		cols = min(gridColumnsFor(w-2*s.PagePad, env.TextScale(c)), minGridColumns)
	}
	rows := (len(v.nodes) + cols - 1) / cols
	room := env.BarRoom(c) // here: the foot is not always built
	ls := &p.phone.list
	ls.Key = func(i int) any {
		switch {
		case i == 0:
			return "head"
		case i <= rows:
			return "row:" + v.nodes[(i-1)*cols]
		}
		return "foot"
	}
	ls.KeepOffset = true // sorted by delay, the nodes move as results come
	if i := p.locateIndex(v); i >= 0 {
		ls.ScrollTo(1+i/cols, ui.Center)
	}
	list := ui.List(c.Key("phone-list"), ls, rows+2, func(i int) {
		switch {
		case i == 0:
			p.phoneHead(c, st, px, groups, v, have)
		case i > rows:
			ui.Column(c).Padding(4, s.PagePad, env.PhoneGap+room, s.PagePad).Children(func() {
				if provs := p.e.API.ProxyProviders(); len(provs) > 0 && p.query == "" {
					p.providers(c, provs, px)
				}
			})
		case p.view == viewGrid:
			p.cardRow(c, v, i-1, cols, px).PaddingX(s.PagePad)
		default: // the rows make up one card
			bottom := float32(0)
			if i == rows {
				bottom = 12
			}
			ui.Column(c).Padding(0, s.PagePad, bottom, s.PagePad).Children(func() {
				env.CardPart(c, p.nodeRow(c, v, i-1, px), i == 1, i == rows)
			})
		}
	}).Grow(1).Basis(0).MinHeight(0).FillWidth().Label(i18n.T("代理"))
	if p.e.PhoneScroll != nil {
		list.TrackScroll(p.e.PhoneScroll(env.Proxies))
	}
}

// phoneHead is the list's first row: the search field, the banners, the groups,
// how their nodes show, and the chosen one's title.
func (p *Page) phoneHead(c *ui.Context, st model.Status, px model.ProxySnapshot, groups []model.ProxyGroup, v *groupView, have bool) {
	s := env.Sizes(c)
	ui.Column(c).Gap(12).Padding(0, 0, 4, 0).Children(func() {
		if p.phone.searching {
			ui.Row(c.Key("search")).PaddingX(s.PagePad).Gap(8).AlignItems(ui.Center).Children(func() {
				env.SearchBox(c, &p.query, i18n.T("搜索节点")).Grow(1).Shrink(1).Bind(&p.search)
				if env.Button(c, env.Btn{Kind: env.Plain, Label: i18n.T("取消")}).Shrink(0).Clicked() {
					p.endSearch()
				}
			})
		}
		p.chainBanner(c.Key("chains"), st, env.BannerPlace{Gap: 12, Side: s.PagePad})
		p.directBanner(c.Key("direct"), st.Mode == model.ModeDirect, env.BannerPlace{Gap: 12, Side: s.PagePad})
		if !have {
			ui.Column(c.Key("empty")).PaddingY(48).Children(func() { p.noGroups(c) })
			return
		}
		p.phoneGroups(c, groups, v.Name, px)
		ui.Row(c.Key("view")).PaddingX(s.PagePad).GapX(8).GapY(12).Wrap().AlignItems(ui.Center).Children(func() {
			p.viewControl(c)
			ui.Spacer(c)
			p.sortButton(c)
		})
		ui.Column(c.Key("title")).PaddingX(s.PagePad).Children(func() {
			p.groupTitle(c, v, px)
			if v.inForce {
				env.Card(c).Padding(6).Margin(4, 0, 0, 0).Children(func() { p.chainGroupPanel(c, v.ProxyGroup, v.chain, px) })
			}
		})
	})
}

// Sizes of a group's card on a phone.
const (
	phoneGroupHigh = 64
	phoneGroupMin  = 132
	phoneGroupMax  = 220
)

// phoneGroups are the groups as a strip of cards that scrolls sideways; a tap
// on one shows its nodes.
func (p *Page) phoneGroups(c *ui.Context, groups []model.ProxyGroup, chosen string, px model.ProxySnapshot) {
	k, s := env.Tokens(c), env.Sizes(c)
	strip := env.HorizontalWheel(ui.ScrollHorizontal(c.Key("groups")).Scrollbars(false).FillWidth(), &p.phone.strip)
	strip.Children(func() {
		row := ui.Row(c).Padding(0, s.PagePad, 4, s.PagePad).Gap(8).AlignItems(ui.Stretch).Role(ui.RoleTabList).FocusGroup(ui.Horizontal)
		row.Label(i18n.T("代理组|类型")).Children(func() {
			for _, g := range groups {
				v, cur := p.groupView(g, px), g.Name == chosen
				b := ui.ButtonBase(c.Key("group:"+g.Name)).Column().AlignItems(ui.Stretch).Justify(ui.Center).Shrink(0).
					MinHeight(phoneGroupHigh).MinWidth(phoneGroupMin).MaxWidth(phoneGroupMax).Padding(8, 16).Gap(2).
					Radius(s.NodeRadius).Background(k.Card).Role(ui.RoleTab).Label(g.Name).Checked(cur).Cursor(ui.CursorPointer)
				env.Elevate(c, b, env.ElevCard)
				env.ContextMenu(c, b, func(m *ui.Menu) { p.groupMenu(c, m, v, px) })
				if b.Pressed() {
					b.Background(k.Track)
				}
				if cur {
					// Inside its edge: the strip, at the page's top, cuts what is out of it.
					b.DrawOver(func(pt *ui.Painter, r ui.Rect) { pt.Stroke(r, k.Ring, s.NodeRadius, k.RingWidth) })
				}
				b.Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						p.groupIcon(c, g.Icon, k.Card)
						env.OneLine(c, env.Text(c, env.TextBodyStrong, g.Name)).Shrink(1).MinWidth(0)
					})
					if text := p.nowText(v); text != "" {
						code := p.groupNowCountry(v, px)
						ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Children(func() {
							if code != "" && env.HasFlag(code) {
								env.FlagIcon(c, code, 14)
							}
							env.NodeName(c, env.Text(c, env.TextCaption, text)).TextColor(k.Muted).Shrink(1).MinWidth(0)
						})
					}
				})
				if cur && p.reveal {
					b.ScrollIntoView(ui.ScrollIntoViewOptions{Inline: ui.ScrollCenter})
					p.reveal = false
				}
				if b.Clicked() && !cur {
					env.Haptic(env.HapticSelect)
					p.choose(g.Name)
				}
			}
		})
	})
}

// groupNowCountry resolves the ISO country code of a group's effective exit
// node, following nested groups up to 8 hops.
func (p *Page) groupNowCountry(v *groupView, px model.ProxySnapshot) string {
	leaf := ""
	if v.inForce && len(v.chain.Hops) > 0 {
		leaf = v.chain.Hops[len(v.chain.Hops)-1]
	} else {
		cur := v.now
		seen := map[string]bool{}
		for range 8 {
			if cur == "" || seen[cur] {
				break
			}
			seen[cur] = true
			i := -1
			for j := range px.Groups {
				if px.Groups[j].Name == cur {
					i = j
					break
				}
			}
			if i < 0 {
				leaf = cur
				break
			}
			cur, _ = p.groupState(px.Groups[i])
		}
	}
	if leaf == "" || leaf == "DIRECT" || leaf == "REJECT" {
		return ""
	}
	if cc := px.Proxies[leaf].ExitCountry; cc != "" {
		return cc
	}
	at, _ := geo.FromName(leaf)
	return at.Country
}

var _ interface {
	env.PhoneBar
	env.PhonePrimary
	Hidden()
} = (*Page)(nil)
