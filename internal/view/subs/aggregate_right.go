package subs

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// The right column of the aggregate editor: the 预览 of the generated
// profile, as group cards (可视化) or as YAML, and 导入 Lanflow.

// aggGraphNodes is how many nodes the visualisation lists.
const aggGraphNodes = 200

// With two false the column is alone in a narrow window, the form in the
// one that is not shown.
func (p *Page) aggRight(c *ui.Context, subs []model.Subscription, two bool) {
	k := p.e.Kit
	d := &p.agg
	aggPanel(c, "agg-right", 1, func() {
		ui.Box(c).TextColor(env.Tokens(c).AccentText).Children(func() { k.Icon(c, "eye", env.Sizes(c).Icon) })
		env.Text(c, env.TextSection, i18n.T("预览")).SingleLine()
		ui.Spacer(c)
		env.Segment(c.Key("agg-view"), []string{"YAML", i18n.T("可视化")}, d.view, func(i int) {
			d.view = i
			c.Invalidate()
		}).Label(i18n.T("预览方式"))
	}, func() { p.aggPreview(c, subs, !two) }, func() {
		if !two { // else the generator beside it says it
			p.aggError(c)
		}
		label := i18n.T("导入 Lanflow")
		if d.id != "" {
			label = i18n.T("保存到 Lanflow")
		}
		env.SubmitButton(c.Key("save"), env.Btn{Icon: "check", Label: label, Busy: d.saving, Disabled: d.saving, OnClick: p.saveAggregate})
		if d.id == "" {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				env.Text(c, env.TextBody, i18n.T("立即使用")).AccessHidden(true)
				env.Switch(c.Key("agg-use-r"), env.SwitchRow, env.SwitchOf(d.use), i18n.T("立即使用"), func() { d.use = !d.use })
			})
		}
	})
}

// aggPreview draws what the 预览 shows: how the last build went, and the
// profile it gave.
func (p *Page) aggPreview(c *ui.Context, subs []model.Subscription, oneColumn bool) {
	k := p.e.Kit
	d := &p.agg
	switch {
	case d.previewing:
		ui.Column(c).Gap(8).AlignItems(ui.Center).Padding(64, 0).Children(func() {
			env.Spinner(c, env.Sizes(c).Icon, i18n.T("生成配置"))
			aggNote(c, i18n.T("正在下载来源并生成配置…"))
		})
		return
	case d.preview == nil:
		if d.previewErr != "" {
			k.Banner(c, "error", d.previewErr, nil)
		}
		ui.Column(c).Padding(48, 0).Children(func() {
			desc := i18n.T("在左侧填好来源，点「生成配置」预览，不会保存。")
			if oneColumn {
				desc = i18n.T("在「配置」里填好来源，点「生成配置」预览，不会保存。")
			}
			k.Empty(c, "graph", i18n.T("还没有预览"), desc, nil)
		})
		return
	}
	if d.previewStale() {
		k.Banner(c, "info", i18n.T("设置改过了，预览可能已过时。"), func() {
			if aggButton(c, "", i18n.T("重新生成"), false, false).Clicked() {
				p.previewAggregate()
			}
		})
	}
	if d.previewErr != "" {
		k.Banner(c, "error", d.previewErr, nil)
	}
	for _, w := range d.preview.Warnings {
		k.Banner(c, "warn", w, nil)
	}
	p.aggSourceSummary(c, subs)
	if d.view == aggViewYAML {
		yml := d.preview.YAML
		aggArea(c, "agg-yaml", &yml, i18n.T("生成的 YAML"), "").Lines(16, 400).ReadOnly(true)
		return
	}
	p.aggGraph(c)
}

// aggSourceSummary lists the sources that failed, and the traffic the
// link sources reported.
func (p *Page) aggSourceSummary(c *ui.Context, subs []model.Subscription) {
	t := env.Tokens(c)
	d := &p.agg
	var up, total int64
	for _, r := range d.preview.Sources {
		up += r.Upload + r.Download
		total += r.Total
		if r.Error == "" {
			continue
		}
		desc := i18n.T("来源")
		for _, s := range d.previewOf.Sources {
			if s.ID == r.ID {
				desc = aggSourceDesc(s, subs)
			}
		}
		ui.Row(c.Key("fail-"+r.ID)).Gap(8).Padding(6, 10).Radius(env.Sizes(c).FieldRadius).Background(t.BadSoft).Children(func() {
			env.Text(c, env.TextBodyStrong, desc).SingleLine().Shrink(0)
			env.Text(c, env.TextCaption, r.Error).TextColor(t.BadText).Shrink(1)
		})
	}
	if total > 0 {
		env.Num(c, env.TextCaption, i18n.Tf("订阅流量：已用 %s / %s GB", env.FmtGB(up), env.FmtGB(total))).TextColor(t.Muted)
	}
}

// aggGraph draws the visualisation: totals, a card per proxy group (its
// type, default choice and, opened, its members and rules), and the node list.
func (p *Page) aggGraph(c *ui.Context) {
	t := env.Tokens(c)
	k := p.e.Kit
	d := &p.agg
	pv := d.preview
	visible := 0
	for _, n := range pv.Nodes {
		if !n.Hidden {
			visible++
		}
	}
	radius := env.Sizes(c).FieldRadius
	ui.Row(c).Gap(8).Children(func() {
		stat := func(n int, label string) {
			ui.Column(c).Gap(2).Grow(1).Basis(0).AlignItems(ui.Center).Padding(10, 6).Radius(radius).Background(p.aggRowFill(c)).Children(func() {
				env.Num(c, env.TextDialog, strconv.Itoa(n))
				env.OneLine(c, aggNote(c, label)).TextAlign(ui.Center)
			})
		}
		stat(visible, i18n.T("节点|计数"))
		stat(len(pv.Groups), i18n.T("代理组|计数"))
		stat(pv.RuleSets, i18n.T("规则集"))
	})
	for i := range pv.GroupViews {
		g := &pv.GroupViews[i]
		open := d.groupOpen[g.Name]
		cb := ui.CollapsibleBase(c.Key("gv-"+g.Name), &open)
		cb.Trigger.Gap(8).AlignItems(ui.Center).Padding(10, 12).MinHeight(env.Sizes(c).Control).Radius(radius).Background(p.aggRowFill(c)).Label(g.Name)
		large := env.TextScale(c) > 1
		if large {
			cb.Trigger.Wrap().GapY(2).Justify(ui.SpaceBetween) // what the group is goes under its name
		}
		cb.Trigger.Children(func() {
			head := ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(1).MinWidth(0)
			if !large {
				head.Grow(1)
			}
			head.Children(func() {
				ui.Box(c).TextColor(t.Muted).Shrink(0).Rotate(90 * cb.Progress()).Children(func() { k.Icon(c, "chevron", env.Sizes(c).IconInline) })
				env.OneLine(c, env.Text(c, env.TextBodyStrong, g.Name)).Shrink(1).MinWidth(0).Tooltip(env.Shown(g.Name))
			})
			about := ui.Column(c).Gap(1).AlignItems(ui.End).Shrink(0)
			if large { // both lines under the start of the name
				about.AlignItems(ui.Start).Margin(0, 0, 0, env.Sizes(c).IconInline+8).Shrink(1).MinWidth(0)
			}
			about.Children(func() {
				env.OneLine(c, env.Text(c, env.TextCaption, i18n.Tn(g.Members, "%s · %d 成员", typeLabel(g.Type), g.Members)))
				defText := i18n.Tf("默认：%s", memberLabel(g.Default))
				def := env.NodeName(c, aggNote(c, defText)).MinWidth(0).Tooltip(env.Shown(defText))
				if !large {
					def.MaxWidth(160)
				}
			})
		})
		cb.Panel(func() {
			ui.Column(c).Gap(4).Padding(4, 4, 6, 20).Children(func() {
				p.aggGroupMembers(c, g)
				if len(g.Rules) > 0 {
					env.Text(c, env.TextBodyStrong, i18n.T("规则")).Margin(6, 0, 0, 0)
				}
				for _, r := range g.Rules {
					aggNote(c, r).Font("monospace").SingleLine().Shrink(1).MinWidth(0).Tooltip(r)
				}
			})
		})
		d.groupOpen[g.Name] = open
	}
	ui.Row(c).Gap(6).AlignItems(ui.Center).Margin(6, 0, 0, 2).Children(func() {
		ui.Box(c).TextColor(t.Muted).Children(func() { k.Icon(c, "server", env.Sizes(c).IconInline) })
		env.Text(c, env.TextSection, i18n.T("节点列表"))
	})
	shown := 0
	ui.Column(c).Gap(4).Children(func() {
		for _, n := range pv.Nodes {
			if n.Hidden {
				continue
			}
			if shown == aggGraphNodes {
				aggNote(c, i18n.Tf("还有 %d 个节点未列出", visible-aggGraphNodes))
				break
			}
			shown++
			p.aggRow(c.Key("gn-" + n.Name)).Children(func() {
				if code := aggNodeCountry(n.Name); code != "" && env.HasFlag(code) {
					env.FlagIcon(c, code, 16)
				}
				env.NodeName(c, env.Text(c, env.TextBody, n.Name).SingleLine()).Shrink(1).Grow(1).MinWidth(0).Selectable()
				k.Tag(c, env.ProtoName(strings.ToUpper(n.Type)), "gray")
			})
		}
	})
}

// memberLabel is how the editor shows a group member's name.
func memberLabel(name string) string {
	switch name {
	case "DIRECT":
		return i18n.T("直连")
	case "REJECT":
		return i18n.T("拒绝")
	}
	return name
}

// aggMemberRows is how many members an opened group lists at once, and
// aggMemberSearch from how many on it has a search field.
const (
	aggMemberRows   = 100
	aggMemberSearch = 12
)

// aggGroupMembers lists the members of a group of the preview. A select
// group's members can be made its default; any can be left out.
func (p *Page) aggGroupMembers(c *ui.Context, g *model.AggregateGroupView) {
	t := env.Tokens(c)
	k := p.e.Kit
	d := &p.agg
	editable := d.canEditGroup(g.ID)
	// The types that choose by themselves have no default to set.
	choose := editable && (g.Type == model.AggTypeSelect || g.Type == model.AggTypeRejectFirst || g.Type == model.AggTypeDirectFirst)
	i := d.groupIndex(g.ID)
	ui.Row(c.Key("mhead")).Gap(4).AlignItems(ui.Center).Children(func() {
		env.Text(c, env.TextBodyStrong, i18n.T("成员")).SingleLine()
		env.Num(c, env.TextCaption, strconv.Itoa(g.Members)).TextColor(t.Muted)
		ui.Spacer(c)
		if editable && i >= 0 && env.PhoneUI && p.e.Phone {
			gr := d.spec.Groups[i]
			p.phoneMore(c, g.Name, func(m *ui.Menu) {
				if env.Item(m, i18n.T("编辑分组")).Chosen() {
					d.dlg.openGroup(d.spec, i)
				}
				if env.Item(m, i18n.T("恢复成员")).Disabled(gr.Default == "" && len(gr.Excluded) == 0).Chosen() {
					d.resetMembers(g)
				}
			})
			return
		}
		if editable && i >= 0 {
			if gr := d.spec.Groups[i]; gr.Default != "" || len(gr.Excluded) > 0 {
				if aggButton(c, "", i18n.T("恢复成员"), false, false).Clicked() {
					d.resetMembers(g)
				}
			}
			if p.aggIconButton(c, "edit", i18n.T("编辑分组"), false) {
				d.dlg.openGroup(d.spec, i)
			}
		}
	})
	note := i18n.T("点成员设为默认，点眼睛移出或加回。代理页里已经手动选过的组沿用那次的选择。")
	switch {
	case g.ID == "":
		note = i18n.T("中转组的成员由「中转代理组」里的正则决定，请在高级模式中修改。")
	case !editable:
		note = i18n.T("这个组已经不在当前设置里，请重新生成预览。")
	case !choose:
		note = i18n.T("这类组自动挑选节点；点眼睛移出或加回成员。")
	}
	aggNote(c, note)
	q := ""
	if len(g.List) > aggMemberSearch {
		text := d.memberQ[g.Name]
		aggInput(c, "mq", &text, i18n.T("搜索成员"), i18n.T("搜索成员"))
		d.memberQ[g.Name] = text
		q = strings.ToLower(strings.TrimSpace(text))
	}
	shown := 0
	var def, toggle string
	for _, m := range g.List {
		name := memberLabel(m.Name)
		if q != "" && !strings.Contains(strings.ToLower(m.Name+" "+name+" "+m.Type), q) {
			continue
		}
		if shown == aggMemberRows {
			aggNote(c, i18n.T("还有更多成员未列出，请用搜索查找"))
			break
		}
		shown++
		isDef := !m.Off && m.Name == g.Default
		typ := env.ProtoName(strings.ToUpper(m.Type))
		if m.Kind == model.AggMemberGroup || m.Kind == model.AggMemberRelay {
			typ = typeLabel(m.Type)
		}
		ui.Row(c.Key("m-" + m.Ref)).Gap(4).AlignItems(ui.Center).Radius(env.Sizes(c).FieldRadius).Background(p.aggRowFill(c)).Children(func() {
			inner := func() {
				line := ui.Row(c).Gap(8).AlignItems(ui.Center).Grow(1).Shrink(1).MinWidth(0)
				if m.Off {
					line.TextColor(t.Muted)
				}
				line.Children(func() {
					if choose {
						ring := t.Off
						if isDef {
							ring = t.Accent
						}
						ui.Box(c).Size(12, 12).Radius(env.RadiusFull).Border(1.5, ring).Center().Shrink(0).Children(func() {
							if isDef {
								ui.Box(c).Size(6, 6).Radius(env.RadiusFull).Background(t.Accent)
							}
						})
					}
					if m.Kind == model.AggMemberNode {
						if code := aggNodeCountry(m.Name); code != "" && env.HasFlag(code) {
							env.FlagIcon(c, code, 16)
						}
					}
					env.NodeName(c, env.Text(c, env.TextBody, name).SingleLine()).Shrink(1).Grow(1).MinWidth(0).Tooltip(env.Shown(name))
					if typ != "" {
						kind := "gray"
						if m.Kind != model.AggMemberNode {
							kind = "accent"
						}
						k.Tag(c, typ, kind)
					}
				})
			}
			if choose {
				b := ui.ButtonBase(c.Key("def")).Row().Label(i18n.Tf("设为默认：%s", name)).Role(ui.RoleRadio).Checked(isDef).
					Padding(4, 8).MinHeight(env.Sizes(c).Control).AlignItems(ui.Center).Grow(1).Shrink(1).MinWidth(0).Cursor(ui.CursorPointer)
				if b.Children(inner).Clicked() {
					def = m.Ref
				}
			} else {
				ui.Row(c).Padding(4, 8).MinHeight(env.Sizes(c).Control).AlignItems(ui.Center).Grow(1).Shrink(1).MinWidth(0).Children(inner)
			}
			if editable {
				icon, label := "eye", i18n.Tf("移出 %s", name)
				if m.Off {
					icon, label = "eye-off", i18n.Tf("加回 %s", name)
				}
				if p.aggIconButton(c, icon, label, !m.Off && g.Members <= 1) {
					toggle = m.Ref
				}
			}
		})
	}
	if shown == 0 {
		aggNote(c, i18n.T("没有匹配的成员"))
	}
	if def != "" {
		d.setDefaultMember(g, def)
	}
	if toggle != "" {
		d.toggleMember(g, toggle)
	}
}
