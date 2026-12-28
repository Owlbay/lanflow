package view

import (
	"slices"
	"testing"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// 重试 of a failed core update, while the user is asked about another core,
// goes to where that is waited for: their answer stays with the core they
// clicked, and nothing is said to have failed.
func TestCoreNoticeWhileAsked(t *testing.T) {
	api := envtest.PermsOver(fake.NewInstant())
	s := New(api, Options{Mac: true, Sync: true})
	t.Cleanup(s.Close)
	tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
	if err := api.InstallTUNHelper(); err != nil {
		t.Fatal(err)
	}
	if err := api.SetTUN(true); err != nil {
		t.Fatal(err)
	}
	api.SetWaitingCore("v1.19.34")
	s.navigate(env.Settings, "kernel")
	tt.Frame()
	tt.Frame()
	api.Calls()
	asked := false
	api.Answer = func(app.Permission, app.PermissionOp) error {
		asked = true
		api.Answer = nil
		s.navigate(env.Overview, "")
		s.noticeAction(app.NewNotice(app.EvCoreNotUpdated, "内核没有更新", ""), app.ActRetry)()
		if s.page != env.Settings {
			t.Errorf("on %s", s.page)
		}
		return nil
	}
	click(t, tt, "切换…")
	tt.Frame()
	answer(t, tt, "切换")
	tt.Frame()
	if got := api.Calls(); !asked || !slices.Equal(got, []string{"switch v1.19.34"}) || api.Settings().CoreVersion != "v1.19.34" {
		t.Fatalf("asked %v, calls %q, core %q: %q", asked, got, api.Settings().CoreVersion, tt.Texts())
	}
	// The list, which the notice went back to, shows it.
	if api.CoreDownload().Error != "" || s.page != env.Settings || tt.HasText("已切换到内核 v1.19.34") {
		t.Fatalf("%q", tt.Texts())
	}
}

// 重试 with a core file of the user's own downloads the new core and shows it:
// the switch is up to them.
func TestCoreNoticeOwnCore(t *testing.T) {
	api := envtest.PermsOver(fake.NewInstant())
	s := New(api, Options{Mac: true, Sync: true})
	t.Cleanup(s.Close)
	tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
	set := api.Settings()
	set.CorePath, set.CoreVersion = "/opt/mihomo", ""
	if err := api.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	info, err := api.CheckCoreUpdate()
	if err != nil || !info.Available {
		t.Fatalf("%+v, %v", info, err)
	}
	s.noticeAction(app.NewNotice(app.EvCoreNotUpdated, "内核没有更新", ""), app.ActRetry)()
	tt.Frame()
	there := slices.ContainsFunc(api.InstalledCores(), func(c model.InstalledCore) bool { return c.Version == info.Latest })
	if got := api.Settings(); !there || got.CorePath != "/opt/mihomo" || got.CoreVersion != "" || s.page != env.Settings {
		t.Fatalf("installed %v, core %q %q, on %s", there, got.CorePath, got.CoreVersion, s.page)
	}
}
