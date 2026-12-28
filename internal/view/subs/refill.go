package subs

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// What cannot be read (API.Unreadable) on the 订阅 page: the banner over the
// list, and the list of what is to be entered again.

func (p *Page) keyBanner(c *ui.Context, place env.BannerPlace) {
	u := p.e.API.Unreadable()
	if u.Reason != model.UnreadableWaiting {
		p.refused.Forget()
	}
	var again func()
	if p.refused.Any() {
		again = p.refused.Retry
	}
	p.e.KeyBanner(c.Key("key"), place, again, func() { p.refill = true })
}

// saysWaiting reports whether keyBanner is in sight and says that the keychain
// has to be allowed.
func (p *Page) saysWaiting() bool {
	u := p.e.API.Unreadable()
	return p.shown && !p.aggOnly && !p.agg.open && u.Reason == model.UnreadableWaiting && len(u.Links)+len(u.Aggregates) > 0
}

// refuses is KeyWork.Refused of what is called name: keyBanner says it, with a
// button that does the same again. Where the banner does not show, it is
// notified.
func (p *Page) refuses(name string) func(err error, again func()) {
	return func(err error, again func()) {
		if p.saysWaiting() {
			p.refused.Add(name, err, again)
		} else {
			p.e.NoteRefused(name, err, again)
		}
	}
}

// reading does then with the subscription id, whose link waits for the
// keychain, once that can be read, and lost (nil: it is notified) when it turns
// out that it cannot.
func (p *Page) reading(name, id string, then, lost func(sub model.Subscription)) {
	with := func(do func(sub model.Subscription)) func() {
		if do == nil {
			return nil
		}
		return func() {
			for _, s := range p.e.API.Subscriptions() {
				if s.ID == id {
					do(s)
				}
			}
		}
	}
	p.e.Reading(name, func(u model.Unreadable) bool { return isAmong(u.Links, id) }, with(then), with(lost))
}

// linkWaits reports whether the link of s is there once the keychain is given.
func (p *Page) linkWaits(s model.Subscription) bool {
	return s.LinkLocked && p.e.API.Unreadable().Reason == model.UnreadableWaiting
}

func (p *Page) sourcesLocked(s model.Subscription) bool {
	return s.Source == model.SourceAggregate && isAmong(p.e.API.Unreadable().Aggregates, s.ID)
}

func isAmong(items []model.UnreadableItem, id string) bool {
	for _, it := range items {
		if it.ID == id {
			return true
		}
	}
	return false
}

// copyText copies outside of a build, where ui.Context does it.
func copyText(s string) { _ = mygo.Clipboard.Write(transfer.TextData(s)) }

// refillDialog lists what is to be entered again; a row opens where that is
// done.
func (p *Page) refillDialog(c *ui.Context) {
	u := p.e.API.Unreadable()
	if !u.ToEnter() {
		p.refill = false
	}
	goTo := func(fn func()) func() { return func() { p.refill = false; fn() } }
	env.Dialog(c.Key("refill"), &p.refill, env.DialogOptions{Title: i18n.T("重新填写")}, func() {
		env.DialogFields(c, 12, func() {
			group := func(title string, items []model.UnreadableItem, open func(id string)) {
				if len(items) == 0 {
					return
				}
				env.RowGroup(c.Key(title), func() {
					for _, it := range items {
						env.RowAction(c.Key(it.ID), env.Btn{Label: it.Name, OnClick: goTo(func() { open(it.ID) })})
					}
				}, env.RowGroupOptions{Title: title})
			}
			if u.Auth {
				env.RowGroup(c.Key("auth"), func() {
					env.RowAction(c, env.Btn{Label: i18n.T("代理认证"), OnClick: goTo(func() { p.e.Navigate(env.Settings, "advanced#"+i18n.T("代理认证")) })})
				})
			}
			group(i18n.T("订阅链接"), u.Links, func(id string) {
				for _, s := range p.e.API.Subscriptions() {
					if s.ID == id {
						p.showEdit(s)
					}
				}
			})
			group(i18n.T("节点密码"), u.Nodes, func(id string) { p.e.Navigate(env.Proxies, env.EditNodeArg(id)) })
			passwords := make([]model.UnreadableItem, len(u.Passwords))
			for i, id := range u.Passwords {
				passwords[i].ID = id
				passwords[i].Name, _ = env.LostPassword(id)
			}
			group(i18n.T("其他密码"), passwords, func(id string) {
				_, at := env.LostPassword(id)
				p.e.Navigate(env.Settings, at)
			})
			group(i18n.T("聚合订阅：删除后重新创建"), u.Aggregates, func(string) { p.e.Navigate(env.Aggregate, "") })
		})
	}, nil)
}
