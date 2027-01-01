package app

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"lanflow/internal/controller"
	"lanflow/internal/model"
	"lanflow/internal/profile"
)

// TestBackgroundSlowsConnectionStream: the connections stream opens at
// connInterval; SetBackground(true) reopens it at connIntervalHidden and
// SetBackground(false) brings it back, each once per change.
func TestBackgroundSlowsConnectionStream(t *testing.T) {
	h := newHarness(t, nil)
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	intervals := func() []time.Duration {
		h.ctrl.mu.Lock()
		defer h.ctrl.mu.Unlock()
		return append([]time.Duration(nil), h.ctrl.connIntervals...)
	}
	wait := func(n int) []time.Duration {
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if got := intervals(); len(got) >= n {
				return got
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("stream opened %d times, want %d", len(intervals()), n)
		return nil
	}
	if got := wait(1); got[0] != connInterval {
		t.Fatalf("first stream interval %v, want %v", got[0], connInterval)
	}
	h.s.SetBackground(true)
	h.s.SetBackground(true) // no change: no restart
	if got := wait(2); got[1] != connIntervalHidden {
		t.Fatalf("hidden stream interval %v, want %v", got[1], connIntervalHidden)
	}
	h.s.SetBackground(false)
	if got := wait(3); got[2] != connInterval || len(got) != 3 {
		t.Fatalf("stream intervals %v", got)
	}
	time.Sleep(20 * time.Millisecond)
	if got := intervals(); len(got) != 3 {
		t.Errorf("an unchanged background restarted the stream: %v", got)
	}
	h.s.Shutdown()
}

func TestCaptureReturnFoldingAndTrafficDedup(t *testing.T) {
	t0 := time.Now().Add(-5 * time.Second)
	raw := []controller.Connection{
		// Normal connection: up=100, down=200
		{ID: "norm", Upload: 100, Download: 200, Start: t0, Chains: []string{"Proxy"},
			Metadata: controller.Metadata{Host: "other.com", DestinationPort: "443", InboundName: "mixed"}},
		// Client -> capture agent leg: up=300, down=400
		{ID: "cap-leg", Upload: 300, Download: 400, Start: t0, Chains: []string{profile.CaptureOutboundPrefix + "abcd"},
			Metadata: controller.Metadata{Host: "example.com", DestinationPort: "443", DestinationIP: "93.184.216.34", InboundName: "mixed"}},
		// Return leg from capture agent back into mihomo: up=300, down=400 (must be folded & excluded from totals)
		{ID: "cap-ret", Upload: 300, Download: 400, Start: t0.Add(50 * time.Millisecond), Chains: []string{"JP-01", "StreamGroup"},
			Metadata: controller.Metadata{Host: "example.com", DestinationPort: "443", DestinationIP: "93.184.216.34", InboundName: profile.CaptureUpListener}},
	}

	h := newHarness(t, nil)
	h.s.onConnections(controller.Connections{
		UploadTotal:   700,
		DownloadTotal: 1000,
		Connections:   raw,
	})

	conns := h.s.Connections()
	if len(conns) != 3 {
		t.Fatalf("expected 3 connections (raw snapshot retains CaptureReturn), got %d: %+v", len(conns), conns)
	}
	var leg, ret model.Connection
	for _, c := range conns {
		if c.ID == "cap-ret" {
			ret = c
		}
		if c.ID == "cap-leg" {
			leg = c
		}
	}
	if !ret.CaptureReturn {
		t.Fatalf("expected cap-ret CaptureReturn=true: %+v", ret)
	}
	if !leg.CaptureLeg || leg.CaptureReturn || len(leg.CaptureReturnChains) != 2 || leg.CaptureReturnChains[0] != "StreamGroup" || leg.CaptureReturnChains[1] != "JP-01" {
		t.Fatalf("CaptureReturnChains not paired onto CaptureLeg: %+v", leg)
	}
	st := h.s.Status()
	// Upload: 700 - 300 = 400; Download: 1000 - 400 = 600.
	if st.TotalUp != 400 || st.TotalDown != 600 || st.Connections != 2 {
		t.Fatalf("totals not deduplicated: %+v", st)
	}

	// Next snapshot where return leg briefly closes first should preserve remembered CaptureReturnChains on cap-leg
	// and keep deduplicated totals via innerClosedUp/innerClosedDown.
	h.s.onConnections(controller.Connections{
		UploadTotal:   700,
		DownloadTotal: 1000,
		Connections:   raw[:2],
	})
	for _, c := range h.s.Connections() {
		if c.ID == "cap-leg" && (len(c.CaptureReturnChains) != 2 || c.CaptureReturnChains[0] != "StreamGroup" || c.CaptureReturnChains[1] != "JP-01") {
			t.Fatalf("remembered CaptureReturnChains lost: %+v", c)
		}
	}
	st = h.s.Status()
	if st.TotalUp != 400 || st.TotalDown != 600 || st.Connections != 2 {
		t.Fatalf("totals changed after CaptureReturn closed: %+v", st)
	}
}

type countRulesCtrl struct {
	ctrlClient
	calls atomic.Int32
}

func (c *countRulesCtrl) Rules(ctx context.Context) ([]controller.Rule, error) {
	c.calls.Add(1)
	return c.ctrlClient.Rules(ctx)
}

// waitEmitterIdle waits until every coalesce window has ended, so every
// trailing callback has been delivered. A fixed sleep is not enough on a
// slow runner: a window's trailing callback (an emission merged into it)
// can come after the sleep and be counted in the next step.
func waitEmitterIdle(t *testing.T, e *emitter) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		e.mu.Lock()
		n := len(e.timers)
		e.mu.Unlock()
		if n == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("emitter still has %d open windows", n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestMetricsDoNotEmitTopicStatus: high-frequency traffic, memory and
// connection updates emit TopicTraffic / TopicMetrics / TopicConns without
// triggering TopicStatus.
func TestMetricsDoNotEmitTopicStatus(t *testing.T) {
	h := newHarness(t, nil)
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.s.Shutdown)

	var mu sync.Mutex
	seen := map[Topic]int{}
	off := h.s.OnChange(func(tp Topic) {
		mu.Lock()
		seen[tp]++
		mu.Unlock()
	})
	defer off()

	waitUntil := func(check func() bool) bool {
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			mu.Lock()
			ok := check()
			mu.Unlock()
			if ok {
				return true
			}
			time.Sleep(10 * time.Millisecond)
		}
		return false
	}

	// Wait out any startup coalesce window, then clear recorded topics.
	waitEmitterIdle(t, h.s.em)
	mu.Lock()
	clear(seen)
	mu.Unlock()

	h.s.onTraffic(controller.Traffic{Up: 120, Down: 340})
	h.s.onMemory(controller.Memory{InUse: 48 << 20})
	h.s.onConnections(controller.Connections{
		UploadTotal:   100,
		DownloadTotal: 200,
		Memory:        50 << 20,
		Connections:   []controller.Connection{{ID: "c1"}},
	})

	if !waitUntil(func() bool {
		return seen[TopicTraffic] >= 1 && seen[TopicMetrics] >= 1 && seen[TopicConns] >= 1
	}) {
		mu.Lock()
		t.Fatalf("missing expected metric topics: %+v", seen)
		mu.Unlock()
	}
	waitEmitterIdle(t, h.s.em) // trailing callbacks delivered
	mu.Lock()
	statusCount := seen[TopicStatus]
	clear(seen)
	mu.Unlock()
	if statusCount != 0 {
		t.Fatalf("metric updates emitted TopicStatus %d times, want 0", statusCount)
	}

	// Unchanged connection metrics emit TopicConns without TopicMetrics or TopicStatus.
	h.s.onConnections(controller.Connections{
		UploadTotal:   100,
		DownloadTotal: 200,
		Memory:        50 << 20,
		Connections:   []controller.Connection{{ID: "c1"}},
	})
	if !waitUntil(func() bool { return seen[TopicConns] >= 1 }) {
		t.Fatal("TopicConns not emitted")
	}
	waitEmitterIdle(t, h.s.em) // trailing callbacks delivered
	mu.Lock()
	defer mu.Unlock()
	if seen[TopicMetrics] != 0 || seen[TopicStatus] != 0 {
		t.Fatalf("unchanged metrics emitted %+v", seen)
	}
}

// TestStatusCountsWithoutRefreshingRules: Status() reports GroupCount,
// RuleCount and OverrideCount without triggering ctrl.Rules() refreshes.
func TestStatusCountsWithoutRefreshingRules(t *testing.T) {
	h := newHarness(t, nil)
	t.Cleanup(h.s.Shutdown)

	h.ctrl.mu.Lock()
	h.ctrl.proxies = map[string]controller.Proxy{
		"Proxy":  {Type: "Selector", All: []string{"n1"}},
		"Auto":   {Type: "URLTest", All: []string{"n1"}},
		"Hidden": {Type: "Selector", Hidden: true, All: []string{"n1"}},
		"GLOBAL": {Type: "Selector", All: []string{"Proxy", "Auto"}},
		"n1":     {Type: "Shadowsocks"},
	}
	h.ctrl.rules = []controller.Rule{
		{Index: 0, Type: "DOMAIN", Payload: "a.com", Proxy: "Proxy"},
		{Index: 1, Type: "DOMAIN", Payload: "b.com", Proxy: "Proxy"},
		{Index: 2, Type: "MATCH", Proxy: "Proxy"},
	}
	h.ctrl.mu.Unlock()

	if _, err := h.s.SaveOverrideEntry(model.Override{Name: "ov1", Enabled: true, Global: true, Text: "log-level: info\n"}); err != nil {
		t.Fatal(err)
	}
	cc := &countRulesCtrl{ctrlClient: h.ctrl}
	h.s.d.ctrl = cc
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	cc.calls.Store(0)
	h.s.mu.Lock()
	h.s.state.rulesAt = time.Now().Add(-time.Minute)
	h.s.mu.Unlock()

	st := h.s.Status()
	if st.GroupCount != 2 || st.RuleCount != 3 || st.OverrideCount != 1 {
		t.Fatalf("counts = (groups=%d rules=%d overrides=%d), want (2, 3, 1)", st.GroupCount, st.RuleCount, st.OverrideCount)
	}
	time.Sleep(30 * time.Millisecond)
	if cc.calls.Load() != 0 {
		t.Fatalf("Status() triggered %d ctrl.Rules() calls", cc.calls.Load())
	}
}

func TestConnTrackerFirstSnapshotAndSleepGuard(t *testing.T) {
	base := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	var tr connTracker

	// Seed baseline snapshot at t=0.
	tr.update(controller.Connections{
		Connections: []controller.Connection{
			{ID: "long", Upload: 100, Download: 200, Start: base.Add(-10 * time.Second), Chains: []string{"JP-01", "Proxy"}},
		},
	}, base)

	// New connection appearing at t=1s with initial bytes should report non-zero speed immediately.
	t1 := base.Add(time.Second)
	active, _ := tr.update(controller.Connections{
		Connections: []controller.Connection{
			{ID: "long", Upload: 1100, Download: 2200, Start: base.Add(-10 * time.Second), Chains: []string{"JP-01", "Proxy"}},
			{ID: "new", Upload: 500, Download: 4000, Start: base.Add(200 * time.Millisecond), Chains: []string{"DIRECT"}},
		},
	}, t1)
	var foundLong, foundNew model.Connection
	for _, cn := range active {
		if cn.ID == "long" {
			foundLong = cn
		}
		if cn.ID == "new" {
			foundNew = cn
		}
	}
	if foundLong.UpSpeed != 1000 || foundLong.DownSpeed != 2000 {
		t.Fatalf("long conn speed = up:%d down:%d, want 1000/2000", foundLong.UpSpeed, foundLong.DownSpeed)
	}
	if foundNew.UpSpeed != 500 || foundNew.DownSpeed != 4000 {
		t.Fatalf("new conn first-snapshot speed = up:%d down:%d, want 500/4000", foundNew.UpSpeed, foundNew.DownSpeed)
	}

	// After >15s sleep gap:
	// - Existing sustained transfer retains its true average speed (so ShouldCloseOnSwitch keeps protecting it).
	// - New connection appearing after the gap reports 0 (no bogus burst).
	// - Byte deltas for stats are preserved.
	t2 := t1.Add(30 * time.Second)
	active2, _, deltas := tr.updateWithDeltas(controller.Connections{
		Connections: []controller.Connection{
			{ID: "long", Upload: 11100, Download: 31459480, Start: base.Add(-10 * time.Second), Metadata: controller.Metadata{Host: "dl.example.com:9000"}, Chains: []string{"JP-01", "Proxy"}},
			{ID: "after-sleep", Upload: 5000, Download: 50000, Start: t1.Add(25 * time.Second), Chains: []string{"DIRECT"}},
		},
	}, t2)
	var long2, afterSleep model.Connection
	for _, cn := range active2 {
		if cn.ID == "long" {
			long2 = cn
		}
		if cn.ID == "after-sleep" {
			afterSleep = cn
		}
	}
	if long2.DownSpeed < 64<<10 || ShouldCloseOnSwitch(long2, true) {
		t.Fatalf("sustained transfer not protected after sleep gap: %+v", long2)
	}
	if afterSleep.UpSpeed != 0 || afterSleep.DownSpeed != 0 {
		t.Fatalf("expected 0 first-snapshot speed after sleep gap, got %+v", afterSleep)
	}
	if deltas[0].du != 10000 || deltas[0].dd != 31457280 {
		t.Fatalf("expected byte deltas preserved across sleep, got %+v", deltas[0])
	}
}

func TestConnTrackerSubSecondWindowFloorAndTrafficZeroSync(t *testing.T) {
	base := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	var tr connTracker

	// Seed baseline snapshot at t=0.
	tr.update(controller.Connections{
		Connections: []controller.Connection{
			{ID: "idle-proxy", Upload: 0, Download: 0, Start: base.Add(-10 * time.Second), Chains: []string{"JP-01", "Proxy"}},
		},
	}, base)

	// Sub-second reconnect window (200ms): denominator floors at 1s so burst bytes are not multiplied 5x.
	t1 := base.Add(200 * time.Millisecond)
	active, _ := tr.update(controller.Connections{
		Connections: []controller.Connection{
			{ID: "idle-proxy", Upload: 0, Download: 0, Start: base.Add(-10 * time.Second), Chains: []string{"JP-01", "Proxy"}},
			{ID: "burst", Upload: 500, Download: 4000, Start: base.Add(100 * time.Millisecond), Chains: []string{"DIRECT"}},
		},
	}, t1)
	var found model.Connection
	for _, cn := range active {
		if cn.ID == "burst" {
			found = cn
		}
	}
	if found.UpSpeed != 500 || found.DownSpeed != 4000 {
		t.Fatalf("sub-second new conn speed = up:%d down:%d, want floored 500/4000", found.UpSpeed, found.DownSpeed)
	}

	// Verify /traffic does not misattribute non-zero bytes to idle proxy connections,
	// zeroes stale split speeds immediately on 0, is not overwritten while fresh,
	// and falls back to /connections once /traffic goes stale (>3s).
	h := newHarness(t, nil)
	now := base
	h.s.d.now = func() time.Time { return now }
	h.s.mu.Lock()
	h.s.state.st.Core = model.CoreRunning
	h.s.state.st.Mode = model.ModeRule
	h.s.trafficCancel = func() {} // simulate active /traffic stream
	h.s.state.st.ProxyUp, h.s.state.st.ProxyDown = 1200, 3400
	h.s.state.st.DirectUp, h.s.state.st.DirectDown = 300, 900
	h.s.mu.Unlock()

	// Non-zero /traffic updates totals without fabricating split speeds.
	h.s.onTraffic(controller.Traffic{Up: 500, Down: 2000})
	st := h.s.Status()
	if st.Up != 500 || st.Down != 2000 {
		t.Fatalf("traffic totals = %d/%d, want 500/2000", st.Up, st.Down)
	}
	if st.ProxyUp != 1200 || st.ProxyDown != 3400 || st.DirectUp != 300 || st.DirectDown != 900 {
		t.Fatalf("non-zero /traffic altered split speeds: %+v", st)
	}

	// Zero /traffic immediately zeroes stale split speeds.
	h.s.onTraffic(controller.Traffic{Up: 0, Down: 0})
	st = h.s.Status()
	if st.Up != 0 || st.Down != 0 || st.ProxyUp != 0 || st.ProxyDown != 0 || st.DirectUp != 0 || st.DirectDown != 0 {
		t.Fatalf("zero /traffic did not clear split speeds: %+v", st)
	}

	// Lagging /connections snapshot while /traffic is fresh (1s ago) must not
	// resurrect total Up/Down OR split speeds from authoritative zero.
	now = base.Add(time.Second)
	h.s.onConnections(controller.Connections{
		Connections: []controller.Connection{
			{ID: "lagging", Upload: 5000, Download: 10000, Start: base, Chains: []string{"JP-01", "Proxy"}},
		},
	})
	st = h.s.Status()
	if st.Up != 0 || st.Down != 0 || st.ProxyUp != 0 || st.ProxyDown != 0 || st.DirectUp != 0 || st.DirectDown != 0 {
		t.Fatalf("lagging /connections overwrote fresh /traffic zero rates: %+v", st)
	}

	// Single missed /traffic sample (2s gap) inserts one zero slot.
	now = base.Add(2 * time.Second)
	h.s.onTraffic(controller.Traffic{Up: 50, Down: 100})
	_, downSingle := h.s.TrafficHistory()
	if n := len(downSingle); n < 2 || downSingle[n-1] != 100 || downSingle[n-2] != 0 {
		t.Fatalf("2s gap did not insert single zero slot: %v", downSingle)
	}

	// Once /traffic goes stale (>3s without a frame), /connections falls back
	// cleanly AND emits TopicTraffic so desktop tray updates too.
	var sawTraffic atomic.Bool
	off := h.s.OnChange(func(tp Topic) {
		if tp == TopicTraffic {
			sawTraffic.Store(true)
		}
	})
	defer off()
	waitEmitterIdle(t, h.s.em)
	sawTraffic.Store(false)

	now = base.Add(6 * time.Second)
	h.s.onConnections(controller.Connections{
		Connections: []controller.Connection{
			{ID: "lagging", Upload: 10000, Download: 30000, Start: base, Chains: []string{"JP-01", "Proxy"}},
		},
	})
	waitEmitterIdle(t, h.s.em)
	st = h.s.Status()
	if st.Up != 1000 || st.Down != 4000 || !sawTraffic.Load() {
		t.Fatalf("stale /traffic did not fall back or emit TopicTraffic: up=%d down=%d emitted=%v", st.Up, st.Down, sawTraffic.Load())
	}

	// After a >60s gap, next /traffic frame expires old history to zeros.
	now = base.Add(80 * time.Second)
	h.s.onTraffic(controller.Traffic{Up: 100, Down: 200})
	upH, downH := h.s.TrafficHistory()
	if len(downH) != trafficHistory || downH[trafficHistory-1] != 200 || downH[trafficHistory-2] != 0 || upH[0] != 0 {
		t.Fatalf("history did not expire across 80s gap: len=%d last=%d prev=%d", len(downH), downH[len(downH)-1], downH[len(downH)-2])
	}
}

func TestElapsedSinceIncludesWallClockSuspend(t *testing.T) {
	for _, tc := range []struct {
		name       string
		mono, wall time.Duration
		want       time.Duration
	}{
		{name: "deep suspend wall ahead", mono: time.Second, wall: 46 * time.Second, want: 46 * time.Second},
		{name: "normal forward tick", mono: time.Second, wall: time.Second, want: time.Second},
		{name: "backward wall clock jump", mono: 5 * time.Second, wall: -30 * time.Second, want: 5 * time.Second},
		{name: "both negative", mono: -time.Second, wall: -2 * time.Second, want: 0},
	} {
		if got := maxElapsed(tc.mono, tc.wall); got != tc.want {
			t.Errorf("%s: maxElapsed(%v, %v) = %v, want %v", tc.name, tc.mono, tc.wall, got, tc.want)
		}
	}
	if got := elapsedSince(time.Now(), time.Time{}); got != 0 {
		t.Fatalf("elapsedSince with zero prev = %v, want 0", got)
	}
}

func TestPostIdleSplitRatePreservedOnNextPositiveTraffic(t *testing.T) {
	h := newHarness(t, nil)
	base := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	now := base
	h.s.d.now = func() time.Time { return now }
	h.s.mu.Lock()
	h.s.state.st.Core = model.CoreRunning
	h.s.state.st.Mode = model.ModeRule
	h.s.trafficCancel = func() {}
	h.s.mu.Unlock()

	// Idle /traffic establishes zero total.
	h.s.onTraffic(controller.Traffic{Up: 0, Down: 0})

	// Fresh direct download starts after idle: /connections observes 5000 B/s
	// before the next /traffic tick arrives.
	now = base.Add(500 * time.Millisecond)
	h.s.onConnections(controller.Connections{
		Connections: []controller.Connection{
			{ID: "d1", Download: 5000, Start: base.Add(100 * time.Millisecond), Chains: []string{"DIRECT"}},
		},
	})
	st := h.s.Status()
	if st.Down != 0 || st.DirectDown != 0 || st.ProxyDown != 0 {
		t.Fatalf("fresh zero /traffic should remain 0 before positive tick: %+v", st)
	}

	// Following positive /traffic tick restores the staged direct split rate.
	now = base.Add(time.Second)
	h.s.onTraffic(controller.Traffic{Up: 0, Down: 5000})
	st = h.s.Status()
	if st.Down != 5000 || st.DirectDown != 5000 || st.ProxyDown != 0 {
		t.Fatalf("expected DirectDown=5000 on positive /traffic tick, got %+v", st)
	}

	// When a lagging snapshot arrives after zero /traffic and the next /traffic
	// is still zero, pending split rates are discarded and never resurrected.
	now = base.Add(2 * time.Second)
	h.s.onTraffic(controller.Traffic{Up: 0, Down: 0})
	now = base.Add(2500 * time.Millisecond)
	h.s.onConnections(controller.Connections{
		Connections: []controller.Connection{
			{ID: "d1", Download: 10000, Start: base.Add(100 * time.Millisecond), Chains: []string{"DIRECT"}},
		},
	})
	now = base.Add(3 * time.Second)
	h.s.onTraffic(controller.Traffic{Up: 0, Down: 0})
	now = base.Add(4 * time.Second)
	h.s.onTraffic(controller.Traffic{Up: 0, Down: 5000})
	st = h.s.Status()
	if st.DirectDown != 0 || st.ProxyDown != 0 {
		t.Fatalf("stale pre-idle split rate resurrected after zero /traffic: %+v", st)
	}

	// Pre-idle burst spanning a 3s background /connections interval (started
	// before zeroDownAt) must NOT be staged or paired with a new positive tick.
	now = base.Add(10 * time.Second)
	h.s.onConnections(controller.Connections{
		Connections: []controller.Connection{
			{ID: "preidle", Download: 1000, Start: base.Add(8 * time.Second), Chains: []string{"DIRECT"}},
		},
	})
	now = base.Add(11 * time.Second)
	h.s.onTraffic(controller.Traffic{Up: 0, Down: 0})
	now = base.Add(12 * time.Second)
	h.s.onTraffic(controller.Traffic{Up: 0, Down: 0})
	now = base.Add(13 * time.Second)
	h.s.onConnections(controller.Connections{
		Connections: []controller.Connection{
			{ID: "preidle", Download: 1000 + 3*996677, Start: base.Add(8 * time.Second), Chains: []string{"DIRECT"}},
		},
	})
	now = base.Add(14 * time.Second)
	h.s.onTraffic(controller.Traffic{Up: 0, Down: 1024})
	st = h.s.Status()
	if st.Down != 1024 || st.DirectDown != 0 || st.ProxyDown != 0 {
		t.Fatalf("pre-idle 3s burst paired with new positive /traffic tick: %+v", st)
	}

	// Across consecutive zero /traffic ticks, keep-alive connection bytes
	// accumulated strictly after the idle period began remain attributable.
	t0 := base.Add(20 * time.Second)
	now = t0
	h.s.onTraffic(controller.Traffic{Up: 0, Down: 0})
	now = t0.Add(700 * time.Millisecond)
	h.s.onConnections(controller.Connections{
		Connections: []controller.Connection{
			{ID: "ka", Download: 100, Start: base, Chains: []string{"DIRECT"}},
		},
	})
	now = t0.Add(time.Second)
	h.s.onTraffic(controller.Traffic{Up: 0, Down: 0})
	now = t0.Add(1700 * time.Millisecond)
	h.s.onConnections(controller.Connections{
		Connections: []controller.Connection{
			{ID: "ka", Download: 4196, Start: base, Chains: []string{"DIRECT"}},
		},
	})
	now = t0.Add(2 * time.Second)
	h.s.onTraffic(controller.Traffic{Up: 0, Down: 4096})
	st = h.s.Status()
	if st.Down != 4096 || st.DirectDown != 4096 {
		t.Fatalf("split attribution lost across consecutive idle ticks: %+v", st)
	}

	// Crossing 3s /connections window arriving right AFTER traffic resumed
	// must still exclude pre-idle direct bytes from the resumed split rates.
	tCross := base.Add(30 * time.Second)
	now = tCross
	h.s.onTraffic(controller.Traffic{Up: 0, Down: 3000000})
	h.s.onConnections(controller.Connections{
		Connections: []controller.Connection{
			{ID: "dOld", Download: 1000, Start: base, Chains: []string{"DIRECT"}},
		},
	})
	now = tCross.Add(time.Second)
	h.s.onTraffic(controller.Traffic{Up: 0, Down: 0})
	now = tCross.Add(2 * time.Second)
	h.s.onTraffic(controller.Traffic{Up: 0, Down: 1024})
	now = tCross.Add(3 * time.Second)
	h.s.onConnections(controller.Connections{
		Connections: []controller.Connection{
			{ID: "dOld", Download: 1000 + 3*996677, Start: base, Chains: []string{"DIRECT"}},
			{ID: "pNew", Download: 1024, Start: tCross.Add(2 * time.Second), Chains: []string{"JP-01", "Proxy"}},
		},
	})
	st = h.s.Status()
	if st.Down != 1024 || st.ProxyDown != 1024 || st.DirectDown != 0 {
		t.Fatalf("crossing window after resumed traffic leaked pre-idle direct rate: %+v", st)
	}

	// Fallback when /traffic stalls must also respect idle boundaries so a
	// crossing inner-hop snapshot cannot suppress a subsequent direct download.
	tFb := base.Add(40 * time.Second)
	now = tFb
	h.s.onTraffic(controller.Traffic{Up: 0, Down: 100000})
	h.s.onConnections(controller.Connections{
		Connections: []controller.Connection{
			{ID: "inOld", Download: 100, Start: base, Metadata: controller.Metadata{Type: model.InnerType}, Chains: []string{"INNER"}},
		},
	})
	now = tFb.Add(time.Second)
	h.s.onTraffic(controller.Traffic{Up: 0, Down: 0})
	// /traffic stops/goes stale (>3s), then crossing /connections arrives.
	now = tFb.Add(5 * time.Second)
	h.s.onConnections(controller.Connections{
		Connections: []controller.Connection{
			{ID: "inOld", Download: 100 + 5*47619, Start: base, Metadata: controller.Metadata{Type: model.InnerType}, Chains: []string{"INNER"}},
			{ID: "dNew", Download: 1024, Start: tFb.Add(4 * time.Second), Chains: []string{"DIRECT"}},
		},
	})
	st = h.s.Status()
	if st.Down != 1024 || st.DirectDown != 1024 {
		t.Fatalf("fallback crossing window leaked pre-idle inner/direct rates: %+v", st)
	}
}

func TestStaleInnerRatesExpiredBeforeTrafficSubtraction(t *testing.T) {
	h := newHarness(t, nil)
	base := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	now := base
	h.s.d.now = func() time.Time { return now }
	h.s.mu.Lock()
	h.s.state.st.Core = model.CoreRunning
	h.s.trafficCancel = func() {}
	h.s.mu.Unlock()

	// Seed a 100 KB/s inner-hop estimate at t=0 (Metadata.Type must be InnerType).
	h.s.onConnections(controller.Connections{
		Connections: []controller.Connection{
			{ID: "inner1", Download: 100000, Start: base.Add(-time.Second), Metadata: controller.Metadata{Type: model.InnerType}, Chains: []string{"INNER"}},
		},
	})
	h.s.mu.RLock()
	seededInner := h.s.state.innerDown
	h.s.mu.RUnlock()
	if seededInner != 100000 {
		t.Fatalf("expected seeded innerDown=100000, got %d", seededInner)
	}
	// Once /connections stalls past trafficStaleAfter (3s), applyTraffic must
	// expire innerDown instead of suppressing a 50 KB/s direct download to 0.
	now = base.Add(5 * time.Second)
	h.s.onTraffic(controller.Traffic{Down: 50000})
	st := h.s.Status()
	if st.Down != 50000 {
		t.Fatalf("stale inner rate suppressed fresh /traffic: got Down=%d, want 50000", st.Down)
	}

	// After a 60s suspend with 6 MB transferred on the existing INNER hop,
	// the suspend-window average is excluded from live innerDown subtraction
	// so fresh 50 KB/s traffic is not suppressed to 0.
	now = base.Add(65 * time.Second)
	h.s.onConnections(controller.Connections{
		Connections: []controller.Connection{
			{ID: "inner1", Download: 6100000, Start: base.Add(-time.Second), Metadata: controller.Metadata{Type: model.InnerType}, Chains: []string{"INNER"}},
		},
	})
	h.s.onTraffic(controller.Traffic{Down: 50000})
	st = h.s.Status()
	if st.Down != 50000 {
		t.Fatalf("suspend-window inner average suppressed fresh /traffic: got Down=%d, want 50000", st.Down)
	}

	// Raw zero /traffic clears innerDown immediately so a subsequent unrelated
	// direct download (200k -> 0 -> 50k) is never suppressed to 0.
	now = base.Add(66 * time.Second)
	h.s.onConnections(controller.Connections{
		Connections: []controller.Connection{
			{ID: "inner1", Download: 6200000, Start: base.Add(-time.Second), Metadata: controller.Metadata{Type: model.InnerType}, Chains: []string{"INNER"}},
		},
	})
	h.s.onTraffic(controller.Traffic{Down: 200000})
	now = base.Add(67 * time.Second)
	h.s.onTraffic(controller.Traffic{Down: 0})
	now = base.Add(68 * time.Second)
	h.s.onTraffic(controller.Traffic{Down: 50000})
	st = h.s.Status()
	if st.Down != 50000 {
		t.Fatalf("raw zero /traffic did not clear innerDown: got Down=%d, want 50000", st.Down)
	}
}

func TestTrafficHistoryCarryDoesNotTurnJitterIntoZero(t *testing.T) {
	h := newHarness(t, nil)
	base := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	now := base
	h.s.d.now = func() time.Time { return now }

	// Seed a 10.999s gap leaving histCarry=999ms, then ordinary 1Hz jitter.
	h.s.onTraffic(controller.Traffic{Down: 1500})
	now = now.Add(10999 * time.Millisecond)
	h.s.onTraffic(controller.Traffic{Down: 1500})
	now = now.Add(999 * time.Millisecond)
	h.s.onTraffic(controller.Traffic{Down: 1500})
	now = now.Add(1001 * time.Millisecond)
	h.s.onTraffic(controller.Traffic{Down: 1500})

	_, down := h.s.TrafficHistory()
	tail := down[len(down)-3:]
	if !slices.Equal(tail, []int64{1500, 1500, 1500}) {
		t.Fatalf("carry turned normal 1Hz jitter into false zero: tail=%v full=%v", tail, down)
	}

	// Consecutive 1999ms and 2001ms gaps must place samples at their actual
	// slots [1, 0, 2, 0, 3], not [1, 2, 0, 0, 3].
	baseSeq := base.Add(time.Minute)
	now = baseSeq
	h.s.mu.Lock()
	h.s.state.up, h.s.state.down, h.s.state.histAt = nil, nil, nil
	h.s.state.historyAt = time.Time{}
	h.s.state.histCarry = 0
	h.s.mu.Unlock()
	h.s.onTraffic(controller.Traffic{Down: 1})
	now = baseSeq.Add(1999 * time.Millisecond)
	h.s.onTraffic(controller.Traffic{Down: 2})
	now = baseSeq.Add(4000 * time.Millisecond)
	h.s.onTraffic(controller.Traffic{Down: 3})
	_, downSeq := h.s.TrafficHistory()
	if !slices.Equal(downSeq, []int64{1, 0, 2, 0, 3}) {
		t.Fatalf("1999ms/2001ms gaps misplaced samples: got %v, want [1 0 2 0 3]", downSeq)
	}

	// Continuous 1Hz stream with buffered catch-up frames (0, 1600, 2000, 3600,
	// 4000ms) must collapse synthetic gap zeros instead of showing false dips.
	baseBuf := base.Add(4 * time.Minute)
	h.s.mu.Lock()
	h.s.state.up, h.s.state.down, h.s.state.histAt = nil, nil, nil
	h.s.state.historyAt = time.Time{}
	h.s.state.histCarry = 0
	h.s.state.pendingGapZeros = 0
	h.s.mu.Unlock()
	for _, off := range []time.Duration{0, 1600 * time.Millisecond, 2000 * time.Millisecond, 3600 * time.Millisecond, 4000 * time.Millisecond} {
		now = baseBuf.Add(off)
		h.s.onTraffic(controller.Traffic{Down: 1000})
	}
	_, downBuf := h.s.TrafficHistory()
	if !slices.Equal(downBuf, []int64{1000, 1000, 1000, 1000, 1000}) {
		t.Fatalf("buffered catch-up frames retained false zeros: got %v, want five 1000s", downBuf)
	}

	// Alternating 1999ms / 2001ms missed-sample intervals must keep a 56s-old
	// sample 56 slots back instead of compressing it to ~42 slots.
	base2 := base.Add(2 * time.Minute)
	now = base2
	h.s.onTraffic(controller.Traffic{Down: 7777})
	for i := range 28 {
		if i%2 == 0 {
			now = now.Add(1999 * time.Millisecond)
		} else {
			now = now.Add(2001 * time.Millisecond)
		}
		h.s.onTraffic(controller.Traffic{Down: 0})
	}
	_, downAlt := h.s.TrafficHistory()
	if n := len(downAlt); n <= 56 || downAlt[n-1-56] != 7777 {
		t.Fatalf("alternating 1999/2001ms gaps misplaced 56s burst: len=%d got=%v", n, downAlt)
	}
}

func TestLateTrafficCallbackRejectedAfterRestart(t *testing.T) {
	h := newHarness(t, nil)
	base := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	now := base
	h.s.d.now = func() time.Time { return now }
	h.s.mu.Lock()
	h.s.streamCtx, h.s.streamCancel = context.WithCancel(h.s.rootCtx)
	h.s.trafficGen = 1
	oldGen := h.s.trafficGen
	h.s.mu.Unlock()
	t.Cleanup(h.s.stopStreams)

	// Simulate restartTrafficStream clearing lastTrafficAt and bumping generation.
	h.s.restartTrafficStream()

	// Late callback from old stream generation must be ignored.
	h.s.onTrafficFor(oldGen, controller.Traffic{Up: 1000, Down: 9000})
	st := h.s.Status()
	h.s.mu.RLock()
	lastAt := h.s.state.lastTrafficAt
	h.s.mu.RUnlock()
	if st.Up != 0 || st.Down != 0 || !lastAt.IsZero() {
		t.Fatalf("late callback mutated restarted stream state: up=%d down=%d lastTrafficAt=%v", st.Up, st.Down, lastAt)
	}
}

func TestTrafficHistoryPreservesFractionalElapsedGaps(t *testing.T) {
	h := newHarness(t, nil)
	base := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	now := base
	h.s.d.now = func() time.Time { return now }

	// Seed burst at t=0.
	h.s.onTraffic(controller.Traffic{Down: 8192})

	// Five 10.9s gaps (54.5s total) must position the initial burst 54 slots
	// back (index trafficHistory-1-54 == 5), not 50.
	for range 5 {
		now = now.Add(10900 * time.Millisecond)
		h.s.onTraffic(controller.Traffic{Down: 0})
	}
	_, downPos := h.s.TrafficHistory()
	if n := len(downPos); n != 56 || downPos[n-1-55] != 8192 {
		t.Fatalf("burst misplaced after five 10.9s gaps: len=%d, want 56 with [0]==8192, got %v", n, downPos)
	}
	// Nine ordinary 1s ticks bring total elapsed time to 63.5s (>60s).
	for range 9 {
		now = now.Add(time.Second)
		h.s.onTraffic(controller.Traffic{Down: 0})
	}
	_, down := h.s.TrafficHistory()
	for i, v := range down {
		if v != 0 {
			t.Fatalf("initial burst survived past 60s window at index %d: %v", i, down)
		}
	}
}

func TestTrafficHistoryJitterNoFalseZeros(t *testing.T) {
	h := newHarness(t, nil)
	base := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	now := base
	h.s.d.now = func() time.Time { return now }

	offsets := []time.Duration{
		0,
		999 * time.Millisecond,
		2001 * time.Millisecond,
		2999 * time.Millisecond,
		4001 * time.Millisecond,
	}
	for _, off := range offsets {
		now = base.Add(off)
		h.s.onTraffic(controller.Traffic{Down: 1000})
	}
	_, down := h.s.TrafficHistory()
	want := []int64{1000, 1000, 1000, 1000, 1000}
	if !slices.Equal(down, want) {
		t.Fatalf("jittered 1Hz samples = %v, want %v", down, want)
	}
}

func TestLateConnectionsCallbackRejectedAfterStop(t *testing.T) {
	h := newHarness(t, nil)
	base := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	now := base
	h.s.d.now = func() time.Time { return now }
	h.s.mu.Lock()
	h.s.connsGen = 1
	oldGen := h.s.connsGen
	h.s.mu.Unlock()

	h.s.stopConnStream()
	h.s.onConnectionsFor(oldGen, controller.Connections{
		Connections: []controller.Connection{
			{ID: "late", Download: 300000, Start: base.Add(-time.Second), Chains: []string{"DIRECT"}},
		},
	})
	st := h.s.Status()
	h.s.mu.RLock()
	lastConns := h.s.state.lastConnsAt
	h.s.mu.RUnlock()
	if st.Down != 0 || st.DirectDown != 0 || !lastConns.IsZero() {
		t.Fatalf("late connections callback mutated stopped state: down=%d directDown=%d lastConnsAt=%v", st.Down, st.DirectDown, lastConns)
	}
}

func TestConnectionsEmitsTopicTrafficWhenHistoryExpires(t *testing.T) {
	h := newHarness(t, nil)
	base := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	now := base
	h.s.d.now = func() time.Time { return now }

	// Record a burst at t=0, then let /traffic stop while /connections runs steady at 0.
	h.s.onTraffic(controller.Traffic{Down: 5000})
	h.s.onConnections(controller.Connections{})
	waitEmitterIdle(t, h.s.em)

	var sawTraffic atomic.Bool
	off := h.s.OnChange(func(tp Topic) {
		if tp == TopicTraffic {
			sawTraffic.Store(true)
		}
	})
	defer off()

	now = base.Add(3 * time.Second)
	h.s.onConnections(controller.Connections{})
	waitEmitterIdle(t, h.s.em)
	if !sawTraffic.Load() {
		t.Fatal("expected TopicTraffic emission as missing history slots advanced")
	}

	sawTraffic.Store(false)
	now = base.Add(61 * time.Second)
	h.s.onConnections(controller.Connections{})
	waitEmitterIdle(t, h.s.em)
	if !sawTraffic.Load() {
		t.Fatal("expected TopicTraffic emission when stalled history sample expired past 60s")
	}
	_, down := h.s.TrafficHistory()
	for i, v := range down {
		if v != 0 {
			t.Fatalf("expected expired history to be zero at %d: %v", i, down)
		}
	}

	sawTraffic.Store(false)
	now = base.Add(63 * time.Second)
	h.s.onConnections(controller.Connections{})
	waitEmitterIdle(t, h.s.em)
	if sawTraffic.Load() {
		t.Fatal("unexpected TopicTraffic emission after history was already all zeros")
	}
}
