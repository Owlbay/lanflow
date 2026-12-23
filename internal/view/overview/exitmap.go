package overview

import (
	"math"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// Map geometry (docs/design.md §5.1 「出口地图规则」).
const (
	// mapMinHeight is the least height of the map: the horizon, the exits
	// under it and their labels.
	mapMinHeight = 150
	arcSamples   = 48
	arcWidth     = 2.0
	destWidth    = 1.0
	// The light that runs along a route once it is connected: a piece of the
	// line dotLength long and a little thicker.
	dotWidth  = 3.0
	dotLength = 22.0
	// A route's dot runs flowPasses times, flowPass each, and stops.
	flowPass   = 2400 * time.Millisecond
	flowPasses = 2
	// flowFresh is how long after connecting a map that comes up still shows
	// the dots; later the connection is old news.
	flowFresh = 10 * time.Second
	// dimmed is how much of the other lines shows while a row of the list
	// points at one.
	dimmed = 0.15
	// Markers, their edge in the card's color, and the gap to the label.
	markRadius = 4.0
	markEdge   = 1.5
	destRadius = 2.5
	labelGap   = 8.0
	labelEdge  = 3.0 // the stroke under the glyphs, half of it outside them
	// glideDur is how long an exit marker and the view take to move to a
	// new city after a node switch (docs/design.md §5.1 切换节点).
	glideDur = 500 * time.Millisecond
	// Destination countries (docs/exit-map.md §4 layer B): at most maxDests
	// per route, kept destKeep after their last connection closed so the
	// view does not jump at every short request; recomputed every destEvery.
	maxDests  = 3
	destKeep  = 8 * time.Second
	destEvery = time.Second
	// How far from a line or an exit a click still counts; a finger needs
	// more.
	hitRadius      = 7.0
	hitRadiusTouch = env.TouchSize / 2
)

// flow is what the map keeps of a route from frame to frame.
type flow struct {
	// The displayed exit glides from `from` to `to` after a node switch.
	at, from, to model.Place
	hasAt        bool
	moveStart    time.Time

	arc arc // the route's arc of the last frame, its memory reused
}

// flowRuns is when the dots of the connection under way left 「你」.
type flowRuns struct {
	session time.Time // when the core started; tells one connection from the next
	start   time.Time // when all of them left together
	started bool
	main    string // the exit of the main route
	// The groups' exits, group by group: groups that share one are a single
	// line, and still each may leave it for another.
	groups map[string]groupExit
}

// groupExit is the exit a group was last drawn with, and when it changed to
// it, zero if it has had no other since it is on the map.
type groupExit struct {
	node  string
	moved time.Time
}

// begin notes the connection a frame draws routes for, and starts the dots
// when it is a new one: another than the last frame's, or, for a map that was
// not shown before, one that is fresh.
func (fr *flowRuns) begin(session, now time.Time, fresh bool) {
	if fr.started && fr.session.Equal(session) {
		return
	}
	next := flowRuns{session: session, started: true, groups: map[string]groupExit{}}
	if fr.started || fresh {
		next.start = now
	}
	*fr = next
}

// run returns how far the route's dot is along its line, false when it does
// not run. All dots leave as the connection comes up; when the exit of a group
// changes, the dot to its new one leaves again, alone. A group that only
// appears later, with its first request, draws no attention to itself.
func (fr *flowRuns) run(r route, now time.Time) (float32, bool) {
	// Another group may have become the main one, as in global mode.
	mainMoved := r.Main && fr.main != "" && fr.main != r.Node
	if r.Main {
		fr.main = r.Node
	}
	start := fr.start
	for _, g := range r.Groups {
		last, known := fr.groups[g]
		if known && last.node != r.Node || mainMoved && g == r.Group {
			last.moved = now
		}
		last.node = r.Node
		fr.groups[g] = last
		if last.moved.After(start) {
			start = last.moved
		}
	}
	el := now.Sub(start)
	if el < 0 || el >= flowPasses*flowPass {
		return 0, false
	}
	return easeInOut(float32(el%flowPass) / float32(flowPass)), true
}

// keep forgets the groups that have no route any more.
func (fr *flowRuns) keep(exits []model.ExitRoute) {
	for g := range fr.groups {
		if !slices.ContainsFunc(exits, func(r model.ExitRoute) bool { return r.Group == g }) {
			delete(fr.groups, g)
		}
	}
}

// place returns where to draw the exit now and whether it is still
// moving. A new target starts a glide from the current position; with
// reduced motion the marker jumps.
func (f *flow) place(target model.Place, now time.Time, reduce bool) (model.Place, bool) {
	if !f.hasAt || reduce {
		f.at, f.to, f.hasAt = target, target, true
		f.moveStart = time.Time{}
		return f.at, false
	}
	if !samePlace(target, f.to) {
		f.from, f.to, f.moveStart = f.at, target, now
	}
	el := now.Sub(f.moveStart)
	if f.moveStart.IsZero() || el >= glideDur {
		f.at = f.to
		return f.at, false
	}
	f.at = lerpPlace(f.from, f.to, float64(easeInOut(float32(el)/float32(glideDur))))
	return f.at, true
}

func samePlace(a, b model.Place) bool {
	return a.City == b.City && a.Country == b.Country && a.Lat == b.Lat && a.Lon == b.Lon
}

// lerpPlace interpolates between two places along the shorter way round.
func lerpPlace(a, b model.Place, k float64) model.Place {
	lon := unwrap(b.Lon, a.Lon)
	return model.Place{Country: b.Country, City: b.City, Lat: a.Lat + (b.Lat-a.Lat)*k, Lon: normLon(a.Lon + (lon-a.Lon)*k)}
}

func unwrap(lon, around float64) float64 {
	for lon-around > 180 {
		lon -= 360
	}
	for lon-around < -180 {
		lon += 360
	}
	return lon
}

func normLon(lon float64) float64 {
	return math.Mod(lon+540, 360) - 180
}

func easeInOut(t float32) float32 {
	if t < .5 {
		return 4 * t * t * t
	}
	return 1 - float32(math.Pow(float64(-2*t+2), 3))/2
}

// ---- the card ----

// exitCard is the map without its routes, which routeCard lists beside it.
func (p *Page) exitCard(c *ui.Context, st model.Status, rs []route, grow float32) {
	env.Card(c).Clip().Grow(grow).Basis(0).MinWidth(mapMinWidth).Children(func() {
		p.exitMap(c, st, rs)
	})
}

// exitsCard is the 出口 card: the map, fading into the routes under it. A row
// the pointer or a finger is on dims the other lines.
func (p *Page) exitsCard(c *ui.Context, st model.Status, rs []route) ui.Element {
	return env.Card(c).Clip().Children(func() {
		p.exitMap(c, st, rs)
		p.routeRows(c, st, rs, true)
	})
}

// exitMap is the card's title over the map, which takes the height left.
func (p *Page) exitMap(c *ui.Context, st model.Status, rs []route) {
	k, s := env.Tokens(c), env.Sizes(c)
	run := st.Core == model.CoreRunning
	direct := st.Mode == model.ModeDirect
	you, guessed := p.youPlace()
	var dests map[string][]dest
	if run && !direct {
		dests = p.destinations(rs, st.Mode, time.Now())
	}
	p.mu.Lock()
	probing := p.probing
	p.mu.Unlock()
	ui.Row(c).Shrink(0).Gap(8).AlignItems(ui.Center).MinHeight(s.Control).Padding(12, 14, 0, s.CardPadWide).Children(func() {
		env.OneLine(c, env.Text(c, env.TextCaption, i18n.T("出口"))).TextColor(k.Muted)
		if guessed {
			p.youUnknown(c)
		}
		ui.Spacer(c)
		if run && !direct {
			label := i18n.T("实测出口")
			if probing {
				label = i18n.T("实测中…")
			}
			b := env.Button(c, env.Btn{
				Kind: env.Secondary, OnCard: true, Icon: "locate", Label: label, IconOnly: p.e.Phone,
				Busy: probing, Disabled: probing, OnClick: p.probe,
			})
			if !p.e.Touch {
				b.Tooltip(i18n.T("经各出口访问 Cloudflare trace，测出真实出口位置"))
			}
		}
	})
	p.mapBox(c, rs, dests, you, guessed, run, direct).MinHeight(mapMinHeight)
}

// mapBox is the globe itself: it turns under a drag, zooms with the wheel
// or a pinch, and a click on a route opens its connections. The card
// (exitMap) and the phone's 地图 (PhoneMap) draw it, before the rows of the
// routes (routeRows), which say which line to bring out.
func (p *Page) mapBox(c *ui.Context, rs []route, dests map[string][]dest, you *model.Place, guessed, run, direct bool) ui.Element {
	m := ui.Box(c).Grow(1).Label(i18n.T("出口地图")).Description(p.desc.get(you, rs, dests))
	p.view.lit = "" // until the rows, built next, say otherwise
	// The globe turns under a drag and keeps turning after a fling;
	// the wheel or a pinch zooms about the pointer; a double click
	// brings the framing of the exits back.
	now := c.Now()
	reduce := c.Preferences().ReduceMotion
	m.HandleInput(func(ev ui.InputEvent) bool {
		switch ev.Kind {
		case ui.InputScroll:
			if ev.Momentum {
				return true
			}
			step := float64(ev.DY)
			if !ev.Precise {
				step *= 12 // a notch of the wheel
			}
			p.view.zoomAt(math.Exp(-step*wheelZoom), ev.X, ev.Y)
			return true
		case ui.InputZoom:
			p.view.zoomAt(float64(ev.Scale), ev.X, ev.Y)
			return true
		}
		return false
	})
	m.Children(func() { p.zoomButtons(c, m, reduce) })
	dx, dy, held := m.Dragged()
	dragged := p.view.dragDist > dragSlop // this press turned the globe: no click
	if held {
		if dx != 0 || dy != 0 {
			p.view.drag(dx, dy)
		}
	} else {
		p.view.dragDist = 0
	}
	if vx, vy, ok := m.DragEnded(); ok {
		p.view.fling(vx, vy, now, reduce)
	}
	if m.DoubleClicked() {
		p.view.recenter(now, reduce)
	}
	cursor := ui.CursorGrab
	if held {
		cursor = ui.CursorGrabbing
	}
	// Clicking an arc or exit opens the connections page filtered
	// to that route (docs/exit-map.md §4 layer D).
	if run && !direct && !held && len(p.hits) > 0 {
		if x, y, over := m.PointerPosition(); over {
			if g := p.hitRoute(x, y); g != "" {
				q := g
				for _, r := range rs {
					if r.Group == g {
						q = r.connsQuery()
					}
				}
				cursor = ui.CursorPointer
				m.Tooltip(i18n.Tf("查看经 %s 的连接", q))
				if !dragged && m.Clicked() {
					p.e.Navigate(env.Conns, q)
				}
			}
		}
	}
	m.Cursor(cursor)
	p.drawMap(c, m, rs, dests, you, guessed, run && !direct, p.e.API.Status().StartedAt)
	return m
}

// zoomButtons are the buttons in the top right corner of the map, over the sky
// (toasts come up in the page's bottom left): in, out, back to the framing of
// the exits, and the whole sphere. With a pointer they show while it is over
// the map or the focus is in them; a phone has none, there fingers pinch and
// turn the globe, and a double tap brings the framing back.
func (p *Page) zoomButtons(c *ui.Context, m ui.Element, reduce bool) {
	if p.e.Phone {
		return
	}
	g := env.IconGroup(c, func() {
		button := func(icon, label string, fn func()) ui.Element {
			return env.Button(c.Key("zoom:"+label), env.Btn{Kind: env.Plain, IconOnly: true, Icon: icon, Label: label, OnClick: fn})
		}
		button("plus", i18n.T("放大"), func() { p.view.zoomBy(buttonZoom) })
		button("", i18n.T("缩小"), func() { p.view.zoomBy(1 / buttonZoom) }).Children(func() { p.minus(c) })
		if button("locate", i18n.T("复位视角"), nil).Clicked() {
			p.view.recenter(c.Now(), reduce)
		}
		button("proxies", i18n.T("地球全景"), func() { p.view.zoomTo(1) })
	}).Absolute().Right(14).Top(4)
	if !p.e.Touch {
		shown := float32(0)
		if m.Hovered() || g.FocusWithin() {
			shown = 1
		}
		g.Opacity(g.AnimateTo("shown", shown, env.MotionCheck))
	}
}

// minus is the icon of 缩小, which Kit has not: the bar of 放大's cross.
func (p *Page) minus(c *ui.Context) {
	size := env.Sizes(c).Icon
	col := env.Tokens(c).Nav
	ui.Box(c).Size(size, size).AccessHidden(true).Draw(func(pt *ui.Painter, r ui.Rect) {
		u := r.W / 16 // the icons' grid
		pt.Line(r.X+3*u, r.Y+8*u, r.X+13*u, r.Y+8*u, 1.4*u, col)
	})
}

func (p *Page) probe() {
	p.mu.Lock()
	p.probing = true
	p.mu.Unlock()
	p.e.Run(func() error {
		err := p.e.API.ProbeExits()
		p.mu.Lock()
		p.probing = false
		p.mu.Unlock()
		return err
	}, "")
}

// exitDraw is an exit of this frame: its route, where its marker glides,
// and where that is on the screen.
type exitDraw struct {
	r         route
	place     model.Place
	f         *flow
	vec       vec3
	x, y, vis float32
}

// drawMap paints the globe with its land, then 「你」, the exits and the lines
// between them along great circles, and those to the destination countries;
// what lies behind the horizon is hidden. A still map asks for no frame: only
// the dots of a new connection, a marker or the view on its way, and a globe
// flung round do.
func (p *Page) drawMap(c *ui.Context, box ui.Element, rs []route, dests map[string][]dest, you *model.Place, guessed, live bool, session time.Time) {
	fr := mapFrame{
		k: env.Tokens(c), t: c.Theme(), b: &p.view.buf,
		live: live, you: you, guessed: guessed, dests: dests,
	}
	size, _ := env.TextStyle(c, env.TextCaption)
	_, bold := env.TextStyle(c, env.TextSection)
	_, plain := env.TextStyle(c, env.TextBodyStrong)
	edge := ui.NewTextStroke(labelEdge, fr.k.Card)
	fr.exitLabel = ui.Span{Size: size, Weight: bold, Color: fr.k.Text, Stroke: edge}
	fr.youLabel = ui.Span{Size: size, Weight: plain, Color: fr.k.Muted, Stroke: edge}
	reduce := c.Preferences().ReduceMotion
	// Behind another app's window the dots would cost frames nobody watches.
	dots := live && !reduce && c.WindowActive()
	fresh := time.Since(session) < flowFresh
	box.Draw(func(pt *ui.Painter, r ui.Rect) {
		p.hits = p.hits[:0]
		p.hitOrigin = [2]float32{r.X, r.Y}
		if r.W < 40 || r.H < 40 {
			return
		}
		now := pt.Now()
		moving := false
		b := fr.b
		b.reset()
		// Exits glide to their new city; the view is framed around where
		// they are going.
		for _, rt := range rs {
			f := p.flows[rt.Group]
			if f == nil {
				f = &flow{}
				p.flows[rt.Group] = f
			}
			if rt.place == nil {
				f.hasAt = false
				continue
			}
			b.fit = append(b.fit, *rt.place)
			for _, d := range dests[rt.Group] {
				b.fitDests = append(b.fitDests, d.place)
			}
			pl, gliding := f.place(*rt.place, now, reduce)
			moving = moving || gliding
			b.exits = append(b.exits, exitDraw{r: rt, place: pl, f: f, vec: placeVec(pl)})
		}
		center := model.Place{Lat: 30, Lon: 120}
		if you != nil {
			center = *you
		} else if len(b.fit) > 0 {
			center = b.fit[0]
		}
		_, gliding := p.view.fit(b.fitMemo.fit(center, b.fit, b.fitDests, r.W, r.H), now, reduce)
		moving = p.view.coast(now) || gliding || moving

		b.clip = ui.Rect{X: r.X - clipMargin, Y: r.Y - clipMargin, W: r.W + 2*clipMargin, H: r.H + 2*clipMargin}
		fr := fr
		fr.pt, fr.r, fr.g, fr.now, fr.exits = pt, r, p.view.proj(r.X, r.Y), now, b.exits
		fr.lit = p.view.lit
		if live && you != nil && len(b.exits) > 0 {
			p.view.runs.begin(session, now, fresh)
			fr.lines = true
			fr.dots = dots
		}
		pt.Clip(r, 0, func() {
			p.ground.draw(pt, b, r, fr.g, p.land.outline(), fr.k)
			p.drawDests(&fr)
			moving = p.drawRoutes(&fr) || moving
			p.drawLabels(&fr)
		})
		switch {
		case !moving:
		case p.e.Mobile:
			pt.AnimationFrameRate(30) // the battery matters more there
		default:
			// The display's own rate (120 on ProMotion) adds nothing visible.
			pt.AnimationFrameRate(60)
		}
	})
}

// mapFrame is what the parts of a frame of the map share.
type mapFrame struct {
	k                   *env.TokenSet
	t                   *ui.Theme
	b                   *globeBuffers
	live                bool // the core runs and sends traffic through nodes
	you                 *model.Place
	guessed             bool
	dests               map[string][]dest
	exitLabel, youLabel ui.Span // but for the text

	pt    *ui.Painter
	r     ui.Rect
	g     globeProj
	now   time.Time
	exits []exitDraw
	lit   string // the route to bring out, "" for all
	lines bool   // the routes have both ends
	dots  bool   // the dots may run
}

// shows is the opacity of what belongs to a route.
func (fr *mapFrame) shows(group string) float32 {
	if fr.lit == "" || fr.lit == group {
		return 1
	}
	return dimmed
}

// drawDests projects the exits, then draws the destination countries of
// their routes: a thin dashed great circle from the exit to the country's
// representative city, fainter once no connection is left, and a small ring
// there.
func (p *Page) drawDests(fr *mapFrame) {
	pt, b, g := fr.pt, fr.b, fr.g
	for i := range fr.exits {
		ed := &fr.exits[i]
		ed.x, ed.y, ed.vis = g.project(ed.vec)
		b.cities[ed.place.City] = true
		if ed.vis > 0 {
			b.reserve(ed.x, ed.y, markRadius+markEdge)
		}
	}
	n := 0
	for _, ed := range fr.exits {
		col := routeColor(ed.r, fr.t)
		for _, d := range fr.dests[ed.r.Group] {
			if d.place.Country == ed.place.Country {
				continue
			}
			dv := placeVec(d.place)
			alpha := float32(0.3)
			if d.conns == 0 {
				alpha = 0.14
			}
			if n >= len(b.destArcs) {
				b.destArcs = append(b.destArcs, arc{})
			}
			da := &b.destArcs[n]
			n++
			da.build(g, ed.vec, dv, arcLift(ed.vec, dv, 0)*0.6, destSamples)
			da.dashed(pt, b, destWidth, over(fr.k.Sea, col.Alpha(alpha*fr.shows(ed.r.Group))))
			if x, y, vis := g.project(dv); vis > 0 && !b.cities[d.place.City] {
				b.cities[d.place.City] = true
				b.destMarks = append(b.destMarks, destMark{x, y, vis, d.place.City})
				b.reserve(x, y, destRadius+markEdge)
			}
		}
	}
	for _, m := range b.destMarks {
		p.mark(fr, m.x, m.y, destRadius, fr.k.Muted, m.vis)
		pt.Fill(circle(m.x, m.y, destRadius-1), fr.k.Card.Alpha(m.vis), destRadius-1)
	}
}

// drawRoutes draws the line of each route from 「你」 to its exit and, for a
// new connection, the dot along it; it reports whether one runs.
func (p *Page) drawRoutes(fr *mapFrame) bool {
	if !fr.lines {
		return false
	}
	b := fr.b
	yv := placeVec(*fr.you)
	running := false
	for i := range fr.exits {
		ed := &fr.exits[i]
		n := b.seen[ed.place.City]
		b.seen[ed.place.City] = n + 1
		a := &ed.f.arc
		a.build(fr.g, yv, ed.vec, arcLift(yv, ed.vec, n), arcSamples)
		ex, ey := ed.x, ed.y
		if ed.vis <= 0 {
			ex, ey = hidden[0], hidden[1]
		}
		p.addHit(ed.r.Group, a, ex, ey)
		col, shows := routeColor(ed.r, fr.t), fr.shows(ed.r.Group)
		a.stroke(fr.pt, b, arcWidth, col, shows)
		at, runs := p.view.runs.run(ed.r, fr.now)
		if !runs || !fr.dots {
			continue
		}
		running = true
		if a.length <= 0 {
			continue
		}
		// It grows out of 「你」 and runs into the exit.
		long := dotLength / a.length
		head := at * (1 + long)
		if a.trace(b, head-long, head) {
			// Darker than the line on a light map, lighter on a dark one.
			fr.pt.StrokePath(&b.path, dotWidth, over(col, fr.k.Text.Alpha(0.35)).Alpha(shows))
		}
	}
	return running
}

// drawLabels draws the markers of 「你」 and the exits, then every label where
// it is clear of the others: you first, then the exits, and the destination
// countries, which give way.
func (p *Page) drawLabels(fr *mapFrame) {
	b, r := fr.b, fr.r
	var x, y, vis float32
	if fr.you != nil {
		if x, y, vis = fr.g.project(placeVec(*fr.you)); vis > 0 {
			b.reserve(x, y, markRadius+markEdge)
			p.mark(fr, x, y, markRadius, fr.k.Text, vis)
		}
	}
	for _, ed := range fr.exits {
		if ed.vis > 0 {
			p.mark(fr, ed.x, ed.y, markRadius, routeColor(ed.r, fr.t), ed.vis)
		}
	}
	// A place near the horizon fades, but its name stays readable.
	faded := func(span ui.Span, text string, vis float32) ui.Span {
		span.Text, span.Color = text, span.Color.Alpha(0.5+0.5*vis)
		return span
	}
	if vis > 0 {
		placeLabel(fr.pt, b, r, x, y, labelGap, faded(fr.youLabel, b.formatYouLabel(fr.you.City, fr.guessed), vis), true)
	}
	// Exits in one city share one label: three 「洛杉矶」 piled on one spot
	// read as noise.
	clear(b.cities)
	for _, ed := range fr.exits {
		if ed.vis <= 0 || b.cities[ed.place.City] {
			continue
		}
		b.cities[ed.place.City] = true
		placeLabel(fr.pt, b, r, ed.x, ed.y, labelGap, faded(fr.exitLabel, ed.place.City, ed.vis), true)
	}
	for _, m := range b.destMarks {
		placeLabel(fr.pt, b, r, m.x, m.y, labelGap, faded(fr.youLabel, m.city, m.vis), false)
	}
}

// mark draws a place: a dot with an edge in the card's color.
func (p *Page) mark(fr *mapFrame, x, y, radius float32, col ui.Color, vis float32) {
	fr.pt.Fill(circle(x, y, radius+markEdge), fr.k.Card.Alpha(vis), radius+markEdge)
	fr.pt.Fill(circle(x, y, radius), col.Alpha(vis), radius)
}

// youUnknown notes, beside the map's title, that the user's own location
// was not measured, the reason in the tooltip: the 「你」 on the map is
// then the time zone's city, not a measurement.
func (p *Page) youUnknown(c *ui.Context) {
	n := p.e.API.NetInfo()
	if n.PublicIPStatus != "failed" {
		return
	}
	tip := i18n.T("地图上的「你」按系统时区推测")
	if n.PublicIPError != "" {
		tip += "\n" + n.PublicIPError
	}
	env.Text(c, env.TextCaption, i18n.T("你的位置：未知")).TextColor(env.Tokens(c).Muted).SingleLine().Shrink(1).Tooltip(tip)
}

// Hidden is called by the shell when the window is hidden or minimized:
// the globe's ground canvas, previous GeoIP generation, click hit arcs
// and transient scratch buffers are dropped and rebuilt when the page
// shows again. The coastlines stay: they are small, and decoded once.
func (p *Page) Hidden() {
	p.ground.release()
	p.dests.prev = nil
	p.hits = nil
	p.view.buf.release()
}

func circle(cx, cy, r float32) ui.Rect { return ui.Rect{X: cx - r, Y: cy - r, W: 2 * r, H: 2 * r} }

// clipMargin is how far past the map's box strokes still draw: past its
// clip, so that no cut shows at its edge.
const clipMargin = 8
