package probe

import (
	"errors"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// The default report tells nothing about whose exit it is; the complete
// one is written only once the user has agreed.
func TestReportRedaction(t *testing.T) {
	api, p, r, tt := open(t, 1180, 1100)
	out := filepath.Join(t.TempDir(), "report.md")
	p.SetReportIO(func(fn func()) { fn() })
	p.e.SaveDialog = func(mygo.SaveDialogOptions) (string, error) { return out, nil }
	var agree func()
	p.e.Confirm = func(title, body, ok string, danger bool, onOK func()) {
		if !strings.Contains(body, "完整 IP 地址") || !strings.Contains(body, "节点名") {
			t.Errorf("the confirmation does not say what the report holds: %q", body)
		}
		agree = onOK
	}
	secret := []string{
		"45.76.211.38", "45.76.208.0", "45.76.0.0", "45.77.255.255", "116.227.38.12", // the exit, its blocks, this machine
		"2001:19f0:7001", "2001:19f0:7000", "fe3c:9d12",
		"45.76.211.38.vultrusercontent.com",
		"104.28.157.42",  // as a website sees the exit
		"东京 03", "东京 04", // the exit and the one with the same address
	}
	anyIPv4 := regexp.MustCompile(`\d+\.\d+\.\d+\.\d+`)
	for _, state := range []fake.ProbeSample{fake.ProbeInProgress, fake.ProbeOneAddress, fake.ProbeTwoAddresses, fake.ProbeSourcesFailed, fake.ProbeWebExit} {
		api.ShowProbe(node, state)
		tt.Frame()
		choose(t, tt, "复制报告")
		masked := tt.Clipboard()
		if !strings.HasPrefix(masked, "# 检测报告 · 节点\n") {
			t.Fatalf("state %d: %q", state, masked)
		}
		for _, s := range secret {
			if strings.Contains(masked, s) {
				t.Errorf("state %d: the report has %q:\n%s", state, s, masked)
			}
		}
		for _, ip := range anyIPv4.FindAllString(masked, -1) {
			if !strings.HasPrefix(ip, "198.18.") && !strings.HasPrefix(ip, "192.168.") {
				t.Errorf("state %d: the report has %q", state, ip)
			}
		}
	}

	api.ShowProbe(node, fake.ProbeTwoAddresses)
	tt.Frame()
	choose(t, tt, "复制报告")
	for _, s := range []string{"45.76.x.x", "2001:19f0:x", "vultrusercontent.com", "节点", "IPPure 42 / 100"} {
		if !strings.Contains(tt.Clipboard(), s) {
			t.Errorf("the report lacks %q:\n%s", s, tt.Clipboard())
		}
	}
	export := func(item string) string {
		t.Helper()
		_ = os.Remove(out)
		choose(t, tt, item)
		settle(tt)
		b, _ := os.ReadFile(out)
		return string(b)
	}
	if got := export("导出报告…"); !strings.Contains(got, "45.76.x.x") || strings.Contains(got, "45.76.211.38") || agree != nil {
		t.Fatalf("exported:\n%s", got)
	}
	if got := export("导出完整报告…"); got != "" || agree == nil {
		t.Fatalf("the complete report was written before the user agreed: %q", got)
	}
	agree()
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"# 检测报告 · 东京 03", "45.76.211.38", "2001:19f0:7001:2ab5:5400:4ff:fe3c:9d12", "45.76.211.38.vultrusercontent.com", "东京 04"} {
		if !strings.Contains(string(b), s) {
			t.Errorf("the complete report lacks %q", s)
		}
	}
	// An exit only a website sees is masked and shown like the usual one.
	api.ShowProbe(node, fake.ProbeWebExit)
	if got := p.reportOf(node, false); !strings.Contains(got, "- 网页出口: 104.28.x.x · 美国") || !strings.Contains(got, "与常规出口 45.76.x.x（") {
		t.Errorf("the website's exit:\n%s", got)
	}
	if got := p.reportOf(node, true); !strings.Contains(got, "- 网页出口: 104.28.157.42 · 美国") {
		t.Errorf("the website's exit, complete:\n%s", got)
	}
	if s := p.readFor(node, api.Status()).secrets(); !slices.Contains(s.exits, netip.MustParseAddr("104.28.157.42")) {
		t.Errorf("secrets: %v", s.exits)
	}
	if last := r.toasts[len(r.toasts)-1]; last != "已导出" {
		t.Errorf("toast %q", last)
	}
}

func TestRedact(t *testing.T) {
	s := secrets{nodes: []string{"HK", "HK 01", "香港 | A"}, hosts: []string{"ec2-3-112-5-6.ap-northeast-1.compute.amazonaws.com", "a.b.example.co.uk."}}
	for _, c := range []struct{ in, want string }{
		{"203.0.113.10 · 203.0.113.0/24", "203.0.x.x · 203.0.x.x/24"},
		{"203.0.113.0 - 203.0.113.255", "203.0.x.x - 203.0.x.x"},
		{"2001:db8:1000::12，2001:db8:1000::/40", "2001:db8:x，2001:db8:x/40"},
		{"[2001:db8::1]:443", "[2001:db8:x]:443"},
		{"::ffff:203.0.113.9", "::ffff:203.0.x.x"},
		{"地址:2001:db8:1::2.", "地址:2001:db8:x."},
		{"检查时间: 2026-12-23 15:09:38", "检查时间: 2026-12-23 15:09:38"},
		{"192.168.1.2 198.18.0.1 127.0.0.1 fe80::1 fd00::2", "192.168.1.2 198.18.0.1 127.0.0.1 fe80::1 fd00::2"},
		{"NET-203-0-113-0-1 NET6-2001-DB8-1000-1", "NET-203-0-x-x-x NET6-2001-DB8-x"},
		{"HK 01、HK、HKG HK。", "节点、节点、HKG 节点。"},
		{"x 香港 | A x", "x 节点 x"},
		{"ec2-3-112-5-6.ap-northeast-1.compute.amazonaws.com a.b.example.co.uk.", "amazonaws.com example.co.uk"},
		{`Get "https://203.0.113.9/cdn-cgi/trace?x=1": EOF`, `Get "…": EOF`},
		{"104.16.124.96, 104.16.123.96", "104.16.x.x, 104.16.x.x"},
	} {
		if got := redact(c.in, s); got != c.want {
			t.Errorf("redact(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// Names and addresses are matched in the text as written, not in what
// masking one of them left.
func TestRedactMixed(t *testing.T) {
	exit := func(ptr string, nodes ...string) secrets {
		s := state{target: nodes[0], ip: model.IPReport{SameExit: nodes[1:], Addresses: []model.ExitAddress{{IP: "45.76.211.38", Registry: &model.Registry{PTR: []string{ptr}}}}}}
		return s.secrets()
	}
	for _, c := range []struct {
		s        secrets
		in, want string
	}{
		// A reverse name that is an address, also spelled backwards.
		{exit("45.76.211.38", "A"), "地址: 45.76.211.38 反向域名: 45.76.211.38", "地址: 45.76.x.x 反向域名: 45.76.x.x"},
		{exit("45.76.211.38.", "A"), "反向域名: 45.76.211.38.", "反向域名: 45.76.x.x."},
		{exit("38.211.76.45", "A"), "45.76.211.38 · 38.211.76.45", "45.76.x.x · x.x.x.x"},
		{exit("211.38", "A"), "反向域名: 211.38", "反向域名: …"},
		{exit("211-38.lan", "A"), "反向域名: 211-38.lan", "反向域名: …"},
		{exit("45-76-211-38.com", "A"), "反向域名: 45-76-211-38.com", "反向域名: 45-76-x-x.com"},
		// One name within another.
		{exit("jp1.myvps.net", "jp1.myvps.net 家宽专线"), "检测报告 · jp1.myvps.net 家宽专线，反向域名: jp1.myvps.net", "检测报告 · 节点，反向域名: myvps.net"},
		{exit("jp1.myvps.net", "jp1"), "jp1: jp1.myvps.net", "节点: myvps.net"},
		{exit("jp1.myvps.net", "myvps.net"), "myvps.net: jp1.myvps.net", "节点: 节点"},
		{exit("jp1.myvps.net", "jp1.myvps.net"), "jp1.myvps.net", "节点"},
		// Names made of numbers, which addresses hold too.
		{exit("a.example.com", "38", "211", "45.76"), "45.76.211.38 38 211 45.76 45.76.208.0/20", "45.76.x.x 节点 节点 节点 45.76.x.x/20"},
		{exit("a.example.com", "45.76.211.38 自建"), "45.76.211.38 自建、45.76.211.38", "节点、45.76.x.x"},
		// Organisations, errors and the remark about the path.
		{exit("a.example.com", "东京 03"), "登记组织: Customer 45.76.211.38 (VULTR-45-76-211, CUST_45_76_211_38)", "登记组织: Customer 45.76.x.x (VULTR-45-76-x, CUST_45_76_x_x)"},
		{exit("a.example.com", "东京 03"), "38.211.76.45.in-addr.arpa 211.76.45.in-addr.arpa", "x.x.x.x.in-addr.arpa x.x.x.in-addr.arpa"},
		{exit("a.example.com", "东京 03"), `东京 03: dial tcp 45.76.211.38:443: "东京 03" lookup a.example.com: no such host`, `节点: dial tcp 45.76.x.x:443: "节点" lookup example.com: no such host`},
		{exit("a.example.com", "东京 03", "东京 03 备用"), "入口 45.76.211.38 → 落地 东京；东京 03 备用、东京 03", "入口 45.76.x.x → 落地 东京；节点、节点"},
		{exit("a.example.com", "A"), "v1.19.33 2026-12-23 15:09:38 192.168.1.2", "v1.19.33 2026-12-23 15:09:38 192.168.1.2"},
	} {
		if got := redact(c.in, c.s); got != c.want {
			t.Errorf("redact(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	// In a whole report.
	s := state{target: "jp1.myvps.net 家宽专线", hasIP: true, ip: model.IPReport{Error: "x", Addresses: []model.ExitAddress{{IP: "45.76.211.38",
		Local: model.EndpointInfo{ISP: "45.76.211.38 LLC"}, Registry: &model.Registry{RDAPStatus: model.SourceOK, Prefix: "45.76.208.0/20", PTR: []string{"45.76.211.38", "jp1.myvps.net"}}}}}}
	rep := s.report(false)
	for _, bad := range []string{"211.38", "211", "家宽", "jp1"} {
		if strings.Contains(rep, bad) {
			t.Errorf("the report has %q:\n%s", bad, rep)
		}
	}
}

// The report has the three groups in order, those without a result as
// 未检测; nothing to report disables its items.
func TestReportGroups(t *testing.T) {
	api, p, _, tt := open(t, 1180, 1100)
	click(t, tt, "更多")
	for _, item := range []string{"复制报告", "导出报告…", "导出完整报告…"} {
		if tt.ChooseMenuItem(item) == nil {
			t.Fatalf("%s without a report: %q", item, tt.Menu())
		}
	}
	tt.CloseMenu()
	tt.Frame()
	if err := api.ProbeUnlock(node); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	rep := p.reportOf(node, true)
	for _, s := range []string{"# 检测报告 · 东京 03\n", "\n## 本机泄漏\n\n未检测\n", "\n## 出口 IP · 东京 03\n\n未检测\n", "\n## 服务解锁 · 东京 03\n", "| Netflix | 部分可用 |"} {
		if !strings.Contains(rep, s) {
			t.Errorf("missing %q:\n%s", s, rep)
		}
	}
	api.ShowProbe(node, fake.ProbeTwoAddresses)
	rep = p.reportOf(node, true)
	last := 0
	for _, s := range []string{"## 本机泄漏", "### DNS — 部分", "## 出口 IP", "### 45.76.211.38", "- IPQuery: 风险分 0 / 100", "### 2001:19f0", "- IPPure: 风险分 42 / 100", "### 数据来源", "- Cloudflare: ", "## 服务解锁", "| ChatGPT | "} {
		i := strings.Index(rep[last:], s)
		if i < 0 {
			t.Fatalf("%q is missing or out of order:\n%s", s, rep)
		}
		last += i
	}
	if name := reportFileName(); !regexpName.MatchString(name) {
		t.Errorf("file name %q", name)
	}
	if n := p.reportOf(model.ProbeDirect, false); !strings.HasPrefix(n, "# 检测报告 · 直连（本机）") {
		t.Errorf("direct: %q", n)
	}
}

var (
	regexpName = regexp.MustCompile(`^lanflow-probe-report-\d{8}-\d{4}\.md$`)
)

func TestReportSaved(t *testing.T) {
	api, p, _, tt := open(t, 1180, 1100)
	p.SetReportIO(func(fn func()) { fn() })
	api.ShowProbe(node, fake.ProbeTwoAddresses)
	tt.Frame()
	for _, full := range []bool{false, true} {
		envtest.CheckExport(t, p.e, envtest.ExportCheck{Name: "lanflow-probe-report-*.md", Has: []string{p.reportOf(node, full)},
			Run: func() { p.exportReport(node, full) }})
	}
}

// A report that is not written says first that the export failed.
func TestReportNotSaved(t *testing.T) {
	api, p, _, tt := open(t, 1180, 1100)
	p.SetReportIO(func(fn func()) { fn() })
	api.ShowProbe(node, fake.ProbeTwoAddresses)
	tt.Frame()
	path := filepath.Join(t.TempDir(), "no", "x.md")
	p.e.SaveDialog = func(mygo.SaveDialogOptions) (string, error) { return path, nil }
	var err error
	p.e.RunThen = func(job func() error, done func(error)) { err = job(); done(err) }
	var said env.Note
	p.e.Notify = func(n env.Note) { said = n }
	p.exportReport(node, false)
	if !errors.Is(err, fs.ErrNotExist) || said.Title != "文件没有导出" || !strings.HasPrefix(said.Detail, "导出失败：open ") {
		t.Errorf("%v, said %+v", err, said)
	}
}
