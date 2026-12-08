// Package proxies is the 代理 page (docs/design.md §5.2): collapsible
// proxy groups, node picking for select groups, delay tests, search and
// sort.
package proxies

import (
	"cmp"
	"image"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/view/env"
)

// Sort orders.
const (
	sortDefault = iota
	sortDelay
	sortName
)

// Views of a group's nodes.
const (
	viewList = iota
	viewGrid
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

// Page holds page-local UI state.
type Page struct {
	e *env.Env

	query         string
	search        ui.Handle
	sort          int
	hideTimeout   bool
	view          int              // viewList or viewGrid, remembered
	open          map[string]bool  // group expanded state, remembered across restarts
	openInit      map[string]bool  // groups whose default state was decided
	pinned        map[string]bool  // favorite/pinned node names, remembered across restarts
	pinGen        uint64           // incremented on each pin/unpin to invalidate filterCache
	loaded        bool             // open/view restored from API.UIState
	provOpen      bool             // 代理集合 section expanded
	scrollTo      string           // group to reveal after Navigate
	locate        locateState      // 定位当前节点 (locate.go)
	manual        manualNodeDialog // 添加 / 编辑手动节点 (manual_dialog.go)
	manualNodes   []model.ManualNode
	manualByName  map[string]model.ManualNode
	chains        chainsDialog                // 链式代理 (chains.go)
	chainList     []model.ProxyChain          // API.ProxyChains of this build
	chainByName   map[string]model.ProxyChain // chains in force, by their group's name
	listsStale    *env.Stale                  // refreshes chainList / manualNodes on TopicProxies/TopicSubs
	listsLoaded   bool
	pxStale       *env.Stale                  // refreshes px and derived metadata on TopicProxies
	px            model.ProxySnapshot         // cached snapshot
	pxOK          bool                        // px has been loaded since New or Hidden
	pxGen         uint64                      // incremented on each snapshot reload
	groupNameSet  map[string]bool             // cached groupNames(px)
	anyTestingVal bool                        // cached anyTesting(px)
	visGroups     []model.ProxyGroup          // cached visibleGroups(px, st)
	visGroupsGen  uint64                      // pxGen visGroups was built for
	visGroupsMode model.Mode                  // st.Mode visGroups was built for
	visGroupsOK   bool                        // visGroups is valid
	filterCache   map[string]groupFilterEntry // cached filterNodes / countMatches by group name
	icons         map[string]ui.ImageSource   // decoded group icons by reference (locate.go)
	iconFail      map[string]bool             // references that do not decode
	lists         map[string]*ui.ListState    // the virtual lists of large groups, by group
	phone         phoneState                  // the layout on a phone (phone.go)

	// idle is set by View when no node of the snapshot it draws is being
	// tested: no group then walks its members to look for one (group).
	idle bool

	// decode runs a group icon's decoding off the UI thread; tests make
	// it synchronous.
	decode func(fn func())

	mu      sync.Mutex
	pending map[string]string // optimistic selection by group
	testing bool              // 全部测速 running
	// iconGen is incremented by Hidden() so in-flight decode goroutines
	// discard stale results instead of re-populating iconDone while hidden.
	iconGen uint64
	// iconBusy are the icon references being decoded; iconDone what the
	// decoding left for the view to take: nil for bytes that are no
	// picture or too large a one.
	iconBusy map[string]bool
	iconDone map[string]image.Image
}

// groupFilterKey invalidates a group's cached filter/sort or match-count entry.
type groupFilterKey struct {
	pxGen       uint64
	pinGen      uint64
	query       string
	sort        int
	hideTimeout bool
	wantNodes   bool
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

// New returns the page.
func New(e *env.Env) *Page {
	return &Page{e: e, open: map[string]bool{}, openInit: map[string]bool{}, pinned: map[string]bool{}, pending: map[string]string{},
		filterCache: map[string]groupFilterEntry{},
		icons:       map[string]ui.ImageSource{}, iconFail: map[string]bool{}, lists: map[string]*ui.ListState{},
		iconBusy: map[string]bool{}, iconDone: map[string]image.Image{}, decode: func(fn func()) { go fn() },
		listsStale: env.Watch(e.API, app.TopicProxies, app.TopicSubs),
		pxStale:    env.Watch(e.API, app.TopicProxies)}
}

// restore loads the remembered expanded states and view once.
func (p *Page) restore() {
	if p.loaded {
		return
	}
	p.loaded = true
	u := p.e.API.UIState()
	for name, open := range u.OpenGroups {
		p.open[name] = open
		p.openInit[name] = true
	}
	if u.ProxyGrid {
		p.view = viewGrid
	}
	p.sort = sortFromKey(u.ProxySort)
	p.hideTimeout = u.ProxyHideTimeout
	p.provOpen = u.ProxyProvidersOpen
	for _, name := range u.PinnedProxies {
		if name != "" {
			if p.pinned == nil {
				p.pinned = map[string]bool{}
			}
			p.pinned[name] = true
		}
	}
	if len(p.pinned) > 0 {
		p.pinGen++
	}
}

// sortKeys are the stored names of the sort orders, by sort constant.
var sortKeys = [...]string{sortDefault: "", sortDelay: "delay", sortName: "name"}

func sortFromKey(k string) int {
	for i, v := range sortKeys {
		if v == k {
			return i
		}
	}
	return sortDefault
}

// persist saves the expanded states and view off the UI thread, keeping
// what other pages remember in the UI state.
func (p *Page) persist() {
	open := make(map[string]bool, len(p.open))
	for name, o := range p.open {
		open[name] = o
	}
	var pinned []string
	if len(p.pinned) > 0 {
		pinned = make([]string, 0, len(p.pinned))
		for name, ok := range p.pinned {
			if ok {
				pinned = append(pinned, name)
			}
		}
		slices.Sort(pinned)
	}
	grid := p.view == viewGrid
	order, hide, prov := sortKeys[p.sort], p.hideTimeout, p.provOpen
	p.e.SaveUIState("proxies", func(u *model.UIState) {
		u.OpenGroups, u.ProxyGrid = open, grid
		u.ProxySort, u.ProxyHideTimeout, u.ProxyProvidersOpen = order, hide, prov
		u.PinnedProxies = pinned
	})
}

// isPinned reports whether proxy name is starred/pinned by the user.
func (p *Page) isPinned(name string) bool {
	return p.pinned[name]
}

// togglePin flips a proxy's pinned state, invalidates filterCache via pinGen,
// and persists UIState.
func (p *Page) togglePin(name string) {
	if p.pinned == nil {
		p.pinned = map[string]bool{}
	}
	if p.pinned[name] {
		delete(p.pinned, name)
	} else {
		p.pinned[name] = true
	}
	p.pinGen++
	p.persist()
}

// setAllGroupsOpen expands or collapses all visible groups and persists the state.
func (p *Page) setAllGroupsOpen(groups []model.ProxyGroup, open bool) {
	for _, g := range groups {
		p.open[g.Name] = open
		p.openInit[g.Name] = true
	}
	p.persist()
}

// View draws the whole content area including the header.
func (p *Page) View(c *ui.Context) {
	k := p.e.Kit
	st := p.e.API.Status()
	px := p.loadProxies()
	run := st.Core == model.CoreRunning
	p.restore()
	if env.PhoneUI && p.e.Phone { // phone.go: group pills over a grid of node cards
		p.phoneView(c, st, px)
		return
	}
	if arg := p.e.Arg(env.Proxies); arg != "" {
		if q, ok := env.TakeQuery(arg); ok { // the global search
			p.query = q
		} else {
			p.scrollTo = arg
			p.open[arg] = true
			p.openInit[arg] = true
		}
	}
	p.mu.Lock()
	testingAll := p.testing
	p.mu.Unlock()

	k.Header(c, i18n.T("代理"), "", func() {
		if st.HasSubscriptions {
			ui.SearchField(c.Key("search"), &p.query).Placeholder(i18n.T("搜索节点")).Label(i18n.T("搜索节点")).Width(180).Bind(&p.search)
			if ui.Segmented(c.Key("view"), &p.view, i18n.T("列表"), i18n.T("网格")).Label(i18n.T("视图")).Changed() {
				p.persist()
			}
			ui.MenuButton(c, i18n.T("排序"), p.sortMenu).Label(i18n.T("排序"))
			tip := i18n.T("依次测试所有组的延迟（⌘R）")
			if !p.e.Mac {
				tip = i18n.T("依次测试所有组的延迟（Ctrl+R）")
			}
			b := ui.Button(c, "").Label(i18n.T("全部测速")).Tooltip(tip).Disabled(!run || testingAll)
			b.Children(func() {
				if testingAll {
					ui.Spinner(c).Size(12, 12)
				} else {
					k.Icon(c, "bolt", 13)
				}
				ui.Text(c, i18n.T("全部测速")).SingleLine()
			})
			if b.Clicked() {
				p.testAll()
			}
		}
		more := ui.Button(c, "").Label(i18n.T("更多")).Tooltip(i18n.T("更多"))
		more.Children(func() { k.Icon(c, "more", 14) }).Menu(func(m *ui.Menu) {
			if st.HasSubscriptions && run {
				vis := p.visibleGroups(px, st)
				if m.Item(i18n.T("全部展开")).Disabled(len(vis) == 0).Chosen() {
					p.setAllGroupsOpen(vis, true)
				}
				if m.Item(i18n.T("全部折叠")).Disabled(len(vis) == 0).Chosen() {
					p.setAllGroupsOpen(vis, false)
				}
				m.Separator()
			}
			if m.Item(i18n.T("链式代理…")).Disabled(!st.HasSubscriptions).Chosen() {
				p.openChains()
			}
		})
		ui.MenuButton(c, i18n.T("添加节点"), func(m *ui.Menu) {
			p.addNodeMenu(c, m)
		}).Label(i18n.T("添加节点"))
	})
	if c.Shortcut(ui.Cmd, ui.KeyF) {
		p.search.Focus(c)
	}
	if run && c.Shortcut(ui.Cmd, ui.KeyR) {
		p.testAll()
	}

	manualNodes := p.loadLists()

	switch {
	case !st.HasSubscriptions:
		p.noSubscriptions(c)
		p.manualDialogView(c)
		return
	case !run:
		p.coreStopped(c, st)
		if len(manualNodes) > 0 {
			p.stoppedManualSection(c, manualNodes)
		}
		p.manualDialogView(c)
		p.chainsDialogView(c, px)
		return
	}

	ui.Scroll(c).Grow(1).Children(func() {
		body := ui.Column(c).Padding(0, 24, 20, 24).Gap(12)
		body.Children(func() {
			if st.Mode == model.ModeDirect {
				k.Banner(c, "warn", i18n.T("当前为直连模式，节点选择不生效。"), func() {
					if ui.Button(c, i18n.T("切换到规则模式")).Clicked() {
						p.e.Run(func() error { return p.e.API.SetMode(model.ModeRule) }, i18n.T("已切换到规则模式"))
					}
				})
			}
			groups := p.visibleGroups(px, st)
			names := p.groupNameSet
			p.idle = !p.anyTestingVal
			shown := 0
			list := ui.Column(c).Gap(10)
			if st.Mode == model.ModeDirect {
				list.Opacity(0.6)
			}
			list.Children(func() {
				for _, g := range groups {
					// Only an expanded group's members are filtered and
					// sorted; a collapsed one only counts its matches while
					// searching, to hide a group with none.
					var nodes []string
					matched := len(g.All)
					if p.isOpen(g, px) {
						nodes = p.filterNodes(g, px)
						matched = len(nodes)
					} else if p.query != "" {
						matched = p.countMatches(g)
					}
					if p.query != "" && matched == 0 {
						continue
					}
					shown++
					p.group(c, g, nodes, matched, px, names)
				}
			})
			if shown == 0 && p.query != "" {
				k.Empty(c, "search", i18n.Tf("没有匹配“%s”的节点", p.query), i18n.T("换个关键词试试。"), nil)
			}
			if provs := p.e.API.ProxyProviders(); len(provs) > 0 && p.query == "" {
				p.providers(c, provs, px)
			}
		})
	})
	p.manualDialogView(c)
	p.chainsDialogView(c, px)
}

// loadProxies reads the proxy snapshot and derived metadata when stale,
// caching them across frames until TopicProxies fires or Hidden clears them.
func (p *Page) loadProxies() model.ProxySnapshot {
	stale := p.pxStale == nil || p.pxStale.Take()
	if !p.pxOK || stale {
		p.px = p.e.API.Proxies()
		p.pxOK = true
		p.pxGen++
		p.groupNameSet = groupNames(p.px)
		p.anyTestingVal = anyTesting(p.px)
		p.visGroupsOK = false
		p.visGroups = nil
		if len(p.filterCache) > 0 {
			clear(p.filterCache)
		}
		p.pruneIcons(p.px)
	}
	return p.px
}

// loadLists reads the chains and the manual nodes when stale, and returns the
// manual nodes.
func (p *Page) loadLists() []model.ManualNode {
	stale := p.listsStale == nil || p.listsStale.Take()
	if !p.listsLoaded || stale {
		p.chainList = p.e.API.ProxyChains()
		p.chainByName = make(map[string]model.ProxyChain, len(p.chainList))
		for _, ch := range p.chainList {
			p.chainByName[ch.Name] = ch
		}
		p.manualNodes = p.e.API.ManualNodes()
		p.manualByName = make(map[string]model.ManualNode, len(p.manualNodes))
		for _, mn := range p.manualNodes {
			p.manualByName[mn.Name] = mn
		}
		p.listsLoaded = true
	}
	return p.manualNodes
}

// noSubscriptions is the page without a subscription.
func (p *Page) noSubscriptions(c *ui.Context) {
	p.e.Kit.Empty(c, "proxies", i18n.T("还没有订阅"), i18n.T("导入订阅或手动添加代理节点后，这里会列出代理组和节点。"), func() {
		if ui.PrimaryButton(c, i18n.T("导入订阅")).Clicked() {
			p.e.Navigate(env.Subs, "import-url")
		}
		ui.MenuButton(c, i18n.T("手动添加节点"), func(m *ui.Menu) {
			p.addNodeMenu(c, m)
		}).Label(i18n.T("手动添加节点"))
	})
}

// coreStopped is the page while the core does not run.
func (p *Page) coreStopped(c *ui.Context, st model.Status) {
	p.e.Kit.Empty(c, "power", i18n.T("内核未启动"), i18n.T("启动内核后才能查看和切换节点。"), func() {
		if st.Core == model.CoreStarting {
			ui.Spinner(c).Label(i18n.T("启动中"))
			return
		}
		if ui.PrimaryButton(c, i18n.T("启动内核")).Clicked() {
			p.e.Run(p.e.API.StartCore, i18n.T("内核已启动"))
		}
	})
}

// sortMenu is the 排序 menu's items: the order and hiding timeouts.
func (p *Page) sortMenu(m *ui.Menu) {
	for i, name := range []string{i18n.T("默认顺序"), i18n.T("按延迟"), i18n.T("按名称")} {
		if m.Item(name).Radio(p.sort == i).Chosen() && p.sort != i {
			p.sort = i
			p.persist()
		}
	}
	m.Separator()
	if m.Item(i18n.T("隐藏超时节点")).Checked(p.hideTimeout).Chosen() {
		p.hideTimeout = !p.hideTimeout
		p.persist()
	}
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

// countMatches counts the members of g whose name has the search in it.
// Results are cached per group by (pxGen, query, sort, hideTimeout); if an
// expanded entry (wantNodes == true) already exists for the same parameters
// (e.g., during a collapse animation), its count is reused without clobbering
// its cached nodes slice.
func (p *Page) countMatches(g model.ProxyGroup) int {
	if p.pxOK && p.filterCache != nil {
		if entry, ok := p.filterCache[g.Name]; ok &&
			entry.key.pxGen == p.pxGen &&
			entry.key.query == p.query &&
			entry.key.sort == p.sort &&
			entry.key.hideTimeout == p.hideTimeout {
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
			key: groupFilterKey{
				pxGen:       p.pxGen,
				pinGen:      p.pinGen,
				query:       p.query,
				sort:        p.sort,
				hideTimeout: p.hideTimeout,
				wantNodes:   false,
			},
			matched: n,
		}
	}
	return n
}

// filterNodes applies deduplication, search, timeout filter, and sort.
// Deduplication keeps the first occurrence so groups combining explicit
// proxies: with include-all-proxies: true never render duplicate widget keys.
// Results are cached per group by (pxGen, query, sort, hideTimeout, wantNodes).
func (p *Page) filterNodes(g model.ProxyGroup, px model.ProxySnapshot) []string {
	key := groupFilterKey{
		pxGen:       p.pxGen,
		pinGen:      p.pinGen,
		query:       p.query,
		sort:        p.sort,
		hideTimeout: p.hideTimeout,
		wantNodes:   true,
	}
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
		// The member in use stays listed even when it timed out: it is
		// what 定位当前节点 reveals and what the user must see to change.
		if p.hideTimeout && px.Proxies[n].Delay < 0 && n != g.Now {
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
	p.mu.Lock()
	pendingNow := p.pending[g.Name]
	p.mu.Unlock()
	now := g.Now
	if pendingNow != "" {
		now = pendingNow
	}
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
						p.bigGrid(c, g, nodes, cols, now, selectable, px, names)
						return
					}
					ui.Grid(c).Columns(cols).Gap(6).Padding(4, 6, 2, 6).Children(func() {
						for _, n := range nodes {
							p.cell(c, g, n, now, selectable, px, names)
						}
					})
					return
				}
				if len(nodes) > bigGroup {
					p.bigList(c, g, nodes, now, selectable, px, names)
					return
				}
				for _, n := range nodes {
					p.node(c, g, n, now, selectable, px, names)
				}
			})
		})
	})
}

// delayTooltip builds the hover tooltip for a node's latency badge, appending
// recent samples, mean, jitter, and timeout ratio when multiple tests exist.
func delayTooltip(pr model.Proxy) string {
	base := i18n.T("单击重新测速")
	if len(pr.DelayHistory) < 2 {
		return base
	}
	parts := make([]string, 0, len(pr.DelayHistory))
	var sum, okCount, minD, maxD, timeouts int
	for _, d := range pr.DelayHistory {
		if d <= 0 {
			timeouts++
			parts = append(parts, i18n.T("超时"))
			continue
		}
		if okCount == 0 || d < minD {
			minD = d
		}
		if d > maxD {
			maxD = d
		}
		sum += d
		okCount++
		parts = append(parts, strconv.Itoa(d))
	}
	line := i18n.Tf("最近 %d 次：%s", len(pr.DelayHistory), strings.Join(parts, " → "))
	if okCount > 0 {
		avg := sum / okCount
		jitter := maxD - minD
		if timeouts > 0 {
			line += i18n.Tf("（均值 %d ms，抖动 %d ms，超时 %d/%d）", avg, jitter, timeouts, len(pr.DelayHistory))
		} else {
			line += i18n.Tf("（均值 %d ms，抖动 %d ms）", avg, jitter)
		}
	}
	return base + "\n" + line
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
func (p *Page) bigList(c *ui.Context, g model.ProxyGroup, nodes []string, now string, selectable bool, px model.ProxySnapshot, names map[string]bool) {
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
		p.node(c, g, nodes[i], now, selectable, px, names)
	}).Height(float32(bigListRows(c, len(nodes))) * nodeRowH).FillWidth().Label(g.Name)
}

// gridRowH is the height a row of tiles takes in a large group's virtual
// grid: a tile's minimum height and the gap under it.
const gridRowH = 56 + 6

// bigGrid is bigList for the grid view: a large group's tiles in a
// virtual list of rows of cols tiles, which builds only the rows in view
// (a group of hundreds of nodes is otherwise hundreds of tiles each build,
// several times a second while a latency test runs).
func (p *Page) bigGrid(c *ui.Context, g model.ProxyGroup, nodes []string, cols int, now string, selectable bool, px model.ProxySnapshot, names map[string]bool) {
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
		ui.Grid(c).Columns(cols).Gap(6).Padding(3, 6).Children(func() {
			for _, n := range nodes[i*cols : min((i+1)*cols, len(nodes))] {
				p.cell(c, g, n, now, selectable, px, names)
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

// memberKind classifies a group member for display: builtin (DIRECT/REJECT),
// nested group (one of names), or node with its protocol.
func memberKind(n string, px model.ProxySnapshot, names map[string]bool) (proto string, isGroup, builtin bool) {
	if names[n] {
		return i18n.T("代理组"), true, false
	}
	if n == "DIRECT" || n == "REJECT" {
		return i18n.T("内置"), false, true
	}
	if pr, known := px.Proxies[n]; known {
		return pr.Type, false, false
	}
	return "", false, false
}

const sparkMaxSamples = 8

// delaySparkColor maps a latency sample (ms, <=0 = timeout) smoothly across
// success -> warning -> danger, matching env.DelayKind thresholds.
func delaySparkColor(t *ui.Theme, ms int) ui.Color {
	switch {
	case ms <= 0:
		return t.Danger
	case ms <= 150:
		return t.Success
	case ms <= 350:
		return t.Success.Mix(t.Warning, float32(ms-150)/200)
	case ms <= 800:
		return t.Warning.Mix(t.Danger, float32(ms-350)/450)
	default:
		return t.Danger
	}
}

// delaySparkline draws a compact mini bar sparkline for recent latency samples
// (newest last, <=0 = timeout). Pure painting with zero heap allocations.
func delaySparkline(c *ui.Context, history []int, compact bool) {
	n := len(history)
	if n < 2 {
		return
	}
	if n > sparkMaxSamples {
		history = history[n-sparkMaxSamples:]
		n = sparkMaxSamples
	}
	var samples [sparkMaxSamples]int
	copy(samples[:], history)
	maxOK := 150
	for i := range n {
		if samples[i] > maxOK {
			maxOK = samples[i]
		}
	}
	t := c.Theme()
	w, h, gap := float32(34), float32(14), float32(1.5)
	if compact {
		w, h, gap = 23, 12, 1
	}
	ui.Box(c).Size(w, h).Shrink(0).Draw(func(pt *ui.Painter, r ui.Rect) {
		bw := (r.W - gap*float32(sparkMaxSamples-1)) / float32(sparkMaxSamples)
		if bw < 1 {
			bw = 1
		}
		startX := r.X + float32(sparkMaxSamples-n)*(bw+gap)
		for i := range n {
			x := startX + float32(i)*(bw+gap)
			d := samples[i]
			if d <= 0 {
				pt.Fill(ui.Rect{X: x, Y: r.Y, W: bw, H: r.H}, t.Danger.Alpha(0.8), 1)
				continue
			}
			frac := min(max(float32(d)/float32(maxOK), 0.18), 1.0)
			bh := max(2, r.H*frac)
			pt.Fill(ui.Rect{X: x, Y: r.Y + r.H - bh, W: bw, H: bh}, delaySparkColor(t, d), 1)
		}
	})
}

// pinBadge draws a subtle star indicator for pinned/favorite nodes.
func (p *Page) pinBadge(c *ui.Context) {
	t := c.Theme()
	ui.Text(c, "★").FontSize(11).TextColor(t.Warning).Tooltip(i18n.T("已置顶")).SingleLine().Shrink(0)
}

// nodeContextMenu builds the desktop right-click menu for a node or group member:
// pin/unpin, copy name, test delay, probe node, followed by chain actions.
func (p *Page) nodeContextMenu(c *ui.Context, m *ui.Menu, g model.ProxyGroup, n string, builtin, isGroup bool, px model.ProxySnapshot, names map[string]bool) {
	pinLabel := i18n.T("收藏置顶")
	if p.isPinned(n) {
		pinLabel = i18n.T("取消置顶")
	}
	if m.Item(pinLabel).Chosen() {
		p.togglePin(n)
	}
	if m.Item(i18n.T("复制节点名")).Chosen() {
		c.WriteClipboard(n)
		p.e.Toast(i18n.T("已复制"), false)
	}
	if m.Item(i18n.T("测速")).Disabled(builtin).Chosen() {
		name := n
		p.e.Run(func() error { return p.e.API.TestProxyDelay(name) }, "")
	}
	if m.Item(i18n.T("探测该节点")).Disabled(builtin || isGroup || profile.IsReservedName(n)).Chosen() {
		p.e.Navigate(env.Probe, "ip:"+n)
	}
	p.nodeChainMenu(m, g, n, px, names)
}

// cell draws one member as a compact grid tile: name on top, protocol and
// delay below; the current member is tinted and gets the dot/标签 as in the
// list. Choosing the node and testing its delay are sibling buttons, not
// one inside the other.
func (p *Page) cell(c *ui.Context, g model.ProxyGroup, n, now string, selectable bool, px model.ProxySnapshot, names map[string]bool) {
	t := c.Theme()
	k := p.e.Kit
	pr := px.Proxies[n]
	proto, isGroup, builtin := memberKind(n, px, names)
	cur := n == now

	tile := ui.Row(c.Key("cell:"+n)).Radius(8).Border(1, t.Border).AlignItems(ui.Stretch).MinHeight(56).Clip().
		ContextMenu(func(m *ui.Menu) { p.nodeContextMenu(c, m, g, n, builtin, isGroup, px, names) })
	selHovered, selClicked := false, false
	tile.Children(func() {
		var sel ui.Element
		if selectable {
			sel = ui.ButtonBase(c.Key("sel")).Label(n).Cursor(ui.CursorPointer)
			selHovered = sel.Hovered()
		} else {
			sel = ui.Column(c.Key("sel"))
		}
		// Column(): a ButtonBase lays its children out in a row.
		sel.Column().Grow(1).Shrink(1).Padding(8, 4, 8, 10).Gap(4).AlignItems(ui.Start).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).FillWidth().Children(func() {
				if selectable {
					radio := ui.Box(c).Size(10, 10).Radius(5).Shrink(0)
					if cur {
						radio.Border(3, t.Accent).Background(t.Background)
					} else {
						radio.Border(1.5, t.TextMuted.Alpha(0.6))
					}
				}
				if p.isPinned(n) {
					p.pinBadge(c)
				}
				ui.Text(c, n).FontSize(12).FontWeight(500).SingleLine().Shrink(1).Tooltip(n)
				if !selectable && cur {
					ui.Spacer(c)
					k.Tag(c, i18n.T("当前"), "accent")
				}
			})
			if proto != "" {
				ui.Text(c, proto).FontSize(11).TextColor(t.TextMuted).SingleLine().Shrink(1)
			}
		})
		if selectable && sel.Clicked() {
			selClicked = true
		}
		// The delay sits at the bottom right, beside the protocol.
		ui.Column(c).Justify(ui.End).Padding(0, 6, 10, 0).Shrink(0).Children(func() {
			if builtin {
				ui.Text(c, "—").FontSize(12).TextColor(t.TextMuted).Margin(0, 4, 2, 0)
				return
			}
			d := ui.ButtonBase(c.Key("delay")).Label(i18n.Tf("重新测速 %s", n)).
				Padding(1, 4).Radius(4).Gap(4).AlignItems(ui.Center).Cursor(ui.CursorPointer)
			if d.Hovered() {
				d.Background(t.SurfaceHover).Tooltip(delayTooltip(pr))
			}
			d.Children(func() {
				if len(pr.DelayHistory) >= 2 && !pr.Testing {
					delaySparkline(c, pr.DelayHistory, true)
				}
				k.Delay(c, pr.Delay, pr.Testing)
			})
			if d.Clicked() {
				name := n
				p.e.Run(func() error { return p.e.API.TestProxyDelay(name) }, "")
			}
		})
	})
	switch {
	case cur:
		tile.Background(t.Accent.Alpha(0.08)).Border(1, t.Accent.Alpha(0.5))
	case selHovered:
		tile.Background(t.SurfaceHover)
	}
	if reveal, tint := p.locating(c, g.Name, cur); tint {
		tile.Background(t.Accent.Alpha(0.28))
		if reveal {
			tile.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollCenter, Animation: &ui.Smooth})
		}
	}
	if selectable && selClicked && !cur {
		p.pick(g.Name, n)
	}
}

// providers draws the collapsed 代理集合 section at the bottom of the page:
// one row per proxy-provider with its source, node count, update time,
// subscription usage, and buttons to re-download and health-check it.
func (p *Page) providers(c *ui.Context, provs []model.ProxyProvider, px model.ProxySnapshot) {
	t := c.Theme()
	k := p.e.Kit
	box := ui.Column(c.Key("providers")).Radius(10).Background(t.Surface).Border(1, t.Border).Clip()
	if p.e.Phone { // as the node cards: the surface, no border
		box.Border(0, ui.Transparent).Radius(env.PhoneRadius)
	}
	box.Children(func() {
		var parts ui.CollapsibleParts
		wasOpen := p.provOpen
		anyUpdating := false
		anyUpdatable := false
		for _, pv := range provs {
			if pv.VehicleType == "HTTP" || pv.VehicleType == "File" {
				anyUpdatable = true
			}
			if pv.Updating {
				anyUpdating = true
			}
		}
		ui.Row(c).AlignItems(ui.Center).Gap(4).Padding(0, 8, 0, 0).Children(func() {
			parts = ui.CollapsibleBase(c.Key("coll"), &p.provOpen)
			parts.Trigger.Grow(1).MinHeight(40).Padding(6, 12).Gap(8).AlignItems(ui.Center).Label(i18n.T("代理集合"))
			if p.e.Phone {
				parts.Trigger.MinHeight(env.TouchSize+8).Padding(8, 14)
			}
			parts.Trigger.Children(func() {
				ui.Box(c).TextColor(t.TextMuted).Children(func() { k.Icon(c, "chevron", 12) }).Rotate(90 * parts.Progress())
				ui.Text(c, i18n.T("代理集合")).FontSize(13).FontWeight(600).SingleLine()
				ui.Text(c, i18n.Tf("%d 个代理集合", len(provs))).FontSize(12).TextColor(t.TextMuted).SingleLine().
					Tooltip(i18n.Tn(len(provs), "%d 个 proxy-provider", len(provs)))
			})
			if anyUpdatable {
				var upAll ui.Element
				if p.e.Phone {
					upAll = ui.ButtonBase(c.Key("update-all-provs")).Size(env.TouchSize, env.TouchSize).
						Radius(env.TouchSize/2).Center().TextColor(t.Accent).Cursor(ui.CursorPointer)
				} else {
					upAll = ui.Button(c.Key("update-all-provs"), "")
				}
				upAll.Label(i18n.T("更新全部代理集合")).Tooltip(i18n.T("更新全部代理集合")).Disabled(anyUpdating).Children(func() {
					if anyUpdating {
						ui.Spinner(c).Size(12, 12)
					} else {
						k.Icon(c, "refresh", 14)
					}
					if !p.e.Phone {
						ui.Text(c, i18n.T("更新全部代理集合")).FontSize(12).SingleLine()
					}
				})
				if upAll.Clicked() {
					p.e.Run(p.e.API.UpdateAllProxyProviders, i18n.T("已更新全部代理集合"))
				}
			}
		})
		if p.provOpen != wasOpen {
			p.persist()
		}
		parts.Panel(func() {
			ui.Column(c).Padding(0, 6, 6, 6).Children(func() {
				ui.Box(c).Height(1).Background(t.Border).Margin(0, 6, 4, 6)
				for _, pv := range provs {
					p.provider(c, pv, px)
				}
			})
		})
	})
}

// providerSource names a provider's vehicle type.
func providerSource(vehicle string) string {
	switch vehicle {
	case "HTTP":
		return i18n.T("链接")
	case "File":
		return i18n.T("文件")
	case "Inline":
		return i18n.T("内联")
	case "Compatible":
		return i18n.T("配置内")
	default:
		return vehicle
	}
}

// providerMeta is the muted summary line under a provider's name.
func providerMeta(pv model.ProxyProvider) string {
	meta := i18n.Tn(len(pv.Proxies), "%s · %d 个节点", providerSource(pv.VehicleType), len(pv.Proxies))
	if !pv.UpdatedAt.IsZero() {
		meta += i18n.Tf(" · 更新于 %s", env.FmtAgo(pv.UpdatedAt))
	}
	if pv.Total > 0 {
		meta += i18n.Tf(" · 已用 %s / %s GB", env.FmtGB(pv.Upload+pv.Download), env.FmtGB(pv.Total))
	}
	if !pv.Expire.IsZero() {
		meta += i18n.Tf(" · 到期 %s", env.FmtDate(pv.Expire))
	}
	return meta
}

// provider draws one proxy-provider row.
func (p *Page) provider(c *ui.Context, pv model.ProxyProvider, px model.ProxySnapshot) {
	t := c.Theme()
	k := p.e.Kit
	checking := pv.Checking
	for _, n := range pv.Proxies {
		if px.Proxies[n].Testing {
			checking = true
			break
		}
	}
	ui.Row(c.Key("prov:"+pv.Name)).MinHeight(44).Padding(4, 4, 4, 12).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Gap(2).Grow(1).Shrink(1).Children(func() {
			ui.Text(c, pv.Name).FontSize(13).FontWeight(500).SingleLine().Tooltip(pv.Name)
			meta := providerMeta(pv)
			ui.Text(c, meta).FontSize(11).TextColor(t.TextMuted).SingleLine().Tooltip(meta)
		})
		canUpdate := pv.VehicleType == "HTTP" || pv.VehicleType == "File"
		btn := func(key string) ui.Element { return ui.Button(c.Key(key), "") }
		if p.e.Phone { // borderless, a finger's size
			btn = func(key string) ui.Element {
				t := c.Theme()
				return ui.ButtonBase(c.Key(key)).Size(env.TouchSize, env.TouchSize).Radius(env.TouchSize / 2).Center().TextColor(t.Accent).Cursor(ui.CursorPointer)
			}
		}
		up := btn("up").Label(i18n.Tf("更新 %s", pv.Name)).Tooltip(i18n.T("重新下载该代理集合")).Disabled(!canUpdate || pv.Updating).Children(func() {
			if pv.Updating {
				ui.Spinner(c).Size(12, 12)
			} else {
				k.Icon(c, "refresh", 14)
			}
		})
		if up.Clicked() {
			name := pv.Name
			p.e.Run(func() error { return p.e.API.UpdateProxyProvider(name) }, i18n.Tf("已更新「%s」", name))
		}
		hc := btn("hc").Label(i18n.Tf("健康检查 %s", pv.Name)).Tooltip(i18n.T("测试该集合中所有节点的延迟")).Disabled(checking || pv.TestURL == "").Children(func() {
			if checking {
				ui.Spinner(c).Size(12, 12)
			} else {
				k.Icon(c, "bolt", 14)
			}
		})
		if hc.Clicked() {
			name := pv.Name
			p.e.Run(func() error { return p.e.API.HealthCheckProvider(name) }, "")
		}
	})
}

// node draws one member row with independent sibling buttons for node
// selection (left) and single-node latency testing (right).
func (p *Page) node(c *ui.Context, g model.ProxyGroup, n, now string, selectable bool, px model.ProxySnapshot, names map[string]bool) {
	t := c.Theme()
	k := p.e.Kit
	pr := px.Proxies[n]
	proto, isGroup, builtin := memberKind(n, px, names)
	cur := n == now

	row := ui.Row(c.Key("node:" + n)).Height(nodeRowH).AlignItems(ui.Stretch).Radius(6).Clip().
		ContextMenu(func(m *ui.Menu) { p.nodeContextMenu(c, m, g, n, builtin, isGroup, px, names) })
	selHovered := false
	selClicked := false

	row.Children(func() {
		var sel ui.Element
		if selectable {
			sel = ui.ButtonBase(c.Key("sel")).Label(n).Cursor(ui.CursorPointer)
			selHovered = sel.Hovered()
		} else {
			sel = ui.Row(c.Key("sel"))
		}
		sel.Row().Grow(1).Shrink(1).Padding(0, 6, 0, 12).Gap(10).AlignItems(ui.Center).Children(func() {
			if selectable {
				radio := ui.Box(c).Size(14, 14).Radius(7).Shrink(0)
				if cur {
					radio.Border(4, t.Accent).Background(t.Background)
				} else {
					radio.Border(1.5, t.TextMuted.Alpha(0.6))
				}
			} else {
				ui.Box(c).Size(14, 14).Shrink(0)
			}
			if p.isPinned(n) {
				p.pinBadge(c)
			}
			ui.Text(c, n).FontSize(13).SingleLine().Shrink(1).Tooltip(n)
			if !selectable && cur {
				k.Tag(c, i18n.T("当前"), "accent")
			}
			if proto != "" {
				ui.Text(c, proto).FontSize(11).TextColor(t.TextMuted).SingleLine().Shrink(0)
			}
			ui.Spacer(c)
		})
		if selectable && sel.Clicked() {
			selClicked = true
		}

		if builtin {
			ui.Box(c).Padding(0, 10, 0, 6).AlignItems(ui.Center).Justify(ui.Center).Shrink(0).Children(func() {
				ui.Text(c, "—").FontSize(12).TextColor(t.TextMuted)
			})
			return
		}
		ui.Box(c).Padding(0, 8, 0, 2).AlignItems(ui.Center).Justify(ui.Center).Shrink(0).Children(func() {
			d := ui.ButtonBase(c.Key("delay")).Label(i18n.Tf("重新测速 %s", n)).
				Padding(2, 6).Radius(4).MinWidth(56).Gap(6).AlignItems(ui.Center).Justify(ui.End).Cursor(ui.CursorPointer)
			if d.Hovered() {
				d.Background(t.SurfaceHover).Tooltip(delayTooltip(pr))
			}
			d.Children(func() {
				if len(pr.DelayHistory) >= 2 && !pr.Testing {
					delaySparkline(c, pr.DelayHistory, false)
				}
				k.Delay(c, pr.Delay, pr.Testing)
			})
			if d.Clicked() {
				name := n
				p.e.Run(func() error { return p.e.API.TestProxyDelay(name) }, "")
			}
		})
		if mn, isManual := p.manualByName[n]; isManual {
			ui.Box(c).Padding(0, 4, 0, 0).AlignItems(ui.Center).Justify(ui.Center).Shrink(0).Children(func() {
				ui.Button(c, "").Label(i18n.Tf("更多 %s", n)).Tooltip(i18n.T("更多")).Children(func() { k.Icon(c, "more", 14) }).Menu(func(m *ui.Menu) {
					if m.Item(i18n.T("编辑…")).Chosen() {
						p.openManualNode(mn)
					}
					if m.Item(i18n.T("删除…")).Danger().Chosen() {
						p.askDeleteManualNode(mn)
					}
				})
			})
		}
	})

	switch {
	case cur:
		row.Background(t.Accent.Alpha(0.08))
	case selHovered:
		row.Background(t.SurfaceHover)
	}
	if reveal, tint := p.locating(c, g.Name, cur); tint {
		row.Background(t.Accent.Alpha(0.28))
		if reveal {
			row.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollCenter, Animation: &ui.Smooth})
		}
	}
	if selectable && selClicked && !cur {
		p.pick(g.Name, n)
	}
}

func (p *Page) askDeleteManualNode(mn model.ManualNode) {
	p.e.Confirm(i18n.Tf("删除节点「%s」？", mn.Name), i18n.T("删除后会重新生成配置。"), i18n.T("删除"), true, func() {
		p.e.Run(func() error { return p.e.API.DeleteManualNode(mn.ID) }, i18n.T("节点已删除"))
	})
}

func (p *Page) stoppedManualSection(c *ui.Context, nodes []model.ManualNode) {
	t := c.Theme()
	k := p.e.Kit
	col := ui.Column(c).Padding(0, 24, 20, 24).Gap(8)
	if p.e.Phone { // inside the phone page's margins
		col.Padding(0, 0, 20, 0)
	}
	col.Children(func() {
		k.Section(c, i18n.T("手动节点"), "", func() {
			for _, mn := range nodes {
				node := mn
				ui.Row(c.Key("manual:"+node.ID)).MinHeight(40).Padding(4, 12).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Text(c, node.Name).FontSize(13).FontWeight(500).SingleLine().Shrink(1)
					ui.Text(c, protoOptionForType(node.Type).label).FontSize(11).TextColor(t.TextMuted).SingleLine()
					ui.Text(c, node.Server+":"+strconv.Itoa(node.Port)).FontSize(11).Font("monospace").TextColor(t.TextMuted).SingleLine()
					ui.Spacer(c)
					if ui.Button(c, i18n.T("编辑")).Clicked() {
						p.openManualNode(node)
					}
					if ui.Button(c, i18n.T("删除")).TextColor(t.Danger).Clicked() {
						p.askDeleteManualNode(node)
					}
				})
			}
		})
	})
}

// pick selects a node: optimistic until the core confirms.
func (p *Page) pick(group, name string) {
	p.mu.Lock()
	p.pending[group] = name
	p.mu.Unlock()
	p.e.Run(func() error {
		err := p.e.API.SelectProxy(group, name)
		p.mu.Lock()
		delete(p.pending, group)
		p.mu.Unlock()
		return err
	}, i18n.Tf("已切换到 %s", name))
}

func (p *Page) testAll() {
	p.mu.Lock()
	if p.testing {
		p.mu.Unlock()
		return
	}
	p.testing = true
	p.mu.Unlock()
	p.e.Run(func() error {
		err := p.e.API.TestAllDelays()
		p.mu.Lock()
		p.testing = false
		p.mu.Unlock()
		return err
	}, i18n.T("测速完成"))
}

// Topics are the service topics this page's view reads; the shell
// rebuilds it only for these (and its own).
func (p *Page) Topics() []app.Topic {
	return []app.Topic{app.TopicStatus, app.TopicProxies}
}
