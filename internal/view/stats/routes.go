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

const maxNamedProxyRoutes = 5 // #1 uses t.Accent, #2..#5 use env.RouteColors

type routeEntry struct {
	key        string
	label      string
	color      ui.Color
	up         int64
	down       int64
	req        int64
	seriesVal  int64
	bucketVal  int64
	isSpecial  bool
	isOther    bool
}

type routePalette struct {
	entries  []routeEntry
	byKey    map[string]int
	otherIdx int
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

func canonicalRouteKey(raw string) (key, label string, special bool) {
	switch raw {
	case "DIRECT":
		return "DIRECT", "DIRECT", true
	case "REJECT", "REJECT-DROP":
		return "REJECT", "REJECT", true
	case "", model.StatsOtherKey:
		return model.StatsOtherKey, i18n.T("其他节点"), true
	default:
		return raw, raw, false
	}
}

func routeMetricVal(r model.StatsRouteTraffic, byReq bool) int64 {
	if byReq {
		return r.Requests
	}
	return r.Upload + r.Download
}

func buildRoutePalette(st model.TrafficStats, activeDim model.StatsDimension, t *ui.Theme, byReq bool) routePalette {
	acc := map[string]*routeEntry{}
	ensure := func(raw string) *routeEntry {
		key, label, special := canonicalRouteKey(raw)
		if e, ok := acc[key]; ok {
			return e
		}
		e := &routeEntry{
			key:       key,
			label:     label,
			isSpecial: special,
			isOther:   key == model.StatsOtherKey,
		}
		acc[key] = e
		return e
	}

	for _, pt := range st.Series {
		for _, r := range pt.Routes {
			e := ensure(r.Route)
			e.up += r.Upload
			e.down += r.Download
			e.req += r.Requests
			e.seriesVal += routeMetricVal(r, byReq)
		}
	}
	for _, b := range st.Buckets[activeDim] {
		for _, r := range b.Routes {
			e := ensure(r.Route)
			e.bucketVal += routeMetricVal(r, byReq)
		}
	}

	if len(acc) == 0 {
		return routePalette{otherIdx: -1}
	}

	var proxies []*routeEntry
	var other, direct, reject *routeEntry
	for _, e := range acc {
		switch e.key {
		case model.StatsOtherKey:
			other = e
		case "DIRECT":
			direct = e
		case "REJECT":
			reject = e
		default:
			proxies = append(proxies, e)
		}
	}

	sort.Slice(proxies, func(i, j int) bool {
		a, b := proxies[i], proxies[j]
		if a.seriesVal != b.seriesVal {
			return a.seriesVal > b.seriesVal
		}
		if a.bucketVal != b.bucketVal {
			return a.bucketVal > b.bucketVal
		}
		return a.key < b.key
	})

	if len(proxies) > maxNamedProxyRoutes {
		if other == nil {
			other = &routeEntry{
				key:       model.StatsOtherKey,
				label:     i18n.T("其他节点"),
				isSpecial: true,
				isOther:   true,
			}
		}
		for _, e := range proxies[maxNamedProxyRoutes:] {
			other.up += e.up
			other.down += e.down
			other.req += e.req
			other.seriesVal += e.seriesVal
			other.bucketVal += e.bucketVal
		}
		proxies = proxies[:maxNamedProxyRoutes]
	}

	entries := make([]routeEntry, 0, len(proxies)+3)
	for i, e := range proxies {
		if i == 0 {
			e.color = t.Accent
		} else {
			e.color = env.RouteColors[(i-1)%len(env.RouteColors)]
		}
		entries = append(entries, *e)
	}
	otherIdx := -1
	if other != nil {
		other.color = t.TextMuted.Alpha(0.55)
		otherIdx = len(entries)
		entries = append(entries, *other)
	}
	if direct != nil {
		direct.color = t.Success
		entries = append(entries, *direct)
	}
	if reject != nil {
		reject.color = t.Danger
		entries = append(entries, *reject)
	}

	byKey := make(map[string]int, len(entries))
	for i, e := range entries {
		byKey[e.key] = i
	}
	return routePalette{entries: entries, byKey: byKey, otherIdx: otherIdx}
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
		key, _, _ := canonicalRouteKey(r.Route)
		idx, ok := pal.byKey[key]
		if !ok {
			idx = pal.otherIdx
		}
		if idx >= 0 {
			slots[idx].val += v
			slots[idx].up += r.Upload
			slots[idx].down += r.Download
			slots[idx].req += r.Requests
		} else {
			extraOther.key = model.StatsOtherKey
			extraOther.label = i18n.T("其他节点")
			extraOther.color = t.TextMuted.Alpha(0.55)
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
			color: t.TextMuted.Alpha(0.55),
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
