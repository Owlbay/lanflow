package env_test

import (
	"errors"
	"slices"
	"testing"

	"lanflow/internal/app"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
)

const (
	installAsked   = "安装权限组件 | 它随系统运行，为 TUN 模式创建虚拟网卡。需要管理员密码，Lanflow 更新后可能要再输一次。 | 安装并开启"
	reinstallAsked = "重新安装权限组件 | Lanflow 或内核更换版本后，要重装组件才能用 TUN 模式。需要管理员密码。 | 重新安装"
)

// tunWindow is a window whose helper is missing, or does not fit.
func tunWindow(stale bool) *permWindow {
	w := newPermWindow()
	if stale {
		w.api.SetHelperStale()
	}
	return w
}

// Turning TUN on without its helper asks about it, installs it and turns TUN
// on, in one go.
func TestTUNInstallsHelper(t *testing.T) {
	for _, stale := range []bool{false, true} {
		w := tunWindow(stale)
		var told []error
		env.SetTUN(w.Env, true, func(err error) { told = append(told, err) })
		want := installAsked
		if stale {
			want = reinstallAsked
		}
		if !slices.Equal(w.asked, []string{want}) {
			t.Fatalf("stale %v: asked %q", stale, w.asked)
		}
		wantCalls(t, w, "before the answer")
		w.agree()
		wantCalls(t, w, "agreed", "request helper")
		if !w.api.Status().TUN || len(told) != 1 || told[0] != nil || len(w.toasts) != 0 {
			t.Errorf("stale %v: TUN %v, told %v, toasts %q", stale, w.api.Status().TUN, told, w.toasts)
		}
		// Where its switch is, that shows it.
		for _, page := range []env.Page{env.Overview, env.SettingsTUN} {
			w.Env.Shows = func(p env.Page) bool { return p == page }
			env.SetTUN(w.Env, false, nil)
			env.SetTUN(w.Env, true, nil)
			if len(w.toasts) != 0 {
				t.Errorf("stale %v, on %s: toasts %q", stale, page, w.toasts)
			}
		}
		w.Env.Shows = func(p env.Page) bool { return p == env.Logs }
		env.SetTUN(w.Env, false, nil)
		env.SetTUN(w.Env, true, nil)
		if len(w.asked) != 1 || !slices.Equal(w.toasts, []string{"TUN 模式已关闭", "TUN 模式已开启"}) {
			t.Errorf("stale %v, installed: asked %q, toasts %q", stale, w.asked, w.toasts)
		}
	}
}

// A no, to our question or to the system's prompt, changes nothing and is no
// failure; another click asks again.
func TestTUNCanceled(t *testing.T) {
	for _, stale := range []bool{false, true} {
		w := tunWindow(stale)
		told := func(err error) { t.Errorf("stale %v: told of %v", stale, err) }
		w.api.Answer = func(app.Permission, app.PermissionOp) error { return app.ErrAuthCanceled }
		env.SetTUN(w.Env, true, told)
		w.turnDown()
		env.SetTUN(w.Env, true, told)
		w.agree()
		env.SetTUN(w.Env, true, nil) // which would notify
		w.agree()
		if _, busy := w.TUNTurning(); busy || len(w.asked) != 3 || len(w.toasts) > 0 || w.api.Status().TUN || w.api.Settings().TUN {
			t.Errorf("stale %v: busy %v, asked %d times, toasts %q", stale, busy, len(w.asked), w.toasts)
		}
		if n := w.TUNNote("idle", nil); n.Tone == env.PermissionBad || n.Text == "idle" {
			t.Errorf("stale %v: %+v", stale, n)
		}
	}
}

// An installation that went wrong is told once, and stays under the switch
// until the next try.
func TestTUNInstallFails(t *testing.T) {
	w := tunWindow(false)
	boom := errors.New("安装没有完成：boom")
	w.api.Answer = func(app.Permission, app.PermissionOp) error { return boom }
	var told []error
	env.SetTUN(w.Env, true, func(err error) { told = append(told, err) })
	w.agree()
	if n := w.TUNNote("idle", nil); n.Text != "安装没有完成" || n.Tone != env.PermissionBad || len(told) != 1 || told[0] != boom {
		t.Fatalf("%+v, told %v", n, told)
	}
	w.api.Answer = func(app.Permission, app.PermissionOp) error {
		if n := w.TUNNote("idle", nil); n.Tone == env.PermissionBad {
			t.Errorf("trying again: %+v", n)
		}
		return nil
	}
	env.SetTUN(w.Env, true, func(err error) { told = append(told, err) })
	w.agree()
	if n := w.TUNNote("idle", nil); n.Text != "idle" || n.Tone != env.PermissionMuted || !w.api.Status().TUN || len(told) != 2 || told[1] != nil {
		t.Errorf("%+v, told %v", n, told)
	}
}

// While the user is at the prompt for the helper the line of TUN says so and
// calls it off, and TUN is not switched, also when another window asked.
func TestTUNWaits(t *testing.T) {
	w := tunWindow(false)
	w.api.SetPermission(perm.Helper, perm.NotAsked, false)
	step, all := inSteps(w)
	env.SetTUN(w.Env, true, nil)
	step() // finds the helper missing
	step()
	w.agree()
	w.api.SetWaiting(perm.Helper, true)
	n := w.TUNNote("idle", nil)
	if !n.Waiting || n.Text != "等待系统授权…" || n.OnTap == nil {
		t.Fatalf("waiting: %+v", n)
	}
	w.api.Calls()
	n.OnTap()
	wantCalls(t, w, "a click while it waits", "cancel helper")
	w.api.Answer = func(app.Permission, app.PermissionOp) error { return app.ErrAuthCanceled }
	w.api.SetWaiting(perm.Helper, false)
	all()
	if _, busy := w.TUNTurning(); busy {
		t.Error("still on its way")
	}
	w.api.SetWaiting(perm.Helper, true) // for another window
	if n := w.TUNNote("idle", nil); !n.Waiting {
		t.Errorf("another window's prompt: %+v", n)
	}
	if way, busy := w.TUNTurning(); !busy || way != env.SwitchTurningOn {
		t.Errorf("another window's prompt: %v, %v", way, busy)
	}
	w.api.Calls()
	env.SetTUN(w.Env, true, nil)
	if wantCalls(t, w, "another window's prompt"); len(w.asked) != 1 {
		t.Errorf("asked again: %q", w.asked)
	}
	// While TUN runs, the helper is being removed, say: the switch stays on.
	if err := w.api.InstallTUNHelper(); err != nil {
		t.Fatal(err)
	}
	if err := w.api.SetTUN(true); err != nil {
		t.Fatal(err)
	}
	if n := w.TUNNote("idle", nil); n.Waiting || n.Text != "idle" {
		t.Errorf("while TUN runs: %+v", n)
	}
	if way, busy := w.TUNTurning(); !busy || way != env.SwitchOff {
		t.Errorf("while TUN runs: %v, %v", way, busy)
	}
}

// What is missed is TUN that is set to be on; the helper that does not fit is
// then waited for in 设置 › 授权 too, and in its place among the others.
func TestTUNMissing(t *testing.T) {
	w := tunWindow(true)
	w.api.SetPermission(perm.Keychain, perm.Allowed, false)
	w.api.SetPermission(perm.VPN, perm.Allowed, false)
	at := func() app.PermissionStatus {
		t.Helper()
		all := w.Permissions()
		if len(all) != 3 || all[1].ID != perm.Helper {
			t.Fatalf("%+v", all)
		}
		return all[1]
	}
	if st := at(); w.TUNMissing() || st.Pending || !st.State.Given() {
		t.Errorf("TUN off: %+v", st)
	}
	set := w.api.Settings()
	set.TUN = true
	if err := w.api.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	if st := at(); !w.TUNMissing() || !st.Pending || st.State.Given() {
		t.Errorf("TUN missed: %+v", st)
	}
	if n := w.TUNNote("idle", nil); n.Text != "需要重新安装权限组件" || n.Tone != env.PermissionWarn || n.Button != "重新安装…" {
		t.Errorf("%+v", n)
	}
	if err := w.api.RequestPermissions([]app.Permission{perm.Helper}); err != nil {
		t.Fatal(err)
	}
	if st := at(); w.TUNMissing() || st.Pending || !st.State.Given() {
		t.Errorf("installed: %+v", st)
	}
}

// Linux desktop uses the privileged helper like macOS and Windows, for both
// fresh installation and reinstall.
func TestLinuxTUNInstallsHelper(t *testing.T) {
	for _, stale := range []bool{false, true} {
		w := tunWindow(stale)
		w.Env.Mac, w.Env.Linux = false, true
		wantNote, wantAsk := "首次开启需安装权限组件", installAsked
		if stale {
			wantNote, wantAsk = "需要重新安装权限组件", reinstallAsked
		}
		if n := w.TUNNote("idle", nil); n.Text != wantNote {
			t.Fatalf("stale %v: TUNNote on Linux = %+v, want %q", stale, n, wantNote)
		}
		var told []error
		env.SetTUN(w.Env, true, func(err error) { told = append(told, err) })
		if !slices.Equal(w.asked, []string{wantAsk}) {
			t.Fatalf("stale %v: asked = %q", stale, w.asked)
		}
		w.agree()
		wantCalls(t, w, "agreed on Linux", "request helper")
		if !w.api.Status().TUN || len(told) != 1 || told[0] != nil {
			t.Fatalf("stale %v: TUN = %v, told = %v", stale, w.api.Status().TUN, told)
		}
	}
}
