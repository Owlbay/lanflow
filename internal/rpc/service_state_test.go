package rpc_test

import (
	"testing"
	"time"

	"lanflow/internal/app"
	"lanflow/internal/app/remote"
	"lanflow/internal/model"
	"lanflow/internal/rpc"
)

// TestAllDelaysCancelled: the window that tests all nodes is told that the
// test was stopped from elsewhere, with the very error of package app.
func TestAllDelaysCancelled(t *testing.T) {
	h := start(t, nil)
	h.fake.Delay = 30 * time.Second
	c, other := h.dial(t, "ui", false), h.dial(t, rpc.KindCtl, false)
	for name, call := range map[string]struct {
		test func() error
		want error
	}{
		"TestAllDelays":  {c.TestAllDelays, app.ErrDelayTestsCancelled},
		"TestGroupDelay": {func() error { return c.TestGroupDelay("节点选择") }, nil},
		"TestProxyDelay": {func() error { return c.TestProxyDelay("香港 01") }, nil},
	} {
		done := make(chan error, 1)
		go func() { done <- call.test() }()
		eventually(t, name+" is not under way", func() bool { return h.fake.Proxies().TestTotal > 0 })
		if err := other.CancelDelayTests(); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-done:
			if err != call.want {
				t.Errorf("%s returned %v (%T), want %v", name, err, err, call.want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s goes on", name)
		}
	}
}

// TestTUNChanging: while one program switches TUN, the window sees where that
// goes and its own call is refused with the very error of package app.
func TestTUNChanging(t *testing.T) {
	h := start(t, nil)
	if err := h.fake.InstallTUNHelper(); err != nil {
		t.Fatal(err)
	}
	h.fake.Delay = time.Second
	window := h.window(t)
	done := make(chan error, 1)
	go func() { done <- h.fake.SetTUN(true) }()
	eventually(t, "the window does not see the change", func() bool { return window.Status().TUNChanging == "on" })
	if err := window.SetTUN(false); err != app.ErrTUNChanging {
		t.Errorf("a second SetTUN returned %v (%T), want ErrTUNChanging", err, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	var st model.Status
	eventually(t, "the window still sees the change", func() bool { st = window.Status(); return st.TUNChanging == "" })
	if !st.TUN {
		t.Error("TUN is off")
	}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal(what)
		}
	}
}

// window connects as the window's process does: reads come from its cache
// until an event of their topic.
func (h *harness) window(t *testing.T) *remote.Client {
	t.Helper()
	c, err := remote.Dial(t.Context(), remote.Options{DataDir: h.dir, Client: rpc.KindUI, Version: "test", Cache: true, Incremental: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.OnChange(func(app.Topic) {})
	return c
}
