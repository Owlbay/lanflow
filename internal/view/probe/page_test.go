package probe

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

type rec struct{ toasts, nav []string }

func testEnv(f *fake.Fake) (*env.Env, *rec) {
	r := &rec{}
	e := &env.Env{API: f, Kit: env.Basic(), Mac: true,
		Navigate: func(p env.Page, a string) { r.nav = append(r.nav, string(p)+":"+a) },
		Arg:      func(env.Page) string { return "" },
		Toast:    func(m string, bad bool) { r.toasts = append(r.toasts, m) },
		Run: func(job func() error, ok string) {
			if err := job(); err != nil {
				r.toasts = append(r.toasts, err.Error())
			} else if ok != "" {
				r.toasts = append(r.toasts, ok)
			}
		},
		Confirm: func(title, body, okLabel string, danger bool, onOK func()) { onOK() },
		Redraw:  func() {},
	}
	return e, r
}

// The page follows the main group's node, probes it offline on 检测 and
// adds the labelled online sources on 在线检测.
func TestIPTab(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 1200, 800)
	clickTab(t, tt, "IP 纯净度")
	for _, s := range []string{"检测", "泄漏检查", "IP 纯净度", "解锁检测", "出口信息 · 东京 03", "在浏览器中检查 IP 纯净度", "尚未检测。按「检测出口」读取这个出口的地址、位置、ASN 和类型。", "风险评估"} {
		if !tt.HasText(s) {
			t.Errorf("missing %q: %q", s, tt.Texts())
		}
	}
	if err := tt.Click("检测出口"); err != nil {
		t.Fatal(err)
	}
	if len(r.toasts) != 0 {
		t.Fatalf("toasts: %q", r.toasts)
	}
	for _, s := range []string{"45.76.211.38", "Vultr AS20473", "机房", "广播", "NRT", "Cloudflare trace · GeoLite2-ASN / GeoIP", "重新检测", "在线检测"} {
		if !tt.HasText(s) {
			t.Errorf("missing %q: %q", s, tt.Texts())
		}
	}
	if tt.HasText("来源 ip-api.com") {
		t.Fatal("no online source before 在线检测")
	}
	if err := tt.Click("在线检测"); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"来源 ip-api.com", "来源 ippure.com", "42 / 100", "代理 / VPN", "广播 IP", "ippure.com 判定"} {
		if !tt.HasText(s) {
			t.Errorf("missing %q: %q", s, tt.Texts())
		}
	}
	rep := f.Probe().IP["东京 03"]
	if len(rep.Risk) != 2 {
		t.Fatalf("report = %+v", rep)
	}
}

// 解锁检测 lists every service with its verdict and region.
func TestUnlockTab(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 1200, 800)
	clickTab(t, tt, "解锁检测")
	if !tt.HasText("开始检测") {
		t.Fatalf("%q", tt.Texts())
	}
	if err := tt.Click("开始检测"); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"ChatGPT", "Netflix", "仅自制剧", "可用", "YouTube Premium", "Bing", "国际版", "重新检测"} {
		if !tt.HasText(s) {
			t.Errorf("missing %q: %q", s, tt.Texts())
		}
	}
	if rep := f.Probe().Unlock["东京 03"]; rep.Running || len(rep.Results) == 0 {
		t.Fatalf("report = %+v", rep)
	}
}

// With the core stopped only the direct exit can be probed.
func TestStopped(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	if err := f.StopCore(); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(p.View, 1200, 800)
	clickTab(t, tt, "IP 纯净度")
	if !tt.HasText("出口信息 · 直连（本机）") {
		t.Fatalf("%q", tt.Texts())
	}
	if err := tt.Click("检测出口"); err != nil {
		t.Fatal(err)
	}
	if rep := f.Probe().IP[model.ProbeDirect]; rep.IP != "116.227.38.12" {
		t.Fatalf("direct report = %+v", rep)
	}
}

func clickTab(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	if err := tt.Click(name); err != nil {
		t.Fatal(err)
	}
}

// The header's 出口 shows only on the tabs that probe the chosen exit:
// 泄漏检查 is about this machine.
func TestTargetOnlyOnExitTabs(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	tt := ui.NewTester(New(e).View, 1200, 800)
	for _, c := range []struct {
		tab  string
		want bool
	}{{"泄漏检查", false}, {"IP 纯净度", true}, {"解锁检测", true}, {"泄漏检查", false}} {
		clickTab(t, tt, c.tab)
		if _, got := tt.Find("出口"); got != c.want {
			t.Errorf("%s: 出口 shown = %v, want %v", c.tab, got, c.want)
		}
	}
}

// The chosen tab is remembered (model.UIState.ProbeTab) and restored by a
// new page, as after a restart; 泄漏检查 comes first.
func TestTabPersists(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 1200, 800)
	if p.tab != tabLeak || !tt.HasText("开始检查") {
		t.Fatalf("first tab: %d %q", p.tab, tt.Texts())
	}
	clickTab(t, tt, "解锁检测")
	if got := f.UIState().ProbeTab; got != "unlock" {
		t.Fatalf("ProbeTab = %q", got)
	}
	p = New(e)
	ui.NewTester(p.View, 1200, 800)
	if p.tab != tabUnlock {
		t.Fatalf("unlock not restored: %d", p.tab)
	}
	if tabFromKey("") != tabLeak || tabFromKey("region") != tabLeak || tabFromKey("ip") != tabIP {
		t.Error("tabFromKey")
	}
}

// 泄漏检查 runs on demand and lists each item with its state and
// explanation.
func TestLeakCheckTab(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 1200, 1000)
	if !tt.HasText("开始检查") || tt.HasText("正常") || tt.HasText("在浏览器中检查 IP 纯净度") {
		t.Fatalf("initial state: %q", tt.Texts())
	}
	if err := tt.Click("开始检查"); err != nil {
		t.Fatal(err)
	}
	if len(r.toasts) != 0 {
		t.Fatalf("toasts: %q", r.toasts)
	}
	lk := f.LeakCheck()
	if len(lk.Items) != 5 || lk.CheckedAt.IsZero() {
		t.Fatalf("result = %+v", lk)
	}
	for _, s := range []string{"重新检查", "DNS", "IPv6", "部分", "正常", "仅遵守系统代理的应用由澜流解析域名", "本机没有可用的公网 IPv6",
		"WebRTC", "浏览器的 WebRTC 会暴露真实 IP（116.227.38.12）", "IP 类型", "出口 45.76.211.38 · AS20473 Vultr · 机房 IP",
		"DNS 对比", "系统解析器的结果与内核或公共 DNS 一致"} {
		if !tt.HasText(s) {
			t.Errorf("missing %q", s)
		}
	}
	// The explanation and the structured rows open on a click of the line.
	if tt.HasText("请开启 TUN 模式") || tt.HasText("STUN 看到") {
		t.Fatalf("details shown before a click: %q", tt.Texts())
	}
	for _, line := range []string{"仅遵守系统代理的应用由澜流解析域名", "浏览器的 WebRTC 会暴露真实 IP（116.227.38.12）", "出口 45.76.211.38 · AS20473 Vultr · 机房 IP", "系统解析器的结果与内核或公共 DNS 一致"} {
		if err := tt.Click(line); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range []string{"请开启 TUN 模式", "STUN 看到", "家宽 / 运营商 IP", "系统解析器", "公共 DNS 223.5.5.5", "104.16.124.96, 104.16.123.96"} {
		if !tt.HasText(s) {
			t.Errorf("missing %q after opening", s)
		}
	}
	// A domain typed into the field joins the comparison; the open
	// items stay open across a new run.
	p.leakDomain = "example.com"
	tt.Frame()
	if err := tt.Click("重新检查"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("example.com：93.184.215.14") {
		t.Fatalf("domain rows missing: %q", tt.Texts())
	}
}

// An item that is not fine links to the Settings tab that fixes it: the
// partial DNS item (system proxy without TUN) to 设置 › TUN; the WebRTC
// item (a browser matter) and the items that pass get none.
func TestLeakFixLinks(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	tt := ui.NewTester(New(e).View, 1200, 1000)
	if err := tt.Click("开始检查"); err != nil {
		t.Fatal(err)
	}
	links := 0
	for _, s := range tt.Texts() {
		if strings.HasSuffix(s, "前往设置 › TUN") {
			links++
		}
	}
	if links != 1 || tt.HasText("前往设置 › DNS") || tt.HasText("前往设置 › 高级") {
		t.Fatalf("want one link (DNS), got %d: %q", links, tt.Texts())
	}
	if err := tt.Click("DNS：前往设置 › TUN"); err != nil {
		t.Fatal(err)
	}
	if len(r.nav) != 1 || r.nav[0] != "settings:tun" {
		t.Fatalf("nav %q", r.nav)
	}
	// With TUN on every item passes: no links.
	if err := f.InstallTUNHelper(); err != nil {
		t.Fatal(err)
	}
	if err := f.SetTUN(true); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("重新检查"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("前往设置") {
		t.Fatalf("links on passing items: %q", tt.Texts())
	}
}

func TestLeakFix(t *testing.T) {
	warn := func(name string) model.LeakItem { return model.LeakItem{Name: name, Status: model.LeakWarn} }
	for _, c := range []struct {
		it   model.LeakItem
		tun  bool
		want string
	}{
		{warn("DNS"), false, "tun"},
		{model.LeakItem{Name: model.LeakItemDNSCmp, Status: model.LeakFail}, true, "tun"},
		{warn("IPv6"), false, "tun"},
		{model.LeakItem{Name: "IPv6", Status: model.LeakFail}, true, "advanced"},
		{warn(model.LeakItemWebRTC), false, ""},
		{warn(model.LeakItemIPType), false, ""},
		{model.LeakItem{Name: "DNS", Status: model.LeakOK}, false, ""},
		{model.LeakItem{Name: "DNS", Status: model.LeakSkipped}, false, ""},
	} {
		if got := leakFix(c.it, c.tun); got != c.want {
			t.Errorf("leakFix(%s %v, tun=%v) = %q, want %q", c.it.Name, c.it.Status, c.tun, got, c.want)
		}
	}
}

// TestDeepLinkArgs verifies that e.Arg(env.Probe) overrides the persisted tab
// (restore runs before consuming arg), selects targets, auto-triggers
// targeted IP/Unlock probes when core is running, and works on phone too.
func TestDeepLinkArgs(t *testing.T) {
	// 1. "leak" overrides a persisted "unlock" tab.
	t.Run("leak-overrides-persisted-tab", func(t *testing.T) {
		f := fake.NewInstant()
		_ = f.SaveUIState(model.UIState{ProbeTab: "unlock"})
		e, _ := testEnv(f)
		arg := "leak"
		e.Arg = func(env.Page) string { a := arg; arg = ""; return a }
		p := New(e)
		tt := ui.NewTester(p.View, 1200, 800)
		if p.tab != tabLeak || !tt.HasText("开始检查") {
			t.Fatalf("tab = %d, texts = %q", p.tab, tt.Texts())
		}
		if got := f.UIState().ProbeTab; got != "leak" {
			t.Fatalf("persisted ProbeTab = %q, want leak", got)
		}
	})

	// 2. "ip:<node>" switches to tabIP, selects node, and triggers offline IP probe.
	t.Run("ip-with-node", func(t *testing.T) {
		f := fake.NewInstant()
		_ = f.SaveUIState(model.UIState{ProbeTab: "leak"})
		e, _ := testEnv(f)
		arg := "ip:东京 03"
		e.Arg = func(env.Page) string { a := arg; arg = ""; return a }
		p := New(e)
		tt := ui.NewTester(p.View, 1200, 800)
		tt.Frame()
		if p.tab != tabIP || p.target != "东京 03" {
			t.Fatalf("tab=%d target=%q, want tabIP / 东京 03", p.tab, p.target)
		}
		rep := f.Probe().IP["东京 03"]
		if rep.IP == "" {
			t.Fatalf("expected IP probe to auto-trigger for 东京 03, got %+v", rep)
		}
		if !tt.HasText("45.76.211.38") {
			t.Fatalf("expected IP result in view: %q", tt.Texts())
		}
	})

	// 3. "unlock:<node>" switches to tabUnlock, selects node, and triggers unlock check.
	t.Run("unlock-with-node", func(t *testing.T) {
		f := fake.NewInstant()
		e, _ := testEnv(f)
		arg := "unlock:东京 03"
		e.Arg = func(env.Page) string { a := arg; arg = ""; return a }
		p := New(e)
		tt := ui.NewTester(p.View, 1200, 800)
		tt.Frame()
		if p.tab != tabUnlock || p.target != "东京 03" {
			t.Fatalf("tab=%d target=%q, want tabUnlock / 东京 03", p.tab, p.target)
		}
		rep := f.Probe().Unlock["东京 03"]
		if len(rep.Results) == 0 {
			t.Fatalf("expected unlock probe to auto-trigger for 东京 03, got %+v", rep)
		}
		if !tt.HasText("ChatGPT") {
			t.Fatalf("expected unlock results in view: %q", tt.Texts())
		}
	})

	// 4. Phone view respects deep-link arg cleanly.
	t.Run("phone-view", func(t *testing.T) {
		f := fake.NewInstant()
		_ = f.SaveUIState(model.UIState{ProbeTab: "unlock"})
		e, _ := testEnv(f)
		e.Phone = true
		arg := "ip"
		e.Arg = func(env.Page) string { a := arg; arg = ""; return a }
		p := New(e)
		tt := ui.NewTester(p.View, 390, 844)
		if p.tab != tabIP || !tt.HasText("出口信息") {
			t.Fatalf("phone deep-link: tab=%d texts=%q", p.tab, tt.Texts())
		}
	})
}

// TestFormatReports covers report formatting for every probe tab.
func TestFormatReports(t *testing.T) {
	ts := time.Date(2026, 12, 8, 12, 30, 0, 0, time.UTC)

	leak := formatLeakReport(model.LeakResult{
		CheckedAt: ts,
		Items: []model.LeakItem{{
			Name:    "DNS",
			Status:  model.LeakWarn,
			Summary: "仅遵守系统代理的应用由澜流解析域名",
			Detail:  "请开启 TUN 模式",
			Rows:    []model.LeakRow{{Label: "系统解析器", Value: "1.1.1.1"}},
		}},
	})
	for _, want := range []string{"# 泄漏检查报告", "2026-12-08 12:30:00", "## DNS — 部分", "系统解析器: 1.1.1.1", "> 请开启 TUN 模式"} {
		if !strings.Contains(leak, want) {
			t.Errorf("leak report missing %q:\n%s", want, leak)
		}
	}

	ipRep := formatIPReport("东京 03", model.IPReport{
		Target:      "东京 03",
		IP:          "45.76.211.38",
		Place:       &model.Place{Country: "JP", City: "东京"},
		ASN:         "AS20473",
		Org:         "Vultr",
		Kind:        model.IPKindDatacenter,
		Native:      model.NativeBroadcast,
		NativeWhy:   "注册地 US",
		Colo:        "NRT",
		SourceNames: []string{"Cloudflare trace", "GeoLite2-ASN"},
		CheckedAt:   ts,
		Risk: []model.RiskInfo{{
			Source:       "ippure.com",
			HasScore:     true,
			Score:        42,
			Residential:  false,
			HasBroadcast: true,
			Broadcast:    true,
		}},
	})
	for _, want := range []string{"# IP 纯净度报告 · 东京 03", "45.76.211.38", "东京", "Vultr AS20473", "机房", "广播 (注册地 US)", "NRT", "## 风险评估", "42 / 100"} {
		if !strings.Contains(ipRep, want) {
			t.Errorf("ip report missing %q:\n%s", want, ipRep)
		}
	}

	unlockRep := formatUnlockReport("东京 03", model.UnlockReport{
		Target:    "东京 03",
		CheckedAt: ts,
		Results: []model.UnlockResult{
			{Service: "ChatGPT", Status: model.UnlockYes, Region: "JP", Millis: 120},
			{Service: "Netflix", Status: model.UnlockPartial, Region: "JP", Note: "仅自制剧", Millis: 210},
		},
	})
	for _, want := range []string{"# 解锁检测报告 · 东京 03", "| ChatGPT | 可用 | 日本 | — | 120 ms |", "| Netflix | 仅自制剧 | 日本 | 仅自制剧 | 210 ms |"} {
		if !strings.Contains(unlockRep, want) {
			t.Errorf("unlock report missing %q:\n%s", want, unlockRep)
		}
	}
}

// TestCopyAndExportReport verifies 复制报告 copies to clipboard and 导出报告
// writes the formatted report file and toasts success.
func TestCopyAndExportReport(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	p := New(e)
	outPath := filepath.Join(t.TempDir(), "probe-report.md")
	p.SetReportIO(
		func(fn func()) { fn() },
		func(defaultName string) (string, bool) { return outPath, true },
	)
	tt := ui.NewTester(p.View, 1200, 800)

	// Before running any check, buttons are disabled and do nothing.
	_ = tt.Click("复制报告")
	if tt.Clipboard() != "" {
		t.Fatalf("clipboard should be empty before any check, got %q", tt.Clipboard())
	}

	// Run leak check, then copy & export.
	if err := tt.Click("开始检查"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("复制报告"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(tt.Clipboard(), "# 泄漏检查报告") || !strings.Contains(tt.Clipboard(), "WebRTC") {
		t.Fatalf("unexpected clipboard report: %q", tt.Clipboard())
	}
	if len(r.toasts) == 0 || r.toasts[len(r.toasts)-1] != "已复制" {
		t.Fatalf("toasts = %v, want 已复制", r.toasts)
	}

	if err := tt.Click("导出报告"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read exported report: %v", err)
	}
	if !strings.Contains(string(data), "# 泄漏检查报告") {
		t.Fatalf("exported file content: %q", string(data))
	}
	if len(r.toasts) == 0 || r.toasts[len(r.toasts)-1] != "已导出到 probe-report.md" {
		t.Fatalf("toasts = %v, want 已导出到 probe-report.md", r.toasts)
	}
}

// Before a check the empty state has the one 检测出口 button; the cards
// get theirs, 重新检测 and 在线检测, with the first result.
func TestIPTabOneButtonBeforeCheck(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	tt := ui.NewTester(New(e).View, 1200, 800)
	clickTab(t, tt, "IP 纯净度")
	count := func(label string) (n int) {
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleButton && a.Name == label {
				n++
			}
		}
		return n
	}
	if a, b := count("检测出口"), count("在线检测"); a != 1 || b != 0 {
		t.Fatalf("before: %d 检测出口, %d 在线检测; want 1, 0", a, b)
	}
	if err := tt.Click("检测出口"); err != nil {
		t.Fatal(err)
	}
	if a, b, d := count("检测出口"), count("重新检测"), count("在线检测"); a != 0 || b != 1 || d != 1 {
		t.Fatalf("after: %d 检测出口, %d 重新检测, %d 在线检测; want 0, 1, 1", a, b, d)
	}
}

// A note that only repeats the verdict is not shown beside it.
func TestUnlockNoteNotRepeated(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	tt := ui.NewTester(New(e).View, 1200, 800)
	clickTab(t, tt, "解锁检测")
	if err := tt.Click("开始检测"); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, s := range tt.Texts() {
		if s == "仅自制剧" {
			n++
		}
	}
	if n != 1 || !tt.HasText("国际版") {
		t.Fatalf("仅自制剧 shown %d times, want 1: %q", n, tt.Texts())
	}
}

// The panel of 泄漏检查's results is as high as its lines; with every
// item's details open it stops at the page's end and scrolls inside.
func TestLeakPanelHeight(t *testing.T) {
	const height = 440
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 1200, height)
	clickTab(t, tt, "开始检查")
	settle := func() {
		for range 4 { // the details open one frame after another
			tt.Advance(time.Second)
			tt.Frame()
		}
	}
	settle()
	panel := func() ui.Rect {
		t.Helper()
		a, ok := tt.AccessByRole(ui.RoleGroup, "泄漏检查")
		if !ok {
			t.Fatalf("no results panel: %q", tt.Texts())
		}
		return a.Bounds
	}
	last := func() ui.Rect {
		t.Helper()
		a, ok := tt.Access("DNS 对比 · 正常")
		if !ok {
			t.Fatalf("no last line: %q", tt.Texts())
		}
		return a.Bounds
	}
	box, l := panel(), last()
	if gap := box.Y + box.H - (l.Y + l.H); gap < 0 || gap > 2 {
		t.Fatalf("the panel ends %v below its last line: %+v, %+v", gap, box, l)
	}
	for _, it := range f.LeakCheck().Items {
		*p.leakOpened(it.Name) = true
	}
	settle()
	box = panel()
	if end := box.Y + box.H; end > height-15 || end < height-17 {
		t.Fatalf("the full panel ends at %v of %v", end, height)
	}
	if last().H != 0 {
		t.Fatalf("the last line shows without scrolling: %+v", last())
	}
	tt.Scroll(600, 300, 0, 5000)
	settle()
	if r := last(); r.H < 34 {
		t.Fatalf("the panel does not scroll to its last line: %+v", r)
	}
	if head, ok := tt.Find("重新检查"); !ok || head.H == 0 {
		t.Fatal("the page scrolled, not the panel")
	}
}

// leakAPI reports an IPv6 leak, with TUN on or off.
type leakAPI struct {
	*fake.Fake
	tun bool
}

func (a *leakAPI) Status() model.Status {
	st := a.Fake.Status()
	st.TUN = a.tun
	return st
}

func (a *leakAPI) LeakCheck() model.LeakResult {
	return model.LeakResult{CheckedAt: time.Now(), Items: []model.LeakItem{{Name: "IPv6", Status: model.LeakFail, Summary: "泄漏"}}}
}

// On a phone the fix is a row a finger's height under the item, and only
// when 设置 has the section there: a phone lists no TUN.
func TestPhoneLeakFix(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	api := &leakAPI{Fake: f}
	e.API, e.Phone = api, true
	tt := ui.NewTester(New(e).View, 360, 700)
	if tt.HasText("前往设置 › TUN") {
		t.Fatalf("a link to 设置 › TUN on a phone: %q", tt.Texts())
	}
	api.tun = true
	tt.Frame()
	a, ok := tt.AccessByRole(ui.RoleButton, "IPv6：前往设置 › 高级")
	if !ok || a.Bounds.H < env.TouchSize {
		t.Fatalf("the fix: %v %+v", ok, a.Bounds)
	}
	clickTab(t, tt, "前往设置 › 高级")
	if len(r.nav) != 1 || r.nav[0] != "settings:advanced" {
		t.Fatalf("nav %q", r.nav)
	}
}
