package proxies

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/view/env"
)

// gridColumns is the compact grid's column count before its width is
// known (docs/design.md §5.2: 3–4 列); gridColumnsFor then fits as many
// tiles of at least gridTileWidth as the width takes, from minGridColumns
// to maxGridColumns, so a wide window shows more columns rather than
// stretched tiles, and a narrow one keeps node names legible.
const (
	gridColumns    = 3
	gridTileWidth  = 200
	minGridColumns = 2
	maxGridColumns = 8
	// gridChrome is what the window's width loses before the grid: the
	// sidebar, the page's and the group card's padding.
	gridChrome = 290
)

// gridColumnsFor is the column count for a grid w DIPs wide (0: unknown).
func gridColumnsFor(w float32) int {
	if w <= 0 {
		return gridColumns
	}
	return min(max(int(w/gridTileWidth), minGridColumns), maxGridColumns)
}

// groupFilterKey invalidates a group's cached filter/sort or match-count entry.
type groupFilterKey struct {
	pxGen       uint64
	pinGen      uint64
	query       string
	sort        int
	hideTimeout bool
	wantNodes   bool
	now         string
	fixed       string
}

// groupFilterEntry caches either a collapsed group's search match count
// (wantNodes == false) or an expanded group's filtered/sorted nodes and count
// (wantNodes == true).
type groupFilterEntry struct {
	key     groupFilterKey
	nodes   []string
	matched int
}

// nodeDelay pairs a node name with its precomputed sort key for sortDelay so
// sorting performs zero map lookups during comparisons.
type nodeDelay struct {
	name  string
	delay int
}

// visibleGroups returns the groups in config order, GLOBAL first in
// global mode and hidden otherwise. Cached by (pxGen, st.Mode).
func (p *Page) visibleGroups(px model.ProxySnapshot, st model.Status) []model.ProxyGroup {
	if p.pxOK && p.visGroupsOK && p.visGroupsGen == p.pxGen && p.visGroupsMode == st.Mode {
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
		if g.Hidden {
			continue
		}
		out = append(out, g)
	}
	if p.pxOK {
		p.visGroups = out
		p.visGroupsGen = p.pxGen
		p.visGroupsMode = st.Mode
		p.visGroupsOK = true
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
func (p *Page) filterKey(g model.ProxyGroup, wantNodes bool) groupFilterKey {
	key := groupFilterKey{
		pxGen:       p.pxGen,
		pinGen:      p.pinGen,
		query:       p.query,
		sort:        p.sort,
		hideTimeout: p.hideTimeout,
		wantNodes:   wantNodes,
	}
	if wantNodes && p.hideTimeout {
		key.now, key.fixed = p.groupState(g)
	}
	return key
}

// countMatches counts the members of g whose name has the search in it.
// Results are cached per group by filterKey; if an
// expanded entry (wantNodes == true) already exists for the same parameters
// (e.g., during a collapse animation), its count is reused without clobbering
// its cached nodes slice.
func (p *Page) countMatches(g model.ProxyGroup) int {
	if p.pxOK && p.filterCache != nil {
		// 收起时若借用展开列表的匹配数，也要检查固定或切换操作是否改变了列表。
		if entry, ok := p.filterCache[g.Name]; ok && entry.key == p.filterKey(g, entry.key.wantNodes) {
			return entry.matched
		}
	}
	q := strings.ToLower(strings.TrimSpace(p.query))
	n := 0
	for _, m := range g.All {
		if containsFold(m, q) {
			n++
		}
	}
	if p.pxOK {
		if p.filterCache == nil {
			p.filterCache = map[string]groupFilterEntry{}
		}
		p.filterCache[g.Name] = groupFilterEntry{
			key:     p.filterKey(g, false),
			matched: n,
		}
	}
	return n
}

// filterNodes applies deduplication, search, timeout filter, and sort.
// Deduplication keeps the first occurrence so groups combining explicit
// proxies: with include-all-proxies: true never render duplicate widget keys.
// Results are cached per group by filterKey.
func (p *Page) filterNodes(g model.ProxyGroup, px model.ProxySnapshot) []string {
	key := p.filterKey(g, true)
	if p.pxOK && p.filterCache != nil {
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
		if profile.IsChainClone(n) {
			continue // a chain's generated node: its group shows the chain (chains.go)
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
	if len(nodes) == 0 {
		nodes = []string{}
	}
	if p.pxOK {
		if p.filterCache == nil {
			p.filterCache = map[string]groupFilterEntry{}
		}
		p.filterCache[g.Name] = groupFilterEntry{
			key:     key,
			nodes:   nodes,
			matched: len(nodes),
		}
	}
	return nodes
}

func groupTypeName(t model.GroupType) string { return env.GroupTypeName(t) }

// isOpen returns whether a group is expanded: by default all groups start
// collapsed (matching Clash Party) except GLOBAL in global mode.
func (p *Page) isOpen(g model.ProxyGroup, px model.ProxySnapshot) bool {
	if !p.openInit[g.Name] {
		p.openInit[g.Name] = true
		p.open[g.Name] = g.Name == px.MainGroup || g.Name == "GLOBAL"
	}
	return p.open[g.Name]
}

// bigGroup is the member count from which a group switches to a virtualized
// inner list. Kept high (400) so normal 60–200 node groups scroll smoothly
// inside the single outer page scroll without nested scrollbar fighting.
const (
	bigGroup        = 400
	bigGroupRows    = 12
	maxBigGroupRows = 30
	nodeRowH        = 32
)

// group draws one collapsible group with its header controls; nodes are
// its members shown when it is open, matched how many match the search.
func (p *Page) group(c *ui.Context, g model.ProxyGroup, nodes []string, matched int, px model.ProxySnapshot, names map[string]bool) {
	t := c.Theme()
	k := p.e.Kit
	open := p.isOpen(g, px)
	o := open
	now, fixed := p.groupState(g)
	// Only while some node is being tested (View looks once a build)
	// is a group's member list walked for its own.
	groupTesting := false
	if !p.idle {
		for _, n := range g.All {
			if px.Proxies[n].Testing {
				groupTesting = true
				break
			}
		}
	}
	selectable := g.Type == model.GroupSelect
	chain, isChain := p.chainByName[g.Name]
	inForce := isChain && len(g.All) == 1 && profile.IsChainClone(g.All[0])
	if inForce {
		now = strings.Join(chain.Hops, " → ")
	}

	box := ui.Column(c.Key("group:"+g.Name)).Radius(10).Background(t.Surface).Border(1, t.Border).Clip()
	if p.scrollTo == g.Name {
		box.ScrollIntoView()
		p.scrollTo = ""
	}
	box.Children(func() {
		var parts ui.CollapsibleParts
		ui.Row(c).AlignItems(ui.Center).Gap(4).Padding(0, 8, 0, 0).Children(func() {
			parts = ui.CollapsibleBase(c.Key("coll"), &o)
			parts.Trigger.Grow(1).MinHeight(40).Padding(6, 12).Gap(8).AlignItems(ui.Center).Label(g.Name).Children(func() {
				ui.Box(c).TextColor(t.TextMuted).Children(func() { k.Icon(c, "chevron", 12) }).Rotate(90 * parts.Progress())
				p.groupIcon(c, g.Icon)
				ui.Text(c, g.Name).FontSize(13).FontWeight(600).SingleLine().Shrink(1).MinWidth(0).Tooltip(g.Name)
				if g.Name == px.MainGroup {
					k.Tag(c, i18n.T("主代理组"), "gray")
				}
				if g.CanFix() && fixed != "" && !inForce {
					if now != "" && fixed != now {
						ui.Box(c).Shrink(0).Tooltip(i18n.Tf("已固定节点「%s」不可用，暂回退到「%s」", fixed, now)).Children(func() {
							k.Tag(c, i18n.T("固定不可用"), "orange")
						})
					} else {
						k.Tag(c, i18n.T("已固定"), "accent")
					}
				}
				meta := groupTypeName(g.Type)
				if now != "" && !inForce {
					meta = i18n.Tf("%s · 当前 %s", meta, now)
				}
				switch {
				case inForce:
					meta = i18n.Tn(len(chain.Hops), "链式代理 · %d 跳", len(chain.Hops))
				case isChain:
					k.Tag(c, i18n.T("已停用"), "gray")
					meta = i18n.T("链路已停用，命中它的流量被拒绝")
				case p.query != "":
					meta = i18n.Tn(matched, "%s · %d 个匹配", meta, matched)
				}
				ui.Text(c, meta).FontSize(12).TextColor(t.TextMuted).SingleLine().Shrink(2).MinWidth(0).Tooltip(meta)
				if inForce { // the hops of a chain in force
					ui.Text(c, now).FontSize(12).TextColor(t.TextMuted).SingleLine().Shrink(1).MinWidth(0).Tooltip(now)
				}
			})
			env.Actions(c, func() {
				if now != "" {
					loc := ui.Button(c, "").Label(i18n.Tf("定位当前节点 %s", g.Name)).Tooltip(i18n.T("定位当前节点")).Children(func() {
						k.Icon(c, "locate", 14)
					})
					if loc.Clicked() {
						p.locateNow(c, g.Name)
					}
				}
				test := ui.Button(c, "").Label(i18n.Tf("测速 %s", g.Name)).Tooltip(i18n.T("组内测速")).Disabled(groupTesting).Children(func() {
					if groupTesting {
						ui.Spinner(c).Size(12, 12)
					} else {
						k.Icon(c, "bolt", 14)
					}
				})
				if test.Clicked() {
					name := g.Name
					p.e.Run(func() error { return p.e.API.TestGroupDelay(name) }, "")
				}
				ui.Button(c, "").Label(i18n.Tf("更多 %s", g.Name)).Tooltip(i18n.T("更多")).Children(func() { k.Icon(c, "more", 14) }).Menu(func(m *ui.Menu) {
					if g.Name == profile.ManualGroupName {
						m.Submenu(i18n.T("添加节点"), func(sub *ui.Menu) {
							p.addNodeMenu(c, sub)
						})
						m.Separator()
					}
					if isChain {
						if m.Item(i18n.T("编辑链路…")).Chosen() {
							p.editChain(chain)
						}
						m.Separator()
					}
					if g.Name == profile.ChainGroupName || g.Name == profile.ChainGroupAltName {
						if m.Item(i18n.T("管理链式代理…")).Chosen() {
							p.openChains()
						}
						m.Separator()
					}
					if g.CanFix() && fixed != "" && !inForce {
						if m.Item(i18n.Tf("取消固定（%s）", fixed)).Chosen() {
							p.unfix(g.Name)
						}
						m.Separator()
					}
					if m.Item(i18n.T("设为主代理组")).Checked(g.Name == px.MainGroup).Disabled(!selectable).Chosen() {
						name := g.Name
						p.e.Run(func() error { return p.e.API.SetMainGroup(name) }, i18n.Tf("已将「%s」设为主代理组", name))
					}
					if m.Item(i18n.T("复制组名")).Chosen() {
						c.WriteClipboard(g.Name)
						p.e.Toast(i18n.T("已复制"), false)
					}
				})
			})
		})
		if o != open {
			p.open[g.Name] = o
			p.persist()
		}
		parts.Panel(func() {
			if inForce {
				ui.Column(c).Padding(0, 6, 6, 6).Children(func() {
					ui.Box(c).Height(1).Background(t.Border).Margin(0, 6, 4, 6)
					p.chainGroupPanel(c, g, chain, px)
				})
				return
			}
			if nodes == nil {
				nodes = p.filterNodes(g, px)
			}
			ui.Column(c).Padding(0, 6, 6, 6).Children(func() {
				ui.Box(c).Height(1).Background(t.Border).Margin(0, 6, 4, 6)
				if p.view == viewGrid {
					// From the window's width, not the grid's last
					// frame, so a resize refits the columns at once.
					winW, _ := c.Size()
					cols := gridColumnsFor(winW - gridChrome)
					if len(nodes) > bigGroup {
						p.bigGrid(c, g, nodes, cols, now, fixed, selectable, px, names)
						return
					}
					ui.Grid(c).Columns(cols).Gap(6).Padding(4, 6, 2, 6).Children(func() {
						for _, n := range nodes {
							p.cell(c, g, n, now, fixed, selectable, px, names)
						}
					})
					return
				}
				if len(nodes) > bigGroup {
					p.bigList(c, g, nodes, now, fixed, selectable, px, names)
					return
				}
				for _, n := range nodes {
					p.node(c, g, n, now, fixed, selectable, px, names)
				}
			})
		})
	})
}

// anyTesting reports whether a latency test runs on any node of px.
func anyTesting(px model.ProxySnapshot) bool {
	for _, pr := range px.Proxies {
		if pr.Testing {
			return true
		}
	}
	return false
}

// bigList shows a large group's members in a virtual list, scrolled to
// the current member when 定位当前节点 asks for it.
func (p *Page) bigList(c *ui.Context, g model.ProxyGroup, nodes []string, now, fixed string, selectable bool, px model.ProxySnapshot, names map[string]bool) {
	ls := p.lists[g.Name]
	if ls == nil {
		ls = &ui.ListState{}
		p.lists[g.Name] = ls
	}
	ls.Key = func(i int) any { return nodes[i] }
	// Sorted by delay, the members move as results arrive: the list stays
	// where it is scrolled rather than follow the node at its top.
	ls.KeepOffset = true
	if l := p.locate; l.group == g.Name && !l.shown && !l.until.IsZero() {
		if i := slices.Index(nodes, now); i >= 0 {
			ls.ScrollTo(i, ui.Center)
		}
	}
	ui.List(c.Key("nodes"), ls, len(nodes), func(i int) {
		p.node(c, g, nodes[i], now, fixed, selectable, px, names)
	}).Height(float32(bigListRows(c, len(nodes))) * nodeRowH).FillWidth().Label(g.Name)
}

// gridRowH is the height a row of tiles takes in a large group's virtual
// grid: a tile's minimum height and the gap under it.
const gridRowH = 56 + 6

// bigGrid is bigList for the grid view: a large group's tiles in a
// virtual list of rows of cols tiles, which builds only the rows in view
// (a group of hundreds of nodes is otherwise hundreds of tiles each build,
// several times a second while a latency test runs).
func (p *Page) bigGrid(c *ui.Context, g model.ProxyGroup, nodes []string, cols int, now, fixed string, selectable bool, px model.ProxySnapshot, names map[string]bool) {
	key := "grid:" + g.Name
	ls := p.lists[key]
	if ls == nil {
		ls = &ui.ListState{}
		p.lists[key] = ls
	}
	rows := (len(nodes) + cols - 1) / cols
	ls.Key = func(i int) any { return nodes[i*cols] }
	ls.KeepOffset = true // as bigList: sorted by delay, the tiles move
	if l := p.locate; l.group == g.Name && !l.shown && !l.until.IsZero() {
		if i := slices.Index(nodes, now); i >= 0 {
			ls.ScrollTo(i/cols, ui.Center)
		}
	}
	_, h := c.Size()
	shown := min(max(int(h*0.55/gridRowH), bigGroupRows/2), maxBigGroupRows/2, rows)
	ui.List(c.Key("tiles"), ls, rows, func(i int) {
		ui.Grid(c).Columns(cols).Gap(6).Padding(4, 6).Children(func() {
			for _, n := range nodes[i*cols : min((i+1)*cols, len(nodes))] {
				p.cell(c, g, n, now, fixed, selectable, px, names)
			}
		})
	}).Height(float32(shown) * gridRowH).FillWidth().Label(g.Name)
}

// bigListRows is how many rows a large group's virtual list shows: about
// half the window's height, from bigGroupRows up to maxBigGroupRows, so a
// tall window shows more of a big group rather than a fixed strip.
func bigListRows(c *ui.Context, n int) int {
	_, h := c.Size()
	rows := int(h * 0.55 / nodeRowH)
	return min(max(rows, bigGroupRows), maxBigGroupRows, n)
}
