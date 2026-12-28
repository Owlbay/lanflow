package overview

import (
	"errors"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/core"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// vpnAPI is a phone whose VPN the user has to allow, and counts the starts
// that came to something.
type vpnAPI struct {
	*envtest.Perms
	starts int
	core   func(st *model.Status)
}

func (a *vpnAPI) StartCore() error {
	err := a.Perms.StartCore()
	if err == nil {
		a.starts++
	}
	return err
}

func (a *vpnAPI) Status() model.Status {
	st := a.Perms.Status()
	if a.core != nil {
		a.core(&st)
	}
	return st
}

// vpnPage is 概览 of a phone that is not connected, its VPN at state. What is
// done off the UI thread waits in jobs, for run.
type vpnPage struct {
	t    *testing.T
	api  *vpnAPI
	e    *env.Env
	r    *rec
	p    *Page
	tt   *ui.Tester
	jobs []func()
}

func newVPNPage(t *testing.T, form env.Form, state perm.State) *vpnPage {
	t.Helper()
	v := &vpnPage{t: t, api: &vpnAPI{Perms: envtest.NewPerms()}}
	if err := v.api.StopCore(); err != nil {
		t.Fatal(err)
	}
	v.api.SetPermission(perm.VPN, state, false)
	v.open(form)
	return v
}

func (v *vpnPage) open(form env.Form) {
	v.e, v.r = testEnv(fake.NewInstant())
	v.e.API = v.api
	v.e.SetForm(form)
	v.e.Go = func(fn func()) { v.jobs = append(v.jobs, fn) }
	v.p = New(v.e)
	v.tt = ui.NewTester(envtest.Themed(form, v.p.View), 430, 900)
	v.tt.SetScale(0.1)
	v.tt.Frame()
}

// run does the i-th job, once.
func (v *vpnPage) run(i int) {
	v.t.Helper()
	if i >= len(v.jobs) || v.jobs[i] == nil {
		v.t.Fatalf("no job %d of %d", i, len(v.jobs))
	}
	fn := v.jobs[i]
	v.jobs[i] = nil
	fn()
	v.tt.Frame()
}

// all does every job there is, and those that come of them.
func (v *vpnPage) all() {
	v.t.Helper()
	for i := 0; i < len(v.jobs); i++ {
		if v.jobs[i] != nil {
			v.run(i)
		}
	}
}

func (v *vpnPage) shows(texts ...string) {
	v.t.Helper()
	for _, s := range texts {
		if !v.tt.HasText(s) {
			v.t.Errorf("no %q: %q", s, v.tt.Texts())
		}
	}
}

func (v *vpnPage) hides(texts ...string) {
	v.t.Helper()
	for _, s := range texts {
		if v.tt.HasText(s) {
			v.t.Errorf("shows %q: %q", s, v.tt.Texts())
		}
	}
}

const (
	vpnFirst   = "首次连接，系统会询问是否允许 VPN。流量在本机处理。"
	vpnWaiting = "等待你允许 VPN"
	vpnRefused = "没有允许 VPN，无法连接"
	vpnManaged = "设备管理策略不允许添加 VPN"
)

// requests are the prompts among the calls.
func requests(calls []string) (n int) {
	for _, c := range calls {
		if c == "request vpn" {
			n++
		}
	}
	return n
}

// How the connection card says it, before anybody clicks.
func TestVPNStates(t *testing.T) {
	for state, want := range map[perm.State]struct{ has, not []string }{
		perm.NotAsked:   {[]string{"未连接", vpnFirst}, []string{vpnRefused, "重试", "查看日志"}},
		perm.Allowed:    {[]string{"未连接", "切换节点"}, []string{vpnFirst, vpnRefused, "重试"}},
		perm.Unknown:    {[]string{"未连接", "切换节点"}, []string{vpnFirst, vpnRefused}},
		perm.Denied:     {[]string{"未连接", vpnRefused, "重试"}, []string{vpnFirst, "查看日志", "连接失败"}},
		perm.Restricted: {[]string{"未连接", vpnManaged}, []string{vpnFirst, "重试", "查看日志"}},
	} {
		for _, form := range []env.Form{env.FormPhone, env.FormTablet} {
			v := newVPNPage(t, form, state)
			v.shows(want.has...)
			v.hides(want.not...)
			if sw := bigSwitch(t, v.tt, "连接 VPN"); sw.Disabled != (state == perm.Restricted) {
				t.Errorf("%s: disabled %v", state, sw.Disabled)
			}
		}
	}

	// An older error is not what keeps it from connecting now.
	v := newVPNPage(t, env.FormPhone, perm.Denied)
	v.api.core = func(st *model.Status) { st.Core, st.CoreError = model.CoreError, "boom" }
	v.tt.Frame()
	v.shows(vpnRefused)
	v.hides("boom", "查看日志")

	// That the user could not be asked is (app: a widget or a tile).
	for _, state := range []perm.State{perm.NotAsked, perm.Unknown} {
		v := newVPNPage(t, env.FormPhone, state)
		v.api.core = func(st *model.Status) { st.Core, st.CoreError = model.CoreError, "boom" }
		v.tt.Frame()
		v.shows("boom", "重试")
	}

	// A computer has nothing to allow.
	api, _, _, _, tt := newConn(t, env.FormDesktop)
	_ = api.Fake.StopCore()
	api.SetPermission(perm.VPN, perm.NotAsked, false)
	if tt.Frame(); tt.HasText(vpnFirst) {
		t.Error("asks on a computer")
	}
}

// A click asks once, waits, and connects upon a yes.
func TestVPNAllowed(t *testing.T) {
	v := newVPNPage(t, env.FormPhone, perm.NotAsked)
	v.api.Answer = func(app.Permission, app.PermissionOp) error {
		v.api.SetWaiting(perm.VPN, true)
		v.tt.Frame()
		v.shows(vpnWaiting, "再点一次可取消")
		v.hides("未连接", "正在连接…", vpnFirst)
		if sw := bigSwitch(t, v.tt, "连接 VPN"); !sw.Mixed {
			t.Errorf("the switch is not on its way: %+v", sw)
		}
		v.api.SetWaiting(perm.VPN, false)
		return nil
	}
	tapSwitch(t, v.tt, "连接 VPN")
	v.all()
	v.shows("已连接")
	if n := requests(v.api.Calls()); n != 1 || v.api.starts != 1 || len(v.r.toasts) != 0 {
		t.Errorf("asked %d times, %d starts, toasts %q", n, v.api.starts, v.r.toasts)
	}
}

// A no shows on the card, with 重试 and nothing else, and is asked about again
// only by a click.
func TestVPNRefused(t *testing.T) {
	v := newVPNPage(t, env.FormPhone, perm.NotAsked)
	v.api.Answer = func(app.Permission, app.PermissionOp) error {
		v.api.SetPermission(perm.VPN, perm.Denied, false)
		return &app.AuthError{Permission: perm.VPN, State: perm.Denied}
	}
	tapSwitch(t, v.tt, "连接 VPN")
	v.all()
	v.shows("未连接", vpnRefused, "重试")
	v.hides("查看日志", "连接失败", vpnFirst)
	if n := requests(v.api.Calls()); n != 1 || v.api.starts != 0 || len(v.r.toasts) != 0 {
		t.Errorf("asked %d times, %d starts, toasts %q", n, v.api.starts, v.r.toasts)
	}
	v.api.SetPermission(perm.VPN, perm.Allowed, false) // later, elsewhere
	v.e.ResumePermitted()
	v.all()
	if v.api.starts != 0 {
		t.Error("connected without a click")
	}
	v.api.SetPermission(perm.VPN, perm.Denied, false)
	v.api.Answer = nil
	v.tt.Frame()
	tap(t, v.tt, "重试")
	v.all()
	v.shows("已连接")
	if n := requests(v.api.Calls()); n != 1 || v.api.starts != 1 {
		t.Errorf("asked %d times, %d starts", n, v.api.starts)
	}
}

// Calling it off while the system asks: the switch goes back at once, and a
// yes that comes all the same starts nothing.
func TestVPNCalledOff(t *testing.T) {
	for name, late := range map[string]error{"taken back": app.ErrAuthCanceled, "allowed too late": nil} {
		t.Run(name, func(t *testing.T) {
			v := newVPNPage(t, env.FormPhone, perm.NotAsked)
			v.api.Answer = func(app.Permission, app.PermissionOp) error {
				v.api.SetWaiting(perm.VPN, true)
				v.tt.Frame()
				tapSwitch(t, v.tt, "连接 VPN")
				v.shows("未连接")
				v.hides(vpnWaiting, "再点一次可取消")
				v.run(1)
				v.api.SetWaiting(perm.VPN, false)
				return late
			}
			tapSwitch(t, v.tt, "连接 VPN")
			v.all()
			v.shows("未连接")
			if calls := v.api.Calls(); !slices.Contains(calls, "cancel vpn") || v.api.starts != 0 || len(v.r.toasts) != 0 {
				t.Errorf("calls %q, %d starts, toasts %q", calls, v.api.starts, v.r.toasts)
			}
			if v.p.link.starting+v.p.link.stopping != 0 {
				t.Errorf("left with %d starts and %d stops", v.p.link.starting, v.p.link.stopping)
			}

			// Connecting again works.
			v.api.Answer = nil
			tapSwitch(t, v.tt, "连接 VPN")
			v.all()
			v.shows("已连接")
			if v.api.starts != 1 {
				t.Errorf("%d starts", v.api.starts)
			}
		})
	}
}

// The start had begun as the tap to call it off came: the VPN goes down again.
func TestVPNCalledOffTooLate(t *testing.T) {
	v := newVPNPage(t, env.FormPhone, perm.Allowed)
	tapSwitch(t, v.tt, "连接 VPN") // jobs[0] starts
	tapSwitch(t, v.tt, "连接 VPN") // jobs[1] calls it off
	v.run(1)
	v.run(0)
	v.all()
	v.shows("未连接")
	if st := v.api.Status(); st.Core != model.CoreStopped {
		t.Errorf("core %s", st.Core)
	}
}

// A widget or a tile has the app ask: the card shows it, and calls it off.
func TestVPNAskedFromOutside(t *testing.T) {
	v := newVPNPage(t, env.FormPhone, perm.NotAsked)
	v.api.SetWaiting(perm.VPN, true)
	v.tt.Frame()
	v.shows(vpnWaiting, "再点一次可取消")
	tapSwitch(t, v.tt, "连接 VPN")
	v.all()
	if calls := v.api.Calls(); !slices.Equal(calls, []string{"cancel vpn"}) {
		t.Errorf("calls %q", calls)
	}
}

// What went wrong with asking is no refusal, and is notified.
func TestVPNAskFails(t *testing.T) {
	v := newVPNPage(t, env.FormPhone, perm.NotAsked)
	v.api.Answer = func(app.Permission, app.PermissionOp) error { return errors.New("no window") }
	var said []env.Note
	v.e.Notify = func(n env.Note) { said = append(said, n) }
	tapSwitch(t, v.tt, "连接 VPN")
	v.all()
	v.shows("未连接", vpnFirst)
	v.hides(vpnRefused)
	if len(said) != 1 || said[0].Title != "没能连接" || said[0].Raw != "no window" || said[0].Level != env.Attention || len(v.r.toasts) != 0 {
		t.Errorf("said %+v, toasts %q", said, v.r.toasts)
	}
}

// The card of a VPN configuration that iOS does not read has the reason, and
// iOS's own words behind 查看详情.
func TestVPNConfigFails(t *testing.T) {
	const raw = "Config: IPC failed"
	v := newVPNPage(t, env.FormPhone, perm.NotAsked)
	v.api.Answer = func(app.Permission, app.PermissionOp) error { return &core.VPNConfigError{Err: errors.New(raw)} }
	var said []env.Note
	v.e.Notify = func(n env.Note) { said = append(said, n) }
	tapSwitch(t, v.tt, "连接 VPN")
	v.all()
	if len(said) != 1 || said[0].Title != "没能连接" || said[0].Detail != "系统没能读取或保存 VPN 配置，请稍后重试。" || said[0].Raw != raw {
		t.Errorf("said %+v", said)
	}
}

// The guide's second step goes the same way: its button waits and calls off,
// and after a no 概览 has the reason, unless the user opened the guide.
func TestGuideVPN(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	for _, at := range []struct {
		look  mobile.Look
		say   string // the button of the system's prompt
		asked bool
	}{
		{mobile.Cupertino, "系统询问时点「允许」", false}, {mobile.Cupertino, "系统询问时点「允许」", true},
		{mobile.Material, "系统询问时点「确定」", false}, {mobile.Material, "系统询问时点「确定」", true},
	} {
		mobile.SetLook(at.look)
		asked := at.asked
		v := newVPNPage(t, env.FormPhone, perm.NotAsked)
		v.p.guide = guide{step: guideConnect, asked: asked}
		v.tt.Frame()
		v.shows(at.say)
		v.hides(vpnFirst)
		v.api.Answer = func(app.Permission, app.PermissionOp) error {
			v.api.SetWaiting(perm.VPN, true)
			v.tt.Frame()
			v.shows(vpnWaiting, "再点一次可取消")
			tap(t, v.tt, vpnWaiting)
			v.run(1)
			v.api.SetWaiting(perm.VPN, false)
			return app.ErrAuthCanceled
		}
		press := func() {
			t.Helper()
			a, ok := v.tt.AccessByRole(ui.RoleButton, "连接 VPN")
			if !ok {
				t.Fatalf("no button: %q", v.tt.Texts())
			}
			v.tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
			v.tt.Frame()
			v.all()
		}
		press()
		v.shows("跳过", "未连接")
		if calls := v.api.Calls(); !slices.Contains(calls, "cancel vpn") || v.api.starts != 0 {
			t.Errorf("calls %q, %d starts", calls, v.api.starts)
		}

		v.api.Answer = func(app.Permission, app.PermissionOp) error {
			v.api.SetPermission(perm.VPN, perm.Denied, false)
			return &app.AuthError{Permission: perm.VPN, State: perm.Denied}
		}
		press()
		v.shows(vpnRefused)
		if v.tt.HasText("跳过") != asked {
			t.Errorf("asked %v: %q", asked, v.tt.Texts())
		}

		v.api.Answer = nil
		if asked {
			press()
		} else {
			tap(t, v.tt, "重试")
			v.all()
		}
		v.shows("已连接", "下一步")
	}
}
