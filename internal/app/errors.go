package app

import (
	"errors"

	"lanflow/internal/i18n"
	"lanflow/internal/platform/perm"
)

// ErrTUNChanging is returned by SetTUN while another SetTUN is under way
// (Status.TUNChanging). The UI shows the switch on its way already and says
// nothing of it.
var ErrTUNChanging = i18n.Error("TUN 模式正在切换，请稍后再试")

// ErrDelayTestsCancelled is returned by the delay tests when they ended before
// every node was done, as by CancelDelayTests: the nodes without a result kept the delay they had, so what
// Proxies() holds is not its outcome.
var ErrDelayTestsCancelled = i18n.Error("测速已停止")

// ErrAuthNeeded is what every AuthError is (errors.Is).
var ErrAuthNeeded = i18n.Error("需要用户授权")

// ErrAuthCanceled: the user closed a prompt of the system, or called off what
// needed it. Nothing was changed; the UI says nothing of it.
var ErrAuthCanceled = perm.ErrCanceled

// AuthError stops what needs a permission of the system that is missing, or,
// with an Op, what the system prompts for each time.
type AuthError struct {
	Permission Permission
	State      perm.State
	Op         PermissionOp
	title      string // what is wrong, "" for PermissionText's
}

func (e *AuthError) Error() string {
	title := e.title
	switch {
	case e.Op != "":
		title, _ = PermissionOpText(e.Op)
	case title == "":
		title, _ = PermissionText(e.Permission)
	}
	return i18n.Tf("需要用户授权：%s", title)
}

func (e *AuthError) Is(target error) bool { return target == ErrAuthNeeded }

// CanAsk reports whether the system prompts again (重试,
// API.RequestPermissions, or API.RunPermissionOp with an Op). When it does
// not, the way is 打开系统设置 (API.OpenPermissionSettings), unless State says
// that nothing helps.
func (e *AuthError) CanAsk() bool {
	return e.State.CanAsk() || e.Op != "" && e.State.Given()
}

// AuthNeeded finds the AuthError in err, here and in the window's process.
func AuthNeeded(err error) (*AuthError, bool) {
	var e *AuthError
	ok := errors.As(err, &e)
	return e, ok
}
