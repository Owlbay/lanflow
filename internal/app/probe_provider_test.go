package app

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"lanflow/internal/controller"
	"lanflow/internal/model"
)

// A node that only a proxy provider has is checked as any other, although
// GET /proxies does not list it; placeholders and groups are no nodes.
func TestProbeProviderNode(t *testing.T) {
	st := newSites()
	h := probeHarness(t, st)
	h.ctrl.provide("airport", node)
	h.ctrl.hook(func(f *fakeCtrl) {
		f.proxies["COMPATIBLE"] = controller.Proxy{Name: "COMPATIBLE", Type: "Compatible"}
		f.proxies["REJECT-DROP"] = controller.Proxy{Name: "REJECT-DROP", Type: "RejectDrop"}
		// The core lists what the configuration and its groups name as
		// providers too, with the groups among them.
		f.pprovs["default"] = controller.ProxyProvider{Name: "default", VehicleType: "Compatible",
			Proxies: []controller.Proxy{{Name: "DIRECT"}, {Name: "节点选择"}, {Name: probeGroup}, {Name: "香港 01"}}}
	})
	startCore(t, h)
	for _, start := range []func() error{
		func() error { return h.s.ProbeAll(node, "") },
		func() error { return h.s.ProbeIP(node, false) },
		func() error { return h.s.ProbeUnlock(node) },
		func() error { return h.s.ProbeReach(node) },
	} {
		if err := start(); err != nil {
			t.Fatal(err)
		}
		waitRuns(t, h)
	}
	if rep := h.s.Probe().IP[node]; mainIP(rep) != ipA || rep.Error != "" {
		t.Errorf("%+v", rep)
	}
	h.ctrl.mu.Lock()
	selected := slices.Clone(h.ctrl.selected)
	h.ctrl.mu.Unlock()
	if len(selected) != 4 || slices.ContainsFunc(selected, func(s [2]string) bool { return s != [2]string{probeGroup, node} }) {
		t.Errorf("selected %q", selected)
	}
	for target, want := range map[string]string{
		"没有这个节点": "找不到节点", "COMPATIBLE": "找不到节点", "REJECT-DROP": "找不到节点", probeGroup: "找不到节点", "节点选择": "是代理组",
	} {
		if err := h.s.ProbeAll(target, ""); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", target, err)
		}
	}
}

// A run goes on unless both lists, read again, lack its node.
func TestProbeProviderNodeUpdate(t *testing.T) {
	unread := errors.New("no answer")
	for _, c := range []struct {
		name   string
		change func(f *fakeCtrl)
		live   bool
	}{
		{"kept", func(f *fakeCtrl) { f.provide("airport", node, "新节点") }, true},
		{"gone", func(f *fakeCtrl) { f.provide("airport", "新节点") }, false},
		{"moved to another provider", func(f *fakeCtrl) { f.provide("airport"); f.provide("backup", node) }, true},
		{"now of the configuration", func(f *fakeCtrl) {
			f.provide("airport")
			f.hook(func(f *fakeCtrl) { f.proxies[node] = controller.Proxy{Name: node, Type: "Trojan"} })
		}, true},
		{"gone, but the providers cannot be read", func(f *fakeCtrl) {
			f.provide("airport")
			f.hook(func(f *fakeCtrl) { f.pprovErr = unread })
		}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := newSites()
			h := probeHarness(t, st)
			h.ctrl.provide("airport", node)
			h.ctrl.pupdateFn = func() { c.change(h.ctrl) }
			startCore(t, h)
			started, release := holdSites(st, false)
			defer release()
			if err := h.s.ProbeAll(node, ""); err != nil {
				t.Fatal(err)
			}
			<-started
			h.s.refreshProxies() // nothing changed yet
			if !h.s.Probe().Run.Running {
				t.Fatal("a refresh ended the run")
			}
			if err := h.s.UpdateProxyProvider("airport"); err != nil {
				t.Fatal(err)
			}
			if p := h.s.Probe(); p.Run.Running != c.live {
				t.Fatalf("live = %v, want %v: %+v", p.Run.Running, c.live, p)
			}
			release()
			if rep := waitRuns(t, h).IP[node]; (mainIP(rep) == ipA) != c.live {
				t.Errorf("%+v", rep)
			}
		})
	}
}

// While the providers were never read, whether there is such a node is for
// the core to say.
func TestProbeProviderNodeUnread(t *testing.T) {
	st := newSites()
	h := probeHarness(t, st)
	h.ctrl.provide("airport", node)
	h.ctrl.pprovErr = errors.New("no answer")
	startCore(t, h)
	if err := h.s.ProbeAll(node, ""); err != nil {
		t.Fatal(err)
	}
	h.s.refreshProxies()
	if rep := waitRuns(t, h).IP[node]; mainIP(rep) != ipA {
		t.Errorf("%+v", rep)
	}
}

// What is known of a provider's node outlives a reload, and goes once the
// provider drops the node.
func TestProbeProviderNodeKeepsResults(t *testing.T) {
	st := newSites()
	h := probeHarness(t, st)
	h.ctrl.provide("airport", node)
	startCore(t, h)
	if err := h.s.ProbeAll(node, ""); err != nil {
		t.Fatal(err)
	}
	waitRuns(t, h)
	kept := func() bool {
		h.s.mu.Lock()
		defer h.s.mu.Unlock()
		p := &h.s.state.probe
		_, exit := h.s.state.exits[node]
		_, unlock := p.unlock[node]
		if exit != unlock || unlock != (mainIP(p.ip[node]) == ipA) || unlock != (len(p.addrs[node]) > 0) {
			t.Fatalf("exit %v, unlock %v, ip %+v, addrs %v", exit, unlock, p.ip[node], p.addrs[node])
		}
		return unlock
	}
	h.s.refreshProxies()
	h.s.pruneExits()
	if !kept() {
		t.Error("the results of a node still there were dropped")
	}
	h.ctrl.provide("airport")
	h.ctrl.hook(func(f *fakeCtrl) { f.pprovErr = errors.New("no answer") })
	h.s.refreshProxies()
	h.s.pruneExits()
	if !kept() {
		t.Error("dropped although the providers could not be read")
	}
	h.ctrl.hook(func(f *fakeCtrl) { f.pprovErr = nil })
	h.s.refreshProxies()
	h.s.pruneExits()
	if kept() {
		t.Error("the results of a node that is gone were kept")
	}
}

// The path of a provider's node counts the hop its provider dials through.
func TestProbeProviderNodeHops(t *testing.T) {
	st := newSites()
	h := probeHarness(t, st)
	h.ctrl.provide("airport", node)
	startCore(t, h)
	h.s.mu.Lock()
	h.s.state.dialers = dialerMap{providers: map[string]string{"airport": "香港 01"}}
	h.s.state.conns = []model.Connection{{Chains: []string{"节点选择", node}, RemoteDestination: "9.9.9.9"}}
	entry, hops := h.s.nodeEntryLocked(node)
	h.s.mu.Unlock()
	if entry != "9.9.9.9" || hops != 2 {
		t.Errorf("entry %q, %d hops, want 2", entry, hops)
	}
}
