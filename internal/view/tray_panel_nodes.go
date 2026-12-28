package view

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/geo"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/view/env"
)

// The card of the nodes (specs/tray-panel §2).
const (
	trayHeadH      = 44 // the line over the list
	trayRowsMost   = 6
	trayRowsMin    = 2
	trayListPad    = 6 // around the list
	trayRowPad     = 8 // in a row, on the left and right, and between its parts
	trayRowRoom    = 4 // at least, over and under a row's text
	trayRowLine    = 1.5
	trayViaMax     = 120 // the node a group leads to
	trayDelayMin   = 28
	trayFade       = 40  // at the end of the list, while more lies below
	trayLarge      = 1.5 // the scale of text from which on a line has room for less
	trayMarkIconSz = 10  // check or pin icon inside the active badge circle
	trayRowFlagSz  = 16  // circular flag size inside node rows
)

// trayRow is a node, or a group, in the list.
type trayRow struct {
	name string
	id   string // the member it chooses; "" for 自动
	icon string
	tip  string // what shows of it as the pointer rests on it

	icons     bool   // some of the list have one: room for it
	badge     bool   // reserve the flag/kind icon slot so row labels align
	code      string // ISO country code for a circular flag icon
	kindIcon  string // fallback icon when no flag exists
	groupKind bool   // true for nested proxy groups and 自动

	main  bool   // the main group
	cur   bool   // it is in use
	pin   bool   // a click fixes the group to it: its mark is a pin
	down  bool   // the group is fixed to it, and it does not work
	via   string // the node it leads to, where that is another
	test  string // whose delay it shows; none for 自动
	delay int
	busy  bool
}

// trayGroups are the groups and nodes there are.
type trayGroups struct {
	model.ProxySnapshot
	byName map[string]model.ProxyGroup
	chains []model.ProxyChain
}

// trayChosen is groups as they are once what was just clicked is done, which
// shows at once, in the head and in the list; if it fails both go back.
func trayChosen(groups []model.ProxyGroup, group, node, fixGroup string, fix *string) []model.ProxyGroup {
	groups = slices.Clone(groups)
	for i := range groups {
		g := &groups[i]
		if node != "" && group == g.Name {
			g.Now = node
		}
		if fix != nil && fixGroup == g.Name {
			g.Fixed = *fix
		}
	}
	return groups
}

// nodesCard is how another node is chosen, while the core runs: a line that
// names the group, over a list of its nodes, or of the groups.
func (p *trayPanel) nodesCard(c *ui.Context, st model.Status, px model.ProxySnapshot) ui.Element {
	from := trayGroups{px, make(map[string]model.ProxyGroup, len(px.Groups)), p.h.hostAPI().ProxyChains()}
	for _, g := range px.Groups {
		from.byName[g.Name] = g
	}

	return p.card(c.Key("nodes")).Clip().Shrink(0).Transition(trayFadeIn(0)).Children(func() {
		groups := visibleTrayGroups(px, st)
		g, ok := p.activeGroup(groups, px, st)
		if !ok {
			env.Text(c, env.TextCaption, i18n.T("暂无可用代理组")).TextColor(env.Tokens(c).Muted).TextAlign(ui.Center).Padding(16, 12)
			return
		}
		p.follow(c, st, g)
		p.canSearch = true
		if len(groups) == 1 {
			p.groupView = false
		}

		direct := st.Mode == model.ModeDirect && !p.groupView && !p.searching
		large := env.TextScale(c) >= trayLarge
		note := func() ui.Element {
			return env.Text(c, env.TextCaption, i18n.T("直连时不生效")).TextColor(env.Tokens(c).WarnText).SingleLine()
		}
		p.nodesHead(c, g, len(groups) > 1, direct, from, func() {
			if direct && !large {
				note().Padding(0, 4).Shrink(0) // the name of the group gives way
			}
		})
		if direct && large {
			note().Padding(0, trayListPad+trayRowPad, trayRowPad)
		}
		ui.Box(c).Height(1).Background(env.Tokens(c).Hair).Shrink(0)
		if p.groupView {
			p.rowList(c, &p.groupList, groupRows(groups, g.Name, from, p.query), len(groups), i18n.T("代理组"),
				i18n.Tf("没有匹配“%s”的代理组", p.query), func(r *trayRow) {
					p.focusList = p.searching
					p.selectGroup(r.id)
				})
			return
		}
		all := nodeRows(g, from, "")
		none := i18n.T("该代理组暂无节点")
		rows := all
		if strings.TrimSpace(p.query) != "" {
			rows = nodeRows(g, from, p.query)
			none = i18n.Tf("没有匹配“%s”的节点", p.query)
		}
		var choose func(r *trayRow)
		switch {
		case g.CanFix():
			choose = func(r *trayRow) {
				p.stay()
				switch {
				case r.id != "" && r.id != g.Fixed:
					p.fixNode(g.Name, r.id)
				case g.Fixed != "":
					p.unfixGroup(g.Name)
				}
			}
		case g.Type == model.GroupSelect:
			choose = func(r *trayRow) {
				p.stay()
				p.selectNode(g.Name, r.id)
			}
		}
		p.rowList(c, &p.nodeList, rows, len(all), g.Name, none, choose)
	})
}

// trayFollowFor is how long the nodes stay as they are until those of a
// subscription just chosen, or of a core just started, are taken to be all there.
const trayFollowFor = 3 * time.Second

// follow has the list go to the node in use when it is of another group, and
// while the nodes are still to come: those from before are there for a while,
// then the core has the first one in use, and only then the one chosen last is.
func (p *trayPanel) follow(c *ui.Context, st model.Status, g model.ProxyGroup) {
	same := g.Name == p.listGroup && g.Now == p.listNow && slices.Equal(g.All, p.listAll)
	if g.Name != p.listGroup {
		p.locate = true
	}
	if p.listGroup != "" && st.CurrentSubscription != p.listSub {
		p.following, p.followTo = true, time.Time{}
	}
	p.listSub, p.listGroup, p.listNow, p.listAll = st.CurrentSubscription, g.Name, g.Now, g.All
	if p.searching {
		p.stay()
	}
	if !p.following {
		return
	}
	now := c.Now()
	switch {
	case !p.followTo.IsZero() && !now.Before(p.followTo):
		p.following = false
		return
	case !same:
		p.locate = p.locate || !p.groupView
		p.followTo = now.Add(trayFollowFor)
	case p.followTo.IsZero():
		p.followTo = now.Add(trayFollowFor)
	}
	c.After(p.followTo.Sub(now))
}

// stay ends follow: the user has the list of the nodes somewhere.
func (p *trayPanel) stay() {
	if !p.groupView {
		p.following = false
	}
}

// nodesHead is the line over the list: the group, 测速 and 搜索; the way back
// from the groups; or the search field. note goes after the name of the group.
func (p *trayPanel) nodesHead(c *ui.Context, g model.ProxyGroup, several, direct bool, from trayGroups, note func()) {
	tk := env.Tokens(c)
	find := i18n.T("搜索节点")
	if p.groupView {
		find = i18n.T("搜索代理组")
	}
	head := ui.Row(c.Key("head")).MinHeight(trayHeadH).Padding(0, trayListPad).Gap(2).AlignItems(ui.Center).Shrink(0)
	if p.searching {
		// The field takes an Escape while it holds text, to clear it: that one
		// closes the search as well, or what is open over it, and the text stays.
		head.ObserveInput(func(ev ui.InputEvent) {
			if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape && ev.Mods == 0 {
				p.searchEsc = true
			}
		})
		text := p.query
		head.Children(func() {
			field := env.SearchBox(c.Key("field"), &p.query, find).Background(tk.Track).NoShadow().Grow(1).Shrink(1).MinWidth(0).AutoFocus().Bind(&p.field)
			if p.focusField {
				field.Focus()
			}
			if p.searchEsc && p.tunAsk != nil {
				p.query = text
			} else if field.Changed() {
				p.keyed = false
				p.nodeList.ScrollTo(0, ui.Start)
				p.groupList.ScrollTo(0, ui.Start)
			}
			env.Button(c.Key("cancel"), env.Btn{Kind: env.Plain, Label: i18n.T("取消"), OnClick: p.closeSearch}).Padding(4, 10).Shrink(0)
		})
		p.focusField = false
		return
	}

	head.Children(func() {
		name := g.Name
		if name == "GLOBAL" {
			name = i18n.T("全局")
		}
		switch {
		case p.groupView:
			back := i18n.T("返回节点列表")
			btn := env.Button(c.Key("group"), env.Btn{Kind: env.Plain, Icon: "back", Label: i18n.T("代理组"), Tip: back, OnClick: func() { p.showGroups(false) }}).
				Label(back).Padding(4, trayRowPad).Background(tk.Track)
			if tk.OutlineWidth > 0 {
				btn.Border(tk.OutlineWidth, tk.Outline)
			}
		case several:
			icon := ""
			if !direct && env.TextScale(c) == 1 {
				icon = "layers"
			}
			btn := env.Button(c.Key("group"), env.Btn{Kind: env.Plain, Icon: icon, Label: name, Tip: name, Chevron: true, Cut: true, OnClick: func() { p.showGroups(true) }}).
				Label(i18n.Tf("切换代理组，当前 %s", name)).Padding(4, trayRowPad).Background(tk.Track).Shrink(1).MinWidth(0)
			if tk.OutlineWidth > 0 {
				btn.Border(tk.OutlineWidth, tk.Outline)
			}
		default:
			env.NodeName(c, env.Text(c, env.TextControl, name).SingleLine()).Tooltip(env.Shown(name)).Padding(0, trayRowPad).Shrink(1).MinWidth(0)
		}
		note()
		ui.Spacer(c)
		if !p.groupView {
			p.testButton(c, g, from)
		}
		find := env.Button(c.Key("search"), env.Btn{Kind: env.Plain, Icon: "search", IconOnly: true, Label: i18n.T("搜索"), Tip: p.work.e.KeyTip("F"),
			OnClick: p.openSearch}).Shrink(0)
		if p.focusSearch {
			find.Focus()
		}
	})
	p.focusSearch = false
}

// testButton tests all nodes of g, or stops the tests under way. A member that is
// a group is tested as long as any node of its own is.
func (p *trayPanel) testButton(c *ui.Context, g model.ProxyGroup, from trayGroups) {
	api := p.h.hostAPI()
	testing := from.TestTotal > 1 && slices.ContainsFunc(g.All, func(n string) bool { return from.Proxies[n].Testing || from.Proxies[from.leaf(n)].Testing })
	if testing {
		env.Button(c.Key("test"), env.Btn{Kind: env.Plain, Busy: env.TextScale(c) < trayLarge, Cut: true, Label: i18n.Tf("停止 %d/%d", from.TestDone, from.TestTotal),
			OnClick: func() { p.h.runJob(i18n.T("测速没有停止"), api.CancelDelayTests, "") }}).Padding(4, 10).Shrink(0)
		return
	}
	env.Button(c.Key("test"), env.Btn{Kind: env.Plain, Icon: "bolt", IconOnly: true, Label: i18n.T("测试延迟"), OnClick: func() {
		p.h.runJob(testFailed(g.Name), func() error { return api.TestGroupDelay(g.Name) }, i18n.Tf("「%s」测速完成", g.Name))
	}}).Shrink(0)
}

func (p *trayPanel) showGroups(on bool) {
	p.groupView, p.locate, p.keyed = on, true, false
}

func (p *trayPanel) openSearch() {
	p.searching, p.focusField, p.keyed = true, true, false
}

func (p *trayPanel) closeSearch() {
	if p.searching {
		p.searching, p.query, p.keyed = false, "", false
		p.focusSearch, p.locate = true, true
	}
}

// nodeRows are the members of g that query is in, after 自动 where g chooses by
// itself.
func nodeRows(g model.ProxyGroup, from trayGroups, query string) []trayRow {
	names := filterTrayNodes(g, query)
	rows := make([]trayRow, 0, len(names)+1)
	down := g.CanFix() && g.Fixed != "" && g.Now != "" && g.Now != g.Fixed
	if g.CanFix() && strings.TrimSpace(query) == "" && len(names) > 0 {
		auto := trayRow{name: i18n.T("自动"), cur: g.Fixed == "", badge: true, kindIcon: "bolt", groupKind: true}
		if g.Fixed == "" || down {
			auto.via = profile.DisplayName(from.leaf(g.Now), from.chains)
		}
		rows = append(rows, auto)
	}
	for _, n := range names {
		r := trayRow{name: n, id: n, tip: n, badge: true}
		switch {
		case g.CanFix():
			r.pin, r.cur = true, n == g.Fixed
			r.down = r.cur && down
		case g.Type == model.GroupSelect:
			r.cur = n == g.Now
		}
		pg, group := from.byName[n]
		switch {
		case group:
			r.groupKind = true
			if pg.Type == model.GroupSelect {
				r.kindIcon = "layers"
			} else {
				r.kindIcon = "bolt"
			}
		case n == "DIRECT":
			r.kindIcon = "conns"
		case n == "REJECT":
			r.kindIcon = "close"
		default:
			if at, ok := geo.FromName(n); ok {
				r.code = at.Country
			}
			r.kindIcon = "proxies"
		}
		if meta := trayNodeMeta(n, from.Proxies[n], group); meta != "" {
			r.tip += "\n" + meta
		}
		r.measured(from)
		rows = append(rows, r)
	}
	return rows
}

// groupRows are the groups that query is in, or in the name of their node; the
// list shows the nodes of active.
func groupRows(groups []model.ProxyGroup, active string, from trayGroups, query string) []trayRow {
	q := strings.ToLower(strings.TrimSpace(query))
	rows := make([]trayRow, 0, len(groups))
	for _, g := range groups {
		r := trayRow{name: g.Name, id: g.Name, icon: g.Icon, tip: g.Name, main: g.Name == from.MainGroup, cur: g.Name == active}
		if g.Name == "GLOBAL" {
			r.name = i18n.T("全局")
		}
		if g.Type == model.GroupSelect {
			r.kindIcon = "layers"
		} else {
			r.kindIcon = "bolt"
		}
		r.groupKind = true
		r.measured(from)
		if q == "" || strings.Contains(strings.ToLower(r.name+"\n"+r.via), q) {
			rows = append(rows, r)
		}
	}
	icons := slices.ContainsFunc(groups, func(g model.ProxyGroup) bool { return strings.TrimSpace(g.Icon) != "" })
	for i := range rows {
		rows[i].icons = icons
		rows[i].badge = !icons
	}
	return rows
}

// measured gives r the node it leads to, and the delay of that.
func (r *trayRow) measured(from trayGroups) {
	node := from.leaf(r.id)
	pr := from.Proxies[node]
	r.test, r.delay, r.busy = node, pr.Delay, pr.Testing
	if node != r.id {
		r.via = profile.DisplayName(node, from.chains)
	}
}

// says is what a screen reader hears of r after its name.
func (r *trayRow) says() string {
	var words []string
	if r.via != "" {
		words = append(words, r.via)
	}
	switch {
	case r.cur && r.pin:
		words = append(words, i18n.T("已固定"))
	case r.cur:
		words = append(words, i18n.T("已选中"))
	}
	switch {
	case r.down:
		words = append(words, i18n.T("不可用"))
	case r.delay < 0:
		words = append(words, env.FmtDelay(r.delay, false))
	case r.delay > 0:
		words = append(words, i18n.Tf("%s 毫秒", strconv.Itoa(r.delay)))
	}
	return strings.Join(words, ", ")
}

// trayRowH is the height of a row: that of a menu's item, more for larger text.
func trayRowH(c *ui.Context) float32 {
	size, _ := env.TextStyle(c, env.TextBody)
	return float32(math.Ceil(float64(max(env.Sizes(c).MenuItem, size*trayRowLine+2*trayRowRoom))))
}

// rowList shows rows, of full there are without the search, or none in their
// place. choose, where a row can be chosen, is told which was. The list is as
// high as full need, whatever is searched for, in whole rows: at most
// trayRowsMost, and as many as the panel has room for (fitRows).
func (p *trayPanel) rowList(c *ui.Context, state *ui.ListState, rows []trayRow, full int, label, none string, choose func(r *trayRow)) {
	p.rowH = trayRowH(c)
	p.rowsWant = max(trayRowsMin, min(full, trayRowsMost))
	n, before := p.rowsThatFit(p.rowsRoom), p.rowsShown
	p.rowsShown = n
	pad := trayListPad - p.rowsTight.list
	h := float32(n) * p.rowH

	if len(rows) == 0 {
		ui.Column(c.Key("none")).Height(h).Margin(pad, trayListPad).Padding(0, trayRowPad).Center().Shrink(0).Children(func() {
			env.Text(c, env.TextCaption, none).TextColor(env.Tokens(c).Muted).TextAlign(ui.Center).MaxLines(2).Role(ui.RoleStatus)
		}).Bind(&p.rows)
		p.focusList = false
		return
	}
	cur := slices.IndexFunc(rows, func(r trayRow) bool { return r.cur })
	at := -1 // where the keys are
	if p.keyed {
		at = slices.IndexFunc(rows, func(r trayRow) bool { return r.id == p.keyAt })
	}

	built := map[int]ui.Element{}
	state.Key = func(i int) any { return rows[i].id }
	state.Label = func(i int) string { return rows[i].name }
	list := ui.List(c.Key("rows"), state, len(rows), func(i int) { built[i] = p.row(c, &rows[i], choose) }).
		Height(h).Margin(pad, trayListPad).Shrink(0).Label(label).Focusable().FocusRing(false).
		Scrollbars(false) // it would lie over the delays, and take their clicks
	list.Bind(&p.rows)
	list.HandleInput(func(ev ui.InputEvent) bool {
		if ev.Kind == ui.InputScroll || ev.Kind == ui.InputPointerDown || ev.Kind == ui.InputKeyDown && ev.Key == ui.KeySpace {
			p.stay()
		}
		return false // the list has it, too
	})
	if p.focusList {
		p.focusList = false
		list.Focus()
	}
	// shows reports whether most of row i was in sight in the last frame, and
	// reveal brings it there, not where the last one fades.
	shows := func(i int) bool {
		el, ok := built[i]
		if !ok {
			return false
		}
		b, in := el.LayoutBounds(), list.LayoutBounds()
		mid := b.Y + b.H/2
		return b.H > 0 && mid > in.Y && mid < in.Y+in.H
	}
	first, last := state.Visible()
	reveal := func(i int) {
		if i >= first+n-1 && i < len(rows)-1 {
			i++
		}
		state.ScrollIntoView(i)
	}
	located := p.locate
	switch {
	case p.locate:
		if cur >= 0 {
			state.ScrollTo(max(0, cur-(n-1)/2), ui.Start)
		}
		if list.LayoutBounds().H == h {
			p.locate = false
		} else { // it is laid out by then
			c.Invalidate()
		}
	case n < before: // what it was at stays in sight
		i := cur
		if p.keysShow && at >= 0 {
			i = at
		}
		if i >= 0 && shows(i) {
			reveal(i)
		}
	}
	if more := len(rows) > n && !state.AtEnd(); more {
		tk := env.Tokens(c)
		if tk.OutlineWidth > 0 {
			list.DrawOver(func(pt *ui.Painter, r ui.Rect) {
				pt.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - tk.OutlineWidth, W: r.W, H: tk.OutlineWidth}, tk.Outline, 0)
			})
		} else {
			list.MaskLinearGradient(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
				{Color: tk.Text, At: 0}, {Color: tk.Text, At: 1 - trayFade/h}, {Color: tk.Text.Alpha(env.FadeListEnd), At: 1},
			}})
		}
	}

	// The keys move in the list from the search field, too. They choose nothing
	// but with Enter, and no row that is out of sight.
	field := c.Resolve(p.field) // none without the search
	goTo := func(i int) {
		at = max(0, min(i, len(rows)-1))
		p.keyed, p.keyAt, p.keyRow = true, rows[at].id, at
	}
	begin := cur
	if begin < 0 {
		begin = max(0, first)
	}
	in := list.FocusVisible()
	switch {
	case p.keyed && at < 0: // its row is gone
		if located {
			goTo(begin)
		} else {
			goTo(max(first, min(p.keyRow, last)))
			reveal(at)
		}
	case in && !p.keysIn || in && at < 0:
		if at < 0 {
			goTo(begin)
		}
		if !located {
			reveal(at)
		}
	case at >= 0:
		p.keyRow = at
	}
	p.keysIn = in
	moved := false
	for _, k := range []struct {
		key ui.Key
		by  int
		own bool // the field has another use for it
	}{
		{ui.KeyDown, 1, false}, {ui.KeyUp, -1, false}, {ui.KeyPageDown, n - 1, false}, {ui.KeyPageUp, 1 - n, false},
		{ui.KeyHome, -len(rows), true}, {ui.KeyEnd, len(rows), true},
	} {
		if !list.Shortcut(0, k.key) && !(field.Valid() && !k.own && field.Shortcut(0, k.key)) {
			continue
		}
		if at < 0 {
			goTo(begin)
		} else {
			goTo(at + k.by)
		}
		p.stay()
		reveal(at)
		moved = true
		c.Announce(strings.Join([]string{rows[at].name, rows[at].says()}, ", "))
		c.Invalidate()
	}
	if (list.Shortcut(0, ui.KeyEnter) || field.Valid() && field.Submitted()) && at >= 0 && choose != nil && !c.ShortcutRepeated() {
		if moved || shows(at) {
			choose(&rows[at])
		} else {
			reveal(at)
		}
		c.Invalidate()
	}
	p.keysShow = in || field.Valid() && field.FocusWithin()
}

// row is a row of the list: a click chooses it, and one on its end, where the
// delay is, measures that again.
func (p *trayPanel) row(c *ui.Context, r *trayRow, choose func(r *trayRow)) ui.Element {
	tk, s := env.Tokens(c), env.Sizes(c)
	radius := s.NodeRadius - trayListPad
	el := ui.Row(c.Key("row")).Height(p.rowH).AlignItems(ui.Center)
	el.Draw(func(pt *ui.Painter, b ui.Rect) {
		at := p.keysShow && p.keyed && p.keyAt == r.id
		if at {
			pt.Fill(b, tk.Track, radius)
		}
		if choose != nil && el.Valid() && el.Hovered() {
			pt.Fill(b, tk.Hover, radius)
		}
		if at {
			pt.Stroke(b, tk.Focus, radius, 2)
		}
	})
	el.Children(func() {
		var main ui.Element
		if choose != nil {
			// The focus stays where the keys are.
			main = ui.ButtonBase(c.Key("choose")).KeepFocus().TabStop(false).Cursor(ui.CursorPointer)
		} else {
			main = ui.Row(c.Key("choose")).Role(ui.RoleListItem)
		}
		right := float32(0)
		if r.test == "" {
			right = trayRowPad + 2 // as far in as the delays
		}
		main.Row().Grow(1).Shrink(1).Basis(0).MinWidth(0).FillHeight().Padding(0, right, 0, trayRowPad).Gap(trayRowPad).
			Justify(ui.Start).AlignItems(ui.Center).Label(r.name).Value(r.says()).Tooltip(env.Shown(r.tip))
		main.Children(func() { p.rowText(c, r, el, choose != nil) })
		if choose != nil && main.Clicked() {
			p.keyed = false
			choose(r)
			c.Invalidate() // the head shows it, too
		}
		if r.test != "" {
			p.rowDelay(c, r)
		}
	})
	return el
}

func (p *trayPanel) rowText(c *ui.Context, r *trayRow, row ui.Element, can bool) {
	tk, s := env.Tokens(c), env.Sizes(c)
	icon := s.IconInline
	mark := ui.Box(c.Key("mark")).Size(icon, icon).Shrink(0).AccessHidden(true)
	mark.Children(func() {
		name, shown := "check", float32(0)
		if r.pin {
			name = "pin"
		}
		if r.cur {
			shown = 1
		}
		op := mark.AnimateTo("shown", shown, env.MotionCheck)
		if op > 0 {
			ui.Row(c).Center().Size(icon, icon).Radius(env.RadiusFull).Background(tk.Accent).Opacity(op).Children(func() {
				ui.Icon(c, env.Icon(name)).Size(trayMarkIconSz, trayMarkIconSz).TextColor(tk.OnAccent)
			})
			return
		}
		if r.pin && can && row.Hovered() {
			ui.Icon(c, env.Icon("pin")).Size(icon, icon).TextColor(tk.Muted)
		}
	})
	large := env.TextScale(c) >= trayLarge
	switch {
	case r.icons && !large:
		ui.Row(c).Width(trayGroupIconSz).Shrink(0).Children(func() { p.groupIcon(c, r.icon, tk.Card) })
	case r.badge && !large:
		ui.Row(c).Center().Size(trayRowFlagSz, trayRowFlagSz).Shrink(0).AccessHidden(true).Children(func() {
			if r.code != "" && env.FlagIcon(c, r.code, trayRowFlagSz) {
				return
			}
			ink := tk.Muted
			switch {
			case r.cur:
				ink = tk.AccentText
			case r.groupKind:
				ink = tk.Nav
			}
			ui.Icon(c, env.Icon(r.kindIcon)).Size(icon, icon).TextColor(ink)
		})
	}
	title := ui.Row(c).Shrink(1).MinWidth(0).Gap(6).AlignItems(ui.Center)
	if !large || r.via == "" {
		title.Grow(1)
	}
	title.Children(func() {
		level := env.TextBody
		if r.cur {
			level = env.TextBodyStrong
		}
		size, weight := env.TextStyle(c, level)
		name := env.Highlight(c, r.name, strings.TrimSpace(p.query), tk.Text).FontSize(size).FontWeight(weight)
		env.NodeName(c, name.SingleLine()).Shrink(1).MinWidth(0)
		if r.main {
			env.Tag(c, i18n.T("主"), "accent")
		}
	})
	if r.via != "" {
		via := env.NodeName(c, env.Text(c, env.TextCaption, r.via).TextColor(tk.Muted).SingleLine()).MaxWidth(trayViaMax).Shrink(0)
		if large { // the name has its room first
			via.MaxWidth(trayPanelWidth).Grow(1).Shrink(1).Basis(0).MinWidth(0).TextAlign(ui.End)
		}
	}
}

// rowDelay is the delay of r, or that it does not work, at the end of the row,
// all of which takes the click.
func (p *trayPanel) rowDelay(c *ui.Context, r *trayRow) {
	tk := env.Tokens(c)
	el := ui.ButtonBase(c.Key("delay")).KeepFocus().TabStop(false).FillHeight().AlignItems(ui.Center).
		Padding(0, 4, 0, 2).Shrink(0).Cursor(ui.CursorPointer).Disabled(r.busy).DimDisabled(false).
		Label(i18n.Tf("测试 %s 延迟", r.name)).Tooltip(i18n.T("测试该节点延迟"))
	el.Children(func() {
		pill := ui.Row(c).MinWidth(trayDelayMin).Justify(ui.End).AlignItems(ui.Center).Padding(2, 6).Radius(env.RadiusFull)
		if el.Hovered() {
			pill.Background(tk.Track)
		}
		pill.Children(func() {
			switch {
			case r.down && !r.busy:
				env.Tag(c, i18n.T("不可用"), "orange")
			case r.delay == 0 && !r.busy:
				env.Text(c, env.TextCaption, i18n.T("未测")).TextColor(tk.Muted).SingleLine()
			default:
				env.Delay(c, r.delay, r.busy)
			}
		})
	})
	if el.Clicked() {
		node := r.test
		p.h.runJob(testFailed(node), func() error { return p.h.hostAPI().TestProxyDelay(node) }, i18n.Tf("「%s」测速完成", node))
	}
}

// rowsThatFit is how many rows of the list room has space for.
func (p *trayPanel) rowsThatFit(room float32) int {
	if room == 0 { // not known yet
		return p.rowsWant
	}
	return max(trayRowsMin, min(p.rowsWant, int(room/p.rowH)))
}

// trayTight is how much less there is over and under the list, and in each gap
// of the panel, for the least rows to be whole.
type trayTight struct{ list, gap float32 }

// tightFor is that with room for the rows, among gaps of the panel. What
// closing up does not make up for is left to scroll.
func (p *trayPanel) tightFor(room float32, gaps int) (t trayTight) {
	lacks := trayRowsMin*p.rowH - room
	if room == 0 || lacks <= 0 || lacks > 2*trayListPad+float32(gaps)*trayGap/2 {
		return t
	}
	t.list = min(trayListPad, float32(math.Ceil(float64(lacks/2))))
	if lacks -= 2 * t.list; lacks > 0 {
		t.gap = float32(math.Ceil(float64(lacks) / float64(gaps)))
	}
	return t
}

// fitRows has the list give up the rows that top, what is over nodes, its card,
// has too much, gaps included; then top scrolls. The next frame knows of what
// this one laid out: el, the panel, asks for it as it is drawn.
func (p *trayPanel) fitRows(c *ui.Context, el, top, nodes, foot ui.Element, gaps int) {
	rows := c.Resolve(p.rows)
	if !rows.Valid() {
		return
	}
	line := env.Tokens(c).Hair
	el.DrawOver(func(pt *ui.Painter, r ui.Rect) {
		if !rows.Valid() || !top.Valid() || !nodes.Valid() || !foot.Valid() {
			return
		}
		others := top.LayoutBounds().H + nodes.LayoutBounds().H + trayGap - p.rowsTight.gap - rows.LayoutBounds().H +
			2*p.rowsTight.list + float32(gaps)*p.rowsTight.gap
		p.rowsRoom = p.maxH - trayPanelPad - foot.LayoutBounds().H + trayFootOver - others
		tight := p.tightFor(p.rowsRoom, gaps)
		if p.rowsThatFit(p.rowsRoom) != p.rowsShown || tight != p.rowsTight {
			p.rowsTight = tight
			pt.AnimationFrame()
		}
		// More of top lies below: the card does not look like the end of it.
		if b, card := top.LayoutBounds(), nodes.LayoutBounds(); b.Y+b.H > card.Y+0.5 {
			pt.Fill(ui.Rect{X: r.X, Y: card.Y - 1, W: r.W, H: 1}, line, 0)
		}
	})
}

// selectNode has the group go through nodeName, which shows at once.
func (p *trayPanel) selectNode(groupName, nodeName string) {
	p.mu.Lock()
	p.pendingGroup, p.pendingNode = groupName, nodeName
	p.mu.Unlock()
	p.runWithClear(i18n.T("节点没有切换"), func() error {
		return p.h.hostAPI().SelectProxy(groupName, nodeName)
	}, i18n.Tf("已切换到 %s", nodeName), func() {
		p.mu.Lock()
		if p.pendingGroup == groupName && p.pendingNode == nodeName {
			p.pendingGroup, p.pendingNode = "", ""
		}
		p.mu.Unlock()
	})
}

// leaf follows the choices of the groups from name to a node, or to the
// group that makes none.
func (from trayGroups) leaf(name string) string {
	for range 8 { // the way through them may be a circle
		g, ok := from.byName[name]
		if !ok || g.Now == "" {
			break
		}
		name = g.Now
	}
	return name
}

func (p *trayPanel) activeGroup(groups []model.ProxyGroup, px model.ProxySnapshot, st model.Status) (model.ProxyGroup, bool) {
	if p.lastMode != st.Mode {
		if p.lastMode == model.ModeGlobal || st.Mode == model.ModeGlobal {
			p.group = ""
			p.locate = true
		}
		p.lastMode = st.Mode
	}
	if p.group != "" {
		for _, g := range groups {
			if g.Name == p.group {
				return g, true
			}
		}
	}
	g, ok := mainGroup(px, st)
	if ok {
		p.group = g.Name
		return g, true
	}
	if len(groups) > 0 {
		p.group = groups[0].Name
		return groups[0], true
	}
	return model.ProxyGroup{}, false
}

func visibleTrayGroups(px model.ProxySnapshot, st model.Status) []model.ProxyGroup {
	var out []model.ProxyGroup
	for _, g := range px.Groups {
		if g.Name == "GLOBAL" {
			if st.Mode == model.ModeGlobal {
				out = append([]model.ProxyGroup{g}, out...)
			}
			continue
		}
		if g.Hidden {
			continue
		}
		out = append(out, g)
	}
	return out
}

func filterTrayNodes(g model.ProxyGroup, query string) []string {
	q := strings.ToLower(strings.TrimSpace(query))
	seen := make(map[string]struct{}, len(g.All))
	out := make([]string, 0, len(g.All))
	for _, n := range g.All {
		if _, dup := seen[n]; dup {
			continue
		}
		seen[n] = struct{}{}
		if profile.IsChainClone(n) {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(n), q) {
			continue
		}
		out = append(out, n)
	}
	return out
}

func trayNodeMeta(name string, pr model.Proxy, group bool) string {
	var parts []string
	switch {
	case group:
		parts = append(parts, i18n.T("代理组|类型"))
	case name == "DIRECT" || name == "REJECT":
		parts = append(parts, i18n.T("内置"))
	case pr.Type != "":
		parts = append(parts, env.ProtoName(pr.Type))
	}
	if pr.Provider != "" {
		parts = append(parts, pr.Provider)
	}
	if pr.UDP && !group && name != "DIRECT" && name != "REJECT" {
		parts = append(parts, "UDP")
	}
	return strings.Join(parts, " · ")
}

// fixNode 乐观地把 url-test/fallback 分组固定到 nodeName。
func (p *trayPanel) fixNode(groupName, nodeName string) {
	api := p.h.hostAPI()
	fixedCopy := nodeName
	p.mu.Lock()
	p.pendingGroup, p.pendingNode = groupName, nodeName
	p.pendingFixGroup, p.pendingFix = groupName, &fixedCopy
	p.mu.Unlock()
	p.runWithClear(i18n.T("节点没有固定"), func() error {
		return api.SelectProxy(groupName, nodeName)
	}, i18n.Tf("已固定到 %s", nodeName), func() {
		p.mu.Lock()
		if p.pendingGroup == groupName && p.pendingNode == nodeName {
			p.pendingGroup, p.pendingNode = "", ""
		}
		if p.pendingFixGroup == groupName && p.pendingFix == &fixedCopy {
			p.pendingFixGroup, p.pendingFix = "", nil
		}
		p.mu.Unlock()
	})
}

// unfixGroup 乐观地取消分组的固定节点，恢复自动选择。
func (p *trayPanel) unfixGroup(groupName string) {
	api := p.h.hostAPI()
	empty := ""
	p.mu.Lock()
	// 同步清除该组尚未返回的乐观节点，避免取消固定时界面仍短暂显示旧的乐观目标。
	if p.pendingGroup == groupName {
		p.pendingGroup, p.pendingNode = "", ""
	}
	p.pendingFixGroup, p.pendingFix = groupName, &empty
	p.mu.Unlock()
	p.runWithClear(i18n.T("没能取消固定"), func() error {
		return api.UnfixProxy(groupName)
	}, i18n.T("已取消固定，恢复自动选择"), func() {
		p.mu.Lock()
		if p.pendingFixGroup == groupName && p.pendingFix == &empty {
			p.pendingFixGroup, p.pendingFix = "", nil
		}
		p.mu.Unlock()
	})
}
