package subs

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/view/env"
)

// The dialogs of the aggregate editor.

// aggLibRows is how many rule sets the rule library lists at once.
const aggLibRows = 60

// aggDialogs is the state of the editor's dialogs.
type aggDialogs struct {
	// A source opened large (展开编辑).
	srcOpen bool
	srcBig  bool // filling the window
	src     int

	// 自动处理: keep / drop patterns, one per line.
	auto    bool
	autoInc string
	autoExc string

	// 批量编辑: the rename rules.
	batch   bool
	renames []model.RenameRule

	// A group being edited (index into the spec's groups, -1 = a new custom one).
	group     bool
	gIdx      int
	gCustom   bool
	gName     string
	gType     string
	gFilter   string
	gRules    []string
	gRuleAdd  string
	gErr      string
	gErrShown string // the gErr drawn last (env.DialogError)
	gOpened   string // the form when the dialog opened (groupForm)

	// 规则库.
	lib       bool
	libQ      string
	libTarget string
	libMsg    string

	// 批量导入 of custom rules.
	bulk     bool
	bulkText string
	bulkMsg  string

	// 保存为模板 and 我的模板.
	saveTpl   bool
	tplName   string
	tplErr    string
	tplSaving bool
	tplFilled string // the name the dialog opened with
	myTpl     bool
}

// open reports whether one of them is over the editor.
func (g *aggDialogs) open() bool {
	return g.srcOpen || g.auto || g.batch || g.group || g.lib || g.bulk || g.saveTpl || g.myTpl
}

func (g *aggDialogs) openAuto(spec model.AggregateSpec) {
	g.auto, g.autoInc, g.autoExc = true, spec.Include, spec.Exclude
}

func (g *aggDialogs) openBatch(spec model.AggregateSpec) {
	g.batch = true
	g.renames = append([]model.RenameRule(nil), spec.Renames...)
	if len(g.renames) == 0 {
		g.renames = []model.RenameRule{{}}
	}
}

func (g *aggDialogs) openLib() { g.lib, g.libQ, g.libMsg = true, "", "" }

func (g *aggDialogs) openBulk() { g.bulk, g.bulkText, g.bulkMsg = true, "", "" }

// openSaveTpl opens 保存为模板 with name filled in.
func (g *aggDialogs) openSaveTpl(name string) {
	g.saveTpl, g.tplName, g.tplFilled, g.tplErr = true, name, name, ""
}

// openGroup opens the group editor on group i of spec, or on a new
// custom group when i < 0.
func (g *aggDialogs) openGroup(spec model.AggregateSpec, i int) {
	g.group, g.gIdx, g.gErr, g.gRuleAdd = true, i, "", ""
	if i < 0 {
		g.gCustom, g.gName, g.gType, g.gFilter, g.gRules = true, "", model.AggTypeSelect, "", nil
		g.gOpened = g.groupForm()
		return
	}
	gr := spec.Groups[i]
	g.gCustom, g.gName, g.gType, g.gFilter = gr.Custom, profile.AggGroupName(gr), profile.AggGroupType(gr), gr.Filter
	g.gRules = append([]string(nil), gr.Rules...)
	g.gOpened = g.groupForm()
}

// groupForm is what the group dialog holds, as text to compare.
func (g *aggDialogs) groupForm() string {
	return fmt.Sprintf("%q %q %q %q %q", g.gName, g.gType, g.gFilter, g.gRules, g.gRuleAdd)
}

// typeNote says what a group of the type typ starts with or picks.
func typeNote(typ string) string {
	switch typ {
	case model.AggTypeURLTest, model.AggTypeFallback, model.AggTypeLoadBalance:
		return i18n.T("在匹配的节点中自动挑选。")
	case model.AggTypeRejectFirst:
		return i18n.T("默认拒绝，可再切换。")
	case model.AggTypeDirectFirst:
		return i18n.T("默认直连，可再切换。")
	}
	return i18n.T("默认跟随节点选择。")
}

func (p *Page) aggDialogs(c *ui.Context, subs []model.Subscription) {
	p.aggSourceDialog(c, subs)
	p.aggAutoDialog(c)
	p.aggBatchDialog(c)
	p.aggGroupDialog(c)
	p.aggLibDialog(c)
	p.aggBulkDialog(c)
	p.aggSaveTplDialog(c)
	p.aggMyTplDialog(c)
}

func (p *Page) aggSourceDialog(c *ui.Context, subs []model.Subscription) {
	d := &p.agg
	g := &d.dlg
	if g.src >= len(d.sources) {
		g.srcOpen = false
	}
	if !g.srcOpen {
		return
	}
	f := &d.sources[g.src]
	// The editor takes the height the window leaves the rest of the dialog.
	text := aggKinds[f.kind] == model.AggSourceYAML || aggKinds[f.kind] == model.AggSourceLinks
	opt := env.DialogOptions{Title: aggKindLabel(f.kind) + " #" + fmt.Sprint(g.src+1), Width: 760}
	if text && !(env.PhoneUI && p.e.Phone) { // on a phone it is as large as it gets
		opt.Expanded = &g.srcBig
	}
	name := func() {
		field(c, i18n.T("显示名称（可选）"), func() {
			aggInput(c, "name", &f.name, i18n.T("显示名称"), aggKindLabel(f.kind))
		})
	}
	prefix := func() {
		field(c, i18n.T("名称前缀"), func() {
			aggInput(c, "prefix", &f.prefix, i18n.T("名称前缀"), i18n.T("可选，例如「机场A · 」"))
		})
	}
	env.Dialog(c, &g.srcOpen, opt, func() {
		col := ui.Column(c.Key(fmt.Sprintf("srcdlg-%d", f.uid))).Gap(10).MinHeight(0).Shrink(1)
		if g.srcBig && text {
			col.Grow(1)
		}
		col.Children(func() {
			if w, _ := c.Size(); w > 0 && w < 640 {
				name()
				prefix()
			} else {
				ui.Row(c).Gap(10).Shrink(0).Children(func() {
					ui.Column(c).Grow(1).Basis(0).Children(name)
					ui.Column(c).Grow(1).Basis(0).Children(prefix)
				})
			}
			p.aggSourceBody(c, f, subChoices(subs, d.id), true)
		})
	}, func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			env.Text(c, env.TextBody, i18n.T("启用这个来源")).AccessHidden(true)
			env.Switch(c.Key("enabled"), env.SwitchRow, env.SwitchOf(f.enabled), i18n.T("启用这个来源"), func() { f.enabled = !f.enabled })
		})
		ui.Spacer(c)
		if env.Button(c, env.Btn{Label: i18n.T("完成")}).Clicked() {
			g.srcOpen = false
		}
	})
}

func (p *Page) aggAutoDialog(c *ui.Context) {
	d := &p.agg
	g := &d.dlg
	save := func() {
		probe := d.spec.Clone()
		probe.Version = model.AggregateSpecVersion
		probe.Include, probe.Exclude = strings.TrimSpace(g.autoInc), strings.TrimSpace(g.autoExc)
		probe.Sources = []model.AggregateSource{{ID: "x", Kind: model.AggSourceLinks, Links: "ss://x"}}
		if err := profile.ValidateAggregateSpec(probe, i18n.Tf); err != nil {
			p.e.Toast(err.Error(), true)
			return
		}
		d.spec.Include, d.spec.Exclude = probe.Include, probe.Exclude
		g.auto = false
	}
	env.Dialog(c, &g.auto, env.DialogOptions{Title: i18n.T("自动处理"), Width: 480,
		Unsaved: g.autoInc != d.spec.Include || g.autoExc != d.spec.Exclude,
		OK:      &env.Btn{Label: i18n.T("保存"), OnClick: save}}, func() {
		aggNote(c, i18n.T("按节点的原始名称筛选，每行一条正则表达式。"))
		field(c, i18n.T("保留正则（留空保留全部）"), func() {
			aggArea(c, ui.TextArea(c.Key("inc"), &g.autoInc).Font("monospace").Lines(3, 8).Placeholder(i18n.T("日本|新加坡")).Label(i18n.T("保留正则")))
		})
		field(c, i18n.T("排除正则"), func() {
			aggArea(c, ui.TextArea(c.Key("exc"), &g.autoExc).Font("monospace").Lines(3, 8).Placeholder(i18n.T("剩余流量|套餐到期|注意事项")).Label(i18n.T("排除正则")))
		})
		if aggButton(c, "", i18n.T("恢复默认排除"), false, false).AlignSelf(ui.Start).Clicked() {
			g.autoExc = profile.DefaultAggregateExclude
		}
	}, nil)
}

func (p *Page) aggBatchDialog(c *ui.Context) {
	d := &p.agg
	g := &d.dlg
	done := func() {
		var out []model.RenameRule
		for i, r := range g.renames {
			if strings.TrimSpace(r.Pattern) == "" && r.Replace == "" {
				continue
			}
			if strings.TrimSpace(r.Pattern) == "" {
				p.e.Toast(i18n.Tf("第 %d 条重命名规则缺少要匹配的内容", i+1), true)
				return
			}
			if _, err := regexp.Compile(r.Pattern); err != nil {
				p.e.Toast(i18n.Tf("第 %d 条重命名规则的正则表达式无效：%v", i+1, err), true)
				return
			}
			out = append(out, r)
		}
		d.spec.Renames = out
		g.batch = false
	}
	var typed []model.RenameRule // without the rows left empty
	for _, r := range g.renames {
		if r != (model.RenameRule{}) {
			typed = append(typed, r)
		}
	}
	env.Dialog(c, &g.batch, env.DialogOptions{Title: i18n.T("批量编辑"), Width: 560,
		Unsaved: !slices.Equal(typed, d.spec.Renames),
		OK:      &env.Btn{Label: i18n.T("完成"), OnClick: done}}, func() {
		aggNote(c, i18n.T("按顺序用正则替换节点名称，可用 $1 引用分组；来源的名称前缀在替换之后才加。"))
		remove := -1
		for i := range g.renames {
			ui.Row(c.Key(fmt.Sprintf("rn-%d", i))).Gap(8).AlignItems(ui.Center).Children(func() {
				aggGrow(c, "pat", 0, func() {
					aggInput(c, "pat", &g.renames[i].Pattern, i18n.T("查找"), `^\[(.+?)\]\s*`).Font("monospace")
				})
				aggNote(c, "→")
				aggGrow(c, "rep", 0, func() { aggInput(c, "rep", &g.renames[i].Replace, i18n.T("替换为"), "$1 ").Font("monospace") })
				if p.aggIconButton(c, "close", i18n.T("删除"), false) {
					remove = i
				}
			})
		}
		if remove >= 0 {
			g.renames = append(g.renames[:remove:remove], g.renames[remove+1:]...)
		}
		if aggButton(c, "plus", i18n.T("添加替换"), len(g.renames) >= profile.AggMaxRenames, false).AlignSelf(ui.Start).Clicked() {
			g.renames = append(g.renames, model.RenameRule{})
		}
		// A preview on the current nodes' names.
		if d.preview != nil && len(d.preview.Nodes) > 0 {
			aggNote(c, i18n.T("预览（基于当前节点名称）")).Margin(4, 0, 0, 0)
			ui.Column(c).Gap(2).Children(func() {
				for i, n := range d.preview.Nodes {
					if i == 6 {
						break
					}
					to := n.Name
					for _, r := range g.renames {
						if re, err := regexp.Compile(r.Pattern); err == nil && r.Pattern != "" {
							to = re.ReplaceAllString(to, r.Replace)
						}
					}
					ui.Row(c).Gap(6).Children(func() {
						aggNote(c, n.Name).SingleLine().Shrink(1)
						aggNote(c, "→")
						env.Text(c, env.TextCaption, strings.Join(strings.Fields(to), " ")).SingleLine().Shrink(1)
					})
				}
			})
		}
	}, nil)
}

func (p *Page) aggGroupDialog(c *ui.Context) {
	d := &p.agg
	g := &d.dlg
	types := profile.AggregateTypes()
	var typeLabels []string
	for _, ty := range types {
		typeLabels = append(typeLabels, typeLabel(ty))
	}
	title := i18n.T("编辑分组")
	if g.gIdx < 0 {
		title = i18n.T("添加自定义分组")
	}
	env.Dialog(c, &g.group, env.DialogOptions{Title: title, Width: 480, Unsaved: g.groupForm() != g.gOpened,
		OK: &env.Btn{Label: i18n.T("保存"), OnClick: func() { g.gErr = p.saveGroup() }}}, func() {
		field(c, i18n.T("名称"), func() {
			aggInput(c, "gname", &g.gName, i18n.T("分组名称"), "💼 "+i18n.T("工作")).AutoFocus()
		})
		field(c, i18n.T("类型"), func() {
			lbl := typeLabel(g.gType)
			if env.Select(c.Key("gtype"), i18n.T("类型"), &lbl, typeLabels).AlignSelf(ui.Start).Changed() {
				g.gType = types[max(indexOf(typeLabels, lbl), 0)]
				c.Invalidate()
			}
		})
		aggNote(c, typeNote(g.gType))
		if g.gCustom {
			field(c, i18n.T("节点筛选（正则，可选）"), func() {
				aggInput(c, "gfilter", &g.gFilter, i18n.T("节点筛选"), i18n.T("香港|HK")).Font("monospace")
			})
			field(c, i18n.T("规则集"), func() {
				ui.Row(c).Gap(4).Wrap().Children(func() {
					remove := -1
					for i, r := range g.gRules {
						ui.Row(c.Key("gr-"+r)).Gap(2).AlignItems(ui.Center).Padding(1, 2, 1, 8).Radius(env.RadiusFull).Background(env.Tokens(c).AccentSoft).Children(func() {
							env.Text(c, env.TextCaption, r).Font("monospace")
							if p.aggIconButton(c, "close", i18n.T("移除"), false) {
								remove = i
							}
						})
					}
					if remove >= 0 {
						g.gRules = append(g.gRules[:remove:remove], g.gRules[remove+1:]...)
					}
				})
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					var in ui.Element
					aggGrow(c, "gadd", 0, func() {
						in = aggInput(c, "gadd", &g.gRuleAdd, i18n.T("添加规则集"), "geosite:netflix / geoip:us").Font("monospace")
					})
					b := env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Icon: "plus", Label: i18n.T("添加")})
					if in.Submitted() || b.Clicked() {
						ref := strings.ToLower(strings.TrimSpace(g.gRuleAdd))
						if ref != "" && !strings.Contains(ref, ":") {
							ref = "geosite:" + ref
						}
						if ref != "" && indexOf(g.gRules, ref) < 0 {
							g.gRules = append(g.gRules, ref)
						}
						g.gRuleAdd = ""
					}
				})
			})
		}
		env.DialogError(c, g.gErr, &g.gErrShown)
	}, nil)
}

// saveGroup applies the group dialog; it returns what is wrong instead.
func (p *Page) saveGroup() string {
	d := &p.agg
	g := &d.dlg
	name := strings.TrimSpace(g.gName)
	if name == "" {
		return i18n.T("请填写名称。")
	}
	groups := append([]model.AggregateGroup(nil), d.spec.Groups...)
	var gr model.AggregateGroup
	if g.gIdx < 0 {
		gr = model.AggregateGroup{ID: fmt.Sprintf("c-%d", d.nextUID), Custom: true}
		d.nextUID++
	} else {
		gr = groups[g.gIdx]
		if profile.AggGroupType(gr) != g.gType {
			gr.Default = "" // the new type has its own
		}
	}
	if gr.Custom {
		gr.Name, gr.Type, gr.Filter, gr.Rules = name, g.gType, strings.TrimSpace(g.gFilter), append([]string(nil), g.gRules...)
	} else {
		m := profile.AggModule(gr.ID)
		gr.Name, gr.Type = name, g.gType
		if name == m.Name() {
			gr.Name = ""
		}
		if g.gType == m.Type {
			gr.Type = ""
		}
	}
	if g.gIdx < 0 {
		groups = append(groups, gr)
	} else {
		groups[g.gIdx] = gr
	}
	probe := d.spec.Clone()
	probe.Version = model.AggregateSpecVersion
	probe.Groups = groups
	probe.Sources = []model.AggregateSource{{ID: "x", Kind: model.AggSourceLinks, Links: "ss://x"}}
	if err := profile.ValidateAggregateSpec(probe, i18n.Tf); err != nil {
		return err.Error()
	}
	d.spec.Groups = groups
	d.spec.Template = ""
	g.group = false
	return ""
}

func (p *Page) aggLibDialog(c *ui.Context) {
	k := p.e.Kit
	d := &p.agg
	g := &d.dlg
	labels, ids := d.targetChoices()
	if g.libTarget == "" || indexOf(labels, g.libTarget) < 0 {
		g.libTarget = labels[0]
	}
	env.Dialog(c, &g.lib, env.DialogOptions{Title: i18n.T("规则库"), Width: 560}, func() {
		t := env.Tokens(c)
		aggNote(c, i18n.T("点规则集，添加到所选代理组。"))
		bar, listH := ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0), float32(360)
		if env.PhoneUI && p.e.Phone { // the choice under the search, the list what the screen leaves
			bar.Wrap()
			listH = min(listH, env.DialogMaxHeight(c, 330))
		}
		bar.Children(func() {
			ph, label := i18n.T("搜索：netflix、google、steam、telegram…"), i18n.T("搜索规则集")
			if env.PhoneUI && p.e.Phone {
				p.phoneSearch(c, "libq", &g.libQ, label, label) // the examples do not fit
			} else {
				env.SearchBox(c.Key("libq"), &g.libQ, ph).Label(label).Grow(1).Background(t.Track).NoShadow().AutoFocus()
			}
			env.Select(c.Key("libt"), i18n.T("目标代理组"), &g.libTarget, labels)
		})
		if g.libMsg != "" {
			env.Text(c, env.TextCaption, g.libMsg).TextColor(t.OkText).Role(ui.RoleStatus)
		}
		have := map[string]bool{}
		for _, r := range d.spec.Rules {
			have[profile.AggregateRuleKey(r.Type, r.Value)] = true
		}
		ui.Scroll(c.Key("libscroll")).MaxHeight(listH).MinHeight(0).Shrink(1).Children(func() {
			ui.Column(c).Gap(4).Padding(0, 6, 0, 0).Children(func() {
				sets := profile.SearchRuleSets(g.libQ, aggLibRows)
				if len(sets) == 0 {
					aggNote(c, i18n.T("没有匹配的规则集")).Padding(10, 0)
				}
				for _, s := range sets {
					added := have[s.Ref]
					b := ui.ButtonBase(c.Key("lib-"+s.Ref)).Row().Label(s.Ref).FillWidth().Gap(8).AlignItems(ui.Center).Padding(6, 10).
						MinHeight(env.Sizes(c).Control).Radius(env.Sizes(c).FieldRadius).Background(t.Track).Disabled(added).Cursor(ui.CursorPointer)
					b.Children(func() {
						kind := "GeoSite"
						if s.IP {
							kind = "GeoIP"
						}
						env.Text(c, env.TextMini, kind).TextColor(t.AccentText).Width(48).Shrink(0)
						env.Text(c, env.TextBody, s.Name).Font("monospace").SingleLine().Grow(1).Shrink(1).MinWidth(0)
						if added {
							aggNote(c, i18n.T("已添加"))
						} else {
							k.Icon(c, "plus", env.Sizes(c).IconInline)
						}
					})
					if b.Clicked() {
						typ := model.AggRuleGeoSite
						if s.IP {
							typ = model.AggRuleGeoIP
						}
						r := model.AggregateRule{Type: typ, Value: s.Name, Target: ids[indexOf(labels, g.libTarget)]}
						if msg := d.addRule(r); msg != "" {
							g.libMsg = msg
						} else {
							g.libMsg = i18n.Tf("已添加 %s → %s", s.Ref, g.libTarget)
						}
					}
				}
			})
		})
	}, func() {
		if env.Button(c, env.Btn{Label: i18n.T("完成")}).Clicked() {
			g.lib = false
		}
	})
}

func (p *Page) aggBulkDialog(c *ui.Context) {
	d := &p.agg
	g := &d.dlg
	labels, ids := d.targetChoices()
	imp := func() {
		added := 0
		var bad []string
		for i, line := range strings.Split(g.bulkText, "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			parts := strings.Split(line, ",")
			if len(parts) < 2 {
				bad = append(bad, fmt.Sprint(i+1))
				continue
			}
			r := model.AggregateRule{Type: strings.ToUpper(strings.TrimSpace(parts[0])), Value: strings.TrimSpace(parts[1]), Target: profile.AggModSelect}
			for _, extra := range parts[2:] {
				x := strings.TrimSpace(extra)
				switch {
				case x == "no-resolve":
					r.NoResolve = true
				case indexOf(labels, x) >= 0:
					r.Target = ids[indexOf(labels, x)]
				case x != "":
					for _, gr := range d.spec.Groups {
						if profile.AggGroupName(gr) == x {
							r.Target = gr.ID
						}
					}
				}
			}
			if msg := d.addRule(r); msg != "" {
				bad = append(bad, fmt.Sprint(i+1))
				continue
			}
			added++
		}
		if len(bad) > 0 {
			g.bulkMsg = i18n.Tf("已导入 %d 条；第 %s 行无法导入（格式不对、重复或目标不存在）。", added, strings.Join(bad, i18n.T("、")))
			return
		}
		g.bulk = false
		p.e.Toast(i18n.Tf("已导入 %d 条规则", added), false)
	}
	env.Dialog(c, &g.bulk, env.DialogOptions{Title: i18n.T("批量导入规则"), Width: 520, Unsaved: strings.TrimSpace(g.bulkText) != "",
		OK: &env.Btn{Label: i18n.T("导入"), OnClick: imp}}, func() {
		aggNote(c, i18n.T("每行一条：类型,值[,目标代理组]。目标可写代理组名称、DIRECT 或 REJECT，省略时用节点选择。"))
		aggArea(c, ui.TextArea(c.Key("bulk"), &g.bulkText).Font("monospace").Lines(8, 18).
			Placeholder(i18n.T("DOMAIN-SUFFIX,example.com\nDOMAIN-KEYWORD,openai,🤖 AI 服务\nIP-CIDR,10.0.0.0/8,DIRECT\nGEOSITE,netflix")).Label(i18n.T("规则")))
		if g.bulkMsg != "" {
			env.Text(c, env.TextCaption, g.bulkMsg).TextColor(env.Tokens(c).BadText).Role(ui.RoleAlert)
		}
	}, nil)
}

func (p *Page) aggSaveTplDialog(c *ui.Context) {
	d := &p.agg
	g := &d.dlg
	save := func() {
		if g.tplSaving {
			return
		}
		spec := d.fullSpec()
		g.tplSaving, g.tplErr = true, ""
		session := d.session
		var saved model.AggregateTemplate
		name := g.tplName
		p.e.FlushUndo() // a template deleted just now still counts toward the most there can be
		p.e.Then(func() (err error) {
			saved, err = p.e.API.SaveAggregateTemplate(model.AggregateTemplate{Name: name, Spec: spec})
			return err
		}, func(err error) {
			if p.agg.session != session {
				return
			}
			p.agg.dlg.tplSaving = false
			if err != nil {
				p.agg.dlg.tplErr = err.Error()
				return
			}
			p.agg.dlg.saveTpl = false
			p.agg.spec.Template = "my:" + saved.ID
			p.agg.templates = append(p.agg.templates, saved)
			p.e.Toast(i18n.Tf("已保存模板「%s」", saved.Name), false)
		})
	}
	env.Dialog(c, &g.saveTpl, env.DialogOptions{Title: i18n.T("保存为模板"), Width: 420, Unsaved: g.tplName != g.tplFilled,
		OK: &env.Btn{Label: i18n.T("保存"), Busy: g.tplSaving, OnClick: save}}, func() {
		aggNote(c, i18n.T("不含来源。之后在快捷模式的「我的模板」里套用。"))
		field(c, i18n.T("模板名称"), func() {
			aggInput(c, "tplname", &g.tplName, i18n.T("模板名称"), "").AutoFocus().ReadOnly(g.tplSaving)
		})
		if g.tplErr != "" {
			env.Text(c, env.TextCaption, g.tplErr).TextColor(env.Tokens(c).BadText).Role(ui.RoleAlert)
		}
	}, nil)
}

func (p *Page) aggMyTplDialog(c *ui.Context) {
	d := &p.agg
	g := &d.dlg
	env.Dialog(c, &g.myTpl, env.DialogOptions{Title: i18n.T("我的模板"), Width: 480}, func() {
		aggNote(c, i18n.T("套用模板会替换代理组、规则、节点处理与基础配置，来源保持不变。"))
		if d.tplErr != "" {
			env.Text(c, env.TextCaption, d.tplErr).TextColor(env.Tokens(c).BadText)
		}
		list := p.myTemplates()
		if len(list) == 0 {
			note := i18n.T("还没有模板。在编辑器底部点「保存为模板」即可保存当前设置。")
			if env.PhoneUI && p.e.Phone {
				note = i18n.T("还没有模板。在编辑页右上角的「更多」里选「保存为模板」即可保存当前设置。")
			}
			aggNote(c, note).Padding(12, 0)
		}
		ui.Scroll(c.Key("tpls")).MinHeight(0).Shrink(1).Children(func() {
			ui.Column(c).Gap(8).Shrink(0).Children(func() {
				for _, tp := range list {
					groups := len(profile.UpgradeAggregateSpec(tp.Spec).Groups)
					aggBoxed(c.Key("mt-" + tp.ID)).Children(func() {
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
								env.Text(c, env.TextBodyStrong, tp.Name).SingleLine()
								aggNote(c, i18n.Tf("%d 代理组 · %d 条自定义规则 · %s", groups, len(tp.Spec.Rules), tp.Created.Format("2006-01-02")))
							})
							if aggButton(c, "", i18n.T("套用"), false, false).Clicked() {
								d.applyMyTemplate(tp)
								g.myTpl = false
							}
							if p.aggIconButton(c, "trash", i18n.T("删除模板"), false) {
								p.deleteTemplate(tp)
							}
						})
					})
				}
			})
		})
	}, func() {
		if env.Button(c, env.Btn{Label: i18n.T("关闭")}).Clicked() {
			g.myTpl = false
		}
	})
}
