package stats

// The four totals and the chart over time.

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/view/env"
)

// cards are the four totals.
func (p *Page) cards(c *ui.Context, st model.TrafficStats, phone bool) {
	k, s := env.Tokens(c), env.Sizes(c)
	cols := 4
	if phone {
		cols = 2
	}
	if env.TextScale(c) >= 1.5 {
		cols /= 2
	}
	card := func(label, value string) {
		env.Card(c).MinWidth(0).Gap(2).Padding(14, s.CardPad).Children(func() {
			env.Text(c, env.TextCaption, label).TextColor(k.Muted)
			n, unit, _ := strings.Cut(value, " ")
			ui.Row(c).Gap(4).AlignItems(ui.Baseline).Wrap().Children(func() {
				env.Num(c, env.TextNumber, n).SingleLine()
				if unit != "" {
					env.Text(c, env.TextCaption, unit).TextColor(k.Muted).SingleLine()
				}
			})
		})
	}
	tracks := make([]ui.Track, cols)
	for i := range tracks {
		tracks[i] = ui.Fr(1)
	}
	ui.Grid(c).ColumnTracks(tracks...).GapX(s.CardGap).GapY(s.CardGap).Children(func() {
		card(i18n.T("下载"), env.FmtBytes(st.Totals.Download))
		card(i18n.T("上传"), env.FmtBytes(st.Totals.Upload))
		card(i18n.T("请求"), env.FmtInt(st.Totals.Requests))
		card(i18n.T("设备|数量"), fmt.Sprint(st.Totals.Devices))
	})
}

// The least height of the bars.
const (
	plotHeight      = 140
	phonePlotHeight = 120
)

// parts is what a bar stacks: its traffic (or requests) by exit, or, of
// statistics that know no exit, by direction.
func (p *Page) parts(c *ui.Context, pal *routePalette, s model.StatsPoint) []routeSegment {
	k := env.Tokens(c)
	byReq := p.metric == metricRequests
	total := s.Upload + s.Download
	valOf := func(r model.StatsRouteTraffic) int64 { return r.Upload + r.Download }
	if byReq {
		total = s.Requests
		valOf = func(r model.StatsRouteTraffic) int64 { return r.Requests }
	}
	if segs := pal.segments(s.Routes, total, valOf, c.Theme()); segs != nil {
		return segs
	}
	switch {
	case total <= 0:
		return nil
	case pal.hasRoutes():
		return []routeSegment{{key: model.StatsOtherKey, label: i18n.T("其他节点"), color: k.Other, val: total}}
	case byReq:
		return []routeSegment{{key: "requests", label: i18n.T("请求"), color: k.Main, val: total}}
	}
	return []routeSegment{
		{key: "down", label: i18n.T("下载"), color: k.Main, val: s.Download},
		{key: "up", label: i18n.T("上传"), color: k.Up, val: s.Upload},
	}
}

// chart is the bars over time, hourly for 今天 and daily for the other
// ranges. Pointing at a bar, or a finger on it, reads that period; a click
// keeps it.
func (p *Page) chart(c *ui.Context, st model.TrafficStats, phone bool) {
	k, s := env.Tokens(c), env.Sizes(c)
	series := st.Series
	byReq := p.metric == metricRequests
	pal := buildRoutePalette(st, p.activeDim(), c.Theme(), byReq, p.exits)
	metric := i18n.T("流量")
	if byReq {
		metric = i18n.T("请求")
	}
	title := metric
	if !st.Hourly {
		title = i18n.T("最近 30 天")
	}
	env.Card(c).Padding(14, s.CardPad).Gap(8).Children(func() {
		// Nothing above the bars changes its size as a bar is read or kept,
		// so that they stay under the pointer: the title's row holds room
		// for what appears in it, and the legend keeps all its entries.
		// The reading is beside the title, or on a phone in its place
		// (phoneTitle); enlarged, it has room in neither, and a line of its own.
		ownLine := env.TextScale(c) > 1
		inTitle := phone && !ownLine
		head := ui.Row(c).Gap(8).GapY(4).AlignItems(ui.Center)
		if inTitle {
			head.Gap(0) // the cross has room around it in its own box: phoneTitle counts on the rest
		} else {
			head.Wrap()
		}
		legend := ui.Row(c).Gap(14).GapY(4).Wrap()
		height := float32(plotHeight)
		if phone {
			height = phonePlotHeight
		}
		plot := ui.Box(c.Key("plot")).Height(height).Shrink(0).FillWidth().Role(ui.RoleGroup).Label(title).Cursor(ui.CursorPointer)
		hover := -1
		if x, _, over := plot.PointerPosition(); over || plot.Pressed() {
			hover = barIndexAt(x, plot.Bounds().W, len(series))
		}
		if plot.Clicked() {
			x, _, _ := plot.PointerPosition()
			if i := barIndexAt(x, plot.Bounds().W, len(series)); i >= 0 {
				p.selectBar(i)
				c.Invalidate()
			}
		}
		shown := p.selectedBar
		if hover >= 0 {
			shown = hover
		}
		if shown >= len(series) {
			shown = -1
		}
		// The longest reading of the range holds the place of any.
		longest := ""
		for _, pt := range series {
			if x := p.barSummary(pt, st.Hourly); utf8.RuneCountInString(x) > utf8.RuneCountInString(longest) {
				longest = x
			}
		}
		reading := func() {
			box := ui.Box(c.Key("reading")).MinWidth(0)
			if ownLine {
				box.FillWidth()
			} else {
				box.Grow(1).Shrink(1).Basis(0)
			}
			box.Children(func() {
				env.Num(c, env.TextCaption, longest).Invisible().AccessHidden(true)
				if shown >= 0 {
					env.Num(c, env.TextCaption, p.barSummary(series[shown], st.Hourly)).Absolute().Top(0).Left(0).Right(0)
				}
			})
		}
		titles := func() {
			env.Text(c, env.TextCaption, title).TextColor(k.Muted).SingleLine()
			if byReq && !st.Hourly {
				env.Text(c, env.TextCaption, metric).TextColor(k.Muted).SingleLine()
			}
		}
		head.Children(func() {
			if inTitle {
				text := ""
				if shown >= 0 {
					text = p.barSummary(series[shown], st.Hourly)
				}
				p.phoneTitle(c, titles, text, longest, !st.Hourly && shown == p.selectedBar && shown == len(series)-1)
			} else {
				titles()
			}
			switch {
			case inTitle:
			case ownLine:
				ui.Spacer(c)
			default:
				reading()
			}
			// The controls take no more height than the title.
			pull := float32(-8)
			if env.FormOf(c) != env.FormDesktop {
				pull = -12
			}
			// They wrap together, the cross never alone under the title.
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if !st.Hourly && !inTitle {
					l := env.LinkText(c, i18n.T("按小时查看今天"), "")
					if env.FormOf(c) != env.FormDesktop {
						l.MinHeight(env.TouchSize).PaddingY(14)
					}
					l.MarginY(pull)
					if p.selectedBar != len(series)-1 {
						l.Invisible().AccessHidden(true)
					} else if l.Clicked() {
						p.rng, p.selectedBar = 0, -1
						c.Invalidate()
					}
				}
				close := env.Button(c.Key("clear"), env.Btn{Kind: env.Plain, Icon: "close", IconOnly: true, Label: i18n.T("清除选择"),
					OnClick: func() {
						p.selectedBar = -1
						c.Invalidate()
					}}).MarginY(pull)
				if p.selectedBar < 0 {
					close.Invisible().AccessHidden(true)
				}
			})
			if ownLine {
				reading()
			}
		})
		legend.Children(func() { p.legend(c, &pal, series, shown) })
		p.drawBars(c, plot, &pal, st, shown)
		if st.Hourly {
			// The day's end, which no bar starts.
			ui.Row(c).Justify(ui.SpaceBetween).AccessHidden(true).Children(func() {
				for h := 0; h <= 24; h += 6 {
					env.Num(c, env.TextMini, fmt.Sprintf("%d:00", h)).TextColor(k.Muted).SingleLine()
				}
			})
		}
	})
}

// The least height of the title's row on a phone, that of the cross beside it,
// and how far a reading reaches over it: more above, where nothing is.
const (
	phoneTitleHigh = env.TouchSize - 24
	readingAbove   = 8
	readingBelow   = 4
	readingMore    = 3 // at either end, where a font's lines are higher than macOS's
)

// phoneTitle is the chart's title on a phone, or in its place text, a bar's
// reading, followed by the way to today's hours where today is kept. A reading
// is longer than a title: it takes two lines, which reach over the title's
// into the space around it, so that no empty line waits for it and nothing
// moves as it comes. One too long is smaller, TextMini's size at least;
// longest is the longest reading of the range, for all to be of one size.
func (p *Page) phoneTitle(c *ui.Context, titles func(), text, longest string, today bool) {
	s := env.Sizes(c)
	box := ui.Row(c.Key("title")).Grow(1).Shrink(1).Basis(0).MinWidth(0).MinHeight(phoneTitleHigh).AlignItems(ui.Center)
	box.Children(func() {
		show := ui.Row(c).GapX(8).Wrap()
		show.Children(titles)
		if text == "" {
			return
		}
		show.Invisible().AccessHidden(true)

		link := i18n.T("按小时查看今天")
		w, _ := c.Size()
		// Less the card's outline, if it has one, and the cross.
		room := w - 2*s.PagePad - 2*env.Tokens(c).OutlineWidth - 2*s.CardPad - s.Control
		size, _ := env.TextStyle(c, env.TextCaption)
		least, _ := env.TextStyle(c, env.TextMini)
		t := c.Theme()
		measure := func(x string) (w, h float32) {
			// A line is as high as the theme's text at least.
			defer func(usual float32) { t.FontSize = usual }(t.FontSize)
			t.FontSize = size
			return c.MeasureText(0, ui.Span{Text: x, Size: size, Features: "tnum"})
		}
		_, line := measure(text)
		high := max(phoneTitleHigh, line) + readingAbove + readingBelow + 2*readingMore
		// lay is x on one line, or two, the last part on the second with room
		// for more after it.
		lay := func(x string, more float32) (string, bool) {
			w, h := measure(x)
			if w+more <= room && h <= high {
				return x, true
			}
			if i := strings.LastIndex(x, " · "); i >= 0 {
				first, h1 := measure(x[:i])
				last, h2 := measure(x[i+len(" · "):])
				return x[:i] + "\n" + x[i+len(" · "):], first <= room && last+more <= room && h1+h2 <= high
			}
			return x, false
		}
		var lines string
		for ; ; size = max(least, size-1) {
			var more float32
			if today {
				more, _ = measure(link)
				more += 8
			}
			fits, ok := false, false
			lines, fits = lay(text, more)
			if _, ok = lay(longest, 0); fits && ok || size <= least {
				break
			}
		}
		ui.Column(c).Absolute().Top(-readingAbove - readingMore).Bottom(-readingBelow - readingMore).Left(0).Right(0).Justify(ui.Center).Children(func() {
			ui.Box(c).Children(func() {
				env.Num(c, env.TextCaption, lines).Label(text).FontSize(size)
				if !today {
					return
				}
				// At the end of the last line, a finger's height around it.
				_, line := measure(link)
				pad := (env.TouchSize - line) / 2
				if env.LinkText(c, link, "").FontSize(size).PaddingY(pad).Absolute().Right(0).Bottom(-pad).Clicked() {
					p.rng, p.selectedBar = 0, -1
					c.Invalidate()
				}
			})
		})
	})
}

// legend names what the bars of the range are made of, each with its share:
// of the whole range, or of the bar read, at. What the bar has none of stays,
// faded, so that the legend's size does not change under the pointer.
func (p *Page) legend(c *ui.Context, pal *routePalette, series []model.StatsPoint, at int) {
	k := env.Tokens(c)
	var all []routeSegment
	var total int64
	read := map[string]int64{}
	for i, pt := range series {
		for _, seg := range p.parts(c, pal, pt) {
			if at < 0 || at == i {
				total += seg.val
				read[seg.key] += seg.val
			}
			if seg.val > 0 && !slices.ContainsFunc(all, func(a routeSegment) bool { return a.key == seg.key }) {
				all = append(all, seg)
			}
		}
	}
	// In the order they are stacked, whichever bar has each first.
	rank := func(key string) int {
		if i := slices.IndexFunc(pal.entries, func(e routeEntry) bool { return e.key == key }); i >= 0 {
			return i
		}
		return len(pal.entries)
	}
	slices.SortStableFunc(all, func(a, b routeSegment) int { return rank(a.key) - rank(b.key) })
	chains := p.e.API.ProxyChains()
	size, _ := env.TextStyle(c, env.TextCaption)
	_, strong := env.TextStyle(c, env.TextSection)
	for _, seg := range all {
		name := env.TargetName(seg.label)
		if _, _, special := env.CanonicalRoute(seg.key); !special && name == seg.key {
			name = profile.DisplayName(seg.key, chains)
		}
		val := read[seg.key]
		value := env.FmtBytes(val)
		if p.metric == metricRequests {
			value = i18n.Tn(int(val), "%s 次", env.FmtInt(val))
		}
		share := 0.0
		if total > 0 {
			share = float64(val) / float64(total)
		}
		item := ui.Row(c.Key(seg.key)).Gap(6).AlignItems(ui.Center).MinWidth(0).Tooltip(env.Shown(name + " · " + value))
		item.Children(func() {
			dot := ui.Box(c).Size(8, 8).Shrink(0).Radius(env.RadiusFull).Background(seg.color)
			if val <= 0 {
				dot.Opacity(env.FadeNone) // the words stay readable
			}
			env.NodeName(c, env.Text(c, env.TextCaption, name)).TextColor(k.Muted).Shrink(1).MinWidth(0)
			// Room for "100%", so that no share moves what follows.
			env.Num(c, env.TextCaption, fmtShare(share)).FontWeight(strong).MinWidth(size * 3).Shrink(0).SingleLine()
		})
	}
}

// fmtShare is a share of a whole, 0…1, in whole percents.
func fmtShare(v float64) string {
	if v > 0 && v < 0.005 {
		return "<1%"
	}
	return fmt.Sprintf("%.0f%%", v*100)
}

// dayMark is a day named under the bars, x from their left.
type dayMark struct {
	text string
	x, w float32
}

// dayMarks names today and every fifth day before it under bars w wide, or
// every tenth and so on where larger text leaves the names no room.
func dayMarks(series []model.StatsPoint, w float32, measure func(string) float32) []dayMark {
	const apart = 6 // the least between two names
	slot := w / float32(max(1, len(series)))
	for every := 5; ; every += 5 {
		var marks []dayMark
		fits := true
		for i, s := range series {
			lab := axisLabel(i, len(series), every, s.Time)
			if lab == "" {
				continue
			}
			lw := measure(lab)
			m := dayMark{text: lab, x: max(0, min(slot*(float32(i)+0.5)-lw/2, w-lw)), w: lw}
			if n := len(marks); n > 0 && m.x < marks[n-1].x+marks[n-1].w+apart {
				// The last name stands left of its bar, for the edge: the one
				// before it may give way a little.
				before := float32(0)
				if n > 1 {
					before = marks[n-2].x + marks[n-2].w + apart
				}
				if x := m.x - marks[n-1].w - apart; i == len(series)-1 && x >= before && x > marks[n-1].x-lw/4 {
					marks[n-1].x = x
				} else {
					fits = false
				}
			}
			marks = append(marks, m)
		}
		if fits || every >= len(series) {
			return marks
		}
	}
}

// drawBars draws the bars, their parts stacked, and a dot for a period with
// nothing to show. The bar read stands out.
func (p *Page) drawBars(c *ui.Context, plot ui.Element, pal *routePalette, st model.TrafficStats, at int) {
	k := env.Tokens(c)
	series := st.Series
	bars := make([][]routeSegment, len(series))
	totals := make([]int64, len(series))
	most := int64(1)
	for i, s := range series {
		bars[i] = p.parts(c, pal, s)
		for _, seg := range bars[i] {
			totals[i] += seg.val
		}
		most = max(most, totals[i])
	}
	size, _ := env.TextStyle(c, env.TextMini)
	plot.Draw(func(pt *ui.Painter, r ui.Rect) {
		if len(series) == 0 {
			return
		}
		// The days are named under the bars here, the hours under the plot.
		var names float32
		if !st.Hourly {
			names = size + 8
		}
		h := r.H - names
		for _, f := range []float32{0, 1. / 3, 2. / 3} {
			pt.Fill(ui.Rect{X: r.X, Y: r.Y + h*f, W: r.W, H: 1}, k.Hair, 0)
		}
		slot := r.W / float32(len(series))
		w := min(max(slot*0.5, 4), 16)
		for i := range series {
			x := r.X + slot*(float32(i)+0.5)
			if totals[i] <= 0 {
				pt.Fill(ui.Rect{X: x - 2, Y: r.Y + h - 4, W: 4, H: 4}, k.Off, 2)
			} else {
				full := max(w, h*float32(float64(totals[i])/float64(most)))
				bar := ui.Rect{X: x - w/2, Y: r.Y + h - full, W: w, H: full}
				pt.Clip(bar, w*0.3, func() {
					y := bar.Y + bar.H
					for _, seg := range bars[i] {
						col := seg.color
						if at >= 0 && at != i {
							col = col.Alpha(env.FadeOthers).Over(k.Card) // opaque: the parts overlap
						}
						ph := full * float32(float64(seg.val)/float64(totals[i]))
						y -= ph
						// A seam of the card's color over the one below, where the
						// part is high enough to keep a line of itself. Without one
						// the part reaches into the one below, which would show
						// under the seam.
						seam := y+ph < bar.Y+bar.H-0.5 && ph >= 2
						over := float32(0.5)
						if seam {
							over = 0
						}
						pt.Fill(ui.Rect{X: bar.X, Y: y, W: w, H: ph + over}, col, 0)
						if seam {
							pt.Fill(ui.Rect{X: bar.X, Y: y + ph - 1, W: w, H: 1}, k.Card, 0)
						}
					}
				})
			}
		}
		if !st.Hourly {
			for _, m := range dayMarks(series, r.W, func(s string) float32 {
				w, _ := pt.MeasureText(0, ui.Span{Text: s, Size: size})
				return w
			}) {
				pt.Text(r.X+m.x, r.Y+h+4, m.text, size, k.Muted)
			}
		}
	})
}
