package overview

import (
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

var (
	atTokyo    = model.Place{Country: "JP", City: "东京", Lat: 35.68, Lon: 139.69}
	atHongKong = model.Place{Country: "HK", City: "香港", Lat: 22.3, Lon: 114.17}
	atLA       = model.Place{Country: "US", City: "洛杉矶", Lat: 34.05, Lon: -118.24}
)

// mapAPI is the fake API with a connection of the test's own.
type mapAPI struct {
	app.API
	core    model.CoreState
	mode    model.Mode
	started time.Time
	exits   []model.ExitRoute
}

func (a *mapAPI) Status() model.Status {
	st := a.API.Status()
	st.Core, st.Mode, st.StartedAt = a.core, a.mode, a.started
	return st
}

func (a *mapAPI) ExitRoutes() []model.ExitRoute {
	if a.core != model.CoreRunning || a.mode == model.ModeDirect {
		return nil
	}
	return slices.Clone(a.exits)
}

// Connections leaves the destination countries out.
func (a *mapAPI) Connections() []model.Connection { return nil }

func measured(group, node string, at model.Place, main bool) model.ExitRoute {
	return model.ExitRoute{Group: group, Node: node, Main: main, Connections: 3, Speed: 240 << 10,
		Exit: model.ExitInfo{Node: node, Place: &at, Source: model.LocateProbe}}
}

// exitsPage is the 出口 card alone in a window, just connected.
func exitsPage(form env.Form) (*Page, *mapAPI, *rec, func(c *ui.Context)) {
	e, r := testEnv(fake.NewInstant())
	api := &mapAPI{API: e.API, core: model.CoreRunning, mode: model.ModeRule, started: time.Now(), exits: []model.ExitRoute{
		measured("节点选择", "东京 03", atTokyo, true), measured("流媒体", "香港 01", atHongKong, false),
	}}
	e.API = api
	e.SetForm(form)
	p := New(e)
	return p, api, r, envtest.Themed(form, func(c *ui.Context) {
		ui.Column(c).Fill().Background(env.Tokens(c).Bg).Padding(16).Children(func() {
			p.exitsCard(c, api.Status(), p.routes(time.Time{})).Grow(1)
		})
	})
}

// TestFlowStopsAfterTwoPasses: the dots run twice along the lines once the
// connection is up, and the map then asks for no more frames, until the exit
// changes or another connection comes up.
func TestFlowStopsAfterTwoPasses(t *testing.T) {
	p, api, _, view := exitsPage(env.FormDesktop)
	tt := ui.NewTester(view, 492, 480)
	tt.Frame()
	if len(p.hits) != 2 {
		t.Fatalf("%d lines", len(p.hits))
	}
	runs := func(what string) {
		t.Helper()
		if !tt.FramePending() {
			t.Fatalf("%s: no dots", what)
		}
		tt.Advance(flowPasses*flowPass - 100*time.Millisecond)
		if !tt.FramePending() {
			t.Errorf("%s: the dots stopped before the second pass was over", what)
		}
		tt.Advance(200 * time.Millisecond)
		if tt.FramePending() {
			t.Errorf("%s: the map still asks for frames after %v", what, flowPasses*flowPass)
		}
		tt.Advance(time.Minute)
		tt.Frame()
		if tt.FramePending() {
			t.Errorf("%s: the map moves again on its own", what)
		}
	}
	runs("connected")

	// Another node of the same city: nothing glides, the dot alone runs.
	api.exits[0].Node, api.exits[0].Exit.Node = "东京 04", "东京 04"
	tt.Frame()
	runs("node changed")

	// A route that comes up with its first request is no new connection.
	api.exits = append(api.exits, measured("AI", "东京 05", atTokyo, false))
	tt.Frame()
	if len(p.hits) != 3 || tt.FramePending() {
		t.Errorf("a further route: %d lines, moving %v", len(p.hits), tt.FramePending())
	}

	// Stopped, then connected again.
	api.core = model.CoreStopped
	tt.Frame()
	if len(p.hits) != 0 || tt.FramePending() {
		t.Errorf("stopped: %d lines, moving %v", len(p.hits), tt.FramePending())
	}
	api.core, api.started = model.CoreRunning, api.started.Add(time.Hour)
	tt.Frame()
	runs("connected again")
}

// TestFlowOfGroupsSharingAnExit: groups that leave through one node are a
// single line, and still each that changes its node sends a dot to the new
// one, while those that stay do not.
func TestFlowOfGroupsSharingAnExit(t *testing.T) {
	const main, media, ai = "节点选择", "流媒体", "AI"
	p, api, _, view := exitsPage(env.FormDesktop)
	exits := func(nodes ...string) { // of main, media and ai, "" for none
		api.exits = nil
		for i, node := range nodes {
			if node != "" {
				api.exits = append(api.exits, measured([]string{main, media, ai}[i], node, atTokyo, i == 0))
			}
		}
	}
	exits("东京 03", "东京 03")
	tt := ui.NewTester(view, 492, 480)
	tt.Frame()
	if len(p.hits) != 1 || !tt.FramePending() {
		t.Fatalf("connected: %d lines, moving %v", len(p.hits), tt.FramePending())
	}
	for _, step := range []struct {
		what  string
		nodes []string
		runs  []string // the nodes a dot runs to
	}{
		{"nothing changed", []string{"东京 03", "东京 03"}, nil},
		{"the second group leaves", []string{"东京 03", "东京 09"}, []string{"东京 09"}},
		{"and comes back", []string{"东京 03", "东京 03"}, []string{"东京 03"}},
		{"the main group leaves", []string{"东京 04", "东京 03"}, []string{"东京 04"}},
		{"and comes back", []string{"东京 03", "东京 03"}, []string{"东京 03"}},
		{"both leave together", []string{"东京 05", "东京 05"}, []string{"东京 05"}},
		{"both leave, each its way", []string{"东京 06", "东京 07"}, []string{"东京 06", "东京 07"}},
		{"a new group on a line that is there", []string{"东京 06", "东京 07", "东京 07"}, nil},
		{"and on to its own", []string{"东京 06", "东京 07", "东京 08"}, []string{"东京 08"}},
		{"it has no more requests", []string{"东京 06", "东京 07", ""}, nil},
		{"and new ones elsewhere", []string{"东京 06", "东京 07", "东京 09"}, nil},
	} {
		tt.Advance(time.Minute)
		exits(step.nodes...)
		tt.Frame()
		if tt.FramePending() != (step.runs != nil) {
			t.Errorf("%s: moving %v", step.what, tt.FramePending())
		}
		tt.Advance(flowPass / 2)
		var runs []string
		for _, r := range p.routes(time.Time{}) {
			if _, ok := p.view.runs.run(r, tt.Now()); ok {
				runs = append(runs, r.Node)
			}
		}
		if !slices.Equal(runs, step.runs) {
			t.Errorf("%s: dots to %q, want %q", step.what, runs, step.runs)
		}
	}
}

// TestNoDotsForAnOldConnection: the map of a connection that has been up for
// hours stands still from its first frame.
func TestNoDotsForAnOldConnection(t *testing.T) {
	p, api, _, view := exitsPage(env.FormDesktop)
	api.started = time.Now().Add(-2 * time.Hour)
	tt := ui.NewTester(view, 492, 480)
	tt.Frame()
	if len(p.hits) != 2 || tt.FramePending() {
		t.Errorf("%d lines, moving %v", len(p.hits), tt.FramePending())
	}
}

// TestDotsPauseWithInactiveWindow: behind another app's window nobody watches
// the dots, and they cost no frames.
func TestDotsPauseWithInactiveWindow(t *testing.T) {
	_, _, _, view := exitsPage(env.FormDesktop)
	tt := ui.NewTester(view, 492, 480)
	tt.Frame()
	tt.SetWindowActive(false)
	tt.Frame()
	if tt.FramePending() {
		t.Error("an inactive window asks for frames")
	}
	tt.SetWindowActive(true)
	tt.Frame()
	if !tt.FramePending() {
		t.Error("back in front, the pass under way should go on")
	}
}

// TestReducedMotionHasNoDots: with less motion the lines are there at once as
// they end up, with nothing running along them.
func TestReducedMotionHasNoDots(t *testing.T) {
	pixels := func(reduce bool, after time.Duration) ([]uint8, *ui.Tester) {
		_, _, _, view := exitsPage(env.FormDesktop)
		tt := ui.NewTester(view, 492, 480)
		if reduce {
			tt.SetPreferences(ui.Preferences{ReduceMotion: true, TextScale: 1})
		}
		tt.Frame()
		tt.Advance(after)
		return tt.Image().Pix, tt
	}
	done, _ := pixels(false, flowPasses*flowPass+time.Second)
	running, _ := pixels(false, flowPass/2)
	if slices.Equal(running, done) {
		t.Fatal("no dot to see with motion on")
	}
	for _, after := range []time.Duration{0, flowPass / 2} {
		still, tt := pixels(true, after)
		if tt.FramePending() {
			t.Errorf("after %v the map asks for frames", after)
		}
		if !slices.Equal(still, done) {
			t.Errorf("after %v the map is not in its final state", after)
		}
	}
}

// TestLandShowsFromTheFirstFrame: the first frame has no room yet for the mask
// of the land and is painted twice; the canvas that keeps the ground must not
// keep the one without.
func TestLandShowsFromTheFirstFrame(t *testing.T) {
	p, api, _, view := exitsPage(env.FormDesktop)
	api.started = time.Time{}
	var land ui.Color
	tt := ui.NewTester(func(c *ui.Context) { land = env.Tokens(c).Land; view(c) }, 492, 480)
	tt.Frame()
	x, y, _ := p.view.proj(p.hitOrigin[0], p.hitOrigin[1]).project(unitVec(36, 112)) // well inland
	if c := tt.Image().RGBAAt(int(x), int(y)); c.R != land.R || c.G != land.G || c.B != land.B {
		t.Errorf("%v at %v,%v, want the land's %v", c, x, y, land)
	}
}

// TestRowBringsOutItsLine: pointing at a row dims the other lines, and
// leaving it brings them back.
func TestRowBringsOutItsLine(t *testing.T) {
	p, api, _, view := exitsPage(env.FormDesktop)
	api.started = time.Time{}
	tt := ui.NewTester(view, 492, 480)
	tt.Frame()
	before := tt.Image()
	row, ok := tt.Find("香港 01")
	if !ok {
		t.Fatalf("no row: %q", tt.Texts())
	}
	tt.Move(row.X+4, row.Y+4)
	tt.Advance(time.Second)
	at := func(group string) (x, y int) {
		for _, h := range p.hits {
			if h.group == group {
				m := h.pts[len(h.pts)*3/4]
				return int(m[0]), int(m[1])
			}
		}
		t.Fatalf("no line of %s", group)
		return 0, 0
	}
	s := before.Bounds().Dx() / 492
	lit := tt.Image()
	if x, y := at("节点选择"); lit.At(x*s, y*s) == before.At(x*s, y*s) {
		t.Error("the other line is as strong as before")
	}
	if x, y := at("流媒体"); lit.At(x*s, y*s) != before.At(x*s, y*s) {
		t.Error("the row's own line changed")
	}
	tt.Move(1, 1)
	tt.Advance(time.Second)
	if after := tt.Image(); !slices.Equal(after.Pix, before.Pix) {
		t.Error("the lines should come back once the pointer leaves the row")
	}
}

// TestExitRows: what a row says, and that it opens its group in 代理.
func TestExitRows(t *testing.T) {
	p, api, r, view := exitsPage(env.FormDesktop)
	guess := measured("AI", "新加坡 02", model.Place{Country: "SG", City: "新加坡", Lat: 1.35, Lon: 103.82}, false)
	guess.Exit.Source = model.LocateName
	wrong := measured("游戏", "台湾 01", atHongKong, false)
	wrong.Exit.Path, wrong.Exit.PathNote = model.PathSuspicious, "名称为台湾，实测出口在香港"
	lost := model.ExitRoute{Group: "下载", Node: "未知节点", Exit: model.ExitInfo{Source: model.LocateUnknown}}
	api.exits = append(api.exits, guess, wrong, lost)
	tt := ui.NewTester(view, 492, 800)
	tt.Frame()
	for _, text := range []string{"出口", "东京 03", "推测", "名称为台湾，实测出口在香港", "下载 · 位置未知", "流媒体 · 3 个连接 · 240.0 KB/s"} {
		if !tt.HasText(text) {
			t.Errorf("%q missing: %q", text, tt.Texts())
		}
	}
	guesses := 0
	for _, text := range tt.Texts() {
		if text == "推测" {
			guesses++
		}
		if text == "实测" || text == "当前出口" || text == "其他路由" {
			t.Errorf("%q shows", text)
		}
	}
	if guesses != 1 {
		t.Errorf("%d exits marked as guesses, want the one", guesses)
	}
	rs := p.routes(time.Time{})
	want := env.RouteColorsFor(ui.LightTheme(), api.exits)
	for _, rt := range rs {
		if key, _, _ := env.CanonicalRoute(rt.Node); routeColor(rt, ui.LightTheme()) != want[key] {
			t.Errorf("%s has not the colour of the other pages", rt.Node)
		}
	}
	tt.Click("香港 01")
	tt.Frame()
	if !slices.Equal(r.nav, []string{"proxies:流媒体"}) {
		t.Errorf("opened %v", r.nav)
	}
}

// TestExitCardStates: what the card says without routes.
func TestExitCardStates(t *testing.T) {
	_, api, _, view := exitsPage(env.FormDesktop)
	tt := ui.NewTester(view, 492, 480)
	api.mode = model.ModeDirect
	tt.Frame()
	if !tt.HasText("流量不经过节点") || tt.HasText("实测出口") {
		t.Errorf("direct: %q", tt.Texts())
	}
	api.core = model.CoreStopped
	tt.Frame()
	if tt.HasText("流量不经过节点") || tt.HasText("内核未启动") || tt.HasText("实测出口") {
		t.Errorf("stopped: %q", tt.Texts())
	}
	api.core, api.mode, api.exits = model.CoreRunning, model.ModeRule, nil
	tt.Frame()
	if !tt.HasText("暂无路由") {
		t.Errorf("no routes: %q", tt.Texts())
	}
}

// TestZoomButtonsShowOnHover: with a pointer the buttons come up over the map
// or with the focus; a tablet always shows them, a phone has none.
func TestZoomButtonsShowOnHover(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		p, api, _, view := exitsPage(form)
		api.started = time.Time{} // no dots
		tt := ui.NewTester(view, 492, 480)
		tt.Frame()
		_, ok := tt.Find("放大")
		if ok != (form != env.FormPhone) {
			t.Errorf("form %v: buttons %v", form, ok)
		}
		if !ok {
			continue
		}
		rest := tt.Image()
		tt.Move(200, 200)
		tt.Advance(time.Second)
		if changed := !slices.Equal(tt.Image().Pix, rest.Pix); changed != (form == env.FormDesktop) {
			t.Errorf("form %v: the buttons change with the pointer: %v", form, changed)
		}
		before := p.view.radius()
		press := func(label string) float64 {
			tt.Click(label)
			tt.Advance(glideDur + 100*time.Millisecond)
			return p.view.radius()
		}
		if in := press("放大"); in <= before {
			t.Errorf("form %v: 放大 did nothing", form)
		}
		if back := press("复位视角"); !near(back, before, 0.01) {
			t.Errorf("form %v: 复位视角 went to %v, want %v", form, back, before)
		}
		if out := press("缩小"); out >= before {
			t.Errorf("form %v: 缩小 did nothing", form)
		}
		if whole := press("地球全景"); whole != p.view.cur.R {
			t.Errorf("form %v: 地球全景 went to %v, want %v", form, whole, p.view.cur.R)
		}
	}
}

// TestExitMapSnapshots writes the 出口 card in its states to LANFLOW_SNAP_DIR,
// light and dark (skipped otherwise).
func TestExitMapSnapshots(t *testing.T) {
	dir := os.Getenv("LANFLOW_SNAP_DIR")
	if dir == "" {
		t.Skip("set LANFLOW_SNAP_DIR to write snapshots")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	unknown := model.ExitRoute{Group: "节点选择", Node: "未知节点", Main: true, Exit: model.ExitInfo{Source: model.LocateUnknown}}
	guess := measured("AI", "新加坡 02", model.Place{Country: "SG", City: "新加坡", Lat: 1.35, Lon: 103.82}, false)
	guess.Exit.Source = model.LocateName
	wrong := measured("游戏", "台湾 01", atHongKong, false)
	wrong.Exit.Path, wrong.Exit.PathNote = model.PathSuspicious, "名称为台湾，实测出口在香港"
	for _, sc := range []struct {
		name string
		form env.Form
		w, h int
		prep func(a *mapAPI, p *Page)
		then func(tt *ui.Tester)
	}{
		{"asia", env.FormDesktop, 492, 470, nil, nil},
		{"pacific", env.FormDesktop, 492, 410, func(a *mapAPI, _ *Page) {
			a.exits = []model.ExitRoute{measured("节点选择", "美国 05", atLA, true)}
		}, nil},
		{"direct", env.FormDesktop, 492, 390, func(a *mapAPI, _ *Page) { a.mode = model.ModeDirect }, nil},
		{"off", env.FormDesktop, 492, 350, func(a *mapAPI, _ *Page) { a.core = model.CoreStopped }, nil},
		{"unknown", env.FormDesktop, 492, 410, func(a *mapAPI, _ *Page) { a.exits = []model.ExitRoute{unknown} }, nil},
		{"many", env.FormDesktop, 492, 660, func(a *mapAPI, _ *Page) { a.exits = append(a.exits, guess, wrong) }, nil},
		{"row", env.FormDesktop, 492, 470, nil, func(tt *ui.Tester) {
			r, _ := tt.Find("香港 01")
			tt.Move(r.X, r.Y)
		}},
		{"dot", env.FormDesktop, 492, 470, func(a *mapAPI, _ *Page) { a.started = time.Now() }, func(tt *ui.Tester) {
			tt.Advance(flowPass / 2)
			tt.Move(200, 200)
		}},
		{"whole", env.FormDesktop, 492, 470, nil, func(tt *ui.Tester) { tt.Click("地球全景") }},
		{"closest", env.FormDesktop, 492, 470, nil, func(tt *ui.Tester) {
			for range 6 {
				tt.Click("放大")
			}
		}},
		{"tablet", env.FormTablet, 760, 640, nil, nil},
		{"phone", env.FormPhone, 390, 500, nil, nil},
	} {
		for _, theme := range []string{"light", "dark"} {
			p, api, _, view := exitsPage(sc.form)
			api.started = time.Time{}
			if sc.prep != nil {
				sc.prep(api, p)
			}
			tt := ui.NewTester(view, sc.w, sc.h)
			tt.SetDark(theme == "dark")
			tt.Frame()
			if sc.then != nil {
				sc.then(tt)
			}
			if sc.name != "dot" {
				tt.Advance(time.Second)
			}
			f, err := os.Create(filepath.Join(dir, "exit-"+sc.name+"-"+theme+".png"))
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
		}
	}
}
