package view

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// lanAPI is a system whose local network does not answer.
type lanAPI struct{ *envtest.Perms }

const lanWords = "连不上 192.168.1.20。如果系统问过「本地网络」，请确认允许了 Lanflow。"

func (lanAPI) ImportSubscriptionURL(string, string, string, bool, bool) (model.Subscription, error) {
	return model.Subscription{}, &app.LocalNetworkError{Host: "192.168.1.20"}
}

func (lanAPI) UpdateSubscription(string) error { return &app.LocalNetworkError{Host: "192.168.1.20"} }

func (lanAPI) TestWebDAV() error { return &app.LocalNetworkError{Host: "192.168.1.20"} }

func newLANSketch(t *testing.T) (lanAPI, *Shell, *ui.Tester) {
	t.Helper()
	api := lanAPI{envtest.NewPerms()}
	s := New(api, Options{Mac: true, Sync: true})
	t.Cleanup(s.Close)
	return api, s, newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
}

func openSettingsWith(t *testing.T, api lanAPI, tt *ui.Tester) {
	t.Helper()
	pass(tt, env.MotionDialogIn.Duration*2)
	tt.Frame()
	api.Calls()
	if err := tt.Click(i18n.T("打开系统设置")); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Frame()
	if got := api.Calls(); !slices.Contains(got, "settings local-network") {
		t.Fatalf("the button did %q", got)
	}
}

// A failure of the local network says so where it shows, with the way to the
// system settings: a notification, the import dialog, 测试连接.
func TestLocalNetworkOffersSettings(t *testing.T) {
	t.Run("notification", func(t *testing.T) {
		api, s, tt := newLANSketch(t)
		s.env.Run(func() error { return api.UpdateSubscription("x") }, "")
		tt.Frame()
		if !tt.HasText("连不上 192.168.1.20") || !tt.HasText("如果系统问过「本地网络」，请确认允许了 Lanflow。") {
			t.Fatalf("%q", tt.Texts())
		}
		openSettingsWith(t, api, tt)
	})
	t.Run("import", func(t *testing.T) {
		api, s, tt := newLANSketch(t)
		s.navigate(env.Subs, "import-url")
		tt.Frame()
		tt.Frame()
		typeIn(t, tt, "订阅链接", "http://192.168.1.20/sub")
		pass(tt, env.MotionDialogIn.Duration*2)
		if err := tt.Click(i18n.T("导入")); err != nil {
			t.Fatalf("%v: %q", err, tt.Texts())
		}
		for range 3 {
			pass(tt, env.MotionDialogIn.Duration*2)
			tt.Frame()
		}
		if !tt.HasText(lanWords) {
			t.Fatalf("%q", tt.Texts())
		}
		openSettingsWith(t, api, tt)
	})
	t.Run("test connection", func(t *testing.T) {
		api, s, tt := newLANSketch(t)
		set := api.Settings()
		set.WebDAV.URL = "http://192.168.1.20/dav"
		if err := api.SaveSettings(set); err != nil {
			t.Fatal(err)
		}
		s.navigate(env.Settings, "sync")
		tt.Frame()
		resize(tt, DefaultWidth, 2400)
		if err := tt.Click("配置…"); err != nil {
			t.Fatalf("%v: %q", err, tt.Texts())
		}
		pass(tt, env.MotionDialogIn.Duration*2)
		tt.Frame()
		if err := tt.Click("测试连接"); err != nil {
			t.Fatalf("%v: %q", err, tt.Texts())
		}
		for range 3 {
			pass(tt, env.MotionDialogIn.Duration*2)
			tt.Frame()
		}
		if !tt.HasText(lanWords) {
			t.Fatalf("%q", tt.Texts())
		}
		openSettingsWith(t, api, tt)
	})
}
