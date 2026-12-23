package stats

import (
	"fmt"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

type routeEntry struct {
	key       string
	label     string
	color     ui.Color
	up        int64
	down      int64
	req       int64
	seriesVal int64
	isOther   bool
}

type routePalette struct {
	env.RoutePalette
	entries []routeEntry
}

type routeSegment struct {
	key   string
	label string
	color ui.Color
	val   int64
	up    int64
	down  int64
	req   int64
}

func (pal *routePalette) hasRoutes() bool {
	return len(pal.entries) > 0
}

// buildRoutePalette is env.NewRoutePalette for the page.
func buildRoutePalette(st model.TrafficStats, activeDim model.StatsDimension, t *ui.Theme, byReq bool) routePalette {
	pal := routePalette{RoutePalette: env.NewRoutePalette(t, st, activeDim, byReq, nil)}
	for _, e := range pal.Entries {
		pal.entries = append(pal.entries, routeEntry{
			key: e.Key, label: e.Label, color: e.Color, up: e.Upload, down: e.Download, req: e.Reqs,
			seriesVal: e.Series, isOther: e.Other,
		})
	}
	return pal
}

func (pal *routePalette) segments(routes []model.StatsRouteTraffic, total int64, valOf func(model.StatsRouteTraffic) int64, t *ui.Theme) []routeSegment {
	if len(routes) == 0 || total <= 0 {
		return nil
	}
	slots := make([]routeSegment, len(pal.entries))
	for i, e := range pal.entries {
		slots[i] = routeSegment{key: e.key, label: e.label, color: e.color}
	}
	var extraOther routeSegment
	var segSum int64
	for _, r := range routes {
		v := valOf(r)
		if v <= 0 {
			continue
		}
		segSum += v
		if idx := pal.Slot(r.Route); idx >= 0 {
			slots[idx].val += v
			slots[idx].up += r.Upload
			slots[idx].down += r.Download
			slots[idx].req += r.Requests
		} else {
			extraOther.key = model.StatsOtherKey
			extraOther.label = i18n.T("其他节点")
			extraOther.color = env.RouteOther(t)
			extraOther.val += v
			extraOther.up += r.Upload
			extraOther.down += r.Download
			extraOther.req += r.Requests
		}
	}
	if segSum <= 0 {
		return nil
	}
	out := make([]routeSegment, 0, len(slots)+2)
	for _, s := range slots {
		if s.val > 0 {
			out = append(out, s)
		}
	}
	if extraOther.val > 0 {
		out = append(out, extraOther)
	}
	if segSum < total {
		out = append(out, routeSegment{
			key:   model.StatsOtherKey,
			label: i18n.T("其他"),
			color: env.RouteOther(t),
			val:   total - segSum,
		})
	}
	return out
}

func drawVerticalSegments(pt *ui.Painter, rect ui.Rect, segs []routeSegment, total int64, alpha float32) {
	if len(segs) == 0 || rect.W <= 0 || rect.H <= 0 {
		return
	}
	var sum int64
	for _, s := range segs {
		if s.val > 0 {
			sum += s.val
		}
	}
	denom := max(total, sum)
	if denom <= 0 {
		return
	}
	bottom := rect.Y + rect.H
	prevY := bottom
	var acc int64
	for _, s := range segs {
		if s.val <= 0 {
			continue
		}
		acc += s.val
		nextY := bottom - rect.H*float32(acc)/float32(denom)
		h := prevY - nextY
		if h > 0 {
			pt.Fill(ui.Rect{X: rect.X, Y: nextY, W: rect.W, H: h}, s.color.Alpha(alpha), 0)
		}
		prevY = nextY
	}
}

func drawHorizontalSegments(pt *ui.Painter, rect ui.Rect, segs []routeSegment, total int64) {
	if len(segs) == 0 || rect.W <= 0 || rect.H <= 0 {
		return
	}
	var sum int64
	for _, s := range segs {
		if s.val > 0 {
			sum += s.val
		}
	}
	denom := max(total, sum)
	if denom <= 0 {
		return
	}
	prevX := rect.X
	var acc int64
	for _, s := range segs {
		if s.val <= 0 {
			continue
		}
		acc += s.val
		nextX := rect.X + rect.W*float32(acc)/float32(denom)
		w := nextX - prevX
		if w > 0 {
			pt.Fill(ui.Rect{X: prevX, Y: rect.Y, W: w, H: rect.H}, s.color, 0)
		}
		prevX = nextX
	}
}

func sortedSegmentsDesc(segs []routeSegment) []routeSegment {
	if len(segs) <= 1 {
		return segs
	}
	out := make([]routeSegment, len(segs))
	copy(out, segs)
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].val > out[j].val
	})
	return out
}

type routeTooltipLine struct {
	color ui.Color
	text  string
}

func barRouteTooltipLines(segs []routeSegment, total int64, byReq bool) []routeTooltipLine {
	if len(segs) == 0 || total <= 0 {
		return nil
	}
	sorted := sortedSegmentsDesc(segs)
	lines := make([]routeTooltipLine, 0, len(sorted))
	for _, s := range sorted {
		if s.val <= 0 {
			continue
		}
		pct := float64(s.val) * 100 / float64(total)
		var txt string
		if byReq {
			txt = i18n.Tn(int(s.val), "%s · %d 次请求（%.1f%%）", s.label, s.val, pct)
		} else {
			txt = fmt.Sprintf("%s · %s (%.1f%%)", s.label, env.FmtBytes(s.val), pct)
		}
		lines = append(lines, routeTooltipLine{color: s.color, text: txt})
	}
	return lines
}

func barRouteBrief(segs []routeSegment, total int64) string {
	if len(segs) == 0 || total <= 0 {
		return ""
	}
	sorted := sortedSegmentsDesc(segs)
	parts := make([]string, 0, min(3, len(sorted)))
	for i, s := range sorted {
		if s.val <= 0 {
			continue
		}
		if i >= 3 {
			parts = append(parts, fmt.Sprintf("+%d", len(sorted)-3))
			break
		}
		pct := float64(s.val) * 100 / float64(total)
		parts = append(parts, fmt.Sprintf("%s %.0f%%", s.label, pct))
	}
	return strings.Join(parts, " · ")
}

func shareTooltip(r row, segs []routeSegment, rowTotal int64, byReq bool) string {
	var totalStr string
	if byReq {
		totalStr = i18n.Tn(int(rowTotal), "%d 次请求", rowTotal)
	} else {
		totalStr = env.FmtBytes(rowTotal)
	}
	header := i18n.Tf("总占比 %.1f%%（%s）", r.share*100, totalStr)
	if len(segs) == 0 || rowTotal <= 0 {
		return header
	}
	lines := make([]string, 0, len(segs)+1)
	lines = append(lines, header)
	for _, s := range sortedSegmentsDesc(segs) {
		if s.val <= 0 {
			continue
		}
		pct := float64(s.val) * 100 / float64(rowTotal)
		if byReq {
			lines = append(lines, i18n.Tn(int(s.val), "%s · %d 次请求（%.1f%%）", s.label, s.val, pct))
		} else {
			lines = append(lines, fmt.Sprintf("%s · %s (%.1f%%)", s.label, env.FmtBytes(s.val), pct))
		}
	}
	return strings.Join(lines, "\n")
}
