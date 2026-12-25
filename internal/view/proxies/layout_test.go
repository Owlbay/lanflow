package proxies

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// TestEmptySearchCentered: the empty search is in the middle of the page,
// as the page's other empty states.
func TestEmptySearchCentered(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	p := New(e)
	p.query = "zzzz"
	tt := open(p, 979, 780)
	tt.Frame()
	if r, ok := tt.Find("没有匹配“zzzz”的节点"); !ok || r.Y < 300 || r.Y > 500 {
		t.Errorf("empty search at %+v (%v)", r, ok)
	}
}

// TestNestedGroupKind: a group among a group's members is one group.
func TestNestedGroupKind(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	i18n.SetLang(i18n.EN)
	if got, _, _ := memberKind("g", model.ProxySnapshot{}, map[string]bool{"g": true}); got != "Group" {
		t.Errorf("kind %q", got)
	}
}

// TestPhoneButtons: the page's buttons on a phone are a finger's size, and
// the chain editor's stay within the narrow screen in both languages.
func TestPhoneButtons(t *testing.T) {
	const w = 360
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic); i18n.SetLang(i18n.ZH) })
	mobile.SetLook(mobile.Material)
	// pad is what a control keeps from the window's right edge.
	check := func(t *testing.T, tt *ui.Tester, pad float32, labels ...string) {
		t.Helper()
		tt.Advance(time.Second) // a dialog comes in from smaller
		for _, l := range labels {
			a, ok := tt.AccessByRole(ui.RoleButton, i18n.T(l))
			if b := a.Bounds; !ok || b.H < env.TouchSize || b.X < 0 || b.X+b.W > w-pad {
				t.Errorf("%s: %+v (%v)", i18n.T(l), b, ok)
			}
		}
	}
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		api := fake.NewInstant()
		if _, err := api.SetProxyChains([]model.ProxyChain{{Name: "中转", Hops: []string{"香港 01", "东京 03"}, Enabled: true}}); err != nil {
			t.Fatal(err)
		}
		e, _ := testEnv(api)
		e.SetForm(env.FormPhone)
		i18n.SetLang(lang)
		p := New(e)
		tt := ui.NewTester(envtest.Themed(env.FormPhone, p.View), w, 700)
		p.openChains()
		tt.Frame()
		check(t, tt, 20, "新建链路")
		check(t, tt, 14, "关闭") // whose sign, not its edge, is over the rows' end
		p.editChain(api.ProxyChains()[0])
		tt.Frame()
		check(t, tt, 20, "测试延迟", "返回", "取消", "保存")
		p.chains.open = false
		p.openAddManualNodeOfType(model.ProxyTypeVLESS)
		tt.Frame()
		check(t, tt, 20, "取消", "保存")

		if err := api.StopCore(); err != nil {
			t.Fatal(err)
		}
		tt = ui.NewTester(envtest.Themed(env.FormPhone, New(e).View), w, 700)
		tt.Frame()
		check(t, tt, 41, "启动内核")
	}
}
