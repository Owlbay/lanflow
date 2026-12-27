package view

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
	"lanflow/internal/view/probe"
)

// phoneLooksLangs runs fn in both phone looks, in Chinese and in English.
func phoneLooksLangs(t *testing.T, fn func(t *testing.T)) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic); i18n.SetLang(i18n.ZH) })
	for _, look := range []struct {
		name string
		look mobile.Look
	}{{"cupertino", mobile.Cupertino}, {"material", mobile.Material}} {
		for _, lang := range []string{i18n.ZH, i18n.EN} {
			mobile.SetLook(look.look)
			i18n.SetLang(lang)
			t.Run(look.name+"/"+lang, fn)
		}
	}
}

// newPhoneProbe is a phone 360 × 780, the narrowest the app lays out for,
// showing 检测.
func newPhoneProbe(t *testing.T) (*fake.Fake, *Shell, *ui.Tester) {
	t.Helper()
	api := fake.NewInstant()
	s := New(api, Options{Mobile: true, Sync: true})
	t.Cleanup(s.Close)
	tt := newSketchTester(t, s.View, 360, 780)
	tt.SetInsets(24, 0, 0, 0)
	s.navigate(env.Probe, "")
	tt.Frame()
	return api, s, tt
}

// settlePhone lets what moves come to rest, then draws until a frame shows
// what the one before it did, 4 at most. In a view that goes on moving, the
// first has drawn 20 already (Tester.Frame).
func settlePhone(tt *ui.Tester) {
	pass(tt, time.Second)
	was := tt.AccessAll()
	for range 4 {
		tt.Frame()
		if tt.FramePending() {
			return
		}
		now := tt.AccessAll()
		if reflect.DeepEqual(was, now) {
			return
		}
		was = now
	}
}

// untilStill calls step until it no longer changes what is on the screen,
// twice in a row, or max times. Frames are slow under the race detector:
// a test that scrolls to the end or waits for lines to open need not draw
// the rest of a fixed number of them.
func untilStill(tt *ui.Tester, max int, step func()) {
	was, still := tt.AccessAll(), 0
	for i := 0; i < max && still < 2; i++ {
		step()
		now := tt.AccessAll()
		if reflect.DeepEqual(was, now) {
			still++
		} else {
			still = 0
		}
		was = now
	}
}

// TestPhoneProbeLayout checks that the exit, the button and the groups stand
// in this order in every state, and that no text runs off the screen.
func TestPhoneProbeLayout(t *testing.T) {
	phoneLooksLangs(t, func(t *testing.T) {
		api, _, tt := newPhoneProbe(t)
		setChecks(t, api, allChecks)
		tt.SetSize(360, 6000) // all in view at once
		for _, state := range []fake.ProbeSample{fake.ProbeNotRun, fake.ProbeInProgress, fake.ProbeOneAddress, fake.ProbeTwoAddresses, fake.ProbeSourcesFailed, fake.ProbeMixed, fake.ProbeStale, fake.ProbeLeakNotice} {
			api.ShowProbe(probeNode, state)
			settlePhone(tt)
			run := i18n.T("重新检测")
			switch state {
			case fake.ProbeNotRun:
				run = i18n.T("开始检测")
			case fake.ProbeInProgress:
				run = i18n.T("停止")
			}
			exit, ok1 := tt.AccessByRole(ui.RoleButton, i18n.T("出口"))
			btn, ok2 := tt.AccessByRole(ui.RoleButton, run)
			if !ok1 || !ok2 || exit.Bounds.Y >= btn.Bounds.Y {
				t.Fatalf("state %d: 出口 %v %+v, %q %v %+v", state, ok1, exit.Bounds, run, ok2, btn.Bounds)
			}
			// Under them the verdict and the groups, 出口 IP first.
			y := btn.Bounds.Y
			for _, name := range []string{i18n.T("结论"), i18n.T("出口 IP") + " · " + probeNode, i18n.T("本机泄漏"), i18n.T("服务解锁") + " · " + probeNode, i18n.T("更多服务") + " · " + probeNode, i18n.T("稳定性与历史") + " · " + probeNode} {
				g, ok := tt.AccessByRole(ui.RoleGroup, name)
				if !ok || g.Bounds.Y <= y {
					t.Fatalf("state %d: %q %v %+v, under %v", state, name, ok, g.Bounds, y)
				}
				y = g.Bounds.Y
			}
			if btn.Bounds.W < 360-3*env.PhoneGap {
				t.Errorf("state %d: the button is %v wide", state, btn.Bounds.W)
			}
			for _, text := range tt.Texts() {
				if r, ok := tt.Find(text); ok && r.W > 0 && (r.X < -1 || r.X+r.W > 361) {
					t.Errorf("state %d: %q runs off the screen: %+v", state, text, r)
				}
			}
		}
	})
}

// TestPhoneTouchTargetsProbe checks that whatever a finger taps on 检测 is
// at least env.TouchSize each way.
func TestPhoneTouchTargetsProbe(t *testing.T) {
	phoneLooksLangs(t, func(t *testing.T) {
		api, s, tt := newPhoneProbe(t)
		setChecks(t, api, onlineChecks)
		tt.Frame()
		check := func(where string, want ...string) {
			t.Helper()
			// A box is reported as its scroll container clips it: the most
			// seen of it while the page scrolls is its size.
			type key struct {
				role ui.Role
				name string
			}
			seen := map[key]ui.Rect{}
			look := func() {
				for _, a := range tt.AccessAll() {
					if a.Role != ui.RoleButton && a.Role != ui.RoleRadio && a.Role != ui.RoleLink && a.Role != ui.RoleTab && a.Role != ui.RoleTextField && a.Role != ui.RoleSwitch && !a.Focusable ||
						a.Search { // read without its frame, which takes the tap too
						continue
					}
					k := key{a.Role, a.Name}
					r := seen[k]
					seen[k] = ui.Rect{W: max(r.W, a.Bounds.W), H: max(r.H, a.Bounds.H)}
				}
			}
			look()
			untilStill(tt, 60, func() {
				tt.Scroll(180, 500, 0, 400) // the screen shows over 600
				look()
			})
			names := map[string]bool{}
			for k, r := range seen {
				names[k.name] = true
				if r.W < env.TouchSize-0.01 || r.H < env.TouchSize-0.01 { // 43.999985 is 44
					t.Errorf("%s: %v %q is %v × %v", where, k.role, k.name, r.W, r.H)
				}
			}
			for _, w := range want {
				if !names[w] {
					t.Errorf("%s: %q not found among %v", where, w, names)
				}
			}
			tt.Scroll(180, 500, 0, -5000)
			settlePhone(tt)
		}
		again := func(group string) string { return i18n.Tf("只重新检测 %s", group) }
		exitGroup := i18n.T("出口 IP") + " · " + probeNode

		dns := i18n.T("DNS 对比") + " · "
		openLines(t, tt, dns+i18n.T("未检测")+" · "+i18n.T("系统、内核与公共 DNS 的结果是否一致"))
		tt.Scroll(180, 500, 0, -5000)
		settlePhone(tt)
		check("before", i18n.Tf("启用 %s", i18n.T("网段名单")), i18n.Tf("启用 %s", i18n.T("更多服务")), i18n.Tf("启用 %s", i18n.T("历史")), i18n.Tf("开始 %s", i18n.T("三轮复测")), i18n.T("更多"), i18n.T("出口"), i18n.T("开始检测"), i18n.T("附加对比的域名（可选）"),
			again(i18n.T("本机泄漏")), again(exitGroup), again(i18n.T("服务解锁")+" · "+probeNode))
		click(t, tt, i18n.T("开始检测"))
		settlePhone(tt)
		if api.Probe().Run.Running || len(api.Probe().Unlock[probeNode].Results) == 0 {
			t.Fatalf("the check did not run: %+v", api.Probe())
		}
		check("results", i18n.T("重新检测"), dns+i18n.T("正常")+" · "+i18n.T("系统解析器的结果与内核或公共 DNS 一致"))
		// Every line opened, with the links in the details.
		untilStill(tt, 40, func() {
			for _, a := range tt.AccessAll() {
				if a.Role == ui.RoleDisclosure && !a.Expanded && a.Bounds.H >= env.TouchSize {
					_ = tt.Click(a.Name)
					pass(tt, time.Second)
				}
			}
			tt.Scroll(180, 500, 0, 150)
		})
		tt.Scroll(180, 500, 0, -5000)
		settlePhone(tt)
		check("details", i18n.T("在浏览器中检查 IP 纯净度"))
		api.ShowProbe(probeNode, fake.ProbeInProgress)
		settlePhone(tt)
		check("running", i18n.T("停止"))

		click(t, tt, i18n.T("出口"))
		settlePhone(tt)
		if s.phoneTitle() != i18n.T("出口") {
			t.Fatalf("title %q", s.phoneTitle())
		}
		check("exits", i18n.T("返回"), probeNode)

		// Everything on, with 检测设置 and its switches.
		click(t, tt, i18n.T("返回"))
		settlePhone(tt)
		allOn(fake.StabilityChanged, fake.HistoryChanged).show(t, api, s)
		settlePhone(tt)
		check("all on", i18n.Tf("只重新检测 %s", i18n.T("更多服务")+" · "+probeNode), i18n.Tf("开始 %s", i18n.T("三轮复测")))
		openCheckSettings(t, s, tt)
		check("settings", i18n.T("返回"), "IPQuery", "IPPure", i18n.T("登记与路由"), i18n.T("双栈"), i18n.T("官方网段与 Tor"), "Spamhaus DROP", i18n.T("iCloud 专用代理"),
			i18n.T("检测更多服务"), i18n.T("记录检测历史"), i18n.T("立即更新"), i18n.T("清除历史…"))
	})
}

// probeNode is the exit 检测 checks: the main group's node.
const probeNode = "东京 03"

// TestPhoneProbeLeavesExits: leaving 检测 with the list of exits pushed and
// coming back shows 检测 itself.
func TestPhoneProbeLeavesExits(t *testing.T) {
	phoneLooksLangs(t, func(t *testing.T) {
		_, s, tt := newPhoneProbe(t)
		click(t, tt, i18n.T("出口"))
		settlePhone(tt)
		if s.phoneTitle() != i18n.T("出口") {
			t.Fatalf("title %q", s.phoneTitle())
		}
		tapTab(t, tt, env.Title(env.Overview))
		settlePhone(tt)
		if s.Page() != env.Overview {
			t.Fatalf("page %q", s.Page())
		}
		s.navigate(env.Probe, "")
		settlePhone(tt)
		if s.phoneTitle() != i18n.T("检测") || !tt.HasText(i18n.T("开始检测")) {
			t.Fatalf("back on %q: %q", s.phoneTitle(), tt.Texts())
		}
	})
}

// TestPhoneProbeExit chooses an exit in the pushed list: the row shows it,
// the check uses it, and back leaves the choice as it was.
func TestPhoneProbeExit(t *testing.T) {
	phoneLooksLangs(t, func(t *testing.T) {
		api, s, tt := newPhoneProbe(t)
		open := func() {
			t.Helper()
			click(t, tt, i18n.T("出口"))
			settlePhone(tt)
			if s.phoneTitle() != i18n.T("出口") {
				t.Fatalf("title %q", s.phoneTitle())
			}
		}
		open()
		if a, ok := tt.AccessByRole(ui.RoleRadio, "东京 03"); !ok || !a.Checked || a.Bounds.H == 0 {
			t.Fatalf("the current exit is not checked in view: %v %+v", ok, a)
		}
		click(t, tt, i18n.T("返回"))
		settlePhone(tt)
		if s.phoneTitle() != i18n.T("检测") || !tt.HasText("东京 03") {
			t.Fatalf("after back: %q %q", s.phoneTitle(), tt.Texts())
		}
		open()
		tt.Scroll(180, 400, 0, -3000)
		settlePhone(tt)
		click(t, tt, i18n.T("直连（本机）"))
		settlePhone(tt)
		if s.phoneTitle() != i18n.T("检测") {
			t.Fatalf("the choice did not go back: %q", s.phoneTitle())
		}
		click(t, tt, i18n.T("开始检测"))
		settlePhone(tt)
		if len(api.Probe().IP[model.ProbeDirect].Addresses) == 0 {
			t.Fatalf("the check did not use the choice: %+v", api.Probe().IP)
		}
	})
}

// TestPhoneProbeReport: the top bar's ⋯ has the report's actions, disabled
// until there is one.
func TestPhoneProbeReport(t *testing.T) {
	envtest.Temp(t)
	phoneLooksLangs(t, func(t *testing.T) {
		_, s, tt := newPhoneProbe(t)
		out := filepath.Join(t.TempDir(), "report.md")
		s.getPage(env.Probe).(*probe.Page).SetReportIO(func(fn func()) { fn() })
		s.env.SaveCopy = func(path, name string) (string, error) {
			b, err := os.ReadFile(path)
			if err != nil {
				return "", err
			}
			return name, os.WriteFile(out, b, 0o600)
		}
		choose := func(item string) error {
			t.Helper()
			a, ok := tt.Access(i18n.T("更多"))
			if !ok {
				t.Fatalf("no ⋯: %q", tt.Texts())
			}
			tapAt(tt, a.Bounds)
			if m := strings.Join(tt.Menu(), "|"); !strings.Contains(m, i18n.T("复制报告")) || !strings.Contains(m, i18n.T("导出报告")) || !strings.Contains(m, i18n.T("导出完整报告…")) {
				t.Fatalf("menu %q", m)
			}
			err := tt.ChooseMenuItem(item)
			tt.CloseMenu()
			// The toast, over the top bar on iOS, leaves.
			for range 4 {
				pass(tt, 5*time.Second)
				tt.Frame()
			}
			return err
		}
		for _, item := range []string{i18n.T("复制报告"), i18n.T("导出报告"), i18n.T("导出完整报告…")} {
			if err := choose(item); err == nil {
				t.Errorf("%q is enabled without a report", item)
			}
		}
		click(t, tt, i18n.T("开始检测"))
		settlePhone(tt)
		if err := choose(i18n.T("复制报告")); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(tt.Clipboard(), "WebRTC") {
			t.Errorf("clipboard %q", tt.Clipboard())
		}
		if err := choose(i18n.T("导出报告")); err != nil {
			t.Fatal(err)
		}
		if b, err := os.ReadFile(out); err != nil || !strings.Contains(string(b), "WebRTC") || strings.Contains(string(b), "45.76.211.38") {
			t.Errorf("exported %q, %v", b, err)
		}
		// The complete report asks first.
		if err := os.Remove(out); err != nil {
			t.Fatal(err)
		}
		if err := choose(i18n.T("导出完整报告…")); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(out); err == nil {
			t.Fatal("exported before the user agreed")
		}
		click(t, tt, i18n.T("导出"))
		settlePhone(tt)
		if b, err := os.ReadFile(out); err != nil || !strings.Contains(string(b), "45.76.211.38") {
			t.Errorf("complete report %q, %v", b, err)
		}
	})
}
