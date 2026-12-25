package env

import (
	"errors"
	"sync"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
)

// NoTUNHelper is true where Lanflow has no privileged helper yet, so TUN
// mode cannot be turned on: Linux, until the helper runs there as a
// systemd service.
func NoTUNHelper(e *Env) bool { return e.Linux }

// tunJobs holds, for each window that asked for TUN to be switched or its
// helper installed, where that takes the switch: the service knows of the
// former only once the call reaches it, and of the latter not at all. An
// entry goes with its job.
var tunJobs = struct {
	sync.Mutex
	way map[*Env]SwitchState
}{way: map[*Env]SwitchState{}}

// TUNTurning reports whether TUN is being switched, asked for on whatever
// page, by a shortcut, in the tray or by another program (Status.TUNChanging),
// or its helper installed from this window, and where that takes the switch:
// SwitchOff when it leaves TUN as it is. Safe from any goroutine.
func (e *Env) TUNTurning() (way SwitchState, busy bool) {
	switch e.API.Status().TUNChanging {
	case "on":
		return SwitchTurningOn, true
	case "off":
		return SwitchTurningOff, true
	}
	tunJobs.Lock()
	defer tunJobs.Unlock()
	way, busy = tunJobs.way[e]
	return way, busy
}

// runTUN runs a job of TUN unless one is under way, which cannot be called
// off. done has its outcome on the UI thread; without one a notification
// tells it, okMsg for a success. Neither does when another program switched
// TUN first, whose switch shows by itself, nor when the user closed the
// system's prompt: nothing happened.
func (e *Env) runTUN(way SwitchState, job func() error, okMsg string, done func(err error)) {
	if _, busy := e.TUNTurning(); busy {
		return
	}
	tunJobs.Lock()
	_, busy := tunJobs.way[e]
	if !busy {
		tunJobs.way[e] = way
	}
	tunJobs.Unlock()
	if busy {
		return
	}
	e.redraw()
	e.Then(job, func(err error) {
		tunJobs.Lock()
		delete(tunJobs.way, e)
		tunJobs.Unlock()
		switch {
		case errors.Is(err, app.ErrTUNChanging), errors.Is(err, app.ErrAuthCanceled):
		case done != nil:
			done(err)
		case err != nil:
			e.Toast(err.Error(), true)
		default:
			e.Toast(okMsg, false)
		}
	})
}

// SetTUN turns TUN mode on or off from any page, a shortcut or the tray. The
// first time it is turned on without the privileged helper, or with one that
// needs a reinstall, it asks before installing the helper (administrator
// prompt) and then turns TUN on. While
// a job of TUN is under way (TUNTurning) it does nothing.
//
// done is told the outcome on the UI thread, by a page that shows it itself;
// nil has it notified.
func SetTUN(e *Env, on bool, done func(err error)) {
	if _, busy := e.TUNTurning(); busy {
		return // nor ask about the helper
	}
	if !on {
		e.runTUN(SwitchTurningOff, func() error { return e.API.SetTUN(false) }, i18n.T("TUN 模式已关闭"), done)
		return
	}
	if e.API.Status().HelperReinstall {
		ReinstallHelper(e, true, done)
		return
	}
	if e.API.TUNHelperInstalled() {
		e.runTUN(SwitchTurningOn, func() error { return e.API.SetTUN(true) }, i18n.T("TUN 模式已开启"), done)
		return
	}
	if NoTUNHelper(e) {
		e.Toast(i18n.T("Linux 版暂不支持 TUN 模式，请先使用系统代理"), true)
		e.Redraw() // the switch goes back to off
		return
	}
	e.Confirm(i18n.T("安装权限组件"), i18n.T("TUN 模式需要一个随系统运行的权限组件来创建虚拟网卡。安装时会请求管理员权限，只需一次。"), i18n.T("安装并开启"), false, func() {
		e.runTUN(SwitchTurningOn, func() error { return installTUN(e, true) }, i18n.T("权限组件已安装，TUN 模式已开启"), done)
	})
}

// ReinstallHelper replaces a helper that does not fit this Lanflow or its core
// (Status.HelperReinstall; administrator prompt). When TUN is saved on it is then switched on again,
// which restarts the core through the new helper. done is as SetTUN's, and
// so is what a job under way does.
func ReinstallHelper(e *Env, tunWanted bool, done func(err error)) {
	if _, busy := e.TUNTurning(); busy {
		return
	}
	way := SwitchOff
	if tunWanted {
		way = SwitchTurningOn
	}
	ask := e.ConfirmOnce
	if ask == nil {
		ask = func(_, title, body, okLabel string, onOK func()) { e.Confirm(title, body, okLabel, false, onOK) }
	}
	key := "reinstall-helper"
	if tunWanted {
		key += "-tun"
	}
	ask(key, i18n.T("重新安装权限组件"), i18n.T("Lanflow 或内核已更新，重新安装权限组件后才能使用 TUN 模式。安装时会请求管理员权限。"), i18n.T("重新安装"), func() {
		if !e.API.Status().HelperReinstall { // done from elsewhere meanwhile
			if tunWanted && !e.API.Status().TUN {
				SetTUN(e, true, done)
			}
			return
		}
		e.runTUN(way, func() error { return installTUN(e, tunWanted) }, i18n.T("权限组件已重新安装"), done)
	})
}

// installTUN installs the helper and, with on, turns TUN on through it.
func installTUN(e *Env, on bool) error {
	if err := e.API.InstallTUNHelper(); err != nil || !on {
		return err
	}
	err := e.API.SetTUN(true)
	if err == app.ErrHelperRequired {
		return errors.New(i18n.T("权限组件已安装，但暂时无法连接。请稍后再试一次"))
	}
	return err
}
