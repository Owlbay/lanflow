// 今天的流量: what went through Lanflow since midnight, hour by hour and by
// the exit it took.

package overview

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/view/env"
)

// The chart of the day has a place for each hour of the clock.
const dayHours = 24

// hourBar is an hour's traffic, and what of it took each exit of the
// palette; what is past its end left through no exit known.
type hourBar struct {
	up, down int64
	parts    []int64
}

func (b *hourBar) total() int64 { return b.up + b.down }

// hourBars sorts the series into the hours of the clock: of a day the clock
// changes, one hour is empty, or stands for two.
func hourBars(st model.TrafficStats, pal *env.RoutePalette) (bars [dayHours]hourBar) {
	for i := range bars {
		bars[i].parts = make([]int64, len(pal.Entries)+1)
	}
	other := len(pal.Entries)
	for i, e := range pal.Entries {
		if e.Other {
			other = i // the folded nodes and what no exit is known of
		}
	}
	for _, pt := range st.Series {
		b := &bars[pt.Time.Hour()]
		b.up += pt.Upload
		b.down += pt.Download
		rest := pt.Upload + pt.Download
		for _, r := range pt.Routes {
			slot := pal.Slot(r.Route)
			if slot < 0 {
				continue
			}
			b.parts[slot] += r.Total()
			rest -= r.Total()
		}
		b.parts[other] += max(0, rest)
	}
	return bars
}

// trafficCard is today's traffic. Pointing at an hour, or a finger on it,
// reads that hour instead of the day. A low card has its number beside the
// title.
func (p *Page) trafficCard(c *ui.Context, low bool) ui.Element {
	k, z, t := env.Tokens(c), env.Sizes(c), c.Theme()
	now := p.clock()
	if day := now.YearDay(); p.statsStale.Take() || day != p.statsDay {
		p.stats, p.statsDay = p.e.API.TrafficStats(model.StatsToday), day
	}
	if exits := p.e.API.ExitRoutes(); len(exits) > 0 {
		p.exits = exits // kept as the core stops, so that no color changes then
	}
	pal := env.NewRoutePalette(t, p.stats, model.StatsProxy, false, p.exits)
	bars := hourBars(p.stats, &pal)
	shown := hourBar{parts: make([]int64, len(pal.Entries)+1)}
	for _, b := range bars {
		shown.up += b.up
		shown.down += b.down
		for i, v := range b.parts {
			shown.parts[i] += v
		}
	}
	summary := i18n.Tf("下载 %s，上传 %s", env.FmtBytes(shown.down), env.FmtBytes(shown.up))

	top := float32(14)
	if p.e.Touch {
		top = 0 // the title's row, a finger high, has the room above it
	}
	return env.Card(c.Key("today")).Padding(top, z.CardPad+2, 14, z.CardPad+2).Gap(8).Children(func() {
		head := ui.Row(c).Gap(12).GapY(2).Wrap().AlignItems(ui.Center)
		least := float32(chartLowHeight)
		if !low {
			least = chartMinHeight
		}
		var number ui.Element
		if !low {
			number = ui.Row(c)
		}
		chart := ui.Box(c.Key("hours")).Grow(1).MinHeight(least).Label(i18n.T("今天的流量")).Description(summary)
		hour := -1
		if x, _, over := chart.PointerPosition(); over || chart.Pressed() {
			if w := chart.Bounds().W; w > 0 && x >= 0 && x < w {
				if h := int(x / w * dayHours); h <= now.Hour() {
					hour, shown = h, bars[h]
				}
			}
		}
		total := func() {
			n, unit := splitUnit(env.FmtBytes(shown.total()))
			if hour >= 0 {
				unit += fmt.Sprintf(" · %d:00 – %d:00", hour, hour+1)
			}
			figure(c, env.TextNumber, n, unit)
		}
		head.Children(func() {
			title := env.ClickableRow(c, i18n.T("今天的流量，打开统计页"))
			if p.e.Touch {
				title.MinHeight(env.TouchSize).MinWidth(env.TouchSize)
			}
			title.Children(func() { tileHead(c, i18n.T("今天的流量"), true, nil) })
			if title.Clicked() && !p.clickSuppressed(c, cardToday) {
				p.e.Navigate(env.Stats, "")
			}
			if low {
				total()
			}
			ui.Spacer(c)
			if shown.total() > 0 {
				env.Num(c, env.TextCaption, "↓ "+env.FmtBytes(shown.down)).TextColor(k.Muted).SingleLine().Shrink(0)
				env.Num(c, env.TextCaption, "↑ "+env.FmtBytes(shown.up)).TextColor(k.Muted).SingleLine().Shrink(0)
			}
		})
		if !low {
			number.Children(total)
		}
		p.drawHours(chart, &pal, bars, now.Hour(), hour, k)
		ui.Row(c).Justify(ui.SpaceBetween).AccessHidden(true).Children(func() {
			for h := 0; h <= dayHours; h += 6 {
				env.Num(c, env.TextMini, fmt.Sprintf("%d:00", h)).TextColor(k.Muted).SingleLine()
			}
		})
		p.trafficLegend(c, &pal, shown)
	})
}

// The least height of the hours' bars, and in a low card.
const (
	chartMinHeight = 96
	chartLowHeight = 48
)

// drawHours draws the bars, the exits stacked, and a dot for each hour with
// nothing to show. The hour pointed at stands out.
func (p *Page) drawHours(chart ui.Element, pal *env.RoutePalette, bars [dayHours]hourBar, now, at int, k *env.TokenSet) {
	most := int64(1)
	for i := range bars {
		most = max(most, bars[i].total())
	}
	chart.Draw(func(pt *ui.Painter, r ui.Rect) {
		slot := r.W / dayHours
		w := min(max(slot*0.5, 4), 14)
		for h := range bars {
			b := &bars[h]
			x := r.X + slot*(float32(h)+0.5)
			if h > now || b.total() == 0 {
				pt.Fill(circle(x, r.Y+r.H-2, 2), k.Off, 2)
				continue
			}
			full := max(w, r.H*float32(float64(b.total())/float64(most)))
			bar := ui.Rect{X: x - w/2, Y: r.Y + r.H - full, W: w, H: full}
			pt.Clip(bar, w*0.3, func() {
				y := bar.Y + bar.H
				for i, v := range b.parts {
					if v <= 0 {
						continue
					}
					col := k.Other
					if i < len(pal.Entries) {
						col = pal.Entries[i].Color
					}
					if at >= 0 && at != h {
						col = col.Alpha(env.FadeOthers).Over(k.Card) // opaque: the parts overlap
					}
					ph := full * float32(float64(v)/float64(b.total()))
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
	})
}

// trafficLegend names the exits of what is shown, with the traffic of each.
func (p *Page) trafficLegend(c *ui.Context, pal *env.RoutePalette, shown hourBar) {
	k, chains := env.Tokens(c), p.e.API.ProxyChains()
	ui.Row(c).Gap(14).GapY(4).Wrap().Children(func() {
		for i, v := range shown.parts {
			if v <= 0 {
				continue
			}
			if i == len(pal.Entries) {
				legend(c, k.Other, i18n.T("其他节点"), env.FmtBytes(v))
				continue
			}
			en := pal.Entries[i]
			name := env.TargetName(en.Label)
			if name == en.Label && !en.Other {
				name = profile.DisplayName(en.Key, chains)
			}
			legend(c, en.Color, name, env.FmtBytes(v))
		}
	})
}
