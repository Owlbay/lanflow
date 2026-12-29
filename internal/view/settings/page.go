// Package settings is the 设置 page (docs/design.md §5.8): a list of sections
// (tabNames) beside the one shown, on a phone a strip over it, and a search
// through all of them. Most settings apply at once through UpdateSettings;
// DNS, 嗅探 and 高级 collect edits and apply them with the 应用 bar; 覆写
// edits YAML overrides (§6.9) and shows the runtime config (§6.10).
package settings

import (
	"errors"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// appVersion is shown in 关于.
const appVersion = "0.2.3"

const (
	tabGeneral = iota
	tabTheme
	tabProxy
	tabTUN
	tabDNS
	tabSniffer
	tabOverride
	tabKernel
	tabAdvanced
	tabSync
	tabPermissions
	tabAgent
	tabAbout
)

var (
	tabNames = []string{"常规", "主题配置", "代理|设置", "TUN", "DNS", "嗅探", "覆写", "内核", "高级", "同步", "授权", "Agent", "关于"}
	tabKeys  = []string{"general", "theme", "proxy", "tun", "dns", "sniffer", "override", "kernel", "advanced", "sync", env.OpenPermissions, "agent", "about"}
	tabIcons = []string{"settings", "palette", "proxies", "tun", "net", "search", "doc", "power", "sliders", "refresh", "key", "apps", "info"}
)

// Page holds page-local UI state.
type Page struct {
	e   *env.Env
	tab int
	// sub is the page pushed inside the section on a phone (phone.go), and
	// strip the scrolling of its sections; stripTab is the one last shown.
	sub      *phoneSub
	strip    ui.ScrollState
	stripTab int
	// onScreen is what the main scroll container has, a section or what the
	// search finds; another starts from the top.
	onScreen string
	drawn    atomic.Value // onScreen, for Shown

	// query is what the search field holds: while it is not empty, what it
	// finds shows in place of the section (search.go). searching has a phone
	// show the field.
	query     string
	searching bool
	// focusSearch has the field take the focus once it is drawn.
	focusSearch bool
	searchBox   ui.Handle

	hapticsOff bool // 触感反馈 is off (model.UIState.HapticsOff)

	theme themeUI // 主题配置 (theme.go)

	// immediate settings (常规 / 代理 / 内核)
	port      field
	portErr   string
	geoURLs   [4]field
	bypass    dialogText
	atrust    atrustDialog    // aTrust 兼容 › 配置… (atrust.go)
	tailscale tailscaleDialog // Tailscale 兼容 › 配置… (tailscale.go)
	tsBuiltin tsBuiltinDialog // 内置 Tailscale › 配置… (tailscale_builtin.go)
	checking  bool
	saving    bool           // a settings save is running or queued; switches wait for it
	caches    cacheState     // 缓存 row of 数据 (caches.go)
	menuBar   menuBarPreview // 菜单栏 preview (menubar.go)

	// formsStale gates loadForms so 1 Hz / 60 fps frames do not run form
	// dirty/equality checks unless TopicSettings actually fired.
	formsStale *env.Stale

	// DNS (dns.go)
	dns        dnsForm
	dnsLoaded  model.DNSSettings
	dnsInit    bool
	hosts      dialogText
	applying   bool
	dnsSession int

	// 嗅探 (sniffer.go)
	snf       snfForm
	snfLoaded model.SnifferSettings
	snfInit   bool

	// 高级 (advanced.go)
	adv        advForm
	advLoaded  model.AdvancedSettings
	advInit    bool
	advSession int

	// 覆写 (override.go)
	ov  overrideDialog
	rt  runtimeDialog
	ovl overrideListUI
	// 铺满窗口 of the YAML editor and the runtime config, kept between
	// openings (dialogsize.go)
	dlgFull bool

	// 延迟测试 (delay.go)
	delayURL, delayMs       field
	delayURLErr, delayMsErr string

	// 数据包 on a phone (databundle_phone.go)
	dbp dataPhoneUI

	// 内核更新与设置导出 (kernel.go)
	export exportDialog
	// 内核版本管理 (cores.go)
	cores coresUI

	// 全局快捷键 (hotkey.go), Wi-Fi 规则, 下载镜像, 备份与同步 (feat2.go)
	f2 feat2UI
	// 配置同步 (configsync.go)
	sync syncUI
	// 授权 (permissions.go)
	perms permissionsUI
	// Android 分应用代理状态 (phone_android_ui.go)
	androidApps androidAppsUI

	// 反馈问题 / 反馈上报 of 关于 (feedback.go)
	fbk feedbackUI

	// 应用更新 (update.go)
	upd        Updater
	pickFolder func() // in place of the folder dialog, for tests
	relaunch   func()
	showNotes  func() // 查看更新内容: the shell's update notes dialog (SetShowUpdateNotes)
	onUpToDate func() // a check found no newer version (SetOnUpToDate); read under mu

	// Settings saves run one at a time, in order (save): saveQ holds the
	// ones not finished, oldest first, saveBusy says the first is running,
	// and draft is the newest of them, shown in place of the API's
	// settings until the queue is empty. UI thread only.
	saveQ    []saveReq
	saveBusy bool
	draft    *model.Settings
	// shown is what current last returned: the snapshot a control's
	// callback changed, and so the base of the save it asks for.
	shown    model.Settings
	hasShown bool

	// State that jobs change is written on the UI thread, in the done
	// function of Env.Then, and read by the view without a lock. mu guards
	// the few fields below (and those their own comments name), which
	// other goroutines still write and every reader locks for.
	mu     sync.Mutex
	toast  string
	latest string // newer core version found by 检查更新, "" = none
	update updateState
}

// field is a text input that commits when it is submitted or loses the
// focus, showing the current value meanwhile.
type field struct {
	text    string
	editing bool
	// savingFields: why text could not be saved, and the same once more, to show
	// in the next build.
	err, again string
}

// dialogText is a dialog editing one multi-line text.
type dialogText struct {
	open    bool
	text    string
	saved   string // text as the dialog opened
	session int
}

// New returns the page.
func New(e *env.Env) *Page {
	var upd Updater = mygoUpdater{}
	relaunch := func() { mygo.App.Relaunch() }
	if runtime.GOOS == "android" {
		upd = newAndroidUpdater(e.API)
		relaunch = nil
	}
	p := &Page{e: e, upd: upd, relaunch: relaunch,
		formsStale: env.Watch(e.API, app.TopicSettings)}
	// 包含链接订阅的已下载内容 starts ticked (specs/sync-use-saved-content).
	p.sync.data.includeContent = true
	if e.Mobile {
		p.hapticsOff = e.API.UIState().HapticsOff // the shell applies it as it starts
	}
	return p
}

// View draws the whole content area including the header.
func (p *Page) View(c *ui.Context) {
	e, t := p.e, c.Theme()
	p.flushToast()
	root := ui.Column(c).Fill().OnUnmount(func() {
		// Left on a phone, the page opens next on its section, not on what
		// was searched for.
		if e.Phone {
			p.query, p.searching = "", false
		}
	})
	if a := e.Arg(env.Settings); a != "" {
		p.handleArg(a)
	}
	s := p.current()
	p.saving = p.draft != nil
	st := e.API.Status()
	p.loadForms(s)
	if p.tab != tabGeneral {
		p.caches.loaded = false // 缓存 row out of view (caches.go)
	}

	shown := tabKeys[p.tab]
	if p.finding() {
		shown = "found"
	}
	if shown != p.onScreen {
		p.onScreen = shown
		p.drawn.Store(shown)
		p.scrollTop()
	}

	section := func() {
		if p.finding() {
			p.searchResults(c)
			return
		}
		switch p.tab {
		case tabGeneral:
			p.general(c, t, s)
		case tabTheme:
			p.themeTab(c)
		case tabProxy:
			p.proxy(c, s, st)
		case tabTUN:
			p.tunTab(c, s, st)
		case tabDNS:
			p.dnsTab(c, t)
		case tabSniffer:
			p.snifferTab(c, t, s)
		case tabOverride:
			p.overrideTab(c, t)
		case tabKernel:
			p.kernel(c, t, s, st)
		case tabAdvanced:
			p.advancedTab(c, t, s, st)
		case tabSync:
			p.syncTab(c, t, s)
		case tabPermissions:
			p.permissionsTab(c)
		case tabAgent:
			p.agentSection(c, s)
		case tabAbout:
			p.aboutTab(c, t, s)
		}
	}
	root.Children(func() {
		if env.PhoneUI && e.Phone {
			p.phoneSections(c, section)
			return
		}
		e.Kit.Header(c, i18n.T("设置"), "", func() {
			env.HeaderTools(c, env.Tools{Search: &env.HeaderSearch{Query: &p.query, Placeholder: i18n.T("搜索设置")}})
		})
		ui.Row(c).Grow(1).Basis(0).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
			p.sectionList(c)
			p.sectionPane(c, section)
		})
	})
	p.overrideEditor(c, t)
	p.runtimeDialog(c, t)
	p.overrideListDialogs(c, t)
	p.sectionDialogs(c, t, s, st)
}

// pageWidth is the most a section's cards take of a wide window: all there is
// on a tablet 1210 wide.
const pageWidth = 752

// sectionList is the list of sections beside the one shown.
func (p *Page) sectionList(c *ui.Context) {
	k, z := env.Tokens(c), env.Sizes(c)
	width := float32(150)
	if w, h := c.Size(); env.FormOf(c) == env.FormTablet && w > h {
		width = 176
	}
	width *= env.TextScale(c)
	const pad, gap = 12, 10
	size, weight := env.TextStyle(c, env.TextBodyStrong)
	for _, tab := range p.tabsShown() { // a long name, as in Japanese, makes it wider
		w, _ := c.MeasureText(0, ui.Span{Text: i18n.T(tabNames[tab]), Size: size, Weight: weight})
		width = max(width, 2*pad+z.Icon+gap+w+1)
	}
	col := ui.Scroll(c.Key("sections")).Width(z.PagePad+width).Shrink(0).Scrollbars(false).Padding(0, 0, 24, z.PagePad).Gap(2).
		Role(ui.RoleTabList).Label(i18n.T("设置分栏")).FocusGroup(ui.Vertical)
	col.Children(func() {
		for _, tab := range p.tabsShown() {
			on := tab == p.tab
			item := ui.ButtonBase(c.Key(tabKeys[tab])).Row().FillWidth().MinHeight(z.MenuItem).Padding(4, pad).Gap(gap).Shrink(0).
				AlignItems(ui.Center).Justify(ui.Start).Radius(z.FieldRadius).FocusRingOffset(-2).
				Role(ui.RoleTab).Selected(on).Label(i18n.T(tabNames[tab])).Cursor(ui.CursorPointer).TextColor(k.Text)
			hoverGround(c, item, z.FieldRadius)
			if on {
				item.Background(k.Track)
			}
			item.Children(func() {
				ui.Row(c).Shrink(0).TextColor(k.Nav).Children(func() { p.e.Kit.Icon(c, tabIcons[tab], z.Icon) })
				env.OneLine(c, env.Text(c, env.TextBodyStrong, i18n.T(tabNames[tab]))).Shrink(1).MinWidth(0)
			})
			if item.Clicked() {
				p.requestTabThen(tab, func() { p.query = "" })
			}
		}
	})
}

// hoverGround lays Hover over el while the pointer is on it or presses it.
func hoverGround(c *ui.Context, el ui.Element, radius float32) {
	hover := env.Tokens(c).Hover
	el.Draw(func(pt *ui.Painter, r ui.Rect) {
		if el.Valid() && (el.Hovered() || el.Pressed()) {
			pt.Fill(r, hover, min(radius, r.H/2))
		}
	})
}

// sectionPane is the section shown, or what the search finds, with the 应用
// bar under it.
func (p *Page) sectionPane(c *ui.Context, section func()) {
	z := env.Sizes(c)
	ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
		p.e.Scroll(c.Key(p.onScreen), env.Settings).Grow(1).Basis(0).MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(pageWidth+20+z.PagePad).Padding(0, z.PagePad, 24, 20).Gap(z.CardGap).Children(section)
		})
		p.pendingBar(c)
	})
}

// sectionDialogs draws the dialogs of the section shown. A phone pushes a
// page in the place of each, but draws one that was open as a tablet's window
// was narrowed; drawn here in every layout, it keeps its focus and what was
// typed in it.
func (p *Page) sectionDialogs(c *ui.Context, t *ui.Theme, s model.Settings, st model.Status) {
	switch p.tab {
	case tabGeneral:
		p.exportDialog(c, t)
	case tabTheme:
		p.fontsDialog(c)
	case tabAbout:
		p.feedbackConfigDialog(c, t, s, p.e.API.FeedbackInfo())
	case tabProxy:
		p.bypassDialog(c, s)
		p.wifiDialog(c)
		if env.PhoneUI {
			p.appProxyDialog(c)
		}
	case tabTUN:
		p.atrustDialog(c, s)
		p.tailscaleDialog(c, s)
		p.tailscaleBuiltinDialog(c, s, st)
	case tabDNS:
		p.hostsDialog(c)
	case tabSync:
		p.passphraseDialog(c, t)
		p.syncDiffDialog(c, t)
		p.dataBundleDialogs(c, t, p.e.API.ConfigSyncStatus())
		info := p.e.API.WebDAVInfo()
		busy := p.f2.davBusy != "" || info.Busy
		p.backupConfigDialog(c, t, s, info, busy)
		p.backupListDialog(c, t, busy)
	}
}

func (p *Page) handleArg(a string) {
	p.sub = nil // a section asked for opens on its list
	p.query, p.searching = "", false
	switch a {
	case "proxy:app-proxy":
		p.requestTab(tabProxy)
		if p.tab == tabProxy {
			p.openAndroidAppProxy()
		}
		return
	case "general:battery":
		p.requestTab(tabGeneral)
		return
	}
	if p.openEntry(a, func() {}) { // "tab#label", from the global search (search.go)
		return
	}
	if key, ok := strings.CutPrefix(a, "override:"); ok {
		p.requestTab(tabOverride)
		if p.tab == tabOverride {
			p.openOverride(key)
		}
		return
	}
	for i, k := range tabKeys {
		if k == a {
			p.requestTab(i)
		}
	}
}

// tabsShown are the tabs of this device: iOS and Android have no TUN (the
// system VPN is theirs) and no Agent (no local API).
func (p *Page) tabsShown() []int {
	tabs := make([]int, 0, len(tabKeys))
	for i := range tabKeys {
		if !p.e.Mobile || i != tabTUN && i != tabAgent {
			tabs = append(tabs, i)
		}
	}
	return tabs
}

// requestTab switches tabs, asking first when the current tab has
// unapplied changes. A tab this device has not is not opened.
func (p *Page) requestTab(tab int) { p.requestTabThen(tab, func() {}) }

// requestTabThen is requestTab that calls then once the tab is the one
// chosen, at once when it was already: never when the user stays.
func (p *Page) requestTabThen(tab int, then func()) {
	if !slices.Contains(p.tabsShown(), tab) {
		return
	}
	if tab == p.tab || !p.hasPending() {
		p.tab = tab
		then()
		return
	}
	from := p.tab
	p.e.ConfirmDiscard(i18n.T("放弃未应用的更改？"), i18n.Tf("「%s」中的修改会丢失。", i18n.T(tabNames[from])), func() {
		switch from {
		case tabDNS:
			p.discardDNS()
		case tabSniffer:
			p.discardSniffer()
		case tabAdvanced:
			p.discardAdvanced()
		}
		p.tab = tab
		then()
	})
}

// Tab returns the current tab's key.
func (p *Page) Tab() string { return tabKeys[p.tab] }

// Shown is the key of the section last drawn, "found" for what a search finds.
// Safe from any goroutine.
func (p *Page) Shown() string { shown, _ := p.drawn.Load().(string); return shown }

// away reports, once what starts now is through, whether the user has left the
// section they are in, which shows what was done, or, on a phone, pushed a page
// over it. Going back to it from such a page is not leaving.
func (p *Page) away() func() bool {
	from, sub := p.onScreen, p.sub
	return func() bool {
		return p.onScreen != from || p.sub != nil && p.sub != sub || p.e.Unseen(env.Settings)
	}
}

// sayAway is a done for Env.Try: msg in a capsule if they have (away), "" for
// nothing to say.
func (p *Page) sayAway(msg string) func() {
	away := p.away()
	return func() {
		if msg != "" && away() {
			p.e.Toast(msg, false)
		}
	}
}

// TabTitle is the name of the section shown, translated: what a page pushed
// from it goes back to (PhoneSub).
func (p *Page) TabTitle() string { return TabTitleOf(tabKeys[p.tab]) }

// TabTitleOf names the section of a tab key ("general", "proxy"…),
// translated; "" for an unknown key.
func TabTitleOf(key string) string {
	for i, k := range tabKeys {
		if k == key {
			return i18n.T(tabNames[i])
		}
	}
	return ""
}

func (p *Page) flushToast() {
	p.mu.Lock()
	msg := p.toast
	p.toast = ""
	p.mu.Unlock()
	if msg != "" {
		p.e.Toast(msg, false)
	}
}

// current returns the settings to show: the draft being saved, else the
// API's. It is the snapshot the controls change and hand to save, so it is
// remembered (shown) as what the next save's change is measured against.
func (p *Page) current() model.Settings {
	s := p.e.API.Settings()
	if d := p.draft; d != nil {
		s = *d
	}
	p.shown, p.hasShown = s, true
	return s
}

// saveReq is one queued save: the change from base, what the controls
// showed, to s, what one of them made of it. done runs on the UI thread.
type saveReq struct {
	s    model.Settings
	base model.Settings
	done func(err error)
	late func(err error) // done, of what the user was asked about first
}

// save applies s at once; ok is said if the user has left by then (sayAway). A
// failure is notified unless onErr takes it; onErr runs on the UI thread. Of a
// save that the user is asked about first (env.AsksFirst) neither hears until
// then.
func (p *Page) save(s model.Settings, ok string, onErr func(error)) {
	ended := p.e.Ended(i18n.T("设置的更改没有完成"), p.sayAway(ok)) // all but the system proxy may be in force
	p.saveThen(s, func(err error) {
		if err != nil && onErr != nil && !errors.Is(err, app.ErrAuthCanceled) {
			onErr(err)
			return
		}
		ended(err)
	})
}

// saveThen queues a save of s, a snapshot of the settings with a control's
// change in it, and calls done on the UI thread with its outcome. Only
// what s changes against the snapshot the controls showed (shown) is saved
// (API.UpdateSettings merges it into the stored settings), so a save
// never puts back what another page, the tray, an agent or the
// configuration sync stored meanwhile. Saves still run one at a time and
// in the order made: two changes of one option must land in that order.
// s becomes the draft, which the controls show and build their next
// snapshot on; the draft goes only when no save is left, as the API's
// settings then hold all of them.
//
// Where the user is asked first, the save leaves the queue undone, with
// app.ErrAuthCanceled: nobody tells of a no. Upon a yes it is made after all,
// and done called once more.
func (p *Page) saveThen(s model.Settings, done func(err error)) {
	cp := s
	if !p.hasShown {
		p.current()
	}
	// Not current(): a save that finished between the frame that drew the
	// control and its callback has changed what current returns, and the
	// difference would count as this control's change.
	base := p.shown
	p.draft = &cp
	p.saveQ = append(p.saveQ, saveReq{s: cp, base: base, done: done, late: done})
	p.pumpSaves()
}

// redraft makes the draft anew after a save failed: the stored settings
// with the changes still queued. The failed change is in none of them
// (each request holds only its own), so the controls stop showing it.
func (p *Page) redraft() {
	d := p.e.API.Settings()
	for _, q := range p.saveQ {
		d = model.MergeSettings(d, q.base, q.s)
	}
	p.draft = &d
}

// pumpSaves starts the oldest queued save unless one is running.
func (p *Page) pumpSaves() {
	if p.saveBusy || len(p.saveQ) == 0 {
		return
	}
	p.saveBusy = true
	req := p.saveQ[0]
	p.e.Then(func() error { return p.e.API.UpdateSettings(req.base, req.s) }, func(err error) {
		p.saveBusy = false
		done := p.saveQ[0].done // not req's: afterSaves may have added to it
		p.saveQ = p.saveQ[1:]
		if len(p.saveQ) == 0 {
			p.saveQ, p.draft = nil, nil
		} else if err != nil {
			p.redraft()
		}
		if env.AsksFirst(err) {
			p.saveAsked(req, err)
			err = app.ErrAuthCanceled
		}
		if done != nil {
			done(err)
		}
		p.pumpSaves()
	})
}

// saveAsked has the user asked for req, which ended with err, and saves it upon
// a yes: only its own change, whatever was saved meanwhile.
func (p *Page) saveAsked(req saveReq, err error) {
	p.e.WithKey(env.KeyWork{Do: func() error {
		if was := err; was != nil {
			err = nil
			return was
		}
		return p.e.API.UpdateSettings(req.base, req.s)
	}, Done: func(err error) {
		if req.late != nil {
			req.late(err)
		}
	}})
}

// afterSaves calls then on the UI thread once every save queued now is
// done, at once when there is none, with the first error of them: what
// reads the stored settings must wait for the change just made. The save
// itself reports its error.
func (p *Page) afterSaves(then func(err error)) {
	left := len(p.saveQ)
	if left == 0 {
		then(nil)
		return
	}
	var first error
	for i := range p.saveQ {
		done := p.saveQ[i].done
		p.saveQ[i].done = func(err error) {
			if done != nil {
				done(err)
			}
			if first == nil {
				first = err
			}
			if left--; left == 0 {
				then(first)
			}
		}
	}
}

// loadForms fills the DNS and sniffer forms from the saved settings when
// they have no unapplied edits.
func (p *Page) loadForms(s model.Settings) {
	// While a form has edits the change stays pending (Take is not
	// called), so the form reloads once the edits are applied or dropped.
	dirty := p.dnsInit && p.dnsDirty() || p.snfInit && p.snfDirty() || p.advInit && p.advDirty()
	if p.dnsInit && p.snfInit && p.advInit && p.formsStale != nil && (dirty || !p.formsStale.Take()) {
		return
	}
	if !p.dnsInit || (!p.dnsDirty() && !dnsEqual(s.DNS, p.dnsLoaded)) {
		p.dns, p.dnsLoaded, p.dnsInit = dnsFormFrom(s.DNS), s.DNS, true
		p.dnsSession++
	}
	if !p.snfInit || (!p.snfDirty() && !snfEqual(s.Sniffer, p.snfLoaded)) {
		p.snf, p.snfLoaded, p.snfInit = snfFormFrom(s.Sniffer), s.Sniffer, true
	}
	if !p.advInit || (!p.advDirty() && advFormFrom(s.Advanced) != advFormFrom(p.advLoaded)) {
		p.adv, p.advLoaded, p.advInit = advFormFrom(s.Advanced), s.Advanced, true
		p.advSession++
	}
}

// ---- shared rows ----

// flip draws a switch that shows *on and flips it at a click, which it
// reports.
func flip(c *ui.Context, key, label string, on *bool, disabled bool) bool {
	if !env.Switch(c.Key(key), env.SwitchRow, env.SwitchOf(*on), label, nil).Disabled(disabled).Clicked() {
		return false
	}
	*on = !*on
	c.Invalidate() // it is drawn already
	return true
}

func (p *Page) switchRow(c *ui.Context, label, desc string, on bool, set func(bool)) {
	p.e.Kit.Row(c, label, desc, func() {
		if v := on; flip(c, label, label, &v, p.saving) {
			set(v)
		}
	})
}

func (p *Page) boundSwitchRow(c *ui.Context, key, label, desc string, on *bool, disabled bool) bool {
	changed := false
	p.e.Kit.Row(c, label, desc, func() { changed = flip(c, key, label, on, disabled) })
	return changed
}

func (p *Page) selectRow(c *ui.Context, label, desc, value string, options []string, set func(string)) {
	if env.PhoneUI && p.e.Phone { // the value and ›, a list of choices behind it
		if p.navRow(c, label, desc, value) {
			p.pushChoice(label, value, options, set)
		}
		return
	}
	p.menuRow(c, label, desc, value, options, set)
}

// menuRow is selectRow with the choices in a menu in every layout: for a
// dialog, which a phone's pushed list would open behind.
func (p *Page) menuRow(c *ui.Context, label, desc, value string, options []string, set func(string)) {
	p.e.Kit.Row(c, label, desc, func() { selectOf(c, label, label, value, options, set) })
}

// selectOf is the button at a row's end that opens the menu of options.
func selectOf(c *ui.Context, key, label, value string, options []string, set func(string)) ui.Element {
	v := value
	b := env.Select(c.Key(key), label, &v, options)
	if b.Changed() {
		set(v)
	}
	return b
}

// rowInput is a short field at a row's end; err turns its edge red, and
// rowError says why under it.
func rowInput(c *ui.Context, key string, value *string, width float32, err string) ui.Element {
	k, z := env.Tokens(c), env.Sizes(c)
	size, _ := env.TextStyle(c, env.TextBody)
	in := env.Typed(c, ui.TextInput(c.Key(key), value), value).Width(width*env.TextScale(c)).MaxWidthPercent(100).FontSize(size).MinHeight(z.Control).
		Padding(4, 12).Radius(z.FieldRadius).Border(0, ui.Transparent).Background(env.Groove(c)).PlaceholderColor(k.Placeholder).Error(err)
	return env.FieldRing(c, in, err != "")
}

// fieldColumn holds a row's field and, under it, why it cannot be used.
func fieldColumn(c *ui.Context, err *string, field func()) {
	ui.Column(c).Gap(4).AlignItems(ui.End).Children(func() {
		field()
		if *err != "" {
			errorText(c, *err).MaxWidth(320).TextAlign(ui.End)
		}
	})
}

// errorText says why what a field holds cannot be used.
func errorText(c *ui.Context, msg string) ui.Element {
	return env.ErrorText(c, msg)
}

// linesField is a field of several lines, in the monospaced font; err turns
// its edge red, and the caller says why under it.
func linesField(c *ui.Context, key, label string, text *string, err string, minLines, maxLines int) ui.Element {
	return env.TextArea(c.Key(key), text, true, err).Lines(minLines, maxLines).MinHeight(env.Sizes(c).Control).Padding(8, 12).FillWidth().Label(label)
}

// pendingBar is the 应用 bar while the section shown has edits to apply.
func (p *Page) pendingBar(c *ui.Context) {
	if !p.hasPending() {
		return
	}
	switch p.tab {
	case tabDNS:
		p.applyBar(c, p.discardDNS, p.applyDNS)
	case tabSniffer:
		p.applyBar(c, p.discardSniffer, p.applySniffer)
	case tabAdvanced:
		p.applyBar(c, p.discardAdvanced, p.applyAdvanced)
	}
}

// hasPending reports whether the section shown has edits to apply.
func (p *Page) hasPending() bool {
	return p.tab == tabDNS && p.dnsDirty() || p.tab == tabSniffer && p.snfDirty() || p.tab == tabAdvanced && p.advDirty()
}

// applyBar is a card under the section: the note, 放弃 and 应用, on a phone
// under the note, above the bar of tabs.
func (p *Page) applyBar(c *ui.Context, discard, apply func()) {
	z := env.Sizes(c)
	phone := env.PhoneUI && p.e.Phone
	note := func() ui.Element {
		return env.Text(c, env.TextBody, i18n.T("有未应用的更改，应用时内核会重新加载。"))
	}
	label := i18n.T("应用")
	if p.applying {
		label = i18n.T("应用中…")
	}
	buttons := func() (no, yes ui.Element) {
		no = env.Button(c.Key("discard"), env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("放弃"), Disabled: p.applying, OnClick: discard})
		yes = env.Button(c.Key("apply"), env.Btn{Kind: env.Primary, Label: label, Busy: p.applying, Disabled: p.applying, OnClick: apply})
		return no, yes
	}
	if phone {
		ui.Box(c.Key("apply-bar")).Shrink(0).Padding(8, z.PagePad, max(env.BarRoom(c), 12), z.PagePad).Children(func() {
			env.Card(c).Padding(12, z.CardPad).Gap(10).Children(func() {
				note()
				ui.Row(c).Gap(10).Children(func() {
					no, yes := buttons()
					no.Grow(1).Basis(0)
					yes.Grow(1).Basis(0)
				})
			})
		})
		return
	}
	ui.Box(c.Key("apply-bar")).Shrink(0).FillWidth().MaxWidth(pageWidth+20+z.PagePad).Padding(8, z.PagePad, 16, 20).Children(func() {
		env.Card(c).Row().Gap(8).AlignItems(ui.Center).Padding(10, 12, 10, 20).Children(func() {
			note().Grow(1).Shrink(1).MinWidth(0)
			buttons()
		})
	})
}

// show sets the text shown while the field is not being edited.
func (f *field) show(current string) {
	if !f.editing {
		f.text = current
	}
}

// commit reports that the input was submitted or lost the focus after an
// edit; the caller then reads f.text.
func (f *field) commit(in ui.Element) bool {
	if in.Focused() {
		f.editing = true
	}
	if in.Submitted() || (f.editing && in.FocusLeft()) {
		f.editing = false
		return true
	}
	return false
}

// take is commit for a button that leaves the focus in the input
// (env.DialogButton on a phone or tablet): it reports an edit that the input
// has not committed.
func (f *field) take() bool {
	was := f.editing
	f.editing = false
	return was
}

// revealLabel names the button that shows a file in the system's file
// manager: 访达 on macOS, 资源管理器 on Windows, 文件管理器 elsewhere.
func revealLabel(e *env.Env) string { return revealLabelFor(e.Mac, runtime.GOOS) }

func revealLabelFor(mac bool, goos string) string {
	switch {
	case mac:
		return i18n.T("在访达中显示")
	case goos == "windows":
		return i18n.T("在资源管理器中显示")
	}
	return i18n.T("在文件管理器中显示")
}

func mapName(value string, values, names []string) string {
	for i, v := range values {
		if v == value {
			return names[i]
		}
	}
	return names[0]
}

func mapValue(name string, names, values []string) string {
	for i, n := range names {
		if n == name {
			return values[i]
		}
	}
	return values[0]
}

// lines splits a textarea into trimmed, non-empty lines (nil when none).
func lines(text string) []string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

func joinLines(xs []string) string { return strings.Join(xs, "\n") }

// yaml is the editor language for override texts.
var yaml = env.YAMLLanguage()

// Topics are the service topics this page's view reads; the shell
// rebuilds it only for these (and its own).
func (p *Page) Topics() []app.Topic {
	return []app.Topic{app.TopicStatus, app.TopicSettings, app.TopicSubs, app.TopicCoreDownload, app.TopicCores, app.TopicNet, app.TopicPerms}
}

// sectionBanner is a banner among the rows of a Kit.Section: set in from
// the card's edge. It is built whether shown or not, with a key of its own
// (env.BannerSlot).
func (p *Page) sectionBanner(c *ui.Context, show bool, kind, msg string, actions func()) {
	env.BannerSlot(c, show, env.BannerPlace{Top: 10, Side: 12, Bottom: 10}, kind, msg, actions)
}

// stackedRow is a settings row whose control (a URL input, say) takes the
// row's whole width under the label and description: beside them, a
// fixed-width input squeezed the description into a narrow column of
// many lines and still cut the URL off.
func stackedRow(c *ui.Context, _ *ui.Theme, label, desc string, control func()) {
	k := env.Tokens(c)
	col := ui.Column(c).Gap(8).Padding(12, 16, 14, 20)
	if env.Reveal(col, label) { // a jump from the search
		col.Background(k.AccentSoft)
	}
	col.Children(func() {
		ui.Column(c).Gap(2).Children(func() {
			env.Text(c, env.TextBodyStrong, label)
			if desc != "" {
				env.Text(c, env.TextCaption, desc).TextColor(k.Muted)
			}
		})
		control()
	})
}
