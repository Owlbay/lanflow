package fake

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"lanflow/internal/model"
)

const node = "东京 03"

func statusOf(rep model.IPReport, source string) string {
	for _, f := range rep.Sources {
		if f.Source == source {
			return f.Status
		}
	}
	return ""
}

// The five states the page is looked at in hold what each has to show.
func TestShowProbe(t *testing.T) {
	f := NewInstant()
	if p := f.Probe(); len(p.IP) != 0 || len(p.Unlock) != 0 || p.Run.Running {
		t.Fatalf("a new fake has results: %+v", p)
	}

	f.ShowProbe(node, ProbeInProgress)
	p := f.Probe()
	rep, unlock := p.IP[node], p.Unlock[node]
	if p.Run != (model.ProbeRun{Target: node, Running: true}) || !rep.Running || !unlock.Running || !f.LeakCheck().Checking {
		t.Errorf("in progress: %+v", p)
	}
	if len(rep.Addresses) != 1 || statusOf(rep, model.SourceIPQuery) != model.SourcePending || unlock.Done == 0 || unlock.Done == len(unlock.Results) {
		t.Errorf("in progress: %+v\n%+v", rep, unlock)
	}

	f.ShowProbe(node, ProbeOneAddress)
	p = f.Probe()
	rep, unlock = p.IP[node], p.Unlock[node]
	if p.Run.Running || rep.Running || len(rep.Addresses) != 1 || unlock.Done != len(unlock.Results) || len(f.LeakCheck().Items) != 5 {
		t.Fatalf("one address: %+v", p)
	}
	a := rep.Addresses[0]
	if a.Registry == nil || len(a.Registry.Origins) != 2 || len(a.Registry.PTR) == 0 || rep.Sources[0].Timing == nil || rep.Valid == 0 || rep.Valid > rep.Planned || len(rep.SameExit) == 0 || rep.DirectSame == nil {
		t.Errorf("one address: %+v", rep)
	}

	f.ShowProbe(node, ProbeTwoAddresses)
	rep = f.Probe().IP[node]
	if len(rep.Addresses) != 2 {
		t.Fatalf("two addresses: %+v", rep.Addresses)
	}
	a, b := rep.Addresses[0], rep.Addresses[1]
	if len(a.Lists) != 2 || slices.Contains(b.ListsChecked, "tor") || len(b.ListsChecked) == 0 || b.Registry == nil || !slices.Contains(b.SeenBy, model.SourceIPPure) || slices.Contains(a.SeenBy, model.SourceIPPure) {
		t.Errorf("two addresses: %+v", rep.Addresses)
	}

	f.ShowProbe(node, ProbeSourcesFailed)
	p = f.Probe()
	rep = p.IP[node]
	if rep.Error == "" || len(rep.Addresses) != 0 || rep.LastKnown == nil || rep.LastKnown.Region != model.RegionUnknown || rep.LastKnownAt.IsZero() {
		t.Errorf("failed: %+v", rep)
	}
	for _, s := range rep.Sources {
		if (s.Status == model.SourceLimited || s.Status == model.SourcePaused) == s.RetryAt.IsZero() {
			t.Errorf("failed: %+v", s)
		}
	}
	for _, r := range p.Unlock[node].Results {
		if r.Status != model.UnlockError {
			t.Errorf("failed: %+v", r)
		}
	}

	f.ShowProbe(node, ProbeNotRun)
	if p := f.Probe(); len(p.IP) != 0 || len(p.Unlock) != 0 || p.Run.Running || len(f.LeakCheck().Items) != 0 {
		t.Errorf("not run: %+v", p)
	}
}

// Whatever the state, the reports are of one run and each verdict that was
// reached has what it rests on.
func TestProbeEvidence(t *testing.T) {
	f := NewInstant()
	f.set.Probe.MoreServices = true
	last := uint64(0)
	for state := ProbeInProgress; state <= ProbeWebExit; state++ {
		f.ShowProbe(node, state)
		p := f.Probe()
		ip, unlock, reach := p.IP[node], p.Unlock[node], p.Reach[node]
		if ip.Round <= last || unlock.Round != ip.Round || reach.Round != ip.Round {
			t.Errorf("%d: rounds %d, %d, %d after %d", state, ip.Round, unlock.Round, reach.Round, last)
		}
		last = ip.Round
		apart := 0
		for _, r := range slices.Concat(unlock.Results, reach.Results) {
			if (len(r.Evidence) == 0) != (r.Status == model.UnlockPending) {
				t.Errorf("%d: %+v", state, r)
			}
			for _, e := range r.Evidence {
				if (e.HTTP == 0) != (e.Status == model.UnlockError) || e.Host == "" || e.IP != "" && e.Kind != model.EvidenceExit {
					t.Errorf("%d: %s: %+v", state, r.Service, e)
				}
				if len(r.Evidence) == 1 && (e.Status != r.Status || e.Note != r.Note) {
					t.Errorf("%d: %s is %s, its request %s", state, r.Service, r.Status, e.Status)
				}
				if e.IP != "" && e.IP != ip.Addresses[0].IP {
					apart++
					if e.Country == ip.Addresses[0].Place.Country {
						t.Errorf("%d: both exits are in %s", state, e.Country)
					}
				}
			}
		}
		if (apart > 0) != (state == ProbeWebExit) {
			t.Errorf("%d: %d websites see another exit", state, apart)
		}
	}
	if err := f.ProbeUnlock(node); err != nil {
		t.Fatal(err)
	}
	if p := f.Probe(); p.Unlock[node].Round <= p.IP[node].Round || len(p.Unlock[node].Results[0].Evidence) != 4 {
		t.Errorf("alone: %+v", p.Unlock[node])
	}
	if err := f.ProbeAll(node, ""); err != nil {
		t.Fatal(err)
	}
	if p := f.Probe(); p.IP[node].Round != p.Unlock[node].Round || p.IP[node].Round != p.Reach[node].Round {
		t.Errorf("all: %+v", p)
	}
}

// A run goes through its stages, can be stopped, and leaves out the sources
// that are turned off.
func TestProbeAll(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := NewInstant()
		f.Delay = time.Second
		if err := f.ProbeAll(node, ""); err != nil {
			t.Fatal(err)
		}
		if p := f.Probe(); !p.Run.Running || len(p.IP[node].Addresses) != 0 || !p.IP[node].Running {
			t.Fatalf("just started: %+v", p)
		}
		if err := f.ProbeAll("香港 01", ""); err == nil {
			t.Error("a second run")
		}
		time.Sleep(1500 * time.Millisecond)
		if err := f.StopProbe(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Minute)
		p := f.Probe()
		if p.Run.Running || len(p.IP[node].Addresses) != 1 || p.Unlock[node].Running || p.Unlock[node].Results[0].Status != model.UnlockError {
			t.Errorf("stopped: %+v", p)
		}
	})
	f := NewInstant()
	f.set.Probe = model.ProbeSettings{IPPure: true}
	if err := f.ProbeAll(node, ""); err != nil {
		t.Fatal(err)
	}
	p := f.Probe()
	rep := p.IP[node]
	if p.Run.Running || statusOf(rep, model.SourceIPQuery) != model.SourceOff || statusOf(rep, model.SourceRegistry) != model.SourceOff || rep.Addresses[0].Registry != nil || p.Unlock[node].Done == 0 {
		t.Errorf("sources off: %+v", rep)
	}
}

// Only lists that are turned on have contents, can be updated and take part
// in a result.
func TestProbeLists(t *testing.T) {
	f := NewInstant()
	f.set.Probe = model.ProbeSettings{IPQuery: true, IPPure: true, Registry: true, DualStack: true}
	if err := f.UpdateProbeLists(nil); err == nil {
		t.Error("updated with every list off")
	}
	set := f.Settings()
	set.Probe.SpamhausDROP = true
	if err := f.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	for _, l := range f.ProbeLists() {
		if on := l.ID == "drop"; l.Enabled != on || (l.Entries > 0) != on || (l.Copyright != "") != on || l.UpdatedAt.IsZero() == on {
			t.Errorf("%+v", l)
		}
	}
	f.ShowProbe(node, ProbeOneAddress)
	if a := f.Probe().IP[node].Addresses[0]; !slices.Equal(a.ListsChecked, []string{"drop"}) || len(a.Lists) != 0 {
		t.Errorf("address = %+v", a)
	}

	f.Delay = time.Second
	synctest.Test(t, func(t *testing.T) {
		if err := f.UpdateProbeLists(nil); err != nil {
			t.Fatal(err)
		}
		if l := f.ProbeLists()[5]; l.ID != "drop" || !l.Updating {
			t.Errorf("during the update: %+v", l)
		}
		time.Sleep(2 * time.Second)
		if l := f.ProbeLists()[5]; l.Updating {
			t.Errorf("after the update: %+v", l)
		}
	})
}
