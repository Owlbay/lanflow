// Package settings is the 设置 page (docs/design.md §5.8): seven tabs — 常规,
// 代理, DNS, 嗅探, 覆写, 内核, 高级. 常规/代理/内核 apply at once through
// UpdateSettings; DNS, 嗅探 and 高级 collect edits and apply them with the
// sticky 应用 bar; 覆写 edits YAML overrides (§6.9) and shows the runtime
// config (§6.10).
package settings

import (
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// appVersion is shown in 关于.
const appVersion = "0.1.39"

const (
	tabGeneral = iota
	tabProxy
	tabTUN
	tabDNS
	tabSniffer
	tabOverride
	tabKernel
	tabAdvanced
	tabSync
	tabAgent
)

var (
	tabNames = []string{"常规", "代理|设置", "TUN", "DNS", "嗅探", "覆写", "内核", "高级", "同步", "Agent"}
	tabKeys  = []string{"general", "proxy", "tun", "dns", "sniffer", "override", "kernel", "advanced", "sync", "agent"}
)

// Page holds page-local UI state.
type Page struct {
	e   *env.Env
	tab int
	// sub is the page pushed inside the section on a phone (phone.go).
	sub *phoneSub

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
	// Android 分应用代理状态 (phone_android_ui.go)
	androidApps androidAppsUI

	// 反馈问题 / 反馈上报 of 关于 (feedback.go)
	fbk feedbackUI

	// 应用更新 (update.go)
	upd              Updater
	relaunch         func()
	relaunchElevated func()
	showNotes        func() // 查看更新内容: the shell's update notes dialog (SetShowUpdateNotes)
	onUpToDate       func() // a check found no newer version (SetOnUpToDate); read under mu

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
}

// dialogText is a dialog editing one multi-line text.
type dialogText struct {
	open    bool
	text    string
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
	return p
}

// SetRelaunchElevated sets the callback that restarts Lanflow with
// administrator privileges on Windows.
func (p *Page) SetRelaunchElevated(fn func()) { p.relaunchElevated = fn }

// View draws the whole content area including the header.
func (p *Page) View(c *ui.Context) {
	e, t := p.e, c.Theme()
	p.flushToast()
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

	ui.Column(c).Fill().Children(func() {
		// On a phone 更多 lists the sections and pushes one, whose name
		// the shell's top bar shows: no tabs here.
		if !e.Phone {
			e.Kit.Header(c, i18n.T("设置"), "", func() {
				tabs := p.tabsShown()
				names := make([]string, len(tabs))
				for i, tab := range tabs {
					names[i] = i18n.T(tabNames[tab])
				}
				sel := slices.Index(tabs, p.tab)
				if ui.Segmented(c.Key("tabs"), &sel, names...).Label(i18n.T("设置分栏")).Changed() {
					p.requestTab(tabs[sel])
				}
			})
		}
		if env.PhoneUI && e.Phone && p.sub != nil {
			p.phoneSubView(c)
			return
		}
		body := ui.Scroll(c.Key(tabKeys[p.tab])).Grow(1).Padding(4, 24, 24).Gap(24)
		if e.Phone {
			body.Padding(16, 16, 24).Gap(24)
			if env.Material() {
				body.Padding(12, 16, 24).Gap(16)
			}
		}
		body.Children(func() {
			switch p.tab {
			case tabGeneral:
				p.general(c, t, s)
			case tabProxy:
				p.proxy(c, t, s, st)
			case tabTUN:
				p.tunTab(c, t, s, st)
			case tabDNS:
				p.dnsTab(c, t, s)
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
			case tabAgent:
				p.agentSection(c, s)
			}
		})
		switch p.tab {
		case tabDNS:
			if p.dnsDirty() {
				p.applyBar(c, t, p.discardDNS, p.applyDNS)
			}
		case tabSniffer:
			if p.snfDirty() {
				p.applyBar(c, t, p.discardSniffer, p.applySniffer)
			}
		case tabAdvanced:
			if p.advDirty() {
				p.applyBar(c, t, p.discardAdvanced, p.applyAdvanced)
			}
		}
	})
	p.bypassDialog(c, t, s)
	p.atrustDialog(c, t, s)
	p.tailscaleDialog(c, t, s)
	p.tailscaleBuiltinDialog(c, t, s, st)
	p.hostsDialog(c, t)
	p.overrideEditor(c, t)
	p.runtimeDialog(c, t)
	p.overrideListDialogs(c, t)
	p.sectionDialogs(c, t, s)
}

// sectionDialogs draws the dialogs of the section shown. A phone pushes a
// page in the place of each, but draws one that was open as a tablet's window
// was narrowed; drawn here in every layout, it keeps its focus and what was
// typed in it.
func (p *Page) sectionDialogs(c *ui.Context, t *ui.Theme, s model.Settings) {
	switch p.tab {
	case tabGeneral:
		p.exportDialog(c, t)
		p.feedbackConfigDialog(c, t, s, p.e.API.FeedbackInfo())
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
	if p.openEntry(a) { // "tab#label", from the global search (search.go)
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
func (p *Page) requestTab(tab int) {
	if tab == p.tab || !slices.Contains(p.tabsShown(), tab) {
		return
	}
	dirty := (p.tab == tabDNS && p.dnsDirty()) || (p.tab == tabSniffer && p.snfDirty()) || (p.tab == tabAdvanced && p.advDirty())
	if !dirty {
		p.tab = tab
		return
	}
	from := p.tab
	p.e.Confirm(i18n.T("放弃未应用的更改？"), i18n.Tf("你在「%s」中的修改还没有应用，切换分栏将丢弃这些修改。", i18n.T(tabNames[from])), i18n.T("放弃"), true, func() {
		switch from {
		case tabDNS:
			p.discardDNS()
		case tabSniffer:
			p.discardSniffer()
		case tabAdvanced:
			p.discardAdvanced()
		}
		p.tab = tab
	})
}

// Tab returns the current tab's key (for tests).
func (p *Page) Tab() string { return tabKeys[p.tab] }

// TabTitle is the name of the section shown, translated: the phone's top
// bar shows it (docs/phone-ui.md).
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
}

// save applies s at once. The error is toasted unless onErr takes it;
// onErr runs on the UI thread.
func (p *Page) save(s model.Settings, ok string, onErr func(error)) {
	p.saveThen(s, func(err error) {
		switch {
		case err == nil:
			if ok != "" {
				p.e.Toast(ok, false)
			}
		case onErr != nil:
			onErr(err)
		default:
			p.e.Toast(err.Error(), true)
		}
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
	p.saveQ = append(p.saveQ, saveReq{s: cp, base: base, done: done})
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
		if done != nil {
			done(err)
		}
		p.pumpSaves()
	})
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

func (p *Page) switchRow(c *ui.Context, label, desc string, on bool, set func(bool)) {
	if p.e.Phone && env.Material() {
		v := on
		if env.MaterialSwitchRow(c, label, label, desc, &v, p.saving) {
			set(v)
		}
		return
	}
	p.e.Kit.Row(c, label, desc, func() {
		v := on
		if ui.Switch(c.Key(label), &v).Label(label).Disabled(p.saving).Changed() {
			set(v)
		}
	})
}

func (p *Page) boundSwitchRow(c *ui.Context, key, label, desc string, on *bool, disabled bool) bool {
	if p.e.Phone && env.Material() {
		return env.MaterialSwitchRow(c, key, label, desc, on, disabled)
	}
	changed := false
	p.e.Kit.Row(c, label, desc, func() {
		changed = ui.Switch(c.Key(key), on).Label(label).Disabled(disabled).Changed()
	})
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
	p.e.Kit.Row(c, label, desc, func() {
		v := value
		if ui.Select(c.Key(label), &v, options).Label(label).Changed() {
			set(v)
		}
	})
}

func (p *Page) applyBar(c *ui.Context, t *ui.Theme, discard, apply func()) {
	if env.PhoneUI && p.e.Phone { // a phone's bar: the note, then 应用 and 放弃 as rows
		if env.Material() {
			ui.Column(c).Gap(10).Padding(12, 16).Background(t.Surface).BorderWidth(1, 0, 0, 0).BorderColor(t.Border).Shrink(0).Children(func() {
				ui.Text(c, i18n.T("有未应用的更改。应用时会重新生成配置、校验，并让内核重新加载。")).FontSize(12).TextColor(t.TextMuted)
				ui.Row(c).FillWidth().Gap(10).Children(func() {
					ui.Box(c).Shrink(0).Children(func() {
						if env.MaterialTonalButton(c, i18n.T("放弃"), true, p.applying).MinWidth(88).Clicked() {
							discard()
						}
					})
					ui.Box(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
						label := i18n.T("应用")
						if p.applying {
							label = i18n.T("应用中…")
						}
						if env.MaterialPrimaryButton(c, label, p.applying).Clicked() {
							apply()
						}
					})
				})
			})
			return
		}
		ui.Column(c).Gap(6).Padding(10, env.PhoneGap).Background(t.Background).BorderWidth(0.5, 0, 0, 0).BorderColor(t.Border).Shrink(0).Children(func() {
			ui.Text(c, i18n.T("有未应用的更改。应用时会重新生成配置、校验，并让内核重新加载。")).FontSize(12).TextColor(t.TextMuted)
			phoneGroup(c, func() {
				label := i18n.T("应用")
				if p.applying {
					label = i18n.T("应用中…")
				}
				if env.ActionRow(c, label, false, p.applying).Clicked() {
					apply()
				}
				if env.ActionRow(c, i18n.T("放弃"), true, p.applying).Clicked() {
					discard()
				}
			})
		})
		return
	}
	ui.Row(c).Gap(10).Padding(10, 24).Background(t.Surface).BorderWidth(1, 0, 0, 0).BorderColor(t.Border).Children(func() {
		ui.Text(c, i18n.T("有未应用的更改。应用时会重新生成配置、校验，并让内核重新加载。")).FontSize(12).Grow(1)
		ui.Button(c, i18n.T("放弃")).Disabled(p.applying).OnClick(discard)
		label := i18n.T("应用")
		if p.applying {
			label = i18n.T("应用中…")
		}
		ui.PrimaryButton(c, label).Disabled(p.applying).OnClick(apply)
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
	return []app.Topic{app.TopicStatus, app.TopicSettings, app.TopicSubs, app.TopicCoreDownload, app.TopicCores, app.TopicNet}
}

// sectionBanner is a banner among the rows of a Kit.Section: set in from
// the section's edge as the rows' content is, so that its own border does
// not run along the section's.
func (p *Page) sectionBanner(c *ui.Context, kind, msg string, actions func()) {
	ui.Box(c).Padding(8, 12).Children(func() { p.e.Kit.Banner(c, kind, msg, actions) })
}

// stackedRow is a settings row whose control (a URL input, say) takes the
// row's whole width under the label and description: beside them, a
// fixed-width input squeezed the description into a narrow column of
// many lines and still cut the URL off.
func stackedRow(c *ui.Context, t *ui.Theme, label, desc string, control func()) {
	col := ui.Column(c).Gap(6).Padding(8, 12)
	if env.Reveal(col, label) { // a jump from the global search
		col.Background(t.Accent.Alpha(0.12))
	}
	col.Children(func() {
		ui.Column(c).Gap(2).Children(func() {
			ui.Text(c, label).FontSize(13)
			if desc != "" {
				ui.Text(c, desc).FontSize(11).TextColor(t.TextMuted)
			}
		})
		control()
	})
}
