package app

import (
	"errors"
	"testing"
	"time"

	"lanflow/internal/platform/perm"
)

// TestTUNChanging: from the call of SetTUN to its outcome the status says
// where TUN goes, and another call is refused at once rather than queued.
func TestTUNChanging(t *testing.T) {
	h := tunHandoffHarness(t) // TUN is on
	entered, release := make(chan struct{}), make(chan error)
	h.ctrl.reloadFn = func(string) error {
		entered <- struct{}{}
		return <-release
	}
	changing := func(want string) {
		t.Helper()
		if got := h.s.Status().TUNChanging; got != want {
			t.Fatalf("TUNChanging = %q, want %q", got, want)
		}
	}
	outcome := func(ch <-chan error) error {
		t.Helper()
		select {
		case err := <-ch:
			return err
		case <-time.After(5 * time.Second):
			t.Fatal("SetTUN does not return")
			return nil
		}
	}
	refused := func() {
		t.Helper()
		for _, on := range []bool{true, false} {
			if err := outcome(run(func() error { return h.s.SetTUN(on) })); err != ErrTUNChanging {
				t.Fatalf("SetTUN(%v) meanwhile returned %v, want ErrTUNChanging", on, err)
			}
		}
	}
	reloads := func() int { h.ctrl.mu.Lock(); defer h.ctrl.mu.Unlock(); return h.ctrl.reloads }

	changing("")
	was := reloads()
	first := run(func() error { return h.s.SetTUN(false) })
	<-entered
	changing("off")
	refused()
	changing("off")
	h.ctrl.mu.Lock()
	h.ctrl.configs.Tun.Enable = false
	h.ctrl.mu.Unlock()
	release <- nil
	if err := outcome(first); err != nil {
		t.Fatal(err)
	}
	changing("")
	if n := reloads() - was; n != 1 || h.s.Status().TUN || h.s.Settings().TUN {
		t.Fatalf("%d reloads, status %+v", n, h.s.Status())
	}

	// A failure ends it as well. The reload of the config from before is let
	// through.
	h.ctrl.reloadFn = func(string) error {
		h.ctrl.reloadFn = nil
		entered <- struct{}{}
		return <-release
	}
	first = run(func() error { return h.s.SetTUN(true) })
	<-entered
	changing("on")
	refused()
	release <- errors.New("no such config")
	if err := outcome(first); err == nil || err == ErrTUNChanging {
		t.Fatalf("the failed switch returned %v", err)
	}
	changing("")
	if h.s.Settings().TUN {
		t.Error("the failed switch is stored")
	}

	// It counts from the call on, also while another operation has to finish
	// first, and saved settings that switch TUN wait without a deadlock.
	h.s.opMu.Lock()
	first = run(func() error { return h.s.SetTUN(false) })
	if !waitFor(func() bool { return h.s.Status().TUNChanging == "off" }) {
		t.Fatal("not under way while it waits")
	}
	refused()
	set := h.s.Settings()
	set.TUN = false
	saved := run(func() error { return h.s.SaveSettings(set) })
	h.s.opMu.Unlock()
	if err := outcome(first); err != nil {
		t.Fatal(err)
	}
	if err := outcome(saved); err != nil {
		t.Fatal(err)
	}
	changing("")

	// Without the helper there is an outcome at once.
	must(t, h.s.RunPermissionOp(perm.RemoveHelper))
	if err := h.s.SetTUN(true); !lacksHelper(err) {
		t.Fatalf("without the helper: %v", err)
	}
	changing("")
}

// TestAllDelaysCancelled: a delay test tells that it was stopped, unless every
// node was done by then.
func TestAllDelaysCancelled(t *testing.T) {
	h, names := delayNodes(t, 2)
	asked, answer := delayAnswers(h)
	all := run(h.s.TestAllDelays)
	<-asked
	<-asked
	answer <- 60
	if !waitFor(func() bool { return h.s.Proxies().TestDone == 1 }) {
		t.Fatal("no result")
	}
	if err := h.s.CancelDelayTests(); err != nil {
		t.Fatal(err)
	}
	returnsCancelled(t, all)

	all = run(h.s.TestAllDelays)
	answer <- 60
	answer <- 70
	returnsNil(t, all)

	for n, test := range map[int]func() error{
		2: func() error { return h.s.TestGroupDelay("测速") },
		1: func() error { return h.s.TestProxyDelay(names[0]) },
	} {
		some := run(test)
		if !waitFor(func() bool { return h.s.Proxies().TestTotal == n }) {
			t.Fatal("no test")
		}
		if err := h.s.CancelDelayTests(); err != nil {
			t.Fatal(err)
		}
		returnsCancelled(t, some)
	}
}
