package env

import (
	"errors"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/platform/perm"
)

// VPNManaged says why a device whose administrator allows no VPN does not
// connect.
func VPNManaged() string { return i18n.T("设备管理策略不允许添加 VPN") }

// vpnManaged is an app.AuthError that nothing the user does helps with.
type vpnManaged struct{ need *app.AuthError }

func (vpnManaged) Error() string   { return VPNManaged() }
func (e vpnManaged) Unwrap() error { return e.need }

// vpnRefused is an app.AuthError in the words of the connection card.
type vpnRefused struct{ need *app.AuthError }

func (vpnRefused) Error() string   { return i18n.T("没有允许 VPN，无法连接") }
func (e vpnRefused) Unwrap() error { return e.need }

// StartCore starts the core for a click of the user's. On a phone, where the
// VPN has yet to be allowed, it has the system ask first and starts upon a
// yes, unless still, told then, says that the click was called off meanwhile
// (nil: it never is). A refusal is an app.AuthError, and calling the question
// off (CancelPermission) no error. Not for the UI thread: it takes as long as
// the user does.
func (e *Env) StartCore(still func() bool) error {
	err := e.withVPN(e.API.StartCore, still)
	if errors.Is(err, app.ErrAuthCanceled) {
		return nil
	}
	return err
}

// RestartCore is StartCore for a core that runs: the user may have taken the
// VPN back since. The question called off is app.ErrAuthCanceled, for Run not
// to say that it was restarted.
func (e *Env) RestartCore() error {
	return e.withVPN(e.API.RestartCore, nil)
}

func (e *Env) withVPN(start func() error, still func() bool) error {
	err := e.askingFirst(start, still)
	switch need, ok := app.AuthNeeded(err); {
	case !ok || need.Permission != perm.VPN:
		return err
	case need.State == perm.Restricted:
		return vpnManaged{need}
	default:
		return vpnRefused{need}
	}
}

func (e *Env) askingFirst(start func() error, still func() bool) error {
	err := start()
	need, ok := app.AuthNeeded(err)
	if !ok || !need.CanAsk() {
		return err
	}
	if err := e.API.RequestPermissions([]app.Permission{need.Permission}); err != nil {
		return err
	}
	if still != nil && !still() {
		return app.ErrAuthCanceled // allowed too late: that much is kept
	}
	return start()
}
