package env_test

import (
	"errors"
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
