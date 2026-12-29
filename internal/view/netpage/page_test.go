package netpage

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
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

// open shows p in a tall desktop window with the app's theme.
func open(p *Page, h int) *ui.Tester {
	return ui.NewTester(envtest.Themed(env.FormDesktop, p.View), 1000, h)
}

// The name of the Wi-Fi network is read only for the rules that switch the
// subscription by it: without one the line has the interface alone, and says
// nothing of a name.
func TestWiFiNameWithRulesOnly(t *testing.T) {
	const bare, named = "Wi-Fi (en0)", "Wi-Fi (en0) · Home-5G"
	for _, c := range []struct {
		name string
		edit func(s *model.Settings)
		want string
	}{
		{"no rule", func(*model.Settings) {}, bare},
		{"a rule", func(s *model.Settings) { s.SSIDRules = []model.SSIDRule{{SSID: "Office", SubscriptionID: "s1"}} }, named},
		{"the default", func(s *model.Settings) { s.SSIDDefaultSub = "s1" }, named},
	} {
		f := fake.NewInstant()
		if err := app.EditSettings(f, c.edit); err != nil {
			t.Fatal(err)
		}
		e, _ := testEnv(f)
		texts := open(New(e), 1400).Texts()
		i := slices.Index(texts, "网络接口")
		if i < 0 || i+2 >= len(texts) || texts[i+1] != c.want || texts[i+2] != "局域网 IP" {
			t.Errorf("%s: want 网络接口, %q, 局域网 IP in %q", c.name, c.want, texts)
		}
		if name := strings.Contains(strings.Join(texts, "\n"), "Home-5G"); name != (c.want == named) {
			t.Errorf("%s: the name shows: %v", c.name, name)
		}
	}
}

// 概况 shows the chain, the exit cards, the local network and the proxy status; the
// other tabs hold the sites and the DNS tool, and 泄漏检查 is on 检测.
func TestCardsAndSites(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	p := New(e)
	tt := open(p, 1400)
	for _, s := range []string{"概况", "连通性", "本机", "路由器", "互联网", "直连出口", "116.227.38.12", "中国电信 AS4812", "代理出口 · 节点选择", "45.76.211.38", "东京 03", "Vultr AS20473", "经中转", "入口 上海 · 中国电信（101.89.12.40） → 落地 东京", "本机网络", "Wi-Fi (en0)", "代理状态", "已开启", "7890（HTTP + SOCKS5）"} {
		if !tt.HasText(s) {
			t.Errorf("missing %q", s)
		}
	}
	for _, s := range []string{"＋ 添加网站", "清除 DNS 缓存", "泄漏检查", "控制接口", "实测"} {
		if tt.HasText(s) {
			t.Errorf("%q shown on 概况", s)
		}
	}
	if err := tt.Click("在地图中查看"); err != nil {
		t.Fatal(err)
	}
	if len(r.nav) != 1 || r.nav[0] != "overview:" {
		t.Fatalf("nav: %q", r.nav)
	}
	if err := tt.Click("连通性"); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"经代理", "Google", "www.google.com", "＋ 添加网站"} {
		if !tt.HasText(s) {
			t.Errorf("missing %q on 连通性", s)
		}
	}
	if err := tt.Click("重新测试"); err != nil {
		t.Fatal(err)
	}
	for _, s := range f.Sites() {
		if s.ViaProxy <= 0 || s.Direct == -2 || s.Direct == 0 {
			t.Fatalf("sites not retested: %+v", s)
		}
	}
	if err := tt.Click("DNS 查询"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("清除 DNS 缓存"); err != nil {
		t.Fatal(err)
	}
	if len(r.toasts) == 0 || r.toasts[len(r.toasts)-1] != "已清除 DNS 缓存" {
		t.Fatalf("toasts: %q", r.toasts)
	}
}

func TestDNSQuery(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := open(p, 1400)
	if err := tt.Click("DNS 查询"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("查询"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("198.18.0.") || !tt.HasText("应用拿到的 Fake-IP") || !tt.HasText("真实解析结果") || !tt.HasText("142.250.196.68") {
		t.Fatalf("fake-ip result: %q", tt.Texts())
	}
	p.dnsName = "www.baidu.com"
	tt.Frame()
	if err := tt.Click("查询"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("110.242.68.3") || tt.HasText("真实解析结果") {
		t.Fatalf("real result: %q", tt.Texts())
	}
}

func TestAddSite(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	p := New(e)
	tt := open(p, 1400)
	if err := tt.Click("连通性"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("＋ 添加网站"); err != nil {
		t.Fatal(err)
	}
	if !p.addOpen {
		t.Fatal("dialog did not open")
	}
	tt.Type("Netflix")
	p.addURL = "netflix.com"
	tt.Frame()
	if err := tt.Click("添加"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("请输入以 http:// 或 https:// 开头的网址") || !p.addOpen {
		t.Fatalf("bad URL should be rejected: %q", tt.Texts())
	}
	p.addURL = "https://www.netflix.com"
	tt.Frame()
	if err := tt.Click("添加"); err != nil {
		t.Fatal(err)
	}
	sites := f.Settings().Sites
	if p.addOpen || len(sites) != 8 || sites[7] != (model.Site{Name: "Netflix", URL: "https://www.netflix.com"}) {
		t.Fatalf("sites after add: open=%v %+v", p.addOpen, sites)
	}
	if len(r.toasts) != 0 { // the list shows it
		t.Fatalf("toasts: %q", r.toasts)
	}
}

func TestStoppedAndDirectMode(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	if err := f.SetMode(model.ModeDirect); err != nil {
		t.Fatal(err)
	}
	tt := open(p, 1400)
	if !tt.HasText("直连模式下流量不经过代理") || tt.HasText("45.76.211.38") {
		t.Fatalf("direct mode: %q", tt.Texts())
	}
	if err := f.StopCore(); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("内核未启动") {
		t.Fatalf("stopped: %q", tt.Texts())
	}
	if err := tt.Click("DNS 查询"); err != nil {
		t.Fatal(err)
	}
	_ = tt.Click("查询")
	if p.dnsRes != nil || tt.HasText("NOERROR") {
		t.Fatal("查询 should be disabled while the core is stopped")
	}
}

// countDNS counts EffectiveDNS reads.
type countDNS struct {
	*fake.Fake
	n int
}

func (c *countDNS) EffectiveDNS() model.EffectiveDNS { c.n++; return c.Fake.EffectiveDNS() }

// TestEffectiveDNSCached: the effective DNS is read once, and again only
// after the settings change.
func TestEffectiveDNSCached(t *testing.T) {
	f := fake.NewInstant()
	api := &countDNS{Fake: f}
	e, _ := testEnv(f)
	e.API = api
	p := New(e)
	tt := open(p, 1400)
	tt.Frame()
	tt.Frame()
	if api.n != 1 {
		t.Fatalf("EffectiveDNS read %d times over three builds, want 1", api.n)
	}
	if err := f.SaveSettings(f.Settings()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if api.n != 2 {
		t.Fatalf("EffectiveDNS not read again after a settings change: %d", api.n)
	}
}

// 代理状态 reports the effective DNS and sniffer sources (docs/design.md §5.7).
func TestProxyStatusReportsEffectiveDNS(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := open(p, 1600)
	if !tt.HasText("跟随订阅 · Fake-IP") || !tt.HasText("已开启 · 跟随订阅") {
		t.Fatalf("follow mode: %q", tt.Texts())
	}
	set := f.Settings()
	set.DNS.TakeOver, set.DNS.EnhancedMode = true, "redir-host"
	set.Sniffer.TakeOver = true
	if err := f.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("由 Lanflow 接管 · 真实 IP") || !tt.HasText("已开启 · 由 Lanflow 接管") {
		t.Fatalf("take-over: %q", tt.Texts())
	}
	if got := dnsStatusText(model.EffectiveDNS{Source: model.EffectiveDefault}); got != "内核默认值（订阅未设置）" {
		t.Errorf("default = %q", got)
	}
	if got := dnsStatusText(model.EffectiveDNS{Source: model.EffectiveSubscription, Settings: model.DNSSettings{EnhancedMode: "fake-ip"}}); got != "跟随订阅 · 内置 DNS 未启用" {
		t.Errorf("disabled = %q", got)
	}
}

// atrustRunning reports aTrust as running, so 代理状态 shows its line.
type atrustRunning struct{ *fake.Fake }

func (a atrustRunning) Status() model.Status {
	st := a.Fake.Status()
	st.ATrust.Running = true
	return st
}

// Every 代理状态 line but 控制接口 links to the Settings tab where it is
// configured: the system proxy and the port to 代理, TUN and aTrust 兼容
// to TUN.
func TestProxyStatusLinks(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	e.API = atrustRunning{f}
	p := New(e)
	tt := open(p, 1400)
	for _, c := range []struct{ label, nav string }{
		{"更改系统代理", "settings:proxy"},
		{"更改监听端口", "settings:proxy"},
		{"更改TUN 模式", "settings:tun"},
		{"更改aTrust 兼容", "settings:tun"},
		{"更改嗅探", "settings:sniffer"},
		{"更改DNS", "settings:dns"},
	} {
		r.nav = nil
		if err := tt.Click(c.label); err != nil {
			t.Fatalf("%s: %v", c.label, err)
		}
		if len(r.nav) != 1 || r.nav[0] != c.nav {
			t.Errorf("%s: nav %q, want %q", c.label, r.nav, c.nav)
		}
	}
	if tt.HasText("更改控制接口") {
		t.Error("控制接口 is not configurable")
	}
	// The DNS tab's line on the DNS in effect links to Settings › DNS.
	if err := tt.Click("DNS 查询"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("当前 DNS") || !tt.HasText("跟随订阅 · Fake-IP") {
		t.Fatalf("DNS tab: %q", tt.Texts())
	}
	r.nav = nil
	if err := tt.Click("更改DNS"); err != nil {
		t.Fatal(err)
	}
	if len(r.nav) != 1 || r.nav[0] != "settings:dns" {
		t.Fatalf("nav %q", r.nav)
	}
}

// The chosen tab is remembered (model.UIState.NetTab) and restored by a
// new page, as after a restart; an unknown key opens the first tab.
func TestTabPersists(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	tt := open(New(e), 1400)
	if err := tt.Click("连通性"); err != nil {
		t.Fatal(err)
	}
	if got := f.UIState().NetTab; got != "connectivity" {
		t.Fatalf("NetTab = %q", got)
	}
	tt = open(New(e), 1400)
	if !tt.HasText("＋ 添加网站") || tt.HasText("本机网络") {
		t.Fatalf("connectivity not restored: %q", tt.Texts())
	}
	if err := tt.Click("DNS 查询"); err != nil {
		t.Fatal(err)
	}
	if got := f.UIState().NetTab; got != "dns" {
		t.Fatalf("NetTab = %q", got)
	}
	tt = open(New(e), 1400)
	if !tt.HasText("当前 DNS") {
		t.Fatalf("dns not restored: %q", tt.Texts())
	}
	u := f.UIState()
	u.NetTab = "bogus"
	if err := f.SaveUIState(u); err != nil {
		t.Fatal(err)
	}
	tt = open(New(e), 1400)
	if !tt.HasText("本机网络") {
		t.Fatalf("unknown key should open 概况: %q", tt.Texts())
	}
}

// TestSiteEditsKeepOtherSettings: adding or removing a site saves the
// list alone. The job used to save the whole settings as the page read
// them on the UI thread, so whatever another page, the tray or an agent
// stored before the job ran was put back.
func TestSiteEditsKeepOtherSettings(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	var jobs []func() error
	e.Run = func(job func() error, _ string) { jobs = append(jobs, job) }
	e.RunThen = func(job func() error, _ func(error)) { jobs = append(jobs, job) }
	p := New(e)
	sites := len(f.Settings().Sites)

	p.addName, p.addURL = "Example", "https://example.org"
	p.addSite()
	first := f.Settings().Sites[0]
	p.removeSite(first.URL, first.Name)
	if len(jobs) != 1 {
		t.Fatalf("%d jobs, want 1: a removal waits for 撤销", len(jobs))
	}
	// Another writer, before the jobs run.
	other := f.Settings()
	other.Mode, other.LogLevel = model.ModeGlobal, "debug"
	if err := f.SaveSettings(other); err != nil {
		t.Fatal(err)
	}
	e.FlushUndo()
	if !e.WaitUndo(5 * time.Second) {
		t.Fatal("the removal was not committed")
	}
	for _, job := range jobs {
		if err := job(); err != nil {
			t.Fatal(err)
		}
	}
	got := f.Settings()
	if len(got.Sites) != sites || got.Sites[len(got.Sites)-1].URL != "https://example.org" {
		t.Fatalf("sites after adding one and removing one: %+v", got.Sites)
	}
	if got.Mode != model.ModeGlobal || got.LogLevel != "debug" {
		t.Fatalf("editing the sites undid another writer: mode %s, log level %q", got.Mode, got.LogLevel)
	}
}

// quietAPI has measured no delay yet: no node's and no site's.
type quietAPI struct {
	*fake.Fake
	node, via, direct int
}

func (a quietAPI) Proxies() model.ProxySnapshot {
	s := a.Fake.Proxies()
	for name, p := range s.Proxies {
		p.Delay = a.node
		s.Proxies[name] = p
	}
	return s
}

func (a quietAPI) Sites() []model.SiteCheck {
	s := a.Fake.Sites()
	for i := range s {
		s[i].ViaProxy, s[i].Direct = a.via, a.direct
	}
	return s
}

// A stretch of the chain without data shows no number, not a 0; what was
// measured shows on its stretch, a timeout as such.
func TestChainShowsOnlyWhatItHas(t *testing.T) {
	numbers := func(tt *ui.Tester) (out []string) {
		for _, s := range tt.Texts() {
			if _, after, ok := strings.Cut(s, "："); ok {
				s = after // a latency reads with what was measured
			}
			if strings.HasSuffix(s, " ms") || s == "0" || s == "—" || s == "超时" || s == "无法访问" {
				out = append(out, s)
			}
		}
		return out
	}
	for _, c := range []struct {
		name              string
		node, via, direct int
		mode              model.Mode
		want              string
	}{
		{name: "nothing measured", mode: model.ModeRule},
		{name: "testing", via: -2, direct: -2, mode: model.ModeRule},
		{name: "node only", node: 86, mode: model.ModeRule, want: "86 ms"},
		{name: "node and site", node: 86, via: 141, direct: 12, mode: model.ModeRule, want: "86 ms,141 ms"},
		{name: "node does not answer", node: -1, via: 141, mode: model.ModeRule, want: "无法访问,141 ms"},
		{name: "no site answers", node: 86, via: -1, mode: model.ModeRule, want: "86 ms,无法访问"},
		{name: "direct mode, no site answers", direct: -1, mode: model.ModeDirect, want: "无法访问"},
		{name: "direct mode", node: 86, via: 141, direct: 12, mode: model.ModeDirect, want: "12 ms"},
		{name: "direct mode, nothing", node: 86, via: 141, mode: model.ModeDirect},
	} {
		f := fake.NewInstant()
		if err := f.SetMode(c.mode); err != nil {
			t.Fatal(err)
		}
		e, _ := testEnv(f)
		e.API = quietAPI{f, c.node, c.via, c.direct}
		p := New(e)
		tt := ui.NewTester(envtest.Themed(env.FormDesktop, func(cx *ui.Context) {
			p.chain(cx, e.API.Status(), p.mainRoute())
		}), 700, 200)
		if got := strings.Join(numbers(tt), ","); got != c.want {
			t.Errorf("%s: %q, want %q (%q)", c.name, got, c.want, tt.Texts())
		}
		if node := tt.HasText("东京 03"); node != (c.mode != model.ModeDirect) {
			t.Errorf("%s: node shown %v", c.name, node)
		}
	}
}

// sitesAPI has a result for each of the first sites, through the proxy and
// direct, and no others.
type sitesAPI struct {
	*fake.Fake
	results []int
}

func (a sitesAPI) Sites() []model.SiteCheck {
	s := a.Fake.Sites()[:len(a.results)]
	for i := range s {
		s[i].ViaProxy, s[i].Direct = a.results[i], a.results[i]
	}
	return s
}

// TestPhoneResultsStay: the columns of 连通性 on a phone stay where they are
// while the sites are tested again, and take less room once the page is left.
func TestPhoneResultsStay(t *testing.T) {
	results := []int{41, 104857, 86} // wider than 无法访问 in any font
	e, _ := testEnv(fake.NewInstant())
	e.API = sitesAPI{e.API.(*fake.Fake), results}
	p := New(e)
	tt := ui.NewTester(envtest.Themed(env.FormPhone, func(c *ui.Context) { p.phoneSites(c, true) }), 360, 800)
	via := func() float32 { // where the column 经代理 ends
		r, ok := tt.Find("经代理")
		if !ok {
			t.Fatalf("no results: %q", tt.Texts())
		}
		return r.X + r.W
	}
	first := via()
	for _, now := range [][]int{{-2, -2, -2}, {41, -2, -2}, {41, 92, -1}} {
		copy(results, now)
		tt.Frame()
		if x := via(); x != first {
			t.Errorf("%v: 经代理 ends at %v, before at %v", now, x, first)
		}
	}
	p.Hidden()
	tt.Frame()
	if x := via(); x <= first {
		t.Errorf("opened again: 经代理 ends at %v, before at %v", x, first)
	}
}

// TestChainQuickestSite: the stretch to the internet has the latency of the
// site that answers first, which it is read with. That a site is down does
// not make the internet so: only that all are does, once all are tested.
func TestChainQuickestSite(t *testing.T) {
	for _, c := range []struct {
		results []int
		site    int // -1: none, but 无法访问 when down
		down    bool
	}{
		{results: []int{-1, 141, 41, 90}, site: 2},
		{results: []int{52, 141, 41, 41}, site: 2},
		{results: []int{-1, -2, 141, 0}, site: 2},
		{results: []int{-1, -1, -1}, site: -1, down: true},
		{results: []int{-1, -2, -1}, site: -1}, // still testing
		{results: []int{-1, 0}, site: -1},
		{results: []int{0, 0}, site: -1},
		{results: nil, site: -1},
	} {
		for mode, words := range map[model.Mode][2]string{
			model.ModeRule: {"经代理访问 ", "经代理"}, model.ModeDirect: {"直连访问 ", "直连"},
		} {
			f := fake.NewInstant()
			if err := f.SetMode(mode); err != nil {
				t.Fatal(err)
			}
			e, _ := testEnv(f)
			e.API = sitesAPI{f, c.results}
			p := New(e)
			tt := ui.NewTester(envtest.Themed(env.FormDesktop, func(cx *ui.Context) {
				p.chain(cx, e.API.Status(), p.mainRoute())
			}), 700, 200)
			want := ""
			switch {
			case c.site >= 0:
				want = fmt.Sprintf("%s%s：%d ms", words[0], e.API.Sites()[c.site].Name, c.results[c.site])
			case c.down:
				want = words[1] + "：无法访问"
			}
			got := ""
			for _, a := range tt.AccessAll() {
				if strings.HasPrefix(a.Name, words[1]) {
					got = a.Name
				}
			}
			if got != want {
				t.Errorf("%v, %v: read %q, want %q", c.results, mode, got, want)
			}
		}
	}
}

// Removing a site takes it off the list at once and saves nothing until the
// undo is over; taken back, it stays. Adding a site again that waits to be
// removed removes it first.
func TestRemoveSiteUndo(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := open(p, 1400)
	if err := tt.Click("连通性"); err != nil {
		t.Fatal(err)
	}
	all := len(f.Settings().Sites)
	first := f.Settings().Sites[0]
	remove := func() {
		if err := tt.Click("「" + first.Name + "」的操作"); err != nil {
			t.Fatalf("%v: %q", err, tt.Texts())
		}
		if err := tt.Click("删除「" + first.Name + "」"); err != nil {
			t.Fatalf("%v: %q", err, tt.Texts())
		}
		tt.Frame()
	}
	remove()
	if tt.HasText(hostOf(first.URL)) || len(f.Settings().Sites) != all {
		t.Fatalf("after 删除: %d sites saved, %q", len(f.Settings().Sites), tt.Texts())
	}
	e.UndoLast()
	tt.Frame()
	if !tt.HasText(hostOf(first.URL)) || len(f.Settings().Sites) != all {
		t.Fatalf("after 撤销: %d sites saved, %q", len(f.Settings().Sites), tt.Texts())
	}
	remove()
	p.addName, p.addURL = first.Name, first.URL
	p.addSite()
	if p.addErr != "" {
		t.Fatal(p.addErr)
	}
	if !e.WaitUndo(5 * time.Second) {
		t.Fatal("the removal was not committed")
	}
	sites := f.Settings().Sites
	if len(sites) != all || sites[len(sites)-1] != first {
		t.Fatalf("after adding it again: %+v", sites)
	}
}

// iOS and Android have no TUN switch and do not speak of it: neither the
// direct card nor an answer the system's DNS gave.
func TestMobileSaysNothingOfTUN(t *testing.T) {
	for _, mobile := range []bool{false, true} {
		f := fake.NewInstant()
		e, _ := testEnv(f)
		e.Mobile = mobile
		p := New(e)
		p.dnsRes = &model.DNSResult{Name: "a.example", Type: "A", Answers: []string{"192.0.2.1"},
			AppAnswers: []string{"192.0.2.2"}, AppSource: "system"}
		tt := open(p, 1400)
		said := func() bool {
			for _, a := range tt.AccessAll() {
				if strings.Contains(a.Name+a.Description, "经过 TUN") {
					return true
				}
			}
			for _, x := range tt.Texts() {
				if strings.Contains(x, "TUN") {
					return true
				}
			}
			return false
		}
		ip, ok := tt.Find("116.227.38.12")
		if !ok {
			t.Fatalf("no direct address: %q", tt.Texts())
		}
		tt.Move(ip.X+ip.W/2, ip.Y+ip.H/2)
		tt.Advance(2 * time.Second)
		if got := said(); got == mobile {
			t.Errorf("mobile %v, 概况: TUN said %v: %q", mobile, got, tt.Texts())
		}
		if err := tt.Click("DNS 查询"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if got := said(); got == mobile || !tt.HasText("192.0.2.2") {
			t.Errorf("mobile %v, DNS 查询: TUN said %v: %q", mobile, got, tt.Texts())
		}
	}
}

// netAPI has the network information and the user's own endpoint of a phone.
type netAPI struct {
	*fake.Fake
	net model.NetInfo
	you *model.EndpointInfo
}

func (a netAPI) NetInfo() model.NetInfo   { return a.net }
func (a netAPI) You() *model.EndpointInfo { return a.you }

// The direct card shows an address only when it is the user's own for sure, and
// under a phone's VPN says why there is none: no failure, and nothing retried.
func TestDirectCard(t *testing.T) {
	const ip, retries, under = "198.51.100.7", "获取本机公网地址失败，稍后自动重试", "VPN 连接时无法检测"
	for _, c := range []struct {
		name string
		net  model.NetInfo
		you  *model.EndpointInfo
		want string // of the three
	}{
		{"past the VPN", model.NetInfo{PublicIPStatus: "ok"}, &model.EndpointInfo{IP: ip, PastVPN: true}, ip},
		{"by the interface", model.NetInfo{PublicIPStatus: "ok"}, &model.EndpointInfo{IP: ip, BoundIface: "en0"}, ip},
		{"maybe a proxy's", model.NetInfo{PublicIPStatus: "ok"}, &model.EndpointInfo{IP: ip}, ""},
		{"under the VPN", model.NetInfo{PublicIPStatus: model.PublicIPUnderVPN}, nil, under},
		{"offline", model.NetInfo{PublicIPStatus: "failed", PublicIPError: "offline"}, nil, retries},
	} {
		e, _ := testEnv(fake.NewInstant())
		e.Mobile = true
		e.API = netAPI{e.API.(*fake.Fake), c.net, c.you}
		tt := open(New(e), 1400)
		for _, s := range []string{ip, retries, under} {
			if tt.HasText(s) != (s == c.want) {
				t.Errorf("%s: %q shown is %v: %q", c.name, s, !(s == c.want), tt.Texts())
			}
		}
	}
}

// 本机网络 on a phone leaves out what the system does not tell: no row of
// dashes, and no word of an IPv6 address nobody could look for. A desktop has
// every line.
func TestLocalNetworkTold(t *testing.T) {
	all := []string{"网络接口", "局域网 IP", "网关", "系统 DNS", "IPv6"}
	for _, c := range []struct {
		name   string
		mobile bool
		net    model.NetInfo
		want   []string
	}{
		{"phone, the address alone", true, model.NetInfo{LANIP: "192.168.1.23"}, []string{"局域网 IP"}},
		{"phone, with the interface", true, model.NetInfo{LANIP: "192.168.1.23", Interface: "en0"}, []string{"网络接口", "局域网 IP", "IPv6"}},
		{"phone, no network", true, model.NetInfo{}, []string{"局域网 IP"}},
		{"desktop, no network", false, model.NetInfo{}, all},
	} {
		e, _ := testEnv(fake.NewInstant())
		e.Mobile = c.mobile
		e.API = netAPI{e.API.(*fake.Fake), c.net, nil}
		texts := open(New(e), 1400).Texts()
		var got []string
		for _, s := range all {
			if slices.Contains(texts, s) {
				got = append(got, s)
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: lines %q, want %q", c.name, got, c.want)
		}
	}
}

// exitAPI changes the main route's exit.
type exitAPI struct {
	*fake.Fake
	edit func(*model.ExitInfo)
}

func (a exitAPI) ExitRoutes() []model.ExitRoute {
	r := a.Fake.ExitRoutes()
	for i := range r {
		a.edit(&r[i].Exit)
	}
	return r
}

func openExit(edit func(*model.ExitInfo)) *ui.Tester {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	e.API = exitAPI{f, edit}
	return open(New(e), 1400)
}

// The exit card says how old a measurement is from a minute on (specs/ui-redesign §7.1), in
// words that read as one phrase in both languages.
func TestExitAge(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	i18n.SetLang(i18n.ZH)
	tt := openExit(func(x *model.ExitInfo) { x.MeasuredAt = time.Now().Add(-10 * time.Second) })
	for _, s := range tt.Texts() {
		if strings.HasSuffix(s, "测试") && s != "重新测试" {
			t.Errorf("just measured: %q", s)
		}
	}
	tt = openExit(func(x *model.ExitInfo) { x.MeasuredAt = time.Now().Add(-5*time.Minute - time.Second) })
	if !tt.HasText("5 分钟前测试") {
		t.Errorf("5 minutes ago: %q", tt.Texts())
	}

	now := time.Date(2026, 11, 20, 15, 0, 0, 0, time.Local)
	for _, c := range []struct {
		at     time.Time
		zh, en string
	}{
		{now.Add(-5 * time.Minute), "5 分钟前测试", "Tested 5 min ago"},
		{now.Add(-150 * time.Minute), "今天 12:30 测试", "Tested today 12:30"},
		{now.AddDate(0, 0, -1), "昨天测试", "Tested yesterday"},
		{now.AddDate(0, 0, -9), "2026-11-11 测试", "Tested Nov 11, 2026"},
	} {
		for lang, want := range map[string]string{i18n.ZH: c.zh, i18n.EN: c.en} {
			i18n.SetLang(lang)
			if got := testedText(c.at, now); got != want {
				t.Errorf("%v in %s: %q, want %q", c.at, lang, got, want)
			}
		}
	}
}

// A site that cannot be reached says so, whatever went wrong; one being
// tested shows no result yet.
func TestSiteResults(t *testing.T) {
	for _, c := range []struct {
		ms   int
		want bool
	}{{ms: -1, want: true}, {ms: -2}, {ms: 41}} {
		f := fake.NewInstant()
		e, _ := testEnv(f)
		e.API = quietAPI{f, 0, c.ms, c.ms}
		tt := open(New(e), 1400)
		if err := tt.Click("连通性"); err != nil {
			t.Fatal(err)
		}
		if got := tt.HasText("无法访问"); got != c.want || tt.HasText("超时") {
			t.Errorf("result %d: %q", c.ms, tt.Texts())
		}
	}
}

// Enter in a field of 添加网站 adds it, and what is wrong with the address is
// said in its row, again each time.
func TestAddSiteEnter(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := open(p, 1400)
	step := func() {
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
	}
	p.openAdd()
	step()
	tt.Type("Netflix")
	p.addURL = "netflix.com"
	step()
	for range 2 {
		tt.Key(0, ui.KeyEnter)
		step()
		const wrong = "请输入以 http:// 或 https:// 开头的网址"
		if !p.addOpen || !tt.HasText(wrong) {
			t.Fatalf("open %v, %q", p.addOpen, tt.Texts())
		}
		tt.Type("x") // the name: the address is as it was
		step()
	}
	p.addURL = "https://www.netflix.com"
	step()
	tt.Key(0, ui.KeyEnter)
	step()
	if sites := f.Settings().Sites; p.addOpen || sites[len(sites)-1].URL != "https://www.netflix.com" {
		t.Errorf("open %v, %+v", p.addOpen, sites)
	}
}
