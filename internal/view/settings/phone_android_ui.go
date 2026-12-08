package settings

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

type androidAppsUI struct {
	apps       []model.InstalledApp
	loaded     bool
	loading    bool
	err        string
	query      string
	showSystem bool
}

// AppProxySummary returns a short summary of the per-app proxy configuration
// for phone settings list rows.
func AppProxySummary(a model.AndroidSettings) string {
	switch a.AppProxyMode {
	case model.AndroidAppProxyAllowlist:
		return i18n.Tf("仅 %d 个应用", len(a.AppProxyPackages))
	case model.AndroidAppProxyBlocklist:
		return i18n.Tf("绕过 %d 个应用", len(a.AppProxyPackages))
	default:
		return i18n.T("全部应用")
	}
}

// BatteryModeSummary returns the localized display name of an Android battery strategy.
func BatteryModeSummary(mode string) string {
	switch mode {
	case model.AndroidBatteryPerformance:
		return i18n.T("性能优先")
	case model.AndroidBatteryPowerSaver:
		return i18n.T("省电")
	default:
		return i18n.T("均衡")
	}
}

func batteryModeFromSummary(name string) string {
	switch name {
	case i18n.T("性能优先"):
		return model.AndroidBatteryPerformance
	case i18n.T("省电"):
		return model.AndroidBatteryPowerSaver
	default:
		return model.AndroidBatteryBalanced
	}
}

func batteryModeDesc(mode string) string {
	switch mode {
	case model.AndroidBatteryPerformance:
		return i18n.T("高频刷新实时统计与通知栏速度，响应最快但耗电略高")
	case model.AndroidBatteryPowerSaver:
		return i18n.T("降低后台轮询与通知栏刷新频率，减少唤醒以延长续航")
	default:
		return i18n.T("自动平衡实时统计响应速度与后台电量消耗")
	}
}

func (p *Page) openAndroidAppProxy() {
	if !p.androidApps.loaded && !p.androidApps.loading {
		p.loadAndroidApps()
	}
	p.pushPage(i18n.T("分应用代理"), p.phoneAppProxyPage)
}

func (p *Page) loadAndroidApps() {
	if p.androidApps.loading {
		return
	}
	p.androidApps.loading = true
	p.androidApps.err = ""
	e := p.e
	var apps []model.InstalledApp
	e.Then(func() (err error) {
		apps, err = e.API.InstalledApps()
		return err
	}, func(err error) {
		p.androidApps.loading = false
		if err != nil {
			p.androidApps.err = err.Error()
			return
		}
		p.androidApps.apps = apps
		p.androidApps.loaded = true
	})
}

func (p *Page) phoneAndroidAppProxy(c *ui.Context, s model.Settings) {
	p.e.Kit.Section(c, i18n.T("分应用代理"), i18n.T("控制哪些 Android 应用通过 VPN 隧道访问网络"), func() {
		if p.navRow(c, i18n.T("分应用代理规则"), i18n.T("支持白名单（仅代理所选）与黑名单（绕过所选）"), AppProxySummary(s.Android)) {
			p.openAndroidAppProxy()
		}
	})
}

func (p *Page) phoneAndroidNotifyBattery(c *ui.Context, s model.Settings) {
	e := p.e
	e.Kit.Section(c, i18n.T("通知栏统计"), "", func() {
		p.switchRow(c, i18n.T("通知栏实时速度"), i18n.T("在常驻 VPN 通知中显示代理与直连分流实时速度"), s.Android.NotifySpeed, func(on bool) {
			s.Android.NotifySpeed = on
			p.save(s, "", nil)
		})
	})
	opts := []string{i18n.T("均衡"), i18n.T("性能优先"), i18n.T("省电")}
	e.Kit.Section(c, i18n.T("电池管理"), "", func() {
		p.selectRow(c, i18n.T("电池策略"), batteryModeDesc(s.Android.BatteryMode), BatteryModeSummary(s.Android.BatteryMode), opts, func(v string) {
			s := p.current()
			s.Android.BatteryMode = batteryModeFromSummary(v)
			p.save(s, "", nil)
		})
		p.switchRow(c, i18n.T("保持后台唤醒锁"), i18n.T("启用部分唤醒锁防止息屏断流，可能增加电量消耗"), s.Android.WakeLock, func(on bool) {
			s.Android.WakeLock = on
			p.save(s, "", nil)
		})
		bat := e.API.AndroidBatteryStatus()
		if bat.Supported {
			optVal := i18n.T("受限（可能被系统休眠）")
			if bat.IgnoringOptimizations {
				optVal = i18n.T("已忽略电池优化")
			}
			infoRow(c, i18n.T("系统电池优化"), "", optVal)
			if !bat.IgnoringOptimizations {
				if env.ActionRow(c, i18n.T("请求忽略电池优化…"), false, p.saving).Clicked() {
					e.Run(e.API.RequestBatteryUnrestricted, "")
				}
			}
		}
	})
}

func (p *Page) phoneAppProxyPage(c *ui.Context) {
	if !p.androidApps.loaded && !p.androidApps.loading && p.androidApps.err == "" {
		p.loadAndroidApps()
	}
	t := c.Theme()
	e := p.e
	s := p.current()
	mode := s.Android.AppProxyMode
	if mode == "" {
		mode = model.AndroidAppProxyAll
	}
	modes := []struct {
		key   string
		label string
	}{
		{model.AndroidAppProxyAll, i18n.T("全部应用")},
		{model.AndroidAppProxyAllowlist, i18n.T("仅代理已选应用")},
		{model.AndroidAppProxyBlocklist, i18n.T("绕过已选应用")},
	}
	phoneBlock(c, i18n.T("分流模式"), i18n.T("切换模式或已选应用后，若 VPN 正在运行将自动重建隧道使其生效"), func() {
		for _, m := range modes {
			if phoneCheckRow(c, e.Kit, m.label, mode == m.key) {
				if mode != m.key {
					next := p.current()
					next.Android.AppProxyMode = m.key
					p.save(next, "", nil)
				}
			}
		}
	})
	if mode == model.AndroidAppProxyAll {
		return
	}

	e.Kit.Section(c, i18n.T("系统应用"), "", func() {
		p.switchRow(c, i18n.T("绕过系统应用"), i18n.T("允许未显式加入规则的系统应用直接连接网络"), s.Android.BypassSystemApps, func(on bool) {
			next := p.current()
			next.Android.BypassSystemApps = on
			p.save(next, "", nil)
		})
		p.switchRow(c, i18n.T("显示系统应用"), i18n.T("在下方列表中同时显示系统预装应用"), p.androidApps.showSystem, func(on bool) {
			p.androidApps.showSystem = on
		})
	})

	selected := make(map[string]bool, len(s.Android.AppProxyPackages))
	for _, pkg := range s.Android.AppProxyPackages {
		selected[pkg] = true
	}

	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		env.SearchBar(c, "app-proxy-search", &p.androidApps.query, i18n.T("搜索应用名称或包名"), i18n.T("搜索应用"))
		if len(s.Android.AppProxyPackages) > 0 {
			clr := ui.ButtonBase(c.Key("app-proxy-clear")).MinHeight(env.TouchSize).PaddingX(12).Radius(10).
				Background(t.Surface).Border(1, t.Border).Center().Label(i18n.T("清空已选")).Cursor(ui.CursorPointer)
			clr.Children(func() {
				ui.Text(c, i18n.T("清空")).FontSize(13).TextColor(t.Danger)
			})
			if clr.Clicked() {
				next := p.current()
				next.Android.AppProxyPackages = nil
				p.save(next, "", nil)
			}
		}
	})

	if p.androidApps.loading && !p.androidApps.loaded {
		phoneBlock(c, "", "", func() {
			infoRow(c, i18n.T("正在读取已安装应用…"), "", "")
		})
		return
	}
	if p.androidApps.err != "" {
		phoneDangerNote(c, p.androidApps.err)
		phoneGroup(c, func() {
			if env.ActionRow(c, i18n.T("重试加载应用列表"), false, p.androidApps.loading).Clicked() {
				p.loadAndroidApps()
			}
		})
		return
	}

	q := strings.ToLower(strings.TrimSpace(p.androidApps.query))
	var shown []model.InstalledApp
	for _, app := range p.androidApps.apps {
		isSel := selected[app.Package]
		if app.System && !p.androidApps.showSystem && !isSel {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(app.Label), q) && !strings.Contains(strings.ToLower(app.Package), q) {
			continue
		}
		shown = append(shown, app)
	}
	slices.SortFunc(shown, func(a, b model.InstalledApp) int {
		sa, sb := selected[a.Package], selected[b.Package]
		if sa != sb {
			if sa {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label))
	})

	if len(shown) == 0 {
		phoneBlock(c, "", "", func() {
			infoRow(c, i18n.T("没有匹配的应用"), "", "")
		})
		return
	}

	phoneBlock(c, i18n.Tf("已安装应用（已选 %d）", len(s.Android.AppProxyPackages)), "", func() {
		for _, app := range shown {
			pkg := app.Package
			isSel := selected[pkg]
			label := app.Label
			if label == "" {
				label = pkg
			}
			row := ui.ButtonBase(c.Key("app:"+pkg)).Row().MinHeight(env.TouchSize).Padding(8, 14).Gap(10).
				AlignItems(ui.Center).FillWidth().Label(label).Role(ui.RoleCheckBox).Checked(isSel).Cursor(ui.CursorPointer)
			if row.Pressed() {
				row.Background(t.SurfaceHover)
			}
			row.Children(func() {
				ui.Column(c).Gap(2).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, label).FontSize(15).SingleLine().Shrink(1)
						if app.System {
							env.MaterialChip(c, i18n.T("系统应用"), t.TextMuted)
						}
					})
					ui.Text(c, pkg).FontSize(11).TextColor(t.TextMuted).SingleLine().Shrink(1)
				})
				if isSel {
					ui.Box(c).TextColor(t.Accent).Shrink(0).Children(func() { e.Kit.Icon(c, "check", 18) })
				}
			})
			if row.Clicked() {
				next := p.current()
				if isSel {
					next.Android.AppProxyPackages = slices.DeleteFunc(slices.Clone(next.Android.AppProxyPackages), func(v string) bool {
						return v == pkg
					})
				} else {
					pkgs := slices.Clone(next.Android.AppProxyPackages)
					if !slices.Contains(pkgs, pkg) {
						pkgs = append(pkgs, pkg)
					}
					slices.Sort(pkgs)
					next.Android.AppProxyPackages = pkgs
				}
				p.save(next, "", nil)
			}
		}
	})
}
