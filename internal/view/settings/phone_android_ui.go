package settings

import (
	"hash/fnv"
	"image"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/procicon"
)

const (
	appIconDisplaySize = 40
	appIconDecodeEdge  = 80
	maxConcurrentIcons = 4
	// maxAppIconBitmapCap bounds the decoded icons kept while the page is
	// open (about 20 KB each). Every row asks each frame, so at the bound
	// new icons are not loaded (the initial shows) rather than old ones
	// dropped, which would load them all again, round and round.
	maxAppIconBitmapCap = 512
)

type indexedApp struct {
	app        model.InstalledApp
	labelLower string
	pkgLower   string
}

type androidAppsUI struct {
	apps         []model.InstalledApp
	indexed      []indexedApp
	appsGen      int
	loaded       bool
	loading      bool
	err          string
	query        string
	showSystem   bool
	pendingMode  string
	icons        map[string]ui.ImageSource
	iconLoading  map[string]bool
	iconFail     map[string]bool
	iconInFlight int
	// draft is the package list being ticked, saved once (applyAppDraft:
	// 应用更改 or leaving the page) instead of at each tick, each of which
	// would rebuild the VPN; draftSet says whether there is one.
	draft    []string
	draftSet bool

	// Cached filtered & sorted app list so scrolling never re-sorts or
	// lowercases every installed app per frame.
	cachedShown   []model.InstalledApp
	cachedGen     int
	cachedQuery   string
	cachedShowSys bool
	cachedPkgs    []string
	cachedValid   bool
}

// AppProxySummary returns a short summary of the per-app proxy configuration
// for phone settings list rows.
func AppProxySummary(a model.AndroidSettings) string {
	switch a.AppProxyMode {
	case model.AndroidAppProxyAllowlist:
		return i18n.Tn(len(a.AppProxyPackages), "仅 %d 个应用", len(a.AppProxyPackages))
	case model.AndroidAppProxyBlocklist:
		return i18n.Tn(len(a.AppProxyPackages), "绕过 %d 个应用", len(a.AppProxyPackages))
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

func (p *Page) clearAndroidAppIcons() {
	clear(p.androidApps.icons)
	clear(p.androidApps.iconFail)
}

func (p *Page) openAndroidAppProxy() {
	if !p.androidApps.loaded && !p.androidApps.loading {
		p.loadAndroidApps()
	}
	p.dropAppDraft()
	p.pushPage(i18n.T("分应用代理"), p.phoneAppProxyPage)
	p.sub.back = p.applyAppDraft
}

// appPackages is the package list shown: the draft, or the saved one.
func (p *Page) appPackages(s model.Settings) []string {
	if p.androidApps.draftSet {
		return p.androidApps.draft
	}
	return s.Android.AppProxyPackages
}

// appDraftChanged reports whether the draft differs from what is saved.
func (p *Page) appDraftChanged(s model.Settings) bool {
	return p.androidApps.draftSet && !slices.Equal(p.androidApps.draft, s.Android.AppProxyPackages)
}

func (p *Page) dropAppDraft() {
	p.androidApps.draft, p.androidApps.draftSet = nil, false
}

// applyAppDraft saves the ticked packages in one go, if they changed.
func (p *Page) applyAppDraft() {
	s := p.current()
	if p.appDraftChanged(s) {
		s.Android.AppProxyPackages = slices.Clone(p.androidApps.draft)
		p.save(s, "", nil)
	}
	p.dropAppDraft()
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
			p.androidApps.pendingMode = ""
			return
		}
		p.androidApps.apps = apps
		indexed := make([]indexedApp, len(apps))
		for i, a := range apps {
			indexed[i] = indexedApp{
				app:        a,
				labelLower: strings.ToLower(a.Label),
				pkgLower:   strings.ToLower(a.Package),
			}
		}
		p.androidApps.indexed = indexed
		p.androidApps.appsGen++
		p.androidApps.cachedValid = false
		p.androidApps.loaded = true
		if mode := p.androidApps.pendingMode; mode != "" {
			p.androidApps.pendingMode = ""
			p.applyAutoSelectApps(mode)
		}
	})
}

func (p *Page) applyAutoSelectApps(targetMode string) {
	if !p.androidApps.loaded {
		p.androidApps.pendingMode = targetMode
		if !p.androidApps.loading {
			p.loadAndroidApps()
		}
		return
	}
	pkgs := model.AutoSelectAndroidApps(p.androidApps.apps, targetMode)
	p.dropAppDraft()
	next := p.current()
	next.Android.AppProxyMode = targetMode
	next.Android.AppProxyPackages = pkgs
	if targetMode == model.AndroidAppProxyBlocklist {
		next.Android.BypassSystemApps = true
	}
	p.save(next, "", nil)
	if len(pkgs) == 0 {
		p.e.Toast(i18n.T("未匹配到常见预设应用，请手动勾选"), false)
		return
	}
	if targetMode == model.AndroidAppProxyBlocklist {
		p.e.Toast(i18n.Tf("已自动选中 %d 个国内应用绕过代理", len(pkgs)), false)
		return
	}
	p.e.Toast(i18n.Tf("已自动选中 %d 个海外应用走代理", len(pkgs)), false)
}

func (p *Page) requestAppIcon(pkg string) {
	if pkg == "" || p.androidApps.iconLoading[pkg] || p.androidApps.iconFail[pkg] || p.androidApps.iconInFlight >= maxConcurrentIcons ||
		len(p.androidApps.icons) >= maxAppIconBitmapCap {
		return
	}
	if p.androidApps.icons != nil {
		if _, ok := p.androidApps.icons[pkg]; ok {
			return
		}
	}
	if p.androidApps.iconLoading == nil {
		p.androidApps.iconLoading = make(map[string]bool)
	}
	p.androidApps.iconLoading[pkg] = true
	p.androidApps.iconInFlight++
	var decoded image.Image
	e := p.e
	e.Then(func() error {
		raw := e.API.AppIcon(pkg)
		if len(raw) == 0 {
			return nil
		}
		img, err := procicon.DecodeImage(raw, appIconDecodeEdge)
		if err == nil {
			decoded = img
		}
		return nil
	}, func(error) {
		delete(p.androidApps.iconLoading, pkg)
		if p.androidApps.iconInFlight > 0 {
			p.androidApps.iconInFlight--
		}
		if decoded == nil {
			if p.androidApps.iconFail == nil {
				p.androidApps.iconFail = make(map[string]bool)
			}
			p.androidApps.iconFail[pkg] = true
			return
		}
		if p.androidApps.icons == nil {
			p.androidApps.icons = make(map[string]ui.ImageSource)
		}
		p.androidApps.icons[pkg] = ui.NewBitmap(decoded)
	})
}

func appAvatarColor(pkg string, dark bool) ui.Color {
	palette := []ui.Color{
		ui.RGB(59, 130, 246),
		ui.RGB(16, 185, 129),
		ui.RGB(139, 92, 246),
		ui.RGB(245, 158, 11),
		ui.RGB(236, 72, 153),
		ui.RGB(14, 165, 233),
	}
	if dark {
		palette = []ui.Color{
			ui.RGB(96, 165, 250),
			ui.RGB(52, 211, 153),
			ui.RGB(167, 139, 250),
			ui.RGB(251, 191, 36),
			ui.RGB(244, 114, 182),
			ui.RGB(56, 189, 248),
		}
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(pkg))
	return palette[int(h.Sum32())%len(palette)]
}

func appInitial(label, pkg string) string {
	s := strings.TrimSpace(label)
	if s == "" {
		s = strings.TrimSpace(pkg)
	}
	r, _ := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError || r == 0 {
		return "?"
	}
	return string(unicode.ToUpper(r))
}

func (p *Page) appIconView(c *ui.Context, app model.InstalledApp) {
	if src := p.androidApps.icons[app.Package]; src != nil {
		ui.Image(c, src).Size(appIconDisplaySize, appIconDisplaySize).Radius(11).Shrink(0)
		return
	}
	p.requestAppIcon(app.Package)
	dark := c.Theme().Dark
	col := appAvatarColor(app.Package, dark)
	alpha := float32(0.14)
	if dark {
		alpha = 0.22
	}
	ui.Box(c).Size(appIconDisplaySize, appIconDisplaySize).Radius(11).
		Background(col.Alpha(alpha)).TextColor(col).Center().Shrink(0).Children(func() {
		ui.Text(c, appInitial(app.Label, app.Package)).FontSize(16).FontWeight(700).TextColor(col)
	})
}

func (p *Page) phoneAndroidAppProxy(c *ui.Context, s model.Settings) {
	p.e.Kit.Section(c, i18n.T("分应用代理"), i18n.T("控制哪些 Android 应用通过 VPN 隧道访问网络，支持一键自动选取"), func() {
		if p.navRow(c, i18n.T("分应用代理规则"), i18n.T("支持自动选取国内外应用、白名单与黑名单"), AppProxySummary(s.Android)) {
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
			t := c.Theme()
			optVal := i18n.T("受限（可能被系统休眠）")
			dotCol := t.Warning
			if bat.IgnoringOptimizations {
				optVal = i18n.T("已忽略电池优化")
				dotCol = t.Success
			}
			ui.Row(c.Key("info:battery-opt")).MinWidth(0).MinHeight(52).Padding(12, 16).Gap(12).AlignItems(ui.Center).FillWidth().Children(func() {
				ui.Column(c).Gap(3).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
					ui.Text(c, i18n.T("系统电池优化")).FontSize(15).FontWeight(500)
					ui.Row(c).FillWidth().MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Box(c).Size(8, 8).Radius(4).Background(dotCol).Shrink(0)
						ui.Text(c, optVal).FontSize(12).TextColor(t.TextMuted).Shrink(1).MinWidth(0)
					})
				})
			})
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
					next.Android.AppProxyPackages = slices.Clone(p.appPackages(next))
					p.dropAppDraft()
					p.save(next, "", nil)
				}
			}
		}
	})

	if mode == model.AndroidAppProxyAll {
		phoneBlock(c, i18n.T("智能推荐"), i18n.T("无需逐个翻找，自动识别并勾选常见国内/海外应用"), func() {
			if env.ActionRow(c, i18n.T("自动绕过国内应用（推荐）"), false, p.saving).Clicked() {
				p.applyAutoSelectApps(model.AndroidAppProxyBlocklist)
			}
			if env.ActionRow(c, i18n.T("自动仅代理海外应用"), false, p.saving).Clicked() {
				p.applyAutoSelectApps(model.AndroidAppProxyAllowlist)
			}
		})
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

	pkgs := p.appPackages(s)
	selected := make(map[string]bool, len(pkgs))
	for _, pkg := range pkgs {
		selected[pkg] = true
	}
	if mode == model.AndroidAppProxyAllowlist && p.androidApps.loaded && !anyInstalled(p.androidApps.apps, selected) {
		// The VPN cannot allow no app: Android then routes them all.
		phoneDangerNote(c, i18n.T("还没有选择已安装的应用：在选择之前，所有应用都会走代理。"))
	}
	if p.appDraftChanged(s) {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			apply := ui.ButtonBase(c.Key("app-proxy-apply")).MinHeight(46).Grow(1).Basis(0).MinWidth(0).Radius(12).
				Center().Label(i18n.T("应用更改")).Disabled(p.saving).Cursor(ui.CursorPointer)
			applyBg := t.Accent
			if p.saving {
				applyBg = t.TextMuted.Alpha(0.16)
			} else if apply.Pressed() {
				applyBg = t.Accent.Mix(ui.RGB(0, 0, 0), 0.14)
			}
			apply.Background(applyBg)
			apply.Children(func() {
				fg := t.AccentText
				if p.saving {
					fg = t.TextMuted
				}
				ui.Text(c, i18n.Tf("应用更改（已选 %d）", len(pkgs))).FontSize(14).FontWeight(600).TextColor(fg).SingleLine().Shrink(1).MinWidth(0)
			})
			if apply.Clicked() {
				p.applyAppDraft()
			}
			undo := ui.ButtonBase(c.Key("app-proxy-undo")).MinHeight(46).PaddingX(16).Radius(12).Shrink(0).
				Background(t.Surface).Border(1, t.Border).Center().Label(i18n.T("放弃")).Cursor(ui.CursorPointer)
			if undo.Pressed() {
				undo.Background(t.SurfaceHover)
			}
			undo.Children(func() {
				ui.Text(c, i18n.T("放弃")).FontSize(14).FontWeight(500).SingleLine()
			})
			if undo.Clicked() {
				p.dropAppDraft()
			}
		})
	}

	ui.Column(c).FillWidth().Gap(8).Children(func() {
		env.SearchBar(c, "app-proxy-search", &p.androidApps.query, i18n.T("搜索应用名称或包名"), i18n.T("搜索应用")).FillWidth()
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			autoBtn := ui.ButtonBase(c.Key("app-proxy-auto")).MinHeight(46).Grow(1).Basis(0).MinWidth(0).PaddingX(12).Radius(12).
				Center().Label(i18n.T("自动选取")).Disabled(p.saving).Cursor(ui.CursorPointer)
			autoAlpha := float32(0.14)
			if autoBtn.Pressed() && !p.saving {
				autoAlpha = 0.24
			}
			autoBtn.Background(t.Accent.Alpha(autoAlpha)).Border(1, t.Accent.Alpha(0.32))
			autoBtn.Children(func() {
				ui.Text(c, i18n.T("自动选取")).FontSize(13).FontWeight(600).TextColor(t.Accent).SingleLine().Shrink(1).MinWidth(0)
			})
			if autoBtn.Clicked() {
				p.applyAutoSelectApps(mode)
			}
			if len(pkgs) > 0 {
				clr := ui.ButtonBase(c.Key("app-proxy-clear")).MinHeight(46).PaddingX(16).Radius(12).Shrink(0).
					Border(1, t.Danger.Alpha(0.28)).Center().Label(i18n.T("清空已选")).Cursor(ui.CursorPointer)
				clrAlpha := float32(0.10)
				if clr.Pressed() {
					clrAlpha = 0.20
				}
				clr.Background(t.Danger.Alpha(clrAlpha))
				clr.Children(func() {
					ui.Text(c, i18n.T("清空")).FontSize(13).FontWeight(600).TextColor(t.Danger).SingleLine()
				})
				if clr.Clicked() {
					p.dropAppDraft()
					next := p.current()
					next.Android.AppProxyPackages = nil
					p.save(next, "", nil)
				}
			}
		})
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
	shown := p.filteredSortedApps(q, p.androidApps.showSystem, pkgs, selected)

	if len(shown) == 0 {
		phoneBlock(c, "", "", func() {
			infoRow(c, i18n.T("没有匹配的应用"), "", "")
		})
		return
	}

	phoneBlock(c, i18n.Tf("已安装应用（已选 %d）", len(pkgs)), "", func() {
		selTint := float32(0.06)
		if t.Dark {
			selTint = 0.12
		}
		for _, app := range shown {
			pkg := app.Package
			isSel := selected[pkg]
			label := app.Label
			if label == "" {
				label = pkg
			}
			row := ui.ButtonBase(c.Key("app:"+pkg)).Row().MinWidth(0).MinHeight(60).Padding(10, 16).Gap(12).
				AlignItems(ui.Center).Justify(ui.Start).FillWidth().Label(label).Role(ui.RoleCheckBox).Checked(isSel).Cursor(ui.CursorPointer)
			if row.Pressed() {
				row.Background(t.SurfaceHover)
			} else if isSel {
				row.Background(t.Accent.Alpha(selTint))
			}
			row.Children(func() {
				p.appIconView(c, app)
				ui.Column(c).Gap(2).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
					ui.Row(c).FillWidth().MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
						tx := ui.Text(c, label).FontSize(15).FontWeight(500).SingleLine().Shrink(1).MinWidth(0)
						if isSel {
							tx.FontWeight(600)
						}
						if app.System {
							env.MaterialChip(c, i18n.T("系统应用"), t.TextMuted)
						}
					})
					ui.Text(c, pkg).FontSize(11).TextColor(t.TextMuted).SingleLine().Shrink(1).MinWidth(0)
				})
				box := ui.Box(c).Size(22, 22).Radius(6).Center().Shrink(0)
				if isSel {
					box.Background(t.Accent).TextColor(t.AccentText).Children(func() { e.Kit.Icon(c, "check", 14) })
				} else {
					box.Border(1.5, t.TextMuted.Alpha(0.45))
				}
			})
			if row.Clicked() {
				// Only the draft: saving here would rebuild the VPN per tick.
				draft := slices.Clone(pkgs)
				if isSel {
					draft = slices.DeleteFunc(draft, func(v string) bool { return v == pkg })
				} else if !slices.Contains(draft, pkg) {
					draft = append(draft, pkg)
					slices.Sort(draft)
				}
				p.androidApps.draft, p.androidApps.draftSet = draft, true
			}
		}
	})
}

func (p *Page) filteredSortedApps(q string, showSys bool, pkgs []string, selected map[string]bool) []model.InstalledApp {
	a := &p.androidApps
	if a.cachedValid && a.cachedGen == a.appsGen && a.cachedQuery == q && a.cachedShowSys == showSys && slices.Equal(a.cachedPkgs, pkgs) {
		return a.cachedShown
	}
	var shown []model.InstalledApp
	for _, item := range a.indexed {
		isSel := selected[item.app.Package]
		if item.app.System && !showSys && !isSel {
			continue
		}
		if q != "" && !strings.Contains(item.labelLower, q) && !strings.Contains(item.pkgLower, q) {
			continue
		}
		shown = append(shown, item.app)
	}
	slices.SortFunc(shown, func(x, y model.InstalledApp) int {
		sx, sy := selected[x.Package], selected[y.Package]
		if sx != sy {
			if sx {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(x.Label), strings.ToLower(y.Label))
	})
	a.cachedShown = shown
	a.cachedGen = a.appsGen
	a.cachedQuery = q
	a.cachedShowSys = showSys
	a.cachedPkgs = slices.Clone(pkgs)
	a.cachedValid = true
	return shown
}

// anyInstalled reports whether a selected package is installed.
func anyInstalled(apps []model.InstalledApp, selected map[string]bool) bool {
	for _, a := range apps {
		if selected[a.Package] {
			return true
		}
	}
	return false
}
