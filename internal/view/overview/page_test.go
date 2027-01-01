package overview

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

type rec struct {
	toasts, nav []string
}

func testEnv(f *fake.Fake) (*env.Env, *rec) {
	r := &rec{}
	e := &env.Env{API: f, Kit: env.Basic(), Mac: true,
		Navigate: func(p env.Page, a string) { r.nav = append(r.nav, string(p)+":"+a) },
		Arg:      func(env.Page) string { return "" },
		Toast:    func(m string, bad bool) { r.toasts = append(r.toasts, m) },
		Run: func(job func() error, ok string) {
			if err := job(); err != nil {
				r.toasts = append(r.toasts, err.Error())
			} else if ok != "" {
				r.toasts = append(r.toasts, ok)
			}
		},
		Confirm: func(title, body, okLabel string, danger bool, onOK func()) { onOK() },
		Redraw:  func() {},
	}
	return e, r
}

// TestMapDrawsRoutes renders the overview over the fake API and checks the map
// produced clickable arcs, and that clicking an arc opens the connections page
// filtered to its route.
func TestMapDrawsRoutes(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 960, 640)
	tt.Frame()
	if len(p.hits) == 0 {
		t.Fatalf("no arcs drawn; texts: %q", tt.Texts())
	}
	groups := map[string]bool{}
	for _, h := range p.hits {
		groups[h.group] = true
	}
	if !groups["节点选择"] {
		t.Errorf("main route not drawn: %v", groups)
	}
	you, _ := p.youPlace()
	if got := mapDescription(you, p.routes(time.Time{})); got != "出口地图：从你所在的上海到东京、香港" {
		t.Errorf("map description: %q", got)
	}

	// Click the middle of the main route's arc.
	var main hitArc
	for _, h := range p.hits {
		if h.group == "节点选择" {
			main = h
		}
	}
	mid := main.pts[len(main.pts)/2]
	tt.ClickAt(mid[0], mid[1])
	tt.Frame()
	if len(r.nav) != 1 || r.nav[0] != "conns:节点选择" {
		t.Errorf("clicking the arc should open the connections page filtered to the route, got %v", r.nav)
	}
}

// ownAPI has the user's own endpoint, and how the lookup of it went.
type ownAPI struct {
	app.API
	you    *model.EndpointInfo
	status string
}

func (a ownAPI) You() *model.EndpointInfo { return a.you }
func (a ownAPI) NetInfo() model.NetInfo   { return model.NetInfo{PublicIPStatus: a.status} }

// The 「你」 of the map is where the user's own endpoint is, a phone's too, and
// a guess where that may be a proxy's exit or the VPN kept it from being known.
func TestYouOnMap(t *testing.T) {
	for _, tc := range []struct {
		name    string
		you     model.EndpointInfo
		status  string
		guessed bool
	}{
		{"past the VPN", model.EndpointInfo{PastVPN: true}, "ok", false},
		{"maybe a proxy's", model.EndpointInfo{}, "ok", true},
		{"under the VPN", model.EndpointInfo{}, model.PublicIPUnderVPN, true},
	} {
		e, _ := testEnv(fake.NewInstant())
		tc.you.Place = &model.Place{City: "拉萨", Country: "CN", Lat: 29.65, Lon: 91.1}
		e.API = ownAPI{e.API, &tc.you, tc.status}
		p := New(e)
		tt := ui.NewTester(p.View, 960, 640)
		tt.Frame()
		if pl, guessed := p.youPlace(); guessed != tc.guessed || !guessed && pl.City != "拉萨" {
			t.Errorf("%s: %+v, guessed %v", tc.name, pl, guessed)
		}
		if said := tt.HasText("你的位置：未知"); said != (tc.status == model.PublicIPUnderVPN) {
			t.Errorf("%s: said to be unknown: %v", tc.name, said)
		}
	}
}

// noTotal is the fake API with the subscriptions' total traffic unknown.
type noTotal struct{ app.API }

func (n noTotal) Subscriptions() []model.Subscription {
	subs := n.API.Subscriptions()
	for i := range subs {
		subs[i].Total = 0
	}
	return subs
}

// expiring is noTotal with the subscription in use ending at a time.
type expiring struct {
	noTotal
	at time.Time
}

func (e expiring) Subscriptions() []model.Subscription {
	subs := e.noTotal.Subscriptions()
	for i := range subs {
		subs[i].Expire = e.at
	}
	return subs
}

// TestSubscriptionExpiry: the day a subscription ends shows in the last week
// before it and after, also when the total traffic is unknown.
func TestSubscriptionExpiry(t *testing.T) {
	soon := time.Now().Add(3 * 24 * time.Hour)
	for _, tc := range []struct {
		at   time.Time
		want string
	}{
		{time.Now().Add(30 * 24 * time.Hour), ""},
		{soon, "到期 " + env.FmtDate(soon)},
		{time.Now().Add(-time.Hour), "已过期"},
		{time.Time{}, ""},
	} {
		f := fake.NewInstant()
		e, _ := testEnv(f)
		e.API = expiring{noTotal{f}, tc.at}
		tt := ui.NewTester(New(e).View, 960, 640)
		tt.Frame()
		got := ""
		for _, s := range tt.Texts() {
			if strings.HasPrefix(s, "到期") || s == "已过期" {
				got = s
			}
		}
		if got != tc.want {
			t.Errorf("ends %v: %q, want %q", tc.at, got, tc.want)
		}
		if tt.HasText("已用流量") {
			t.Errorf("a bar without a total")
		}
	}
}

// failedSub is the fake API whose subscriptions failed to update.
type failedSub struct{ app.API }

func (a failedSub) Subscriptions() []model.Subscription {
	subs := a.API.Subscriptions()
	for i := range subs {
		subs[i].LastError = "timeout"
	}
	return subs
}

// TestExpiredAndFailed: an ended subscription fails to update as well, and
// the card says both.
func TestExpiredAndFailed(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	e.API = failedSub{expiring{noTotal{f}, time.Now().Add(-24 * time.Hour)}}
	tt := ui.NewTester(New(e).View, 960, 640)
	tt.Frame()
	for _, s := range []string{"更新失败", "已过期"} {
		if !tt.HasText(s) {
			t.Errorf("no %q: %q", s, tt.Texts())
		}
	}
}

// oneWay is the fake API with only the connections through a node, or only
// the direct ones.
type oneWay struct {
	app.API
	direct bool
}

func (a oneWay) Connections() []model.Connection {
	return slices.DeleteFunc(slices.Clone(a.API.Connections()), func(cn model.Connection) bool {
		return slices.Contains(cn.Chains, "DIRECT") != a.direct
	})
}

// TestNoZeroConnections: a kind of connection there is none of is not named.
func TestNoZeroConnections(t *testing.T) {
	for _, tc := range []struct {
		direct     bool
		want, gone string
	}{{true, "直连 4", "走代理 0"}, {false, "走代理 10", "直连 0"}} {
		f := fake.NewInstant()
		e, _ := testEnv(f)
		e.API = oneWay{f, tc.direct}
		tt := ui.NewTester(New(e).View, 968, 780)
		tt.Frame()
		if !tt.HasText(tc.want) || tt.HasText(tc.gone) {
			t.Errorf("want %q, no %q: %q", tc.want, tc.gone, tt.Texts())
		}
	}
}

// TestCardsOpenPages: the cards of the subscription and the connections open
// their pages anywhere, the title of the day's traffic 统计, 切换节点 the main
// group in 代理.
func TestCardsOpenPages(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	e.API = failedSub{f}
	tt := ui.NewTester(New(e).View, 968, 780)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("更新失败") {
		t.Errorf("no word of the failed update: %q", tt.Texts())
	}
	for _, name := range []string{"当前订阅，打开订阅页", "14 个连接，打开连接页", "今天的流量，打开统计页", "切换节点"} {
		if err := tt.Click(name); err != nil {
			t.Fatal(err)
		}
	}
	if want := []string{"subs:", "conns:", "stats:", "proxies:节点选择"}; !slices.Equal(r.nav, want) {
		t.Errorf("went to %q, want %q", r.nav, want)
	}
}

// TestCopyTerminalCommand: the command is under ⋯, on a computer only. An
// Android tablet has no ⋯: the core goes with the VPN's switch there.
func TestCopyTerminalCommand(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	tt := ui.NewTester(New(e).View, 968, 780)
	tt.Frame()
	for _, name := range []string{"更多", "复制终端代理命令"} {
		if err := tt.Click(name); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if want := ProxyCommand(f.Status().MixedPort, "darwin"); tt.Clipboard() != want {
		t.Errorf("copied %q, want %q", tt.Clipboard(), want)
	}
	if len(r.toasts) != 1 || r.toasts[0] != "已复制" {
		t.Errorf("toasts %q", r.toasts)
	}
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	e, _ = testEnv(f)
	e.SetForm(env.FormTablet)
	tt = ui.NewTester(envtest.Themed(env.FormTablet, New(e).View), 966, 780)
	mobile.SetLook(mobile.Material)
	tt.Frame()
	if err := tt.Click("更多"); err != nil {
		t.Fatalf("an Android tablet ⋯: %v", err)
	}
	tt.Frame()
	if tt.HasText("重启内核") || tt.HasText("复制终端代理命令") || !tt.HasText("恢复默认排列") {
		t.Errorf("an Android tablet's ⋯: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	mobile.SetLook(mobile.Cupertino)
	tt.Frame()
	if err := tt.Click("更多"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("复制终端代理命令") || !tt.HasText("重启内核") {
		t.Errorf("a tablet's ⋯: %q", tt.Texts())
	}
}

type quickActionAPI struct {
	*fake.Fake
	testedAll   int
	updatedIDs  []string
	updatedAll  int
	restarted   int
	subUpdating bool
}

func (a *quickActionAPI) TestAllDelays() error { a.testedAll++; return nil }
func (a *quickActionAPI) UpdateSubscription(id string) error {
	a.updatedIDs = append(a.updatedIDs, id)
	return nil
}
func (a *quickActionAPI) UpdateAllSubscriptions() error { a.updatedAll++; return nil }
func (a *quickActionAPI) RestartCore() error            { a.restarted++; return nil }
func (a *quickActionAPI) Subscriptions() []model.Subscription {
	subs := a.Fake.Subscriptions()
	if a.subUpdating {
		for i := range subs {
			if subs[i].Current {
				subs[i].Updating = true
			}
		}
	}
	return subs
}

func TestHeaderActions(t *testing.T) {
	api := &quickActionAPI{Fake: fake.NewInstant()}
	e, r := testEnv(api.Fake)
	e.API = api
	e.Shows = func(p env.Page) bool { return p == env.Overview }
	tt := ui.NewTester(New(e).View, 1100, 760)
	tt.SetScale(0.1) // fewer pixels to fill, which is slow under the race detector
	tt.Frame()
	for _, name := range []string{"全部测速", "更新订阅", "更多", "重启内核"} {
		if err := tt.Click(name); err != nil {
			t.Fatalf("click %s: %v", name, err)
		}
		tt.Frame()
	}
	if api.testedAll != 1 || !slices.Equal(api.updatedIDs, []string{"s1"}) || api.restarted != 1 {
		t.Fatalf("tested %d, updated %q, restarted %d", api.testedAll, api.updatedIDs, api.restarted)
	}
	// How many nodes answered: this page has no other place for it.
	if !slices.Contains(r.toasts, "7 个可用，1 个超时") {
		t.Errorf("no result of the test: %q", r.toasts)
	}
	// Nor for a subscription that was updated.
	if !slices.Contains(r.toasts, "已更新「我的机场」") {
		t.Errorf("no result of the update: %q", r.toasts)
	}

	// An update under way takes no click.
	api.subUpdating = true
	tt.Frame()
	_ = tt.Click("更新订阅")
	if len(api.updatedIDs) != 1 {
		t.Fatalf("updated again: %q", api.updatedIDs)
	}
}

// TestTally: groups, whose delay is that of a node in them, DIRECT, REJECT
// and nodes not tested count neither way.
func TestTally(t *testing.T) {
	px := model.ProxySnapshot{
		Groups: []model.ProxyGroup{{Name: "节点选择"}, {Name: "自动选择"}},
		Proxies: map[string]model.Proxy{
			"节点选择": {Delay: 80}, "自动选择": {Delay: -1}, "DIRECT": {Delay: 5}, "REJECT": {Delay: -1},
			"a": {Delay: 80}, "b": {Delay: 900}, "c": {Delay: 1}, "d": {Delay: -1}, "e": {}, "f": {Testing: true},
		},
	}
	if ok, timeout := tally(px); ok != 3 || timeout != 1 {
		t.Errorf("%d answered and %d did not, want 3 and 1", ok, timeout)
	}
}

// slowTests is the fake API with a delay test that goes on until cancelled.
type slowTests struct {
	*fake.Fake
	stop chan struct{}
}

func (a *slowTests) TestAllDelays() error { <-a.stop; return app.ErrDelayTestsCancelled }
func (a *slowTests) CancelDelayTests() error {
	close(a.stop)
	return nil
}
func (a *slowTests) Proxies() model.ProxySnapshot {
	px := a.Fake.Proxies()
	select {
	case <-a.stop:
	default:
		px.TestDone, px.TestTotal = 3, 9
	}
	return px
}

// TestStopDelayTests: while the nodes are tested the button counts and stops
// that, which gets no notification.
func TestStopDelayTests(t *testing.T) {
	api := &slowTests{Fake: fake.NewInstant(), stop: make(chan struct{})}
	e, r := testEnv(api.Fake)
	e.API = api
	a := envtest.NewAsync(e)
	p := New(e)
	tt := ui.NewTester(a.View(p.View), 1100, 760)
	p.testAllDelays()
	tt.Frame()
	if err := tt.Click("停止 3/9"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	a.Settle(tt.Frame)
	if !tt.HasText("全部测速") || len(r.toasts) != 0 {
		t.Errorf("after stopping: toasts %q, texts %q", r.toasts, tt.Texts())
	}
}

func TestSpeedHoverSample(t *testing.T) {
	down := []int64{100 << 10, 2 << 20, 4 << 20, 1 << 20}
	up := []int64{50 << 10, 120 << 10, 200 << 10, 80 << 10}

	// Hover sample calculation at edges, middle, and out-of-bounds.
	if _, ok := speedHoverSample(-1, 200, up, down); ok {
		t.Fatal("negative px should not match")
	}
	if _, ok := speedHoverSample(201, 200, up, down); ok {
		t.Fatal("px > width should not match")
	}
	if _, ok := speedHoverSample(50, 200, up, []int64{100}); ok {
		t.Fatal("single sample should not match")
	}

	s0, ok := speedHoverSample(0, 300, up, down)
	if !ok || s0.Index != 0 || s0.AgoSec != 3 || s0.Down != down[0] || s0.Up != up[0] {
		t.Fatalf("left edge sample = %+v, ok=%v", s0, ok)
	}

	sLast, ok := speedHoverSample(300, 300, up, down)
	if !ok || sLast.Index != 3 || sLast.AgoSec != 0 || sLast.Down != down[3] || sLast.Up != up[3] {
		t.Fatalf("right edge sample = %+v, ok=%v", sLast, ok)
	}

	sMid, ok := speedHoverSample(200, 300, up, down)
	if !ok || sMid.Index != 2 || sMid.AgoSec != 1 || sMid.Down != down[2] || sMid.Up != up[2] {
		t.Fatalf("mid sample = %+v, ok=%v", sMid, ok)
	}
}

// TestSpeedCards: pointing at a speed's card reads the sample there, and
// moving away brings the speed of now back.
func TestSpeedCards(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	tt := ui.NewTester(New(e).View, 968, 780)
	tt.Frame()
	tt.Frame()
	st := f.Status()
	now, _ := splitUnit(env.FmtSpeed(st.Down))
	total := "本次 " + env.FmtBytes(st.TotalDown)
	r, ok := tt.Find("下载，最近 60 秒")
	if !ok || !tt.HasText(now) || !tt.HasText(total) {
		t.Fatalf("missing: %q", tt.Texts())
	}
	_, down := f.TrafficHistory()
	at := len(down) / 2
	tt.Move(r.X+r.W*float32(at)/float32(len(down)-1), r.Y+r.H/2)
	tt.Frame()
	want, _ := splitUnit(env.FmtSpeed(down[at]))
	if ago := fmt.Sprintf("%d 秒前", len(down)-1-at); !tt.HasText(want) || !tt.HasText(ago) || tt.HasText(total) {
		t.Errorf("want %s, %s: %q", want, ago, tt.Texts())
	}
	tt.Move(0, 0)
	tt.Frame()
	if !tt.HasText(now) || !tt.HasText(total) {
		t.Errorf("not back to now: %q", tt.Texts())
	}
}

// TestCurveGoesFlat: once the core stopped the curve goes flat in half a
// second, or at once where the system asks for less motion.
func TestCurveGoesFlat(t *testing.T) {
	for _, reduce := range []bool{false, true} {
		f := fake.NewInstant()
		e, _ := testEnv(f)
		p := New(e)
		tt := ui.NewTester(p.View, 968, 780)
		tt.SetPreferences(ui.Preferences{ReduceMotion: reduce})
		tt.Frame()
		if err := f.StopCore(); err != nil {
			t.Fatal(err)
		}
		height := -1.0
		view := p.View
		tt = ui.NewTester(func(c *ui.Context) {
			view(c)
			ui.Box(c).Size(1, 1).Draw(func(pt *ui.Painter, _ ui.Rect) { height = float64(p.downCurve.height(pt)) })
		}, 968, 780)
		tt.SetPreferences(ui.Preferences{ReduceMotion: reduce})
		tt.Frame()
		if reduce != (height == 0) {
			t.Errorf("reduced motion %v: height %v at first", reduce, height)
		}
		tt.Advance(env.MotionFlatten.Duration + 50*time.Millisecond)
		tt.Frame()
		if height != 0 {
			t.Errorf("reduced motion %v: height %v at the end", reduce, height)
		}
	}
}

// TestCurveEarlySamples: a running core with 0 or 1 samples still draws a
// baseline or rising segment instead of leaving the speed card blank.
func TestCurveEarlySamples(t *testing.T) {
	var v curve
	tt := ui.NewTester(func(c *ui.Context) {
		v.update(c, nil, true)
	}, 200, 100)
	tt.Frame()
	if len(v.drawn) != 2 || v.drawn[0] != 0 || v.drawn[1] != 0 {
		t.Fatalf("0 samples drawn = %v, want [0 0]", v.drawn)
	}
	tt = ui.NewTester(func(c *ui.Context) {
		v.update(c, []int64{4096}, true)
	}, 200, 100)
	tt.Frame()
	if len(v.drawn) != 2 || v.drawn[0] != 4096 || v.drawn[1] != 4096 {
		t.Fatalf("1 sample drawn = %v, want [4096 4096]", v.drawn)
	}
	if len(v.samples) != 1 || v.samples[0] != 4096 {
		t.Fatalf("1 sample raw = %v, want [4096]", v.samples)
	}
}

// today is the fake API with known traffic at 13 o'clock and before.
type today struct{ *fake.Fake }

func (today) TrafficStats(string) model.TrafficStats {
	now := time.Now()
	st := model.TrafficStats{Range: model.StatsToday}
	for h := range 24 {
		pt := model.StatsPoint{Time: time.Date(now.Year(), now.Month(), now.Day(), h, 0, 0, 0, now.Location())}
		switch h {
		case 0:
			pt.Upload, pt.Download = 1<<20, 2<<20
			pt.Routes = []model.StatsRouteTraffic{{Route: "东京 03", Upload: 1 << 20, Download: 2 << 20}}
		case 13:
			pt.Upload, pt.Download = 5<<20, 40<<20
			pt.Routes = []model.StatsRouteTraffic{{Route: "东京 03", Download: 30 << 20}, {Route: "DIRECT", Upload: 5 << 20, Download: 10 << 20}}
		}
		st.Series = append(st.Series, pt)
	}
	return st
}

// TestTodayTraffic: pointing at the bar of 13 o'clock reads that hour, and
// moving away brings the day back.
func TestTodayTraffic(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	e.API = today{f}
	p := New(e)
	p.clock = func() time.Time {
		now := time.Now()
		return time.Date(now.Year(), now.Month(), now.Day(), 20, 30, 0, 0, now.Location())
	}
	tt := ui.NewTester(p.View, 968, 780)
	tt.Frame()
	tt.Frame()
	day := []string{"48.0", "↓ 42.0 MB", "↑ 6.0 MB", "33.0 MB", "15.0 MB"}
	hour := []string{"45.0", "MB · 13:00 – 14:00", "↓ 40.0 MB", "↑ 5.0 MB", "30.0 MB", "15.0 MB"}
	check := func(when string, want []string) {
		t.Helper()
		for _, s := range want {
			if !tt.HasText(s) {
				t.Errorf("%s: no %q: %q", when, s, tt.Texts())
			}
		}
	}
	check("at first", day)
	bars, ok := tt.Access("今天的流量")
	if !ok {
		t.Fatalf("no chart: %q", tt.Texts())
	}
	tt.Move(bars.Bounds.X+bars.Bounds.W*13.5/24, bars.Bounds.Y+bars.Bounds.H/2)
	tt.Frame()
	check("at 13", hour)
	tt.Move(bars.Bounds.X+bars.Bounds.W*22.5/24, bars.Bounds.Y+bars.Bounds.H/2)
	tt.Frame()
	check("at an hour to come", day)
	tt.Move(0, 0)
	tt.Frame()
	check("away", day)
}

// TestFadedBarHasNoSeam: while an hour is pointed at, the bars of the others
// fade without a darker line where two exits meet: what is there is the seam
// of the card's color.
func TestFadedBarHasNoSeam(t *testing.T) {
	const scale = 2
	f := fake.NewInstant()
	e, _ := testEnv(f)
	e.API = today{f}
	p := New(e)
	p.clock = func() time.Time {
		now := time.Now()
		return time.Date(now.Year(), now.Month(), now.Day(), 20, 30, 0, 0, now.Location())
	}
	// Several heights, for the parts to meet at different places in a pixel.
	for h := 780; h < 790; h++ {
		tt := ui.NewTester(envtest.Themed(env.FormDesktop, p.View), 968, h)
		tt.SetScale(scale)
		tt.Frame()
		tt.Frame()
		bars, ok := tt.Access("今天的流量")
		if !ok {
			t.Fatalf("no chart: %q", tt.Texts())
		}
		r := bars.Bounds
		tt.Move(r.X+r.W*0.5/24, r.Y+r.H/2)
		tt.Frame()
		img := tt.Image()
		x := int((r.X + r.W*13.5/24) * scale)
		top, bottom := int((r.Y+8)*scale), int((r.Y+r.H-8)*scale)
		a, b := img.RGBAAt(x, top), img.RGBAAt(x, bottom)
		if a == b {
			t.Fatalf("height %d: one color %v in the bar of two exits", h, a)
		}
		card := env.TokensFor(false, false).Card
		between := func(v, a, b, seam uint8) bool {
			return int(v)+1 >= int(min(a, b, seam)) && int(v) <= int(max(a, b, seam))+1
		}
		for y := top; y <= bottom; y++ {
			if c := img.RGBAAt(x, y); !between(c.R, a.R, b.R, card.R) || !between(c.G, a.G, b.G, card.G) || !between(c.B, a.B, b.B, card.B) {
				t.Errorf("height %d: %v at %d between %v and %v", h, c, y, a, b)
			}
		}
	}
}

// TestSyncPendingBanner: a sync change waiting for confirmation shows a
// line on the overview, and 查看 goes to 设置 › 同步.
func TestSyncPendingBanner(t *testing.T) {
	f := fake.NewInstant()
	f.Sync().Status = &model.ConfigSyncStatus{Mode: model.SyncFolder, Dir: "/d", Path: "/d/lanflow.yaml", State: model.SyncStatePending,
		Pending: &model.SyncPending{Hash: "h", Reason: model.SyncUnverifiedLocked}}
	e, r := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 960, 640)
	tt.Frame()
	if !tt.HasText("同步文件有待确认的改动，输入同步口令后可验证") {
		t.Fatalf("pending line missing: %q", tt.Texts())
	}
	if err := tt.Click("查看"); err != nil {
		t.Fatal(err)
	}
	if len(r.nav) == 0 || r.nav[len(r.nav)-1] != string(env.Settings)+":sync" {
		t.Fatalf("nav %q", r.nav)
	}
}

// The map reads as a sentence in English too, with a target or none.
func TestMapDescriptionEnglish(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	i18n.SetLang(i18n.EN)
	you, to := &model.Place{City: "Shanghai"}, []route{{place: &model.Place{City: "Tokyo"}}}
	for _, c := range []struct {
		you  *model.Place
		to   []route
		want string
	}{
		{you, to, "Exit Map: from your location in Shanghai to Tokyo. Swipe left"},
		{you, nil, "Exit Map: from your location in Shanghai. Swipe left"},
		{nil, to, "Exit Map to Tokyo. Swipe left"},
		{nil, nil, "Exit Map. Swipe left"},
	} {
		if got := new(mapDescCache).get(c.you, c.to, true); !strings.HasPrefix(got, c.want) {
			t.Errorf("%q, want %q", got, c.want)
		}
	}
}
