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

// The states of Page.settings, the only record of whether 检测设置 is open.
// What a phone pushed becomes a dialog once the window is wide enough for one
// (View), and Hidden leaves it as any other; a dialog stays one in a window
// made narrower, as all of Lanflow's do.
const (
	settingsShut int32 = iota
	settingsPushed
	settingsOpen
)

// openSettings shows 检测设置.
func (p *Page) openSettings() {
	if env.PhoneUI && p.e.Phone {
		p.choosing.Store(false)
		p.settings.Store(settingsPushed)
		return
	}
	p.settings.Store(settingsOpen)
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

// clearHistory deletes the records of every exit once the user agrees. done
// is the message then, "" where the page shows that they are gone.
func (p *Page) clearHistory(done string) {
	p.e.Confirm(i18n.T("清除检测历史？"), i18n.T("会删除本机上全部出口的检测记录，无法撤销。"), i18n.T("清除"), true, func() {
		p.e.Run(p.e.API.ClearProbeHistory, done)
	})
}

func (p *Page) settingsDialog(c *ui.Context) {
	open := p.settings.Load() == settingsOpen
	if !open {
		return
	}
	env.Dialog(c.Key("probe-settings"), &open, env.DialogOptions{Title: i18n.T("检测设置"), Width: 600}, func() {
		env.DialogFields(c, 24, func() { p.settingsBody(c) })
	}, func() {
		env.Button(c, env.Btn{Kind: env.Primary, Label: i18n.T("完成"), OnClick: func() { p.settings.Store(settingsShut) }})
	})
	if !open { // Escape, a press outside, a sheet pulled down
		p.settings.Store(settingsShut)
		c.Invalidate()
	}
}

// settingsBody is the four groups, the same in the dialog and on a phone.
func (p *Page) settingsBody(c *ui.Context) {
	set, lists := p.e.API.Settings().Probe, p.e.API.ProbeLists()
	sw := func(label, desc string, on bool, fn func(set *model.ProbeSettings, on bool)) {
		p.switchRow(c, label, desc, on, func(on bool) { p.change(func(set *model.ProbeSettings) { fn(set, on) }) })
	}

	p.section(c, i18n.T("在线来源"), i18n.T("经所选出口访问；选直连时对方看到的是本机公网 IP"), func() {
		sw("IPQuery", i18n.T("访问 api.ipquery.io，取风险分和 VPN、代理、机房等标记。它会看到出口 IP。"), set.IPQuery, func(s *model.ProbeSettings, on bool) { s.IPQuery = on })
		sw("IPPure", i18n.T("访问 my.ippure.com，取风险分和住宅、广播标记。它会看到出口 IP。"), set.IPPure, func(s *model.ProbeSettings, on bool) { s.IPPure = on })
		sw(i18n.T("登记与路由"), registryAsks(), set.Registry, func(s *model.ProbeSettings, on bool) { s.Registry = on })
		sw(i18n.T("双栈"), stacksAsk(), set.DualStack, func(s *model.ProbeSettings, on bool) { s.DualStack = on })
	})

	state := func(group string) { p.listStates(c, lists, group) }
	p.section(c, i18n.T("本地名单"), i18n.T("首次检测时下载，全部约 15 MB；之后检测时更新到期的，重新启用时立即下载。先经代理，失败再直连"), func() {
		sw(i18n.T("官方网段与 Tor"), i18n.T("从 Tor Project、AWS、Google、Oracle 和 Cloudflare 下载，约 3.3 MB。它们会看到下载所用的 IP。"), set.NetworkLists, func(s *model.ProbeSettings, on bool) { s.NetworkLists = on })
		state("network")
		sw("Spamhaus DROP", i18n.T("从 spamhaus.org 下载被劫持或专供恶意活动的网段，约 160 KB。它会看到下载所用的 IP。"), set.SpamhausDROP, func(s *model.ProbeSettings, on bool) { s.SpamhausDROP = on })
		state("drop")
		sw(i18n.T("iCloud 专用代理"), i18n.T("从 mask-api.icloud.com 下载 Apple 公布的网段，约 12 MB。Apple 会看到下载所用的 IP。"), set.AppleRelay, func(s *model.ProbeSettings, on bool) { s.AppleRelay = on })
		state("relay")
		idle := slices.ContainsFunc(lists, func(l model.ProbeList) bool { return l.Enabled && !l.Updating })
		p.actionRow(c, i18n.T("名单"), i18n.T("地址只在本机与名单比对；关闭名单时删除已下载的文件"), i18n.T("立即更新"), !idle, p.updateLists)
	})

	p.section(c, i18n.T("更多服务"), "", func() {
		sw(i18n.T("检测更多服务"), i18n.T("访问 GitHub、GitHub Copilot、Docker Hub、npm、PyPI、Google 和 Apple，只看能否连上，不登录账号。它们会看到出口 IP。"), set.MoreServices, func(s *model.ProbeSettings, on bool) { s.MoreServices = on })
	})

	p.section(c, i18n.T("历史"), "", func() {
		sw(i18n.T("记录检测历史"), i18n.T("只存在本机，保留 30 天；不存 IP 地址和节点名，不进入同步、备份和诊断包。关闭后已有记录保留。"), set.History, func(s *model.ProbeSettings, on bool) { s.History = on })
		p.actionRow(c, i18n.T("全部出口的记录"), "", i18n.T("清除历史…"), false, func() { p.clearHistory(i18n.T("已清除检测历史")) })
	})
}

// section is a Kit.Section, note under its card where there is no room for it
// beside the title.
func (p *Page) section(c *ui.Context, title, note string, body func()) {
	if note == "" || env.FormOf(c) != env.FormPhone && env.TextScale(c) == 1 {
		p.e.Kit.Section(c, title, note, body)
		return
	}
	ui.Column(c).Gap(8).Shrink(0).FillWidth().Children(func() {
		p.e.Kit.Section(c, title, "", body)
		env.Text(c, env.TextCaption, note).TextColor(env.Tokens(c).Muted).PaddingX(4)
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
func (p *Page) listStates(c *ui.Context, lists []model.ProbeList, group string) {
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
	ui.Column(c.Key("lists:"+group)).Gap(8).Padding(10, 20).Children(func() { drawDetail(c, r, detailKeyWidth(c, r)) })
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

// switchRow is a switch with its name and what turning it on means, which
// screen readers read with the switch.
func (p *Page) switchRow(c *ui.Context, label, desc string, on bool, set func(on bool)) {
	p.e.Kit.Row(c, label, desc, func() {
		if env.Switch(c.Key(label), env.SwitchRow, env.SwitchOf(on), label, nil).Description(desc).Disabled(p.saving).Clicked() {
			set(!on)
		}
	})
}

// actionRow is something to do: a button after what it is done to.
func (p *Page) actionRow(c *ui.Context, label, desc, button string, disabled bool, run func()) {
	p.e.Kit.Row(c, label, desc, func() {
		env.Button(c.Key(label), env.Btn{Kind: env.Secondary, OnCard: true, Label: button, Disabled: disabled, OnClick: run})
	})
}
