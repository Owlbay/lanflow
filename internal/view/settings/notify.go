package settings

import (
	"slices"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
)

// 常规 › 系统通知 (specs/notifications §9). The switches show what comes of
// them: off without the permission, whatever is stored, and off for a channel
// turned off in Android's settings.

// notifySection is the switches of the notifications of the system. UI thread.
func (p *Page) notifySection(c *ui.Context, s model.Settings) {
	e := p.e
	looked := ui.Local(ui.Box(c.Key("notifications")).Absolute(), "looked", func() bool { return false })
	if !*looked { // nothing tells of a change in the system's settings
		*looked = true
		e.RecheckPermissions()
	}
	off := e.API.AndroidChannelsOff()
	e.Kit.Section(c, i18n.T("系统通知"), "", func() {
		p.notifyRefused(c)
		for _, cat := range e.NotifyCategories() {
			switch cat {
			case app.CategoryConn:
				desc := i18n.T("内核、系统代理或 TUN 停了，需要你处理时")
				if e.Mobile {
					desc = i18n.T("VPN 断开，需要你处理时")
				}
				p.notifyRow(c, s, cat, i18n.T("连接中断"), desc, off.ConnOff)
			case app.CategorySubs:
				p.notifyRow(c, s, cat, i18n.T("订阅与同步"), i18n.T("连续 24 小时更新不了，或需要你确认时"), off.SubsOff)
			case app.CategoryAsks:
				p.notifyRow(c, s, cat, i18n.T("Agent 请求授权"), i18n.T("1 分钟内没有回答会自动拒绝"), false)
			}
		}
		if e.Mobile && env.Material() {
			p.notifyRow(c, s, env.NotifySpeed, i18n.T("通知栏实时速度"), i18n.T("分别显示代理和直连的速度"), off.StatusOff)
		}
	})
}

// notifyRefused says that the system does not let Lanflow notify, and has the
// way out: what the user had clicked is done once it does.
func (p *Page) notifyRefused(c *ui.Context) {
	e := p.e
	use := env.PermissionUse{ID: perm.Notifications}
	if len(e.NotifyAsked()) > 0 {
		use.Ask = e.RetryNotify
	}
	n := e.PermissionNote(use)
	switch e.API.NotificationPermission() {
	case perm.Denied, perm.Blocked, perm.Restricted:
		e.PermissionRow(c, i18n.T("通知未允许"), n, nil)
	}
}

// notifyRow is the switch of cat; closed is that the user has turned it off in
// the system settings, where alone it is turned on again.
func (p *Page) notifyRow(c *ui.Context, s model.Settings, cat app.NoticeCategory, label, desc string, closed bool) {
	e := p.e
	st := e.API.NotificationPermission()
	on := s.Android.NotifySpeed
	if cat != env.NotifySpeed {
		on = app.NotifyOn(s, cat)
	}
	n := env.PermissionNote{Text: desc}
	tap := func() { e.AskNotify(cat) }
	switch {
	case !st.Given():
		on = false
		n.Restricted = st == perm.Restricted || st == perm.Unsupported
		if w := e.PermissionNote(env.PermissionUse{ID: perm.Notifications}); w.Waiting && slices.Contains(e.NotifyAsked(), cat) {
			n = w
			n.Button = "" // the switch calls it off
			if cancel := n.OnTap; cancel != nil {
				n.OnTap = func() { e.UnaskNotify(cat, cancel) }
			}
		}
	case closed:
		on, n.Text = false, i18n.T("已在系统中关闭")
		tap = func() { e.OpenPermissionSettings(perm.Notifications) }
	default:
		tap = func() {
			if cat == env.NotifySpeed {
				s.Android.NotifySpeed = !on
			} else {
				app.SetNotify(&s, cat, !on)
			}
			p.save(s, "", nil)
		}
	}
	e.PermissionRow(c, label, n, func() {
		env.PermissionSwitch(c.Key(label), env.SwitchRow, on, label, n, tap).
			Disabled(n.Restricted || !n.Waiting && p.saving)
	})
}
