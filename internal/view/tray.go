package view

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/procicon"
	"lanflow/internal/view/settings"
	"lanflow/internal/view/trayart"
)

type retainedMenu struct {
	menu *mygo.Menu
	at   time.Time
}

const (
	// trayMenuRetain and trayMenuRetainCap keep recently replaced tray menus
	// alive so MyGo's weak.Pointer menu table never drops items of a native
	// popup menu that is still open or awaiting dispatch.
	trayMenuRetain    = 30 * time.Second
	trayMenuRetainCap = 32
)

// tray is the menu bar / notification area icon and its menu. It acts
// through its host: the window's shell in the single process, the
// service process's Background otherwise (host.go).
type tray struct {
	h             host
	t             *mygo.Tray
	mu            sync.Mutex
	menu          *mygo.Menu
	pinnedMenu    *mygo.Menu
	panel         *mygo.Window
	panelUI       *trayPanel
	retained      []retainedMenu
	sig           string
	look          trayart.Look                     // what the icon shows
	drawn         string                           // look.key() + ink of the icon set last
	node          string                           // the main group's current node, for the title
	title         string                           // text beside the icon (macOS), as last set
	rest          string                           // that text but for a flash
	flash         string                           // what Flash has there for a moment, "" for nothing
	flashes       int                              // how often it did
	setText       func(string)                     // sets that text, nil without an icon
	say           func(sysNote)                    // has the system tell something, nil for nobody
	later         func(time.Duration, func())      // time.AfterFunc, replaced in tests
	tip           string                           // notification area tooltip (Windows)
	tipAt         time.Time                        // last live speed tooltip update
	icons         map[groupIconKey]*mygo.MenuIcon  // group icons (traycmd.go)
	statusIcons   map[statusIconKey]*mygo.MenuIcon // colored status indicator dots
	colors        func() *env.TokenSet             // the menu's; replaced in tests (menuTokens)
	panelIcons    map[string]ui.ImageSource        // cached flyout group icons across toggles
	panelIconFail map[string]bool                  // flyout group icons that failed to decode
	panelIconInk  map[string][2]procicon.Ink       // what they are painted in, light and dark
	work          *trayWork                        // what the panel has under way, UI thread only
	ranSub        string                           // the subscription the core last ran with; "" for none seen

	// The node delays the menu shows: a change of them alone rebuilds the
	// menu at most every trayDelayGap (refresh).
	delaySig   string
	delayAt    time.Time   // when the menu was last built
	delayTimer *time.Timer // the rebuild waiting for the gap to pass
	closed     bool
}

// The menu's icons are cached by the colors they are drawn in too.
type (
	groupIconKey struct {
		ref string
		k   *env.TokenSet
	}
	statusIconKey struct {
		state model.CoreState
		k     *env.TokenSet
	}
)

// retainMenuLocked records old in tr.retained and prunes expired or excess
// entries so evicted menus can be garbage collected. tr.mu must be held.
func (tr *tray) retainMenuLocked(old *mygo.Menu, now time.Time) {
	if old == nil {
		return
	}
	kept := make([]retainedMenu, 0, min(len(tr.retained)+1, trayMenuRetainCap))
	for _, e := range tr.retained {
		if now.Sub(e.at) <= trayMenuRetain {
			kept = append(kept, e)
		}
	}
	kept = append(kept, retainedMenu{menu: old, at: now})
	if len(kept) > trayMenuRetainCap {
		trimmed := make([]retainedMenu, trayMenuRetainCap)
		copy(trimmed, kept[len(kept)-trayMenuRetainCap:])
		kept = trimmed
	}
	tr.retained = kept
}

// trayDelayGap is the least time between two rebuilds of the menu that
// only node delays ask for. A delay test of a group reports its nodes one
// by one: each report used to rebuild the whole menu (hundreds of items)
// and install it on the main thread, which the reporting goroutine waits
// for.
const trayDelayGap = 2 * time.Second

// delayRebuildWait is how long a rebuild for changed delays still has to
// wait at now when the menu was last built at built; 0 = rebuild now.
func delayRebuildWait(built, now time.Time) time.Duration {
	if wait := trayDelayGap - now.Sub(built); wait > 0 && wait <= trayDelayGap {
		return wait
	}
	return 0
}

// StartTray creates the tray icon; call it once the app is ready.
func (s *Shell) StartTray() error {
	tr, err := startTray(s)
	if err != nil {
		return err
	}
	tr.say = s.sys.direct
	s.tray = tr
	settings.SetMenuBarDark(tr.barDark)
	return nil
}

func startTray(h host) (*tray, error) {
	tr := &tray{h: h, later: func(d time.Duration, fn func()) { time.AfterFunc(d, fn) }}
	t, err := mygo.NewTray(mygo.TrayOptions{ID: "lanflow", ToolTip: "Lanflow"})
	if err != nil {
		return nil, err
	}
	tr.t, tr.setText = t, t.SetTitle
	t.OnAppearanceChange(func() {
		tr.mu.Lock()
		tr.icons = nil
		tr.statusIcons = nil
		tr.mu.Unlock()
		tr.drawIcon(true)
		tr.refresh(true)
		tr.invalidatePanel()
	})
	switch runtime.GOOS {
	case "linux":
		// AppIndicator only shows menus; a menu item opens the panel.
		t.OnClick(func() { h.showWindow("") })
	case "windows":
		// Left click opens the main window; right click toggles the tray panel.
		t.OnClick(func() { h.showWindow("") })
		t.OnRightClick(func() { tr.togglePanel() })
	default:
		// macOS: click toggles the tray popover panel; right click pops up the native menu.
		t.OnClick(func() { tr.togglePanel() })
		t.OnRightClick(func() { tr.popUpContextMenu() })
	}
	tr.refresh(true)
	return tr, nil
}

// barDark reports whether the bar the icon is on is dark; known is false
// without a tray.
func (tr *tray) barDark() (dark, known bool) {
	if tr == nil || tr.t == nil {
		return false, false
	}
	return tr.t.Dark(), true
}

// menuTokens are the colors for the native menu as it looks now.
func (tr *tray) menuTokens() *env.TokenSet {
	switch {
	case tr.colors != nil:
		return tr.colors()
	case tr.t == nil:
		return env.TokensFor(false, false)
	}
	return env.TokensFor(menuDark(runtime.GOOS, tr.t.Dark(), mygo.Theme.IsDark()), mygo.Theme.Preferences().HighContrast)
}

// menuDark reports whether the native menu is dark: on macOS it has the
// app's appearance, which the menu bar does not follow; on Linux the panel
// draws it, in the desktop's.
func menuDark(goos string, barDark, appDark bool) bool {
	if goos == "darwin" {
		return appDark
	}
	return barDark
}

// gnomeTopBar reports whether desktop, XDG_CURRENT_DESKTOP, is GNOME's own
// shell, whose top bar is dark in the light appearance too. GNOME Classic's is
// not.
func gnomeTopBar(desktop string) bool {
	gnome := false
	for _, name := range strings.Split(desktop, ":") {
		switch strings.TrimSpace(name) {
		case "GNOME":
			gnome = true
		case "GNOME-Classic":
			return false
		}
	}
	return gnome
}

// iconInk is what the icon is drawn in on a bar the system calls barDark.
func iconInk(goos, desktop string, barDark bool) trayart.Ink {
	return trayart.Ink{Windows: goos == "windows", Dark: barDark || goos == "linux" && gnomeTopBar(desktop)}
}

func (tr *tray) popUpContextMenu() {
	if tr.t == nil {
		return
	}
	tr.closePanel()
	if runtime.GOOS == "darwin" {
		tr.refreshMenu(false)
	}
	tr.mu.Lock()
	menu := tr.menu
	tr.pinnedMenu = menu
	tr.mu.Unlock()
	if menu == nil {
		return
	}
	tr.t.SetMenu(menu)
	defer tr.t.SetMenu(nil)
	tr.t.PopUpMenu()
}

func (tr *tray) destroy() {
	tr.mu.Lock()
	tr.closed = true
	p := tr.panel
	tr.panel = nil
	tr.panelUI = nil
	tr.pinnedMenu = nil
	tr.retained = nil
	if tr.delayTimer != nil {
		tr.delayTimer.Stop()
		tr.delayTimer = nil
	}
	tr.mu.Unlock()
	if p != nil {
		p.Close()
	}
	if tr.t != nil {
		tr.t.Destroy()
	}
}

// changed is called from the API's OnChange, any goroutine.
func (tr *tray) changed(t app.Topic) {
	switch t {
	case app.TopicTraffic:
		// Every second: only the speed beside the icon, the status line,
		// tooltip and the graph can have changed.
		st := tr.h.hostAPI().Status()
		tr.setTitle(st)
		if tr.h.mac() {
			tr.updateGraph()
		}
		tr.mu.Lock()
		menu := tr.menu
		capOn := tr.look.Capture
		tr.mu.Unlock()
		if menu != nil {
			if it := menu.ItemByID("status"); it != nil {
				it.SetLabel(statusMenuLabel(st))
			}
		}
		if runtime.GOOS == "windows" {
			tr.setToolTip(st, capOn, false)
		}
		tr.invalidatePanel()
	case app.TopicCapture:
		capOn := tr.h.hostAPI().CaptureStatus().Enabled
		tr.mu.Lock()
		changed := capOn != tr.look.Capture || (tr.menu == nil && runtime.GOOS != "windows" && runtime.GOOS != "darwin")
		tr.mu.Unlock()
		if changed {
			tr.refresh(false)
		}
		tr.invalidatePanel()
	case app.TopicStatus, app.TopicProxies, app.TopicSubs, app.TopicSettings,
		app.TopicPerms: // the menu's TUN goes by it (env.HelperAsked)
		tr.refresh(false)
		tr.invalidatePanel()
	case app.TopicCoreDownload: // the panel alone shows it
		tr.invalidatePanel()
	}
}

// refresh rebuilds the menu when what it shows changed, and updates the
// status line otherwise.
func (tr *tray) refresh(force bool) {
	api := tr.h.hostAPI()
	st := api.Status()
	px := api.Proxies()
	subs := api.Subscriptions()
	acc := api.Settings().GlobalShortcut
	capOn := api.CaptureStatus().Enabled
	g, ok := mainGroup(px, st)
	asks := len(tr.h.extraItems()) > 0
	tr.mu.Lock()
	tr.look.Ask = asks
	if st.Core == model.CoreRunning {
		tr.ranSub = st.CurrentSubscription
	}
	tr.look.State, tr.look.TUN, tr.look.Capture = trayart.StateOf(st), st.Core == model.CoreRunning && st.TUN, capOn
	if ok {
		tr.node = g.Now
	} else {
		tr.node = ""
	}
	tr.mu.Unlock()
	tr.updateGraph() // draws the icon
	tr.setTitle(st)
	if runtime.GOOS == "windows" && tr.t != nil {
		// On Windows, left-click opens the main window and right-click shows
		// trayPanel; the native mygo.Menu is never attached or displayed.
		tr.setToolTip(st, capOn, force)
		return
	}
	if runtime.GOOS == "darwin" && tr.t != nil {
		// On macOS, the native menu is only shown on right-click (popUpContextMenu);
		// build it lazily there instead of rebuilding 500+ NSMenuItems in background.
		return
	}
	tr.refreshMenuWith(force, st, px, subs, acc, capOn)
}

// ranWith reports whether the core, as far as is known, last ran with the
// subscription id: a stopped core's groups are still those it had.
func (tr *tray) ranWith(id string) bool {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	return tr.ranSub == "" || tr.ranSub == id
}

func (tr *tray) refreshMenu(force bool) {
	api := tr.h.hostAPI()
	tr.refreshMenuWith(force, api.Status(), api.Proxies(), api.Subscriptions(), api.Settings().GlobalShortcut, api.CaptureStatus().Enabled)
}

func (tr *tray) refreshMenuWith(force bool, st model.Status, px model.ProxySnapshot, subs []model.Subscription, acc string, capOn bool) {
	g, ok := mainGroup(px, st)
	extra := tr.h.extraItems()
	k := tr.menuTokens()
	var sig strings.Builder
	// The menu's appearance is part of it: macOS builds the menu as it opens,
	// and nothing says when the app's appearance changed.
	fmt.Fprintf(&sig, "%p|", k)
	fmt.Fprintf(&sig, "%s|%v|%v|%s|%s|%s|%s|%s|%v|%d|", st.Core, st.SystemProxy, st.TUN, st.TUNChanging, st.Mode, st.CurrentSubscription, acc, i18n.Lang(), capOn, len(extra))
	fmt.Fprintf(&sig, "%v|", env.HelperAsked(tr.h.hostAPI()))
	// What only decides an item: 打开抓包…, and whether a start can be given up.
	fmt.Fprintf(&sig, "%v|%v|", tr.h.hostAPI().Settings().CaptureEnabled, env.CanCancelStart(st, tr.h.hostAPI().CoreDownload()))
	for _, it := range extra {
		sig.WriteString(it.ID + "=" + it.Label + ";") // its click is of that request
	}
	// The delays beside the node names are kept out of the signature:
	// they change one node at a time while a group is tested.
	groups := visibleTrayGroups(px, st)
	var delays strings.Builder
	for _, gr := range groups {
		fmt.Fprintf(&sig, "%s=%s;%s;%v;%s;", gr.Name, gr.Now, gr.Fixed, tr.menuIcon(gr.Icon, k) != nil, gr.Type)
		for _, n := range gr.All {
			sig.WriteString(n + ",")
			fmt.Fprintf(&delays, "%d,", px.Proxies[n].Delay)
		}
	}
	for _, s := range subs {
		fmt.Fprintf(&sig, "%s=%s,", s.ID, s.Name)
	}
	now := time.Now()
	tr.mu.Lock()
	rebuild := force || sig.String() != tr.sig || tr.menu == nil
	if !rebuild && delays.String() != tr.delaySig && !tr.closed {
		if wait := delayRebuildWait(tr.delayAt, now); wait == 0 {
			rebuild = true
		} else if tr.delayTimer == nil {
			// Reads the delays as they are then; the ones in between
			// were never shown.
			tr.delayTimer = time.AfterFunc(wait, func() {
				tr.mu.Lock()
				tr.delayTimer = nil
				closed := tr.closed
				tr.mu.Unlock()
				if !closed {
					tr.refresh(false)
				}
			})
		}
	}
	if rebuild {
		tr.sig, tr.delaySig, tr.delayAt = sig.String(), delays.String(), now
	}
	menu := tr.menu
	tr.mu.Unlock()
	if rebuild {
		menu = tr.build(st, px, subs, g, ok, acc, extra)
		tr.mu.Lock()
		tr.retainMenuLocked(tr.menu, now)
		tr.menu = menu
		tr.mu.Unlock()
		if tr.t != nil && runtime.GOOS == "linux" {
			tr.t.SetMenu(menu)
		}
		tr.setToolTip(st, capOn, true)
	} else if it := menu.ItemByID("status"); it != nil {
		it.SetLabel(statusMenuLabel(st))
		if runtime.GOOS == "windows" {
			tr.setToolTip(st, capOn, true)
		}
	}
}

func (tr *tray) setToolTip(st model.Status, capOn, force bool) {
	if tr.t == nil {
		return
	}
	var tip string
	if runtime.GOOS == "windows" {
		tip = winToolTip(st, capOn)
	} else {
		tip = "Lanflow"
		if capOn {
			tip += " · " + i18n.T("HTTPS 解密中")
		}
	}
	now := time.Now()
	tr.mu.Lock()
	same := tip == tr.tip
	throttled := !force && now.Sub(tr.tipAt) < trayDelayGap
	if !same && !throttled {
		tr.tip = tip
		tr.tipAt = now
	}
	tr.mu.Unlock()
	if !same && !throttled {
		tr.t.SetToolTip(tip)
	}
}

func winToolTip(st model.Status, capOn bool) string {
	tip := "Lanflow" + " · " + statusLine(st)
	if capOn {
		tip += " · " + i18n.T("HTTPS 解密中")
	}
	return trimUTF16(tip, 127)
}

func trimUTF16(s string, maxUnits int) string {
	units := 0
	for i, r := range s {
		n := utf16.RuneLen(r)
		if n < 0 {
			n = 1
		}
		if units+n > maxUnits {
			return s[:i]
		}
		units += n
	}
	return s
}

// mainGroup returns the group the tray's node submenu lists: GLOBAL in
// global mode, else the main group.
func mainGroup(px model.ProxySnapshot, st model.Status) (model.ProxyGroup, bool) {
	name := px.MainGroup
	if st.Mode == model.ModeGlobal {
		name = "GLOBAL"
	}
	for _, g := range px.Groups {
		if g.Name == name {
			return g, true
		}
	}
	for _, g := range px.Groups {
		if g.Type == model.GroupSelect && !g.Hidden {
			return g, true
		}
	}
	return model.ProxyGroup{}, false
}

func statusLine(st model.Status) string {
	switch st.Core {
	case model.CoreRunning:
		return i18n.Tf("● 运行中 · ↓ %s", env.FmtSpeed(st.Down))
	case model.CoreStarting:
		return i18n.T("◌ 启动中…")
	case model.CoreError:
		return i18n.T("● 内核异常")
	case model.CoreMissing:
		return i18n.T("● 未找到内核")
	default:
		return i18n.T("○ 未启动")
	}
}

func statusMenuLabel(st model.Status) string {
	switch st.Core {
	case model.CoreRunning:
		return i18n.Tf("运行中 · ↓ %s", env.FmtSpeed(st.Down))
	case model.CoreStarting:
		return i18n.T("启动中…")
	case model.CoreError:
		return i18n.T("内核异常")
	case model.CoreMissing:
		return i18n.T("未找到内核")
	default:
		return i18n.T("未启动")
	}
}

func (tr *tray) statusIcon(state model.CoreState, k *env.TokenSet) *mygo.MenuIcon {
	key := statusIconKey{state, k}
	tr.mu.Lock()
	ic := tr.statusIcons[key]
	tr.mu.Unlock()
	if ic != nil {
		return ic
	}
	built, err := mygo.NewMenuIcon(trayart.StatusDotPNG(state, k), false)
	if err != nil {
		return nil
	}
	tr.mu.Lock()
	if tr.statusIcons == nil {
		tr.statusIcons = make(map[statusIconKey]*mygo.MenuIcon, 5)
	}
	if existing := tr.statusIcons[key]; existing != nil {
		ic = existing
	} else {
		tr.statusIcons[key] = built
		ic = built
	}
	tr.mu.Unlock()
	return ic
}

// build makes the menu template (docs/design.md §7). acc is the global
// shortcut of the settings, shown beside 系统代理 ("" = none).
func (tr *tray) build(st model.Status, px model.ProxySnapshot, subs []model.Subscription, g model.ProxyGroup, hasGroup bool, acc string, extra []*mygo.MenuItem) *mygo.Menu {
	h := tr.h
	api := h.hostAPI()
	k := tr.menuTokens()
	run := st.Core == model.CoreRunning
	busy := st.Core == model.CoreStarting || st.Core == model.CoreMissing
	items := []*mygo.MenuItem{
		{ID: "status", Label: statusMenuLabel(st), Icon: tr.statusIcon(st.Core, k), Click: func(*mygo.MenuItem, *mygo.Window) { h.showWindow("") }},
	}
	if runtime.GOOS == "linux" {
		items = append(items, &mygo.MenuItem{ID: "panel", Label: i18n.T("打开快捷面板…"), Click: func(*mygo.MenuItem, *mygo.Window) { tr.togglePanel() }})
	}
	items = append(items, mygo.Separator())
	if len(extra) > 0 {
		items = append(items, extra...)
		items = append(items, mygo.Separator())
	}
	items = append(items, []*mygo.MenuItem{
		{ID: "core", Label: i18n.T("内核"), Type: mygo.MenuItemCheckbox, Checked: run || st.Core == model.CoreStarting,
			Disabled: st.Core == model.CoreMissing || st.Core == model.CoreStarting && !env.CanCancelStart(st, api.CoreDownload()),
			Click: func(it *mygo.MenuItem, _ *mygo.Window) {
				switch {
				case wanted(it):
					h.runJob(i18n.T("内核没有启动"), startsCore(api, func() error { return askInWindow(api.StartCore(), h.startWindow, OpenConnect) }), i18n.T("内核已启动"))
				case api.Status().Core == model.CoreStarting:
					// At once, not by runJob, which may first wait for a
					// deletion to be carried out (the panel's cancelStart).
					go func() {
						if err := api.CancelStart(); err != nil {
							h.failed(env.Failure(i18n.T("启动没有取消"), err))
						}
					}()
				default:
					h.runJob(stopFailed(), api.StopCore, i18n.T("内核已停止"))
				}
			}},
		{ID: "sysproxy", Label: i18n.T("系统代理"), Type: mygo.MenuItemCheckbox, Checked: run && st.SystemProxy, Disabled: busy, Accelerator: acc,
			Click: func(it *mygo.MenuItem, _ *mygo.Window) {
				runSystemProxy(h, wanted(it))
			}},
		{ID: "tun", Label: i18n.T("TUN 模式"), Type: mygo.MenuItemCheckbox, Checked: st.TUN, Disabled: busy || st.TUNChanging != "" || env.HelperAsked(api),
			Click: func(it *mygo.MenuItem, _ *mygo.Window) {
				h.setTUN(wanted(it))
			}},
		{Label: i18n.T("模式"), Submenu: tr.modeItems(st)},
	}...)
	// HTTPS 解密 only while decrypting; else, with 抓包 enabled, the way to it.
	if api.CaptureStatus().Enabled {
		items = append(items, tr.captureItem())
	} else if api.Settings().CaptureEnabled {
		// Turning it on asks in the window, never from the menu alone.
		items = append(items, &mygo.MenuItem{ID: "open-capture", Label: i18n.T("打开抓包…"),
			Click: func(*mygo.MenuItem, *mygo.Window) { h.showWindow(OpenCapture) }})
	}
	if hasGroup {
		items = append(items,
			&mygo.MenuItem{Label: env.Shown(trayGroupLabel(g)), Disabled: !run, Icon: tr.menuIcon(g.Icon, k), Submenu: tr.nodeItems(g, px, k)},
			&mygo.MenuItem{Label: i18n.T("测试当前组延迟"), Disabled: !run, Click: func(*mygo.MenuItem, *mygo.Window) {
				name := g.Name
				h.runJob(testFailed(name), func() error { return api.TestGroupDelay(name) }, i18n.Tf("「%s」测速完成", name))
			}},
		)
	}
	if groups := visibleTrayGroups(px, st); len(groups) > 1 {
		items = append(items, &mygo.MenuItem{
			Label:    i18n.T("全部代理组"),
			Disabled: !run,
			Submenu:  tr.groupItems(groups, px, k),
		})
	}
	curSub := i18n.T("无")
	for _, sub := range subs {
		if sub.Current {
			curSub = sub.Name
		}
	}
	openAccel, quitAccel := "CmdOrCtrl+O", "CmdOrCtrl+Q"
	if runtime.GOOS != "darwin" { // a tray menu there takes no keys
		openAccel, quitAccel = "", ""
	}
	items = append(items,
		&mygo.MenuItem{Label: env.Shown(i18n.Tf("订阅：%s", curSub)), Disabled: len(subs) == 0, Submenu: tr.subItems(subs)},
		mygo.Separator(),
		&mygo.MenuItem{Label: i18n.T("复制终端代理命令"), Submenu: tr.commandItems(st.MixedPort)},
		&mygo.MenuItem{Label: i18n.T("打开 Lanflow"), Accelerator: openAccel, Click: func(*mygo.MenuItem, *mygo.Window) { h.showWindow("") }},
		&mygo.MenuItem{ID: "feedback", Label: i18n.T("反馈问题…"), Click: func(*mygo.MenuItem, *mygo.Window) { h.showWindow(OpenFeedback) }},
		mygo.Separator(),
		&mygo.MenuItem{Label: i18n.T("退出 Lanflow"), Accelerator: quitAccel, Click: func(*mygo.MenuItem, *mygo.Window) { h.quit() }},
	)
	return mygo.NewMenu(items)
}

// captureItem is 「HTTPS 解密」, in the menu while decrypting: unchecking turns
// decryption off at once.
func (tr *tray) captureItem() *mygo.MenuItem {
	h := tr.h
	api := h.hostAPI()
	return &mygo.MenuItem{ID: "capture", Label: i18n.T("HTTPS 解密"), Type: mygo.MenuItemCheckbox, Checked: true,
		Click: func(it *mygo.MenuItem, _ *mygo.Window) {
			wanted(it) // puts the check back until it is off
			h.runJob(captureOffFailed(), endCapture(api, h.startWindow), i18n.T("已关闭解密"))
		}}
}

// wanted is what the click on the checkbox it asks for. The click has turned the
// check over already: it is put back to what is so, for the user may cancel, or
// it fails, and nothing would build the menu anew then.
func wanted(it *mygo.MenuItem) bool {
	on := it.IsChecked()
	it.SetChecked(!on)
	return on
}

// commandItems is the 复制终端代理命令 submenu: one entry per shell family.
func (tr *tray) commandItems(port int) []*mygo.MenuItem {
	h := tr.h
	var out []*mygo.MenuItem
	for _, sc := range shellCommands(port) {
		cmd := sc.Cmd
		out = append(out, &mygo.MenuItem{Label: sc.Label, ToolTip: cmd, Click: func(*mygo.MenuItem, *mygo.Window) {
			if err := mygo.Clipboard.Write(transfer.TextData(cmd)); err == nil {
				h.note(i18n.T("已复制"))
			}
		}})
	}
	return out
}

func (tr *tray) modeItems(st model.Status) []*mygo.MenuItem {
	h := tr.h
	var out []*mygo.MenuItem
	for _, m := range []model.Mode{model.ModeRule, model.ModeGlobal, model.ModeDirect} {
		mode := m
		out = append(out, &mygo.MenuItem{Label: env.ModeName(m), Type: mygo.MenuItemRadio, Checked: st.Mode == m,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				h.runJob(modeFailed(), func() error { return h.hostAPI().SetMode(mode) }, i18n.Tf("已切换到%s模式", env.ModeName(mode)))
			}})
	}
	return out
}

// delayBadgeColors are a delay's colors as the pages show it (env.ToneOf).
func delayBadgeColors(delay int, k *env.TokenSet) (bg, fg string) {
	switch env.DelayKind(delay) {
	case "green":
		return cssColor(k.OkSoft), cssColor(k.OkText)
	case "orange":
		return cssColor(k.WarnSoft), cssColor(k.WarnText)
	case "red":
		return cssColor(k.BadSoft), cssColor(k.BadText)
	}
	return cssColor(k.Track), cssColor(k.Muted)
}

// cssColor writes an opaque color as menu items take it.
func cssColor(c ui.Color) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

func (tr *tray) nodeItems(g model.ProxyGroup, px model.ProxySnapshot, k *env.TokenSet) []*mygo.MenuItem {
	h := tr.h
	seen := make(map[string]struct{}, len(g.All))
	var out []*mygo.MenuItem
	fixable := g.CanFix()
	if fixable && g.Fixed != "" {
		out = append(out, &mygo.MenuItem{
			Label: env.Shown(i18n.Tf("取消固定（%s）", g.Fixed)),
			Click: func(*mygo.MenuItem, *mygo.Window) {
				h.runJob(i18n.T("没能取消固定"), func() error { return h.hostAPI().UnfixProxy(g.Name) }, i18n.T("已取消固定，恢复自动选择"))
			},
		}, mygo.Separator())
	}
	for _, n := range g.All {
		if _, dup := seen[n]; dup {
			continue
		}
		seen[n] = struct{}{}
		name := n
		item := &mygo.MenuItem{
			Label:    env.Shown(n),
			Type:     mygo.MenuItemRadio,
			Checked:  g.Now == n,
			Disabled: g.Type != model.GroupSelect && !fixable,
			KeepOpen: true,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				failed, msg := i18n.T("节点没有切换"), i18n.Tf("已切换到 %s", name)
				if fixable {
					failed, msg = i18n.T("节点没有固定"), i18n.Tf("已固定到 %s", name)
				}
				h.runJob(failed, func() error { return h.hostAPI().SelectProxy(g.Name, name) }, msg)
			},
		}
		if p, ok := px.Proxies[n]; ok && p.Delay != 0 {
			bg, fg := delayBadgeColors(p.Delay, k)
			item.Badge = env.FmtDelay(p.Delay, false)
			item.BadgeAlign = mygo.BadgeAlignCenter
			item.BadgeShape = mygo.BadgeShapeRounded
			item.BadgeColor = bg
			item.BadgeTextColor = fg
		}
		out = append(out, item)
	}
	return out
}

// trayGroupLabel 构造原生托盘菜单中的代理组标题，区分正常固定与固定节点不可用回退。
func trayGroupLabel(gr model.ProxyGroup) string {
	label := gr.Name
	if gr.Now != "" {
		label = i18n.Tf("%s：%s", gr.Name, gr.Now)
	}
	if gr.CanFix() && gr.Fixed != "" {
		if gr.Now == "" || gr.Fixed == gr.Now {
			label += i18n.T("（已固定）")
		} else {
			label += i18n.Tf("（固定 %s 不可用）", gr.Fixed)
		}
	}
	return label
}

func (tr *tray) groupItems(groups []model.ProxyGroup, px model.ProxySnapshot, k *env.TokenSet) []*mygo.MenuItem {
	out := make([]*mygo.MenuItem, 0, len(groups))
	for _, gr := range groups {
		out = append(out, &mygo.MenuItem{
			Label:   env.Shown(trayGroupLabel(gr)),
			Icon:    tr.menuIcon(gr.Icon, k),
			Badge:   env.GroupTypeName(gr.Type),
			Submenu: tr.nodeItems(gr, px, k),
		})
	}
	return out
}

func (tr *tray) subItems(subs []model.Subscription) []*mygo.MenuItem {
	h := tr.h
	var out []*mygo.MenuItem
	for _, sub := range subs {
		id, name := sub.ID, sub.Name
		out = append(out, &mygo.MenuItem{Label: env.Shown(sub.Name), Type: mygo.MenuItemRadio, Checked: sub.Current,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				h.runJob(switchFailed(), useSubscription(h.hostAPI(), id, h.startWindow), i18n.Tf("已切换到 %s", name))
			}})
	}
	return out
}

// ---- title ----

// setTitle shows the text chosen in settings beside the menu bar icon
// (macOS only, docs/design.md §7) while the core runs. Decryption shows as
// a dot on the icon (docs/capture.md §7.2 指示).
func (tr *tray) setTitle(st model.Status) {
	if tr.setText == nil || !tr.h.mac() {
		return
	}
	tr.mu.Lock()
	node := tr.node
	tr.mu.Unlock()
	set := tr.h.hostAPI().Settings()
	title := trayart.TitleForBar(st, node, set, true)
	tr.mu.Lock()
	tr.rest = title
	tr.mu.Unlock()
	tr.putTitle()
}

// putTitle sets the text beside the icon to what is there now.
func (tr *tray) putTitle() {
	tr.mu.Lock()
	title := tr.rest
	if tr.flash != "" {
		title = tr.flash
	}
	same := title == tr.title || tr.closed
	if !same {
		tr.title = title
	}
	tr.mu.Unlock()
	if !same {
		tr.setText(title)
	}
}

const (
	flashFor  = 2 * time.Second
	flashLong = 24 // characters: the menu bar has little room
)

// Flash tells for a moment that what the user did in the panel or with a
// shortcut is done: beside the icon on macOS, and elsewhere in a notification
// without a sound, whose place the next one takes. While the panel is open that
// shows it. Safe from any goroutine.
func (tr *tray) Flash(text string) {
	tr.mu.Lock()
	if tr.closed || tr.panelUI != nil || text == "" {
		tr.mu.Unlock()
		return
	}
	if !tr.h.mac() {
		say := tr.say
		tr.mu.Unlock()
		if say != nil {
			say(sysNote{Key: app.NewNotice(app.EvTrayDone, "", "").Key, Title: text, Silent: true})
		}
		return
	}
	if tr.setText == nil {
		tr.mu.Unlock()
		return
	}
	tr.flash = env.CutMiddle(env.Shown(text), func(s string) bool { return utf8.RuneCountInString(s) <= flashLong })
	tr.flashes++
	n := tr.flashes
	tr.mu.Unlock()
	tr.putTitle()
	tr.later(flashFor, func() {
		tr.mu.Lock()
		last := n == tr.flashes
		if last {
			tr.flash = ""
		}
		tr.mu.Unlock()
		if last {
			tr.putTitle()
		}
	})
}

// updateGraph refreshes the traffic graph and compact 2-line speed in the
// icon (macOS) and redraws the icon if anything it shows changed.
func (tr *tray) updateGraph() {
	api := tr.h.hostAPI()
	set := api.Settings()
	var graph []float64
	var speed [2]string
	if tr.h.mac() {
		if set.TrayGraph {
			up, down := api.TrafficHistory()
			graph = trayart.Graph(up, down)
		}
		speed = trayart.SpeedLinesFor(api.Status(), set)
	}
	tr.mu.Lock()
	tr.look.Graph = graph
	tr.look.SpeedLines = speed
	tr.mu.Unlock()
	tr.drawIcon(false)
}

// drawIcon sets the icon for tr.look; force redraws after an appearance
// change.
func (tr *tray) drawIcon(force bool) {
	if tr.t == nil {
		return
	}
	tr.mu.Lock()
	look := tr.look
	tr.mu.Unlock()
	ink := iconInk(runtime.GOOS, os.Getenv("XDG_CURRENT_DESKTOP"), tr.t.Dark())
	key := fmt.Sprintf("%s|%v", look.Key(), ink.Dark)
	tr.mu.Lock()
	if !force && key == tr.drawn {
		tr.mu.Unlock()
		return
	}
	tr.drawn = key
	tr.mu.Unlock()
	// macOS: template icons (the bar tints them), except the red badge
	// and TUN's distinct colour.
	template := !ink.Windows && look.State != trayart.Error && !(look.TUN && look.State == trayart.On)
	_ = tr.t.SetIcon(trayart.PNG(look, ink), template)
}
