package probe

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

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

// calls records what the page asks the service to check.
type calls struct {
	*fake.Fake
	made []string
}

func (c *calls) ProbeAll(target, domain string) error {
	c.made = append(c.made, "all "+target+" "+domain)
	return c.Fake.ProbeAll(target, domain)
}

func (c *calls) ProbeIP(target string, online bool) error {
	c.made = append(c.made, fmt.Sprintf("ip %s %v", target, online))
	return c.Fake.ProbeIP(target, online)
}

func (c *calls) ProbeUnlock(target string) error {
	c.made = append(c.made, "unlock "+target)
	return c.Fake.ProbeUnlock(target)
}

func (c *calls) ProbeReach(target string) error {
	c.made = append(c.made, "reach "+target)
	return c.Fake.ProbeReach(target)
}

func (c *calls) ProbeStability(target string) error {
	c.made = append(c.made, "stability "+target)
	return c.Fake.ProbeStability(target)
}

func (c *calls) UpdateProbeLists(ids []string) error {
	c.made = append(c.made, "lists")
	return c.Fake.UpdateProbeLists(ids)
}

func (c *calls) ClearProbeHistory() error {
	c.made = append(c.made, "clear")
	return c.Fake.ClearProbeHistory()
}

func (c *calls) RunLeakCheck() error {
	c.made = append(c.made, "leak")
	return c.Fake.RunLeakCheck()
}

func (c *calls) RunLeakCheckWith(domain string) error {
	c.made = append(c.made, "leak "+domain)
	return c.Fake.RunLeakCheckWith(domain)
}

func (c *calls) StopProbe() error {
	c.made = append(c.made, "stop")
	return c.Fake.StopProbe()
}

const node = "东京 03" // the main group's node in the sample data

// leakAsked says whom 本机泄漏 contacts, in the footnote.
const leakAsked = "本机泄漏由本机直接访问 Cloudflare、Google STUN 和公共 DNS（223.5.5.5），对方可能看到本机公网 IP。"

// online has the online sources of 检测设置 on and nothing else.
var online = model.ProbeSettings{IPQuery: true, IPPure: true, Registry: true, DualStack: true}

// setChecks sets what there is to check, whatever the defaults are.
func setChecks(t *testing.T, api *fake.Fake, checks model.ProbeSettings) {
	t.Helper()
	set := api.Settings()
	set.Probe = checks
	if err := api.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
}

// inApp draws the page as the shell has it: in the app's look, beside a
// navigation as wide as the app's.
func inApp(e *env.Env, view func(c *ui.Context)) func(c *ui.Context) {
	form := env.FormDesktop
	switch {
	case e.Phone:
		form = env.FormPhone
	case e.Mobile:
		form = env.FormTablet
	}
	return envtest.Themed(form, func(c *ui.Context) {
		ui.Row(c).Fill().AlignItems(ui.Stretch).Children(func() {
			ui.Box(c).Width(env.NavWidth(c)).Shrink(0)
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() { view(c) })
		})
	})
}

// newTester is a window of the app, w × h, with nothing but p in it.
func newTester(p *Page, w, h int) *ui.Tester {
	ready := false
	tt := ui.NewTester(func(c *ui.Context) {
		if ready {
			inApp(p.e, p.View)(c)
		}
	}, w, h)
	tt.SetScale(envtest.SketchScale) // fewer pixels to fill, which is slow under the race detector; no test here looks at the Image
	tt.SetWindowHidden(true)         // skip intermediate animation frames
	ready = true
	tt.Frame()
	return tt
}

// open shows the page over a recording service in a window w × h, with the
// online sources on.
func open(t *testing.T, w, h int) (*calls, *Page, *rec, *ui.Tester) {
	t.Helper()
	api := &calls{Fake: fake.NewInstant()}
	setChecks(t, api.Fake, online)
	e, r := testEnv(api.Fake)
	e.API = api
	p := New(e)
	return api, p, r, newTester(p, w, h)
}

func click(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	if err := tt.Click(name); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
}

// choose chooses item in the header's ⋯.
func choose(t *testing.T, tt *ui.Tester, item string) {
	t.Helper()
	click(t, tt, "更多")
	if err := tt.ChooseMenuItem(item); err != nil {
		t.Fatalf("%v: %q", err, tt.Menu())
	}
	tt.CloseMenu()
	tt.Frame()
}

// settle lets details finish opening.
func settle(tt *ui.Tester) {
	tt.Frame()
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
}

func want(t *testing.T, tt *ui.Tester, texts ...string) {
	t.Helper()
	for _, s := range texts {
		if !tt.HasText(s) {
			t.Errorf("missing %q: %q", s, tt.Texts())
		}
	}
}

func count(tt *ui.Tester, text string) (n int) {
	for _, s := range tt.Texts() {
		if s == text {
			n++
		}
	}
	return n
}

// find returns the row id of the page as it is now.
func find(t *testing.T, p *Page, id string) row {
	t.Helper()
	for _, g := range p.read().groups() {
		for _, r := range g.rows {
			if r.id == id {
				return r
			}
		}
	}
	t.Fatalf("no row %q", id)
	return row{}
}

// tile returns the service r as the page shows it: what it opens by when there
// is something to see of its check, else a group. More than one is none.
func tile(tt *ui.Tester, r row) (ui.AccessInfo, bool) {
	role := ui.RoleGroup
	if len(r.evidence) > 0 {
		role = ui.RoleDisclosure
	}
	return tt.AccessByRole(role, r.label())
}

func detail(r row, k string) string {
	for _, d := range r.detail {
		if d.k == k {
			return d.v
		}
	}
	return ""
}

// Before any check the page shows every line of its groups, each with what
// it checks; what is off keeps its line, or its title, and can be turned on
// there. Nothing is asked: not when the page opens, nor when an exit is
// chosen or a line opened.
func TestProbePageAllRows(t *testing.T) {
	api, p, r, tt := open(t, 1180, 1400)
	groups := p.read().groups()
	rows := []int{4, 9, 10, 0, 2} // 更多服务 is off
	if len(groups) != len(rows) {
		t.Fatalf("%d groups", len(groups))
	}
	off := []string{}
	for i, n := range rows {
		g := groups[i]
		if len(g.rows) != n || g.checked {
			t.Fatalf("%s: %d rows, want %d; checked %v", g.title, len(g.rows), n, g.checked)
		}
		want(t, tt, g.title)
		for _, r := range g.rows {
			if r.word == "未启用" {
				off = append(off, r.id)
				if _, ok := tt.AccessByRole(ui.RoleButton, "启用 "+r.name); !ok || r.act == nil {
					t.Errorf("%s cannot be turned on: %+v", r.id, r)
				}
			} else if r.word != "未检测" {
				t.Errorf("%s: %+v", g.title, r)
			}
			if r.dot != "gray" || r.text == "" {
				t.Errorf("%s: %+v", g.title, r)
			}
			want(t, tt, r.name)
			if g.id == groupUnlock { // under the mouse, for a tile is small
				if a, ok := tt.AccessByRole(ui.RoleGroup, r.name+" · 未检测 · "+r.text); !ok {
					t.Errorf("%s does not say what it checks: %+v", r.id, a)
				}
			} else {
				want(t, tt, r.line())
			}
		}
	}
	if got := strings.Join(off, " "); got != "ip:lists more:history" {
		t.Errorf("off: %s", got)
	}
	want(t, tt, "还没有检测 "+node, "本机泄漏", "与所选出口无关 · 未检测", "出口 IP · "+node, "服务解锁 · "+node, "更多服务", "稳定性与历史 · "+node, "开始检测")
	if n := count(tt, "未检测"); n != 4+2 { // the verdict's figures and two titles: the lines say what they check, a service in its tooltip
		t.Errorf("未检测 shown %d times", n)
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "启用 更多服务"); !ok {
		t.Error("更多服务 cannot be turned on")
	}
	// The services are listed as the service checks them.
	if err := api.Fake.ProbeUnlock(node); err != nil {
		t.Fatal(err)
	}
	for i, res := range api.Fake.Probe().Unlock[node].Results {
		if got := groups[2].rows[i].name; got != i18n.T(res.Service) {
			t.Errorf("service %d is %q, the check's %q", i, got, res.Service)
		}
	}
	set := api.Settings()
	set.Probe.MoreServices = true
	if err := api.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := api.Fake.ProbeReach(other); err != nil {
		t.Fatal(err)
	}
	reach := p.read().reachGroup()
	for i, res := range api.Fake.Probe().Reach[other].Results {
		if got := reach.rows[i]; got.name != i18n.T(res.Service) || got.word != "未检测" || got.text == "" {
			t.Errorf("service %d is %+v, the check's %q", i, got, res.Service)
		}
	}
	if len(reach.rows) != 8 {
		t.Errorf("更多服务: %d rows", len(reach.rows))
	}
	p.target = model.ProbeDirect
	tt.Frame()
	want(t, tt, "出口 IP · 直连（本机）", "更多服务 · 直连（本机）")
	click(t, tt, "DNS 对比 · 未检测 · 系统、内核与公共 DNS 的结果是否一致")
	click(t, tt, "风险 · 未检测 · 第三方评分，以及 VPN、代理、Tor 标记")
	settle(tt)
	if _, ok := tt.AccessByRole(ui.RoleTextField, "附加对比的域名（可选）"); !ok {
		t.Error("no field for the domain before a check")
	}
	if len(api.made) != 0 || len(r.toasts) != 0 {
		t.Fatalf("asked without a button: %q %q", api.made, r.toasts)
	}
}

// One press fills the groups with one call, which takes the domain
// typed into DNS 对比's details.
func TestProbePageOneRun(t *testing.T) {
	api, p, r, tt := open(t, 1180, 1100)
	p.leakDomain = " example.com "
	click(t, tt, "开始检测")
	if len(api.made) != 1 || api.made[0] != "all "+node+" example.com" {
		t.Fatalf("calls %q", api.made)
	}
	for _, g := range p.read().groups()[:3] {
		if !g.checked || g.running {
			t.Errorf("%s: %+v", g.title, g)
		}
	}
	want(t, tt, "重新检测", "45.76.211.38 · 日本 东京", "Vultr AS20473 · 机房", "IPPure 42 / 100 · IPQuery 0 / 100",
		"系统解析器的结果与内核或公共 DNS 一致", "ChatGPT", "可用 · 日本 · 国际版", "Cloudflare、IPQuery、IPPure 均已返回", "IPv4 可用 · IPv6 本轮未测到",
		"建链与握手 148 ms · 首字节 64 ms")
	if r := find(t, p, "more:stability"); r.word != "未检测" || count(tt, "未检测") != 0 { // by itself only
		t.Errorf("三轮复测: %+v", r)
	}
	if tt.HasText("开始检测") || tt.HasText("IP 类型") {
		t.Errorf("%q", tt.Texts())
	}
	want(t, tt, "部分可用 · 日本", "Netflix：只能看到自制剧")
	want(t, tt, "未启用 · 启用后下载约 3.3 MB 官方网段：Tor、AWS、Google、Oracle、Cloudflare") // no list is on
	click(t, tt, "DNS 对比 · 正常 · 系统解析器的结果与内核或公共 DNS 一致")
	settle(tt)
	want(t, tt, "example.com：93.184.215.14")
	if len(r.toasts) != 0 {
		t.Fatalf("toasts %q", r.toasts)
	}
}

// ↻ runs its own group alone.
func TestGroupAgain(t *testing.T) {
	api, p, _, tt := open(t, 1180, 1100)
	p.leakDomain = "example.com"
	for _, name := range []string{"本机泄漏", "出口 IP · " + node, "服务解锁 · " + node} {
		click(t, tt, "只重新检测 "+name)
	}
	if got := strings.Join(api.made, "|"); got != "leak example.com|ip "+node+" true|unlock "+node {
		t.Fatalf("calls %q", got)
	}
}

// While a run goes on the button stops it; lines that have a result show
// it, the others turn.
func TestRunning(t *testing.T) {
	api, p, _, tt := open(t, 1180, 1100)
	api.ShowProbe(node, fake.ProbeInProgress)
	tt.Frame()
	want(t, tt, "停止", "45.76.211.38 · 日本 东京", "4 / 10")
	if tt.HasText("开始检测") || tt.HasText("重新检测") {
		t.Fatalf("%q", tt.Texts())
	}
	if r := find(t, p, "leak:DNS"); r.dot != "" {
		t.Errorf("DNS: %+v", r)
	}
	if r := find(t, p, "ip:registry"); r.dot != "" {
		t.Errorf("registry: %+v", r)
	}
	if r := find(t, p, "ip:risk"); r.dot != "orange" || r.text != "IPPure 42 / 100 · 其余检测中…" {
		t.Errorf("risk: %+v", r)
	}
	click(t, tt, "停止")
	if got := strings.Join(api.made, "|"); got != "stop" {
		t.Fatalf("calls %q", got)
	}
	want(t, tt, "重新检测")
	if r := find(t, p, "ip:sources"); r.dot != "orange" || !strings.Contains(r.text, "IPQuery 已停止") {
		t.Errorf("sources: %+v", r)
	}
}

// With the core stopped only the direct exit can be checked, and 本机泄漏
// says why it cannot.
func TestStopped(t *testing.T) {
	api, p, _, tt := open(t, 1180, 1100)
	if err := api.StopCore(); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	want(t, tt, "出口 IP · 直连（本机）", "需要内核运行")
	click(t, tt, "开始检测")
	if len(api.made) != 1 || api.made[0] != "all "+model.ProbeDirect+" " {
		t.Fatalf("calls %q", api.made)
	}
	want(t, tt, "TCP 9 ms · TLS 21 ms · 首字节 64 ms")
	p.target = node
	tt.Frame()
	want(t, tt, "内核未启动：启动后再检测，或选择直连。")
	_ = tt.Click("开始检测")
	if len(api.made) != 1 {
		t.Fatalf("a node was checked without the core: %q", api.made)
	}
}

// With two addresses each score stands under the address its source saw,
// and one of each family is no remark.
func TestTwoAddresses(t *testing.T) {
	api, p, _, tt := open(t, 1180, 1400)
	api.ShowProbe(node, fake.ProbeTwoAddresses)
	tt.Frame()
	first, second := find(t, p, "ip:risk:1"), find(t, p, "ip:risk:2")
	if first.text != "IPQuery 0 / 100 · 命中 Tor 名单" || first.dot != "red" {
		t.Errorf("first: %+v", first)
	}
	if second.text != "IPPure 42 / 100" || second.dot != "orange" {
		t.Errorf("second: %+v", second)
	}
	for i, ip := range []string{"45.76.211.38", "2001:19f0:7001:2ab5:5400:4ff:fe3c:9d12"} {
		if r := find(t, p, fmt.Sprintf("ip:address:%d", i+1)); !r.block || r.name != ip {
			t.Errorf("block %d: %+v", i+1, r)
		}
	}
	// On the page the score is below its address too.
	y := func(text string) float32 {
		t.Helper()
		r, ok := tt.Find(text)
		if !ok {
			t.Fatalf("no %q: %q", text, tt.Texts())
		}
		return r.Y
	}
	if a, s, b := y("45.76.211.38"), y("IPQuery 0 / 100 · 命中 Tor 名单"), y("2001:19f0:7001:2ab5:5400:4ff:fe3c:9d12"); !(a < s && s < b && b < y("IPPure 42 / 100")) {
		t.Errorf("order: %v %v %v %v", a, s, b, y("IPPure 42 / 100"))
	}
	if strings.Contains(strings.Join(tt.Texts(), "|"), "观察到") {
		t.Error("a dual stack is no remark")
	}
	if r := find(t, p, "ip:lists:1"); r.dot != "red" || r.text != "命中 Tor、Spamhaus DROP" {
		t.Errorf("lists: %+v", r)
	}
	if r := find(t, p, "ip:lists:2"); r.dot != "green" || r.text != "未命中 AWS、Google Cloud、Oracle Cloud 等 6 份名单" {
		t.Errorf("lists: %+v", r)
	}
	n := 0
	for _, r := range p.read().exitGroup().rows {
		if slices.Contains([]string{"ip:stacks", "ip:timing", "ip:sources"}, r.id) {
			n++
		}
	}
	if n != 3 {
		t.Errorf("%d closing rows, want 3", n)
	}
}

// Two addresses of one family are remarked on.
func TestSeveralAddresses(t *testing.T) {
	x := exit{rep: model.IPReport{Addresses: []model.ExitAddress{{IP: "203.0.113.10"}, {IP: "203.0.113.12"}}}}
	if r := x.rows()[0]; r.dot != "orange" || r.text != "观察到 2 个出口地址" || r.detail[0].v != "203.0.113.10、203.0.113.12" {
		t.Fatalf("%+v", r)
	}
}

// Without an address the page says why and draws no conclusion, not even
// from the address measured last.
func TestSourcesFailed(t *testing.T) {
	api, p, _, tt := open(t, 1180, 1100)
	api.ShowProbe(node, fake.ProbeSourcesFailed)
	tt.Frame()
	g := p.read().exitGroup()
	if r := g.rows[0]; r.dot != "red" || !strings.HasPrefix(r.text, "Cloudflare: 超时") {
		t.Errorf("address: %+v", r)
	}
	if r := g.rows[1]; !strings.HasPrefix(r.text, "上次测到 45.76.211.38（") || !strings.HasSuffix(r.text, "），本轮未确认") || detail(r, "本地库归属") != "Vultr AS20473" {
		t.Errorf("last: %+v", r)
	}
	for _, r := range g.rows {
		if r.dot == "green" || r.word == "一致" || strings.Contains(r.text, "/ 100") {
			t.Errorf("a conclusion without an address: %+v", r)
		}
	}
	src := find(t, p, "ip:sources")
	for _, s := range []string{"Cloudflare 超时", "ipify 连接失败", "IPQuery 限流（", "IPPure 暂停中（"} {
		if !strings.Contains(src.text, s) {
			t.Errorf("sources lack %q: %q", s, src.text)
		}
	}
	if strings.Contains(strings.Join(tt.Texts(), "|"), "多次失败") { // it may have been limited just once
		t.Errorf("says why a source is paused: %q", tt.Texts())
	}
	if !strings.Contains(detail(src, "IPQuery"), "后再试") || !strings.Contains(detail(src, "IPQuery"), "近期 5 / 6 次成功") {
		t.Errorf("IPQuery: %q", detail(src, "IPQuery"))
	}
}

// What a source leaves out is neither 0 nor no.
func TestMissingFields(t *testing.T) {
	a := model.ExitAddress{IP: "203.0.113.10", Kind: model.IPKindUnknown, Region: model.RegionUnknown}
	x := exit{rep: model.IPReport{Addresses: []model.ExitAddress{a}, Sources: []model.SourceFact{
		{Source: model.SourceCloudflare, Status: model.SourceOK, IP: a.IP},
		{Source: model.SourceIPQuery, Status: model.SourceOK, IP: a.IP, VPN: new(true)},
		{Source: model.SourceIPPure, Status: model.SourceOff},
	}}}
	risk := x.risk(a, true)
	if risk.dot != "orange" || risk.text != "IPQuery 未提供评分 · IPQuery 标记为 VPN" || strings.Contains(risk.text, "0 / 100") {
		t.Errorf("risk: %+v", risk)
	}
	if got := detail(risk, "IPQuery"); got != "未提供评分 · VPN：是 · 代理：未提供 · Tor：未提供" {
		t.Errorf("IPQuery: %q", got)
	}
	if got := detail(risk, "IPPure"); got != "未启用" {
		t.Errorf("IPPure: %q", got)
	}
	if r := x.kind(a); r.dot != "gray" || r.text != "未知" {
		t.Errorf("kind: %+v", r)
	}
	if r := x.region(a); r.dot != "gray" || r.word != "未知" {
		t.Errorf("region: %+v", r)
	}
	if r := x.listed(a); r.word != "未启用" {
		t.Errorf("lists: %+v", r)
	}
	if r := x.stacks(); r.dot == "green" {
		t.Errorf("stacks: %+v", r)
	}
}

// A group that could not start says why over its lines, which stay.
func TestGroupFailed(t *testing.T) {
	s := state{target: node, hasUnlock: true, unlock: model.UnlockReport{Error: "探测组正忙"}, leak: model.LeakResult{Error: "内核未启动"}}
	if g := s.unlockGroup(); len(g.rows) != 10 || g.hint != "探测组正忙" || !g.failed || g.checked {
		t.Errorf("unlock: %+v", g)
	}
	if g := s.leakGroup(); len(g.rows) != 4 || g.hint != "内核未启动" || !g.failed {
		t.Errorf("leak: %+v", g)
	}
}

// Having no reverse name is an answer; a failed lookup says why.
func TestRegistryDetails(t *testing.T) {
	x := exit{rep: model.IPReport{Sources: []model.SourceFact{{Source: model.SourceRegistry, Status: model.SourceRefused, Detail: "转到未收录的登记机构"}}}}
	r := x.registry(model.ExitAddress{Registry: &model.Registry{RDAPStatus: model.SourceRefused, RoutingStatus: model.SourceOK, PTRStatus: model.SourceOK, Prefix: "203.0.113.0/24"}})
	if got := detail(r, "反向域名"); got != "没有设置" {
		t.Errorf("PTR %q", got)
	}
	if got := detail(r, "登记查询"); got != "拒绝访问 · 转到未收录的登记机构" {
		t.Errorf("RDAP %q", got)
	}
	// All of it awaited: a spinner, not a conclusion.
	x = exit{rep: model.IPReport{Running: true, Sources: []model.SourceFact{{Source: model.SourceRegistry, Status: model.SourcePending}}}}
	if r := x.registry(model.ExitAddress{Registry: &model.Registry{RDAPStatus: model.SourcePending, RoutingStatus: model.SourcePending, PTRStatus: model.SourcePending}}); r.dot != "" {
		t.Errorf("pending: %+v", r)
	}
}

// The dots' colors (spec §1).
func TestDots(t *testing.T) {
	a := model.ExitAddress{IP: "203.0.113.10"}
	score := func(n int, tor bool) row {
		b := a
		if tor {
			b.Lists = []model.ListHit{{List: "tor"}}
		}
		return exit{rep: model.IPReport{Sources: []model.SourceFact{{Source: model.SourceIPPure, Status: model.SourceOK, IP: a.IP, Score: &n}}}}.risk(b, true)
	}
	for _, c := range []struct {
		what, got, want string
	}{
		{"34", score(34, false).dot, "green"},
		{"35", score(35, false).dot, "orange"},
		{"70", score(70, false).dot, "red"},
		{"tor", score(0, true).dot, "red"},
		{"datacenter", exit{}.kind(model.ExitAddress{Kind: model.IPKindDatacenter}).dot, "orange"},
		{"conflict", exit{}.kind(model.ExitAddress{Kind: model.IPKindConflict}).dot, "orange"},
		{"residential", exit{}.kind(model.ExitAddress{Kind: model.IPKindResidential}).dot, "green"},
		{"differ", exit{}.region(model.ExitAddress{Region: model.RegionDiffer}).dot, "orange"},
		{"cloud", exit{}.listed(model.ExitAddress{Lists: []model.ListHit{{List: "aws"}}}).dot, "orange"},
		{"cloud and drop", exit{}.listed(model.ExitAddress{Lists: []model.ListHit{{List: "drop"}, {List: "aws"}}}).dot, "red"},
		{"relay", exit{}.listed(model.ExitAddress{Lists: []model.ListHit{{List: "apple"}}}).dot, "green"},
		{"rpki", exit{}.registry(model.ExitAddress{Registry: &model.Registry{Prefix: "203.0.113.0/24", Origins: []model.Origin{{ASN: "AS1", RPKI: "invalid_length"}}}}).dot, "orange"},
		{"no roa", exit{}.registry(model.ExitAddress{Registry: &model.Registry{Prefix: "203.0.113.0/24", Origins: []model.Origin{{ASN: "AS1", RPKI: "unknown"}}}}).dot, "green"},
	} {
		if c.got != c.want {
			t.Errorf("%s: %s, want %s", c.what, c.got, c.want)
		}
	}
	if r := kindText(model.IPKindResidential) + kindText(model.IPKindISP); r != "住宅运营商网络" {
		t.Errorf("kinds %q", r)
	}
}

// At the default and at the smallest window the verdict stands over both
// columns, which end on one line when that costs a line at most; nothing is
// wider than the window; and only what is under the header scrolls, down to
// the foot (specs/ui-redesign, decision 18). With everything on and with
// nothing measured alike.
func TestProbePageFits(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	all := model.ProbeSettings{IPQuery: true, IPPure: true, Registry: true, DualStack: true, NetworkLists: true, AppleRelay: true, SpamhausDROP: true, MoreServices: true, History: true}
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		i18n.SetLang(lang)
		for _, checks := range []model.ProbeSettings{online, all} {
			for _, state := range []fake.ProbeSample{fake.ProbeNotRun, fake.ProbeInProgress, fake.ProbeOneAddress, fake.ProbeMixed} {
				where := fmt.Sprintf("%s, state %d, lists %v", lang, state, checks.NetworkLists)
				api, p, _, tt := open(t, 1180, 780)
				checks := checks
				set := api.Settings()
				set.Language, set.Probe = lang, checks
				if err := api.SaveSettings(set); err != nil {
					t.Fatal(err)
				}
				api.ShowProbe(node, state)
				settle(tt)
				group := func(name string) ui.Rect {
					t.Helper()
					a, ok := tt.AccessByRole(ui.RoleGroup, name)
					if !ok {
						t.Fatalf("%s: no group %q", where, name)
					}
					return a.Bounds
				}
				bottom := func(r ui.Rect) float32 { return r.Y + r.H }
				verdict, exit, more := group(i18n.T("结论")), group(i18n.T("出口 IP")+" · "+node), group(i18n.T("稳定性与历史")+" · "+node)
				if bottom(verdict) > exit.Y || exit.X+exit.W > more.X {
					t.Errorf("%s: verdict %+v, exit %+v, more %+v", where, verdict, exit, more)
				}
				if d := bottom(exit) - bottom(more); (d > 0.5 || d < -0.5) && !p.uneven {
					t.Errorf("%s: the columns end at %v and %v", where, bottom(exit), bottom(more))
				}

				tt.SetSize(1000, 680)
				settle(tt)
				fits := func() {
					t.Helper()
					for _, a := range tt.AccessAll() {
						if a.Bounds.W > 0 && (a.Bounds.X < -0.5 || a.Bounds.X+a.Bounds.W > 1000+0.5) {
							t.Errorf("%s: %v %q runs out of the window: %+v", where, a.Role, a.Name, a.Bounds)
						}
					}
				}
				fits()
				head, _ := tt.Find(i18n.T("检测"))
				tt.Scroll(400, 400, 0, 5000)
				settle(tt)
				fits()
				if now, _ := tt.Find(i18n.T("检测")); now != head {
					t.Errorf("%s: the header scrolled: %+v, was %+v", where, now, head)
				}
				atFoot := func() {
					t.Helper()
					foot, ok := tt.Find(p.read().footnote())
					if !ok || foot.H == 0 || bottom(foot) > 680 {
						t.Errorf("%s: the page does not scroll to its foot: %v %+v", where, ok, foot)
					}
				}
				atFoot()

				// The same with a service open in each group: all of them in turn
				// where each has a verdict of its own.
				tt.SetSize(1000, 6000)
				unlocks, reaches := p.read().unlockGroup().rows, p.read().reachGroup().rows
				if state != fake.ProbeMixed {
					unlocks = unlocks[:1]
				}
				for i, r := range unlocks {
					reach := ""
					if len(reaches) > 0 {
						reach = reaches[i%len(reaches)].name
					}
					openTiles(p, r.name, reach)
					settle(tt)
					where := where + ", open " + r.name + " " + reach
					fits()
					if state != fake.ProbeNotRun {
						checkWhole(t, where, tt, 212+24, 1000-24, false)
					}
				}
				tt.SetSize(1000, 680)
				tt.Scroll(400, 400, 0, 9000)
				settle(tt)
				atFoot()
			}
		}
	}
}

// The footnote names only the sources that are on.
func TestFootnote(t *testing.T) {
	// Before the first check: how much it downloads, of what is on and was
	// never obtained.
	never := []model.ProbeList{{ID: "tor", Group: "network", Enabled: true}, {ID: "aws", Group: "network", Enabled: true}, {ID: "drop", Group: "drop", Enabled: true}, {ID: "apple", Group: "relay", Enabled: true}}
	if got := (state{lists: never}).footnote(); !strings.Contains(got, "首次检测会下载约 15 MB 名单。") {
		t.Error(got)
	}
	for i := range never {
		never[i].Entries = 1
	}
	if got := (state{lists: never}).footnote(); strings.Contains(got, "首次检测") {
		t.Error(got)
	}
	s := state{set: model.ProbeSettings{IPPure: true}}
	if got := s.footnote(); got != "检测会经所选出口访问 Cloudflare（无回应时改问 ipify）、IPPure 和上列服务，不登录账号。结果只反映当前出口，不代表账号一定可用。"+leakAsked {
		t.Fatal(got)
	}
}

// An item that is not fine links to the Settings tab that fixes it: the
// partial DNS item (system proxy without TUN) to 设置 › TUN; the WebRTC
// item (a browser matter) and the items that pass get none.
func TestLeakFixLinks(t *testing.T) {
	api, _, r, tt := open(t, 1180, 1100)
	click(t, tt, "开始检测")
	links := 0
	for _, s := range tt.Texts() {
		if s == "TUN 设置" {
			links++
		}
	}
	if links != 1 {
		t.Fatalf("want one link (DNS), got %d: %q", links, tt.Texts())
	}
	click(t, tt, "DNS：前往设置 › TUN")
	if len(r.nav) != 1 || r.nav[0] != "settings:tun" {
		t.Fatalf("nav %q", r.nav)
	}
	// With TUN on every item passes: no links.
	if err := api.InstallTUNHelper(); err != nil {
		t.Fatal(err)
	}
	if err := api.SetTUN(true); err != nil {
		t.Fatal(err)
	}
	click(t, tt, "重新检测")
	if tt.HasText("TUN 设置") {
		t.Fatalf("links on passing items: %q", tt.Texts())
	}
}

func TestLeakFix(t *testing.T) {
	warn := func(name string) model.LeakItem { return model.LeakItem{Name: name, Status: model.LeakWarn} }
	for _, c := range []struct {
		it          model.LeakItem
		tun, mobile bool
		want        string
	}{
		{warn("DNS"), false, false, "tun"},
		{model.LeakItem{Name: model.LeakItemDNSCmp, Status: model.LeakFail}, true, false, "tun"},
		{warn("IPv6"), false, false, "tun"},
		{model.LeakItem{Name: "IPv6", Status: model.LeakFail}, true, false, "advanced"},
		{warn("DNS"), true, true, ""},
		{model.LeakItem{Name: model.LeakItemDNSCmp, Status: model.LeakFail}, false, true, ""},
		{warn("IPv6"), false, true, ""},
		{warn("IPv6"), true, true, "advanced"},
		{warn(model.LeakItemWebRTC), false, false, ""},
		{warn(model.LeakItemIPType), false, false, ""},
		{model.LeakItem{Name: "DNS", Status: model.LeakOK}, false, false, ""},
		{model.LeakItem{Name: "DNS", Status: model.LeakSkipped}, false, false, ""},
	} {
		if got := leakFix(c.it, c.tun, c.mobile); got != c.want {
			t.Errorf("leakFix(%s %v, tun=%v, mobile=%v) = %q, want %q", c.it.Name, c.it.Status, c.tun, c.mobile, got, c.want)
		}
	}
}

// The arguments pages navigate here with: "ip:<node>" chooses the node and
// runs everything once, "leak" runs 本机泄漏 alone. A node that is not there is
// chosen all the same, for the page to say so.
func TestDeepLinkArgs(t *testing.T) {
	for _, c := range []struct {
		arg, target, want string
	}{
		{"ip:香港 01", "香港 01", "all 香港 01 "},
		{"leak", node, "leak "},
		{"ip:没有这个节点", "没有这个节点", ""},
		{"ip", node, ""},
		{"unlock:香港 01", node, ""},
	} {
		for _, phone := range []bool{false, true} {
			api := &calls{Fake: fake.NewInstant()}
			e, _ := testEnv(api.Fake)
			arg := c.arg
			e.API, e.Phone, e.Mobile, e.Touch = api, phone, phone, phone
			e.Arg = func(env.Page) string { a := arg; arg = ""; return a }
			p := New(e)
			tt := newTester(p, 1180, 800)
			tt.Frame()
			tt.Frame()
			if got := strings.Join(api.made, "|"); got != c.want {
				t.Errorf("%q (phone %v): calls %q, want %q", c.arg, phone, got, c.want)
			}
			if got := p.read().target; got != c.target {
				t.Errorf("%q (phone %v): target %q, want %q", c.arg, phone, got, c.target)
			}
		}
	}
	// A node cannot be checked without the core.
	api := &calls{Fake: fake.NewInstant()}
	if err := api.StopCore(); err != nil {
		t.Fatal(err)
	}
	e, r := testEnv(api.Fake)
	e.API, e.Arg = api, func(env.Page) string { return "ip:" + node }
	newTester(New(e), 1180, 800)
	if len(api.made) != 0 || len(r.toasts) != 0 {
		t.Errorf("calls %q, toasts %q", api.made, r.toasts)
	}
}

// Hidden may be called while the page is drawn (go test -race).
func TestHiddenRace(t *testing.T) {
	_, p, _, tt := open(t, 360, 700)
	p.e.SetForm(env.FormPhone)
	p.choosing.Store(true)
	var wg sync.WaitGroup
	wg.Go(func() {
		for range 50 {
			p.Hidden()
		}
	})
	for range 50 {
		tt.Frame()
	}
	wg.Wait()
	if _, _, ok := p.PhoneSub(); ok {
		t.Fatal("the list of exits is still pushed")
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
	e.API = api
	e.SetForm(env.FormPhone)
	tt := newTester(New(e), 360, 2400)
	if tt.HasText("前往设置 › TUN") {
		t.Fatalf("a link to 设置 › TUN on a phone: %q", tt.Texts())
	}
	api.tun = true
	tt.Frame()
	a, ok := tt.AccessByRole(ui.RoleButton, "IPv6：前往设置 › 高级")
	if !ok || a.Bounds.H < env.TouchSize {
		t.Fatalf("the fix: %v %+v %q", ok, a.Bounds, tt.Texts())
	}
	click(t, tt, "前往设置 › 高级")
	if len(r.nav) != 1 || r.nav[0] != "settings:advanced" {
		t.Fatalf("nav %q", r.nav)
	}
}

// On an upright tablet, whose page has 656, the figures are in a row under
// the verdict, the groups follow one another and the services stand three
// side by side. In both languages all of it is whole, nothing lies over
// anything else, and a finger can hit whatever is to be pressed.
func TestNarrow(t *testing.T) {
	const w = 744 // 88 of it the navigation's
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	all := model.ProbeSettings{IPQuery: true, IPPure: true, Registry: true, DualStack: true, NetworkLists: true, AppleRelay: true, SpamhausDROP: true, MoreServices: true, History: true}
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		i18n.SetLang(lang)
		for _, checks := range []model.ProbeSettings{{}, all} {
			for _, st := range []fake.ProbeSample{fake.ProbeNotRun, fake.ProbeInProgress, fake.ProbeOneAddress, fake.ProbeTwoAddresses, fake.ProbeMixed, fake.ProbeSourcesFailed, fake.ProbeStale, fake.ProbeLeakNotice} {
				where := fmt.Sprintf("%s, state %d, all %v", lang, st, checks.MoreServices)
				api := fake.NewInstant()
				set := api.Settings()
				set.Language, set.Probe = lang, checks
				if err := api.SaveSettings(set); err != nil {
					t.Fatal(err)
				}
				api.ShowProbe(node, st)
				if checks.MoreServices {
					api.ShowReach(node, fake.ReachMixed)
					api.ShowStability(node, fake.StabilityChanged)
					api.ShowHistory(node, fake.HistoryChanged)
				}
				e, _ := testEnv(api)
				e.SetForm(env.FormTablet)
				p := New(e)
				tt := newTester(p, w, 6000)
				settle(tt)
				group := func(name string) ui.Rect {
					t.Helper()
					a, ok := tt.AccessByRole(ui.RoleGroup, name)
					if !ok {
						t.Fatalf("%s: no group %q", where, name)
					}
					return a.Bounds
				}
				bottom := float32(0)
				names := []string{i18n.T("结论")}
				by := map[string]section{}
				for _, g := range p.read().groups() {
					by[g.id] = section{g.title, g.rows}
				}
				for _, id := range []string{groupExit, groupLeak, groupMore, groupUnlock, groupReach} {
					names = append(names, by[id].title)
				}
				for _, name := range names {
					r := group(name)
					if r.X != 88+24 || r.W != 656-48 || r.Y < bottom {
						t.Errorf("%s: %s at %+v, the one before ends at %v", where, name, r, bottom)
					}
					bottom = r.Y + r.H
				}
				for i, c := range p.read().verdict().cells {
					if r, first := group(c.label()), group(p.read().verdict().cells[0].label()); r.Y != first.Y || i > 0 && r.X <= first.X {
						t.Errorf("%s: %s at %+v, the first at %+v", where, c.name, r, first)
					}
				}
				for _, id := range []string{groupUnlock, groupReach} {
					for i, r := range by[id].rows {
						a, ok1 := tile(tt, r)
						b, ok2 := tile(tt, by[id].rows[i-i%3])
						if !ok1 || !ok2 {
							t.Fatalf("%s: no tile %q", where, r.label())
						}
						at, first := a.Bounds, b.Bounds
						if at.Y != first.Y || i%3 > 0 && at.X <= first.X || at.H < 52 {
							t.Errorf("%s: %s at %+v, its row at %+v", where, r.name, at, first)
						}
					}
				}
				checkWhole(t, where, tt, 88+24, w-24, true)
				for _, r := range slices.Concat(by[groupExit].rows, by[groupLeak].rows) {
					if r.opens() {
						*p.opened(r.id) = true
					}
				}
				openTiles(p, i18n.T("Google 搜索"), "Docker Hub")
				settle(tt)
				checkWhole(t, where+", open", tt, 88+24, w-24, true)
			}
		}
	}
}

// openTiles opens the services named, one a group.
func openTiles(p *Page, unlock, reach string) {
	for _, g := range p.read().groups() {
		for _, r := range g.rows {
			if r.service {
				*p.opened(r.id) = r.name == unlock || r.name == reach
			}
		}
	}
}

type section struct {
	title string
	rows  []row
}

// checkWhole fails t where a text runs out of left…right or lies over another
// one, or, for touch, where a finger cannot hit what is to be pressed.
func checkWhole(t *testing.T, where string, tt *ui.Tester, left, right float32, touch bool) {
	t.Helper()
	all := tt.AccessAll()
	// The texts inside what is pressed are part of its name, not in all: those
	// that are on the page once can be found.
	inside := map[string]bool{}
	for _, s := range tt.Texts() {
		_, twice := inside[s]
		inside[s] = !twice
	}
	for _, a := range all { // it lists the names, too
		inside[a.Name] = false
	}
	for s, once := range inside {
		if r, ok := tt.Find(s); once && ok {
			all = append(all, ui.AccessInfo{Role: ui.RoleText, Name: s, Bounds: r})
		}
	}
	var texts []ui.AccessInfo
	for _, a := range all {
		b := a.Bounds
		if b.W == 0 || b.H == 0 {
			continue
		}
		if a.Role == ui.RoleText {
			if b.X+b.W > right+0.5 || b.X < left-0.5 && a.Name != i18n.T("检测") { // the test's own header
				t.Errorf("%s: %q runs out of the page: %+v", where, a.Name, b)
			}
			for _, o := range texts {
				if o.Bounds.X+o.Bounds.W > b.X+0.5 && b.X+b.W > o.Bounds.X+0.5 && o.Bounds.Y+o.Bounds.H > b.Y+1.5 && b.Y+b.H > o.Bounds.Y+1.5 {
					t.Errorf("%s: %q %+v lies over %q %+v", where, a.Name, b, o.Name, o.Bounds)
				}
			}
			texts = append(texts, a)
		}
		if touch && (a.Role == ui.RoleButton || a.Role == ui.RoleMenuButton || a.Role == ui.RoleDisclosure || a.Role == ui.RoleTextField) && (b.H < env.TouchSize-0.01 || b.W < env.TouchSize-0.01) {
			t.Errorf("%s: %q is %v × %v", where, a.Name, b.W, b.H)
		}
	}
	if len(texts) < 40 {
		t.Errorf("%s: only %d texts", where, len(texts))
	}
}

// 检测设置 stays open when its window turns or is split, as the dialog or as a
// phone's page; that is a dialog from the first wide window on, which the app
// going to the background leaves open. Closing it anywhere closes it for good.
func TestSettingsStay(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	p := New(e)
	view := func(c *ui.Context) { inApp(e, p.View)(c) }
	e.SetForm(env.FormTablet)
	tt := ui.NewTester(view, 1180, 820)
	form := func(f env.Form, w, h int) {
		e.SetForm(f)
		tt.SetSize(w, h)
		settle(tt)
	}
	dialog := func() bool { _, ok := tt.AccessByRole(ui.RoleDialog, "检测设置"); return ok }
	shows := func(what string, over, pushed bool) {
		t.Helper()
		title, _, ok := p.PhoneSub() // the shell asks on phones only
		ok = ok && e.Phone
		if dialog() != over || ok != pushed || pushed && title != "检测设置" {
			t.Errorf("%s: dialog %v, pushed %v %q", what, dialog(), ok, title)
		}
		if (over || pushed) && !tt.HasText("在线来源") {
			t.Errorf("%s: %q", what, tt.Texts())
		}
	}

	form(env.FormPhone, 390, 844)
	p.openSettings()
	settle(tt)
	shows("opened on a phone", false, true)
	form(env.FormTablet, 1180, 820)
	shows("then wide", true, false)
	p.Hidden() // the app went to the background: as for one opened there
	settle(tt)
	shows("wide, then back from the background", true, false)
	form(env.FormPhone, 390, 844)
	shows("narrow again", true, false)
	form(env.FormTablet, 744, 1133)
	click(t, tt, "关闭")
	settle(tt)
	shows("closed", false, false)
	form(env.FormPhone, 390, 844)
	shows("closed, narrow", false, false)
	p.openSettings()
	settle(tt)
	p.Hidden()
	settle(tt)
	shows("pushed, then back from the background", false, false)

	form(env.FormTablet, 1180, 820)
	click(t, tt, "检测设置")
	settle(tt)
	shows("opened on a tablet", true, false)
	form(env.FormPhone, 390, 844)
	shows("then narrow", true, false)
	form(env.FormTablet, 744, 1133)
	shows("then upright", true, false)
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	shows("closed by Escape", false, false)
	p.openSettings()
	form(env.FormPhone, 390, 844)
	click(t, tt, "关闭")
	settle(tt)
	shows("closed on a phone", false, false)
}

// With the system's text enlarged the page is whole too, lines, services and
// details, and the address on one line: on a phone, on a tablet either way up
// and in the desktop's smallest and default windows.
func TestLargeText(t *testing.T) {
	// All of the page is in sight: what is cut off at the end of the window has
	// smaller bounds. The fonts of Linux make it longer than those of macOS.
	const height = 16000
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		i18n.SetLang(lang)
		for _, c := range []struct {
			form        env.Form
			w           int
			left, right float32
		}{{env.FormPhone, 360, 16, 360 - 16}, {env.FormTablet, 744, 88 + 24, 744 - 24}, {env.FormTablet, 1180, 214 + 24, 1180 - 24},
			{env.FormDesktop, 1000, 212 + 24, 1000 - 24}, {env.FormDesktop, 1180, 212 + 24, 1180 - 24}} {
			for _, scale := range []float32{1.3, 2} {
				api := fake.NewInstant()
				set := api.Settings()
				set.Language, set.Probe = lang, model.ProbeSettings{IPQuery: true, IPPure: true, Registry: true, DualStack: true, NetworkLists: true, MoreServices: true, History: true}
				if err := api.SaveSettings(set); err != nil {
					t.Fatal(err)
				}
				api.ShowProbe(node, fake.ProbeMixed)
				api.ShowReach(node, fake.ReachMixed)
				e, _ := testEnv(api)
				e.SetForm(c.form)
				p := New(e)
				tt := newTester(p, c.w, height)
				tt.SetPreferences(ui.Preferences{TextScale: scale})
				*p.opened("ip:registry"), *p.opened("leak:DNS") = true, true
				settle(tt)
				where := fmt.Sprintf("%s, form %d, %d wide, %v", lang, c.form, c.w, scale)
				checkWhole(t, where, tt, c.left, c.right, c.form != env.FormDesktop)
				for _, open := range [][2]string{{"ChatGPT", "npm"}, {"Netflix", i18n.T("Google 接口")}} {
					openTiles(p, open[0], open[1])
					settle(tt)
					if _, ok := tt.Find(i18n.Tf("授权片 %d", 1)); ok != (open[0] == "Netflix") {
						t.Errorf("%s: Netflix open %v", where, ok)
					}
					if foot, ok := tt.Find(p.read().footnote()); !ok || foot.Y+foot.H > height-1 {
						t.Fatalf("%s, open %s: the page is longer than the window: %v %+v", where, open[0], ok, foot)
					}
					checkWhole(t, where+", open "+open[0], tt, c.left, c.right, c.form != env.FormDesktop)
				}
				oneLine(t, where, tt, p.read().verdict().title)
				verdictWhole(t, where, p, tt, c.form, scale)
			}
		}
	}
}

// longest has the longest IPv4 address there is in place of the sample's.
type longest struct{ *calls }

const longIP = "203.208.140.206"

func (l longest) Probe() model.ProbeState {
	s := l.calls.Probe()
	s.IP = maps.Clone(s.IP)
	for name, r := range s.IP {
		if len(r.Addresses) > 0 {
			r.Addresses = slices.Clone(r.Addresses)
			r.Addresses[0].IP = longIP
			s.IP[name] = r
		}
	}
	return s
}

// The longest IPv4 address is on one line of the verdict in every window, the
// flag before it or not, the text enlarged or not.
func TestAddressOneLine(t *testing.T) {
	for _, c := range []struct {
		form env.Form
		w    int
	}{{env.FormDesktop, 1000}, {env.FormDesktop, 1180}, {env.FormTablet, 1000}, {env.FormTablet, 1180}, {env.FormTablet, 744}, {env.FormPhone, 360}, {env.FormPhone, 390}} {
		for _, scale := range []float32{1, 1.1, 1.2, 1.3, 1.5, 2} {
			for _, flags := range []bool{true, false} {
				api := &calls{Fake: fake.NewInstant()}
				api.ShowProbe(node, fake.ProbeOneAddress)
				e, _ := testEnv(api.Fake)
				e.API, e.Mac = longest{api}, flags
				e.SetForm(c.form)
				p := New(e)
				tt := newTester(p, c.w, 4000)
				tt.SetPreferences(ui.Preferences{TextScale: scale})
				settle(tt)
				oneLine(t, fmt.Sprintf("form %d, %d wide, %v, flags %v", c.form, c.w, scale, flags), tt, longIP)
				if scale != 1 {
					continue
				}
				// Not a heading's size: the figure's, a little less only where that has no
				// room before the figures.
				r, _ := tt.Find(longIP)
				least := byItself(c.form, env.TextHero, longIP).W
				figure, _ := tt.AccessByRole(ui.RoleGroup, p.read().verdict().cells[0].label())
				if b := figure.Bounds; b.Y < r.Y+r.H && r.X+least > b.X-24 {
					least *= 0.85
				}
				if r.W < least-0.01 {
					t.Errorf("form %d, %d wide, flags %v: the address is small: %+v, want %v", c.form, c.w, flags, r, least)
				}
			}
		}
	}
}

// byItself is s with nothing beside it, on one line of the level given.
func byItself(form env.Form, level env.TextLevel, s string) ui.Rect {
	tt := ui.NewTester(envtest.Themed(form, func(c *ui.Context) {
		ui.Column(c).AlignItems(ui.Start).Children(func() { env.Num(c, level, s).SingleLine() })
	}), 1000, 1000)
	tt.Frame()
	r, _ := tt.Find(s)
	return r
}

// oneLine fails t where the address ip, in the verdict, is broken: on one line
// it is as many times as wide as high as by itself, on two under half of it.
func oneLine(t *testing.T, where string, tt *ui.Tester, ip string) {
	t.Helper()
	one := byItself(env.FormDesktop, env.TextNumber, ip)
	if r, ok := tt.Find(ip); !ok || r.W/r.H < 0.8*one.W/one.H {
		t.Errorf("%s: %s at %+v (%v), on one line it is %v×%v", where, ip, r, ok, one.W, one.H)
	}
}

// verdictWhole fails t where the name of a figure of the verdict or what
// belongs to it is cut.
func verdictWhole(t *testing.T, where string, p *Page, tt *ui.Tester, form env.Form, scale float32) {
	t.Helper()
	// alone is s in lines of width, with nothing to cut it.
	alone := func(s string, width float32) ui.Rect {
		tt := ui.NewTester(envtest.Themed(form, func(c *ui.Context) {
			ui.Column(c).Width(width).AlignItems(ui.Start).Children(func() { env.Num(c, env.TextCaption, s) })
		}), 1000, 1000)
		tt.SetPreferences(ui.Preferences{TextScale: scale})
		tt.Frame()
		r, _ := tt.Find(s)
		return r
	}
	for _, x := range p.read().verdict().cells {
		box, ok := tt.AccessByRole(ui.RoleGroup, x.label())
		if !ok {
			t.Errorf("%s: no %q", where, x.name)
			continue
		}
		if need := alone(x.name, 900); scale == 1 && box.Bounds.W < need.W-0.5 { // enlarged, it wraps
			t.Errorf("%s: %q is cut: %v wide, needs %v", where, x.name, box.Bounds.W, need.W)
		}
		if x.note == "" {
			continue
		}
		if at, ok := tt.Find(x.note); !ok || at.H < alone(x.note, box.Bounds.W).H-0.5 {
			t.Errorf("%s: %q is cut: %+v (%v)", where, x.note, at, ok)
		}
	}
}

// The figures of a tablet on its side say all that belongs to them: its
// fingers open no tooltip.
func TestVerdictWholeTouch(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		i18n.SetLang(lang)
		for _, w := range []int{1000, 1180} {
			for _, st := range []fake.ProbeSample{fake.ProbeInProgress, fake.ProbeOneAddress, fake.ProbeTwoAddresses, fake.ProbeMixed, fake.ProbeSourcesFailed, fake.ProbeStale} {
				api := fake.NewInstant()
				set := api.Settings()
				set.Language, set.Probe = lang, model.ProbeSettings{IPQuery: true, IPPure: true, Registry: true, DualStack: true, NetworkLists: true, AppleRelay: true, SpamhausDROP: true, MoreServices: true, History: true}
				if err := api.SaveSettings(set); err != nil {
					t.Fatal(err)
				}
				api.ShowProbe(node, st)
				e, _ := testEnv(api)
				e.SetForm(env.FormTablet)
				p := New(e)
				tt := newTester(p, w, 4000)
				settle(tt)
				verdictWhole(t, fmt.Sprintf("%s, %d wide, state %d", lang, w, st), p, tt, env.FormTablet, 1)
			}
		}
	}
}

// Only Chinese has names for the countries and the narrow widths.
func TestByLanguage(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, c := range []struct {
		lang, country string
		width         float32
	}{{i18n.ZH, "日本", 4}, {i18n.EN, "JP", 14}, {i18n.JA, "JP", 14}, {i18n.KO, "JP", 14}} {
		i18n.SetLang(c.lang)
		if got := countryText("JP"); got != c.country {
			t.Errorf("%s: country %q, want %q", c.lang, got, c.country)
		}
		if got := byLang(4, 14); got != c.width {
			t.Errorf("%s: width %v, want %v", c.lang, got, c.width)
		}
	}
}

// pickExit opens the header's list of exits, searches it for name and
// chooses it.
func pickExit(t *testing.T, tt *ui.Tester, from, name string) {
	t.Helper()
	sel, ok := tt.Access("出口：" + from)
	if !ok {
		t.Fatalf("no list of exits: %+v", tt.AccessAll())
	}
	tt.ClickAt(sel.Bounds.X+sel.Bounds.W/2, sel.Bounds.Y+sel.Bounds.H/2)
	settle(tt)
	tt.Type(name)
	settle(tt)
	if _, ok := tt.AccessByRole(ui.RoleRadio, i18n.T("直连（本机）")); ok {
		t.Errorf("the search for %q leaves the direct connection", name)
	}
	row, ok := tt.AccessByRole(ui.RoleRadio, name)
	if !ok {
		t.Fatalf("no %q in the list: %q", name, tt.Texts())
	}
	tt.ClickAt(row.Bounds.X+row.Bounds.W/2, row.Bounds.Y+row.Bounds.H/2)
	settle(tt)
}
