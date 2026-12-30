package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"lanflow/internal/controller"
	"lanflow/internal/model"
)

// TestGroupDelayProgressive checks that a group test reports each node as
// it finishes (docs/design.md §5.2 组内测速: 结果逐个出现) instead of all at
// the end, and that nested groups and DIRECT/REJECT are not tested.
func TestGroupDelayProgressive(t *testing.T) {
	h := newHarness(t, nil)
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	var mu sync.Mutex
	var asked []string
	h.ctrl.mu.Lock()
	h.ctrl.delayFn = func(name string) (int, error) {
		mu.Lock()
		asked = append(asked, name)
		mu.Unlock()
		switch name {
		case "东京 03":
			<-release // keeps one node pending while the others finish
			return 0, errors.New("timeout")
		case "美国 05":
			return 250, nil
		}
		return 80, nil
	}
	h.ctrl.mu.Unlock()

	done := make(chan error, 1)
	go func() { done <- h.s.TestGroupDelay("节点选择") }()

	// 香港 01 and 美国 05 finish at once and must show up while 东京 03 is
	// still being tested.
	if !waitFor(func() bool {
		px := h.s.Proxies()
		hk, us, jp := px.Proxies["香港 01"], px.Proxies["美国 05"], px.Proxies["东京 03"]
		return hk.Delay == 80 && !hk.Testing && us.Delay == 250 && !us.Testing && jp.Testing
	}) {
		t.Fatalf("results did not appear one by one: %+v", h.s.Proxies().Proxies)
	}
	select {
	case err := <-done:
		t.Fatalf("TestGroupDelay returned before every node finished: %v", err)
	default:
	}
	close(release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("TestGroupDelay: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("TestGroupDelay did not return")
	}
	px := h.s.Proxies()
	if jp := px.Proxies["东京 03"]; jp.Testing || jp.Delay != -1 {
		t.Fatalf("failed node should show 超时 (-1) and not testing: %+v", jp)
	}
	for n, p := range px.Proxies {
		if p.Testing {
			t.Fatalf("%s still marked testing after the group test", n)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	slices.Sort(asked)
	if want := []string{"东京 03", "美国 05", "香港 01"}; !slices.Equal(asked, want) {
		t.Fatalf("tested %v, want only the group's nodes %v", asked, want)
	}
	if err := h.s.TestGroupDelay("不存在"); err == nil {
		t.Fatal("unknown group should fail")
	}
}

// TestAllDelaysProgressive checks 全部测速 goes node by node as well and
// leaves no testing flag behind.
func TestAllDelaysProgressive(t *testing.T) {
	h := newHarness(t, nil)
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var asked []string
	h.ctrl.mu.Lock()
	h.ctrl.delayFn = func(name string) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, name)
		return 10 * (len(asked) + 1), nil
	}
	h.ctrl.mu.Unlock()
	if err := h.s.TestAllDelays(); err != nil {
		t.Fatal(err)
	}
	px := h.s.Proxies()
	for _, n := range []string{"香港 01", "东京 03", "美国 05"} {
		if p := px.Proxies[n]; p.Testing || p.Delay <= 0 {
			t.Fatalf("%s after 全部测速: %+v", n, p)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	slices.Sort(asked)
	if want := []string{"东京 03", "美国 05", "香港 01"}; !slices.Equal(asked, want) {
		t.Fatalf("tested %v, want %v", asked, want)
	}
}

func TestProxyProviders(t *testing.T) {
	h := newHarness(t, func(h *harness) {
		h.ctrl.pprovs = map[string]controller.ProxyProvider{
			"机场": {Name: "机场", Type: "Proxy", VehicleType: "HTTP", TestURL: "https://www.gstatic.com/generate_204",
				Proxies:          []controller.Proxy{{Name: "香港 01"}, {Name: "东京 03"}},
				UpdatedAt:        time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
				SubscriptionInfo: &controller.SubscriptionInfo{Upload: 1, Download: 2, Total: 10, Expire: 1800000000}},
			"自建": {Name: "自建", Type: "Proxy", VehicleType: "File", Proxies: []controller.Proxy{{Name: "美国 05"}}},
		}
		for _, n := range []string{"香港 01", "东京 03", "美国 05"} {
			delete(h.ctrl.proxies, n) // GET /proxies does not list them
		}
	})
	if h.s.ProxyProviders() != nil && len(h.s.ProxyProviders()) != 0 {
		t.Fatal("providers before start")
	}
	if err := h.s.UpdateProxyProvider("机场"); !errors.Is(err, errCoreNotRunning) {
		t.Fatalf("update while stopped: %v", err)
	}
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	provs := h.s.ProxyProviders()
	if len(provs) != 2 || provs[0].Name != "机场" || provs[1].Name != "自建" { // sorted by name
		t.Fatalf("providers: %+v", provs)
	}
	ap := provs[0]
	if !slices.Equal(ap.Proxies, []string{"香港 01", "东京 03"}) || ap.VehicleType != "HTTP" || ap.Total != 10 || ap.Download != 2 ||
		ap.Expire.Unix() != 1800000000 || ap.UpdatedAt.Year() != 2026 || ap.TestURL == "" {
		t.Fatalf("provider fields: %+v", ap)
	}
	if provs[1].Total != 0 || !provs[1].Expire.IsZero() {
		t.Fatalf("provider without subscription info: %+v", provs[1])
	}
	if err := h.s.UpdateProxyProvider("机场"); err != nil {
		t.Fatal(err)
	}
	if err := h.s.HealthCheckProvider("自建"); err != nil {
		t.Fatal(err)
	}
	if err := h.s.UpdateProxyProvider("没有"); err == nil {
		t.Fatal("unknown provider should fail")
	}
	if err := h.s.HealthCheckProvider("没有"); err == nil {
		t.Fatal("unknown provider should fail")
	}
	h.ctrl.mu.Lock()
	defer h.ctrl.mu.Unlock()
	if !slices.Equal(h.ctrl.pupdated, []string{"机场"}) || !slices.Equal(h.ctrl.pchecked, []string{"自建"}) {
		t.Fatalf("controller calls: updated %v checked %v", h.ctrl.pupdated, h.ctrl.pchecked)
	}
	for _, p := range h.s.ProxyProviders() {
		if p.Updating || p.Checking {
			t.Fatalf("busy flag left behind: %+v", p)
		}
	}
}

// TestOwnProvidersHidden: what the core lists as providers for the
// configuration itself and for Lanflow's hidden group is not among the user's;
// a group with nodes of its own is (配置内).
func TestOwnProvidersHidden(t *testing.T) {
	h := newHarness(t, func(h *harness) {
		h.ctrl.pprovs = map[string]controller.ProxyProvider{
			"机场":       {Name: "机场", VehicleType: "HTTP"},
			"default":  {Name: "default", VehicleType: "Compatible", Proxies: []controller.Proxy{{Name: "香港 01"}}},
			probeGroup: {Name: probeGroup, VehicleType: "Compatible", Proxies: []controller.Proxy{{Name: "香港 01"}}},
			"节点选择":     {Name: "节点选择", VehicleType: "Compatible", Proxies: []controller.Proxy{{Name: "香港 01"}}},
		}
	})
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range h.s.ProxyProviders() {
		names = append(names, p.Name)
	}
	if want := []string{"机场", "节点选择"}; !slices.Equal(names, want) {
		t.Errorf("providers %q, want %q", names, want)
	}
}

// TestProvidersRead: the snapshot tells whether the providers could be read,
// also where none of them is the user's, and a change of that is announced.
func TestProvidersRead(t *testing.T) {
	h := newHarness(t, func(h *harness) {
		h.ctrl.pprovs = map[string]controller.ProxyProvider{
			"default":  {Name: "default", VehicleType: "Compatible", Proxies: []controller.Proxy{{Name: "香港 01"}}},
			probeGroup: {Name: probeGroup, VehicleType: "Compatible", Proxies: []controller.Proxy{{Name: "香港 01"}}},
		}
	})
	if h.s.Proxies().ProvidersRead {
		t.Error("read before the core ran")
	}
	startCore(t, h)
	if n := len(h.s.ProxyProviders()); n != 0 || !h.s.Proxies().ProvidersRead {
		t.Errorf("%d providers, read: %v", n, h.s.Proxies().ProvidersRead)
	}
	for _, c := range []struct {
		err  error
		says bool
	}{{errors.New("no answer"), true}, {errors.New("no answer"), false}, {nil, true}, {nil, false}} {
		time.Sleep(2 * coalesceWindow) // what was announced before has gone out
		h.ctrl.hook(func(f *fakeCtrl) { f.pprovErr = c.err })
		var said atomic.Bool
		off := h.s.OnChange(func(tp Topic) {
			if tp == TopicProxies {
				said.Store(true)
			}
		})
		h.s.refreshProxyProvidersCtx(context.Background())
		time.Sleep(2 * coalesceWindow)
		off()
		if read := h.s.Proxies().ProvidersRead; read != (c.err == nil) || said.Load() != c.says {
			t.Errorf("error %v: read %v, announced %v, want %v", c.err, read, said.Load(), c.says)
		}
	}
}

// TestUIStatePersists checks the expanded-group state survives a restart
// (docs/design.md §5.2 展开状态) without touching the rest of the settings.
func TestUIStatePersists(t *testing.T) {
	h := newHarness(t, nil)
	if got := h.s.UIState(); len(got.OpenGroups) != 0 || got.ProxyGrid {
		t.Fatalf("fresh UI state: %+v", got)
	}
	u := model.UIState{OpenGroups: map[string]bool{"节点选择": false, "流媒体": true}, ProxyGrid: true,
		ProxySort: "delay", ProxyHideTimeout: true, ProxyProvidersOpen: true}
	if err := h.s.SaveUIState(u); err != nil {
		t.Fatal(err)
	}
	u.OpenGroups["流媒体"] = false // the service keeps its own copy
	got := h.s.UIState()
	if !got.ProxyGrid || !got.OpenGroups["流媒体"] || got.OpenGroups["节点选择"] {
		t.Fatalf("UIState after save: %+v", got)
	}
	set, err := loadSettings(h.dir)
	if err != nil {
		t.Fatal(err)
	}
	if !set.UI.ProxyGrid || !set.UI.OpenGroups["流媒体"] || set.MixedPort != 7890 ||
		set.UI.ProxySort != "delay" || !set.UI.ProxyHideTimeout || !set.UI.ProxyProvidersOpen {
		t.Fatalf("settings on disk: %+v", set.UI)
	}
	if h.ctrl.reloads != 0 {
		t.Fatal("saving UI state must not reload the core")
	}

	// A settings page saving the snapshot it opened with (older UI state)
	// keeps the UI state chosen since.
	stale := h.s.Settings()
	stale.UI = model.UIState{}
	stale.MixedPort = 7891
	if err := h.s.SaveSettings(stale); err != nil {
		t.Fatal(err)
	}
	if got := h.s.UIState(); got.ProxySort != "delay" || !got.ProxyGrid {
		t.Fatalf("SaveSettings rolled back the UI state: %+v", got)
	}
	if set, _ := loadSettings(h.dir); set.UI.ProxySort != "delay" || set.MixedPort != 7891 {
		t.Fatalf("on disk after SaveSettings: port %d ui %+v", set.MixedPort, set.UI)
	}
}

// TestFixAndUnfixAutoGroup 验证非 selector（url-test）分组的固定节点、测速不覆盖固定、
// 不写入 selections.json 以及取消固定恢复自动选择。
func TestFixAndUnfixAutoGroup(t *testing.T) {
	h := newHarness(t, nil)
	h.ctrl.mu.Lock()
	h.ctrl.proxies["自动选择"] = controller.Proxy{
		Name: "自动选择",
		Type: "URLTest",
		Now:  "香港 01",
		All:  []string{"香港 01", "东京 03", "美国 05"},
	}
	if g, ok := h.ctrl.proxies["GLOBAL"]; ok {
		g.All = append(g.All, "自动选择")
		h.ctrl.proxies["GLOBAL"] = g
	}
	h.ctrl.mu.Unlock()

	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}

	findAuto := func() model.ProxyGroup {
		for _, g := range h.s.Proxies().Groups {
			if g.Name == "自动选择" {
				return g
			}
		}
		t.Fatal("自动选择 group missing")
		return model.ProxyGroup{}
	}

	// 1. 固定选择「东京 03」。
	if err := h.s.SelectProxy("自动选择", "东京 03"); err != nil {
		t.Fatalf("SelectProxy on url-test: %v", err)
	}
	if g := findAuto(); g.Now != "东京 03" || g.Fixed != "东京 03" {
		t.Fatalf("after fix: now=%q fixed=%q, want 东京 03", g.Now, g.Fixed)
	}
	// 非 selector 分组不写入 selections.json。
	h.s.selMu.Lock()
	if got := h.s.loadSelectionsLocked()[h.s.selectionKey()]["自动选择"]; got != "" {
		h.s.selMu.Unlock()
		t.Fatalf("url-test fixed choice should not be persisted in selections.json, got %q", got)
	}
	h.s.selMu.Unlock()

	// 2. 分组测速完成后，已固定节点仍保持不变。
	if err := h.s.TestGroupDelay("自动选择"); err != nil {
		t.Fatalf("TestGroupDelay: %v", err)
	}
	if g := findAuto(); g.Now != "东京 03" || g.Fixed != "东京 03" {
		t.Fatalf("after TestGroupDelay: now=%q fixed=%q, want 东京 03", g.Now, g.Fixed)
	}

	// 3. 取消固定后，Fixed 清空。
	if err := h.s.UnfixProxy("自动选择"); err != nil {
		t.Fatalf("UnfixProxy: %v", err)
	}
	if g := findAuto(); g.Fixed != "" {
		t.Fatalf("after UnfixProxy: fixed=%q, want empty", g.Fixed)
	}
}

// TestSnapshotDropsStaleFixed：固定节点被订阅更新删掉后，内核仍从 cache.db 报告 fixed，
// 但实际已回到自动选择，快照不应再显示为已固定。
func TestSnapshotDropsStaleFixed(t *testing.T) {
	raw := map[string]controller.Proxy{
		"GLOBAL": {Name: "GLOBAL", Type: "Selector", Now: "自动选择", All: []string{"自动选择", "故障转移"}},
		"自动选择":   {Name: "自动选择", Type: "URLTest", Now: "东京 03", Fixed: "已删除节点", All: []string{"香港 01", "东京 03"}},
		"故障转移":   {Name: "故障转移", Type: "Fallback", Now: "香港 01", Fixed: "香港 01", All: []string{"香港 01", "东京 03"}},
		"香港 01":  {Name: "香港 01", Type: "Shadowsocks"},
		"东京 03":  {Name: "东京 03", Type: "Shadowsocks"},
	}
	snap := buildSnapshot(raw, nil, "")
	for _, g := range snap.Groups {
		switch g.Name {
		case "自动选择":
			if g.Fixed != "" {
				t.Errorf("stale fixed kept: %q", g.Fixed)
			}
		case "故障转移":
			if g.Fixed != "香港 01" {
				t.Errorf("valid fixed dropped: %q", g.Fixed)
			}
		}
	}
}

// TestRefreshCleansStaleFixedAndNotifiesFallback 验证：
//  1. 刷新快照发现自动组固定节点已不在成员列表时，不自动发 UnfixProxy 写请求（避免部分 provider 未就绪误清与并发竞态），
//     但视图快照会过滤掉该失效 Fixed；
//  2. 固定节点不可用并由内核回退到其他节点（Fixed != Now）时，仅在状态跃迁时发一次应用内 Toast 提醒，避免轮询刷屏。
func TestRefreshCleansStaleFixedAndNotifiesFallback(t *testing.T) {
	h := newHarness(t, nil)
	h.ctrl.mu.Lock()
	h.ctrl.proxies["自动选择"] = controller.Proxy{
		Name:  "自动选择",
		Type:  "URLTest",
		Now:   "东京 03",
		Fixed: "已删除节点",
		All:   []string{"香港 01", "东京 03"},
	}
	if g, ok := h.ctrl.proxies["GLOBAL"]; ok {
		g.All = append(g.All, "自动选择")
		h.ctrl.proxies["GLOBAL"] = g
	}
	h.ctrl.mu.Unlock()

	// 可控时钟：验证同一固定节点反复回退时的提醒冷却。
	var clockMu sync.Mutex
	clock := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	h.s.d.now = func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return clock
	}
	advance := func(d time.Duration) {
		clockMu.Lock()
		clock = clock.Add(d)
		clockMu.Unlock()
	}

	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}

	// 1. StartCore 首次刷新及后续轮询均不应自动调用 UnfixProxy，内核 Fixed 保持原样，视图快照已过滤。
	h.s.refreshProxies()
	h.ctrl.mu.Lock()
	unfixedCount := len(h.ctrl.unfixed)
	ctrlFixed := h.ctrl.proxies["自动选择"].Fixed
	h.ctrl.mu.Unlock()
	if unfixedCount != 0 || ctrlFixed != "已删除节点" {
		t.Fatalf("refresh should not auto-unfix stale fixed: unfixed=%d ctrlFixed=%q", unfixedCount, ctrlFixed)
	}
	for _, g := range h.s.Proxies().Groups {
		if g.Name == "自动选择" && g.Fixed != "" {
			t.Fatalf("snapshot should filter stale fixed, got %q", g.Fixed)
		}
	}

	// 清空启动阶段可能产生的其他通知。
	_ = h.s.TakeNotices()

	// 2. 模拟「香港 01」被固定但不可用，内核回退到「东京 03」（Fixed != Now）。
	h.ctrl.mu.Lock()
	p := h.ctrl.proxies["自动选择"]
	p.Fixed = "香港 01"
	p.Now = "东京 03"
	h.ctrl.proxies["自动选择"] = p
	h.ctrl.mu.Unlock()

	h.s.refreshProxies()
	ns := h.s.TakeNotices()
	if len(ns) != 1 || ns[0].Event != EvFixedSwitched || ns[0].System ||
		!strings.Contains(ns[0].Title, "自动选择") ||
		!strings.Contains(ns[0].Detail, "香港 01") ||
		!strings.Contains(ns[0].Title, "东京 03") {
		t.Fatalf("fallback notices = %+v, want 1 toast naming group/fixed/now", ns)
	}

	// 连续轮询刷新且状态未变时，不应重复弹通知。
	h.s.refreshProxies()
	if ns := h.s.TakeNotices(); len(ns) != 0 {
		t.Fatalf("duplicate fallback notices on poll: %+v", ns)
	}

	setNow := func(now string) {
		h.ctrl.mu.Lock()
		p := h.ctrl.proxies["自动选择"]
		p.Now = now
		h.ctrl.proxies["自动选择"] = p
		h.ctrl.mu.Unlock()
		h.s.refreshProxies()
	}

	// 恢复正常（Now == Fixed）时不提醒。
	setNow("香港 01")
	if ns := h.s.TakeNotices(); len(ns) != 0 {
		t.Fatalf("unexpected notice on recovery: %+v", ns)
	}

	// 节点抖动：冷却期内同一固定节点再次回退，不重复提醒。
	advance(5 * time.Minute)
	setNow("东京 03")
	if ns := h.s.TakeNotices(); len(ns) != 0 {
		t.Fatalf("flapping re-fallback within cooldown notices = %+v, want none", ns)
	}

	// 冷却期过后再次恢复又回退，应重新提醒一次。
	setNow("香港 01")
	advance(fixedFallbackCooldown)
	setNow("东京 03")
	if ns := h.s.TakeNotices(); len(ns) != 1 {
		t.Fatalf("re-fallback after cooldown notices = %+v, want 1", ns)
	}

	// 更换固定目标不受冷却限制。
	h.ctrl.mu.Lock()
	p = h.ctrl.proxies["自动选择"]
	p.Fixed = "东京 03"
	p.Now = "香港 01"
	h.ctrl.proxies["自动选择"] = p
	h.ctrl.mu.Unlock()
	h.s.refreshProxies()
	if ns := h.s.TakeNotices(); len(ns) != 1 || !strings.Contains(ns[0].Detail, "东京 03") {
		t.Fatalf("new fixed target notices = %+v, want 1 naming 东京 03", ns)
	}

	// 取消固定后重新固定同一节点是新操作，立即提醒。
	h.ctrl.mu.Lock()
	p = h.ctrl.proxies["自动选择"]
	p.Fixed = ""
	h.ctrl.proxies["自动选择"] = p
	h.ctrl.mu.Unlock()
	h.s.refreshProxies()
	_ = h.s.TakeNotices()
	h.ctrl.mu.Lock()
	p = h.ctrl.proxies["自动选择"]
	p.Fixed = "东京 03"
	h.ctrl.proxies["自动选择"] = p
	h.ctrl.mu.Unlock()
	h.s.refreshProxies()
	if ns := h.s.TakeNotices(); len(ns) != 1 {
		t.Fatalf("refix after unfix notices = %+v, want 1", ns)
	}
}

// TestStaleFixedGuardsAndHiddenFallbackNotice 验证：
//  1. proxy-provider 尚未加载完成（All 仅含 COMPATIBLE）或成员已加载但 Now 仍为 COMPATIBLE 占位态时，
//     不误调 UnfixProxy、不弹「回退到 COMPATIBLE」Toast，且不误清既有回退去重记录；
//  2. Hidden 隐藏自动组发生回退时，不弹出令用户困惑的 Toast 提醒；
//  3. 固定节点不在成员列表时，多次轮询也不自动发起 UnfixProxy 写请求。
func TestStaleFixedGuardsAndHiddenFallbackNotice(t *testing.T) {
	h := newHarness(t, nil)
	h.ctrl.mu.Lock()
	h.ctrl.proxies["自动选择"] = controller.Proxy{
		Name:  "自动选择",
		Type:  "URLTest",
		Now:   "COMPATIBLE",
		Fixed: "香港 01",
		All:   []string{"COMPATIBLE"},
	}
	h.ctrl.proxies["隐藏自动组"] = controller.Proxy{
		Name:   "隐藏自动组",
		Type:   "URLTest",
		Now:    "东京 03",
		Fixed:  "香港 01",
		All:    []string{"香港 01", "东京 03"},
		Hidden: true,
	}
	if g, ok := h.ctrl.proxies["GLOBAL"]; ok {
		g.All = append(g.All, "自动选择", "隐藏自动组")
		h.ctrl.proxies["GLOBAL"] = g
	}
	// 代理集合成员清单仍包含固定目标时，说明组成员快照可能暂缺该节点，不应过早提醒。
	h.ctrl.mu.Unlock()
	h.ctrl.provide("机场订阅", "香港 01", "东京 03")

	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}

	// 1. provider 未加载完（只有 COMPATIBLE）：不应调用 UnfixProxy，内核 Fixed 保留，且不弹回退 Toast。
	h.ctrl.mu.Lock()
	if len(h.ctrl.unfixed) != 0 || h.ctrl.proxies["自动选择"].Fixed != "香港 01" {
		h.ctrl.mu.Unlock()
		t.Fatalf("unloaded provider group should not be unfixed: unfixed=%v fixed=%q", h.ctrl.unfixed, h.ctrl.proxies["自动选择"].Fixed)
	}
	h.ctrl.mu.Unlock()
	for _, n := range h.s.TakeNotices() {
		if strings.Contains(n.Title, "隐藏自动组") || strings.Contains(n.Title, "自动选择") {
			t.Fatalf("unloaded or hidden group should not emit fallback toast: %+v", n)
		}
	}

	// 1b. All 已含真实成员（含被固定节点）但 Now 仍为占位 COMPATIBLE（REV-009）：不得误弹「回退到 COMPATIBLE」Toast。
	h.ctrl.mu.Lock()
	p := h.ctrl.proxies["自动选择"]
	p.Now = "COMPATIBLE"
	p.All = []string{"香港 01", "东京 03"}
	h.ctrl.proxies["自动选择"] = p
	h.ctrl.mu.Unlock()
	h.s.refreshProxies()
	if ns := h.s.TakeNotices(); len(ns) != 0 {
		t.Fatalf("COMPATIBLE placeholder Now should not emit fallback toast: %+v", ns)
	}

	// 真实回退到「东京 03」弹一次 Toast 后，若短暂出现 Now == COMPATIBLE 占位态再回到「东京 03」，不应重复弹 Toast。
	h.ctrl.mu.Lock()
	p = h.ctrl.proxies["自动选择"]
	p.Now = "东京 03"
	h.ctrl.proxies["自动选择"] = p
	h.ctrl.mu.Unlock()
	h.s.refreshProxies()
	if ns := h.s.TakeNotices(); len(ns) != 1 {
		t.Fatalf("first real fallback notices = %+v, want 1", ns)
	}
	h.ctrl.mu.Lock()
	p = h.ctrl.proxies["自动选择"]
	p.Now = "COMPATIBLE"
	h.ctrl.proxies["自动选择"] = p
	h.ctrl.mu.Unlock()
	h.s.refreshProxies()
	if ns := h.s.TakeNotices(); len(ns) != 0 {
		t.Fatalf("transient COMPATIBLE should not emit toast: %+v", ns)
	}
	h.ctrl.mu.Lock()
	p = h.ctrl.proxies["自动选择"]
	p.Now = "东京 03"
	h.ctrl.proxies["自动选择"] = p
	h.ctrl.mu.Unlock()
	h.s.refreshProxies()
	if ns := h.s.TakeNotices(); len(ns) != 0 {
		t.Fatalf("transient COMPATIBLE should preserve dedup state, got duplicate toast: %+v", ns)
	}

	// 1c. 多 provider 部分成员快照（All 暂缩为仅含回退节点「东京 03」，但 raw.Fixed 仍为「香港 01」）：
	// buildSnapshot 会清空展示 Fixed，但通知去重记录不得被误删；成员补齐后不应重复弹 Toast。
	h.ctrl.mu.Lock()
	p = h.ctrl.proxies["自动选择"]
	p.All = []string{"东京 03"}
	p.Now = "东京 03"
	p.Fixed = "香港 01"
	h.ctrl.proxies["自动选择"] = p
	h.ctrl.mu.Unlock()
	h.s.refreshProxies()
	if ns := h.s.TakeNotices(); len(ns) != 0 {
		t.Fatalf("partial member snapshot should not emit toast: %+v", ns)
	}
	h.ctrl.mu.Lock()
	p = h.ctrl.proxies["自动选择"]
	p.All = []string{"香港 01", "东京 03"}
	h.ctrl.proxies["自动选择"] = p
	h.ctrl.mu.Unlock()
	h.s.refreshProxies()
	if ns := h.s.TakeNotices(); len(ns) != 0 {
		t.Fatalf("partial member snapshot should preserve dedup state, got duplicate toast: %+v", ns)
	}

	// 真实取消固定（raw.Fixed == ""）后应释放去重，重新固定并回退时再次提醒一次。
	h.ctrl.mu.Lock()
	p = h.ctrl.proxies["自动选择"]
	p.Fixed = ""
	h.ctrl.proxies["自动选择"] = p
	h.ctrl.mu.Unlock()
	h.s.refreshProxies()
	if ns := h.s.TakeNotices(); len(ns) != 0 {
		t.Fatalf("unfix should not emit toast: %+v", ns)
	}
	h.ctrl.mu.Lock()
	p = h.ctrl.proxies["自动选择"]
	p.Fixed = "香港 01"
	p.Now = "东京 03"
	h.ctrl.proxies["自动选择"] = p
	h.ctrl.mu.Unlock()
	h.s.refreshProxies()
	if ns := h.s.TakeNotices(); len(ns) != 1 {
		t.Fatalf("after real unfix and re-fix fallback, notices = %+v, want 1", ns)
	}

	// provider 加载出真实节点并恢复到「香港 01」后，快照正常显示「香港 01」已固定。
	h.ctrl.mu.Lock()
	p = h.ctrl.proxies["自动选择"]
	p.Now = "香港 01"
	h.ctrl.proxies["自动选择"] = p
	h.ctrl.mu.Unlock()
	h.s.refreshProxies()
	foundFixed := ""
	for _, g := range h.s.Proxies().Groups {
		if g.Name == "自动选择" {
			foundFixed = g.Fixed
		}
	}
	if foundFixed != "香港 01" {
		t.Fatalf("after provider loaded: fixed = %q, want 香港 01", foundFixed)
	}

	// 3. 即使固定节点不在成员列表，多次轮询刷新也不自动调用 UnfixProxy。
	h.ctrl.mu.Lock()
	p = h.ctrl.proxies["自动选择"]
	p.Fixed = "已删除节点"
	p.Now = "东京 03"
	h.ctrl.proxies["自动选择"] = p
	h.ctrl.mu.Unlock()

	h.s.refreshProxies()
	h.s.refreshProxies()
	h.s.refreshProxies()
	h.ctrl.mu.Lock()
	gotCalls := len(h.ctrl.unfixed)
	h.ctrl.mu.Unlock()
	if gotCalls != 0 {
		t.Fatalf("refresh should never auto-call UnfixProxy, got %d calls", gotCalls)
	}
}

// TestRefreshNotifiesWhenFixedNodeDisappearsFromProvider 验证：固定节点已从完整代理集合成员列表消失，
// 自动组当前回退到其他有效节点时应提醒一次；刷新不得擅自取消内核固定状态，也不得轮询刷屏。
func TestRefreshNotifiesWhenFixedNodeDisappearsFromProvider(t *testing.T) {
	h := newHarness(t, nil)
	h.ctrl.mu.Lock()
	group := h.ctrl.proxies["自动选择"]
	group.Now = "东京 03"
	group.Fixed = "已删除节点"
	group.All = []string{"东京 03"}
	h.ctrl.proxies["自动选择"] = group
	h.ctrl.mu.Unlock()
	h.ctrl.provide("机场订阅", "东京 03")
	h.s.setProviderBusy("机场订阅", "update")

	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	if notices := h.s.TakeNotices(); len(notices) != 0 {
		t.Fatalf("provider update in progress should defer missing-node notice: %+v", notices)
	}
	h.s.setProviderBusy("机场订阅", "")
	h.s.refreshProxies()

	notices := h.s.TakeNotices()
	if len(notices) != 1 || notices[0].Event != EvFixedSwitched || notices[0].System ||
		!strings.Contains(notices[0].Title, "自动选择") ||
		!strings.Contains(notices[0].Detail, "已删除节点") ||
		!strings.Contains(notices[0].Title, "东京 03") {
		t.Fatalf("missing fixed node notices = %+v, want one fallback toast naming group/fixed/now", notices)
	}

	h.s.refreshProxies()
	if notices := h.s.TakeNotices(); len(notices) != 0 {
		t.Fatalf("duplicate notice after polling: %+v", notices)
	}

	h.ctrl.mu.Lock()
	fixed := h.ctrl.proxies["自动选择"].Fixed
	unfixed := len(h.ctrl.unfixed)
	h.ctrl.mu.Unlock()
	if fixed != "已删除节点" || unfixed != 0 {
		t.Fatalf("refresh changed kernel fixed state: fixed=%q unfix calls=%d", fixed, unfixed)
	}
}

// TestDelayPriorityLastUsedFirst verifies that delay checks test the user's
// last-used node (and its direct dialer-proxy hop) before other nodes, keep
// direct nodes ahead of relay nodes, include provider-only nodes, and exclude
// built-in pseudo proxies.
func TestDelayPriorityLastUsedFirst(t *testing.T) {
	h := newHarness(t, func(h *harness) {
		h.ctrl.proxies = map[string]controller.Proxy{
			"DIRECT":      {Name: "DIRECT", Type: "Direct"},
			"REJECT":      {Name: "REJECT", Type: "Reject"},
			"REJECT-DROP": {Name: "REJECT-DROP", Type: "RejectDrop"},
			"PASS":        {Name: "PASS", Type: "Pass"},
			"PASS-RULE":   {Name: "PASS-RULE", Type: "PassRule"},
			"COMPATIBLE":  {Name: "COMPATIBLE", Type: "Compatible"},
			"香港 01":       {Name: "香港 01", Type: "Shadowsocks"},
			"普通直连":        {Name: "普通直连", Type: "Shadowsocks"},
			"直连前置":        {Name: "直连前置", Type: "Shadowsocks"},
			"链式出口":        {Name: "链式出口", Type: "Shadowsocks"},
			"次级链式":        {Name: "次级链式", Type: "Shadowsocks"},
			"自动选择":        {Name: "自动选择", Type: "URLTest", Now: "香港 01", All: []string{"香港 01", "普通直连", "直连前置"}},
			"节点选择":        {Name: "节点选择", Type: "Selector", Now: "香港 01", All: []string{"自动选择", "香港 01", "普通直连", "直连前置", "链式出口", "次级链式", "集合节点", "COMPATIBLE", "PASS", "PASS-RULE", "REJECT-DROP"}},
			"GLOBAL":      {Name: "GLOBAL", Type: "Selector", Now: "节点选择", All: []string{"DIRECT", "REJECT", "自动选择", "节点选择"}},
		}
		h.ctrl.provide("订阅集合", "集合节点")
	})
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	h.s.rememberSelection("节点选择", "链式出口")
	h.s.mu.Lock()
	h.s.state.dialers = dialerMap{
		nodes: map[string]string{
			"链式出口": "直连前置",
			"次级链式": "直连前置",
		},
	}
	h.s.mu.Unlock()

	want := h.s.currentSelections()
	tier1, rest, found := h.s.prioritizedDelayNodes(want, "")
	if !found {
		t.Fatal("expected found=true for all nodes")
	}
	if !slices.Equal(tier1, []string{"直连前置", "链式出口"}) {
		t.Fatalf("tier1 = %v, want [直连前置 链式出口]", tier1)
	}
	for _, builtin := range []string{"DIRECT", "REJECT", "REJECT-DROP", "PASS", "PASS-RULE", "COMPATIBLE"} {
		if slices.Contains(tier1, builtin) || slices.Contains(rest, builtin) {
			t.Fatalf("builtin proxy %q leaked into delay order: tier1=%v rest=%v", builtin, tier1, rest)
		}
	}
	provIdx := slices.Index(rest, "集合节点")
	relayIdx := slices.Index(rest, "次级链式")
	if provIdx < 0 {
		t.Fatalf("provider-only node missing from rest: %v", rest)
	}
	if relayIdx < 0 || provIdx >= relayIdx || slices.Index(rest, "普通直连") >= relayIdx || slices.Index(rest, "香港 01") >= relayIdx {
		t.Fatalf("expected direct nodes before relay node in rest=%v", rest)
	}

	gTier1, gRest, gFound := h.s.prioritizedDelayNodes(want, "节点选择")
	if !gFound || !slices.Equal(gTier1, []string{"直连前置", "链式出口"}) {
		t.Fatalf("group order tier1=%v found=%v, want [直连前置 链式出口] true", gTier1, gFound)
	}
	if !slices.Contains(gRest, "集合节点") || slices.Index(gRest, "普通直连") >= slices.Index(gRest, "次级链式") {
		t.Fatalf("group order rest=%v", gRest)
	}

	// Verify startup auto-check completes tier1 before starting any node in rest.
	var mu sync.Mutex
	var events []string
	h.ctrl.hook(func(f *fakeCtrl) {
		f.delayCtxFn = func(_ context.Context, name string) (int, error) {
			mu.Lock()
			events = append(events, "start:"+name)
			mu.Unlock()
			time.Sleep(5 * time.Millisecond)
			mu.Lock()
			events = append(events, "done:"+name)
			mu.Unlock()
			return 42, nil
		}
	})
	h.s.runAutoDelayCheck("startup")

	mu.Lock()
	lastTier1Done := max(slices.Index(events, "done:直连前置"), slices.Index(events, "done:链式出口"))
	if lastTier1Done < 0 {
		evCopy := slices.Clone(events)
		mu.Unlock()
		t.Fatalf("tier1 nodes did not finish: %v", evCopy)
	}
	for i, ev := range events {
		if strings.HasPrefix(ev, "start:") && ev != "start:直连前置" && ev != "start:链式出口" && i < lastTier1Done {
			evCopy := slices.Clone(events)
			mu.Unlock()
			t.Fatalf("non-tier1 node %s started before tier1 completed: %v", ev, evCopy)
		}
	}
	mu.Unlock()

	// Verify TestAllDelays and TestGroupDelay cover all testable nodes without built-ins.
	var tested []string
	h.ctrl.hook(func(f *fakeCtrl) {
		f.delayCtxFn = func(_ context.Context, name string) (int, error) {
			mu.Lock()
			tested = append(tested, name)
			mu.Unlock()
			return 55, nil
		}
	})
	if err := h.s.TestAllDelays(); err != nil {
		t.Fatalf("TestAllDelays: %v", err)
	}
	if err := h.s.TestGroupDelay("节点选择"); err != nil {
		t.Fatalf("TestGroupDelay: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if slices.Contains(tested, "COMPATIBLE") || slices.Contains(tested, "PASS") || !slices.Contains(tested, "集合节点") {
		t.Fatalf("unexpected tested set: %v", tested)
	}
}

// TestAutoDelayRecoveryWithoutSystemProxy covers the three recovery paths when
// System Proxy and TUN are both off:
//
//	A. startup finds all nodes timed out, retries once, and recovers;
//	B. offline boot without a baseline recovers on network-up with DNS flush;
//	C. reopening the window from tray (SetBackground(false)) retests timed-out
//	   nodes immediately and respects foreground cooldown afterwards.
func TestAutoDelayRecoveryWithoutSystemProxy(t *testing.T) {
	n := newNetHarness(t)
	ctrl := newHealCtrl(n.ctrl)
	n.s.d.ctrl = ctrl
	n.s.autoDelay.enabled.Store(true)
	// The retry never comes by itself: stage A sets it off, once the network
	// is back. A short delay would race with that on a busy machine.
	n.s.autoDelay.mu.Lock()
	n.s.autoDelay.retryDelay = time.Hour
	n.s.autoDelay.mu.Unlock()

	// Remember a last-used node distinct from the core's default Now (东京 03).
	n.s.rememberSelection("节点选择", "香港 01")

	allNodes := []string{"香港 01", "东京 03", "美国 05"}
	setAllTimeout := func() {
		n.ctrl.mu.Lock()
		for _, name := range allNodes {
			p := n.ctrl.proxies[name]
			p.History = []controller.DelayHistory{{Time: time.Now(), Delay: 0}}
			n.ctrl.proxies[name] = p
		}
		n.ctrl.mu.Unlock()
		n.s.refreshProxies()
	}
	setAllTimeout()

	var callsMu sync.Mutex
	var calls []string
	var failCalls atomic.Bool
	failCalls.Store(true)
	n.ctrl.hook(func(f *fakeCtrl) {
		f.delayFn = func(name string) (int, error) {
			callsMu.Lock()
			calls = append(calls, name)
			callsMu.Unlock()
			if failCalls.Load() {
				return 0, errors.New("network unreachable")
			}
			return 65, nil
		}
	})
	resetCalls := func() {
		callsMu.Lock()
		calls = nil
		callsMu.Unlock()
	}

	// Stage A: StartCore with system proxy off and unreachable network triggers
	// startup auto-check; once network becomes reachable, the single backoff
	// retry recovers every node with the last-used node tested first.
	if err := n.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	if n.s.Status().SystemProxy || n.s.Status().TUN {
		t.Fatalf("expected system proxy and TUN off, got %+v", n.s.Status())
	}
	// The retry is set only after the startup check has ended with every
	// node timed out, so no test of it is still under way.
	var retry *time.Timer
	if !waitFor(func() bool {
		n.s.autoDelay.mu.Lock()
		defer n.s.autoDelay.mu.Unlock()
		retry = n.s.autoDelay.retryTimer
		return retry != nil
	}) {
		callsMu.Lock()
		defer callsMu.Unlock()
		t.Fatalf("startup auto-check did not schedule a retry: calls=%v", calls)
	}
	failCalls.Store(false)
	retry.Reset(0)
	if !waitFor(func() bool {
		px := n.s.Proxies()
		for _, name := range allNodes {
			if px.Proxies[name].Delay <= 0 {
				return false
			}
		}
		return true
	}) {
		t.Fatalf("retry did not recover node delays: %+v", n.s.Proxies().Proxies)
	}
	callsMu.Lock()
	if calls[0] != "香港 01" {
		t.Fatalf("expected last-used node 香港 01 first, got %v", calls)
	}
	callsMu.Unlock()

	// Stage B: Simulate offline boot (zero baseline) followed by network coming
	// online: DNS cache is flushed and timed-out nodes are recovered automatically.
	setAllTimeout()
	n.s.nw.mu.Lock()
	n.s.nw.base = netSnap{}
	n.s.nw.mu.Unlock()
	ctrl.reset()
	resetCalls()

	n.s.NetworkChanged()
	n.s.runPendingRecheck()
	flushDNS, _, _ := ctrl.counts()
	if flushDNS != 1 {
		t.Fatalf("expected DNS flush when baseline transitions from unknown to ready, got %d", flushDNS)
	}
	if !waitFor(func() bool {
		px := n.s.Proxies()
		for _, name := range allNodes {
			if px.Proxies[name].Delay <= 0 {
				return false
			}
		}
		return true
	}) {
		t.Fatalf("network recovery did not retest timed-out nodes: %+v", n.s.Proxies().Proxies)
	}
	callsMu.Lock()
	if len(calls) == 0 || calls[0] != "香港 01" {
		t.Fatalf("expected network recovery to test 香港 01 first, got %v", calls)
	}
	callsMu.Unlock()

	// Stage C: Nodes turn timed-out while hidden in tray without system proxy;
	// opening the window (SetBackground(false)) recovers them automatically and
	// a second immediate foreground toggle hits the cooldown.
	setAllTimeout()
	resetCalls()
	n.s.SetBackground(true)
	n.s.SetBackground(false)
	if !waitFor(func() bool {
		px := n.s.Proxies()
		for _, name := range allNodes {
			if px.Proxies[name].Delay <= 0 {
				return false
			}
		}
		return true
	}) {
		t.Fatalf("foreground recovery did not retest timed-out nodes: %+v", n.s.Proxies().Proxies)
	}
	callsMu.Lock()
	if len(calls) == 0 || calls[0] != "香港 01" {
		t.Fatalf("expected foreground recovery to test 香港 01 first, got %v", calls)
	}
	callsMu.Unlock()

	// Reopening immediately inside cooldown should not trigger another sweep.
	resetCalls()
	n.s.SetBackground(true)
	n.s.SetBackground(false)
	time.Sleep(40 * time.Millisecond)
	callsMu.Lock()
	if len(calls) != 0 {
		t.Fatalf("expected foreground cooldown to skip duplicate sweep, got %v", calls)
	}
	callsMu.Unlock()
}
