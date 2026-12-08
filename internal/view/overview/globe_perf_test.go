package overview

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// TestArcBuildDashesCachedAndClipped verifies that buildDashes:
//  1. produces visible dashes separated by NaN (hidden) breakpoints for single-call StrokePolyline;
//  2. omits dashes outside the clip rectangle when zoomed in;
//  3. reuses the cached polyline without rebuilding when arc.key and clip are unchanged;
//  4. rebuilds when arc.key or clip changes.
func TestArcBuildDashesCachedAndClipped(t *testing.T) {
	g := newGlobeProj(30, 120, 300, 200, 200)
	from := unitVec(35.68, 139.69) // Tokyo
	to := unitVec(37.77, -122.42)  // San Francisco (partial front/limb)
	var a arc
	a.build(g, from, to, arcLift(from, to, 0)*0.6, destSamples)

	full := a.buildDashes(ui.Rect{})
	if len(full) < 5 {
		t.Fatalf("expected multiple dashes in polyline, got len=%d", len(full))
	}
	// Pattern must be [p0, p1, NaN, p2, p3, NaN, ..., pN-1, pN] => len == 3*K - 1.
	if (len(full)+1)%3 != 0 {
		t.Fatalf("unexpected dashed polyline length %d (want 3*k-1)", len(full))
	}
	seps := 0
	for i, pt := range full {
		isBreak := math.IsNaN(float64(pt[0])) && math.IsNaN(float64(pt[1]))
		if i%3 == 2 {
			if !isBreak {
				t.Fatalf("index %d: expected NaN separator, got %v", i, pt)
			}
			seps++
		} else if isBreak {
			t.Fatalf("index %d: unexpected NaN in dash endpoint", i)
		}
	}
	if seps == 0 {
		t.Fatal("expected at least one NaN separator between dashes")
	}

	startPt := full[0]
	fullLen := len(full)

	// Verify cache hit when arc.key and clip are unchanged: plant a sentinel
	// in the cached slice and confirm buildDashes returns it untouched.
	sentinel := [2]float32{-9999, -8888}
	a.dashes[0] = sentinel
	a.build(g, from, to, arcLift(from, to, 0)*0.6, destSamples) // same key -> no rebuild
	again := a.buildDashes(ui.Rect{})
	if again[0] != sentinel {
		t.Fatalf("expected cached dashes to be reused without rebuild, got %v", again[0])
	}

	// Clipping to a small box around the start of the arc omits off-card dashes.
	smallClip := ui.Rect{X: startPt[0] - 12, Y: startPt[1] - 12, W: 24, H: 24}
	clipped := a.buildDashes(smallClip)
	if len(clipped) == 0 || len(clipped) >= fullLen {
		t.Fatalf("expected clipped dashes (0 < %d < %d)", len(clipped), fullLen)
	}
	for i := 0; i < len(clipped); i += 3 {
		p0, p1 := clipped[i], clipped[i+1]
		if !inRect(smallClip, p0) && !inRect(smallClip, p1) {
			t.Fatalf("dash %d (%v -> %v) lies completely outside clip %+v", i/3, p0, p1, smallClip)
		}
	}

	// Rotating the globe changes arc.key, invalidating dashOK and rebuilding dashes.
	a.dashes[0] = sentinel
	gRot := newGlobeProj(30, 125, 300, 200, 200)
	a.build(gRot, from, to, arcLift(from, to, 0)*0.6, destSamples)
	if a.dashOK {
		t.Fatal("arc.build with a new key must invalidate dashOK")
	}
	rebuilt := a.buildDashes(ui.Rect{})
	if len(rebuilt) < 2 || rebuilt[0] == sentinel {
		t.Fatalf("expected dashes to rebuild after rotation, got len=%d first=%v", len(rebuilt), rebuilt[0])
	}

	// Pre-blended dash colour must be opaque (A == 255) so MyGo takes the GPU fast path.
	th := ui.LightTheme()
	ground := over(th.Surface, th.TextMuted.Alpha(0.07))
	if c := over(ground, th.Accent.Alpha(0.3)); c.A != 255 {
		t.Fatalf("expected opaque pre-blended dash colour, got alpha=%d", c.A)
	}
}

// countingLookupAPI counts LookupIP calls to verify GeoIP cache hits and promotions.
type countingLookupAPI struct {
	app.API
	lookups map[string]int
}

func (a *countingLookupAPI) LookupIP(ip string) model.EndpointInfo {
	a.lookups[ip]++
	return model.EndpointInfo{
		IP:    ip,
		Place: &model.Place{Country: "US", City: "美国", Lat: 37.77, Lon: -122.42},
	}
}

// TestGeoIPTwoGenerationRotationAndPromotion verifies that:
//  1. filling cur to geoGenCap rotates cur -> prev without a cliff eviction;
//  2. hot entries queried from prev are promoted back into cur and survive subsequent rotations;
//  3. cold entries left in prev are evicted on the following rotation.
func TestGeoIPTwoGenerationRotationAndPromotion(t *testing.T) {
	f := fake.NewInstant()
	api := &countingLookupAPI{API: f, lookups: map[string]int{}}
	e, _ := testEnv(f)
	e.API = api
	p := New(e)

	// Fill generation 1 completely with geoGenCap distinct IPs.
	for i := 0; i < geoGenCap; i++ {
		ip := fmt.Sprintf("10.0.%d.%d", i/256, i%256)
		if pl := p.countryOf(ip); pl == nil || pl.Country != "US" {
			t.Fatalf("lookup %s failed: %+v", ip, pl)
		}
	}
	if len(p.dests.cur) != geoGenCap || len(p.dests.prev) != 0 {
		t.Fatalf("before rotation: cur=%d prev=%d", len(p.dests.cur), len(p.dests.prev))
	}

	hotIP := "10.0.0.0"
	coldIP := "10.0.0.1"

	// Trigger rotation #1: cur becomes prev, new IP goes into fresh cur.
	p.countryOf("10.1.0.0")
	if len(p.dests.prev) != geoGenCap || len(p.dests.cur) != 1 {
		t.Fatalf("after rotation 1: cur=%d prev=%d", len(p.dests.cur), len(p.dests.prev))
	}

	// Query hotIP: must hit prev (no LookupIP call) and promote into cur.
	beforeHot := api.lookups[hotIP]
	if pl := p.countryOf(hotIP); pl == nil || pl.Country != "US" {
		t.Fatalf("hotIP lookup failed: %+v", pl)
	}
	if api.lookups[hotIP] != beforeHot {
		t.Fatalf("hotIP should hit prev without API lookup: %d -> %d", beforeHot, api.lookups[hotIP])
	}
	if _, ok := p.dests.cur[hotIP]; !ok {
		t.Fatal("hotIP should be promoted into cur")
	}

	// Fill cur to trigger rotation #2 (gen 1's old prev is discarded; gen 2's cur becomes prev).
	for i := 1; i < geoGenCap; i++ {
		p.countryOf(fmt.Sprintf("10.2.%d.%d", i/256, i%256))
	}
	// hotIP was promoted into gen 2's cur, so after rotation #2 it is still in prev!
	if pl := p.countryOf(hotIP); pl == nil || api.lookups[hotIP] != beforeHot {
		t.Fatalf("hotIP must survive rotation #2 via promotion: lookups=%d want=%d", api.lookups[hotIP], beforeHot)
	}
	// coldIP was never touched during gen 2, so it was evicted on rotation #2.
	beforeCold := api.lookups[coldIP]
	p.countryOf(coldIP)
	if api.lookups[coldIP] != beforeCold+1 {
		t.Fatalf("coldIP should have been evicted after two rotations: lookups=%d want=%d", api.lookups[coldIP], beforeCold+1)
	}
}

// TestHiddenReleasesTransientCachesAndRerenders verifies that Hidden() drops
// transient caches (ground canvas, prev GeoIP generation, hits, scratch buffers)
// while keeping static land vectors, and subsequent View() frames render cleanly.
func TestHiddenReleasesTransientCachesAndRerenders(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 960, 640)
	tt.Frame()

	// Populate prev generation as well so we can verify Hidden clears it.
	p.dests.prev = map[string]*model.Place{"1.1.1.1": {Country: "US", City: "美国"}}
	landLen := len(p.land.vecs)
	if landLen == 0 {
		t.Fatal("expected land vectors to be populated after first frame")
	}
	if len(p.hits) == 0 || p.ground.cv == nil {
		t.Fatalf("expected hits (%d) and ground canvas (%v) after first frame", len(p.hits), p.ground.cv != nil)
	}

	p.Hidden()

	if p.ground.cv != nil || p.ground.valid {
		t.Fatal("Hidden must release ground canvas")
	}
	if p.dests.prev != nil {
		t.Fatal("Hidden must release previous GeoIP generation")
	}
	if p.hits != nil {
		t.Fatal("Hidden must release hit arcs")
	}
	b := &p.view.buf
	if b.destArcs != nil || b.line != nil || b.labels != nil || b.labelSizes != nil || b.seen != nil {
		t.Fatal("Hidden must release transient globeBuffers slices and maps")
	}
	if len(p.land.vecs) != landLen {
		t.Fatalf("Hidden must preserve static land vectors: %d vs %d", len(p.land.vecs), landLen)
	}

	// Next View() frames must rebuild everything cleanly without panicking.
	tt.Frame()
	tt.Frame()
	if len(p.hits) == 0 || p.ground.cv == nil {
		t.Fatalf("expected hits (%d) and ground canvas (%v) to rebuild on next View", len(p.hits), p.ground.cv != nil)
	}
}

// TestAddHitSkipsCopyWhenArcUnchanged verifies that addHit reuses previously
// computed hit points when arc.key is unchanged and refreshes when it changes.
func TestAddHitSkipsCopyWhenArcUnchanged(t *testing.T) {
	p := &Page{}
	g := newGlobeProj(30, 120, 300, 200, 180)
	from, to := unitVec(31.23, 121.47), unitVec(35.68, 139.69)
	var a arc
	a.build(g, from, to, arcLift(from, to, 0), arcSamples)

	p.addHit("节点选择", &a, 100, 100)
	if len(p.hits) != 1 || len(p.hits[0].pts) != arcSamples+1 {
		t.Fatalf("unexpected hit arc: %+v", p.hits)
	}
	sentinel := [2]float32{-1234, -5678}
	p.hits[0].pts[0] = sentinel

	// Simulate next frame: p.hits is reset to [:0], same arc key.
	p.hits = p.hits[:0]
	p.addHit("节点选择", &a, 100, 100)
	if p.hits[0].pts[0] != sentinel {
		t.Fatalf("addHit should skip copying points when arc.key matches, got %v", p.hits[0].pts[0])
	}

	// Rotate globe -> new arc.key -> points must refresh.
	g2 := newGlobeProj(30, 125, 300, 200, 180)
	a.build(g2, from, to, arcLift(from, to, 0), arcSamples)
	p.hits = p.hits[:0]
	p.addHit("节点选择", &a, 110, 105)
	if p.hits[0].pts[0] == sentinel {
		t.Fatal("addHit must recopy points when arc.key changes")
	}
}

// TestLabelAndDescriptionCaches verifies speedText, exitLabel, youLabel,
// and mapDescCache return identical output and invalidate on changes.
func TestLabelAndDescriptionCaches(t *testing.T) {
	origLang := i18n.Lang()
	t.Cleanup(func() { i18n.SetLang(origLang) })
	i18n.SetLang(i18n.ZH)

	f := &flow{speed: 1024 * 1024}
	s1 := f.formattedSpeed()
	f.speed = 1024*1024 + 0.7 // same int64 truncation
	if s2 := f.formattedSpeed(); s2 != s1 {
		t.Fatalf("speedText changed for same int64: %q vs %q", s1, s2)
	}
	f.speed = 2 * 1024 * 1024
	if s3 := f.formattedSpeed(); s3 == s1 {
		t.Fatalf("speedText did not update on new speed: %q", s3)
	}

	l1 := f.exitLabel(true, "JP", "东京", "")
	if l2 := f.exitLabel(true, "JP", "东京", ""); l2 != l1 {
		t.Fatalf("exitLabel mismatch: %q vs %q", l1, l2)
	}
	if l3 := f.exitLabel(true, "JP", "东京", s1); l3 == l1 {
		t.Fatalf("exitLabel should update when speed suffix changes: %q", l3)
	}

	var buf globeBuffers
	y1 := buf.formatYouLabel("上海", false)
	if y2 := buf.formatYouLabel("上海", false); y2 != y1 {
		t.Fatalf("youLabel mismatch: %q vs %q", y1, y2)
	}
	if y3 := buf.formatYouLabel("上海", true); y3 == y1 {
		t.Fatalf("youLabel should update when guessed changes: %q", y3)
	}

	you := &model.Place{Country: "CN", City: "上海"}
	rs := []route{{ExitRoute: model.ExitRoute{Group: "节点选择"}, place: &model.Place{Country: "JP", City: "东京"}}}
	dests := map[string][]dest{"节点选择": {{place: model.Place{Country: "US", City: "美国"}, conns: 2, seen: time.Now()}}}
	var mc mapDescCache
	d1 := mc.get(you, rs, dests)
	want := mapDescription(you, rs, dests) + i18n.T("。拖动可旋转地球，滚轮缩放，双击复位")
	if d1 != want {
		t.Fatalf("desc = %q, want %q", d1, want)
	}
	if d2 := mc.get(you, rs, dests); d2 != d1 {
		t.Fatalf("cached desc mismatch: %q vs %q", d2, d1)
	}
	// Language change invalidates both youLabel and mapDescCache.
	i18n.SetLang(i18n.EN)
	if dEN := mc.get(you, rs, dests); dEN == d1 {
		t.Fatalf("mapDescCache should invalidate on language switch: %q", dEN)
	}
	if yEN := buf.formatYouLabel("上海", false); yEN == y1 {
		t.Fatalf("youLabel should invalidate on language switch: %q", yEN)
	}
}

func BenchmarkArcBuildDashesCached(b *testing.B) {
	g := newGlobeProj(30, 120, 300, 200, 200)
	from, to := unitVec(35.68, 139.69), unitVec(37.77, -122.42)
	clip := ui.Rect{X: 0, Y: 0, W: 600, H: 400}
	var a arc
	a.build(g, from, to, arcLift(from, to, 0)*0.6, destSamples)
	a.buildDashes(clip)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		a.build(g, from, to, arcLift(from, to, 0)*0.6, destSamples)
		_ = a.buildDashes(clip)
	}
}

func BenchmarkArcBuildDashesRebuild(b *testing.B) {
	from, to := unitVec(35.68, 139.69), unitVec(37.77, -122.42)
	clip := ui.Rect{X: 0, Y: 0, W: 600, H: 400}
	var a arc
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		g := newGlobeProj(30, 120+float64(i%360)*0.25, 300, 200, 200)
		a.build(g, from, to, arcLift(from, to, 0)*0.6, destSamples)
		_ = a.buildDashes(clip)
	}
}

func BenchmarkMapDescCacheHit(b *testing.B) {
	you := &model.Place{Country: "CN", City: "上海"}
	rs := []route{
		{ExitRoute: model.ExitRoute{Group: "节点选择"}, place: &model.Place{Country: "JP", City: "东京"}},
		{ExitRoute: model.ExitRoute{Group: "流媒体"}, place: &model.Place{Country: "HK", City: "香港"}},
	}
	dests := map[string][]dest{
		"节点选择": {{place: model.Place{Country: "US", City: "美国"}}, {place: model.Place{Country: "NL", City: "荷兰"}}},
	}
	var mc mapDescCache
	_ = mc.get(you, rs, dests)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = mc.get(you, rs, dests)
	}
}

func BenchmarkGeoCacheHit(b *testing.B) {
	var d destState
	pl := &model.Place{Country: "US", City: "美国"}
	for i := 0; i < 512; i++ {
		d.geoPut(fmt.Sprintf("10.0.%d.%d", i/256, i%256), pl)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = d.geoGet("10.0.0.42")
	}
}
