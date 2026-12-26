package env_test

import (
	"errors"
	"slices"
	"testing"

	"lanflow/internal/app"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// Wherever the core is started from, a device whose administrator allows no
// VPN is why it does not, as on the connection card, and nobody is asked.
func TestStartCoreWithoutVPN(t *testing.T) {
	const managed = "设备管理策略不允许添加 VPN"
	const refused = "没有允许 VPN，无法连接"
	for _, c := range []struct {
		name   string
		state  perm.State
		answer perm.State // to the prompt
		says   string
		asked  int
	}{
		{"managed", perm.Restricted, "", managed, 0},
		{"managed since", perm.NotAsked, perm.Restricted, managed, 1},
		{"refused", perm.NotAsked, perm.Denied, refused, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			api := envtest.NewPerms()
			_ = api.StopCore()
			api.SetPermission(perm.VPN, c.state, false)
			api.Answer = func(id app.Permission, _ app.PermissionOp) error {
				return &app.AuthError{Permission: id, State: c.answer}
			}
			err := (&env.Env{API: api}).StartCore(nil)
			if err == nil || err.Error() != c.says || !errors.Is(err, app.ErrAuthNeeded) {
				t.Errorf("err = %v", err)
			}
			if need, ok := app.AuthNeeded(err); !ok || need.Permission != perm.VPN {
				t.Errorf("AuthNeeded = %+v, %v", need, ok)
			}
			if calls := api.Calls(); len(calls) != c.asked || api.Status().Core != model.CoreStopped {
				t.Errorf("asked %q, core %v", calls, api.Status().Core)
			}
		})
	}
}

// A restart that finds the VPN taken back asks for it first, as a start does.
func TestRestartCoreWithoutVPN(t *testing.T) {
	const refused = "没有允许 VPN，无法连接"
	for _, c := range []struct {
		name   string
		state  perm.State
		answer perm.State // to the prompt; "" allows it
		says   string     // "": it was restarted
		asked  int
	}{
		{"allowed", perm.Allowed, "", "", 0},
		{"allowed then", perm.NotAsked, "", "", 1},
		{"refused", perm.NotAsked, perm.Denied, refused, 1},
		{"managed", perm.Restricted, "", "设备管理策略不允许添加 VPN", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			api := &restarts{Perms: envtest.NewPerms()}
			api.SetPermission(perm.VPN, c.state, false)
			if c.answer != "" {
				api.Answer = func(id app.Permission, _ app.PermissionOp) error {
					return &app.AuthError{Permission: id, State: c.answer}
				}
			}
			err := (&env.Env{API: api}).RestartCore()
			if says := errText(err); says != c.says || errors.Is(err, app.ErrAuthNeeded) != (c.says != "") {
				t.Errorf("err = %v", err)
			}
			if calls := api.Calls(); len(calls) != c.asked || (api.done == 1) != (c.says == "") {
				t.Errorf("asked %q, restarted %d times", calls, api.done)
			}
		})
	}
	// Env.Run says neither that it failed nor that it was restarted.
	t.Run("called off", func(t *testing.T) {
		api := &restarts{Perms: envtest.NewPerms()}
		api.SetPermission(perm.VPN, perm.NotAsked, false)
		api.Answer = func(app.Permission, app.PermissionOp) error { return app.ErrAuthCanceled }
		if err := (&env.Env{API: api}).RestartCore(); !errors.Is(err, app.ErrAuthCanceled) || api.done != 0 {
			t.Errorf("err = %v, restarted %d times", err, api.done)
		}
	})
}

// restarts counts what RestartCore did.
type restarts struct {
	*envtest.Perms
	done int
}

func (r *restarts) RestartCore() error {
	err := r.Perms.RestartCore()
	if err == nil {
		r.done++
	}
	return err
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

type keychainTUN struct {
	*envtest.Perms
	done []bool
}

func (a *keychainTUN) SetTUN(on bool) error {
	for _, p := range a.Permissions() {
		if p.ID == perm.Keychain && !p.State.Given() {
			return &app.AuthError{Permission: p.ID, State: p.State}
		}
	}
	a.done = append(a.done, on)
	return nil
}

// TUN starts the core anew, both ways: the keychain is asked for in its own
// words, not those of TUN's helper.
func TestTUNKeychain(t *testing.T) {
	for _, on := range []bool{true, false} {
		api := &keychainTUN{Perms: envtest.NewPerms()}
		api.SetPermission(perm.Helper, perm.Allowed, false)
		api.SetPermission(perm.Keychain, perm.Denied, false)
		var asked []string
		e := &env.Env{API: api, Toast: func(string, bool) {}, Redraw: func() {},
			Confirm: func(title, _, ok string, _ bool, yes func()) { asked = append(asked, title+"/"+ok); yes() }}
		env.SetTUN(e, on, func(err error) {
			if err != nil {
				t.Errorf("on=%v: %v", on, err)
			}
		})
		if !slices.Equal(asked, []string{"需要访问钥匙串/继续"}) || !slices.Equal(api.done, []bool{on}) {
			t.Errorf("on=%v: asked %q, done %v", on, asked, api.done)
		}
	}
}

// A click outside the window has that come up to ask, and nothing is asked
// where it may be covered.
func TestTUNOutsideKeychain(t *testing.T) {
	for _, on := range []bool{true, false} {
		api := &keychainTUN{Perms: envtest.NewPerms()}
		api.SetPermission(perm.Helper, perm.Allowed, false)
		api.SetPermission(perm.Keychain, perm.Denied, false)
		var asked, opened []bool
		e := &env.Env{API: api, Redraw: func() {},
			Toast:   func(msg string, _ bool) { t.Errorf("on=%v: told %q", on, msg) },
			Confirm: func(string, string, string, bool, func()) { asked = append(asked, on) }}
		env.SetTUNOutside(e, on, nil, func(on bool) { opened = append(opened, on) })
		if _, busy := e.TUNTurning(); busy || len(asked) != 0 || !slices.Equal(opened, []bool{on}) || len(api.done) != 0 {
			t.Errorf("on=%v: asked %v, opened for %v, done %v, busy %v", on, asked, opened, api.done, busy)
		}
	}
}
