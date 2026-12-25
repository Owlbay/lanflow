package env

import (
	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/platform/perm"
)

// ToastError says what failed. Something on the local network that did not
// answer (app.LocalNetworkError) comes with the way to the system settings
// (specs/permission-on-use §2.1).
func (e *Env) ToastError(err error) {
	host, ok := app.LocalNetworkHost(err)
	if !ok {
		e.Toast(err.Error(), true)
		return
	}
	_, detail := app.PermissionText(perm.LocalNetwork)
	e.Note(Note{Level: Attention, Title: i18n.Tf("连不上 %s", host), Detail: detail,
		Action: e.OpenSettingsLabel(), OnAction: func() { e.OpenPermissionSettings(perm.LocalNetwork) }})
}
