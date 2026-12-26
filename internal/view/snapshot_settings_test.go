package view

import (
	"errors"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// permissionSnapshots are 设置 › 授权 in every state, for each layout.
var permissionSnapshots = []snapshot{
	{name: "settings-permissions", page: env.Settings, arg: env.OpenPermissions, prep: permissionsAt(nil)},
	{name: "settings-permissions-empty", page: env.Settings, arg: env.OpenPermissions},
	// The prompts are up: the keychain's, and one of an operation.
	{name: "settings-permissions-waiting", page: env.Settings, arg: env.OpenPermissions, prep: permissionsAt(func(api *envtest.Perms) {
		api.SetPermission(perm.VPN, perm.Denied, false)
		api.SetWaiting(perm.VPN, true)
		api.SetWaiting(perm.Keychain, true)
		api.SetWaiting(perm.Helper, true)
	})},
	{name: "settings-permissions-refused", page: env.Settings, arg: env.OpenPermissions, prep: permissionsAt(func(api *envtest.Perms) {
		api.SetPermission(perm.Keychain, perm.Blocked, false)
		api.SetPermission(perm.VPN, perm.Denied, false)
		api.SetPermission(perm.SyncFolder, perm.Denied, false)
		api.SetPermission(perm.ICloud, perm.Blocked, false)
		api.SetPermission(perm.Location, perm.Restricted, false)
		api.SetPermission(perm.InstallApps, perm.Blocked, false)
	})},
	{name: "settings-permissions-failed", page: env.Settings, arg: env.OpenPermissions, prep: permissionsAt(func(api *envtest.Perms) {
		api.SetPermission(perm.Keychain, perm.Allowed, false, perm.MergeKeychain)
		api.SetPermissionProblem(perm.Keychain, i18n.T("无法连接。"))
		api.SetPermission(perm.Helper, perm.Allowed, false, perm.RegisterCore)
		api.SetPermission(perm.Certificate, perm.Allowed, false, perm.RemoveCertificate)
	})},
	{name: "settings-permissions-large", page: env.Settings, arg: env.OpenPermissions, prep: func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		tt.SetPreferences(ui.Preferences{TextScale: 2})
		permissionsAt(nil)(t, api, s, tt)
	}},
	{name: "dialog-permission", page: env.Settings, arg: env.OpenPermissions, prep: func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		permissionsAt(nil)(t, api, s, tt)
		click(t, tt, i18n.T("继续|授权"))
		tt.Frame()
	}},
}

// permissionsAt shows a computer's permissions in use, as change has them.
func permissionsAt(change func(api *envtest.Perms)) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(_ *testing.T, f *fake.Fake, s *Shell, tt *ui.Tester) {
		api := envtest.PermsOver(f)
		s.env.API = api
		api.SetPermission(perm.Keychain, perm.NotAsked, true)
		api.SetPermission(perm.Notifications, perm.Blocked, false)
		api.SetPermission(perm.Location, perm.Allowed, false)
		api.SetPermission(perm.LocalNetwork, perm.Unknown, false)
		if s.opts.Mobile {
			api.SetPermission(perm.VPN, perm.Allowed, false)
		} else {
			api.SetPermission(perm.Helper, perm.Allowed, false)
			api.SetPermission(perm.Certificate, perm.Allowed, false)
		}
		if change != nil {
			change(api)
		}
		tt.Frame()
		tt.Frame()
	}
}

// settingsSnapshots are those of 设置 and its dialogs.
var settingsSnapshots = append([]snapshot{
	{name: "settings-general", page: env.Settings, arg: "general"},
	{name: "settings-notify-refused", page: env.Settings, arg: "general", prep: refuseNotifications},
	{name: "settings-notify-channels", page: env.Settings, arg: "general", prep: closeChannels},
	{name: "settings-theme", page: env.Settings, arg: "theme"},
	{name: "dialog-fonts", page: env.Settings, arg: "theme", prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		clickScrolled(t, tt, i18n.T("系统默认"))
		tt.Frame()
	}},
	{name: "settings-proxy", page: env.Settings, arg: "proxy"},
	{name: "settings-tun", page: env.Settings, desktop: true, arg: "tun"},
	{name: "settings-dns", page: env.Settings, arg: "dns"},
	{name: "settings-sniffer", page: env.Settings, arg: "sniffer"},
	{name: "settings-override", page: env.Settings, arg: "override"},
	{name: "settings-kernel", page: env.Settings, arg: "kernel"},
	{name: "settings-kernel-waiting", page: env.Settings, desktop: true, arg: "kernel", prep: func(t *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
		if err := api.InstallTUNHelper(); err != nil {
			t.Fatal(err)
		}
		if err := api.SetTUN(true); err != nil {
			t.Fatal(err)
		}
		api.SetWaitingCore("v1.19.34")
		tt.Frame()
	}},
	{name: "settings-advanced", page: env.Settings, arg: "advanced"},
	{name: "settings-sync", page: env.Settings, arg: "sync"},
	{name: "settings-agent", page: env.Settings, desktop: true, arg: "agent"},
	{name: "settings-about", page: env.Settings, arg: "about"},
	{name: "settings-about-update", page: env.Settings, desktop: true, arg: "about", prep: func(_ *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		withUpdate(s, &fakeAppUpdate{version: "9.9.9"}, nil).CheckAppUpdate(true, nil)
		tt.Frame()
	}},
	{name: "settings-search", page: env.Settings, prep: searchSettings("dns")},
	{name: "settings-search-none", page: env.Settings, prep: searchSettings("zzz")},
	{name: "dialog-override-editor", page: env.Settings, arg: "override:global"},
	{name: "dialog-runtime-config", page: env.Settings, arg: "override", prep: clickOnly("查看…")},
	{name: "dialog-atrust", page: env.Settings, desktop: true, arg: "tun", prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		clickScrolled(t, tt, i18n.T("配置…"))
	}},
	{name: "dialog-bypass", page: env.Settings, desktop: true, arg: "proxy", prep: clickOnly("编辑…")},
	{name: "settings-tun-reinstall", page: env.Settings, desktop: true, arg: "tun", prep: helperStale},
	{name: "settings-permissions-reinstall", page: env.Settings, desktop: true, arg: env.OpenPermissions, prep: helperStale},
	{name: "settings-tun-waiting", page: env.Settings, desktop: true, arg: "tun", prep: helperPrompt(false)},
	{name: "dialog-tun-helper", page: env.Settings, desktop: true, arg: "tun", prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		clickSwitch(t, tt, i18n.T("TUN 模式（增强模式）"))
	}},
	{name: "dialog-core-install", page: env.Settings, desktop: true, arg: "kernel", prep: clickOnly("安装其他版本…")},
	{name: "dialog-export", page: env.Settings, arg: "general", prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		clickScrolled(t, tt, i18n.T("导出…"))
	}},
	{name: "dialog-webdav", page: env.Settings, arg: "sync", prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		clickScrolled(t, tt, i18n.T("配置…"))
	}},
	{name: "dialog-webdav-list", page: env.Settings, arg: "sync", prep: func(t *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
		if err := api.SetWebDAVPassword("secret"); err != nil {
			t.Fatal(err)
		}
		set := api.Settings()
		set.WebDAV.URL = "https://dav.example.com/lanflow"
		set.WebDAV.User = "me"
		if err := api.SaveSettings(set); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		clickScrolled(t, tt, i18n.T("管理备份…"))
	}},
	{name: "dialog-hosts", page: env.Settings, arg: "dns", prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		clickScrolled(t, tt, i18n.T("由 Lanflow 接管")) // the subscription's are not edited
		tt.Frame()
		envtest.ScrollIntoView(t, tt, i18n.T("编辑…"))
		tt.Scroll(600, 400, 0, 100) // from under the bar with 应用
		tt.Frame()
		clickScrolled(t, tt, i18n.T("编辑…"))
		tt.Frame()
		if _, ok := tt.AccessByRole(ui.RoleDialog, i18n.T("自定义 hosts")); !ok {
			t.Fatalf("no dialog: %q", tt.Texts())
		}
	}},
}, slices.Concat(permissionSnapshots, wifiSnapshots)...)

// helperStale is TUN off until its helper is installed anew.
func helperStale(t *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
	if err := app.EditSettings(api, func(set *model.Settings) { set.TUN = true }); err != nil {
		t.Fatal(err)
	}
	api.SetHelperStale()
	tt.Frame()
}

// helperPrompt is TUN being turned on for the first time, with the system's
// prompt on the screen, or after that went wrong.
func helperPrompt(failed bool) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(_ *testing.T, f *fake.Fake, s *Shell, tt *ui.Tester) {
		api := envtest.PermsOver(f)
		api.SetPermission(perm.Helper, perm.NotAsked, false)
		api.Answer = func(app.Permission, app.PermissionOp) error { return errors.New("exit status 1") }
		s.env.API, s.env.ConfirmOnce = api, nil
		s.env.Confirm = func(_, _, _ string, _ bool, onOK func()) { onOK() }
		jobs := 0
		s.env.RunThen = func(job func() error, done func(error)) {
			if jobs++; jobs == 2 && !failed {
				api.SetWaiting(perm.Helper, true)
				return
			}
			done(job())
		}
		env.SetTUN(s.env, true, func(error) {})
		tt.Frame()
	}
}
