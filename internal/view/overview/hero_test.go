package overview

import (
	"errors"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// connAPI is the fake API that notes what starts and stops the core, and
// reports the status a test sets.
type connAPI struct {
	*fake.Fake
	calls  []string
	status func(st *model.Status)
	start  func() error // in place of the fake's
	port   int
}

func (a *connAPI) Status() model.Status {
	st := a.Fake.Status()
	if a.status != nil {
		a.status(&st)
	}
	return st
}

func (a *connAPI) StartCore() error {
	a.calls = append(a.calls, "start")
	if a.start != nil {
		return a.start()
	}
	return a.Fake.StartCore()
}

func (a *connAPI) StopCore() error {
	a.calls = append(a.calls, "stop")
	return a.Fake.StopCore()
}

func (a *connAPI) CancelStart() error {
	a.calls = append(a.calls, "cancel")
	return nil
}

func (a *connAPI) SetSystemProxy(on bool) error {
	a.calls = append(a.calls, "proxy")
	return a.Fake.SetSystemProxy(on)
}

func (a *connAPI) SetTUN(on bool) error {
	a.calls = append(a.calls, "tun")
	return a.Fake.SetTUN(on)
}

func (a *connAPI) SuggestPort() (int, error) { return a.port, nil }

func newConn(t *testing.T, form env.Form) (*connAPI, *env.Env, *rec, *Page, *ui.Tester) {
	t.Helper()
	api := &connAPI{Fake: fake.NewInstant(), port: 7892}
	e, r := testEnv(api.Fake)
	e.API = api
	e.SetForm(form)
	p := New(e)
	tt := ui.NewTester(envtest.Themed(form, p.View), 966, 780)
	tt.SetScale(0.1) // fewer pixels to fill, which is slow under the race detector
	tt.Frame()
	return api, e, r, p, tt
}

func bigSwitch(t *testing.T, tt *ui.Tester, name string) ui.AccessInfo {
	t.Helper()
	sw, ok := tt.AccessByRole(ui.RoleSwitch, name)
	if !ok {
		t.Fatalf("no switch %q: %q", name, tt.Texts())
	}
	return sw
}

func tapSwitch(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	b := bigSwitch(t, tt, name).Bounds
	tt.ClickAt(b.X+b.W/2, b.Y+b.H/2)
	tt.Frame()
}

// TestConnectStates: each state of specs/ui-redesign §8.1 has its words, its
// dot and its place of the switch, and a tap while connecting calls it off. The
// tablet is an iPad (TestAndroidTabletHasNoCapture).
func TestConnectStates(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	for _, tc := range []struct {
		name   string
		status func(st *model.Status)
		form   env.Form
		texts  []string
		gone   []string
		dot    func(k *env.TokenSet) ui.Color
		sw     string // on, off, or mixed
		tap    string
	}{
		{"off", func(st *model.Status) { st.Core, st.SystemProxy = model.CoreStopped, false }, env.FormDesktop,
			[]string{"未连接", "切换节点"}, []string{"出口 IP", "已运行", "组织", "再点一次可取消", "打开系统代理"},
			func(k *env.TokenSet) ui.Color { return k.Muted }, "off", "start"},
		{"connecting", func(st *model.Status) { st.Core, st.SystemProxy = model.CoreStarting, false }, env.FormDesktop,
			[]string{"正在连接…", "再点一次可取消"}, []string{"出口 IP", "已连接"},
			func(k *env.TokenSet) ui.Color { return k.Nav }, "mixed", "cancel"},
		{"on", nil, env.FormDesktop,
			[]string{"已连接", "出口 IP", "45.76.211.38", "已运行", "组织", "Vultr"}, []string{"打开系统代理", "再点一次可取消"},
			func(k *env.TokenSet) ui.Color { return k.Ok }, "on", "stop"},
		{"idle", func(st *model.Status) { st.SystemProxy, st.TUN = false, false }, env.FormDesktop,
			[]string{"没有应用走代理", "打开系统代理"}, []string{"已连接", "出口 IP", "组织"},
			func(k *env.TokenSet) ui.Color { return k.Warn }, "on", "stop"},
		{"on a tablet", func(st *model.Status) { st.SystemProxy, st.TUN = false, false }, env.FormTablet,
			[]string{"已连接", "嗅探", "抓包"}, []string{"没有应用走代理", "打开系统代理", "系统代理", "TUN 模式"},
			func(k *env.TokenSet) ui.Color { return k.Ok }, "on", "stop"},
		{"error", func(st *model.Status) {
			st.Core, st.CoreError, st.SystemProxy = model.CoreError, "exit status 1\nmore", false
		}, env.FormDesktop,
			[]string{"连接失败", "exit status 1", "查看日志", "重试"}, []string{"切换节点", "换端口"},
			func(k *env.TokenSet) ui.Color { return k.Bad }, "off", "start"},
		{"missing", func(st *model.Status) { st.Core, st.SystemProxy = model.CoreMissing, false }, env.FormDesktop,
			[]string{"连接失败", "Mihomo 内核文件不存在或无法执行", "选择内核文件", "下载内核"}, []string{"重试"},
			func(k *env.TokenSet) ui.Color { return k.Bad }, "off", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mobile.SetLook(mobile.Automatic)
			if tc.form == env.FormTablet {
				mobile.SetLook(mobile.Cupertino)
			}
			api, _, r, p, _ := newConn(t, tc.form)
			api.status = tc.status
			var k *env.TokenSet
			tt := ui.NewTester(envtest.Themed(tc.form, func(c *ui.Context) { k = env.Tokens(c); p.View(c) }), 966, 780)
			tt.Frame()
			tt.Frame()
			for _, s := range tc.texts {
				if !tt.HasText(s) {
					t.Errorf("no %q: %q", s, tt.Texts())
				}
			}
			for _, s := range tc.gone {
				if tt.HasText(s) {
					t.Errorf("%q shows: %q", s, tt.Texts())
				}
			}
			label, _ := tt.Find(tc.texts[0])
			// The dot is before the label, a gap of 8 between.
			got := tt.Image().RGBAAt(int(label.X)-12, int(label.Y+label.H/2))
			tt.SetScale(0.1) // no more images (newConn)
			want := tc.dot(k)
			near := func(a, b uint8) bool { return max(a, b)-min(a, b) < 4 }
			if tc.sw != "mixed" && !(near(got.R, want.R) && near(got.G, want.G) && near(got.B, want.B)) { // mixed: it breathes
				t.Errorf("dot %v, want %v", got, want)
			}
			name := "内核开关"
			if tc.form == env.FormTablet {
				name = "断开 VPN"
			}
			sw := bigSwitch(t, tt, name)
			state := "off"
			if sw.Mixed {
				state = "mixed"
			} else if sw.Checked {
				state = "on"
			}
			if state != tc.sw {
				t.Errorf("the switch is %s, want %s", state, tc.sw)
			}
			tapSwitch(t, tt, name)
			var want2 []string
			if tc.tap != "" {
				want2 = []string{tc.tap}
			}
			if !slices.Equal(api.calls, want2) {
				t.Errorf("a tap called %q, want %q", api.calls, want2)
			}
			if len(r.toasts) != 0 {
				t.Errorf("toasts %q", r.toasts)
			}
		})
	}
}

// TestConnectOnlyStartsCore: the big switch starts and stops the core and
// leaves the system proxy and TUN to theirs.
func TestConnectOnlyStartsCore(t *testing.T) {
	api, _, r, _, tt := newConn(t, env.FormDesktop)
	if err := api.Fake.StopCore(); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tapSwitch(t, tt, "内核开关")
	st := api.Status()
	if !slices.Equal(api.calls, []string{"start"}) || env.ConnStateOf(st, false) != env.ConnIdle || !tt.HasText("没有应用走代理") {
		t.Fatalf("calls %q, status %+v, texts %q", api.calls, st, tt.Texts())
	}
	if err := tt.Click("打开系统代理"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !api.Status().SystemProxy || !tt.HasText("已连接") || tt.HasText("打开系统代理") {
		t.Fatalf("after 打开系统代理: %q", tt.Texts())
	}
	tapSwitch(t, tt, "内核开关")
	if st := api.Status(); st.Core != model.CoreStopped || st.SystemProxy || !tt.HasText("未连接") {
		t.Fatalf("after switching off: %+v, %q", st, tt.Texts())
	}
	if !slices.Equal(api.calls, []string{"start", "proxy", "stop"}) || len(r.toasts) != 0 {
		t.Errorf("calls %q, toasts %q", api.calls, r.toasts)
	}
}

// TestPortConflict: with the port taken, 换端口 saves the free one it names
// and connects.
func TestPortConflict(t *testing.T) {
	api, _, r, _, tt := newConn(t, env.FormDesktop)
	if err := api.Fake.StopCore(); err != nil {
		t.Fatal(err)
	}
	taken := api.Settings().MixedPort
	failed := false
	api.start = func() error {
		if api.Settings().MixedPort == taken {
			failed = true
			return nil
		}
		failed = false
		return api.Fake.StartCore()
	}
	api.status = func(st *model.Status) {
		if failed {
			st.Core, st.CoreError, st.CoreErrorKind = model.CoreError, "代理端口 7890 已被其他程序占用（可能是另一款代理软件）。请在「设置 › 代理」中换一个端口，或先退出占用它的程序", model.CoreErrorPort
		}
	}
	tt.Frame()
	tapSwitch(t, tt, "内核开关")
	for _, s := range []string{"连接失败", "代理端口 7890 已被其他程序占用（可能是另一款代理软件）", "可改用 7892，或退出占用它的程序"} {
		if !tt.HasText(s) {
			t.Fatalf("no %q: %q", s, tt.Texts())
		}
	}
	if err := tt.Click("换端口"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if st := api.Status(); st.Core != model.CoreRunning || api.Settings().MixedPort != 7892 {
		t.Fatalf("core %v, port %d", st.Core, api.Settings().MixedPort)
	}
	if tt.HasText("连接失败") || !slices.Equal(api.calls, []string{"start", "start"}) || len(r.toasts) != 0 {
		t.Errorf("calls %q, toasts %q, texts %q", api.calls, r.toasts, tt.Texts())
	}
}

// TestCancelAndConnectAgain: a start called off and asked for again at once
// is not lost, and none of it waits for Env.Run.
func TestCancelAndConnectAgain(t *testing.T) {
	api, e, r, p, tt := newConn(t, env.FormDesktop)
	if err := api.Fake.StopCore(); err != nil {
		t.Fatal(err)
	}
	e.Run = func(func() error, string) { t.Error("through Env.Run, which waits for deletions") }
	var jobs []func()
	e.Go = func(fn func()) { jobs = append(jobs, fn) }
	starting := false
	api.status = func(st *model.Status) {
		if starting {
			st.Core = model.CoreStarting
		}
	}
	tt.Frame()
	tapSwitch(t, tt, "内核开关") // jobs[0] starts
	starting = true
	tt.Frame()
	if !tt.HasText("正在连接…") {
		t.Fatalf("not connecting: %q", tt.Texts())
	}
	tapSwitch(t, tt, "内核开关") // jobs[1] calls it off
	if !tt.HasText("未连接") || tt.HasText("再点一次可取消") {
		t.Fatalf("not called off: %q", tt.Texts())
	}
	tapSwitch(t, tt, "内核开关") // jobs[2] starts again
	if len(jobs) != 3 || !tt.HasText("正在连接…") {
		t.Fatalf("%d jobs, %q", len(jobs), tt.Texts())
	}
	jobs[1]()
	starting = false
	jobs[0]()
	jobs[2]()
	tt.Frame()
	if !slices.Equal(api.calls, []string{"cancel", "start", "start"}) || !p.link.goal || p.link.starting+p.link.stopping != 0 {
		t.Errorf("calls %q, %+v", api.calls, &p.link)
	}
	if api.Status().Core != model.CoreRunning || len(r.toasts) != 0 {
		t.Errorf("core %v, toasts %q", api.Status().Core, r.toasts)
	}
}

// TestConnectHaptics: what the user started is felt as it ends, not a stop.
func TestConnectHaptics(t *testing.T) {
	var felt []env.HapticKind
	defer env.CatchHaptics(func(k env.HapticKind) { felt = append(felt, k) })()
	api, _, _, _, tt := newConn(t, env.FormTablet)
	tapSwitch(t, tt, "断开 VPN")
	tapSwitch(t, tt, "连接 VPN")
	tapSwitch(t, tt, "断开 VPN")
	api.start = func() error {
		api.status = func(st *model.Status) { st.Core = model.CoreError }
		return nil
	}
	tapSwitch(t, tt, "连接 VPN")
	if !slices.Equal(felt, []env.HapticKind{env.HapticSuccess, env.HapticError}) {
		t.Errorf("felt %v", felt)
	}
}

// TestSlowSwitch: a slow switch says what it is doing, takes no tap
// meanwhile, and then says what it did before.
func TestSlowSwitch(t *testing.T) {
	api, e, r, _, tt := newConn(t, env.FormDesktop)
	if err := api.Fake.InstallTUNHelper(); err != nil {
		t.Fatal(err)
	}
	var jobs []func()
	e.RunThen = func(job func() error, done func(error)) {
		if job == nil {
			done(nil)
			return
		}
		jobs = append(jobs, func() { done(job()) })
	}
	tt.Frame()
	if !tt.HasText("接管全部流量") {
		t.Fatalf("no note: %q", tt.Texts())
	}
	tapSwitch(t, tt, "TUN 模式开关")
	tapSwitch(t, tt, "TUN 模式开关")
	if len(jobs) != 1 || !tt.HasText("正在开启…") || tt.HasText("接管全部流量") {
		t.Fatalf("%d jobs: %q", len(jobs), tt.Texts())
	}
	jobs[0]()
	tt.Frame()
	if !api.Status().TUN || !tt.HasText("接管全部流量") || tt.HasText("正在开启…") || len(r.toasts) != 0 {
		t.Errorf("TUN %v, toasts %q: %q", api.Status().TUN, r.toasts, tt.Texts())
	}
}

// TestTUNHelper: turning TUN on asks before the helper is installed, or
// replaced where another version's is.
func TestTUNHelper(t *testing.T) {
	for _, reinstall := range []bool{false, true} {
		api, e, _, _, tt := newConn(t, env.FormDesktop)
		title, note := "安装权限组件", "首次开启需安装权限组件"
		if reinstall {
			title, note = "重新安装权限组件", "需要重新安装权限组件"
		}
		if reinstall {
			api.SetHelperStale()
		}
		asked := ""
		e.Confirm = func(title, _, _ string, _ bool, onOK func()) { asked = title; onOK() }
		tt.Frame()
		if !tt.HasText(note) {
			t.Errorf("no %q: %q", note, tt.Texts())
		}
		tapSwitch(t, tt, "TUN 模式开关")
		if asked != title || !api.Status().TUN {
			t.Errorf("asked %q, TUN %v", asked, api.Status().TUN)
		}
	}
}

// TestTabletSwitches: 嗅探 is a setting; 抓包 decrypts, once its page set up
// what that needs. That is on an iPad: Android has no 抓包
// (TestAndroidTabletHasNoCapture).
func TestTabletSwitches(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	mobile.SetLook(mobile.Cupertino)
	api, _, r, _, tt := newConn(t, env.FormTablet)
	was := api.Settings().Sniffer.Enable
	tapSwitch(t, tt, "嗅探")
	if api.Settings().Sniffer.Enable == was {
		t.Error("嗅探 changed nothing")
	}
	set := api.CaptureStatus().Settings
	set.Acknowledged, set.Domains = false, []string{"example.com"}
	if err := api.SaveCaptureSettings(set); err != nil {
		t.Fatal(err)
	}
	tapSwitch(t, tt, "抓包")
	if !slices.Equal(r.nav, []string{"capture:"}) || api.CaptureStatus().Enabled {
		t.Fatalf("nav %q, decrypting %v", r.nav, api.CaptureStatus().Enabled)
	}
	set.Acknowledged = true
	if err := api.SaveCaptureSettings(set); err != nil {
		t.Fatal(err)
	}
	if err := api.InstallCACert(); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tapSwitch(t, tt, "抓包")
	if len(r.nav) != 1 || !api.CaptureStatus().Enabled {
		t.Errorf("nav %q, decrypting %v", r.nav, api.CaptureStatus().Enabled)
	}
}

// TestAndroidTabletHasNoCapture: an Android tablet has no 抓包, and the mode's
// card takes its place.
func TestAndroidTabletHasNoCapture(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	for _, w := range []int{656, 732, 966} {
		width := map[mobile.Look]float32{}
		for _, look := range []mobile.Look{mobile.Cupertino, mobile.Material} {
			mobile.SetLook(look)
			_, _, _, _, tt := newConn(t, env.FormTablet)
			tt.SetSize(w, 780)
			tt.Frame()
			tt.Frame()
			bigSwitch(t, tt, "嗅探")
			if _, ok := tt.AccessByRole(ui.RoleSwitch, "抓包"); ok != (look == mobile.Cupertino) {
				t.Errorf("%d, look %v: 抓包 %v", w, look, ok)
			}
			mode, ok := tt.Access("模式")
			if !ok {
				t.Fatalf("%d, look %v: no modes: %q", w, look, tt.Texts())
			}
			width[look] = mode.Bounds.W
		}
		if width[mobile.Material] < width[mobile.Cupertino]+50 {
			t.Errorf("%d: the modes are %v wide, %v beside 抓包", w, width[mobile.Material], width[mobile.Cupertino])
		}
	}
}

// TestTabletSwitchesAsk: both ask about the keychain where the core needs it to
// be reloaded, and are done then; a no is not told as a failure.
func TestTabletSwitchesAsk(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	mobile.SetLook(mobile.Cupertino)
	for name, on := range map[string]func(a *envtest.Locked) bool{
		"嗅探": func(a *envtest.Locked) bool { return a.Settings().Sniffer.Enable },
		"抓包": func(a *envtest.Locked) bool { return a.CaptureStatus().Enabled },
	} {
		a := envtest.NewLocked()
		set := a.CaptureStatus().Settings
		set.Acknowledged, set.Domains = true, []string{"example.com"}
		if err := errors.Join(a.SaveCaptureSettings(set), a.InstallCACert()); err != nil {
			t.Fatal(err)
		}
		e, r := testEnv(a.Fake)
		e.API = a
		e.SetForm(env.FormTablet)
		asked := 0
		e.Confirm = func(_, _, _ string, _ bool, ok func()) { asked++; ok() }
		p := New(e)
		tt := ui.NewTester(envtest.Themed(env.FormTablet, p.View), 966, 780)
		tt.Frame()
		was := on(a)
		a.Ask = a.Refuse
		tapSwitch(t, tt, name)
		if asked != 1 || on(a) != was || len(p.turning) != 0 || !slices.Equal(r.toasts, []string{"钥匙串没有授权"}) {
			t.Fatalf("%s, a no: asked %d times, changed %v, turning %v, told %q", name, asked, on(a) != was, p.turning, r.toasts)
		}
		a.Ask = nil
		tapSwitch(t, tt, name)
		if asked != 2 || on(a) == was || len(p.turning) != 0 || len(r.toasts) != 1 {
			t.Errorf("%s, a yes: asked %d times, changed %v, turning %v, told %q", name, asked, on(a) != was, p.turning, r.toasts)
		}
	}
}
