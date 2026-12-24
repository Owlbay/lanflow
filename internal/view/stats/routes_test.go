package stats

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

func TestBuildRoutePaletteColorsAndCap(t *testing.T) {
	theme := ui.LightTheme()
	var routes []model.StatsRouteTraffic
	for i := 1; i <= 7; i++ {
		routes = append(routes, model.StatsRouteTraffic{
			Route:    fmt.Sprintf("Node-%d", i),
			Download: int64((10 - i) * 100),
			Upload:   int64(10 - i),
			Requests: int64(10 - i),
		})
	}
	routes = append(routes,
		model.StatsRouteTraffic{Route: "DIRECT", Download: 500, Requests: 5},
		model.StatsRouteTraffic{Route: "REJECT", Download: 20, Requests: 1},
	)
	st := model.TrafficStats{
		Series: []model.StatsPoint{{Download: 4500, Requests: 40, Routes: routes}},
	}
	pal := buildRoutePalette(st, model.StatsDevice, theme, false, nil)
	// Top 5 proxy nodes + 其他节点 + DIRECT + REJECT = 8 entries.
	if len(pal.entries) != 8 {
		t.Fatalf("palette entries = %d, want 8: %+v", len(pal.entries), pal.entries)
	}
	if pal.entries[0].key != "Node-1" || pal.entries[0].color != theme.Accent {
		t.Fatalf("entry 0 = %+v, want Node-1 with Accent", pal.entries[0])
	}
	// specs/ui-redesign §3.1: the second is Up, then the hues in turn.
	after := []ui.Color{ui.Hex("#7A5AF0"), ui.Hex("#FF2D55"), ui.Hex("#30B0C7"), ui.Hex("#FF9500")}
	for i := 1; i < env.MaxNamedRoutes; i++ {
		wantCol := after[i-1]
		if pal.entries[i].color != wantCol {
			t.Fatalf("entry %d color = %+v, want %+v", i, pal.entries[i].color, wantCol)
		}
	}
	if !pal.entries[5].isOther || pal.entries[5].down != 400+300 {
		t.Fatalf("entry 5 (folded tail) = %+v", pal.entries[5])
	}
	if pal.entries[6].key != "DIRECT" || pal.entries[6].color != ui.Hex("#B4B4BD") {
		t.Fatalf("DIRECT entry = %+v", pal.entries[6])
	}
	if pal.entries[7].key != "REJECT" || pal.entries[7].color != theme.Danger {
		t.Fatalf("REJECT entry = %+v", pal.entries[7])
	}
}

func TestRouteSegmentsAndLegacyFallback(t *testing.T) {
	theme := ui.LightTheme()
	st := model.TrafficStats{
		Series: []model.StatsPoint{{
			Download: 1000,
			Routes: []model.StatsRouteTraffic{
				{Route: "东京 03", Download: 600},
				{Route: "DIRECT", Download: 400},
			},
		}},
	}
	pal := buildRoutePalette(st, model.StatsDomain, theme, false, nil)
	valOf := func(r model.StatsRouteTraffic) int64 { return r.Download }

	if segs := pal.segments(nil, 1000, valOf, theme); segs != nil {
		t.Fatalf("legacy nil routes should yield nil segments, got %+v", segs)
	}
	segs := pal.segments([]model.StatsRouteTraffic{
		{Route: "东京 03", Download: 500},
		{Route: "DIRECT", Download: 200},
	}, 1000, valOf, theme)
	if len(segs) != 3 || segs[0].key != "东京 03" || segs[1].key != "DIRECT" || segs[2].val != 300 {
		t.Fatalf("partial legacy segments = %+v", segs)
	}
}

func TestPageRendersRouteLegendsAndLegacyStats(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 1200, 760)
	tt.Frame()
	for _, want := range []string{"香港 01", "东京 03", "直连"} {
		if !tt.HasText(want) {
			t.Errorf("missing route legend %q in traffic mode: %q", want, tt.Texts())
		}
	}
	p.metric = metricRequests
	tt.Frame()
	for _, want := range []string{"香港 01", "东京 03", "直连"} {
		if !tt.HasText(want) {
			t.Errorf("missing route legend %q in requests mode: %q", want, tt.Texts())
		}
	}

	// Legacy stats (no Routes) still render cleanly with classic 下载/上传 legends.
	now := time.Date(2026, 12, 10, 10, 0, 0, 0, time.Local)
	legacyAPI := &fixedStatsAPI{
		Fake: fake.NewInstant(),
		st: model.TrafficStats{
			Range:  model.StatsToday,
			Hourly: true,
			Totals: model.StatsTotals{Upload: 1 << 20, Download: 10 << 20, Requests: 12, Devices: 1},
			Series: []model.StatsPoint{{Time: now, Upload: 1 << 20, Download: 10 << 20, Requests: 12}},
			Buckets: map[model.StatsDimension][]model.StatsBucket{
				model.StatsDevice: {{Key: "127.0.0.1", Upload: 1 << 20, Download: 10 << 20, Requests: 12, LastSeen: now}},
			},
		},
	}
	eLegacy, _ := testEnv(legacyAPI.Fake)
	eLegacy.API = legacyAPI
	pLegacy := New(eLegacy)
	ttLegacy := ui.NewTester(pLegacy.View, 1200, 760)
	ttLegacy.Frame()
	if !ttLegacy.HasText("下载") || !ttLegacy.HasText("上传") || !ttLegacy.HasText("本机") {
		t.Errorf("legacy fallback failed: %q", ttLegacy.Texts())
	}
}
