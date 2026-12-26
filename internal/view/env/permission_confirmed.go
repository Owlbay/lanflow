package env

import (
	"errors"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/platform/perm"
)

// CleanCertificates has the root certificates of before removed, once the user
// has said yes.
func (e *Env) CleanCertificates() {
	e.Confirm(i18n.T("清理旧版根证书？"), i18n.T("会从系统信任库中移除，系统可能弹窗要求确认。"), i18n.T("清理"), true,
		func() { e.RunConfirmedOp(perm.CleanCertificates, nil) })
}

// RunConfirmedOp is RunPermissionOp for a page that has asked its own question
// about op. done, nil for nothing, is told once all of it went through.
func (e *Env) RunConfirmedOp(op app.PermissionOp, done func()) {
	key := keyOfOp(op)
	if e.permissions.asking[key] > 0 {
		return
	}
	e.awaitPermission(key, nil, func(err error) {
		_, refused := app.AuthNeeded(err)
		switch {
		case refused, errors.Is(err, app.ErrAuthCanceled):
		case err != nil:
			e.Failed(e.permissionFailed(key), err)
		case done != nil:
			done()
		}
	})
}
