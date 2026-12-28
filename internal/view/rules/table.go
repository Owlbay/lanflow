package rules

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/colwidth"
	"lanflow/internal/view/env"
	"lanflow/internal/view/rules/ruleform"
)

// The rows of the page, their menu, and the desktop's tables of them.

// row is a rule as the page lists it, a custom one or the subscription's.
type row struct {
	typ, payload, policy string           // as shown: 域名后缀, example.com, 节点选择
	target               string           // the policy's own name
	rule                 model.Rule       // the core's; zero while it has none for a custom rule
	custom               model.CustomRule // zero for the subscription's
	marked               bool             // the test dialog led here
}

func (p *Page) customRow(r model.CustomRule, hits map[string]model.Rule) row {
	return row{typ: typeName(r.Type), payload: r.Payload, policy: env.TargetName(r.Target), target: r.Target,
		rule: hits[r.ID], custom: r, marked: p.isCustomHighlighted(r.ID)}
}

func (p *Page) subRow(r model.Rule) row {
	return row{typ: typeName(r.Type), payload: r.Payload, policy: env.TargetName(r.Proxy), target: r.Proxy,
		rule: r, marked: p.isSubRuleHighlighted(r.Index)}
}

// name is what a row is called: a rule without a payload, as MATCH, by its
// type.
func (r row) name() string { return cmp.Or(r.payload, r.typ) }

// tip is a row's payload in full, with its place in the core's list and how
// much a set of rules holds.
func (r row) tip() string {
	s := r.name()
	if r.rule.Size > 0 {
		s += " · " + i18n.Tn(r.rule.Size, "%s 条", env.FmtInt(int64(r.rule.Size)))
	}
	if r.rule.Type != "" {
		s = fmt.Sprintf("#%d · %s", r.rule.Index+1, s)
	}
	return s
}

// typeName is a rule's type in the language shown where it has a name, else
// as the config spells it, whichever way the core or the config wrote it.
func typeName(t string) string {
	t = env.RuleTypeLabel(t)
	if t == "RULE-SET" {
		return i18n.T("规则集|类型")
	}
	return cmp.Or(env.RuleTypeName(t), t)
}

// widestType is the widest name of a type (typeName) in the language shown.
func widestType(c *ui.Context, size float32) (name string) {
	var widest float32
	for _, t := range append([]string{"RULE-SET"}, ruleform.Types...) {
		if w := colwidth.Text(c, "", size, 0, typeName(t)); w > widest {
			name, widest = typeName(t), w
		}
	}
	return name
}

// rowMenu is a row's, from its ⋯ as from a secondary click or a long press.
func (p *Page) rowMenu(m *ui.Menu, r row) {
	if r.custom.ID == "" {
		label := i18n.T("停用")
		if r.rule.Disabled {
			label = i18n.T("恢复")
		}
		if env.Item(m, label).Chosen() {
			p.setDisabled(r.rule, !r.rule.Disabled)
		}
		return
	}
	first, last := customRuleBounds(r.custom, p.loadCustomRules())
	if env.Item(m, i18n.T("编辑…")).Chosen() {
		p.form.Open(r.custom)
	}
	// The AI assistant and the command line can disable a custom rule; the
	// page itself does not.
	if r.rule.Disabled && env.Item(m, i18n.T("恢复")).Chosen() {
		p.setDisabled(r.rule, false)
	}
	if env.Item(m, i18n.T("上移")).Disabled(first).Chosen() {
		p.move(r.custom.ID, -1)
	}
	if env.Item(m, i18n.T("下移")).Disabled(last).Chosen() {
		p.move(r.custom.ID, +1)
	}
	if env.DeleteItem(m, i18n.T("删除")).Chosen() {
		p.deleteRule(r.custom)
	}
}

// customRuleBounds reports whether rule is the first or last entry in all
// (accurate even when the list is filtered).
func customRuleBounds(rule model.CustomRule, all []model.CustomRule) (first, last bool) {
	if len(all) == 0 {
		return true, true
	}
	return all[0].ID == rule.ID, all[len(all)-1].ID == rule.ID
}

// ruleKey is the env.Undo key of a custom rule being deleted.
func ruleKey(id string) string { return "rule:" + id }

// deleteRule deletes a custom rule, with a way back: the core loads the
// config without it only once that is over.
func (p *Page) deleteRule(r model.CustomRule) {
	api, id := p.e.API, r.ID
	p.e.Undoable(env.Undo{
		Key:    ruleKey(id),
		Title:  i18n.Tf("已删除「%s」", r.Payload),
		Commit: func() error { return api.DeleteCustomRule(id) },
	})
}

// move moves a custom rule by delta places among those shown, which the
// rules deleted are not: they go first.
func (p *Page) move(id string, delta int) {
	api := p.e.API
	p.e.FlushUndo()
	p.e.Try(i18n.T("规则没有移动"), func() error { return api.MoveCustomRule(id, delta) }, nil)
}

// setDisabled disables r in the core, or restores it. The core knows a rule
// by its place, which the deletions committed first may change.
func (p *Page) setDisabled(r model.Rule, disabled bool) {
	api := p.e.API
	p.e.FlushUndo()
	failed := i18n.T("规则没有恢复")
	if disabled {
		failed = i18n.T("规则没有停用")
	}
	p.e.Try(failed, func() error {
		rules, err := readRules(api)
		if err != nil {
			return err
		}
		index, ok := findRule(rules, r)
		if !ok {
			return env.Explained(i18n.T("规则已变化，请重试。"))
		}
		return api.SetRuleDisabled(index, disabled)
	}, nil)
}

// readRules returns the core's rules. A running core has some: an empty list
// is a read that failed.
func readRules(api app.API) ([]model.Rule, error) {
	rules := api.Rules()
	if len(rules) == 0 {
		return nil, env.Explained(i18n.T("没有读到规则，请重试。"))
	}
	return rules, nil
}

// findRule returns the index of r in rules, the nearest to where it was if
// there are several alike.
func findRule(rules []model.Rule, r model.Rule) (index int, ok bool) {
	best := 0
	for i := range rules {
		x := &rules[i]
		if x.Type != r.Type || x.Payload != r.Payload || x.Proxy != r.Proxy || x.CustomID != r.CustomID {
			continue
		}
		if d := max(x.Index-r.Index, r.Index-x.Index); !ok || d < best {
			index, best, ok = x.Index, d, true
		}
	}
	return index, ok
}

// tableHead is the height of a table's header, and tableHeadTouch where
// fingers sort by it.
const (
	tableHead      = 42
	tableHeadTouch = 48
)

// cellPad is what a column's text keeps from its edges: the table's own,
// 2.5 units of a spacing that is an 8th of the header (ruleTable).
func cellPad(head float32) float32 { return head / 8 * 2.5 }

func headHeight(c *ui.Context) float32 {
	if env.FormOf(c) != env.FormDesktop {
		return tableHeadTouch
	}
	return tableHead
}

// columnShares are what the columns take of a wide table; 内容 has the rest.
var columnShares = map[string]float32{"type": 0.15, "policy": 0.2, "hits": 0.09, "at": 0.13}

// hiddenColumns are the columns a narrow table leaves out, in this order.
var hiddenColumns = []string{"at", "type"}

// colsKey is what the columns were fitted for.
type colsKey struct {
	lang, font string
	size, room float32
	head       float32
	control    float32
}

// tableColumns returns the columns there is room for.
func (p *Page) tableColumns(c *ui.Context, room float32) []ui.TableColumn {
	t := c.Theme()
	// Measured at the size the cells are drawn at, which is not always the
	// theme's.
	size, _ := env.TextStyle(c, env.TextBody)
	control := env.Sizes(c).Control
	k := colsKey{i18n.Lang(), t.Font, size, room, headHeight(c), control}
	if p.cols != nil && p.colsKey == k {
		return p.cols
	}
	saved := *t
	t.FontSize, t.Spacing = size, k.head/8
	defer func() { *t = saved }()
	cols := env.I18nColumns(columns)
	for i := range cols {
		col := &cols[i]
		if col.ID == "menu" {
			col.Width = control + cellPad(k.head)
			continue
		}
		col.MinWidth *= size / 13
		col.Width *= size / 13
	}
	cols = colwidth.Figures(c, colwidth.Fit(c, cols), map[string]string{
		"type": widestType(c, size),
		"hits": env.FmtInt(888888), "at": env.FmtDate(time.Date(2028, 11, 28, 0, 0, 0, 0, time.Local))})
	var need float32
	for _, col := range cols {
		need += max(col.Width, col.MinWidth)
	}
	for _, id := range hiddenColumns {
		if need <= room {
			break
		}
		i := slices.IndexFunc(cols, func(col ui.TableColumn) bool { return col.ID == id })
		need -= cols[i].Width
		cols = slices.Delete(cols, i, i+1)
	}
	wide := slices.Clone(cols)
	need = 0
	for i := range wide {
		wide[i].Width = max(wide[i].Width, room*columnShares[wide[i].ID])
		need += max(wide[i].Width, wide[i].MinWidth)
	}
	if need <= room {
		cols = wide
	}
	p.cols, p.colsKey = cols, k
	return cols
}

// ruleTable is a table of n rules in a card as high as they need.
func (p *Page) ruleTable(c *ui.Context, key string, list *ui.ListState, n int, label string, at func(i int) row) ui.Element {
	k, s := env.Tokens(c), env.Sizes(c)
	head := headHeight(c)
	w, _ := c.Size()
	cols := p.tableColumns(c, w-env.NavWidth(c)-2*s.PagePad)
	if list.Sort == nil { // the custom rules stay in the order the user gave them
		cols = slices.Clone(cols)
		for i := range cols {
			cols[i].Sortable = false
		}
	}
	list.RowHeight = s.TableRow * env.TextScale(c)
	list.SelectionColor, list.SelectionTextColor = k.Track, k.Text
	list.Label = func(i int) string { r := at(i); return r.typ + " " + r.payload }
	env.TableHead(c, list, func(cell ui.Element, col int) {
		if cols[col].ID == "hits" {
			cell.Tooltip(i18n.T("命中次数自上次加载配置起统计"))
		}
	})
	// A table's header is 8 units of the theme's spacing high.
	th := *c.Theme()
	th.Spacing, th.Border = head/8, env.Edge(c)
	card := env.Card(c.Key(key))
	card.Height(head + 1 + float32(n)*list.RowHeight).Shrink(1).MinHeight(0).Clip()
	card.Children(func() {
		ui.Themed(c, &th).Background(ui.Transparent).Grow(1).Basis(0).MinHeight(0).Children(func() {
			ui.Table(c.Key("table"), list, cols, n, func(row, col int) {
				p.cell(c, at(row), cols, col, row > 0, list.Selected != nil && *list.Selected == row)
			}).Grow(1).FillHeight().Label(label)
		})
	})
	return card
}

// cell draws the cell of cols[col]; line is whether a row is above, chosen
// whether this one is the row chosen.
func (p *Page) cell(c *ui.Context, r row, cols []ui.TableColumn, col int, line, chosen bool) {
	k := env.Tokens(c)
	q := strings.TrimSpace(p.query)
	pad := cellPad(headHeight(c))
	// All of the cell, its padding too, for the row's menu.
	box := ui.Row(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).AlignItems(ui.Center).Gap(8).Padding(0, pad)
	if cols[col].Align == ui.End {
		box.Justify(ui.End)
	}
	if r.marked {
		box.Background(k.AccentSoft)
	}
	env.ContextMenu(c, box, func(m *ui.Menu) { p.rowMenu(m, r) })
	if line {
		box.DrawOver(func(p *ui.Painter, r ui.Rect) { p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: 1}, k.Hair, 0) })
	}
	if chosen {
		env.ChosenCell(c, box, 0, col == 0, col == len(cols)-1)
	}
	// What the core passes over is in the muted color, not faded.
	ink := ruleInk(k, r)
	box.Children(func() {
		switch cols[col].ID {
		case "payload":
			highlight(c, env.TextBodyStrong, r.name(), q, ink).SingleLine().Shrink(1).MinWidth(0).Tooltip(env.Shown(r.tip()))
			if r.rule.Disabled {
				env.Tag(c, i18n.T("已临时停用"), "orange").Shrink(0)
			}
		case "type":
			highlight(c, env.TextBody, r.typ, q, k.Muted).SingleLine().Shrink(1).MinWidth(0).Tooltip(r.typ)
		case "policy":
			ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(1).MinWidth(0).Children(func() { p.policy(c, r, q) })
		case "hits":
			n := env.Num(c, env.TextBody, env.FmtInt(r.rule.HitCount)).SingleLine().TextColor(ink)
			if r.rule.HitCount == 0 {
				n.TextColor(k.Muted)
			}
		case "at":
			at := "—"
			if r.rule.HitCount > 0 {
				at = env.FmtAgo(r.rule.HitAt)
			}
			env.Num(c, env.TextBody, at).TextColor(k.Muted).SingleLine()
		case "menu":
			box.Padding(0, pad/2)
			p.moreButton(c, r)
		}
	})
}

// ruleInk is the color of a rule's main texts: muted for one the core passes
// over, which under increased contrast is the text's own.
func ruleInk(k *env.TokenSet, r row) ui.Color {
	if r.rule.Disabled {
		return k.Muted
	}
	return k.Text
}

// policy is where a rule sends what it matches: a dot in the color of the
// route it takes now, and the policy's name.
func (p *Page) policy(c *ui.Context, r row, q string) {
	k := env.Tokens(c)
	ui.Box(c).Size(8, 8).Shrink(0).Radius(env.RadiusFull).Background(p.routeColor(c, r.target)).AccessHidden(true)
	level := env.TextBodyStrong
	if env.FormOf(c) == env.FormPhone {
		level = env.TextSegment // the content is what stands out there
	}
	env.NodeName(c, highlight(c, level, r.policy, q, ruleInk(k, r)).SingleLine()).Shrink(1).MinWidth(0).Tooltip(env.Shown(r.policy))
}

// moreButton is the ⋯ of a row.
func (p *Page) moreButton(c *ui.Context, r row) {
	b := env.Button(c.Key("more"), env.Btn{Kind: env.Plain, Icon: "more", IconOnly: true, Label: i18n.Tf("更多 %s", r.name())}).Shrink(0)
	if env.FormOf(c) == env.FormDesktop {
		b.Tooltip(i18n.T("更多"))
	}
	env.Menu(c, b, func(m *ui.Menu) { p.rowMenu(m, r) }, env.MenuOptions{End: true})
}

// highlight is env.Highlight at a text level.
func highlight(c *ui.Context, level env.TextLevel, text, q string, color ui.Color) ui.Element {
	size, weight := env.TextStyle(c, level)
	return env.Highlight(c, text, q, color).FontSize(size).FontWeight(weight)
}

// routes is the color of each policy, that of the node it leads to now, as
// on every page that shows a route.
type routes struct {
	stale *env.Stale
	ok    bool
	to    map[string]string // a group's member in use
	exits []model.ExitRoute
	color map[string]ui.Color
	look  *env.TokenSet // what color was made of
}

func (p *Page) routeColor(c *ui.Context, policy string) ui.Color {
	t, k, r := c.Theme(), env.Tokens(c), &p.routes
	if r.stale == nil || r.stale.Take() {
		r.ok = false
	}
	if !r.ok {
		groups := p.e.API.Proxies().Groups
		r.to = make(map[string]string, len(groups))
		for _, g := range groups {
			r.to[g.Name] = g.Now
		}
		r.exits, r.color = p.e.API.ExitRoutes(), nil
		r.ok = true
	}
	if r.color == nil || r.look != k {
		nodes := make([]string, 0, len(r.to))
		for g := range r.to {
			nodes = append(nodes, r.node(g))
		}
		slices.Sort(nodes) // the same colors every time
		r.color, r.look = env.RouteColorsFor(t, r.exits, nodes...), k
	}
	key, _, _ := env.CanonicalRoute(r.node(policy))
	if col, ok := r.color[key]; ok {
		return col
	}
	return env.RouteOther(t)
}

// node follows the groups from policy to the node in use; it is the last
// group where that is not known.
func (r *routes) node(policy string) string {
	for range len(r.to) {
		next := r.to[policy]
		if next == "" {
			break
		}
		policy = next
	}
	return policy
}
