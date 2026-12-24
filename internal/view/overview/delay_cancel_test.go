package overview

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/view/env/envtest"
)

// TestAllDelaysCancelled: a test started here and stopped on another page,
// while others that were started there went on, gets no notification: its
// counts would be of the results from before.
func TestAllDelaysCancelled(t *testing.T) {
	api := fake.NewInstant()
	api.Delay = 30 * time.Second
	e, r := testEnv(api)
	a := envtest.NewAsync(e)
	p := New(e)
	tt := ui.NewTester(a.View(p.View), 1100, 760)
	p.testAllDelays()
	other := make(chan error, 1)
	go func() { other <- api.TestAllDelays() }() // 代理, the same 9 nodes
	for end := time.Now().Add(5 * time.Second); api.Proxies().TestTotal != 18; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%d nodes are tested", api.Proxies().TestTotal)
		}
	}
	if err := api.CancelDelayTests(); err != nil {
		t.Fatal(err)
	}
	if err := <-other; err != app.ErrDelayTestsCancelled {
		t.Fatalf("the other page's test returned %v", err)
	}
	a.Settle(tt.Frame)
	if len(r.toasts) != 0 || !tt.HasText("全部测速") {
		t.Errorf("toasts %q, texts %q", r.toasts, tt.Texts())
	}
}
