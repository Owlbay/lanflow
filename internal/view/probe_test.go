package view

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// longNode is as long as providers name their nodes.
const longNode = "🇺🇸 美国洛杉矶 CN2 GIA 专线 IEPL 高级 Netflix/ChatGPT 解锁 倍率 x3.0 | Premium-Node-0123"

// longNames has the main group on longNode.
type longNames struct{ *fake.Fake }

func (l longNames) Proxies() model.ProxySnapshot {
	px := l.Fake.Proxies()
	px.Proxies[longNode] = px.Proxies[probeNode]
	for i := range px.Groups {
		if px.Groups[i].Name == px.MainGroup {
			px.Groups[i].Now = longNode
		}
	}
	return px
}

// TestProbeHeaderLongName: however long the exit's name is, 检测's header
// keeps its buttons in the window, whole and working: 停止 in a run too.
func TestProbeHeaderLongName(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		for _, w := range []int{MinWidth, DefaultWidth} {
			i18n.SetLang(lang)
			api := longNames{fake.NewInstant()}
			s := New(api, Options{Mac: true, Sync: true})
			t.Cleanup(s.Close)
			tt := newSketchTester(t, s.View, w, MinHeight)
			s.navigate(env.Probe, "")
			tt.Frame()
			// fits checks a control of the header and returns its box.
			fits := func(role ui.Role, name string) ui.Rect {
				t.Helper()
				a, ok := tt.AccessByRole(role, name)
				if !ok || a.Bounds.W < 24 || a.Bounds.X+a.Bounds.W > float32(w)-24+0.5 {
					t.Errorf("%s at %d: %q %v %+v", lang, w, name, ok, a.Bounds)
				}
				return a.Bounds
			}
			press := func(name string) {
				t.Helper()
				if err := tt.Click(name); err != nil {
					t.Fatalf("%s at %d: %v", lang, w, err)
				}
			}
			for _, state := range []fake.ProbeSample{fake.ProbeNotRun, fake.ProbeOneAddress, fake.ProbeInProgress} {
				api.ShowProbe(longNode, state)
				tt.Frame()
				run := map[fake.ProbeSample]string{fake.ProbeNotRun: "开始检测", fake.ProbeOneAddress: "重新检测", fake.ProbeInProgress: "停止"}[state]
				sel := fits(ui.RolePopUpButton, i18n.T("出口"))
				if sel.W > 220.5 || sel.W < 120 {
					t.Errorf("%s at %d: the list of exits is %v wide", lang, w, sel.W)
				}
				repBox, setBox, runBox := fits(ui.RoleMenuButton, i18n.T("报告")), fits(ui.RoleButton, i18n.T("检测设置")), fits(ui.RoleButton, i18n.T(run))
				if sel.X+sel.W > repBox.X || repBox.X+repBox.W > setBox.X || setBox.X+setBox.W > runBox.X {
					t.Errorf("%s at %d: the header overlaps: %+v %+v %+v %+v", lang, w, sel, repBox, setBox, runBox)
				}
				for _, name := range []string{"报告", run} { // their words whole
					if r, ok := tt.Find(i18n.T(name)); !ok || r.W < textWidth(t, i18n.T(name))-0.5 {
						t.Errorf("%s at %d: %q is cut: %+v", lang, w, name, r)
					}
				}
			}
			press(i18n.T("停止"))
			if api.Probe().Run.Running {
				t.Errorf("%s at %d: 停止 did not stop", lang, w)
			}
			press(i18n.T("报告"))
			if err := tt.ChooseMenuItem(i18n.T("复制报告")); err != nil {
				t.Fatal(err)
			}
			tt.CloseMenu()
			tt.Frame()
			if !strings.Contains(tt.Clipboard(), "ChatGPT") {
				t.Errorf("%s at %d: nothing copied", lang, w)
			}
			press(i18n.T("重新检测"))
			if len(api.Probe().IP[longNode].Addresses) == 0 {
				t.Errorf("%s at %d: the check did not run", lang, w)
			}
			// The whole name is in the tooltip.
			if a, _ := tt.AccessByRole(ui.RolePopUpButton, i18n.T("出口")); !strings.Contains(a.Description, longNode) {
				t.Errorf("%s at %d: the whole name is not said: %+v", lang, w, a)
			}
		}
	}
}

// textWidth is the width a button's words take uncut.
func textWidth(t *testing.T, s string) float32 {
	t.Helper()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Children(func() { ui.Text(c, s).SingleLine() })
	}, 2000, 100)
	r, ok := tt.Find(s)
	if !ok {
		t.Fatalf("cannot measure %q", s)
	}
	return r.W
}

// TestProbeLeavesRun: coming back to 检测, from another page or from the
// background, follows the main group again.
func TestProbeLeavesRun(t *testing.T) {
	start := func(phone bool) (*fake.Fake, *Shell, *ui.Tester) {
		api := fake.NewInstant()
		s := New(api, Options{Mac: !phone, Mobile: phone, Sync: true})
		t.Cleanup(s.Close)
		width := DefaultWidth
		if phone {
			width = 390 // wider is a tablet's
		}
		tt := ui.NewTester(s.View, width, 1600)
		s.navigate(env.Probe, "")
		tt.Frame()
		return api, s, tt
	}
	shows := func(tt *ui.Tester, node string) {
		t.Helper()
		settlePhone(tt)
		if !tt.HasText("出口 IP · " + node) {
			t.Fatalf("not on %s: %q", node, tt.Texts())
		}
	}
	for _, phone := range []bool{false, true} {
		for _, leave := range []func(s *Shell){
			func(s *Shell) { s.navigate(env.Overview, ""); s.navigate(env.Probe, "") },
			func(s *Shell) {
				done := make(chan struct{})
				go func() { defer close(done); s.setBackground(true); s.setBackground(false) }()
				<-done
			},
		} {
			api, s, tt := start(phone)
			click(t, tt, "开始检测")
			if err := api.SelectProxy(api.Proxies().MainGroup, "香港 01"); err != nil {
				t.Fatal(err)
			}
			shows(tt, probeNode)
			leave(s)
			shows(tt, "香港 01")
		}
	}
}
