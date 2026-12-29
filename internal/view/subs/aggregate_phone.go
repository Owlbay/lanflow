package subs

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/view/env"
)

// The aggregate editor on a phone (docs/aggregate.md §1.3): one column, a
// segmented control between 配置 and 预览, 生成配置 and 保存 fixed at the
// bottom, and what a row can do behind a ⋯ at its end. The state is the
// desktop's aggEditor and so are the functions that change it; only the
// drawing is here.

// aggPhone is what only the phone's drawing of the editor keeps.
type aggPhone struct {
	scrolls [2]ui.ScrollState // of 配置 and 预览
	picking bool              // a list to choose from is over the editor
}

// PhoneSub is env.PhoneStack: the editor is a page pushed over the list of
// 聚合订阅.
func (p *Page) PhoneSub() (title, parent string, ok bool) {
	if !env.PhoneUI || !p.agg.open {
		return "", "", false
	}
	return env.Title(env.Aggregate), env.Title(env.Aggregate), true
}

// PhonePop goes back to the list, asking first when there are unsaved changes.
func (p *Page) PhonePop() { p.leaveEditor() }

// PhoneSubActions puts the editor's ⋯ in the phone's top bar.
func (p *Page) PhoneSubActions(c *ui.Context) {
	d := &p.agg
	if !d.open || d.loading {
		return
	}
	env.Menu(c, env.IconButton(c, p.e.Kit, "more", i18n.T("更多")), func(m *ui.Menu) {
		if env.Item(m, i18n.T("保存为模板")).Chosen() {
			d.dlg.openSaveTpl(d.name)
		}
	}, env.MenuOptions{End: true})
}

func (p *Page) phoneAggregateView(c *ui.Context) {
	d := &p.agg
	if d.loading {
		ui.Column(c).Fill().Center().Children(func() {
			env.Spinner(c, env.Sizes(c).Icon, i18n.T("正在读取…"))
		})
		return
	}
	subs := p.e.API.Subscriptions()
	ui.Column(c.Key(d.session)).Fill().MinHeight(0).Children(func() {
		pad := env.Sizes(c).PagePad
		ui.Row(c).Padding(0, pad, 10, pad).Shrink(0).Children(func() {
			env.Segment(c.Key("agg-narrow"), []string{i18n.T("配置"), i18n.T("预览")}, d.narrow, func(i int) {
				d.narrow = i
				c.Invalidate()
			}).Label(i18n.T("显示")).FillWidth()
		})
		ui.Scroll(c.Key(fmt.Sprint("agg-body-", d.narrow))).TrackScroll(&d.phone.scrolls[d.narrow]).Grow(1).Shrink(1).Basis(0).Children(func() {
			ui.Column(c).FillWidth().Gap(env.Sizes(c).CardGap).Padding(2, pad, 24, pad).Children(func() {
				if d.narrow == 1 {
					env.Segment(c.Key("agg-view"), []string{"YAML", i18n.T("可视化")}, d.view, func(i int) {
						d.view = i
						c.Invalidate()
					}).Label(i18n.T("预览方式")).FillWidth()
					p.aggPreview(c, subs, true)
					return
				}
				p.phoneAggConfig(c, subs)
			})
		})
		p.phoneAggFooter(c)
	})
	p.aggDialogs(c, subs)
	d.phone.picking = env.PickSheet(c)
}

// phoneAggFooter is the fixed bottom: what keeps the form from being built
// or saved, above the two buttons that say so.
func (p *Page) phoneAggFooter(c *ui.Context) {
	k, pad := env.Tokens(c), env.Sizes(c).PagePad
	d := &p.agg
	ui.Column(c.Key("agg-foot")).FillWidth().Shrink(0).Gap(10).Padding(10, pad).Background(k.Bg).
		BorderWidth(0.5, 0, 0, 0).BorderColor(k.Line).Children(func() {
		if err := d.wrong(); err != "" {
			ui.Scroll(c.Key("agg-err")).MaxHeight(140).Shrink(0).Children(func() { p.e.Kit.Banner(c, "error", err, nil) })
		}
		const gap = 10
		ui.Row(c).FillWidth().Gap(gap).Children(func() {
			gen, save := i18n.T("生成配置"), i18n.T("导入 Lanflow")
			if d.id != "" {
				save = i18n.T("保存到 Lanflow")
			}
			// As wide as each other, but for a label that needs more.
			size, weight := env.TextStyle(c, env.TextControl)
			least := func(label string) float32 {
				w, _ := c.MeasureText(0, ui.Span{Text: label, Size: size, Weight: weight})
				return w + 1 + 2*env.Sizes(c).ButtonPad
			}
			genLeast, saveLeast := least(gen), least(save)
			if w, _ := c.Size(); genLeast+gap+saveLeast > w-2*pad {
				genLeast, saveLeast = 0, 0
			}
			env.SubmitButton(c.Key("gen"), env.Btn{Kind: env.Secondary, Label: gen, Busy: d.previewing, Disabled: d.previewing || d.saving,
				OnClick: p.previewAggregate}).Grow(1).Basis(0).MinWidth(genLeast)
			env.SubmitButton(c.Key("save"), env.Btn{Label: save, Busy: d.saving, Disabled: d.saving, OnClick: p.saveAggregate}).
				Grow(1).Basis(0).MinWidth(saveLeast)
		})
	})
}

func (p *Page) phoneAggConfig(c *ui.Context, subs []model.Subscription) {
	d := &p.agg
	env.RowGroup(c, func() {
		modes := []string{i18n.T("快捷模式"), i18n.T("高级模式")}
		env.RowChoice(c, env.RowChoiceOptions{Label: i18n.T("模式"), Value: modes[d.mode], Options: modes, OnPick: func(i int) { d.mode = i }})
	})
	if d.mode == aggModeQuick {
		p.phoneSources(c, subs)
		p.aggTemplatePicker(c)
		p.phoneAggSettings(c, i18n.T("订阅设置"))
		return
	}
	p.phoneSection(c, "sources", i18n.T("节点导入"), i18n.Tf("%d 个导入源", len(d.sources)), func() { p.phoneSources(c, subs) })
	nodes := i18n.T("无节点")
	if d.preview != nil {
		nodes = i18n.Tf("%d 个节点", len(d.preview.Nodes))
	}
	p.phoneSection(c, "nodes", i18n.T("节点管理"), nodes, func() { p.phoneNodes(c) })
	p.phoneSection(c, "relays", i18n.T("中转代理组"), i18n.T("可选"), func() { p.phoneRelays(c) })
	on := 0
	for _, g := range d.spec.Groups {
		if !g.Custom {
			on++
		}
	}
	p.phoneSection(c, "groups", i18n.T("分流代理组"), fmt.Sprintf("%d/%d", on, len(profile.AggregateModules)), func() { p.phoneGroups(c) })
	p.phoneSection(c, "rules", i18n.T("自定义分流规则"), strconv.Itoa(len(d.spec.Rules)), func() { p.phoneRules(c) })
	views := d.ruleViews()
	p.phoneSection(c, "order", i18n.T("规则管理"), strconv.Itoa(len(views)), func() { p.phoneRuleOrder(c, views) })
	p.phoneSection(c, "base", i18n.T("基础和 DNS 配置"), "YAML", func() { p.aggBase(c) })
	p.phoneSection(c, "settings", i18n.T("订阅设置"), "", func() { p.phoneAggSettings(c, "") })
}

// ---- parts ----

// phoneGroup is a group of rows, rounded, with hairlines between them.
func (p *Page) phoneGroup(c *ui.Context, title string, rows func()) {
	p.e.Kit.Section(c, title, "", rows)
}

func (p *Page) phoneNote(c *ui.Context, text string) {
	aggNote(c, text).Padding(0, 8)
}

// phoneSection is a collapsible section of the advanced mode, open while
// the desktop's of the same key is.
func (p *Page) phoneSection(c *ui.Context, key, title, badge string, body func()) {
	p.phoneCollapsible(c, "sec-"+key, title, badge, env.TextSection, p.agg.sections, key, body)
}

func (p *Page) phoneCollapsible(c *ui.Context, key, title, badge string, level env.TextLevel, state map[string]bool, id string, body func()) {
	k := p.e.Kit
	open := state[id]
	ui.Column(c.Key(key)).FillWidth().Children(func() {
		cb := ui.CollapsibleBase(c, &open)
		cb.Trigger.FillWidth().MinHeight(env.TouchSize).Gap(8).Padding(4, 4).AlignItems(ui.Center).Label(title).Children(func() {
			ui.Box(c).TextColor(env.Tokens(c).Muted).Shrink(0).Rotate(90 * cb.Progress()).Children(func() { k.Icon(c, "chevron", env.Sizes(c).IconInline) })
			env.Text(c, level, title).Grow(1).Shrink(1).MinWidth(0)
			if badge != "" {
				k.Tag(c, badge, "gray")
			}
		})
		cb.Panel(func() {
			ui.Column(c).FillWidth().Gap(10).Padding(2, 0, 8, 0).Children(body)
		})
	})
	state[id] = open
}

// phoneMore is the ⋯ at the end of the row of name.
func (p *Page) phoneMore(c *ui.Context, name string, menu func(m *ui.Menu)) {
	b := env.IconButton(c, p.e.Kit, "more", i18n.Tf("更多 %s", name)).Shrink(0)
	env.Menu(c, b, menu, env.MenuOptions{End: true})
}

// phoneItem is a row of a group: title over desc, and a ⋯ with menu unless
// it is nil.
func (p *Page) phoneItem(c *ui.Context, key, title, desc string, mono bool, menu func(m *ui.Menu)) ui.Element {
	return p.phoneItemFlag(c, key, title, desc, "", mono, menu)
}

func (p *Page) phoneItemFlag(c *ui.Context, key, title, desc, flagCode string, mono bool, menu func(m *ui.Menu)) ui.Element {
	return ui.Row(c.Key(key)).FillWidth().MinHeight(env.Sizes(c).SettingRow).Gap(4).Padding(4, 4, 4, 16).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Gap(2).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Children(func() {
				if flagCode != "" && env.HasFlag(flagCode) {
					env.FlagIcon(c, flagCode, 16)
				}
				env.Text(c, env.TextBodyStrong, title).Shrink(1).MinWidth(0)
			})
			if desc != "" {
				tx := aggNote(c, desc)
				if mono {
					tx.Font("monospace")
				}
			}
		})
		if menu != nil {
			p.phoneMore(c, title, menu)
		}
	})
}

// phoneSearch is a search field on a page: a plain field, whose whole height
// takes a finger.
func (p *Page) phoneSearch(c *ui.Context, key string, text *string, placeholder, label string) {
	aggInput(c, key, text, label, placeholder).Autocorrect(false).Capitalize(ui.CapitalizeNone)
}

// phoneRow is a row with a field that nothing corrects what is typed in.
func phoneRow(c *ui.Context, label string, value *string, placeholder string) ui.Element {
	return env.RowInput(c, value, env.RowInputOptions{Label: label, Placeholder: placeholder}).Autocorrect(false).Capitalize(ui.CapitalizeNone)
}

// phoneTitleRow is the first row of a block about one thing that has a ⋯: its
// name, what fn adds, and the ⋯ with menu.
func (p *Page) phoneTitleRow(c *ui.Context, title string, on bool, fn func(), menu func(m *ui.Menu)) {
	env.RowOf(c, "title").Children(func() {
		name := env.OneLine(c, env.Text(c, env.TextSection, title)).Grow(1).Shrink(1).MinWidth(0).Tooltip(env.Shown(title))
		if !on {
			name.TextColor(env.Tokens(c).Muted)
		}
		if fn != nil {
			fn()
		}
		ui.Row(c).Shrink(0).Margin(-8, -12, -8, -8).Children(func() { p.phoneMore(c, title, menu) }) // at the block's edge
	})
}

// phoneButton is a full-width secondary button with an icon.
func (p *Page) phoneButton(c *ui.Context, icon, label string) ui.Element {
	return env.Button(c.Key("btn-"+label), env.Btn{Kind: env.Secondary, Icon: icon, Label: label}).FillWidth()
}

// phoneOption is a group's row of a switch.
func (p *Page) phoneOption(c *ui.Context, key, label, desc string, on, disabled bool, flip func()) {
	ui.Row(c.Key("sw:"+key)).FillWidth().MinHeight(env.Sizes(c).SettingRow).Padding(8, 16).Gap(12).AlignItems(ui.Center).Children(func() {
		// The switch says the label to screen readers; a tap on the words
		// flips it too.
		words := ui.Column(c).Gap(2).Grow(1).Shrink(1).Basis(0).MinWidth(0).AlignSelf(ui.Stretch).Justify(ui.Center).
			AccessHidden(true).Disabled(disabled).KeepFocus().OnClick(flip)
		words.Children(func() {
			env.Text(c, env.TextBody, label)
			if desc != "" {
				aggNote(c, desc)
			}
		})
		env.Switch(c, env.SwitchRow, env.SwitchOf(on), label, flip).Description(desc).Disabled(disabled).Shrink(0)
	})
}

// ---- sources ----

func (p *Page) phoneSources(c *ui.Context, subs []model.Subscription) {
	d := &p.agg
	choices := subChoices(subs, d.id)
	var act func() // after the loop: it changes what is looped over
	for i := range d.sources {
		p.phoneSource(c, i, choices, &act)
	}
	if act != nil {
		act()
	}
	if p.phoneButton(c, "plus", i18n.T("添加订阅/节点源")).Disabled(len(d.sources) >= profile.AggMaxSources).Clicked() {
		d.addSource(model.AggSourceURL)
	}
}

// phoneSource is the block of the source at i: its name and state with the
// ⋯, its kind, its input.
func (p *Page) phoneSource(c *ui.Context, i int, choices []subChoice, act *func()) {
	k := p.e.Kit
	d := &p.agg
	f := &d.sources[i]
	kinds := []string{aggKindLabel(0), aggKindLabel(1), aggKindLabel(2), aggKindLabel(3)}
	title := kinds[f.kind] + " #" + strconv.Itoa(i+1)
	if name := strings.TrimSpace(f.name); name != "" {
		title = name
	}
	note, gone := "", false // whether the subscription it reads from is
	switch aggKinds[f.kind] {
	case model.AggSourceLinks:
		note = aggLinksNote()
	case model.AggSourceSub:
		note, gone = aggSubRowNote(f, choices), f.subIndex(choices) < 0 && f.sub != ""
	}
	ui.Column(c.Key(fmt.Sprintf("src-%d", f.uid))).FillWidth().Children(func() {
		env.RowGroup(c, func() {
			p.phoneTitleRow(c, title, f.enabled, func() {
				if r := d.sourceReport(f.id); r != nil {
					if r.Error != "" {
						k.Tag(c, "✕ "+i18n.T("失败"), "red")
					} else {
						k.Tag(c, i18n.Tf("✓ %d 节点", r.Kept), "green")
					}
				}
				if !f.enabled {
					k.Tag(c, i18n.T("已停用"), "gray")
				}
			}, func(m *ui.Menu) { p.sourceMenu(m, i, act) })
			env.RowChoice(c, env.RowChoiceOptions{Label: i18n.T("类型"), Value: kinds[f.kind], Options: kinds, OnPick: func(n int) { f.kind = n }})
			area := func(text *string, placeholder string) {
				env.RowInput(c, text, env.RowInputOptions{Label: i18n.T("内容"), Lines: 6, Placeholder: placeholder}).
					Font("monospace").Label(kinds[f.kind])
			}
			switch aggKinds[f.kind] {
			case model.AggSourceURL:
				aggURLRow(c, f)
			case model.AggSourceYAML:
				area(&f.yaml, aggYAMLExample())
			case model.AggSourceLinks:
				area(&f.links, aggLinksExample)
			case model.AggSourceSub:
				aggSubRow(c, f, choices)
			}
		}, env.RowGroupOptions{Note: note})
		if r := d.sourceReport(f.id); r != nil && r.Error != "" && !(gone && r.Error == aggSubGone()) {
			// No pointer to hover the tag with: the reason shows.
			env.Text(c, env.TextCaption, r.Error).TextColor(env.Tokens(c).BadText).Padding(6, 16, 0, 16)
		}
	})
}

// ---- advanced: nodes ----

func (p *Page) phoneNodes(c *ui.Context) {
	d := &p.agg
	env.RowGroup(c, func() {
		env.RowSwitch(c, i18n.T("监听端口"), i18n.T("每个节点一个 mixed 端口，按节点顺序依次加一，局域网设备可直接指定节点。"), &d.listenOn)
		if d.listenOn {
			env.RowInput(c, &d.listen, env.RowInputOptions{Label: i18n.T("起始端口"), Placeholder: "7900"}).Keyboard(ui.KeyboardNumber).FontFeatures("tnum")
		}
		env.RowAction(c, env.Btn{Label: i18n.T("批量编辑"), OnClick: func() { d.dlg.openBatch(d.spec) }})
		env.RowAction(c, env.Btn{Label: i18n.T("自动处理"), OnClick: func() { d.dlg.openAuto(d.spec) }})
	})
	if d.preview == nil {
		p.phoneNote(c, i18n.T("请先在上方导入节点，再点「生成配置」。"))
		return
	}
	p.phoneSearch(c, "node-q", &d.nodeQ, i18n.T("搜索节点…"), i18n.T("搜索节点"))
	q := strings.ToLower(strings.TrimSpace(d.nodeQ))
	shown, more := 0, false
	var act func()
	p.phoneGroup(c, "", func() {
		for i, n := range d.preview.Nodes {
			if q != "" && !strings.Contains(strings.ToLower(n.Name), q) {
				continue
			}
			if shown == aggNodeRows {
				more = true
				break
			}
			shown++
			desc := env.ProtoName(strings.ToUpper(n.Type))
			if n.Relay != "" {
				desc += " · ⇢ " + n.Relay
			}
			if n.Port > 0 {
				desc += " · :" + strconv.Itoa(n.Port)
			}
			row := p.phoneItemFlag(c, "node-"+n.Name, n.Name, desc, aggNodeCountry(n.Name), false, func(m *ui.Menu) {
				// The neighbours of a search's results are not theirs.
				if i > 0 && env.Item(m, i18n.T("上移")).Disabled(q != "").Chosen() {
					act = func() { d.moveNode(n.Name, -1) }
				}
				if i < len(d.preview.Nodes)-1 && env.Item(m, i18n.T("下移")).Disabled(q != "").Chosen() {
					act = func() { d.moveNode(n.Name, 1) }
				}
				label := i18n.T("隐藏节点")
				if n.Hidden {
					label = i18n.T("显示节点")
				}
				if env.Item(m, label).Chosen() {
					act = func() { d.toggleHidden(n.Name) }
				}
			})
			if n.Hidden {
				row.TextColor(env.Tokens(c).Muted)
			}
		}
	})
	if act != nil {
		act()
	}
	if more {
		p.phoneNote(c, i18n.T("还有更多节点未列出，请用搜索查找"))
	}
	if len(d.spec.NodeOrder) > 0 || len(d.spec.Hidden) > 0 {
		env.RowGroup(c.Key("nodes-reset"), func() {
			env.RowAction(c, env.Btn{Label: i18n.T("恢复节点顺序与显示"), OnClick: func() { d.spec.NodeOrder, d.spec.Hidden = nil, nil }})
		})
	}
}

// ---- advanced: relays ----

func (p *Page) phoneRelays(c *ui.Context) {
	d := &p.agg
	p.phoneNote(c, i18n.T("落地节点经中转组连接（dialer-proxy）。两项都按节点名称用正则匹配；中转节点本身不会再经中转。"))
	remove := -1
	for i := range d.spec.Relays {
		r := &d.spec.Relays[i]
		env.RowGroup(c.Key(fmt.Sprintf("relay-%d", i)), func() {
			title := r.Name
			if blank(title) {
				title = "#" + strconv.Itoa(i+1)
			}
			p.phoneTitleRow(c, title, true, nil, func(m *ui.Menu) {
				if env.DeleteItem(m, i18n.T("删除中转组")).Chosen() {
					remove = i
				}
			})
			phoneRow(c, i18n.T("中转组名称"), &r.Name, "")
			phoneRow(c, i18n.T("中转节点"), &r.Relay, i18n.T("中转|IPLC|IEPL")).Font("monospace")
			phoneRow(c, i18n.T("落地节点"), &r.Landing, i18n.T("落地|家宽|Residential")).Font("monospace")
		})
	}
	if remove >= 0 {
		d.removeRelay(remove)
	}
	add := p.phoneButton(c, "plus", i18n.T("添加中转组")).Disabled(len(d.spec.Relays) >= profile.AggMaxRelays)
	env.Menu(c, add, d.relayMenu)
}

// ---- advanced: groups ----

func (p *Page) phoneGroups(c *ui.Context) {
	d := &p.agg
	sources := []string{i18n.T("自带数据库"), i18n.T("远程规则集")}
	kinds := []string{model.AggRulesGeo, model.AggRulesRemote}
	src, note := 0, i18n.T("不需要下载规则；少数只有远程版的 IP 规则集会被跳过。")
	if d.spec.RuleSource == model.AggRulesRemote {
		src, note = 1, i18n.T("规则集（.mrs）由内核首次启动时下载，之后每天更新；留空使用 MetaCubeX meta-rules-dat。")
	}
	env.RowGroup(c, func() {
		env.RowChoice(c, env.RowChoiceOptions{Label: i18n.T("规则来源"), Value: sources[src], Options: sources,
			OnPick: func(i int) { d.spec.RuleSource = kinds[i] }})
		if src == 1 {
			env.AddressKeys(phoneRow(c, i18n.T("规则集 URL"), &d.spec.RuleBaseURL, profile.DefaultRuleBaseURL)).Font("monospace")
		}
	}, env.RowGroupOptions{Note: note})
	for _, cat := range profile.AggregateCategories {
		var mods []profile.AggregateModule
		on := 0
		for _, m := range profile.AggregateModules {
			if m.Category == cat.ID {
				mods = append(mods, m)
				if d.groupIndex(m.ID) >= 0 {
					on++
				}
			}
		}
		p.phoneCollapsible(c, "cat-"+cat.ID, i18n.T(cat.Label), fmt.Sprintf("%d/%d", on, len(mods)), env.TextBodyStrong, d.cats, cat.ID, func() {
			p.phoneGroup(c, "", func() {
				for _, m := range mods {
					p.phoneModule(c, m)
				}
			})
		})
	}
	var custom []int
	for i, g := range d.spec.Groups {
		if g.Custom {
			custom = append(custom, i)
		}
	}
	p.phoneCollapsible(c, "cat-custom", i18n.T("自定义分组"), strconv.Itoa(len(custom)), env.TextBodyStrong, d.cats, "custom", func() {
		if len(custom) > 0 {
			remove := -1
			p.phoneGroup(c, "", func() {
				for _, i := range custom {
					g := d.spec.Groups[i]
					meta := typeLabel(profile.AggGroupType(g)) + " · " + i18n.Tf("%d 规则集", len(g.Rules))
					if g.Filter != "" {
						meta += " · " + g.Filter
					}
					p.phoneItem(c, "cg-"+g.ID, g.Name, meta, false, func(m *ui.Menu) {
						if env.Item(m, i18n.T("编辑分组")).Chosen() {
							d.dlg.openGroup(d.spec, i)
						}
						if env.DeleteItem(m, i18n.T("删除分组")).Chosen() {
							remove = i
						}
					})
				}
			})
			if remove >= 0 {
				d.removeGroup(remove)
			}
		}
		if p.phoneButton(c, "plus", i18n.T("添加自定义分组")).Disabled(len(d.spec.Groups) >= profile.AggMaxGroups).Clicked() {
			d.dlg.openGroup(d.spec, -1)
		}
	})
}

// phoneModule is a module's row: a switch, the ⋯ edits its group.
func (p *Page) phoneModule(c *ui.Context, m profile.AggregateModule) {
	d := &p.agg
	i := d.groupIndex(m.ID)
	on := i >= 0
	g := model.AggregateGroup{ID: m.ID}
	if on {
		g = d.spec.Groups[i]
	}
	meta := moduleMeta(m, g)
	ui.Row(c.Key("mod-" + m.ID)).FillWidth().AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
			p.phoneOption(c, "on", groupLabel(g), meta, on, m.Required, func() { d.setModule(m.ID, !on) })
		})
		// The place of the ⋯ stays when a module is off, so that the
		// switches line up.
		ui.Box(c).Size(env.TouchSize, env.TouchSize).Shrink(0).Children(func() {
			if on {
				p.phoneMore(c, groupLabel(g), func(mn *ui.Menu) {
					if env.Item(mn, i18n.T("编辑分组")).Chosen() {
						d.dlg.openGroup(d.spec, i)
					}
				})
			}
		})
	})
}

// ---- advanced: rules ----

func (p *Page) phoneRules(c *ui.Context) {
	d := &p.agg
	labels, ids := d.targetChoices()
	if d.ruleTarget == "" || indexOf(labels, d.ruleTarget) < 0 {
		d.ruleTarget = labels[0]
	}
	env.RowGroup(c, func() {
		env.RowAction(c, env.Btn{Label: i18n.T("打开规则库"), OnClick: d.dlg.openLib})
	}, env.RowGroupOptions{Title: i18n.T("搜索规则集"), Note: i18n.Tf("从 %d 个规则集中搜索并添加", profile.RuleSetCount())})
	env.RowGroup(c.Key("rl-manual"), func() {
		pickRow(c, i18n.T("规则类型"), &d.ruleType, profile.AggregateRuleTypes())
		env.RowInput(c, &d.ruleValue, env.RowInputOptions{Label: i18n.T("规则值"), Placeholder: i18n.T("例如 example.com"), Err: d.ruleWrong()}).Autocorrect(false).Capitalize(ui.CapitalizeNone)
		pickRow(c, i18n.T("目标代理组"), &d.ruleTarget, labels)
		if d.ruleType == model.AggRuleIPCIDR || d.ruleType == model.AggRuleIPCIDR6 {
			env.RowSwitch(c, "no-resolve", "", &d.ruleNoRes)
		}
		env.RowAction(c, env.Btn{Label: i18n.T("添加规则"), OnClick: func() {
			if p.addManualRule(labels, ids); d.ruleErr != "" {
				env.ShowErrors(c)
			}
		}})
		env.RowAction(c, env.Btn{Label: i18n.T("批量导入"), OnClick: d.dlg.openBulk})
	}, env.RowGroupOptions{Title: i18n.T("手动添加")})
	if len(d.spec.Rules) == 0 {
		return
	}
	remove := -1
	p.phoneGroup(c, "", func() {
		for i, r := range d.spec.Rules {
			target := r.Target
			if j := indexOf(ids, r.Target); j >= 0 {
				target = labels[j]
			}
			p.phoneItem(c, fmt.Sprintf("cr-%d", i), r.Value, r.Type+" → "+target, false, func(m *ui.Menu) {
				if env.DeleteItem(m, i18n.T("删除规则")).Chosen() {
					remove = i
				}
			})
		}
	})
	if remove >= 0 {
		d.removeRule(remove)
	}
}

// phoneRuleOrder lists every rule in the final order; MATCH, the last, has
// no ⋯.
func (p *Page) phoneRuleOrder(c *ui.Context, views []model.AggregateRuleView) {
	d := &p.agg
	p.phoneNote(c, i18n.T("MATCH 固定在最后。"))
	if len(d.spec.RuleOrder) > 0 {
		env.RowGroup(c.Key("order-reset"), func() {
			env.RowAction(c, env.Btn{Label: i18n.T("恢复默认顺序"), OnClick: func() { d.spec.RuleOrder = nil }})
		})
	}
	move, dir := -1, 0
	p.phoneGroup(c, "", func() {
		for i, v := range views {
			title := strconv.Itoa(i+1) + ". " + v.Label
			if v.Custom {
				title += " · " + i18n.T("自定义")
			}
			var menu func(m *ui.Menu)
			if i < len(views)-1 {
				menu = func(m *ui.Menu) {
					if i > 0 && env.Item(m, i18n.T("上移")).Chosen() {
						move, dir = i, -1
					}
					if i < len(views)-2 && env.Item(m, i18n.T("下移")).Chosen() {
						move, dir = i, 1
					}
				}
			}
			p.phoneItem(c, "ro-"+v.Key, title, v.Line, true, menu)
		}
	})
	if move >= 0 {
		d.moveRule(views, move, dir)
	}
}

// ---- subscription settings ----

func (p *Page) phoneAggSettings(c *ui.Context, title string) {
	d := &p.agg
	env.RowGroup(c, func() {
		phoneRow(c, i18n.T("名称"), &d.name, "")
		opts := i18n.Options(autoLabels...)
		env.RowChoice(c, env.RowChoiceOptions{Label: i18n.T("自动更新"), Value: opts[min(d.auto, len(opts)-1)], Options: opts, OnPick: func(i int) { d.auto = i }})
		phoneRow(c, "User-Agent", &d.ua, i18n.T("留空使用默认值"))
		phoneRow(c, i18n.T("下载超时（秒）"), &d.timeout, i18n.Tf("留空为 %d 秒", defaultTimeoutSec)).Keyboard(ui.KeyboardNumber).FontFeatures("tnum")
		env.RowSwitch(c, i18n.T("通过代理下载订阅链接来源"), "", &d.viaProxy)
		if d.id == "" {
			env.RowSwitch(c, i18n.T("导入后立即使用"), "", &d.use)
		}
	}, env.RowGroupOptions{Title: title})
}
