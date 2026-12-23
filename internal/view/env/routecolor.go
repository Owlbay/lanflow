package env

import (
	"sort"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// The route names Mihomo gives what leaves through no node.
const (
	routeDirect = "DIRECT"
	routeReject = "REJECT"
)

// CanonicalRoute maps a route of the statistics to its key and label.
// special is true for what is no node: direct, rejected and the folded rest.
func CanonicalRoute(raw string) (key, label string, special bool) {
	switch raw {
	case routeDirect:
		return routeDirect, routeDirect, true
	case routeReject, "REJECT-DROP":
		return routeReject, routeReject, true
	case "", model.StatsOtherKey:
		return model.StatsOtherKey, i18n.T("其他节点"), true
	}
	return raw, raw, false
}

// RouteColorsFor gives each route its color. exits, the API's ExitRoutes,
// come first: the main one takes the accent, the others the next colors in
// their order, so that a node in use has one color on every page that passes
// them. The nodes that are not among them follow in the order given; without
// exits the first of these takes the accent. Once all colors are taken, a node
// takes one that none of nodes, which show together, has: that of an exit not
// among them. Direct, rejected and unknown traffic have colors of their own
// (RouteOther).
func RouteColorsFor(t *ui.Theme, exits []model.ExitRoute, nodes ...string) map[string]ui.Color {
	k := tokensOf(t)
	out := map[string]ui.Color{routeDirect: k.Direct, routeReject: t.Danger, model.StatsOtherKey: RouteOther(t)}
	turn := append([]ui.Color{t.Accent, k.Up}, routeHues[:]...)
	n := 0
	// free is a color no node of nodes has yet, the accent only for want of
	// another.
	free := func() (ui.Color, bool) {
		used := map[ui.Color]bool{}
		for _, node := range nodes {
			key, _, _ := CanonicalRoute(node)
			if col, ok := out[key]; ok {
				used[col] = true
			}
		}
		for i := range turn {
			if col := turn[(i+1)%len(turn)]; !used[col] {
				return col, true
			}
		}
		return ui.Color{}, false
	}
	add := func(node string, exit bool) {
		key, _, special := CanonicalRoute(node)
		if _, done := out[key]; done || special {
			return
		}
		col := turn[0]
		if n > 0 {
			col = turn[1+(n-1)%(len(turn)-1)]
		}
		if n >= len(turn) && !exit { // an exit has the same one on every page
			if unused, ok := free(); ok {
				col = unused
			}
		}
		out[key] = col
		n++
	}
	for _, r := range exits {
		if r.Main {
			add(r.Node, true)
		}
	}
	for _, r := range exits {
		add(r.Node, true)
	}
	for _, node := range nodes {
		add(node, false)
	}
	return out
}

// RouteOther colors traffic whose node is folded or not known.
func RouteOther(t *ui.Theme) ui.Color { return tokensOf(t).Other }

// MaxNamedRoutes is how many nodes a RoutePalette names; the rest are folded
// into one entry.
const MaxNamedRoutes = 5

// RouteEntry is one route of a RoutePalette, with its traffic in the range.
type RouteEntry struct {
	Key, Label             string
	Color                  ui.Color
	Upload, Download, Reqs int64
	Series                 int64 // what the chart shows of it, in the metric chosen
	Other                  bool  // the folded nodes
	bucket                 int64
}

// RoutePalette is the routes a chart of traffic by exit shows, in the order
// it stacks them: the busiest nodes, the folded rest, direct, rejected.
type RoutePalette struct {
	Entries []RouteEntry
	index   map[string]int
	other   int
}

// Slot returns the entry a route of the statistics belongs to, -1 for none.
func (p *RoutePalette) Slot(route string) int {
	key, _, _ := CanonicalRoute(route)
	if i, ok := p.index[key]; ok {
		return i
	}
	return p.other
}

// NewRoutePalette ranks the routes of st, by requests or by traffic; what is
// equal in the chart ranks by the list of dim. exits is as for
// RouteColorsFor.
func NewRoutePalette(t *ui.Theme, st model.TrafficStats, dim model.StatsDimension, byReq bool, exits []model.ExitRoute) RoutePalette {
	acc := map[string]*RouteEntry{}
	at := func(raw string) *RouteEntry {
		key, label, _ := CanonicalRoute(raw)
		e := acc[key]
		if e == nil {
			e = &RouteEntry{Key: key, Label: label, Other: key == model.StatsOtherKey}
			acc[key] = e
		}
		return e
	}
	metric := func(r model.StatsRouteTraffic) int64 {
		if byReq {
			return r.Requests
		}
		return r.Total()
	}
	for _, pt := range st.Series {
		for _, r := range pt.Routes {
			e := at(r.Route)
			e.Upload += r.Upload
			e.Download += r.Download
			e.Reqs += r.Requests
			e.Series += metric(r)
		}
	}
	for _, b := range st.Buckets[dim] {
		for _, r := range b.Routes {
			at(r.Route).bucket += metric(r)
		}
	}

	var nodes []*RouteEntry
	for _, e := range acc {
		if _, _, special := CanonicalRoute(e.Key); !special {
			nodes = append(nodes, e)
		}
	}
	sort.Slice(nodes, func(i, j int) bool {
		a, b := nodes[i], nodes[j]
		if a.Series != b.Series {
			return a.Series > b.Series
		}
		if a.bucket != b.bucket {
			return a.bucket > b.bucket
		}
		return a.Key < b.Key
	})
	if len(nodes) > MaxNamedRoutes {
		other := at(model.StatsOtherKey)
		for _, e := range nodes[MaxNamedRoutes:] {
			other.Upload += e.Upload
			other.Download += e.Download
			other.Reqs += e.Reqs
			other.Series += e.Series
			other.bucket += e.bucket
		}
		nodes = nodes[:MaxNamedRoutes]
	}

	names := make([]string, len(nodes))
	for i, e := range nodes {
		names[i] = e.Key
	}
	colors := RouteColorsFor(t, exits, names...)
	p := RoutePalette{index: map[string]int{}, other: -1}
	put := func(e *RouteEntry) {
		if e == nil {
			return
		}
		e.Color = colors[e.Key]
		if e.Other {
			p.other = len(p.Entries)
		}
		p.index[e.Key] = len(p.Entries)
		p.Entries = append(p.Entries, *e)
	}
	for _, e := range nodes {
		put(e)
	}
	put(acc[model.StatsOtherKey])
	put(acc[routeDirect])
	put(acc[routeReject])
	return p
}
