package view

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// phoneSettingsSnapshots are 设置's frames (phoneSnapshots).
var phoneSettingsSnapshots = []snapshot{
	{name: "settings-general", page: env.Settings, arg: "general"},
	{name: "settings-proxy", page: env.Settings, arg: "proxy"},
	{name: "settings-dns", page: env.Settings, arg: "dns"},
	{name: "settings-sniffer", page: env.Settings, arg: "sniffer"},
	{name: "settings-override", page: env.Settings, arg: "override"},
	// DNS taken over, its 上游服务器 pushed; its per-domain servers.
	{name: "settings-dns-edit", page: env.Settings, arg: "dns", prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		phoneClick(t, tt, i18n.T("DNS 设置来源"))
		phoneClick(t, tt, i18n.T("由澜流接管"))
		phoneClick(t, tt, i18n.T("上游服务器"))
	}},
	{name: "settings-dns-policy", page: env.Settings, arg: "dns", prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		phoneClick(t, tt, i18n.T("DNS 设置来源"))
		phoneClick(t, tt, i18n.T("由澜流接管"))
		phoneClick(t, tt, i18n.T("使用推荐设置"))
		tt.Scroll(195, 400, 0, 420)
		tt.Advance(time.Second)
		tt.Frame()
	}},
	{name: "settings-dns-policy-edit", page: env.Settings, arg: "dns", prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		phoneClick(t, tt, i18n.T("DNS 设置来源"))
		phoneClick(t, tt, i18n.T("由澜流接管"))
		phoneClick(t, tt, "geosite:geolocation-!cn")
	}},
	{name: "settings-override-entry", page: env.Settings, arg: "override", prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		phoneClick(t, tt, "去广告规则")
	}},
	{name: "settings-kernel", page: env.Settings, arg: "kernel"},
	{name: "settings-advanced", page: env.Settings, arg: "advanced"},
	{name: "settings-general-mid", page: env.Settings, arg: "general", prep: func(_ *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		tt.Scroll(195, 500, 0, 700)
		tt.Advance(time.Second)
		tt.Frame()
	}},
	{name: "settings-general-scrolled", page: env.Settings, arg: "general", prep: func(_ *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		tt.Scroll(195, 500, 0, 5000)
		tt.Advance(time.Second)
		tt.Frame()
	}},
	{name: "settings-kernel-scrolled", page: env.Settings, arg: "kernel", prep: func(_ *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		tt.Scroll(195, 500, 0, 5000)
		tt.Advance(time.Second)
		tt.Frame()
	}},
	{name: "settings-edit", page: env.Settings, arg: "kernel", prep: clickOnly("GeoIP 数据库")},
	{name: "settings-export", page: env.Settings, arg: "general", prep: clickOnly("导出设置…")},
}
