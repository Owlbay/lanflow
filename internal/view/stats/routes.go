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
func buildRoutePalette(st model.TrafficStats, activeDim model.StatsDimension, t *ui.Theme, byReq bool, exits []model.ExitRoute) routePalette {
	pal := routePalette{RoutePalette: env.NewRoutePalette(t, st, activeDim, byReq, exits)}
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

// shareTooltip is what a row's share is made of.
func shareTooltip(r row, segs []routeSegment, rowTotal int64, byReq bool) string {
	var totalStr string
	if byReq {
		totalStr = i18n.Tn(int(rowTotal), "%s 次请求", env.FmtInt(rowTotal))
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
			lines = append(lines, i18n.Tn(int(s.val), "%s · %s 次请求（%.1f%%）", env.TargetName(s.label), env.FmtInt(s.val), pct))
		} else {
			lines = append(lines, fmt.Sprintf("%s · %s (%.1f%%)", env.TargetName(s.label), env.FmtBytes(s.val), pct))
		}
	}
	return strings.Join(lines, "\n")
}
