package overview

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// TestHiddenReleasesTransientCachesAndRerenders verifies that Hidden() drops
// transient caches (ground canvas, hits, scratch buffers) while keeping the
// coastlines, and subsequent View() frames render cleanly.
func TestHiddenReleasesTransientCachesAndRerenders(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 960, 640)
	tt.Frame()

	landLen := len(p.land.rings)
	if landLen == 0 {
		t.Fatal("expected the coastlines to be decoded after first frame")
	}
	if len(p.hits) == 0 || p.ground.cv == nil {
		t.Fatalf("expected hits (%d) and ground canvas (%v) after first frame", len(p.hits), p.ground.cv != nil)
	}

	p.Hidden()

	if p.ground.cv != nil || p.ground.valid {
		t.Fatal("Hidden must release ground canvas")
	}
	if p.hits != nil {
		t.Fatal("Hidden must release hit arcs")
	}
	b := &p.view.buf
	if b.line != nil || b.labels != nil || b.labelSizes != nil || b.seen != nil {
		t.Fatal("Hidden must release transient globeBuffers slices and maps")
	}
	if len(p.land.rings) != landLen {
		t.Fatalf("Hidden must preserve the coastlines: %d vs %d", len(p.land.rings), landLen)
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

// TestLabelAndDescriptionCaches verifies youLabel and mapDescCache return identical output and invalidate on changes.
func TestLabelAndDescriptionCaches(t *testing.T) {
	origLang := i18n.Lang()
	t.Cleanup(func() { i18n.SetLang(origLang) })
	i18n.SetLang(i18n.ZH)

	var buf globeBuffers
	y1 := buf.formatYouLabel("上海", false)
	if y2 := buf.formatYouLabel("上海", false); y2 != y1 {
		t.Fatalf("youLabel mismatch: %q vs %q", y1, y2)
	}
	y3 := buf.formatYouLabel("上海", true)
	if y3 == y1 {
		t.Fatalf("youLabel should update when guessed changes: %q", y3)
	}

	you := &model.Place{Country: "CN", City: "上海"}
	rs := []route{{ExitRoute: model.ExitRoute{Group: "节点选择"}, place: &model.Place{Country: "JP", City: "东京"}}}
	var mc mapDescCache
	d1 := mc.get(you, rs, false)
	want := mapDescription(you, rs) + i18n.T("。拖动可旋转地球，滚轮缩放，双击复位")
	if d1 != want {
		t.Fatalf("desc = %q, want %q", d1, want)
	}
	if d2 := mc.get(you, rs, false); d2 != d1 {
		t.Fatalf("cached desc mismatch: %q vs %q", d2, d1)
	}
	// A finger's gestures are others.
	if touch := mc.get(you, rs, true); touch != mapDescription(you, rs)+i18n.T("。左右滑动可旋转地球，双指缩放，双击复位") {
		t.Fatalf("desc on a touch screen = %q", touch)
	}
	// Language change invalidates both youLabel and mapDescCache.
	i18n.SetLang(i18n.EN)
	if dEN := mc.get(you, rs, false); dEN == d1 {
		t.Fatalf("mapDescCache should invalidate on language switch: %q", dEN)
	}
	if yEN := buf.formatYouLabel("上海", true); yEN == y3 {
		t.Fatalf("youLabel should invalidate on language switch: %q", yEN)
	}
}

func BenchmarkMapDescCacheHit(b *testing.B) {
	you := &model.Place{Country: "CN", City: "上海"}
	rs := []route{
		{ExitRoute: model.ExitRoute{Group: "节点选择"}, place: &model.Place{Country: "JP", City: "东京"}},
		{ExitRoute: model.ExitRoute{Group: "流媒体"}, place: &model.Place{Country: "HK", City: "香港"}},
	}
	var mc mapDescCache
	_ = mc.get(you, rs, false)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = mc.get(you, rs, false)
	}
}
