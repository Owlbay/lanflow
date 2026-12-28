package app

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"

	"lanflow/internal/platform/perm"
)

// What goes on while the user is asked: several permissions for one thing,
// windows that close, prompts that cannot be taken back, looks that overtake
// each other.

// slowItem holds the look that begins next until the test lets it return. It
// says what the system said when it began.
type slowItem struct {
	perm.Item
	first   *atomic.Bool
	in, out chan struct{}
}

func (i slowItem) Query(ctx context.Context) perm.State {
	st := i.Item.Query(ctx)
	if i.first.CompareAndSwap(true, false) {
		i.in <- struct{}{}
		<-i.out
	}
	return st
}

func slowLook(h *harness, id Permission) slowItem {
	it := slowItem{h.s.d.perms[id], new(atomic.Bool), make(chan struct{}), make(chan struct{})}
	it.first.Store(true)
	h.s.d.perms[id] = it
	return it
}

// The user gives the first of two permissions in the system settings and
// comes back: the thing goes on to the second and is done.
func TestResumeWithTwoPermissions(t *testing.T) {
	for _, second := range []perm.State{perm.Allowed, perm.NotAsked} {
		for name, from := range map[string]func() Source{"tray": FromTray, "window": ByUser} {
			t.Run(name+"/"+string(second), func(t *testing.T) {
				h, f := permHarness(t, perm.Blocked)
				f.Set(perm.Helper, second)
				var finished atomic.Int32
				done := make(chan error, 4)
				err := h.s.Authorize(from(), perm.Keychain, Work{
					Name: "tun", Done: func(e error) { done <- e },
					Do: func(src Source) error {
						return h.s.Authorize(src, perm.Helper, Work{Name: "tun", Do: func(Source) error { finished.Add(1); return nil }})
					},
				})
				if !errors.Is(err, ErrAuthNeeded) || finished.Load() != 0 {
					t.Fatalf("err = %v, done %d times", err, finished.Load())
				}
				f.Set(perm.Keychain, perm.Allowed)
				h.s.recheckPermissions()
				if err := result(t, done); err != nil || finished.Load() != 1 {
					t.Fatalf("resumed: %v, done %d times", err, finished.Load())
				}
				want := []Permission{perm.Helper}
				if second == perm.Allowed {
					want = nil
				}
				if !slices.Equal(f.Requests(), want) {
					t.Fatalf("prompts %v, want %v", f.Requests(), want)
				}
			})
		}
	}
}

// A click whose prompt was turned down still does what needs no prompt.
func TestEndedClickWithPermission(t *testing.T) {
	h, f := permHarness(t, perm.NotAsked)
	f.Set(perm.Helper, perm.Allowed)
	f.Answer = func(context.Context, Permission) (perm.State, error) { return perm.Dismissed, nil }
	src := ByUser()
	if err := h.s.Authorize(src, perm.Keychain, mustNotRun(t)); err != ErrAuthCanceled {
		t.Fatalf("err = %v", err)
	}
	ran := false
	if err := h.s.Authorize(src, perm.Helper, Work{Do: func(Source) error { ran = true; return nil }}); err != nil || !ran {
		t.Fatalf("ran %v, %v", ran, err)
	}
}

// The window is closed: what it asked for goes out of the queue, and what
// follows does not come. A prompt that stays on the screen is only noted.
func TestWindowGone(t *testing.T) {
	for _, stuck := range []bool{false, true} {
		h, f := permHarness(t, perm.NotAsked)
		delete(h.s.d.permOps, perm.RemoveCertificate)
		p := holdPrompts(f)
		p.stuck = stuck
		window, closeWindow := context.WithCancel(context.Background())
		a := later(func() error { return h.s.RequestPermissionsFrom(window, []Permission{perm.Keychain, perm.Helper}) })
		p.wait(t, perm.Keychain)
		b := later(func() error { return h.s.RequestPermissionsFrom(window, []Permission{perm.Location}) })
		c := later(func() error { return h.s.RunPermissionOpFrom(window, perm.RemoveCertificate) })
		tray := later(func() error { return h.s.Authorize(FromTray(), perm.VPN, Work{}) })
		if e, ok := AuthNeeded(result(t, c)); !ok || e.State != perm.Unsupported {
			t.Fatalf("an operation this service does not have: %v", e)
		}
		if !waitFor(func() bool {
			x, _ := statusOf(h, perm.Location)
			y, _ := statusOf(h, perm.VPN)
			return x.Waiting && y.Waiting
		}) {
			t.Fatalf("status %+v", h.s.Permissions())
		}
		closeWindow()
		if x, y := result(t, a), result(t, b); x != ErrAuthCanceled || y != ErrAuthCanceled {
			t.Fatalf("err = %v, %v", x, y)
		}
		for _, id := range []Permission{perm.Keychain, perm.Location} {
			if st, _ := statusOf(h, id); st.Waiting {
				t.Fatalf("%s still waits: %+v", id, st)
			}
		}
		if stuck {
			p.answer <- perm.Allowed // late
		}
		p.wait(t, perm.VPN) // of the tray, which no window has to do with
		if st, _ := statusOf(h, perm.Keychain); stuck && st.State != perm.Allowed {
			t.Fatalf("the late answer was not noted: %+v", st)
		}
		p.answer <- perm.Allowed
		if err := result(t, tray); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(f.Requests(), []Permission{perm.Keychain, perm.VPN}) || f.MostAtOnce() != 1 {
			t.Fatalf("prompts %v, %d at once", f.Requests(), f.MostAtOnce())
		}
		// Nothing prompts for a window that is gone already.
		if err := h.s.RequestPermissionsFrom(window, []Permission{perm.Helper}); err != ErrAuthCanceled || len(f.Requests()) != 2 {
			t.Fatalf("err = %v, prompts %v", err, f.Requests())
		}
	}
}

// The user calls a prompt off in Lanflow, clicks again while it is still
// there, and closes it: that was the answer to the second click.
func TestStuckPromptClosed(t *testing.T) {
	h, f := permHarness(t, perm.NotAsked)
	p := holdPrompts(f)
	p.stuck = true
	first := later(func() error { return h.s.Authorize(ByUser(), perm.Keychain, mustNotRun(t)) })
	p.wait(t, perm.Keychain)
	must(t, h.s.CancelPermission(perm.Keychain))
	_ = result(t, first)
	again := later(func() error { return h.s.Authorize(ByUser(), perm.Keychain, mustNotRun(t)) })
	if !waitFor(func() bool { st, _ := statusOf(h, perm.Keychain); return st.Waiting }) {
		t.Fatal("the second click does not wait")
	}
	p.answer <- perm.Dismissed
	if err := result(t, again); err != ErrAuthCanceled || len(f.Requests()) != 1 {
		t.Fatalf("err = %v, prompts %v", err, f.Requests())
	}
	// A click after that is a new one.
	third := later(func() error { return h.s.Authorize(ByUser(), perm.Keychain, Work{}) })
	p.wait(t, perm.Keychain)
	p.answer <- perm.Allowed
	if err := result(t, third); err != nil {
		t.Fatal(err)
	}
}

// Taking the prompt back is not the user's answer: a click since then gets
// one of its own.
func TestPromptTakenBack(t *testing.T) {
	h, f := permHarness(t, perm.NotAsked)
	gone := make(chan struct{})
	shown := make(chan struct{}, 2)
	var n atomic.Int32
	f.Answer = func(ctx context.Context, _ Permission) (perm.State, error) {
		shown <- struct{}{}
		if n.Add(1) == 1 {
			<-ctx.Done()
			<-gone // it takes the system a moment
			return "", ctx.Err()
		}
		return perm.Allowed, nil
	}
	first := later(func() error { return h.s.Authorize(ByUser(), perm.Keychain, mustNotRun(t)) })
	<-shown
	must(t, h.s.CancelPermission(perm.Keychain))
	_ = result(t, first)
	again := later(func() error { return h.s.Authorize(ByUser(), perm.Keychain, Work{}) })
	if !waitFor(func() bool { st, _ := statusOf(h, perm.Keychain); return st.Waiting }) {
		t.Fatal("the second click does not wait")
	}
	close(gone)
	if err := result(t, again); err != nil || len(f.Requests()) != 2 || f.MostAtOnce() != 1 {
		t.Fatalf("err = %v, prompts %v, %d at once", err, f.Requests(), f.MostAtOnce())
	}
}

// Calling it off counts from the click on, not only from the prompt.
func TestCancelDuringLook(t *testing.T) {
	for _, st := range []perm.State{perm.NotAsked, perm.Allowed} {
		h, f := permHarness(t, st)
		it := slowLook(h, perm.Keychain)
		c := later(func() error { return h.s.Authorize(ByUser(), perm.Keychain, mustNotRun(t)) })
		<-it.in
		must(t, h.s.CancelPermission(perm.Keychain))
		it.out <- struct{}{}
		if err := result(t, c); err != ErrAuthCanceled || len(f.Requests()) != 0 {
			t.Fatalf("%s: err = %v, prompts %v", st, err, f.Requests())
		}
	}

	// One click for two at once: the first is called off while the system is
	// asked how the second stands.
	h, f := permHarness(t, perm.NotAsked)
	p := holdPrompts(f)
	it := slowLook(h, perm.Helper)
	src := ByUser()
	a := later(func() error { return h.s.Authorize(src, perm.Keychain, mustNotRun(t)) })
	p.wait(t, perm.Keychain)
	b := later(func() error { return h.s.Authorize(src, perm.Helper, mustNotRun(t)) })
	<-it.in
	must(t, h.s.CancelPermission(perm.Keychain))
	it.out <- struct{}{}
	if x, y := result(t, a), result(t, b); x != ErrAuthCanceled || y != ErrAuthCanceled || len(f.Requests()) != 1 {
		t.Fatalf("err = %v, %v, prompts %v", x, y, f.Requests())
	}
}

// A look that began earlier and returns later knows less.
func TestLooksOvertake(t *testing.T) {
	h, f := permHarness(t, perm.NotAsked)
	it := slowLook(h, perm.Keychain)
	ran := make(chan struct{}, 1)
	c := later(func() error {
		return h.s.Authorize(OnSchedule, perm.Keychain, Work{Do: func(Source) error { ran <- struct{}{}; return nil }})
	})
	<-it.in
	f.Set(perm.Keychain, perm.Allowed)
	h.s.recheckPermissions()
	it.out <- struct{}{}
	if err := result(t, c); err != nil || len(ran) != 1 {
		t.Fatalf("err = %v, done %d times", err, len(ran))
	}
	if st, _ := statusOf(h, perm.Keychain); st.State != perm.Allowed || st.Pending {
		t.Fatalf("status %+v", st)
	}

	// The same with the answer to a prompt.
	h, _ = permHarness(t, perm.NotAsked)
	it = slowLook(h, perm.VPN)
	c = later(func() error { return h.s.Authorize(OnSchedule, perm.VPN, Work{}) })
	<-it.in
	if err := h.s.Authorize(ByUser(), perm.VPN, Work{}); err != nil {
		t.Fatal(err)
	}
	it.out <- struct{}{}
	if err := result(t, c); err != nil {
		t.Fatalf("err = %v", err)
	}
	if st, _ := statusOf(h, perm.VPN); st.State != perm.Allowed || st.Pending {
		t.Fatalf("status %+v", st)
	}
}

// What the user cannot give any more is not left for them; nor is anything
// done with it.
func TestSkippedThenRestricted(t *testing.T) {
	for _, st := range []perm.State{perm.Restricted, perm.Unsupported} {
		h, f := permHarness(t, perm.Blocked)
		_ = h.s.Authorize(ByUser(), perm.Location, mustNotRun(t))
		_ = h.s.Authorize(OnSchedule, perm.Location, mustNotRun(t))
		stands(t, h, EvAuthNeeded)
		f.Set(perm.Location, st)
		h.s.recheckPermissions()
		withdrawn(t, h, EvAuthNeeded)
		if p, ok := statusOf(h, perm.Location); p.Pending || ok != (st == perm.Restricted) {
			t.Fatalf("%s: listed %v, %+v", st, ok, p)
		}
	}
}

// A system that does not ask for a permission does the thing, and has nothing
// to show in the settings. One that lacks the feature does not.
func TestNotNeeded(t *testing.T) {
	h := newHarness(t, nil)
	h.s.d.perms = perm.Items{}
	for _, src := range []Source{ByUser(), FromTray(), AtStart, ByAgent} {
		ran := false
		if err := h.s.Authorize(src, perm.Keychain, Work{Do: func(Source) error { ran = true; return nil }}); err != nil || !ran {
			t.Fatalf("%s: ran %v, %v", src.kind, ran, err)
		}
	}
	must(t, h.s.needPermission(perm.VPN))
	must(t, h.s.RequestPermissions(perm.All))
	h.s.recheckPermissions()
	if ps := h.s.Permissions(); len(ps) != 0 {
		t.Fatalf("listed %+v", ps)
	}

	h, f := permHarness(t, perm.Unsupported)
	for _, src := range []Source{ByUser(), AtStart} {
		if e, ok := AuthNeeded(h.s.Authorize(src, perm.VPN, mustNotRun(t))); !ok || e.State != perm.Unsupported || e.CanAsk() {
			t.Fatalf("%s: %+v", src.kind, e)
		}
	}
	if ps := h.s.Permissions(); len(ps) != 0 || len(f.Requests()) != 0 {
		t.Fatalf("listed %+v, prompts %v", ps, f.Requests())
	}
}
