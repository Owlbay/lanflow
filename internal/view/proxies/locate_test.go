package proxies

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/model"
)

// 定位当前节点 clears the search, scrolls to the current member of the group
// shown and tints it for a moment; group icons decode from the fake's inline
// SVG.
func TestLocateAndGroupIcons(t *testing.T) {
	api := fake.NewInstant()
	_ = api.SaveUIState(model.UIState{ProxyGroupSel: "流媒体"})
	e, _ := testEnv(api)
	p := New(e)
	tt := open(p, 1000, 800)
	now := ""
	for _, g := range api.Proxies().Groups {
		if g.Name == "流媒体" {
			now = g.Now
		}
	}
	p.query = now[:len("香")]
	tt.Frame()
	chooseIn(t, tt, "更多", "定位当前节点")
	if p.query != "" || p.locate.group != "流媒体" || p.locate.until.IsZero() {
		t.Fatalf("locate state: query %q %+v", p.query, p.locate)
	}
	tt.Frame()
	if !p.locate.shown {
		t.Fatal("the current member should have been revealed")
	}
	if r, ok := tt.Find(now); !ok || r.Y > 800 {
		t.Fatalf("%s at %+v (%v)", now, r, ok)
	}
	tt.Advance(highlightFor)
	tt.Frame()
	if p.locate != (locateState{}) {
		t.Fatalf("still tinted: %+v", p.locate)
	}
	if _, ok := p.icons[api.Proxies().Groups[0].Icon]; !ok {
		t.Fatal("the group's inline SVG icon should decode and be cached")
	}
	if decodeIcon([]byte("not an image")) != nil {
		t.Fatal("garbage must not decode")
	}
}

// iconAPI serves group icons from a map.
type iconAPI struct {
	*fake.Fake
	data map[string][]byte
}

func (a *iconAPI) IconData(ref string) ([]byte, bool) {
	if d, ok := a.data[ref]; ok {
		return d, true
	}
	return a.Fake.IconData(ref)
}

func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewPaletted(image.Rect(0, 0, w, h), color.Palette{color.White})); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// TestRasterIconsBoundedAndOffThread: a raster group icon is decoded by
// the decode hook (a goroutine in the app), kept scaled down, and one
// whose header tells of a huge picture is refused without decoding it.
func TestRasterIconsBoundedAndOffThread(t *testing.T) {
	f := fake.NewInstant()
	api := &iconAPI{Fake: f, data: map[string][]byte{
		"ok.png":   pngOf(t, 512, 512),
		"bomb.png": pngOf(t, 4096, 4096), // a small file over procicon.MaxPixels
	}}
	if n := len(api.data["bomb.png"]); n > 512<<10 {
		t.Fatalf("the bomb is %d bytes: over the service's limit, so no test of the view", n)
	}
	e, _ := testEnv(f)
	e.API = api
	p := New(e)
	var jobs []func()
	p.decode = func(fn func()) { jobs = append(jobs, fn) }
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Children(func() {
			p.groupIcon(c, "ok.png", ui.Color{})
			p.groupIcon(c, "bomb.png", ui.Color{})
		})
	}, 200, 100)
	tt.Frame()
	if len(jobs) != 2 || len(p.icons) != 0 {
		t.Fatalf("decoding started %d jobs on the first build, %d icons decoded in the view", len(jobs), len(p.icons))
	}
	for _, j := range jobs {
		j()
	}
	tt.Frame()
	tt.Frame()
	if len(jobs) != 2 {
		t.Fatalf("decoded again: %d jobs", len(jobs))
	}
	b, ok := p.icons["ok.png"].(*ui.Bitmap)
	if !ok {
		t.Fatalf("ok.png not decoded: %T", p.icons["ok.png"])
	}
	if w, h := ui.ImageSize(b); w != iconEdge || h != iconEdge {
		t.Fatalf("ok.png kept at %v×%v, want %d", w, h, iconEdge)
	}
	if _, ok := p.icons["bomb.png"]; ok || !p.iconFail["bomb.png"] {
		t.Fatal("the huge picture must be refused")
	}
	if decodeIcon(api.data["bomb.png"]) != nil {
		t.Fatal("decodeIcon decoded the huge picture")
	}
}

// TestHiddenClearsCachesAndDiscardsStaleIconDecodes verifies that Hidden()
// releases all cached snapshots, filter/sort entries, lists, and icons, and
// increments iconGen so in-flight icon decodes discard stale results without
// polluting iconDone, clobbering newer decode jobs, or triggering redraws.
func TestHiddenClearsCachesAndDiscardsStaleIconDecodes(t *testing.T) {
	f := fake.NewInstant()
	if _, err := f.SaveManualNode(model.ManualNode{Name: "m1", Type: model.ProxyTypeSOCKS5, Server: "1.2.3.4", Port: 1080}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.SetProxyChains([]model.ProxyChain{{Name: "ch1", Hops: []string{"香港 01", "东京 03"}, Enabled: true}}); err != nil {
		t.Fatal(err)
	}
	api := &iconAPI{Fake: f, data: map[string][]byte{
		"ok.png":       pngOf(t, 64, 64),
		"bad.png":      []byte("not a png"),
		"inflight.png": pngOf(t, 64, 64),
	}}
	e, _ := testEnv(f)
	e.API = api
	redraws := 0
	e.Redraw = func() { redraws++ }

	p := New(e)
	var jobs []func()
	p.decode = func(fn func()) { jobs = append(jobs, fn) }

	// Populate snapshot, filterCache, visGroups, lists, and icons.
	tt := open(p, 900, 700)
	tt.Frame()
	if !p.pxOK || len(p.px.Groups) == 0 || len(p.filterCache) == 0 || !p.visGroupsOK || len(p.groupNameSet) == 0 || !p.listsLoaded || len(p.manualNodes) == 0 || len(p.chainList) == 0 {
		t.Fatalf("expected populated caches before Hidden(): pxOK=%v groups=%d filter=%d visOK=%v names=%d lists=%v manual=%d chains=%d",
			p.pxOK, len(p.px.Groups), len(p.filterCache), p.visGroupsOK, len(p.groupNameSet), p.listsLoaded, len(p.manualNodes), len(p.chainList))
	}

	// Decode ok.png and bad.png to completion, and queue inflight.png.
	iconTester := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Children(func() {
			p.groupIcon(c, "ok.png", ui.Color{})
			p.groupIcon(c, "bad.png", ui.Color{})
		})
	}, 200, 100)
	iconTester.Frame()
	for _, j := range jobs {
		j()
	}
	jobs = nil
	iconTester.Frame()
	if _, ok := p.icons["ok.png"]; !ok || !p.iconFail["bad.png"] {
		t.Fatalf("expected ok.png cached and bad.png failed: icons=%v fail=%v", p.icons, p.iconFail)
	}

	// Start an in-flight decode and also place an unconsumed image in iconDone.
	_ = p.loadIcon("inflight.png")
	if len(jobs) != 1 {
		t.Fatalf("expected 1 in-flight job, got %d", len(jobs))
	}
	staleJob := jobs[0]
	jobs = nil
	p.mu.Lock()
	p.iconDone["unconsumed.png"] = image.NewRGBA(image.Rect(0, 0, 8, 8))
	p.mu.Unlock()

	redrawsBefore := redraws
	p.Hidden()

	// Verify all caches and state cleared.
	if p.pxOK || len(p.px.Groups) != 0 || len(p.px.Proxies) != 0 {
		t.Fatalf("px not cleared: pxOK=%v groups=%d proxies=%d", p.pxOK, len(p.px.Groups), len(p.px.Proxies))
	}
	if len(p.filterCache) != 0 || p.visGroups != nil || p.visGroupsOK || p.groupNameSet != nil || len(p.tallies) != 0 {
		t.Fatalf("derived caches not cleared: filter=%d vis=%v visOK=%v names=%v tallies=%v",
			len(p.filterCache), p.visGroups, p.visGroupsOK, p.groupNameSet, p.tallies)
	}
	if p.listsLoaded || p.manualNodes != nil || p.chainList != nil || p.manualByName != nil || p.chainByName != nil {
		t.Fatalf("lists not cleared: loaded=%v manual=%v chain=%v", p.listsLoaded, p.manualNodes, p.chainList)
	}
	if len(p.icons) != 0 || len(p.iconFail) != 0 {
		t.Fatalf("icon maps not cleared: icons=%d fail=%d", len(p.icons), len(p.iconFail))
	}
	p.mu.Lock()
	gen1, doneLen, busyLen := p.iconGen, len(p.iconDone), len(p.iconBusy)
	p.mu.Unlock()
	if gen1 != 1 || doneLen != 0 || busyLen != 0 {
		t.Fatalf("mu-guarded icon state not cleared: gen=%d done=%d busy=%d", gen1, doneLen, busyLen)
	}

	// Completing the stale job while hidden must discard its result and not redraw.
	staleJob()
	p.mu.Lock()
	doneAfterStale, busyAfterStale := len(p.iconDone), len(p.iconBusy)
	p.mu.Unlock()
	if doneAfterStale != 0 || busyAfterStale != 0 || redraws != redrawsBefore {
		t.Fatalf("stale decode leaked after Hidden(): done=%d busy=%d redraws=%d->%d",
			doneAfterStale, busyAfterStale, redrawsBefore, redraws)
	}

	// Race test: start decode #1 -> Hidden() -> return and start decode #2 ->
	// decode #1 finishes first -> must not clobber decode #2's iconBusy or iconDone.
	_ = p.loadIcon("inflight.png")
	if len(jobs) != 1 {
		t.Fatalf("expected job #1, got %d", len(jobs))
	}
	job1 := jobs[0]
	jobs = nil

	p.Hidden()

	_ = p.loadIcon("inflight.png")
	if len(jobs) != 1 {
		t.Fatalf("expected job #2, got %d", len(jobs))
	}
	job2 := jobs[0]
	jobs = nil

	redrawsBefore = redraws
	job1() // stale!
	p.mu.Lock()
	stillBusy := p.iconBusy["inflight.png"]
	_, staleDone := p.iconDone["inflight.png"]
	p.mu.Unlock()
	if !stillBusy || staleDone || redraws != redrawsBefore {
		t.Fatalf("stale job #1 interfered with job #2: busy=%v done=%v redraws=%d->%d",
			stillBusy, staleDone, redrawsBefore, redraws)
	}

	job2() // current!
	p.mu.Lock()
	busyAfter2 := p.iconBusy["inflight.png"]
	img2, ok2 := p.iconDone["inflight.png"]
	p.mu.Unlock()
	if busyAfter2 || !ok2 || img2 == nil || redraws != redrawsBefore+1 {
		t.Fatalf("current job #2 did not publish: busy=%v ok=%v img=%v redraws=%d->%d",
			busyAfter2, ok2, img2 != nil, redrawsBefore, redraws)
	}
}

// switchableProxyAPI wraps fake.Fake so tests can swap ProxySnapshot and emit
// TopicProxies (e.g., to simulate switching subscriptions).
type switchableProxyAPI struct {
	*fake.Fake
	mu        sync.Mutex
	snap      model.ProxySnapshot
	iconData  map[string][]byte
	listeners []func(app.Topic)
}

func (a *switchableProxyAPI) Proxies() model.ProxySnapshot {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.snap
}

func (a *switchableProxyAPI) IconData(ref string) ([]byte, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	d, ok := a.iconData[ref]
	return d, ok
}

func (a *switchableProxyAPI) OnChange(fn func(app.Topic)) func() {
	a.mu.Lock()
	a.listeners = append(a.listeners, fn)
	a.mu.Unlock()
	return func() {}
}

func (a *switchableProxyAPI) setSnapshot(snap model.ProxySnapshot) {
	a.mu.Lock()
	a.snap = snap
	ls := append(([]func(app.Topic))(nil), a.listeners...)
	a.mu.Unlock()
	for _, fn := range ls {
		fn(app.TopicProxies)
	}
}

// TestSubscriptionSwitchPrunesStaleIcons verifies that when pxGen advances and
// groups change (e.g. switching subscriptions), icons no longer referenced by
// any group are pruned while still-referenced icons stay cached.
func TestSubscriptionSwitchPrunesStaleIcons(t *testing.T) {
	f := fake.NewInstant()
	svgA := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><circle cx="8" cy="8" r="6"/></svg>`)
	svgShared := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><rect width="12" height="12"/></svg>`)
	api := &switchableProxyAPI{
		Fake: f,
		iconData: map[string][]byte{
			"sub1-only.svg": svgA,
			"shared.svg":    svgShared,
			"sub1-bad.svg":  []byte("not-an-svg"),
		},
		snap: model.ProxySnapshot{
			MainGroup: "G1",
			Groups: []model.ProxyGroup{
				{Name: "G1", Type: model.GroupSelect, Icon: "sub1-only.svg", All: []string{"n1"}, Now: "n1"},
				{Name: "Shared", Type: model.GroupSelect, Icon: "shared.svg", All: []string{"n1"}, Now: "n1"},
				{Name: "Bad", Type: model.GroupSelect, Icon: "sub1-bad.svg", All: []string{"n1"}, Now: "n1"},
			},
			Proxies: map[string]model.Proxy{"n1": {Name: "n1", Type: "Trojan", Delay: 40}},
		},
	}
	e, _ := testEnv(f)
	e.API = api
	p := New(e)
	p.decode = func(fn func()) { fn() }

	tt := open(p, 900, 700)
	tt.Frame()
	if _, ok := p.icons["sub1-only.svg"]; !ok {
		t.Fatal("expected sub1-only.svg cached")
	}
	if _, ok := p.icons["shared.svg"]; !ok {
		t.Fatal("expected shared.svg cached")
	}
	if !p.iconFail["sub1-bad.svg"] {
		t.Fatal("expected sub1-bad.svg marked failed")
	}

	// Same subscription delay update (same icons referenced): nothing pruned.
	snap1Updated := api.Proxies()
	snap1Updated.Proxies = map[string]model.Proxy{"n1": {Name: "n1", Type: "Trojan", Delay: 25}}
	api.setSnapshot(snap1Updated)
	tt.Frame()
	if _, ok := p.icons["sub1-only.svg"]; !ok {
		t.Fatal("sub1-only.svg should stay cached when still referenced")
	}
	if _, ok := p.icons["shared.svg"]; !ok {
		t.Fatal("shared.svg should stay cached when still referenced")
	}

	// Switch to subscription 2 where sub1-only.svg and sub1-bad.svg are gone,
	// while shared.svg is still referenced.
	api.setSnapshot(model.ProxySnapshot{
		MainGroup: "G2",
		Groups: []model.ProxyGroup{
			{Name: "G2", Type: model.GroupSelect, Icon: "shared.svg", All: []string{"n2"}, Now: "n2"},
		},
		Proxies: map[string]model.Proxy{"n2": {Name: "n2", Type: "VLESS", Delay: 50}},
	})
	tt.Frame()
	if _, ok := p.icons["sub1-only.svg"]; ok {
		t.Fatal("stale sub1-only.svg should have been pruned after subscription switch")
	}
	if p.iconFail["sub1-bad.svg"] {
		t.Fatal("stale sub1-bad.svg should have been pruned from iconFail")
	}
	if _, ok := p.icons["shared.svg"]; !ok {
		t.Fatal("still-referenced shared.svg should remain cached after subscription switch")
	}
}
