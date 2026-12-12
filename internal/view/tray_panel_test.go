package view

import (
	"fmt"
	"strings"
	"testing"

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
	extra  []*mygo.MenuItem
}

func (h *panelTestHost) hostAPI() app.API { return h.api }
func (h *panelTestHost) mac() bool        { return h.macOS }
func (h *panelTestHost) runJob(job func() error, _ string) {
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

	for _, want := range []string{"运行中", "127.0.0.1:7890", "内核", "系统代理", "TUN 模式", "规则", "全局", "直连", "节点选择", "我的机场", "终端命令", "反馈", "打开", "退出"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in tray panel texts: %q", want, tt.Texts())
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
	if err := tt.Click("反馈"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("打开"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("退出"); err != nil {
		t.Fatal(err)
	}
	if len(h.opened) != 2 || h.opened[0] != OpenFeedback || h.opened[1] != "" || h.quits != 1 {
		t.Fatalf("footer actions opened=%v quits=%d", h.opened, h.quits)
	}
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

func TestTrayPanelStoppedAndConsentBanner(t *testing.T) {
	api := fake.NewInstant()
	if err := api.StopCore(); err != nil {
		t.Fatal(err)
	}
	h, p, tt := newTrayPanelTester(t, api, false)
	consentClicked := false
	h.extra = []*mygo.MenuItem{{
		Label:   "待授权：claude…",
		ToolTip: "claude 请求修改模式",
		Click:   func(*mygo.MenuItem, *mygo.Window) { consentClicked = true },
	}}
	tt.Frame()
	if !tt.HasText("内核未启动") || !tt.HasText("待授权：claude…") {
		t.Fatalf("expected stopped state and consent banner: %q", tt.Texts())
	}
	if err := tt.Click("处理"); err != nil {
		t.Fatal(err)
	}
	if !consentClicked {
		t.Fatal("clicking consent banner did not invoke item handler")
	}
	if err := tt.Click("启动内核"); err != nil {
		t.Fatal(err)
	}
	if api.Status().Core != model.CoreRunning {
		t.Fatalf("core state = %v, want running", api.Status().Core)
	}
	_ = p
}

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
	quitRect, ok := tt.Find("退出")
	if !ok || quitRect.Y+quitRect.H > 550 {
		t.Fatalf("footer 退出 rect = %+v (ok=%v), want visible inside 550 height", quitRect, ok)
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
