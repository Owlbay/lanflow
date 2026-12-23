package app

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"lanflow/internal/ipquality"
	"lanflow/internal/model"
	"lanflow/internal/probehist"
	"lanflow/internal/syncfile"
)

func turnHistory(t *testing.T, h *harness, on bool) {
	t.Helper()
	p := h.s.Settings().Probe
	p.History = on
	setProbe(t, h, p)
}

func probeIP(t *testing.T, h *harness, target string, online bool) {
	t.Helper()
	if err := h.s.ProbeIP(target, online); err != nil {
		t.Fatal(err)
	}
	waitRuns(t, h)
}

func wantHistory(t *testing.T, h *harness, target string, samples, valid int) model.ProbeHistory {
	t.Helper()
	got := h.s.ProbeHistory(target)
	if got.Samples != samples || got.Valid != valid {
		t.Fatalf("history of %s: %d records, %d valid, want %d and %d: %+v", target, got.Samples, got.Valid, samples, valid, got)
	}
	return got
}

// With the history off a check leaves nothing on the disk, not even the key
// the history would need.
func TestProbeHistoryOff(t *testing.T) {
	h := probeHarness(t, newSites())
	h.s.probeRoundGap = time.Millisecond
	startCore(t, h)
	probeAll(t, h, node)
	probeIP(t, h, node, true)
	probeStability(t, h, node)
	h.s.pruneHistory()
	if got := wantHistory(t, h, node, 0, 0); got.Enabled {
		t.Error("on although turned off")
	}
	if err := h.s.ClearProbeHistory(); err != nil {
		t.Errorf("clearing nothing: %v", err)
	}
	h.s.Shutdown()
	_ = filepath.WalkDir(h.dir, func(path string, _ fs.DirEntry, err error) error {
		if name := filepath.Base(path); strings.Contains(name, "probe-history") || name == installKeyFile {
			t.Errorf("created %s", name)
		}
		return err
	})
}

// Each ProbeAll, each online ProbeIP and each round is one record; other
// checks are none.
func TestProbeHistoryRecords(t *testing.T) {
	st := newSites()
	h := probeHarness(t, st)
	h.s.probeRoundGap = time.Millisecond
	startCore(t, h)
	turnHistory(t, h, true)

	probeAll(t, h, node)
	got := wantHistory(t, h, node, 1, 1)
	r := got.Recent[0]
	if !got.Enabled || !r.OK || r.Addr != 1 || r.ASN != "AS20473" || r.Country != "JP" || r.Kind != model.IPKindDatacenter || r.IPPure == nil || *r.IPPure != 42 || r.IPQuery == nil || *r.IPQuery != 0 {
		t.Errorf("record = %+v", r)
	}
	probeIP(t, h, node, true)
	wantHistory(t, h, node, 2, 2)
	probeIP(t, h, node, false)
	if err := h.s.ProbeUnlock(node); err != nil {
		t.Fatal(err)
	}
	waitRuns(t, h)
	if err := h.s.ProbeReach(node); err != nil {
		t.Fatal(err)
	}
	waitRuns(t, h)
	wantHistory(t, h, node, 2, 2)

	probeStability(t, h, node)
	got = wantHistory(t, h, node, 5, 5)
	if r := got.Recent[0]; r.Kind != "" || r.IPPure != nil || r.ASN != "AS20473" || r.Addr != 1 {
		t.Errorf("a round = %+v", r)
	}
	if got.IPChanges != 0 || got.ASNChanges != 0 || got.KindChanges != 0 || got.DistinctIPv4 != 1 || got.Networks != 0 {
		t.Errorf("one address all along: %+v", got)
	}

	// IPPure sees another address: its score is not this one's.
	st.set(func(st *sites) {
		st.ok[hostIPPure] = func(string) string { return `{"ip":"` + ipB + `","fraudScore":9}` }
	})
	probeIP(t, h, node, true)
	if r := wantHistory(t, h, node, 6, 6).Recent[0]; r.IPPure != nil || r.IPQuery == nil {
		t.Errorf("score of another address: %+v", r)
	}

	// No address is a failed check. Without a path to ask through nothing was
	// checked.
	st.set(func(st *sites) {
		for _, host := range addressHosts {
			st.fail[host] = timeoutErr{}
		}
	})
	probeIP(t, h, node, true)
	h.ctrl.hook(func(f *fakeCtrl) {
		f.selectFn = func(context.Context, string) error { return context.DeadlineExceeded }
	})
	probeIP(t, h, node, true)
	probeStability(t, h, node)
	h.s.mu.Lock()
	port := h.s.state.probePort
	h.s.state.probePort = 0
	h.s.mu.Unlock()
	probeAll(t, h, node)
	probeStability(t, h, node)
	h.s.mu.Lock()
	h.s.state.probePort = port
	h.s.mu.Unlock()
	if got := wantHistory(t, h, node, 7, 6); got.IPChanges != 0 || got.Recent[0].OK {
		t.Errorf("failed checks: %+v", got)
	}
	wantHistory(t, h, "香港 01", 0, 0)

	path := filepath.Join(h.dir, historyFile)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{node, ipA, ipB, "Vultr", h.dir} {
		if strings.Contains(string(b), secret) {
			t.Errorf("the file has %q", secret)
		}
	}
	if fi, err := os.Stat(path); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, %v", fi.Mode(), err)
	}

	// Turned off: nothing is added, what is there stays, also over a restart.
	turnHistory(t, h, false)
	h.ctrl.hook(func(f *fakeCtrl) { f.selectFn = nil })
	probeAll(t, h, node)
	if got := wantHistory(t, h, node, 7, 6); got.Enabled {
		t.Error("still on")
	}
	h.s.Shutdown()
	s2, err := newServiceWith(h.s.opt, h.s.d)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s2.Shutdown)
	if got := s2.ProbeHistory(node); got.Samples != 7 || got.Enabled {
		t.Errorf("after a restart: %+v", got)
	}
}

// A check that is stopped, or began before the history was cleared, turned
// on or off, leaves no record.
func TestProbeHistoryDropsLate(t *testing.T) {
	for name, c := range map[string]struct {
		off bool // when the check begins
		do  func(t *testing.T, h *harness)
	}{
		"stopped":    {do: func(_ *testing.T, h *harness) { _ = h.s.StopProbe() }},
		"turned off": {do: func(t *testing.T, h *harness) { turnHistory(t, h, false) }},
		"turned on":  {off: true, do: func(t *testing.T, h *harness) { turnHistory(t, h, true) }},
		"cleared": {do: func(t *testing.T, h *harness) {
			if err := h.s.ClearProbeHistory(); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		for kind, start := range map[string]func(h *harness) error{
			"ProbeAll":       func(h *harness) error { return h.s.ProbeAll(node, "") },
			"ProbeStability": func(h *harness) error { return h.s.ProbeStability(node) },
		} {
			t.Run(name+" "+kind, func(t *testing.T) {
				st := newSites()
				h := probeHarness(t, st)
				h.s.probeRoundGap = time.Millisecond
				startCore(t, h)
				turnHistory(t, h, true)
				probeIP(t, h, node, true)
				wantHistory(t, h, node, 1, 1)
				turnHistory(t, h, !c.off)
				started, release := holdSites(st, true)
				defer release()
				if err := start(h); err != nil {
					t.Fatal(err)
				}
				<-started
				c.do(t, h)
				release()
				waitRuns(t, h)
				want := 1
				if name == "cleared" {
					want = 0
					if historyLeft(h.dir) {
						t.Error("the file is still there")
					}
				}
				wantHistory(t, h, node, want, want)
			})
		}
	}
}

// A run that ended between its result and the record is not recorded.
func TestProbeHistoryNotLive(t *testing.T) {
	h := newHarness(t, nil)
	turnHistory(t, h, true)
	addrs := []model.ExitAddress{{IP: ipA}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &probeRun{target: node, ip: true, online: true, ctx: ctx, cancel: cancel, history: h.s.beginHistory()}
	h.s.record(r, "", addrs, nil) // not among the runs
	wantHistory(t, h, node, 0, 0)
	h.s.mu.Lock()
	h.s.state.probe.runs = map[*probeRun]bool{r: true}
	h.s.mu.Unlock()
	h.s.record(r, "", addrs, nil)
	wantHistory(t, h, node, 1, 1)
	cancel()
	h.s.record(r, "", addrs, nil)
	wantHistory(t, h, node, 1, 1)
}

// A risk source that gives no answer leaves the type to weaker evidence. That
// is no change of the exit; another type from the same sources is.
func TestProbeHistoryKindSources(t *testing.T) {
	query := func(mobile string) func(string) string {
		return func(string) string {
			return `{"ip":"` + ipA + `","risk":{"is_mobile":` + mobile + `,"is_datacenter":false}}`
		}
	}
	pure := func(residential string) func(string) string {
		return func(string) string { return `{"ip":"` + ipA + `","isResidential":` + residential + `}` }
	}
	start := func(t *testing.T) (*sites, *harness) {
		st := newSites()
		st.ok[hostQuery], st.ok[hostIPPure] = query("true"), pure("true")
		h := probeHarness(t, st)
		h.loc.known = nil // no evidence on this machine
		startCore(t, h)
		turnHistory(t, h, true)
		probeIP(t, h, node, true)
		if r := wantHistory(t, h, node, 1, 1).Recent[0]; r.Kind != model.IPKindMobile {
			t.Fatalf("kind = %q", r.Kind)
		}
		return st, h
	}
	turn := func(t *testing.T, h *harness, source string, on bool) {
		p := h.s.Settings().Probe
		if source == hostQuery {
			p.IPQuery = on
		} else {
			p.IPPure = on
		}
		setProbe(t, h, p)
	}
	other := func(string) string { return `{"ip":"` + ipB + `","isResidential":true}` }

	for name, c := range map[string]struct {
		lose, restore func(t *testing.T, st *sites, h *harness)
		kind          string // while it is lost
	}{
		"IPQuery times out": {
			func(_ *testing.T, st *sites, _ *harness) {
				st.set(func(st *sites) { st.fail[hostQuery] = timeoutErr{} })
			},
			func(_ *testing.T, st *sites, _ *harness) { st.set(func(st *sites) { delete(st.fail, hostQuery) }) },
			model.IPKindResidential,
		},
		"IPQuery limited, then paused": {
			func(_ *testing.T, st *sites, _ *harness) { st.set(func(st *sites) { st.fail[hostQuery] = 429 }) },
			func(_ *testing.T, st *sites, _ *harness) { st.set(func(st *sites) { delete(st.fail, hostQuery) }) },
			model.IPKindResidential,
		},
		"IPQuery off and on": {
			func(t *testing.T, _ *sites, h *harness) { turn(t, h, hostQuery, false) },
			func(t *testing.T, _ *sites, h *harness) { turn(t, h, hostQuery, true) },
			model.IPKindResidential,
		},
		"IPQuery without the type": {
			func(_ *testing.T, st *sites, _ *harness) {
				st.set(func(st *sites) { st.ok[hostQuery] = func(string) string { return `{"ip":"` + ipA + `"}` } })
			},
			func(_ *testing.T, st *sites, _ *harness) {
				st.set(func(st *sites) { st.ok[hostQuery] = query("true") })
			},
			model.IPKindResidential,
		},
		"IPQuery half answers": {
			func(_ *testing.T, st *sites, _ *harness) {
				st.set(func(st *sites) { st.ok[hostQuery] = query("null") })
			},
			func(_ *testing.T, st *sites, _ *harness) {
				st.set(func(st *sites) { st.ok[hostQuery] = query("true") })
			},
			"",
		},
		"both elsewhere": {
			func(_ *testing.T, st *sites, _ *harness) {
				st.set(func(st *sites) { st.ok[hostQuery], st.ok[hostIPPure] = other, other })
			},
			func(_ *testing.T, st *sites, _ *harness) {
				st.set(func(st *sites) { st.ok[hostQuery], st.ok[hostIPPure] = query("true"), pure("true") })
			},
			"",
		},
	} {
		t.Run(name, func(t *testing.T) {
			st, h := start(t)
			c.lose(t, st, h)
			probeIP(t, h, node, true)
			if r := wantHistory(t, h, node, 2, 2).Recent[0]; r.Kind != c.kind {
				t.Errorf("kind = %q, want %q", r.Kind, c.kind)
			}
			c.restore(t, st, h)
			probeIP(t, h, node, true)
			if got := wantHistory(t, h, node, 3, 3); got.KindChanges != 0 || got.IPChanges != 0 {
				t.Errorf("nothing changed: %+v", got)
			}
		})
	}

	t.Run("a change", func(t *testing.T) {
		st, h := start(t)
		st.set(func(st *sites) { st.ok[hostQuery] = query("false") })
		probeIP(t, h, node, true)
		if got := wantHistory(t, h, node, 2, 2); got.KindChanges != 1 || got.Recent[0].Kind != model.IPKindResidential {
			t.Errorf("mobile to residential: %+v", got)
		}
	})
}

// So it is with the evidence on this machine: a network list that is turned
// on or has expired, and an address the ASN database learns to know, give
// another type although the exit and the answers about it are the same.
func TestProbeHistoryLocalEvidence(t *testing.T) {
	const home, dc, conflict = model.IPKindResidential, model.IPKindDatacenter, model.IPKindConflict
	pure := func(st *sites, residential string) {
		st.set(func(st *sites) {
			st.ok[hostIPPure] = func(string) string { return `{"ip":"` + ipA + `","isResidential":` + residential + `}` }
		})
	}
	start := func(t *testing.T) (*sites, *publishers, *harness, *atomic.Int64) {
		st, pub := newSites(), newPublishers()
		h, clock := listHarness(t, st, pub)
		unknownNetwork(st, h)
		st.set(func(st *sites) {
			st.ok[hostQuery] = func(string) string {
				return `{"ip":"` + ipA + `","risk":{"is_mobile":false,"is_datacenter":false}}`
			}
		})
		pure(st, "true")
		startCore(t, h)
		turnHistory(t, h, true)
		return st, pub, h, clock
	}
	// check records one more check, which must find kind.
	check := func(t *testing.T, h *harness, kind string, changes int) {
		t.Helper()
		probeIP(t, h, node, true)
		got := h.s.ProbeHistory(node)
		if got.Recent[0].Kind != kind {
			t.Fatalf("check %d: kind = %q, want %q", got.Samples, got.Recent[0].Kind, kind)
		}
		if got.KindChanges != changes || got.IPChanges != 0 || got.ASNChanges != 0 {
			t.Errorf("check %d: %d changes of the type, want %d: %+v", got.Samples, got.KindChanges, changes, got)
		}
	}

	t.Run("lists off, on, off", func(t *testing.T) {
		st, _, h, _ := start(t)
		check(t, h, home, 0)
		changeProbe(t, h, network)
		waitLists(t, h)
		check(t, h, conflict, 0) // the address is in the list of AWS
		changeProbe(t, h, func(set *model.ProbeSettings) { set.NetworkLists = false })
		check(t, h, home, 0)
		changeProbe(t, h, network)
		waitLists(t, h)
		check(t, h, conflict, 0)
		pure(st, "false")
		check(t, h, dc, 1)
		check(t, h, dc, 1)
	})
	t.Run("lists expired, then updated", func(t *testing.T) {
		st, pub, h, clock := start(t)
		changeProbe(t, h, network)
		waitLists(t, h)
		check(t, h, conflict, 0)
		pub.set(func() { pub.fail["via"], pub.fail["direct"] = timeoutErr{}, timeoutErr{} })
		clock.Store(int64(8 * 24 * time.Hour))
		check(t, h, home, 0)
		pub.set(func() { clear(pub.fail) })
		if err := h.s.UpdateProbeLists(nil); err != nil {
			t.Fatal(err)
		}
		waitLists(t, h)
		check(t, h, conflict, 0)
		pure(st, "false")
		check(t, h, dc, 1)
	})
	t.Run("ASN unknown, then known", func(t *testing.T) {
		st, _, h, _ := start(t)
		h.loc.mu.Lock()
		h.loc.known = nil
		h.loc.mu.Unlock()
		check(t, h, home, 0)
		h.loc.mu.Lock()
		h.loc.known = map[string]model.EndpointInfo{ipA: {ASN: "AS20473", ISP: "Vultr"}}
		h.loc.mu.Unlock()
		check(t, h, conflict, 0)
		pure(st, "false")
		check(t, h, dc, 1)
	})
}

// ipify knows IPv4 only: when it stands in for Cloudflare, an exit with both
// shows its other address. That is no change, in the rounds or the history.
func TestProbeFamilies(t *testing.T) {
	const ip6 = "2001:19f0:7000::25"
	st := newSites()
	asked := 0
	st.ok[hostCF] = func(string) string { // called one at a time
		if asked++; asked%3 == 2 {
			return "<html>"
		}
		return "ip=" + ip6 + "\nloc=JP\ncolo=NRT\n"
	}
	h := probeHarness(t, st)
	h.s.probeRoundGap = time.Millisecond
	startCore(t, h)
	turnHistory(t, h, true)

	rep := probeStability(t, h, node)
	if len(rep.Samples) != 3 || !slices.Equal(rep.Samples[1].IPs, []string{ipA}) || !slices.Equal(rep.Samples[2].IPs, []string{ip6}) {
		t.Fatalf("rounds = %+v", rep.Samples)
	}
	if got := ipquality.SumStability(rep.Samples); got.Valid != 3 || got.Changes != 0 || got.DistinctIPv4 != 1 || got.DistinctIPv6 != 1 {
		t.Errorf("sum = %+v", got)
	}
	if got := wantHistory(t, h, node, 3, 3); got.IPChanges != 0 || got.DistinctIPv4 != 1 || got.DistinctIPv6 != 1 || got.Recent[0].Family != 6 || got.Recent[1].Family != 4 {
		t.Errorf("history = %+v", got)
	}
}

// A record that could not be written at once is written on the way out.
func TestProbeHistorySavedOnShutdown(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a directory that cannot be written")
	}
	h := probeHarness(t, newSites())
	dir := filepath.Join(t.TempDir(), "no_backup")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	h.s.opt.NoBackupDir = dir
	startCore(t, h)
	turnHistory(t, h, true)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	probeIP(t, h, node, true)
	if historyLeft(dir) {
		t.Fatal("written to a read-only directory")
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	h.s.Shutdown()
	if !historyLeft(dir) {
		t.Error("not written on shutdown")
	}
}

// The direct exit is compared within one network only, and a check during
// which the network changed belongs to none.
func TestProbeHistoryNetworks(t *testing.T) {
	st := newSites()
	h := probeHarness(t, st)
	h.s.d.directProbe = func(context.Context, time.Duration) (*http.Client, error) { return st.client(), nil }
	var network atomic.Value
	var asked atomic.Int32
	network.Store("en0|192.168.1.1")
	h.s.d.directNet = func(context.Context) string { asked.Add(1); return network.Load().(string) }

	probeIP(t, h, model.ProbeDirect, true)
	if asked.Load() != 0 {
		t.Error("the network is looked at with the history off")
	}
	turnHistory(t, h, true)
	probeIP(t, h, model.ProbeDirect, true)
	if got := wantHistory(t, h, model.ProbeDirect, 1, 1); got.Networks != 1 || got.DistinctIPv4 != 1 {
		t.Errorf("one network: %+v", got)
	}

	network.Store("en0|10.0.0.1")
	st.set(func(st *sites) {
		for _, host := range addressHosts {
			st.ok[host] = func(string) string { return "ip=" + ipB + "\nloc=JP\n" }
		}
	})
	probeIP(t, h, model.ProbeDirect, true)
	if got := wantHistory(t, h, model.ProbeDirect, 2, 2); got.Networks != 2 || got.DistinctIPv4 != 2 || got.IPChanges != 0 {
		t.Errorf("another network: %+v", got)
	}

	st.set(func(st *sites) {
		st.hold = func(*http.Request) { network.Store("en0|192.168.1.1") }
	})
	probeIP(t, h, model.ProbeDirect, true)
	if got := wantHistory(t, h, model.ProbeDirect, 3, 3); got.Networks != 3 || got.IPChanges != 0 {
		t.Errorf("changed during the check: %+v", got)
	}
	b, _ := os.ReadFile(filepath.Join(h.dir, historyFile))
	if strings.Contains(string(b), "192.168.1.1") || strings.Contains(string(b), "en0") {
		t.Errorf("the file names the network: %s", b)
	}
}

// Expired records leave the disk while the program runs, also with
// recording off.
func TestProbeHistoryPruned(t *testing.T) {
	h := newHarness(t, nil)
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	h.s.d.now = func() time.Time { return now }
	seedHistory(t, h)
	turnHistory(t, h, false)
	path := filepath.Join(h.dir, historyFile)
	now = now.Add(29 * 24 * time.Hour)
	h.s.pruneHistory()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("within 30 days: %v", err)
	}
	now = now.Add(24*time.Hour + time.Minute)
	h.s.pruneHistory()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("after 30 days: %v", err)
	}
}

// On a phone the file is in the directory its system does not back up.
func TestProbeHistoryNoBackupDir(t *testing.T) {
	h := newHarness(t, nil)
	h.s.opt.NoBackupDir = filepath.Join(t.TempDir(), "no_backup", "Lanflow")
	seedHistory(t, h)
	if historyLeft(h.dir) || !historyLeft(h.s.opt.NoBackupDir) {
		t.Error("the history is in the data directory")
	}
	if err := h.s.ClearProbeHistory(); err != nil || historyLeft(h.s.opt.NoBackupDir) {
		t.Errorf("after clearing: %v", err)
	}
}

// A history that cannot be opened, its key being damaged, can be deleted.
func TestProbeHistoryClearedWithoutKey(t *testing.T) {
	h := newHarness(t, nil)
	seedHistory(t, h)
	h.s.Shutdown()
	if err := os.WriteFile(filepath.Join(h.dir, installKeyFile), []byte("short"), 0o600); err != nil {
		t.Fatal(err)
	}
	s2, err := newServiceWith(h.s.opt, h.s.d)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s2.Shutdown)
	if got := s2.ProbeHistory(node); got.Samples != 0 || !got.Enabled {
		t.Errorf("history = %+v", got)
	}
	if !historyLeft(h.dir) {
		t.Fatal("the file is gone")
	}
	if err := s2.ClearProbeHistory(); err != nil || historyLeft(h.dir) {
		t.Errorf("after clearing: %v", err)
	}
}

// Reading, pruning and clearing create neither the key nor the file nor its
// directory; the first record does. A file whose key is gone is still pruned.
func TestProbeHistoryCreatesNothing(t *testing.T) {
	h := probeHarness(t, newSites())
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	h.s.d.now = func() time.Time { return now }
	h.s.opt.NoBackupDir = filepath.Join(h.dir, "no_backup")
	turnHistory(t, h, true)
	key := filepath.Join(h.dir, installKeyFile)
	exists := func(path string) bool { _, err := os.Stat(path); return err == nil }

	wantHistory(t, h, node, 0, 0)
	h.s.pruneHistory()
	if err := h.s.ClearProbeHistory(); err != nil {
		t.Fatal(err)
	}
	if exists(key) || exists(h.s.opt.NoBackupDir) {
		t.Error("created without a record")
	}
	startCore(t, h)
	probeIP(t, h, node, true)
	wantHistory(t, h, node, 1, 1)
	if !exists(key) || !historyLeft(h.s.opt.NoBackupDir) {
		t.Error("no key or no file after the first record")
	}
	h.s.Shutdown()

	if err := os.Remove(key); err != nil {
		t.Fatal(err)
	}
	s2, err := newServiceWith(h.s.opt, h.s.d)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s2.Shutdown)
	if got := s2.ProbeHistory(node); got.Samples != 0 {
		t.Errorf("read without the key: %+v", got)
	}
	s2.pruneHistory()
	if exists(key) || !historyLeft(h.s.opt.NoBackupDir) {
		t.Error("a new key, or no file any more")
	}
	now = now.Add(31 * 24 * time.Hour)
	s2.pruneHistory()
	if exists(key) || historyLeft(h.s.opt.NoBackupDir) {
		t.Error("an expired record without its key was not deleted")
	}
}

// seedHistory turns the history on, records a check of node and returns the
// digest that stands for it in the file.
func seedHistory(t *testing.T, h *harness) string {
	t.Helper()
	turnHistory(t, h, true)
	store := h.s.historyStore(true)
	if store == nil {
		t.Fatal("no history")
	}
	if err := store.Record(store.Begin(), probehist.Sample{Exit: node, IP: ipA, ASN: "AS20473"}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(h.s.historyDir(), historyFile))
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Records []struct {
			Exit string `json:"x"`
		} `json:"records"`
	}
	if json.Unmarshal(b, &f) != nil || len(f.Records) != 1 || len(f.Records[0].Exit) < 40 {
		t.Fatalf("history file: %s", b)
	}
	return f.Records[0].Exit
}

// TestProbeHistoryLocalOnly: nothing that leaves this machine carries the
// history.
func TestProbeHistoryLocalOnly(t *testing.T) {
	check := func(t *testing.T, what, digest, text string) {
		t.Helper()
		if text == "" {
			t.Fatalf("%s is empty", what)
		}
		if strings.Contains(text, digest) || strings.Contains(text, historyFile) {
			t.Errorf("%s carries the history", what)
		}
	}
	tree := func(t *testing.T, dir string) string {
		t.Helper()
		var all strings.Builder
		if err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, err := os.ReadFile(path)
			all.WriteString(path + "\n" + string(b) + "\n")
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return all.String()
	}

	t.Run("diagnostics", func(t *testing.T) {
		h := probeHarness(t, newSites())
		digest := seedHistory(t, h)
		startCore(t, h)
		probeAll(t, h, node) // what a check logs is in there too
		path := filepath.Join(t.TempDir(), "diag.zip")
		if err := h.s.ExportDiagnostics(path); err != nil {
			t.Fatal(err)
		}
		zr, err := zip.OpenReader(path)
		if err != nil {
			t.Fatal(err)
		}
		defer zr.Close()
		var all strings.Builder
		for _, f := range zr.File {
			r, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(r)
			r.Close()
			all.WriteString(f.Name + "\n" + string(b) + "\n")
		}
		check(t, "the diagnostics", digest, all.String())
		if log, _ := os.ReadFile(h.s.alog.Path()); strings.Contains(string(log), ipA) || strings.Contains(string(log), node) {
			t.Errorf("the log names the exit:\n%s", log)
		}
	})

	t.Run("feedback", func(t *testing.T) {
		h := feedbackHarness(t, "")
		digest := seedHistory(t, h)
		rep, err := h.s.BuildFeedback(model.FeedbackOptions{Description: "x", IncludeDiagnostics: true, IncludeLog: true})
		if err != nil {
			t.Fatal(err)
		}
		check(t, "the report", digest, reportText(t, h, rep))
	})

	t.Run("export", func(t *testing.T) {
		h, _ := packDevice(t, false)
		digest := seedHistory(t, h)
		dir := t.TempDir()
		if err := h.s.ExportSettings(filepath.Join(dir, "lanflow.yaml"), true); err != nil {
			t.Fatal(err)
		}
		check(t, "the settings file", digest, tree(t, dir))
		path := filepath.Join(t.TempDir(), "export.lanflow")
		if err := h.s.ExportLanflowPack(path, "", true); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		yaml, items, err := syncfile.UnpackLanflow(raw)
		if err != nil {
			t.Fatal(err)
		}
		all := string(yaml)
		for _, it := range items {
			all += fmt.Sprintf("\n%s %s\n%s", it.Kind, it.ID, it.Plain)
		}
		check(t, "the .lanflow file", digest, all)
	})

	t.Run("WebDAV backup", func(t *testing.T) {
		h, dav := webdavHarness(t)
		digest := seedHistory(t, h)
		if err := h.s.BackupNow(); err != nil {
			t.Fatal(err)
		}
		names := dav.names()
		dav.mu.Lock()
		defer dav.mu.Unlock()
		for _, name := range names {
			check(t, "the backup", digest, name+"\n"+string(dav.files[name]))
		}
		if len(names) != 1 {
			t.Errorf("remote files = %q", names)
		}
	})

	t.Run("configuration sync and data bundle", func(t *testing.T) {
		dir := t.TempDir()
		h, store := dataDevice(t, dir, true)
		dataFixture(t, store)
		digest := seedHistory(t, h)
		step(h)
		plan := mustPlan(t, h)
		for _, it := range plan.Items { // what is in the bundle is sealed: go by its list
			if strings.Contains(strings.ToLower(it.Key+it.Name), "histor") || strings.Contains(strings.ToLower(it.Key), "probe") {
				t.Errorf("item %+v", it)
			}
		}
		mustApply(t, h, plan, nil)
		check(t, "the sync folder", digest, tree(t, dir))
	})
}
