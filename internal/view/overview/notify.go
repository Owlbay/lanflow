package overview

import (
	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
)

// notifyOffer is the line that offers notifications of the system once the
// user is connected (specs/permission-on-use §3.7). UI thread only.
type notifyOffer struct {
	connected bool // since the page is there: it stays when the connection goes
	closed    bool // here; UIState.NotificationOfferClosed keeps it
}

// notifyCard offers them until the user has answered the system, or closes
// the line for good.
func (p *Page) notifyCard(c *ui.Context, st model.Status) {
	e, o := p.e, &p.offer
	o.connected = o.connected || env.ConnStateOf(st, e.Mobile) == env.ConnOn
	show := o.connected && !o.closed && e.API.NotificationPermission() == perm.NotAsked && !e.API.UIState().NotificationOfferClosed

	detail := i18n.T("不开启时，只在应用内显示")
	if e.Mobile && env.Material() {
		detail = i18n.T("也会在通知栏显示连接状态和停止按钮")
	}
	n := e.PermissionNote(env.PermissionUse{ID: perm.Notifications, Purpose: detail})
	n.Button = i18n.T("开启|通知")
	if !n.Waiting {
		n.OnTap = func() { e.AskNotify(e.NotifyCategories()...) }
	}
	dismiss := func() {
		env.Button(c.Key("dismiss"), env.Btn{Kind: env.Plain, Icon: "close", IconOnly: true, Label: i18n.T("不再显示"), OnClick: func() {
			o.closed = true
			e.SaveUIState("notification-offer", func(u *model.UIState) { u.NotificationOfferClosed = true })
		}})
	}
	row, end := n, func() {
		env.PermissionButton(c, n)
		dismiss()
	}
	if env.FormOf(c) == env.FormPhone { // the button is a row of its own
		row.Button, end = i18n.T("开启通知"), dismiss
	} else {
		row.Button = ""
	}
	env.Slot(c.Key("notify-offer"), show, env.BannerPlace{Gap: env.Sizes(c).CardGap}, func() {
		env.Card(c).Clip().Dividers(1, env.CardHair(c)).Children(func() {
			e.PermissionRow(c, i18n.T("断线时通知你"), row, end)
		})
	})
}
