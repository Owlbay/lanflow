package app

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"lanflow/internal/ipquality"
	"lanflow/internal/model"
)

// reachHosts are the hosts 更多服务 asks.
func reachHosts() []string {
	var out []string
	for _, ck := range reachChecks {
		for _, r := range ck.Reqs {
			req, _ := http.NewRequest(http.MethodGet, r.URL, nil)
			out = append(out, req.URL.Host)
		}
	}
	return out
}

// roundSites makes the rounds of a ProbeStability see ips in turn, "" = the
// round fails.
func roundSites(ips ...string) *sites {
	st := newSites()
	var n atomic.Int32
	st.answer = func(r *http.Request) string {
		if r.URL.Host != hostCF && r.URL.Host != hostIpify {
			return ""
		}
		i := int(n.Load())
		if r.URL.Host == hostCF {
			i = int(n.Add(1))
		}
		if ip := ips[(i-1)%len(ips)]; ip != "" {
			return "ip=" + ip + "\nloc=JP\ncolo=NRT\n"
		}
		return "<html>"
	}
	return st
}

func probeStability(t *testing.T, h *harness, target string) model.StabilityReport {
	t.Helper()
	if err := h.s.ProbeStability(target); err != nil {
		t.Fatal(err)
	}
	p := waitRuns(t, h)
	rep := p.Stability[target]
	if p.Run.Running || rep.Running || rep.CheckedAt.IsZero() || rep.Target != target {
		t.Fatalf("not closed: %+v %+v", p.Run, rep)
	}
	return rep
}

func probeGroupSelections(h *harness) int {
	h.ctrl.mu.Lock()
	defer h.ctrl.mu.Unlock()
	n := 0
	for _, sel := range h.ctrl.selected {
		if sel[0] == probeGroup {
			n++
		}
	}
	return n
}

func TestProbeStability(t *testing.T) {
	t.Run("a failed round is no change", func(t *testing.T) {
		st := roundSites(ipA, "", ipA)
		h := probeHarness(t, st)
		h.s.probeRoundGap = time.Millisecond
		clients := 0
		via := h.s.d.httpVia
		h.s.d.httpVia = func(port int, d time.Duration) *http.Client {
			if port == 40000 {
				clients++ // one goroutine, the run's
			}
			return via(port, d)
		}
		if err := h.s.ProbeStability(node); err == nil {
			t.Fatal("must need the running core")
		}
		startCore(t, h)
		before := probeGroupSelections(h)
		rep := probeStability(t, h, node)
		if rep.Error != "" || len(rep.Samples) != 3 {
			t.Fatalf("report = %+v", rep)
		}
		for i, sm := range rep.Samples {
			if ok := i != 1; sm.OK != ok || sm.At.IsZero() || (len(sm.IPs) == 1 && sm.IPs[0] == ipA) != ok || (sm.Millis > 0) != ok {
				t.Errorf("round %d = %+v", i+1, sm)
			}
		}
		if got := ipquality.SumStability(rep.Samples); got.Valid != 2 || got.DistinctIPv4 != 1 || got.Changes != 0 {
			t.Errorf("sum = %+v", got)
		}
		if n := probeGroupSelections(h) - before; n != 3 || clients != 3 {
			t.Errorf("the node was selected %d times and %d clients made, want one of each per round", n, clients)
		}
		// Cloudflare each round, ipify when it failed, and nobody else.
		if got := st.asked(false); !slices.Equal(got, []string{hostCF, hostCF, hostIpify, hostCF}) {
			t.Errorf("asked %q", got)
		}
		if p := h.s.Probe(); len(p.IP) != 0 || len(p.Unlock) != 0 || len(p.Reach) != 0 {
			t.Errorf("other reports: %+v", p)
		}
	})

	t.Run("a change, and ipify in its place", func(t *testing.T) {
		st := roundSites(ipA, ipB, ipB)
		st.ok[hostIpify] = func(string) string { return `{"ip":"` + ipB + `"}` }
		h := probeHarness(t, st)
		h.s.probeRoundGap = time.Millisecond
		startCore(t, h)
		rep := probeStability(t, h, node)
		if got := ipquality.SumStability(rep.Samples); got.Valid != 3 || got.DistinctIPv4 != 2 || got.Changes != 1 {
			t.Errorf("sum = %+v of %+v", got, rep.Samples)
		}
		st.set(func(st *sites) { st.fail[hostCF], st.answer = timeoutErr{}, nil })
		rep = probeStability(t, h, node)
		if got := ipquality.SumStability(rep.Samples); got.Valid != 3 || got.DistinctIPv4 != 1 || rep.Samples[0].IPs[0] != ipB {
			t.Errorf("through ipify: %+v of %+v", got, rep.Samples)
		}
		st.set(func(st *sites) { st.fail[hostIpify] = timeoutErr{} })
		rep = probeStability(t, h, node)
		if rep.Error == "" || len(rep.Samples) != 3 || rep.Samples[0].OK {
			t.Errorf("no answer: %+v", rep)
		}
	})

	t.Run("the group is free between the rounds", func(t *testing.T) {
		st := newSites()
		h := probeHarness(t, st)
		h.s.probeRoundGap = time.Hour
		startCore(t, h)
		if err := h.s.ProbeStability(node); err != nil {
			t.Fatal(err)
		}
		waitProbe(t, h.s, func(p model.ProbeState) bool { return len(p.Stability[node].Samples) == 1 })
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if !h.s.lockProbeExit(ctx) {
			t.Fatal("probeExitMu is held while waiting for the next round")
		}
		h.s.probeExitMu.Unlock()
		if r := h.s.Probe().Run; !r.Running || r.Target != node {
			t.Fatalf("run = %+v", r)
		}
		if err := h.s.ProbeAll("香港 01", ""); !errors.Is(err, errProbeRunning) {
			t.Errorf("ProbeAll beside it: %v", err)
		}
		if err := h.s.ProbeStability("香港 01"); !errors.Is(err, errProbeRunning) {
			t.Errorf("a second one: %v", err)
		}
		if err := h.s.ProbeUnlock(node); err != nil { // a single part may go in between
			t.Errorf("ProbeUnlock: %v", err)
		}
		waitProbe(t, h.s, func(p model.ProbeState) bool { return p.Unlock[node].Done == len(unlockChecks) })

		if err := h.s.StopProbe(); err != nil {
			t.Fatal(err)
		}
		p := h.s.Probe() // at once, without waiting
		if rep := p.Stability[node]; p.Run.Running || rep.Running || rep.Error == "" || len(rep.Samples) != 1 || rep.CheckedAt.IsZero() {
			t.Errorf("stopped: %+v", rep)
		}
		waitRuns(t, h)
		if err := h.s.ProbeAll(node, ""); err != nil {
			t.Errorf("a new run: %v", err)
		}
		if err := h.s.ProbeStability(node); !errors.Is(err, errProbeRunning) {
			t.Errorf("beside ProbeAll: %v", err)
		}
		waitRuns(t, h)
	})

	t.Run("a late answer is dropped", func(t *testing.T) {
		st := newSites()
		h := probeHarness(t, st)
		startCore(t, h)
		started, release := holdSites(st, true)
		defer release()
		if err := h.s.ProbeStability(node); err != nil {
			t.Fatal(err)
		}
		<-started
		_ = h.s.StopProbe()
		release()
		if rep := waitRuns(t, h).Stability[node]; len(rep.Samples) != 0 || rep.Error == "" {
			t.Errorf("report = %+v", rep)
		}
	})

	t.Run("no path", func(t *testing.T) {
		st := newSites()
		h := probeHarness(t, st)
		h.s.probeRoundGap = time.Millisecond
		h.s.d.directProbe = func(context.Context, time.Duration) (*http.Client, error) { return nil, errors.New("no interface") }
		rep := probeStability(t, h, model.ProbeDirect)
		if rep.Error != "no interface" || len(rep.Samples) != 3 || len(st.asked(false)) != 0 {
			t.Errorf("report = %+v", rep)
		}
	})
}

// What ends ProbeAll ends the rounds too, also while it waits for the next.
func TestProbeStabilityEndsOnChange(t *testing.T) {
	for name, do := range map[string]func(s *Service){
		"stop core": func(s *Service) { _ = s.StopCore() },
		"network":   nil, // below: it needs the harness
		"mode":      func(s *Service) { _ = s.SetMode(model.ModeGlobal) },
		"wake":      func(s *Service) { s.Resumed(); s.runPendingRecheck() },
		"close all": func(s *Service) { _ = s.CloseAllConnections() },
		"reload": func(s *Service) {
			s.opMu.Lock()
			defer s.opMu.Unlock()
			_ = s.reloadLocked()
		},
	} {
		t.Run(name, func(t *testing.T) {
			st := newSites()
			n := newNetHarness(t)
			d := probeHarness(t, st).s.d
			n.s.d.httpVia = d.httpVia
			n.s.probeRoundGap = time.Hour
			startCore(t, n.harness)
			n.s.takeNetBaseline()
			if err := n.s.ProbeStability(node); err != nil {
				t.Fatal(err)
			}
			waitProbe(t, n.s, func(p model.ProbeState) bool { return len(p.Stability[node].Samples) == 1 })
			if do != nil {
				do(n.s)
			} else {
				n.set(func(n *netHarness) { n.info.Gateway, n.ifaces = "10.0.0.1", map[string]string{"en0": "10.0.0.7/24"} })
				n.s.NetworkChanged()
				n.s.runPendingRecheck()
			}
			if p := n.s.Probe(); p.Run.Running || p.Stability[node].Running {
				t.Fatalf("still running: %+v", p)
			}
			waitRuns(t, n.harness)
		})
	}
}

// On iOS the VPN can come up during a round: that one has no address then.
func TestProbeStabilityLostOnPhone(t *testing.T) {
	saved := onPhone
	t.Cleanup(func() { onPhone = saved })
	onPhone = func() bool { return true }
	st := newSites()
	h := probeHarness(t, st)
	h.s.probeRoundGap = time.Millisecond
	setProbe(t, h, model.ProbeSettings{History: true})
	var mu sync.Mutex
	calls := 0
	h.s.d.directProbe = func(context.Context, time.Duration) (*http.Client, error) {
		mu.Lock()
		defer mu.Unlock()
		if calls++; calls == 4 { // after the second round
			return nil, errTunnelDirect
		}
		return st.client(), nil
	}
	rep := probeStability(t, h, model.ProbeDirect)
	if len(rep.Samples) != 3 || !rep.Samples[0].OK || rep.Samples[1].OK || len(rep.Samples[1].IPs) != 0 || !rep.Samples[2].OK {
		t.Errorf("report = %+v", rep)
	}
	if hist := h.s.ProbeHistory(model.ProbeDirect); hist.Samples != 2 || hist.Valid != 2 {
		t.Errorf("a round that was taken back is recorded: %+v", hist)
	}
}

// ---- 更多服务 ----

func TestProbeReach(t *testing.T) {
	st := newSites()
	st.ok["github.com"] = func(string) string { return "x" }
	st.answer = func(r *http.Request) string {
		switch r.URL.Host {
		case "captive.apple.com":
			return "<HTML><HEAD><TITLE>Success</TITLE></HEAD><BODY>Success</BODY></HTML>"
		case "api.githubcopilot.com":
			return "OK"
		}
		return ""
	}
	h := probeHarness(t, st)
	startCore(t, h)

	// Turned off: no run but ProbeReach itself goes there.
	probeAll(t, h, node)
	if p := h.s.Probe(); len(p.Reach) != 0 {
		t.Errorf("turned off: %+v", p.Reach)
	}
	if got := st.asked(true, reachHosts()...); len(got) != 0 {
		t.Errorf("asked although turned off: %q", got)
	}

	if err := h.s.ProbeReach(node); err != nil {
		t.Fatal(err)
	}
	p := waitRuns(t, h)
	want := func(rep model.UnlockReport) {
		t.Helper()
		if rep.Running || rep.Error != "" || rep.Done != len(reachChecks) || len(rep.Results) != len(reachChecks) || rep.CheckedAt.IsZero() {
			t.Fatalf("report = %+v", rep)
		}
		for i, res := range rep.Results {
			status := model.UnlockUnknown // 403
			if res.Service == "Apple 联网检查" || res.Service == "GitHub Copilot" {
				status = model.UnlockReachable
			}
			if res.Service != reachChecks[i].Name || res.Status != status {
				t.Errorf("%+v, want %s", res, status)
			}
		}
	}
	want(p.Reach[node])
	if got := st.asked(true, addressHosts...); len(got) != 0 {
		t.Errorf("ProbeReach asks for the address: %q", got)
	}

	set := h.s.Settings().Probe
	set.MoreServices = true
	setProbe(t, h, set)
	_, unlock := probeAll(t, h, node)
	want(h.s.Probe().Reach[node])
	if len(unlock.Results) != len(unlockChecks) || unlock.Done != len(unlockChecks) {
		t.Errorf("mixed with the unlock table: %+v", unlock)
	}

	// Without an address they are not asked.
	st.set(func(st *sites) {
		for _, host := range addressHosts {
			st.fail[host] = timeoutErr{}
		}
		st.seen = nil
	})
	probeAll(t, h, node)
	rep := h.s.Probe().Reach[node]
	if rep.Running || rep.Results[0].Status != model.UnlockError || rep.Results[0].Note != "出口不可用" || len(st.asked(false, reachHosts()...)) != 0 {
		t.Errorf("without an exit: %+v", rep)
	}
}

func TestProbeReachStop(t *testing.T) {
	st := newSites()
	reached := make(chan struct{})
	var once sync.Once
	hosts := reachHosts()
	st.hold = func(r *http.Request) {
		if slices.Contains(hosts, r.URL.Host) {
			once.Do(func() { close(reached) })
			<-r.Context().Done()
		}
	}
	h := probeHarness(t, st)
	startCore(t, h)
	set := h.s.Settings().Probe
	set.MoreServices = true
	setProbe(t, h, set)
	if err := h.s.ProbeAll(node, ""); err != nil {
		t.Fatal(err)
	}
	<-reached
	if err := h.s.ProbeReach(node); !errors.Is(err, errProbeBusy) {
		t.Errorf("the same table again: %v", err)
	}
	_ = h.s.StopProbe()
	rep := h.s.Probe().Reach[node]
	if rep.Running || rep.CheckedAt.IsZero() || len(rep.Results) != len(reachChecks) {
		t.Fatalf("report = %+v", rep)
	}
	for _, res := range rep.Results {
		if res.Status != model.UnlockError || !strings.Contains(res.Note, "已停止") {
			t.Errorf("%+v", res)
		}
	}
	waitRuns(t, h)

	// The path is gone: the table says why.
	h.s.d.directProbe = func(context.Context, time.Duration) (*http.Client, error) { return nil, errors.New("no interface") }
	if err := h.s.ProbeReach(model.ProbeDirect); err != nil {
		t.Fatal(err)
	}
	if rep := waitRuns(t, h).Reach[model.ProbeDirect]; rep.Error != "no interface" || rep.Running || rep.Results[0].Status != model.UnlockError {
		t.Errorf("no path: %+v", rep)
	}
}

// ProbeAll covers 更多服务 when they are turned on, so it waits for a
// ProbeReach of the same exit; turned off, the two have nothing in common.
func TestProbeReachBusy(t *testing.T) {
	st := newSites()
	reached := make(chan struct{})
	release := make(chan struct{})
	var once, free sync.Once
	defer free.Do(func() { close(release) })
	hosts := reachHosts()
	st.hold = func(r *http.Request) {
		if slices.Contains(hosts, r.URL.Host) {
			once.Do(func() { close(reached) })
			<-release
		}
	}
	h := probeHarness(t, st)
	startCore(t, h)
	set := h.s.Settings().Probe
	set.MoreServices = true
	setProbe(t, h, set)
	if err := h.s.ProbeReach(node); err != nil {
		t.Fatal(err)
	}
	<-reached
	if err := h.s.ProbeAll(node, ""); !errors.Is(err, errProbeBusy) {
		t.Errorf("ProbeAll with the same table: %v", err)
	}
	if p := h.s.Probe(); p.Run.Running || !p.Reach[node].Running {
		t.Errorf("after the refusal: %+v %+v", p.Run, p.Reach[node])
	}
	set.MoreServices = false
	setProbe(t, h, set)
	if err := h.s.ProbeAll(node, ""); err != nil {
		t.Errorf("ProbeAll without the table: %v", err)
	}
	free.Do(func() { close(release) })
	if rep := waitRuns(t, h).Reach[node]; rep.Running || rep.Done != len(reachChecks) || len(rep.Results) != len(reachChecks) {
		t.Errorf("report = %+v", rep)
	}
}
