package app

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"lanflow/internal/controller"
	"lanflow/internal/model"
)

func TestDefaultSettingsSpeedTuning(t *testing.T) {
	s := defaultSettings()
	if !s.Advanced.TCPConcurrent {
		t.Error("expected TCPConcurrent default on")
	}
	if !s.Sniffer.QUIC {
		t.Error("expected Sniffer.QUIC default on")
	}
	if len(s.DNS.FakeIPFilter) == 0 {
		t.Error("expected non-empty default FakeIPFilter")
	}
	if len(s.Sniffer.SkipDomain) == 0 {
		t.Error("expected non-empty default Sniffer.SkipDomain")
	}
}

func TestPassiveHealthDetector(t *testing.T) {
	var p passiveHealth
	base := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

	makeConn := func(start, closed time.Time, node string, up, down int64) model.Connection {
		return model.Connection{
			Host:     "example.com:443",
			Chains:   []string{"PROXY", node},
			Start:    start,
			ClosedAt: closed,
			Upload:   up,
			Download: down,
		}
	}

	// Young connection (< 300ms) and connections with bytes do not count.
	for i := range 10 {
		at := base.Add(time.Duration(i) * time.Second)
		got := p.observe([]model.Connection{
			makeConn(at.Add(-100*time.Millisecond), at, "bad-node", 0, 0),
			makeConn(at.Add(-time.Second), at, "bad-node", 10, 0),
			makeConn(at.Add(-time.Second), at, "DIRECT", 0, 0),
		}, at)
		if len(got) != 0 {
			t.Fatalf("unexpected stall trigger: %v", got)
		}
	}

	// 4 zero-byte aged failures within 30s trigger healing once.
	for i := range 3 {
		at := base.Add(time.Duration(20+i) * time.Second)
		if got := p.observe([]model.Connection{makeConn(at.Add(-time.Second), at, "node-a", 0, 0)}, at); len(got) != 0 {
			t.Fatalf("triggered early at %d: %v", i+1, got)
		}
	}
	at4 := base.Add(23 * time.Second)
	got := p.observe([]model.Connection{makeConn(at4.Add(-time.Second), at4, "node-a", 0, 0)}, at4)
	if len(got) != 1 || got[0] != "node-a" {
		t.Fatalf("got %v, want [node-a]", got)
	}

	// Within 60s cooldown, another burst does not re-trigger and does not grow fails slice.
	for i := range 5 {
		at := at4.Add(time.Duration(i+1) * time.Second)
		if got := p.observe([]model.Connection{makeConn(at.Add(-time.Second), at, "node-a", 0, 0)}, at); len(got) != 0 {
			t.Fatalf("re-triggered during cooldown: %v", got)
		}
	}
	if n := len(p.nodes["node-a"].fails); n != 0 {
		t.Fatalf("expected cooldown to skip accumulating failure history, got %d entries", n)
	}

	// After cooldown, a new burst triggers again.
	after := at4.Add(61 * time.Second)
	for i := range 3 {
		at := after.Add(time.Duration(i) * time.Second)
		_ = p.observe([]model.Connection{makeConn(at.Add(-time.Second), at, "node-a", 0, 0)}, at)
	}
	got = p.observe([]model.Connection{makeConn(after.Add(2*time.Second), after.Add(3*time.Second), "node-a", 0, 0)}, after.Add(3*time.Second))
	if len(got) != 1 || got[0] != "node-a" {
		t.Fatalf("after cooldown got %v, want [node-a]", got)
	}
}

func TestShouldCloseOnSwitch(t *testing.T) {
	cases := []struct {
		name     string
		conn     model.Connection
		keepLong bool
		want     bool
	}{
		{"keepLong off closes ssh", model.Connection{Host: "git.example.com:22"}, false, true},
		{"ssh kept", model.Connection{Host: "git.example.com:22"}, true, false},
		{"ssh alt port kept", model.Connection{Host: "git.example.com:2222"}, true, false},
		{"rdp kept", model.Connection{Host: "win.example.com:3389"}, true, false},
		{"vnc kept", model.Connection{Host: "mac.example.com:5900"}, true, false},
		{"http closed", model.Connection{Host: "a.com:80", DownSpeed: 1 << 20}, true, true},
		{"https closed", model.Connection{Host: "a.com:443", DownSpeed: 1 << 20}, true, true},
		{"high speed non-web kept", model.Connection{Host: "dl.example.com:9000", DownSpeed: 64 << 10}, true, false},
		{"idle non-web closed", model.Connection{Host: "dl.example.com:9000", DownSpeed: 1024}, true, true},
	}
	for _, tc := range cases {
		if got := ShouldCloseOnSwitch(tc.conn, tc.keepLong); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestAnalyzeAndOptimizeCustomRules(t *testing.T) {
	rules := []model.CustomRule{
		{ID: "1", Type: "DOMAIN-SUFFIX", Payload: "example.com", Target: "PROXY"},
		{ID: "2", Type: "DOMAIN", Payload: "api.example.com", Target: "DIRECT"},
		{ID: "3", Type: "DOMAIN-SUFFIX", Payload: "example.com", Target: "PROXY"},
		{ID: "4", Type: "IP-CIDR", Payload: "10.0.0.1/8", Target: "DIRECT"},
		{ID: "5", Type: "IP-CIDR", Payload: "10.0.0.0/8", Target: "DIRECT"},
		{ID: "6", Type: "IP-CIDR", Payload: "10.1.0.0/16", Target: "PROXY"},
	}
	issues := AnalyzeCustomRules(rules)
	if len(issues) < 3 {
		t.Fatalf("expected >= 3 issues, got %+v", issues)
	}
	opt := SortAndDedupeCustomRules(rules)
	if len(opt) != 4 {
		t.Fatalf("expected 4 rules after dedupe, got %d: %+v", len(opt), opt)
	}
	if opt[0].ID != "2" {
		t.Errorf("expected narrow DOMAIN api.example.com hoisted before suffix, got %+v", opt)
	}
	if opt[2].ID != "6" {
		t.Errorf("expected narrow IP-CIDR 10.1.0.0/16 hoisted before 10.0.0.0/8, got %+v", opt)
	}
	if after := AnalyzeCustomRules(opt); len(after) != 0 {
		t.Fatalf("expected 0 issues after optimize, got %+v", after)
	}

	// Preserve legacy domain punctuation and distinct targets.
	distinct := []model.CustomRule{
		{ID: "k1", Type: "DOMAIN-KEYWORD", Payload: "api.", Target: "DIRECT"},
		{ID: "k2", Type: "DOMAIN-KEYWORD", Payload: "api", Target: "REJECT"},
		{ID: "p1", Type: "DOMAIN", Payload: "example.com.", Target: "DIRECT"},
		{ID: "p2", Type: "DOMAIN", Payload: "example.com", Target: "DIRECT"},
		{ID: "d1", Type: "DOMAIN", Payload: "same.example.com", Target: "DIRECT"},
		{ID: "d2", Type: "DOMAIN", Payload: "same.example.com", Target: "PROXY"},
	}
	gotDistinct := SortAndDedupeCustomRules(distinct)
	if len(gotDistinct) != 6 {
		t.Fatalf("expected legacy punctuation and distinct targets to be preserved, got %+v", gotDistinct)
	}
	if issues := AnalyzeCustomRules(distinct); len(issues) != 0 {
		t.Fatalf("expected 0 actionable issues for distinct dots/targets, got %+v", issues)
	}

	// Preserve precedence between overlapping unrelated rules (example.com stays ahead of api).
	overlap := []model.CustomRule{
		{ID: "o1", Type: "DOMAIN-SUFFIX", Payload: "example.com", Target: "DIRECT"},
		{ID: "o2", Type: "DOMAIN-KEYWORD", Payload: "api", Target: "PROXY"},
		{ID: "o3", Type: "DOMAIN", Payload: "www.example.com", Target: "REJECT"},
	}
	gotOverlap := SortAndDedupeCustomRules(overlap)
	if len(gotOverlap) != 3 || gotOverlap[0].ID != "o3" || gotOverlap[1].ID != "o1" || gotOverlap[2].ID != "o2" {
		t.Fatalf("unexpected overlap order: got %+v, want [o3 o1 o2]", gotOverlap)
	}

	// Transitive coverage must not jump sub.example.com ahead of unrelated keyword rule.
	trans := []model.CustomRule{
		{ID: "t0", Type: "DOMAIN", Payload: "a.sub.example.com", Target: "DIRECT"},
		{ID: "t1", Type: "DOMAIN-KEYWORD", Payload: "other", Target: "PROXY"},
		{ID: "t2", Type: "DOMAIN-SUFFIX", Payload: "example.com", Target: "DIRECT"},
		{ID: "t3", Type: "DOMAIN-SUFFIX", Payload: "sub.example.com", Target: "REJECT"},
	}
	gotTrans := SortAndDedupeCustomRules(trans)
	if len(gotTrans) != 4 || gotTrans[0].ID != "t0" || gotTrans[1].ID != "t1" || gotTrans[2].ID != "t3" || gotTrans[3].ID != "t2" {
		t.Fatalf("unexpected transitive order: got %+v, want [t0 t1 t3 t2]", gotTrans)
	}
}

func TestPassiveHealthCaptureLegAndGroupTypes(t *testing.T) {
	var p passiveHealth
	base := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

	// Unpaired capture legs are ignored; paired ones attribute to CaptureReturnChains.
	for i := range 4 {
		at := base.Add(time.Duration(i) * time.Second)
		got := p.observe([]model.Connection{
			{Host: "a.com:443", CaptureLeg: true, Chains: []string{"LANFLOW-MITM"}, Start: at.Add(-time.Second), ClosedAt: at},
		}, at)
		if len(got) != 0 {
			t.Fatalf("unpaired capture leg triggered probe: %v", got)
		}
	}
	var triggered []string
	for i := range 4 {
		at := base.Add(time.Duration(10+i) * time.Second)
		triggered = p.observe([]model.Connection{
			{Host: "a.com:443", CaptureLeg: true, Chains: []string{"LANFLOW-MITM"}, CaptureReturnChains: []string{"AUTO", "real-node"}, Start: at.Add(-time.Second), ClosedAt: at},
		}, at)
	}
	if len(triggered) != 1 || triggered[0] != "real-node" {
		t.Fatalf("expected real-node from CaptureReturnChains, got %v", triggered)
	}

	// Verify healStalledNode recognizes controller-format group types ("URLTest", "Selector").
	h := newHarness(t, nil)
	h.s.autoDelay.enabled.Store(true)
	proxies := map[string]controller.Proxy{
		"real-node":   {Name: "real-node", Type: "Shadowsocks"},
		"backup":      {Name: "backup", Type: "Shadowsocks"},
		"probe-only":  {Name: "probe-only", Type: "Shadowsocks"},
		"AUTO":        {Name: "AUTO", Type: "URLTest", Now: "real-node", All: []string{"real-node", "backup"}},
		"SEL":         {Name: "SEL", Type: "Selector", Now: "real-node", All: []string{"real-node", "backup"}},
		probeGroup:    {Name: probeGroup, Type: "Selector", Now: "real-node", All: []string{"real-node", "probe-only"}},
	}
	h.ctrl.mu.Lock()
	h.ctrl.proxies = proxies
	h.ctrl.delayFn = func(name string) (int, error) {
		if name == "real-node" {
			return 0, context.DeadlineExceeded
		}
		return 88, nil
	}
	h.ctrl.mu.Unlock()
	h.s.mu.Lock()
	h.s.state.st.Core = model.CoreRunning
	h.s.state.rawProxy = map[string]controller.Proxy{
		"real-node":  proxies["real-node"],
		"backup":     proxies["backup"],
		"probe-only": proxies["probe-only"],
		"AUTO":       proxies["AUTO"],
		"SEL":        proxies["SEL"],
		probeGroup:   proxies[probeGroup],
	}
	h.s.mu.Unlock()
	h.s.healStalledNode("real-node")
	h.s.mu.RLock()
	realHist := h.s.state.rawProxy["real-node"].History
	backupHist := h.s.state.rawProxy["backup"].History
	probeOnlyHist := h.s.state.rawProxy["probe-only"].History
	h.s.mu.RUnlock()
	if len(realHist) == 0 || realHist[len(realHist)-1].Delay != 0 {
		t.Fatalf("expected real-node timeout recorded, got %+v", realHist)
	}
	if len(backupHist) == 0 || backupHist[len(backupHist)-1].Delay != 88 {
		t.Fatalf("expected Selector sibling backup probed via groupTypes mapping, got %+v", backupHist)
	}
	if len(probeOnlyHist) != 0 {
		t.Fatalf("expected hidden probeGroup member not probed, got %+v", probeOnlyHist)
	}
}

func TestRecordPassiveDelayPreservesUserTesting(t *testing.T) {
	h := newHarness(t, nil)
	h.s.mu.Lock()
	h.s.state.rawProxy = map[string]controller.Proxy{
		"node-a": {Name: "node-a", History: []controller.DelayHistory{{Delay: 50}}},
	}
	h.s.state.testing["node-a"] = true
	h.s.mu.Unlock()

	h.s.recordPassiveDelay("node-a", 0)

	h.s.mu.RLock()
	stillTesting := h.s.state.testing["node-a"]
	histLen := len(h.s.state.rawProxy["node-a"].History)
	h.s.mu.RUnlock()
	if !stillTesting {
		t.Fatal("recordPassiveDelay cleared active user testing flag")
	}
	if histLen != 1 {
		t.Fatalf("recordPassiveDelay overwrote history during active user test: len=%d", histLen)
	}
}

func TestKeepLongConnsOnSwitchSkipsReload(t *testing.T) {
	old := defaultSettings().Advanced
	next := old
	next.KeepLongConnsOnSwitch = !old.KeepLongConnsOnSwitch
	if advancedNeedsReload(old, next) {
		t.Fatal("KeepLongConnsOnSwitch should not trigger a core reload")
	}
}

func TestAppendRingAndOnTrafficQuiescence(t *testing.T) {
	var h []int64
	for i := int64(1); i <= 65; i++ {
		h = appendRing(h, i, 60)
	}
	if len(h) != 60 || h[0] != 6 || h[59] != 65 {
		t.Fatalf("unexpected ring: len=%d first=%d last=%d", len(h), h[0], h[59])
	}

	s := &Service{em: newEmitter()}
	var emits atomic.Int32
	off := s.OnChange(func(t Topic) {
		if t == TopicTraffic {
			emits.Add(1)
		}
	})
	defer off()

	// Fill ring with zeros; emission stops once ring is full of zeros.
	for range trafficHistory + 5 {
		s.onTraffic(controller.Traffic{Up: 0, Down: 0})
	}
	time.Sleep(150 * time.Millisecond)
	before := emits.Load()
	s.onTraffic(controller.Traffic{Up: 0, Down: 0})
	s.onTraffic(controller.Traffic{Up: 0, Down: 0})
	time.Sleep(150 * time.Millisecond)
	if emits.Load() != before {
		t.Errorf("expected idle zero traffic to quiesce, emits grew from %d to %d", before, emits.Load())
	}
	// Non-zero traffic wakes emission immediately.
	s.onTraffic(controller.Traffic{Up: 100, Down: 0})
	time.Sleep(150 * time.Millisecond)
	if emits.Load() == before {
		t.Errorf("expected non-zero traffic to emit, got %d want > %d", emits.Load(), before)
	}
}
