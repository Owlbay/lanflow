package conns

import (
	"math"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/procicon"
)

// Drawing of the 拓扑 view (topology_graph.go builds what it draws): the
// nodes are bars in six columns with their labels beside them, the links
// are bands whose width is the traffic, coloured by the node the traffic
// leaves through as the exit map colours its routes. Hovering a node or a
// band lights the paths through it and shows a tooltip; clicking a node
// shows its connections in the list view. Widths ease towards their new
// values every tick, unless the system asks for reduced motion.

const (
	topoPad      = 12.0
	topoPadX     = 24.0 // the page's margin, as its title (DESIGN.md §4.2)
	topoHeaderH  = 20.0
	topoNodeW    = 8.0
	topoGap      = 6.0
	topoMinH     = 16.0
	topoLabelGap = 6.0
	// topoEase is the time constant of the width animation.
	topoEase = 380 * time.Millisecond
	// topoSettle is the weight change, as a share of the total, under
	// which the animation is done.
	topoSettle = 0.002
	// topoFPS is the frame rate of the width animation: bands easing
	// over a third of a second look as smooth at 60 as at 120.
	topoFPS = 60
)

type topoWeightKey struct {
	isLink bool
	c1     Column
	k1     string
	c2     Column
	k2     string
}

type topoWeight struct {
	val float64
	seq uint64
}

type topoGraphKey struct {
	gen        uint64
	lang       string
	query      string
	mainGroup  string
	mainNode   string
	byTotal    int
	withClosed bool
	byPort     bool
	limit      int
	activeLen  int
	closedLen  int
}

// topology is the state of the 拓扑 view.
type topology struct {
	byTotal    int  // 0 速度, 1 流量
	withClosed bool // include the recently closed connections
	byPort     bool // sources as IP:port

	graph    *Graph
	graphKey topoGraphKey
	graphOK  bool
	layout   Layout // of the last paint, in window coordinates
	area     ui.Rect
	hover    struct{ node, link int }

	// shown are the eased weights, by typed node/link key (zero fmt.Sprintf).
	shown    map[topoWeightKey]topoWeight
	shownSeq uint64
	nodeBuf  []float64
	linkBuf  []float64
	last     time.Time
	elide    map[elideKey]string

	// lay is the layout of the last paint, kept while the graph, the
	// area and the weights stay the same (a settled animation).
	lay struct {
		g        *Graph
		o        layoutKey
		nodeW    []float64
		linkW    []float64
		l        Layout
		measured bool
	}
	path ui.Path // a band's shape, its memory reused

	// icons draws the application icons of the 进程 column (the page's).
	icons *procicon.Cache
}

// topoIconSize is the edge of a process node's icon, in DIPs.
const topoIconSize = 14

// topologyCaptureChains replaces the internal LANFLOW-MITM-* chain on
// folded capture connections with the paired return leg's real chain.
func topologyCaptureChains(conns []model.Connection) []model.Connection {
	var out []model.Connection
	for i, cn := range conns {
		if !cn.CaptureLeg || len(cn.CaptureReturnChains) == 0 {
			continue
		}
		if out == nil {
			out = slices.Clone(conns)
		}
		out[i].Chains = cn.CaptureReturnChains
	}
	if out == nil {
		return conns
	}
	return out
}

// topology draws the 拓扑 view under the header.
func (p *Page) topology(c *ui.Context, active, closed []model.Connection) {
	t, k, s := c.Theme(), env.Tokens(c), env.Sizes(c)
	tp := &p.topo
	lim := tp.limit()
	px := p.e.API.Proxies()
	mainNode := ResolveNode(px, px.MainGroup)
	gk := topoGraphKey{
		gen:        p.gen,
		lang:       i18n.Lang(),
		query:      p.query,
		mainGroup:  px.MainGroup,
		mainNode:   mainNode,
		byTotal:    tp.byTotal,
		withClosed: tp.withClosed,
		byPort:     tp.byPort,
		limit:      lim,
		activeLen:  len(active),
		closedLen:  len(closed),
	}
	var g *Graph
	if tp.graphOK && tp.graphKey == gk {
		g = tp.graph
	} else {
		src := active
		if tp.withClosed {
			src = append(append(make([]model.Connection, 0, len(active)+len(closed)), active...), closed...)
		}
		conns := p.filter(src)
		conns = topologyCaptureChains(conns)
		if len(conns) == 0 {
			tp.graph, tp.graphKey, tp.graphOK = nil, gk, true
		} else {
			o := Options{
				MaxPerColumn: lim,
				ByTotal:      tp.byTotal == 1,
				ExpandSource: tp.byPort,
				Groups:       GroupSet(px),
				MainGroup:    px.MainGroup,
				MainNode:     mainNode,
				Prev:         tp.graph,
			}
			g = BuildGraph(conns, o)
			tp.graph, tp.graphKey, tp.graphOK = g, gk, true
		}
	}
	if g == nil {
		if strings.TrimSpace(p.query) != "" {
			p.e.Kit.Empty(c, "search", i18n.Tf("没有匹配“%s”的连接", strings.TrimSpace(p.query)), "", nil)
		} else {
			p.e.Kit.Empty(c, "conns", i18n.T("暂无活动连接"), "", nil)
		}
		return
	}
	reduce := c.Preferences().ReduceMotion

	colors := p.topoColors(t, g)
	var sizes topoText
	sizes.label, _ = env.TextStyle(c, env.TextMini)
	sizes.sub, _ = env.TextStyle(c, env.TextMini)
	// A card on the page's color, as the list's table.
	var m ui.Element
	env.Card(c).Grow(1).MinHeight(0).Clip().Margin(0, s.PagePad, s.PagePad, s.PagePad).Children(func() {
		m = ui.Box(c.Key("topology")).Grow(1).FillWidth().Clip().Label(i18n.T("网络拓扑")).Description(topoDescription(g))
	})
	// Hover and click use the geometry of the last paint.
	tp.hover.node, tp.hover.link = -1, -1
	if x, y, over := m.PointerPosition(); over && len(tp.layout.Boxes) == len(g.Nodes) {
		ni, li := tp.layout.Hit(x+tp.area.X, y+tp.area.Y)
		tp.hover.node, tp.hover.link = ni, li
		switch {
		case ni >= 0:
			n := g.Nodes[ni]
			tip := n.Label + " · " + topoStats(n.Count, n.UpSpeed, n.DownSpeed, n.Upload+n.Download)
			if n.Filter != "" {
				tip += i18n.T(" · 点击在列表中查看")
				m.Cursor(ui.CursorPointer)
				if m.Clicked() {
					p.showInList(n.Filter)
				}
			}
			m.Tooltip(env.Shown(tip))
		case li >= 0:
			l := g.Links[li]
			m.Tooltip(env.Shown(g.Nodes[l.From].Label + " → " + g.Nodes[l.To].Label + " · " + topoStats(l.Count, l.UpSpeed, l.DownSpeed, l.Upload+l.Download)))
		}
	}
	// The widths ease in the paint, from the frame's time: an animation
	// frame paints again without building the view, so easing here keeps
	// moving between builds.
	m.Draw(func(pt *ui.Painter, r ui.Rect) {
		nodeW, linkW, moving := tp.smooth(g, pt.Now(), reduce)
		tp.draw(pt, r, k, colors, sizes, g, nodeW, linkW)
		if moving {
			pt.AnimationFrameRate(topoFPS)
		}
	})
}

// topoColors are the colors of the graph's routes: the list's, its nodes
// first and in its order, so that a node has one color in both views.
func (p *Page) topoColors(t *ui.Theme, g *Graph) map[string]ui.Color {
	return env.RouteColorsFor(t, p.exits, slices.Concat(p.nodes, g.Routes)...)
}

// showInList switches to the list view filtered to q.
func (p *Page) showInList(q string) {
	p.query = q
	p.view = 0
	if p.topo.withClosed && p.tab == 1 {
		return
	}
	p.tab = 0
}

// limit is how many nodes a column shows, fewer in a short box.
func (tp *topology) limit() int {
	if tp.area.H <= 0 {
		return defaultMaxPerColumn
	}
	n := int((tp.area.H - topoHeaderH - 2*topoPad) / (topoMinH + topoGap + 6))
	return max(3, min(defaultMaxPerColumn, n))
}

// smooth eases the shown weights towards the graph's and returns them,
// and whether they are still moving.
func (tp *topology) smooth(g *Graph, now time.Time, reduce bool) (nodes, links []float64, moving bool) {
	if cap(tp.nodeBuf) < len(g.Nodes) {
		tp.nodeBuf = make([]float64, len(g.Nodes))
	} else {
		tp.nodeBuf = tp.nodeBuf[:len(g.Nodes)]
	}
	if cap(tp.linkBuf) < len(g.Links) {
		tp.linkBuf = make([]float64, len(g.Links))
	} else {
		tp.linkBuf = tp.linkBuf[:len(g.Links)]
	}
	nodes, links = tp.nodeBuf, tp.linkBuf
	snap := reduce || tp.shown == nil
	if tp.shown == nil {
		tp.shown = make(map[topoWeightKey]topoWeight, len(g.Nodes)+len(g.Links))
	}
	k := 1.0
	if !snap {
		dt := now.Sub(tp.last)
		if dt < 0 || dt > 120*time.Millisecond {
			dt = 120 * time.Millisecond
		}
		k = 1 - math.Exp(-float64(dt)/float64(topoEase))
	}
	tp.last = now
	tp.shownSeq++
	seq := tp.shownSeq
	settle := g.Total * topoSettle
	if settle <= 0 {
		settle = 1e-6
	}
	step := func(key topoWeightKey, target float64) float64 {
		w, ok := tp.shown[key]
		cur := w.val
		if !ok || snap {
			cur = target
		} else {
			cur += (target - cur) * k
			if math.Abs(target-cur) > settle {
				moving = true
			} else {
				cur = target
			}
		}
		tp.shown[key] = topoWeight{val: cur, seq: seq}
		return cur
	}
	for i, n := range g.Nodes {
		key := topoWeightKey{c1: n.Column, k1: n.Key}
		nodes[i] = step(key, n.Weight)
	}
	for i, l := range g.Links {
		from, to := g.Nodes[l.From], g.Nodes[l.To]
		key := topoWeightKey{isLink: true, c1: from.Column, k1: from.Key, c2: to.Column, k2: to.Key}
		links[i] = step(key, l.Weight)
	}
	for key, w := range tp.shown {
		if w.seq != seq {
			delete(tp.shown, key)
		}
	}
	return nodes, links, moving
}

// routeColor is the colour of the traffic leaving through route, as the
// overview and the statistics give it (env.RouteColorsFor).
func routeColor(route string, colors map[string]ui.Color, k *env.TokenSet) ui.Color {
	if route != "" {
		key, _, _ := env.CanonicalRoute(route)
		if col, ok := colors[key]; ok {
			return col
		}
	}
	return k.Muted
}

// legibleAlpha is the least alpha from a on at which col over ground is told
// from it at 3:1; 1 where none does.
func legibleAlpha(col, ground ui.Color, a float32) float32 {
	for ; a < 1; a += 0.05 {
		if procicon.Contrast(col.Alpha(a).Over(ground), ground) >= 3 {
			return a
		}
	}
	return 1
}

// topoText are the sizes of the labels' two lines.
type topoText struct{ label, sub float32 }

// draw paints the graph in r.
func (tp *topology) draw(pt *ui.Painter, r ui.Rect, k *env.TokenSet, colors map[string]ui.Color, sizes topoText, g *Graph, nodeW, linkW []float64) {
	tp.area = r
	if r.W < 120 || r.H < 60 {
		tp.layout = Layout{}
		return
	}
	// The last column's labels sit to the right of its bars.
	lastLabelW := float32(math.Min(150, float64(r.W)*0.17))
	lo := LayoutOptions{
		X: r.X + topoPadX, Y: r.Y + topoPad + topoHeaderH,
		W: r.W - 2*topoPadX - lastLabelW, H: r.H - 2*topoPad - topoHeaderH,
		NodeW: topoNodeW, Gap: topoGap, MinH: topoMinH,
		NodeWeights: nodeW, LinkWeights: linkW,
	}
	l := tp.layoutGraph(g, lo)
	lit := l.Highlight(g, tp.hover.node, tp.hover.link)
	tp.layout = l
	hovering := tp.hover.node >= 0 || tp.hover.link >= 0
	step := (lo.W - topoNodeW) / float32(numColumns-1)
	labelW := step - topoNodeW - 2*topoLabelGap

	// Column headers.
	for c := Column(0); c < numColumns; c++ {
		pt.RichText(l.ColumnX[c], r.Y+topoPad, 0, ui.Span{Text: i18n.T(columnTitles[c]), Size: sizes.label, Weight: 600, Color: k.Muted})
	}
	// Bands, dim ones first so lit ones draw over them.
	for pass := 0; pass < 2; pass++ {
		for _, b := range l.Bands {
			if (pass == 0) == b.Highlight {
				continue
			}
			col := routeColor(g.Links[b.Link].Route, colors, k)
			alpha := float32(env.FadeBand)
			switch {
			case b.Highlight:
				alpha = env.FadeBandLit
			case b.Dim:
				alpha = env.FadeBandDim
			}
			// Under increased contrast a band that is not faded away shows.
			if k.OutlineWidth > 0 && !b.Dim {
				alpha = legibleAlpha(col, k.Card, alpha)
			}
			pt.FillPath(bandPath(&tp.path, b), col.Alpha(alpha))
		}
	}
	// Nodes and labels.
	for _, b := range l.Boxes {
		n := g.Nodes[b.Node]
		col := k.Text.Alpha(env.FadeBar)
		if n.Column == ColNode {
			col = routeColor(n.Route, colors, k)
		}
		if n.Other {
			col = k.Muted.Alpha(env.FadeBarFolded)
		}
		textCol, subCol := k.Text, k.Muted
		dim := hovering && !lit[b.Node]
		if dim {
			col = col.Alpha(env.FadeBarDim) // the words are not faded
		} else if lit[b.Node] && b.Node == tp.hover.node {
			pt.Fill(ui.Rect{X: b.X - 2, Y: b.Y - 2, W: b.W + 4, H: b.H + 4}, col.Alpha(env.FadeBarGlow), 4)
		}
		pt.Fill(ui.Rect{X: b.X, Y: b.Y, W: b.W, H: b.H}, col, 2)
		maxW := labelW
		if n.Column == ColDest {
			maxW = lastLabelW - topoLabelGap - 4
		}
		if maxW < 24 {
			continue
		}
		x := b.X + b.W + topoLabelGap
		// A process node's label starts with its application icon when
		// the bar is tall enough and the label keeps room for a name.
		icon := n.Column == ColProcess && !n.Other && !strings.HasPrefix(n.Key, "\x00") && tp.icons != nil &&
			b.H >= topoIconSize && maxW >= topoIconSize+topoLabelGap+24
		if icon {
			maxW -= topoIconSize + topoLabelGap
		}
		label := ui.Span{Text: tp.elided(pt, n.Label, maxW, sizes.label, 500, n.Column == ColNode), Size: sizes.label, Weight: 500, Color: textCol}
		// Measure label once (both width and height) instead of twice per node.
		lw, lh := pt.MeasureText(0, label)
		sub := ""
		if b.H >= lh*2+2 {
			var short string
			sub, short = topoSub(n, tp.byTotal == 1)
			if tp.elided(pt, sub, maxW, sizes.sub, 400, false) != sub {
				sub = short
			}
		}
		y := b.Y + (b.H-lh)/2
		var sw, sh float32
		var subSpan ui.Span
		if sub != "" {
			subSpan = ui.Span{Text: tp.elided(pt, sub, maxW, sizes.sub, 400, false), Size: sizes.sub, Color: subCol}
			sw, sh = pt.MeasureText(0, subSpan)
			y = b.Y + (b.H-lh-sh)/2
		}
		// A translucent halo keeps the text legible where bands run
		// under it.
		hw := lw
		if sw > hw {
			hw = sw
		}
		if icon {
			hw += topoIconSize + topoLabelGap
		}
		if hw > 0 {
			pt.Fill(ui.Rect{X: x - 3, Y: y - 1, W: hw + 6, H: lh + sh + 2}, k.Card.Alpha(env.FadeHalo), 3)
		}
		if icon {
			tp.icons.Paint(pt, n.Path, ui.Rect{X: x, Y: y + (lh-topoIconSize)/2, W: topoIconSize, H: topoIconSize})
			if dim {
				pt.Fill(ui.Rect{X: x, Y: y + (lh-topoIconSize)/2, W: topoIconSize, H: topoIconSize}, k.Card.Alpha(env.FadeIcon), 0)
			}
			x += topoIconSize + topoLabelGap
		}
		pt.RichText(x, y, 0, label)
		if sub != "" {
			pt.RichText(x, y+lh, 0, subSpan)
		}
	}
}

// topoSub is the second line of a node: its connections and traffic, and the
// traffic alone for where there is no room for both.
func topoSub(n Node, byTotal bool) (full, short string) {
	short = env.FmtSpeed(n.UpSpeed + n.DownSpeed)
	if byTotal {
		short = env.FmtBytes(n.Upload + n.Download)
	}
	return i18n.Tn(n.Count, "%d 个连接 · %s", n.Count, short), short
}

// topoStats is the tooltip's figures.
func topoStats(count int, up, down, total int64) string {
	return i18n.Tn(count, "%d 个连接 · ↓ %s ↑ %s · 共 %s", count, env.FmtSpeed(down), env.FmtSpeed(up), env.FmtBytes(total))
}

// topoDescription describes the graph to assistive technology.
func topoDescription(g *Graph) string {
	var b strings.Builder
	b.WriteString(i18n.Tn(len(g.Paths), "%d 个连接的流向，从来源经进程、规则、代理组、节点到目标。", len(g.Paths)))
	var nodes []string
	for _, ni := range g.Columns[ColNode] {
		n := g.Nodes[ni]
		nodes = append(nodes, i18n.Tn(n.Count, "%s · %d 个连接", n.Label, n.Count))
	}
	if len(nodes) > 0 {
		b.WriteString(i18n.Tf("节点：%s", strings.Join(nodes, i18n.T("、"))))
	}
	return b.String()
}

// layoutKey is LayoutOptions without the weights.
type layoutKey struct{ x, y, w, h, nodeW, gap, minH float32 }

// layoutGraph is LayoutGraph, reusing the last layout while nothing it
// depends on changed.
func (tp *topology) layoutGraph(g *Graph, o LayoutOptions) Layout {
	ly := &tp.lay
	key := layoutKey{o.X, o.Y, o.W, o.H, o.NodeW, o.Gap, o.MinH}
	if ly.measured && ly.g == g && ly.o == key && slices.Equal(ly.nodeW, o.NodeWeights) && slices.Equal(ly.linkW, o.LinkWeights) {
		return ly.l
	}
	ly.l = LayoutGraph(g, o)
	ly.g, ly.o, ly.measured = g, key, true
	ly.nodeW = append(ly.nodeW[:0], o.NodeWeights...)
	ly.linkW = append(ly.linkW[:0], o.LinkWeights...)
	return ly.l
}

// bandPath is the filled shape of a band: two cubic curves whose control
// points sit at the middle x, as bandX and bandY compute them. It is
// built in p, whose memory each band reuses.
func bandPath(p *ui.Path, b Band) *ui.Path {
	xm := (b.X0 + b.X1) / 2
	return p.Reset().MoveTo(b.X0, b.Y0).
		CubeTo(xm, b.Y0, xm, b.Y2, b.X1, b.Y2).
		LineTo(b.X1, b.Y3).
		CubeTo(xm, b.Y3, xm, b.Y1, b.X0, b.Y1).
		Close()
}

// elideKey is what an elided label depends on.
type elideKey struct {
	s      string
	maxW   int
	size   int
	weight int
	middle bool
}

// elided shortens s with an ellipsis to fit maxW, caching the result: for
// the node names, which stay while their widths change little. A proxy's name
// loses its middle, any other its end.
func (tp *topology) elided(pt *ui.Painter, s string, maxW, size float32, weight int, middle bool) string {
	s = env.Shown(s)
	key := elideKey{s, int(maxW), int(size), weight, middle}
	if v, ok := tp.elide[key]; ok {
		return v
	}
	if tp.elide == nil || len(tp.elide) > 2000 {
		tp.elide = map[elideKey]string{}
	}
	out := elide(pt, s, maxW, size, weight, middle)
	tp.elide[key] = out
	return out
}

// elide shortens s with an ellipsis to fit maxW, in its middle or at its end.
func elide(pt *ui.Painter, s string, maxW, size float32, weight int, middle bool) string {
	fits := func(x string) bool {
		w, _ := pt.MeasureText(0, ui.Span{Text: x, Size: size, Weight: weight})
		return w <= maxW
	}
	if middle {
		return env.CutMiddle(s, fits)
	}
	out := s
	if !fits(s) {
		rs := []rune(s)
		lo, hi := 0, len(rs)
		for lo < hi {
			mid := (lo + hi + 1) / 2
			if fits(string(rs[:mid]) + "…") {
				lo = mid
			} else {
				hi = mid - 1
			}
		}
		out = string(rs[:lo]) + "…"
	}
	return out
}
