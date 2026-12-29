package rules

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// The 规则 page on a phone (env.Env.Phone, docs/phone-ui.md): what to show
// under the title, and one list that scrolls the custom rules and the
// subscription's, or the rule sets, each rule an item of two lines rather
// than a table row the narrow screen would cut off. The list builds only the
// items in view, as the desktop's table does, so a subscription of many
// thousand rules scrolls as well.

// phoneState is what the page keeps only on a phone.
type phoneState struct {
	list        ui.ListState
	strip       ui.ScrollState // of what to show
	search      ui.Handle
	searching   bool // the search field shows
	focusSearch bool // and takes the focus
	items       []phoneItem
}

// phoneKind is what an item of the phone's list shows.
type phoneKind int

const (
	phoneHead     phoneKind = iota // a section's title and note
	phoneCustom                    // a custom rule
	phoneSub                       // a rule of the subscription
	phoneProvider                  // a rule set
	phoneMsg                       // a card saying why a section is empty
	phoneNote                      // rules are disabled
)

// phoneItem is one item of the phone's list.
type phoneItem struct {
	kind        phoneKind
	at          int // which row of its kind
	title, note string
	first, last bool // the first and last row of a card: rounded corners
}

// PhonePrimary is the top bar's primary button.
func (p *Page) PhonePrimary() *env.Btn { return p.addButton() }

// PhoneActions are the top bar's: the search, 测试地址 and ⋯ with which rules to
// list, and in what order.
func (p *Page) PhoneActions(c *ui.Context) {
	e := p.e
	running := e.API.Status().Core == model.CoreRunning
	if env.IconButton(c, e.Kit, "search", i18n.T("搜索")).Expanded(p.phone.searching || p.query != "").Clicked() {
		// A field with a query stays: it is why rules are missing.
		p.phone.searching = !p.phone.searching
		p.phone.focusSearch = p.phone.searching
		c.Invalidate()
	}
	test := p.testButton(running)
	test.Kind, test.IconOnly = env.Plain, true
	env.Button(c.Key("test"), test)
	env.Menu(c, env.IconButton(c, e.Kit, "more", i18n.T("更多")).Disabled(!running), func(m *ui.Menu) {
		if p.filter == showSets {
			updatable, updating := providersUpdateState(p.loadRuleProviders())
			if env.Item(m, i18n.T("更新全部规则集")).Disabled(!updatable || updating).Chosen() {
				p.updateAll()
			}
			return
		}
		p.statusItems(m)
		if p.filter == showCustom {
			return // in the order the user gave them
		}
		m.Separator()
		byHits := p.sort.Column == "hits"
		if env.Item(m, i18n.T("按命中排序")).Checked(byHits).Chosen() {
			p.sort = ui.SortOrder{Column: "hits", Descending: true}
			if byHits {
				p.sort = ui.SortOrder{Column: "#"}
			}
			p.sorted = p.sort
		}
	}, env.MenuOptions{End: true})
}

// phoneView draws the page on a phone, under the shell's top bar.
func (p *Page) phoneView(c *ui.Context, st model.Status) {
	p.phoneTools(c)
	if st.Core != model.CoreRunning {
		p.stopped(c, st)
		return
	}
	rules := p.liveRules(c)
	p.loadCustomRules() // for the count of those disabled: what is being deleted is not
	if p.filter != showSub && p.filter != showSets {
		s := env.Sizes(c)
		if issues := p.customIssuesNow(); len(issues) > 0 {
			ui.Box(c).Padding(0, s.PagePad, 8, s.PagePad).Children(func() {
				p.customIssuesBanner(c)
			})
		}
	}

	var custom []model.CustomRule
	var hits map[string]model.Rule
	var sub []int
	var provs []model.RuleProvider
	items := p.phone.items[:0]
	group := func(kind phoneKind, n int, why func() string) {
		if n == 0 {
			items = append(items, phoneItem{kind: phoneMsg, at: int(kind), title: why()})
		}
		for i := range n {
			items = append(items, phoneItem{kind: kind, at: i, first: i == 0, last: i == n-1})
		}
	}
	head := func(kind phoneKind, title, note string) {
		if p.filter == showAll {
			items = append(items, phoneItem{kind: phoneHead, at: int(kind), title: title, note: note})
		}
	}
	if p.filter == showSets {
		provs = p.shownProviders()
		group(phoneProvider, len(provs), p.noProviders)
	} else {
		if n := p.countDisabledRules(rules); n > 0 {
			items = append(items, phoneItem{kind: phoneNote, at: n})
		}
		if p.filter != showSub {
			custom, hits = p.customRows(rules)
			head(phoneCustom, i18n.T("自定义规则"), i18n.T("优先于订阅规则"))
			group(phoneCustom, len(custom), p.noCustom)
		}
		if p.filter != showCustom {
			sub = p.subRows(rules)
			head(phoneSub, i18n.T("订阅规则"), p.loadSubName())
			group(phoneSub, len(sub), p.noSub)
		}
	}
	p.phone.items = items

	ls := &p.phone.list
	if target := p.pendingPhoneJump; target >= 0 {
		p.pendingPhoneJump = -1
		for i, it := range items {
			if it.kind == phoneSub && rules[sub[it.at]].Index == target ||
				it.kind == phoneCustom && p.highlightCustomID != "" && custom[it.at].ID == p.highlightCustomID {
				ls.ScrollTo(i, ui.Center)
				break
			}
		}
	}
	ls.Key = func(i int) any {
		switch it := items[i]; it.kind {
		case phoneCustom:
			return "c:" + custom[it.at].ID
		case phoneSub:
			return rules[sub[it.at]].Index
		case phoneProvider:
			return "p:" + provs[it.at].Name
		case phoneNote:
			return "note"
		default: // of the kind of rule it is over, or in place of
			return [2]int{int(it.kind), it.at}
		}
	}
	// The rows move as their hits change: the list stays where it is.
	ls.KeepOffset = true
	s := env.Sizes(c)
	room := env.BarRoom(c) // the list runs on under the bar of tabs
	list := ui.List(c.Key("phone-rules"), ls, len(items), func(i int) {
		it := items[i]
		below := float32(0)
		if i == len(items)-1 {
			below = room + env.PhoneGap
		}
		ui.Column(c).FillWidth().Padding(0, s.PagePad, below, s.PagePad).Children(func() {
			switch it.kind {
			case phoneHead:
				top := float32(8)
				if i > 0 {
					top = 24
				}
				ui.Box(c).Padding(top, 0, 10, 0).Children(func() { sectionTitle(c, it.title, it.note) })
			case phoneMsg:
				emptyCard(c, it.title)
			case phoneNote:
				ui.Box(c).Padding(0, 0, 8, 0).Children(func() { p.disabledNote(c, it.at) })
			case phoneCustom:
				p.phoneRow(c, it, p.customRow(custom[it.at], hits))
			case phoneSub:
				p.phoneRow(c, it, p.subRow(rules[sub[it.at]]))
			case phoneProvider:
				p.phoneCard(c, it).Children(func() { p.providerRow(c, provs[it.at]) })
			}
		})
	}).Grow(1).Basis(0).MinHeight(0).FillWidth().Label(i18n.T("规则|页"))
	if p.e.PhoneScroll != nil {
		list.TrackScroll(p.e.PhoneScroll(env.Rules))
	}
}

// phoneTools are under the title: the search field when asked for, what to
// show, and the status that leaves rules out.
func (p *Page) phoneTools(c *ui.Context) {
	if c.Shortcut(ui.Cmd, ui.KeyF) {
		p.phone.searching, p.phone.focusSearch = true, true
		c.Invalidate()
	}
	pad := env.Sizes(c).PagePad
	ui.Column(c).Gap(8).Padding(0, pad, 12, pad).Shrink(0).Children(func() {
		if p.phone.searching || p.query != "" {
			f := env.SearchBox(c.Key("search"), &p.query, i18n.T("搜索规则")).Bind(&p.phone.search)
			if p.phone.focusSearch {
				p.phone.focusSearch = false
				p.phone.search.Focus(c)
				f.ScrollIntoView()
			}
		}
		p.phoneFilter(c)
		if (p.onlyHit || p.onlyDisabled) && p.filter != showSets {
			env.Button(c.Key("status"), env.Btn{Kind: env.Secondary, Icon: "close", Label: p.status(), OnClick: func() {
				p.onlyHit, p.onlyDisabled = false, false
				c.Invalidate()
			}}).AlignSelf(ui.Start)
		}
	})
}

// phoneFilter chooses what to show. Where the names have no room beside each
// other, as in English on the narrowest phones, they scroll sideways: a
// segmented control would cut the longest.
func (p *Page) phoneFilter(c *ui.Context) {
	short := filterLabels()
	short[showSub] = i18n.T("订阅|分段")
	w, _ := c.Size()
	_, right, _, left := c.SafeArea()
	room := w - left - right - 2*env.Sizes(c).PagePad - 2*3 // the control's edges
	size, weight := env.TextStyle(c, env.TextSegment)
	for _, name := range short {
		w, _ := c.MeasureText(0, ui.Span{Text: name, Size: size, Weight: weight})
		room -= w + 2*14 // a segment's padding
	}
	if room >= 0 || env.TextScale(c) > 1 { // enlarged, they wrap
		p.filterSegment(c, short).FillWidth()
		return
	}
	pick := p.filter
	if env.NamedSegmentStrip(c, "filter", &pick, &p.phone.strip, short, filterLabels()).Label(i18n.T("规则来源")).Changed() {
		p.filter = pick
		c.Invalidate()
	}
}

// phoneCard is a row's part of its card, which is drawn row by row so that
// the list can build only the rows in view.
func (p *Page) phoneCard(c *ui.Context, it phoneItem) ui.Element {
	k := env.Tokens(c)
	box := env.CardPart(c, ui.Column(c).FillWidth().Background(k.Card), it.first, it.last)
	if !it.first {
		box.DrawOver(func(p *ui.Painter, r ui.Rect) { p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: 1}, k.Hair, 0) })
	}
	return box
}

// phoneRow is a rule in two lines, its content over its type and hits, then
// where it goes and ⋯.
func (p *Page) phoneRow(c *ui.Context, it phoneItem, r row) {
	k, s := env.Tokens(c), env.Sizes(c)
	q := strings.TrimSpace(p.query)
	card := p.phoneCard(c, it)
	if r.marked {
		card.Background(k.AccentSoft.Over(k.Card))
	}
	env.ContextMenu(c, card, func(m *ui.Menu) { p.rowMenu(m, r) })
	card.Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).MinHeight(s.TableRow).Padding(10, 4, 10, s.CardPad).Children(func() {
			ui.Column(c).Gap(2).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
				env.OneLine(c, highlight(c, env.TextBodyStrong, r.name(), q, ruleInk(k, r))).MinWidth(0)
				env.OneLine(c, highlight(c, env.TextCaption, phoneLine(c, r), q, k.Muted)).FontFeatures("tnum").MinWidth(0)
				if r.rule.Disabled {
					env.Tag(c, i18n.T("已临时停用"), "orange").AlignSelf(ui.Start)
				}
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).MaxWidthPercent(40).Children(func() { p.policy(c, r, q) })
			p.moreButton(c, r)
		})
	})
}

// phoneLine is the second line of a phone's row: the rule's type, its hits
// and, where there is room for it in full, when the last one was.
func phoneLine(c *ui.Context, r row) string {
	line := i18n.Tn(int(r.rule.HitCount), "命中 %s", env.FmtInt(r.rule.HitCount))
	if r.payload != "" {
		line = r.typ + " · " + line
	}
	if r.rule.HitCount == 0 || r.rule.HitAt.IsZero() {
		return line
	}
	long := line + " · " + env.FmtAgo(r.rule.HitAt)
	if env.TextScale(c) > 1 {
		return long // it wraps (env.OneLine)
	}
	// What phoneRow leaves it beside the policy and ⋯.
	s := env.Sizes(c)
	w, _ := c.Size()
	_, right, _, left := c.SafeArea()
	room := w - left - right - 2*s.PagePad - s.CardPad - 4
	size, weight := env.TextStyle(c, env.TextSegment)
	policy, _ := c.MeasureText(0, ui.Span{Text: env.Shown(r.policy), Size: size, Weight: weight})
	room -= min(8+8+policy, room*0.4) + s.Control + 2*8
	size, weight = env.TextStyle(c, env.TextCaption)
	if need, _ := c.MeasureText(0, ui.Span{Text: long, Size: size, Weight: weight, Features: "tnum"}); need > room {
		return line
	}
	return long
}
