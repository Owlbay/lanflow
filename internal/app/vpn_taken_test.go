package app

import (
	"testing"
	"time"

	"lanflow/internal/core"
	"lanflow/internal/model"
)

// TestVPNTaken: Android's VPN is revoked without a word, as when the user turns
// it off; that another app has it comes later, and is told once the core is
// gone (specs/notifications §7).
func TestVPNTaken(t *testing.T) {
	asPhone(t)
	android := onAndroid
	onAndroid = func() bool { return true }
	t.Cleanup(func() { onAndroid = android })
	wait := takenWait
	takenWait = time.Second
	t.Cleanup(func() { takenWait = wait })

	start := func(t *testing.T) *harness {
		h := newHarness(t, nil)
		must(t, h.s.StartCore())
		newNotices(h)
		return h
	}
	revoke := func(h *harness) {
		h.mgr.crash(core.ErrVPNRevoked)
		h.s.handleCrash(core.ErrVPNRevoked)
	}
	told := func(t *testing.T, h *harness) {
		t.Helper()
		ns := newNotices(h)
		if len(ns) != 1 || ns[0].Event != EvVPNTaken || ns[0].Key != "conn" || !ns[0].System {
			t.Fatalf("notices: %+v", ns)
		}
		must(t, h.s.StartCore())
		withdrawn(t, h, EvVPNTaken)
	}
	t.Run("turned off by the user", func(t *testing.T) {
		h := start(t)
		revoke(h)
		if ns := newNotices(h); len(ns) != 0 {
			t.Fatalf("notices: %+v", ns)
		}
	})
	t.Run("the core is gone", func(t *testing.T) {
		h := start(t)
		revoke(h)
		h.s.vpnTaken()
		told(t, h)
	})
	t.Run("the core is going", func(t *testing.T) {
		h := start(t)
		done := make(chan struct{})
		go func() { h.s.vpnTaken(); close(done) }()
		time.Sleep(takenWait / 10)
		revoke(h)
		<-done
		told(t, h)
	})
	t.Run("connected again", func(t *testing.T) {
		h := start(t)
		h.s.vpnTaken()
		if ns := newNotices(h); len(ns) != 0 || h.s.Status().Core != model.CoreRunning {
			t.Fatalf("%v, notices: %+v", h.s.Status().Core, ns)
		}
	})
	t.Run("connected again and stopped by the user", func(t *testing.T) {
		h := start(t)
		revoke(h)
		must(t, h.s.StartCore())
		done := make(chan struct{})
		go func() { h.s.vpnTaken(); close(done) }()
		time.Sleep(takenWait / 10)
		must(t, h.s.StopCore())
		<-done
		if ns := newNotices(h); len(ns) != 0 || h.s.Status().Core != model.CoreStopped {
			t.Fatalf("%v, notices: %+v", h.s.Status().Core, ns)
		}
	})
	t.Run("stopped by the user after it was revoked", func(t *testing.T) {
		h := start(t)
		revoke(h)
		must(t, h.s.StopCore())
		h.s.vpnTaken()
		if ns := newNotices(h); len(ns) != 0 {
			t.Fatalf("notices: %+v", ns)
		}
	})
	t.Run("as a command", func(t *testing.T) {
		h := start(t)
		revoke(h)
		h.s.handleAndroidCommand("vpn_taken")
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			if ns := newNotices(h); len(ns) == 1 && ns[0].Event == EvVPNTaken {
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("not told")
			}
		}
	})
}
