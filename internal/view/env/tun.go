package env

import (
	"errors"
	"slices"
	"sync"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/platform/perm"
)

// NoTUNHelper is true where Lanflow has no privileged helper yet, so TUN
// mode cannot be turned on: Linux, until the helper runs there as a
// systemd service.
func NoTUNHelper(e *Env) bool { return e.Linux }

// tunJobs holds, for each window that asked for TUN to be switched, where that
// takes the switch, also while the user is asked for its helper: the service
// knows of it only once the call goes ahead. An entry goes with its job.
var tunJobs = struct {
	sync.Mutex
	way map[*Env]SwitchState
}{way: map[*Env]SwitchState{}}

// tunJob notes the job of this window, SwitchOff for none any more; false when
// there is one already.
func (e *Env) tunJob(way SwitchState) bool {
	tunJobs.Lock()
	defer tunJobs.Unlock()
	if way == SwitchOff {
		delete(tunJobs.way, e)
		return true
	}
	_, busy := tunJobs.way[e]
	if !busy {
		tunJobs.way[e] = way
	}
	return !busy
}

// HelperAsked reports whether the user is at the prompt for TUN's helper, or
// it is being installed or removed since, whichever window or the tray asked:
// TUN is not to be switched then. Safe from any goroutine.
func HelperAsked(api app.API) bool {
	return slices.ContainsFunc(api.Permissions(), func(st app.PermissionStatus) bool { return st.ID == perm.Helper && st.Waiting })
}

// TUNTurning reports whether TUN is being switched, asked for on whatever
// page, by a shortcut, in the tray or by another program (Status.TUNChanging),
// or its helper changed (HelperAsked), and where that takes the switch:
// SwitchOff where it stays. Safe from any goroutine.
func (e *Env) TUNTurning() (way SwitchState, busy bool) {
	switch e.API.Status().TUNChanging {
	case "on":
		return SwitchTurningOn, true
	case "off":
		return SwitchTurningOff, true
	}
	tunJobs.Lock()
	way, busy = tunJobs.way[e]
	tunJobs.Unlock()
	if !busy && HelperAsked(e.API) {
		if busy = true; !e.API.Status().TUN {
			way = SwitchTurningOn
		}
	}
	return way, busy
}

// SetTUN turns TUN mode on or off from any page, a shortcut or the tray. When
// it is turned on without the privileged helper, or with one that does not fit
// this Lanflow and its core, the user is asked about the helper first. While a
// job of TUN is under way (TUNTurning) it does nothing.
//
// done is told the outcome on the UI thread, by a page that shows it itself;
// nil has it notified. Neither is when another program switched TUN first,
// whose switch shows by itself, nor when the user closed a prompt: nothing
// happened.
func SetTUN(e *Env, on bool, done func(err error)) {
	if _, busy := e.TUNTurning(); busy {
		return
	}
	way, okMsg := SwitchTurningOff, i18n.T("TUN 模式已关闭")
	if on {
		way, okMsg = SwitchTurningOn, i18n.T("TUN 模式已开启")
	}
	tell := func(err error) {
		switch {
		case errors.Is(err, app.ErrTUNChanging):
		case done != nil:
			done(err)
		case err != nil:
			e.Toast(err.Error(), true)
		default:
			e.Toast(okMsg, false)
		}
	}
	if !on {
		if !e.tunJob(way) {
			return
		}
		e.redraw()
		e.Then(func() error { return e.API.SetTUN(false) }, func(err error) {
			e.tunJob(SwitchOff)
			tell(err)
		})
		return
	}
	stale := e.API.Status().HelperReinstall
	if NoTUNHelper(e) && !stale && !e.API.TUNHelperInstalled() {
		e.Toast(i18n.T("Linux 版暂不支持 TUN 模式，请先使用系统代理"), true)
		e.Redraw() // the switch goes back to off
		return
	}
	action := i18n.T("安装并开启")
	if stale {
		action = "" // 重新安装: TUN was on before
	}
	e.WithPermission(PermissionWork{
		Name:   "tun",
		Do:     func() error { return e.API.SetTUN(true) },
		Done:   tell,
		Action: action,
		Busy: func(on bool) {
			if on {
				e.tunJob(way)
			} else {
				e.tunJob(SwitchOff)
			}
			e.redraw()
		},
	})
}

// TUNMissing reports that TUN is set to be on and is not, until its helper is
// installed anew: what a banner tells, with TUNNote's button.
func (e *Env) TUNMissing() bool {
	st := e.API.Status()
	return st.HelperReinstall && !st.TUN && e.API.Settings().TUN
}

// TUNNote is the line under TUN's name about its helper; idle is what it says
// when there is nothing about that. While the user is asked, in whatever window,
// it is Waiting, and OnTap calls that off. done is SetTUN's, for its button.
func (e *Env) TUNNote(idle string, done func(err error)) PermissionNote {
	n := e.PermissionNote(PermissionUse{ID: perm.Helper, Ask: func() { SetTUN(e, true, done) }})
	st := e.API.Status()
	switch {
	case n.Waiting && !st.TUN:
		return n
	case n.Waiting:
		n = PermissionNote{Text: idle}
	case n.Tone == PermissionBad || n.Restricted:
	case st.HelperReinstall && !st.TUN:
		n.Text, n.Tone = i18n.T("需要重新安装权限组件"), PermissionWarn
	case st.TUNAvailable || st.TUN:
		n.Text, n.Tone = idle, PermissionMuted
	case NoTUNHelper(e):
		n.Text, n.Tone = i18n.T("Linux 版暂不支持"), PermissionMuted
	default:
		n.Text, n.Tone = i18n.T("首次开启需安装权限组件"), PermissionMuted
	}
	return n
}
