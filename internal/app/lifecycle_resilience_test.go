package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"lanflow/internal/controller"
	"lanflow/internal/core"
	"lanflow/internal/model"
	"lanflow/internal/platform/sysproxy"
)

// ---- P1-1A: Exponential Backoff + Circuit Breaker ----

func TestCrashBackoffScheduleAndCircuitBreaker(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nil)

	// Verify default exponential backoff schedule: 1s, 2s, 4s, 8s, 16s, 16s.
	wantDefaults := []time.Duration{
		1 * time.Second,
		2 * time.Second,
		4 * time.Second,
		8 * time.Second,
		16 * time.Second,
		16 * time.Second,
	}
	for i, want := range wantDefaults {
		if got := h.s.crashBackoffDelay(i); got != want {
			t.Fatalf("crashBackoffDelay(%d) = %s, want %s", i, got, want)
		}
	}

	// Deterministic fast timings with fake clock.
	var clockMu sync.Mutex
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	h.s.d.now = func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	}
	h.s.crashBase = 15 * time.Millisecond
	h.s.crashMax = 240 * time.Millisecond
	h.s.crashMaxTries = 5
	h.s.crashDelayFirst = true

	var hookMu sync.Mutex
	var recorded []time.Duration
	h.s.crashBackoffHook = func(_ int, d time.Duration) {
		hookMu.Lock()
		recorded = append(recorded, d)
		hookMu.Unlock()
	}

	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	if got := mgrStarts(h); got != 1 {
		t.Fatalf("initial starts = %d, want 1", got)
	}

	wantDelays := []time.Duration{
		15 * time.Millisecond,
		30 * time.Millisecond,
		60 * time.Millisecond,
		120 * time.Millisecond,
		240 * time.Millisecond,
	}

	for i := 0; i < 5; i++ {
		clockMu.Lock()
		now = now.Add(5 * time.Second) // < crashHealthyReset (60s) and < crashWindow (5m)
		clockMu.Unlock()

		setMgrRunning(h, false)
		h.s.handleCrash(errors.New("boom"))

		// opMu must NOT be held while waiting for the backoff timer.
		if !h.s.opMu.TryLock() {
			t.Fatalf("attempt %d: opMu was still held after handleCrash returned", i)
		}
		h.s.opMu.Unlock()

		wantStarts := i + 2
		if !waitFor(func() bool { return mgrStarts(h) == wantStarts && h.s.Status().Core == model.CoreRunning }) {
			t.Fatalf("attempt %d: core did not restart (starts=%d, status=%+v)", i, mgrStarts(h), h.s.Status())
		}
	}

	hookMu.Lock()
	gotDelays := append([]time.Duration(nil), recorded...)
	hookMu.Unlock()
	if len(gotDelays) != len(wantDelays) {
		t.Fatalf("recorded delays = %v, want %v", gotDelays, wantDelays)
	}
	for i := range wantDelays {
		if gotDelays[i] != wantDelays[i] {
			t.Fatalf("delay[%d] = %s, want %s (all: %v)", i, gotDelays[i], wantDelays[i], gotDelays)
		}
	}

	// 6th crash within the same window must trip the circuit breaker.
	h.s.TakeNotices()
	clockMu.Lock()
	now = now.Add(5 * time.Second)
	clockMu.Unlock()
	setMgrRunning(h, false)
	h.s.handleCrash(errors.New("boom"))

	if st := h.s.Status(); st.Core != model.CoreError {
		t.Fatalf("after circuit breaker: core = %s, want error", st.Core)
	}
	var breakerNotice bool
	for _, n := range h.s.TakeNotices() {
		if n.Event == EvConnDown && strings.Contains(n.Detail, "已停止自动重启") {
			breakerNotice = true
		}
	}
	if !breakerNotice {
		t.Fatal("expected the notice that the restarts were given up")
	}

	// Wait longer than max backoff to confirm no further restart fires.
	time.Sleep(350 * time.Millisecond)
	if got := mgrStarts(h); got != 6 {
		t.Fatalf("starts after circuit breaker = %d, want 6 (no further restart)", got)
	}
}

func TestCrashGenCancelsPendingRetryOnManualStopAndStart(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nil)
	h.s.crashBase = 120 * time.Millisecond
	h.s.crashMax = 120 * time.Millisecond
	h.s.crashDelayFirst = true

	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}

	// Schedule a retry, then immediately call StopCore().
	setMgrRunning(h, false)
	h.s.handleCrash(errors.New("crash-1"))

	if err := h.s.StopCore(); err != nil {
		t.Fatalf("StopCore: %v", err)
	}
	time.Sleep(220 * time.Millisecond)
	if got := mgrStarts(h); got != 1 {
		t.Fatalf("pending retry fired after StopCore: starts = %d, want 1", got)
	}
	if st := h.s.Status(); st.Core != model.CoreStopped {
		t.Fatalf("status after StopCore = %s, want stopped", st.Core)
	}

	// Now start again, trigger a crash retry, then call StartCore() manually.
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	setMgrRunning(h, false)
	h.s.handleCrash(errors.New("crash-2"))

	// Manual StartCore must bump crashGen, reset crashAttempts, and start once.
	if err := h.s.StartCore(); err != nil {
		t.Fatalf("manual StartCore: %v", err)
	}
	time.Sleep(220 * time.Millisecond)
	if got := mgrStarts(h); got != 3 {
		t.Fatalf("pending retry raced with manual StartCore: starts = %d, want 3", got)
	}
	h.s.mu.Lock()
	attempts := h.s.state.crashAttempts
	h.s.mu.Unlock()
	if attempts != 0 {
		t.Fatalf("crashAttempts after manual StartCore = %d, want 0", attempts)
	}
}

func TestCrashHealthyUptimeResetsBackoff(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nil)

	var clockMu sync.Mutex
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	h.s.d.now = func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	}
	h.s.crashMaxTries = 2
	h.s.crashHealthyAfter = 60 * time.Second

	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}

	// 4 crashes, each after >= 60s of healthy uptime: counter must reset every time
	// and never trip the circuit breaker (even though crashMaxTries == 2).
	for i := 0; i < 4; i++ {
		clockMu.Lock()
		now = now.Add(65 * time.Second)
		clockMu.Unlock()

		setMgrRunning(h, false)
		h.s.handleCrash(errors.New("transient"))
		if st := h.s.Status(); st.Core != model.CoreRunning {
			t.Fatalf("crash %d after healthy uptime: core = %s, want running", i, st.Core)
		}
		h.s.mu.Lock()
		attempts := h.s.state.crashAttempts
		h.s.mu.Unlock()
		if attempts != 1 {
			t.Fatalf("crash %d: crashAttempts = %d, want 1 (reset after healthy uptime)", i, attempts)
		}
	}
}

// ---- P1-1B: Automatic runtime.yaml.bak Rollback on startLocked Failure ----

func TestStartLockedRollsBackRuntimeBakOnLaunchFailure(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nil)

	goodYAML := "proxies: []\nproxy-groups:\n  - name: Main\n    icon: https://good.example/icon.png\ndns:\n  listen: 127.0.0.1:1053\n  enhanced-mode: fake-ip\n"
	badYAML := "proxies: []\nproxy-groups:\n  - name: Main\n    icon: https://bad.example/icon.png\ndns:\n  listen: 127.0.0.1:2053\n  enhanced-mode: redir-host\n"

	sub, _ := h.store.Current()
	_ = h.store.SetContent(sub.ID, []byte(goodYAML))

	if err := h.s.StartCore(); err != nil {
		t.Fatalf("initial StartCore: %v", err)
	}

	h.s.mu.Lock()
	goodHash := h.s.state.runtimeHash
	goodDNS := h.s.state.runtimeDNS
	goodIcon := h.s.state.groupIcons["Main"]
	h.s.mu.Unlock()
	if goodIcon != "https://good.example/icon.png" || goodDNS.Listen != "127.0.0.1:1053" || !goodDNS.FakeIP {
		t.Fatalf("unexpected initial runtime meta: icon=%q dns=%+v", goodIcon, goodDNS)
	}
	if err := h.s.StopCore(); err != nil {
		t.Fatalf("StopCore: %v", err)
	}
	h.s.TakeNotices()

	// Switch subscription to the bad content; fail mgr.Start whenever runtime.yaml contains bad.example.
	_ = h.store.SetContent(sub.ID, []byte(badYAML))
	var attempts atomic.Int32
	h.mgr.mu.Lock()
	h.mgr.startFn = func(spec core.Spec) error {
		attempts.Add(1)
		raw, err := os.ReadFile(spec.Config)
		if err != nil {
			return err
		}
		if strings.Contains(string(raw), "bad.example") {
			return errors.New("core rejected bad config at runtime")
		}
		return nil
	}
	h.mgr.mu.Unlock()

	if err := h.s.StartCore(); err != nil {
		t.Fatalf("StartCore should have succeeded via runtime.yaml.bak rollback, got: %v", err)
	}
	if got := attempts.Load(); got != 2 {
		t.Fatalf("launch attempts = %d, want 2 (bad + rollback)", got)
	}
	if st := h.s.Status(); st.Core != model.CoreRunning {
		t.Fatalf("status after rollback = %s, want running", st.Core)
	}

	// runtime.yaml on disk and in-memory metadata must be restored to the working copy.
	onDisk, err := os.ReadFile(h.s.runtime)
	if err != nil {
		t.Fatalf("read runtime.yaml: %v", err)
	}
	if !strings.Contains(string(onDisk), "good.example") || strings.Contains(string(onDisk), "bad.example") {
		t.Fatalf("runtime.yaml not restored to backup:\n%s", onDisk)
	}
	h.s.mu.Lock()
	gotHash := h.s.state.runtimeHash
	gotDNS := h.s.state.runtimeDNS
	gotIcon := h.s.state.groupIcons["Main"]
	h.s.mu.Unlock()
	if gotHash != goodHash || gotIcon != goodIcon || gotDNS.Listen != goodDNS.Listen || gotDNS.FakeIP != goodDNS.FakeIP {
		t.Fatalf("runtime metadata not restored: hashEqual=%v icon=%q dns=%+v", gotHash == goodHash, gotIcon, gotDNS)
	}

	var rolledBackNotice bool
	for _, n := range h.s.TakeNotices() {
		if n.Event == EvRollback && strings.Contains(n.Raw, "core rejected bad config at runtime") {
			rolledBackNotice = true
		}
	}
	if !rolledBackNotice {
		t.Fatal("expected the notice of the rollback to last working config")
	}
}

func TestStartLockedFallbackDoesNotRecurseWhenBothFail(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nil)

	if err := h.s.StartCore(); err != nil {
		t.Fatalf("initial StartCore: %v", err)
	}
	if err := h.s.StopCore(); err != nil {
		t.Fatalf("StopCore: %v", err)
	}

	var attempts atomic.Int32
	h.mgr.mu.Lock()
	h.mgr.startFn = func(core.Spec) error {
		attempts.Add(1)
		return errors.New("persistent launch failure")
	}
	h.mgr.mu.Unlock()

	err := h.s.StartCore()
	if err == nil {
		t.Fatal("expected StartCore to fail when both new config and backup fail")
	}
	if got := attempts.Load(); got != 2 {
		t.Fatalf("launch attempts = %d, want exactly 2 (1 initial + 1 fallback, no recursion)", got)
	}
	if st := h.s.Status(); st.Core != model.CoreError {
		t.Fatalf("status = %s, want error", st.Core)
	}
}

// ---- P2-1: Cold Start Async Geo & Non-TUN Helper Probe ----

func TestColdStartGeoReadyGatesPrepareAndClearsCache(t *testing.T) {
	t.Parallel()

	// 1. Verify async copyBundledGeo copies bundled files and invalidates geoInfoAt.
	h := newHarness(t, func(h *harness) {
		geoDir := filepath.Join(h.dir, "geo")
		if err := os.MkdirAll(geoDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(geoDir, "geoip.metadb"), []byte("bundled-geoip"), 0o600); err != nil {
			t.Fatal(err)
		}
	})
	select {
	case <-h.s.geoReady:
	case <-time.After(2 * time.Second):
		t.Fatal("geoReady was not closed after async copyBundledGeo")
	}
	if info := h.s.GeoDataInfo(); info.Files < 1 || !info.Bundled {
		t.Fatalf("GeoDataInfo after async copy = %+v, want >=1 bundled file", info)
	}

	// 2. Verify prepare() blocks on geoReady until closed.
	gate := make(chan struct{})
	h.s.geoReady = gate
	done := make(chan error, 1)
	go func() {
		p, err := h.s.prepare(composeArgs{})
		p.discard()
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("prepare() returned before geoReady closed: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(gate)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("prepare() after geoReady closed: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("prepare() did not unblock after geoReady closed")
	}
}

// blockingHelper blocks Check() until release is closed, and counts SetBundled calls.
type blockingHelper struct {
	helperAPI
	release       chan struct{}
	checkStarted  chan struct{}
	checkOnce     sync.Once
	bundledCalls  atomic.Int32
}

func (b *blockingHelper) Check(ctx context.Context) error {
	b.checkOnce.Do(func() { close(b.checkStarted) })
	select {
	case <-b.release:
	case <-ctx.Done():
		return ctx.Err()
	}
	return b.helperAPI.Check(ctx)
}

func (b *blockingHelper) SetBundled(ctx context.Context, path string) error {
	b.bundledCalls.Add(1)
	return b.helperAPI.SetBundled(ctx, path)
}

func TestColdStartNonTUNBootstrapDoesNotBlockOnSlowHelper(t *testing.T) {
	t.Parallel()
	h := newHarness(t, func(h *harness) {
		h.helper.installed = true
		_ = os.WriteFile(filepath.Join(h.dir, helperName()), []byte("helper"), 0o755)
	})
	bh := &blockingHelper{
		helperAPI:    h.s.d.helper,
		release:      make(chan struct{}),
		checkStarted: make(chan struct{}),
	}
	h.s.d.helper = bh
	defer func() {
		select {
		case <-bh.release:
		default:
			close(bh.release)
		}
	}()

	// Non-TUN bootstrap must start the core without waiting for the blocked helper probe.
	bootDone := make(chan struct{})
	go func() {
		defer close(bootDone)
		h.s.bootstrap()
	}()

	select {
	case <-bootDone:
	case <-time.After(2 * time.Second):
		t.Fatal("non-TUN bootstrap blocked on slow helper probe")
	}
	if st := h.s.Status(); st.Core != model.CoreRunning {
		t.Fatalf("core status after non-TUN bootstrap = %s, want running", st.Core)
	}

	// Ensure background probe has started and is still waiting on bh.release.
	select {
	case <-bh.checkStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("background helper probe never started")
	}

	// switchCore must wait for helperProbeDone before reading helperOK.
	newCore := filepath.Join(h.dir, "mihomo-v2")
	if err := os.WriteFile(newCore, []byte("v2"), 0o755); err != nil {
		t.Fatal(err)
	}
	waitStarted := make(chan struct{})
	waitFinished := make(chan bool, 1)
	go func() {
		close(waitStarted)
		h.s.waitHelperProbe()
		waitFinished <- h.s.TUNHelperInstalled()
	}()
	<-waitStarted
	select {
	case <-waitFinished:
		t.Fatal("waitHelperProbe returned before background helper probe finished")
	case <-time.After(50 * time.Millisecond):
	}

	// Unblock helper probe -> waitHelperProbe finishes and helperOK is true.
	close(bh.release)
	select {
	case ok := <-waitFinished:
		if !ok {
			t.Fatal("TUNHelperInstalled = false after background probe completed, want true")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("waitHelperProbe did not unblock after helper probe completed")
	}

	// Calling refreshHelper() again must NOT invoke SetBundled a second time (sync.Once).
	if !h.s.refreshHelper() {
		t.Fatal("refreshHelper = false, want true")
	}
	if got := bh.bundledCalls.Load(); got != 1 {
		t.Fatalf("SetBundled calls = %d, want 1 (guarded by sync.Once)", got)
	}
}

// ---- P2-2: Graceful Connection Drain on Stop / Restart ----

type drainSpyCtrl struct {
	ctrlClient
	mu           sync.Mutex
	pollCounts   []int // active connection counts to return on successive Connections() calls
	pollCalls    int
	closeAllCall int
	events       *[]string
	evMu         *sync.Mutex
}

func (d *drainSpyCtrl) record(ev string) {
	if d.events == nil {
		return
	}
	d.evMu.Lock()
	*d.events = append(*d.events, ev)
	d.evMu.Unlock()
}

func (d *drainSpyCtrl) Connections(ctx context.Context) (controller.Connections, error) {
	d.mu.Lock()
	idx := d.pollCalls
	d.pollCalls++
	count := 0
	if len(d.pollCounts) > 0 {
		if idx < len(d.pollCounts) {
			count = d.pollCounts[idx]
		} else {
			count = d.pollCounts[len(d.pollCounts)-1]
		}
	}
	d.mu.Unlock()
	d.record("poll")
	out := controller.Connections{Connections: make([]controller.Connection, count)}
	return out, nil
}

func (d *drainSpyCtrl) CloseAllConnections(ctx context.Context) error {
	d.mu.Lock()
	d.closeAllCall++
	d.mu.Unlock()
	d.record("closeAll")
	return nil
}

type proxySpy struct {
	sysProxy
	events *[]string
	evMu   *sync.Mutex
}

func (p *proxySpy) Clear() error {
	p.evMu.Lock()
	*p.events = append(*p.events, "releaseProxy")
	p.evMu.Unlock()
	return p.sysProxy.Clear()
}

func (p *proxySpy) Restore(s sysproxy.Saved) error {
	p.evMu.Lock()
	*p.events = append(*p.events, "releaseProxy")
	p.evMu.Unlock()
	return p.sysProxy.Restore(s)
}

func TestDrainConnectionsOnStopPollsUntilZeroAndCloses(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nil)
	h.s.drainWait = 400 * time.Millisecond
	h.s.drainPoll = 10 * time.Millisecond
	h.s.drainCloseTimeout = 100 * time.Millisecond

	var evMu sync.Mutex
	var events []string
	spy := &drainSpyCtrl{
		ctrlClient: h.s.d.ctrl,
		pollCounts: []int{2, 1, 0},
		events:     &events,
		evMu:       &evMu,
	}
	h.s.d.ctrl = spy
	h.s.d.sys = &proxySpy{sysProxy: h.s.d.sys, events: &events, evMu: &evMu}
	h.mgr.mu.Lock()
	h.mgr.onStop = func() {
		evMu.Lock()
		events = append(events, "mgrStop")
		evMu.Unlock()
	}
	h.mgr.mu.Unlock()

	if err := h.s.SetSystemProxy(true); err != nil {
		t.Fatal(err)
	}
	if err := h.s.StopCore(); err != nil {
		t.Fatalf("StopCore: %v", err)
	}

	spy.mu.Lock()
	polls, closes := spy.pollCalls, spy.closeAllCall
	spy.mu.Unlock()
	if polls != 3 {
		t.Fatalf("Connections poll calls = %d, want 3 (2 -> 1 -> 0)", polls)
	}
	if closes != 1 {
		t.Fatalf("CloseAllConnections calls = %d, want 1", closes)
	}

	evMu.Lock()
	gotEvents := append([]string(nil), events...)
	evMu.Unlock()
	wantEvents := []string{"releaseProxy", "poll", "poll", "poll", "closeAll", "mgrStop"}
	if strings.Join(gotEvents, ",") != strings.Join(wantEvents, ",") {
		t.Fatalf("drain event order = %v, want %v", gotEvents, wantEvents)
	}
}

func TestDrainConnectionsOnStopRespectsTimeout(t *testing.T) {
	h := newHarness(t, nil)
	h.s.drainWait = 45 * time.Millisecond
	h.s.drainPoll = 10 * time.Millisecond
	h.s.drainCloseTimeout = 100 * time.Millisecond

	spy := &drainSpyCtrl{
		ctrlClient: h.s.d.ctrl,
		pollCounts: []int{3}, // never drops to 0
	}
	h.s.d.ctrl = spy

	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := h.s.StopCore(); err != nil {
		t.Fatalf("StopCore: %v", err)
	}
	elapsed := time.Since(start)
	if elapsed > 1200*time.Millisecond {
		t.Fatalf("StopCore took %s, expected well below defaultDrainWait (%s)", elapsed, defaultDrainWait)
	}
	spy.mu.Lock()
	polls, closes := spy.pollCalls, spy.closeAllCall
	spy.mu.Unlock()
	if polls < 2 {
		t.Fatalf("expected multiple polls before drainWait elapsed, got %d", polls)
	}
	if closes != 1 {
		t.Fatalf("CloseAllConnections calls = %d, want 1", closes)
	}
}

func TestDrainConnectionsOnRestartSkipsPollAndClosesAll(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nil)
	h.s.drainWait = 400 * time.Millisecond
	h.s.drainPoll = 10 * time.Millisecond
	h.s.drainCloseTimeout = 100 * time.Millisecond

	var evMu sync.Mutex
	var events []string
	spy := &drainSpyCtrl{
		ctrlClient: h.s.d.ctrl,
		pollCounts: []int{5},
		events:     &events,
		evMu:       &evMu,
	}
	h.s.d.ctrl = spy
	h.mgr.mu.Lock()
	h.mgr.onStop = func() {
		evMu.Lock()
		events = append(events, "mgrStop")
		evMu.Unlock()
	}
	h.mgr.mu.Unlock()

	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	if err := h.s.RestartCore(); err != nil {
		t.Fatalf("RestartCore: %v", err)
	}

	spy.mu.Lock()
	polls, closes := spy.pollCalls, spy.closeAllCall
	spy.mu.Unlock()
	if polls != 0 {
		t.Fatalf("RestartCore polled Connections %d times, want 0 (skip waitForZero)", polls)
	}
	if closes != 1 {
		t.Fatalf("CloseAllConnections calls = %d, want 1", closes)
	}
	evMu.Lock()
	gotEvents := append([]string(nil), events...)
	evMu.Unlock()
	wantEvents := []string{"closeAll", "mgrStop"}
	if strings.Join(gotEvents, ",") != strings.Join(wantEvents, ",") {
		t.Fatalf("restart drain order = %v, want %v", gotEvents, wantEvents)
	}
}
