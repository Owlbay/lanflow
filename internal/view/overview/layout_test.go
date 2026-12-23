package overview

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
	"lanflow/internal/view/settings"
)

// TestNothingCutOff: in the narrowest pages, a computer's (788) and an iPad
// mini's (656), as in a roomy one (968), no text is cut off or runs out of
// the page.
func TestNothingCutOff(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	type text struct {
		level env.TextLevel
		s     string
	}
	for _, tc := range []struct {
		form env.Form
		w    int
	}{{env.FormTablet, 656}, {env.FormTablet, 732}, {env.FormDesktop, 788}, {env.FormDesktop, 968}, {env.FormTablet, 966}} {
		for _, lang := range []string{i18n.ZH, i18n.EN} {
			f := fake.NewInstant()
			e, _ := testEnv(f)
			i18n.SetLang(lang)
			e.SetForm(tc.form)
			st := f.Status()
			down, unit := splitUnit(env.FmtSpeed(st.Down))
			up, _ := splitUnit(env.FmtSpeed(st.Up))
			want := []text{
				{env.TextHero, "东京 03"}, {env.TextCaption, "86 ms"}, {env.TextBody, i18n.T("已连接")},
				{env.TextCaption, i18n.T("出口 IP")}, {env.TextBodyStrong, "45.76.211.38"},
				{env.TextCaption, i18n.T("已运行")}, {env.TextCaption, i18n.T("内存")}, {env.TextBodyStrong, env.FmtBytes(st.Memory)},
				{env.TextControl, i18n.T("切换节点")},
				{env.TextNumberLarge, down}, {env.TextNumberLarge, up}, {env.TextCaption, unit},
				{env.TextCaption, i18n.Tf("本次 %s", env.FmtBytes(st.TotalDown))}, {env.TextCaption, i18n.Tf("本次 %s", env.FmtBytes(st.TotalUp))},
				{env.TextSegment, i18n.T("规则")}, {env.TextSegment, i18n.T("全局")}, {env.TextSegment, i18n.T("直连")},
				{env.TextNumber, "32.5"}, {env.TextCaption, "/ 200 GB"}, {env.TextBodyStrong, "我的机场"},
				{env.TextNumber, "14"}, {env.TextCaption, i18n.Tf("走代理 %d", 10)}, {env.TextCaption, i18n.Tf("直连 %d", 4)},
				{env.TextCaption, i18n.T("今天的流量")}, {env.TextMini, "24:00"},
			}
			natural := make([]float32, len(want))
			view := New(e).View
			tt := ui.NewTester(envtest.Themed(tc.form, func(c *ui.Context) {
				for i, x := range want {
					size, weight := env.TextStyle(c, x.level)
					natural[i], _ = c.MeasureText(0, ui.Span{Text: x.s, Size: size, Weight: weight, Features: "tnum"})
				}
				view(c)
			}), tc.w, 2000)
			tt.Frame()
			tt.Frame()
			for i, x := range want {
				if r, ok := tt.Find(x.s); !ok || r.W < natural[i]-1 {
					t.Errorf("%d %s: %q is %v wide, want %v (%v)", tc.w, lang, x.s, r.W, natural[i], ok)
				}
			}
			for _, s := range tt.Texts() {
				if r, ok := tt.Find(s); ok && (r.X < 0 || r.X+r.W > float32(tc.w)+0.5) {
					t.Errorf("%d %s: %q runs out of the page: %+v", tc.w, lang, s, r)
				}
			}
		}
	}
}

// TestShortWindowScrolls: what does not fit scrolls, the cards keep their
// height.
func TestShortWindowScrolls(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	tt := ui.NewTester(New(e).View, 788, 500)
	tt.Frame()
	tt.Frame()
	before, ok := tt.Find("今天的流量")
	tt.Scroll(700, 100, 0, 2000)
	tt.Frame()
	after, _ := tt.Find("今天的流量")
	axis, ok2 := tt.Find("24:00")
	if !ok || !ok2 || after.Y >= before.Y || axis.Y+axis.H > 500 {
		t.Errorf("the traffic at %+v (%v), then %+v, its axis %+v (%v)", before, ok, after, axis, ok2)
	}
}

// TestLargeTextStacks: with enlarged text the small cards go under each other.
func TestLargeTextStacks(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	tt := ui.NewTester(envtest.Themed(env.FormDesktop, New(e).View), 968, 780)
	tt.SetPreferences(ui.Preferences{TextScale: 1.5})
	tt.Frame()
	tt.Frame()
	down, ok := tt.Find("下载")
	up, ok2 := tt.Find("上传")
	if !ok || !ok2 || up.Y <= down.Y || up.X != down.X {
		t.Errorf("下载 at %+v (%v), 上传 at %+v (%v)", down, ok, up, ok2)
	}
}

// TestZoomButtonsAwayFromToasts: toasts come up in the page's bottom left
// and can cover the width of the map, so its buttons are at its top.
func TestZoomButtonsAwayFromToasts(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	tt := ui.NewTester(New(e).View, 799, 680)
	tt.Frame()
	tt.Frame()
	globe, ok := tt.Find("出口地图")
	if !ok {
		t.Fatalf("no map: %q", tt.Texts())
	}
	for _, label := range []string{"放大", "缩小", "复位视角", "地球全景"} {
		if r, ok := tt.Find(label); !ok || r.Y-globe.Y > 20 {
			t.Errorf("%s at %+v (%v), want the top of the map %+v", label, r, ok, globe)
		}
	}
}

// TestDirectMode: the page says that traffic goes past the nodes, and names
// none as in use.
func TestDirectMode(t *testing.T) {
	f := fake.NewInstant()
	if err := f.SetMode(model.ModeDirect); err != nil {
		t.Fatal(err)
	}
	e, _ := testEnv(f)
	tt := ui.NewTester(New(e).View, 968, 780)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("流量不经过节点") || tt.HasText("出口 IP") || tt.HasText("86 ms") {
		t.Errorf("direct: %q", tt.Texts())
	}
}

// firstRun is the fake API before the first import.
type firstRun struct{ app.API }

func (f firstRun) Status() model.Status {
	st := f.API.Status()
	st.HasSubscriptions = false
	return st
}

// TestPhoneFirstRunButtons: the first run's buttons are a finger's size.
func TestPhoneFirstRunButtons(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	e.API = firstRun{f}
	e.SetForm(env.FormPhone)
	tt := ui.NewTester(envtest.Themed(env.FormPhone, New(e).View), 390, 700)
	tt.Frame()
	for _, label := range []string{"导入订阅", "从文件导入"} {
		if a, ok := tt.AccessByRole(ui.RoleButton, label); !ok || a.Bounds.H < env.TouchSize {
			t.Errorf("%s: %+v (%v)", label, a.Bounds, ok)
		}
	}
}

// TestAndroidLabelsMatchSettings: 首页 names the per-app proxy and the
// battery strategy as 设置 does.
func TestAndroidLabelsMatchSettings(t *testing.T) {
	for _, m := range []string{"", model.AndroidBatteryPerformance, model.AndroidBatteryPowerSaver} {
		if got, want := androidBatteryLabel(m), settings.BatteryModeSummary(m); got != want {
			t.Errorf("battery %q: %q, settings say %q", m, got, want)
		}
	}
	for _, a := range []model.AndroidSettings{
		{BypassSystemApps: true},
		{AppProxyMode: model.AndroidAppProxyAllowlist, AppProxyPackages: []string{"a"}},
		{AppProxyMode: model.AndroidAppProxyBlocklist, AppProxyPackages: []string{"a", "b"}},
	} {
		if got, want := androidAppModeBadge(a), settings.AppProxySummary(a); got != want {
			t.Errorf("%+v: %q, settings say %q", a, got, want)
		}
	}
}
