package view

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// 设置 › 内核 › 重启内核 of an iPhone and an iPad is for a core that runs, as ⋯
// of the overview, and has the VPN asked for when it was taken back.
func TestRestartCoreInSettings(t *testing.T) {
	mobile.SetLook(mobile.Cupertino)
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	for name, size := range map[string][2]int{"phone": {390, 844}, "tablet": {1180, 820}} {
		t.Run(name, func(t *testing.T) {
			api := envtest.PermsOver(fake.NewInstant())
			s := New(api, Options{Mobile: true, Sync: true})
			t.Cleanup(s.Close)
			tt := newSketchTester(t, s.View, size[0], size[1])
			s.navigate(env.Settings, "kernel")
			tt.Frame()
			tt.Frame()
			disabled := func() bool {
				t.Helper()
				tt.Frame()
				b, ok := tt.AccessByRole(ui.RoleButton, i18n.T("重启内核"))
				if !ok {
					t.Fatalf("no button: %q", tt.Texts())
				}
				return b.Disabled
			}
			if disabled() {
				t.Error("disabled while the core runs")
			}

			api.SetPermission(perm.VPN, perm.NotAsked, false)
			api.Answer = func(id app.Permission, _ app.PermissionOp) error {
				return &app.AuthError{Permission: id, State: perm.Denied}
			}
			click(t, tt, i18n.T("重启内核"))
			tt.Frame()
			if calls := api.Calls(); len(calls) != 1 || calls[0] != "request vpn" {
				t.Errorf("calls %q", calls)
			}
			if !tt.HasText(i18n.T("没有允许 VPN，无法连接")) || tt.HasText(i18n.T("内核已重启")) {
				t.Errorf("texts %q", tt.Texts())
			}

			if err := api.StopCore(); err != nil {
				t.Fatal(err)
			}
			if !disabled() {
				t.Error("enabled while the core is stopped")
			}
		})
	}
}

// app.Service.OnOpenPlace: from any goroutine, wherever the window is.
func TestOpenPlaceFromOutside(t *testing.T) {
	_, s, tt := newPhoneSketch(t)
	s.navigate(env.Settings, "kernel")
	tt.Frame()
	s.OpenPlace(app.PlaceOverview)
	tt.Frame()
	if s.page != env.Overview {
		t.Errorf("on %s", s.page)
	}
}

// Elsewhere than on the overview a refusal is told in the same words.
func TestStartCoreRefusedElsewhere(t *testing.T) {
	mobile.SetLook(mobile.Cupertino)
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	refusing := func(t *testing.T) (*envtest.Perms, *Shell, *ui.Tester) {
		api := envtest.PermsOver(fake.NewInstant())
		api.SetPermission(perm.VPN, perm.NotAsked, false)
		api.Answer = func(id app.Permission, _ app.PermissionOp) error {
			return &app.AuthError{Permission: id, State: perm.Denied}
		}
		s := New(api, Options{Mobile: true, Sync: true})
		t.Cleanup(s.Close)
		return api, s, newSketchTester(t, s.View, 390, 844)
	}
	refused := func(t *testing.T, api *envtest.Perms, tt *ui.Tester) {
		t.Helper()
		tt.Frame()
		if calls := api.Calls(); len(calls) != 1 || calls[0] != "request vpn" {
			t.Errorf("calls %q", calls)
		}
		if !tt.HasText(i18n.T("没有允许 VPN，无法连接")) {
			t.Errorf("texts %q", tt.Texts())
		}
	}
	for _, p := range []env.Page{env.Proxies, env.Conns, env.Rules} {
		t.Run(string(p), func(t *testing.T) {
			api, s, tt := refusing(t)
			if err := api.StopCore(); err != nil {
				t.Fatal(err)
			}
			s.navigate(p, "")
			tt.Frame()
			click(t, tt, i18n.T("启动内核"))
			refused(t, api, tt)
		})
	}
	for _, title := range []string{"启动内核", "重启内核"} {
		t.Run("palette: "+title, func(t *testing.T) {
			api, s, tt := refusing(t)
			if title == "启动内核" {
				if err := api.StopCore(); err != nil {
					t.Fatal(err)
				}
			}
			tt.Frame()
			for _, it := range s.palItems(ui.Services{}) {
				if it.group == palActions && it.title == i18n.T(title) {
					it.run()
				}
			}
			refused(t, api, tt)
		})
	}
}
