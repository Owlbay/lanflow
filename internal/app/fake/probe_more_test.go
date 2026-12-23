package fake

import (
	"testing"
	"testing/synctest"
	"time"

	"lanflow/internal/ipquality"
	"lanflow/internal/model"
)

func TestShowReach(t *testing.T) {
	f := NewInstant()
	statuses := func(state ReachSample) map[string]int {
		f.ShowReach(node, state)
		out := map[string]int{}
		for _, r := range f.Probe().Reach[node].Results {
			out[r.Status]++
		}
		return out
	}
	if got := statuses(ReachInProgress); got[model.UnlockPending] != 4 || got[model.UnlockReachable] != 4 || !f.Probe().Reach[node].Running {
		t.Errorf("in progress: %v", got)
	}
	if got := statuses(ReachOK); got[model.UnlockReachable] != 8 {
		t.Errorf("ok: %v", got)
	}
	if got := statuses(ReachMixed); got[model.UnlockReachable] != 1 || got[model.UnlockNo] != 2 || got[model.UnlockUnknown] != 2 || got[model.UnlockLimited] != 1 || got[model.UnlockChallenge] != 1 || got[model.UnlockError] != 1 {
		t.Errorf("mixed: %v", got)
	}
	if got := statuses(ReachNoExit); got[model.UnlockError] != 8 {
		t.Errorf("no exit: %v", got)
	}
	if got := statuses(ReachNotRun); len(got) != 0 {
		t.Errorf("not run: %v", got)
	}

	// A run has them only when they are on.
	f.set.Probe.MoreServices = false
	if err := f.ProbeAll(node, ""); err != nil {
		t.Fatal(err)
	}
	if p := f.Probe(); len(p.Reach) != 0 {
		t.Errorf("off: %+v", p.Reach)
	}
	f.set.Probe.MoreServices = true
	if err := f.ProbeAll(node, ""); err != nil {
		t.Fatal(err)
	}
	if rep := f.Probe().Reach[node]; rep.Done != 8 || rep.Running {
		t.Errorf("on: %+v", rep)
	}
}

func TestShowStability(t *testing.T) {
	f := NewInstant()
	for state, want := range map[StabilityState]ipquality.Stability{
		StabilityInProgress: {Valid: 2, DistinctIPv4: 1},
		StabilitySteady:     {Valid: 3, DistinctIPv4: 1},
		StabilityChanged:    {Valid: 3, DistinctIPv4: 2, Changes: 1},
		StabilityOneFailed:  {Valid: 2, DistinctIPv4: 1},
		StabilityFamilies:   {Valid: 3, DistinctIPv4: 1, DistinctIPv6: 1},
		StabilityFailed:     {},
		StabilityStopped:    {Valid: 1, DistinctIPv4: 1},
	} {
		f.ShowStability(node, state)
		p := f.Probe()
		rep := p.Stability[node]
		got := ipquality.SumStability(rep.Samples)
		got.MinMillis, got.MaxMillis = 0, 0
		if got != want {
			t.Errorf("%d: %+v, want %+v", state, got, want)
		}
		if running := state == StabilityInProgress; rep.Running != running || p.Run.Running != running || (rep.Error != "") != (state >= StabilityFailed) {
			t.Errorf("%d: %+v %+v", state, p.Run, rep)
		}
	}
	f.ShowStability(node, StabilityInProgress)
	if err := f.StopProbe(); err != nil {
		t.Fatal(err)
	}
	if p := f.Probe(); p.Run.Running || p.Stability[node].Running || p.Stability[node].Error == "" {
		t.Errorf("stopped: %+v", p)
	}
	f.ShowStability(node, StabilityNotRun)
	if p := f.Probe(); len(p.Stability) != 0 {
		t.Errorf("not run: %+v", p.Stability)
	}
}

func TestProbeStability(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := NewInstant()
		f.Delay = time.Second
		if err := f.ProbeStability(node); err != nil {
			t.Fatal(err)
		}
		if err := f.ProbeAll(node, ""); err == nil {
			t.Error("ProbeAll beside it")
		}
		time.Sleep(1500 * time.Millisecond)
		if p := f.Probe(); len(p.Stability[node].Samples) != 1 || !p.Run.Running {
			t.Errorf("after a round: %+v", p)
		}
		time.Sleep(time.Minute)
		if p := f.Probe(); len(p.Stability[node].Samples) != 3 || p.Run.Running || p.Stability[node].Running {
			t.Errorf("at the end: %+v", p)
		}
	})
}

func TestShowHistory(t *testing.T) {
	f := NewInstant()
	f.set.Probe.History = false
	type sum struct{ samples, valid, ip4, ip6, ipChanges, asnChanges, kindChanges, networks, compared, unknown int }
	for _, c := range []struct {
		target string
		state  HistorySample
		want   sum
	}{
		{node, HistoryEmpty, sum{}},
		{node, HistorySteady, sum{samples: 37, valid: 36, ip4: 1, compared: 35}},
		{node, HistoryChanged, sum{samples: 24, valid: 24, ip4: 3, ipChanges: 2, asnChanges: 1, kindChanges: 1, compared: 23}},
		{model.ProbeDirect, HistoryTwoNetworks, sum{samples: 12, valid: 12, ip4: 2, networks: 2, compared: 10}},
		{model.ProbeDirect, HistoryApart, sum{samples: 2, valid: 2, ip4: 2, networks: 2}},
		{model.ProbeDirect, HistoryApartFamilies, sum{samples: 3, valid: 3, ip4: 2, ip6: 1, networks: 2}},
		{model.ProbeDirect, HistoryApartUnknown, sum{samples: 3, valid: 3, ip4: 1, ip6: 1, networks: 2, unknown: 1}},
		{model.ProbeDirect, HistoryUnknownNetwork, sum{samples: 4, valid: 4, ip4: 3, networks: 2, unknown: 3}},
		{node, HistoryFamilies, sum{samples: 16, valid: 16, ip4: 1, ip6: 1, compared: 14}},
	} {
		f.ShowHistory(c.target, c.state)
		h := f.ProbeHistory(c.target)
		if got := (sum{h.Samples, h.Valid, h.DistinctIPv4, h.DistinctIPv6, h.IPChanges, h.ASNChanges, h.KindChanges, h.Networks, h.Compared, h.UnknownNetwork}); got != c.want {
			t.Errorf("%d: %+v, want %+v", c.state, got, c.want)
		}
		if len(h.Recent) != min(c.want.samples, 20) || h.First.IsZero() != (c.want.samples == 0) || h.Enabled {
			t.Errorf("%d: %+v", c.state, h)
		}
	}
	if err := f.ClearProbeHistory(); err != nil {
		t.Fatal(err)
	}
	// Off, a check is not recorded; on, it is.
	for i, on := range []bool{false, true} {
		f.set.Probe.History = on
		if err := f.ProbeAll(node, ""); err != nil {
			t.Fatal(err)
		}
		if h := f.ProbeHistory(node); h.Samples != i || h.Enabled != on {
			t.Errorf("on %v: %+v", on, h)
		}
	}
}
