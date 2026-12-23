package overview

import (
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/settings"
)

// TestMinWindowShowsSpeedCard: in the least window (1000 × 680 less the
// sidebar; higher on Linux) the route list gives way, down to its second
// entry, so that the speed card shows, and its numbers are not cut off.
func TestMinWindowShowsSpeedCard(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	// The text of Linux is larger (14, in a wider and taller font): the
	// cards need this much more, and scroll in a shorter window, as they do
	// on Windows, whose window goes down to 600.
	height := 680
	if runtime.GOOS == "linux" {
		height = 740
	}
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		f := fake.NewInstant()
		e, _ := testEnv(f)
		i18n.SetLang(lang)
		p := New(e)
		tt := ui.NewTester(p.View, 1400, 900)
		tt.Frame()
		st := f.Status()
		speeds := []string{env.FmtSpeed(st.Up), env.FmtSpeed(st.Down)}
		var want []float32
		for _, s := range speeds {
			r, ok := tt.Find(s)
			if !ok {
				t.Fatalf("%s: no speed %q: %q", lang, s, tt.Texts())
			}
			want = append(want, r.W)
		}
		tt.SetSize(799, height)
		tt.Frame()
		tt.Frame()
		for i, s := range speeds {
			if r, ok := tt.Find(s); !ok || r.W < want[i]-0.5 {
				t.Errorf("%s: %q is %v wide, want %v (%v)", lang, s, r.W, want[i], ok)
			}
		}
		axis, ok := tt.Find(i18n.T("60 秒前"))
		term, ok2 := tt.Find(i18n.T("复制终端代理命令"))
		// English takes a line more in 当前订阅: its axis may scroll, not the
		// chart above it.
		if lang == i18n.EN {
			axis.H = 0
		}
		if !ok || !ok2 || axis.Y+axis.H > term.Y {
			t.Errorf("%s: the chart's axis %+v (%v) runs under the terminal row %+v (%v)", lang, axis, ok, term, ok2)
		}
		// The second route's name shows, not just its heading.
		sub, _ := tt.Find(i18n.T("当前订阅"))
		if r, ok := tt.Find("香港 01"); !ok || r.Y+r.H > sub.Y {
			t.Errorf("%s: the second route %+v (%v) is under 当前订阅 %+v", lang, r, ok, sub)
		}
	}
}

// TestZoomButtonsAwayFromToasts: toasts come up in the page's bottom left
// and can cover the width of the map, so its buttons are at its top.
func TestZoomButtonsAwayFromToasts(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	tt := ui.NewTester(New(e).View, 799, 680)
	tt.Frame()
	for _, label := range []string{"放大", "缩小", "复位视角", "地球全景"} {
		if r, ok := tt.Find(label); !ok || r.Y > 340 {
			t.Errorf("%s at %+v (%v), want the map's top", label, r, ok)
		}
	}
}

// TestDirectNoteCentered: the note of an empty route card is in its middle.
func TestDirectNoteCentered(t *testing.T) {
	f := fake.NewInstant()
	if err := f.SetMode(model.ModeDirect); err != nil {
		t.Fatal(err)
	}
	e, _ := testEnv(f)
	tt := ui.NewTester(New(e).View, 979, 780)
	tt.Frame()
	tt.Frame()
	note, ok := tt.Find("流量不经过节点")
	sub, ok2 := tt.Find("当前订阅")
	top, ok3 := tt.Find("出口地图")
	if !ok || !ok2 || !ok3 {
		t.Fatalf("missing: %q", tt.Texts())
	}
	if above, below := note.Y-top.Y, sub.Y-note.Y; above < 60 || below < 60 {
		t.Errorf("note %v under the card's top, %v over the next card", above, below)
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
	tt := ui.NewTester(New(e).View, 390, 700)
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
