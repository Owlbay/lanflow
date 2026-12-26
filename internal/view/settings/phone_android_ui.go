package settings

import (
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
	pendingAway  func() bool // Page.away, since that was asked for
	dialog       bool        // 分应用代理 open on a tablet, in a phone's page's place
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
		return i18n.T("统计和通知栏速度刷新更快，耗电略高")
	case model.AndroidBatteryPowerSaver:
		return i18n.T("统计和通知栏速度刷新更慢")
	default:
		return ""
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
	if !p.e.Phone { // a tablet has the desktop's page, which pushes nothing
		p.androidApps.dialog = true
		return
	}
	p.pushPage(i18n.T("分应用代理"), p.phoneAppProxyPage)
	p.sub.back = p.applyAppDraft
}

// appProxyDialog is the pushed page's content on a tablet. The ticked
// packages save as it closes.
func (p *Page) appProxyDialog(c *ui.Context) {
	a := &p.androidApps
	if !a.dialog {
		return
	}
	env.Dialog(c.Key("app-proxy"), &a.dialog, env.DialogOptions{Title: i18n.T("分应用代理"), Width: env.DialogWideWidth, Menu: p.appProxyMenu()}, func() {
		env.DialogFields(c, 12, func() { p.phoneAppProxyPage(c) })
	}, nil)
	if !a.dialog {
		p.applyAppDraft()
	}
}

// appProxyMenu is the ⋯ of the dialog, for the modes that go by a list of
// apps: 自动选取 and 清空, buttons on the phone's page.
func (p *Page) appProxyMenu() func(c *ui.Context, m *ui.Menu) {
	s := p.current()
	mode := s.Android.AppProxyMode
	if mode == "" || mode == model.AndroidAppProxyAll {
		return nil
	}
	return func(_ *ui.Context, m *ui.Menu) {
		if env.Item(m, i18n.T("自动选取")).Disabled(p.saving).Chosen() {
			p.applyAutoSelectApps(mode)
		}
		if env.Item(m, i18n.T("清空")).Disabled(len(p.appPackages(s)) == 0).Chosen() {
			p.clearAppPackages()
		}
	}
}

// clearAppPackages unticks every app, saved.
func (p *Page) clearAppPackages() {
	p.dropAppDraft()
	next := p.current()
	next.Android.AppProxyPackages = nil
	p.save(next, "", nil)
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
		p.androidApps.pendingMode, p.androidApps.pendingAway = targetMode, p.away()
		if !p.androidApps.loading {
			p.loadAndroidApps()
		}
		return
	}
	away := p.androidApps.pendingAway
	p.androidApps.pendingAway = nil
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
	if away == nil || !away() { // asked for just now, or still looked at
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

// The corners of an app's icon.
const appIconRadius = 11

func (p *Page) appIconView(c *ui.Context, app model.InstalledApp) {
	if src := p.androidApps.icons[app.Package]; src != nil {
		ui.Image(c, src).Size(appIconDisplaySize, appIconDisplaySize).Radius(appIconRadius).Shrink(0)
		return
	}
	p.requestAppIcon(app.Package)
	k := env.Tokens(c)
	ui.Box(c).Size(appIconDisplaySize, appIconDisplaySize).Radius(appIconRadius).Background(env.Groove(c)).Center().Shrink(0).Children(func() {
		env.Text(c, env.TextDialog, appInitial(app.Label, app.Package)).TextColor(k.Nav)
	})
}

func (p *Page) phoneAndroidAppProxy(c *ui.Context, s model.Settings) {
	p.e.Kit.Section(c, "", "", func() {
		if p.navRow(c, i18n.T("分应用代理"), "", AppProxySummary(s.Android)) {
			p.openAndroidAppProxy()
		}
	})
}

func (p *Page) phoneAndroidBattery(c *ui.Context, s model.Settings) {
	e := p.e
	opts := []string{i18n.T("均衡"), i18n.T("性能优先"), i18n.T("省电")}
	e.Kit.Section(c, i18n.T("电池管理"), "", func() {
		p.selectRow(c, i18n.T("电池策略"), batteryModeDesc(s.Android.BatteryMode), BatteryModeSummary(s.Android.BatteryMode), opts, func(v string) {
			s := p.current()
			s.Android.BatteryMode = batteryModeFromSummary(v)
			p.save(s, "", nil)
		})
		p.switchRow(c, i18n.T("保持后台唤醒锁"), i18n.T("防止息屏后断网，可能增加耗电"), s.Android.WakeLock, func(on bool) {
			s.Android.WakeLock = on
			p.save(s, "", nil)
		})
		bat := e.API.AndroidBatteryStatus()
		if bat.Supported {
			state, kind := i18n.T("受限（可能被系统休眠）"), "orange"
			if bat.IgnoringOptimizations {
				state, kind = i18n.T("已忽略电池优化"), "green"
			}
			e.Kit.Row(c, i18n.T("系统电池优化"), "", func() { e.Kit.Tag(c, state, kind) })
			if !bat.IgnoringOptimizations {
				if env.ActionRowNoted(c, i18n.T("请求忽略电池优化…"), i18n.T("锁屏后不容易断线"), false, p.saving).Clicked() {
					e.Try(i18n.T("没能请求忽略电池优化"), e.API.RequestBatteryUnrestricted, nil)
				}
			}
		}
	})
}

func (p *Page) phoneAppProxyPage(c *ui.Context) {
	if !p.androidApps.loaded && !p.androidApps.loading && p.androidApps.err == "" {
		p.loadAndroidApps()
	}
	k, z := env.Tokens(c), env.Sizes(c)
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
	note := ""
	if e.API.Status().Core == model.CoreRunning {
		note = i18n.T("更改后会自动重建 VPN 隧道")
	}
	phoneBlock(c, i18n.T("分流模式"), note, func() {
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
		phoneBlock(c, i18n.T("智能推荐"), "", func() {
			if actionRow(c, i18n.T("自动绕过国内应用（推荐）"), false, p.saving).Clicked() {
				p.applyAutoSelectApps(model.AndroidAppProxyBlocklist)
			}
			if actionRow(c, i18n.T("自动仅代理海外应用"), false, p.saving).Clicked() {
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
		p.switchRow(c, i18n.T("显示系统应用"), "", p.androidApps.showSystem, func(on bool) {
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
			env.Button(c.Key("app-proxy-apply"), env.Btn{Kind: env.Primary, Label: i18n.Tf("应用更改（已选 %d）", len(pkgs)),
				Disabled: p.saving, OnClick: p.applyAppDraft}).Grow(1).Justify(ui.Center)
			env.Button(c.Key("app-proxy-undo"), env.Btn{Kind: env.Secondary, OnCard: p.androidApps.dialog, Label: i18n.T("放弃"), OnClick: p.dropAppDraft})
		})
	}

	ui.Column(c).FillWidth().Gap(8).Children(func() {
		search := env.SearchBox(c.Key("app-proxy-search"), &p.androidApps.query, i18n.T("搜索应用名称或包名")).Label(i18n.T("搜索应用")).FillWidth()
		if p.androidApps.dialog {
			search.Background(env.Groove(c)).NoShadow() // as the dialogs' inputs
			return                                      // the rest is in the dialog's ⋯
		}
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			env.Button(c.Key("app-proxy-auto"), env.Btn{Kind: env.Secondary, Label: i18n.T("自动选取"), Disabled: p.saving,
				OnClick: func() { p.applyAutoSelectApps(mode) }}).Grow(1).Justify(ui.Center)
			if len(pkgs) > 0 {
				env.Button(c.Key("app-proxy-clear"), env.Btn{Kind: env.Secondary, Label: i18n.T("清空"), OnClick: p.clearAppPackages}).Label(i18n.T("清空已选"))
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
			if actionRow(c, i18n.T("重试加载应用列表"), false, p.androidApps.loading).Clicked() {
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
		for _, app := range shown {
			pkg := app.Package
			isSel := selected[pkg]
			label := app.Label
			if label == "" {
				label = pkg
			}
			row := ui.ButtonBase(c.Key("app:"+pkg)).Row().MinWidth(0).MinHeight(60).Padding(10, 16, 10, 20).Gap(12).
				AlignItems(ui.Center).Justify(ui.Start).FillWidth().Label(label).Role(ui.RoleCheckBox).Checked(isSel).Cursor(ui.CursorPointer)
			hoverGround(c, row, 0)
			if isSel {
				row.Background(k.AccentSoft)
			}
			row.Children(func() {
				p.appIconView(c, app)
				ui.Column(c).Gap(2).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
					ui.Row(c).FillWidth().MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
						env.OneLine(c, env.Text(c, env.TextBodyStrong, label)).Shrink(1).MinWidth(0)
						if app.System {
							env.Tag(c, i18n.T("系统应用"), "gray")
						}
					})
					env.OneLine(c, env.Text(c, env.TextCaption, pkg)).TextColor(k.Muted).Shrink(1).MinWidth(0)
				})
				box := ui.Box(c).Size(22, 22).Radius(env.RadiusFull).Center().Shrink(0)
				if isSel {
					box.Background(k.Accent).TextColor(k.OnAccent).Children(func() { e.Kit.Icon(c, "check", z.IconInline) })
				} else {
					box.Border(1, k.Muted)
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
