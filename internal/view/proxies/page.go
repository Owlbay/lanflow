// Package proxies is the 代理 page (docs/design.md §5.2): collapsible
// proxy groups, node picking for select groups, delay tests, search and
// sort.
package proxies

import (
	"image"
	"slices"
	"strconv"
	"sync"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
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

	mu           sync.Mutex
	pending      map[string]string // optimistic selection by group
	pendingFixed map[string]string // 非 selector 分组乐观固定状态（key 存在且值为 "" 表示取消固定中）
	testing      bool              // 全部测速 running
	// iconGen is incremented by Hidden() so in-flight decode goroutines
	// discard stale results instead of re-populating iconDone while hidden.
	iconGen uint64
	// iconBusy are the icon references being decoded; iconDone what the
	// decoding left for the view to take: nil for bytes that are no
	// picture or too large a one.
	iconBusy map[string]bool
	iconDone map[string]image.Image
}

// New returns the page.
func New(e *env.Env) *Page {
	return &Page{e: e, open: map[string]bool{}, openInit: map[string]bool{}, pinned: map[string]bool{}, pending: map[string]string{}, pendingFixed: map[string]string{},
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
			ui.SearchField(c.Key("search"), &p.query).Placeholder(i18n.T("搜索节点")).Label(i18n.T("搜索节点")).Width(180).Margin(0, 6, 0, 0).Bind(&p.search) // 8 with the toolbar's gap: framed controls
			if ui.Segmented(c.Key("view"), &p.view, i18n.T("列表"), i18n.T("网格")).Label(i18n.T("视图")).Margin(0, 6, 0, 0).Changed() {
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

	sc := ui.Scroll(c.Key("body")).Grow(1)
	h := sc.Bounds().H
	sc.Children(func() {
		body := ui.Column(c).Padding(0, 24, 20, 24).Gap(16)
		if h > 0 {
			body.MinHeight(h) // an empty search centers in the page
		}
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
			list := ui.Column(c).Gap(8)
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
		url := ui.PrimaryButton(c, i18n.T("导入订阅"))
		add := ui.MenuButton(c, i18n.T("手动添加节点"), func(m *ui.Menu) {
			p.addNodeMenu(c, m)
		}).Label(i18n.T("手动添加节点"))
		if p.e.Phone { // a finger's size
			url.MinHeight(env.TouchSize)
			add.MinHeight(env.TouchSize)
		}
		if url.Clicked() {
			p.e.Navigate(env.Subs, "import-url")
		}
	})
}

// coreStopped is the page while the core does not run.
func (p *Page) coreStopped(c *ui.Context, st model.Status) {
	p.e.Kit.Empty(c, "power", i18n.T("内核未启动"), i18n.T("启动内核后才能查看和切换节点。"), func() {
		if st.Core == model.CoreStarting {
			ui.Spinner(c).Label(i18n.T("启动中"))
			return
		}
		start := ui.PrimaryButton(c, i18n.T("启动内核"))
		if p.e.Phone { // a finger's size
			start.MinHeight(env.TouchSize)
		}
		if start.Clicked() {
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

// groupState 返回代理组当前的生效节点与固定节点，合并乐观 pending 状态。
func (p *Page) groupState(g model.ProxyGroup) (now, fixed string) {
	p.mu.Lock()
	pendingNow := p.pending[g.Name]
	pf, hasPF := p.pendingFixed[g.Name]
	p.mu.Unlock()
	now, fixed = g.Now, g.Fixed
	if pendingNow != "" {
		now = pendingNow
	}
	if hasPF {
		fixed = pf
	}
	return now, fixed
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

// fix 强制固定非 selector 分组使用指定节点（乐观更新直到内核确认）。
func (p *Page) fix(group, name string) {
	p.mu.Lock()
	if p.pendingFixed == nil {
		p.pendingFixed = map[string]string{}
	}
	p.pending[group] = name
	p.pendingFixed[group] = name
	p.mu.Unlock()
	p.e.Run(func() error {
		err := p.e.API.SelectProxy(group, name)
		p.mu.Lock()
		if p.pending[group] == name {
			delete(p.pending, group)
		}
		if p.pendingFixed[group] == name {
			delete(p.pendingFixed, group)
		}
		p.mu.Unlock()
		return err
	}, i18n.Tf("已固定到 %s", name))
}

// unfix 取消非 selector 分组的固定节点，恢复自动选择。
func (p *Page) unfix(group string) {
	p.mu.Lock()
	if p.pendingFixed == nil {
		p.pendingFixed = map[string]string{}
	}
	// 同步清除未返回的乐观切换节点，避免取消固定后界面仍短暂卡在刚点选的节点上。
	delete(p.pending, group)
	p.pendingFixed[group] = ""
	p.mu.Unlock()
	p.e.Run(func() error {
		err := p.e.API.UnfixProxy(group)
		p.mu.Lock()
		if pf, ok := p.pendingFixed[group]; ok && pf == "" {
			delete(p.pendingFixed, group)
		}
		p.mu.Unlock()
		return err
	}, i18n.T("已取消固定，恢复自动选择"))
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
