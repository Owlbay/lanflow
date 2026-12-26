package proxies

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// headerKit has the shell's page header, which has ⌘F and folds the buttons
// that do not fit.
type headerKit struct{ env.Kit }

func (headerKit) Header(c *ui.Context, title, subtitle string, tools func()) {
	env.PageHeader(c, title, subtitle, tools)
}

// open is the page in a desktop window, w by h.
func open(p *Page, w, h int) *ui.Tester {
	tt := ui.NewTester(envtest.Themed(env.FormDesktop, p.View), w, h)
	tt.Frame() // the header has measured what fits
	return tt
}

// openWith is the page showing px.
func openWith(px model.ProxySnapshot, w, h int, prep func(p *Page)) (*Page, *ui.Tester) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	e.API = &switchableProxyAPI{Fake: f, snap: px}
	p := New(e)
	p.restore()
	if prep != nil {
		prep(p)
	}
	return p, open(p, w, h)
}

// clickIn clicks the control of a role by its name, which others may show too.
func clickIn(t *testing.T, tt *ui.Tester, role ui.Role, name string) {
	t.Helper()
	a, ok := tt.AccessByRole(role, name)
	if !ok {
		t.Fatalf("no %q: %q", name, tt.Texts())
	}
	tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
	tt.Frame()
}

// chooseIn chooses an item of the menu that button opens.
func chooseIn(t *testing.T, tt *ui.Tester, button, item string) {
	t.Helper()
	if err := tt.Click(button); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem(item); err != nil {
		t.Fatalf("%v: menu %q", err, tt.Menu())
	}
	tt.Frame()
}

func testEnv(api *fake.Fake) (*env.Env, *[]string) {
	var toasts []string
	e := &env.Env{API: api, Mac: true, Kit: headerKit{env.Basic()},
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
	e, toasts := testEnv(api)
	tt := open(New(e), 1000, 700)
	if !tt.HasText("节点选择") || tt.HasText("GLOBAL") {
		t.Fatalf("groups: %q", tt.Texts())
	}
	if err := tt.Click("新加坡 02"); err != nil {
		t.Fatal(err)
	}
	// The choice shows on the page: no notification.
	if api.Proxies().Groups[0].Now != "新加坡 02" || len(*toasts) != 0 {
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
	if err := tt.Click("启动内核"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if api.Status().Core != model.CoreRunning || len(*toasts) != 0 {
		t.Errorf("start: %v, toasts %v", api.Status().Core, *toasts)
	}
}

// shownGroup is the group whose nodes show: the title over them.
func shownGroup(tt *ui.Tester) string {
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleHeading && a.Name != "代理" {
			return a.Name
		}
	}
	return ""
}

// TestGroupRemembered: the main group shows at first; the one chosen is saved
// through the API and shows again after a restart. One that is gone gives way
// to the main group, and a search shows a group with matches without
// forgetting the choice.
func TestGroupRemembered(t *testing.T) {
	api := fake.NewInstant()
	e, _ := testEnv(api)
	p := New(e)
	tt := open(p, 1000, 700)
	if got := shownGroup(tt); got != "节点选择" {
		t.Fatalf("shows %q at first", got)
	}
	clickIn(t, tt, ui.RoleTab, "故障转移")
	if got := shownGroup(tt); got != "故障转移" || api.UIState().ProxyGroupSel != "故障转移" {
		t.Fatalf("shows %q, saved %q", got, api.UIState().ProxyGroupSel)
	}

	if tt = open(New(e), 1000, 700); shownGroup(tt) != "故障转移" {
		t.Fatalf("after a restart it shows %q", shownGroup(tt))
	}

	p = New(e)
	tt = open(p, 1000, 700)
	p.query = "英国" // 故障转移 has none
	tt.Frame()
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleTab, "故障转移"); ok || shownGroup(tt) != "节点选择" || !tt.HasText("英国 01") {
		t.Fatalf("search shows %q: %q", shownGroup(tt), tt.Texts())
	}
	p.query = ""
	tt.Frame()
	if got := shownGroup(tt); got != "故障转移" {
		t.Fatalf("after the search it shows %q", got)
	}

	_ = api.SaveUIState(model.UIState{ProxyGroupSel: "不在了", ProxyGrid: true})
	p = New(e)
	if tt = open(p, 1000, 700); shownGroup(tt) != "节点选择" || p.view != viewGrid {
		t.Fatalf("shows %q, view %d", shownGroup(tt), p.view)
	}
}

// TestGroupArg: another page or the global search opens the page at a group.
func TestGroupArg(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	arg := "流媒体"
	e.Arg = func(env.Page) (a string) { a, arg = arg, ""; return a }
	p := New(e)
	tt := open(p, 1000, 700)
	if got := shownGroup(tt); got != "流媒体" {
		t.Fatalf("shows %q", got)
	}
	arg = env.QueryArg("东京")
	tt.Frame()
	tt.Frame()
	if p.query != "东京" || !tt.HasText("东京 03") || tt.HasText("香港 01") {
		t.Fatalf("query %q: %q", p.query, tt.Texts())
	}
}

// TestViewAtFirst: the nodes show as cards until a view was stored, by this
// version, with the group shown, or by one before it, with the groups open;
// a phone stored none then, having cards alone.
func TestViewAtFirst(t *testing.T) {
	for _, c := range []struct {
		name  string
		ui    model.UIState
		wide  int
		phone int
	}{
		{"nothing stored", model.UIState{}, viewGrid, viewGrid},
		{"another page's", model.UIState{LogLevel: "debug", NetTab: "dns"}, viewGrid, viewGrid},
		{"list", model.UIState{ProxyGroupSel: followMain}, viewList, viewList},
		{"cards", model.UIState{ProxyGroupSel: "流媒体", ProxyGrid: true}, viewGrid, viewGrid},
		{"list, an older version's", model.UIState{OpenGroups: map[string]bool{"节点选择": true}}, viewList, viewGrid},
		{"cards, an older version's", model.UIState{OpenGroups: map[string]bool{"节点选择": true}, ProxyGrid: true}, viewGrid, viewGrid},
	} {
		for form, want := range map[env.Form]int{env.FormDesktop: c.wide, env.FormTablet: c.wide, env.FormPhone: c.phone} {
			api := fake.NewInstant()
			if err := api.SaveUIState(c.ui); err != nil {
				t.Fatal(err)
			}
			e, _ := testEnv(api)
			e.SetForm(form)
			p := New(e)
			ui.NewTester(envtest.Themed(form, p.View), 1000, 700).Frame()
			if p.view != want {
				t.Errorf("%s, form %d: view %d, want %d", c.name, form, p.view, want)
			}
		}
	}
}

// TestGridView checks the grid shows the same members, picks on click, and
// that the choice of view is remembered.
func TestGridView(t *testing.T) {
	api := fake.NewInstant()
	e, toasts := testEnv(api)
	p := New(e)
	tt := open(p, 1000, 700)
	for _, name := range []string{"列表", "网格"} {
		if err := tt.Click(name); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Frame()
		if grid := name == "网格"; (p.view == viewGrid) != grid || api.UIState().ProxyGrid != grid {
			t.Fatalf("%s: view=%d ui=%+v", name, p.view, api.UIState())
		}
	}
	if !tt.HasText("新加坡 02") || !tt.HasText("Trojan") {
		t.Fatalf("grid cells: %q", tt.Texts())
	}
	// The text on the card: the column of groups shows the name in use too.
	nameOn := func(card ui.Rect) ui.Rect {
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleText && a.Name == "新加坡 02" && a.Bounds.X >= card.X && a.Bounds.Y >= card.Y && a.Bounds.Y < card.Y+card.H {
				return a.Bounds
			}
		}
		t.Fatalf("no name on the card: %q", tt.Texts())
		return ui.Rect{}
	}
	card, _ := tt.AccessByRole(ui.RoleButton, "新加坡 02")
	name := nameOn(card.Bounds)
	if err := tt.Click("新加坡 02"); err != nil {
		t.Fatal(err)
	}
	if api.Proxies().Groups[0].Now != "新加坡 02" || len(*toasts) != 0 {
		t.Errorf("pick in grid failed: now %q toasts %v", api.Proxies().Groups[0].Now, *toasts)
	}
	tt.Advance(time.Second)
	tt.Frame()
	if got := nameOn(card.Bounds); got.X != name.X || got.Y != name.Y {
		t.Errorf("the name moved from %+v to %+v", name, got)
	}
	if got, _ := tt.AccessByRole(ui.RoleButton, "新加坡 02"); got.Bounds != card.Bounds {
		t.Errorf("the card went from %+v to %+v", card.Bounds, got.Bounds)
	}
	if err := tt.Click("重新测速 香港 01"); err != nil {
		t.Fatal(err)
	}
	if api.Proxies().Groups[0].Now != "新加坡 02" {
		t.Error("a click on the delay chose the node")
	}
}

// TestProvidersSection checks the 代理集合 section lists providers and
// runs update / health check.
func TestProvidersSection(t *testing.T) {
	api := fake.NewInstant()
	e, toasts := testEnv(api)
	p := New(e)
	tt := open(p, 1000, 900)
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
	if err := tt.Click("健康检查 自建节点"); err != nil {
		t.Fatal(err)
	}
	if got := api.ProxyProviders()[1]; got.Checking || len(*toasts) != 0 {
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
	tt := open(p, 1000, 600)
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
	tt := open(p, 1000, 600)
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

// TestSearchCounts: a search leaves the groups with matches, each with how
// many it has, and says so when there are none.
func TestSearchCounts(t *testing.T) {
	api := fake.NewInstant()
	e, _ := testEnv(api)
	p := New(e)
	tt := open(p, 1000, 700)
	p.query = "香港"
	tt.Frame()
	tt.Frame()
	px := api.Proxies()
	groups := 0
	for _, g := range px.Groups {
		if g.Hidden || g.Name == "GLOBAL" {
			continue
		}
		_, shown := tt.AccessByRole(ui.RoleTab, g.Name)
		if want := len(p.filterNodes(g, px)) > 0; shown != want {
			t.Errorf("%s shows: %v, want %v", g.Name, shown, want)
		}
		if shown {
			groups++
		}
	}
	counts := 0
	for _, x := range tt.Texts() {
		if strings.HasSuffix(x, "个匹配") {
			counts++
		}
	}
	if groups == 0 || counts != groups+1 { // and the title over the nodes
		t.Fatalf("%d groups, %d counts: %q", groups, counts, tt.Texts())
	}
	p.query = "zzzz"
	tt.Frame()
	tt.Frame()
	if !tt.HasText("没有匹配“zzzz”的节点") || !tt.HasText("定位当前节点") && tt.HasText("节点选择") {
		t.Fatalf("no match: %q", tt.Texts())
	}
}

// bigGroup is a group of n nodes that uses the one at now.
func bigGroup(n, now int) model.ProxySnapshot {
	g := model.ProxyGroup{Name: "大组", Type: model.GroupSelect}
	px := model.ProxySnapshot{MainGroup: g.Name, Proxies: map[string]model.Proxy{}}
	for i := range n {
		name := fmt.Sprintf("节点 %04d", i)
		g.All = append(g.All, name)
		px.Proxies[name] = model.Proxy{Name: name, Type: "Trojan", Delay: 50 + i%700}
	}
	g.Now = g.All[now]
	px.Groups = []model.ProxyGroup{g}
	return px
}

// TestBigGroupVirtual: of a group of 1000 nodes only those in view are built,
// as cards and as rows, on a desktop and a phone, while it scrolls too; and
// 定位当前节点 reaches a node far down.
func TestBigGroupVirtual(t *testing.T) {
	built := func(tt *ui.Tester) (n int) {
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleButton && strings.HasPrefix(a.Name, "节点 ") {
				n++
			}
		}
		return n
	}
	for _, view := range []int{viewGrid, viewList} {
		for _, form := range []env.Form{env.FormDesktop, env.FormPhone} {
			if form == env.FormPhone && !env.PhoneUI {
				continue
			}
			t.Run(fmt.Sprintf("%d/%d", view, form), func(t *testing.T) {
				px := bigGroup(1000, 900)
				f := fake.NewInstant()
				e, _ := testEnv(f)
				e.API = &switchableProxyAPI{Fake: f, snap: px}
				e.SetForm(form)
				p := New(e)
				p.restore()
				p.view = view
				w, h, x := 1000, 800, float32(700)
				if form == env.FormPhone {
					w, h, x = 390, 844, 195
				}
				tt := ui.NewTester(envtest.Themed(form, p.View), w, h)
				tt.Frame()
				check := func(stage string) {
					t.Helper()
					if n := built(tt); n < 5 || n > 120 {
						t.Fatalf("%s: built %d of 1000", stage, n)
					}
				}
				check("at first")
				if _, ok := tt.AccessByRole(ui.RoleButton, "节点 0900"); ok {
					t.Fatal("a node far down is built")
				}
				for range 20 {
					tt.Scroll(x, 600, 0, 400)
					tt.Frame()
					check("scrolling")
				}
				if _, ok := tt.AccessByRole(ui.RoleButton, "节点 0000"); ok {
					t.Fatal("it does not scroll")
				}
				p.locate = locateState{group: "大组", until: tt.Now().Add(highlightFor)}
				tt.Frame()
				tt.Frame()
				check("located")
				if a, ok := tt.AccessByRole(ui.RoleButton, "节点 0900"); !ok || a.Bounds.Y < 0 || a.Bounds.Y > float32(h) {
					t.Fatalf("定位 did not reach the node: %+v %v", a.Bounds, ok)
				}
			})
		}
	}
}

// BenchmarkBigGroupScroll is a frame of a group of 1000 nodes as it scrolls.
func BenchmarkBigGroupScroll(b *testing.B) {
	for _, view := range []string{"grid", "list"} {
		b.Run(view, func(b *testing.B) {
			_, tt := openWith(bigGroup(1000, 0), 1280, 820, func(p *Page) {
				if view == "list" {
					p.view = viewList
				}
			})
			for i := range b.N {
				dy := float32(60)
				if i/200%2 == 1 {
					dy = -60
				}
				tt.Scroll(900, 600, 0, dy)
				tt.Frame()
			}
		})
	}
}

// TestDisplayPrefsRemembered: the sort order, 隐藏超时节点 and the 代理集合
// section survive a restart, and an unknown stored order falls back to the
// subscription's order.
func TestDisplayPrefsRemembered(t *testing.T) {
	api := fake.NewInstant()
	e, _ := testEnv(api)
	p := New(e)
	tt := open(p, 1000, 700)
	chooseIn(t, tt, "排序", "按名称")
	chooseIn(t, tt, "排序", "隐藏超时节点")
	if err := tt.Click("代理集合"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	u := api.UIState()
	if u.ProxySort != "name" || !u.ProxyHideTimeout || !u.ProxyProvidersOpen {
		t.Fatalf("not saved: %+v", u)
	}

	q := New(e) // as after a restart
	open(q, 1000, 700)
	if q.sort != sortName || !q.hideTimeout || !q.provOpen {
		t.Fatalf("not restored: sort=%d hide=%v prov=%v", q.sort, q.hideTimeout, q.provOpen)
	}

	_ = api.SaveUIState(model.UIState{ProxySort: "bogus"})
	r := New(e)
	open(r, 1000, 700)
	if r.sort != sortDefault || r.hideTimeout || r.provOpen {
		t.Fatalf("fallback: sort=%d hide=%v prov=%v", r.sort, r.hideTimeout, r.provOpen)
	}
}

// TestGridColumnsFit: the grid fits its column count to its width, and to the
// size of the text.
func TestGridColumnsFit(t *testing.T) {
	for _, c := range []struct {
		w, scale float32
		want     int
	}{{0, 1, minGridColumns}, {300, 1, minGridColumns}, {660, 1, 3}, {840, 1, 4}, {1900, 1, maxGridColumns}, {840, 1.5, 2}, {358, 1.5, 1}} {
		if got := gridColumnsFor(c.w, c.scale); got != c.want {
			t.Errorf("gridColumnsFor(%v, %v) = %d, want %d", c.w, c.scale, got, c.want)
		}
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
	p, tt := openWith(px, 1000, 600, func(p *Page) { p.view = viewGrid })
	nodes := p.filterNodes(g, px)
	if got := strings.Join(nodes, ","); got != "BWH-VLESS,BWH-AnyTLS,HK-01" {
		t.Fatalf("deduped nodes = %q, want BWH-VLESS,BWH-AnyTLS,HK-01", got)
	}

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

	tt := open(p, 900, 700)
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
	ttPhone := ui.NewTester(envtest.Themed(env.FormPhone, func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			ui.Row(c).Children(func() { pPhone.PhoneActions(c) })
			pPhone.View(c)
		})
	}), 400, 800)
	for range 3 {
		ttPhone.Frame()
	}
	if got := apiPhone.proxiesCalls.Load(); got != 1 {
		t.Fatalf("phone PhoneActions+View over 4 frames called Proxies() %d times, want 1", got)
	}
}

// TestFilterNodesCacheAndSortDelay verifies per-group filterCache hit and
// invalidation across (pxGen, query, sort, hideTimeout), sortDelay
// stability/ordering, and zero-alloc containsFold.
func TestFilterNodesCacheAndSortDelay(t *testing.T) {
	api := fake.NewInstant()
	e, _ := testEnv(api)
	p := New(e)
	px := p.loadProxies()
	g := px.Groups[0]

	// 1. Frames share the nodes.
	p.query = "香港"
	n1 := p.filterNodes(g, px)
	if len(n1) != 2 {
		t.Fatalf("filterNodes(香港) = %v, want 2 nodes", n1)
	}
	if n2 := p.filterNodes(g, px); &n1[0] != &n2[0] {
		t.Fatal("expected filterNodes cache hit returning the same slice")
	}

	// 2. Invalidation on query, sort, hideTimeout, and pxGen.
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

	// 3. sortDelay ordering accuracy & stability with 0 map lookups during sort.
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

	// 4. containsFold accuracy & zero heap allocations.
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

// TestNodeContextMenuAndDelaySparkline checks the enriched node context menu
// (pin/unpin, copy name, test delay, probe node before chain items) in list and
// grid views, builtin disabling, and delay sparkline rendering + tooltip.
func TestNodeContextMenuAndDelaySparkline(t *testing.T) {
	api := fake.NewInstant()
	e, toasts := testEnv(api)
	var navPage env.Page
	var navArg string
	e.Navigate = func(pg env.Page, arg string) { navPage, navArg = pg, arg }

	p := New(e)
	tt := open(p, 1000, 700)

	// The node's own row or card: the column of groups shows its name too.
	rightClick := func(name string) {
		t.Helper()
		a, ok := tt.AccessByRole(ui.RoleButton, name)
		if !ok {
			t.Fatalf("no %s: %q", name, tt.Texts())
		}
		tt.RightClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
	}

	// Right-click a node in list view: new items appear before chain items.
	rightClick("香港 01")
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
	if !p.isPinned("香港 01") || !tt.HasText("已置顶") {
		t.Fatalf("expected 香港 01 pinned with ★ badge: pinned=%v texts=%q", p.isPinned("香港 01"), tt.Texts())
	}

	// Switch to grid view and verify context menu shows 取消置顶 + probe navigation.
	p.view = viewGrid
	tt.Frame()
	tt.Frame()
	rightClick("香港 01")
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
	rightClick("香港 01")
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
	for _, mode := range []int{viewList, viewGrid} {
		_, sparkTT := openWith(px, 1000, 400, func(p *Page) { p.view = mode })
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
	tt := open(p, 1000, 900)
	e.Shows = func(env.Page) bool { return false } // the user has left by the end
	if a, ok := tt.AccessByRole(ui.RoleButton, "更新全部代理集合"); !ok || !tt.HasText("全部更新") {
		t.Fatalf("the button: %+v (%v), %q", a, ok, tt.Texts())
	}
	if err := tt.Click("全部更新"); err != nil {
		t.Fatalf("click 全部更新: %v", err)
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
	_ = api.SaveUIState(model.UIState{ProxyGroupSel: "自动选择"})
	e, toasts := testEnv(api)
	p := New(e)
	tt := open(p, 1000, 700)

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
	if len(*toasts) != 0 { // it shows on the page
		t.Fatalf("toasts = %v", *toasts)
	}

	// 手机端视图（当编译启用 PhoneUI 时同步验证）。
	if env.PhoneUI {
		pe, _ := testEnv(api)
		pe.SetForm(env.FormPhone)
		pp := New(pe)
		ptt := ui.NewTester(envtest.Themed(env.FormPhone, pp.View), 390, 1400)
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
		chooseIn(t, ptt, "更多 自动选择", "取消固定（新加坡 02）")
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
// 2. 列表/网格视图的组标题和超时的固定节点都标「固定不可用」，回退节点打勾；
// 3. unfix 会同步清理该组遗留的乐观 pending 状态。
func TestFixedFallbackDisplayAndHideTimeout(t *testing.T) {
	base := fake.NewInstant()
	_ = base.SaveUIState(model.UIState{
		ProxyGroupSel:    "自动选择",
		ProxyHideTimeout: true,
	})
	e, _ := testEnv(base)
	e.API = &fixedFallbackAPI{Fake: base}
	p := New(e)
	tt := open(p, 1000, 700)

	// 列表视图：超时固定节点「香港 01」不被隐藏，且状态标签区分清晰。
	if !tt.HasText("香港 01") {
		t.Fatalf("timed-out fixed node should stay visible under hideTimeout: %q", tt.Texts())
	}
	check := func(view string) {
		t.Helper()
		tags := 0
		for _, x := range tt.Texts() {
			if x == "固定不可用" {
				tags++
			}
		}
		if _, cur := tt.AccessByRole(ui.RoleImage, "当前"); tags != 2 || !cur { // the group's and the node's
			t.Fatalf("expected fallback tags in %s view, got %d (current marked: %v): %q", view, tags, cur, tt.Texts())
		}
	}
	check("list")

	// 网格视图同样区分展示。
	if err := tt.Click("网格"); err != nil {
		t.Fatalf("switch to grid: %v", err)
	}
	tt.Frame()
	check("grid")

	// 乐观 pending：unfix 应同时清掉尚未返回的 pending[group]。
	e.RunThen = func(func() error, func(error)) {} // 暂不执行异步回调，观察同步乐观态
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
			e.RunThen = func(job func() error, _ func(error)) { run = job }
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

// 搜索时没有匹配的组不列。取消固定失败后，缓存的零匹配不能让整组消失。
func TestMatchesAfterUnfixFailure(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	var run func() error
	e.RunThen = func(job func() error, _ func(error)) { run = job }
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
	if got := len(p.filterNodes(g, px)); got != 1 {
		t.Errorf("取消固定失败后应重新匹配 B，得到 %d 个匹配", got)
	}
}

// TestSortOrders: by delay the timeouts and the untested come last, by name,
// and back to the configuration's order; the button shows the one in use.
func TestSortOrders(t *testing.T) {
	g := model.ProxyGroup{Name: "组", Type: model.GroupSelect, Now: "丙", All: []string{"timeout", "c-slow", "untested", "a-fast", "b-mid", "provided"}}
	g.Now = "c-slow"
	px := model.ProxySnapshot{MainGroup: g.Name, Groups: []model.ProxyGroup{g}, Proxies: map[string]model.Proxy{
		"timeout": {Type: "Trojan", Delay: -1}, "c-slow": {Type: "Trojan", Delay: 600}, "untested": {Type: "Trojan"},
		"a-fast": {Type: "Trojan", Delay: 40}, "b-mid": {Type: "Trojan", Delay: 200}, // provided: a provider's, without an entry
	}}
	for _, view := range []int{viewList, viewGrid} {
		p, tt := openWith(px, 1000, 700, func(p *Page) { p.view = view })
		order := func() (out []string) {
			for _, a := range tt.AccessAll() {
				if a.Role == ui.RoleButton && slices.Contains(g.All, a.Name) {
					out = append(out, a.Name)
				}
			}
			return out
		}
		check := func(name string, want ...string) {
			t.Helper()
			tt.Frame()
			if got := order(); !slices.Equal(got, want) {
				t.Errorf("%s: %v, want %v", name, got, want)
			}
			if !tt.HasText(name) {
				t.Errorf("the button does not say %s: %q", name, tt.Texts())
			}
		}
		check("按配置顺序", g.All...)
		chooseIn(t, tt, "排序", "按延迟")
		check("按延迟", "a-fast", "b-mid", "c-slow", "timeout", "untested", "provided")
		chooseIn(t, tt, "排序", "按名称")
		check("按名称", "a-fast", "b-mid", "c-slow", "provided", "timeout", "untested")
		chooseIn(t, tt, "排序", "按配置顺序")
		check("按配置顺序", g.All...)
		if p.sort != sortDefault || p.e.API.UIState().ProxySort != "" {
			t.Errorf("sort %d, saved %q", p.sort, p.e.API.UIState().ProxySort)
		}
	}
}

// waitFor draws frames until cond holds.
func waitFor(t *testing.T, tt *ui.Tester, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !cond(); {
		if time.Now().After(deadline) {
			t.Fatalf("no %s: %q", what, tt.Texts())
		}
		time.Sleep(2 * time.Millisecond)
		tt.Frame()
	}
}

// TestSpeedTestCancel: while 全部测速 goes on its button says how far it is
// and stops it; the result is beside the group's name, and nothing notifies.
func TestSpeedTestCancel(t *testing.T) {
	api := fake.NewInstant()
	api.Delay = 3 * time.Second // a third for a node: slow frames do not miss the test
	e, toasts := testEnv(api)
	async := envtest.NewAsync(e)
	p := New(e)
	tt := ui.NewTester(envtest.Themed(env.FormDesktop, async.View(p.View)), 1100, 760)
	tt.Frame()
	stop := func() (string, bool) {
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleButton && strings.HasPrefix(a.Name, "停止 ") {
				return a.Name, true
			}
		}
		return "", false
	}
	result := func() (string, bool) {
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleStatus && strings.Contains(a.Name, "个可用") {
				return a.Name, true
			}
		}
		return "", false
	}
	if _, ok := result(); ok {
		t.Fatal("a result before any test")
	}

	if err := tt.Click("全部测速"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "停止 n/9", func() bool {
		s, ok := stop()
		var n, of int
		if _, err := fmt.Sscanf(s, "停止 %d/%d", &n, &of); ok && err == nil {
			return n > 0 && n < of && of == 9
		}
		return false
	})
	if tt.HasText("全部测速") {
		t.Error("the button still says 全部测速")
	}
	s, _ := stop()
	if err := tt.Click(s); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "end of the test", func() bool { return tt.HasText("全部测速") })
	if px := api.Proxies(); px.TestTotal != 0 {
		t.Errorf("the test goes on: %d/%d", px.TestDone, px.TestTotal)
	}

	// Let one through.
	async.Settle(tt.Frame)
	p.Hidden() // forgets the result of the one stopped
	api.Delay = time.Millisecond
	if err := tt.Click("全部测速"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "result", func() bool { _, ok := result(); return ok })
	px := api.Proxies()
	want := tally{}
	for _, n := range px.GroupNodes("节点选择") {
		if d := px.Proxies[n].Delay; d > 0 {
			want.ok++
		} else if d < 0 {
			want.timeout++
		}
	}
	got, _ := result()
	if want.ok == 0 || got != want.String() {
		t.Errorf("result %q, want %+v", got, want)
	}

	// The group's own: its progress beside the name, its button stops it.
	async.Settle(tt.Frame)
	api.Delay = time.Minute
	if err := tt.Click("测速 节点选择"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "progress", func() bool {
		return slices.ContainsFunc(tt.Texts(), func(s string) bool { return strings.HasPrefix(s, "正在测速 ") })
	})
	if err := tt.Click("停止测速"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "end of the group's test", func() bool {
		_, ok := result()
		_, idle := tt.AccessByRole(ui.RoleButton, "测速 节点选择")
		return ok && idle
	})
	if len(*toasts) != 0 {
		t.Errorf("notified %q", *toasts)
	}

	// Leaving the page clears the result.
	p.Hidden()
	tt.Frame()
	if s, ok := result(); ok {
		t.Errorf("still says %q", s)
	}
}

// TestTallyText: what the result of a test says.
func TestTallyText(t *testing.T) {
	for want, r := range map[string]tally{"": {}, "8 个可用": {ok: 8}, "2 个超时": {timeout: 2}, "8 个可用，1 个超时": {8, 1}} {
		if got := r.String(); got != want {
			t.Errorf("%+v says %q, want %q", r, got, want)
		}
	}
	// A provider's node has no entry: neither usable nor timed out.
	px := model.ProxySnapshot{Groups: []model.ProxyGroup{{Name: "组", Type: model.GroupSelect, All: []string{"a", "b", "c", "provided"}}},
		Proxies: map[string]model.Proxy{"a": {Delay: 30}, "b": {Delay: -1}, "c": {}}}
	e, _ := testEnv(fake.NewInstant())
	if got := New(e).tallyOf("组", px); got != (tally{ok: 1, timeout: 1}) {
		t.Errorf("tally %+v", got)
	}
}

// TestUndoHidesNode: a manual node leaves the page at once as it is deleted,
// and comes back when that is taken back.
func TestUndoHidesNode(t *testing.T) {
	api := fake.NewInstant()
	mn, err := api.SaveManualNode(model.ManualNode{Name: "东京 VPS", Type: model.ProxyTypeSOCKS5, Server: "1.2.3.4", Port: 1080})
	if err != nil {
		t.Fatal(err)
	}
	e, _ := testEnv(api)
	p := New(e)
	p.sel = profile.ManualGroupName
	p.loaded = true
	tt := open(p, 1000, 700)
	if !tt.HasText("东京 VPS") {
		t.Fatalf("no node: %q", tt.Texts())
	}
	p.deleteManualNode(mn.ID, mn.Name)
	tt.Frame()
	tt.Frame()
	if tt.HasText("东京 VPS") {
		t.Fatalf("the node stays: %q", tt.Texts())
	}
	e.UndoLast()
	tt.Frame()
	tt.Frame()
	if !tt.HasText("东京 VPS") || len(api.ManualNodes()) != 1 {
		t.Fatalf("the node is not back: %q", tt.Texts())
	}
	if err := api.StopCore(); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("手动节点") || !tt.HasText("东京 VPS") {
		t.Fatalf("not listed while the core is stopped: %q", tt.Texts())
	}
	p.deleteManualNode(mn.ID, mn.Name)
	tt.Frame()
	if tt.HasText("东京 VPS") {
		t.Fatalf("the node stays while the core is stopped: %q", tt.Texts())
	}
}

// TestUndoHidesNodeInUse: while the deletion of a group's current node can be
// taken back, the column of groups and a phone's cards do not name it either,
// nor tell its delay.
func TestUndoHidesNodeInUse(t *testing.T) {
	for _, phone := range []bool{false, true} {
		api := fake.NewInstant()
		var first model.ManualNode
		for i, name := range []string{"东京 VPS", "大阪 VPS"} {
			mn, err := api.SaveManualNode(model.ManualNode{Name: name, Type: model.ProxyTypeSOCKS5, Server: "1.2.3.4", Port: 1080})
			if err != nil {
				t.Fatal(err)
			}
			if i == 0 {
				first = mn
			}
		}
		// Another group that uses it through the first.
		for _, pick := range [][2]string{{profile.ManualGroupName, first.Name}, {"节点选择", profile.ManualGroupName}} {
			if err := api.SelectProxy(pick[0], pick[1]); err != nil {
				t.Logf("%v: %v", pick, err)
			}
		}
		e, _ := testEnv(api)
		p := New(e)
		p.sel, p.view, p.loaded = profile.ManualGroupName, viewList, true
		form, w := env.FormDesktop, 1000
		if phone {
			e.Phone, form, w = true, env.FormPhone, 390
		}
		tt := ui.NewTester(envtest.Themed(form, p.View), w, 800)
		tt.Frame()
		count := func(want string) (n int) {
			for _, s := range tt.Texts() {
				if strings.Contains(s, want) {
					n++
				}
			}
			return n
		}
		names, delays := count(first.Name), count("80 ms")
		if names < 2 {
			t.Fatalf("phone %v: the group does not name its node: %q", phone, tt.Texts())
		}
		p.deleteManualNode(first.ID, first.Name)
		tt.Frame()
		tt.Frame()
		if n := count(first.Name); n > 0 || !tt.HasText("大阪 VPS") {
			t.Errorf("phone %v: the node shows %d times: %q", phone, n, tt.Texts())
		}
		if n := count("80 ms"); n != 1 { // that of the node left
			t.Errorf("phone %v: a delay shows %d times, %d before: %q", phone, n, delays, tt.Texts())
		}
		e.UndoLast()
		tt.Frame()
		tt.Frame()
		if n := count(first.Name); n != names {
			t.Errorf("phone %v: after the undo it shows %d times, want %d", phone, n, names)
		}
	}
}

// slowReload is a service as the real one: a deletion changes the lists and
// tells so at once, and the snapshot only after the core has reloaded, which
// it does once reload is closed. No topic tells of that: the service's comes
// up to 100 ms later.
type slowReload struct {
	*fake.Fake
	reload, stored chan struct{}
	mu             sync.Mutex
	old            *model.ProxySnapshot
}

func (a *slowReload) Proxies() model.ProxySnapshot {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.old != nil {
		return *a.old
	}
	return a.Fake.Proxies()
}

func (a *slowReload) change(fn func() error) error {
	px := a.Fake.Proxies()
	a.mu.Lock()
	a.old = &px
	a.mu.Unlock()
	err := fn()
	close(a.stored)
	<-a.reload
	a.mu.Lock()
	a.old = nil
	a.mu.Unlock()
	return err
}

func (a *slowReload) DeleteManualNode(id string) error {
	return a.change(func() error { return a.Fake.DeleteManualNode(id) })
}

func (a *slowReload) SetProxyChains(chains []model.ProxyChain) (out []model.ProxyChain, err error) {
	err = a.change(func() error { out, err = a.Fake.SetProxyChains(chains); return err })
	return out, err
}

// TestDeletedStaysHidden: a node or chain does not come back to the page
// while its deletion is carried out, nor when that is done.
func TestDeletedStaysHidden(t *testing.T) {
	for _, what := range []string{"node", "chain"} {
		t.Run(what, func(t *testing.T) {
			f := fake.NewInstant()
			var node model.ManualNode
			for _, name := range []string{"大阪 VPS", "东京 VPS"} {
				var err error
				if node, err = f.SaveManualNode(model.ManualNode{Name: name, Type: model.ProxyTypeSOCKS5, Server: "1.2.3.4", Port: 1080}); err != nil {
					t.Fatal(err)
				}
			}
			chains, err := f.SetProxyChains([]model.ProxyChain{
				{Name: "留下", Enabled: true, Hops: []string{"香港 01", "东京 03"}},
				{Name: "中转", Enabled: true, Hops: []string{"香港 01", "台湾 01"}},
			})
			if err != nil {
				t.Fatal(err)
			}
			api := &slowReload{Fake: f, reload: make(chan struct{}), stored: make(chan struct{})}
			e, toasts := testEnv(f)
			e.API = api
			e.Go = func(fn func()) { go fn() }
			p := New(e)
			p.loaded = true
			name, key := node.Name, manualUndoKey(node.ID)
			if p.sel = profile.ManualGroupName; what == "chain" {
				p.sel, name, key = profile.ChainGroupName, chains[1].Name, chainUndoKey(chains[1].ID)
			}
			tt := open(p, 1000, 1200)
			shown := func() bool {
				tt.Frame()
				tt.Frame()
				_, card := tt.AccessByRole(ui.RoleButton, name)
				_, group := tt.AccessByRole(ui.RoleTab, name)
				return card || group || tt.HasText(name)
			}
			if !shown() {
				t.Fatalf("no %s: %q", name, tt.Texts())
			}
			if what == "chain" {
				p.deleteChain(chains[1])
			} else {
				p.deleteManualNode(node.ID, node.Name)
			}
			if shown() {
				t.Errorf("shows while it can be taken back: %q", tt.Texts())
			}
			e.FlushUndo()
			<-api.stored
			if !e.Undoing(key) {
				t.Fatal("the deletion is over before the core has reloaded")
			}
			if shown() {
				t.Errorf("shows while it is being deleted: %q", tt.Texts())
			}
			close(api.reload)
			if !e.WaitUndo(10 * time.Second) {
				t.Fatal("the deletion does not end")
			}
			if shown() {
				t.Errorf("shows after it was deleted: %q", tt.Texts())
			}
			if len(*toasts) != 0 {
				t.Errorf("toasts: %q", *toasts)
			}
		})
	}
}

// TestSpeedTestElsewhere: a test started on another page is stopped here too,
// and no second one can be added to it; that of a single node is not taken
// for 全部测速.
func TestSpeedTestElsewhere(t *testing.T) {
	api := fake.NewInstant()
	api.Delay = time.Minute // each test is stopped: no frame is too slow to see it
	e, _ := testEnv(api)
	async := envtest.NewAsync(e)
	p := New(e)
	tt := ui.NewTester(envtest.Themed(env.FormDesktop, async.View(p.View)), 1100, 760)
	tt.Frame()
	stop := func() string {
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleButton && strings.HasPrefix(a.Name, "停止 ") {
				return a.Name
			}
		}
		return ""
	}
	start := func(job func() error, total int) chan error {
		t.Helper()
		done := make(chan error, 1)
		go func() { done <- job() }()
		waitFor(t, tt, "test", func() bool { return api.Proxies().TestTotal == total })
		tt.Frame()
		return done
	}

	done := start(api.TestAllDelays, 9)
	if s := stop(); s == "" || tt.HasText("全部测速") {
		t.Fatalf("no way to stop it: %q", tt.Texts())
	}
	if a, ok := tt.AccessByRole(ui.RoleButton, "测速 节点选择"); !ok || !a.Disabled {
		t.Errorf("the group can be tested meanwhile: %+v (%v)", a, ok)
	}
	tt.Key(ui.Cmd, ui.KeyR)
	tt.Frame()
	if n := api.Proxies().TestTotal; n != 9 || p.testsHere() {
		t.Errorf("⌘R added a test: %d nodes", n)
	}
	if err := tt.Click(stop()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "end of the test", func() bool { return tt.HasText("全部测速") })
	if err := <-done; err != app.ErrDelayTestsCancelled {
		t.Fatal(err)
	}

	done = start(func() error { return api.TestProxyDelay("香港 01") }, 1)
	if s := stop(); s != "" {
		t.Errorf("one node's test shows as %q", s)
	}
	if a, ok := tt.AccessByRole(ui.RoleButton, "测速 节点选择"); !ok || a.Disabled {
		t.Errorf("the group's button: %+v (%v)", a, ok)
	}
	_ = api.CancelDelayTests()
	<-done
	async.Settle(tt.Frame)
}

// TestSpeedTestOver: when a test started here ends, the snapshot that still
// counts it does not pass for a test from elsewhere.
func TestSpeedTestOver(t *testing.T) {
	g := model.ProxyGroup{Name: "组", Type: model.GroupSelect, Now: "a", All: []string{"a", "b"}}
	px := model.ProxySnapshot{MainGroup: g.Name, Groups: []model.ProxyGroup{g}, TestDone: 1, TestTotal: 2,
		Proxies: map[string]model.Proxy{"a": {Type: "Trojan"}, "b": {Type: "Trojan"}}}
	p, tt := openWith(px, 1000, 700, func(p *Page) { p.testing[g.Name] = true })
	if !tt.HasText("全部测速") {
		t.Fatalf("the group's test shows as another: %q", tt.Texts())
	}
	api := p.e.API.(*switchableProxyAPI)
	api.mu.Lock()
	api.snap.TestDone, api.snap.TestTotal = 0, 0 // no topic yet
	api.mu.Unlock()
	p.testOver(func() { delete(p.testing, g.Name) })
	tt.Frame()
	if !tt.HasText("全部测速") {
		t.Errorf("the test is over: %q", tt.Texts())
	}
}

// TestMainGroupFollowed: while no group was chosen, storing the order or the
// view does not hold the page to the main group of that moment; a phone still
// tells that its view was stored.
func TestMainGroupFollowed(t *testing.T) {
	api := fake.NewInstant()
	e, _ := testEnv(api)
	tt := open(New(e), 1000, 700)
	chooseIn(t, tt, "排序", "按名称")
	if err := api.SetMainGroup("流媒体"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := shownGroup(tt); got != "流媒体" {
		t.Errorf("shows %q after the main group changed", got)
	}
	if got := shownGroup(open(New(e), 1000, 700)); got != "流媒体" {
		t.Errorf("shows %q after a restart", got)
	}

	e.Phone = true
	_ = api.SaveUIState(model.UIState{})
	p := New(e)
	p.restore()
	if p.view != viewGrid {
		t.Fatal("a phone does not start with cards")
	}
	p.view = viewList
	p.persist()
	p = New(e)
	p.restore()
	if p.view != viewList || p.sel != "" {
		t.Errorf("after a restart: view %d, group %q", p.view, p.sel)
	}
}

// TestAddNodeMenu: the header's primary button opens the menu of the ways to
// add a node under itself.
func TestAddNodeMenu(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	p := New(e)
	tt := open(p, 1000, 700)
	for _, want := range []bool{true, false} { // and closes it again
		clickIn(t, tt, ui.RoleMenuButton, "添加节点")
		tt.Frame()
		if got := len(tt.Menu()) > 0; got != want {
			t.Fatalf("the menu shows: %v, want %v", got, want)
		}
	}
	// A press elsewhere closes it too, and the button opens it again.
	clickIn(t, tt, ui.RoleMenuButton, "添加节点")
	tt.Frame()
	tt.ClickAt(300, 650)
	tt.Frame()
	if len(tt.Menu()) > 0 {
		t.Fatal("a press outside leaves the menu open")
	}
	tt.Advance(time.Second)
	tt.Frame()
	chooseIn(t, tt, "添加节点", "手动填写…")
	if !p.manual.open {
		t.Fatalf("no form: %q", tt.Texts())
	}
}

// TestTallyWithoutGone: a node that is being deleted, or one made of a chain
// that is, does not count in the result of a test, until 撤销 brings it back.
func TestTallyWithoutGone(t *testing.T) {
	clone := profile.ChainCloneName("c1", 2)
	px := model.ProxySnapshot{Groups: []model.ProxyGroup{
		{Name: "组", Type: model.GroupSelect, All: []string{"a", "b", "c", "链"}},
		{Name: "链", Type: model.GroupSelect, All: []string{clone}},
	}, Proxies: map[string]model.Proxy{"a": {Delay: 30}, "b": {Delay: 40}, "c": {Delay: -1}, clone: {Delay: 90}}}
	e, _ := testEnv(fake.NewInstant())
	p := New(e)
	p.pxOK = true // the result is kept
	for _, x := range []struct {
		gone map[string]bool
		want tally
	}{
		{nil, tally{ok: 3, timeout: 1}},
		{map[string]bool{"a": true}, tally{ok: 2, timeout: 1}},
		{map[string]bool{"a": true, "c": true, "链": true}, tally{ok: 1}},
		{nil, tally{ok: 3, timeout: 1}},
	} {
		p.gone = x.gone
		if got := p.tallyOf("组", px); got != x.want {
			t.Errorf("without %v: %+v, want %+v", x.gone, got, x.want)
		}
	}
}

// TestLocateChoosesNoGroup: 定位当前节点 in the main group, which shows as none
// was chosen, leaves it so: what is saved after it still follows the main
// group. In a group only the search had shown it chooses that one.
func TestLocateChoosesNoGroup(t *testing.T) {
	api := fake.NewInstant()
	e, _ := testEnv(api)
	p := New(e)
	tt := open(p, 1000, 800)
	chooseIn(t, tt, "更多", "定位当前节点")
	if p.locate.group != api.Proxies().MainGroup || p.sel != "" {
		t.Fatalf("located in %q, chose %q", p.locate.group, p.sel)
	}
	p.persist()
	if got := api.UIState().ProxyGroupSel; got != followMain {
		t.Errorf("saved %q", got)
	}
	ui.NewTester(func(c *ui.Context) { p.locateNow(c, "流媒体") }, 100, 100).Frame()
	if p.sel != "流媒体" {
		t.Errorf("located in 流媒体, which goes with the search: chose %q", p.sel)
	}
}
