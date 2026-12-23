package subs

import (
	"fmt"
	"strconv"
	"strings"
	"time"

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
	if !env.Material() { // the back button already says 聚合订阅
		title = i18n.T("新建")
		if d.id != "" {
			title = i18n.T("编辑")
		}
	}
	if d.phone.choice != nil {
		return d.phone.choice.title, title, true
	}
	return title, parent, true
}

// PhonePop goes back one step: from a list of choices to the editor, from
// the editor to the list, asking first when there are unsaved changes.
func (p *Page) PhonePop() {
	d := &p.agg
	switch {
	case d.phone.choice != nil:
		d.phone.choice = nil
	case d.saving:
	case d.loading || d.contents() == d.opened:
		d.open = false
	default:
		session := d.session
		p.e.Confirm(i18n.T("放弃修改？"), i18n.T("聚合订阅已修改但尚未保存。"), i18n.T("放弃"), true, func() {
			if p.agg.session == session {
				p.agg.open = false
			}
		})
	}
}

// PhoneSubActions puts the editor's ⋯ in the phone's top bar.
func (p *Page) PhoneSubActions(c *ui.Context) {
	d := &p.agg
	if !d.open || d.loading || d.phone.choice != nil {
		return
	}
	env.IconButton(c, p.e.Kit, "more", i18n.T("更多")).Menu(func(m *ui.Menu) {
		if m.Item(i18n.T("保存为模板")).Chosen() {
			d.dlg.openSaveTpl(d.name)
		}
	})
}

func (p *Page) phoneAggregateView(c *ui.Context) {
	d := &p.agg
	if d.loading {
		ui.Column(c).Fill().Center().Children(func() {
			ui.Spinner(c).Size(16, 16).Label(i18n.T("正在读取…"))
		})
		return
	}
	if d.phone.choice != nil {
		p.phoneAggChoice(c)
		return
	}
	subs := p.e.API.Subscriptions()
	ui.Column(c.Key(d.session)).Fill().MinHeight(0).Children(func() {
		ui.Row(c).Padding(4, env.PhoneGap, 10, env.PhoneGap).Shrink(0).Children(func() {
			env.Segmented(c, "agg-narrow", &d.narrow, i18n.T("配置"), i18n.T("预览")).Label(i18n.T("显示"))
		})
		ui.Scroll(c.Key(fmt.Sprint("agg-body-", d.narrow))).TrackScroll(&d.phone.scrolls[d.narrow]).Grow(1).Shrink(1).Basis(0).Children(func() {
			ui.Column(c).FillWidth().Gap(12).Padding(2, env.PhoneGap, 24, env.PhoneGap).Children(func() {
				if d.narrow == 1 {
					env.Segmented(c, "agg-view", &d.view, "YAML", i18n.T("可视化")).Label(i18n.T("预览方式"))
					p.aggPreview(c, subs)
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
	t := c.Theme()
	d := &p.agg
	button := func(b ui.Element, label string, busy bool) ui.Element {
		return b.Label(label).Grow(1).Basis(0).MinWidth(0).MinHeight(env.TouchSize).Padding(8, 8).Radius(env.PhoneRadius).Justify(ui.Center).Children(func() {
			if busy {
				ui.Spinner(c).Size(14, 14)
			}
			ui.Text(c, label).FontSize(15).FontWeight(600).SingleLine().Shrink(1).MinWidth(0)
		})
	}
	ui.Column(c.Key("agg-foot")).FillWidth().Shrink(0).Gap(10).Padding(10, env.PhoneGap).Background(t.Background).
		BorderWidth(0.5, 0, 0, 0).BorderColor(t.Border).Children(func() {
		if d.err != "" {
			ui.Scroll(c.Key("agg-err")).MaxHeight(140).Shrink(0).Children(func() { p.e.Kit.Banner(c, "error", d.err, nil) })
		}
		ui.Row(c).FillWidth().Gap(10).Children(func() {
			if button(ui.Button(c.Key("gen"), "").Disabled(d.previewing || d.saving), i18n.T("生成配置"), d.previewing).Clicked() {
				p.previewAggregate()
			}
			label := i18n.T("导入澜流")
			if d.id != "" {
				label = i18n.T("保存到澜流")
			}
			if button(ui.PrimaryButton(c.Key("save"), "").Disabled(d.saving), label, d.saving).Clicked() {
				p.saveAggregate()
			}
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
	ui.Text(c, text).FontSize(12).TextColor(c.Theme().TextMuted).PaddingX(8)
}

// phoneSection is a collapsible section of the advanced mode, open while
// the desktop's of the same key is.
func (p *Page) phoneSection(c *ui.Context, key, title, badge string, body func()) {
	p.phoneCollapsible(c, "sec-"+key, title, badge, 16, p.agg.sections, key, body)
}

func (p *Page) phoneCollapsible(c *ui.Context, key, title, badge string, size float32, state map[string]bool, id string, body func()) {
	t := c.Theme()
	k := p.e.Kit
	open := state[id]
	ui.Column(c.Key(key)).FillWidth().Children(func() {
		cb := ui.CollapsibleBase(c, &open)
		cb.Trigger.FillWidth().MinHeight(env.TouchSize).Gap(8).Padding(4, 4).AlignItems(ui.Center).Label(title).Children(func() {
			ui.Box(c).TextColor(t.TextMuted).Shrink(0).Rotate(90 * cb.Progress()).Children(func() { k.Icon(c, "chevron", 13) })
			ui.Text(c, title).FontSize(size).FontWeight(600).Grow(1).Shrink(1).MinWidth(0)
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
	env.IconButton(c, p.e.Kit, "more", i18n.Tf("更多 %s", name)).TextColor(c.Theme().TextMuted).Shrink(0).Menu(menu)
}

// phoneItem is a row of a group: title over desc, and a ⋯ with menu unless
// it is nil.
func (p *Page) phoneItem(c *ui.Context, key, title, desc string, mono bool, menu func(m *ui.Menu)) ui.Element {
	t := c.Theme()
	return ui.Row(c.Key(key)).FillWidth().MinHeight(52).Gap(4).Padding(4, 4, 4, 14).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Gap(2).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
			ui.Text(c, title).FontSize(15)
			if desc != "" {
				tx := ui.Text(c, desc).FontSize(12).TextColor(t.TextMuted)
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
	return ui.TextInput(c.Key(key), text).Label(label).Placeholder(placeholder).FillWidth().MinHeight(env.TouchSize).FontSize(15).
		Autocorrect(false).Capitalize(ui.CapitalizeNone)
}

// phoneSearch is a search input. It has env.SearchBar's colors and corners
// but is one input, as high as a finger: a ui.SearchField's own input and
// its clear button are 16 high in theirs.
func (p *Page) phoneSearch(c *ui.Context, key string, text *string, placeholder, label string) {
	t := c.Theme()
	in := p.phoneInput(c, key, label, text, placeholder).Radius(10).Border(0, ui.Transparent).Background(t.TextMuted.Alpha(0.12))
	if env.Material() {
		in.Radius(22).PaddingX(16).Background(t.Surface).Border(1, t.Border.Alpha(0.65))
	}
}

// phoneField is a group's row of an input under its label.
func (p *Page) phoneField(c *ui.Context, label string, input func()) {
	ui.Column(c.Key("field-"+label)).FillWidth().Gap(4).Padding(8, 14, 10, 14).Children(func() {
		ui.Text(c, label).FontSize(13).TextColor(c.Theme().TextMuted)
		input()
	})
}

// phoneButton is a full-width secondary button with an icon.
func (p *Page) phoneButton(c *ui.Context, icon, label string) ui.Element {
	return ui.Button(c.Key("btn-"+label), "").Label(label).FillWidth().MinHeight(env.TouchSize).Radius(env.PhoneRadius).Justify(ui.Center).Children(func() {
		p.e.Kit.Icon(c, icon, 14)
		ui.Text(c, label).FontSize(15).Shrink(1).MinWidth(0)
	})
}

// phoneSwitch is a row that a tap anywhere toggles.
func (p *Page) phoneSwitch(c *ui.Context, key, label, desc string, on *bool, disabled bool) bool {
	if env.Material() {
		return env.MaterialSwitchRow(c, key, label, desc, on, disabled)
	}
	t := c.Theme()
	row := ui.SwitchBase(c.Key("sw:"+key), on).Row().FillWidth().MinWidth(0).MinHeight(env.TouchSize).Padding(8, 14).Gap(12).
		AlignItems(ui.Center).Justify(ui.Start).Label(label).Disabled(disabled)
	if row.Pressed() && !disabled {
		row.Background(t.SurfaceHover)
	}
	target := float32(0)
	if *on {
		target = 1
	}
	pos := row.Animate("knob", target, 150*time.Millisecond)
	row.Children(func() {
		ui.Column(c).Gap(2).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
			ui.Text(c, label).FontSize(15)
			if desc != "" {
				ui.Text(c, desc).FontSize(12).TextColor(t.TextMuted)
			}
		})
		ui.Box(c).Size(46, 28).Shrink(0).Draw(func(pt *ui.Painter, r ui.Rect) {
			track := t.TextMuted.Alpha(0.3).Mix(t.Accent, pos)
			if disabled {
				track = track.Alpha(0.5)
			}
			pt.Fill(r, track, r.H/2)
			size := r.H - 4
			pt.Fill(ui.Rect{X: r.X + 2 + pos*(r.W-size-4), Y: r.Y + 2, W: size, H: size}, ui.RGB(255, 255, 255), size/2)
		})
	})
	return row.Changed()
}

// phoneChoiceRow is a row with a value whose tap pushes the list of options.
func (p *Page) phoneChoiceRow(c *ui.Context, label, value string, options []string, choose func(i int)) {
	if env.NavRow(c, p.e.Kit, label, "", value).Clicked() {
		p.agg.phone.choice = &aggChoice{title: label, value: value, options: options, choose: choose}
	}
}

// phoneAggChoice draws the pushed list of choices.
func (p *Page) phoneAggChoice(c *ui.Context) {
	t := c.Theme()
	ch := p.agg.phone.choice
	material := env.Material()
	ui.Scroll(c.Key("choice-" + ch.title)).Fill().Children(func() {
		ui.Column(c).FillWidth().Padding(12, env.PhoneGap, 24, env.PhoneGap).Children(func() {
			p.phoneGroup(c, "", func() {
				for i, o := range ch.options {
					on := o == ch.value
					row := ui.ButtonBase(c.Key(i)).Row().FillWidth().MinHeight(env.TouchSize).Padding(8, 14).Gap(12).AlignItems(ui.Center).
						Justify(ui.Start).Label(o).Role(ui.RoleRadio).Checked(on)
					if material {
						row.MinHeight(54).Padding(12, 16)
					}
					if row.Pressed() {
						row.Background(t.SurfaceHover)
					}
					row.Children(func() {
						tx := ui.Text(c, o).FontSize(15).Grow(1).Shrink(1).MinWidth(0)
						if on {
							if material {
								tx.FontWeight(600).TextColor(t.Accent)
							}
							ui.Box(c).TextColor(t.Accent).Shrink(0).Children(func() { p.e.Kit.Icon(c, "check", 16) })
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
	t := c.Theme()
	k := p.e.Kit
	d := &p.agg
	f := &d.sources[i]
	title := aggKindLabel(f.kind) + " #" + strconv.Itoa(i+1)
	if name := strings.TrimSpace(f.name); name != "" {
		title = name
	}
	menu := func(m *ui.Menu) {
		if m.Item(i18n.T("解析并预览")).Disabled(d.previewing).Chosen() {
			*act = func() { p.previewAggregate() }
		}
		if m.Item(i18n.T("展开编辑")).Chosen() {
			*act = func() { d.openSource(i) }
		}
		if i > 0 && m.Item(i18n.T("上移")).Chosen() {
			*act = func() { d.moveSource(i, -1) }
		}
		if i < len(d.sources)-1 && m.Item(i18n.T("下移")).Chosen() {
			*act = func() { d.moveSource(i, 1) }
		}
		toggle := i18n.T("停用")
		if !f.enabled {
			toggle = i18n.T("启用")
		}
		if m.Item(toggle).Chosen() {
			*act = func() { d.sources[i].enabled = !d.sources[i].enabled }
		}
		m.Separator()
		if m.Item(i18n.T("删除来源")).Danger().Chosen() {
			*act = func() { d.removeSource(i) }
		}
	}
	side := float32(14) // env.NavRow's
	if env.Material() {
		side = 16
	}
	env.PhoneCard(c.Key(fmt.Sprintf("src-%d", f.uid))).Padding(4, 0, env.PhoneGap, 0).Gap(0).Children(func() {
		ui.Row(c).FillWidth().Gap(6).Padding(0, 4, 0, side).AlignItems(ui.Center).Children(func() {
			ui.Text(c, title).FontSize(16).FontWeight(600).SingleLine().Grow(1).Shrink(1).MinWidth(0).Tooltip(title)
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
			p.phoneMore(c, title, menu)
		})
		ui.Column(c).FillWidth().Opacity(map[bool]float32{true: 1, false: 0.6}[f.enabled]).Children(func() {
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
			ui.Column(c).FillWidth().Gap(6).PaddingX(side).Children(func() {
				area := func(key string, text *string, lines int, placeholder string) {
					ui.TextArea(c.Key(key), text).Font("monospace").FontSize(13).Lines(lines, lines).Placeholder(placeholder).Label(kinds[f.kind]).FillWidth()
				}
				switch aggKinds[f.kind] {
				case model.AggSourceURL:
					p.phoneInput(c, "url", i18n.T("订阅链接"), &f.url, "https://example.com/sub?token=xxx").Keyboard(ui.KeyboardURL)
				case model.AggSourceYAML:
					area("yaml", &f.yaml, 6, aggYAMLExample())
				case model.AggSourceLinks:
					area("links", &f.links, 6, aggLinksExample)
					ui.Text(c, aggLinksNote()).FontSize(12).TextColor(t.TextMuted)
				case model.AggSourceSub:
					if f.subIndex(choices) < 0 && f.sub != "" {
						gone = true
						ui.Text(c, aggSubGone()).FontSize(13).TextColor(env.StatusText(t, t.Danger))
					}
					if len(choices) == 0 {
						ui.Text(c, i18n.T("还没有其他订阅可选。")).FontSize(13).TextColor(t.TextMuted)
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
					ui.Text(c, aggSubNote()).FontSize(12).TextColor(t.TextMuted).PaddingX(side)
				}
			}
			if r := d.sourceReport(f.id); r != nil && r.Error != "" && !(gone && r.Error == aggSubGone()) {
				// No pointer to hover the tag with: the reason shows.
				ui.Text(c, r.Error).FontSize(12).TextColor(env.StatusText(t, t.Danger)).Padding(6, side, 0, side)
			}
		})
	})
}

// ---- advanced: nodes ----

func (p *Page) phoneNodes(c *ui.Context) {
	d := &p.agg
	p.phoneGroup(c, "", func() {
		p.phoneSwitch(c, "listen-on", i18n.T("监听端口"), i18n.T("每个节点一个 mixed 端口，按节点顺序依次加一，局域网设备可直接指定节点。"), &d.listenOn, false)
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
				if i > 0 && m.Item(i18n.T("上移")).Disabled(q != "").Chosen() {
					act = func() { d.moveNode(n.Name, -1) }
				}
				if i < len(d.preview.Nodes)-1 && m.Item(i18n.T("下移")).Disabled(q != "").Chosen() {
					act = func() { d.moveNode(n.Name, 1) }
				}
				label := i18n.T("隐藏节点")
				if n.Hidden {
					label = i18n.T("显示节点")
				}
				if m.Item(label).Chosen() {
					act = func() { d.toggleHidden(n.Name) }
				}
			})
			if n.Hidden {
				row.Opacity(0.45)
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
	t := c.Theme()
	d := &p.agg
	p.phoneNote(c, i18n.T("落地节点经中转组连接（dialer-proxy）。两项都按节点名称用正则匹配；中转节点本身不会再经中转。"))
	remove := -1
	for i := range d.spec.Relays {
		r := &d.spec.Relays[i]
		env.PhoneCard(c.Key(fmt.Sprintf("relay-%d", i))).Padding(4, env.PhoneGap, env.PhoneGap, env.PhoneGap).Gap(6).Children(func() {
			ui.Row(c).FillWidth().Margin(0, -12, 0, 0).AlignItems(ui.Center).Children(func() {
				ui.Text(c, i18n.T("中转组名称")).FontSize(13).TextColor(t.TextMuted).Grow(1).Shrink(1)
				p.phoneMore(c, r.Name, func(m *ui.Menu) {
					if m.Item(i18n.T("删除中转组")).Danger().Chosen() {
						remove = i
					}
				})
			})
			p.phoneInput(c, "name", i18n.T("中转组名称"), &r.Name, i18n.T("中转组名称"))
			ui.Text(c, i18n.T("中转节点")).FontSize(13).TextColor(t.TextMuted).Margin(6, 0, 0, 0)
			p.phoneInput(c, "relay", i18n.T("中转节点"), &r.Relay, i18n.T("中转|IPLC|IEPL")).Font("monospace").FontSize(14)
			ui.Text(c, i18n.T("落地节点")).FontSize(13).TextColor(t.TextMuted).Margin(6, 0, 0, 0)
			p.phoneInput(c, "landing", i18n.T("落地节点"), &r.Landing, i18n.T("落地|家宽|Residential")).Font("monospace").FontSize(14)
		})
	}
	if remove >= 0 {
		d.removeRelay(remove)
	}
	p.phoneButton(c, "plus", i18n.T("添加中转组")).Disabled(len(d.spec.Relays) >= profile.AggMaxRelays).Menu(d.relayMenu)
}

// ---- advanced: groups ----

func (p *Page) phoneGroups(c *ui.Context) {
	d := &p.agg
	src := 0
	if d.spec.RuleSource == model.AggRulesRemote {
		src = 1
	}
	ui.Text(c, i18n.T("规则来源")).FontSize(13).FontWeight(600).PaddingX(4)
	if env.Segmented(c, "rule-src", &src, i18n.T("自带数据库"), i18n.T("远程规则集")).Label(i18n.T("规则来源")).Changed() {
		d.spec.RuleSource = []string{model.AggRulesGeo, model.AggRulesRemote}[src]
	}
	if src == 1 {
		p.phoneInput(c, "rule-base", i18n.T("规则集 URL"), &d.spec.RuleBaseURL, profile.DefaultRuleBaseURL).Font("monospace").FontSize(14).Keyboard(ui.KeyboardURL)
		p.phoneNote(c, i18n.T("规则集（.mrs）由内核首次启动时下载，之后每天更新；留空使用 MetaCubeX meta-rules-dat。"))
	} else {
		p.phoneNote(c, i18n.T("使用澜流自带的 GeoSite / GeoIP 数据库，启动内核不需要下载规则；少数只有远程版的 IP 规则集会被跳过。"))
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
		p.phoneCollapsible(c, "cat-"+cat.ID, i18n.T(cat.Label), fmt.Sprintf("%d/%d", on, len(mods)), 15, d.cats, cat.ID, func() {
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
	p.phoneCollapsible(c, "cat-custom", i18n.T("自定义分组"), strconv.Itoa(len(custom)), 15, d.cats, "custom", func() {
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
						if m.Item(i18n.T("编辑分组")).Chosen() {
							d.dlg.openGroup(d.spec, i)
						}
						if m.Item(i18n.T("删除分组")).Danger().Chosen() {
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

// phoneModule is a module's row: a tap switches it, the ⋯ edits its group.
func (p *Page) phoneModule(c *ui.Context, m profile.AggregateModule) {
	d := &p.agg
	i := d.groupIndex(m.ID)
	on := i >= 0
	g := model.AggregateGroup{ID: m.ID}
	if on {
		g = d.spec.Groups[i]
	}
	meta := i18n.T(m.Desc) + " · " + typeLabel(profile.AggGroupType(g))
	if n := len(profile.AggGroupRules(g)); n > 0 {
		meta += " · " + i18n.Tf("%d 规则集", n)
	}
	ui.Row(c.Key("mod-" + m.ID)).FillWidth().AlignItems(ui.Center).Children(func() {
		v := on
		ui.Column(c).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
			p.phoneSwitch(c, "on", groupLabel(g), meta, &v, m.Required)
		})
		// The place of the ⋯ stays when a module is off, so that the
		// switches line up.
		ui.Box(c).Size(env.TouchSize, env.TouchSize).Shrink(0).Children(func() {
			if on {
				p.phoneMore(c, groupLabel(g), func(mn *ui.Menu) {
					if mn.Item(i18n.T("编辑分组")).Chosen() {
						d.dlg.openGroup(d.spec, i)
					}
				})
			}
		})
		if v != on {
			d.setModule(m.ID, v)
		}
	})
}

// ---- advanced: rules ----

func (p *Page) phoneRules(c *ui.Context) {
	d := &p.agg
	labels, ids := d.targetChoices()
	if d.ruleTarget == "" || indexOf(labels, d.ruleTarget) < 0 {
		d.ruleTarget = labels[0]
	}
	p.phoneGroup(c, i18n.T("方法一：搜索规则集"), func() {
		if env.NavRow(c, p.e.Kit, i18n.T("打开规则库"), i18n.Tf("从 %d 个规则集中搜索并添加", profile.RuleSetCount()), "").Clicked() {
			d.dlg.openLib()
		}
	})
	p.phoneGroup(c, i18n.T("方法二：手动添加规则"), func() {
		types := profile.AggregateRuleTypes()
		p.phoneChoiceRow(c, i18n.T("规则类型"), d.ruleType, types, func(i int) { d.ruleType = types[i] })
		p.phoneField(c, i18n.T("规则值"), func() {
			p.phoneInput(c, "rv", i18n.T("规则值"), &d.ruleValue, i18n.T("规则值，例如 example.com"))
		})
		p.phoneChoiceRow(c, i18n.T("目标代理组"), d.ruleTarget, labels, func(i int) { d.ruleTarget = labels[i] })
		if d.ruleType == model.AggRuleIPCIDR || d.ruleType == model.AggRuleIPCIDR6 {
			p.phoneSwitch(c, "rnr", "no-resolve", "", &d.ruleNoRes, false)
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
				if m.Item(i18n.T("删除规则")).Danger().Chosen() {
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
	p.phoneNote(c, i18n.T("全部规则可调整顺序，MATCH 固定在最后。"))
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
					if i > 0 && m.Item(i18n.T("上移")).Chosen() {
						move, dir = i, -1
					}
					if i < len(views)-2 && m.Item(i18n.T("下移")).Chosen() {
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
			p.phoneInput(c, "agg-ua", "User-Agent", &d.ua, i18n.T("留空使用默认 User-Agent"))
		})
		p.phoneField(c, i18n.T("下载超时（秒）"), func() {
			p.phoneInput(c, "agg-timeout", i18n.T("下载超时（秒）"), &d.timeout, i18n.Tf("留空为 %d 秒", defaultTimeoutSec)).
				Keyboard(ui.KeyboardNumber).FontFeatures("tnum")
		})
		p.phoneSwitch(c, "agg-via", i18n.T("通过代理下载订阅链接来源"), "", &d.viaProxy, false)
		if d.id == "" {
			p.phoneSwitch(c, "agg-use", i18n.T("导入后立即使用"), "", &d.use, false)
		}
	})
	p.phoneNote(c, i18n.T("到了自动更新时间，澜流会重新下载各来源并重新生成配置。"))
}
