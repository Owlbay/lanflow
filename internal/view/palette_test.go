package view

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/settings"
)

func TestPaletteOpensAndNavigates(t *testing.T) {
	_, s, tt := newTest(t)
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
	_, s, tt := newTest(t)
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
	api, s, tt := newTest(t)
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
	_, s, tt := newTest(t)
	s.OpenSearch()
	tt.Frame()
	tt.Type("zzqq")
	click(t, tt, "在「日志」中搜索「zzqq」")
	if s.Page() != env.Logs || !tt.HasText("没有匹配“zzqq”的日志") {
		t.Fatalf("page %s, texts %q", s.Page(), tt.Texts())
	}
}

func TestPaletteArrowKeys(t *testing.T) {
	_, s, tt := newTest(t)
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
	_, s, tt := newTest(t)
	s.OpenSearch()
	tt.Frame()
	tt.Type("节点选择")
	if !tt.HasText("选择 ·") || tt.HasText("Selector") {
		t.Fatalf("expected localized group type in palette, got %q", tt.Texts())
	}
}

func TestPalettePageShortcutsFollowSidebarOrder(t *testing.T) {
	api, s, tt := newTest(t)
	s.OpenSearch()
	tt.Frame()

	pageSubs := func(items []palItem) map[string]string {
		got := map[string]string{}
		for _, it := range items {
			if it.group == palPages {
				got[it.title] = it.sub
			}
		}
		return got
	}

	// fake.NewInstant starts with CaptureEnabled=true: 抓包 takes ⌘6.
	subsOn := pageSubs(s.pal.items)
	if subsOn["聚合订阅"] != "⌘4" || subsOn["连接"] != "⌘5" || subsOn["抓包"] != "⌘6" ||
		subsOn["日志"] != "⌘7" || subsOn["网络"] != "⌘9" || subsOn["统计"] != "" || subsOn["检测"] != "" || subsOn["设置"] != "⌘," {
		t.Fatalf("capture on page shortcuts = %#v", subsOn)
	}

	// Disable Capture and reopen palette: 抓包 disappears, shifting 日志–统计.
	set := api.Settings()
	set.CaptureEnabled = false
	if err := api.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	s.pal.open = false
	tt.Frame()
	s.OpenSearch()
	tt.Frame()
	subsOff := pageSubs(s.pal.items)
	if subsOff["聚合订阅"] != "⌘4" || subsOff["连接"] != "⌘5" || subsOff["日志"] != "⌘6" ||
		subsOff["统计"] != "⌘9" || subsOff["检测"] != "" || subsOff["设置"] != "⌘," {
		t.Fatalf("capture off page shortcuts = %#v", subsOff)
	}
	if _, has := subsOff["抓包"]; has {
		t.Fatalf("capture should be omitted when off: %#v", subsOff)
	}

	// Non-Mac uses Ctrl+ prefix.
	winShell := New(fake.NewInstant(), Options{Windows: true, Sync: true})
	t.Cleanup(winShell.Close)
	winItems := winShell.palItems(ui.Services{})
	winSubs := pageSubs(winItems)
	if winSubs["概览"] != "Ctrl+1" || winSubs["设置"] != "Ctrl+," {
		t.Fatalf("windows page shortcuts = %#v", winSubs)
	}
}

func TestPaletteToggleTheme(t *testing.T) {
	api, s, tt := newTest(t)
	want := []struct {
		app   string
		toast string
	}{
		{"light", "已切换主题为浅色"},
		{"dark", "已切换主题为深色"},
		{"system", "已切换主题为跟随系统"},
	}
	for _, tc := range want {
		s.OpenSearch()
		tt.Frame()
		tt.Type("切换主题")
		tt.Key(0, ui.KeyEnter)
		if got := api.Settings().Appearance; got != tc.app {
			t.Fatalf("appearance = %q, want %q", got, tc.app)
		}
		if !tt.HasText(tc.toast) {
			t.Fatalf("missing theme toast %q in %q", tc.toast, tt.Texts())
		}
	}
}

func TestPaletteCopyTerminalCommand(t *testing.T) {
	api, s, tt := newTest(t)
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
	api, s, tt := newTest(t)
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
	_, s, tt := newTest(t)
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
	api, s, tt := newTest(t)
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
	click(t, tt, "重置")
	if tot := api.TrafficStats(model.StatsToday).Totals; tot.Upload+tot.Download != 0 {
		t.Fatalf("traffic stats total = %d after reset, want 0", tot.Upload+tot.Download)
	}
	if !tt.HasText("统计已重置") {
		t.Fatalf("reset toast missing: %q", tt.Texts())
	}
}

func TestPaletteRuleTestAndLeakCheckArgs(t *testing.T) {
	api, s, tt := newTest(t)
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
	api, s, tt := newTest(t)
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
