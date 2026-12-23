// Package stats is the 统计 page: the traffic accounted per device, domain,
// process, rule, proxy, destination country and inbound (API.TrafficStats)
// over today, this week, this month or everything, with a bar chart over
// time and a sortable table.
package stats

import (
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/geo"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/colwidth"
	"lanflow/internal/view/env"
	"lanflow/internal/view/procicon"
	"lanflow/internal/view/rules/ruleform"
)

const (
	metricTraffic  = 0
	metricRequests = 1
)

type statsRowCache struct {
	ok     bool
	gen    uint64
	rng    int
	dim    int
	hosts  bool
	metric int
	query  string
	sort   ui.SortOrder
	lang   string
	lan    string
	rows   []row
}

// Page holds page-local UI state.
type Page struct {
	e *env.Env

	rng            int  // index in rangeKeys
	dim            int  // index in dims
	hosts          bool // the 域名 dimension lists full hosts instead of registrable domains
	metric         int  // 0 = traffic bytes, 1 = requests
	lastMetric     int
	exportMenuOpen bool
	selectedBar    int // clicked bar index in st.Series, -1 = none
	selectedBarRng int // range index selectedBar belongs to

	query      string
	search     ui.Handle
	sort       ui.SortOrder
	list       ui.ListState
	selected   int
	form       ruleform.Form
	icons      *procicon.Cache // application icons of the 进程 dimension
	dimsScroll ui.ScrollState

	// chartH is the height of the chart's pane, which the user drags
	// (the divider between the chart and the table), remembered in the
	// UI state.
	chartH float32

	// data caches TrafficStats and filtered/sorted table rows across 60 fps
	// hover/scroll frames until TopicStats/TopicStatus fires or controls change.
	data    *env.Stale
	stCache struct {
		ok  bool
		rng int
		gen uint64
		st  model.TrafficStats
	}
	rowCache statsRowCache
	cols     colwidth.FittedCols
}

// defaultChartH is the chart pane's height before the user drags it: the
// card with the route legend and a ~104 DIP plot.
const defaultChartH = 170

var rangeKeys = []string{model.StatsToday, model.StatsWeek, model.StatsMonth, model.StatsAll}

// rangeLabels name the ranges (i18n keys).
var rangeLabels = []string{"今天", "本周", "本月", "全部"}

var dims = []model.StatsDimension{model.StatsDevice, model.StatsDomain, model.StatsProcess, model.StatsRule, model.StatsProxy, model.StatsCountry, model.StatsInbound}

// dimLabels name the dimensions (i18n keys), in the order of dims.
var dimLabels = []string{"设备", "域名", "进程", "规则", "代理|统计", "地区", "入站"}

// columns of the table (titles are i18n keys).
var columns = []ui.TableColumn{
	{Title: "名称", ID: "name", MinWidth: 160, Sortable: true},
	{Title: "请求数", ID: "req", Width: 76, Align: ui.End, Sortable: true},
	{Title: "上传", ID: "up", Width: 86, Align: ui.End, Sortable: true},
	{Title: "下载", ID: "down", Width: 86, Align: ui.End, Sortable: true},
	{Title: "总计", ID: "total", Width: 86, Align: ui.End, Sortable: true},
	{Title: "占比", ID: "share", Width: 120, Sortable: true},
	{Title: "最近活动", ID: "last", Width: 100, Align: ui.End, Sortable: true, Fixed: true},
}

// widestFigures are the widest texts of the traffic's columns.
var widestFigures = map[string]string{"up": "1011.3 MB", "down": "1011.3 MB", "total": "1011.3 MB"}

// fitColumns returns the columns wide enough for their figures and, for the
// minimum window's table (750), narrow enough together.
func fitColumns(c *ui.Context) []ui.TableColumn {
	cols := colwidth.Figures(c, colwidth.Fit(c, env.I18nColumns(columns)), widestFigures)
	return colwidth.Shrink(c, cols, 750, "name")
}

// New returns the page.
func New(e *env.Env) *Page {
	icons := e.ProcIcons
	if icons == nil {
		icons = procicon.New(e.API)
	}
	p := &Page{e: e, selected: -1, selectedBar: -1, chartH: defaultChartH, sort: ui.SortOrder{Column: "total", Descending: true}, icons: icons,
		data: env.Watch(e.API, app.TopicStats, app.TopicStatus)}
	p.list.Sort = &p.sort
	p.list.Selected = &p.selected
	p.list.KeepOffset = true
	return p
}

// Hidden releases cached traffic snapshots, rows, and page-local process icons.
func (p *Page) Hidden() {
	p.stCache.ok = false
	p.stCache.st = model.TrafficStats{}
	p.rowCache.ok = false
	p.rowCache.rows = nil
	if p.icons != p.e.ProcIcons {
		p.icons.Clear()
	}
}

func (p *Page) loadStats() model.TrafficStats {
	if !p.stCache.ok || p.stCache.rng != p.rng || p.data == nil || p.data.Take() {
		p.stCache.st = p.e.API.TrafficStats(rangeKeys[p.rng])
		p.stCache.rng = p.rng
		p.stCache.ok = true
		p.stCache.gen++
	}
	return p.stCache.st
}

// row is one table line: a bucket with its display texts.
type row struct {
	model.StatsBucket
	name, nameLower, detail string
	share                   float64 // of the range's total bytes, 0…1
}

// View draws the page.
func (p *Page) View(c *ui.Context) {
	e, t := p.e, c.Theme()
	if q, ok := env.TakeQuery(e.Arg(env.Stats)); ok { // the global search
		p.query = q
	}
	st := p.loadStats()
	p.syncMetricSort()
	if p.selectedBarRng != p.rng || p.selectedBar >= len(st.Series) {
		p.selectedBar = -1
	}
	hasData := st.Totals.Requests > 0 || st.Totals.Upload+st.Totals.Download > 0
	subtitle := ""
	if p.rng == len(rangeKeys)-1 && !st.Since.IsZero() {
		subtitle = i18n.Tf("自 %s 起", env.FmtDate(st.Since))
	}
	if env.PhoneUI && e.Phone {
		p.phoneView(c, t, st, subtitle, hasData)
		p.form.View(c, e)
		return
	}
	ui.Column(c).Fill().Children(func() {
		e.Kit.Header(c, i18n.T("统计"), subtitle, func() { p.tools(c, hasData) })
		if c.Shortcut(ui.Cmd, ui.KeyF) {
			p.search.Focus(c)
		}
		ui.Column(c).Grow(1).Padding(0, 24, 16, 24).Gap(16).Children(func() {
			p.cards(c, t, st)
			if !hasData {
				e.Kit.Empty(c, "stats", i18n.T("暂无统计数据"), i18n.T("内核运行时，经过澜流的流量会按设备、域名、进程等在这里汇总。"), nil)
				return
			}
			// The chart and the table share the rest with a divider the
			// user drags: a taller chart on a large window, or more rows.
			e.PaneSize(env.SizeStatsChart, &p.chartH)
			ui.SplitVertical(c.Key("split"), &p.chartH, func() {
				ui.Column(c).Fill().Children(func() { p.chart(c, t, st) })
			}, func() {
				ui.Column(c).Fill().Gap(12).Children(func() { p.table(c, t, st) })
			}).Grow(1).SplitReset(defaultChartH).SplitGap(16)
		})
	})
	p.form.View(c, e)
}

func (p *Page) syncMetricSort() {
	if p.metric == p.lastMetric {
		return
	}
	p.lastMetric = p.metric
	if p.metric == metricRequests {
		p.sort = ui.SortOrder{Column: "req", Descending: true}
	} else {
		p.sort = ui.SortOrder{Column: "total", Descending: true}
	}
}

// tools are the header's range switch, export menu and the reset button.
func (p *Page) tools(c *ui.Context, hasData bool) {
	e := p.e
	if ui.Segmented(c.Key("range"), &p.rng, i18n.Options(rangeLabels...)...).Label(i18n.T("时间范围")).Changed() {
		p.selectedBar = -1
	}
	ui.Button(c, i18n.T("导出")).Disabled(!hasData).PopoverMenuButton(func(m *ui.Menu) {
		if m.Item(i18n.T("导出 CSV…")).Disabled(!hasData).Chosen() {
			p.exportStats("csv")
		}
		if m.Item(i18n.T("导出 JSON…")).Disabled(!hasData).Chosen() {
			p.exportStats("json")
		}
	}, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd, Open: &p.exportMenuOpen})
	ui.Button(c, i18n.T("重置统计")).OnClick(func() {
		e.Confirm(i18n.T("重置统计？"), i18n.T("将删除所有已记录的流量统计，且无法恢复。"), i18n.T("重置"), true, func() {
			p.selectedBar = -1
			e.Run(e.API.ResetTrafficStats, i18n.T("统计已重置"))
		})
	})
}

func (p *Page) exportStats(format string) {
	e := p.e
	rangeKey := rangeKeys[p.rng]
	go exportTrafficStats(e, rangeKey, format)
}

func exportTrafficStats(e *env.Env, rangeKey, format string) {
	ext := "csv"
	filterName := i18n.T("CSV 文件")
	if format == "json" {
		ext = "json"
		filterName = i18n.T("JSON 文件")
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Title:       i18n.T("导出流量统计"),
		DefaultPath: fmt.Sprintf("lanflow-stats-%s-%s.%s", rangeKey, time.Now().Format("20060102-1504"), ext),
		Filters:     []mygo.FileFilter{{Name: filterName, Extensions: []string{ext}}},
	})
	if err != nil || path == "" {
		return
	}
	if filepath.Ext(path) == "" {
		path += "." + ext
	}
	e.Run(func() error {
		data, err := e.API.ExportTrafficStats(rangeKey, format)
		if err != nil {
			return err
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			return err
		}
		env.RevealInFolder(path)
		return nil
	}, i18n.Tf("已导出到 %s", filepath.Base(path)))
}

// cards are the five totals.
func (p *Page) cards(c *ui.Context, t *ui.Theme, st model.TrafficStats) {
	phone := p.e.Phone
	materialPhone := phone && env.Material()
	card := func(label, value string) {
		col := ui.Column(c).Grow(1).Gap(4).Padding(10, 12).Radius(10).Background(t.Surface).Border(1, t.Border)
		if phone {
			col.Padding(8, 10)
			if materialPhone {
				col.MinWidth(0).Clip().Radius(16).Border(1, t.Border.Alpha(env.MaterialCardBorderAlpha(t.Dark))) // design-ok: Android Material 3 手机端规范
			}
		}
		col.Children(func() {
			lbl := ui.Text(c, label).FontSize(12).TextColor(t.TextMuted).SingleLine()
			v := ui.Text(c, value).FontSize(22).FontWeight(600).FontFeatures("tnum").SingleLine().Tooltip(value)
			if phone {
				lbl.FontSize(11)
				v.FontSize(15)
				if materialPhone {
					lbl.MinWidth(0)
					v.Shrink(1).MinWidth(0)
				}
			}
		})
	}
	var row ui.Element
	if phone {
		// Three a line on a phone's narrow screen.
		row = ui.Grid(c).ColumnTracks(ui.Fr(1), ui.Fr(1), ui.Fr(1)).GapX(8).GapY(8).Shrink(0)
	} else {
		row = ui.Row(c).Gap(8).Shrink(0)
	}
	row.Children(func() {
		card(i18n.T("上传"), env.FmtBytes(st.Totals.Upload))
		card(i18n.T("下载"), env.FmtBytes(st.Totals.Download))
		card(i18n.T("总计"), env.FmtBytes(st.Totals.Upload+st.Totals.Download))
		card(i18n.T("请求数"), env.FmtInt(st.Totals.Requests))
		card(i18n.T("设备数"), fmt.Sprint(st.Totals.Devices))
	})
}

// chart is the bar chart over time: download/upload stacked in traffic mode,
// or request counts in requests mode; hourly for 今天 and daily for the other ranges.
func (p *Page) chart(c *ui.Context, t *ui.Theme, st model.TrafficStats) {
	series := st.Series
	byReq := p.metric == metricRequests
	pal := buildRoutePalette(st, p.activeDim(), t, byReq)
	var peak int64 = 1
	for _, s := range series {
		if byReq {
			peak = max(peak, s.Requests)
		} else {
			peak = max(peak, s.Upload+s.Download)
		}
	}
	title := i18n.T("最近 30 天")
	if st.Hourly {
		title = i18n.T("今天（按小时）")
	}
	chartCol := ui.Column(c).Gap(6).Padding(10, 12).Radius(10).Background(t.Surface).Border(1, t.Border).Grow(1)
	if p.e.Phone && env.Material() {
		chartCol.Radius(16).Border(1, t.Border.Alpha(env.MaterialCardBorderAlpha(t.Dark))) // design-ok: Android Material 3 手机端规范
	}
	chartCol.Children(func() {
		materialPhone := p.e.Phone && env.Material()
		// The legend and the peak end the title's line.
		key := func() {
			ui.Spacer(c)
			var pTxt ui.Element
			if byReq {
				if !pal.hasRoutes() {
					legend(c, t, i18n.T("请求数"), t.Accent)
				}
				pTxt = ui.Text(c, i18n.Tf("峰值 %s", env.FmtInt(peak))).FontSize(11).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine()
			} else {
				if pal.hasRoutes() {
					stackTip := i18n.T("下载为实色，上传为浅色叠加在上方")
					legendTip(c, t, i18n.T("下载"), t.Text.Alpha(0.75), stackTip)
					legendTip(c, t, i18n.T("上传"), t.Text.Alpha(0.30), stackTip)
				} else {
					legend(c, t, i18n.T("下载"), t.Accent)
					legend(c, t, i18n.T("上传"), t.TextMuted.Alpha(0.55))
				}
				pTxt = ui.Text(c, i18n.Tf("峰值 %s", env.FmtBytes(peak))).FontSize(11).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine()
			}
			if materialPhone {
				pTxt.Shrink(0)
			}
		}
		if env.PhoneUI && p.e.Phone {
			// The title, the metric across the width, then the legend: a
			// finger does not fit beside the title.
			ui.Text(c, title).FontSize(12).FontWeight(600).SingleLine()
			if env.Segmented(c, "stats-metric", &p.metric, i18n.T("按流量"), i18n.T("按请求数")).Label(i18n.T("统计指标")).Shrink(0).Changed() {
				p.syncMetricSort()
			}
			ui.Row(c).Gap(10).GapY(4).AlignItems(ui.Center).Wrap().Children(key)
		} else {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Wrap().Children(func() {
				ui.Text(c, title).FontSize(12).FontWeight(600).SingleLine()
				if ui.Segmented(c.Key("metric"), &p.metric, i18n.T("按流量"), i18n.T("按请求数")).Label(i18n.T("统计指标")).Changed() {
					p.syncMetricSort()
				}
				key()
			})
		}
		if pal.hasRoutes() {
			rRow := ui.Row(c).Gap(10).AlignItems(ui.Center).Wrap()
			if materialPhone {
				rRow.GapY(4)
			}
			rRow.Children(func() {
				for _, e := range pal.entries {
					valText := ""
					if e.seriesVal > 0 {
						if byReq {
							valText = env.FmtInt(e.req)
						} else {
							valText = env.FmtBytes(e.up + e.down)
						}
					}
					tip := e.label
					if e.up+e.down > 0 || e.req > 0 {
						tip = i18n.Tn(int(e.req), "%s · %d 次请求 · ↓ %s ↑ %s", e.label, e.req, env.FmtBytes(e.down), env.FmtBytes(e.up))
					}
					ui.Row(c).Gap(4).AlignItems(ui.Center).Tooltip(tip).Children(func() {
						ui.Box(c).Size(10, 10).Radius(2).Background(e.color)
						ui.Text(c, e.label).FontSize(11).TextColor(t.Text).SingleLine()
						if valText != "" {
							ui.Text(c, valText).FontSize(11).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine()
						}
					})
				}
			})
		}
		if p.selectedBar >= 0 && p.selectedBar < len(series) {
			sel := series[p.selectedBar]
			isToday := !st.Hourly && p.selectedBar == len(series)-1
			summary := p.barSummary(sel, st.Hourly)
			selTotal := sel.Upload + sel.Download
			selValOf := func(rt model.StatsRouteTraffic) int64 { return rt.Upload + rt.Download }
			if byReq {
				selTotal = sel.Requests
				selValOf = func(rt model.StatsRouteTraffic) int64 { return rt.Requests }
			}
			if brief := barRouteBrief(pal.segments(sel.Routes, selTotal, selValOf, t), selTotal); brief != "" {
				summary += " · " + brief
			}
			phone := env.PhoneUI && p.e.Phone
			selRow := ui.Row(c).Gap(8).Padding(4, 10).Radius(8).Background(t.Accent.Alpha(0.10)).Border(1, t.Accent.Alpha(0.30)).AlignItems(ui.Center).Shrink(0)
			if phone {
				selRow.Padding(0, 0, 0, 10) // the finger-high buttons make the height
			}
			selRow.Children(func() {
				sum := ui.Text(c, summary).FontSize(11).FontWeight(600).TextColor(t.Accent).FontFeatures("tnum").Shrink(1).Tooltip(summary)
				if !phone {
					sum.SingleLine() // a phone has no hover: it wraps
				}
				ui.Spacer(c)
				if isToday {
					l := env.LinkText(c, i18n.T("按小时查看今天"), "").FontSize(11)
					if phone {
						l.Padding(16, 4).Shrink(0)
					}
					if l.Clicked() {
						p.rng = 0
						p.selectedBar = -1
					}
				}
				clear := ui.Button(c, "").Label(i18n.T("清除选择")).Tooltip(i18n.T("清除选择")).Padding(0, 4).Children(func() {
					ui.Text(c, "✕").FontSize(10)
				}).OnClick(func() { p.selectedBar = -1 })
				if phone {
					clear.Size(env.TouchSize, env.TouchSize).Shrink(0)
				}
			})
		}
		box := ui.Box(c.Key("plot")).Grow(1).MinHeight(40).FillWidth().Label(title).Cursor(ui.CursorPointer)
		if env.PhoneUI && p.e.Phone {
			box.MinHeight(phonePlotH).Shrink(0)
		}
		px, _, hovering := box.PointerPosition()
		if box.Clicked() && len(series) > 0 {
			if idx := barIndexAt(px, box.Bounds().W, len(series)); idx >= 0 {
				p.selectBar(idx)
			}
		}
		selIdx := p.selectedBar
		box.Draw(func(pt *ui.Painter, r ui.Rect) {
			const labels = 14
			plot := ui.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H - labels}
			for _, f := range []float32{0, .5, 1} {
				y := plot.Y + plot.H*f
				pt.Line(plot.X, y, plot.X+plot.W, y, 1, t.Border)
			}
			n := len(series)
			if n == 0 {
				return
			}
			slot := plot.W / float32(n)
			bw := slot * 0.68
			hover := -1
			if hovering && px >= 0 && px < r.W {
				hover = barIndexAt(px, r.W, n)
			}
			hasSel := selIdx >= 0 && selIdx < n
			for i, s := range series {
				x := plot.X + slot*float32(i) + (slot-bw)/2
				slotRect := ui.Rect{X: plot.X + slot*float32(i), Y: plot.Y, W: slot, H: plot.H}
				if i == selIdx {
					pt.Fill(slotRect, t.Accent.Alpha(0.16), 3)
					pt.Stroke(slotRect, t.Accent.Alpha(0.55), 3, 1)
				} else if i == hover {
					pt.Fill(slotRect, t.Accent.Alpha(0.08), 3)
				}
				dimAlpha := float32(1)
				if hasSel && i != selIdx {
					dimAlpha = 0.38
				}
				if byReq {
					hr := plot.H * float32(s.Requests) / float32(peak)
					if hr > 0 {
						hr = min(plot.H, max(1.5, hr))
						barRect := ui.Rect{X: x, Y: plot.Y + plot.H - hr, W: bw, H: hr}
						segs := pal.segments(s.Routes, s.Requests, func(rt model.StatsRouteTraffic) int64 { return rt.Requests }, t)
						if len(segs) > 0 {
							pt.Clip(barRect, 1.5, func() {
								drawVerticalSegments(pt, barRect, segs, s.Requests, dimAlpha)
							})
						} else {
							pt.Fill(barRect, t.Accent.Alpha(dimAlpha), 1.5)
						}
					}
				} else {
					hd := plot.H * float32(s.Download) / float32(peak)
					hu := plot.H * float32(s.Upload) / float32(peak)
					if hd > 0 {
						downRect := ui.Rect{X: x, Y: plot.Y + plot.H - hd, W: bw, H: hd}
						downSegs := pal.segments(s.Routes, s.Download, func(rt model.StatsRouteTraffic) int64 { return rt.Download }, t)
						if len(downSegs) > 0 {
							pt.Clip(downRect, 1.5, func() {
								drawVerticalSegments(pt, downRect, downSegs, s.Download, dimAlpha)
							})
						} else {
							pt.Fill(downRect, t.Accent.Alpha(dimAlpha), 1.5)
						}
					}
					if hu > 0 {
						upY := max(plot.Y, plot.Y+plot.H-hd-hu)
						upH := hu
						if s.Download > 0 && hd+hu >= 4 && hu > 1 {
							upH = hu - 1
						}
						upRect := ui.Rect{X: x, Y: upY, W: bw, H: upH}
						upSegs := pal.segments(s.Routes, s.Upload, func(rt model.StatsRouteTraffic) int64 { return rt.Upload }, t)
						if len(upSegs) > 0 {
							pt.Clip(upRect, 1.5, func() {
								drawVerticalSegments(pt, upRect, upSegs, s.Upload, 0.48*dimAlpha)
							})
						} else {
							pt.Fill(upRect, t.TextMuted.Alpha(0.55*dimAlpha), 1.5)
						}
					}
				}
				if lab := axisLabel(i, n, s.Time, st.Hourly); lab != "" {
					// The last label ends at the plot's edge on a narrow chart.
					lw, _ := pt.MeasureText(0, ui.Span{Text: lab, Size: 10})
					pt.Text(min(plot.X+slot*float32(i), plot.X+plot.W-lw), plot.Y+plot.H+3, lab, 10, t.TextMuted)
				}
			}
			if hover >= 0 {
				hs := series[hover]
				tip := p.barSummary(hs, st.Hourly)
				tw, _ := pt.MeasureText(0, ui.Span{Text: tip, Size: 11})
				hoverTotal := hs.Upload + hs.Download
				hoverVal := func(rt model.StatsRouteTraffic) int64 { return rt.Upload + rt.Download }
				if byReq {
					hoverTotal = hs.Requests
					hoverVal = func(rt model.StatsRouteTraffic) int64 { return rt.Requests }
				}
				segs := pal.segments(hs.Routes, hoverTotal, hoverVal, t)
				routeLines := barRouteTooltipLines(segs, hoverTotal, byReq)
				maxLines := int((r.H - 4 - 29) / 15)
				if len(routeLines) > 0 && maxLines >= 1 {
					if len(routeLines) > maxLines {
						routeLines = routeLines[:maxLines]
					}
					cw := tw
					for _, ln := range routeLines {
						lw, _ := pt.MeasureText(0, ui.Span{Text: ln.text, Size: 11})
						cw = max(cw, 12+lw)
					}
					cw += 12
					ch := float32(10 + 16 + 3 + len(routeLines)*15)
					tx := min(max(r.X+px+10, r.X), r.X+r.W-cw)
					ty := min(max(r.Y+2, r.Y), r.Y+r.H-ch)
					pt.Fill(ui.Rect{X: tx, Y: ty, W: cw, H: ch}, t.Background, 6)
					pt.Stroke(ui.Rect{X: tx, Y: ty, W: cw, H: ch}, t.Border, 6, 1)
					pt.Text(tx+6, ty+5, tip, 11, t.Text)
					for j, ln := range routeLines {
						ly := ty + 5 + 16 + 3 + float32(j)*15
						pt.Fill(ui.Rect{X: tx + 6, Y: ly + 3, W: 8, H: 8}, ln.color, 2)
						pt.Text(tx+18, ly, ln.text, 11, t.TextMuted)
					}
				} else if brief := barRouteBrief(segs, hoverTotal); brief != "" && r.H >= 42 {
					bw2, _ := pt.MeasureText(0, ui.Span{Text: brief, Size: 11})
					cw := max(tw, bw2) + 12
					const ch = float32(40)
					tx := min(max(r.X+px+10, r.X), r.X+r.W-cw)
					ty := min(max(r.Y+2, r.Y), r.Y+r.H-ch)
					pt.Fill(ui.Rect{X: tx, Y: ty, W: cw, H: ch}, t.Background, 6)
					pt.Stroke(ui.Rect{X: tx, Y: ty, W: cw, H: ch}, t.Border, 6, 1)
					pt.Text(tx+6, ty+5, tip, 11, t.Text)
					pt.Text(tx+6, ty+22, brief, 11, t.TextMuted)
				} else {
					tx := min(max(r.X+px+10, r.X), r.X+r.W-tw-8)
					pt.Fill(ui.Rect{X: tx - 6, Y: r.Y + 2, W: tw + 12, H: 20}, t.Background, 6)
					pt.Stroke(ui.Rect{X: tx - 6, Y: r.Y + 2, W: tw + 12, H: 20}, t.Border, 6, 1)
					pt.Text(tx, r.Y+5, tip, 11, t.Text)
				}
			}
		})
	})
}

func (p *Page) selectBar(idx int) {
	if p.selectedBar == idx && p.selectedBarRng == p.rng {
		p.selectedBar = -1
		return
	}
	p.selectedBar = idx
	p.selectedBarRng = p.rng
}

func barIndexAt(px, width float32, n int) int {
	if n <= 0 || width <= 0 || px < 0 || px >= width {
		return -1
	}
	idx := int(px / (width / float32(n)))
	if idx < 0 {
		return 0
	}
	if idx >= n {
		return n - 1
	}
	return idx
}

func (p *Page) barSummary(s model.StatsPoint, hourly bool) string {
	if p.metric == metricRequests {
		return i18n.Tn(int(s.Requests), "%s · %d 次请求 · ↓ %s ↑ %s", tipTime(s.Time, hourly), s.Requests, env.FmtBytes(s.Download), env.FmtBytes(s.Upload))
	}
	return i18n.Tn(int(s.Requests), "%s · ↓ %s ↑ %s · %d 次请求", tipTime(s.Time, hourly), env.FmtBytes(s.Download), env.FmtBytes(s.Upload), s.Requests)
}

// axisLabel labels every 6th hour or every 5th day.
func axisLabel(i, n int, at time.Time, hourly bool) string {
	if hourly {
		if i%6 == 0 || i == n-1 {
			return at.Format("15:04")
		}
		return ""
	}
	if i == n-1 {
		return i18n.T("今天")
	}
	if (n-1-i)%5 == 0 {
		return axisDay(at)
	}
	return ""
}

// axisDay is a day on the chart's axis, without its year, in the language
// shown as env.FmtDate writes dates: "11-08" in Chinese, "Nov 8" in
// English.
func axisDay(at time.Time) string {
	if i18n.Lang() == i18n.EN {
		return at.Format("Jan 2")
	}
	return at.Format("01-02")
}

// tipTime names a bar in the hover tip.
func tipTime(at time.Time, hourly bool) string {
	if hourly {
		return at.Format("15:00") + "–" + at.Add(time.Hour).Format("15:04")
	}
	return env.FmtDate(at)
}

func legend(c *ui.Context, t *ui.Theme, label string, col ui.Color) {
	ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Size(10, 10).Radius(2).Background(col)
		ui.Text(c, label).FontSize(11).TextColor(t.TextMuted)
	})
}

func legendTip(c *ui.Context, t *ui.Theme, label string, col ui.Color, tip string) {
	ui.Row(c).Gap(4).AlignItems(ui.Center).Tooltip(tip).Children(func() {
		ui.Box(c).Size(10, 10).Radius(2).Background(col)
		ui.Text(c, label).FontSize(11).TextColor(t.TextMuted)
	})
}

// table is the dimension switch, the search and the sortable rows.
func (p *Page) table(c *ui.Context, t *ui.Theme, st model.TrafficStats) {
	e := p.e
	// The search takes a line of its own where its narrowest does not fit,
	// as in English with the wider font of Linux.
	ui.Row(c).Gap(10).Wrap().AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Segmented(c.Key("dim"), &p.dim, i18n.Options(dimLabels...)...).Label(i18n.T("统计维度"))
		if dims[p.dim] == model.StatsDomain {
			ui.Checkbox(c, &p.hosts, i18n.T("完整主机名"))
		}
		ui.Spacer(c)
		ui.SearchField(c.Key("search"), &p.query).Placeholder(i18n.T("搜索")).Label(i18n.T("搜索统计")).Basis(100).Grow(1000).MaxWidth(200).Bind(&p.search)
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
	pal := buildRoutePalette(st, p.activeDim(), t, p.metric == metricRequests)
	p.list.RowHeight = 28 // DESIGN.md §4.3
	p.list.Key = func(i int) any { return rows[i].Key }
	p.list.Label = func(i int) string { return rows[i].name }
	p.list.CellMenu = func(m *ui.Menu, r, _ int) {
		p.rowMenu(c, m, rows[r])
	}
	cols := p.cols.Get(c, func() []ui.TableColumn { return fitColumns(c) })
	ui.Column(c).Grow(1).Radius(10).Border(1, t.Border).Clip().Children(func() {
		ui.Table(c.Key("table"), &p.list, cols, len(rows), func(r, col int) {
			p.cell(c, t, &pal, rows[r], cols[col].ID, q, r == p.selected && p.list.Emphasized(c))
		}).Grow(1).FillHeight().Label(i18n.T("统计"))
	})
}

// cell builds one cell; col is the column's ID. on is the chosen row shown
// in the accent, whose texts take the accent's text color.
func (p *Page) cell(c *ui.Context, t *ui.Theme, pal *routePalette, r row, col, q string, on bool) {
	text, muted := t.Text, t.TextMuted
	if on {
		text, muted = t.AccentText, t.AccentText
	}
	switch col {
	case "name":
		proc := dims[p.dim] == model.StatsProcess
		withIcon := proc && r.Key != "" && r.Key != model.StatsOtherKey
		align := ui.Baseline
		if proc {
			align = ui.Center // an icon has no baseline
		}
		ui.Row(c).Gap(6).AlignItems(align).FillWidth().Children(func() {
			if withIcon {
				p.icons.Draw(c, t, r.Detail, procicon.Size)
			} else if proc {
				ui.Box(c).Size(procicon.Size, procicon.Size).Shrink(0) // the names line up
			}
			// The name keeps its room; the detail (a path, a domain)
			// gives way first. Both show in full on hover.
			tip := r.name
			if r.detail != "" && r.detail != r.name {
				tip += "\n" + r.detail
			}
			env.Highlight(c, r.name, q, text).SingleLine().Shrink(0).MaxWidthPercent(80).Tooltip(tip)
			if r.detail != "" && r.detail != r.name {
				env.Highlight(c, r.detail, q, muted).FontSize(11).SingleLine().Shrink(1).MinWidth(0).Tooltip(tip)
			}
		})
	case "req":
		ui.Text(c, env.FmtInt(r.Requests)).FontFeatures("tnum").SingleLine()
	case "up":
		ui.Text(c, env.FmtBytes(r.Upload)).FontFeatures("tnum").TextColor(muted).SingleLine()
	case "down":
		ui.Text(c, env.FmtBytes(r.Download)).FontFeatures("tnum").SingleLine()
	case "total":
		ui.Text(c, env.FmtBytes(r.Total())).FontFeatures("tnum").SingleLine()
	case "share":
		share := float32(r.share)
		byReq := p.metric == metricRequests
		rowTotal := r.Total()
		valOf := func(rt model.StatsRouteTraffic) int64 { return rt.Upload + rt.Download }
		if byReq {
			rowTotal = r.Requests
			valOf = func(rt model.StatsRouteTraffic) int64 { return rt.Requests }
		}
		segs := pal.segments(r.Routes, rowTotal, valOf, t)
		tip := shareTooltip(r, segs, rowTotal, byReq)
		track, fill := t.Border, t.Accent
		if on { // the accent itself would not show on the chosen row
			track, fill = t.AccentText.Alpha(0.30), t.AccentText
			for i := range segs {
				if segs[i].color == t.Accent {
					segs[i].color = fill
				}
			}
		}
		ui.Row(c).Gap(6).AlignItems(ui.Center).FillWidth().Tooltip(tip).Children(func() {
			ui.Box(c).Height(6).Grow(1).Draw(func(pt *ui.Painter, b ui.Rect) {
				pt.Fill(b, track, 3)
				if share > 0 {
					fillRect := ui.Rect{X: b.X, Y: b.Y, W: min(b.W, max(2, b.W*share)), H: b.H}
					if len(segs) > 0 && rowTotal > 0 {
						pt.Clip(fillRect, 3, func() {
							drawHorizontalSegments(pt, fillRect, segs, rowTotal)
						})
					} else {
						pt.Fill(fillRect, fill, 3)
					}
				}
			})
			ui.Text(c, fmt.Sprintf("%.1f%%", r.share*100)).FontSize(11).FontFeatures("tnum").TextColor(muted).Width(44).TextAlign(ui.End).SingleLine()
		})
	case "last":
		ui.Text(c, env.FmtAgo(r.LastSeen)).FontSize(12).TextColor(muted).FontFeatures("tnum").SingleLine()
	}
}

// activeDim returns the currently displayed stats dimension (expanding 域名
// to StatsHost when 完整主机名 is checked).
func (p *Page) activeDim() model.StatsDimension {
	dim := dims[p.dim]
	if dim == model.StatsDomain && p.hosts {
		return model.StatsHost
	}
	return dim
}

// rowMenu builds the context menu for a table or phone row.
func (p *Page) rowMenu(c *ui.Context, m *ui.Menu, r row) {
	e := p.e
	if m.Item(i18n.T("复制名称")).Chosen() {
		c.WriteClipboard(r.name)
		e.Toast(i18n.T("已复制"), false)
	}
	connQ, ruleQ, customRule := rowNavTarget(p.activeDim(), r.StatsBucket)
	if connQ == "" && ruleQ == "" && customRule == nil {
		return
	}
	m.Separator()
	if connQ != "" {
		if m.Item(i18n.T("在连接页查看")).Chosen() {
			e.Navigate(env.Conns, env.QueryArg(connQ))
		}
	}
	if ruleQ != "" {
		if m.Item(i18n.T("在规则页查看")).Chosen() {
			e.Navigate(env.Rules, env.QueryArg(ruleQ))
		}
	}
	if customRule != nil {
		if m.Item(i18n.T("添加自定义规则")).Chosen() {
			cr := *customRule
			cr.Target = e.API.Proxies().MainGroup
			p.form.Open(cr)
		}
	}
}

// rowNavTarget derives navigation queries and an optional custom-rule template
// for a stats bucket, skipping empty and StatsOtherKey rows.
func rowNavTarget(dim model.StatsDimension, b model.StatsBucket) (connQuery, ruleQuery string, customRule *model.CustomRule) {
	if b.Key == "" || b.Key == model.StatsOtherKey {
		return "", "", nil
	}
	switch dim {
	case model.StatsDevice:
		return b.Key, "", nil
	case model.StatsDomain:
		host := hostOnly(b.Key)
		cr := model.CustomRule{Type: "DOMAIN-SUFFIX", Payload: ruleform.SuffixOf(host)}
		if isIP(host) {
			cr.Type, cr.Payload = "IP-CIDR", ruleform.CIDROf(host)
		}
		return b.Key, b.Key, &cr
	case model.StatsHost:
		host := hostOnly(b.Key)
		cr := model.CustomRule{Type: "DOMAIN", Payload: host}
		if isIP(host) {
			cr.Type, cr.Payload = "IP-CIDR", ruleform.CIDROf(host)
		}
		return b.Key, b.Key, &cr
	case model.StatsProcess:
		return b.Key, b.Key, &model.CustomRule{Type: "PROCESS-NAME", Payload: b.Key}
	case model.StatsRule:
		rule, payload, _ := strings.Cut(b.Key, ",")
		q := payload
		if q == "" {
			q = rule
		}
		return q, q, nil
	case model.StatsProxy:
		group, node, _ := strings.Cut(b.Key, "/")
		q := node
		if q == "" {
			q = group
		}
		return q, "", nil
	default:
		return "", "", nil
	}
}

func hostOnly(h string) string {
	if i := strings.LastIndex(h, ":"); i > 0 && strings.Count(h, ":") == 1 {
		return h[:i]
	}
	if strings.HasPrefix(h, "[") {
		if j := strings.Index(h, "]"); j > 0 {
			return h[1:j]
		}
	}
	return h
}

func isIP(h string) bool {
	_, err := netip.ParseAddr(strings.Trim(h, "[]"))
	return err == nil
}

// rows maps the chosen dimension's buckets to table rows, filtered by the
// search and sorted.
func (p *Page) rows(st model.TrafficStats) []row {
	p.syncMetricSort()
	lan := p.e.API.Status().LANAddress
	q := strings.ToLower(strings.TrimSpace(p.query))
	lang := i18n.Lang()
	rc := &p.rowCache
	if rc.ok && rc.gen == p.stCache.gen && rc.rng == p.rng && rc.dim == p.dim && rc.hosts == p.hosts &&
		rc.metric == p.metric && rc.query == q && rc.sort == p.sort && rc.lang == lang && rc.lan == lan {
		return rc.rows
	}
	dim := p.activeDim()
	total := st.Totals.Upload + st.Totals.Download
	totalReq := st.Totals.Requests
	rows := make([]row, 0, len(st.Buckets[dim]))
	for _, b := range st.Buckets[dim] {
		r := row{StatsBucket: b}
		r.name, r.detail = p.label(dim, b, lan)
		r.nameLower = strings.ToLower(r.name)
		if p.metric == metricRequests {
			if totalReq > 0 {
				r.share = float64(b.Requests) / float64(totalReq)
			}
		} else if total > 0 {
			r.share = float64(b.Total()) / float64(total)
		}
		if q != "" && !strings.Contains(r.nameLower, q) && !strings.Contains(strings.ToLower(r.detail), q) && !strings.Contains(strings.ToLower(b.Key), q) {
			continue
		}
		rows = append(rows, r)
	}
	sortRows(rows, p.sort)
	*rc = statsRowCache{ok: true, gen: p.stCache.gen, rng: p.rng, dim: p.dim, hosts: p.hosts, metric: p.metric, query: q, sort: p.sort, lang: lang, lan: lan, rows: rows}
	return rows
}

// label names a bucket for the table.
func (p *Page) label(dim model.StatsDimension, b model.StatsBucket, lan string) (name, detail string) {
	if b.Key == model.StatsOtherKey {
		return i18n.T("其他"), ""
	}
	switch dim {
	case model.StatsDevice:
		switch {
		case b.Key == "":
			return i18n.T("未知"), ""
		case isLocal(b.Key) || (lan != "" && b.Key == lan):
			return i18n.T("本机"), b.Key
		}
		return b.Key, ""
	case model.StatsProcess:
		if b.Key == "" {
			return i18n.T("未知进程"), ""
		}
		return b.Key, b.Detail
	case model.StatsRule:
		rule, payload, _ := strings.Cut(b.Key, ",")
		if rule == "" {
			rule = i18n.T("未知")
		}
		return env.RuleTypeLabel(rule), payload
	case model.StatsProxy:
		group, node, _ := strings.Cut(b.Key, "/")
		if group == "" {
			return i18n.T("未知"), ""
		}
		return env.TargetName(group), env.TargetName(node)
	case model.StatsCountry:
		if b.Key == "" {
			return i18n.T("未知"), ""
		}
		name := b.Key
		if i18n.Lang() == i18n.ZH {
			if cn := geo.CountryName(b.Key); cn != "" {
				name = cn
			}
		}
		detail := b.Key
		if name == b.Key {
			detail = "" // English shows the code itself
		}
		if f := env.FlagPrefixFor(p.e.Mac, b.Key); f != "" {
			name = f + name
		}
		return name, detail
	case model.StatsHost:
		return b.Key, b.Detail
	}
	if b.Key == "" {
		return i18n.T("未知"), ""
	}
	return b.Key, ""
}

// isLocal reports a loopback source address.
func isLocal(ip string) bool {
	return ip == "127.0.0.1" || ip == "::1" || ip == "localhost" || strings.HasPrefix(ip, "127.")
}

func sortRows(rows []row, s ui.SortOrder) {
	less := func(a, b row) bool {
		switch s.Column {
		case "name":
			return a.nameLower < b.nameLower
		case "req":
			return a.Requests < b.Requests
		case "up":
			return a.Upload < b.Upload
		case "down":
			return a.Download < b.Download
		case "last":
			return a.LastSeen.Before(b.LastSeen)
		case "share":
			return a.share < b.share
		default: // "total"
			return a.Total() < b.Total()
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if s.Descending {
			a, b = b, a
		}
		return less(a, b)
	})
}

// Topics are the service topics this page's view reads; the shell
// rebuilds it only for these (and its own).
func (p *Page) Topics() []app.Topic {
	return []app.Topic{app.TopicStatus, app.TopicStats, app.TopicProcIcons}
}
