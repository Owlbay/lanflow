package env

import (
	"errors"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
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
//
// Where it takes the keychain (Status.NeedsKeychain) it returns with no error,
// and the core starts once the user has said yes.
func (e *Env) StartCore(still func() bool) error {
	err := e.askKeychain("start", e.withVPN(e.API.StartCore, still), func() error {
		if e.API.Status().Core == model.CoreRunning { // for what was asked with it: a start would be a restart
			return nil
		}
		return e.API.StartCore()
	}, still)
	if errors.Is(err, app.ErrAuthCanceled) {
		return nil
	}
	return err
}

// RestartCore is StartCore for a core that runs: the user may have taken the
// VPN back since. The question called off is app.ErrAuthCanceled, for Run not
// to say that it was restarted.
func (e *Env) RestartCore() error {
	return e.askKeychain("restart", e.withVPN(e.API.RestartCore, nil), e.API.RestartCore, nil)
}

// SetSystemProxy is API.SetSystemProxy, which starts the core first where it is
// stopped: as StartCore when that takes the keychain.
func (e *Env) SetSystemProxy(on bool) error {
	set := func() error { return e.API.SetSystemProxy(on) }
	if err := e.askKeychain("sysproxy", set(), set, nil); !errors.Is(err, app.ErrAuthCanceled) {
		return err
	}
	return nil
}

// KeepSystemProxy is API.ResolveRecovery for a system proxy that is to stay on,
// which starts the core: as StartCore when that takes the keychain. The question
// is open until it runs. busy and done are PermissionWork's.
func (e *Env) KeepSystemProxy(busy func(on bool), done func(err error)) {
	e.WithPermission(PermissionWork{Name: "recovery", Do: func() error { return e.API.ResolveRecovery(false) },
		Busy: busy, Done: func(err error) {
			if !NeedsKeychain(err) { // the user said no, and the card says that
				done(err)
			}
		}})
}

// askKeychain returns err, of what is called name, unless that is the keychain:
// then it has the user asked, and do done upon a yes while still, and returns
// app.ErrAuthCanceled. What became of it is told then.
func (e *Env) askKeychain(name string, err error, do func() error, still func() bool) error {
	if !NeedsKeychain(err) {
		return err
	}
	e.OnUI(func() { e.withKeychain(name, do, still) })
	return app.ErrAuthCanceled
}

// NeedsKeychain reports whether err is the core waiting for the keychain.
func NeedsKeychain(err error) bool {
	need, ok := app.AuthNeeded(err)
	return ok && need.Permission == perm.Keychain
}

func (e *Env) withKeychain(name string, do func() error, still func() bool) {
	e.WithPermission(PermissionWork{Name: name, Do: do, PageOpen: still, Done: func(err error) {
		if err != nil && !e.keychainRefused(err, func() { e.withKeychain(name, do, still) }) && ConnStateOf(e.API.Status(), e.Mobile) != ConnError {
			e.Toast(err.Error(), true)
		}
	}})
}

// keychainRefused reports whether err is that of a keychain the user, or the
// system, does not open, and says so unless the connection card, on 概览, does,
// with a button that does again.
func (e *Env) keychainRefused(err error, again func()) bool {
	if !NeedsKeychain(err) {
		return false
	}
	if st := e.API.Status(); st.NeedsKeychain && ConnStateOf(st, e.Mobile) == ConnOff && (e.Shows == nil || e.Shows(Overview)) {
		return true
	}
	title, _ := app.PermissionText(perm.Keychain)
	n := Note{Level: Attention, Title: title, Action: i18n.T("重试"), OnAction: again}
	if need, _ := app.AuthNeeded(err); need.State == perm.Blocked && e.Mac {
		n.Detail = i18n.T("macOS 暂时不再询问。请注销这台 Mac 再登录，然后重试。")
		n.OnAction = func() { e.RecheckPermissions(); again() }
	}
	if e.Notify == nil {
		e.Toast(title, true)
		return true
	}
	e.Notify(n)
	return true
}

// KeychainNote is the line of the connection card while the core waits for the
// keychain (Status.NeedsKeychain); start is its button.
func (e *Env) KeychainNote(start func()) PermissionNote {
	n := e.PermissionNote(PermissionUse{ID: perm.Keychain, Impact: i18n.T("启动需要读取节点密码"), Ask: start})
	if st, _ := e.permission(perm.Keychain); !n.Waiting && st.State != perm.Blocked && st.Problem == "" {
		n.Text, n.Button, n.OnTap = i18n.T("启动需要读取节点密码"), i18n.T("继续|授权"), start
	}
	return n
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
	if !ok || need.Permission != perm.VPN || !need.CanAsk() {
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
