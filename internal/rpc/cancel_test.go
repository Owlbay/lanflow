package rpc_test

import (
	"testing"
	"time"

	"lanflow/internal/app"
	"lanflow/internal/model"
	"lanflow/internal/rpc"
)

// TestProtocolVersionCoversCancel: the window cancels a start and a delay
// test with these methods and nothing else, so a service from before them
// must fail the handshake.
func TestProtocolVersionCoversCancel(t *testing.T) {
	for name, level := range map[string]rpc.Level{
		"CancelStart": rpc.LevelOf("StopCore"), "CancelDelayTests": rpc.LevelRead, "SuggestPort": rpc.LevelRead,
	} {
		if m, ok := rpc.Lookup(name); !ok || m.Level != level {
			t.Errorf("%s: %+v, %v", name, m, ok)
		}
	}
	if rpc.ProtocolVersion < 5 {
		t.Fatalf("protocol version %d (4 had no CancelStart)", rpc.ProtocolVersion)
	}
}

// Both cancels reach the service while the call they end is still waiting
// for its answer on the same connection.
func TestCancelOverTheSameConnection(t *testing.T) {
	h := start(t, nil)
	h.fake.Delay = 5 * time.Second
	c := h.dial(t, "ui", false)
	until := func(what string, cond func() bool) {
		t.Helper()
		for end := time.Now().Add(3 * time.Second); !cond(); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal(what)
			}
		}
	}
	back := func(ch <-chan error, want error) {
		t.Helper()
		select {
		case err := <-ch:
			if err != want {
				t.Fatalf("returned %v, want %v", err, want)
			}
		case <-time.After(time.Second):
			t.Fatal("not back a second after the cancel")
		}
	}

	done := make(chan error, 1)
	go func() { done <- c.StartCore() }()
	until("not starting", func() bool { return h.fake.Status().Core == model.CoreStarting })
	if err := c.CancelStart(); err != nil {
		t.Fatal(err)
	}
	back(done, nil)
	if st := c.Status(); st.Core != model.CoreStopped {
		t.Fatalf("status = %+v", st)
	}

	go func() { done <- c.TestAllDelays() }()
	until("no delay test", func() bool { return h.fake.Proxies().TestTotal > 0 })
	if px := c.Proxies(); px.TestTotal != h.fake.Proxies().TestTotal {
		t.Fatalf("the window sees %d nodes to test", px.TestTotal)
	}
	if err := c.CancelDelayTests(); err != nil {
		t.Fatal(err)
	}
	back(done, app.ErrDelayTestsCancelled)
	px := c.Proxies()
	if px.TestDone != 0 || px.TestTotal != 0 {
		t.Fatalf("progress = %d/%d", px.TestDone, px.TestTotal)
	}
	for n, p := range px.Proxies {
		if p.Testing {
			t.Fatalf("%s is still being tested", n)
		}
	}
	if p, err := c.SuggestPort(); err != nil || p != h.fake.Settings().MixedPort+1 {
		t.Fatalf("SuggestPort = %d, %v", p, err)
	}
}
