package settings

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// ---- 覆写 on a phone ----

// overridePhone is the 覆写 tab on a phone: the explanation as a note,
// an entry a row pushing its page, the ways to add one as action rows,
// each subscription a row pushing its choices, 运行时配置 a row. The editor
// (YAML or script) and the runtime config stay dialogs.
func (p *Page) overridePhone(c *ui.Context, list []model.Override, subIDs map[string]bool) {
	e := p.e
	if len(list) == 0 {
		overrideIntro(c).PaddingX(4)
	}
	p.phoneSection(c, i18n.T("覆写列表"), orderNote(len(list)), func() {
		for _, o := range list {
			id := o.ID
			ui.Column(c.Key("ov-" + id)).FillWidth().Children(func() {
				desc := overrideMeta(o)
				if subIDs[id] {
					desc = i18n.T("订阅覆写") + " · " + desc
				}
				if o.Global {
					desc = i18n.T("全局") + " · " + desc
				}
				value := i18n.T("已启用")
				if !o.Enabled {
					value = i18n.T("已停用")
				}
				if p.navRow(c, o.Name, desc, value) {
					p.pushOverride(o)
				}
			})
		}
		if actionRow(c, i18n.T("新建…"), false, false).Clicked() {
			p.pushEdit(i18n.T("新建覆写"), "", "", func(v string) error {
				if name := strings.TrimSpace(v); name != "" {
					p.saveEntry(model.Override{Name: name, Enabled: true, Source: model.OverrideLocal}, "")
				}
				return nil
			}, placeholderOpt(i18n.T("覆写名称")))
		}
		if actionRow(c, i18n.T("从文件导入…"), false, false).Clicked() {
			go p.importOverrideFile()
		}
		if actionRow(c, i18n.T("从链接导入…"), false, false).Clicked() {
			d := &p.ovl.link
			d.name, d.url, d.err = "", "", ""
			p.pushPage(i18n.T("从链接导入覆写"), p.phoneOverrideLink)
		}
	})
	p.phoneSection(c, i18n.T("订阅使用的覆写"), "", func() {
		subs := e.API.Subscriptions()
		if len(subs) == 0 {
			env.Text(c, env.TextBody, i18n.T("还没有订阅")).TextColor(env.Tokens(c).Muted).Padding(12, 20)
		}
		byID := map[string]model.Override{}
		for _, o := range list {
			byID[o.ID] = o
		}
		for _, s := range subs {
			ui.Column(c.Key("sub-" + s.ID)).FillWidth().Children(func() {
				desc := selectionDesc(s, byID)
				if s.Current {
					desc = i18n.T("当前") + " · " + desc
				}
				if p.navRow(c, s.Name, desc, "") {
					p.pushSelection(s, list)
				}
			})
		}
	})
	e.Kit.Section(c, i18n.T("合成结果"), "", func() {
		if p.navRow(c, i18n.T("运行时配置"), i18n.T("最终交给内核的配置"), "") {
			p.openRuntime()
		}
	})
}

// pushOverride pushes the page of entry o; its name saves as the page pops.
func (p *Page) pushOverride(o model.Override) {
	d := &p.ovl.name
	d.open, d.id, d.text = false, o.ID, o.Name
	d.session++
	id := o.ID
	p.pushPage(o.Name, func(c *ui.Context) { p.phoneOverride(c, id) })
	p.sub.back = func() {
		name := strings.TrimSpace(d.text)
		if d.id != id || name == "" {
			return
		}
		for _, o := range p.e.API.OverrideList() {
			if o.ID == id && o.Name != name {
				o.Name = name
				p.saveEntry(o, "")
			}
		}
	}
}

// phoneOverride is an entry's page: its name, its switches, what can be
// done with it, and 删除 in red.
func (p *Page) phoneOverride(c *ui.Context, id string) {
	e := p.e
	list := p.overrides()
	index := slices.IndexFunc(list, func(o model.Override) bool { return o.ID == id })
	if index < 0 {
		p.sub = nil // deleted
		return
	}
	o := list[index]
	p.mu.Lock()
	busy := p.ovl.busy[id]
	p.mu.Unlock()
	phoneInput(c, "ov-name", i18n.T("覆写名称"), &p.ovl.name.text, i18n.T("覆写名称"), false, false)
	phoneFoot(c, overrideMeta(o))
	phoneActions(c, func() {
		on := o.Enabled
		if p.phoneSwitchRow(c, "ov-on", i18n.T("启用"), "", &on, busy) {
			n := o
			n.Enabled = on
			p.saveEntry(n, "")
		}
		global := o.Global
		if p.phoneSwitchRow(c, "ov-global", i18n.T("作用于所有订阅"), "", &global, busy || id == "global") {
			n := o
			n.Global = global
			p.saveEntry(n, "")
		}
	})
	phoneActions(c, func() {
		rowLabel := i18n.T("编辑 YAML…")
		if o.IsScript() {
			rowLabel = i18n.T("编辑脚本…")
		}
		if actionRow(c, rowLabel, false, false).Clicked() {
			p.openOverride(id)
		}
		if actionRow(c, i18n.T("上移"), false, index == 0).Clicked() {
			p.moveOverride(id, -1)
		}
		if actionRow(c, i18n.T("下移"), false, index >= len(list)-1).Clicked() {
			p.moveOverride(id, 1)
		}
		if o.Source == model.OverrideURL {
			label := i18n.T("更新")
			if busy {
				label = i18n.T("更新中")
			}
			if actionRow(c, label, false, busy).Clicked() {
				p.updateOverride(o)
			}
			if actionRow(c, i18n.T("复制链接"), false, false).Clicked() {
				c.WriteClipboard(o.URL)
				e.Toast(i18n.T("已复制"), false)
			}
		}
	})
	phoneActions(c, func() {
		if actionRow(c, i18n.T("删除覆写"), true, busy).Clicked() {
			p.sub = nil
			p.deleteOverride(o)
		}
	})
}

// phoneOverrideLink imports an override from a link: the link, its name,
// 导入; the page closes once it is in.
func (p *Page) phoneOverrideLink(c *ui.Context) {
	e := p.e
	d := &p.ovl.link
	if env.AddressKeys(phoneInput(c, "ov-url", i18n.T("覆写链接"), &d.url, "https://", true, d.busy)).Changed() {
		d.err = ""
	}
	phoneInput(c, "ov-link-name", i18n.T("覆写名称"), &d.name, i18n.T("名称（留空则用文件名）"), false, d.busy)
	if d.err != "" {
		phoneDangerNote(c, d.err)
	}
	phoneFoot(c, i18n.T("支持 YAML 和 JavaScript 文件的链接。"))
	label := i18n.T("导入")
	if d.busy {
		label = i18n.T("正在下载…")
	}
	wideButton(c, env.Btn{Kind: env.Primary, Label: label, Busy: d.busy, Disabled: d.busy, OnClick: func() {
		u := strings.TrimSpace(d.url)
		if !httpURL(u) {
			d.err = i18n.T("请输入以 http:// 或 https:// 开头的链接。")
			return
		}
		name := overrideLinkName(u, d.name)
		d.busy, d.err = true, ""
		page := p.sub
		var saved model.Override
		e.FlushUndo()
		e.Then(func() error {
			var err error
			saved, err = e.API.SaveOverrideEntry(model.Override{Name: name, Enabled: true, Source: model.OverrideURL, URL: u})
			return err
		}, func(err error) {
			d.busy = false
			if err != nil {
				d.err = err.Error()
				return
			}
			if p.sub == page {
				p.sub = nil
			}
			e.Toast(importedScriptNote(saved, i18n.Tf("已导入「%s」", name)), false)
		})
	}})
}

// pushSelection pushes a subscription's choice of overrides; the choice
// saves as the page pops.
func (p *Page) pushSelection(s model.Subscription, list []model.Override) {
	p.openSelection(s, list)
	d := &p.ovl.sel
	d.open = false // a page here, not the dialog
	subID := s.ID
	p.pushPage(s.Name, p.phoneSelection)
	p.sub.back = func() {
		e := p.e
		var ids []string
		changed := false
		for _, o := range p.overrides() {
			if o.Global {
				continue
			}
			// Against what the page opened with, not the subscription:
			// that still names an override whose deletion may be undone.
			changed = changed || d.chosen[o.ID] != d.was[o.ID]
			if d.chosen[o.ID] {
				ids = append(ids, o.ID)
			}
		}
		if !changed {
			return
		}
		for _, s := range e.API.Subscriptions() {
			if s.ID == subID {
				s.Overrides = ids
				e.FlushUndo()
				e.Run(func() error { return e.API.EditSubscription(s) }, i18n.T("已保存"))
			}
		}
	}
}

// phoneSelection lists the overrides with the subscription's checked; the
// global ones always are.
func (p *Page) phoneSelection(c *ui.Context) {
	e := p.e
	d := &p.ovl.sel
	list := p.overrides()
	phoneGroup(c, func() {
		if len(list) == 0 {
			env.Text(c, env.TextBody, i18n.T("还没有覆写")).TextColor(env.Tokens(c).Muted).Padding(12, 20)
		}
		for _, o := range list {
			ui.Column(c.Key("sel-" + o.ID)).FillWidth().Children(func() {
				if o.Global {
					p.phoneValueRow(c, o.Name, "", i18n.T("全局"))
					return
				}
				if phoneCheckRow(c, e.Kit, o.Name, d.chosen[o.ID]) {
					d.chosen[o.ID] = !d.chosen[o.ID]
				}
			})
		}
	})
}
