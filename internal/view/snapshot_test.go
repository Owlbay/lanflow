package view

import (
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// snapshot is one frame to render: a page, an optional navigation arg
// and a preparation step that drives the UI (or the fake) into a state.
type snapshot struct {
	name string
	page env.Page
	arg  string
	prep func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester)
}

// snapshots lists every page plus the key states a design review needs:
// dialogs, empty states, errors, toasts, 检测 in each of its states, the
// stats dimensions and the topology hover (docs/design.md §11).
var snapshots = []snapshot{
	// Pages as the fake starts them: core running, three subscriptions.
	{name: "overview", page: env.Overview},
	// Two rule groups through one node: one arc, one list entry.
	{name: "overview-merged", page: env.Overview, prep: func(t *testing.T, api *fake.Fake, _ *Shell, _ *ui.Tester) {
		if err := api.SelectProxy("流媒体", "东京 03"); err != nil {
			t.Fatal(err)
		}
	}},
	{name: "proxies", page: env.Proxies},
	{name: "subs", page: env.Subs},
	// The aggregate subscription editor (docs/aggregate.md), on each tab.
	{name: "aggregate-empty", page: env.Aggregate},
	{name: "aggregate-list", page: env.Aggregate, prep: aggregateSaved},
	{name: "subs-aggregate", page: env.Subs, prep: aggregatePrep()},
	{name: "subs-aggregate-preview", page: env.Subs, prep: aggregatePrep("生成配置")},
	{name: "subs-aggregate-advanced", page: env.Subs, prep: aggregatePrep("高级模式", "生成配置")},
	{name: "subs-aggregate-yaml", page: env.Subs, prep: aggregatePrep("生成配置", "YAML")},
	{name: "subs-aggregate-groups", page: env.Subs, prep: aggregateScrolled("节点导入", "节点管理", "常用服务", "规则管理")},
	{name: "conns", page: env.Conns},
	{name: "capture", page: env.Capture},
	{name: "capture-detail", page: env.Capture, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, "login.example.com/oauth/token")
		time.Sleep(50 * time.Millisecond)
		tt.Frame()
		click(t, tt, i18n.T("请求体"))
	}},
	{name: "capture-editor", page: env.Capture, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.T("选择…"))
	}},
	{name: "conns-detail", page: env.Conns, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, "www.google.com:443")
	}},
	{name: "conns-closed", page: env.Conns, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.T("已关闭"))
	}},
	{name: "conns-topology", page: env.Conns, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.T("拓扑"))
	}},
	{name: "conns-topology-hover", page: env.Conns, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.T("拓扑"))
		tt.Frame()
		if r, ok := tt.Find(i18n.T("网络拓扑")); ok {
			// Hover the middle of the first column (the device nodes).
			tt.Move(r.X+r.W*0.08, r.Y+r.H*0.5)
			tt.Frame()
		}
	}},
	{name: "logs", page: env.Logs},
	{name: "rules", page: env.Rules},
	{name: "rules-add", page: env.Rules, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.T("添加规则"))
	}},
	{name: "rules-test", page: env.Rules, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.T("测试…"))
	}},
	{name: "net", page: env.Net},
	{name: "net-connectivity", page: env.Net, prep: clickOnly("连通性")},
	{name: "net-dns", page: env.Net, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, "DNS")
		tt.Frame()
		click(t, tt, i18n.T("查询"))
	}},
	{name: "stats", page: env.Stats},
	{name: "stats-domain", page: env.Stats, prep: clickOnly("域名")},
	{name: "stats-process", page: env.Stats, prep: clickOnly("进程")},
	{name: "stats-rule", page: env.Stats, prep: clickSegment("规则")},
	{name: "stats-proxy", page: env.Stats, prep: clickSegment("代理|统计")},
	{name: "stats-country", page: env.Stats, prep: clickOnly("地区")},
	{name: "stats-inbound", page: env.Stats, prep: clickOnly("入站")},
	{name: "stats-today", page: env.Stats, prep: clickOnly("今天")},
	{name: "stats-empty", page: env.Stats, prep: func(t *testing.T, api *fake.Fake, _ *Shell, _ *ui.Tester) {
		if err := api.ResetTrafficStats(); err != nil {
			t.Fatal(err)
		}
	}},
	{name: "probe", page: env.Probe, prep: showProbe(fake.ProbeNotRun)}, // 未检测
	{name: "probe-running", page: env.Probe, prep: showProbe(fake.ProbeInProgress)},
	{name: "probe-one", page: env.Probe, prep: showProbe(fake.ProbeOneAddress)},
	{name: "probe-one-end", page: env.Probe, prep: showProbe(fake.ProbeOneAddress, "", "")},
	{name: "probe-mixed", page: env.Probe, prep: showProbe(fake.ProbeMixed)},
	{name: "probe-mixed-end", page: env.Probe, prep: showProbe(fake.ProbeMixed, "", "")},
	{name: "probe-leak-stale", page: env.Probe, prep: showProbe(fake.ProbeLeakStale)},
	{name: "probe-stale", page: env.Probe, prep: showStale()},
	{name: "probe-stale-end", page: env.Probe, prep: showStale("", "")},
	{name: "probe-leak-notice", page: env.Probe, prep: showProbe(fake.ProbeLeakNotice)},
	{name: "probe-lists-pending", page: env.Probe, prep: showProbe(fake.ProbeListsPending)},
	{name: "probe-one-open", page: env.Probe, prep: showProbe(fake.ProbeOneAddress, "DNS 对比", "网络类型", "风险")},
	{name: "probe-one-open-more", page: env.Probe, prep: showProbe(fake.ProbeOneAddress, "数据来源", "登记与路由", "")},
	{name: "probe-two", page: env.Probe, prep: showProbe(fake.ProbeTwoAddresses)},
	{name: "probe-two-end", page: env.Probe, prep: showProbe(fake.ProbeTwoAddresses, "")},
	{name: "probe-failed", page: env.Probe, prep: showProbe(fake.ProbeSourcesFailed)},
	{name: "probe-one-stopped", page: env.Probe, prep: probeThenStop("WebRTC")},
	{name: "probe-stopped", page: env.Probe, prep: stopCore},
	{name: "probe-missing", page: env.Probe, prep: missingNode},
	{name: "settings-general", page: env.Settings, arg: "general"},
	{name: "settings-proxy", page: env.Settings, arg: "proxy"},
	{name: "settings-dns", page: env.Settings, arg: "dns"},
	{name: "settings-sniffer", page: env.Settings, arg: "sniffer"},
	{name: "settings-override", page: env.Settings, arg: "override"},
	{name: "settings-kernel", page: env.Settings, arg: "kernel"},
	{name: "settings-advanced", page: env.Settings, arg: "advanced"},
	{name: "settings-sync", page: env.Settings, arg: "sync"},

	// Dialogs.
	{name: "dialog-import", page: env.Subs, arg: "import-url"},
	{name: "dialog-edit-sub", page: env.Subs, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.Tf("更多 %s", "备用机场"))
		if err := tt.ChooseMenuItem(i18n.T("编辑…")); err != nil {
			t.Fatal(err)
		}
	}},
	{name: "dialog-view-config", page: env.Subs, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.Tf("更多 %s", "备用机场"))
		if err := tt.ChooseMenuItem(i18n.T("查看配置")); err != nil {
			t.Fatal(err)
		}
	}},
	{name: "dialog-delete-sub", page: env.Subs, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.Tf("更多 %s", "备用机场"))
		if err := tt.ChooseMenuItem(i18n.T("删除…")); err != nil {
			t.Fatal(err)
		}
	}},
	{name: "dialog-invalid-config", page: env.Subs, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.Tf("更多 %s", "备用机场"))
		if err := tt.ChooseMenuItem(i18n.T("使用此订阅")); err != nil {
			t.Fatal(err)
		}
	}},
	{name: "dialog-override-editor", page: env.Settings, arg: "override:global"},
	{name: "dialog-runtime-config", page: env.Settings, arg: "override", prep: clickOnly("查看…")},
	{name: "dialog-atrust", page: env.Settings, arg: "tun", prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		clickScrolled(t, tt, i18n.T("配置…"))
	}},
	{name: "dialog-bypass", page: env.Settings, arg: "proxy", prep: clickOnly("编辑…")},
	{name: "dialog-tun-helper", page: env.Settings, arg: "tun", prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		clickSwitch(t, tt, i18n.T("TUN 模式（增强模式）"))
	}},
	{name: "dialog-core-install", page: env.Settings, arg: "kernel", prep: clickOnly("安装其他版本…")},
	{name: "dialog-export", page: env.Settings, arg: "general", prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		clickScrolled(t, tt, i18n.T("导出…"))
	}},
	{name: "dialog-webdav", page: env.Settings, arg: "sync", prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		clickScrolled(t, tt, i18n.T("配置…"))
	}},
	{name: "dialog-webdav-list", page: env.Settings, arg: "sync", prep: func(t *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
		if err := api.SetWebDAVPassword("secret"); err != nil {
			t.Fatal(err)
		}
		set := api.Settings()
		set.WebDAV.URL = "https://dav.example.com/lanflow"
		set.WebDAV.User = "me"
		if err := api.SaveSettings(set); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		clickScrolled(t, tt, i18n.T("管理备份…"))
	}},
	{name: "dialog-hosts", page: env.Settings, arg: "dns", prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		if err := tt.Click(i18n.T("编辑…")); err != nil {
			t.Logf("hosts: %v", err)
		}
	}},
	{name: "dialog-add-site", page: env.Net, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.T("连通性"))
		tt.Frame()
		click(t, tt, i18n.T("＋ 添加网站"))
	}},
	{name: "dialog-quit", page: env.Overview, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, _ *ui.Tester) {
		s.AskQuit(func() {})
	}},
	{name: "dialog-recovery", page: env.Overview, prep: func(_ *testing.T, api *fake.Fake, _ *Shell, _ *ui.Tester) {
		api.SetPendingRecovery(true)
	}},
	// The shell's own dialogs with long content: they must grow with the
	// window and scroll rather than run off it.
	{name: "dialog-error-detail-long", page: env.Overview, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, _ *ui.Tester) {
		s.showDetail(longText("订阅更新失败：Get \"https://sub.example.com/api/v1/client/subscribe?token=***\": dial tcp 203.0.113.7:443: i/o timeout", 60))
	}},
	{name: "dialog-invalid-long", page: env.Overview, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, _ *ui.Tester) {
		s.handleNotice(nil, app.Notice{Kind: "invalid-config", Title: "配置无法使用", Detail: longText("line 42: proxy-groups[1]: proxy 'xx' not found; rules[17]: unknown rule type RULE-SET-XYZ", 40)})
	}},
	{name: "dialog-crash", page: env.Overview, prep: func(_ *testing.T, api *fake.Fake, s *Shell, _ *ui.Tester) {
		api.SimulateCrash()
		s.handleNotice(nil, app.Notice{Kind: "crash-report"})
	}},
	{name: "dialog-consent-long", page: env.Overview, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, _ *ui.Tester) {
		s.AskAgentConsent(AgentConsent{Client: "mcp:claude", Agent: "Claude", Kind: "write", Summary: longText(`rules.add {"type":"DOMAIN-SUFFIX","value":"example.com","target":"节点选择"}`, 30)}, func(string) {})
	}},
	{name: "dialog-invalid-expanded", page: env.Overview, prep: func(t *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		s.handleNotice(nil, app.Notice{Kind: "invalid-config", Title: "配置无法使用", Detail: longText("line 42: proxy-groups[1]: proxy 'xx' not found", 12)})
		tt.Frame()
		click(t, tt, i18n.T("放大窗口"))
	}},
	{name: "dialog-feedback", page: env.Overview, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, _ *ui.Tester) {
		s.OpenFeedback("开启 TUN 后部分网站打不开")
	}},
	{name: "dialog-feedback-preview", page: env.Overview, prep: func(t *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		s.OpenFeedback("开启 TUN 后部分网站打不开")
		tt.Frame()
		click(t, tt, i18n.T("预览将要发送的内容"))
	}},

	// Toasts and errors.
	{name: "toast-ok", page: env.Overview, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		s.ToggleSystemProxy()
		settleToast(tt)
	}},
	{name: "toast-error", page: env.Subs, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		s.run(func() error {
			return errors.New(i18n.T("订阅更新失败：连接超时。仍在使用上次的配置。"))
		}, "")
		settleToast(tt)
	}},
	{name: "toast-error-detail", page: env.Subs, prep: func(t *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		s.run(func() error {
			return errors.New(i18n.T("订阅更新失败：连接超时。仍在使用上次的配置。"))
		}, "")
		tt.Frame()
		click(t, tt, i18n.T("查看详情"))
	}},
	{name: "toast-core-crash", page: env.Overview, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		s.hiddenOnce, s.hiddenFlag = false, ""
		queueNotice(s, app.Notice{Kind: "core-crash", Detail: "exit status 1"})
		settleToast(tt)
	}},

	// Empty states: the core stopped, then the first run.
	{name: "empty-overview-stopped", page: env.Overview, prep: stopCore},
	{name: "empty-proxies-stopped", page: env.Proxies, prep: stopCore},
	{name: "empty-conns-stopped", page: env.Conns, prep: stopCore},
	{name: "empty-rules-stopped", page: env.Rules, prep: stopCore},
	{name: "empty-net-stopped", page: env.Net, prep: stopCore},
	{name: "empty-probe-stopped", page: env.Probe, prep: stopCore},
	{name: "empty-logs-cleared", page: env.Logs, prep: func(_ *testing.T, api *fake.Fake, _ *Shell, _ *ui.Tester) { api.ClearLogs() }},
	{name: "empty-overview-first-run", page: env.Overview, prep: snapFirstRun},
	{name: "empty-proxies-first-run", page: env.Proxies, prep: snapFirstRun},
	{name: "empty-subs-first-run", page: env.Subs, prep: snapFirstRun},
	{name: "empty-conns-search", page: env.Conns, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		tt.Key(ui.Cmd, ui.KeyF)
		tt.Type("zzzz")
	}},
	{name: "empty-proxies-search", page: env.Proxies, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		tt.Key(ui.Cmd, ui.KeyF)
		tt.Type("zzzz")
	}},
	{name: "mode-direct-overview", page: env.Overview, prep: setMode(model.ModeDirect)},
	{name: "mode-global-overview", page: env.Overview, prep: setMode(model.ModeGlobal)},
	{name: "mode-direct-proxies", page: env.Proxies, prep: setMode(model.ModeDirect)},
}

// longText repeats line n times, numbered, as a long error or log would.
func longText(line string, n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		if i > 1 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "%3d  %s", i, line)
	}
	return b.String()
}

// queueNotice hands n to the shell as the service's notices arrive
// (onChange): the next frame handles it. A notice that becomes a toast
// needs that frame's context; handleNotice(nil, n) shows none.
func queueNotice(s *Shell, n app.Notice) {
	s.mu.Lock()
	s.notices = append(s.notices, n)
	s.mu.Unlock()
}

// settleToast lets a toast finish fading in (200 ms) before the frame.
func settleToast(tt *ui.Tester) {
	tt.Frame()
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
}

func clickOnly(key string) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) { click(t, tt, i18n.T(key)) }
}

// clickSegment clicks a segmented control's segment, not the sidebar's page
// of the same name.
func clickSegment(key string) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		t.Helper()
		label := i18n.T(key)
		info, ok := tt.AccessByRole(ui.RoleRadio, label)
		if !ok {
			t.Fatalf("no segment %q: %q", label, tt.Texts())
		}
		tt.ClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
	}
}

// clickScrolled scrolls the content area until text is inside the window,
// then clicks it (settings tabs scroll at the minimum window size).
func clickScrolled(t *testing.T, tt *ui.Tester, text string) {
	t.Helper()
	envtest.ClickScrolled(t, tt, text)
}

func clickSwitch(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	info, ok := tt.AccessByRole(ui.RoleSwitch, label)
	if !ok {
		t.Fatalf("no switch %q: %q", label, tt.Texts())
	}
	tt.ClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
}

// allChecks has everything of 检测设置 on.
var allChecks = model.ProbeSettings{IPQuery: true, IPPure: true, Registry: true, DualStack: true, NetworkLists: true, AppleRelay: true, SpamhausDROP: true, MoreServices: true, History: true}

// setChecks sets what 检测 is to check, in place of the defaults.
func setChecks(t *testing.T, api *fake.Fake, checks model.ProbeSettings) {
	t.Helper()
	set := api.Settings()
	set.Language, set.Probe = i18n.Lang(), checks // saving applies the language
	if err := api.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
}

// showProbe shows 检测, all of it on, with the results of state for the main
// group's node and opens the lines named; each "" among them scrolls the list a screen
// on.
func showProbe(state fake.ProbeSample, lines ...string) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
		setChecks(t, api, allChecks)
		api.ShowProbe("东京 03", state)
		tt.Frame()
		openLines(t, tt, lines...)
	}
}

// showStale is showProbe with all about the exit out of date, 三轮复测 too.
func showStale(lines ...string) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	show := showProbe(fake.ProbeStale, lines...)
	return func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		api.ShowStability("东京 03", fake.StabilitySteady)
		show(t, api, s, tt)
	}
}

// openLines opens the lines named, scrolling to those out of view, and
// scrolls the list on for each "".
func openLines(t *testing.T, tt *ui.Tester, lines ...string) {
	t.Helper()
	for _, line := range lines {
		if line == "" {
			tt.Scroll(300, 400, 0, 400)
		} else {
			for i := 0; i < 8 && tt.Click(i18n.T(line)) != nil; i++ { // out of view
				dy := float32(250)
				if i > 3 {
					dy = -250
				}
				tt.Scroll(300, 400, 0, dy)
				settlePhone(tt)
			}
		}
		for range 4 { // the details open one frame after another
			tt.Advance(time.Second)
			tt.Frame()
		}
	}
}

// missingNode puts the main group on a node that the core does not list.
func missingNode(t *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
	t.Helper()
	if err := api.SelectProxy(api.Proxies().MainGroup, "HK 99"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}

// probeThenStop is showProbe with one address and the core stopped after,
// then the lines opened.
func probeThenStop(lines ...string) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		showProbe(fake.ProbeOneAddress)(t, api, s, tt)
		stopCore(t, api, s, tt)
		tt.Frame()
		openLines(t, tt, lines...)
	}
}

func stopCore(t *testing.T, api *fake.Fake, _ *Shell, _ *ui.Tester) {
	if err := api.StopCore(); err != nil {
		t.Fatal(err)
	}
}

func snapFirstRun(_ *testing.T, api *fake.Fake, _ *Shell, _ *ui.Tester) { api.ClearSubscriptions() }

func setMode(m model.Mode) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, api *fake.Fake, _ *Shell, _ *ui.Tester) {
		if err := api.SetMode(m); err != nil {
			t.Fatal(err)
		}
	}
}

// aggregateScrolled opens the editor's advanced mode with a preview and
// clicks the given section titles, scrolling each into view.
func aggregateScrolled(titles ...string) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		aggregatePrep("高级模式")(t, api, s, tt)
		for _, title := range titles {
			text := i18n.T(title)
			// The panel's footer covers its bottom: scroll further than
			// the window's edge.
			for range 12 {
				r, ok := tt.Find(text)
				if !ok {
					t.Fatalf("find %q", text)
				}
				if r.Y >= 120 && r.Y+r.H <= float32(tt.Image().Bounds().Dy())-120 {
					break
				}
				dy := float32(200)
				if r.Y < 120 {
					dy = -200
				}
				tt.Scroll(r.X, 300, 0, dy)
				tt.Frame()
			}
			click(t, tt, text)
			for range 20 {
				tt.Frame()
			}
		}
		if !tt.HasText(i18n.T("配置")) { // two columns: the preview shows beside
			click(t, tt, i18n.T("生成配置"))
			tt.Frame()
		}
	}
}

// aggregateSaved saves two aggregate subscriptions in the fake, the
// second one in use, for the 聚合订阅 list.
func aggregateSaved(t *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
	spec := profile.DefaultAggregateSpec()
	spec.Sources = []model.AggregateSource{
		{Kind: model.AggSourceURL, URL: "https://air.example.com/sub"},
		{Kind: model.AggSourceLinks, Links: "trojan://pw@tw.example.com:443#台湾 09"},
	}
	if _, err := api.SaveAggregate(model.Subscription{Name: "全部节点", AutoUpdateHours: 12}, spec, false); err != nil {
		t.Fatal(err)
	}
	spec.Template = "lite"
	if _, err := api.SaveAggregate(model.Subscription{Name: "家里用", AutoUpdateHours: 24}, spec, true); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		tt.Frame()
	}
}

// aggregatePrep saves an aggregate subscription in the fake, opens it in
// the editor and clicks the given texts (生成配置 builds the preview).
func aggregatePrep(clicks ...string) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		spec := profile.DefaultAggregateSpec()
		spec.Sources = []model.AggregateSource{
			{Kind: model.AggSourceURL, URL: "https://air.example.com/api/v1/client/subscribe?token=x", Prefix: "A · "},
			{Kind: model.AggSourceLinks, Links: "trojan://pw@tw.example.com:443?sni=tw.example.com#台湾 09\nhysteria2://auth@hy.example.com:443#自建 HY2"},
			{Kind: model.AggSourceSub, SubID: "s2", Prefix: "B · "},
		}
		spec.Renames = []model.RenameRule{{Pattern: `\s+0(\d)$`, Replace: " $1"}}
		sub, err := api.SaveAggregate(model.Subscription{Name: "全部节点", AutoUpdateHours: 12}, spec, false)
		if err != nil {
			t.Fatal(err)
		}
		s.navigate(env.Aggregate, sub.ID)
		tt.Frame()
		for _, k := range clicks {
			click(t, tt, i18n.T(k))
			tt.Frame()
		}
	}
}

// TestSnapshots renders every page and state of snapshots at the default
// and the minimum window size, in light and dark mode, and writes the
// frames as PNG files to the directory in LANFLOW_SNAP_DIR (a review aid
// for layout work; skipped otherwise). LANFLOW_SNAP_ONLY limits the run
// to snapshots whose name contains it.
// snapLang has the snapshots in the language of LANFLOW_SNAP_LANG ("en").
func snapLang(t *testing.T) {
	if lang := os.Getenv("LANFLOW_SNAP_LANG"); lang != "" {
		i18n.SetLang(lang)
		t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	}
}

func TestSnapshots(t *testing.T) {
	dir := os.Getenv("LANFLOW_SNAP_DIR")
	if dir == "" {
		t.Skip("set LANFLOW_SNAP_DIR to write snapshots")
	}
	only := os.Getenv("LANFLOW_SNAP_ONLY")
	snapLang(t)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	sizes := []struct {
		name string
		w, h int
	}{{"default", DefaultWidth, DefaultHeight}, {"min", MinWidth, MinHeight}}
	if os.Getenv("LANFLOW_SNAP_LARGE") != "" {
		// A large window, to check that content grows with it.
		sizes = append(sizes, struct {
			name string
			w, h int
		}{"large", 1680, 1050})
	}
	themes := []struct {
		name string
		dark bool
	}{{"light", false}, {"dark", true}}
	for _, th := range themes {
		for _, sz := range sizes {
			for _, sh := range slices.Concat(snapshots, moreSnapshots) {
				if only != "" && !strings.Contains(sh.name, only) {
					continue
				}
				api, s, tt := newTest(t)
				tt.SetTitleBar(ui.TitleBar{Height: 52})
				tt.SetDark(th.dark)
				tt.SetSize(sz.w, sz.h)
				s.navigate(sh.page, sh.arg)
				tt.Frame()
				if sh.prep != nil {
					sh.prep(t, api, s, tt)
					tt.Frame()
				}
				tt.Advance(time.Second) // a dialog or a menu is in place
				tt.Frame()
				name := filepath.Join(dir, sh.name+"-"+sz.name+"-"+th.name+".png")
				f, err := os.Create(name)
				if err != nil {
					t.Fatal(err)
				}
				if err := png.Encode(f, tt.Image()); err != nil {
					t.Fatal(err)
				}
				f.Close()
			}
		}
	}
}
