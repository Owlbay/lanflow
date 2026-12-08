package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"lanflow/internal/model"
	"lanflow/internal/platform/sysdns"
)

// healCtrl wraps fakeCtrl to count DNS flush, Fake-IP flush, and connection
// close calls during wake / network-change self-healing tests.
type healCtrl struct {
	*fakeCtrl
	hmu          sync.Mutex
	flushDNS     int
	flushFakeIP  int
	closeAll     int
	versionFails int
	flushDNSErr  error
	closeAllErr  error
}

func newHealCtrl(base *fakeCtrl) *healCtrl { return &healCtrl{fakeCtrl: base} }

func (c *healCtrl) Version(ctx context.Context) (string, error) {
	c.hmu.Lock()
	if c.versionFails > 0 {
		c.versionFails--
		c.hmu.Unlock()
		return "", errors.New("controller unresponsive")
	}
	c.hmu.Unlock()
	return c.fakeCtrl.Version(ctx)
}

func (c *healCtrl) FlushDNSCache(ctx context.Context) error {
	c.hmu.Lock()
	c.flushDNS++
	err := c.flushDNSErr
	c.hmu.Unlock()
	if err != nil {
		return err
	}
	return c.fakeCtrl.FlushDNSCache(ctx)
}

func (c *healCtrl) FlushFakeIPCache(ctx context.Context) error {
	c.hmu.Lock()
	c.flushFakeIP++
	c.hmu.Unlock()
	return c.fakeCtrl.FlushFakeIPCache(ctx)
}

func (c *healCtrl) CloseAllConnections(ctx context.Context) error {
	c.hmu.Lock()
	c.closeAll++
	err := c.closeAllErr
	c.hmu.Unlock()
	if err != nil {
		return err
	}
	return c.fakeCtrl.CloseAllConnections(ctx)
}

func (c *healCtrl) counts() (flushDNS, closeAll, flushFakeIP int) {
	c.hmu.Lock()
	defer c.hmu.Unlock()
	return c.flushDNS, c.closeAll, c.flushFakeIP
}

func (c *healCtrl) reset() {
	c.hmu.Lock()
	c.flushDNS, c.closeAll, c.flushFakeIP = 0, 0, 0
	c.hmu.Unlock()
}

// multiSvcDNS simulates macOS per-service sysdns (map[string][]string snapshots)
// so reconcileDNS tests can add interfaces and verify targeted Set + full Restore.
type multiSvcDNS struct {
	mu       sync.Mutex
	services map[string][]string
	setCalls [][]string // sorted service names passed to each Set call
	onSet    func(saved sysdns.Saved, servers []string)
}

func newMultiSvcDNS(initial map[string][]string) *multiSvcDNS {
	m := make(map[string][]string, len(initial))
	for k, v := range initial {
		if v != nil {
			m[k] = append([]string(nil), v...)
		} else {
			m[k] = nil
		}
	}
	return &multiSvcDNS{services: m}
}

func (d *multiSvcDNS) Supported() bool { return true }

func (d *multiSvcDNS) Snapshot() (sysdns.Saved, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return json.Marshal(d.services)
}

func (d *multiSvcDNS) Set(saved sysdns.Saved, servers []string) error {
	var target map[string][]string
	if err := json.Unmarshal(saved, &target); err != nil {
		return err
	}
	d.mu.Lock()
	onSet := d.onSet
	d.mu.Unlock()
	if onSet != nil {
		onSet(saved, servers)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	names := make([]string, 0, len(target))
	for svc := range target {
		names = append(names, svc)
		if _, ok := d.services[svc]; ok {
			d.services[svc] = append([]string(nil), servers...)
		}
	}
	slices.Sort(names)
	d.setCalls = append(d.setCalls, names)
	return nil
}

func (d *multiSvcDNS) Restore(saved sysdns.Saved, ours []string) error {
	var orig map[string][]string
	if err := json.Unmarshal(saved, &orig); err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for svc, servers := range orig {
		cur, ok := d.services[svc]
		if !ok || !slices.Equal(cur, ours) {
			continue
		}
		if servers != nil {
			d.services[svc] = append([]string(nil), servers...)
		} else {
			d.services[svc] = nil
		}
	}
	return nil
}

func (d *multiSvcDNS) setService(name string, servers []string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if servers != nil {
		d.services[name] = append([]string(nil), servers...)
	} else {
		d.services[name] = nil
	}
}

func (d *multiSvcDNS) get(name string) []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.services[name] == nil {
		return nil
	}
	return append([]string(nil), d.services[name]...)
}

func (d *multiSvcDNS) calls() [][]string {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([][]string, len(d.setCalls))
	for i, c := range d.setCalls {
		out[i] = append([]string(nil), c...)
	}
	return out
}

// Wake flushes DNS cache and closes stale connections (never Fake-IP), and
// skips both when step 1 already restarted the core.
func TestWakeSelfHealFlushesDNSAndClosesConns(t *testing.T) {
	n := newNetHarness(t)
	ctrl := newHealCtrl(n.ctrl)
	n.s.d.ctrl = ctrl
	if err := n.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	n.s.takeNetBaseline()
	n.s.ClearAppLogs()
	ctrl.reset()

	// 1. OS resume event while core is healthy: flush DNS + close conns, never Fake-IP.
	n.s.Resumed()
	n.s.runPendingRecheck()
	flushDNS, closeAll, flushFakeIP := ctrl.counts()
	if flushDNS != 1 || closeAll != 1 || flushFakeIP != 0 {
		t.Fatalf("after OS wake: flushDNS=%d closeAll=%d flushFakeIP=%d, want 1, 1, 0", flushDNS, closeAll, flushFakeIP)
	}
	logs := n.recheckLogs()
	if len(logs) != 1 || !strings.Contains(logs[0], "flushed DNS cache") || !strings.Contains(logs[0], "closed stale connections") {
		t.Fatalf("wake log missing self-heal actions: %q", logs)
	}

	// 2. Wall-clock jump wake also flushes DNS and closes stale connections.
	ctrl.reset()
	n.s.ClearAppLogs()
	n.s.systemChanged(srcWake, "clock jumped 2m0s")
	n.s.runPendingRecheck()
	flushDNS, closeAll, flushFakeIP = ctrl.counts()
	if flushDNS != 1 || closeAll != 1 || flushFakeIP != 0 {
		t.Fatalf("after clock jump wake: flushDNS=%d closeAll=%d flushFakeIP=%d, want 1, 1, 0", flushDNS, closeAll, flushFakeIP)
	}

	// 3. Dead core restarted in step 1: skip DNS flush and connection close.
	ctrl.reset()
	startsBefore := n.mgr.starts
	n.mgr.mu.Lock()
	n.mgr.running = false
	n.mgr.mu.Unlock()
	n.s.Resumed()
	n.s.runPendingRecheck()
	if n.mgr.starts != startsBefore+1 {
		t.Fatalf("expected dead core to restart: starts=%d want %d", n.mgr.starts, startsBefore+1)
	}
	// 4. Unresponsive core restarted via RestartCore in step 1: step-4 self-heal
	// is skipped (note RestartCore's own drainConnectionsLocked may call
	// CloseAllConnections before stopping the old core, so assert no post-restart
	// DNS flush or healed log entries occurred).
	ctrl.reset()
	n.s.ClearAppLogs()
	startsBefore = n.mgr.starts
	ctrl.hmu.Lock()
	ctrl.versionFails = 2 // both corePings() attempts fail
	ctrl.hmu.Unlock()
	n.s.Resumed()
	n.s.runPendingRecheck()
	if n.mgr.starts != startsBefore+1 {
		t.Fatalf("expected unresponsive core to restart: starts=%d want %d", n.mgr.starts, startsBefore+1)
	}
	flushDNS, _, flushFakeIP = ctrl.counts()
	if flushDNS != 0 || flushFakeIP != 0 {
		t.Fatalf("after RestartCore in step 1: flushDNS=%d flushFakeIP=%d, want 0, 0", flushDNS, flushFakeIP)
	}
	logs = n.recheckLogs()
	if len(logs) != 1 || !strings.Contains(logs[0], "core did not answer, restarted") || strings.Contains(logs[0], "healed:") {
		t.Fatalf("expected restart without post-restart self-heal, got logs: %q", logs)
	}
}

// Re-reading running/ours after step 1 ensures a failed restart does not
// re-apply the system proxy for a dead core or attempt self-healing calls.
func TestWakeStaleLocalsAfterFailedRestart(t *testing.T) {
	n := newNetHarness(t)
	ctrl := newHealCtrl(n.ctrl)
	n.s.d.ctrl = ctrl
	if err := n.s.SetSystemProxy(true); err != nil {
		t.Fatal(err)
	}
	n.s.takeNetBaseline()
	ctrl.reset()

	// Core dies while asleep and restart fails.
	n.mgr.mu.Lock()
	n.mgr.running = false
	n.mgr.startErr = errors.New("restart failed")
	n.mgr.mu.Unlock()

	n.s.Resumed()
	n.s.runPendingRecheck()

	st := n.s.Status()
	if st.Core == model.CoreRunning {
		t.Fatalf("core should not be running after failed restart: %+v", st)
	}
	if st.SystemProxy {
		t.Fatalf("SystemProxy should stay disabled after failed restart: %+v", st)
	}
	n.sys.mu.Lock()
	sysState := n.sys.state
	n.sys.mu.Unlock()
	if sysState.Enabled {
		t.Fatalf("stale locals bug: system proxy was re-applied for a dead core: %+v", sysState)
	}
	flushDNS, closeAll, flushFakeIP := ctrl.counts()
	if flushDNS != 0 || closeAll != 0 || flushFakeIP != 0 {
		t.Fatalf("self-heal should not run on dead core: flushDNS=%d closeAll=%d flushFakeIP=%d", flushDNS, closeAll, flushFakeIP)
	}
}

// DNS-only change flushes DNS cache without dropping active connections;
// route and IPv4 interface changes flush DNS and close stale connections;
// IPv6-only interface churn flushes DNS without dropping active connections.
func TestHealNetChangeGranularity(t *testing.T) {
	n := newNetHarness(t)
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	var clkMu sync.Mutex
	n.s.d.now = func() time.Time {
		clkMu.Lock()
		defer clkMu.Unlock()
		return now
	}
	ctrl := newHealCtrl(n.ctrl)
	n.s.d.ctrl = ctrl
	if err := n.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	// Advance past selfChangeQuiet so StartCore's selfCore note does not mask
	// subsequent real route changes.
	clkMu.Lock()
	now = now.Add(selfChangeQuiet + time.Minute)
	clkMu.Unlock()
	n.s.takeNetBaseline()

	// 1. DNS-only change: flush DNS only, keep connections alive.
	ctrl.reset()
	n.set(func(n *netHarness) { n.info.DNS = []string{"8.8.8.8"} })
	n.s.NetworkChanged()
	n.s.runPendingRecheck()
	flushDNS, closeAll, flushFakeIP := ctrl.counts()
	if flushDNS != 1 || closeAll != 0 || flushFakeIP != 0 {
		t.Fatalf("DNS-only change: flushDNS=%d closeAll=%d flushFakeIP=%d, want 1, 0, 0", flushDNS, closeAll, flushFakeIP)
	}

	// 2. Route change (gateway): flush DNS and close connections.
	ctrl.reset()
	n.set(func(n *netHarness) { n.info.Gateway = "10.0.0.1" })
	n.s.NetworkChanged()
	n.s.runPendingRecheck()
	flushDNS, closeAll, flushFakeIP = ctrl.counts()
	if flushDNS != 1 || closeAll != 1 || flushFakeIP != 0 {
		t.Fatalf("gateway route change: flushDNS=%d closeAll=%d flushFakeIP=%d, want 1, 1, 0", flushDNS, closeAll, flushFakeIP)
	}

	// 3. Route change (default interface): flush DNS and close connections.
	ctrl.reset()
	n.set(func(n *netHarness) { n.info.Interface = "USB LAN (en5)" })
	n.s.NetworkChanged()
	n.s.runPendingRecheck()
	flushDNS, closeAll, flushFakeIP = ctrl.counts()
	if flushDNS != 1 || closeAll != 1 || flushFakeIP != 0 {
		t.Fatalf("default-interface route change: flushDNS=%d closeAll=%d flushFakeIP=%d, want 1, 1, 0", flushDNS, closeAll, flushFakeIP)
	}

	// 4. Interface IPv4 change: flush DNS and close connections.
	ctrl.reset()
	n.set(func(n *netHarness) { n.ifaces["en0"] = "10.0.0.42/24" })
	n.s.systemChanged(srcInterfaces, "")
	n.s.runPendingRecheck()
	flushDNS, closeAll, flushFakeIP = ctrl.counts()
	if flushDNS != 1 || closeAll != 1 || flushFakeIP != 0 {
		t.Fatalf("IPv4 interface change: flushDNS=%d closeAll=%d flushFakeIP=%d, want 1, 1, 0", flushDNS, closeAll, flushFakeIP)
	}

	// 5. Interface IPv6-only change (e.g. awdl0 link-local): flush DNS only.
	ctrl.reset()
	n.set(func(n *netHarness) { n.ifaces["awdl0"] = "fe80::1/64" })
	n.s.NetworkChanged()
	n.s.runPendingRecheck()
	flushDNS, closeAll, flushFakeIP = ctrl.counts()
	if flushDNS != 1 || closeAll != 0 || flushFakeIP != 0 {
		t.Fatalf("IPv6-only interface change: flushDNS=%d closeAll=%d flushFakeIP=%d, want 1, 0, 0", flushDNS, closeAll, flushFakeIP)
	}
}

// reconcileDNS detects newly active network services while the marker already
// exists, persists their original DNS into the marker before mutating DNS,
// applies TUNServers only to services that need it, avoids self-triggering a
// recheck loop, and restores every service cleanly when TUN stops.
func TestTUNReconcileDNSNewInterfaceAndRestore(t *testing.T) {
	n := newNetHarness(t)
	n.helper.installed = true
	mdns := newMultiSvcDNS(map[string][]string{
		"Wi-Fi": {"192.168.1.1"},
	})
	n.s.d.dns = mdns

	if err := n.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	if err := n.s.SetTUN(true); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(mdns.get("Wi-Fi"), sysdns.TUNServers) {
		t.Fatalf("Wi-Fi DNS after SetTUN(true) = %v, want %v", mdns.get("Wi-Fi"), sysdns.TUNServers)
	}
	if len(mdns.calls()) != 1 || !slices.Equal(mdns.calls()[0], []string{"Wi-Fi"}) {
		t.Fatalf("initial Set calls = %v, want [[Wi-Fi]]", mdns.calls())
	}

	n.s.takeNetBaseline()
	n.s.ClearAppLogs()

	// Plug in USB Ethernet (static DNS) and Thunderbolt (DHCP/nil) while TUN runs.
	mdns.setService("USB 10/100/1000 LAN", []string{"10.0.0.1"})
	mdns.setService("Thunderbolt Ethernet", nil)

	// Verify the updated marker is written BEFORE Set is invoked.
	markerCheckedBeforeSet := false
	mdns.mu.Lock()
	mdns.onSet = func(_ sysdns.Saved, _ []string) {
		m, ok := n.s.readDNSMarker()
		if !ok {
			t.Errorf("marker missing before reconcile Set")
			return
		}
		var saved map[string][]string
		if err := json.Unmarshal(m.Saved, &saved); err != nil {
			t.Errorf("unmarshal marker before Set: %v", err)
			return
		}
		if !slices.Equal(saved["Wi-Fi"], []string{"192.168.1.1"}) {
			t.Errorf("marker lost Wi-Fi original DNS: %v", saved["Wi-Fi"])
		}
		if !slices.Equal(saved["USB 10/100/1000 LAN"], []string{"10.0.0.1"}) {
			t.Errorf("marker missing USB LAN original DNS before Set: %v", saved["USB 10/100/1000 LAN"])
		}
		if v, exists := saved["Thunderbolt Ethernet"]; !exists || v != nil {
			t.Errorf("marker missing Thunderbolt nil DNS before Set: exists=%v val=%v", exists, v)
		}
		markerCheckedBeforeSet = true
	}
	mdns.mu.Unlock()

	// Simulate OS reporting the new Ethernet interface.
	n.set(func(n *netHarness) {
		n.ifaces["en5"] = "10.0.0.25/24"
		n.info.Interface = "USB 10/100/1000 LAN (en5)"
		n.info.Gateway = "10.0.0.1"
	})
	n.s.NetworkChanged()
	n.s.runPendingRecheck()

	if !markerCheckedBeforeSet {
		t.Fatal("reconcileDNS did not call Set for newly active interfaces")
	}

	// Only the two newly added services should have been touched; Wi-Fi must be untouched.
	calls := mdns.calls()
	if len(calls) != 2 {
		t.Fatalf("Set calls = %v, want 2 calls", calls)
	}
	wantSecond := []string{"Thunderbolt Ethernet", "USB 10/100/1000 LAN"}
	if !slices.Equal(calls[1], wantSecond) {
		t.Fatalf("reconcile Set touched %v, want only %v (Wi-Fi untouched)", calls[1], wantSecond)
	}
	for _, svc := range []string{"Wi-Fi", "USB 10/100/1000 LAN", "Thunderbolt Ethernet"} {
		if !slices.Equal(mdns.get(svc), sysdns.TUNServers) {
			t.Fatalf("%s DNS = %v, want %v", svc, mdns.get(svc), sysdns.TUNServers)
		}
	}

	// OS network event reflecting Lanflow's own DNS repair must be skipped (no loop).
	n.s.ClearAppLogs()
	n.set(func(n *netHarness) { n.info.DNS = append([]string(nil), sysdns.TUNServers...) })
	n.s.NetworkChanged()
	n.s.runPendingRecheck()
	logs := n.recheckLogs()
	if len(logs) != 1 || !strings.HasPrefix(logs[0], "debug: network recheck skipped") || !strings.Contains(logs[0], "system DNS") {
		t.Fatalf("expected DNS self-change to be skipped without looping, got logs: %q", logs)
	}

	// Calling reconcileDNS again when all active services already match is a no-op.
	repaired, err := n.s.reconcileDNS()
	if err != nil || repaired {
		t.Fatalf("second reconcileDNS = (%v, %v), want (false, nil)", repaired, err)
	}
	if len(mdns.calls()) != 2 {
		t.Fatalf("redundant Set call during idempotent reconcile: %v", mdns.calls())
	}

	// Turning TUN off restores every service (including newly discovered ones) cleanly.
	if err := n.s.SetTUN(false); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(mdns.get("Wi-Fi"), []string{"192.168.1.1"}) {
		t.Fatalf("Wi-Fi DNS after restore = %v, want [192.168.1.1]", mdns.get("Wi-Fi"))
	}
	if !slices.Equal(mdns.get("USB 10/100/1000 LAN"), []string{"10.0.0.1"}) {
		t.Fatalf("USB LAN DNS after restore = %v, want [10.0.0.1]", mdns.get("USB 10/100/1000 LAN"))
	}
	if mdns.get("Thunderbolt Ethernet") != nil {
		t.Fatalf("Thunderbolt DNS after restore = %v, want nil (automatic)", mdns.get("Thunderbolt Ethernet"))
	}
	if _, err := os.Stat(n.s.dnsMarkerPath()); !os.IsNotExist(err) {
		t.Fatalf("marker file should be removed after restore, err=%v", err)
	}
}

// reconcileDNS does nothing when TUN is off or TUNSetDNS is disabled.
func TestTUNReconcileDNSSkippedWhenDisabled(t *testing.T) {
	n := newNetHarness(t)
	n.helper.installed = true
	mdns := newMultiSvcDNS(map[string][]string{"Wi-Fi": {"192.168.1.1"}})
	n.s.d.dns = mdns
	if err := n.s.StartCore(); err != nil {
		t.Fatal(err)
	}

	// TUN is off: reconcileDNS is a no-op.
	if repaired, err := n.s.reconcileDNS(); err != nil || repaired || len(mdns.calls()) != 0 {
		t.Fatalf("reconcileDNS without TUN: repaired=%v err=%v calls=%v", repaired, err, mdns.calls())
	}

	// TUN on, TUNSetDNS off: reconcileDNS is a no-op.
	set := n.s.Settings()
	set.TUNSetDNS = false
	if err := n.s.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	if err := n.s.SetTUN(true); err != nil {
		t.Fatal(err)
	}
	if repaired, err := n.s.reconcileDNS(); err != nil || repaired || len(mdns.calls()) != 0 {
		t.Fatalf("reconcileDNS with TUNSetDNS=false: repaired=%v err=%v calls=%v", repaired, err, mdns.calls())
	}
}
