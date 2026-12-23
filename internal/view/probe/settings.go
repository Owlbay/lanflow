package probe

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// 检测设置: which sources a check asks, which lists it compares with, 更多服务
// and the history (Settings.Probe). A dialog on the desktop, a pushed page
// on a phone (docs/phone-ui.md); every switch is saved at once.

// openSettings shows 检测设置.
func (p *Page) openSettings() {
	if env.PhoneUI && p.e.Phone {
		p.choosing.Store(false)
		p.phoneSettings.Store(true)
		return
	}
	p.settings = true
}

// change saves what fn changes of 检测设置, on top of the settings as they
// are then: whatever else was saved in the meantime stays.
func (p *Page) change(fn func(set *model.ProbeSettings)) {
	p.saving = true
	p.e.Then(func() error {
		return app.EditSettings(p.e.API, func(s *model.Settings) { fn(&s.Probe) })
	}, func(err error) {
		p.saving = false
		if err != nil {
			p.e.Toast(err.Error(), true)
		}
	})
}

// updateLists downloads the lists that are on.
func (p *Page) updateLists() {
	p.e.Run(func() error { return p.e.API.UpdateProbeLists(nil) }, "")
}

// clearHistory deletes the records of every exit once the user agrees.
func (p *Page) clearHistory() {
	p.e.Confirm(i18n.T("清除检测历史？"), i18n.T("会删除本机上全部出口的检测记录，无法撤销。"), i18n.T("清除"), true, func() {
		p.e.Run(p.e.API.ClearProbeHistory, i18n.T("已清除检测历史"))
	})
}

func (p *Page) settingsDialog(c *ui.Context, t *ui.Theme) {
	env.Dialog(c, &p.settings, env.DialogOptions{Title: i18n.T("检测设置"), Width: 600}, func() {
		ui.Scroll(c.Key("probe-settings")).Shrink(1).MinHeight(0).Children(func() {
			ui.Column(c).Gap(24).Children(func() { p.settingsBody(c, t) })
		})
	}, func() {
		if env.DialogButton(ui.PrimaryButton(c, i18n.T("完成")), p.e.Touch).Clicked() {
			p.settings = false
		}
	})
}

// settingsBody is the four groups, the same in the dialog and on a phone.
func (p *Page) settingsBody(c *ui.Context, t *ui.Theme) {
	set, lists := p.e.API.Settings().Probe, p.e.API.ProbeLists()
	k := p.e.Kit
	sw := func(label, desc string, on bool, fn func(set *model.ProbeSettings, on bool)) {
		p.switchRow(c, label, desc, on, func(on bool) { p.change(func(set *model.ProbeSettings) { fn(set, on) }) })
	}

	k.Section(c, i18n.T("在线来源"), i18n.T("经所选出口访问，下次检测起生效；选直连时对方看到的是本机公网 IP"), func() {
		sw("IPQuery", i18n.T("访问 api.ipquery.io，取风险分和 VPN、代理、机房等标记。它会看到出口 IP。"), set.IPQuery, func(s *model.ProbeSettings, on bool) { s.IPQuery = on })
		sw("IPPure", i18n.T("访问 my.ippure.com，取风险分和住宅、广播标记。它会看到出口 IP。"), set.IPPure, func(s *model.ProbeSettings, on bool) { s.IPPure = on })
		sw(i18n.T("登记与路由"), registryAsks(), set.Registry, func(s *model.ProbeSettings, on bool) { s.Registry = on })
		sw(i18n.T("双栈"), stacksAsk(), set.DualStack, func(s *model.ProbeSettings, on bool) { s.DualStack = on })
	})

	state := func(group string) { p.listStates(c, t, lists, group) }
	k.Section(c, i18n.T("本地名单"), i18n.T("首次检测时下载，全部约 15 MB；之后检测时更新到期的，关闭后重新启用时立即下载。先经代理，失败再直连"), func() {
		sw(i18n.T("官方网段与 Tor"), i18n.T("从 Tor Project、AWS、Google、Oracle 和 Cloudflare 下载，约 3.3 MB。它们会看到下载所用的 IP。"), set.NetworkLists, func(s *model.ProbeSettings, on bool) { s.NetworkLists = on })
		state("network")
		sw("Spamhaus DROP", i18n.T("从 spamhaus.org 下载被劫持或专供恶意活动的网段，约 160 KB。它会看到下载所用的 IP。"), set.SpamhausDROP, func(s *model.ProbeSettings, on bool) { s.SpamhausDROP = on })
		state("drop")
		sw(i18n.T("iCloud 专用代理"), i18n.T("从 mask-api.icloud.com 下载 Apple 公布的网段，约 12 MB。Apple 会看到下载所用的 IP。"), set.AppleRelay, func(s *model.ProbeSettings, on bool) { s.AppleRelay = on })
		state("relay")
		idle := slices.ContainsFunc(lists, func(l model.ProbeList) bool { return l.Enabled && !l.Updating })
		p.actionRow(c, i18n.T("更新名单"), i18n.T("地址只在本机与名单比对；关闭名单时删除已下载的文件"), i18n.T("立即更新"), false, !idle, p.updateLists)
	})

	k.Section(c, i18n.T("更多服务"), "", func() {
		sw(i18n.T("检测更多服务"), i18n.T("检测时一并访问 GitHub、GitHub Copilot、Docker Hub、npm、PyPI、Google 和 Apple，只看能否连上，不登录账号。它们会看到出口 IP。"), set.MoreServices, func(s *model.ProbeSettings, on bool) { s.MoreServices = on })
	})

	k.Section(c, i18n.T("历史"), "", func() {
		sw(i18n.T("记录检测历史"), i18n.T("只存在本机，保留 30 天；不存 IP 地址和节点名，不进入同步、备份和诊断包。关闭后不再记录，已有记录保留。"), set.History, func(s *model.ProbeSettings, on bool) { s.History = on })
		p.actionRow(c, i18n.T("清除历史"), i18n.T("删除全部出口的检测记录"), i18n.T("清除历史…"), true, false, p.clearHistory)
	})
}

// registryAsks and stacksAsk say whom 登记与路由 and 双栈 contact and what
// that tells them. Their lines on the page say it too.
func registryAsks() string {
	return i18n.T("向地址所属的登记机构、RIPEstat 和 Cloudflare 查询登记、路由与反向域名。它们会看到出口 IP 和所查的地址。")
}

func stacksAsk() string {
	return i18n.T("分别用 IPv4 和 IPv6 访问 Cloudflare。它会看到出口的两种地址。")
}

// listStates are the lists of group that are on: entries, size, age and
// what went wrong.
func (p *Page) listStates(c *ui.Context, t *ui.Theme, lists []model.ProbeList, group string) {
	var r row
	for _, l := range lists {
		if l.Group != group || !l.Enabled {
			continue
		}
		r.detail = append(r.detail, kv{k: listName(l.ID), v: listState(l)})
		if l.ID == "drop" && l.Entries > 0 {
			r.notes = append(r.notes, spamhausNote(lists))
		}
	}
	if len(r.detail) == 0 {
		return
	}
	pad, keyW := float32(12), detailKeyWidth(c, r)
	if env.PhoneUI && p.e.Phone {
		pad, keyW = 14, phoneKeyWidth
	}
	ui.Column(c.Key("lists:" + group)).Gap(6).PaddingX(pad).PaddingY(8).Children(func() { drawDetail(c, t, r, keyW) })
}

func listState(l model.ProbeList) string {
	var out []string
	if l.Updating {
		out = append(out, i18n.T("下载中…"))
	}
	if l.Entries > 0 {
		out = append(out, i18n.Tf("%s 条", env.FmtInt(int64(l.Entries))), env.FmtBytes(l.Size), i18n.Tf("更新于 %s", env.FmtAgo(l.UpdatedAt)))
	} else if !l.Updating && l.Error == "" {
		out = append(out, i18n.T("未下载"))
	}
	if l.Expired {
		out = append(out, i18n.T("已过期"))
	}
	if l.Partial && !l.Updating {
		out = append(out, i18n.T("下载不完整"))
	}
	if l.Error != "" && !l.Updating {
		out = append(out, failedText(l))
	}
	return strings.Join(out, " · ")
}

// switchRow is a switch with its name and what turning it on means.
func (p *Page) switchRow(c *ui.Context, label, desc string, on bool, set func(on bool)) {
	v := on
	if env.PhoneUI && p.e.Phone {
		if phoneSwitch(c, label, desc, &v, p.saving) {
			set(v)
		}
		return
	}
	p.e.Kit.Row(c, label, desc, func() {
		if ui.Switch(c.Key(label), &v).Label(label).Disabled(p.saving).Changed() {
			set(v)
		}
	})
}

// actionRow is something to do: a button after its name, on a phone the
// row itself.
func (p *Page) actionRow(c *ui.Context, label, desc, button string, danger, disabled bool, run func()) {
	if env.PhoneUI && p.e.Phone {
		if env.ActionRow(c, button, danger, disabled).Clicked() {
			run()
		}
		return
	}
	p.e.Kit.Row(c, label, desc, func() {
		if ui.Button(c.Key(label), button).Disabled(disabled).Clicked() {
			run()
		}
	})
}
