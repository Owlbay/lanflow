package subs

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/view/env"
)

// The left column of the aggregate editor: the 配置生成器.

// aggNodeRows is how many nodes 节点管理 lists.
const aggNodeRows = 300

// aggIconButton draws an icon button.
func (p *Page) aggIconButton(c *ui.Context, icon, label string, disabled bool) bool {
	return env.Button(c, env.Btn{Kind: env.Plain, Icon: icon, IconOnly: true, Label: label, Disabled: disabled}).Shrink(0).Clicked()
}

// aggButton draws a button on a panel.
func aggButton(c *ui.Context, icon, label string, disabled, busy bool) ui.Element {
	return env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Icon: icon, Label: label, Disabled: disabled, Busy: busy})
}

// aggInput is a text field named label.
func aggInput(c *ui.Context, key string, value *string, label, placeholder string) ui.Element {
	return env.Input(c.Key(key), value, "").Label(label).Placeholder(placeholder)
}

// aggGrow gives what fn draws a share of its row's width.
func aggGrow(c *ui.Context, key string, basis float32, fn func()) {
	ui.Column(c.Key("grow-" + key)).Grow(1).Shrink(1).Basis(basis).MinWidth(0).Children(fn)
}

// aggArea gives a text area the look of a field.
func aggArea(c *ui.Context, area ui.Element) ui.Element {
	size, _ := env.TextStyle(c, env.TextCaption)
	return env.Typed(c, area).FontSize(size).Background(env.Tokens(c).Track).Border(0, ui.Transparent).Radius(env.Sizes(c).FieldRadius)
}

// aggNote is a line that explains, in the muted color.
func aggNote(c *ui.Context, text string) ui.Element {
	return env.Text(c, env.TextCaption, text).TextColor(env.Tokens(c).Muted)
}

// aggRow is a row of a panel's list, on a ground of its own.
func (p *Page) aggRow(c *ui.Context) ui.Element {
	return ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(6, 10).Radius(env.Sizes(c).FieldRadius).Background(p.aggRowFill(c))
}

// aggBoxed is a framed group of fields.
func aggBoxed(c *ui.Context) ui.Element {
	return ui.Column(c).Gap(8).Padding(10, 12).Radius(env.Sizes(c).FieldRadius).Border(1, env.Tokens(c).Line)
}

func (p *Page) aggLeft(c *ui.Context, subs []model.Subscription) {
	k := p.e.Kit
	d := &p.agg
	aggPanel(c, "agg-left", 1.1, func() {
		ui.Box(c).TextColor(env.Tokens(c).AccentText).Children(func() { k.Icon(c, "sliders", env.Sizes(c).Icon) })
		env.Text(c, env.TextSection, i18n.T("配置生成器")).SingleLine().Shrink(1).MinWidth(0)
		ui.Spacer(c)
		env.Segment(c.Key("agg-mode"), []string{i18n.T("快捷模式"), i18n.T("高级模式")}, d.mode, func(i int) {
			d.mode = i
			c.Invalidate()
		}).Label(i18n.T("模式"))
	}, func() {
		if d.mode == aggModeQuick {
			p.aggSourceCards(c, subs)
			p.aggTemplatePicker(c)
			p.aggSection(c, "settings", "settings", i18n.T("订阅设置"), "", func() { p.aggSettings(c) })
			return
		}
		p.aggSection(c, "sources", "layers", i18n.T("节点导入"), i18n.Tf("%d 个导入源", len(d.sources)), func() { p.aggSourceCards(c, subs) })
		nodes := i18n.T("无节点")
		if d.preview != nil {
			nodes = i18n.Tf("%d 个节点", len(d.preview.Nodes))
		}
		p.aggSection(c, "nodes", "rules", i18n.T("节点管理"), nodes, func() { p.aggNodes(c) })
		p.aggSection(c, "relays", "link", i18n.T("中转代理组"), i18n.T("可选"), func() { p.aggRelays(c) })
		on, total := 0, len(profile.AggregateModules)
		for _, g := range d.spec.Groups {
			if !g.Custom {
				on++
			}
		}
		p.aggSection(c, "groups", "layers", i18n.T("分流代理组"), fmt.Sprintf("%d/%d", on, total), func() { p.aggGroups(c) })
		p.aggSection(c, "rules", "search", i18n.T("自定义分流规则"), strconv.Itoa(len(d.spec.Rules)), func() { p.aggCustomRules(c) })
		views := d.ruleViews()
		p.aggSection(c, "order", "rules", i18n.T("规则管理"), strconv.Itoa(len(views)), func() { p.aggRuleOrder(c, views) })
		p.aggSection(c, "base", "doc", i18n.T("基础和 DNS 配置"), "YAML", func() { p.aggBase(c) })
		p.aggSection(c, "settings", "settings", i18n.T("订阅设置"), "", func() { p.aggSettings(c) })
	}, func() {
		p.aggError(c)
		if aggButton(c, "bolt", i18n.T("生成配置"), d.previewing || d.saving, d.previewing).Clicked() {
			p.previewAggregate()
		}
		if aggButton(c, "upload", i18n.T("保存为模板"), false, false).Clicked() {
			d.dlg.openSaveTpl(d.name)
		}
	})
}

// aggError says, over a column's buttons, what keeps the form from being built
// or saved: outside the scrolling body, to be seen wherever that is.
func (p *Page) aggError(c *ui.Context) {
	if err := p.agg.err; err != "" {
		ui.Scroll(c.Key("agg-err")).FillWidth().MaxHeight(140).Shrink(0).Children(func() { p.e.Kit.Banner(c, "error", err, nil) })
	}
}

// aggSection draws a collapsible section of the advanced mode: a chevron,
// an icon, the title and a badge on the right.
func (p *Page) aggSection(c *ui.Context, key, icon, title, badge string, body func()) {
	t := env.Tokens(c)
	k := p.e.Kit
	d := &p.agg
	open := d.sections[key]
	cb := ui.CollapsibleBase(c.Key("sec-"+key), &open)
	cb.Trigger.Gap(8).AlignItems(ui.Center).Padding(6, 2).MinHeight(env.Sizes(c).Control).Label(title).Children(func() {
		ui.Box(c).TextColor(t.Muted).Rotate(90 * cb.Progress()).Children(func() { k.Icon(c, "chevron", env.Sizes(c).IconInline) })
		ui.Box(c).TextColor(t.AccentText).Children(func() { k.Icon(c, icon, env.Sizes(c).IconInline) })
		env.Text(c, env.TextSection, title).SingleLine().Shrink(1).MinWidth(0)
		ui.Spacer(c)
		if badge != "" {
			k.Tag(c, badge, "accent")
		}
	})
	cb.Panel(func() {
		ui.Column(c).Gap(8).Padding(2, 0, 6, 0).Children(body)
	})
	d.sections[key] = open
}

// ---- sources ----

func aggKindLabel(kind int) string {
	return []string{i18n.T("订阅链接"), i18n.T("YAML 配置"), i18n.T("节点链接"), i18n.T("已有订阅")}[kind]
}

// sourceMenu fills the ⋯ menu of the source at i; act gets what was chosen,
// to run once the sources are not being looped over.
func (p *Page) sourceMenu(m *ui.Menu, i int, act *func()) {
	d := &p.agg
	f := &d.sources[i]
	if env.Item(m, i18n.T("解析并预览")).Disabled(d.previewing).Chosen() {
		*act = func() { p.previewAggregate() }
	}
	if env.Item(m, i18n.T("展开编辑")).Chosen() {
		*act = func() { d.openSource(i) }
	}
	if i > 0 && env.Item(m, i18n.T("上移")).Chosen() {
		*act = func() { d.moveSource(i, -1) }
	}
	if i < len(d.sources)-1 && env.Item(m, i18n.T("下移")).Chosen() {
		*act = func() { d.moveSource(i, 1) }
	}
	toggle := i18n.T("停用")
	if !f.enabled {
		toggle = i18n.T("启用")
	}
	if env.Item(m, toggle).Chosen() {
		*act = func() { d.sources[i].enabled = !d.sources[i].enabled }
	}
	if env.DeleteItem(m, i18n.T("删除来源")).Chosen() {
		*act = func() { d.removeSource(i) }
	}
}

// sourceTitle is a source card's title: its name, else its number.
func sourceTitle(f *aggSrcForm, i int) string {
	if name := strings.TrimSpace(f.name); name != "" {
		return name
	}
	return "#" + strconv.Itoa(i+1)
}

// sourceKind is the choice of a source's kind.
func sourceKind(c *ui.Context, f *aggSrcForm) {
	kinds := []string{aggKindLabel(0), aggKindLabel(1), aggKindLabel(2), aggKindLabel(3)}
	v := kinds[f.kind]
	if env.Select(c.Key("kind"), i18n.T("类型"), &v, kinds).Shrink(0).Changed() {
		f.kind = max(indexOf(kinds, v), 0)
		c.Invalidate()
	}
}

func (p *Page) aggSourceCards(c *ui.Context, subs []model.Subscription) {
	k := p.e.Kit
	d := &p.agg
	choices := subChoices(subs, d.id)
	var act func() // after the loop: it changes what is looped over
	for i := range d.sources {
		f := &d.sources[i]
		aggBoxed(c.Key(fmt.Sprintf("src-%d", f.uid))).Opacity(map[bool]float32{true: 1, false: 0.6}[f.enabled]).Children(func() {
			title := sourceTitle(f, i)
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				sourceKind(c, f)
				env.Text(c, env.TextBodyStrong, title).SingleLine().Shrink(1).MinWidth(0).Tooltip(title)
				if r := d.sourceReport(f.id); r != nil {
					if r.Error != "" {
						env.Tag(c, "✕ "+i18n.T("失败"), "red").Tooltip(r.Error)
					} else {
						k.Tag(c, i18n.Tf("✓ %d 节点", r.Kept), "green")
					}
				}
				if !f.enabled {
					k.Tag(c, i18n.T("已停用"), "gray")
				}
				ui.Spacer(c)
				name := i18n.Tf("更多 %s", aggKindLabel(f.kind)+" #"+strconv.Itoa(i+1))
				b := env.Button(c, env.Btn{Kind: env.Plain, Icon: "more", IconOnly: true, Label: name}).Shrink(0)
				env.Menu(c, b, func(m *ui.Menu) { p.sourceMenu(m, i, &act) }, env.MenuOptions{End: true})
			})
			p.aggSourceBody(c, f, choices, false)
		})
	}
	if act != nil {
		act()
		c.Invalidate()
	}
	if aggButton(c, "plus", i18n.T("添加订阅/节点源"), len(d.sources) >= profile.AggMaxSources, false).Clicked() {
		d.addSource(model.AggSourceURL)
	}
}

// The heights a source card's text area can be dragged to.
const (
	aggAreaMin = 80 // the theme's own least
	aggAreaMax = 1200
)

// aggSourceArea draws the text area of a source: in a card, lines high
// with a handle below that changes its height; in the large editor, as
// high as the window allows.
func (p *Page) aggSourceArea(c *ui.Context, key string, value *string, f *aggSrcForm, large bool, lines int, label, placeholder string) {
	k := env.Tokens(c)
	area := aggArea(c, ui.TextArea(c.Key(key), value).Font("monospace").Placeholder(placeholder).Label(label))
	if large {
		// What the dialog's other rows take, the hint of 节点链接 included.
		reserve := float32(190)
		if w, _ := c.Size(); w > 0 && w < 640 {
			reserve = 290
		}
		if env.PhoneUI && p.e.Phone {
			reserve = 340 // its inputs are higher
		}
		area.AutoFocus().MinHeight(0).Shrink(1)
		if p.agg.dlg.srcBig {
			area.Grow(1)
		} else {
			area.Height(env.DialogMaxHeight(c, reserve))
		}
		return
	}
	if f.height > 0 {
		area.Height(f.height)
	} else {
		area.Lines(lines, lines)
	}
	// A grip is too thin for a finger: a touch window has 展开编辑 in the
	// card's menu instead.
	if p.e.Touch {
		return
	}
	resize := func(dy float32) {
		h := f.height
		if h <= 0 {
			h = area.Bounds().H
		}
		f.height = min(max(h+dy, aggAreaMin), aggAreaMax)
	}
	tip := i18n.T("拖动调整高度，双击恢复")
	h := ui.Row(c.Key(key+"-grip")).Height(10).Margin(-4, 0, -2, 0).AlignItems(ui.Center).Justify(ui.Center).Cursor(ui.CursorResizeNS).
		Focusable().Role(ui.RoleSplitter).Label(i18n.T("调整输入框高度")).Tooltip(tip)
	bar := k.Line
	if h.Hovered() || h.Focused() {
		bar = k.Accent
	}
	h.Children(func() {
		ui.Box(c).Size(36, 3).Radius(env.RadiusFull).Background(bar)
	})
	if _, dy, held := h.Dragged(); held && dy != 0 {
		resize(dy)
	}
	if h.DoubleClicked() {
		f.height = 0
	}
	if h.Shortcut(0, ui.KeyUp) {
		resize(-20)
	}
	if h.Shortcut(0, ui.KeyDown) {
		resize(20)
	}
}

// What the inputs of a source show while empty, and the notes under them.

const aggLinksExample = "ss://...\nssr://...\nvmess://...\nvless://...\ntrojan://...\nanytls://...\nhysteria2://... / hy2://...\ntuic://...\n(socks5://... / http://...)"

func aggYAMLExample() string {
	return "proxies:\n  - name: " + i18n.T("节点名称") + "\n    type: vmess\n    ..."
}

func aggLinksNote() string {
	return i18n.T("每行一条分享链接，也可以粘贴 Clash YAML 节点，两种可混用。")
}

// aggSubGone says why a source whose subscription is not there anymore
// gives nothing, in the words of its preview's report.
func aggSubGone() string { return i18n.T("引用的订阅已被删除") }

func aggSubNote() string {
	return i18n.T("使用它上次下载的内容，要拿新节点请先更新它。")
}

// aggSourceBody draws the input of a source for its kind, in its card or
// in the large editor (展开编辑).
func (p *Page) aggSourceBody(c *ui.Context, f *aggSrcForm, choices []subChoice, large bool) {
	switch aggKinds[f.kind] {
	case model.AggSourceURL:
		aggInput(c, "url", &f.url, i18n.T("订阅链接"), "https://example.com/sub?token=xxx").Keyboard(ui.KeyboardURL).
			Autocorrect(false).Capitalize(ui.CapitalizeNone)
	case model.AggSourceYAML:
		p.aggSourceArea(c, "yaml", &f.yaml, f, large, 6, i18n.T("YAML 配置"),
			aggYAMLExample())
	case model.AggSourceLinks:
		// Tall enough for the example of every scheme.
		p.aggSourceArea(c, "links", &f.links, f, large, 10, i18n.T("节点链接"),
			aggLinksExample)
		aggNote(c, aggLinksNote())
	case model.AggSourceSub:
		at := f.subIndex(choices)
		gone := at < 0 && f.sub != ""
		if gone {
			env.Text(c, env.TextCaption, aggSubGone()).TextColor(env.Tokens(c).BadText)
		}
		if len(choices) == 0 {
			aggNote(c, i18n.T("还没有其他订阅可选。"))
			return
		}
		labels, sel := subLabels(choices), i18n.T("请选择")
		if at >= 0 {
			sel = labels[at]
		}
		if env.Select(c.Key("sub"), i18n.T("订阅"), &sel, labels).AlignSelf(ui.Start).Changed() {
			f.sub, f.subAuto = choices[slices.Index(labels, sel)].id, false
		}
		if !gone {
			aggNote(c, aggSubNote())
		}
	}
}

// ---- quick mode: templates ----

func (p *Page) aggTemplatePicker(c *ui.Context) {
	k := p.e.Kit
	t := env.Tokens(c)
	d := &p.agg
	aggNote(c, i18n.T("选择模板")).Margin(6, 0, 0, 2)
	card := func(key string, selected bool, title, desc string, right func(), onClick func()) {
		b := ui.ButtonBase(c.Key(key)).Row().FillWidth().Gap(10).Padding(10, 12).MinHeight(env.Sizes(c).Control).
			Radius(env.Sizes(c).FieldRadius).AlignItems(ui.Center).Label(title).Selected(selected).Cursor(ui.CursorPointer)
		b.TextColor(t.Text) // a selected button's own is for a filled one
		if selected {
			b.Background(t.AccentSoft).Border(t.RingWidth, t.Ring)
		} else {
			b.Background(p.aggRowFill(c)).Border(1, t.Hair)
		}
		b.Children(func() {
			ring := t.Line
			if selected {
				ring = t.Accent
			}
			ui.Box(c).Size(14, 14).Radius(env.RadiusFull).Border(1.5, ring).Center().Shrink(0).Children(func() {
				if selected {
					ui.Box(c).Size(6, 6).Radius(env.RadiusFull).Background(t.Accent)
				}
			})
			ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).AlignItems(ui.Start).Children(func() {
				env.Text(c, env.TextBodyStrong, title)
				if desc != "" {
					aggNote(c, desc).TextAlign(ui.Start)
				}
			})
			right()
		})
		if b.Clicked() {
			onClick()
		}
	}
	for _, tp := range profile.AggregateTemplates {
		groups := tp.Groups()
		card("tpl-"+tp.ID, d.spec.Template == tp.ID, i18n.T(tp.Label), i18n.T(tp.Desc), func() {
			ui.Column(c).Gap(2).AlignItems(ui.End).Shrink(0).Children(func() {
				env.Num(c, env.TextCaption, i18n.Tf("%d 代理组", len(groups))).SingleLine()
				env.Num(c, env.TextCaption, i18n.Tf("%d 规则集", tp.RuleSets())).TextColor(t.Muted).SingleLine()
			})
		}, func() { d.applyTemplate(tp.ID) })
	}
	mine := p.myTemplates()
	on := strings.HasPrefix(d.spec.Template, "my:")
	desc := ""
	for _, tp := range mine {
		if "my:"+tp.ID == d.spec.Template {
			desc = i18n.Tf("当前：%s", tp.Name)
		}
	}
	card("tpl-mine", on, i18n.T("我的模板"), desc, func() {
		ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0).TextColor(t.Muted).Children(func() {
			env.Text(c, env.TextCaption, i18n.Tf("%d 个", len(mine))).SingleLine()
			k.Icon(c, "chevron", env.Sizes(c).IconInline)
		})
	}, func() { d.dlg.myTpl = true })
	if d.spec.Template == "" {
		aggNote(c, i18n.T("当前使用自定义的代理组，可在高级模式中查看和修改。")).Margin(0, 2)
	}
}

// aggRowFill is the fill of the editor's rows: the page's color framed in a
// panel, a card on a phone.
func (p *Page) aggRowFill(c *ui.Context) ui.Color {
	if env.PhoneUI && p.e.Phone {
		return env.Tokens(c).Card
	}
	return env.Tokens(c).Bg
}

// ---- advanced: nodes ----

func (p *Page) aggNodes(c *ui.Context) {
	k := p.e.Kit
	d := &p.agg
	ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
		env.SearchBox(c.Key("node-q"), &d.nodeQ, i18n.T("搜索节点…")).Label(i18n.T("搜索节点")).Grow(1).Basis(160).
			Background(env.Tokens(c).Track).NoShadow()
		if aggButton(c, "", i18n.T("批量编辑"), false, false).Clicked() {
			d.dlg.openBatch(d.spec)
		}
		if aggButton(c, "", i18n.T("自动处理"), false, false).Clicked() {
			d.dlg.openAuto(d.spec)
		}
	})
	option(c, &d.listenOn, i18n.T("监听端口"), false)
	if d.listenOn {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			aggNote(c, i18n.T("起始端口")).Shrink(0)
			ui.Column(c).Width(100).Shrink(0).Children(func() {
				aggInput(c, "listen", &d.listen, i18n.T("起始端口"), "7900").FontFeatures("tnum").Keyboard(ui.KeyboardNumber)
			})
			aggNote(c, i18n.T("每个节点一个 mixed 端口，按节点顺序依次加一，局域网设备可直接指定节点。")).Shrink(1).MinWidth(0)
		})
	}
	if d.preview == nil {
		aggNote(c, i18n.T("请先在上方导入节点，再点「生成配置」。")).TextAlign(ui.Center).Padding(10, 0)
		return
	}
	q := strings.ToLower(strings.TrimSpace(d.nodeQ))
	shown := 0
	var move struct {
		name string
		dir  int
	}
	var hide string
	ui.Column(c).Gap(4).Children(func() {
		for i, n := range d.preview.Nodes {
			if q != "" && !strings.Contains(strings.ToLower(n.Name), q) {
				continue
			}
			if shown == aggNodeRows {
				aggNote(c, i18n.Tf("还有更多节点未列出，请用搜索查找"))
				break
			}
			shown++
			p.aggRow(c.Key("node-" + n.Name)).Opacity(map[bool]float32{true: 0.45, false: 1}[n.Hidden]).Children(func() {
				k.Tag(c, strings.ToUpper(n.Type), "gray")
				env.Text(c, env.TextBody, n.Name).SingleLine().Shrink(1).Grow(1).MinWidth(0).Selectable().Tooltip(n.Name)
				if n.Relay != "" {
					k.Tag(c, "⇢ "+n.Relay, "accent")
				}
				if n.Port > 0 {
					k.Tag(c, ":"+strconv.Itoa(n.Port), "gray")
				}
				if p.aggIconButton(c, "up", i18n.T("上移"), i == 0 || q != "") {
					move.name, move.dir = n.Name, -1
				}
				if p.aggIconButton(c, "down", i18n.T("下移"), i == len(d.preview.Nodes)-1 || q != "") {
					move.name, move.dir = n.Name, 1
				}
				icon, label := "eye", i18n.T("隐藏节点")
				if n.Hidden {
					icon, label = "eye-off", i18n.T("显示节点")
				}
				if p.aggIconButton(c, icon, label, false) {
					hide = n.Name
				}
			})
		}
	})
	if move.name != "" {
		d.moveNode(move.name, move.dir)
	}
	if hide != "" {
		d.toggleHidden(hide)
	}
	if len(d.spec.NodeOrder) > 0 || len(d.spec.Hidden) > 0 {
		if aggButton(c, "", i18n.T("恢复节点顺序与显示"), false, false).Clicked() {
			d.spec.NodeOrder, d.spec.Hidden = nil, nil
		}
	}
}

// ---- advanced: relays ----

func (p *Page) aggRelays(c *ui.Context) {
	d := &p.agg
	aggNote(c, i18n.T("落地节点经中转组连接（dialer-proxy）。两项都按节点名称用正则匹配；中转节点本身不会再经中转。"))
	remove := -1
	for i := range d.spec.Relays {
		r := &d.spec.Relays[i]
		aggBoxed(c.Key(fmt.Sprintf("relay-%d", i))).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				aggGrow(c, "name", 0, func() { aggInput(c, "name", &r.Name, i18n.T("中转组名称"), i18n.T("中转组名称")) })
				if p.aggIconButton(c, "trash", i18n.T("删除中转组"), false) {
					remove = i
				}
			})
			row := func(key, label string, value *string, placeholder string) {
				ui.Row(c.Key("row-" + key)).Gap(8).AlignItems(ui.Center).Children(func() {
					aggNote(c, label).Width(72).Shrink(0)
					aggGrow(c, key, 0, func() { aggInput(c, key, value, label, placeholder).Font("monospace") })
				})
			}
			row("relay", i18n.T("中转节点"), &r.Relay, i18n.T("中转|IPLC|IEPL"))
			row("landing", i18n.T("落地节点"), &r.Landing, i18n.T("落地|家宽|Residential"))
		})
	}
	if remove >= 0 {
		d.removeRelay(remove)
	}
	add := env.Button(c.Key("relay-add"), env.Btn{Kind: env.Secondary, OnCard: true, Chevron: true, Label: i18n.T("添加中转组"),
		Disabled: len(d.spec.Relays) >= profile.AggMaxRelays}).AlignSelf(ui.Start)
	env.Menu(c, add, d.relayMenu)
}

// ---- advanced: groups ----

func (p *Page) aggGroups(c *ui.Context) {
	d := &p.agg
	src := 0
	if d.spec.RuleSource == model.AggRulesRemote {
		src = 1
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
		aggNote(c, i18n.T("规则来源"))
		env.Segment(c.Key("rule-src"), []string{i18n.T("自带数据库"), i18n.T("远程规则集")}, src, func(i int) {
			d.spec.RuleSource = []string{model.AggRulesGeo, model.AggRulesRemote}[i]
			c.Invalidate()
		}).Label(i18n.T("规则来源"))
	})
	if src == 1 {
		aggInput(c, "rule-base", &d.spec.RuleBaseURL, i18n.T("规则集 URL"), profile.DefaultRuleBaseURL).Font("monospace").
			Keyboard(ui.KeyboardURL).Autocorrect(false).Capitalize(ui.CapitalizeNone)
		aggNote(c, i18n.T("规则集（.mrs）由内核首次启动时下载，之后每天更新；留空使用 MetaCubeX meta-rules-dat。"))
	} else {
		aggNote(c, i18n.T("不需要下载规则；少数只有远程版的 IP 规则集会被跳过。"))
	}
	aggNote(c, i18n.T("分流规则组")).Margin(4, 0, 0, 2)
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
		p.aggCategory(c, cat.ID, i18n.T(cat.Label), fmt.Sprintf("%d/%d", on, len(mods)), func() {
			for _, m := range mods {
				p.aggModuleRow(c, m)
			}
		})
	}
	var custom []int
	for i, g := range d.spec.Groups {
		if g.Custom {
			custom = append(custom, i)
		}
	}
	p.aggCategory(c, "custom", i18n.T("自定义分组"), strconv.Itoa(len(custom)), func() {
		remove := -1
		for _, i := range custom {
			g := d.spec.Groups[i]
			p.aggRow(c.Key("cg-" + g.ID)).Children(func() {
				ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
					env.Text(c, env.TextBodyStrong, g.Name).SingleLine()
					meta := typeLabel(profile.AggGroupType(g)) + " · " + i18n.Tf("%d 规则集", len(g.Rules))
					if g.Filter != "" {
						meta += " · " + g.Filter
					}
					aggNote(c, meta).SingleLine()
				})
				if p.aggIconButton(c, "edit", i18n.T("编辑分组"), false) {
					d.dlg.openGroup(d.spec, i)
				}
				if p.aggIconButton(c, "trash", i18n.T("删除分组"), false) {
					remove = i
				}
			})
		}
		if remove >= 0 {
			d.removeGroup(remove)
		}
		if aggButton(c, "plus", i18n.T("添加自定义分组"), len(d.spec.Groups) >= profile.AggMaxGroups, false).AlignSelf(ui.Start).Clicked() {
			d.dlg.openGroup(d.spec, -1)
		}
	})
}

// aggCategory draws a collapsible category row of 分流规则组.
func (p *Page) aggCategory(c *ui.Context, id, title, count string, body func()) {
	k := p.e.Kit
	d := &p.agg
	open := d.cats[id]
	cb := ui.CollapsibleBase(c.Key("cat-"+id), &open)
	cb.Trigger.Gap(8).AlignItems(ui.Center).Padding(8, 10).MinHeight(env.Sizes(c).Control).Radius(env.Sizes(c).FieldRadius).
		Background(p.aggRowFill(c)).Label(title).Children(func() {
		ui.Box(c).TextColor(env.Tokens(c).Muted).Rotate(90 * cb.Progress()).Children(func() { k.Icon(c, "chevron", env.Sizes(c).IconInline) })
		env.Text(c, env.TextBodyStrong, title).SingleLine()
		ui.Spacer(c)
		k.Tag(c, count, "gray")
	})
	cb.Panel(func() {
		ui.Column(c).Gap(4).Padding(4, 0, 4, 12).Children(body)
	})
	d.cats[id] = open
}

func (p *Page) aggModuleRow(c *ui.Context, m profile.AggregateModule) {
	d := &p.agg
	i := d.groupIndex(m.ID)
	on := i >= 0
	g := model.AggregateGroup{ID: m.ID}
	if on {
		g = d.spec.Groups[i]
	}
	p.aggRow(c.Key("mod-" + m.ID)).Children(func() {
		ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			env.Text(c, env.TextBodyStrong, groupLabel(g)).SingleLine()
			aggNote(c, moduleMeta(m, g)).SingleLine()
		})
		if on && p.aggIconButton(c, "edit", i18n.T("编辑分组"), false) {
			d.dlg.openGroup(d.spec, i)
		}
		sw := env.Switch(c.Key("on"), env.SwitchRow, env.SwitchOf(on), groupLabel(g), func() { d.setModule(m.ID, !on) }).
			Disabled(m.Required).Shrink(0)
		if m.Required {
			sw.Tooltip(i18n.T("必需的代理组"))
		}
	})
}

// ---- advanced: custom rules ----

func (p *Page) aggCustomRules(c *ui.Context) {
	k := p.e.Kit
	d := &p.agg
	aggBoxed(c.Key("rl-lib")).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			env.Text(c, env.TextBodyStrong, i18n.T("搜索规则集"))
			k.Tag(c, i18n.T("推荐"), "orange")
		})
		if aggButton(c, "search", i18n.Tf("从 %d 个规则集中搜索并添加", profile.RuleSetCount()), false, false).Label(i18n.T("打开规则库")).Clicked() {
			d.dlg.openLib()
		}
	})
	labels, ids := d.targetChoices()
	if d.ruleTarget == "" || indexOf(labels, d.ruleTarget) < 0 {
		d.ruleTarget = labels[0]
	}
	aggBoxed(c.Key("rl-manual")).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			env.Text(c, env.TextBodyStrong, i18n.T("手动添加"))
			ui.Spacer(c)
			if aggButton(c, "", i18n.T("批量导入"), false, false).Clicked() {
				d.dlg.openBulk()
			}
		})
		ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
			env.Select(c.Key("rt"), i18n.T("规则类型"), &d.ruleType, profile.AggregateRuleTypes())
			aggGrow(c, "rv", 140, func() {
				aggInput(c, "rv", &d.ruleValue, i18n.T("规则值"), i18n.T("规则值，例如 example.com"))
			})
		})
		if d.ruleType == model.AggRuleIPCIDR || d.ruleType == model.AggRuleIPCIDR6 {
			option(c, &d.ruleNoRes, "no-resolve", false)
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
			env.Select(c.Key("rtg"), i18n.T("目标代理组"), &d.ruleTarget, labels)
			ui.Spacer(c)
			if aggButton(c, "plus", i18n.T("添加规则"), false, false).Clicked() {
				p.addManualRule(labels, ids)
			}
		})
	})
	if len(d.spec.Rules) == 0 {
		return
	}
	remove := -1
	ui.Column(c).Gap(4).Children(func() {
		for i, r := range d.spec.Rules {
			tl := r.Target
			if j := indexOf(ids, r.Target); j >= 0 {
				tl = labels[j]
			}
			p.aggRow(c.Key(fmt.Sprintf("cr-%d", i))).Children(func() {
				env.Text(c, env.TextMini, r.Type).TextColor(env.Tokens(c).AccentText).SingleLine().Shrink(0)
				env.Text(c, env.TextBody, r.Value).Font("monospace").SingleLine().Shrink(1).Grow(1).MinWidth(0).Selectable()
				aggNote(c, "→ "+tl).SingleLine().Shrink(1)
				if p.aggIconButton(c, "trash", i18n.T("删除规则"), false) {
					remove = i
				}
			})
		}
	})
	if remove >= 0 {
		d.removeRule(remove)
	}
}

// ---- advanced: rule order ----

func (p *Page) aggRuleOrder(c *ui.Context, views []model.AggregateRuleView) {
	k := p.e.Kit
	d := &p.agg
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		aggNote(c, i18n.T("MATCH 固定在最后。")).Grow(1).Shrink(1)
		if len(d.spec.RuleOrder) > 0 && aggButton(c, "", i18n.T("恢复默认顺序"), false, false).Clicked() {
			d.spec.RuleOrder = nil
		}
	})
	move, dir := -1, 0
	ui.Column(c).Gap(4).Children(func() {
		for i, v := range views {
			last := i == len(views)-1
			p.aggRow(c.Key("ro-" + v.Key)).Children(func() {
				env.Num(c, env.TextCaption, strconv.Itoa(i+1)).TextColor(env.Tokens(c).Muted).Width(24).TextAlign(ui.End).Shrink(0)
				ui.Column(c).Gap(1).Grow(1).Shrink(1).MinWidth(0).Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						env.Text(c, env.TextBody, v.Label).SingleLine().Shrink(1).MinWidth(0)
						if v.Custom {
							k.Tag(c, i18n.T("自定义"), "accent")
						}
					})
					aggNote(c, v.Line).Font("monospace").SingleLine()
				})
				if !last {
					if p.aggIconButton(c, "up", i18n.T("上移"), i == 0) {
						move, dir = i, -1
					}
					if p.aggIconButton(c, "down", i18n.T("下移"), i >= len(views)-2) {
						move, dir = i, 1
					}
				}
			})
		}
	})
	if move >= 0 {
		d.moveRule(views, move, dir)
	}
}

// ---- advanced: base and DNS ----

func (p *Page) aggBase(c *ui.Context) {
	d := &p.agg
	aggArea(c, ui.TextArea(c.Key("base"), &d.spec.Base).Font("monospace").Lines(6, 18).
		Placeholder("# "+i18n.T("基础配置")+"\nmixed-port: 7890\nallow-lan: true\n...\n# "+i18n.T("DNS 配置")+"\ndns:\n  enable: true\n  ...").Label(i18n.T("基础和 DNS 配置")))
	aggNote(c, i18n.T("合并到生成配置的顶层；proxies、proxy-groups、rules 等由生成器写出的键会被忽略。澜流自身的端口、DNS 等设置仍会覆盖这里的同名项。"))
}

// ---- subscription settings ----

func (p *Page) aggSettings(c *ui.Context) {
	d := &p.agg
	row := func(label string, control func()) {
		ui.Row(c.Key("set-" + label)).Gap(10).AlignItems(ui.Center).MinHeight(env.Sizes(c).Control).Wrap().Children(func() {
			env.Text(c, env.TextBody, label).Width(120).Shrink(0)
			ui.Row(c).Gap(8).AlignItems(ui.Center).Grow(1).Shrink(1).Basis(160).Children(control)
		})
	}
	row(i18n.T("名称"), func() {
		aggGrow(c, "name", 0, func() { aggInput(c, "agg-name", &d.name, i18n.T("名称"), "") })
	})
	row(i18n.T("自动更新"), func() {
		opts := i18n.Options(autoLabels...)
		lbl := opts[min(d.auto, len(opts)-1)]
		if env.Select(c.Key("agg-auto"), i18n.T("自动更新"), &lbl, opts).Changed() {
			d.auto = max(indexOf(opts, lbl), 0)
		}
	})
	row("User-Agent", func() {
		aggGrow(c, "ua", 0, func() { aggInput(c, "agg-ua", &d.ua, "User-Agent", i18n.T("留空使用默认值")) })
	})
	row(i18n.T("下载超时（秒）"), func() {
		ui.Column(c).Width(140).Children(func() {
			aggInput(c, "agg-timeout", &d.timeout, i18n.T("下载超时（秒）"), i18n.Tf("留空为 %d 秒", defaultTimeoutSec)).
				FontFeatures("tnum").Keyboard(ui.KeyboardNumber)
		})
	})
	option(c, &d.viaProxy, i18n.T("通过代理下载订阅链接来源"), false)
}
