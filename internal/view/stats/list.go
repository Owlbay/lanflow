package stats

// What scrolls under the ranges: the totals, the chart, the choice of the
// dimension with its search, and the dimension's rows.

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/geo"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/colwidth"
	"lanflow/internal/view/env"
	"lanflow/internal/view/procicon"
)

// The items of the list before its rows.
const (
	itemCards = iota
	itemChart
	itemTools
	itemRows
	// On a phone the search is an item of its own, and the rows come after it.
	itemSearch = itemRows
)

// phoneFind keeps the search at the top of a phone's list, under the ranges,
// while it is in use: what it finds shows over the keyboard as it is typed.
type phoneFind struct {
	focused bool // the field had the focus as it was built last
	brought bool // and was brought to the top for it
	left    bool // it just lost the focus, and with it what was composed came into the search
	// below is the room after the rows that keeps it there, few as they are,
	// and laid what the last frame had of it.
	below, laid float32
	// The list is from top to bottom, in a window high: the lowest it reached,
	// as the keyboard comes and goes.
	top, bottom, high float32
	covered           float32 // of the window's end, by the system
}

// bring scrolls the search to the top once it has the focus, and returns the
// room to leave after n rows, which are followed by after. Without the focus
// that room only goes, as it is scrolled out of sight, so that nothing jumps.
func (f *phoneFind) bring(c *ui.Context, list *ui.ListState, n int, after float32) float32 {
	s := env.Sizes(c)
	size, weight := env.TextStyle(c, env.TextBodyStrong)
	_, line := c.MeasureText(0, ui.Span{Text: "0", Size: size, Weight: weight})
	rows := emptyHigh
	if n > 0 {
		rows = float32(n) * (2*rowPad + line + rowGap + barHigh) // at least
	}
	end := f.end(c)
	if !f.focused {
		end = f.bottom // the keyboard is about to go, if it did not yet
	}
	need := max(0, end-f.top-s.Control-s.CardGap-rows-after)
	f.left = f.brought && !f.focused
	switch {
	case f.left:
		f.brought = false
		f.below = need
	case !f.focused:
		f.below = min(f.below, need)
	case !f.brought:
		f.brought = true
		list.ScrollTo(itemSearch, ui.Start)
		fallthrough
	default:
		f.below = need
	}
	return f.below
}

// end is where what shows of the list ends in this frame: over the keyboard,
// which may come or go with it, or as low as the list reached.
func (f *phoneFind) end(c *ui.Context) float32 {
	if _, _, covered, _ := c.SafeArea(); covered > 120 { // more than the system's own bars
		return f.high - covered
	}
	return f.bottom
}

// seen takes the last item, which ends in laid of that room, as the last frame
// had it.
func (f *phoneFind) seen(c *ui.Context, last ui.Element, laid float32) {
	b := last.LayoutBounds()
	if b.H == 0 || f.focused || f.left {
		return
	}
	if below := max(0, f.bottom-(b.Y+b.H-laid)); below < f.below {
		f.below = below
		c.Invalidate()
	}
}

// laidOut takes the list as the last frame had it.
func (f *phoneFind) laidOut(c *ui.Context, list ui.Rect) {
	_, h := c.Size()
	if h != f.high {
		f.high, f.bottom = h, 0
	}
	end := list.Y + list.H
	if f.covered > 0 && end >= h-0.5 { // MyGo has it, and its content, go on under what covers the window
		end -= f.covered
	}
	f.top, f.bottom = list.Y, max(f.bottom, end)
	if _, _, f.covered, _ = c.SafeArea(); env.BarRoom(c) > 0 { // the shell has it go on already
		f.covered = 0
	}
}

const (
	emptyHigh = float32(160) // what says that there are no rows
	rowPad    = float32(12)
	rowGap    = float32(8)
	barHigh   = float32(6)
)

func (p *Page) content(c *ui.Context, st model.TrafficStats, phone bool) {
	e := p.e
	s := env.Sizes(c)
	var rows []row
	has := hasData(st)
	n := 1 // the empty state
	first := itemRows
	if phone {
		first = itemSearch + 1
	}
	if has {
		rows = p.rows(st)
		n = first + max(1, len(rows))
	}
	p.measureFigures(c, rows)
	pal := buildRoutePalette(st, p.activeDim(), c.Theme(), p.metric == metricRequests, p.exits)
	if c.Shortcut(ui.Cmd, ui.KeyF) && has {
		p.list.ScrollTo(first-1, ui.Start)
		p.focusSearch = true
		c.Invalidate()
	}
	room, spare, laid := s.CardPad, float32(0), p.finding.laid
	if phone {
		room += env.BarRoom(c) // the list runs on under the bar of tabs
		spare = p.finding.bring(c, &p.list, len(rows), room)
	}
	p.list.Key = func(i int) any {
		if has && i >= first && i-first < len(rows) {
			return "row:" + rows[i-first].Key
		}
		if has && i == first-1 {
			return "search" // in every layout: the field keeps the focus as it changes
		}
		return i
	}
	list := ui.List(c.Key("stats"), &p.list, n, func(i int) {
		below := float32(0)
		if i == n-1 {
			below = room + spare
		}
		item := ui.Column(c).FillWidth().Padding(0, s.PagePad, below, s.PagePad)
		if i == n-1 && phone {
			p.finding.seen(c, item, laid)
		}
		item.Children(func() {
			under := func(fn func()) { ui.Column(c).FillWidth().Padding(0, 0, s.CardGap, 0).Children(fn) }
			switch {
			case !has:
				ui.Column(c).MinHeight(240).Children(func() { e.Kit.Empty(c, "stats", i18n.T("暂无统计数据"), "", nil) })
			case i == itemCards:
				under(func() { p.cards(c, st, phone) })
			case i == itemChart:
				under(func() { p.chart(c, st, phone) })
			case i == itemTools && phone:
				ui.Column(c).FillWidth().Padding(0, 0, 10, 0).Children(func() { p.phoneDims(c) })
			case i == itemTools, i < first:
				under(func() { p.listTools(c, phone) })
			case len(rows) == 0:
				title, icon := i18n.T("此范围内暂无数据"), "stats"
				if q := strings.TrimSpace(p.query); q != "" {
					title, icon = i18n.Tf("没有匹配“%s”的项目", q), "search"
				}
				ui.Column(c).MinHeight(emptyHigh).Children(func() { e.Kit.Empty(c, icon, title, "", nil) })
			default:
				p.row(c, &pal, rows[i-first], i == first, i == n-1)
			}
		})
	}).Grow(1).Basis(0).MinHeight(0).FillWidth().Label(i18n.T("统计"))
	p.finding.laid = spare
	p.finding.laidOut(c, list.LayoutBounds())
	if phone && e.PhoneScroll != nil {
		list.TrackScroll(e.PhoneScroll(env.Stats))
	}
}

// phoneDims is the dimension switch on a phone.
func (p *Page) phoneDims(c *ui.Context) {
	dim := p.dim
	if env.SegmentStrip(c, "dim", &dim, &p.dimsScroll, i18n.Options(dimLabels...)...).Label(i18n.T("统计维度")).FillWidth().Changed() {
		p.dim = dim
		c.Invalidate()
	}
}

// searchLeast is the narrowest a search field is drawn: the glass, a few
// letters and the sides.
const searchLeast = 111

// listTools are the dimension switch, on a phone apart (phoneDims), 完整主机名
// and the search.
func (p *Page) listTools(c *ui.Context, phone bool) {
	const gap = 10
	row := ui.Row(c).Gap(gap).GapY(gap).Wrap().AlignItems(ui.Center)
	row.Children(func() {
		hosts := func() {
			if dims[p.dim] == model.StatsDomain {
				env.Checkbox(c, &p.hosts, i18n.T("完整主机名")).Shrink(0)
			}
		}
		// Where a font wider than macOS's leaves the search no room after it in
		// the smallest window, the check box goes under the dimensions: the
		// search stays where it is without it.
		under := false
		if !phone {
			dim := env.Segment(c, i18n.Options(dimLabels...), p.dim, func(i int) {
				p.dim = i
				c.Invalidate()
			}).Label(i18n.T("统计维度"))
			t := c.Theme()
			check := colwidth.Text(c, "", t.FontSize, t.Space(4)+t.Space(2), i18n.T("完整主机名"))
			room := row.LayoutBounds().W - dim.LayoutBounds().W - gap - searchLeast
			under = env.FormOf(c) == env.FormDesktop && room >= 0 && room < check+gap
		}
		if !under {
			hosts()
		}
		f := env.SearchBox(c.Key("search"), &p.query, i18n.T("搜索统计")).Bind(&p.search)
		if phone {
			f.Grow(1)
			if on := f.FocusWithin(); on != p.finding.focused {
				p.finding.focused = on
				c.Invalidate()
			}
		} else {
			// In English at the smallest window, beside 完整主机名, there is no room
			// for a longer placeholder.
			f.MinWidth(88).Basis(88).Grow(1).MaxWidth(200).MarginStart(ui.Auto).Placeholder(i18n.T("搜索"))
		}
		if under {
			ui.Row(c).BasisPercent(100).Children(hosts)
		}
		if p.focusSearch {
			p.focusSearch = false
			p.search.Focus(c)
		}
	})
}

// row is one bucket: its name, its total and share, and a bar of the share.
// The rows together are one card, drawn row by row.
func (p *Page) row(c *ui.Context, pal *routePalette, r row, first, last bool) {
	k, s := env.Tokens(c), env.Sizes(c)
	byReq := p.metric == metricRequests
	rowTotal := r.Total()
	valOf := func(rt model.StatsRouteTraffic) int64 { return rt.Upload + rt.Download }
	if byReq {
		rowTotal = r.Requests
		valOf = func(rt model.StatsRouteTraffic) int64 { return rt.Requests }
	}
	// Only a row of the exits is one exit's, in its color.
	fill := k.Main
	if dims[p.dim] == model.StatsProxy {
		if col, ok := exitColor(c.Theme(), pal, r.Key); ok {
			fill = col
		}
	}
	q := strings.TrimSpace(p.query)
	card := ui.Column(c).FillWidth().Gap(rowGap).Padding(rowPad, s.CardPad).Background(k.Card).
		Focusable().Role(ui.RoleGroup).Label(r.name).
		Tooltip(shareTooltip(r, pal.segments(r.Routes, rowTotal, valOf, c.Theme()), rowTotal, byReq))
	env.CardPart(c, card, first, last)
	if !first {
		card.DrawOver(func(pt *ui.Painter, b ui.Rect) { pt.Fill(ui.Rect{X: b.X, Y: b.Y, W: b.W, H: 1}, k.Hair, 0) })
	}
	env.ContextMenu(c, card, func(m *ui.Menu) { p.rowMenu(c, m, r) })
	card.Children(func() {
		ui.Row(c).Gap(10).GapY(2).Wrap().AlignItems(ui.Center).Children(func() {
			icon := func() {
				switch dims[p.dim] {
				case model.StatsProcess:
					if r.Key != "" && r.Key != model.StatsOtherKey {
						p.icons.Draw(c, env.Tokens(c).Muted, r.Detail, procicon.Size)
					}
				case model.StatsCountry:
					if r.Key != "" && r.Key != model.StatsOtherKey && env.FlagPrefixFor(p.e.Mac, r.Key) == "" {
						env.FlagIcon(c, r.Key, procicon.Size)
					}
				case model.StatsProxy:
					if code := p.proxyCountry(r.Key); code != "" && env.HasFlag(code) {
						env.FlagIcon(c, code, 16)
					}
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
				// Of the exits either may be a node: a rule may name one.
				fit := func(text string, color ui.Color) ui.Element {
					el := env.OneLine(c, env.Highlight(c, text, q, color))
					if dims[p.dim] == model.StatsProxy && env.NodeName(c, el).Truncated() {
						el.Tooltip(env.Shown(text))
					}
					return el
				}
				name := func() ui.Element {
					size, weight := env.TextStyle(c, env.TextBodyStrong)
					return fit(r.name, k.Text).FontSize(size).FontWeight(weight).MinWidth(0)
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
					detail := fit(r.detail, k.Muted).FontSize(size).MinWidth(0)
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
				// Each as wide as the widest of the rows, to line up.
				col := func(el ui.Element, width float32) {
					if !large {
						el.MinWidth(width).TextAlign(ui.End)
					}
				}
				muted := func(x string, width float32) {
					col(env.Num(c, env.TextCaption, x).TextColor(k.Muted).SingleLine(), width)
				}
				sorted, count, main := p.rowFigures(r)
				if sorted != "" {
					muted(sorted, p.figures.sorted)
				}
				if env.FormOf(c) != env.FormPhone {
					muted(count, p.figures.count)
				}
				col(env.Num(c, env.TextBodyStrong, main).SingleLine(), p.figures.main)
				muted(fmtShare(r.share), p.figures.share)
			})
		})
		share := float32(r.share)
		ui.Box(c).Height(barHigh).FillWidth().Draw(func(pt *ui.Painter, b ui.Rect) {
			pt.Fill(b, k.Track, 3)
			if share > 0 {
				pt.Fill(ui.Rect{X: b.X, Y: b.Y, W: min(b.W, max(6, b.W*share)), H: b.H}, fill, 3)
			}
		})
	})
}

// rowFigures are what a row ends in: what the list is ordered by, "" where the
// others say it, the metric not chosen, and the one that is.
func (p *Page) rowFigures(r row) (sorted, count, main string) {
	switch p.sort.Column {
	case "up":
		sorted = "↑ " + env.FmtBytes(r.Upload)
	case "down":
		sorted = "↓ " + env.FmtBytes(r.Download)
	case "last":
		sorted = env.FmtAgo(r.LastSeen)
	}
	count, main = i18n.Tn(int(r.Requests), "%s 次", env.FmtInt(r.Requests)), env.FmtBytes(r.Total())
	if p.metric == metricRequests {
		count, main = main, count
	}
	return sorted, count, main
}

// figureWidths are how wide the widest of each of the rows' figures is.
type figureWidths struct {
	of                         figuresOf
	sorted, count, main, share float32
}

// figuresOf is what the widths are of: they are measured once for it.
type figuresOf struct {
	first  *row
	n      int
	metric int
	sort   string
	form   env.Form
	scale  float32
	lang   string
	at     int64 // the minute, which the time of a row's last traffic follows
}

func (p *Page) measureFigures(c *ui.Context, rows []row) {
	if len(rows) == 0 {
		return
	}
	of := figuresOf{first: &rows[0], n: len(rows), metric: p.metric, sort: p.sort.Column,
		form: env.FormOf(c), scale: env.TextScale(c), lang: i18n.Lang()}
	if of.sort == "last" {
		of.at = c.Now().Unix() / 60
	}
	if p.figures.of == of {
		return
	}
	w := figureWidths{of: of}
	widen := func(to *float32, level env.TextLevel, text string) {
		size, weight := env.TextStyle(c, level)
		got, _ := c.MeasureText(0, ui.Span{Text: text, Size: size, Weight: weight, Features: "tnum"})
		*to = max(*to, got)
	}
	widen(&w.share, env.TextCaption, fmtShare(1))
	for _, r := range rows {
		sorted, count, main := p.rowFigures(r)
		widen(&w.sorted, env.TextCaption, sorted)
		widen(&w.count, env.TextCaption, count)
		widen(&w.main, env.TextBodyStrong, main)
	}
	p.figures = w
}

// proxyCountry returns the ISO country code for a StatsProxy row key
// ("group/node" or "node"), using current exit routes first and falling back
// to node-name parsing.
func (p *Page) proxyCountry(key string) string {
	if key == "" || key == model.StatsOtherKey {
		return ""
	}
	node := key
	if _, after, ok := strings.Cut(key, "/"); ok && after != "" {
		node = after
	}
	if _, _, special := env.CanonicalRoute(node); special {
		return ""
	}
	for _, rt := range p.exits {
		if rt.Node == node && rt.Exit.Place != nil && rt.Exit.Place.Country != "" {
			return rt.Exit.Place.Country
		}
	}
	if at, ok := geo.FromName(node); ok {
		return at.Country
	}
	return ""
}

// exitColor is the color of the exit a row of the exits goes out by, as the
// legend has it. The key is group/node, or the node alone when a rule points
// at it, as DIRECT and REJECT are.
func exitColor(t *ui.Theme, pal *routePalette, key string) (ui.Color, bool) {
	if key == "" || key == model.StatsOtherKey {
		return ui.Transparent, false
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
	return ui.Transparent, false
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
