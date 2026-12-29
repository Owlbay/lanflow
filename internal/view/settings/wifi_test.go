package settings

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

const (
	wifiAddLabel  = "添加规则…"
	wifiName      = "Wi-Fi 名称"
	wifiUnread    = "读不到 Wi-Fi 名称。规则可以保存，但不会生效。"
	wifiNotGiven  = "未允许读取 Wi-Fi 名称"
	wifiPurposeOf = "需要读取 Wi-Fi 名称，macOS 把它归在「定位」里。"
)

// wifiView is 设置 › 代理 of a page in form, on the Wi-Fi network Home-5G and
// without the location permission.
type wifiView struct {
	*ui.Tester
	t   *testing.T
	api *envtest.Perms
	e   *env.Env
	r   *rec
	p   *Page
}

func newWiFiView(t *testing.T, form env.Form, prep func(v *wifiView)) *wifiView {
	t.Helper()
	v := &wifiView{t: t, api: envtest.NewPerms()}
	v.api.SetPermission(perm.Location, perm.NotAsked, false)
	v.e, v.r = testEnv(v.api.Fake)
	v.e.API = v.api
	v.e.SetForm(form)
	if prep != nil {
		prep(v)
	}
	v.p = New(v.e)
	v.p.tab = tabProxy
	w := 1000
	if form == env.FormPhone {
		w = 390
	}
	v.Tester = envtest.NewSketchTester(t, envtest.Themed(form, v.p.View), w, 1400)
	return v
}

func (v *wifiView) press(role ui.Role, name string) {
	v.t.Helper()
	clickRole(v.t, v.Tester, role, name)
	v.settle()
}

func (v *wifiView) settle() {
	v.Frame()
	envtest.Pass(v.Tester, 500*time.Millisecond) // a dialog takes no click as it comes
}

func (v *wifiView) add()    { v.t.Helper(); v.press(ui.RoleButton, wifiAddLabel) }
func (v *wifiView) submit() { v.t.Helper(); v.press(ui.RoleButton, "添加") }

func (v *wifiView) shows(when string, want map[string]bool) {
	v.t.Helper()
	for text, shown := range want {
		if v.HasText(text) != shown {
			v.t.Errorf("%s: %q shows: %v, want %v (%q)", when, text, !shown, shown, v.Texts())
		}
	}
}

func (v *wifiView) rules(when string, want ...model.SSIDRule) {
	v.t.Helper()
	if got := v.api.Settings().SSIDRules; !slices.Equal(got, want) {
		v.t.Errorf("%s: rules %+v, want %+v", when, got, want)
	}
}

func (v *wifiView) setRules(rules ...model.SSIDRule) {
	v.t.Helper()
	if err := app.EditSettings(v.api, func(s *model.Settings) { s.SSIDRules = rules }); err != nil {
		v.t.Fatal(err)
	}
}

// name is what the form's field holds.
func (v *wifiView) name() string {
	v.t.Helper()
	in, ok := v.AccessByRole(ui.RoleTextField, wifiName)
	if !ok {
		v.t.Fatalf("no form: %q", v.Texts())
	}
	return in.Value
}

// open reports whether the form is on the screen.
func (v *wifiView) open() bool {
	_, ok := v.AccessByRole(ui.RoleTextField, wifiName)
	return ok
}

// refuse has the user turn the system's prompt down for good.
func (v *wifiView) refuse() {
	v.api.Answer = func(id app.Permission, _ app.PermissionOp) error {
		v.api.SetPermission(id, perm.Blocked, false)
		return &app.AuthError{Permission: id, State: perm.Blocked}
	}
}

// 添加规则… asks for the permission, which nothing did before, and its form
// comes with the name of the network; the rule is there once 添加 is pressed.
func TestWiFiRuleAdded(t *testing.T) {
	v := newWiFiView(t, env.FormDesktop, nil)
	v.shows("before", map[string]bool{wifiPurposeOf: true, wifiNotGiven: false, "不切换": true})
	if calls := v.api.Calls(); len(calls) > 0 {
		t.Errorf("showing the page asked %q", calls)
	}
	v.add()
	if calls := v.api.Calls(); !slices.Equal(calls, []string{"request location"}) {
		t.Errorf("添加规则… asked %q", calls)
	}
	if got := v.name(); got != "Home-5G" {
		t.Errorf("the name is %q", got)
	}
	v.shows("the form", map[string]bool{"当前网络": true, wifiUnread: false})
	chooseOption(t, v.Tester, "切换到", "备用机场")
	v.rules("before 添加")
	v.submit()
	v.rules("added", model.SSIDRule{SSID: "Home-5G", SubscriptionID: "s2"})
	v.shows("after", map[string]bool{wifiPurposeOf: false, "当前网络": true, "未生效": false})
	if v.open() {
		t.Error("the form stays open")
	}
	if len(v.r.toasts) != 0 { // the list shows it
		t.Errorf("toasts %q", v.r.toasts)
	}
}

// A rule needs a name nobody else has.
func TestWiFiRuleChecked(t *testing.T) {
	v := newWiFiView(t, env.FormDesktop, func(v *wifiView) {
		v.api.SetPermission(perm.Location, perm.Allowed, false)
		v.api.SetWiFi("", false)
		v.setRules(model.SSIDRule{SSID: "Office", SubscriptionID: "s1"})
	})
	v.add()
	if got := v.name(); got != "" {
		t.Errorf("without Wi-Fi the name is %q", got)
	}
	v.shows("wired", map[string]bool{wifiUnread: false, "当前网络": false})
	v.submit()
	v.shows("empty", map[string]bool{"请填写 Wi-Fi 名称。": true})
	typeInto(t, v.Tester, wifiName, " office ") // Enter submits
	v.settle()
	v.shows("taken", map[string]bool{"Wi-Fi「Office」已有规则。": true})
	v.rules("taken", model.SSIDRule{SSID: "Office", SubscriptionID: "s1"})
	typeInto(t, v.Tester, wifiName, "Cafe")
	v.settle()
	v.rules("typed", model.SSIDRule{SSID: "Office", SubscriptionID: "s1"}, model.SSIDRule{SSID: "Cafe", SubscriptionID: "s1"})
}

// Refused, the form opens and says so. The name comes by itself once the user
// gave the permission in the system settings.
func TestWiFiRuleRefused(t *testing.T) {
	v := newWiFiView(t, env.FormDesktop, func(v *wifiView) { v.refuse() })
	v.add()
	v.shows("refused", map[string]bool{wifiUnread: true, "当前网络": false})
	if got := v.name(); got != "" {
		t.Errorf("refused, the name is %q", got)
	}
	v.api.Calls()
	v.press(ui.RoleButton, "打开系统设置")
	if calls := v.api.Calls(); !slices.Equal(calls, []string{"settings location"}) {
		t.Errorf("打开系统设置 did %q", calls)
	}
	v.api.Answer = nil
	v.api.SetPermission(perm.Location, perm.Allowed, false)
	v.e.ResumePermitted()
	v.settle()
	v.shows("given", map[string]bool{wifiUnread: false, "当前网络": true})
	if got := v.name(); got != "Home-5G" {
		t.Errorf("given, the name is %q", got)
	}
	v.submit()
	v.rules("given", model.SSIDRule{SSID: "Home-5G", SubscriptionID: "s1"})
}

// What was typed meanwhile stays, and a form that was closed does not come
// back.
func TestWiFiRuleGivenLate(t *testing.T) {
	for _, closed := range []bool{false, true} {
		v := newWiFiView(t, env.FormDesktop, func(v *wifiView) { v.refuse() })
		v.add()
		clickRole(t, v.Tester, ui.RoleTextField, wifiName)
		v.Type("Cafe")
		v.settle()
		if closed {
			v.press(ui.RoleButton, "取消")
		}
		v.api.Answer = nil
		v.api.SetPermission(perm.Location, perm.Allowed, false)
		v.e.ResumePermitted()
		v.settle()
		if v.open() == closed {
			t.Errorf("closed %v: the form is open: %v", closed, !closed)
		} else if !closed && v.name() != "Cafe" {
			t.Errorf("the name became %q", v.name())
		}
		v.rules("nothing added")
	}
}

// A rule made without the permission is saved, and marked as doing nothing
// until it is given.
func TestWiFiRuleInactive(t *testing.T) {
	v := newWiFiView(t, env.FormDesktop, func(v *wifiView) { v.refuse() })
	v.shows("no rules", map[string]bool{wifiNotGiven: false})
	v.add()
	typeInto(t, v.Tester, wifiName, "Home-5G")
	v.settle()
	v.rules("saved", model.SSIDRule{SSID: "Home-5G", SubscriptionID: "s1"})
	v.shows("refused", map[string]bool{"未生效": true, wifiNotGiven: true, "允许后规则自动生效": true, "打开系统设置": true, "当前网络": false})
	v.api.SetPermission(perm.Location, perm.Allowed, false)
	v.Frame()
	v.shows("given", map[string]bool{"未生效": false, wifiNotGiven: false, "当前网络": true})

	v.api.SetPermission(perm.Location, perm.Restricted, false)
	v.Frame()
	v.shows("restricted", map[string]bool{"未生效": true, wifiNotGiven: true, "此电脑的管理员不允许": true, "打开系统设置": false})
}

// Rules that come in another way than 添加规则…, the default for the other
// networks or a sync, say that they do nothing before the system was ever
// asked. That asks nothing; the button does.
func TestWiFiRulesNeverAsked(t *testing.T) {
	for name, come := range map[string]func(v *wifiView){
		"the default": func(v *wifiView) { chooseOption(v.t, v.Tester, "其他网络", "备用机场") },
		"a sync":      func(v *wifiView) { v.setRules(model.SSIDRule{SSID: "Home-5G", SubscriptionID: "s1"}) },
	} {
		v := newWiFiView(t, env.FormDesktop, nil)
		v.shows(name+", before", map[string]bool{wifiNotGiven: false, "未生效": false})
		come(v)
		v.settle()
		v.shows(name, map[string]bool{wifiNotGiven: true, "允许后规则自动生效": true, "未生效": true, "继续": true, wifiPurposeOf: false})
		if calls := v.api.Calls(); len(calls) > 0 {
			t.Errorf("%s asked %q", name, calls)
		}
		v.press(ui.RoleButton, "继续")
		if calls := v.api.Calls(); !slices.Equal(calls, []string{"request location"}) {
			t.Errorf("%s: 继续 did %q", name, calls)
		}
		v.shows(name+", given", map[string]bool{wifiNotGiven: false, "未生效": false, "继续": false})
	}
}

// Windows 10 and 11 before 24H2 take no permission for the name, and 24H2 may
// not tell: the page has nothing to say about one then. The real service lists
// neither such a permission nor one that was never asked for.
func TestWiFiPurposeOnWindows(t *testing.T) {
	const purpose = "需要读取 Wi-Fi 名称，Windows 把它归在「位置」里。"
	for _, c := range []struct {
		state perm.State // "" for none
		shown bool
	}{
		{"", false},
		{perm.NotNeeded, false},
		{perm.Allowed, false},
		{perm.NotAsked, true},
		{perm.Blocked, true},
	} {
		v := newWiFiView(t, env.FormDesktop, func(v *wifiView) {
			v.e.Mac, v.e.Windows = false, true
			v.api = envtest.NewPerms()
			v.e.API = v.api
			if c.state != "" {
				v.api.SetPermission(perm.Location, c.state, false)
			}
		})
		v.shows("state "+string(c.state), map[string]bool{purpose: c.shown, wifiAddLabel: true})
		v.setRules(model.SSIDRule{SSID: "Home-5G", SubscriptionID: "s1"})
		v.settle()
		v.shows("with a rule, state "+string(c.state), map[string]bool{purpose: false})
	}
}

// Without the tools or with an error of the system, no permission helps: the
// form says that the name cannot be read, and has no button for it. Before the
// first connection iOS has another reason.
func TestWiFiRuleUnreadable(t *testing.T) {
	const connect = "先连接一次，才能读取 Wi-Fi 名称"
	v := newWiFiView(t, env.FormDesktop, func(v *wifiView) {
		v.api = envtest.NewPerms()
		v.e.API = v.api
		v.e.Mac, v.e.Linux = false, true
		v.api.FailWiFi(true)
	})
	v.add()
	v.shows("unreadable", map[string]bool{wifiUnread: true, connect: false, "打开系统设置": false, "继续": false, "重试": false})
	typeInto(t, v.Tester, wifiName, "Cafe")
	v.settle()
	v.rules("typed", model.SSIDRule{SSID: "Cafe", SubscriptionID: "s1"})
	v.api.FailWiFi(false)
	v.add()
	v.shows("readable again", map[string]bool{wifiUnread: false})

	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	mobile.SetLook(mobile.Cupertino)
	v = newWiFiView(t, env.FormTablet, func(v *wifiView) {
		v.api = envtest.NewPerms()
		v.e.API = v.api
		v.e.Mobile, v.e.Mac = true, false
		v.api.SetWiFi("Home-5G", true)
	})
	v.add()
	if !v.open() {
		t.Fatal("no form")
	}
	v.shows("never connected", map[string]bool{wifiUnread: false})
	if n := strings.Count(strings.Join(v.Texts(), "\n"), connect); n != 2 { // under 添加规则… and in the form
		t.Errorf("never connected: %d times %q", n, connect)
	}
}

// While the system asks, 添加规则… turns, and a second press calls it off:
// nothing opens then. Nor does it on another page.
func TestWiFiRuleCalledOff(t *testing.T) {
	for _, leave := range []bool{false, true} {
		var steps []func()
		v := newWiFiView(t, env.FormDesktop, func(v *wifiView) {
			v.e.RunThen = func(job func() error, done func(error)) {
				steps = append(steps, func() {
					var err error
					if job != nil {
						err = job()
					}
					if done != nil {
						done(err)
					}
				})
			}
		})
		step := func() {
			if len(steps) == 0 {
				t.Fatal("nothing to do")
			}
			next := steps[0]
			steps = steps[1:]
			next()
			v.Frame()
		}
		steps = nil
		v.add()
		step() // it lacks the permission
		v.api.SetWaiting(perm.Location, true)
		v.Frame()
		v.shows("asking", map[string]bool{"等待系统授权…": true})
		if leave {
			v.p.Hidden()
		} else {
			v.add()
			if calls := v.api.Calls(); !slices.Equal(calls, []string{"cancel location"}) {
				t.Errorf("a second press did %q", calls)
			}
			v.api.Answer = func(app.Permission, app.PermissionOp) error { return app.ErrAuthCanceled }
		}
		v.api.SetWaiting(perm.Location, false)
		for len(steps) > 0 {
			step()
		}
		v.settle()
		v.shows("called off", map[string]bool{wifiAddLabel: true, "等待系统授权…": false})
		if v.open() {
			t.Errorf("leave %v: the form opened", leave)
		}
		v.rules("called off")
	}
}

// A phone has the same form, and iOS says when it switches and why it cannot
// tell the name yet. No permission has a part in it.
func TestWiFiRulesOnIOS(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	mobile.SetLook(mobile.Cupertino)
	const connect = "先连接一次，才能读取 Wi-Fi 名称"
	for _, form := range []env.Form{env.FormPhone, env.FormTablet} {
		v := newWiFiView(t, form, func(v *wifiView) {
			v.api = envtest.NewPerms()
			v.e.API = v.api
			v.e.Mobile, v.e.Mac, v.e.Phone = true, false, form == env.FormPhone
			v.api.SetWiFi("Home-5G", true)
		})
		v.shows("not connected yet", map[string]bool{"打开 Lanflow 时才会切换": true, connect: true, wifiPurposeOf: false})
		v.api.SetWiFi("Home-5G", false)
		v.Frame()
		v.shows("connected before", map[string]bool{connect: false})
		v.add()
		if got := v.name(); got != "Home-5G" {
			t.Errorf("form %d: the name is %q", form, got)
		}
		v.submit()
		v.rules("added", model.SSIDRule{SSID: "Home-5G", SubscriptionID: "s1"})
		v.shows("added", map[string]bool{"当前网络": true, "未生效": false})
		if calls := v.api.Calls(); len(calls) > 0 {
			t.Errorf("form %d: asked %q", form, calls)
		}
	}
}

// Android shows none of it, also in the search, and leaves the rules that came
// from another device alone.
func TestWiFiRulesNotOnAndroid(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	mobile.SetLook(mobile.Material)
	rule := model.SSIDRule{SSID: "Office", SubscriptionID: "s1"}
	for _, form := range []env.Form{env.FormPhone, env.FormTablet} {
		v := newWiFiView(t, form, func(v *wifiView) {
			v.e.Mobile, v.e.Mac, v.e.Phone = true, false, form == env.FormPhone
			v.setRules(rule)
		})
		v.shows("android", map[string]bool{"延迟测试": true, "按 Wi-Fi 切换订阅": false, "Office": false, wifiAddLabel: false, "其他网络": false})
		v.rules("android", rule)
		if err := app.EditSettings(v.api, func(s *model.Settings) { s.DelayTimeoutMs = 3000 }); err != nil {
			t.Fatal(err)
		}
		v.rules("after another change", rule)
	}
	for _, android := range []bool{false, true} {
		look := mobile.Cupertino
		if android {
			look = mobile.Material
		}
		mobile.SetLook(look)
		e, _ := testEnv(envtest.NewPerms().Fake)
		e.Mobile = true
		p := New(e)
		p.query = "ssid"
		found := ui.NewTester(p.View, 1000, 900).HasText("其他网络")
		if found == android {
			t.Errorf("android %v: the search finds it: %v", android, found)
		}
	}
}

// What the permission is for names where the system files it.
func TestWiFiPurpose(t *testing.T) {
	for _, tc := range []struct {
		name  string
		os    func(e *env.Env)
		where string
	}{
		{"macOS", func(*env.Env) {}, "macOS"},
		{"Windows", func(e *env.Env) { e.Mac = false }, "Windows"},
		{"Linux", func(e *env.Env) { e.Mac, e.Linux = false, true }, ""},
	} {
		v := newWiFiView(t, env.FormDesktop, func(v *wifiView) { tc.os(v.e) })
		got := ""
		for _, text := range v.Texts() {
			if strings.HasPrefix(text, "需要读取 Wi-Fi 名称，") {
				got = text
			}
		}
		if (got != "") != (tc.where != "") || !strings.Contains(got, tc.where) {
			t.Errorf("%s: %q", tc.name, got)
		}
	}
}

// manySubs is the service with n subscriptions, 机场 01 on.
type manySubs struct {
	*envtest.Perms
	n int
}

func (m manySubs) Subscriptions() (subs []model.Subscription) {
	for i := range m.n {
		id := fmt.Sprintf("%02d", i+1)
		subs = append(subs, model.Subscription{ID: "m" + id, Name: "机场 " + id})
	}
	return subs
}

// With many subscriptions 切换到 of the form is searched, in every layout; with
// eight it is a menu.
func TestWiFiRuleManySubs(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	mobile.SetLook(mobile.Cupertino)
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		for _, n := range []int{8, 20} {
			v := newWiFiView(t, form, func(v *wifiView) {
				v.api.SetPermission(perm.Location, perm.Allowed, false)
				v.e.API = manySubs{v.api, n}
				v.e.Mobile, v.e.Mac, v.e.Phone = form != env.FormDesktop, form == env.FormDesktop, form == env.FormPhone
			})
			v.add()
			want := "m07"
			if n == 8 {
				chooseOption(t, v.Tester, "切换到", "机场 07")
			} else {
				want = "m17"
				v.press(ui.RolePopUpButton, "切换到")
				if len(v.Menu()) > 0 {
					t.Errorf("form %d: a menu of %q", form, v.Menu())
				}
				v.press(ui.RoleTextField, "搜索")
				v.Type("17")
				v.settle()
				if _, ok := v.AccessByRole(ui.RoleRadio, "机场 16"); ok {
					t.Errorf("form %d: “17” finds 机场 16", form)
				}
				v.press(ui.RoleRadio, "机场 17")
			}
			v.settle()
			v.submit()
			v.rules(fmt.Sprintf("form %d, %d", form, n), model.SSIDRule{SSID: "Home-5G", SubscriptionID: want})
		}
	}
}
