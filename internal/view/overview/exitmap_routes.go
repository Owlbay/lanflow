// The exit map's data: the routes with their places and colours, and where
// 「你」 is.

package overview

import (
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/geo"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// route is one line of the map and the list: the groups whose traffic
// leaves through the same node, merged. Group is the one that names the
// route (the main group when it is among them), Groups all of them in the
// core's order, Speed and Connections their sums. picks, which all routes of a
// build share, is what the user chose for each group (pickOf).
type route struct {
	model.ExitRoute
	Groups []string
	place  *model.Place
	colors *routeColors
	picks  map[string]string
}

// routeColors are the colours of the exits in use (env.RouteColorsFor), the
// same as on the other pages. All routes of a build share one: it is worked
// out once per theme, not for every row and line.
type routeColors struct {
	exits []model.ExitRoute
	theme *ui.Theme
	by    map[string]ui.Color
}

func (rc *routeColors) of(t *ui.Theme, node string) ui.Color {
	if rc.theme != t {
		rc.theme, rc.by = t, env.RouteColorsFor(t, rc.exits)
	}
	key, _, _ := env.CanonicalRoute(node)
	return rc.by[key]
}

// merged reports whether the route stands for more than one group.
func (r route) merged() bool { return len(r.Groups) > 1 }

// connsQuery is what the connections page is filtered by for this route:
// its group, or for merged groups the node they share, which every one of
// their connections carries in its chain.
func (r route) connsQuery() string {
	if r.merged() && r.Node != "" {
		return r.Node
	}
	return r.Group
}

// mergeRoutes merges the groups that leave through the same node: several
// rules hitting one exit are one line on the map and one entry in the
// list. The first route of a node keeps its place in the order; the main
// group names the route, and a measured exit wins over a guessed one.
func mergeRoutes(rs []model.ExitRoute) []route {
	out := make([]route, 0, len(rs))
	at := map[string]int{}
	for _, r := range rs {
		i, ok := at[r.Node]
		if r.Node == "" || !ok {
			if r.Node != "" {
				at[r.Node] = len(out)
			}
			out = append(out, route{ExitRoute: r, Groups: []string{r.Group}, place: r.Exit.Place})
			continue
		}
		m := &out[i]
		m.Groups = append(m.Groups, r.Group)
		m.Speed += r.Speed
		m.Connections += r.Connections
		if r.Main && !m.Main {
			m.Group, m.Main = r.Group, true
		}
		if better(r.Exit, m.Exit) {
			m.Exit, m.place = r.Exit, r.Exit.Place
		}
	}
	// The main route stays first (当前出口).
	for i := range out {
		if out[i].Main && i > 0 {
			m := out[i]
			copy(out[1:i+1], out[:i])
			out[0] = m
			break
		}
	}
	return out
}

// better reports whether exit a says more than b: a place where b has
// none, or a measurement where b is a guess.
func better(a, b model.ExitInfo) bool {
	if a.Place == nil {
		return false
	}
	if b.Place == nil {
		return true
	}
	return a.Source == model.LocateProbe && b.Source != model.LocateProbe
}

// youPlace returns the user's place and whether it is a guess. Only an
// endpoint measured over the physical interface (BoundIface) is the
// user's location: anything else may be a TUN's proxy exit.
func (p *Page) youPlace() (*model.Place, bool) {
	if y := p.e.API.You(); y != nil && y.Place != nil && y.BoundIface != "" {
		return y.Place, false
	}
	// Before a measurement 「你」 sits at the system time zone's city,
	// marked 「推测」 (docs/design.md §5.1 页面状态); geo.LocalZone knows
	// where each OS keeps the zone, Windows registry included.
	if pl := localPlace(); pl != nil {
		return pl, true
	}
	return nil, true
}

// localPlace is the city of the system time zone, nil if unknown; looked
// up once, as finding the zone reads files (and on Windows the registry).
var localPlace = sync.OnceValue(func() *model.Place {
	if pl, ok := geo.FromTimeZone(geo.LocalZone()); ok {
		return &pl
	}
	return nil
})

// routes collects the exit routes with their places and colours. The time is
// not used: the pages that call it still pass one.
func (p *Page) routes(time.Time) []route {
	exits := p.e.API.ExitRoutes()
	out := mergeRoutes(exits)
	colors := &routeColors{exits: exits}
	// Read after the routes: a choice shows here no later than its exit there.
	px := p.e.API.Proxies()
	picks := make(map[string]string, len(exits))
	for _, r := range exits {
		picks[r.Group] = pickOf(px, r.Group)
	}
	seen := map[string]bool{}
	for i := range out {
		r := &out[i]
		r.colors, r.picks = colors, picks
		seen[r.Group] = true
		if p.flows[r.Group] == nil {
			p.flows[r.Group] = &flow{}
		}
	}
	for g := range p.flows {
		if !seen[g] {
			delete(p.flows, g)
		}
	}
	p.view.runs.keep(exits)
	return out
}

// pickOf is what the user chose on the way from a group to its exit: the member
// of every select group, down to the first group that picks its nodes itself,
// and the node fixed in that one. While it stays the same, a new exit is the
// group's own doing, as a load balancer's.
func pickOf(px model.ProxySnapshot, group string) string {
	pick := ""
	for range 8 {
		i := slices.IndexFunc(px.Groups, func(g model.ProxyGroup) bool { return g.Name == group })
		if i < 0 {
			break
		}
		g := px.Groups[i]
		if g.Type != model.GroupSelect {
			return pick + "\n" + g.Fixed
		}
		pick, group = pick+"\n"+g.Now, g.Now
	}
	return pick
}

// mapDescCache memoizes the map box's accessibility description so View()
// does not rebuild it when you, routes and language are unchanged.
type mapDescCache struct {
	valid   bool
	lang    string
	touch   bool
	hasYou  bool
	youCity string
	cities  []string
	text    string
}

func (mc *mapDescCache) matches(lang string, you *model.Place, rs []route, touch bool) bool {
	if !mc.valid || mc.lang != lang || mc.touch != touch {
		return false
	}
	if (you != nil) != mc.hasYou || (you != nil && you.City != mc.youCity) {
		return false
	}
	ci := 0
	for _, r := range rs {
		if r.place != nil {
			if ci >= len(mc.cities) || mc.cities[ci] != r.place.City {
				return false
			}
			ci++
		}
	}
	return ci == len(mc.cities)
}

func (mc *mapDescCache) get(you *model.Place, rs []route, touch bool) string {
	lang := i18n.Lang()
	if mc.matches(lang, you, rs, touch) {
		return mc.text
	}
	mc.valid = true
	mc.lang, mc.touch = lang, touch
	mc.hasYou = you != nil
	if you != nil {
		mc.youCity = you.City
	} else {
		mc.youCity = ""
	}
	mc.cities = mc.cities[:0]
	for _, r := range rs {
		if r.place != nil {
			mc.cities = append(mc.cities, r.place.City)
		}
	}
	how := i18n.T("。拖动可旋转地球，滚轮缩放，双击复位")
	if touch {
		how = i18n.T("。左右滑动可旋转地球，双指缩放，双击复位")
	}
	mc.text = mapDescription(you, rs) + how
	return mc.text
}

func mapDescription(you *model.Place, rs []route) string {
	var b strings.Builder
	b.WriteString(i18n.T("出口地图"))
	if you != nil {
		b.WriteString(i18n.Tf("：从你所在的%s", you.City))
	}
	var cities []string
	for _, r := range rs {
		if r.place != nil {
			cities = append(cities, r.place.City)
		}
	}
	if len(cities) > 0 {
		b.WriteString(i18n.Tf("到%s", strings.Join(cities, i18n.T("、"))))
	}
	return b.String()
}

// routeColor is the colour of a route's line, exit and row.
func routeColor(r route, t *ui.Theme) ui.Color { return r.colors.of(t, r.Node) }
