package app_test

import (
	"errors"
	"testing"
	"time"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/platform/helper"
	"lanflow/internal/platform/perm"
	"lanflow/internal/rpc/rpctest"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// tunWindow is a window of a process of its own. asked has the yes of each of
// its questions.
type tunWindow struct {
	*env.Env
	async *envtest.Async

	asked []func()
	told  []error
	bad   []string
}

func newTUNWindow(t *testing.T, srv *rpctest.Server) *tunWindow {
	t.Helper()
	c, err := srv.Dial("ui", false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	w := &tunWindow{Env: &env.Env{API: c, Kit: env.Basic(), Mac: true}}
	w.Confirm = func(_, _, _ string, _ bool, onOK func()) { w.asked = append(w.asked, onOK) }
	w.Toast = func(msg string, _ bool) { w.bad = append(w.bad, msg) }
	w.async = envtest.NewAsync(w.Env)
	return w
}

func (w *tunWindow) turnOn() {
	env.SetTUN(w.Env, true, func(err error) { w.told = append(w.told, err) })
}

func (w *tunWindow) until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		w.async.Drain()
		if ok() {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("not %s: asked %d times, told %v, %q", what, len(w.asked), w.told, w.bad)
		}
	}
}

func (w *tunWindow) busy() bool { _, busy := w.TUNTurning(); return busy }

// The window and the tray's panel, two processes with an Env each: whatever
// is clicked in both, one prompt for the helper is on the screen, and it is
// installed once.
func TestHelperInstalledOnceForTwoWindows(t *testing.T) {
	svc, shown, answer, installs := app.ServiceWithHelper(t)
	srv := rpctest.StartAPI(t, nil, func(*fake.Fake) app.API { return svc })
	a, b, c := newTUNWindow(t, srv), newTUNWindow(t, srv), newTUNWindow(t, srv)

	// Both have our question up, and the user says yes to both.
	for _, w := range []*tunWindow{a, b} {
		w.turnOn()
		w.until(t, "asked", func() bool { return len(w.asked) == 1 })
	}
	a.asked[0]()
	<-shown
	b.asked[0]()
	b.until(t, "waiting", b.busy)
	// One that comes later sees it from the service, and does nothing.
	c.until(t, "told by the service", c.busy)
	if n := c.TUNNote("", nil); !n.Waiting {
		t.Errorf("the third window says %+v", n)
	}
	c.turnOn()
	if err := svc.SetTUN(true); err != app.ErrTUNChanging { // of one that has not heard of it
		t.Errorf("SetTUN meanwhile: %v", err)
	}
	time.Sleep(50 * time.Millisecond) // for another prompt to come
	c.async.Drain()
	if len(c.asked) != 0 || len(shown) != 0 {
		t.Fatalf("the third window asked %d times, %d more prompts", len(c.asked), len(shown))
	}

	// Turned down: nothing is told, and both can try again.
	answer <- helper.ErrCanceled
	for _, w := range []*tunWindow{a, b, c} {
		w.until(t, "over", func() bool { return !w.busy() })
		if len(w.told) != 0 || len(w.bad) != 0 {
			t.Fatalf("told %v, %q", w.told, w.bad)
		}
	}
	if svc.Settings().TUN || installs() != 0 {
		t.Fatal("something was done")
	}

	// It fails: the same, but that whoever asked hears why.
	b.turnOn()
	b.until(t, "asked again", func() bool { return len(b.asked) == 2 })
	b.asked[1]()
	<-shown
	answer <- errors.New("boom")
	b.until(t, "told", func() bool { return len(b.told) == 1 })
	if b.told[0] == nil {
		t.Fatal("no failure")
	}

	// Again from both, and now it goes through.
	for _, w := range []*tunWindow{a, b} {
		n := len(w.asked)
		w.until(t, "free", func() bool { return !w.busy() })
		w.turnOn()
		w.until(t, "asked once more", func() bool { return len(w.asked) == n+1 })
	}
	a.asked[1]()
	<-shown
	b.asked[2]()
	b.until(t, "waiting", b.busy)
	answer <- nil
	for _, w := range []*tunWindow{a, b} {
		w.until(t, "on", func() bool { return !w.busy() && w.API.Status().TUNAvailable && svc.Settings().TUN })
	}
	// A question that was still open is answered by now: nothing to do.
	if err := b.API.RequestPermissions([]app.Permission{perm.Helper}); err != nil {
		t.Error(err)
	}
	if len(shown) != 0 || installs() != 1 {
		t.Fatalf("%d more prompts, installed %d times", len(shown), installs())
	}
	for _, p := range svc.Permissions() {
		if p.ID == perm.Helper && (p.Waiting || !p.State.Given()) {
			t.Errorf("%+v", p)
		}
	}
}
