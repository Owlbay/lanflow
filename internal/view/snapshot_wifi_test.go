package view

import (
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

// wifiSnapshots are 按 Wi-Fi 切换订阅 in 设置 › 代理 and its form, for each
// layout; Android has none of it.
var wifiSnapshots = []snapshot{
	{name: "settings-wifi", page: env.Settings, arg: "proxy", prep: wifiAt(nil, false)},
	{name: "settings-wifi-asking", page: env.Settings, arg: "proxy", desktop: true, prep: func(t *testing.T, f *fake.Fake, s *Shell, tt *ui.Tester) {
		if s.opts.Mobile {
			return // iOS asks for nothing
		}
		wifiAt(nil, false)(t, f, s, tt)
		read := false
		s.env.RunThen = func(job func() error, done func(error)) { // the prompt gets no answer
			if !read {
				read = true
				done(job())
			}
		}
		clickScrolled(t, tt, i18n.T("添加规则…"))
		s.env.API.(*envtest.Perms).SetWaiting(perm.Location, true)
	}},
	{name: "settings-wifi-rules", page: env.Settings, arg: "proxy", prep: wifiAt(func(api *envtest.Perms) {
		api.SetPermission(perm.Location, perm.Allowed, false)
		addWiFiRules(api)
	}, false)},
	{name: "settings-wifi-inactive", page: env.Settings, arg: "proxy", desktop: true, prep: wifiAt(func(api *envtest.Perms) {
		api.SetPermission(perm.Location, perm.Blocked, false)
		addWiFiRules(api)
	}, false)},
	{name: "settings-wifi-never-asked", page: env.Settings, arg: "proxy", desktop: true, prep: wifiAt(addWiFiRules, false)},
	{name: "settings-wifi-unconnected", page: env.Settings, arg: "proxy", prep: wifiAt(func(api *envtest.Perms) { api.SetWiFi("Home-5G", true) }, false)},
	{name: "dialog-wifi", page: env.Settings, arg: "proxy", prep: wifiAt(func(api *envtest.Perms) {
		api.SetPermission(perm.Location, perm.Allowed, false)
	}, true)},
	{name: "dialog-wifi-refused", page: env.Settings, arg: "proxy", desktop: true, prep: wifiAt(func(api *envtest.Perms) {
		api.SetPermission(perm.Location, perm.Blocked, false)
	}, true)},
	{name: "dialog-wifi-unreadable", page: env.Settings, arg: "proxy", desktop: true, prep: wifiAt(func(api *envtest.Perms) {
		api.SetPermission(perm.Location, perm.Allowed, false)
		api.FailWiFi(true)
	}, true)},
	{name: "dialog-wifi-unconnected", page: env.Settings, arg: "proxy", prep: wifiAt(func(api *envtest.Perms) { api.SetWiFi("Home-5G", true) }, true)},
}

func addWiFiRules(api *envtest.Perms) {
	_ = app.EditSettings(api, func(s *model.Settings) {
		s.SSIDRules = []model.SSIDRule{{SSID: "Home-5G", SubscriptionID: "s1"}, {SSID: "Office of a company with a long name", SubscriptionID: "s2"}}
		s.SSIDDefaultSub = "s1"
	})
}

// wifiAt shows the rules as change has them, and with add the form.
func wifiAt(change func(api *envtest.Perms), add bool) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, f *fake.Fake, s *Shell, tt *ui.Tester) {
		if s.opts.Mobile && env.Material() {
			return
		}
		api := envtest.PermsOver(f)
		s.env.API = api
		if !s.opts.Mobile {
			api.SetPermission(perm.Location, perm.NotAsked, false)
		}
		if change != nil {
			change(api)
		}
		if s.opts.Mobile {
			api.SetPermission(perm.Location, perm.NotNeeded, false)
		}
		tt.Frame()
		if add {
			clickScrolled(t, tt, i18n.T("添加规则…"))
		} else {
			envtest.ScrollIntoView(t, tt, i18n.T("其他网络"))
		}
		tt.Frame()
	}
}
