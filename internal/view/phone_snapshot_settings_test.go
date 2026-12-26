package view

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// phoneSettingsSnapshots are 设置's frames (phoneSnapshots).
var phoneSettingsSnapshots = append([]snapshot{
	{name: "settings-general", page: env.Settings, arg: "general"},
	{name: "settings-notify-refused", page: env.Settings, arg: "general", prep: refuseNotifications},
	{name: "settings-notify-channels", page: env.Settings, arg: "general", prep: closeChannels},
	{name: "settings-theme", page: env.Settings, arg: "theme"},
	{name: "dialog-fonts", page: env.Settings, arg: "theme", prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		clickScrolled(t, tt, i18n.T("字体"))
		tt.Frame()
	}},
	{name: "settings-proxy", page: env.Settings, arg: "proxy"},
	{name: "settings-dns", page: env.Settings, arg: "dns"},
	{name: "settings-sniffer", page: env.Settings, arg: "sniffer"},
	{name: "settings-override", page: env.Settings, arg: "override"},
	// DNS taken over, its 上游服务器 pushed; its per-domain servers.
	{name: "settings-dns-edit", page: env.Settings, arg: "dns", prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		phoneClick(t, tt, i18n.T("DNS 设置来源"))
		phoneClick(t, tt, i18n.T("由 Lanflow 接管"))
		phoneClick(t, tt, i18n.T("上游服务器"))
	}},
	{name: "settings-dns-policy", page: env.Settings, arg: "dns", prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		phoneClick(t, tt, i18n.T("DNS 设置来源"))
		phoneClick(t, tt, i18n.T("由 Lanflow 接管"))
		phoneClick(t, tt, i18n.T("使用推荐设置"))
		tt.Scroll(195, 400, 0, 420)
		pass(tt, time.Second)
		tt.Frame()
	}},
	{name: "settings-dns-policy-edit", page: env.Settings, arg: "dns", prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		phoneClick(t, tt, i18n.T("DNS 设置来源"))
		phoneClick(t, tt, i18n.T("由 Lanflow 接管"))
		phoneClick(t, tt, "geosite:geolocation-!cn")
	}},
	{name: "settings-override-entry", page: env.Settings, arg: "override", prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		phoneClick(t, tt, "去广告规则")
	}},
	{name: "settings-kernel", page: env.Settings, arg: "kernel"},
	{name: "settings-advanced", page: env.Settings, arg: "advanced"},
	{name: "settings-about", page: env.Settings, arg: "about"},
	{name: "settings-general-mid", page: env.Settings, arg: "general", prep: func(_ *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		tt.Scroll(195, 500, 0, 700)
		pass(tt, time.Second)
		tt.Frame()
	}},
	{name: "settings-general-scrolled", page: env.Settings, arg: "general", prep: func(_ *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		tt.Scroll(195, 500, 0, 5000)
		pass(tt, time.Second)
		tt.Frame()
	}},
	{name: "settings-kernel-scrolled", page: env.Settings, arg: "kernel", prep: func(_ *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		tt.Scroll(195, 500, 0, 5000)
		pass(tt, time.Second)
		tt.Frame()
	}},
	{name: "settings-edit", page: env.Settings, arg: "kernel", prep: clickOnly("GeoIP 数据库")},
	{name: "settings-export", page: env.Settings, arg: "general", prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		clickScrolled(t, tt, i18n.T("导出…"))
	}},
	// The search: what it finds in every section, and nothing.
	{name: "settings-search", page: env.Settings, arg: "general", prep: searchSettings("dns")},
	{name: "settings-search-none", page: env.Settings, arg: "general", prep: searchSettings("zzz")},
}, slices.Concat(permissionSnapshots, wifiSnapshots)...)

// searchSettings types text in 设置's search.
func searchSettings(text string) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		if _, ok := tt.AccessByRole(ui.RoleTextField, i18n.T("搜索设置")); !ok {
			click(t, tt, i18n.T("搜索设置")) // the phone's button shows the field
			tt.Frame()
		} else {
			typeIn(t, tt, "搜索设置", "")
		}
		tt.Type(text)
		tt.Frame()
	}
}
