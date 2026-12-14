package app

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"lanflow/internal/model"
)

func routeOf(rs []model.StatsRouteTraffic, name string) (model.StatsRouteTraffic, bool) {
	for _, r := range rs {
		if r.Route == name {
			return r, true
		}
	}
	return model.StatsRouteTraffic{}, false
}

func TestStatsRoutesRecordAndAggregate(t *testing.T) {
	t0 := time.Date(2026, 12, 10, 14, 0, 0, 0, time.Local)
	s := newStatsStore(t.TempDir(), func() time.Time { return t0 }, func(string) string { return "US" })

	c1 := statsConn("c1", "www.google.com", "127.0.0.1", 100, 1000) // 东京 03
	c2 := statsConn("c2", "api.google.com", "127.0.0.1", 200, 2000)
	c2.Chains = []string{"DIRECT"}
	c3 := statsConn("c3", "dl.google.com", "127.0.0.1", 50, 500)
	c3.CaptureLeg = true
	c3.Chains = []string{"lanflow-mitm"}
	c3.CaptureReturnChains = []string{"流媒体", "香港 01"}

	if !s.record([]model.Connection{c1, c2, c3}, t0) {
		t.Fatal("expected record to report change")
	}

	st := s.snapshot(model.StatsToday)
	pt := st.Series[14]
	if len(pt.Routes) != 3 {
		t.Fatalf("series routes = %+v, want 3", pt.Routes)
	}
	if r, ok := routeOf(pt.Routes, "DIRECT"); !ok || r.Upload != 200 || r.Download != 2000 || r.Requests != 1 {
		t.Fatalf("series DIRECT = %+v %v", r, ok)
	}
	if r, ok := routeOf(pt.Routes, "东京 03"); !ok || r.Upload != 100 || r.Download != 1000 || r.Requests != 1 {
		t.Fatalf("series 东京 03 = %+v %v", r, ok)
	}
	if r, ok := routeOf(pt.Routes, "香港 01"); !ok || r.Upload != 50 || r.Download != 500 || r.Requests != 1 {
		t.Fatalf("series 香港 01 (capture return) = %+v %v", r, ok)
	}

	dom, ok := bucketOf(st, model.StatsDomain, "google.com")
	if !ok {
		t.Fatal("missing google.com bucket")
	}
	if r, ok := routeOf(dom.Routes, "DIRECT"); !ok || r.Download != 2000 || r.Requests != 1 {
		t.Fatalf("domain DIRECT = %+v %v", r, ok)
	}
	if r, ok := routeOf(dom.Routes, "香港 01"); !ok || r.Download != 500 || r.Requests != 1 {
		t.Fatalf("domain 香港 01 = %+v %v", r, ok)
	}
	if r, ok := routeOf(dom.Routes, "东京 03"); !ok || r.Download != 1000 || r.Requests != 1 {
		t.Fatalf("domain 东京 03 = %+v %v", r, ok)
	}
}

func TestStatsRoutesCapAndPersistence(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.Local)
	s := newStatsStore(dir, func() time.Time { return now }, nil)

	const n = 2*statsRouteCap + 5
	conns := make([]model.Connection, 0, n)
	var sumUp, sumDown int64
	for i := 0; i < n; i++ {
		up, down := int64(10*(i+1)), int64(100*(i+1))
		sumUp += up
		sumDown += down
		c := statsConn(fmt.Sprintf("r%d", i), "example.com", "127.0.0.1", up, down)
		c.Chains = []string{"Select", fmt.Sprintf("Node-%02d", i)}
		conns = append(conns, c)
	}
	s.record(conns, now)
	if err := s.flush(); err != nil {
		t.Fatal(err)
	}

	fresh := newStatsStore(dir, func() time.Time { return now }, nil)
	if err := fresh.load(); err != nil {
		t.Fatal(err)
	}
	st := fresh.snapshot(model.StatsToday)
	pt := st.Series[9]
	if len(pt.Routes) != statsRouteCap+1 {
		t.Fatalf("persisted point routes = %d, want %d", len(pt.Routes), statsRouteCap+1)
	}
	var gotUp, gotDown, gotReq int64
	for _, r := range pt.Routes {
		gotUp += r.Upload
		gotDown += r.Download
		gotReq += r.Requests
	}
	if gotUp != sumUp || gotDown != sumDown || gotReq != n {
		t.Fatalf("route totals mismatch after cap+flush: got (%d,%d,%d) want (%d,%d,%d)", gotUp, gotDown, gotReq, sumUp, sumDown, n)
	}
	if other, ok := routeOf(pt.Routes, model.StatsOtherKey); !ok || other.Requests == 0 {
		t.Fatalf("expected folded %q route, got %+v", model.StatsOtherKey, pt.Routes)
	}

	// Legacy plain JSON without "r" loads cleanly with nil Routes.
	legacyDay := now.AddDate(0, 0, -1).Format(statsDayLayout)
	legacyJSON := fmt.Sprintf(`{"date":%q,"hours":[{"u":5,"d":50,"n":1}],"dims":{"domain":[{"k":"legacy.com","n":1,"u":5,"d":50,"t":0}]}}`, legacyDay)
	if err := os.WriteFile(filepath.Join(dir, legacyDay+statsLegacyExt), []byte(legacyJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	withLegacy := newStatsStore(dir, func() time.Time { return now }, nil)
	if err := withLegacy.load(); err != nil {
		t.Fatal(err)
	}
	week := withLegacy.snapshot(model.StatsWeek)
	if b, ok := bucketOf(week, model.StatsDomain, "legacy.com"); !ok || b.Download != 50 || len(b.Routes) != 0 {
		t.Fatalf("legacy bucket = %+v %v", b, ok)
	}
}

func TestStatsRoutesMultiDayNoAliasing(t *testing.T) {
	t0 := time.Date(2026, 12, 10, 12, 0, 0, 0, time.Local) // Thursday
	yesterday := t0.AddDate(0, 0, -1)
	now := t0
	s := newStatsStore(t.TempDir(), func() time.Time { return now }, nil)

	cY := statsConn("y1", "app.example.com", "127.0.0.1", 10, 100)
	cY.Chains = []string{"DIRECT"}
	s.record([]model.Connection{cY}, yesterday)

	cT := statsConn("t1", "app.example.com", "127.0.0.1", 20, 200)
	cT.Chains = []string{"Select", "东京 03"}
	s.record([]model.Connection{cT}, t0)

	snap1 := s.snapshot(model.StatsWeek)
	b1, ok := bucketOf(snap1, model.StatsDomain, "example.com")
	if !ok || len(b1.Routes) != 2 {
		t.Fatalf("snap1 bucket routes = %+v %v", b1.Routes, ok)
	}
	// Mutating snapshot slice must not affect subsequent rebuilt snapshots (s.days / s.hist).
	b1.Routes[0].Download = 999999
	b1.Routes[1].Download = 888888

	// Trigger a new sample so snap2 invalidates the snapshot cache and rebuilds from s.hist + s.days.
	cT2 := statsConn("t2", "other.example.com", "127.0.0.1", 5, 50)
	cT2.Chains = []string{"Select", "东京 03"}
	s.record([]model.Connection{cT2}, t0.Add(time.Second))

	snap2 := s.snapshot(model.StatsWeek)
	b2, _ := bucketOf(snap2, model.StatsDomain, "example.com")
	if r, ok := routeOf(b2.Routes, "东京 03"); !ok || r.Download != 250 {
		t.Fatalf("snapshot mutation leaked into store (东京 03): %+v", b2.Routes)
	}
	if r, ok := routeOf(b2.Routes, "DIRECT"); !ok || r.Download != 100 {
		t.Fatalf("snapshot mutation leaked into store (DIRECT): %+v", b2.Routes)
	}
}
