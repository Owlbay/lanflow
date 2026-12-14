package stats

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/procicon"
)

// phoneRows is the most rows the phone's list draws: it is not virtual,
// and the search finds the rest.
const phoneRows = 200

// phoneChartH is the chart's height on a phone.
const phoneChartH = 184

// phoneView is the page on a phone (env.Env.Phone): one column that
// scrolls, the totals three a line, the chart, the dimensions in a strip
// that scrolls sideways, and the buckets as two-line rows in place of the
// table.
func (p *Page) phoneView(c *ui.Context, t *ui.Theme, st model.TrafficStats, subtitle string, hasData bool) {
	e := p.e
	material := env.Material()
	ui.Column(c).Fill().Children(func() {
		if !material {
			e.Kit.Header(c, i18n.T("统计"), subtitle, func() { p.tools(c, hasData) })
		}
		padTop := float32(0)
		if material {
			padTop = 4
		}
		ui.Scroll(c.Key("phone")).Grow(1).Padding(padTop, 16, 16, 16).Gap(12).Children(func() {
			if material {
				p.phoneMaterialTools(c, t, subtitle, hasData)
			}
			p.cards(c, t, st)
			if !hasData {
				e.Kit.Empty(c, "stats", i18n.T("暂无统计数据"), i18n.T("内核运行时，经过澜流的流量会按设备、域名、进程等在这里汇总。"), nil)
				return
			}
			ch := float32(phoneChartH)
			if p.selectedBar >= 0 {
				ch += 34
			}
			ui.Column(c).Height(ch).Shrink(0).Children(func() { p.chart(c, t, st) })
			p.phoneList(c, t, st)
		})
	})
}

func (p *Page) phoneMaterialTools(c *ui.Context, t *ui.Theme, subtitle string, hasData bool) {
	e := p.e
	if subtitle != "" {
		ui.Text(c, subtitle).FontSize(12).TextColor(t.TextMuted).Padding(0, 4).FontFeatures("tnum")
	}
	if env.Segmented(c, "stats-range", &p.rng, i18n.Options(rangeLabels...)...).Label(i18n.T("时间范围")).Changed() {
		p.selectedBar = -1
	}
	ui.Row(c).FillWidth().Gap(8).Children(func() {
		exp := ui.ButtonBase(c.Key("phone-stats-export")).Grow(1).Basis(0).MinWidth(0).MinHeight(40).PaddingX(14).Radius(12).Center().
			Label(i18n.T("导出")).Disabled(!hasData).Background(t.Surface).
			Border(1, t.Border.Alpha(env.MaterialCardBorderAlpha(t.Dark))).Cursor(ui.CursorPointer)
		if exp.Pressed() && hasData {
			exp.Background(t.SurfaceHover)
		}
		exp.Children(func() {
			tx := ui.Text(c, i18n.T("导出")).FontSize(13).FontWeight(600).SingleLine()
			if !hasData {
				tx.TextColor(t.TextMuted)
			}
		})
		exp.PopoverMenuButton(func(m *ui.Menu) {
			if m.Item(i18n.T("导出 CSV…")).Disabled(!hasData).Chosen() {
				p.exportStats("csv")
			}
			if m.Item(i18n.T("导出 JSON…")).Disabled(!hasData).Chosen() {
				p.exportStats("json")
			}
		}, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd, Open: &p.exportMenuOpen})

		rst := ui.ButtonBase(c.Key("phone-stats-reset")).Grow(1).Basis(0).MinWidth(0).MinHeight(40).PaddingX(14).Radius(12).Center().
			Label(i18n.T("重置统计")).Background(t.Surface).
			Border(1, t.Border.Alpha(env.MaterialCardBorderAlpha(t.Dark))).Cursor(ui.CursorPointer)
		if rst.Pressed() {
			rst.Background(t.SurfaceHover)
		}
		rst.Children(func() {
			ui.Text(c, i18n.T("重置统计")).FontSize(13).FontWeight(600).TextColor(t.Danger).SingleLine()
		})
		if rst.Clicked() {
			e.Confirm(i18n.T("重置统计？"), i18n.T("将删除所有已记录的流量统计，且无法恢复。"), i18n.T("重置"), true, func() {
				p.selectedBar = -1
				e.Run(e.API.ResetTrafficStats, i18n.T("统计已重置"))
			})
		}
	})
}

// phoneList is the dimension switch, the search and the rows on a phone.
func (p *Page) phoneList(c *ui.Context, t *ui.Theme, st model.TrafficStats) {
	e := p.e
	material := env.Material()
	// The cut-off last dimension shows that the strip scrolls; a bar
	// would cover the segments.
	env.HorizontalWheel(ui.ScrollHorizontal(c.Key("dims")).Shrink(0).Scrollbars(false), &p.dimsScroll).Children(func() {
		ui.Segmented(c.Key("dim"), &p.dim, i18n.Options(dimLabels...)...).Label(i18n.T("统计维度")).Shrink(0)
	})
	ui.Row(c).Gap(10).AlignItems(ui.Center).Shrink(0).Children(func() {
		if material {
			env.SearchBar(c, "search", &p.query, i18n.T("搜索"), i18n.T("搜索统计")).Bind(&p.search)
		} else {
			ui.SearchField(c.Key("search"), &p.query).Placeholder(i18n.T("搜索")).Label(i18n.T("搜索统计")).Grow(1).Bind(&p.search)
		}
		if dims[p.dim] == model.StatsDomain {
			ui.Checkbox(c, &p.hosts, i18n.T("完整主机名")).Shrink(0)
		}
	})
	rows := p.rows(st)
	q := strings.TrimSpace(p.query)
	if len(rows) == 0 {
		if q != "" {
			e.Kit.Empty(c, "search", i18n.Tf("没有匹配“%s”的项目", q), "", nil)
		} else {
			e.Kit.Empty(c, "stats", i18n.T("此范围内暂无数据"), "", nil)
		}
		return
	}
	more := len(rows) - phoneRows
	if more > 0 {
		rows = rows[:phoneRows]
	}
	pal := buildRoutePalette(st, p.activeDim(), t, p.metric == metricRequests)
	listCol := ui.Column(c).Shrink(0).Radius(10).Background(t.Surface).Border(1, t.Border).Clip().Dividers(1, t.Border).Label(i18n.T("统计"))
	if material {
		listCol.Radius(16).Border(1, t.Border.Alpha(env.MaterialCardBorderAlpha(t.Dark))).Dividers(0.5, env.MaterialDividerColor(t))
	}
	listCol.Children(func() {
		for _, r := range rows {
			p.phoneRow(c, t, &pal, r, q)
		}
	})
	if more > 0 {
		ui.Text(c, i18n.Tn(more, "另有 %d 项未列出，搜索可以找到", more)).FontSize(11).TextColor(t.TextMuted).Padding(0, 4)
	}
}

// phoneRow is one bucket on a phone: the name and its total on the first
// line, the detail and the upload and download under them, and a segmented
// share bar below.
func (p *Page) phoneRow(c *ui.Context, t *ui.Theme, pal *routePalette, r row, q string) {
	withIcon := dims[p.dim] == model.StatsProcess && r.Key != "" && r.Key != model.StatsOtherKey
	row := ui.Row(c.Key(r.Key)).Gap(10).MinHeight(env.TouchSize).Padding(8, 14).AlignItems(ui.Center)
	row.ContextMenu(func(m *ui.Menu) {
		p.rowMenu(c, m, r)
	})
	row.Children(func() {
		if withIcon {
			p.icons.Draw(c, t, r.Detail, procicon.Size)
		}
		ui.Column(c).Gap(2).Grow(1).Basis(0).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Baseline).Children(func() {
				env.Highlight(c, r.name, q, t.Text).FontSize(13).SingleLine().Shrink(1).MinWidth(0)
				ui.Spacer(c)
				primary := env.FmtBytes(r.Total())
				if p.metric == metricRequests {
					primary = i18n.Tn(int(r.Requests), "%d 次请求", r.Requests)
				}
				ui.Text(c, primary).FontSize(13).FontWeight(600).FontFeatures("tnum").SingleLine().Shrink(0)
			})
			ui.Row(c).Gap(8).AlignItems(ui.Baseline).Children(func() {
				if r.detail != "" && r.detail != r.name {
					env.Highlight(c, r.detail, q, t.TextMuted).FontSize(11).SingleLine().Shrink(1).MinWidth(0)
				}
				ui.Spacer(c)
				secondary := "↑ " + env.FmtBytes(r.Upload) + "  ↓ " + env.FmtBytes(r.Download)
				if p.metric == metricRequests {
					secondary = env.FmtBytes(r.Total())
				}
				ui.Text(c, secondary).FontSize(11).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine().Shrink(0)
			})
			if r.share > 0 {
				share := float32(r.share)
				byReq := p.metric == metricRequests
				rowTotal := r.Total()
				valOf := func(rt model.StatsRouteTraffic) int64 { return rt.Upload + rt.Download }
				if byReq {
					rowTotal = r.Requests
					valOf = func(rt model.StatsRouteTraffic) int64 { return rt.Requests }
				}
				segs := pal.segments(r.Routes, rowTotal, valOf, t)
				ui.Box(c).Height(4).FillWidth().Draw(func(pt *ui.Painter, b ui.Rect) {
					pt.Fill(b, t.Border, 2)
					fillRect := ui.Rect{X: b.X, Y: b.Y, W: min(b.W, max(2, b.W*share)), H: b.H}
					if len(segs) > 0 && rowTotal > 0 {
						pt.Clip(fillRect, 2, func() {
							drawHorizontalSegments(pt, fillRect, segs, rowTotal)
						})
					} else {
						pt.Fill(fillRect, t.Accent, 2)
					}
				})
			}
		})
	})
}
