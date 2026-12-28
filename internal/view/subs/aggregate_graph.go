package subs

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/view/env"
)

// The picture under the list of 聚合订阅: how one of them is made, from its
// sources over what is done to their nodes to its proxy groups.

// aggFlowRows is how many boxes a column of the picture has at most.
const aggFlowRows = 6

// aggFlowWide is the least room for the three columns side by side; less has
// them one under another.
const aggFlowWide = 480

type aggBox struct{ title, sub string }

type aggColumn struct {
	title string
	dot   ui.Color
	boxes []aggBox
	more  string
}

// aggSourceName is a source's name, or else what it is.
func aggSourceName(src model.AggregateSource, subs []model.Subscription) string {
	if src.Name != "" {
		return src.Name
	}
	return aggSourceDesc(src, subs)
}

// aggSteps are what is done to the nodes on their way, none of them empty.
func aggSteps(spec model.AggregateSpec) []aggBox {
	var steps []aggBox
	include, exclude := strings.TrimSpace(spec.Include), strings.TrimSpace(spec.Exclude)
	var filter []string
	if include == "" && exclude == strings.TrimSpace(profile.DefaultAggregateExclude) && len(spec.Hidden) == 0 {
		filter = []string{i18n.T("去掉流量和到期信息")}
	} else {
		if include != "" {
			filter = append(filter, i18n.T("保留正则"))
		}
		if exclude != "" {
			filter = append(filter, i18n.T("排除正则"))
		}
		if n := len(spec.Hidden); n > 0 {
			filter = append(filter, i18n.Tf("隐藏 %d 个节点", n))
		}
	}
	add := func(title string, parts []string) {
		if len(parts) > 0 {
			steps = append(steps, aggBox{title, strings.Join(parts, " · ")})
		}
	}
	add(i18n.T("筛选"), filter)
	var rename []string
	if n := len(spec.Renames); n > 0 {
		rename = append(rename, i18n.Tf("%d 条替换规则", n))
	}
	for _, src := range spec.Sources {
		if !src.Disabled && src.Prefix != "" {
			rename = append(rename, i18n.T("加前缀"))
			break
		}
	}
	add(i18n.T("改名"), rename)
	if n := len(spec.Relays); n > 0 {
		add(i18n.T("中转"), []string{i18n.Tf("%d 个中转组", n)})
	}
	if len(spec.NodeOrder) > 0 {
		add(i18n.T("排序"), []string{i18n.T("手动调整过")})
	}
	return steps
}

// note is the second line of a group's box.
func (g aggGroupSum) note() string {
	switch g.typ {
	case model.AggTypeURLTest:
		return i18n.T("延迟最低")
	case model.AggTypeFallback, model.AggTypeLoadBalance:
		return typeLabel(g.typ)
	}
	if g.nodes == 0 {
		return ""
	}
	return i18n.Tf("%d 个节点", g.nodes)
}

// aggColumns are the columns of the picture of sm, the empty ones left out.
func aggColumns(c *ui.Context, sm aggSummary, subs []model.Subscription) []aggColumn {
	k := env.Tokens(c)
	sources := aggColumn{title: i18n.T("来源|聚合"), dot: k.Main}
	for _, src := range sm.spec.Sources {
		if src.Disabled {
			continue
		}
		b := aggBox{title: aggSourceName(src, subs)}
		for i, kind := range aggKinds {
			if kind == src.Kind && aggKindLabel(i) != b.title {
				b.sub = aggKindLabel(i)
			}
		}
		sources.boxes = append(sources.boxes, b)
	}
	steps := aggColumn{title: i18n.T("处理|聚合"), dot: k.Direct, boxes: aggSteps(sm.spec)}
	groups := aggColumn{title: i18n.T("代理组"), dot: k.Up}
	for _, g := range sm.groups {
		groups.boxes = append(groups.boxes, aggBox{g.name, g.note()})
	}
	var out []aggColumn
	for _, col := range []aggColumn{sources, steps, groups} {
		if n := len(col.boxes); n > aggFlowRows {
			col.boxes, col.more = col.boxes[:aggFlowRows], i18n.Tf("还有 %d 个", n-aggFlowRows)
		}
		if len(col.boxes) > 0 {
			out = append(out, col)
		}
	}
	return out
}

// aggFlow draws the picture of s under its name, with the way to the proxy
// page while s is in use.
func (p *Page) aggFlow(c *ui.Context, s model.Subscription, subs []model.Subscription) {
	sm, ok := p.aggSum[s.ID]
	if !ok {
		return
	}
	sizes := env.Sizes(c)
	ui.Row(c.Key("flow-head")).FillWidth().Gap(12).MinHeight(sizes.Control).AlignItems(ui.Center).Children(func() {
		env.Text(c, env.TextSection, s.Name).Role(ui.RoleHeading).SingleLine().Grow(1).Shrink(1).MinWidth(0).Padding(0, 4)
		if s.Current {
			env.Button(c, env.Btn{Kind: env.Secondary, Label: i18n.T("去代理页"), OnClick: func() { p.e.Navigate(env.Proxies, "") }}).Shrink(0)
		}
	})
	card := env.Card(c.Key("flow")).FillWidth().Shrink(0).Padding(sizes.CardPad)
	room := card.Bounds().W // of the last frame
	if room == 0 {
		window, _ := c.Size()
		room = window - env.NavWidth(c) - 2*sizes.PagePad
		c.Invalidate()
	}
	wide := !p.e.Phone && room >= aggFlowWide && env.TextScale(c) < 1.5
	cols := aggColumns(c, sm, subs)
	card.Children(func() {
		box := ui.Column(c).FillWidth().Gap(8)
		if wide {
			box = ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Stretch)
		}
		box.Children(func() {
			for i, col := range cols {
				if i > 0 {
					p.aggArrow(c.Key("arrow-"+col.title), wide)
				}
				p.aggFlowColumn(c.Key("col-"+col.title), col, wide)
			}
		})
	})
}

// aggArrow leads from one column of the picture to the next.
func (p *Page) aggArrow(c *ui.Context, wide bool) {
	turn := float32(0)
	if !wide {
		turn = 90
	}
	ui.Row(c).Center().Shrink(0).TextColor(env.Tokens(c).Muted).AccessHidden(true).Children(func() {
		ui.Icon(c, env.Icon("chevron")).Size(env.Sizes(c).Icon, env.Sizes(c).Icon).Rotate(turn)
	})
}

func (p *Page) aggFlowColumn(c *ui.Context, col aggColumn, wide bool) {
	k, s := env.Tokens(c), env.Sizes(c)
	box := ui.Column(c).Gap(8).MinWidth(0)
	if wide {
		box.Grow(1).Basis(0)
	} else {
		box.FillWidth()
	}
	box.Children(func() {
		env.Text(c, env.TextCaption, col.title).TextColor(k.Muted).Padding(0, 4)
		for i, b := range col.boxes {
			ui.Row(c.Key(i)).FillWidth().Gap(10).Padding(8, 12).Radius(s.FieldRadius).Background(k.Track).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(8, 8).Radius(env.RadiusFull).Background(col.dot).Shrink(0).AccessHidden(true)
				ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
					env.OneLine(c, env.Text(c, env.TextBodyStrong, b.title)).Tooltip(env.Shown(b.title))
					if b.sub != "" {
						env.Text(c, env.TextCaption, b.sub).MaxLines(2).TextColor(k.Muted).Tooltip(env.Shown(b.sub))
					}
				})
			})
		}
		if col.more != "" {
			env.Text(c, env.TextCaption, col.more).TextColor(k.Muted).Padding(0, 4)
		}
	})
}
