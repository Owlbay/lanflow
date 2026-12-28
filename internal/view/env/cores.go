package env

import (
	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
)

// coreWork is the name of the switches to another core (WithPermission).
const coreWork = "core"

// SwitchCore does do for what the user clicked just now, which ends with the
// switch to the core of version (API.UseCore, API.DownloadCore). With TUN on
// that may be up to the user (perm.RegisterCore): they are asked then, and it
// goes on once they agree. busy is PermissionWork.Busy; done has the outcome,
// unless the user called it off.
//
// from is what was clicked: the version, or the name of a button that finds
// out. While what else was clicked is done, or the user asked about it, it does
// nothing and returns false: their answer is for that.
func (e *Env) SwitchCore(from string, do func() (version string, err error), busy func(on bool), done func(err error)) bool {
	p := &e.permissions
	if e.CoreBusy() && (p.runs[coreWork] == nil || p.coreFrom != from) {
		return false
	}
	p.coreFrom = from
	version := "" // of the last do, which Prompt follows
	e.WithPermission(PermissionWork{
		Name: coreWork,
		Do: func() (err error) {
			version, err = do()
			p.core.Store(&version)
			return err
		},
		Prompt: func() error { return e.API.SwitchCore(version) },
		Busy:   busy,
		Done:   done,
	})
	return true
}

// CoreAsked reports whether this window has the user asked about a switch to
// another core, or that is done upon their answer: none is to be begun.
func (e *Env) CoreAsked() bool { return e.permissions.asking[keyOfOp(perm.RegisterCore)] > 0 }

// CoreBusy reports whether that is so, or what was clicked for a switch is
// being done, from wherever.
func (e *Env) CoreBusy() bool {
	r := e.permissions.runs[coreWork]
	return e.CoreAsked() || r != nil && r.doing
}

// asksAbout reports whether CoreAsked is about ic.
func (e *Env) asksAbout(ic model.InstalledCore) bool {
	p := &e.permissions
	if !e.CoreAsked() {
		return false
	}
	if r := p.runs[coreWork]; r == nil || !r.asking {
		return ic.Waiting // from the list of the permissions (RunPermissionOp)
	}
	v := p.core.Load()
	return v != nil && (*v == ic.Version || *v == "" && ic.Bundled)
}

// CoreNote is the line of the switch to ic, with its button. OnTap is only
// there while the user is asked about ic, and calls that off.
func (e *Env) CoreNote(ic model.InstalledCore) PermissionNote {
	n := e.PermissionOpNote(perm.RegisterCore)
	if !e.asksAbout(ic) {
		n.Waiting, n.Busy, n.Tone, n.Text = false, false, PermissionMuted, ""
	}
	if n.Waiting {
		return n
	}
	n.OnTap = nil
	if ic.NeedsUser {
		n.Text = noStop(e.corePassword())
	}
	return n
}

// corePassword is what the switch to a core takes that the helper has yet to
// accept.
func (e *Env) corePassword() string {
	if e.API.Status().TUN {
		return i18n.T("TUN 正在运行，切换需要管理员密码。")
	}
	_, detail := app.PermissionOpText(perm.RegisterCore)
	return detail
}
