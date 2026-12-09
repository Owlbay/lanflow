package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"lanflow/internal/platform/sysproxy"
)

func TestApplySystemProxyDoesNotSnapshotOwnLoopback(t *testing.T) {
	h := newHarness(t, nil)
	port := h.s.Settings().MixedPort
	// Simulate Windows already pointing at Lanflow's own port without a marker.
	h.sys.state = sysproxy.State{Enabled: true, Host: "127.0.0.1", Port: port}

	if err := h.s.SetSystemProxy(true); err != nil {
		t.Fatalf("SetSystemProxy(true): %v", err)
	}
	m, ok := h.s.readMarker()
	if !ok {
		t.Fatal("expected marker after SetSystemProxy(true)")
	}
	if len(m.Saved) != 0 {
		t.Fatalf("marker unexpectedly snapshotted own loopback proxy: %s", string(m.Saved))
	}
	h.s.Shutdown()
	after, _ := h.sys.Get()
	if after.Enabled {
		t.Fatalf("system proxy remained enabled after Shutdown: %+v", after)
	}
}

func TestReleaseProxyVerifiesRestoreDidNotKeepOwnProxy(t *testing.T) {
	h := newHarness(t, nil)
	port := h.s.Settings().MixedPort
	h.sys.state = sysproxy.State{Enabled: true, Host: "127.0.0.1", Port: port}
	// Legacy marker whose Saved snapshot mistakenly recorded our own loopback proxy.
	badSaved, _ := h.sys.Snapshot()
	h.s.writeMarker(port, badSaved)
	h.s.mu.Lock()
	h.s.state.weSetProxy = true
	h.s.state.st.SystemProxy = true
	h.s.mu.Unlock()

	if err := h.s.SetSystemProxy(false); err != nil {
		t.Fatalf("SetSystemProxy(false): %v", err)
	}
	after, _ := h.sys.Get()
	if after.Enabled {
		t.Fatalf("releaseProxy left own loopback proxy enabled after Restore: %+v", after)
	}
	if h.s.markerExists() {
		t.Fatal("marker still exists after releaseProxy")
	}
}

func TestShutdownReleasesLeftoverMarkerEvenWhenWeSetProxyFalse(t *testing.T) {
	h := newHarness(t, nil)
	port := h.s.Settings().MixedPort
	h.sys.state = sysproxy.State{Enabled: true, Host: "127.0.0.1", Port: port}
	h.s.writeMarker(port, nil)
	// Simulate PendingRecovery state where weSetProxy is false.
	h.s.mu.Lock()
	h.s.state.weSetProxy = false
	h.s.state.st.PendingRecovery = true
	h.s.mu.Unlock()

	h.s.Shutdown()
	after, _ := h.sys.Get()
	if after.Enabled {
		t.Fatalf("Shutdown left leftover system proxy enabled: %+v", after)
	}
	if h.s.markerExists() {
		t.Fatal("Shutdown left marker behind")
	}
}

func TestProxyGuardCleanupLogic(t *testing.T) {
	t.Run("clears own proxy when marker present", func(t *testing.T) {
		dir := t.TempDir()
		sys := &fakeSys{state: sysproxy.State{Enabled: true, Host: "127.0.0.1", Port: 7890}}
		_ = os.WriteFile(filepath.Join(dir, markerFile), []byte(`{"port":7890}`), 0o600)

		cleanupLeftoverProxy(dir, sys)
		after, _ := sys.Get()
		if after.Enabled {
			t.Fatalf("expected proxy cleared, got %+v", after)
		}
		if _, err := os.Stat(filepath.Join(dir, markerFile)); !os.IsNotExist(err) {
			t.Fatalf("expected marker removed, stat err = %v", err)
		}
	})

	t.Run("ignores when marker removed", func(t *testing.T) {
		dir := t.TempDir()
		sys := &fakeSys{state: sysproxy.State{Enabled: true, Host: "127.0.0.1", Port: 7890}}
		cleanupLeftoverProxy(dir, sys)
		after, _ := sys.Get()
		if !after.Enabled {
			t.Fatal("expected proxy untouched without marker")
		}
	})

	t.Run("ignores third party proxy", func(t *testing.T) {
		dir := t.TempDir()
		sys := &fakeSys{state: sysproxy.State{Enabled: true, Host: "10.0.0.2", Port: 8888}}
		_ = os.WriteFile(filepath.Join(dir, markerFile), []byte(`{"port":7890}`), 0o600)
		cleanupLeftoverProxy(dir, sys)
		after, _ := sys.Get()
		if !after.Enabled || after.Host != "10.0.0.2" || after.Port != 8888 {
			t.Fatalf("third-party proxy modified: %+v", after)
		}
		if _, err := os.Stat(filepath.Join(dir, markerFile)); !os.IsNotExist(err) {
			t.Fatalf("expected stale marker removed, stat err = %v", err)
		}
	})

	t.Run("falls back to Clear when snapshot recorded own proxy", func(t *testing.T) {
		dir := t.TempDir()
		sys := &fakeSys{state: sysproxy.State{Enabled: true, Host: "127.0.0.1", Port: 7890}}
		badSaved, _ := sys.Snapshot()
		raw, _ := json.Marshal(proxyMarker{Port: 7890, Saved: badSaved})
		_ = os.WriteFile(filepath.Join(dir, markerFile), raw, 0o600)
		cleanupLeftoverProxy(dir, sys)
		after, _ := sys.Get()
		if after.Enabled {
			t.Fatalf("expected fallback Clear when snapshot had own proxy, got %+v", after)
		}
	})
}
