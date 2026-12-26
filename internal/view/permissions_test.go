package view

import (
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
	"lanflow/internal/view/settings"
)

func newPermSketch(t *testing.T, opts Options, w, h int) (*envtest.Perms, *Shell, *ui.Tester) {
	t.Helper()
	api := envtest.NewPerms()
	opts.Sync = true
	s := New(api, opts)
	t.Cleanup(s.Close)
	return api, s, newSketchTester(t, s.View, w, h)
}

// TestPermissionConfirmFocus: the question before the system prompts starts on
// 取消, Esc is 取消, and the focus goes back to what asked, a button of the
// page or the ⋯ of a menu.
func TestPermissionConfirmFocus(t *testing.T) {
	api, s, tt := newPermSketch(t, Options{Mac: true}, DefaultWidth, DefaultHeight)
	api.SetPermission(perm.Helper, perm.Allowed, false, perm.RegisterCore)
	s.navigate(env.Settings, env.OpenPermissions)
	tt.Frame()
	tt.Frame()
	focused := func() string {
		for _, a := range tt.AccessAll() {
			if a.Focused {
				return a.Name
			}
		}
		return ""
	}
	press := func(role ui.Role, name, described string) {
		t.Helper()
		for _, a := range tt.AccessAll() {
			if a.Role == role && a.Name == name && strings.Contains(a.Description, described) {
				tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
				tt.Frame()
				return
			}
		}
		t.Fatalf("no %v %q", role, name)
	}
	for _, tc := range []struct {
		role              ui.Role
		name, item, title string
	}{
		{ui.RoleButton, "切换…", "", "切换内核？"},
		{ui.RoleMenuButton, "更多", "卸载…", "卸载权限组件"},
	} {
		described := ""
		if tc.item != "" {
			described = "权限组件"
		}
		press(tc.role, tc.name, described)
		if tc.item != "" {
			if err := tt.ChooseMenuItem(tc.item); err != nil {
				t.Fatal(err)
			}
		}
		pass(tt, env.MotionDialogIn.Duration*2)
		tt.Frame()
		if !tt.HasText(tc.title) || focused() != "取消" {
			t.Fatalf("%s: the focus is on %q, %q", tc.title, focused(), tt.Texts())
		}
		tt.Key(0, ui.KeyEscape)
		for range 3 {
			pass(tt, env.MotionDialogIn.Duration*2)
			tt.Frame()
		}
		if tt.HasText(tc.title) || focused() != tc.name {
			t.Errorf("%s closed: the focus is on %q, want %q", tc.title, focused(), tc.name)
		}
	}
	if got := api.Calls(); slices.ContainsFunc(got, func(c string) bool { return c != "recheck" }) {
		t.Errorf("取消 asked the service for %q", got)
	}
}

// TestPermissionFocusMoves: as the control with the focus goes from 授权, what
// takes its place has it: the next thing to do, else the same permission's
// control in the other card. The focus that is elsewhere stays there.
func TestPermissionFocusMoves(t *testing.T) {
	type window struct {
		api *envtest.Perms
		s   *Shell
		tt  *ui.Tester
	}
	focused := func(w window) string { // name, and what it is of
		for _, a := range w.tt.AccessAll() {
			if a.Focused {
				return a.Name + " " + strings.ReplaceAll(a.Description, "更多\n", "")
			}
		}
		return ""
	}
	settle := func(w window) {
		for range 3 {
			pass(w.tt, env.MotionDialogIn.Duration*2)
			w.tt.Frame()
		}
	}
	want := func(w window, when, want string) {
		t.Helper()
		settle(w)
		if got := focused(w); got != want {
			t.Errorf("%s: the focus is on %q, want %q", when, got, want)
		}
	}
	press := func(w window, name, of string) {
		t.Helper()
		for _, a := range w.tt.AccessAll() {
			if (a.Role == ui.RoleButton || a.Role == ui.RoleMenuButton) && a.Name == name && strings.Contains(a.Description, of) {
				w.tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
				w.tt.Frame()
				return
			}
		}
		t.Fatalf("no %q of %q: %q", name, of, w.tt.Texts())
	}
	uninstall := func(w window) {
		t.Helper()
		press(w, "更多", "权限组件")
		if err := w.tt.ChooseMenuItem("卸载…"); err != nil {
			t.Fatal(err)
		}
		settle(w)
		press(w, "卸载", "")
	}
	const alerts, wifi = "断线和更新失败只在应用内显示", "按 Wi-Fi 切换订阅的规则不会生效"
	open := func(opts Options, width int) window {
		api, s, tt := newPermSketch(t, opts, width, 844)
		w := window{api, s, tt}
		api.SetPermission(perm.Notifications, perm.NotAsked, true)
		api.SetPermission(perm.Location, perm.Denied, false)
		s.navigate(env.Settings, env.OpenPermissions)
		settle(w)
		return w
	}
	for name, w := range map[string]window{"desktop": open(Options{Mac: true}, 1210), "phone": open(Options{Mobile: true}, 390)} {
		press(w, "重试", wifi)
		want(w, name+", the last to do given", "继续 "+alerts)
		if name == "phone" {
			press(w, "继续", alerts)
			want(w, name+", nothing left to do", "通知 已允许")
			continue
		}
		press(w, "继续", alerts)
		want(w, name+", nothing left to do", "更多 通知")
	}

	w := open(Options{Mac: true}, 1210)
	press(w, "继续", alerts)
	want(w, "the first to do given", "重试 "+wifi)
	// The next that waits itself is passed over: a key there calls it off.
	w = open(Options{Mac: true}, 1210)
	w.api.SetWaiting(perm.Location, true)
	settle(w)
	press(w, "继续", alerts)
	want(w, "the other one waits", "更多 通知")

	// The prompt of the system has the keyboard as the user answers.
	w = open(Options{Mac: true}, 1210)
	w.api.Answer = func(app.Permission, app.PermissionOp) error { return app.ErrAuthCanceled }
	press(w, "继续", alerts)
	want(w, "called off", "继续 "+alerts)
	w.tt.SetFocused(false)
	w.api.SetPermission(perm.Notifications, perm.Allowed, false)
	settle(w)
	w.tt.SetFocused(true)
	want(w, "given in front of the window", "重试 "+wifi)

	// Elsewhere it stays.
	w = open(Options{Mac: true}, 1210)
	field, _ := w.tt.AccessByRole(ui.RoleTextField, "搜索设置")
	w.tt.ClickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2)
	settle(w)
	had := focused(w)
	w.api.SetPermission(perm.Notifications, perm.Allowed, false)
	want(w, "given while the user types", had)
	if !strings.HasPrefix(had, "搜索设置") {
		t.Errorf("the field has not the focus: %q", had)
	}
	w = open(Options{Mac: true}, 1210)
	w.api.SetPermission(perm.Notifications, perm.Allowed, false)
	want(w, "given with the focus nowhere", "")

	// Taken away in the system settings, which its own control led to: it is
	// what the user is at, not the other thing to do.
	for name, tc := range map[string]struct {
		opts        Options
		width       int
		control, of string
	}{
		"desktop": {Options{Mac: true}, 1210, "更多", "本地网络"},
		"tablet":  {Options{Mobile: true}, 1210, "更多", "本地网络"},
		"phone":   {Options{Mobile: true}, 390, "本地网络", ""},
	} {
		w := open(tc.opts, tc.width)
		w.api.SetPermission(perm.LocalNetwork, perm.Allowed, false)
		settle(w)
		press(w, tc.control, tc.of)
		if tc.control == "更多" {
			if err := w.tt.ChooseMenuItem(w.s.env.OpenSettingsLabel()); err != nil {
				t.Fatal(err)
			}
		}
		settle(w)
		if got := focused(w); !strings.HasPrefix(got, tc.control) {
			t.Fatalf("%s: the focus is on %q", name, got)
		}
		w.tt.SetFocused(false)
		w.api.SetPermission(perm.LocalNetwork, perm.Blocked, false)
		settle(w)
		w.tt.SetFocused(true)
		want(w, name+", taken away", "打开系统设置 如果系统问过「本地网络」，请确认允许了 Lanflow")
	}

	// ⋯ › 卸载…: the row has 取消 as soon as the user says yes, in place of ⋯.
	w = open(Options{Mac: true}, 1210)
	w.api.SetPermission(perm.Helper, perm.Allowed, false)
	w.api.Answer = func(id app.Permission, _ app.PermissionOp) error {
		w.api.SetWaiting(id, true)
		return app.ErrAuthCanceled
	}
	settle(w)
	uninstall(w)
	want(w, "the system prompts for 卸载", "取消 等待系统授权…")
	w.api.SetWaiting(perm.Helper, false)
	want(w, "卸载 called off", "更多 权限组件")
	w.api.Answer = nil
	uninstall(w)
	want(w, "uninstalled", "继续 "+alerts)

	// An operation of a row of its own, done as soon as the user says yes.
	w = open(Options{Mac: true}, 1210)
	w.api.SetPermission(perm.Notifications, perm.NotNeeded, false)
	w.api.SetPermission(perm.Location, perm.NotNeeded, false)
	w.api.SetPermission(perm.Helper, perm.Allowed, false, perm.RegisterCore)
	settle(w)
	press(w, "切换…", "")
	settle(w)
	press(w, "切换", "")
	want(w, "the core switched", "更多 权限组件")
	w.api.SetPermission(perm.Certificate, perm.Allowed, false, perm.RemoveCertificate)
	settle(w)
	press(w, "移除…", "")
	settle(w)
	w.api.Answer = func(app.Permission, app.PermissionOp) error { // and trusted anew since
		w.api.SetPermission(perm.Certificate, perm.Allowed, false)
		return app.ErrAuthCanceled
	}
	press(w, "移除", "")
	want(w, "its operation is over", "更多 抓包根证书")
	w.api.Answer = nil
	uninstall(w)
	want(w, "uninstalled, with nothing to do", "更多 抓包根证书")
}

// TestPermissionProblemSeen: the user agreed, and what follows failed. 授权 has
// the reason in the row and says it once; from the banner of another page,
// which shows none, and from 授权 when they have left it, it is notified.
func TestPermissionProblemSeen(t *testing.T) {
	const why = "内核启动失败：端口被占用。可在「日志」中查看详情，或重新启动。"
	for _, op := range []app.PermissionOp{"", perm.RegisterCore} {
		for _, from := range []string{"授权", "banner", "授权, left"} {
			api := envtest.NewPerms()
			s := New(api, Options{Mac: true})
			t.Cleanup(s.Close)
			id, button := app.Permission(perm.Notifications), "继续"
			if op != "" {
				id, button = op.Permission(), "切换…"
			}
			if op == "" {
				api.SetPermission(id, perm.NotAsked, true)
			} else {
				api.SetPermission(id, perm.Allowed, false, op)
			}
			tt := newSketchTester(t, func(c *ui.Context) {
				s.View(c)
				if from != "banner" {
					return
				}
				ui.Box(c.Key("probe")).Absolute().Left(300).Top(300).Width(500).Children(func() {
					st := api.Permissions()[0]
					n := s.env.PermissionNote(env.PermissionUse{ID: id})
					if op != "" {
						n = s.env.PermissionOpNote(op)
						n.Missing = len(st.Ops) > 0
					}
					env.BannerSlot(c.Key("banner"), n.Missing, env.BannerPlace{}, "warn", n.Text, func() { env.PermissionButton(c, n) })
				})
			}, DefaultWidth, DefaultHeight)
			settle := func() {
				for range 4 {
					pass(tt, env.MotionDialogIn.Duration*2)
					tt.Frame()
				}
			}
			asked, answer := make(chan struct{}), make(chan struct{})
			api.Answer = func(app.Permission, app.PermissionOp) error {
				close(asked)
				<-answer
				api.SetPermission(id, perm.Allowed, false)
				api.SetPermissionProblem(id, why)
				return errors.New(why)
			}
			section := env.OpenPermissions
			if from == "banner" {
				section = "kernel"
			}
			s.navigate(env.Settings, section)
			settle()
			press := func(name string) {
				t.Helper()
				b, ok := tt.AccessByRole(ui.RoleButton, name)
				if !ok {
					t.Fatalf("%s%s from %s: no %q: %q", id, op, from, name, tt.Texts())
				}
				tt.ClickAt(b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2)
				settle()
			}
			press(button)
			if op != "" {
				press("切换")
			}
			<-asked
			if from == "授权, left" {
				s.navigate(env.Settings, "kernel")
				settle()
			}
			close(answer)
			seen := func() (n int) {
				for _, text := range tt.Texts() {
					if strings.Contains(text, why) {
						n++
					}
				}
				return n
			}
			for end := time.Now().Add(10 * time.Second); seen() == 0 || s.env.PermissionNote(env.PermissionUse{ID: id}).Busy || s.env.PermissionOpNote(perm.RegisterCore).Busy; time.Sleep(time.Millisecond) {
				if tt.Frame(); time.Now().After(end) {
					t.Fatalf("%s%s from %s: the reason does not show: %q", id, op, from, tt.Texts())
				}
			}
			tt.Frame()
			tt.Frame()
			if n := seen(); n != 1 {
				t.Errorf("%s%s from %s: the reason shows %d times: %q", id, op, from, n, tt.Texts())
			}
		}
	}
}

// TestPermissionAskedOnce: two clicks before the service has said what is
// missing ask once, and one no closes it all.
func TestPermissionAskedOnce(t *testing.T) {
	api := envtest.NewPerms()
	s := New(api, Options{Mac: true})
	t.Cleanup(s.Close)
	tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
	api.SetPermission(perm.Helper, perm.NotAsked, false)
	do := make(chan struct{})
	done := make(chan struct{}, 2)
	const question = "它随系统运行，为 TUN 模式创建虚拟网卡。"
	var ran atomic.Int32
	w := env.PermissionWork{Name: "tun", Do: func() error {
		ran.Add(1)
		<-do
		return &app.AuthError{Permission: perm.Helper, State: perm.NotAsked}
	}, Busy: func(on bool) {
		if !on {
			done <- struct{}{}
		}
	}}
	wait := func() {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); len(done) == 0; time.Sleep(time.Millisecond) {
			if tt.Frame(); time.Now().After(end) {
				t.Fatal("the work does not end")
			}
		}
		<-done
		pass(tt, env.MotionDialogIn.Duration*2)
		tt.Frame()
	}
	s.env.WithPermission(w)
	s.env.WithPermission(w)
	do <- struct{}{}
	wait()
	if n := ran.Load(); n != 1 {
		t.Errorf("clicked twice, it ran %d times", n)
	}
	s.env.WithPermission(w) // with the question up, from the tray
	do <- struct{}{}
	wait()
	if !tt.HasText(question) {
		t.Fatalf("no question: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	for range 3 {
		pass(tt, env.MotionDialogIn.Duration*2)
		tt.Frame()
	}
	if tt.HasText(question) || len(s.confirms) > 0 {
		t.Errorf("after one no, %d questions are left", len(s.confirms))
	}
}

// TestPermissionsOpen: 授权 opens from any page, on a phone too.
func TestPermissionsOpen(t *testing.T) {
	for name, tc := range map[string]struct {
		opts Options
		w, h int
	}{"desktop": {Options{Mac: true}, DefaultWidth, DefaultHeight}, "phone": {Options{Mobile: true}, 390, 844}, "tablet": {Options{Mobile: true}, 1210, 834}} {
		api, s, tt := newPermSketch(t, tc.opts, tc.w, tc.h)
		api.SetPermission(perm.VPN, perm.Denied, false)
		s.navigate(env.Settings, env.OpenPermissions)
		tt.Frame()
		tt.Frame()
		if p := s.getPage(env.Settings).(*settings.Page); s.Page() != env.Settings || p.Tab() != env.OpenPermissions || !tt.HasText("重试") {
			t.Errorf("%s: page %s, section %s, %q", name, s.Page(), p.Tab(), tt.Texts())
		}
	}
}

// TestPermissionResumesInFront: what waited for a permission is done as the
// window is in front again, whether or not the change came before, and not
// behind another window.
func TestPermissionResumesInFront(t *testing.T) {
	for _, mobile := range []bool{false, true} {
		api, s, tt := newPermSketch(t, Options{Mac: !mobile, Mobile: mobile}, 1210, 834)
		front := func(on bool) { // as the window's events do (Attach), and a phone's (SetBackground)
			switch {
			case mobile:
				s.SetBackground(!on)
			default:
				s.active.Store(on)
				if on {
					s.cameToFront()
				}
			}
			tt.Frame()
		}
		front(true)
		before := s.env.Fronts()
		front(false)
		front(true)
		if s.env.Fronts() == before {
			t.Errorf("mobile %v: coming back is not counted", mobile)
		}
		wait := func() *int {
			api.SetPermission(perm.Notifications, perm.Blocked, false)
			done := 0
			s.env.WithPermission(env.PermissionWork{Name: "alerts", Do: func() error {
				if st := api.Permissions()[0].State; !st.Given() {
					return &app.AuthError{Permission: perm.Notifications, State: st}
				}
				done++
				return nil
			}})
			tt.Frame()
			return &done
		}

		done := wait()
		front(false)
		api.SetPermission(perm.Notifications, perm.Allowed, false)
		tt.Frame()
		if *done != 0 {
			t.Errorf("mobile %v: done while the window was behind", mobile)
		}
		api.Calls()
		front(true)
		if *done != 1 {
			t.Errorf("mobile %v: in front again, it was done %d times", mobile, *done)
		}
		if !mobile && !slices.Contains(api.Calls(), "recheck") {
			t.Error("in front again, the system was not asked how things stand")
		}

		done = wait() // the service finds out once the window is in front
		front(false)
		front(true)
		if *done != 0 {
			t.Errorf("mobile %v: done without the permission", mobile)
		}
		api.SetPermission(perm.Notifications, perm.Allowed, false)
		tt.Frame()
		if *done != 1 {
			t.Errorf("mobile %v: once given, it was done %d times", mobile, *done)
		}
	}
}

// TestPermissionCanceledSaysNothing: the user closed the prompt, and knows.
func TestPermissionCanceledSaysNothing(t *testing.T) {
	_, s, tt := newPermSketch(t, Options{Mac: true}, DefaultWidth, DefaultHeight)
	s.env.Run(func() error { return app.ErrAuthCanceled }, "好了")
	tt.Frame()
	tt.Frame()
	if tt.HasText(app.ErrAuthCanceled.Error()) || tt.HasText("好了") {
		t.Errorf("%q", tt.Texts())
	}
}
