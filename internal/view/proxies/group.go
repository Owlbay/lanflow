package proxies

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/view/env"
)

// The grid fits as many cards of at least gridCardWidth as the width takes,
// from minGridColumns to maxGridColumns: a wide window shows more columns
// rather than stretched cards, a narrow one keeps node names legible.
const (
	gridCardWidth  = 200
	gridGap        = 12
	minGridColumns = 2
	maxGridColumns = 8
)

// groupColumnWidth is the column of groups, and columnGap what is between it
// and the nodes, part of which each side keeps for its cards' shadows.
const (
	groupColumnWidth = 232
	columnGap        = 16
	nodeInset        = 8
)

// gridColumnsFor is the column count for a grid w DIPs wide. Text scaled up
// takes wider cards, and from one and a half times on, one may take a row.
func gridColumnsFor(w, scale float32) int {
	least := minGridColumns
	if scale >= 1.5 {
		least = 1
	}
	return min(max(int((w+gridGap)/(gridCardWidth*scale+gridGap)), least), maxGridColumns)
}

// groupFilterKey invalidates a group's cached nodes.
type groupFilterKey struct {
	pxGen       uint64
	pinGen      uint64
	goneGen     uint64
	query       string
	sort        int
	hideTimeout bool
	now         string
	fixed       string
}

// groupFilterEntry caches a group's filtered and sorted nodes.
type groupFilterEntry struct {
	key   groupFilterKey
	nodes []string
}

// nodeDelay pairs a node name with its precomputed sort key for sortDelay so
// sorting performs zero map lookups during comparisons.
type nodeDelay struct {
	name  string
	delay int
}

// visibleGroups returns the groups in config order, GLOBAL first in
// global mode and hidden otherwise, without the chains that are being
// deleted. Cached by (pxGen, goneGen, st.Mode).
func (p *Page) visibleGroups(px model.ProxySnapshot, st model.Status) []model.ProxyGroup {
	if p.pxOK && p.visGroupsOK && p.visGroupsGen == p.pxGen && p.visGroupsGone == p.goneGen && p.visGroupsMode == st.Mode {
		return p.visGroups
	}
	out := make([]model.ProxyGroup, 0, len(px.Groups))
	for _, g := range px.Groups {
		if g.Name == "GLOBAL" {
			if st.Mode == model.ModeGlobal {
				out = append(out, model.ProxyGroup{})
				copy(out[1:], out)
				out[0] = g
			}
			continue
		}
		if g.Hidden || p.isGone(g) {
			continue
		}
		out = append(out, g)
	}
	if p.pxOK {
		p.visGroups = out
		p.visGroupsGen = p.pxGen
		p.visGroupsGone = p.goneGen
		p.visGroupsMode = st.Mode
		p.visGroupsOK = true
	}
	return out
}

// isGone reports whether g is a chain that is being deleted, or the group of
// the manual nodes and none is left: it goes with them.
func (p *Page) isGone(g model.ProxyGroup) bool {
	return p.gone[g.Name] || g.Name == profile.ManualGroupName && len(p.gone) > 0 && len(g.All) > 0 &&
		!slices.ContainsFunc(g.All, func(n string) bool { return !p.gone[n] })
}

// matching returns those of groups with a node that matches the search: all
// of them without one.
func (p *Page) matching(groups []model.ProxyGroup, px model.ProxySnapshot) []model.ProxyGroup {
	if p.query == "" {
		return groups
	}
	var out []model.ProxyGroup
	for _, g := range groups {
		if len(p.filterNodes(g, px)) > 0 {
			out = append(out, g)
		}
	}
	return out
}

// groupNames is the set of the group names, which members may be.
func groupNames(px model.ProxySnapshot) map[string]bool {
	set := make(map[string]bool, len(px.Groups))
	for _, g := range px.Groups {
		set[g.Name] = true
	}
	return set
}

// containsFold reports whether s contains needle using case-insensitive
// comparison without heap allocations. needle must already be lowercased.
func containsFold(s, needle string) bool {
	if needle == "" {
		return true
	}
	if len(s) == 0 {
		return false
	}
	first, firstSize := utf8.DecodeRuneInString(needle)
	rest := needle[firstSize:]
	for i := 0; i < len(s); {
		var r rune
		var sz int
		if b := s[i]; b < utf8.RuneSelf {
			if b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			r, sz = rune(b), 1
		} else {
			r, sz = utf8.DecodeRuneInString(s[i:])
			r = unicode.ToLower(r)
		}
		if r == first {
			if rest == "" || hasPrefixFold(s[i+sz:], rest) {
				return true
			}
		}
		i += sz
	}
	return false
}

// hasPrefixFold reports whether s starts with prefixLower using
// case-insensitive rune matching without allocating.
func hasPrefixFold(s, prefixLower string) bool {
	for len(prefixLower) > 0 {
		if len(s) == 0 {
			return false
		}
		var pr rune
		var psz int
		if b := prefixLower[0]; b < utf8.RuneSelf {
			pr, psz = rune(b), 1
		} else {
			pr, psz = utf8.DecodeRuneInString(prefixLower)
		}
		var sr rune
		var ssz int
		if b := s[0]; b < utf8.RuneSelf {
			if b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			sr, ssz = rune(b), 1
		} else {
			sr, ssz = utf8.DecodeRuneInString(s)
			sr = unicode.ToLower(sr)
		}
		if sr != pr {
			return false
		}
		prefixLower = prefixLower[psz:]
		s = s[ssz:]
	}
	return true
}

// filterKey 只在超时过滤会影响列表时读取组头使用的生效状态。
// 请求发起和失败回滚时，快照版本可能没变，但当前组的可见节点已经变了。
func (p *Page) filterKey(g model.ProxyGroup) groupFilterKey {
	key := groupFilterKey{pxGen: p.pxGen, pinGen: p.pinGen, goneGen: p.goneGen, query: p.query, sort: p.sort, hideTimeout: p.hideTimeout}
	if p.hideTimeout {
		key.now, key.fixed = p.groupState(g)
	}
	return key
}

// filterNodes applies deduplication, search, timeout filter, and sort, and
// leaves out the nodes and chains that are being deleted.
// Deduplication keeps the first occurrence so groups combining explicit
// proxies: with include-all-proxies: true never render duplicate widget keys.
// Results are cached per group by filterKey.
func (p *Page) filterNodes(g model.ProxyGroup, px model.ProxySnapshot) []string {
	key := p.filterKey(g)
	if p.pxOK {
		if entry, ok := p.filterCache[g.Name]; ok && entry.key == key {
			return entry.nodes
		}
	}
	q := strings.ToLower(strings.TrimSpace(p.query))
	seen := make(map[string]struct{}, len(g.All))
	nodes := make([]string, 0, len(g.All))
	for _, n := range g.All {
		if _, dup := seen[n]; dup {
			continue
		}
		seen[n] = struct{}{}
		if p.gone[n] || profile.IsChainClone(n) {
			continue // the latter a chain's generated node: its group shows the chain (chains.go)
		}
		if q != "" && !containsFold(n, q) {
			continue
		}
		// The member in use (or the fixed target of an auto group) stays listed
		// even when it timed out, so the user can always see and change it.
		if key.hideTimeout && px.Proxies[n].Delay < 0 && n != key.now && n != key.fixed {
			continue
		}
		nodes = append(nodes, n)
	}
	switch p.sort {
	case sortDelay:
		nd := make([]nodeDelay, len(nodes))
		for i, n := range nodes {
			pr := px.Proxies[n]
			var d int
			switch {
			case pr.Testing || pr.Delay == 0:
				d = 1e7
			case pr.Delay < 0:
				d = 1e6
			default:
				d = pr.Delay
			}
			nd[i] = nodeDelay{name: n, delay: d}
		}
		slices.SortStableFunc(nd, func(a, b nodeDelay) int { return cmp.Compare(a.delay, b.delay) })
		for i, x := range nd {
			nodes[i] = x.name
		}
	case sortName:
		slices.Sort(nodes)
	}
	if len(p.pinned) > 0 && len(nodes) > 1 {
		pinnedCount := 0
		for _, n := range nodes {
			if p.pinned[n] {
				pinnedCount++
			}
		}
		if pinnedCount > 0 && pinnedCount < len(nodes) {
			ordered := make([]string, len(nodes))
			pi, uiIdx := 0, pinnedCount
			for _, n := range nodes {
				if p.pinned[n] {
					ordered[pi] = n
					pi++
				} else {
					ordered[uiIdx] = n
					uiIdx++
				}
			}
			nodes = ordered
		}
	}
	if p.pxOK {
		p.filterCache[g.Name] = groupFilterEntry{key: key, nodes: nodes}
	}
	return nodes
}

// tally counts the nodes a test of a group left usable and timed out.
type tally struct{ ok, timeout int }

// tallyOf counts the nodes of group and of the groups in it. Those the core
// told no delay of, as a proxy provider's, are neither, and nor are those
// being deleted. Cached until the snapshot changes, but not while something is
// being deleted, which 撤销 may bring back.
func (p *Page) tallyOf(group string, px model.ProxySnapshot) tally {
	cached := p.pxOK && len(p.gone) == 0
	if t, ok := p.tallies[group]; ok && cached {
		return t
	}
	clones := map[string]bool{} // the nodes made of chains being deleted
	for _, g := range px.Groups {
		if p.gone[g.Name] {
			for _, n := range g.All {
				clones[n] = profile.IsChainClone(n)
			}
		}
	}
	var t tally
	for _, n := range px.GroupNodes(group) {
		if p.gone[n] || clones[n] {
			continue
		}
		switch d := px.Proxies[n].Delay; {
		case d > 0:
			t.ok++
		case d < 0:
			t.timeout++
		}
	}
	if cached {
		p.tallies[group] = t
	}
	return t
}

func (t tally) String() string {
	switch {
	case t.timeout == 0 && t.ok == 0:
		return ""
	case t.timeout == 0:
		return i18n.Tf("%d 个可用", t.ok)
	case t.ok == 0:
		return i18n.Tf("%d 个超时", t.timeout)
	}
	return i18n.Tf("%d 个可用，%d 个超时", t.ok, t.timeout)
}

// inForce reports whether g is a chain's group that works: its one member is
// the node made of the chain.
func (p *Page) inForce(g model.ProxyGroup) bool {
	_, ok := p.chainByName[g.Name]
	return ok && len(g.All) == 1 && profile.IsChainClone(g.All[0])
}

// groupView is a group as the page shows it.
type groupView struct {
	model.ProxyGroup
	now, fixed string // with what was just chosen here
	nodes      []string
	chain      model.ProxyChain
	isChain    bool // a chain's group, named after it
	inForce    bool // a chain's group that works
}

func (v *groupView) selectable() bool { return v.Type == model.GroupSelect }

// fixedDown reports whether the fixed node does not work, so that the group
// uses another meanwhile.
func (v *groupView) fixedDown() bool {
	return v.CanFix() && v.fixed != "" && v.now != "" && v.fixed != v.now
}

func (p *Page) groupView(g model.ProxyGroup, px model.ProxySnapshot) *groupView {
	v := &groupView{ProxyGroup: g, inForce: p.inForce(g)}
	v.now, v.fixed = p.groupState(g)
	v.chain, v.isChain = p.chainByName[g.Name]
	if !v.inForce {
		v.nodes = p.filterNodes(g, px)
	}
	return v
}

// nowText is a group's second line: the member it uses, after the group's
// type where it picks one by itself and its name does not tell how.
func (p *Page) nowText(v *groupView) string {
	switch {
	case p.query != "":
		return i18n.Tn(len(v.nodes), "%d 个匹配", len(v.nodes))
	case v.inForce:
		return strings.Join(v.chain.Hops, " → ")
	case v.isChain:
		return i18n.T("已停用")
	case v.selectable():
		return v.now
	}
	typ := env.GroupTypeName(v.Type)
	if strings.Contains(strings.ToLower(v.Name), strings.ToLower(typ)) {
		return v.now
	}
	if v.now == "" {
		return typ
	}
	return typ + " · " + v.now
}

// nodeInUse follows a group's current member through the groups it may be to
// the node the traffic takes; none when that is being deleted.
func (p *Page) nodeInUse(name string, px model.ProxySnapshot) model.Proxy {
	for range len(px.Groups) {
		i := slices.IndexFunc(px.Groups, func(g model.ProxyGroup) bool { return g.Name == name })
		if i < 0 || px.Groups[i].Now == "" {
			break
		}
		if name = px.Groups[i].Now; p.gone[name] {
			return model.Proxy{}
		}
	}
	return px.Proxies[name]
}

// groupColumn is the column of groups on the left, the proxy providers under
// them. A click on a group shows its nodes.
func (p *Page) groupColumn(c *ui.Context, groups []model.ProxyGroup, chosen model.ProxyGroup, px model.ProxySnapshot) {
	s := env.Sizes(c)
	ui.Scroll(c.Key("groups")).Width(s.PagePad + groupColumnWidth + columnGap - nodeInset).Shrink(0).Children(func() {
		ui.Column(c).Padding(0, columnGap-nodeInset, 24, s.PagePad).Gap(s.CardGap).Children(func() {
			env.Card(c).Padding(6).Role(ui.RoleTabList).FocusGroup(ui.Vertical).Label(i18n.T("代理组|类型")).Children(func() {
				for _, g := range groups {
					p.groupRow(c, p.groupView(g, px), g.Name == chosen.Name, px)
				}
			})
			if provs := p.e.API.ProxyProviders(); len(provs) > 0 && p.query == "" {
				p.providers(c, provs, px)
			}
		})
	})
}

func (p *Page) groupRow(c *ui.Context, v *groupView, cur bool, px model.ProxySnapshot) {
	k, s := env.Tokens(c), env.Sizes(c)
	row := ui.ButtonBase(c.Key("group:"+v.Name)).Column().AlignItems(ui.Stretch).Justify(ui.Center).MinHeight(s.TableRow+12).
		Padding(8, 14).Gap(2).Radius(s.MenuRadius).Role(ui.RoleTab).Label(v.Name).Checked(cur).Cursor(ui.CursorPointer)
	switch {
	case cur:
		row.Background(k.Track)
		if k.OutlineWidth > 0 {
			row.Border(k.OutlineWidth, k.Outline)
		}
	case row.Hovered() || row.Pressed():
		row.Background(k.Hover)
	}
	env.ContextMenu(c, row, func(m *ui.Menu) { p.groupMenu(c, m, v, px) }).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ground := k.Card
			if cur {
				ground = k.Track
			}
			p.groupIcon(c, v.Icon, ground)
			name := env.OneLine(c, env.Text(c, env.TextBodyStrong, v.Name)).Grow(1).Shrink(1).MinWidth(0)
			if name.Truncated() {
				row.Tooltip(env.Shown(v.Name))
			}
			if use := p.nodeInUse(v.Name, px); use.Delay != 0 || use.Testing {
				env.Delay(c, use.Delay, use.Testing)
			}
		})
		if s := p.nowText(v); s != "" {
			env.NodeName(c, env.Text(c, env.TextCaption, s)).TextColor(k.Muted).Shrink(1)
		}
	})
	if cur && p.reveal {
		row.ScrollIntoView()
		p.reveal = false
	}
	if row.Clicked() && !cur {
		p.choose(v.Name)
	}
}

// groupTitle is the row over the nodes: the group's name, what there is to
// know of it, its test and its ⋯.
func (p *Page) groupTitle(c *ui.Context, v *groupView, px model.ProxySnapshot) {
	k := env.Tokens(c)
	phone := p.onPhone()
	all, own := p.testingAll(), p.testingHere(v.Name)
	ui.Row(c.Key("title")).Shrink(0).AlignItems(ui.Center).Children(func() {
		// Where they do not fit, the facts go under the name.
		ui.Row(c).Grow(1).Basis(0).MinWidth(0).Wrap().GapX(8).GapY(2).AlignItems(ui.Center).PaddingX(4).Children(func() {
			name := env.OneLine(c, env.Text(c, env.TextSection, v.Name)).Shrink(1).MinWidth(0).Role(ui.RoleHeading).Level(2)
			if name.Truncated() {
				name.Tooltip(env.Shown(v.Name))
			}
			muted := func(s string) ui.Element { return env.Num(c, env.TextCaption, s).TextColor(k.Muted).Shrink(1) }
			if v.Name == px.MainGroup && !phone { // on a phone its ⋯ tells
				env.Tag(c, i18n.T("主代理组"), "gray")
			}
			switch {
			case v.inForce:
				muted(i18n.Tn(len(v.chain.Hops), "链式代理 · %d 跳", len(v.chain.Hops)))
			case v.isChain && phone:
				muted(i18n.T("链路已停用，命中它的流量被拒绝"))
			case v.isChain:
				env.Tag(c, i18n.T("已停用"), "gray")
				muted(i18n.T("命中它的流量会被拒绝"))
			}
			switch {
			case v.fixedDown():
				env.Tag(c, i18n.T("固定不可用"), "orange").Tooltip(env.Shown(i18n.Tf("已固定节点「%s」不可用，暂回退到「%s」", v.fixed, v.now)))
			case v.CanFix() && v.fixed != "":
				env.Tag(c, i18n.T("已固定"), "accent")
			}
			// One fact, the newest: the test under way, its result, else how
			// many nodes there are.
			switch {
			case own && !all || all && phone:
				if px.TestTotal > 0 { // 全部测速 tells it in its button, which has no text on a phone
					muted(i18n.Tf("正在测速 %d/%d", px.TestDone, px.TestTotal))
				}
			case p.query != "":
				muted(i18n.Tn(len(v.nodes), "%d 个匹配", len(v.nodes)))
			case p.testedHere(v.Name) && !all && p.tallyOf(v.Name, px).String() != "":
				muted(p.tallyOf(v.Name, px).String()).Role(ui.RoleStatus)
			case !v.isChain:
				muted(i18n.Tn(len(v.nodes), "%d 个节点", len(v.nodes)))
			}
		})
		test := env.Btn{Kind: env.Plain, Icon: "bolt", IconOnly: true, Label: i18n.Tf("测速 %s", v.Name), Disabled: all,
			OnClick: func() { p.testGroup(v.Name) }}
		if own && !all {
			test.Busy, test.Label, test.OnClick = true, i18n.T("停止测速"), p.cancelTests
		}
		env.Button(c.Key("test"), test)
		env.Menu(c, env.Button(c.Key("more"), env.Btn{Kind: env.Plain, Icon: "more", IconOnly: true, Label: i18n.Tf("更多 %s", v.Name)}),
			func(m *ui.Menu) { p.groupMenu(c, m, v, px) }, env.MenuOptions{End: true})
	})
}

// groupMenu fills a group's ⋯.
func (p *Page) groupMenu(c *ui.Context, m *ui.Menu, v *groupView, px model.ProxySnapshot) {
	if v.Name == profile.ManualGroupName {
		if env.Item(m, i18n.T("添加节点")).Chosen() {
			p.addManualNode()
		}
		m.Separator()
	}
	if v.isChain {
		if env.Item(m, i18n.T("编辑链路…")).Chosen() {
			p.editChain(v.chain)
		}
		m.Separator()
	}
	if v.Name == profile.ChainGroupName || v.Name == profile.ChainGroupAltName {
		if env.Item(m, i18n.T("管理链式代理…")).Chosen() {
			p.openChains()
		}
		m.Separator()
	}
	if v.CanFix() && v.fixed != "" && !v.inForce {
		if env.Item(m, i18n.Tf("取消固定（%s）", v.fixed)).Chosen() {
			p.unfix(v.Name)
		}
		m.Separator()
	}
	main := v.Name == px.MainGroup
	if env.Item(m, i18n.T("设为主代理组")).Checked(main).Disabled(!v.selectable()).Chosen() && !main {
		p.e.Try(i18n.T("主代理组没有切换"), func() error { return p.e.API.SetMainGroup(v.Name) }, nil)
	}
	if env.Item(m, i18n.T("复制组名")).Chosen() {
		c.WriteClipboard(v.Name)
		p.e.Toast(i18n.T("已复制"), false)
	}
}

// nodeRowH is the least height chains.go gives a chain's row of hops.
const nodeRowH = 32

// nodeColumn is the chosen group's nodes under its title. They are a virtual
// list, which builds only the rows in view: a group may have hundreds, built
// again several times a second while they are tested.
func (p *Page) nodeColumn(c *ui.Context, v *groupView, px model.ProxySnapshot) {
	s := env.Sizes(c)
	// Keyed by the group: another one's nodes start at their own place.
	ui.Column(c.Key("nodes:" + v.Name)).Grow(1).Basis(0).MinWidth(0).Children(func() {
		ui.Column(c).Shrink(0).Padding(0, s.PagePad, 6, nodeInset).Children(func() { p.groupTitle(c, v, px) })
		if v.inForce {
			ui.Column(c).Padding(0, s.PagePad, 24, nodeInset).Children(func() {
				env.Card(c).Padding(6).Children(func() { p.chainGroupPanel(c, v.ProxyGroup, v.chain, px) })
			})
			return
		}
		if len(v.nodes) == 0 {
			return
		}
		cols := 1
		if p.view == viewGrid {
			// From the window's width, not the grid's last frame, so that a
			// resize refits the columns at once.
			w, _ := c.Size()
			cols = gridColumnsFor(w-env.NavWidth(c)-groupColumnWidth-columnGap-2*s.PagePad, env.TextScale(c))
		}
		rows := (len(v.nodes) + cols - 1) / cols
		if p.view == viewList { // a card as high as its rows, or as the room there is
			ui.Column(c).Grow(1).Basis(0).MinHeight(0).Padding(4, s.PagePad, 24, nodeInset).Children(func() {
				env.Card(c).Shrink(1).MinHeight(0).Clip().Children(func() {
					ui.List(c.Key("list"), p.nodeListState(v, 1), rows, func(i int) { p.nodeRow(c, v, i, px) }).
						Height(float32(rows) * nodeRowHeight(c)).Shrink(1).MinHeight(0).FillWidth().Label(v.Name)
				})
			})
			return
		}
		ui.List(c.Key("list"), p.nodeListState(v, cols), rows, func(i int) {
			row := p.cardRow(c, v, i, cols, px).PaddingRight(s.PagePad).PaddingLeft(nodeInset)
			if i == 0 {
				row.PaddingTop(4) // the current card's ring
			}
			if i == rows-1 {
				row.PaddingBottom(24)
			}
		}).Grow(1).Basis(0).MinHeight(0).FillWidth().Label(v.Name)
	})
}

// nodeListState is the virtual list of v's nodes, cols to a row, brought to
// the current one when 定位当前节点 asks for it.
func (p *Page) nodeListState(v *groupView, cols int) *ui.ListState {
	key := strconv.Itoa(p.view) + ":" + v.Name
	ls := p.lists[key]
	if ls == nil {
		ls = &ui.ListState{}
		p.lists[key] = ls
	}
	ls.Key = func(i int) any { return v.nodes[i*cols] }
	// Sorted by delay, the nodes move as results arrive: the list stays where
	// it is scrolled rather than follow the node at its top.
	ls.KeepOffset = true
	if i := p.locateIndex(v); i >= 0 {
		ls.ScrollTo(i/cols, ui.Center)
	}
	return ls
}

// cardRow is the i-th row of the grid, of cols cards.
func (p *Page) cardRow(c *ui.Context, v *groupView, i, cols int, px model.ProxySnapshot) ui.Element {
	return ui.Row(c).Gap(gridGap).PaddingBottom(gridGap).AlignItems(ui.Stretch).Children(func() {
		row := v.nodes[i*cols : min((i+1)*cols, len(v.nodes))]
		for _, n := range row {
			p.nodeCard(c, v, n, px)
		}
		for range cols - len(row) {
			ui.Box(c).Grow(1).Basis(0).PaddingX(cardPad) // as wide as a card
		}
	})
}
