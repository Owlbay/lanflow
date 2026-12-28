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
	auto       bool
	autoInc    string
	autoExc    string
	autoIncErr string
	autoExcErr string

	// 批量编辑: the rename rules.
	batch      bool
	renames    []model.RenameRule
	renameIDs  []int          // tell them apart while others go (renameID)
	renameSeq  int            // the last of the ids given
	renameErrs map[int]string // what is wrong with them, by id

	// A group being edited (index into the spec's groups, -1 = a new custom one).
	group    bool
	gIdx     int
	gCustom  bool
	gName    string
	gType    string
	gFilter  string
	gRules   []string
	gRuleAdd string
	gErr     string
	gErrOf   string // the form gErr is about (groupForm)
	gOpened  string // the form when the dialog opened

	// 规则库.
	lib       bool
	libQ      string
	libTarget string
	libErr    string // why the last rule set pressed was not added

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
	g.auto, g.autoInc, g.autoExc, g.autoIncErr, g.autoExcErr = true, spec.Include, spec.Exclude, "", ""
}

func (g *aggDialogs) openBatch(spec model.AggregateSpec) {
	g.batch, g.renameIDs, g.renameErrs = true, nil, nil
	g.renames = append([]model.RenameRule(nil), spec.Renames...)
	if len(g.renames) == 0 {
		g.renames = []model.RenameRule{{}}
	}
}

// renameID is the id of rename rule i: its row and what is wrong with it stay
// its own when one before it goes.
func (g *aggDialogs) renameID(i int) int {
	for len(g.renameIDs) <= i {
		g.renameSeq++
		g.renameIDs = append(g.renameIDs, g.renameSeq)
	}
	return g.renameIDs[i]
}

// removeRename takes away rename rule i.
func (g *aggDialogs) removeRename(i int) {
	delete(g.renameErrs, g.renameID(i))
	g.renames = slices.Delete(slices.Clone(g.renames), i, i+1)
	g.renameIDs = slices.Delete(g.renameIDs, i, i+1)
}

func (g *aggDialogs) openLib() { g.lib, g.libQ, g.libErr = true, "", "" }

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
	g.gCustom, g.gName, g.gType, g.gFilter = gr.Custom, profile.AggGroupName(gr, spec.Lang), profile.AggGroupType(gr), gr.Filter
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

// aggSourceDialog is the large editor of a source (展开编辑). What is changed
// in it is in the form at once.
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
	kind := aggKindLabel(f.kind)
	text := aggKinds[f.kind] == model.AggSourceYAML || aggKinds[f.kind] == model.AggSourceLinks
	o := env.DialogOptions{Title: kind + " #" + fmt.Sprint(g.src+1)}
	if text {
		o.Width, o.Expanded = env.DialogWideWidth, &g.srcBig
	}
	area := func(key string, value *string, note float32, placeholder string) {
		// What the dialog's other parts take.
		reserve := float32(200)
		if env.FormOf(c) != env.FormDesktop {
			reserve = 245
		}
		in := aggArea(c, key, value, kind, placeholder).Height(env.DialogMaxHeight(c, reserve+note))
		if env.FormOf(c) != env.FormPhone { // there it would bring the keyboard over the rest
			in.AutoFocus()
		}
	}
	env.Dialog(c, &g.srcOpen, o, func() {
		env.DialogFields(c.Key(fmt.Sprintf("srcdlg-%d", f.uid)), 12, func() {
			env.RowGroup(c, func() { env.RowSwitch(c, i18n.T("启用这个来源"), "", &f.enabled) })
			env.RowGroup(c.Key("names"), func() {
				env.RowInput(c, &f.name, env.RowInputOptions{Label: i18n.T("显示名称（可选）"), Placeholder: kind})
				env.RowInput(c, &f.prefix, env.RowInputOptions{Label: i18n.T("名称前缀"), Placeholder: i18n.T("可选，例如「机场A · 」")})
			})
			switch aggKinds[f.kind] {
			case model.AggSourceURL:
				env.RowGroup(c.Key("url"), func() { aggURLRow(c, f) })
			case model.AggSourceYAML:
				area("yaml", &f.yaml, 0, aggYAMLExample())
			case model.AggSourceLinks:
				area("links", &f.links, 30, aggLinksExample)
				aggNote(c, aggLinksNote())
			case model.AggSourceSub:
				choices := subChoices(subs, d.id)
				env.RowGroup(c.Key("sub"), func() { aggSubRow(c, f, choices) }, env.RowGroupOptions{Note: aggSubRowNote(f, choices)})
			}
		})
	}, nil)
}

// aggURLRow is the row of the link a source downloads.
func aggURLRow(c *ui.Context, f *aggSrcForm) {
	env.AddressKeys(env.RowInput(c, &f.url, env.RowInputOptions{Label: i18n.T("订阅链接"), Placeholder: "https://example.com/sub?token=xxx"}))
}

// aggSubRow is the row of the subscription a source reads from.
func aggSubRow(c *ui.Context, f *aggSrcForm, choices []subChoice) {
	o := env.RowChoiceOptions{Label: i18n.T("订阅"), Empty: i18n.T("请选择"), Disabled: len(choices) == 0}
	if at := f.subIndex(choices); at >= 0 {
		o.Value = choices[at].label
	} else if f.sub != "" {
		o.Err = aggSubGone()
	}
	items := make([]env.PickItem, len(choices))
	for i, s := range choices {
		items[i] = env.PickItem{Value: s.id, Label: s.label}
	}
	o.Pick = &env.PickOptions{Title: i18n.T("订阅"), Items: items, Value: &f.sub}
	if env.RowChoice(c, o).Changed() {
		f.subAuto = false
	}
}

// aggSubRowNote is what there is to know of the choice in aggSubRow.
func aggSubRowNote(f *aggSrcForm, choices []subChoice) string {
	switch {
	case len(choices) == 0:
		return i18n.T("还没有其他订阅可选。")
	case f.subIndex(choices) < 0:
		return ""
	}
	return aggSubNote()
}

// aggPatternErr is what is wrong with the patterns 自动处理 keeps or drops
// nodes by.
func aggPatternErr(include, exclude string) string {
	probe := profile.DefaultAggregateSpec()
	probe.Include, probe.Exclude = include, exclude
	probe.Sources = []model.AggregateSource{{ID: "x", Kind: model.AggSourceLinks, Links: "ss://x"}}
	if err := profile.ValidateAggregateSpec(probe, i18n.Tf); err != nil {
		return err.Error()
	}
	return ""
}

func (p *Page) aggAutoDialog(c *ui.Context) {
	d := &p.agg
	g := &d.dlg
	save := func() {
		inc, exc := strings.TrimSpace(g.autoInc), strings.TrimSpace(g.autoExc)
		g.autoIncErr, g.autoExcErr = aggPatternErr(inc, ""), aggPatternErr("", exc)
		if g.autoIncErr != "" || g.autoExcErr != "" {
			return
		}
		d.spec.Include, d.spec.Exclude = inc, exc
		g.auto = false
	}
	env.Dialog(c, &g.auto, env.DialogOptions{Title: i18n.T("自动处理"),
		Unsaved: g.autoInc != d.spec.Include || g.autoExc != d.spec.Exclude,
		OK:      &env.Btn{Label: i18n.T("保存"), OnClick: save}}, func() {
		env.RowGroup(c, func() {
			env.RowInput(c, &g.autoInc, env.RowInputOptions{Label: i18n.T("保留正则"), Lines: 3, Err: g.autoIncErr,
				Placeholder: i18n.T("留空保留全部")}).Font("monospace")
			env.RowInput(c, &g.autoExc, env.RowInputOptions{Label: i18n.T("排除正则"), Lines: 3, Err: g.autoExcErr,
				Placeholder: i18n.T("剩余流量|套餐到期|注意事项")}).Font("monospace")
			env.RowAction(c, env.Btn{Label: i18n.T("恢复默认排除"), OnClick: func() { g.autoExc = profile.DefaultAggregateExclude }})
		}, env.RowGroupOptions{Note: i18n.T("按节点的原始名称筛选，每行一条正则表达式。")})
	}, nil)
}

func (p *Page) aggBatchDialog(c *ui.Context) {
	d := &p.agg
	g := &d.dlg
	apply := func() {
		g.renameErrs = map[int]string{}
		var out []model.RenameRule
		for i, r := range g.renames {
			if r == (model.RenameRule{}) {
				continue
			}
			if blank(r.Pattern) {
				g.renameErrs[g.renameID(i)] = i18n.T("请填写要查找的内容。")
			} else if _, err := regexp.Compile(r.Pattern); err != nil {
				g.renameErrs[g.renameID(i)] = i18n.Tf("正则表达式无效：%v", err)
			}
			out = append(out, r)
		}
		if len(g.renameErrs) > 0 {
			return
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
	env.Dialog(c, &g.batch, env.DialogOptions{Title: i18n.T("批量编辑"),
		Unsaved: !slices.Equal(typed, d.spec.Renames),
		OK:      &env.Btn{Label: i18n.T("应用"), OnClick: apply}}, func() {
		aggNote(c, i18n.T("按顺序用正则替换节点名称，可用 $1 引用分组。"))
		remove, focused := -1, false
		for i := range g.renames {
			id := g.renameID(i)
			row := env.RowGroup(c.Key(fmt.Sprintf("rn-%d", id)), func() {
				env.RowInput(c, &g.renames[i].Pattern, env.RowInputOptions{Label: i18n.T("查找"), Placeholder: `^\[(.+?)\]\s*`, Err: g.renameErrs[id],
					Button: &env.Btn{Label: i18n.T("删除"), OnClick: func() { remove = i }}}).Font("monospace")
				env.RowInput(c, &g.renames[i].Replace, env.RowInputOptions{Label: i18n.T("替换为"), Placeholder: "$1 "}).Font("monospace")
			})
			if remove == i {
				focused = row.FocusWithin()
			}
		}
		if remove >= 0 {
			g.removeRename(remove)
		}
		env.RowGroup(c.Key("rn-add"), func() {
			add := env.RowAction(c, env.Btn{Icon: "plus", Label: i18n.T("添加替换"), Disabled: len(g.renames) >= profile.AggMaxRenames,
				OnClick: func() { g.renames = append(g.renames, model.RenameRule{}) }})
			if focused { // else the dialog gives it to its first field, to be typed in
				add.Focus(ui.FocusOptions{PreventScroll: true})
			}
		})
		// A preview on the current nodes' names.
		if d.preview != nil && len(d.preview.Nodes) > 0 {
			ui.Column(c.Key("rn-preview")).Gap(4).Children(func() {
				aggNote(c, i18n.T("预览（基于当前节点名称）"))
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
						env.NodeName(c, aggNote(c, n.Name).SingleLine()).Shrink(1)
						aggNote(c, "→")
						env.NodeName(c, env.Text(c, env.TextCaption, strings.Join(strings.Fields(to), " ")).SingleLine()).Shrink(1)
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
	labels := make([]string, len(types))
	for i, ty := range types {
		labels[i] = typeLabel(ty)
	}
	title := i18n.T("编辑分组")
	if g.gIdx < 0 {
		title = i18n.T("添加自定义分组")
	}
	form := g.groupForm()
	if form != g.gErrOf {
		g.gErr = ""
	}
	save := func() { g.gErr, g.gErrOf = p.saveGroup(), g.groupForm() }
	submits := func(in ui.Element) {
		if in.Submitted() && !blank(g.gName) {
			env.ShowErrors(c)
			save()
		}
	}
	env.Dialog(c, &g.group, env.DialogOptions{Title: title, Unsaved: form != g.gOpened, Err: g.gErr,
		OK: &env.Btn{Label: i18n.T("保存"), Disabled: blank(g.gName), OnClick: save}}, func() {
		env.RowGroup(c, func() {
			submits(env.RowInput(c, &g.gName, env.RowInputOptions{Label: i18n.T("名称"), Placeholder: "💼 " + i18n.T("工作")}))
			env.RowChoice(c, env.RowChoiceOptions{Label: i18n.T("类型"), Value: typeLabel(g.gType), Options: labels,
				OnPick: func(i int) { g.gType = types[i] }})
		}, env.RowGroupOptions{Note: typeNote(g.gType)})
		if !g.gCustom {
			return
		}
		env.RowGroup(c.Key("filter"), func() {
			submits(env.RowInput(c, &g.gFilter, env.RowInputOptions{Label: i18n.T("节点筛选（正则，可选）"), Placeholder: i18n.T("香港|HK")}).Font("monospace"))
		})
		env.RowGroup(c.Key("rules"), func() {
			in := env.RowInput(c, &g.gRuleAdd, env.RowInputOptions{Label: i18n.T("添加规则集"), Placeholder: "geosite:netflix / geoip:us",
				Button: &env.Btn{Label: i18n.T("添加"), OnClick: g.addRuleSet}}).Font("monospace")
			if in.Submitted() {
				g.addRuleSet()
			}
			remove := -1
			for i, r := range g.gRules {
				env.RowOf(c, r).Children(func() {
					env.Text(c, env.TextBody, r).Font("monospace").Grow(1).Shrink(1).MinWidth(0)
					if p.aggIconButton(c, "close", i18n.Tf("移除 %s", r), false) {
						remove = i
					}
				})
			}
			if remove >= 0 {
				g.gRules = slices.Delete(slices.Clone(g.gRules), remove, remove+1)
			}
		})
	}, nil)
}

// addRuleSet adds the rule set typed to the group's.
func (g *aggDialogs) addRuleSet() {
	ref := strings.ToLower(strings.TrimSpace(g.gRuleAdd))
	if ref != "" && !strings.Contains(ref, ":") {
		ref = "geosite:" + ref
	}
	if ref != "" && indexOf(g.gRules, ref) < 0 {
		g.gRules = append(g.gRules, ref)
	}
	g.gRuleAdd = ""
}

// saveGroup applies the group dialog; it returns what is wrong instead.
func (p *Page) saveGroup() string {
	d := &p.agg
	g := &d.dlg
	name := strings.TrimSpace(g.gName)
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
		if name == m.Name(d.spec.Lang) {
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

// aggLibDialog is 规则库: the group rules go to, and under it the rule sets, a
// press on which adds a rule at once.
func (p *Page) aggLibDialog(c *ui.Context) {
	d := &p.agg
	g := &d.dlg
	labels, ids := d.targetChoices()
	if g.libTarget == "" || indexOf(labels, g.libTarget) < 0 {
		g.libTarget = labels[0]
	}
	env.Dialog(c, &g.lib, env.DialogOptions{Title: i18n.T("规则库")}, func() {
		label := i18n.T("搜索规则集")
		if env.FormOf(c) == env.FormPhone {
			p.phoneSearch(c, "libq", &g.libQ, label, label) // the examples do not fit
		} else {
			env.SearchBox(c.Key("libq"), &g.libQ, i18n.T("搜索：netflix、google、steam、telegram…")).Label(label).
				AlignSelf(ui.Stretch).Shrink(0).Background(env.Groove(c)).NoShadow().AutoFocus()
		}
		if g.libErr != "" {
			env.ErrorText(c, g.libErr)
		}
		have := map[string]bool{}
		for _, r := range d.spec.Rules {
			have[profile.AggregateRuleKey(r.Type, r.Value)] = true
		}
		// As high whatever is searched for: the field stays where it is.
		ui.Column(c.Key("sets")).Height(min(420, env.DialogMaxHeight(c, 100))).MinHeight(0).Shrink(1).Children(func() {
			env.DialogFields(c, 12, func() {
				sets := profile.SearchRuleSets(g.libQ, aggLibRows)
				env.RowGroup(c, func() {
					pickRow(c, i18n.T("目标代理组"), &g.libTarget, labels)
					for _, s := range sets {
						if !p.aggRuleSetRow(c, s, have[s.Ref]) {
							continue
						}
						r := model.AggregateRule{Type: model.AggRuleGeoSite, Value: s.Name, Target: ids[indexOf(labels, g.libTarget)]}
						if s.IP {
							r.Type = model.AggRuleGeoIP
						}
						if g.libErr = d.addRule(r); g.libErr == "" {
							c.Announce(i18n.Tf("已添加 %s → %s", s.Ref, g.libTarget))
						}
						c.Invalidate() // the rows are drawn already
					}
				})
				if len(sets) == 0 {
					aggNote(c, i18n.T("没有匹配的规则集")).TextAlign(ui.Center).Padding(10, 0)
				}
			})
		})
	}, nil)
}

// aggRuleSetRow is the row of a rule set of 规则库, and reports a press.
func (p *Page) aggRuleSetRow(c *ui.Context, s profile.AggregateRuleSet, added bool) bool {
	k := env.Tokens(c)
	kind := "GeoSite"
	if s.IP {
		kind = "GeoIP"
	}
	row := tapRow(c, s.Ref).Disabled(added)
	row.Children(func() {
		ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			env.Text(c, env.TextBody, s.Name).Font("monospace")
			aggNote(c, kind)
		})
		if added {
			aggNote(c, i18n.T("已添加")).Shrink(0)
			return
		}
		ui.Box(c).TextColor(k.AccentText).Shrink(0).Children(func() { p.e.Kit.Icon(c, "plus", env.Sizes(c).IconInline) })
	})
	return row.Clicked()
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
						if groupLabel(gr) == x { // as the modules are listed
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
		p.e.SayElsewhere(i18n.Tf("已导入 %d 条规则", added), env.Aggregate)()
	}
	env.Dialog(c, &g.bulk, env.DialogOptions{Title: i18n.T("批量导入规则"), Unsaved: !blank(g.bulkText), Err: g.bulkMsg,
		OK: &env.Btn{Label: i18n.T("导入"), Disabled: blank(g.bulkText), OnClick: imp}}, func() {
		aggNote(c, i18n.T("每行一条：类型,值[,目标代理组]。目标可写代理组名称、DIRECT 或 REJECT，省略时用节点选择。"))
		aggArea(c, "bulk", &g.bulkText, i18n.T("规则"),
			i18n.T("DOMAIN-SUFFIX,example.com\nDOMAIN-KEYWORD,openai,🤖 AI 服务\nIP-CIDR,10.0.0.0/8,DIRECT\nGEOSITE,netflix")).Lines(8, 18)
	}, nil)
}

func (p *Page) aggSaveTplDialog(c *ui.Context) {
	d := &p.agg
	g := &d.dlg
	save := func() {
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
			p.e.SayElsewhere(i18n.Tf("已保存模板「%s」", saved.Name), env.Aggregate)()
		})
	}
	env.Dialog(c, &g.saveTpl, env.DialogOptions{Title: i18n.T("保存为模板"), Unsaved: g.tplName != g.tplFilled, Enter: true, Err: g.tplErr,
		OK: &env.Btn{Label: i18n.T("保存"), Busy: g.tplSaving, Disabled: blank(g.tplName), OnClick: save}}, func() {
		env.RowGroup(c, func() { env.RowInput(c, &g.tplName, env.RowInputOptions{Label: i18n.T("模板名称")}) },
			env.RowGroupOptions{Note: i18n.T("不含来源。之后在快捷模式的「我的模板」里套用。")})
	}, nil)
}

func (p *Page) aggMyTplDialog(c *ui.Context) {
	d := &p.agg
	g := &d.dlg
	env.Dialog(c, &g.myTpl, env.DialogOptions{Title: i18n.T("我的模板")}, func() {
		env.DialogFields(c, 12, func() {
			if d.tplErr != "" {
				env.ErrorText(c, d.tplErr)
			}
			list := p.myTemplates()
			if len(list) == 0 {
				note := i18n.T("还没有模板。在编辑器底部点「保存为模板」即可保存当前设置。")
				if env.FormOf(c) == env.FormPhone {
					note = i18n.T("还没有模板。在编辑页右上角的「更多」里选「保存为模板」即可保存当前设置。")
				}
				aggNote(c, note)
				return
			}
			env.RowGroup(c, func() {
				for _, tp := range list {
					groups := len(profile.UpgradeAggregateSpec(tp.Spec).Groups)
					env.RowOf(c, "mt-"+tp.ID).Children(func() {
						ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
							env.Text(c, env.TextBody, tp.Name)
							aggNote(c, i18n.Tf("%d 代理组 · %d 条自定义规则 · %s", groups, len(tp.Spec.Rules), tp.Created.Format("2006-01-02")))
						})
						if aggButton(c, "", i18n.T("套用"), false, false).Shrink(0).Clicked() {
							d.applyMyTemplate(tp)
							g.myTpl = false
						}
						if p.aggIconButton(c, "trash", i18n.T("删除模板"), false) {
							p.deleteTemplate(tp)
						}
					})
				}
			}, env.RowGroupOptions{Note: i18n.T("套用模板会替换代理组、规则、节点处理与基础配置，来源保持不变。")})
		})
	}, nil)
}
