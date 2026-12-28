package settings

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// overrideListUI is the state of the override list's own dialogs: naming
// (new entry / rename), import from a link, and a subscription's selection.
type overrideListUI struct {
	name struct {
		open    bool
		id      string // "" = a new entry
		text    string
		was     string // text as the dialog opened
		session int
	}
	link struct {
		open      bool
		name, url string
		busy      bool
		urlErr    string // what is wrong with the link
		err       string // why the download failed
	}
	sel struct {
		open    bool
		subID   string
		subName string
		chosen  map[string]bool
		was     map[string]bool // chosen as the dialog opened
	}
	busy      map[string]bool // override ID → an update / save runs
	openAfter string          // editor to open once a new entry is saved (set by jobs)
}

// effectiveLines counts the lines that are neither blank nor comments.
func effectiveLines(text string) int {
	n := 0
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			n++
		}
	}
	return n
}

func linesDesc(text string) string {
	if n := effectiveLines(text); n > 0 {
		return i18n.Tf("%d 行有效内容", n)
	}
	return i18n.T("未设置")
}

// overrideMeta is the muted line under an entry's name.
func overrideMeta(o model.Override) string {
	meta, updated := overrideFacts(o)
	return meta + updated
}

// overrideFacts are the parts of overrideMeta: what the entry is, and when it
// was updated, "" for one never downloaded.
func overrideFacts(o model.Override) (meta, updated string) {
	meta = linesDesc(o.Text)
	if o.IsScript() {
		meta = i18n.T("脚本 · ") + meta
	}
	if o.Source == model.OverrideURL {
		meta += i18n.T(" · 链接")
	}
	if !o.UpdatedAt.IsZero() {
		updated = i18n.Tf(" · 更新于 %s", env.FmtAgo(o.UpdatedAt))
	}
	return meta, updated
}

// overrideIntro says what an override is, on an empty list only.
func overrideIntro(c *ui.Context) ui.Element {
	return env.Text(c, env.TextCaption, i18n.T("用 YAML 或 JavaScript 修改订阅配置，订阅更新后仍有效")).TextColor(env.Tokens(c).Muted)
}

// orderNote says how the list applies, once there is an order to speak of.
func orderNote(n int) string {
	if n < 2 {
		return ""
	}
	return i18n.T("按从上到下的顺序应用")
}

// overrides are the entries, without those on their way out.
func (p *Page) overrides() []model.Override {
	return slices.DeleteFunc(p.e.API.OverrideList(), func(o model.Override) bool { return p.e.Undoing(overrideKey(o.ID)) })
}

func overrideKey(id string) string { return "override:" + id }

// deleteOverride deletes o with a way back (specs/ui-redesign §6).
func (p *Page) deleteOverride(o model.Override) {
	e, id := p.e, o.ID
	e.Undoable(env.Undo{Key: overrideKey(id), Title: i18n.Tf("已删除「%s」", o.Name),
		Commit: func() error { return e.API.DeleteOverrideEntry(id) }})
}

func (p *Page) overrideTab(c *ui.Context, _ *ui.Theme) {
	e := p.e
	list := p.overrides()
	subIDs := map[string]bool{}
	for _, s := range e.API.Subscriptions() {
		subIDs[s.ID] = true
	}
	p.mu.Lock()
	if p.ovl.openAfter != "" {
		key := p.ovl.openAfter
		p.ovl.openAfter = ""
		p.mu.Unlock()
		p.openOverride(key)
	} else {
		p.mu.Unlock()
	}
	if env.PhoneUI && e.Phone {
		p.overridePhone(c, list, subIDs)
		return
	}
	k, z := env.Tokens(c), env.Sizes(c)
	e.Kit.Section(c, i18n.T("覆写列表"), orderNote(len(list)), func() {
		if len(list) == 0 {
			ui.Column(c).Gap(2).Padding(10, 20).Children(func() {
				env.Text(c, env.TextBody, i18n.T("还没有覆写")).TextColor(k.Muted)
				overrideIntro(c)
			})
		}
		for i, o := range list {
			p.overrideRow(c, o, i, len(list), subIDs[o.ID])
		}
		ui.Row(c).Gap(8).Wrap().MinHeight(z.SettingRow).Padding(8, 20).AlignItems(ui.Center).Children(func() {
			button := func(label string, fn func()) {
				env.Button(c.Key("ov-add:"+label), env.Btn{Kind: env.Secondary, OnCard: true, Label: label, OnClick: fn})
			}
			button(i18n.T("新建…"), func() { p.openName("", "") })
			button(i18n.T("从文件导入…"), func() { go p.importOverrideFile() })
			button(i18n.T("从链接导入…"), func() {
				p.openOverrideLink()
			})
		})
	})
	e.Kit.Section(c, i18n.T("订阅使用的覆写"), "", func() {
		subs := e.API.Subscriptions()
		if len(subs) == 0 {
			env.Text(c, env.TextBody, i18n.T("还没有订阅")).TextColor(k.Muted).Padding(10, 20)
		}
		byID := map[string]model.Override{}
		for _, o := range list {
			byID[o.ID] = o
		}
		for _, s := range subs {
			ui.Row(c.Key(s.ID)).Gap(12).MinHeight(z.SettingRow).Padding(8, 16, 8, 20).AlignItems(ui.Center).Children(func() {
				ui.Column(c).Gap(2).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						env.OneLine(c, env.Text(c, env.TextBodyStrong, s.Name)).Shrink(1).MinWidth(0)
						if s.Current {
							e.Kit.Tag(c, i18n.T("当前"), "accent")
						}
					})
					env.OneLine(c, env.Text(c, env.TextCaption, selectionDesc(s, byID))).TextColor(k.Muted)
				})
				env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("选择…"), OnClick: func() { p.openSelection(s, list) }}).
					Label(i18n.Tf("选择… %s", s.Name))
			})
		}
	})
	e.Kit.Section(c, i18n.T("合成结果"), "", func() {
		e.Kit.Row(c, i18n.T("运行时配置"), i18n.T("最终交给内核的配置"), func() {
			env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("查看…"), OnClick: p.openRuntime})
		})
	})
}

// selectionDesc names the overrides a subscription applies.
func selectionDesc(s model.Subscription, byID map[string]model.Override) string {
	var names []string
	for _, id := range s.Overrides {
		if o, ok := byID[id]; ok {
			names = append(names, o.Name)
		}
	}
	if len(names) == 0 {
		return i18n.T("仅全局覆写")
	}
	return i18n.Tf("全局覆写 + %s", strings.Join(names, i18n.T("、")))
}

// overrideRow draws one entry of the list with its switch, editor button
// and ⋯ menu.
func (p *Page) overrideRow(c *ui.Context, o model.Override, index, count int, subOwn bool) {
	e, z := p.e, env.Sizes(c)
	id := o.ID
	p.mu.Lock()
	busy := p.ovl.busy[id]
	p.mu.Unlock()
	menu := func(m *ui.Menu) {
		if env.Item(m, i18n.T("重命名…")).Chosen() {
			p.openName(id, o.Name)
		}
		if env.Item(m, i18n.T("作用于所有订阅")).Checked(o.Global).Disabled(id == "global").Chosen() {
			n := o
			n.Global = !o.Global
			p.saveEntry(n)
		}
		m.Separator()
		if env.Item(m, i18n.T("上移")).Disabled(index == 0).Chosen() {
			p.moveOverride(id, -1)
		}
		if env.Item(m, i18n.T("下移")).Disabled(index >= count-1).Chosen() {
			p.moveOverride(id, 1)
		}
		if o.Source == model.OverrideURL {
			m.Separator()
			if env.Item(m, i18n.T("更新")).Disabled(busy).Chosen() {
				p.updateOverride(o)
			}
			if env.Item(m, i18n.T("复制链接")).Chosen() {
				c.WriteClipboard(o.URL)
				e.Toast(i18n.T("已复制"), false)
			}
		}
		if env.DeleteItem(m, i18n.T("删除")).Chosen() {
			p.deleteOverride(o)
		}
	}
	row := ui.Row(c.Key("ov-"+id)).Gap(12).MinHeight(z.SettingRow).Padding(8, 12, 8, 20).AlignItems(ui.Center)
	env.ContextMenu(c, row, menu)
	row.Children(func() {
		on := o.Enabled
		if flip(c, "on", i18n.Tf("启用 %s", o.Name), &on, busy) {
			n := o
			n.Enabled = on
			p.saveEntry(n)
		}
		ui.Column(c).Gap(2).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				env.OneLine(c, env.Text(c, env.TextBodyStrong, o.Name)).Shrink(1).MinWidth(0)
				if o.Global {
					e.Kit.Tag(c, i18n.T("全局"), "accent")
				}
				if subOwn {
					// The entry a subscription's 编辑覆写… opens (its former single text).
					ui.Box(c).Tooltip(i18n.T("只作用于对应订阅，先于全局覆写应用")).Children(func() { e.Kit.Tag(c, i18n.T("订阅覆写"), "gray") })
				}
				if busy {
					env.Spinner(c, 12, i18n.T("更新中"))
				}
			})
			meta, updated := overrideFacts(o)
			env.Facts(c, meta, strings.TrimPrefix(updated, " · "))
		})
		env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("编辑…"), OnClick: func() { p.openOverride(id) }})
		env.Menu(c, env.Button(c, env.Btn{Kind: env.Plain, Icon: "more", IconOnly: true, Label: i18n.Tf("更多 %s", o.Name)}), menu,
			env.MenuOptions{End: true})
	})
}

// moveOverride moves an entry one place; what waits to be deleted goes first.
func (p *Page) moveOverride(id string, delta int) {
	e := p.e
	e.FlushUndo()
	e.WithKey(env.KeyWork{Do: func() error { return e.API.MoveOverrideEntry(id, delta) }, Failed: i18n.T("覆写顺序没有生效")})
}

// updateOverride downloads a linked entry again.
func (p *Page) updateOverride(o model.Override) {
	e, id := p.e, o.ID
	e.FlushUndo()
	e.WithKey(env.KeyWork{Do: func() error { return e.API.UpdateOverrideEntry(id) }, Busy: func(on bool) { p.setBusy(id, on) },
		Done: e.Ended(i18n.Tf("「%s」的更新没有生效", o.Name), p.sayAway(i18n.Tf("已更新「%s」", o.Name)))}) // the row says when it was
}

func (p *Page) setBusy(id string, on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ovl.busy == nil {
		p.ovl.busy = map[string]bool{}
	}
	if on {
		p.ovl.busy[id] = true
	} else {
		delete(p.ovl.busy, id)
	}
}

// saveEntry saves an entry off the UI thread; a new one (empty ID) opens
// its editor afterwards.
func (p *Page) saveEntry(o model.Override) {
	e := p.e
	e.FlushUndo()
	// It may be stored, and the core refuse it.
	failed := i18n.Tf("「%s」没有生效", o.Name)
	if o.ID != "" {
		failed = i18n.Tf("「%s」的修改没有生效", o.Name)
	}
	var saved model.Override
	e.WithKey(env.KeyWork{Do: func() (err error) {
		saved, err = e.API.SaveOverrideEntry(o)
		return err
	}, Busy: func(on bool) {
		if o.ID != "" {
			p.setBusy(o.ID, on)
		}
	}, Done: e.Ended(failed, func() {
		if o.ID == "" && o.Source != model.OverrideURL {
			p.mu.Lock()
			p.ovl.openAfter = saved.ID
			p.mu.Unlock()
		}
	})})
}

// openName opens the naming dialog: a new entry when id is "".
func (p *Page) openName(id, name string) {
	d := &p.ovl.name
	d.open, d.id, d.text, d.was = true, id, name, name
	d.session++
}

// importOverrideFile picks a YAML or .js file and adds it as a local entry,
// a script when its name ends in .js. The system dialog blocks, so it runs
// on its own goroutine.
func (p *Page) importOverrideFile() {
	e := p.e
	paths, err := e.Open(mygo.OpenDialogOptions{
		Title:   i18n.T("从文件导入覆写"),
		Filters: []mygo.FileFilter{{Name: i18n.T("YAML 配置或脚本"), Extensions: []string{"yaml", "yml", "js"}}},
	})
	if err != nil || len(paths) == 0 {
		return
	}
	e.OnUI(func() { p.addOverrideFile(paths[0]) })
}

// addOverrideFile adds the file at path as a local entry.
func (p *Page) addOverrideFile(path string) {
	e := p.e
	e.FlushUndo()
	read, imported := false, p.sayAway(i18n.Tf("已导入 %s", filepath.Base(path)))
	e.WithKey(env.KeyWork{Do: func() (err error) {
		defer func() { e.UsedTemp(path, err) }()
		data, err := os.ReadFile(path)
		if read = err == nil; !read {
			return i18n.Error(i18n.Tf("读取文件失败：%v", err))
		}
		name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		typ := model.OverrideYAML
		if strings.EqualFold(filepath.Ext(path), ".js") {
			typ = model.OverrideJS
		}
		_, err = e.API.SaveOverrideEntry(model.Override{Name: name, Enabled: true, Source: model.OverrideLocal, Type: typ, Text: string(data)})
		return err
	}, Done: func(err error) {
		failed := i18n.T("文件没有导入")
		if read { // it may be stored, and the core refuse it
			failed = i18n.Tf("「%s」没有生效", filepath.Base(path))
		}
		e.Ended(failed, imported)(err)
	}})
}

// openOverrideLink opens 从链接导入覆写, empty.
func (p *Page) openOverrideLink() {
	d := &p.ovl.link
	d.open, d.name, d.url, d.urlErr, d.err = true, "", "", "", ""
}

// openSelection opens a subscription's override selection.
func (p *Page) openSelection(s model.Subscription, list []model.Override) {
	d := &p.ovl.sel
	d.open, d.subID, d.subName = true, s.ID, s.Name
	d.chosen, d.was = map[string]bool{}, map[string]bool{}
	for _, id := range s.Overrides {
		d.chosen[id], d.was[id] = true, true
	}
}

// overrideListDialogs draws the naming, link import and selection dialogs.
func (p *Page) overrideListDialogs(c *ui.Context, _ *ui.Theme) {
	e := p.e
	if d := &p.ovl.name; d.open {
		title, label := i18n.T("新建覆写"), i18n.T("创建")
		if d.id != "" {
			title, label = i18n.T("重命名覆写"), i18n.T("保存")
		}
		save := func() {
			name := strings.TrimSpace(d.text)
			if name == "" {
				return
			}
			d.open = false
			if d.id == "" {
				p.saveEntry(model.Override{Name: name, Enabled: true, Source: model.OverrideLocal})
				return
			}
			for _, o := range e.API.OverrideList() {
				if o.ID == d.id {
					o.Name = name
					p.saveEntry(o)
				}
			}
		}
		env.Dialog(c.Key(d.session), &d.open, env.DialogOptions{Title: title, Unsaved: d.text != d.was, Enter: true,
			OK: &env.Btn{Label: label, Disabled: strings.TrimSpace(d.text) == "", OnClick: save}},
			func() {
				env.RowGroup(c, func() { overrideNameRow(c, &d.text) })
			}, nil)
	}
	if d := &p.ovl.link; d.open {
		env.Dialog(c.Key("ov-link"), &d.open, env.DialogOptions{Title: i18n.T("从链接导入覆写"), Enter: true,
			Unsaved: d.url != "" || d.name != "", Working: i18n.T("正在下载…"), Err: d.err,
			OK: &env.Btn{Label: i18n.T("导入"), Busy: d.busy, Disabled: strings.TrimSpace(d.url) == "", OnClick: func() {
				p.importOverrideLink(func() { d.open = false })
			}}},
			func() { p.overrideLinkRows(c) }, nil)
	}
	if d := &p.ovl.sel; d.open {
		list := p.overrides()
		changed := false
		for _, o := range list {
			changed = changed || !o.Global && d.chosen[o.ID] != d.was[o.ID]
		}
		save := func() {
			var ids []string
			for _, o := range list {
				if !o.Global && d.chosen[o.ID] {
					ids = append(ids, o.ID)
				}
			}
			d.open = false
			p.saveSelection(d.subID, ids)
		}
		env.Dialog(c.Key("ov-sel-"+d.subID), &d.open, env.DialogOptions{Title: i18n.T("选择覆写"), Sub: d.subName,
			Unsaved: changed, OK: &env.Btn{Label: i18n.T("保存"), OnClick: save}},
			func() {
				if len(list) == 0 {
					env.Text(c, env.TextBody, i18n.T("还没有覆写")).TextColor(env.Tokens(c).Muted)
					return
				}
				p.selectionRows(c, list)
			}, nil)
	}
}

// saveSelection has the subscription id use the overrides ids.
func (p *Page) saveSelection(id string, ids []string) {
	e := p.e
	for _, s := range e.API.Subscriptions() {
		if s.ID == id {
			s.Overrides = ids
			e.FlushUndo()
			e.WithKey(env.KeyWork{Do: func() error { return e.API.EditSubscription(s) },
				Done: e.Ended(i18n.T("覆写选择没有生效"), p.sayAway(i18n.T("已保存")))})
		}
	}
}

// selectionRows are the overrides, each with whether the subscription uses it;
// the global ones always count.
func (p *Page) selectionRows(c *ui.Context, list []model.Override) {
	d := &p.ovl.sel
	env.RowGroup(c, func() {
		for _, o := range list {
			if o.Global {
				on := true
				env.RowSwitch(c, o.Name, i18n.T("全局"), &on).Disabled(true)
				continue
			}
			on := d.chosen[o.ID]
			if env.RowSwitch(c, o.Name, "", &on).Changed() {
				d.chosen[o.ID] = on
			}
		}
	})
}

// overrideLinkRows are the fields of 从链接导入覆写, in the dialog and on the
// phone's page. It reports Enter in one.
func (p *Page) overrideLinkRows(c *ui.Context) (submitted bool) {
	d := &p.ovl.link
	env.RowGroup(c, func() {
		in := env.AddressKeys(env.RowInput(c, &d.url, env.RowInputOptions{Label: i18n.T("覆写链接"), Placeholder: "https://", Err: d.urlErr, Disabled: d.busy,
			Button: &env.Btn{Label: i18n.T("粘贴"), OnClick: func() {
				clip := strings.TrimSpace(c.ReadClipboard())
				if !httpURL(clip) {
					d.urlErr = i18n.T("剪贴板里没有链接")
					env.ShowErrors(c)
					return
				}
				d.url, d.urlErr, d.err = clip, "", ""
			}}}))
		if in.Changed() {
			d.urlErr, d.err = "", ""
		}
		submitted = in.Submitted()
		submitted = env.RowInput(c, &d.name, env.RowInputOptions{Label: i18n.T("覆写名称"), Placeholder: i18n.T("留空则用文件名"), Disabled: d.busy}).
			Autocorrect(false).Capitalize(ui.CapitalizeNone).Submitted() || submitted
	}, env.RowGroupOptions{Note: i18n.T("支持 YAML 和 JavaScript 文件的链接。")})
	return submitted
}

// importOverrideLink downloads the link of 从链接导入覆写, and calls done once
// it is in.
func (p *Page) importOverrideLink(done func()) {
	e := p.e
	d := &p.ovl.link
	u := strings.TrimSpace(d.url)
	d.urlErr, d.err = "", ""
	if !httpURL(u) {
		d.urlErr = i18n.T("请输入以 http:// 或 https:// 开头的链接。")
		return
	}
	name := overrideLinkName(u, d.name)
	// The dialog cannot be closed while busy, so it is still this one.
	var saved model.Override
	away := p.away()
	e.FlushUndo()
	e.WithKey(env.KeyWork{Name: "override-link", Do: func() error {
		var err error
		saved, err = e.API.SaveOverrideEntry(model.Override{Name: name, Enabled: true, Source: model.OverrideURL, URL: u})
		return err
	}, Busy: func(on bool) { d.busy = on }, Done: func(err error) {
		if err != nil {
			d.err = err.Error() // shown inline
			return
		}
		done()
		if saved.IsScript() || away() { // else the list shows it
			e.Toast(importedScriptNote(saved, i18n.Tf("已导入「%s」", name)), false)
		}
	}})
}

// importedScriptNote tells the user when a link turned out to serve a script:
// the type follows the content, so an override that looked like YAML now runs
// code on every compose. The plain message is kept for a YAML override.
func importedScriptNote(o model.Override, msg string) string {
	if !o.IsScript() {
		return msg
	}
	if !o.Enabled {
		return msg + i18n.T("。它是一份 JavaScript 脚本覆写，已导入但未启用：检查内容后再启用，启用后每次生成配置时都会执行")
	}
	return msg + i18n.T("，它是一份 JavaScript 脚本覆写，每次生成配置时都会执行")
}

// overrideLinkName is the name of an override imported from u: name, or
// the link's file name when it is empty.
func overrideLinkName(u, name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		name = strings.TrimSuffix(filepath.Base(u), filepath.Ext(u))
		if i := strings.IndexAny(name, "?#"); i >= 0 {
			name = name[:i]
		}
		if name == "" || name == "." || name == "/" {
			name = u
		}
	}
	return name
}
