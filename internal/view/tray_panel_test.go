package view

import (
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/model"
)

type panelTestHost struct {
	api    app.API
	macOS  bool
	opened []string
	notes  []string
	failed []string
	quits  int
	oks    []string // success messages asked of runJob
	extra  []*mygo.MenuItem
	async  bool // jobs run off the UI thread, as the background process runs them
	jobs   int  // calls of runJob
}

func (h *panelTestHost) hostAPI() app.API { return h.api }
func (h *panelTestHost) mac() bool        { return h.macOS }
func (h *panelTestHost) runJob(job func() error, okMsg string) {
	if okMsg != "" {
		h.oks = append(h.oks, okMsg)
	}
	h.jobs++
	if h.async {
		go func() { _ = job() }()
		return
	}
	if err := job(); err != nil {
		h.failed = append(h.failed, err.Error())
	}
}
func (h *panelTestHost) note(msg string)              { h.notes = append(h.notes, msg) }
func (h *panelTestHost) failedMsg(msg string)         { h.failed = append(h.failed, msg) }
func (h *panelTestHost) showWindow(arg string)        { h.opened = append(h.opened, arg) }
func (h *panelTestHost) toggleWindow()                {}
func (h *panelTestHost) setTUN(on bool)               { _ = h.api.SetTUN(on) }
func (h *panelTestHost) live() bool                   { return false }
func (h *panelTestHost) quit()                        { h.quits++ }
func (h *panelTestHost) extraItems() []*mygo.MenuItem { return h.extra }

// satisfy host.failed without colliding with field name
type panelHostAdapter struct{ *panelTestHost }

func (a panelHostAdapter) failed(msg string) { a.failedMsg(msg) }

func newTrayPanelTester(t *testing.T, api app.API, macOS bool) (*panelTestHost, *trayPanel, *ui.Tester) {
	t.Helper()
	h := &panelTestHost{api: api, macOS: macOS}
	tr := &tray{h: panelHostAdapter{h}}
	p := newTrayPanel(tr, panelHostAdapter{h})
	tt := ui.NewTester(p.View, trayPanelWidth, 550)
	p.redraw = tt.Frame
	return h, p, tt
}

func TestTrayPanelRendersControlsNodesAndFooter(t *testing.T) {
	api := fake.NewInstant()
	if err := api.StartCore(); err != nil {
		t.Fatal(err)
	}
	h, _, tt := newTrayPanelTester(t, api, true)

	for _, want := range []string{"已连接", "东京 03", "86 ms", "系统代理", "TUN 模式", "规则", "全局", "直连", "节点选择", "我的机场", "打开 Lanflow"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in tray panel texts: %q", want, tt.Texts())
		}
	}
	// What is said elsewhere, or a click away (specs/tray-panel §7).
	for _, gone := range []string{"127.0.0.1:7890", "内核", "终端命令", "反馈", "打开", "退出", "HTTPS 解密"} {
		if slices.Contains(tt.Texts(), gone) {
			t.Errorf("%q is still in the panel: %q", gone, tt.Texts())
		}
	}

	// Switch mode to 全局 -> active group switches to GLOBAL.
	if err := tt.Click("全局"); err != nil {
		t.Fatal(err)
	}
	if api.Status().Mode != model.ModeGlobal {
		t.Fatalf("mode = %v, want global", api.Status().Mode)
	}
	if !tt.HasText("GLOBAL") {
		t.Fatalf("expected GLOBAL group shown in global mode: %q", tt.Texts())
	}

	// Switch back to 规则 and select a node.
	if err := tt.Click("规则"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("香港 01"); err != nil {
		t.Fatal(err)
	}
	if got := api.Proxies().Groups[0].Now; got != "香港 01" {
		t.Fatalf("main group now = %q, want 香港 01", got)
	}

	// Footer actions.
	trayMore(t, tt, "反馈问题…")
	if err := tt.Click("打开 Lanflow"); err != nil {
		t.Fatal(err)
	}
	trayMore(t, tt, "退出 Lanflow")
	if len(h.opened) != 2 || h.opened[0] != OpenFeedback || h.opened[1] != "" || h.quits != 1 {
		t.Fatalf("footer actions opened=%v quits=%d", h.opened, h.quits)
	}
}

// trayMore chooses item in the menu of ⋯.
func trayMore(t *testing.T, tt *ui.Tester, item string) {
	t.Helper()
	trayClick(t, tt, "更多")
	trayClick(t, tt, item)
}

// traySwitch is the switch called label: a text beside it may say the same.
func traySwitch(t *testing.T, tt *ui.Tester, label string) ui.AccessInfo {
	t.Helper()
	info, ok := tt.AccessByRole(ui.RoleSwitch, label)
	if !ok {
		t.Fatalf("no %s switch: %q", label, tt.Texts())
	}
	return info
}

// trayTap clicks it.
func trayTap(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	b := traySwitch(t, tt, label).Bounds
	tt.ClickAt(b.X+b.W/2, b.Y+b.H/2)
	tt.Frame()
}

func TestTrayPanelScrollableNodeListAndSearch(t *testing.T) {
	api := fake.NewInstant()
	if err := api.StartCore(); err != nil {
		t.Fatal(err)
	}
	// Replace main group with 60 nodes so scrolling & virtualization are exercised.
	const total = 60
	all := make([]string, total)
	for i := range all {
		all[i] = fmt.Sprintf("JP-Node-%02d", i)
	}
	// Pick the last node as current so locate scrolls to it.
	if err := api.SetMainGroup("节点选择"); err != nil {
		t.Fatal(err)
	}
	h := &panelTestHost{api: &manyNodeAPI{Fake: api, groupAll: all, groupNow: all[total-1]}, macOS: true}
	tr := &tray{h: panelHostAdapter{h}}
	p := newTrayPanel(tr, panelHostAdapter{h})
	tt := ui.NewTester(p.View, trayPanelWidth, 550)
	p.redraw = tt.Frame

	// Virtualized ui.List only builds visible rows (~4), not row 58/59 at top.
	// Note: JP-Node-59 appears in the active group header summary ("当前：JP-Node-59"),
	// so verify row-specific widgets for JP-Node-58 / JP-Node-59 are virtualized away.
	if !tt.HasText("JP-Node-00") {
		t.Fatalf("expected first node visible: %q", tt.Texts())
	}
	if tt.HasText("JP-Node-58") {
		t.Fatalf("expected second-to-last node outside initial viewport to be virtualized away")
	}

	// Clicking 定位当前节点 scrolls the list to JP-Node-59 (and JP-Node-58 nearby).
	if err := tt.Click("定位当前节点"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("JP-Node-58") {
		t.Fatalf("locate did not scroll JP-Node-58/59 into view: %q", tt.Texts())
	}

	// Explicit scroll back to top reveals JP-Node-00 again.
	p.nodeList.ScrollTo(0, ui.Start)
	tt.Frame()
	if !tt.HasText("JP-Node-00") {
		t.Fatalf("scroll to top did not reveal JP-Node-00: %q", tt.Texts())
	}

	// Search filters across all 60 nodes.
	p.query = "Node-42"
	tt.Frame()
	if !tt.HasText("JP-Node-42") || tt.HasText("JP-Node-00") {
		t.Fatalf("search filter failed: %q", tt.Texts())
	}

	// Empty search result shows friendly message.
	p.query = "no-such-node"
	tt.Frame()
	if !tt.HasText("没有匹配“no-such-node”的节点") {
		t.Fatalf("missing empty search message: %q", tt.Texts())
	}
}

func TestTrayPanelStoppedAndConsentStrip(t *testing.T) {
	api := fake.NewInstant()
	if err := api.StopCore(); err != nil {
		t.Fatal(err)
	}
	h, p, tt := newTrayPanelTester(t, api, false)
	consentClicked := false
	h.extra = []*mygo.MenuItem{{
		Label:   "待授权：claude…",
		ToolTip: "允许「claude」修改 Lanflow 的配置吗？",
		Click:   func(*mygo.MenuItem, *mygo.Window) { consentClicked = true },
	}}
	tt.Frame()
	if !tt.HasText("未连接") || !tt.HasText("允许「claude」修改 Lanflow 的配置吗？") || tt.HasText("待授权：claude…") {
		t.Fatalf("expected stopped state and consent strip: %q", tt.Texts())
	}
	if err := tt.Click("处理…"); err != nil {
		t.Fatal(err)
	}
	if !consentClicked {
		t.Fatal("clicking consent strip did not invoke item handler")
	}
	if tt.HasText("还有 1 个请求") {
		t.Fatalf("one request is told as more: %q", tt.Texts())
	}
	h.extra = append(h.extra, h.extra[0], h.extra[0])
	tt.Frame()
	if !tt.HasText("还有 2 个请求") {
		t.Fatalf("the other requests are not told of: %q", tt.Texts())
	}
	trayTap(t, tt, "内核开关")
	if api.Status().Core != model.CoreRunning {
		t.Fatalf("core state = %v, want running", api.Status().Core)
	}
	_ = p
}

// TestTrayPanelConnectionStates: the head says what the sidebar and 概览
// say of the connection (specs/ui-redesign §8.1).
func TestTrayPanelConnectionStates(t *testing.T) {
	api := &trayStatusAPI{Fake: fake.NewInstant()}
	_, _, tt := newTrayPanelTester(t, api, true)
	for _, tc := range []struct {
		st   model.Status
		want []string
	}{
		{model.Status{Core: model.CoreStopped}, []string{"未连接", "东京 03"}},
		{model.Status{Core: model.CoreStarting}, []string{"正在连接…", "再点一次可取消"}},
		{model.Status{Core: model.CoreRunning}, []string{"没有应用走代理", "东京 03", "86 ms"}},
		{model.Status{Core: model.CoreRunning, TUN: true}, []string{"已连接", "东京 03", "86 ms"}},
		{model.Status{Core: model.CoreError, CoreError: "端口 7890 被占用\n详情"}, []string{"连接失败", "端口 7890 被占用"}},
		{model.Status{Core: model.CoreMissing}, []string{"连接失败", "Mihomo 内核文件不存在或无法执行"}},
	} {
		tc.st.HasSubscriptions = true
		api.st = tc.st
		tt.Frame()
		for _, want := range tc.want {
			if !tt.HasText(want) {
				t.Errorf("%+v: missing %q in %q", tc.st, want, tt.Texts())
			}
		}
	}
}

// TestTrayPanelNodesNeedTheCore: a node cannot be chosen until the core runs,
// so that the card is not there, nor anything in its place.
func TestTrayPanelNodesNeedTheCore(t *testing.T) {
	api := &trayStatusAPI{Fake: fake.NewInstant()}
	_, _, tt := newTrayPanelTester(t, api, true)
	for _, core := range []model.CoreState{model.CoreStarting, model.CoreStopped, model.CoreError, model.CoreMissing, model.CoreRunning} {
		api.st = model.Status{Core: core, HasSubscriptions: true}
		tt.Frame()
		if shown := tt.HasText("香港 01") || tt.HasText("节点选择"); shown != (core == model.CoreRunning) {
			t.Errorf("%v: nodes shown %v: %q", core, shown, tt.Texts())
		}
		for _, no := range []string{"内核未启动", "启动内核"} {
			if tt.HasText(no) {
				t.Errorf("%v: %q", core, tt.Texts())
			}
		}
	}
}

// TestTrayPanelCancelStart: a second click on the core's switch gives the
// start up, but not while the core's version is being switched.
func TestTrayPanelCancelStart(t *testing.T) {
	api := &trayStatusAPI{Fake: fake.NewInstant(), st: model.Status{Core: model.CoreStarting, HasSubscriptions: true}}
	api.cancelled = make(chan struct{}, 2)
	_, p, tt := newTrayPanelTester(t, api, true)
	p.redraw = nil // the call is off the UI thread
	if err := tt.Click("内核开关"); err != nil {
		t.Fatal(err)
	}
	waitCall(t, api.cancelled, "CancelStart")
	api.download.Active = true
	tt.Frame()
	_ = tt.Click("内核开关")
	if len(api.cancelled) != 0 || tt.HasText("再点一次可取消") {
		t.Fatalf("cancelled while switching versions: %q", tt.Texts())
	}
}

// TestTrayPanelMenusAndQuietSwitches: the panel draws its menus itself, and
// a switch that shows its own outcome reports none.
func TestTrayPanelMenusAndQuietSwitches(t *testing.T) {
	api := fake.NewInstant()
	if err := api.StartCore(); err != nil {
		t.Fatal(err)
	}
	h, _, tt := newTrayPanelTester(t, api, false)
	trayTap(t, tt, "系统代理")
	trayClick(t, tt, "全局")
	trayTap(t, tt, "内核开关")
	if len(h.oks) != 0 {
		t.Fatalf("success messages: %q", h.oks)
	}
	trayMore(t, tt, "复制终端代理命令")
	for _, want := range []string{"bash / zsh", "fish", "PowerShell", "cmd"} {
		if !tt.HasText(want) {
			t.Fatalf("no %q in the drawn menu: %q", want, tt.Texts())
		}
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if err := tt.Click("切换订阅"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	subs := api.Subscriptions()
	other := subs[len(subs)-1]
	if err := tt.Click(other.Name); err != nil {
		t.Fatal(err)
	}
	for _, s := range api.Subscriptions() {
		if s.Current != (s.ID == other.ID) {
			t.Fatalf("current subscription after choosing %q: %+v", other.Name, api.Subscriptions())
		}
	}
}

// trayStatusAPI is the fake with a status the test sets.
type trayStatusAPI struct {
	*fake.Fake
	st       model.Status
	download model.CoreDownload

	cancelled chan struct{}
}

func (a *trayStatusAPI) Status() model.Status             { return a.st }
func (a *trayStatusAPI) CoreDownload() model.CoreDownload { return a.download }
func (a *trayStatusAPI) CancelStart() error               { a.cancelled <- struct{}{}; return nil }

func TestTrayNodeMetaFormatting(t *testing.T) {
	groups := map[string]bool{"自动选择": true}
	if got := trayNodeMeta("自动选择", model.Proxy{Type: "URLTest"}, groups); got != "代理组" {
		t.Fatalf("group meta = %q", got)
	}
	if got := trayNodeMeta("DIRECT", model.Proxy{Type: "Direct"}, groups); got != "内置" {
		t.Fatalf("direct meta = %q", got)
	}
	if got := trayNodeMeta("香港 01", model.Proxy{Type: "Trojan", Provider: "机场", UDP: true}, groups); !strings.Contains(got, "Trojan") || !strings.Contains(got, "机场") || !strings.Contains(got, "UDP") {
		t.Fatalf("node meta = %q", got)
	}
}

func TestTrayPanelProxyGroupStripAndAllGroupsBrowser(t *testing.T) {
	api := fake.NewInstant()
	if err := api.StartCore(); err != nil {
		t.Fatal(err)
	}
	// Enable capture toggle row as well so layout fits within viewport even with multi-group strip.
	was := api.Settings()
	next := was
	next.CaptureEnabled = true
	if err := api.UpdateSettings(was, next); err != nil {
		t.Fatal(err)
	}

	const totalGroups = 16
	extraGroups := make([]model.ProxyGroup, 0, totalGroups)
	extraProxies := map[string]model.Proxy{}
	for i := range totalGroups {
		gName := fmt.Sprintf("Region-Group-%02d", i)
		nName := fmt.Sprintf("Exit-%02d", i)
		extraGroups = append(extraGroups, model.ProxyGroup{
			Name: gName,
			Type: model.GroupSelect,
			Now:  nName,
			All:  []string{nName, fmt.Sprintf("Alt-%02d", i)},
		})
		extraProxies[nName] = model.Proxy{Name: nName, Type: "Trojan", Delay: 900 + i}
	}
	wrapped := &manyGroupAPI{Fake: api, extraGroups: extraGroups, extraProxies: extraProxies}
	_, p, tt := newTrayPanelTester(t, wrapped, true)

	// Footer remains visible inside the panel viewport alongside multi-group strip + capture row.
	quitRect, ok := tt.Find("打开 Lanflow")
	if !ok || quitRect.Y+quitRect.H > 550 {
		t.Fatalf("footer 打开 Lanflow rect = %+v (ok=%v), want visible inside 550 height", quitRect, ok)
	}

	// Switch group via horizontal group pill strip.
	if err := tt.Click("自动选择"); err != nil {
		t.Fatal(err)
	}
	if p.group != "自动选择" || !tt.HasText("自动测速") {
		t.Fatalf("expected 自动选择 active with 自动测速 badge: group=%q texts=%q", p.group, tt.Texts())
	}

	// Open the scrollable "全部代理组" browser.
	if err := tt.Click("全部代理组"); err != nil {
		t.Fatal(err)
	}
	if !p.groupView {
		t.Fatal("expected groupView enabled after clicking 全部代理组")
	}
	// Run one post-layout frame so ui.List uses its measured height (126 DIP) rather
	// than window height fallback on mount.
	tt.Frame()
	// "915 ms" (Region-Group-15 row delay pill) is omitted until scrolled or searched.
	if tt.HasText("915 ms") {
		t.Fatalf("expected trailing group row to be virtualized away before scroll/search")
	}
	// Scrolling the group list brings the last group row into view.
	p.groupList.ScrollToEnd()
	tt.Frame()
	if !tt.HasText("915 ms") {
		t.Fatalf("scrolling group list did not reveal Region-Group-15 delay: %q", tt.Texts())
	}
	p.groupList.ScrollTo(0, ui.Start)
	tt.Frame()
	// Search inside all-groups browser finds Region-Group-15 and shows its current node and delay.
	p.groupQuery = "Group-15"
	tt.Frame()
	if !tt.HasText("Region-Group-15") || !tt.HasText("Exit-15") || !tt.HasText("915 ms") {
		t.Fatalf("group search failed: %q", tt.Texts())
	}
	// Clicking a group row selects it, exits groupView, and displays its nodes.
	if err := tt.Click("Region-Group-15"); err != nil {
		t.Fatal(err)
	}
	if p.groupView || p.group != "Region-Group-15" || !tt.HasText("Alt-15") {
		t.Fatalf("selecting group from browser failed: groupView=%v group=%q texts=%q", p.groupView, p.group, tt.Texts())
	}
}

func TestTrayNativeMenuIncludesAllProxyGroups(t *testing.T) {
	api := fake.NewInstant()
	if err := api.StartCore(); err != nil {
		t.Fatal(err)
	}
	tr := &tray{h: testTrayHost{api: api}}
	tr.refresh(true)
	tr.mu.Lock()
	menu := tr.menu
	tr.mu.Unlock()
	var groupsMenu *mygo.MenuItem
	for _, it := range menu.Items() {
		if it.Label == "全部代理组" {
			groupsMenu = it
			break
		}
	}
	if groupsMenu == nil || len(groupsMenu.Submenu) < 2 {
		t.Fatalf("expected 全部代理组 submenu in native tray menu, got %+v", groupsMenu)
	}
}

type manyNodeAPI struct {
	*fake.Fake
	groupAll []string
	groupNow string
}

func (m *manyNodeAPI) Proxies() model.ProxySnapshot {
	px := m.Fake.Proxies()
	px.Groups[0].All = append([]string(nil), m.groupAll...)
	px.Groups[0].Now = m.groupNow
	for _, n := range m.groupAll {
		px.Proxies[n] = model.Proxy{Name: n, Type: "Shadowsocks", UDP: true, Delay: 42}
	}
	return px
}

type manyGroupAPI struct {
	*fake.Fake
	extraGroups  []model.ProxyGroup
	extraProxies map[string]model.Proxy
}

func (m *manyGroupAPI) Proxies() model.ProxySnapshot {
	px := m.Fake.Proxies()
	px.Groups = append(px.Groups, m.extraGroups...)
	for k, v := range m.extraProxies {
		px.Proxies[k] = v
	}
	return px
}

// TestTrayPanelFixAndUnfixAutoGroup 验证托盘面板中非 selector（url-test）分组的固定与取消固定交互。
func TestTrayPanelFixAndUnfixAutoGroup(t *testing.T) {
	api := fake.NewInstant()
	if err := api.StartCore(); err != nil {
		t.Fatal(err)
	}
	_, p, tt := newTrayPanelTester(t, api, true)
	p.selectGroup("自动选择")
	tt.Frame()

	findAuto := func() model.ProxyGroup {
		for _, g := range api.Proxies().Groups {
			if g.Name == "自动选择" {
				return g
			}
		}
		t.Fatal("自动选择 group missing")
		return model.ProxyGroup{}
	}

	if err := tt.Click("固定选择 香港 01"); err != nil {
		t.Fatalf("tray click fix: %v", err)
	}
	tt.Frame()
	if g := findAuto(); g.Now != "香港 01" || g.Fixed != "香港 01" {
		t.Fatalf("tray after fix: now=%q fixed=%q", g.Now, g.Fixed)
	}
	if !tt.HasText("已固定") {
		t.Fatalf("tray expected 已固定 tag: %q", tt.Texts())
	}

	if err := tt.Click("取消固定 香港 01"); err != nil {
		t.Fatalf("tray click unfix: %v", err)
	}
	tt.Frame()
	if g := findAuto(); g.Fixed != "" {
		t.Fatalf("tray after unfix: fixed=%q, want empty", g.Fixed)
	}

	// 组头的「已固定」标签同样可以取消固定（固定节点被过滤或删除时的入口）。
	if err := tt.Click("固定选择 东京 03"); err != nil {
		t.Fatalf("tray click fix again: %v", err)
	}
	tt.Frame()
	if err := tt.Click("取消固定（东京 03）"); err != nil {
		t.Fatalf("tray click header unfix: %v", err)
	}
	tt.Frame()
	if g := findAuto(); g.Fixed != "" {
		t.Fatalf("tray after header unfix: fixed=%q, want empty", g.Fixed)
	}
}

// traySlowAPI is the fake whose switches take until release is closed.
type traySlowAPI struct {
	*fake.Fake
	release                                           chan struct{}
	starts, stops, cancels, captures, proxies, tunned chan struct{}
	tunChanging                                       atomic.Value // Status.TUNChanging, a string
	coreError                                         string       // why the core failed; "" for a core that did not
}

func newTraySlowAPI() *traySlowAPI {
	ch := func() chan struct{} { return make(chan struct{}, 8) }
	return &traySlowAPI{Fake: fake.NewInstant(), release: make(chan struct{}),
		starts: ch(), stops: ch(), cancels: ch(), captures: ch(), proxies: ch(), tunned: ch()}
}

func (a *traySlowAPI) slow(called chan struct{}) error {
	called <- struct{}{}
	<-a.release
	return nil
}

func (a *traySlowAPI) StartCore() error          { return a.slow(a.starts) }
func (a *traySlowAPI) StopCore() error           { return a.slow(a.stops) }
func (a *traySlowAPI) CancelStart() error        { a.cancels <- struct{}{}; return nil }
func (a *traySlowAPI) SetCapture(bool) error     { return a.slow(a.captures) }
func (a *traySlowAPI) SetSystemProxy(bool) error { return a.slow(a.proxies) }
func (a *traySlowAPI) SetTUN(on bool) error {
	if on {
		a.tunChanging.Store("on")
	} else {
		a.tunChanging.Store("off")
	}
	defer a.tunChanging.Store("")
	return a.slow(a.tunned)
}
func (a *traySlowAPI) Status() model.Status {
	st := a.Fake.Status()
	st.TUNChanging, _ = a.tunChanging.Load().(string)
	if a.coreError != "" {
		st.Core, st.CoreError = model.CoreError, a.coreError
	}
	return st
}
func (a *traySlowAPI) TUNHelperInstalled() bool { return true }

func waitCall(t *testing.T, called chan struct{}, name string) {
	t.Helper()
	select {
	case <-called:
	case <-time.After(5 * time.Second):
		t.Fatalf("%s was not called", name)
	}
}

func newSlowPanel(t *testing.T, api *traySlowAPI) (*panelTestHost, *ui.Tester) {
	t.Helper()
	h, p, tt := newTrayPanelTester(t, api, true)
	h.async, p.redraw = true, nil
	t.Cleanup(func() { close(api.release) })
	return h, tt
}

func trayClick(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}

// TestTrayPanelSwitchesReportState: each says whether it is on in more than
// its color (specs/ui-redesign §10).
func TestTrayPanelSwitchesReportState(t *testing.T) {
	api := &trayStatusAPI{Fake: fake.NewInstant()}
	_, _, tt := newTrayPanelTester(t, api, true)
	for _, on := range []bool{false, true} {
		api.st = model.Status{Core: model.CoreStopped, HasSubscriptions: true}
		if on {
			api.st = model.Status{Core: model.CoreRunning, SystemProxy: true, TUN: true, HasSubscriptions: true}
		}
		tt.Frame()
		for _, label := range []string{"内核开关", "系统代理", "TUN 模式"} {
			info, ok := tt.AccessByRole(ui.RoleSwitch, label)
			if !ok || info.Checked != on || info.Mixed {
				t.Errorf("%s with on=%v: found %v, checked %v, mixed %v", label, on, ok, info.Checked, info.Mixed)
			}
		}
	}
}

// TestTrayPanelSlowSwitches: on its way a switch says so, and a click does
// not call again (specs/ui-redesign §8.1).
func TestTrayPanelSlowSwitches(t *testing.T) {
	api := newTraySlowAPI()
	if err := api.Fake.StartCore(); err != nil {
		t.Fatal(err)
	}
	was := api.Settings()
	next := was
	next.CaptureEnabled = true
	if err := api.UpdateSettings(was, next); err != nil {
		t.Fatal(err)
	}
	if err := api.SaveCaptureSettings(model.CaptureSettings{Domains: []string{"example.com"}, Acknowledged: true}); err != nil {
		t.Fatal(err)
	}
	if err := api.Fake.SetCapture(true); err != nil {
		t.Fatal(err)
	}
	// The proxy's switch has a tooltip of its own, as TUN's always has.
	was = api.Settings()
	next = was
	next.GlobalShortcut = "CmdOrCtrl+Shift+S"
	if err := api.UpdateSettings(was, next); err != nil {
		t.Fatal(err)
	}
	_, tt := newSlowPanel(t, api)
	st := api.Status()
	for _, tc := range []struct {
		label, value string
		called       chan struct{}
	}{
		{"HTTPS 解密", "正在关闭…", api.captures},
		{"系统代理", turningNote(turningTo(!st.SystemProxy)), api.proxies},
		{"TUN 模式", turningNote(turningTo(!st.TUN)), api.tunned},
	} {
		role := func() (ui.AccessInfo, bool) { return tt.AccessByRole(ui.RoleSwitch, tc.label) }
		// by its place: the capture row's text has the switch's name
		press := func() {
			info, ok := role()
			if !ok {
				t.Fatalf("no %s switch: %q", tc.label, tt.Texts())
			}
			tt.ClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
			tt.Frame()
		}
		press()
		waitCall(t, tc.called, tc.label)
		press()
		time.Sleep(20 * time.Millisecond) // a second call would be under way
		if len(tc.called) != 0 {
			t.Errorf("%s: called again on its way", tc.label)
		}
		if info, ok := role(); !ok || !info.Mixed || info.Value != tc.value {
			t.Errorf("%s: found %v, mixed %v, reads %q, want %q", tc.label, ok, info.Mixed, info.Value, tc.value)
		} else if tc.label != "HTTPS 解密" && info.Description != tc.value { // which writes it beside the switch
			t.Errorf("%s: its tooltip is %q, want %q", tc.label, info.Description, tc.value)
		}
	}
}

// TestTrayPanelSlowSwitchWhileCoreStarts: the system proxy starts a stopped
// core first; its switch, on its way, is not shown as out of use meanwhile. The
// tooltips are the switches' own again once there is an outcome.
func TestTrayPanelSlowSwitchWhileCoreStarts(t *testing.T) {
	api := &trayStatusAPI{Fake: fake.NewInstant(), st: model.Status{Core: model.CoreStarting, HasSubscriptions: true, TUNAvailable: true}}
	was := api.Settings()
	next := was
	next.GlobalShortcut = "CmdOrCtrl+Shift+S"
	if err := api.UpdateSettings(was, next); err != nil {
		t.Fatal(err)
	}
	_, p, tt := newTrayPanelTester(t, api, true)
	on := true
	for _, tc := range []struct {
		label, tip string
		turn       func(turning bool)
	}{
		{"系统代理", "CmdOrCtrl+Shift+S", func(turning bool) {
			if p.pendingProxy = nil; turning {
				p.pendingProxy = &on
			}
		}},
		{"TUN 模式", "接管系统全部流量", func(turning bool) {
			if api.st.TUNChanging = ""; turning {
				api.st.TUNChanging = "on"
			}
		}},
	} {
		for _, turning := range []bool{false, true, false} {
			tip := tc.tip
			if turning {
				tip = "正在开启…"
			}
			tc.turn(turning)
			tt.Frame()
			info, ok := tt.AccessByRole(ui.RoleSwitch, tc.label)
			if !ok || info.Disabled == turning || info.Mixed != turning || info.Description != tip {
				t.Errorf("%s, turning %v: found %v, disabled %v, mixed %v, tooltip %q, want %q",
					tc.label, turning, ok, info.Disabled, info.Mixed, info.Description, tip)
			}
		}
	}
}

// TestTrayPanelCancelsItsOwnStart: a start asked for here is cancelled by the
// next click, also while the status still says stopped, and the one after
// that starts again. The cancel does not wait in the host's queue.
func TestTrayPanelCancelsItsOwnStart(t *testing.T) {
	api := newTraySlowAPI()
	if err := api.Fake.StopCore(); err != nil {
		t.Fatal(err)
	}
	h, tt := newSlowPanel(t, api)
	trayClick(t, tt, "内核开关")
	waitCall(t, api.starts, "StartCore")
	for _, want := range []string{"正在连接…", "再点一次可取消"} {
		if !tt.HasText(want) {
			t.Fatalf("no %q while starting: %q", want, tt.Texts())
		}
	}
	trayClick(t, tt, "内核开关")
	waitCall(t, api.cancels, "CancelStart")
	if h.jobs != 1 || len(api.stops) != 0 {
		t.Fatalf("jobs %d, stops %d: the cancel went the wrong way", h.jobs, len(api.stops))
	}
	if tt.HasText("正在连接…") {
		t.Fatalf("still connecting after the cancel: %q", tt.Texts())
	}
	trayClick(t, tt, "内核开关")
	waitCall(t, api.starts, "StartCore again")
}

// TestTrayPanelRetryStart: 重试 is the same start as the core's switch's:
// either shows in the whole panel, and is asked for once.
func TestTrayPanelRetryStart(t *testing.T) {
	for _, first := range []string{"重试", "内核开关"} {
		api := newTraySlowAPI()
		api.coreError = "内核异常退出"
		if err := api.Fake.StopCore(); err != nil {
			t.Fatal(err)
		}
		h, tt := newSlowPanel(t, api)
		trayClick(t, tt, first)
		waitCall(t, api.starts, "StartCore")
		if _, ok := tt.AccessByRole(ui.RoleButton, "重试"); ok {
			t.Errorf("after %s: 重试 can be clicked again", first)
		}
		if info, _ := tt.AccessByRole(ui.RoleSwitch, "内核开关"); !info.Mixed || !tt.HasText("正在连接…") || !tt.HasText("再点一次可取消") {
			t.Errorf("after %s: mixed %v, %q", first, info.Mixed, tt.Texts())
		}
		trayClick(t, tt, "内核开关")
		waitCall(t, api.cancels, "CancelStart")
		if h.jobs != 1 {
			t.Errorf("after %s: %d jobs, want the start alone", first, h.jobs)
		}
	}
}
