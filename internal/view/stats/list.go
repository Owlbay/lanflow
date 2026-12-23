package stats

// What scrolls under the ranges: the totals, the chart, the choice of the
// dimension with its search, and the dimension's rows.

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/procicon"
)

// The items of the list before its rows.
const (
	itemCards = iota
	itemChart
	itemTools
	itemRows
)

func (p *Page) content(c *ui.Context, st model.TrafficStats, phone bool) {
	e := p.e
	s := env.Sizes(c)
	var rows []row
	has := hasData(st)
	n := 1 // the empty state
	if has {
		rows = p.rows(st)
		n = itemRows + max(1, len(rows))
	}
	pal := buildRoutePalette(st, p.activeDim(), c.Theme(), p.metric == metricRequests, p.exits)
	if c.Shortcut(ui.Cmd, ui.KeyF) && has {
		p.list.ScrollTo(itemTools, ui.Start)
		p.focusSearch = true
		c.Invalidate()
	}
	room := float32(0)
	if phone {
		room = env.BarRoom(c) // the list runs on under the bar of tabs
	}
	p.list.Key = func(i int) any {
		if has && i >= itemRows && i-itemRows < len(rows) {
			return "row:" + rows[i-itemRows].Key
		}
		return i
	}
	list := ui.List(c.Key("stats"), &p.list, n, func(i int) {
		below := float32(0)
		if i == n-1 {
			below = room + s.CardPad
		}
		ui.Column(c).FillWidth().Padding(0, s.PagePad, below, s.PagePad).Children(func() {
			under := func(fn func()) { ui.Column(c).FillWidth().Padding(0, 0, s.CardGap, 0).Children(fn) }
			switch {
			case !has:
				ui.Column(c).MinHeight(240).Children(func() { e.Kit.Empty(c, "stats", i18n.T("暂无统计数据"), "", nil) })
			case i == itemCards:
				under(func() { p.cards(c, st, phone) })
			case i == itemChart:
				under(func() { p.chart(c, st, phone) })
			case i == itemTools:
				under(func() { p.listTools(c, phone) })
			case len(rows) == 0:
				title, icon := i18n.T("此范围内暂无数据"), "stats"
				if q := strings.TrimSpace(p.query); q != "" {
					title, icon = i18n.Tf("没有匹配“%s”的项目", q), "search"
				}
				ui.Column(c).MinHeight(160).Children(func() { e.Kit.Empty(c, icon, title, "", nil) })
			default:
				p.row(c, &pal, rows[i-itemRows], i == itemRows, i == n-1)
			}
		})
	}).Grow(1).Basis(0).MinHeight(0).FillWidth().Label(i18n.T("统计"))
	if phone && e.PhoneScroll != nil {
		list.TrackScroll(e.PhoneScroll(env.Stats))
	}
}

// listTools are the dimension switch, 完整主机名 and the search.
func (p *Page) listTools(c *ui.Context, phone bool) {
	labels := i18n.Options(dimLabels...)
	pick := func(i int) {
		p.dim = i
		c.Invalidate()
	}
	large := env.TextScale(c) > 1
	strip := phone || large
	row := ui.Row(c).Gap(10).GapY(10).Wrap().AlignItems(ui.Center)
	row.Children(func() {
		switch {
		case large:
			largeSegment(c, "dims", labels, p.dim, pick, i18n.T("统计维度"))
		case phone:
			dim := p.dim
			if env.SegmentStrip(c, "dim", &dim, &p.dimsScroll, labels...).Label(i18n.T("统计维度")).FillWidth().Changed() {
				pick(dim)
			}
		default:
			env.Segment(c, labels, p.dim, pick).Label(i18n.T("统计维度"))
		}
		if dims[p.dim] == model.StatsDomain {
			box := ui.Checkbox(c, &p.hosts, i18n.T("完整主机名")).Shrink(0)
			if env.FormOf(c) != env.FormDesktop {
				box.MinHeight(env.TouchSize)
			}
		}
		if !strip {
			ui.Spacer(c)
		}
		f := env.SearchBox(c.Key("search"), &p.query, i18n.T("搜索统计")).Bind(&p.search)
		if phone {
			f.Grow(1)
		} else {
			f.Basis(200).Shrink(1)
		}
		if p.focusSearch {
			p.focusSearch = false
			p.search.Focus(c)
		}
	})
}

// largeSegment is a segmented control for enlarged text: it scrolls sideways
// rather than break a word.
func largeSegment(c *ui.Context, key string, labels []string, sel int, pick func(int), name string) {
	ui.ScrollHorizontal(c.Key(key)).Scrollbars(false).FillWidth().Children(func() {
		env.Segment(c, labels, sel, pick).Label(name).Shrink(0).MaxWidthPercent(1000)
	})
}

// row is one bucket: its name, its total and share, and a bar of the share.
// The rows together are one card, drawn row by row.
func (p *Page) row(c *ui.Context, pal *routePalette, r row, first, last bool) {
	k, s := env.Tokens(c), env.Sizes(c)
	var top, bottom float32
	if first {
		top = s.CardRadius
	}
	if last {
		bottom = s.CardRadius
	}
	byReq := p.metric == metricRequests
	rowTotal := r.Total()
	valOf := func(rt model.StatsRouteTraffic) int64 { return rt.Upload + rt.Download }
	if byReq {
		rowTotal = r.Requests
		valOf = func(rt model.StatsRouteTraffic) int64 { return rt.Requests }
	}
	// Only a row of the exits is one exit's, in its color.
	fill := k.Accent
	if dims[p.dim] == model.StatsProxy {
		if col, ok := exitColor(c.Theme(), pal, r.Key); ok {
			fill = col
		}
	}
	q := strings.TrimSpace(p.query)
	card := ui.Column(c).FillWidth().Gap(8).Padding(12, s.CardPad).Radius(top, top, bottom, bottom).Background(k.Card).
		Focusable().Role(ui.RoleGroup).Label(r.name).
		Tooltip(shareTooltip(r, pal.segments(r.Routes, rowTotal, valOf, c.Theme()), rowTotal, byReq))
	if !first {
		card.DrawOver(func(pt *ui.Painter, b ui.Rect) { pt.Fill(ui.Rect{X: b.X, Y: b.Y, W: b.W, H: 1}, k.Hair, 0) })
	}
	env.ContextMenu(c, card, func(m *ui.Menu) { p.rowMenu(c, m, r) })
	card.Children(func() {
		ui.Row(c).Gap(10).GapY(2).Wrap().AlignItems(ui.Center).Children(func() {
			icon := func() {
				if dims[p.dim] == model.StatsProcess && r.Key != "" && r.Key != model.StatsOtherKey {
					p.icons.Draw(c, c.Theme(), r.Detail, procicon.Size)
				}
			}
			// Enlarged text wraps: the detail takes a line of its own and the
			// name, with its icon, the width, so that neither is squeezed by
			// what follows.
			large := env.TextScale(c) > 1
			if !large {
				icon()
			}
			// The detail goes under the name where it has no room beside it:
			// only what is longer than the whole line is cut. Most paths have
			// none on a phone, so there all of them do.
			names := ui.Box(c).MinWidth(0).Grow(1).Shrink(1)
			if large {
				names.Column().Gap(2).BasisPercent(100)
			} else {
				names.Row().Gap(8).GapY(2).Wrap().AlignItems(ui.Baseline).Basis(120)
			}
			names.Children(func() {
				name := func() ui.Element {
					size, weight := env.TextStyle(c, env.TextBodyStrong)
					return env.OneLine(c, env.Highlight(c, r.name, q, k.Text)).FontSize(size).FontWeight(weight).MinWidth(0)
				}
				if large {
					ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
						icon()
						name().Shrink(1)
					})
				} else {
					name().MaxWidthPercent(100)
				}
				if r.detail != "" && r.detail != r.name {
					size, _ := env.TextStyle(c, env.TextCaption)
					detail := env.OneLine(c, env.Highlight(c, r.detail, q, k.Muted)).FontSize(size).MinWidth(0)
					if !large {
						detail.MaxWidthPercent(100)
						if env.FormOf(c) == env.FormPhone && dims[p.dim] == model.StatsProcess {
							detail.BasisPercent(100)
						}
					}
				}
			})
			figures := ui.Row(c).Gap(10).GapY(2).AlignItems(ui.Baseline).Shrink(0)
			if large {
				figures.Wrap().Shrink(1).MinWidth(0)
			} else {
				figures.MarginStart(ui.Auto) // at the end also where they wrap to a line of their own
			}
			figures.Children(func() {
				muted := func(x string) { env.Num(c, env.TextCaption, x).TextColor(k.Muted).SingleLine() }
				switch p.sort.Column { // what the list is ordered by shows
				case "up":
					muted("↑ " + env.FmtBytes(r.Upload))
				case "down":
					muted("↓ " + env.FmtBytes(r.Download))
				case "last":
					muted(env.FmtAgo(r.LastSeen))
				}
				count := i18n.Tn(int(r.Requests), "%s 次", env.FmtInt(r.Requests))
				main := env.FmtBytes(r.Total())
				if byReq {
					count, main = main, count
				}
				if env.FormOf(c) != env.FormPhone {
					muted(count)
				}
				env.Num(c, env.TextBodyStrong, main).SingleLine()
				muted(fmtShare(r.share))
			})
		})
		share := float32(r.share)
		ui.Box(c).Height(6).FillWidth().Draw(func(pt *ui.Painter, b ui.Rect) {
			pt.Fill(b, k.Track, 3)
			if share > 0 {
				pt.Fill(ui.Rect{X: b.X, Y: b.Y, W: min(b.W, max(6, b.W*share)), H: b.H}, fill, 3)
			}
		})
	})
}

// exitColor is the color of the exit a row of the exits goes out by, as the
// legend has it. The key is group/node, or the node alone when a rule points
// at it, as DIRECT and REJECT are.
func exitColor(t *ui.Theme, pal *routePalette, key string) (ui.Color, bool) {
	if key == "" || key == model.StatsOtherKey {
		return ui.Color{}, false
	}
	node := key
	if _, after, ok := strings.Cut(key, "/"); ok {
		node = after
	}
	if route, _, special := env.CanonicalRoute(node); special {
		return env.RouteColorsFor(t, nil)[route], true
	}
	if i := pal.Slot(node); i >= 0 {
		return pal.entries[i].color, true
	}
	return ui.Color{}, false
}

// rowDetails is all of a row's figures in one line.
func rowDetails(r row) string {
	s := "↑ " + env.FmtBytes(r.Upload) + "  ↓ " + env.FmtBytes(r.Download) + " · " +
		i18n.Tn(int(r.Requests), "%s 次", env.FmtInt(r.Requests))
	if !r.LastSeen.IsZero() {
		s += " · " + env.FmtAgo(r.LastSeen)
	}
	return s
}
