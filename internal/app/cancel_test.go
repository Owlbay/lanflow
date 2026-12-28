package app

import (
	"context"
	"errors"
	"fmt"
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
	"lanflow/internal/platform/tailscale"
)

// gate is a step of a start that hangs until its context ends.
type gate struct{ entered chan struct{} }

func newGate() *gate { return &gate{entered: make(chan struct{}, 16)} }

func (g *gate) wait(ctx context.Context) error {
	g.entered <- struct{}{}
	<-ctx.Done()
	return ctx.Err()
}

func (g *gate) reached(t *testing.T) {
	t.Helper()
	select {
	case <-g.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the start did not get to the step")
	}
}

// holdReady makes every start of the core hang before it is ready;
// letReady ends that for the next one.
func holdReady(h *harness) *gate {
	g := newGate()
	h.mgr.mu.Lock()
	h.mgr.readyFn = g.wait
	h.mgr.mu.Unlock()
	return g
}

func letReady(h *harness) {
	h.mgr.mu.Lock()
	h.mgr.readyFn = nil
	h.mgr.mu.Unlock()
}

// run calls fn in the background.
func run(fn func() error) <-chan error {
	ch := make(chan error, 1)
	go func() { ch <- fn() }()
	return ch
}

// returnsNil waits for the call of run: it must return nil within a second.
func returnsNil(t *testing.T, ch <-chan error) {
	t.Helper()
	select {
	case err := <-ch:
		if err != nil {
			t.Fatalf("a cancelled start is no error, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("still not back a second after the cancel")
	}
}

// returnsCancelled waits for the delay test of run that was cancelled.
func returnsCancelled(t *testing.T, ch <-chan error) {
	t.Helper()
	select {
	case err := <-ch:
		if err != ErrDelayTestsCancelled {
			t.Fatalf("a cancelled test returned %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("still not back a second after the cancel")
	}
}

func cancelStart(t *testing.T, h *harness) {
	t.Helper()
	from := time.Now()
	if err := h.s.CancelStart(); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(from); d > 200*time.Millisecond {
		t.Fatalf("CancelStart took %v: it must not wait for the start", d)
	}
}

func wantStopped(t *testing.T, h *harness) {
	t.Helper()
	st := h.s.Status()
	if st.Core != model.CoreStopped || st.CoreError != "" || st.CoreErrorKind != "" || st.TUN || st.SystemProxy {
		t.Fatalf("status = %+v, want stopped without an error", st)
	}
	if h.mgr.Running() {
		t.Fatal("the core still runs")
	}
	if cur, _ := h.sys.Get(); cur.Enabled {
		t.Fatalf("the system proxy points at the stopped core: %+v", cur)
	}
	left, _ := filepath.Glob(h.s.runtime + ".*")
	for _, f := range left {
		if f != h.s.runtime+".bak" {
			t.Fatalf("left behind: %s", f)
		}
	}
}

func TestCancelStart(t *testing.T) {
	t.Parallel()
	for name, hold := range map[string]func(h *harness) (g *gate, release func()){
		"geo data": func(h *harness) (*gate, func()) {
			// Nothing tells when the start gets there: StartCore holds opMu.
			g, ch := newGate(), make(chan struct{})
			h.s.geoReady = ch
			go func() {
				for h.s.opMu.TryLock() {
					h.s.opMu.Unlock()
					time.Sleep(time.Millisecond)
				}
				g.entered <- struct{}{}
			}()
			return g, func() { close(ch) }
		},
		"port": func(h *harness) (*gate, func()) {
			g, port := newGate(), h.s.Settings().MixedPort
			h.taken[port] = true
			h.s.d.waitPortFree = func(ctx context.Context, _ int, _ bool, _ time.Duration) error { return g.wait(ctx) }
			return g, func() { delete(h.taken, port) }
		},
		"detection": func(h *harness) (*gate, func()) {
			// The detector may take seconds, whatever its context says.
			g, end := newGate(), make(chan struct{})
			h.s.d.tsDetect = func(context.Context, func(string) bool) tailscale.Info {
				g.entered <- struct{}{}
				<-end
				return tailscale.Info{}
			}
			return g, func() { close(end) }
		},
		"validate": func(h *harness) (*gate, func()) {
			g := newGate()
			h.core.validateFn = g.wait
			return g, func() { h.core.validateFn = nil }
		},
		"ready": func(h *harness) (*gate, func()) {
			return holdReady(h), func() { letReady(h) }
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, nil)
			g, release := hold(h)
			start := run(h.s.StartCore)
			g.reached(t)
			cancelStart(t, h)
			returnsNil(t, start)
			wantStopped(t, h)
			release()
			if err := h.s.StartCore(); err != nil {
				t.Fatalf("start after the cancel: %v", err)
			}
			if st := h.s.Status(); st.Core != model.CoreRunning {
				t.Fatalf("status = %+v, want running", st)
			}
		})
	}
}

// Whatever the core does when the cancel comes, it does not stay: here it
// comes up all the same, right after.
func TestCancelStartOfACoreThatComesUp(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nil)
	g := newGate()
	h.mgr.readyFn = func(ctx context.Context) error { _ = g.wait(ctx); return nil }
	start := run(h.s.StartCore)
	g.reached(t)
	cancelStart(t, h)
	returnsNil(t, start)
	wantStopped(t, h)
}

func TestCancelStartThenStart(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nil)
	g := holdReady(h)
	first := run(h.s.StartCore)
	g.reached(t)
	letReady(h)
	cancelStart(t, h)
	second := run(h.s.StartCore) // does not wait for the first to return
	returnsNil(t, first)
	if err := <-second; err != nil {
		t.Fatal(err)
	}
	if st := h.s.Status(); st.Core != model.CoreRunning || !h.mgr.Running() {
		t.Fatalf("status = %+v, want running", st)
	}
}

func TestCancelStartFromSystemProxy(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nil)
	g := holdReady(h)
	on := run(func() error { return h.s.SetSystemProxy(true) })
	g.reached(t)
	cancelStart(t, h)
	returnsNil(t, on)
	wantStopped(t, h)
	if sets, _ := h.sys.counts(); sets != 0 || h.s.markerExists() {
		t.Fatalf("the system proxy was set %d times, marker %v", sets, h.s.markerExists())
	}
	letReady(h)
	if err := h.s.SetSystemProxy(true); err != nil {
		t.Fatal(err)
	}
	if st := h.s.Status(); st.Core != model.CoreRunning || !st.SystemProxy {
		t.Fatalf("status = %+v", st)
	}
}

// A start that still waits for another operation has touched nothing: it is
// given up without a trace, the running core included.
func TestCancelStartInLine(t *testing.T) {
	t.Parallel()
	for name, call := range map[string]func(h *harness) error{
		"start":   func(h *harness) error { return h.s.StartCore() },
		"restart": func(h *harness) error { return h.s.RestartCore() },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, nil)
			if err := h.s.StartCore(); err != nil {
				t.Fatal(err)
			}
			// The context of a start outlives it, until the next cancel. Without
			// one, a new context tells that the call below is in line; a cancel
			// that came before that would not be for it.
			cancelStart(t, h)
			starts := mgrStarts(h)
			h.s.opMu.Lock()
			waiting := run(func() error { return call(h) })
			if !waitFor(func() bool { h.s.mu.Lock(); defer h.s.mu.Unlock(); return h.s.startCtx != nil }) {
				h.s.opMu.Unlock()
				t.Fatal("not in line")
			}
			cancelStart(t, h)
			h.s.opMu.Unlock()
			returnsNil(t, waiting)
			if st := h.s.Status(); st.Core != model.CoreRunning || mgrStarts(h) != starts {
				t.Fatalf("status = %+v, starts %d → %d", st, starts, mgrStarts(h))
			}
		})
	}
}

// Without a start CancelStart leaves the running core alone, and the next
// start too.
func TestCancelStartWithoutOne(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nil)
	cancelStart(t, h)
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	cancelStart(t, h)
	if err := h.s.SetSystemProxy(true); err != nil {
		t.Fatal(err)
	}
	if st := h.s.Status(); st.Core != model.CoreRunning || !st.SystemProxy {
		t.Fatalf("status = %+v", st)
	}
}

// A cancelled restart leaves the core down, so the system proxy goes too.
func TestCancelRestart(t *testing.T) {
	t.Parallel()
	for name, restart := range map[string]func(h *harness) error{
		"restart": func(h *harness) error { return h.s.RestartCore() },
		"start":   func(h *harness) error { return h.s.StartCore() },
		// A new port with a restart: the proxy must not follow it to a
		// core that is not there.
		"settings": func(h *harness) error {
			set := h.s.Settings()
			set.MixedPort, set.CorePath = 7899, "/fake/another-mihomo"
			return h.s.SaveSettings(set)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, nil)
			if err := h.s.SetSystemProxy(true); err != nil {
				t.Fatal(err)
			}
			g := holdReady(h)
			again := run(func() error { return restart(h) })
			g.reached(t)
			cancelStart(t, h)
			returnsNil(t, again)
			wantStopped(t, h)
			if h.s.markerExists() {
				t.Fatal("the marker of the system proxy is left")
			}
		})
	}
}

// The system DNS a TUN core had is put back when its restart is cancelled.
func TestCancelTUNRestart(t *testing.T) {
	h := tunHandoffHarness(t)
	if _, err := os.Stat(h.s.dnsMarkerPath()); err != nil {
		t.Fatalf("the TUN core did not set the system DNS: %v", err)
	}
	g := holdReady(h)
	again := run(h.s.RestartCore)
	g.reached(t)
	cancelStart(t, h)
	returnsNil(t, again)
	wantStopped(t, h)
	h.s.mu.Lock()
	ranTUN, stopped := h.s.state.runningTUN, h.s.state.rootStoppedAt
	h.s.mu.Unlock()
	if ranTUN || stopped.IsZero() {
		t.Fatalf("runningTUN = %v, privileged core gone at %v", ranTUN, stopped)
	}
	if _, err := os.Stat(h.s.dnsMarkerPath()); !os.IsNotExist(err) {
		t.Fatal("the system DNS is still Lanflow's")
	}
}

// slowHelper is the helper and its runner: the core comes up a while after
// the request, whether or not the caller still waits, as with the real one.
// A stop during the preparations ends them without a core.
type slowHelper struct {
	entered chan struct{}
	prepare chan struct{} // the preparations end when it is closed
	silent  bool          // nothing is answered until the caller gives up
	stopErr error

	mu       sync.Mutex
	starting bool
	aborted  bool
	coreUp   bool // in the helper
	runnerUp bool // what the runner knows
	coreUps  int
	exited   chan error
}

func newSlowHelper() *slowHelper {
	return &slowHelper{entered: make(chan struct{}, 4), prepare: make(chan struct{})}
}

func (r *slowHelper) Start(ctx context.Context, _ core.Spec) error {
	r.mu.Lock()
	r.starting, r.aborted = true, false
	r.mu.Unlock()
	r.entered <- struct{}{}
	answer := make(chan error, 1)
	go func() {
		<-r.prepare
		r.mu.Lock()
		defer r.mu.Unlock()
		r.starting = false
		if r.aborted {
			answer <- errors.New("the start was stopped")
			return
		}
		r.coreUp = true
		r.coreUps++
		answer <- nil
	}()
	reply := answer
	if r.silent {
		reply = nil
	}
	select {
	case err := <-reply:
		r.mu.Lock()
		r.runnerUp = err == nil
		r.mu.Unlock()
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (r *slowHelper) Stop(context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.runnerUp = false
	if r.stopErr != nil {
		return r.stopErr
	}
	r.aborted = r.starting
	r.coreUp = false
	return nil
}

func (r *slowHelper) Running() bool        { r.mu.Lock(); defer r.mu.Unlock(); return r.runnerUp }
func (r *slowHelper) Exited() <-chan error { return r.exited }
func (r *slowHelper) state() (up bool, n int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.coreUp, r.coreUps
}

type slowHelperCore struct {
	*fakeCore
	helper core.Runner
}

func (c slowHelperCore) HelperRunner() core.Runner { return c.helper }

// Cancelled while the helper still prepares the root core: the helper goes
// on, so the core it brings up afterwards must be stopped.
func TestCancelTUNStartInTheHelper(t *testing.T) {
	h := tunHandoffHarness(t)
	if err := h.s.StopCore(); err != nil {
		t.Fatal(err)
	}
	sh := newSlowHelper()
	h.s.d.core = slowHelperCore{h.core, sh}
	mgr := core.NewManager(core.Options{Ready: func(context.Context) error { return nil }})
	h.s.d.mgr = mgr
	start := run(h.s.StartCore)
	<-sh.entered
	cancelStart(t, h)
	time.Sleep(50 * time.Millisecond) // the helper is still at it
	close(sh.prepare)
	returnsNil(t, start)
	wantStopped(t, h)
	if up, n := sh.state(); up || n != 1 || mgr.Running() {
		t.Fatalf("root core up = %v (came up %d times), manager running = %v", up, n, mgr.Running())
	}
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	if up, _ := sh.state(); !up || h.s.Status().Core != model.CoreRunning {
		t.Fatalf("start after the cancel: root core up = %v, status = %+v", up, h.s.Status())
	}
	if err := h.s.StopCore(); err != nil {
		t.Fatal(err)
	}
}

// A root core that cannot be stopped is not reported as stopped.
func TestCancelTUNStartLeavesTheCore(t *testing.T) {
	h := tunHandoffHarness(t)
	if err := h.s.StopCore(); err != nil {
		t.Fatal(err)
	}
	sh := newSlowHelper()
	sh.stopErr = errors.New("no answer")
	h.s.d.core = slowHelperCore{h.core, sh}
	h.s.d.mgr = core.NewManager(core.Options{Ready: func(context.Context) error { return nil }})
	start := run(h.s.StartCore)
	<-sh.entered
	cancelStart(t, h)
	close(sh.prepare)
	if err := <-start; err == nil || !strings.Contains(err.Error(), "no answer") {
		t.Fatalf("err = %v, want the failed stop", err)
	}
	if st := h.s.Status(); st.Core != model.CoreError || st.CoreError == "" {
		t.Fatalf("status = %+v, want an error", st)
	}
}

// A helper that does not answer at all is given up after a while: the start
// is stopped there too, and what became of the core is unknown.
func TestPrivilegedRunnerSilentHelper(t *testing.T) {
	t.Parallel()
	sh := newSlowHelper()
	sh.silent = true
	r := &privilegedRunner{Runner: sh, wait: 50 * time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	start := run(func() error { return r.Start(ctx, core.Spec{}) })
	<-sh.entered
	cancel()
	select {
	case err := <-start:
		if !errors.Is(err, context.Canceled) || !errors.Is(r.left, core.ErrStateUnknown) {
			t.Fatalf("err = %v, left = %v", err, r.left)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("waits for the silent helper forever")
	}
	close(sh.prepare)
	time.Sleep(20 * time.Millisecond)
	if up, _ := sh.state(); up {
		t.Fatal("the helper was not told to stop")
	}
}

// 保持开启并启动内核, then the start cancelled: nothing serves the proxy the
// previous run left, so it is turned off instead of cutting the network.
func TestCancelStartFromRecovery(t *testing.T) {
	t.Parallel()
	h := newHarness(t, func(h *harness) {
		h.sys.state.Enabled, h.sys.state.Host, h.sys.state.Port = true, "127.0.0.1", 7890
		_ = os.WriteFile(filepath.Join(h.dir, markerFile), []byte("127.0.0.1:7890\n"), 0o600)
	})
	g := holdReady(h)
	keep := run(func() error { return h.s.ResolveRecovery(false) })
	g.reached(t)
	cancelStart(t, h)
	returnsNil(t, keep)
	wantStopped(t, h)
	if h.s.markerExists() || h.s.Status().PendingRecovery {
		t.Fatal("the recovery is not settled")
	}
}

// Cancelling the automatic restart after a crash keeps the core stopped, and
// nobody is told that it was started again.
func TestCancelStartAfterCrash(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nil)
	if err := h.s.SetSystemProxy(true); err != nil {
		t.Fatal(err)
	}
	h.s.goBackground(h.s.watchCrashes)
	starts := mgrStarts(h)
	g := holdReady(h)
	h.mgr.crash(errors.New("exit status 2"))
	g.reached(t)
	cancelStart(t, h)
	if !waitFor(func() bool { return h.s.Status().Core == model.CoreStopped }) {
		t.Fatalf("status = %+v", h.s.Status())
	}
	if !waitFor(func() bool { // the crash handler is through
		free := h.s.opMu.TryLock()
		if free {
			h.s.opMu.Unlock()
		}
		return free
	}) {
		t.Fatal("the crash handler still runs")
	}
	wantStopped(t, h)
	if n := mgrStarts(h); n != starts {
		t.Fatalf("started %d times more", n-starts)
	}
	for _, n := range h.s.TakeNotices() {
		if n.Key == "conn" && !n.Resolved {
			t.Fatalf("notice %+v", n)
		}
	}
}

// The config of a cancelled start never ran: the last one that did stays in
// place, or the next start would fall back to an untried one.
func TestCancelStartKeepsTheLastGoodConfig(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nil)
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	if err := h.s.StopCore(); err != nil {
		t.Fatal(err)
	}
	good, err := os.ReadFile(h.s.runtime)
	if err != nil {
		t.Fatal(err)
	}
	sub, _ := h.store.Current()
	_ = h.store.SetContent(sub.ID, []byte("proxies: [] # untried\n"))
	g := holdReady(h)
	start := run(h.s.StartCore)
	g.reached(t)
	if now, _ := os.ReadFile(h.s.runtime); !strings.Contains(string(now), "untried") {
		t.Fatalf("the new config is not in use:\n%s", now)
	}
	cancelStart(t, h)
	returnsNil(t, start)
	wantStopped(t, h)
	if now, _ := os.ReadFile(h.s.runtime); string(now) != string(good) {
		t.Fatalf("runtime config after the cancel:\n%s", now)
	}
}

func TestCoreErrorKind(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nil)
	port := h.s.Settings().MixedPort
	h.taken[port] = true
	if err := h.s.StartCore(); err == nil {
		t.Fatal("the port is taken")
	}
	if st := h.s.Status(); st.Core != model.CoreError || st.CoreErrorKind != model.CoreErrorPort {
		t.Fatalf("status = %+v, want a port error", st)
	}
	delete(h.taken, port)
	h.mgr.startErr = errors.New("boom")
	if err := h.s.StartCore(); err == nil {
		t.Fatal("the core does not start")
	}
	if st := h.s.Status(); st.Core != model.CoreError || st.CoreErrorKind != "" {
		t.Fatalf("status = %+v, want another error", st)
	}
	h.taken[port] = true
	_ = h.s.RestartCore()
	if st := h.s.Status(); st.CoreErrorKind != model.CoreErrorPort {
		t.Fatalf("status after the restart = %+v, want a port error", st)
	}
	if err := h.s.StopCore(); err != nil {
		t.Fatal(err)
	}
	if st := h.s.Status(); st.Core != model.CoreStopped || st.CoreErrorKind != "" {
		t.Fatalf("status after a stop = %+v", st)
	}
}

func TestSuggestPort(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nil)
	suggest := func(want int) {
		t.Helper()
		if p, err := h.s.SuggestPort(); err != nil || p != want {
			t.Fatalf("SuggestPort = %d, %v, want %d", p, err, want)
		}
	}
	suggest(7891) // the current one plus one, though 7890 itself is free
	h.taken[7891] = true
	suggest(7892)
	set := h.s.Settings()
	set.Advanced.HTTPPort, set.Advanced.SocksPort, set.Advanced.PACPort = 7892, 7893, 7894
	set.Advanced.DNSListen = "127.0.0.1:7895"
	if err := h.s.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	suggest(7896)
	sub, _ := h.store.Current()
	_ = h.store.SetContent(sub.ID, []byte("proxies: []\nlisteners:\n  - {name: a, type: mixed, port: 7896, proxy: x}\n  - {name: b, type: mixed, port: 7897, proxy: y}\n"))
	suggest(7898)
	if h.s.Settings().MixedPort != 7890 {
		t.Fatal("SuggestPort must not change the setting")
	}
	set.MixedPort = 65535
	if err := h.s.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	suggest(1024)
}

// ---- delay tests ----

// delayNodes gives the harness n nodes with a delay of 500 ms in one group
// 「测速」, and starts the core.
func delayNodes(t *testing.T, n int) (*harness, []string) {
	t.Helper()
	var names []string
	h := newHarness(t, func(h *harness) {
		px := map[string]controller.Proxy{}
		for i := range n {
			name := fmt.Sprintf("节点 %02d", i+1)
			names = append(names, name)
			px[name] = controller.Proxy{Name: name, Type: "Shadowsocks", History: []controller.DelayHistory{{Time: time.Now().Add(-time.Hour), Delay: 500}}}
		}
		px["测速"] = controller.Proxy{Name: "测速", Type: "Selector", Now: names[0], All: names}
		px["GLOBAL"] = controller.Proxy{Name: "GLOBAL", Type: "Selector", Now: "测速", All: append([]string{"测速"}, names...)}
		h.ctrl.proxies = px
	})
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	h.s.refreshProxies()
	return h, names
}

// record is what the core does with a result: into the node's history. An
// answer takes time: it is later than the question also on Windows, whose clock
// stands still for milliseconds.
func record(h *harness, name string, delay int) {
	at := time.Now()
	for asked := at; !at.After(asked); at = time.Now() {
		time.Sleep(time.Millisecond)
	}
	h.ctrl.mu.Lock()
	defer h.ctrl.mu.Unlock()
	p := h.ctrl.proxies[name]
	p.History = append(append([]controller.DelayHistory(nil), p.History...), controller.DelayHistory{Time: at, Delay: delay})
	h.ctrl.proxies[name] = p
}

func TestCancelDelayTests(t *testing.T) {
	t.Parallel()
	h, names := delayNodes(t, 9)
	fast := map[string]bool{names[0]: true, names[1]: true, names[2]: true}
	var asked atomic.Int32
	h.ctrl.hook(func(f *fakeCtrl) {
		f.delayCtxFn = func(ctx context.Context, name string) (int, error) {
			asked.Add(1)
			if fast[name] {
				record(h, name, 50)
				return 50, nil
			}
			<-ctx.Done()
			return 0, ctx.Err()
		}
	})
	test := run(h.s.TestAllDelays)
	// The core records nothing for a node it was not asked for yet.
	if !waitFor(func() bool { px := h.s.Proxies(); return px.TestDone == 3 && px.TestTotal == 9 && asked.Load() == 9 }) {
		px := h.s.Proxies()
		t.Fatalf("progress = %d/%d, want 3/9", px.TestDone, px.TestTotal)
	}
	if err := h.s.CancelDelayTests(); err != nil {
		t.Fatal(err)
	}
	check := func(when string) {
		t.Helper()
		px := h.s.Proxies()
		if px.TestDone != 0 || px.TestTotal != 0 {
			t.Fatalf("%s: progress = %d/%d", when, px.TestDone, px.TestTotal)
		}
		for _, n := range names {
			want := 500
			if fast[n] {
				want = 50
			}
			if p := px.Proxies[n]; p.Delay != want || p.Testing {
				t.Fatalf("%s: %s = %+v, want %d ms", when, n, p, want)
			}
		}
	}
	check("at once")
	returnsCancelled(t, test)
	check("after the call")
	// The core goes on with the nodes it was asked for and records timeouts.
	for _, n := range names[3:] {
		record(h, n, 0)
	}
	h.s.refreshProxies()
	check("after the core gave up")

	// The next test of the same nodes counts.
	h.ctrl.hook(func(f *fakeCtrl) {
		f.delayCtxFn = func(_ context.Context, name string) (int, error) {
			time.Sleep(2 * time.Millisecond)
			record(h, name, 0)
			return 0, errors.New("timeout")
		}
	})
	if err := h.s.TestAllDelays(); err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		if p := h.s.Proxies().Proxies[n]; p.Delay != -1 {
			t.Fatalf("%s = %+v, want a timeout", n, p)
		}
	}
	if err := h.s.CancelDelayTests(); err != nil { // nothing to cancel
		t.Fatal(err)
	}
}

// The progress is that of every test in progress together, and is gone when
// the last one ends.
func TestDelayProgress(t *testing.T) {
	t.Parallel()
	h, names := delayNodes(t, 4)
	answer := make(chan struct{})
	h.ctrl.hook(func(f *fakeCtrl) {
		f.delayCtxFn = func(ctx context.Context, name string) (int, error) {
			select {
			case <-answer:
				return 60, nil
			case <-ctx.Done():
				return 0, ctx.Err()
			}
		}
	})
	want := func(done, total int) {
		t.Helper()
		if !waitFor(func() bool { px := h.s.Proxies(); return px.TestDone == done && px.TestTotal == total }) {
			px := h.s.Proxies()
			t.Fatalf("progress = %d/%d, want %d/%d", px.TestDone, px.TestTotal, done, total)
		}
	}
	want(0, 0)
	all := run(func() error { return h.s.TestGroupDelay("测速") })
	want(0, 4)
	answer <- struct{}{}
	want(1, 4)
	one := run(func() error { return h.s.TestProxyDelay(names[0]) })
	want(1, 5)
	for i := 2; i <= 4; i++ {
		answer <- struct{}{}
		want(i, 5)
	}
	answer <- struct{}{}
	returnsNil(t, all)
	returnsNil(t, one)
	want(0, 0)
}

// A cancel at any moment leaves no node marked as being tested.
func TestCancelDelayTestsAnyTime(t *testing.T) {
	t.Parallel()
	h, names := delayNodes(t, 20)
	h.ctrl.hook(func(f *fakeCtrl) {
		f.delayCtxFn = func(context.Context, string) (int, error) { return 60, nil }
	})
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
					_ = h.s.CancelDelayTests()
				}
			}
		}()
	}
	for range 100 {
		if err := h.s.TestAllDelays(); err != nil && err != ErrDelayTestsCancelled {
			t.Fatal(err)
		}
		px := h.s.Proxies()
		for _, n := range names {
			if px.Proxies[n].Testing {
				close(stop)
				wg.Wait()
				t.Fatalf("%s stays marked, progress %d/%d", n, px.TestDone, px.TestTotal)
			}
		}
	}
	close(stop)
	wg.Wait()
}

// delayAnswers makes the core answer each request with what is sent to the
// returned channel (recorded, as the core does), or not at all.
func delayAnswers(h *harness) (asked <-chan struct{}, answer chan<- int) {
	in, out := make(chan struct{}, 8), make(chan int)
	h.ctrl.hook(func(f *fakeCtrl) {
		f.delayCtxFn = func(ctx context.Context, name string) (int, error) {
			in <- struct{}{}
			select {
			case d := <-out:
				record(h, name, d)
				return d, nil
			case <-ctx.Done():
				return 0, ctx.Err()
			}
		}
	})
	return in, out
}

func wantDelay(t *testing.T, h *harness, name string, want int) {
	t.Helper()
	h.s.refreshProxies()
	if p := h.s.Proxies().Proxies[name]; p.Delay != want || p.Testing {
		t.Fatalf("%s = %+v, want %d", name, p, want)
	}
}

// Two tests wait for the same node; one has its result when both are
// cancelled. That result stays, and the other's late timeout does not count.
func TestCancelOverlappingDelayTests(t *testing.T) {
	t.Parallel()
	h, names := delayNodes(t, 1)
	asked, answer := delayAnswers(h)
	all := run(h.s.TestAllDelays)
	<-asked
	group := run(func() error { return h.s.TestGroupDelay("测速") })
	<-asked
	answer <- 60
	if !waitFor(func() bool { return h.s.Proxies().TestDone == 1 }) {
		t.Fatal("no result")
	}
	if err := h.s.CancelDelayTests(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-all: // nil if the result was its own, and else the group's
		if err != nil {
			returnsNil(t, group)
			if err != ErrDelayTestsCancelled {
				t.Fatal(err)
			}
		} else {
			returnsCancelled(t, group)
		}
	case <-time.After(time.Second):
		t.Fatal("still not back a second after the cancel")
	}
	wantDelay(t, h, names[0], 60)
	record(h, names[0], 0)
	wantDelay(t, h, names[0], 60)
}

// The timeout of a cancelled test does not replace the result of the next
// one, however late it comes; a timeout of the next one counts.
func TestDelayAgainAfterCancel(t *testing.T) {
	t.Parallel()
	h, names := delayNodes(t, 1)
	asked, answer := delayAnswers(h)
	test := func() <-chan error {
		ch := run(h.s.TestAllDelays)
		<-asked
		return ch
	}
	cancelled := func() {
		t.Helper()
		ch := test()
		if err := h.s.CancelDelayTests(); err != nil {
			t.Fatal(err)
		}
		returnsCancelled(t, ch)
	}
	cancelled()
	again := test()
	answer <- 60
	returnsNil(t, again)
	wantDelay(t, h, names[0], 60)
	record(h, names[0], 0) // the first test's
	wantDelay(t, h, names[0], 60)

	cancelled() // both cancelled tests may still report
	record(h, names[0], 0)
	record(h, names[0], 0)
	wantDelay(t, h, names[0], 60)

	again = test()
	answer <- 0
	returnsNil(t, again)
	wantDelay(t, h, names[0], -1)
}
