package view

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/view/env"
	"lanflow/internal/view/hotkey"
	"lanflow/internal/view/settings"
)

func TestPaletteOpensAndNavigates(t *testing.T) {
	_, s, tt := newSketch(t)
	tt.Key(ui.Cmd, ui.KeyK)
	if !s.pal.open || !tt.HasText("页面") || !tt.HasText("开关系统代理") {
		t.Fatalf("⌘K did not open the search: %q", tt.Texts())
	}
	tt.Type("统计")
	tt.Key(0, ui.KeyEnter)
	if s.pal.open || s.Page() != env.Stats {
		t.Fatalf("Enter on 统计: open %v, page %s", s.pal.open, s.Page())
	}
}

func TestPaletteSettingsRowRevealed(t *testing.T) {
	_, s, tt := newSketch(t)
	s.OpenSearch()
	tt.Frame()
	tt.Type("fake-ip-filter")
	if !tt.HasText("Fake-IP 排除") {
		t.Fatalf("config key did not find the row: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	sp := s.getPage(env.Settings).(*settings.Page)
	if s.Page() != env.Settings || sp.Tab() != "dns" {
		t.Fatalf("page %s tab %s", s.Page(), sp.Tab())
	}
	if p := env.RevealPending(); p != "" {
		t.Errorf("the row was not revealed: %q pending", p)
	}
}

func TestPaletteSelectsNode(t *testing.T) {
	api, s, tt := newSketch(t)
	main := api.Proxies().Groups[0]
	target := ""
	for _, n := range main.All {
		if n != main.Now && api.Proxies().Proxies[n].Type != "Selector" && !strings.Contains(n, "自动") {
			target = n
			break
		}
	}
	if target == "" {
		t.Skip("no other node in the main group")
	}
	s.OpenSearch()
	tt.Frame()
	tt.Type(target)
	tt.Key(0, ui.KeyEnter)
	if now := api.Proxies().Groups[0].Now; now != target {
		t.Fatalf("main group now %q, want %q (texts %q)", now, target, tt.Texts())
	}
}

func TestPaletteSearchInPage(t *testing.T) {
	_, s, tt := newSketch(t)
	s.OpenSearch()
	tt.Frame()
	tt.Type("zzqq")
	click(t, tt, "在「日志」中搜索「zzqq」")
	if s.Page() != env.Logs || !tt.HasText("没有匹配“zzqq”的日志") {
		t.Fatalf("page %s, texts %q", s.Page(), tt.Texts())
	}
}

func TestPaletteArrowKeys(t *testing.T) {
	_, s, tt := newSketch(t)
	s.OpenSearch()
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyUp)
	if s.pal.sel != 1 {
		t.Fatalf("sel %d after ↓↓↑", s.pal.sel)
	}
	tt.Key(0, ui.KeyEnter)
	if s.Page() != env.Order[1] {
		t.Fatalf("Enter on the second item opened %s", s.Page())
	}
}

func TestPalFilter(t *testing.T) {
	items := []palItem{
		{group: palSettings, title: "DNS 劫持", match: "dns 劫持 dns-hijack"},
		{group: palPages, title: "日志", match: "日志 logs"},
		{group: palActions, title: "清空 DNS 缓存", match: "清空 dns 缓存 flush dns cache"},
		{group: palNodes, title: "DNS", match: "dns"},
	}
	if got := palFilter(items, ""); len(got) != 2 {
		t.Fatalf("empty query keeps pages and actions: %+v", got)
	}
	got := palFilter(items, "dns")
	if len(got) != 3 || got[0].title != "DNS" {
		t.Fatalf("an exact title comes first: %+v", got)
	}
	if got := palFilter(items, "flush cache"); len(got) != 1 || got[0].group != palActions {
		t.Fatalf("every word must match: %+v", got)
	}
}

// Every page has its title key, for matching in both languages.
func TestPalettePageTitleKeys(t *testing.T) {
	for _, p := range env.Order {
		if _, ok := pageTitleKeys[p]; !ok {
			t.Errorf("page %s has no entry in pageTitleKeys", p)
		}
	}
}

func TestPaletteGroupUsesLocalizedTypeName(t *testing.T) {
	_, s, tt := newSketch(t)
	s.OpenSearch()
	tt.Frame()
	tt.Type("节点选择")
	if !tt.HasText("选择 ·") || tt.HasText("Selector") {
		t.Fatalf("expected localized group type in palette, got %q", tt.Texts())
	}
}

// TestPalettePages: the pages come in the sidebar's order, 抓包 only while the
// sidebar has it, and with nothing beside their names.
func TestPalettePages(t *testing.T) {
	api, s, tt := newSketch(t)
	check := func(want ...string) {
		t.Helper()
		s.OpenSearch()
		tt.Frame()
		var got []string
		for _, it := range s.pal.items {
			if it.group != palPages {
				continue
			}
			got = append(got, it.title)
			if it.sub != "" {
				t.Errorf("%s has a note: %q", it.title, it.sub)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("pages %q, want %q", got, want)
		}
		s.pal.open = false
		tt.Frame()
	}
	// fake.NewInstant starts with CaptureEnabled=true.
	check("概览", "代理", "订阅", "聚合订阅", "连接", "抓包", "日志", "规则", "网络", "统计", "检测", "设置", "消息")
	set := api.Settings()
	set.CaptureEnabled = false
	if err := api.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	check("概览", "代理", "订阅", "聚合订阅", "连接", "日志", "规则", "网络", "统计", "检测", "设置", "消息")
}

// TestPaletteSettingsShowTheirTab: a setting shows only the tab it is on,
// also when its section is what was searched for.
func TestPaletteSettingsShowTheirTab(t *testing.T) {
	_, s, tt := newSketch(t)
	s.OpenSearch()
	tt.Frame()
	subs := map[string]string{}
	for _, it := range s.pal.items {
		if it.group == palSettings {
			subs[it.title] = it.sub
			if strings.Contains(it.sub, "›") {
				t.Errorf("%s: %q", it.title, it.sub)
			}
		}
	}
	for title, want := range map[string]string{"外观": "主题配置", "Fake-IP 排除": "DNS", "备份": "同步", "常规": ""} {
		if got, ok := subs[title]; !ok || got != want {
			t.Errorf("%s shows %q (%v), want %q", title, got, ok, want)
		}
	}
	tt.Type("延迟测试")
	if !tt.HasText("测速超时") {
		t.Errorf("a section's name does not find its rows: %q", tt.Texts())
	}
}

// TestPaletteActionNotes: what the settings of the global shortcuts say of an
// action is about pressing its keys, and no note in the search; the order in
// which the modes take turns is one.
func TestPaletteActionNotes(t *testing.T) {
	check := func(t *testing.T, s *Shell) {
		t.Helper()
		notes := map[string]string{}
		for _, it := range s.palItems(ui.Services{}) {
			if it.group == palActions {
				notes[it.title] = it.sub
			}
		}
		for _, a := range model.ShortcutActions {
			want := ""
			if a == model.ShortcutCycleMode {
				want = "规则 → 全局 → 直连 → 规则"
			}
			if got := notes[hotkey.ActionName(a)]; got != want {
				t.Errorf("%s: note %q, want %q", hotkey.ActionName(a), got, want)
			}
		}
	}
	_, s, _ := newTest(t)
	check(t, s)
	mobileLooks(t, func(t *testing.T) {
		_, s, _ := newTabletTest(t, 1180, 820)
		check(t, s)
	})
}

// TestPaletteCoreQuiet: starting and stopping the core from the search show
// in the sidebar's status, without a toast.
func TestPaletteCoreQuiet(t *testing.T) {
	api, s, tt := newSketch(t)
	for _, step := range []struct{ action, state string }{{"停止内核", "未连接"}, {"启动内核", "没有应用走代理"}} {
		s.OpenSearch()
		tt.Frame()
		tt.Type(step.action)
		tt.Key(0, ui.KeyEnter)
		settleToast(tt)
		if !hasExact(tt, step.state) {
			t.Errorf("after %s (%s): %q", step.action, api.Status().Core, tt.Texts())
		}
		if tt.HasText("内核已停止") || tt.HasText("内核已启动") {
			t.Errorf("%s shows a toast: %q", step.action, tt.Texts())
		}
	}
}

func TestPaletteToggleTheme(t *testing.T) {
	api, s, tt := newSketch(t)
	for _, want := range []string{"light", "dark", "system"} {
		s.OpenSearch()
		tt.Frame()
		tt.Type("切换主题")
		tt.Key(0, ui.KeyEnter)
		if got := api.Settings().Appearance; got != want {
			t.Fatalf("appearance = %q, want %q", got, want)
		}
		if tt.HasText("已切换主题") {
			t.Fatalf("a toast for what the window shows: %q", tt.Texts())
		}
	}
}

func TestPaletteCopyTerminalCommand(t *testing.T) {
	api, s, tt := newSketch(t)
	s.OpenSearch()
	tt.Frame()
	tt.Type("复制终端代理命令")
	tt.Key(0, ui.KeyEnter)
	want := env.ShellCommandFor(api.Status().MixedPort, "darwin").Cmd
	if got := tt.Clipboard(); got != want {
		t.Fatalf("clipboard = %q, want %q", got, want)
	}
	if !tt.HasText("已复制") {
		t.Fatalf("copy toast missing: %q", tt.Texts())
	}
}

func TestPaletteToggleCapture(t *testing.T) {
	api, s, tt := newSketch(t)
	if api.CaptureStatus().Enabled {
		t.Fatal("capture should start disabled")
	}
	s.OpenSearch()
	tt.Frame()
	tt.Type("开启抓包")
	tt.Key(0, ui.KeyEnter)
	if !api.CaptureStatus().Enabled {
		t.Fatal("capture should be enabled after 开启抓包")
	}
	if !tt.HasText("已开启抓包") {
		t.Fatalf("missing toast after 开启抓包: %q", tt.Texts())
	}

	s.OpenSearch()
	tt.Frame()
	tt.Type("关闭抓包")
	tt.Key(0, ui.KeyEnter)
	if api.CaptureStatus().Enabled {
		t.Fatal("capture should be disabled after 关闭抓包")
	}
	if !tt.HasText("已关闭抓包") {
		t.Fatalf("missing toast after 关闭抓包: %q", tt.Texts())
	}
}

func TestPaletteExportDiagnostics(t *testing.T) {
	_, s, tt := newSketch(t)
	orig := exportDiagnostics
	t.Cleanup(func() { exportDiagnostics = orig })
	var calledWith *env.Env
	exportDiagnostics = func(e *env.Env) { calledWith = e }

	s.OpenSearch()
	tt.Frame()
	tt.Type("导出诊断包")
	tt.Key(0, ui.KeyEnter)
	if calledWith != s.env {
		t.Fatalf("exportDiagnostics called with %v, want %v", calledWith, s.env)
	}
}

func TestPaletteResetTrafficStats(t *testing.T) {
	api, s, tt := newSketch(t)
	if tot := api.TrafficStats(model.StatsToday).Totals; tot.Upload+tot.Download == 0 {
		t.Fatal("fake should start with traffic stats")
	}
	s.OpenSearch()
	tt.Frame()
	tt.Type("重置流量统计")
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("重置统计？") {
		t.Fatalf("confirmation dialog missing: %q", tt.Texts())
	}
	answer(t, tt, "重置")
	if tot := api.TrafficStats(model.StatsToday).Totals; tot.Upload+tot.Download != 0 {
		t.Fatalf("traffic stats total = %d after reset, want 0", tot.Upload+tot.Download)
	}
	if !tt.HasText("统计已重置") {
		t.Fatalf("reset toast missing: %q", tt.Texts())
	}
}

func TestPaletteRuleTestAndLeakCheckArgs(t *testing.T) {
	api, s, tt := newSketch(t)
	items := s.palItems(ui.Services{})
	find := func(title string) palItem {
		t.Helper()
		for _, it := range items {
			if it.group == palActions && it.title == title {
				return it
			}
		}
		t.Fatalf("action %q not found in palette items", title)
		return palItem{}
	}

	find("规则测试").run()
	if s.Page() != env.Rules || s.args[env.Rules] != "test" {
		t.Fatalf("规则测试 navigated to %s with arg %q, want rules/test", s.Page(), s.args[env.Rules])
	}
	find("运行泄漏检查").run()
	if s.Page() != env.Probe || s.args[env.Probe] != "leak" {
		t.Fatalf("运行泄漏检查 navigated to %s with arg %q, want probe/leak", s.Page(), s.args[env.Probe])
	}
	tt.Frame() // the page runs 本机泄漏, and nothing else
	if len(api.LeakCheck().Items) == 0 || len(api.Probe().IP) != 0 || len(api.Probe().Unlock) != 0 {
		t.Fatalf("运行泄漏检查 ran: %+v, %+v", api.LeakCheck(), api.Probe())
	}

	// End-to-end through the palette UI.
	s.navigate(env.Overview, "")
	tt.Frame()
	s.OpenSearch()
	tt.Frame()
	tt.Type("规则测试")
	tt.Key(0, ui.KeyEnter)
	if s.Page() != env.Rules {
		t.Fatalf("UI 规则测试 opened %s, want rules", s.Page())
	}
}

func TestPaletteBatchUpdateProviders(t *testing.T) {
	api, s, tt := newSketch(t)
	beforeProxy := api.ProxyProviders()[0].UpdatedAt
	beforeRule := api.RuleProviders()[0].UpdatedAt

	s.OpenSearch()
	tt.Frame()
	tt.Type("批量更新代理集合")
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("代理集合已更新") {
		t.Fatalf("missing toast after 批量更新代理集合: %q", tt.Texts())
	}
	if !api.ProxyProviders()[0].UpdatedAt.After(beforeProxy) && time.Since(api.ProxyProviders()[0].UpdatedAt) > time.Minute {
		t.Fatalf("proxy provider UpdatedAt not refreshed: %v", api.ProxyProviders()[0].UpdatedAt)
	}

	s.OpenSearch()
	tt.Frame()
	tt.Type("批量更新规则集")
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("规则集已更新") {
		t.Fatalf("missing toast after 批量更新规则集: %q", tt.Texts())
	}
	if !api.RuleProviders()[0].UpdatedAt.After(beforeRule) && time.Since(api.RuleProviders()[0].UpdatedAt) > time.Minute {
		t.Fatalf("rule provider UpdatedAt not refreshed: %v", api.RuleProviders()[0].UpdatedAt)
	}
}

// TestPaletteClearLogs: 清空日志 empties the core's log as its page does: the
// lines go at once, 撤销 brings them back, and only after it is the log empty.
func TestPaletteClearLogs(t *testing.T) {
	api, s, tt := newSketch(t)
	n := len(api.Logs())
	if n == 0 {
		t.Fatal("no lines to clear")
	}
	clearLogs := func() {
		t.Helper()
		s.OpenSearch()
		tt.Frame()
		tt.Type("清空日志")
		tt.Key(0, ui.KeyEnter)
		settleToast(tt)
	}
	const undo = "撤销|删除"
	clearLogs()
	if !tt.HasText(i18n.T(undo)) || len(api.Logs()) != n {
		t.Fatalf("%d lines of %d, no way back: %q", len(api.Logs()), n, tt.Texts())
	}
	s.navigate(env.Logs, "")
	tt.Frame()
	if !tt.HasText(i18n.T("暂无日志")) {
		t.Fatalf("the page shows them still: %q", tt.Texts())
	}
	click(t, tt, i18n.T(undo))
	tt.Frame()
	if tt.HasText(i18n.T("暂无日志")) || len(api.Logs()) != n {
		t.Fatalf("taken back: %d lines of %d: %q", len(api.Logs()), n, tt.Texts())
	}
	tt.Move(600, 300) // off the notification, whose time it stops
	clearLogs()
	pass(tt, 8*time.Second)
	tt.Frame()
	if len(api.Logs()) != 0 {
		t.Fatalf("%d lines are left", len(api.Logs()))
	}
}

// oldChain is the fake whose core still has the group and the node of a chain
// that is off the list.
type oldChain struct{ *fake.Fake }

func (a oldChain) Proxies() model.ProxySnapshot {
	px := a.Fake.Proxies()
	node := profile.ChainCloneName("gone", 2)
	px.Proxies = maps.Clone(px.Proxies)
	px.Proxies[node] = model.Proxy{Name: node, Type: "Trojan"}
	px.Groups = append(slices.Clone(px.Groups), model.ProxyGroup{Name: "旧链路", Type: model.GroupSelect, Now: node, All: []string{node}})
	return px
}

// TestPaletteChainNames: a chain's group says its path, as in 代理, and no
// node made of a chain (profile.ChainClonePrefix) is named.
func TestPaletteChainNames(t *testing.T) {
	api := oldChain{fake.NewInstant()}
	if _, err := api.SetProxyChains([]model.ProxyChain{{Name: "公司出口", Enabled: true, Hops: []string{"香港 01", "东京 03"}}}); err != nil {
		t.Fatal(err)
	}
	s := New(api, Options{Mac: true})
	t.Cleanup(s.Close)
	subs := map[string]string{}
	for _, it := range s.palItems(ui.Services{}) {
		if strings.Contains(strings.ToUpper(it.title+it.sub+it.match), profile.ChainClonePrefix) {
			t.Errorf("an internal name in %q %q", it.title, it.sub)
		}
		if it.group == palGroups {
			subs[it.title] = it.sub
		}
	}
	for group, want := range map[string]string{"公司出口": "选择 · 香港 01 → 东京 03", "旧链路": "选择 · 1 个节点"} {
		if subs[group] != want {
			t.Errorf("%s: %q, want %q", group, subs[group], want)
		}
	}
}

// TestProtoNames: the search and the tray write a node's type as the rest of
// the interface does (env.ProtoName), not as the core.
func TestProtoNames(t *testing.T) {
	s := New(fake.NewInstant(), Options{Mac: true})
	t.Cleanup(s.Close)
	var types []string
	for _, it := range s.palItems(ui.Services{}) {
		if it.group == palNodes {
			typ, _, _ := strings.Cut(it.sub, " · ")
			types = append(types, typ)
		}
	}
	types = append(types, trayNodeMeta("香港 01", model.Proxy{Type: "Vmess"}, false), trayNodeMeta("香港 02", model.Proxy{Type: "Vless"}, false))
	if !slices.Contains(types, "VMess") || !slices.Contains(types, "VLESS") || slices.Contains(types, "Vmess") || slices.Contains(types, "Vless") {
		t.Errorf("types %q", types)
	}
}
