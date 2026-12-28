package view

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/view/env"
	"lanflow/internal/view/subs"
)

// statusAPI is the fake with its core's state replaced while core is
// set: states the instant fake passes through at once (starting) or
// cannot reach (an error), for 概览's snapshots and tests.
type statusAPI struct {
	*fake.Fake
	core *model.CoreState
	err  string
}

func (a *statusAPI) Status() model.Status {
	st := a.Fake.Status()
	if a.core != nil {
		st.Core, st.CoreError = *a.core, a.err
	}
	return st
}

// SaveAggregate answers as the app when every source reads a subscription
// that was deleted, which the fake does not know: an error.
func (a *statusAPI) SaveAggregate(in model.Subscription, spec model.AggregateSpec, use bool) (model.Subscription, error) {
	have := map[string]bool{}
	for _, s := range a.Subscriptions() {
		have[s.ID] = true
	}
	var inputs []profile.AggregateInput
	for _, src := range spec.Sources {
		if src.Kind != model.AggSourceSub || have[src.SubID] {
			return a.Fake.SaveAggregate(in, spec, use)
		}
		inputs = append(inputs, profile.AggregateInput{Source: src, Err: errors.New(i18n.T("引用的订阅已被删除"))})
	}
	_, _, err := profile.BuildAggregate(spec, inputs, i18n.Tf)
	return model.Subscription{}, err
}

// phoneStatus is the statusAPI of the phone tests' shells, by the shell.
var phoneStatus = map[*Shell]*statusAPI{}

// setCore shows the core in state c (with err) on s's page.
func setCore(s *Shell, c model.CoreState, err string) {
	a := phoneStatus[s]
	a.core, a.err = &c, err
}

// newPhoneTest is newTest for the phone shell, on an iPhone's screen.
func newPhoneTest(t *testing.T) (*fake.Fake, *Shell, *ui.Tester) {
	t.Helper()
	return newPhoneShell(t, ui.NewTester)
}

func newPhoneShell(t *testing.T, open newTester) (*fake.Fake, *Shell, *ui.Tester) {
	t.Helper()
	api := fake.NewInstant()
	sa := &statusAPI{Fake: api}
	s := New(sa, Options{Mobile: true, Sync: true})
	phoneStatus[s] = sa
	t.Cleanup(func() { delete(phoneStatus, s) })
	t.Cleanup(s.Close)
	s.getPage(env.Subs).(*subs.Page).SetAsync(func(fn func()) { fn() }, func() (string, bool) { return "/tmp/test-config.yaml", true })
	tt := open(s.View, 390, 844)
	tt.SetInsets(47, 0, 34, 0)
	return api, s, tt
}

// phonePages are the pages a phone shows.
var phonePages = []env.Page{env.Overview, env.Proxies, env.Subs, env.Conns, env.Aggregate, env.Logs, env.Rules, env.Net, env.Stats, env.Probe}

// TestPhoneTabs walks the bottom bar: 概览, 代理, 订阅, 连接 and 更多, whose
// list pushes a page with a back button, and Android's back.
func TestPhoneTabs(t *testing.T) { mobileLooks(t, testPhoneTabs) }

func testPhoneTabs(t *testing.T) {
	_, s, tt := newPhoneSketch(t)
	if s.Page() != env.Overview || !tt.HasText(i18n.T("已连接")) {
		t.Fatalf("starts on %s: %q", s.Page(), tt.Texts())
	}
	// The desktop's sidebar, search and system proxy are not there.
	if tt.HasText(i18n.T("全局搜索")) || tt.HasText(i18n.T("系统代理")) {
		t.Fatalf("desktop parts on the phone: %q", tt.Texts())
	}
	back := func() bool {
		_, ok := tt.AccessByRole(ui.RoleButton, i18n.T("返回"))
		return ok
	}
	for _, p := range []env.Page{env.Proxies, env.Subs, env.Conns, env.Overview} {
		tapTab(t, tt, env.Title(p))
		if s.Page() != p || s.phoneTitle() != env.Title(p) || back() {
			t.Fatalf("tab %s shows %s, title %q, back %v", env.Title(p), s.Page(), s.phoneTitle(), back())
		}
	}

	more := i18n.T("更多")
	tapTab(t, tt, more)
	if !s.phoneHub || s.phoneTitle() != more || !tt.HasText(env.Title(env.Rules)) || back() {
		t.Fatalf("更多 shows no list: %q", tt.Texts())
	}
	phoneClick(t, tt, env.Title(env.Stats))
	if s.Page() != env.Stats || s.phoneHub || !back() {
		t.Fatalf("统计 from 更多: page %s hub %v back %v", s.Page(), s.phoneHub, back())
	}
	// 更多 stays the chosen tab under a pushed page.
	if info, ok := tt.AccessByRole(ui.RoleTab, more); !ok || !info.Selected {
		t.Fatalf("更多 is not chosen under 统计: %+v", info)
	}
	click(t, tt, i18n.T("返回"))
	tt.Frame()
	if !s.phoneHub || s.phoneTitle() != more {
		t.Fatalf("back does not return to 更多: %q", tt.Texts())
	}

	// Android's back: out of what a page pushed, to 更多, from there and any
	// other tab to 概览, and on 概览 the system's (it leaves the app).
	phoneClick(t, tt, i18n.T("设置"))
	phonePickSection(t, tt, "proxy")
	phoneClick(t, tt, i18n.T("测速超时"))
	for i, want := range []string{i18n.T("设置"), more, env.Title(env.Overview)} {
		tt.Key(0, ui.KeyBack)
		tt.Frame()
		if got := s.phoneTitle(); got != want {
			t.Fatalf("back %d shows %q, want %q", i+1, got, want)
		}
	}
	tapTab(t, tt, env.Title(env.Conns))
	tt.Key(0, ui.KeyBack)
	tt.Frame()
	if s.phoneHub || s.Page() != env.Overview {
		t.Fatalf("back from 连接: page %s hub %v", s.Page(), s.phoneHub)
	}
	if s.phoneBack() {
		t.Fatal("back on 概览 is taken by the app")
	}
}

// tapTab taps a tab of the bottom bar with a finger.
func tapTab(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	info, ok := tt.AccessByRole(ui.RoleTab, label)
	if !ok {
		t.Fatalf("no tab %q: %q", label, tt.Texts())
	}
	x, y := info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2
	tt.FingerDown(x, y)
	tt.FingerUp(x, y)
	tt.Frame()
}

// tapAt taps the middle of r with a finger.
func tapAt(tt *ui.Tester, r ui.Rect) {
	x, y := r.X+r.W/2, r.Y+r.H/2
	tt.FingerDown(x, y)
	tt.FingerUp(x, y)
	tt.Frame()
}

// touchRoles are the roles of what a finger taps.
var touchRoles = map[ui.Role]bool{
	ui.RoleButton: true, ui.RoleMenuButton: true, ui.RolePopUpButton: true, ui.RoleToggleButton: true, ui.RoleComboBox: true,
	ui.RoleLink: true, ui.RoleCheckBox: true, ui.RoleSwitch: true, ui.RoleRadio: true, ui.RoleTab: true, ui.RoleDisclosure: true,
	ui.RoleTextField: true, ui.RoleSearch: true, ui.RoleSlider: true, ui.RoleSplitter: true, ui.RoleStepper: true,
}

// checkTouchTargets fails for what shows that a finger taps and is under
// env.TouchSize high, or a button under it wide. The window must be tall
// enough for all of the page: what a scroll container clips counts as it
// shows.
func checkTouchTargets(t *testing.T, tt *ui.Tester, where string) {
	t.Helper()
	n := 0
	for _, a := range tt.AccessAll() {
		if !touchRoles[a.Role] || a.Bounds.W <= 0 || a.Bounds.H <= 0 {
			continue
		}
		n++
		const least = env.TouchSize - 0.01 // what adding positions rounds off
		if a.Bounds.H < least || a.Bounds.W < least {
			t.Errorf("%s: %q (role %v) is %.0f × %.0f", where, a.Name, a.Role, a.Bounds.W, a.Bounds.H)
		}
	}
	if n == 0 {
		t.Errorf("%s: nothing to tap: %q", where, tt.Texts())
	}
}

// TestPhoneTouchTargets checks that what a finger taps in the shell is at
// least env.TouchSize high: the tabs, 更多's rows and the top bar's buttons.
func TestPhoneTouchTargets(t *testing.T) { mobileLooks(t, testPhoneTouchTargets) }

func testPhoneTouchTargets(t *testing.T) {
	_, _, tt := newPhoneTest(t)
	for _, label := range []string{"概览", "代理", "订阅", "连接", "更多"} {
		info, ok := tt.AccessByRole(ui.RoleTab, i18n.T(label))
		if !ok || info.Bounds.H < env.TouchSize {
			t.Errorf("tab %s: %+v", label, info.Bounds)
		}
	}
	tapTab(t, tt, i18n.T("更多"))
	for _, p := range []env.Page{env.Rules, env.Net, env.Stats} {
		var info ui.AccessInfo
		var ok bool
		for range 4 {
			info, ok = tt.AccessByRole(ui.RoleButton, env.Title(p))
			if ok && info.Bounds.H >= env.TouchSize {
				break
			}
			tt.Scroll(195, 400, 0, 200)
			pass(tt, time.Second)
			tt.Frame()
		}
		if !ok || info.Bounds.H < env.TouchSize {
			t.Errorf("row %s: %+v (%v)", p, info.Bounds, ok)
		}
	}
}

// TestPhonePushedBarActions: the top bar of a pushed page has the actions
// the page gives it (phoneSubBar), and none on a page that gives none.
func TestPhonePushedBarActions(t *testing.T) { mobileLooks(t, testPhonePushedBarActions) }

func testPhonePushedBarActions(t *testing.T) {
	api, s, tt := newPhoneSketch(t)
	// barButtons are the buttons of the top bar but 返回.
	barButtons := func() (out []ui.AccessInfo) {
		for _, a := range tt.AccessAll() {
			if (a.Role == ui.RoleButton || a.Role == ui.RoleMenuButton) && a.Name != i18n.T("返回") && a.Bounds.H > 0 && a.Bounds.Y+a.Bounds.H <= 47+56 {
				out = append(out, a)
			}
		}
		return out
	}
	aggregatePrep()(t, api, s, tt)
	got := barButtons()
	if len(got) != 1 || got[0].Name != i18n.T("更多") || got[0].Bounds.W < env.TouchSize || got[0].Bounds.H < env.TouchSize {
		t.Fatalf("the editor's top bar: %+v", got)
	}
	tapAt(tt, got[0].Bounds)
	if err := tt.ChooseMenuItem(i18n.T("保存为模板")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(i18n.T("模板名称")) {
		t.Fatalf("保存为模板 did not open: %q", tt.Texts())
	}
	pass(tt, time.Second) // the sheet is in place
	tt.Frame()
	click(t, tt, i18n.T("取消"))
	pass(tt, time.Second)

	s.navigate(env.Settings, "proxy")
	tt.Frame()
	phoneClick(t, tt, i18n.T("测速超时"))
	if _, ok := s.phoneSub(); !ok {
		t.Fatalf("测速超时 pushed nothing: %q", tt.Texts())
	}
	if got := barButtons(); len(got) != 0 {
		t.Fatalf("a setting's editor has actions in the top bar: %+v", got)
	}
}

// TestDesktopHasNoTabs: the desktop shell stays as it was, without the
// phone's bars.
func TestDesktopHasNoTabs(t *testing.T) {
	_, _, tt := newTest(t)
	if _, ok := tt.AccessByRole(ui.RoleTab, i18n.T("更多")); ok {
		t.Fatal("the desktop shows the phone's bottom bar")
	}
	if !tt.HasText(i18n.T("系统代理")) || tt.HasText(i18n.T("连接 VPN")) {
		t.Fatalf("desktop 概览 changed: %q", tt.Texts())
	}
}

// envtestHasScrolled reports whether text shows anywhere on the page,
// scrolling its content down a screen at a time.
func envtestHasScrolled(tt *ui.Tester, text string) bool {
	for range 15 {
		if tt.HasText(text) {
			return true
		}
		tt.Scroll(195, 400, 0, 300)
		tt.Frame()
	}
	return tt.HasText(text)
}

// phoneClick scrolls the content until text is above the bottom bar, then
// taps it with a finger.
func phoneClick(t *testing.T, tt *ui.Tester, text string) {
	t.Helper()
	// The bar's top, as drawn: the look follows the system the tests run on.
	bar, ok := tt.AccessByRole(ui.RoleTab, i18n.T("更多"))
	if !ok {
		t.Fatalf("no bottom bar: %q", tt.Texts())
	}
	// Keep taps outside mygo/ui's touchReach (14 DIPs) above the bottom bar
	// so a non-interactive text inside a clickable card does not snap onto a bar tab.
	const barMargin = 20
	barTop := bar.Bounds.Y
	pass(tt, time.Second) // what still moves comes to rest first
	tt.Frame()
	for range 12 {
		r, ok := tt.Find(text)
		if !ok {
			t.Fatalf("find %q: %q", text, tt.Texts())
		}
		// A text clipped away by its scroll container has no size.
		if r.W > 0 && r.H > 0 && r.Y >= 100 && r.Y+r.H/2 <= barTop-barMargin {
			x, y := r.X+r.W/2, r.Y+r.H/2
			tt.FingerDown(x, y)
			tt.FingerUp(x, y)
			tt.Frame()
			return
		}
		dy := float32(200)
		if r.Y < 100 || (r.H == 0 && r.Y < barTop/2) {
			dy = -200
		}
		sx := r.X
		if sx <= 0 || sx >= 390 {
			sx = 195
		}
		tt.Scroll(sx, 400, 0, dy)
		pass(tt, time.Second) // let a fling settle before finding it again
		tt.Frame()
		tt.Frame()
	}
	t.Fatalf("cannot scroll %q above the bottom bar", text)
}

// TestPhoneTranslatedUIHasNoChinese renders the phone's pages, 更多, 设置 and
// its sections in each language but Chinese, core running and stopped, and
// fails on Chinese left in the chrome, as TestTranslatedUIHasNoChinese does for
// the desktop.
func TestPhoneTranslatedUIHasNoChinese(t *testing.T) {
	for _, lang := range translations {
		t.Run(lang, func(t *testing.T) { phoneUIHasNoChinese(t, lang) })
	}
}

func phoneUIHasNoChinese(t *testing.T, lang string) {
	i18n.SetLang(lang)
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	api, s, tt := newPhoneSketch(t)
	c := newChineseChecker(t, lang, api.DataStrings()...)
	for _, running := range []bool{true, false} {
		if !running {
			if err := api.StopCore(); err != nil {
				t.Fatal(err)
			}
		}
		for _, p := range phonePages {
			s.phoneHub = false
			s.navigate(p, "")
			c.frame("phone page "+string(p), tt)
		}
		s.phoneShowHub()
		c.frame("phone 更多", tt)
		for _, key := range phoneSettingsTabs {
			s.phoneHub = false
			s.navigate(env.Settings, key)
			c.frame("phone settings "+key, tt)
		}
	}
}

// TestPhoneNoDesktopSwitches scans every page a phone shows, core running
// and stopped, for what only the
// desktop has: the system proxy and its address, the terminal proxy
// command, the TUN switch and the helper.
func TestPhoneNoDesktopSwitches(t *testing.T) {
	banned := []string{"恢复为关闭", "系统代理", "系统代理开关", "终端代理", "复制终端代理命令", "TUN 模式", "TUN 模式开关", "权限组件", "打开以让系统流量走代理", "内核开关"}
	api := fake.NewInstant()
	api.SetPendingRecovery(true) // no system proxy to recover on a phone: no prompt
	s := New(api, Options{Mobile: true, Sync: true})
	t.Cleanup(s.Close)
	tt := ui.NewTester(s.View, 390, 844)
	tt.SetInsets(47, 0, 34, 0)
	check := func(where string) {
		t.Helper()
		tt.Frame()
		for _, txt := range tt.Texts() {
			if s.Page() == env.Overview && strings.Contains(txt, "127.0.0.1:") {
				t.Errorf("%s: a local proxy address on 概览: %q", where, txt)
			}
			for _, b := range banned {
				if txt == i18n.T(b) {
					t.Errorf("%s: %q on a phone", where, txt)
				}
			}
		}
		if s.Page() != env.Logs { // the core's own lines
			for _, txt := range saidWith(tt, i18n.T("系统代理")) {
				t.Errorf("%s speaks of the system proxy: %q", where, txt)
			}
		}
	}
	for _, running := range []bool{true, false} {
		if !running {
			if err := api.StopCore(); err != nil {
				t.Fatal(err)
			}
		}
		for _, p := range append(slices.Clone(phonePages), env.Capture) {
			s.phoneHub = false
			s.navigate(p, "")
			check(fmt.Sprintf("%s (running %v)", p, running))
		}
		s.phoneShowHub()
		check(fmt.Sprintf("更多 (running %v)", running))
		for _, tab := range phoneSettingsTabs {
			s.navigate(env.Settings, tab)
			check(fmt.Sprintf("设置 %s (running %v)", tab, running))
		}
	}
}

func TestAndroidPhoneNoOverflowAndDayNight(t *testing.T) {
	mobile.SetLook(mobile.Material)
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })

	const width = 360
	api := fake.NewInstant()
	sa := &statusAPI{Fake: api}
	s := New(sa, Options{Mobile: true, Sync: true})
	phoneStatus[s] = sa
	t.Cleanup(func() { delete(phoneStatus, s) })
	t.Cleanup(s.Close)
	s.getPage(env.Subs).(*subs.Page).SetAsync(func(fn func()) { fn() }, func() (string, bool) { return "/tmp/test-config.yaml", true })
	tt := newSketchTester(t, s.View, width, 780)
	tt.SetInsets(24, 0, 0, 0)

	checkBounds := func(where string, skipHorizontalScroll bool) {
		t.Helper()
		for _, a := range tt.AccessAll() {
			if a.Bounds.W <= 0 || a.Bounds.H <= 0 {
				continue
			}
			// Horizontal pill/tab strips intentionally place off-screen items inside a clipped ScrollHorizontal.
			if skipHorizontalScroll && a.Bounds.X >= width && a.Bounds.Y < 160 {
				continue
			}
			if a.Bounds.X < -1 || a.Bounds.X+a.Bounds.W > width+1 {
				t.Errorf("%s: element %q (role=%v) overflows 360pt screen: %+v", where, a.Name, a.Role, a.Bounds)
			}
		}
		for _, txt := range tt.Texts() {
			r, ok := tt.Find(txt)
			if !ok || r.W <= 0 || r.H <= 0 {
				continue
			}
			if skipHorizontalScroll && r.X >= width && r.Y < 160 {
				continue
			}
			if r.X < -1 || r.X+r.W > width+1 {
				t.Errorf("%s: text %q overflows 360pt screen: %+v", where, txt, r)
			}
		}
	}

	// Verify the appearance under the top bar's ⋯ on Android Home.
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	s.navigate(env.Overview, "")
	tt.Frame()
	openPhoneMore(t, tt)
	if err := tt.ChooseMenuItem(i18n.T("深色")); err != nil {
		t.Fatalf("ChooseMenuItem(深色) failed (menu=%v): %v", tt.Menu(), err)
	}
	tt.Frame()
	if got := api.Settings().Appearance; got != "dark" {
		t.Fatalf("Appearance after quick toggle = %q, want dark", got)
	}

	// Check every Android page in light & dark, ZH & EN at 360x780.
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		i18n.SetLang(lang)
		for _, dark := range []bool{false, true} {
			tt.SetDark(dark)
			modeName := "light"
			if dark {
				modeName = "dark"
			}
			prefix := lang + "/" + modeName

			sa.core = nil
			s.phoneHub = false
			s.navigate(env.Overview, "")
			tt.Frame()
			checkBounds(prefix+"/overview-running", false)

			errState := model.CoreError
			setCore(s, errState, "listen tcp 127.0.0.1:7890: bind: address already in use")
			tt.Frame()
			checkBounds(prefix+"/overview-error", false)
			sa.core = nil

			s.navigate(env.Proxies, "")
			tt.Frame()
			checkBounds(prefix+"/proxies", true)

			s.navigate(env.Subs, "")
			tt.Frame()
			checkBounds(prefix+"/subs", false)

			s.navigate(env.Conns, "")
			tt.Frame()
			checkBounds(prefix+"/conns", false)

			s.navigate(env.Logs, "")
			tt.Frame()
			checkBounds(prefix+"/logs", false)

			s.phoneShowHub()
			tt.Frame()
			checkBounds(prefix+"/more", false)

			for _, sec := range []string{"general", "theme", "proxy", "proxy:app-proxy", "dns", "sniffer", "override", "kernel", "advanced", "sync", "permissions", "about"} {
				s.phoneHub = false
				s.navigate(env.Settings, sec)
				tt.Frame()
				time.Sleep(25 * time.Millisecond)
				tt.Frame()
				checkBounds(prefix+"/settings-"+sec, false)
			}

			for _, p := range []env.Page{env.Rules, env.Net, env.Stats, env.Probe} {
				s.phoneHub = false
				s.navigate(p, "")
				tt.Frame()
				checkBounds(prefix+"/"+string(p), false)
			}
		}
	}
	i18n.SetLang(i18n.ZH)
}

// TestIOSUnaffectedByAndroidChanges verifies that Cupertino (iOS) does not pick
// up Android Material dashboard cards, top-bar appearance menu, or Android-only
// settings, and continues rendering all shared phone pages cleanly in day/night.
func TestIOSUnaffectedByAndroidChanges(t *testing.T) {
	mobile.SetLook(mobile.Cupertino)
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	i18n.SetLang(i18n.ZH)
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })

	_, s, tt := newPhoneSketch(t)

	s.navigate(env.Overview, "")
	tt.Frame()
	click(t, tt, i18n.T("更多"))
	if menu := tt.Menu(); !slices.Contains(menu, i18n.T("重启内核")) || slices.Contains(menu, i18n.T("跟随系统")) {
		t.Fatalf("iOS Overview's ⋯ should have the core's restart, not Android's appearance: %q", menu)
	}
	tt.Key(0, ui.KeyEscape)
	settleFrames(tt)
	if envtestHasScrolled(tt, i18n.T("分应用代理")) || envtestHasScrolled(tt, i18n.T("电池策略")) {
		t.Fatalf("iOS Overview showed Android cards: %q", tt.Texts())
	}

	s.phoneShowHub()
	tt.Frame()
	if tt.HasText(i18n.T("分应用代理")) || tt.HasText(i18n.T("电池")) {
		t.Fatalf("iOS 更多 shows Android's rows: %q", tt.Texts())
	}
	s.phoneHub = false
	s.navigate(env.Settings, "general")
	tt.Frame()
	if !tt.HasText(i18n.T("抓包（HTTPS 解密）")) {
		t.Fatalf("iOS general settings missing capture switch: %q", tt.Texts())
	}
	if tt.HasText(i18n.T("通知栏实时速度")) || tt.HasText(i18n.T("电池策略")) {
		t.Fatalf("iOS general settings showed Android controls: %q", tt.Texts())
	}

	s.navigate(env.Settings, "proxy")
	tt.Frame()
	if !tt.HasText(i18n.T("代理端口")) {
		t.Fatalf("iOS proxy settings missing 代理端口: %q", tt.Texts())
	}
	if tt.HasText(i18n.T("分应用代理")) {
		t.Fatalf("iOS proxy settings showed Android per-app proxy: %q", tt.Texts())
	}

	s.navigate(env.Settings, "kernel")
	tt.Frame()
	if !tt.HasText(i18n.T("重启内核")) {
		t.Fatalf("iOS kernel settings missing 重启内核: %q", tt.Texts())
	}

	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		for _, p := range []env.Page{env.Net, env.Stats, env.Probe, env.Proxies, env.Subs, env.Conns, env.Logs} {
			s.phoneHub = false
			s.navigate(p, "")
			tt.Frame()
			if len(tt.Texts()) == 0 {
				t.Fatalf("iOS page %s dark=%v rendered empty", p, dark)
			}
		}
	}
}

// barTop is where the bar of tabs starts.
func barTop(t *testing.T, tt *ui.Tester) float32 {
	t.Helper()
	bar, ok := tt.AccessByRole(ui.RoleTabList, i18n.T("页面"))
	if !ok {
		t.Fatalf("no bar of tabs: %q", tt.Texts())
	}
	return bar.Bounds.Y
}

// scrollDown scrolls the page to its end.
func scrollDown(tt *ui.Tester) {
	untilStill(tt, 12, func() {
		tt.Scroll(195, 400, 0, 1500)
		pass(tt, time.Second)
		tt.Frame()
		tt.Frame()
	})
}

// openConn opens the first connection on 连接, which pushes its details.
func openConn(t *testing.T, s *Shell, tt *ui.Tester) {
	t.Helper()
	for _, txt := range tt.Texts() {
		if strings.HasSuffix(txt, ":443") {
			r, _ := tt.Find(txt)
			tapAt(tt, r)
			break
		}
	}
	if _, ok := s.phoneSub(); !ok {
		t.Fatalf("no connection opened: %q", tt.Texts())
	}
}

// TestPhoneTabReselect: a tap on the chosen tab goes back to its first level
// and to its start.
func TestPhoneTabReselect(t *testing.T) {
	mobileLooks(t, func(t *testing.T) {
		_, s, tt := newPhoneSketch(t)
		tt.SetSize(390, 500) // every page is longer
		more := i18n.T("更多")
		for _, tab := range []string{env.Title(env.Overview), env.Title(env.Proxies), env.Title(env.Subs), env.Title(env.Conns), more} {
			tapTab(t, tt, tab)
			settlePhone(tt)
			start := tt.AccessAll()
			tt.Scroll(195, 250, 0, 160)
			settlePhone(tt)
			if y := s.phoneScroll(s.phoneKey()).Y; y < env.LargeTitleHeight {
				t.Fatalf("%s did not scroll: %v", tab, y)
			}
			tapTab(t, tt, tab)
			settlePhone(tt)
			if y := s.phoneScroll(s.phoneKey()).Y; y > 0.5 {
				t.Errorf("%s stays at %v", tab, y)
			}
			if now := tt.AccessAll(); len(now) != len(start) {
				t.Errorf("%s did not come back to its start", tab)
			}
		}
		// Out of a pushed page to 更多, out of a connection to the list.
		phoneClick(t, tt, env.Title(env.Rules))
		tapTab(t, tt, more)
		if !s.phoneHub || s.phoneTitle() != more {
			t.Fatalf("更多 from 规则 shows %q", s.phoneTitle())
		}
		s.navigate(env.Conns, "")
		tt.Frame()
		openConn(t, s, tt)
		tapTab(t, tt, env.Title(env.Conns))
		if _, ok := s.phoneSub(); ok || s.Page() != env.Conns {
			t.Fatalf("连接 again shows %q", s.phoneTitle())
		}
	})
}

// TestPhoneBarCoversNothing: a page scrolled to its end shows its last row
// above the bar of tabs, on every page, in 设置's sections and on a page that
// a page pushed.
func TestPhoneBarCoversNothing(t *testing.T) {
	type place struct {
		page env.Page
		arg  string
	}
	const detail = "detail" // of the first connection
	places := []place{{phoneMorePage, ""}, {env.Aggregate, "new"}, {env.Conns, detail}}
	for _, p := range phonePages {
		places = append(places, place{p, ""})
	}
	for _, key := range phoneSettingsTabs {
		places = append(places, place{env.Settings, key})
	}
	mobileLooks(t, func(t *testing.T) {
		places := places
		if !env.Material() { // Android has no 抓包
			places = append(slices.Clone(places), place{env.Capture, ""})
		}
		for _, p := range places {
			_, s, tt := newPhoneSketch(t)
			open := func() {
				switch {
				case p.page == phoneMorePage:
					s.phoneShowHub()
				case p.arg == detail:
					s.navigate(p.page, "")
					tt.Frame()
					openConn(t, s, tt)
				default:
					s.navigate(p.page, p.arg)
				}
				settlePhone(tt)
			}
			// The last line of the page, in a window that shows all of it.
			lowest := func() (last string, at ui.Rect) {
				top := barTop(t, tt)
				tabs := map[string]bool{i18n.T("页面"): true}
				for _, b := range s.phoneButtons() {
					tabs[b.Label], tabs[b.Badge] = true, true
				}
				for _, txt := range tt.Texts() {
					r, ok := tt.Find(txt)
					if r.H > 400 { // the name of a table or a list, over all of it
						continue
					}
					if ok && r.H > 0 && !(tabs[txt] && r.Y >= top) && r.Y+r.H > at.Y+at.H {
						last, at = txt, r
					}
				}
				return last, at
			}
			tt.SetSize(390, 6000)
			open()
			last, whole := lowest()
			high := 844
			if p.arg == detail { // short: it has to scroll
				high = 600
			}
			tt.SetSize(390, high)
			settlePhone(tt)
			if p.arg == detail && whole.Y+whole.H <= barTop(t, tt) {
				t.Errorf("%s %s: %q shows without scrolling", p.page, p.arg, last)
			}
			scrollDown(tt)
			top := barTop(t, tt)
			if got, at := lowest(); at.Y+at.H > top+0.5 {
				t.Errorf("%s %s: %q ends at %v, the bar starts at %v", p.page, p.arg, got, at.Y+at.H, top)
			}
			if r, ok := tt.Find(last); !ok || r.H < whole.H-0.5 {
				t.Errorf("%s %s: at the end %q is %+v, want it whole: %+v", p.page, p.arg, last, r, whole)
			}
		}
	})
}

// TestPhoneKeyboardHidesBar: the bar of tabs is gone while the keyboard is
// up, and leaves the page its room.
func TestPhoneKeyboardHidesBar(t *testing.T) {
	mobileLooks(t, func(t *testing.T) {
		_, s, tt := newPhoneTest(t)
		s.navigate(env.Logs, "")
		tt.Frame()
		tt.SetInsets(47, 0, 336, 0)
		settlePhone(tt)
		if _, ok := tt.AccessByRole(ui.RoleTabList, i18n.T("页面")); ok {
			t.Fatal("the bar of tabs shows over the keyboard")
		}
		tt.SetInsets(47, 0, 34, 0)
		settlePhone(tt)
		barTop(t, tt)
	})
}

// TestPhoneBarPlace: a capsule off the screen's edges on an iPhone, the whole
// width down to the screen's end on Android; and what lies under the bar
// takes no tap that lands on it.
func TestPhoneBarPlace(t *testing.T) {
	mobileLooks(t, func(t *testing.T) {
		for _, inset := range []float32{34, 0} {
			_, s, tt := newPhoneTest(t)
			tt.SetInsets(47, 0, inset, 0)
			tt.Frame()
			bar, _ := tt.AccessByRole(ui.RoleTabList, i18n.T("页面"))
			want := ui.Rect{X: 16, Y: 844 - 22 - 62, W: 390 - 32, H: 62}
			if env.Material() {
				want = ui.Rect{X: 0, Y: 844 - inset - 70, W: 390, H: 70 + inset}
			}
			if bar.Bounds != want {
				t.Errorf("inset %v: the bar is at %+v, want %+v", inset, bar.Bounds, want)
			}
			// Between two tabs, over the page's cards.
			tapAt(tt, ui.Rect{X: want.X + want.W/2, Y: want.Y + 1, W: 1, H: 1})
			if s.Page() != env.Overview && s.Page() != env.Subs {
				t.Errorf("a tap on the bar's edge shows %s", s.Page())
			}
		}
	})
}

// TestPhoneTitle: every page has a large title, which gives way to a small
// one in the top bar as the page scrolls, the same in both looks.
func TestPhoneTitle(t *testing.T) {
	mobileLooks(t, func(t *testing.T) {
		_, s, tt := newPhoneTest(t)
		title := func() ui.AccessInfo {
			t.Helper()
			a, ok := tt.AccessByRole(ui.RoleHeading, s.phoneTitle())
			if !ok {
				t.Fatalf("no title %q: %q", s.phoneTitle(), tt.Texts())
			}
			return a
		}
		for _, p := range []env.Page{env.Overview, env.Proxies, env.Subs, env.Conns, phoneMorePage} {
			if p == phoneMorePage {
				s.phoneShowHub()
			} else {
				s.navigate(p, "")
			}
			tt.Frame()
			if a := title(); a.Bounds.X != 16 || a.Bounds.H < 36 {
				t.Errorf("%s: the title is %+v", p, a.Bounds)
			}
		}
		tt.SetSize(390, 500)
		settlePhone(tt)
		tt.Scroll(195, 250, 0, 200)
		settlePhone(tt)
		if a := title(); a.Bounds.H > 30 || a.Bounds.Y < 47 {
			t.Errorf("scrolled, the title is %+v", a.Bounds)
		}
		s.navigate(env.Rules, "")
		tt.Frame()
		if a := title(); a.Bounds.X < 60 || a.Bounds.X > 80 {
			t.Errorf("a pushed page's title is %+v", a.Bounds)
		}
	})
}

// TestPhoneCapsule: the top bar's actions are TouchSize squares side by side
// in one capsule, and a page without any has none.
func TestPhoneCapsule(t *testing.T) {
	mobileLooks(t, func(t *testing.T) {
		_, s, tt := newPhoneTest(t)
		s.navigate(env.Conns, "")
		tt.Frame()
		x := float32(390 - 16 - 3*env.TouchSize)
		for _, name := range []string{"筛选连接", "暂停", "更多"} {
			var a ui.AccessInfo
			for _, b := range tt.AccessAll() {
				if b.Name == i18n.T(name) && b.Role != ui.RoleTab && b.Bounds.Y < 100 {
					a = b
				}
			}
			if a.Bounds.X != x || a.Bounds.W != env.TouchSize || a.Bounds.H != env.TouchSize {
				t.Errorf("%s is at %+v, want x %v", name, a.Bounds, x)
			}
			x += env.TouchSize
		}
		// Nothing but the page's ground at the end of the bar: 更多 has no
		// actions.
		empty := []func(){func() { s.phoneShowHub() }}
		for _, open := range empty {
			open()
			settlePhone(tt)
			img := tt.Image()
			k := img.Bounds().Dx() / 390
			ground := img.RGBAAt(200*k, 50*k)
			for px := 200; px < 390; px++ {
				for py := 48; py < 102; py++ {
					if c := img.RGBAAt(px*k, py*k); c != ground {
						t.Fatalf("%s's bar has %v at %d,%d", s.phoneTitle(), c, px, py)
					}
				}
			}
		}
	})
}

// primaryPage is a page with a primary button (env.PhonePrimary).
type primaryPage struct{ pageView }

func (primaryPage) PhoneActions(c *ui.Context) { env.IconButton(c, nil, "more", i18n.T("更多")) }

func (primaryPage) PhonePrimary() *env.Btn { return &env.Btn{Icon: "plus", Label: i18n.T("导入")} }

// TestPhonePrimary: a page's primary button is the top bar's last, after the
// capsule.
func TestPhonePrimary(t *testing.T) {
	mobileLooks(t, func(t *testing.T) {
		_, s, tt := newPhoneTest(t)
		s.pages[env.Rules] = primaryPage{s.getPage(env.Rules)}
		s.navigate(env.Rules, "")
		tt.Frame()
		b, ok := tt.AccessByRole(ui.RoleButton, i18n.T("导入"))
		if !ok || b.Bounds.X+b.Bounds.W != 390-16 || b.Bounds.W != env.TouchSize || b.Bounds.H != env.TouchSize {
			t.Fatalf("the primary button is %+v %v", b.Bounds, ok)
		}
		more, ok := tt.AccessByRole(ui.RoleButton, i18n.T("更多"))
		if !ok || more.Bounds.X+more.Bounds.W != b.Bounds.X-12 {
			t.Fatalf("the capsule's button is %+v %v", more.Bounds, ok)
		}
	})
}

// TestPhoneTabLabels: the bar gives every label its room, also English ones
// on the narrowest screen.
func TestPhoneTabLabels(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	i18n.SetLang(i18n.EN)
	mobileLooks(t, func(t *testing.T) {
		_, s, tt := newPhoneTest(t)
		tt.SetSize(360, 780)
		tt.Frame()
		for _, b := range s.phoneButtons() {
			a, ok := tt.AccessByRole(ui.RoleTab, b.Label)
			// (A letter of 11 points is 6 wide or less, in the mean.)
			if least := max(env.TouchSize, 6*float32(len(b.Label))); !ok || a.Bounds.W < least || a.Bounds.X+a.Bounds.W > 360 {
				t.Errorf("%s has %+v, want %v wide", b.Label, a.Bounds, least)
			}
		}
	})
}

// TestPhoneToastAboveBar: a notification shows above the bar of tabs, whatever
// the system covers of the screen's end: nothing on an iPhone with a Home
// button, 21 with the screen on its side, 34 upright.
func TestPhoneToastAboveBar(t *testing.T) {
	mobileLooks(t, func(t *testing.T) {
		for _, inset := range []float32{0, 21, 34} {
			_, s, tt := newPhoneSketch(t)
			tt.SetInsets(47, 0, inset, 0)
			tt.Frame()
			s.env.Undoable(deletionOf("办公", nil).Undo)
			settleToast(tt)
			b, ok := tt.AccessByRole(ui.RoleButton, i18n.T("撤销|删除"))
			if !ok {
				t.Fatalf("no notification: %q", tt.Texts())
			}
			// The toast ends as far under its button as it is higher, and 12 above the bar.
			if end, top := b.Bounds.Y+b.Bounds.H+4, barTop(t, tt); end < top-12.5 || end > top-11.5 {
				t.Errorf("inset %v: the notification ends at %v, the bar starts at %v", inset, end, top)
			}
		}
	})
}

// androidBack simulates Android's surface.back(): Escape closes an open
// modal/popover first; if Escape did not handle it, KeyBack navigates back.
func androidBack(tt *ui.Tester) {
	tt.Key(0, ui.KeyEscape)
	tt.Key(0, ui.KeyBack)
	tt.Frame()
}

// TestPhoneBackAfterDialogClose verifies that closing a dialog or bottom sheet
// on a non-Overview page (by button tap or Escape) leaves Android back armed
// so the very next back gesture steps back inside the app instead of dropping
// to the launcher.
func TestPhoneBackAfterDialogClose(t *testing.T) {
	mobileLooks(t, func(t *testing.T) {
		_, s, tt := newPhoneSketch(t)
		more := i18n.T("更多")
		tapTab(t, tt, more)
		phoneClick(t, tt, i18n.T("设置"))
		phonePickSection(t, tt, "proxy")
		phoneClick(t, tt, i18n.T("测速超时"))

		// Open a confirmation dialog over the pushed subpage and close it with Escape.
		s.ask(i18n.T("测试确认"), i18n.T("确认内容"), i18n.T("确定"), false, nil)
		tt.Frame()
		if !s.confirmOpen {
			t.Fatal("confirm dialog did not open")
		}
		// Back/Escape closes only the dialog; the subpage stays.
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if s.confirmOpen {
			t.Fatal("confirm dialog did not close on Escape")
		}
		if got := s.phoneTitle(); got != i18n.T("测速超时") {
			t.Fatalf("closing dialog popped page to %q", got)
		}

		// Immediately open again and close via the Cancel button.
		s.ask(i18n.T("测试确认"), i18n.T("确认内容"), i18n.T("确定"), false, nil)
		tt.Frame()
		click(t, tt, i18n.T("取消"))
		tt.Frame()
		if s.confirmOpen {
			t.Fatal("confirm dialog did not close on Cancel")
		}

		// Very next back gesture must step back cleanly: subpage -> 设置 -> 更多 -> 概览.
		for i, want := range []string{i18n.T("设置"), more, env.Title(env.Overview)} {
			androidBack(tt)
			if got := s.phoneTitle(); got != want {
				t.Fatalf("back %d shows %q, want %q", i+1, got, want)
			}
		}
		if s.phoneCanBack() {
			t.Fatal("phoneCanBack should be false on root 概览")
		}
	})
}
