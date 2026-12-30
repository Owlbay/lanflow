// Package proxies is the 代理 page (specs/ui-redesign §9.2): the proxy groups
// beside the nodes of the chosen one, node picking for select groups, delay
// tests, search and sort. On a phone the groups are a strip above the nodes
// (phone.go).
package proxies

import (
	"cmp"
	"errors"
	"image"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/geo"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/procicon"
)

// Sort orders.
const (
	sortDefault = iota
	sortDelay
	sortName
)

// Views of a group's nodes, as the header's control shows them.
const (
	viewGrid = iota
	viewList
)

// Page holds page-local UI state.
type Page struct {
	e *env.Env

	query         string
	search        ui.Handle // the phone's search field
	sort          int
	hideTimeout   bool
	view          int              // viewGrid or viewList, remembered
	sel           string           // the group whose nodes show, remembered; "" or an unknown name: the main group
	reveal        bool             // scroll the chosen group into view once
	pinned        map[string]bool  // favorite/pinned node names, remembered across restarts
	pinGen        uint64           // incremented on each pin/unpin to invalidate filterCache
	loaded        bool             // the above restored from API.UIState
	provOpen      bool             // 代理集合 section expanded
	locate        locateState      // 定位当前节点 (locate.go)
	manual        manualNodeDialog // 添加 / 编辑手动节点 (manual_dialog.go)
	manualNodes   []model.ManualNode
	manualByName  map[string]model.ManualNode
	chains        chainsDialog                // 链式代理 (chains.go)
	chainList     []model.ProxyChain          // API.ProxyChains of this build
	chainByName   map[string]model.ProxyChain // chains in force, by their group's name
	unreadable    model.Unreadable            // what of the manual nodes cannot be read
	leaving       map[string]string           // the nodes and chains being deleted: their names by env.Undo's Key (loadLists)
	gone          map[string]bool             // the names in leaving
	goneGen       uint64                      // incremented as gone changes
	listsStale    *env.Stale                  // refreshes chainList / manualNodes on TopicProxies/TopicSubs
	listsLoaded   bool
	pxStale       *env.Stale                  // refreshes px and derived metadata on TopicProxies
	px            model.ProxySnapshot         // cached snapshot
	pxOK          bool                        // px has been loaded since New or Hidden
	elsewhere     bool                        // px tells of a test of several nodes that was not started here
	pxGen         uint64                      // incremented on each snapshot reload
	groupNameSet  map[string]bool             // cached groupNames(px)
	visGroups     []model.ProxyGroup          // cached visibleGroups(px, st)
	visGroupsGen  uint64                      // pxGen visGroups was built for
	visGroupsGone uint64                      // goneGen visGroups was built for
	visGroupsMode model.Mode                  // st.Mode visGroups was built for
	visGroupsOK   bool                        // visGroups is valid
	filterCache   map[string]groupFilterEntry // cached filterNodes by group name
	tallies       map[string]tally            // cached results of the last test, by group name
	icons         map[string]ui.ImageSource   // decoded group icons by reference (locate.go)
	iconFail      map[string]bool             // references that do not decode
	iconInk       map[string][2]procicon.Ink  // what an icon is painted in, in the light and the dark
	lists         map[string]*ui.ListState    // the virtual lists of nodes, by view and group
	phone         phoneState                  // the layout on a phone (phone.go)

	// decode runs a group icon's decoding off the UI thread; tests make
	// it synchronous.
	decode func(fn func())

	mu           sync.Mutex
	pending      map[string]string // optimistic selection by group
	pendingFixed map[string]string // 非 selector 分组乐观固定状态（key 存在且值为 "" 表示取消固定中）
	testing      map[string]bool   // the groups whose test was started here and runs; allGroups: 全部测速
	nodeTests    int               // how many tests of single nodes started here run
	tested       map[string]bool   // those whose test is over: their result shows
	// iconGen is incremented by Hidden() so in-flight decode goroutines
	// discard stale results instead of re-populating iconDone while hidden.
	iconGen uint64
	// iconBusy are the icon references being decoded; iconDone what the
	// decoding left for the view to take: nil for bytes that are no
	// picture or too large a one.
	iconBusy map[string]bool
	iconDone map[string]image.Image
}

// allGroups stands for every group in Page.testing and Page.tested.
const allGroups = ""

// followMain is stored as the group while none was chosen: the page goes on
// showing the main group, whichever that is, and "" is left to tell that
// nothing was ever stored here (restore).
const followMain = "*"

// New returns the page.
func New(e *env.Env) *Page {
	return &Page{e: e, pinned: map[string]bool{}, pending: map[string]string{}, pendingFixed: map[string]string{},
		testing: map[string]bool{}, tested: map[string]bool{}, leaving: map[string]string{},
		filterCache: map[string]groupFilterEntry{}, tallies: map[string]tally{},
		icons: map[string]ui.ImageSource{}, iconFail: map[string]bool{}, iconInk: map[string][2]procicon.Ink{}, lists: map[string]*ui.ListState{},
		iconBusy: map[string]bool{}, iconDone: map[string]image.Image{}, decode: func(fn func()) { go fn() },
		listsStale: env.Watch(e.API, app.TopicProxies, app.TopicSubs),
		pxStale:    env.Watch(e.API, app.TopicProxies)}
}

// restore loads the remembered group, view and order once.
func (p *Page) restore() {
	if p.loaded {
		return
	}
	p.loaded = true
	u := p.e.API.UIState()
	if p.sel = u.ProxyGroupSel; p.sel == followMain {
		p.sel = ""
	}
	// Cards, until a view is stored (persist, always with a group). Versions
	// before that stored it with the groups open, but for a phone's, which
	// had cards alone.
	stored := u.ProxyGroupSel != "" || len(u.OpenGroups) > 0 && !p.onPhone()
	if stored && !u.ProxyGrid {
		p.view = viewList
	}
	p.sort = sortFromKey(u.ProxySort)
	p.hideTimeout = u.ProxyHideTimeout
	p.provOpen = u.ProxyProvidersOpen
	for _, name := range u.PinnedProxies {
		if name != "" {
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

// persist saves the group, the view and the order off the UI thread, keeping
// what other pages remember in the UI state.
func (p *Page) persist() {
	var pinned []string
	if len(p.pinned) > 0 {
		pinned = slices.Sorted(maps.Keys(p.pinned))
	}
	sel := p.sel
	if sel == "" {
		sel = followMain
	}
	grid := p.view == viewGrid
	order, hide, prov := sortKeys[p.sort], p.hideTimeout, p.provOpen
	p.e.SaveUIState("proxies", func(u *model.UIState) {
		u.ProxyGroupSel, u.ProxyGrid = sel, grid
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
	if p.pinned[name] {
		delete(p.pinned, name)
	} else {
		p.pinned[name] = true
	}
	p.pinGen++
	p.persist()
}

// onPhone reports whether the page has the phone's layout (phone.go).
func (p *Page) onPhone() bool { return env.PhoneUI && p.e.Phone }

// takeArg takes what another page asked of this one: a group to choose, or
// the global search. A search typed into a tablet's header shows its field on
// a phone too, once the window is narrow.
func (p *Page) takeArg() {
	if arg := p.e.Arg(env.Proxies); arg != "" {
		if q, ok := env.TakeQuery(arg); ok {
			p.query = q
		} else if id, ok := env.EditNode(arg); ok {
			p.editManualNode(id)
		} else {
			p.sel, p.reveal, p.query = arg, true, ""
		}
	}
	if p.query != "" {
		p.phone.searching = true
	}
}

// choose shows the nodes of group name from now on.
func (p *Page) choose(name string) {
	p.sel = name
	p.persist()
}

// chosen returns the group to show of groups: the one chosen, else the main
// group, else the first; ok is false when there is none. A search leaves out
// the groups without a match, and the choice comes back with them.
func (p *Page) chosen(groups []model.ProxyGroup, px model.ProxySnapshot) (g model.ProxyGroup, ok bool) {
	for _, want := range []string{p.sel, px.MainGroup} {
		for _, g := range groups {
			if want != "" && g.Name == want {
				return g, true
			}
		}
	}
	if len(groups) > 0 {
		return groups[0], true
	}
	return model.ProxyGroup{}, false
}

// View draws the whole content area including the header.
func (p *Page) View(c *ui.Context) {
	st := p.e.API.Status()
	manualNodes := p.loadLists() // first: it may have the snapshot read again
	px := p.loadProxies()
	run := st.Core == model.CoreRunning
	p.restore()
	p.takeArg()
	if p.onPhone() {
		p.phoneView(c, st, px, manualNodes)
		return
	}
	s := env.Sizes(c)
	groups := p.matching(p.visibleGroups(px, st), px)
	g, have := p.chosen(groups, px)

	p.header(c, st, px, g, have)
	if run && st.HasSubscriptions && c.Shortcut(ui.Cmd, ui.KeyR) {
		p.testAll()
	}

	p.chainBanner(c.Key("chains"), st, env.BannerPlace{Side: s.PagePad, Bottom: 14})
	switch {
	case !st.HasSubscriptions:
		p.noSubscriptions(c)
	case !run:
		sc := ui.Scroll(c.Key("stopped")).Grow(1).Basis(0).MinHeight(0)
		h := sc.Bounds().H
		sc.Children(func() {
			body := ui.Column(c)
			if len(manualNodes) == 0 {
				body.MinHeight(h) // in the middle of the page
			} else {
				body.PaddingTop(48).Gap(32)
			}
			body.Children(func() {
				p.coreStopped(c, st)
				p.stoppedManualSection(c, manualNodes)
			})
		})
	default:
		p.directBanner(c.Key("direct"), st.Mode == model.ModeDirect, env.BannerPlace{Side: s.PagePad, Bottom: 14})
		if !have {
			ui.Column(c.Key("empty")).Grow(1).Children(func() { p.noGroups(c) })
			break
		}
		ui.Row(c.Key("body")).Grow(1).Basis(0).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
			p.groupColumn(c, groups, g, px)
			p.nodeColumn(c, p.groupView(g, px), px)
		})
	}
	p.manualDialogView(c)
	if st.HasSubscriptions {
		p.chainsDialogView(c, px)
	}
}

// header draws the page's title and controls. Those for the nodes show only
// while there are any.
func (p *Page) header(c *ui.Context, st model.Status, px model.ProxySnapshot, g model.ProxyGroup, have bool) {
	p.e.Kit.Header(c, i18n.T("代理"), "", func() {
		if !st.HasSubscriptions {
			return // the page has the buttons that lead on
		}
		t := env.Tools{Primary: p.addButton(), More: func(m *ui.Menu) { p.moreMenu(c, m, g, have) }}
		if st.Core == model.CoreRunning {
			t.Search = &env.HeaderSearch{Query: &p.query, Placeholder: i18n.T("搜索节点"), Width: 190}
			t.Buttons = []env.Btn{p.testAllButton(px)}
			t.Left = func() { p.viewControl(c) }
			t.Right = func() { p.sortButton(c) }
		}
		env.HeaderTools(c, t)
	})
}

// addButton is the page's primary button, which opens addNodeMenu.
func (p *Page) addButton() *env.Btn {
	return &env.Btn{Icon: "plus", Label: i18n.T("添加节点"), Menu: p.addNodeMenu}
}

// moreMenu fills the header's ⋯: g is the group shown.
func (p *Page) moreMenu(c *ui.Context, m *ui.Menu, g model.ProxyGroup, have bool) {
	if have && p.e.API.Status().Core == model.CoreRunning {
		now, _ := p.groupState(g)
		if env.Item(m, i18n.T("定位当前节点")).Disabled(now == "" || p.inForce(g)).Chosen() {
			p.locateNow(c, g.Name)
		}
	}
	if env.Item(m, i18n.T("链式代理…")).Chosen() {
		p.openChains()
	}
}

// testAllButton tests every group, and stops that while it goes on, wherever
// it was started.
func (p *Page) testAllButton(px model.ProxySnapshot) env.Btn {
	if !p.testingAll() {
		return env.Btn{Icon: "bolt", Label: i18n.T("全部测速"), Tip: p.e.KeyTip("R"), OnClick: p.testAll}
	}
	b := env.Btn{Icon: "bolt", Busy: true, Label: i18n.T("停止"), OnClick: p.cancelTests}
	if px.TestTotal > 0 {
		b.Label = i18n.Tf("停止 %d/%d", px.TestDone, px.TestTotal)
	}
	return b
}

// viewControl switches between the grid and the list.
func (p *Page) viewControl(c *ui.Context) {
	env.Segment(c.Key("view"), []string{i18n.T("网格"), i18n.T("列表")}, p.view, func(i int) {
		p.view = i
		p.persist()
		c.Invalidate() // the control is drawn already
	}).Label(i18n.T("视图"))
}

// sortButton shows the nodes' order and opens the menu that changes it.
func (p *Page) sortButton(c *ui.Context) {
	name := sortNames()[p.sort]
	b := env.Button(c.Key("sort"), env.Btn{Kind: env.Secondary, Chevron: true, Label: name}).Label(i18n.T("排序")).Value(name)
	env.Menu(c, b, p.sortMenu, env.MenuOptions{End: true})
}

// directBanner tells that the direct mode uses none of the nodes, shown while
// direct.
func (p *Page) directBanner(c *ui.Context, direct bool, place env.BannerPlace) {
	env.BannerSlot(c, direct, place, "warn", i18n.T("直连模式下节点选择不生效。"), func() {
		if env.Button(c, env.Btn{Kind: env.Secondary, Label: i18n.T("切换到规则模式")}).Clicked() {
			p.e.Try(i18n.T("模式切换没有完成"), func() error { return p.e.API.SetMode(model.ModeRule) }, nil)
		}
	})
}

// chainBanner tells that some of the chains do not work, and why the first does
// not; the list of them, which its button opens, says which.
func (p *Page) chainBanner(c *ui.Context, st model.Status, place env.BannerPlace) {
	why, _, _ := strings.Cut(st.ChainsBroken, "\n")
	env.NoteBannerSlot(c, st.HasSubscriptions && why != "", place, "warn", i18n.T("有链路用不了"), why, func() {
		if env.Button(c, env.Btn{Kind: env.Secondary, Label: i18n.T("查看")}).Clicked() {
			p.openChains()
		}
	})
}

// noGroups is the page when no group shows: nothing matches the search, or
// the configuration has none.
func (p *Page) noGroups(c *ui.Context) {
	if p.query != "" {
		p.e.Kit.Empty(c, "search", i18n.Tf("没有匹配“%s”的节点", p.query), "", nil)
	} else {
		p.e.Kit.Empty(c, "proxies", i18n.T("没有代理组"), "", nil)
	}
}

// loadProxies reads the proxy snapshot and derived metadata when stale,
// caching them across frames until TopicProxies fires or Hidden clears them.
func (p *Page) loadProxies() model.ProxySnapshot {
	here := p.testsHere() // before the snapshot is read: see testOver
	stale := p.pxStale == nil || p.pxStale.Take()
	if !p.pxOK || stale {
		p.px = p.e.API.Proxies()
		p.pxOK = true
		p.pxGen++
		p.groupNameSet = groupNames(p.px)
		p.visGroupsOK = false
		p.visGroups = nil
		clear(p.filterCache)
		clear(p.tallies)
		p.pruneIcons(p.px)
	}
	// A single node's test, as the tray's, is no 全部测速 to stop.
	p.elsewhere = !here && p.px.TestTotal > 1
	return p.px
}

// loadLists reads the chains and the manual nodes when stale, and which of
// them are being deleted. It returns the manual nodes that stay.
//
// What is being deleted stays out until its deletion is over: the service
// takes it out of its lists first, and out of the snapshot only once the core
// has reloaded, so p.leaving remembers it. Then both are read again at once,
// as the topics that tell of the change may come later; call it before
// loadProxies.
func (p *Page) loadLists() []model.ManualNode {
	for key := range p.leaving {
		if !p.e.Undoing(key) {
			delete(p.leaving, key)
			p.listsLoaded, p.pxOK = false, false
		}
	}
	p.unreadable = p.e.API.Unreadable()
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
	for _, mn := range p.manualNodes {
		if key := manualUndoKey(mn.ID); p.e.Undoing(key) {
			p.leaving[key] = mn.Name
		}
	}
	for _, ch := range p.chainList {
		if key := chainUndoKey(ch.ID); p.e.Undoing(key) {
			p.leaving[key] = ch.Name
		}
	}
	gone := make(map[string]bool, len(p.leaving))
	for _, name := range p.leaving {
		gone[name] = true
	}
	if !maps.Equal(gone, p.gone) {
		p.gone = gone
		p.goneGen++
	}
	return slices.DeleteFunc(slices.Clone(p.manualNodes), func(mn model.ManualNode) bool { return gone[mn.Name] })
}

// noSubscriptions is the page without a subscription.
func (p *Page) noSubscriptions(c *ui.Context) {
	p.e.Kit.Empty(c, "proxies", i18n.T("还没有订阅"), "", func() {
		if env.Button(c, env.Btn{Label: i18n.T("导入订阅")}).Clicked() {
			p.e.Navigate(env.Subs, "import-url")
		}
		env.Menu(c, env.Button(c, env.Btn{Kind: env.Secondary, Label: i18n.T("手动添加节点")}),
			func(m *ui.Menu) { p.addNodeMenu(c, m) })
	})
}

// coreStopped is the page while the core does not run.
func (p *Page) coreStopped(c *ui.Context, st model.Status) {
	p.e.Kit.Empty(c, "power", i18n.T("内核未启动"), "", func() {
		if st.Core == model.CoreStarting {
			env.Spinner(c, env.Sizes(c).Icon, i18n.T("启动中"))
			return
		}
		if env.Button(c, env.Btn{Kind: env.Secondary, Label: i18n.T("启动内核")}).Clicked() {
			p.e.Try(i18n.T("内核没有启动"), func() error { return p.e.StartCore(nil) }, nil)
		}
	})
}

// sortNames are the sort orders' names, by sort constant.
func sortNames() [3]string {
	return [3]string{sortDefault: i18n.T("按配置顺序"), sortDelay: i18n.T("按延迟"), sortName: i18n.T("按名称")}
}

// sortMenu is the 排序 menu's items: the order and hiding timeouts.
func (p *Page) sortMenu(m *ui.Menu) {
	for i, name := range sortNames() {
		if env.Item(m, name).Radio(p.sort == i).Chosen() && p.sort != i {
			p.sort = i
			p.persist()
		}
	}
	m.Separator()
	if env.Item(m, i18n.T("隐藏超时节点")).Checked(p.hideTimeout).Chosen() {
		p.hideTimeout = !p.hideTimeout
		p.persist()
	}
}

// stoppedManualSection lists the manual nodes while the core, which tells the
// groups, does not run: they can still be edited and deleted.
func (p *Page) stoppedManualSection(c *ui.Context, nodes []model.ManualNode) {
	if len(nodes) == 0 {
		return
	}
	k, s := env.Tokens(c), env.Sizes(c)
	phone := env.FormOf(c) == env.FormPhone
	ui.Column(c.Key("manual")).Shrink(0).Padding(0, s.PagePad, 24, s.PagePad).Gap(8).Children(func() {
		env.Text(c, env.TextSection, i18n.T("手动节点")).PaddingX(4).Role(ui.RoleHeading).Level(2)
		env.Card(c).Children(func() {
			for i, node := range nodes {
				if i > 0 {
					ui.Box(c).Height(1).Background(k.Hair).MarginX(s.CardPad)
				}
				menu := func(m *ui.Menu) { p.manualNodeMenu(m, node) }
				row := ui.Row(c.Key("manual:"+node.ID)).MinHeight(s.TableRow).Padding(4, 8, 4, s.CardPad).Gap(10).AlignItems(ui.Center)
				env.ContextMenu(c, row, menu).Children(func() {
					at, _ := geo.FromName(node.Name)
					if !phone {
						ui.Row(c).Shrink(0).IgnoreInput(true).Children(func() { env.FlagTile(c, cmp.Or(at.Country, "–")) })
					}
					about := func() {
						env.OneLine(c, env.Text(c, env.TextCaption, protoOptionForType(node.Type).label)).TextColor(k.Muted).Shrink(0)
						env.OneLine(c, env.Text(c, env.TextCaption, node.Server+":"+strconv.Itoa(node.Port))).TextColor(k.Muted).Shrink(1)
					}
					name := func() {
						if phone && at.Country != "" && env.HasFlag(at.Country) {
							ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Children(func() {
								env.FlagIcon(c, at.Country, 16)
								env.NodeName(c, env.Text(c, env.TextBodyStrong, node.Name)).Shrink(1)
							})
							return
						}
						env.NodeName(c, env.Text(c, env.TextBodyStrong, node.Name)).Shrink(1)
					}
					if p.unreadable.NodeLocked(node.ID) {
						ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(2).Children(func() {
							name()
							lockedText(c)
						})
						label, act := p.lockedAct(node.ID)
						env.Button(c.Key("locked"), env.Btn{Kind: env.Secondary, OnCard: true, Label: label, OnClick: act}).Shrink(0).Description(node.Name)
					} else if phone {
						ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(2).Children(func() {
							name()
							ui.Row(c).Gap(8).AlignItems(ui.Center).Children(about)
						})
					} else {
						name()
						about()
						ui.Spacer(c)
					}
					env.Menu(c, env.Button(c, env.Btn{Kind: env.Plain, Icon: "more", IconOnly: true, Label: i18n.Tf("更多 %s", node.Name)}),
						menu, env.MenuOptions{End: true})
				})
			}
		})
	})
}

// manualNodeMenu adds the items for a node of the user's own.
func (p *Page) manualNodeMenu(m *ui.Menu, mn model.ManualNode) {
	if env.Item(m, i18n.T("编辑…")).Chosen() {
		p.editManualNode(mn.ID)
	}
	if env.DeleteItem(m, i18n.T("删除")).Chosen() {
		p.deleteManualNode(mn.ID, mn.Name)
	}
}

// groupState 返回代理组当前的生效节点与固定节点，合并乐观 pending 状态。
// 正在删除（含等待撤销）的节点不再显示，按没有处理。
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
	if p.gone[now] {
		now = ""
	}
	if p.gone[fixed] {
		fixed = ""
	}
	return now, fixed
}

// pick selects a node: optimistic until the core confirms.
func (p *Page) pick(group, name string) {
	env.Haptic(env.HapticSelect)
	p.mu.Lock()
	p.pending[group] = name
	p.mu.Unlock()
	p.e.Try(i18n.T("节点没有切换"), func() error {
		err := p.e.API.SelectProxy(group, name)
		p.mu.Lock()
		delete(p.pending, group)
		p.mu.Unlock()
		return err
	}, nil)
}

// fix 强制固定非 selector 分组使用指定节点（乐观更新直到内核确认）。
func (p *Page) fix(group, name string) {
	env.Haptic(env.HapticSelect)
	p.mu.Lock()
	p.pending[group] = name
	p.pendingFixed[group] = name
	p.mu.Unlock()
	p.e.Try(i18n.T("节点没有固定"), func() error {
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
	}, nil)
}

// unfix 取消非 selector 分组的固定节点，恢复自动选择。
func (p *Page) unfix(group string) {
	env.Haptic(env.HapticSelect)
	p.mu.Lock()
	// 同步清除未返回的乐观切换节点，避免取消固定后界面仍短暂卡在刚点选的节点上。
	delete(p.pending, group)
	p.pendingFixed[group] = ""
	p.mu.Unlock()
	p.e.Try(i18n.T("没能取消固定"), func() error {
		err := p.e.API.UnfixProxy(group)
		p.mu.Lock()
		if pf, ok := p.pendingFixed[group]; ok && pf == "" {
			delete(p.pendingFixed, group)
		}
		p.mu.Unlock()
		return err
	}, nil)
}

// testAll tests every group's nodes, unless that goes on already.
func (p *Page) testAll() {
	if !p.testingAll() {
		p.test(allGroups, p.e.API.TestAllDelays)
	}
}

// testGroup tests the nodes of group name.
func (p *Page) testGroup(name string) {
	p.test(name, func() error { return p.e.API.TestGroupDelay(name) })
}

// test runs job, the test of a group or of allGroups; the result shows beside
// the group's name once it is over, stopped or not.
func (p *Page) test(what string, job func() error) {
	p.mu.Lock()
	if p.testing[what] {
		p.mu.Unlock()
		return
	}
	p.testing[what] = true
	delete(p.tested, what)
	p.mu.Unlock()
	failed := i18n.T("测速没有完成")
	if what != allGroups {
		failed = testFailed(what)
	}
	p.e.Try(failed, func() error {
		err := job()
		if errors.Is(err, app.ErrDelayTestsCancelled) {
			err = nil // the results that came show
		}
		p.testOver(func() {
			delete(p.testing, what)
			p.tested[what] = err == nil
		})
		return err
	}, nil)
}

// testFailed is the title when the delay of name, a node or a group, was not
// measured.
func testFailed(name string) string { return i18n.Tf("「%s」测速没有完成", name) }

// testNode tests one node; for a member that is a group, its nodes.
func (p *Page) testNode(name string) {
	p.mu.Lock()
	p.nodeTests++
	p.mu.Unlock()
	p.e.Try(testFailed(name), func() error {
		err := p.e.API.TestProxyDelay(name)
		p.testOver(func() { p.nodeTests-- })
		return err
	}, nil)
}

// testOver has fn note that a test started here is over. The snapshot is read
// again: the one shown may still count that test, which would then pass for
// one started elsewhere.
func (p *Page) testOver(fn func()) {
	if p.pxStale != nil {
		p.pxStale.Mark()
	}
	p.mu.Lock()
	fn()
	p.mu.Unlock()
}

// testsHere reports whether any test that was started on this page goes on.
func (p *Page) testsHere() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.testing) > 0 || p.nodeTests > 0
}

// testingAll reports whether 全部测速 goes on, or a test started elsewhere, as
// on 概览, in ⌘K or in the tray: which of them it is, the snapshot does not
// tell.
func (p *Page) testingAll() bool { return p.elsewhere || p.testingHere(allGroups) }

// cancelTests ends the tests under way. The results that came stay, and the
// other nodes keep the delay they had.
func (p *Page) cancelTests() { p.e.Try(i18n.T("测速没有停止"), p.e.API.CancelDelayTests, nil) }

// testingHere reports whether the test of what, a group or allGroups, was
// started on this page and goes on.
func (p *Page) testingHere(what string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.testing[what]
}

// testedHere reports whether group was tested on this page.
func (p *Page) testedHere(group string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.tested[group] || p.tested[allGroups]
}

// Topics are the service topics this page's view reads; the shell
// rebuilds it only for these (and its own).
func (p *Page) Topics() []app.Topic {
	return []app.Topic{app.TopicStatus, app.TopicProxies, app.TopicPerms}
}
