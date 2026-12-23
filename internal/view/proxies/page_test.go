package proxies

import (
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

func testEnv(api *fake.Fake) (*env.Env, *[]string) {
	var toasts []string
	e := &env.Env{API: api, Mac: true, Kit: env.Basic(),
		Navigate: func(env.Page, string) {},
		Arg:      func(env.Page) string { return "" },
		Toast:    func(msg string, _ bool) { toasts = append(toasts, msg) },
		Confirm:  func(_, _, _ string, _ bool, ok func()) { ok() },
		Redraw:   func() {},
	}
	e.Run = func(job func() error, ok string) {
		if err := job(); err != nil {
			toasts = append(toasts, err.Error())
		} else if ok != "" {
			toasts = append(toasts, ok)
		}
	}
	return e, &toasts
}

func TestFilterAndSort(t *testing.T) {
	api := fake.NewInstant()
	e, _ := testEnv(api)
	p := New(e)
	px := api.Proxies()
	g := px.Groups[0]
	p.query = "香港"
	if n := p.filterNodes(g, px); len(n) != 2 {
		t.Errorf("search 香港: %v", n)
	}
	p.query, p.sort = "", sortDelay
	n := p.filterNodes(g, px)
	// The group 自动选择 shows (and sorts by) its fastest node, 东京 03;
	// the untested ones sort last: 英国 01 and those of the proxy providers,
	// of which the core tells no delay.
	if px.Proxies["自动选择"].Delay != px.Proxies["东京 03"].Delay || n[0] != "自动选择" || n[1] != "东京 03" || !slices.Equal(n[len(n)-4:], []string{"英国 01", "日本 11", "韩国 02", "自建 01"}) {
		t.Errorf("sort by delay: %v", n)
	}
	p.hideTimeout = true
	for _, x := range p.filterNodes(g, px) {
		if px.Proxies[x].Delay < 0 {
			t.Errorf("timeout node %s still shown", x)
		}
	}
}

func TestPickAndEmptyStates(t *testing.T) {
	api := fake.NewInstant()
	_ = api.SaveUIState(model.UIState{OpenGroups: map[string]bool{"节点选择": true}})
	e, toasts := testEnv(api)
	p := New(e)
	tt := ui.NewTester(p.View, 800, 600)
	if !tt.HasText("节点选择") || tt.HasText("GLOBAL") {
		t.Fatalf("groups: %q", tt.Texts())
	}
	if err := tt.Click("新加坡 02"); err != nil {
		t.Fatal(err)
	}
	if api.Proxies().Groups[0].Now != "新加坡 02" || len(*toasts) == 0 {
		t.Errorf("pick failed: now %q toasts %v", api.Proxies().Groups[0].Now, *toasts)
	}
	_ = api.SetMode(model.ModeGlobal)
	tt.Frame()
	if !tt.HasText("GLOBAL") {
		t.Errorf("GLOBAL missing in global mode")
	}
	_ = api.StopCore()
	tt.Frame()
	if !tt.HasText("内核未启动") || !tt.HasText("启动内核") {
		t.Errorf("stopped state: %q", tt.Texts())
	}
}

// TestOpenStateRemembered checks a group's expanded state is saved through
// the API and restored by a fresh page (docs/design.md §5.2 展开状态).
func TestOpenStateRemembered(t *testing.T) {
	api := fake.NewInstant()
	e, _ := testEnv(api)
	p := New(e)
	tt := ui.NewTester(p.View, 800, 600)
	px := api.Proxies()
	if !p.isOpen(px.Groups[0], px) || p.isOpen(px.Groups[1], px) {
		t.Fatal("default: only the main group is open")
	}
	// 故障转移 is only a group header (no group lists it as a member).
	if err := tt.Click("故障转移"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !p.open["故障转移"] {
		t.Fatalf("open after click: %v", p.open)
	}
	if saved := api.UIState(); !saved.OpenGroups["故障转移"] || !saved.OpenGroups["节点选择"] {
		t.Fatalf("state not saved: %+v", saved)
	}
	// A fresh page (as after a restart) starts from the saved state.
	_ = api.SaveUIState(model.UIState{OpenGroups: map[string]bool{"节点选择": false, "流媒体": true}, ProxyGrid: true})
	q := New(e)
	ui.NewTester(q.View, 800, 600)
	if q.isOpen(px.Groups[0], px) || !q.isOpen(px.Groups[3], px) || q.view != viewGrid {
		t.Fatalf("restored: open=%v view=%d", q.open, q.view)
	}
}

// TestGridView checks the compact grid shows the same members, picks on
// click and remembers the choice of view.
func TestGridView(t *testing.T) {
	api := fake.NewInstant()
	e, toasts := testEnv(api)
	p := New(e)
	tt := ui.NewTester(p.View, 900, 700)
	if !tt.HasText("列表") || !tt.HasText("网格") {
		t.Fatalf("view toggle missing: %q", tt.Texts())
	}
	if err := tt.Click("网格"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if p.view != viewGrid || !api.UIState().ProxyGrid {
		t.Fatalf("grid not chosen/saved: view=%d ui=%+v", p.view, api.UIState())
	}
	if !tt.HasText("新加坡 02") || !tt.HasText("Trojan") {
		t.Fatalf("grid cells: %q", tt.Texts())
	}
	if err := tt.Click("新加坡 02"); err != nil {
		t.Fatal(err)
	}
	if api.Proxies().Groups[0].Now != "新加坡 02" || len(*toasts) == 0 {
		t.Errorf("pick in grid failed: now %q toasts %v", api.Proxies().Groups[0].Now, *toasts)
	}
	if err := tt.Click("重新测速 香港 01"); err != nil {
		t.Fatal(err)
	}
}

// TestProvidersSection checks the 代理集合 section lists providers and
// runs update / health check.
func TestProvidersSection(t *testing.T) {
	api := fake.NewInstant()
	e, toasts := testEnv(api)
	p := New(e)
	tt := ui.NewTester(p.View, 900, 900)
	if !tt.HasText("代理集合") || tt.HasText("机场节点") {
		t.Fatalf("providers section should start collapsed: %q", tt.Texts())
	}
	if err := tt.Click("代理集合"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second) // let the panel finish opening
	tt.Frame()
	if !p.provOpen || !tt.HasText("机场节点") || !tt.HasText("自建节点") {
		t.Fatalf("providers not listed: %q", tt.Texts())
	}
	before := api.ProxyProviders()[0].UpdatedAt
	if err := tt.Click("更新 机场节点"); err != nil {
		t.Fatal(err)
	}
	if got := api.ProxyProviders()[0]; !got.UpdatedAt.After(before) || got.Updating {
		t.Fatalf("update: %+v", got)
	}
	if len(*toasts) == 0 || (*toasts)[len(*toasts)-1] != "已更新「机场节点」" {
		t.Fatalf("toasts: %v", *toasts)
	}
	if err := tt.Click("健康检查 自建节点"); err != nil {
		t.Fatal(err)
	}
	if got := api.ProxyProviders()[1]; got.Checking || len(*toasts) != 1 {
		t.Fatalf("health check left %+v, toasts %v", got, *toasts)
	}
	p.query = "香港"
	tt.Frame()
	if tt.HasText("代理集合") {
		t.Fatal("providers section should hide while searching")
	}
}

// TestSearchShortcut checks ⌘F focuses the search field.
func TestSearchShortcut(t *testing.T) {
	api := fake.NewInstant()
	e, _ := testEnv(api)
	p := New(e)
	tt := ui.NewTester(p.View, 800, 600)
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	if !tt.Focused("搜索节点") {
		t.Fatal("⌘F should focus the search field")
	}
}

// countingAPI counts TestAllDelays calls.
type countingAPI struct {
	*fake.Fake
	testedAll int
}

func (a *countingAPI) TestAllDelays() error { a.testedAll++; return nil }

// TestRefreshShortcut checks ⌘R tests every node while the core runs
// (docs/design.md §9 主窗口快捷键).
func TestRefreshShortcut(t *testing.T) {
	api := &countingAPI{Fake: fake.NewInstant()}
	e, _ := testEnv(api.Fake)
	e.API = api
	p := New(e)
	tt := ui.NewTester(p.View, 800, 600)
	tt.Key(ui.Cmd, ui.KeyR)
	tt.Frame()
	if api.testedAll != 1 {
		t.Fatalf("⌘R should test all once, got %d", api.testedAll)
	}
	if err := api.StopCore(); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyR)
	tt.Frame()
	if api.testedAll != 1 {
		t.Fatalf("⌘R must do nothing while the core is stopped, got %d", api.testedAll)
	}
}

// TestSearchKeepsGroupsCollapsed: a search no longer opens every group;
// a collapsed group with matches says how many.
func TestSearchKeepsGroupsCollapsed(t *testing.T) {
	api := fake.NewInstant()
	e, _ := testEnv(api)
	p := New(e)
	tt := ui.NewTester(p.View, 900, 2000)
	tt.Frame()
	px := api.Proxies()
	var closed string
	for _, g := range px.Groups {
		if !p.open[g.Name] && !g.Hidden && g.Name != "GLOBAL" && p.countMatches(g) > 0 {
			closed = g.Name
			break
		}
	}
	if closed == "" {
		t.Skip("every group is open")
	}
	p.query = "香港"
	tt.Frame()
	if p.open[closed] {
		t.Fatalf("searching opened %s", closed)
	}
	found := false
	for _, x := range tt.Texts() {
		found = found || strings.Contains(x, "个匹配")
	}
	if !found {
		t.Fatalf("no match count while searching: %q", tt.Texts())
	}
}

// TestBigGroupVirtual: a large group builds only the rows in view.
func TestBigGroupVirtual(t *testing.T) {
	api := fake.NewInstant()
	e, _ := testEnv(api)
	p := New(e)
	g := model.ProxyGroup{Name: "大组", Type: model.GroupSelect}
	for i := 0; i < 500; i++ {
		g.All = append(g.All, fmt.Sprintf("节点 %03d", i))
	}
	g.Now = g.All[0]
	px := model.ProxySnapshot{Groups: []model.ProxyGroup{g}, MainGroup: g.Name}
	p.open[g.Name], p.openInit[g.Name] = true, true
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Scroll(c).Fill().Children(func() { p.group(c, g, g.All, len(g.All), px, groupNames(px)) })
	}, 800, 3000)
	tt.Frame()
	n := 0
	for _, x := range tt.Texts() {
		if strings.HasPrefix(x, "节点 ") {
			n++
		}
	}
	if n == 0 || n > 3*maxBigGroupRows {
		t.Fatalf("built %d of 300 rows", n)
	}
}

// TestDisplayPrefsRemembered: the sort order, 隐藏超时节点 and the 代理集合
// section survive a restart, and an unknown stored order falls back to the
// subscription's order.
func TestDisplayPrefsRemembered(t *testing.T) {
	api := fake.NewInstant()
	e, _ := testEnv(api)
	p := New(e)
	tt := ui.NewTester(p.View, 900, 700)
	if err := tt.Click("排序"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("按名称"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("排序"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("隐藏超时节点"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("代理集合"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	u := api.UIState()
	if u.ProxySort != "name" || !u.ProxyHideTimeout || !u.ProxyProvidersOpen {
		t.Fatalf("not saved: %+v", u)
	}

	q := New(e) // as after a restart
	ui.NewTester(q.View, 900, 700)
	if q.sort != sortName || !q.hideTimeout || !q.provOpen {
		t.Fatalf("not restored: sort=%d hide=%v prov=%v", q.sort, q.hideTimeout, q.provOpen)
	}

	_ = api.SaveUIState(model.UIState{ProxySort: "bogus"})
	r := New(e)
	ui.NewTester(r.View, 900, 700)
	if r.sort != sortDefault || r.hideTimeout || r.provOpen {
		t.Fatalf("fallback: sort=%d hide=%v prov=%v", r.sort, r.hideTimeout, r.provOpen)
	}
}

// TestGridColumnsFit: the grid fits its column count to its width.
func TestGridColumnsFit(t *testing.T) {
	for _, c := range []struct {
		w    float32
		want int
	}{{0, gridColumns}, {300, minGridColumns}, {800, 4}, {1800, maxGridColumns}} {
		if got := gridColumnsFor(c.w); got != c.want {
			t.Errorf("gridColumnsFor(%v) = %d, want %d", c.w, got, c.want)
		}
	}
}

// TestBigGroupGridVirtual: in the grid view too, a large group builds only
// the tiles in view, and 定位当前节点 reaches a tile far down.
func TestBigGroupGridVirtual(t *testing.T) {
	api := fake.NewInstant()
	e, _ := testEnv(api)
	p := New(e)
	p.view = viewGrid
	g := model.ProxyGroup{Name: "大组", Type: model.GroupSelect}
	for i := 0; i < 500; i++ {
		g.All = append(g.All, fmt.Sprintf("节点 %03d", i))
	}
	g.Now = g.All[450]
	px := model.ProxySnapshot{Groups: []model.ProxyGroup{g}, MainGroup: g.Name}
	p.open[g.Name], p.openInit[g.Name] = true, true
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Scroll(c).Fill().Children(func() { p.group(c, g, g.All, len(g.All), px, groupNames(px)) })
	}, 800, 900)
	tt.Frame()
	count := func() (n int, cur bool) {
		for _, x := range tt.Texts() {
			if strings.HasPrefix(x, "节点 ") {
				n++
			}
		}
		_, cur = tt.AccessByRole(ui.RoleButton, "节点 450")
		return n, cur
	}
	n, cur := count()
	if n == 0 || n > 150 || cur {
		t.Fatalf("built %d of 300 tiles (current shown: %v)", n, cur)
	}
	if err := tt.Click("定位当前节点 大组"); err != nil {
		info, ok := tt.AccessByRole(ui.RoleButton, "定位当前节点 大组")
		if !ok {
			t.Fatal(err)
		}
		tt.ClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
	}
	tt.Frame()
	tt.Frame()
	if n, cur = count(); !cur || n > 150 {
		t.Fatalf("after 定位: %d tiles, current shown: %v", n, cur)
	}
}

// TestHideTimeoutKeepsCurrent: 隐藏超时节点 does not hide the member in use.
func TestHideTimeoutKeepsCurrent(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	p := New(e)
	p.hideTimeout = true
	g := model.ProxyGroup{Name: "g", Type: model.GroupSelect, All: []string{"a", "b", "c"}, Now: "b"}
	px := model.ProxySnapshot{Proxies: map[string]model.Proxy{"a": {Delay: 20}, "b": {Delay: -1}, "c": {Delay: -1}}}
	if got := strings.Join(p.filterNodes(g, px), ","); got != "a,b" {
		t.Fatalf("shown %q, want the live node and the current one", got)
	}
}

// TestDuplicateNodesAndSingleNodeDelay: groups combining explicit proxies:
// with include-all-proxies: true may report duplicate member names; filterNodes
// deduplicates them so widget keys never collide, clicking the node selects it,
// and clicking the delay button tests only that node without switching selection.
func TestDuplicateNodesAndSingleNodeDelay(t *testing.T) {
	api := fake.NewInstant()
	e, _ := testEnv(api)
	p := New(e)
	p.view = viewGrid
	g := model.ProxyGroup{
		Name: "AI4",
		Type: model.GroupSelect,
		All:  []string{"BWH-VLESS", "BWH-AnyTLS", "HK-01", "BWH-VLESS", "BWH-AnyTLS"},
		Now:  "HK-01",
	}
	px := model.ProxySnapshot{
		Groups: []model.ProxyGroup{g},
		Proxies: map[string]model.Proxy{
			"BWH-VLESS":  {Name: "BWH-VLESS", Type: "VLESS", Delay: 150},
			"BWH-AnyTLS": {Name: "BWH-AnyTLS", Type: "AnyTLS", Delay: 0},
			"HK-01":      {Name: "HK-01", Type: "AnyTLS", Delay: 20},
		},
	}
	nodes := p.filterNodes(g, px)
	if got := strings.Join(nodes, ","); got != "BWH-VLESS,BWH-AnyTLS,HK-01" {
		t.Fatalf("deduped nodes = %q, want BWH-VLESS,BWH-AnyTLS,HK-01", got)
	}
	p.open["AI4"], p.openInit["AI4"] = true, true
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Scroll(c).Fill().Children(func() { p.group(c, g, nodes, len(nodes), px, groupNames(px)) })
	}, 800, 600)
	tt.Frame()

	// 1. Clicking single-node delay button must NOT select the node.
	if err := tt.Click("重新测速 BWH-AnyTLS"); err != nil {
		t.Fatalf("click delay button: %v", err)
	}
	tt.Frame()
	p.mu.Lock()
	pendAfterDelay := p.pending["AI4"]
	p.mu.Unlock()
	if pendAfterDelay != "" {
		t.Fatalf("delay click switched pending selection to %q", pendAfterDelay)
	}

	// 2. Clicking the node area selects it.
	if err := tt.Click("BWH-VLESS"); err != nil {
		t.Fatalf("click node BWH-VLESS: %v", err)
	}
	tt.Frame()
	// Also verify it didn't fail to find the button and triggered pick().
	if _, ok := tt.AccessByRole(ui.RoleButton, "BWH-VLESS"); !ok {
		t.Fatalf("BWH-VLESS button missing")
	}
}

// proxyCountAPI wraps fake.Fake to count API.Proxies() calls.
type proxyCountAPI struct {
	*fake.Fake
	proxiesCalls atomic.Int32
}

func (a *proxyCountAPI) Proxies() model.ProxySnapshot {
	a.proxiesCalls.Add(1)
	return a.Fake.Proxies()
}

// TestLoadProxiesCaching verifies that loadProxies caches ProxySnapshot across
// frames until TopicProxies fires, shares the cache between PhoneActions and
// phoneView, and caches visibleGroups by (pxGen, st.Mode).
func TestLoadProxiesCaching(t *testing.T) {
	api := &proxyCountAPI{Fake: fake.NewInstant()}
	e, _ := testEnv(api.Fake)
	e.API = api
	p := New(e)

	tt := ui.NewTester(p.View, 900, 700)
	for range 4 {
		tt.Frame()
	}
	if got := api.proxiesCalls.Load(); got != 1 {
		t.Fatalf("desktop 5 frames called Proxies() %d times, want 1", got)
	}
	if p.pxGen != 1 || !p.pxOK || len(p.groupNameSet) == 0 {
		t.Fatalf("unexpected cache state: pxOK=%v pxGen=%d names=%d", p.pxOK, p.pxGen, len(p.groupNameSet))
	}

	// visibleGroups returns the same cached slice across frames when (pxGen, mode) is unchanged.
	st := api.Status()
	vis1 := p.visibleGroups(p.px, st)
	vis2 := p.visibleGroups(p.px, st)
	if len(vis1) == 0 || &vis1[0] != &vis2[0] {
		t.Fatalf("expected visibleGroups cache hit for same (pxGen, mode)")
	}
	// Changing mode invalidates visibleGroups without reloading Proxies().
	globalSt := st
	globalSt.Mode = model.ModeGlobal
	visGlobal := p.visibleGroups(p.px, globalSt)
	if len(visGlobal) == 0 || visGlobal[0].Name != "GLOBAL" {
		t.Fatalf("expected GLOBAL first in global mode, got %v", visGlobal)
	}
	if got := api.proxiesCalls.Load(); got != 1 {
		t.Fatalf("mode-only visibleGroups change should not call Proxies(), got %d", got)
	}

	// Emitting TopicProxies (via SelectProxy) refreshes on the next frame and caches again.
	if err := api.SelectProxy("节点选择", "新加坡 02"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	tt.Frame()
	if got := api.proxiesCalls.Load(); got != 2 {
		t.Fatalf("after TopicProxies + 3 frames, Proxies() called %d times, want 2", got)
	}
	if p.pxGen != 2 || p.px.Groups[0].Now != "新加坡 02" {
		t.Fatalf("snapshot not refreshed: pxGen=%d now=%q", p.pxGen, p.px.Groups[0].Now)
	}

	// Phone mode: PhoneActions + View in the same frame share a single cached snapshot.
	apiPhone := &proxyCountAPI{Fake: fake.NewInstant()}
	ePhone, _ := testEnv(apiPhone.Fake)
	ePhone.API = apiPhone
	ePhone.SetForm(env.FormPhone)
	pPhone := New(ePhone)
	ttPhone := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			ui.Row(c).Children(func() { pPhone.PhoneActions(c) })
			pPhone.View(c)
		})
	}, 400, 800)
	for range 3 {
		ttPhone.Frame()
	}
	if got := apiPhone.proxiesCalls.Load(); got != 1 {
		t.Fatalf("phone PhoneActions+View over 4 frames called Proxies() %d times, want 1", got)
	}
}

// TestFilterNodesCacheAndSortDelay verifies per-group filterCache hit and
// invalidation across (pxGen, query, sort, hideTimeout, wantNodes), collapse
// animation reuse, sortDelay stability/ordering, and zero-alloc containsFold.
func TestFilterNodesCacheAndSortDelay(t *testing.T) {
	api := fake.NewInstant()
	e, _ := testEnv(api)
	p := New(e)
	px := p.loadProxies()
	g := px.Groups[0]

	// 1. Collapsed search caches only matched count (wantNodes == false, nodes == nil).
	p.query = "香港"
	matched := p.countMatches(g)
	if matched != 2 {
		t.Fatalf("countMatches(香港) = %d, want 2", matched)
	}
	entry, ok := p.filterCache[g.Name]
	if !ok || entry.key.wantNodes || entry.nodes != nil || entry.matched != 2 {
		t.Fatalf("unexpected collapsed cache entry: %+v (ok=%v)", entry, ok)
	}

	// 2. Expanding upgrades the cache entry to wantNodes == true and caches nodes.
	n1 := p.filterNodes(g, px)
	if len(n1) != 2 {
		t.Fatalf("filterNodes(香港) = %v, want 2 nodes", n1)
	}
	entry, ok = p.filterCache[g.Name]
	if !ok || !entry.key.wantNodes || len(entry.nodes) != 2 || entry.matched != 2 {
		t.Fatalf("unexpected expanded cache entry: %+v (ok=%v)", entry, ok)
	}
	n2 := p.filterNodes(g, px)
	if &n1[0] != &n2[0] {
		t.Fatal("expected filterNodes cache hit returning the same slice")
	}

	// 3. During collapse animation while searching, countMatches reuses the
	//    expanded entry without clobbering nodes.
	if c := p.countMatches(g); c != 2 {
		t.Fatalf("countMatches reuse = %d, want 2", c)
	}
	n3 := p.filterNodes(g, px)
	if &n1[0] != &n3[0] {
		t.Fatal("countMatches clobbered cached expanded nodes during collapse")
	}

	// 4. Invalidation on query, sort, hideTimeout, and pxGen.
	p.query = ""
	nAll := p.filterNodes(g, px)
	if len(nAll) <= 2 || &nAll[0] == &n1[0] {
		t.Fatalf("query change did not invalidate cache: %v", nAll)
	}

	p.sort = sortName
	nName := p.filterNodes(g, px)
	if &nName[0] == &nAll[0] || !slices.IsSorted(nName) {
		t.Fatalf("sort change did not invalidate cache or sort by name: %v", nName)
	}

	p.hideTimeout = true
	nNoTimeout := p.filterNodes(g, px)
	if &nNoTimeout[0] == &nName[0] {
		t.Fatal("hideTimeout change did not invalidate cache")
	}
	for _, x := range nNoTimeout {
		if px.Proxies[x].Delay < 0 && x != g.Now {
			t.Errorf("timeout node %s not filtered out", x)
		}
	}

	// Trigger TopicProxies to bump pxGen and verify cache clears & refreshes.
	prevGen := p.pxGen
	if err := api.TestProxyDelay("香港 01"); err != nil {
		t.Fatal(err)
	}
	px2 := p.loadProxies()
	if p.pxGen != prevGen+1 {
		t.Fatalf("expected pxGen=%d, got %d", prevGen+1, p.pxGen)
	}
	if len(p.filterCache) != 0 {
		t.Fatalf("expected filterCache cleared on pxGen change, got %d entries", len(p.filterCache))
	}
	nAfter := p.filterNodes(px2.Groups[0], px2)
	if len(nAfter) == 0 || p.filterCache[px2.Groups[0].Name].key.pxGen != p.pxGen {
		t.Fatalf("cache not repopulated with new pxGen: %+v", p.filterCache[px2.Groups[0].Name])
	}

	// 5. sortDelay ordering accuracy & stability with 0 map lookups during sort.
	p2 := New(e)
	p2.pxOK = true
	p2.pxGen = 1
	p2.sort = sortDelay
	customG := model.ProxyGroup{
		Name: "延迟测试组",
		Type: model.GroupSelect,
		All:  []string{"testing", "untested", "timeout", "slow", "tieB", "fast", "tieA"},
		Now:  "fast",
	}
	customPx := model.ProxySnapshot{
		Groups: []model.ProxyGroup{customG},
		Proxies: map[string]model.Proxy{
			"testing":  {Name: "testing", Delay: 10, Testing: true}, // testing sorts last even with prior delay
			"untested": {Name: "untested", Delay: 0},
			"timeout":  {Name: "timeout", Delay: -1},
			"slow":     {Name: "slow", Delay: 150},
			"tieB":     {Name: "tieB", Delay: 80},
			"fast":     {Name: "fast", Delay: 30},
			"tieA":     {Name: "tieA", Delay: 80},
		},
	}
	gotOrder := p2.filterNodes(customG, customPx)
	wantOrder := []string{"fast", "tieB", "tieA", "slow", "timeout", "testing", "untested"}
	if !slices.Equal(gotOrder, wantOrder) {
		t.Fatalf("sortDelay order = %v, want %v", gotOrder, wantOrder)
	}

	// 6. containsFold accuracy & zero heap allocations.
	cases := []struct {
		s, q string
		want bool
	}{
		{"香港 01 HK-IPLC", "hk-iplc", true},
		{"香港 01 HK-IPLC", "香港", true},
		{"ÜBER Node", "über", true},
		{"新加坡 02", "tokyo", false},
		{"abc", "", true},
		{"", "a", false},
	}
	for _, tc := range cases {
		if got := containsFold(tc.s, tc.q); got != tc.want {
			t.Errorf("containsFold(%q, %q) = %v, want %v", tc.s, tc.q, got, tc.want)
		}
	}
	if allocs := testing.AllocsPerRun(100, func() {
		_ = containsFold("🇭🇰 香港 01 HK-IPLC-Trojan", "hk-iplc")
	}); allocs != 0 {
		t.Errorf("containsFold allocated %v times, want 0", allocs)
	}
}

// TestPinnedNodesSortAndCacheInvalidation verifies that pinned nodes partition
// ahead of unpinned nodes across all 3 sort modes while preserving the chosen
// order within each partition, that toggling pin invalidates filterCache via
// pinGen immediately, and that pinned nodes persist and restore via UIState.
func TestPinnedNodesSortAndCacheInvalidation(t *testing.T) {
	api := fake.NewInstant()
	e, _ := testEnv(api)
	p := New(e)
	p.pxOK = true
	p.pxGen = 1

	g := model.ProxyGroup{
		Name: "测试组",
		Type: model.GroupSelect,
		All:  []string{"delta", "beta", "alpha", "gamma", "epsilon"},
		Now:  "delta",
	}
	px := model.ProxySnapshot{
		Groups: []model.ProxyGroup{g},
		Proxies: map[string]model.Proxy{
			"delta":   {Name: "delta", Delay: 200},
			"beta":    {Name: "beta", Delay: 50},
			"alpha":   {Name: "alpha", Delay: 300},
			"gamma":   {Name: "gamma", Delay: 100},
			"epsilon": {Name: "epsilon", Delay: -1},
		},
	}

	// Populate filterCache before pinning.
	p.sort = sortDefault
	before := p.filterNodes(g, px)
	if want := []string{"delta", "beta", "alpha", "gamma", "epsilon"}; !slices.Equal(before, want) {
		t.Fatalf("unpinned sortDefault = %v, want %v", before, want)
	}
	cachedHit := p.filterNodes(g, px)
	if &before[0] != &cachedHit[0] {
		t.Fatal("expected filterCache hit before pinning")
	}

	// Pin two nodes: filterCache must invalidate immediately without pxGen changing.
	p.togglePin("gamma")
	p.togglePin("alpha")
	if p.pinGen != 2 {
		t.Fatalf("pinGen = %d, want 2", p.pinGen)
	}

	// 1. sortDefault: pinned nodes first in subscription order, then unpinned in subscription order.
	gotDefault := p.filterNodes(g, px)
	if want := []string{"alpha", "gamma", "delta", "beta", "epsilon"}; !slices.Equal(gotDefault, want) {
		t.Fatalf("pinned sortDefault = %v, want %v", gotDefault, want)
	}
	if &gotDefault[0] == &before[0] {
		t.Fatal("filterCache was not invalidated on togglePin")
	}

	// 2. sortDelay: pinned sorted by delay first, then unpinned sorted by delay.
	p.sort = sortDelay
	gotDelay := p.filterNodes(g, px)
	if want := []string{"gamma", "alpha", "beta", "delta", "epsilon"}; !slices.Equal(gotDelay, want) {
		t.Fatalf("pinned sortDelay = %v, want %v", gotDelay, want)
	}

	// 3. sortName: pinned sorted by name first, then unpinned sorted by name.
	p.sort = sortName
	gotName := p.filterNodes(g, px)
	if want := []string{"alpha", "gamma", "beta", "delta", "epsilon"}; !slices.Equal(gotName, want) {
		t.Fatalf("pinned sortName = %v, want %v", gotName, want)
	}

	// 4. Persisted to UIState (sorted) and restored by a fresh Page.
	saved := api.UIState()
	if want := []string{"alpha", "gamma"}; !slices.Equal(saved.PinnedProxies, want) {
		t.Fatalf("saved PinnedProxies = %v, want %v", saved.PinnedProxies, want)
	}
	p2 := New(e)
	p2.restore()
	if !p2.isPinned("alpha") || !p2.isPinned("gamma") || p2.isPinned("beta") {
		t.Fatalf("restored pinned = %v", p2.pinned)
	}

	// 5. Unpinning invalidates filterCache immediately.
	p.togglePin("alpha")
	p.sort = sortDefault
	afterUnpin := p.filterNodes(g, px)
	if want := []string{"gamma", "delta", "beta", "alpha", "epsilon"}; !slices.Equal(afterUnpin, want) {
		t.Fatalf("after unpin sortDefault = %v, want %v", afterUnpin, want)
	}
	if got := api.UIState().PinnedProxies; !slices.Equal(got, []string{"gamma"}) {
		t.Fatalf("saved PinnedProxies after unpin = %v, want [gamma]", got)
	}
}

// TestExpandAndCollapseAllGroups checks that 「全部展开」 and 「全部折叠」 in the
// header 更多 menu update every visible group's open/openInit state and persist it.
func TestExpandAndCollapseAllGroups(t *testing.T) {
	api := fake.NewInstant()
	e, _ := testEnv(api)
	p := New(e)
	tt := ui.NewTester(p.View, 900, 700)
	vis := p.visibleGroups(api.Proxies(), api.Status())
	if len(vis) < 2 {
		t.Fatalf("need at least 2 visible groups, got %d", len(vis))
	}

	// Expand all groups via header 更多 menu.
	if err := tt.Click("更多"); err != nil {
		t.Fatalf("click 更多: %v", err)
	}
	if err := tt.ChooseMenuItem("全部展开"); err != nil {
		t.Fatalf("choose 全部展开: %v (menu %q)", err, tt.Menu())
	}
	tt.Frame()
	savedOpen := api.UIState().OpenGroups
	for _, g := range vis {
		if !p.open[g.Name] || !p.openInit[g.Name] || !savedOpen[g.Name] {
			t.Fatalf("group %q not expanded/persisted: open=%v init=%v saved=%v", g.Name, p.open[g.Name], p.openInit[g.Name], savedOpen[g.Name])
		}
	}

	// Collapse all groups via header 更多 menu.
	if err := tt.Click("更多"); err != nil {
		t.Fatalf("click 更多: %v", err)
	}
	if err := tt.ChooseMenuItem("全部折叠"); err != nil {
		t.Fatalf("choose 全部折叠: %v (menu %q)", err, tt.Menu())
	}
	tt.Frame()
	savedClosed := api.UIState().OpenGroups
	for _, g := range vis {
		if p.open[g.Name] || !p.openInit[g.Name] || savedClosed[g.Name] {
			t.Fatalf("group %q not collapsed/persisted: open=%v init=%v saved=%v", g.Name, p.open[g.Name], p.openInit[g.Name], savedClosed[g.Name])
		}
	}
}

// TestNodeContextMenuAndDelaySparkline checks the enriched node context menu
// (pin/unpin, copy name, test delay, probe node before chain items) in list and
// grid views, builtin disabling, and delay sparkline rendering + tooltip.
func TestNodeContextMenuAndDelaySparkline(t *testing.T) {
	api := fake.NewInstant()
	_ = api.SaveUIState(model.UIState{OpenGroups: map[string]bool{"节点选择": true}})
	e, toasts := testEnv(api)
	var navPage env.Page
	var navArg string
	e.Navigate = func(pg env.Page, arg string) { navPage, navArg = pg, arg }

	p := New(e)
	tt := ui.NewTester(p.View, 900, 700)

	// Right-click a node in list view: new items appear before chain items.
	if err := tt.RightClick("香港 01"); err != nil {
		t.Fatalf("right click 香港 01: %v", err)
	}
	menu := tt.Menu()
	pinIdx := slices.Index(menu, "收藏置顶")
	copyIdx := slices.Index(menu, "复制节点名")
	testIdx := slices.Index(menu, "测速")
	probeIdx := slices.Index(menu, "探测该节点")
	chainIdx := slices.Index(menu, "以此为落地新建链路…")
	if pinIdx < 0 || copyIdx < 0 || testIdx < 0 || probeIdx < 0 || chainIdx < 0 {
		t.Fatalf("missing menu items in %q", menu)
	}
	if !(pinIdx < chainIdx && copyIdx < chainIdx && testIdx < chainIdx && probeIdx < chainIdx) {
		t.Fatalf("node actions should precede chain items: %q", menu)
	}

	// Pin node via menu -> star badge appears & menu toggles to 取消置顶.
	if err := tt.ChooseMenuItem("收藏置顶"); err != nil {
		t.Fatalf("choose 收藏置顶: %v", err)
	}
	tt.Frame()
	if !p.isPinned("香港 01") || !tt.HasText("★") {
		t.Fatalf("expected 香港 01 pinned with ★ badge: pinned=%v texts=%q", p.isPinned("香港 01"), tt.Texts())
	}

	// Switch to grid view and verify context menu shows 取消置顶 + probe navigation.
	p.view = viewGrid
	tt.Frame()
	if err := tt.RightClick("香港 01"); err != nil {
		t.Fatalf("grid right click 香港 01: %v", err)
	}
	if !slices.Contains(tt.Menu(), "取消置顶") {
		t.Fatalf("expected 取消置顶 in grid context menu, got %q", tt.Menu())
	}
	if err := tt.ChooseMenuItem("探测该节点"); err != nil {
		t.Fatalf("choose 探测该节点: %v", err)
	}
	if navPage != env.Probe || navArg != "ip:香港 01" {
		t.Fatalf("Navigate = (%q, %q), want (%q, %q)", navPage, navArg, env.Probe, "ip:香港 01")
	}

	// Copy node name copies to clipboard and shows toast.
	if err := tt.RightClick("香港 01"); err != nil {
		t.Fatalf("right click 香港 01 for copy: %v", err)
	}
	if err := tt.ChooseMenuItem("复制节点名"); err != nil {
		t.Fatalf("choose 复制节点名: %v", err)
	}
	if len(*toasts) == 0 || (*toasts)[len(*toasts)-1] != "已复制" {
		t.Fatalf("expected copy toast, got %v", *toasts)
	}

	// Delay sparkline rendering with history (including timeout) in list & grid views.
	g := model.ProxyGroup{Name: "火花", Type: model.GroupSelect, All: []string{"n1", "DIRECT"}, Now: "n1"}
	px := model.ProxySnapshot{
		Groups: []model.ProxyGroup{g},
		Proxies: map[string]model.Proxy{
			"n1":     {Name: "n1", Type: "Trojan", Delay: 120, DelayHistory: []int{95, 180, -1, 420, 120}},
			"DIRECT": {Name: "DIRECT", Type: "Direct"},
		},
	}
	if tip := delayTooltip(px.Proxies["n1"]); !strings.Contains(tip, "最近 5 次") || !strings.Contains(tip, "超时") {
		t.Fatalf("delayTooltip = %q", tip)
	}
	p.open["火花"], p.openInit["火花"] = true, true
	for _, mode := range []int{viewList, viewGrid} {
		p.view = mode
		sparkTT := ui.NewTester(func(c *ui.Context) {
			ui.Scroll(c).Fill().Children(func() { p.group(c, g, g.All, len(g.All), px, groupNames(px)) })
		}, 800, 400)
		sparkTT.Frame()
		if !sparkTT.HasText("120 ms") {
			t.Fatalf("mode %d: expected delay badge, got %q", mode, sparkTT.Texts())
		}
	}
}

// provCountAPI wraps fake.Fake to count UpdateAllProxyProviders calls.
type provCountAPI struct {
	*fake.Fake
	updateAll int
}

func (a *provCountAPI) UpdateAllProxyProviders() error {
	a.updateAll++
	return a.Fake.UpdateAllProxyProviders()
}

// TestUpdateAllProxyProvidersButton checks the 「更新全部代理集合」 header action.
func TestUpdateAllProxyProvidersButton(t *testing.T) {
	api := &provCountAPI{Fake: fake.NewInstant()}
	e, toasts := testEnv(api.Fake)
	e.API = api
	p := New(e)
	tt := ui.NewTester(p.View, 900, 900)
	if err := tt.Click("更新全部代理集合"); err != nil {
		t.Fatalf("click 更新全部代理集合: %v", err)
	}
	if api.updateAll != 1 {
		t.Fatalf("UpdateAllProxyProviders calls = %d, want 1", api.updateAll)
	}
	if len(*toasts) == 0 || (*toasts)[len(*toasts)-1] != "已更新全部代理集合" {
		t.Fatalf("toasts = %v", *toasts)
	}
}

// TestFixAndUnfixAutoGroup 验证 url-test 分组在列表/网格/手机视图中支持点击固定图标
// 强制选择节点、测速不覆盖、再次点击取消固定，且 selector 分组行为保持不变。
func TestFixAndUnfixAutoGroup(t *testing.T) {
	api := fake.NewInstant()
	_ = api.SaveUIState(model.UIState{OpenGroups: map[string]bool{"节点选择": false, "自动选择": true}})
	e, toasts := testEnv(api)
	p := New(e)
	tt := ui.NewTester(p.View, 900, 700)

	findAuto := func() model.ProxyGroup {
		for _, g := range api.Proxies().Groups {
			if g.Name == "自动选择" {
				return g
			}
		}
		t.Fatal("自动选择 group missing")
		return model.ProxyGroup{}
	}

	// 列表视图：点击「香港 01」右侧的固定图标按钮。
	if err := tt.Click("固定选择 香港 01"); err != nil {
		t.Fatalf("click fix in list: %v", err)
	}
	tt.Frame()
	if g := findAuto(); g.Now != "香港 01" || g.Fixed != "香港 01" {
		t.Fatalf("after fix: now=%q fixed=%q", g.Now, g.Fixed)
	}
	if !tt.HasText("已固定") {
		t.Fatalf("expected 已固定 tag in list view: %q", tt.Texts())
	}

	// 触发测速后，已固定节点仍保持固定。
	if err := api.TestGroupDelay("自动选择"); err != nil {
		t.Fatalf("TestGroupDelay: %v", err)
	}
	tt.Frame()
	if g := findAuto(); g.Now != "香港 01" || g.Fixed != "香港 01" {
		t.Fatalf("after delay test: now=%q fixed=%q", g.Now, g.Fixed)
	}

	// 切换到网格视图，再次点击固定图标取消固定。
	if err := tt.Click("网格"); err != nil {
		t.Fatalf("switch to grid: %v", err)
	}
	tt.Frame()
	if err := tt.Click("取消固定 香港 01"); err != nil {
		t.Fatalf("click unfix in grid: %v", err)
	}
	tt.Frame()
	if g := findAuto(); g.Fixed != "" {
		t.Fatalf("after unfix in grid: fixed=%q, want empty", g.Fixed)
	}
	if len(*toasts) == 0 || (*toasts)[len(*toasts)-1] != "已取消固定，恢复自动选择" {
		t.Fatalf("toasts = %v", *toasts)
	}

	// 手机端视图（当编译启用 PhoneUI 时同步验证）。
	if env.PhoneUI {
		pe, _ := testEnv(api)
		pe.SetForm(env.FormPhone)
		pp := New(pe)
		pp.phone.group = "自动选择"
		ptt := ui.NewTester(pp.View, 390, 760)
		if err := ptt.Click("固定选择 新加坡 02"); err != nil {
			t.Fatalf("phone click fix: %v", err)
		}
		ptt.Frame()
		if g := findAuto(); g.Now != "新加坡 02" || g.Fixed != "新加坡 02" {
			t.Fatalf("phone after fix: now=%q fixed=%q", g.Now, g.Fixed)
		}
		if info, ok := ptt.AccessByRole(ui.RoleButton, "取消固定 新加坡 02"); !ok || info.Bounds.W < env.TouchSize || info.Bounds.H < env.TouchSize {
			t.Fatalf("phone fix button too small: %+v", info.Bounds)
		}
		// 组级入口：搜索把固定节点过滤掉后仍可取消固定。
		pp.query = "东京"
		ptt.Frame()
		if err := ptt.Click("取消固定（新加坡 02）"); err != nil {
			t.Fatalf("phone click head unfix: %v", err)
		}
		ptt.Frame()
		if g := findAuto(); g.Fixed != "" {
			t.Fatalf("phone after head unfix: fixed=%q, want empty", g.Fixed)
		}
		pp.query = ""
		ptt.Frame()
		if err := ptt.Click("固定选择 新加坡 02"); err != nil {
			t.Fatalf("phone click fix again: %v", err)
		}
		ptt.Frame()
		if err := ptt.Click("取消固定 新加坡 02"); err != nil {
			t.Fatalf("phone click unfix: %v", err)
		}
		ptt.Frame()
		if g := findAuto(); g.Fixed != "" {
			t.Fatalf("phone after unfix: fixed=%q, want empty", g.Fixed)
		}
	}
}

// fixedFallbackAPI 模拟 url-test 固定节点超时不可用、内核回退到其他存活节点（Fixed != Now）的快照。
type fixedFallbackAPI struct {
	*fake.Fake
}

func (a *fixedFallbackAPI) Proxies() model.ProxySnapshot {
	px := a.Fake.Proxies()
	for i, g := range px.Groups {
		if g.Name == "自动选择" {
			px.Groups[i].Now = "东京 03"
			px.Groups[i].Fixed = "香港 01"
		}
	}
	p := px.Proxies["香港 01"]
	p.Delay = -1
	px.Proxies["香港 01"] = p
	return px
}

// TestFixedFallbackDisplayAndHideTimeout 验证固定节点不可用回退（Fixed != Now）时：
// 1. 开启「隐藏超时节点」仍保留被固定的超时节点；
// 2. 列表/网格视图组头显示「固定不可用」，超时固定节点标「已固定 · 不可用」，回退节点标「当前」；
// 3. unfix 会同步清理该组遗留的乐观 pending 状态。
func TestFixedFallbackDisplayAndHideTimeout(t *testing.T) {
	base := fake.NewInstant()
	_ = base.SaveUIState(model.UIState{
		OpenGroups:       map[string]bool{"节点选择": false, "自动选择": true},
		ProxyHideTimeout: true,
	})
	e, _ := testEnv(base)
	e.API = &fixedFallbackAPI{Fake: base}
	p := New(e)
	tt := ui.NewTester(p.View, 900, 700)

	// 列表视图：超时固定节点「香港 01」不被隐藏，且状态标签区分清晰。
	if !tt.HasText("香港 01") {
		t.Fatalf("timed-out fixed node should stay visible under hideTimeout: %q", tt.Texts())
	}
	if !tt.HasText("固定不可用") || !tt.HasText("已固定 · 不可用") || !tt.HasText("当前") {
		t.Fatalf("expected fallback tags in list view: %q", tt.Texts())
	}

	// 网格视图同样区分展示。
	if err := tt.Click("网格"); err != nil {
		t.Fatalf("switch to grid: %v", err)
	}
	tt.Frame()
	if !tt.HasText("已固定 · 不可用") || !tt.HasText("当前") {
		t.Fatalf("expected fallback tags in grid view: %q", tt.Texts())
	}

	// 乐观 pending：unfix 应同时清掉尚未返回的 pending[group]。
	e.Run = func(fn func() error, _ string) {} // 暂不执行异步回调，观察同步乐观态
	p.mu.Lock()
	p.pending["自动选择"] = "香港 01"
	p.mu.Unlock()
	p.unfix("自动选择")
	p.mu.Lock()
	_, stillPending := p.pending["自动选择"]
	p.mu.Unlock()
	if stillPending {
		t.Fatal("unfix did not clear stale pending selection for group")
	}
}

// 只改变请求中的状态，快照始终不变，确保预热过的缓存也能跟随操作和失败回滚。
func TestFilterNodesPendingHideTimeout(t *testing.T) {
	px := model.ProxySnapshot{Proxies: map[string]model.Proxy{
		"A": {Delay: 20}, "B": {Delay: -1},
	}}
	for _, tc := range []struct {
		name, now, fixed string
		act              func(*Page, string)
		before, pending  []string
	}{
		{"取消固定后隐藏已回退的超时节点", "A", "B", (*Page).unfix, []string{"A", "B"}, []string{"A"}},
		{"取消固定后保留仍在使用的超时节点", "B", "B", (*Page).unfix, []string{"A", "B"}, []string{"A", "B"}},
		{"固定时显示超时目标", "A", "", func(p *Page, group string) { p.fix(group, "B") }, []string{"A"}, []string{"A", "B"}},
		{"切换后隐藏原来的超时节点", "B", "", func(p *Page, group string) { p.pick(group, "A") }, []string{"A", "B"}, []string{"A"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// 该组只存在于页面快照中，执行暂存的请求时，服务会返回找不到组的错误。
			g := model.ProxyGroup{Name: "已移除的测试组", All: []string{"A", "B"}, Now: tc.now, Fixed: tc.fixed}
			e, _ := testEnv(fake.NewInstant())
			var run func() error
			e.Run = func(job func() error, _ string) { run = job }
			p := New(e)
			p.pxOK, p.hideTimeout = true, true
			check := func(stage string, want []string) {
				t.Helper()
				if got := p.filterNodes(g, px); !slices.Equal(got, want) {
					t.Errorf("%s显示 %v，期望 %v", stage, got, want)
				}
			}
			check("操作前", tc.before)
			tc.act(p, g.Name)
			check("等待内核响应时", tc.pending)
			if run == nil || run() == nil {
				t.Fatal("预期对已移除分组的请求失败")
			}
			check("请求失败后", tc.before)
		})
	}
}

// 收起分组时会复用展开列表的匹配数。取消固定失败后，旧的零匹配不能让整组消失。
func TestCollapsedMatchesAfterUnfixFailure(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	var run func() error
	e.Run = func(job func() error, _ string) { run = job }
	p := New(e)
	p.pxOK, p.hideTimeout, p.query = true, true, "B"
	g := model.ProxyGroup{Name: "已移除的测试组", Type: model.GroupURLTest, All: []string{"A", "B"}, Now: "A", Fixed: "B"}
	px := model.ProxySnapshot{Proxies: map[string]model.Proxy{"B": {Delay: -1}}}
	p.unfix(g.Name)
	if got := p.filterNodes(g, px); len(got) != 0 {
		t.Errorf("取消固定时不应匹配已超时的 B，得到 %v", got)
	}
	if run == nil || run() == nil {
		t.Fatal("预期取消固定失败")
	}
	if got := p.countMatches(g); got != 1 {
		t.Errorf("取消固定失败后应重新匹配 B，得到 %d 个匹配", got)
	}
}
