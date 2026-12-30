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
	// The light that runs along a route once it is connected: a piece of the
	// line dotLength long and a little thicker.
	dotWidth  = 3.0
	dotLength = 22.0
	// A route's dot runs flowPasses times, flowPass each, and stops.
	flowPass   = 2400 * time.Millisecond
	flowPasses = 2
	// A group whose exit changes on its own, as a load balancer's, sends a dot
	// to it at most every flowEvery.
	flowEvery = time.Minute
	// flowFresh is how long after connecting a map that comes up still shows
	// the dots; later the connection is old news.
	flowFresh = 10 * time.Second
	// Markers, their edge in the card's color, and the gap to the label.
	markRadius = 4.0
	markEdge   = 1.5
	labelGap   = 8.0
	labelEdge  = 3.0 // the stroke under the glyphs, half of it outside them
	// glideDur is how long an exit marker and the view take to move to a
	// new city after a node switch (docs/design.md §5.1 切换节点).
	glideDur = 500 * time.Millisecond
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
	// The main route's group, and its exit.
	main, mainNode string
	// The groups' exits, group by group: groups that share one are a single
	// line, and still each may leave it for another.
	groups map[string]groupExit
}

// groupExit is the exit a group was last drawn with, what the user had chosen
// for the group (route.picks) as it came to it, and when its dot last left for a
// new exit, zero if none has on this connection. A group without a route, as one
// has whose last request ended, is gone, and its dot's time stays: the next
// request may come a moment later.
type groupExit struct {
	node, pick string
	moved      time.Time
	gone       bool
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
// changes, the dot to its new one leaves again, alone. Changes the user did not
// make, which a group may make all the time, send none within flowEvery of the
// group's last. A group that only appears later, with its first request, draws
// no attention to itself.
func (fr *flowRuns) run(r route, now time.Time) (float32, bool) {
	mainMoved := false
	if r.Main {
		// Another group may have become the main one, as in global mode.
		mainMoved = fr.main != "" && fr.main != r.Group && fr.mainNode != r.Node
		fr.main, fr.mainNode = r.Group, r.Node
	}
	start := fr.start
	for _, g := range r.Groups {
		last, known := fr.groups[g]
		known = known && !last.gone
		if !known || last.node != r.Node {
			pick, since := r.picks[g], fr.start
			if last.moved.After(since) {
				since = last.moved
			}
			// The exit may follow the user's choice only with the next request.
			if known && (last.pick != pick || now.Sub(since) >= flowEvery) {
				last.moved = now
			}
			last.node, last.pick, last.gone = r.Node, pick, false
		}
		if mainMoved && g == r.Group {
			last.moved = now
		}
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

// keep notes which groups have no route any more.
func (fr *flowRuns) keep(exits []model.ExitRoute) {
	for g, last := range fr.groups {
		if !last.gone && !slices.ContainsFunc(exits, func(r model.ExitRoute) bool { return r.Group == g }) {
			last.gone = true
			fr.groups[g] = last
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
	p.mapBox(c, rs, you, guessed, run, direct).MinHeight(mapMinHeight)
}

// mapBox is the globe itself: it turns under a drag, zooms with the wheel
// or a pinch, and a click on a route opens its connections. A finger turns it
// across only: up and down it scrolls the page the map is on. The card
// (exitMap) draws it before the rows of the routes (routeRows), which say
// which line to bring out.
func (p *Page) mapBox(c *ui.Context, rs []route, you *model.Place, guessed, run, direct bool) ui.Element {
	m := ui.Box(c).Grow(1).Label(i18n.T("出口地图")).Description(p.desc.get(you, rs, p.e.Touch))
	p.view.lit = "" // until the rows, built next, say otherwise
	// The globe turns under a drag and keeps turning after a fling;
	// the wheel or a pinch zooms about the pointer; a double click
	// brings the framing of the exits back.
	now := c.Now()
	reduce := c.Preferences().ReduceMotion
	m.HandleInput(func(ev ui.InputEvent) bool {
		switch ev.Kind {
		case ui.InputScroll:
			if p.e.Touch && ev.Precise {
				return false // a finger's: it scrolls the page
			}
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
	vx, vy, flung := m.DragEnded()
	if p.e.Touch {
		dx, dy = p.view.across(dx, dy), 0
		vy, flung = 0, flung && p.view.swiping
	}
	if held {
		if dx != 0 || dy != 0 {
			p.view.drag(dx, dy)
		}
	} else {
		p.view.letGo()
	}
	if p.e.Touch {
		p.leaveScrolling(m)
	}
	if flung {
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
				m.Tooltip(env.Shown(i18n.Tf("查看经 %s 的连接", q)))
				if !dragged && m.Clicked() && !p.clickSuppressed(c, cardExits) {
					p.e.Navigate(env.Conns, q)
				}
			}
		}
	}
	m.Cursor(cursor)
	p.drawMap(c, m, rs, you, guessed, run && !direct, p.e.API.Status().StartedAt)
	return m
}

// leaveScrolling has the toolkit give a finger that goes up or down on the map
// to the page's scrolling, and one that goes across to the map: it tells them
// apart by the axis a Draggable moves along. The map itself stays in its place.
// Once a finger turns the globe, it keeps it whichever way it goes on.
func (p *Page) leaveScrolling(m ui.Element) {
	axis := ui.Horizontal
	if p.view.swiping {
		axis |= ui.Vertical
	}
	m.Draggable(nil, ui.DraggableOptions{Axis: axis, Bounds: &ui.Rect{}, Rigid: true})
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
	p.e.Try(i18n.T("没能探测出口"), func() error {
		err := p.e.API.ProbeExits()
		p.mu.Lock()
		p.probing = false
		p.mu.Unlock()
		return err
	}, nil)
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
// between them along great circles; what lies behind the horizon is hidden. A
// still map asks for no frame: only the dots of a new connection, a marker or
// the view on its way, and a globe flung round do.
func (p *Page) drawMap(c *ui.Context, box ui.Element, rs []route, you *model.Place, guessed, live bool, session time.Time) {
	fr := mapFrame{
		k: env.Tokens(c), t: c.Theme(), b: &p.view.buf,
		live: live, you: you, guessed: guessed,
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
		_, gliding := p.view.fit(b.fitMemo.fit(center, b.fit, r.W, r.H), now, reduce)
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
			placeExits(&fr)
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
	return env.FadeRoutes
}

// placeExits projects the exits and keeps their markers clear of labels.
func placeExits(fr *mapFrame) {
	for i := range fr.exits {
		ed := &fr.exits[i]
		ed.x, ed.y, ed.vis = fr.g.project(ed.vec)
		if ed.vis > 0 {
			fr.b.reserve(ed.x, ed.y, markRadius+markEdge)
		}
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
			fr.pt.StrokePath(&b.path, dotWidth, fr.k.Text.Alpha(env.FadeDot).Over(col).Alpha(shows))
		}
	}
	return running
}

// drawLabels draws the markers of 「你」 and the exits, then every label where
// it is clear of the others: you first, then the exits.
func (p *Page) drawLabels(fr *mapFrame) {
	b, r := fr.b, fr.r
	var x, y, vis float32
	if fr.you != nil {
		if x, y, vis = fr.g.project(placeVec(*fr.you)); vis > 0 {
			b.reserve(x, y, markRadius+markEdge)
			mark(fr, x, y, fr.k.Text, vis)
		}
	}
	for _, ed := range fr.exits {
		if ed.vis > 0 {
			mark(fr, ed.x, ed.y, routeColor(ed.r, fr.t), ed.vis)
		}
	}
	// A place near the horizon fades, but its name stays readable.
	faded := func(span ui.Span, text string, vis float32) ui.Span {
		span.Text, span.Color = text, span.Color.Alpha(env.FadeName+(1-env.FadeName)*vis)
		return span
	}
	if vis > 0 {
		placeLabel(fr.pt, b, r, x, y, labelGap, faded(fr.youLabel, b.formatYouLabel(fr.you.City, fr.guessed), vis))
	}
	// Exits in one city share one label: three 「洛杉矶」 piled on one spot
	// read as noise.
	for _, ed := range fr.exits {
		if ed.vis <= 0 || b.cities[ed.place.City] {
			continue
		}
		b.cities[ed.place.City] = true
		placeLabel(fr.pt, b, r, ed.x, ed.y, labelGap, faded(fr.exitLabel, ed.place.City, ed.vis))
	}
}

// mark draws a place: a dot with an edge in the card's color.
func mark(fr *mapFrame, x, y float32, col ui.Color, vis float32) {
	fr.pt.Fill(circle(x, y, markRadius+markEdge), fr.k.Card.Alpha(vis), markRadius+markEdge)
	fr.pt.Fill(circle(x, y, markRadius), col.Alpha(vis), markRadius)
}

// youUnknown notes, beside the map's title, that the user's own location
// was not measured, the reason in the tooltip: the 「你」 on the map is
// then the time zone's city, not a measurement.
func (p *Page) youUnknown(c *ui.Context) {
	n := p.e.API.NetInfo()
	why := n.PublicIPError
	switch n.PublicIPStatus {
	case "failed":
	case model.PublicIPUnderVPN:
		why = i18n.T("VPN 连接时无法检测")
	default:
		return
	}
	tip := i18n.T("地图上的「你」按系统时区推测")
	if why != "" {
		tip += "\n" + why
	}
	env.Text(c, env.TextCaption, i18n.T("你的位置：未知")).TextColor(env.Tokens(c).Muted).SingleLine().Shrink(1).Tooltip(tip)
}

// Hidden is called by the shell when the window is hidden or minimized:
// the globe's ground canvas, click hit arcs and transient scratch buffers
// are dropped and rebuilt when the page shows again. The coastlines stay:
// they are small, and decoded once.
func (p *Page) Hidden() {
	p.ground.release()
	p.hits = nil
	p.view.buf.release()
}

func circle(cx, cy, r float32) ui.Rect { return ui.Rect{X: cx - r, Y: cy - r, W: 2 * r, H: 2 * r} }

// clipMargin is how far past the map's box strokes still draw: past its
// clip, so that no cut shows at its edge.
const clipMargin = 8
