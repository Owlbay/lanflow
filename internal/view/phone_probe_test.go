package view

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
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
	s := New(api, Options{Phone: true, Sync: true})
	t.Cleanup(s.Close)
	tt := ui.NewTester(s.View, 360, 780)
	tt.SetInsets(24, 0, 0, 0)
	s.navigate(env.Probe, "")
	tt.Frame()
	return api, s, tt
}

func settlePhone(tt *ui.Tester) {
	tt.Advance(time.Second)
	for range 4 {
		tt.Frame()
	}
}

// TestPhoneProbeTabsStay checks that 检测's tabs stay where they are,
// the first line of the page, whichever is chosen, with results or not.
func TestPhoneProbeTabsStay(t *testing.T) {
	phoneLooksLangs(t, func(t *testing.T) {
		_, _, tt := newPhoneProbe(t)
		tabs := []string{i18n.T("泄漏检查"), i18n.T("IP 纯净度"), i18n.T("解锁检测")}
		run := []string{i18n.T("开始检查"), i18n.T("检测出口"), i18n.T("开始检测")}
		first, ok := tt.AccessByRole(ui.RoleTab, tabs[0])
		if !ok || first.Bounds.H == 0 {
			t.Fatalf("no tab %q: %q", tabs[0], tt.Texts())
		}
		for _, results := range []bool{false, true} {
			for i, tab := range tabs {
				click(t, tt, tab)
				settlePhone(tt)
				if results {
					click(t, tt, run[i])
					settlePhone(tt)
				}
				a, ok := tt.AccessByRole(ui.RoleTab, tab)
				if !ok || !a.Selected || a.Bounds.Y != first.Bounds.Y || a.Bounds.H != first.Bounds.H {
					t.Errorf("tab %q (results %v): %v %+v, want y %v", tab, results, ok, a, first.Bounds.Y)
				}
				btn, ok := tt.AccessByRole(ui.RoleButton, i18n.T("出口"))
				if ok != (i > 0) || ok && btn.Bounds.Y < a.Bounds.Y+a.Bounds.H {
					t.Errorf("tab %q: 出口 shown %v at %+v", tab, ok, btn.Bounds)
				}
			}
		}
	})
}

// TestPhoneTouchTargetsProbe checks that whatever a finger taps on 检测 is
// at least env.TouchSize each way. The segments of the tabs are the one
// exception: env.SegmentStrip's are about 34 high by design.
func TestPhoneTouchTargetsProbe(t *testing.T) {
	phoneLooksLangs(t, func(t *testing.T) {
		api, _, tt := newPhoneProbe(t)
		segments := map[string]bool{i18n.T("泄漏检查"): true, i18n.T("IP 纯净度"): true, i18n.T("解锁检测"): true}
		check := func(where string, want ...string) {
			t.Helper()
			// A box is reported as its scroll container clips it: the most
			// seen of it while the page scrolls is its size.
			type key struct {
				role ui.Role
				name string
			}
			seen := map[key]ui.Rect{}
			for range 12 {
				for _, a := range tt.AccessAll() {
					if a.Role != ui.RoleButton && a.Role != ui.RoleRadio && a.Role != ui.RoleLink && a.Role != ui.RoleTab && a.Role != ui.RoleTextField && !a.Focusable {
						continue
					}
					if a.Role == ui.RoleTab && segments[a.Name] {
						continue
					}
					k := key{a.Role, a.Name}
					r := seen[k]
					seen[k] = ui.Rect{W: max(r.W, a.Bounds.W), H: max(r.H, a.Bounds.H)}
				}
				tt.Scroll(180, 500, 0, 150)
				settlePhone(tt)
			}
			names := map[string]bool{}
			for k, r := range seen {
				names[k.name] = true
				if r.W < env.TouchSize || r.H < env.TouchSize {
					t.Errorf("%s: %v %q is %v × %v", where, k.role, k.name, r.W, r.H)
				}
			}
			for _, w := range want {
				if !names[w] {
					t.Errorf("%s: %q not found among %v", where, w, names)
				}
			}
			tt.Scroll(180, 500, 0, -3000)
			settlePhone(tt)
		}

		more := i18n.T("更多")
		check("leak", more, i18n.T("附加对比的域名（可选）"), i18n.T("开始检查"))
		click(t, tt, i18n.T("开始检查"))
		settlePhone(tt)
		check("leak results", i18n.T("重新检查"), "WebRTC · "+i18n.T("部分"))
		click(t, tt, "WebRTC · "+i18n.T("部分"))
		settlePhone(tt)
		check("leak details")

		click(t, tt, i18n.T("IP 纯净度"))
		settlePhone(tt)
		check("ip", i18n.T("出口"), i18n.T("检测出口"), i18n.T("在线检测"), i18n.T("在浏览器中检查 IP 纯净度"))
		target := probeTarget(t, tt)
		if err := api.ProbeIP(target, true); err != nil {
			t.Fatal(err)
		}
		settlePhone(tt)
		check("ip results", i18n.T("重新检测"))

		click(t, tt, i18n.T("解锁检测"))
		settlePhone(tt)
		click(t, tt, i18n.T("开始检测"))
		settlePhone(tt)
		check("unlock results", i18n.T("出口"), i18n.T("重新检测"))

		click(t, tt, i18n.T("出口"))
		settlePhone(tt)
		check("exits", i18n.T("返回"), target)
	})
}

// probeTarget is the exit 检测 checks: the main group's node.
func probeTarget(t *testing.T, tt *ui.Tester) string {
	t.Helper()
	const node = "东京 03"
	if !tt.HasText(node) {
		t.Fatalf("no %q: %q", node, tt.Texts())
	}
	return node
}

// TestPhoneProbeExit chooses an exit in the pushed list: the row shows it,
// the check uses it, and back leaves the choice as it was.
func TestPhoneProbeExit(t *testing.T) {
	phoneLooksLangs(t, func(t *testing.T) {
		api, s, tt := newPhoneProbe(t)
		click(t, tt, i18n.T("IP 纯净度"))
		settlePhone(tt)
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
		click(t, tt, i18n.T("检测出口"))
		settlePhone(tt)
		if api.Probe().IP[model.ProbeDirect].IP == "" {
			t.Fatalf("the check did not use the choice: %+v", api.Probe().IP)
		}
	})
}

// TestPhoneProbeReport: the top bar's ⋯ has the report's actions, disabled
// until there is one.
func TestPhoneProbeReport(t *testing.T) {
	phoneLooksLangs(t, func(t *testing.T) {
		_, s, tt := newPhoneProbe(t)
		out := filepath.Join(t.TempDir(), "report.md")
		s.getPage(env.Probe).(*probe.Page).SetReportIO(func(fn func()) { fn() }, func(string) (string, bool) { return out, true })
		choose := func(item string) error {
			t.Helper()
			a, ok := tt.Access(i18n.T("更多"))
			if !ok {
				t.Fatalf("no ⋯: %q", tt.Texts())
			}
			tapAt(tt, a.Bounds)
			if m := strings.Join(tt.Menu(), "|"); !strings.Contains(m, i18n.T("复制报告")) || !strings.Contains(m, i18n.T("导出报告")) {
				t.Fatalf("menu %q", m)
			}
			err := tt.ChooseMenuItem(item)
			tt.CloseMenu()
			// The toast, over the top bar on iOS, leaves.
			for range 4 {
				tt.Advance(5 * time.Second)
				tt.Frame()
			}
			return err
		}
		for _, item := range []string{i18n.T("复制报告"), i18n.T("导出报告")} {
			if err := choose(item); err == nil {
				t.Errorf("%q is enabled without a report", item)
			}
		}
		click(t, tt, i18n.T("开始检查"))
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
		if b, err := os.ReadFile(out); err != nil || !strings.Contains(string(b), "WebRTC") {
			t.Errorf("exported %q, %v", b, err)
		}
	})
}
