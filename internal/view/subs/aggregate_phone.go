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
	choice  *aggChoice        // the list of choices pushed over the editor
	scrolls [2]ui.ScrollState // of 配置 and 预览, kept under a pushed list
}

// aggChoice is a pushed list of choices: picking one calls choose with its
// index and goes back.
type aggChoice struct {
	title   string
	value   string // the one checked
	options []string
	choose  func(i int)
}

// PhoneSub is env.PhoneStack: the editor is a page pushed over the list of
// 聚合订阅, and a list of choices one over the editor.
func (p *Page) PhoneSub() (title, parent string, ok bool) {
	d := &p.agg
	if !env.PhoneUI || !d.open {
		return "", "", false
	}
	title, parent = env.Title(env.Aggregate), env.Title(env.Aggregate)
	if d.phone.choice != nil {
		return d.phone.choice.title, title, true
	}
	return title, parent, true
}

// PhonePop goes back one step: from a list of choices to the editor, from
// the editor to the list, asking first when there are unsaved changes.
func (p *Page) PhonePop() {
	if d := &p.agg; d.phone.choice != nil {
		d.phone.choice = nil
		return
	}
	p.leaveEditor()
}

// PhoneSubActions puts the editor's ⋯ in the phone's top bar.
func (p *Page) PhoneSubActions(c *ui.Context) {
	d := &p.agg
	if !d.open || d.loading || d.phone.choice != nil {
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
	if d.phone.choice != nil {
		p.phoneAggChoice(c)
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
}

// phoneAggFooter is the fixed bottom: what keeps the form from being built
// or saved, above the two buttons that say so.
func (p *Page) phoneAggFooter(c *ui.Context) {
	k, pad := env.Tokens(c), env.Sizes(c).PagePad
	d := &p.agg
	ui.Column(c.Key("agg-foot")).FillWidth().Shrink(0).Gap(10).Padding(10, pad).Background(k.Bg).
		BorderWidth(0.5, 0, 0, 0).BorderColor(k.Line).Children(func() {
		if d.err != "" {
			ui.Scroll(c.Key("agg-err")).MaxHeight(140).Shrink(0).Children(func() { p.e.Kit.Banner(c, "error", d.err, nil) })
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
	p.phoneGroup(c, "", func() {
		modes := []string{i18n.T("快捷模式"), i18n.T("高级模式")}
		p.phoneChoiceRow(c, i18n.T("模式"), modes[d.mode], modes, func(i int) { d.mode = i })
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
	return ui.Row(c.Key(key)).FillWidth().MinHeight(env.Sizes(c).SettingRow).Gap(4).Padding(4, 4, 4, 16).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Gap(2).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
			env.Text(c, env.TextBodyStrong, title)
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

// phoneInput is a full-width input, for a card or a group's row.
func (p *Page) phoneInput(c *ui.Context, key, label string, text *string, placeholder string) ui.Element {
	return aggInput(c, key, text, label, placeholder).Autocorrect(false).Capitalize(ui.CapitalizeNone)
}

// phoneSearch is a search field on a card or a sheet: a plain field, whose
// whole height takes a finger.
func (p *Page) phoneSearch(c *ui.Context, key string, text *string, placeholder, label string) {
	p.phoneInput(c, key, label, text, placeholder)
}

// phoneField is a group's row of an input under its label.
func (p *Page) phoneField(c *ui.Context, label string, input func()) {
	ui.Column(c.Key("field-"+label)).FillWidth().Gap(4).Padding(8, 20, 10, 20).Children(func() {
		aggNote(c, label)
		input()
	})
}

// phoneButton is a full-width secondary button with an icon.
func (p *Page) phoneButton(c *ui.Context, icon, label string) ui.Element {
	return env.Button(c.Key("btn-"+label), env.Btn{Kind: env.Secondary, Icon: icon, Label: label}).FillWidth()
}

// phoneOption is a group's row of a switch.
func (p *Page) phoneOption(c *ui.Context, key, label, desc string, on, disabled bool, flip func()) {
	ui.Row(c.Key("sw:"+key)).FillWidth().MinHeight(env.Sizes(c).SettingRow).Padding(8, 16, 8, 20).Gap(12).AlignItems(ui.Center).Children(func() {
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

// phoneChoiceRow is a row with a value whose tap pushes the list of options.
func (p *Page) phoneChoiceRow(c *ui.Context, label, value string, options []string, choose func(i int)) {
	if env.NavRow(c, p.e.Kit, label, "", value).Clicked() {
		p.agg.phone.choice = &aggChoice{title: label, value: value, options: options, choose: choose}
	}
}

// phoneAggChoice draws the pushed list of choices.
func (p *Page) phoneAggChoice(c *ui.Context) {
	ch := p.agg.phone.choice
	ui.Scroll(c.Key("choice-" + ch.title)).Fill().Children(func() {
		pad := env.Sizes(c).PagePad
		ui.Column(c).FillWidth().Padding(0, pad, 24, pad).Children(func() {
			p.phoneGroup(c, "", func() {
				k := env.Tokens(c)
				for i, o := range ch.options {
					on := o == ch.value
					row := ui.ButtonBase(c.Key(i)).Row().FillWidth().MinHeight(env.Sizes(c).SettingRow).Padding(8, 16).Gap(12).AlignItems(ui.Center).
						Justify(ui.Start).Label(o).Role(ui.RoleRadio).Checked(on)
					if row.Pressed() {
						row.Background(k.Hover)
					}
					row.Children(func() {
						env.Text(c, env.TextBody, o).Grow(1).Shrink(1).MinWidth(0)
						if on {
							ui.Box(c).TextColor(k.AccentText).Shrink(0).Children(func() { p.e.Kit.Icon(c, "check", env.Sizes(c).Icon) })
						}
					})
					if row.Clicked() {
						p.agg.phone.choice = nil
						if !on {
							ch.choose(i)
						}
					}
				}
			})
		})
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

// phoneSource is the card of the source at i: its name and state with the
// ⋯, its kind, its input.
func (p *Page) phoneSource(c *ui.Context, i int, choices []subChoice, act *func()) {
	k := p.e.Kit
	d := &p.agg
	f := &d.sources[i]
	title := aggKindLabel(f.kind) + " #" + strconv.Itoa(i+1)
	if name := strings.TrimSpace(f.name); name != "" {
		title = name
	}
	side := env.Sizes(c).CardPad
	env.Card(c.Key(fmt.Sprintf("src-%d", f.uid))).FillWidth().MinWidth(0).Padding(4, 0, 12, 0).Children(func() {
		ui.Row(c).FillWidth().Gap(6).Padding(0, 4, 0, side).AlignItems(ui.Center).Children(func() {
			name := env.OneLine(c, env.Text(c, env.TextSection, title)).Grow(1).Shrink(1).MinWidth(0).Tooltip(title)
			if !f.enabled {
				name.TextColor(env.Tokens(c).Muted)
			}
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
			p.phoneMore(c, title, func(m *ui.Menu) { p.sourceMenu(m, i, act) })
		})
		body := ui.Column(c).FillWidth()
		if !f.enabled {
			body.TextColor(env.Tokens(c).Muted)
		}
		body.Children(func() {
			kinds := []string{aggKindLabel(0), aggKindLabel(1), aggKindLabel(2), aggKindLabel(3)}
			uid := f.uid
			pick := func(set func(f *aggSrcForm)) {
				for j := range d.sources {
					if d.sources[j].uid == uid {
						set(&d.sources[j])
					}
				}
			}
			p.phoneChoiceRow(c, i18n.T("类型"), kinds[f.kind], kinds, func(n int) { pick(func(f *aggSrcForm) { f.kind = n }) })
			gone := false // the subscription it reads from
			ui.Column(c).FillWidth().Gap(6).Padding(0, side).Children(func() {
				area := func(key string, text *string, lines int, placeholder string) {
					aggArea(c, key, text, kinds[f.kind], placeholder).Lines(lines, lines).FillWidth()
				}
				switch aggKinds[f.kind] {
				case model.AggSourceURL:
					p.phoneInput(c, "url", i18n.T("订阅链接"), &f.url, "https://example.com/sub?token=xxx").Keyboard(ui.KeyboardURL)
				case model.AggSourceYAML:
					area("yaml", &f.yaml, 6, aggYAMLExample())
				case model.AggSourceLinks:
					area("links", &f.links, 6, aggLinksExample)
					aggNote(c, aggLinksNote())
				case model.AggSourceSub:
					if f.subIndex(choices) < 0 && f.sub != "" {
						gone = true
						env.ErrorText(c, aggSubGone())
					}
					if len(choices) == 0 {
						aggNote(c, i18n.T("还没有其他订阅可选。"))
					}
				}
			})
			if aggKinds[f.kind] == model.AggSourceSub && len(choices) > 0 {
				labels, sel := subLabels(choices), i18n.T("请选择")
				if at := f.subIndex(choices); at >= 0 {
					sel = labels[at]
				}
				p.phoneChoiceRow(c, i18n.T("订阅"), sel, labels, func(n int) {
					pick(func(f *aggSrcForm) { f.sub, f.subAuto = choices[n].id, false })
				})
				if !gone {
					aggNote(c, aggSubNote()).Padding(0, side)
				}
			}
			if r := d.sourceReport(f.id); r != nil && r.Error != "" && !(gone && r.Error == aggSubGone()) {
				// No pointer to hover the tag with: the reason shows.
				env.Text(c, env.TextCaption, r.Error).TextColor(env.Tokens(c).BadText).Padding(6, side, 0, side)
			}
		})
	})
}

// ---- advanced: nodes ----

func (p *Page) phoneNodes(c *ui.Context) {
	d := &p.agg
	p.phoneGroup(c, "", func() {
		p.phoneOption(c, "listen-on", i18n.T("监听端口"), i18n.T("每个节点一个 mixed 端口，按节点顺序依次加一，局域网设备可直接指定节点。"),
			d.listenOn, false, func() { d.listenOn = !d.listenOn })
		if d.listenOn {
			p.phoneField(c, i18n.T("起始端口"), func() {
				p.phoneInput(c, "listen", i18n.T("起始端口"), &d.listen, "7900").Keyboard(ui.KeyboardNumber).FontFeatures("tnum")
			})
		}
		if env.ActionRow(c, i18n.T("批量编辑"), false, false).Clicked() {
			d.dlg.openBatch(d.spec)
		}
		if env.ActionRow(c, i18n.T("自动处理"), false, false).Clicked() {
			d.dlg.openAuto(d.spec)
		}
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
			desc := strings.ToUpper(n.Type)
			if n.Relay != "" {
				desc += " · ⇢ " + n.Relay
			}
			if n.Port > 0 {
				desc += " · :" + strconv.Itoa(n.Port)
			}
			row := p.phoneItem(c, "node-"+n.Name, n.Name, desc, false, func(m *ui.Menu) {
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
		p.phoneGroup(c, "", func() {
			if env.ActionRow(c, i18n.T("恢复节点顺序与显示"), false, false).Clicked() {
				d.spec.NodeOrder, d.spec.Hidden = nil, nil
			}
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
		pad := env.Sizes(c).CardPad
		env.Card(c.Key(fmt.Sprintf("relay-%d", i))).FillWidth().MinWidth(0).Padding(4, pad, pad, pad).Gap(6).Children(func() {
			ui.Row(c).FillWidth().Margin(0, -12, 0, 0).AlignItems(ui.Center).Children(func() {
				aggNote(c, i18n.T("中转组名称")).Grow(1).Shrink(1)
				p.phoneMore(c, r.Name, func(m *ui.Menu) {
					if env.DeleteItem(m, i18n.T("删除中转组")).Chosen() {
						remove = i
					}
				})
			})
			p.phoneInput(c, "name", i18n.T("中转组名称"), &r.Name, "")
			aggNote(c, i18n.T("中转节点")).Margin(6, 0, 0, 0)
			p.phoneInput(c, "relay", i18n.T("中转节点"), &r.Relay, i18n.T("中转|IPLC|IEPL")).Font("monospace")
			aggNote(c, i18n.T("落地节点")).Margin(6, 0, 0, 0)
			p.phoneInput(c, "landing", i18n.T("落地节点"), &r.Landing, i18n.T("落地|家宽|Residential")).Font("monospace")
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
	src := 0
	if d.spec.RuleSource == model.AggRulesRemote {
		src = 1
	}
	env.Text(c, env.TextSection, i18n.T("规则来源")).Padding(0, 4)
	env.Segment(c.Key("rule-src"), []string{i18n.T("自带数据库"), i18n.T("远程规则集")}, src, func(i int) {
		d.spec.RuleSource = []string{model.AggRulesGeo, model.AggRulesRemote}[i]
		c.Invalidate()
	}).Label(i18n.T("规则来源")).FillWidth()
	if src == 1 {
		p.phoneInput(c, "rule-base", i18n.T("规则集 URL"), &d.spec.RuleBaseURL, profile.DefaultRuleBaseURL).Font("monospace").Keyboard(ui.KeyboardURL).
			Background(env.Tokens(c).Card)
		p.phoneNote(c, i18n.T("规则集（.mrs）由内核首次启动时下载，之后每天更新；留空使用 MetaCubeX meta-rules-dat。"))
	} else {
		p.phoneNote(c, i18n.T("不需要下载规则；少数只有远程版的 IP 规则集会被跳过。"))
	}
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
	p.phoneGroup(c, i18n.T("搜索规则集"), func() {
		if env.NavRow(c, p.e.Kit, i18n.T("打开规则库"), i18n.Tf("从 %d 个规则集中搜索并添加", profile.RuleSetCount()), "").Clicked() {
			d.dlg.openLib()
		}
	})
	p.phoneGroup(c, i18n.T("手动添加"), func() {
		types := profile.AggregateRuleTypes()
		p.phoneChoiceRow(c, i18n.T("规则类型"), d.ruleType, types, func(i int) { d.ruleType = types[i] })
		p.phoneField(c, i18n.T("规则值"), func() {
			p.phoneInput(c, "rv", i18n.T("规则值"), &d.ruleValue, i18n.T("例如 example.com"))
		})
		p.phoneChoiceRow(c, i18n.T("目标代理组"), d.ruleTarget, labels, func(i int) { d.ruleTarget = labels[i] })
		if d.ruleType == model.AggRuleIPCIDR || d.ruleType == model.AggRuleIPCIDR6 {
			p.phoneOption(c, "rnr", "no-resolve", "", d.ruleNoRes, false, func() { d.ruleNoRes = !d.ruleNoRes })
		}
		if env.ActionRow(c, i18n.T("添加规则"), false, false).Clicked() {
			p.addManualRule(labels, ids)
		}
		if env.ActionRow(c, i18n.T("批量导入"), false, false).Clicked() {
			d.dlg.openBulk()
		}
	})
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
		p.phoneGroup(c, "", func() {
			if env.ActionRow(c, i18n.T("恢复默认顺序"), false, false).Clicked() {
				d.spec.RuleOrder = nil
			}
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
	p.phoneGroup(c, title, func() {
		p.phoneField(c, i18n.T("名称"), func() {
			p.phoneInput(c, "agg-name", i18n.T("名称"), &d.name, "")
		})
		opts := i18n.Options(autoLabels...)
		p.phoneChoiceRow(c, i18n.T("自动更新"), opts[min(d.auto, len(opts)-1)], opts, func(i int) { d.auto = i })
		p.phoneField(c, "User-Agent", func() {
			p.phoneInput(c, "agg-ua", "User-Agent", &d.ua, i18n.T("留空使用默认值"))
		})
		p.phoneField(c, i18n.T("下载超时（秒）"), func() {
			p.phoneInput(c, "agg-timeout", i18n.T("下载超时（秒）"), &d.timeout, i18n.Tf("留空为 %d 秒", defaultTimeoutSec)).
				Keyboard(ui.KeyboardNumber).FontFeatures("tnum")
		})
		p.phoneOption(c, "agg-via", i18n.T("通过代理下载订阅链接来源"), "", d.viaProxy, false, func() { d.viaProxy = !d.viaProxy })
		if d.id == "" {
			p.phoneOption(c, "agg-use", i18n.T("导入后立即使用"), "", d.use, false, func() { d.use = !d.use })
		}
	})
}
