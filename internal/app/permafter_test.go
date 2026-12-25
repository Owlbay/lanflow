package app

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
)

// onGiven has h do after when id comes.
func onGiven(h *harness, id Permission, after permAfter) { h.s.d.permGiven[id] = after }

// opAfter has h do after once op is done.
func opAfter(h *harness, op PermissionOp, after permAfter) {
	o := h.s.d.permOps[op]
	o.after = after
	h.s.d.permOps[op] = o
}

func count(n *atomic.Int32) permAfter {
	return func(context.Context) error { n.Add(1); return nil }
}

// Something in the background sees first that a permission was given in the
// system settings: that is noted, and nothing more. What the user clicked for
// goes on, with its next prompt, when they are back.
func TestBackgroundLookDoesNotResume(t *testing.T) {
	for name, look := range map[string]func(h *harness){
		"schedule": func(h *harness) { _ = h.s.Authorize(OnSchedule, perm.Keychain, Work{}) },
		"agent":    func(h *harness) { _ = h.s.needPermission(perm.Keychain) },
		"skipped":  func(h *harness) { h.s.SkippedForAgent(&AuthError{Permission: perm.Keychain}) },
		"start":    func(h *harness) { h.s.recheckSkipped() },
	} {
		t.Run(name, func(t *testing.T) {
			h, f := permHarness(t, perm.Blocked)
			f.Set(perm.Helper, perm.NotAsked)
			_ = h.s.Authorize(OnSchedule, perm.Keychain, Work{})
			stands(t, h, EvAuthNeeded)
			var finished atomic.Int32
			done := make(chan error, 4)
			_ = h.s.Authorize(FromTray(), perm.Keychain, Work{
				Name: "tun", Done: func(e error) { done <- e },
				Do: func(src Source) error {
					return h.s.Authorize(src, perm.Helper, Work{Name: "tun", Do: func(Source) error { finished.Add(1); return nil }})
				},
			})
			h.s.SetBackground(true)
			f.Set(perm.Keychain, perm.Allowed)
			look(h)
			withdrawn(t, h, EvAuthNeeded)
			time.Sleep(50 * time.Millisecond)
			if len(f.Requests()) != 0 || len(done) != 0 {
				t.Fatalf("prompts %v, resumed %d times", f.Requests(), len(done))
			}
			h.s.SetBackground(false) // it was allowed before this look
			if err := result(t, done); err != nil || finished.Load() != 1 || !slices.Equal(f.Requests(), []Permission{perm.Helper}) {
				t.Fatalf("err = %v, done %d times, prompts %v", err, finished.Load(), f.Requests())
			}
		})
	}
}

// Whoever finds out that a permission was given, the service does what it has
// to, once for each time it comes, and before what needs it.
func TestGivenIsFollowed(t *testing.T) {
	for name, give := range map[string]func(t *testing.T, h *harness, f *perm.Fake){
		"the list": func(t *testing.T, h *harness, f *perm.Fake) { // 待授权 in the settings
			_ = h.s.Authorize(OnSchedule, perm.Keychain, Work{})
			must(t, h.s.RequestPermissions([]Permission{perm.Keychain}))
		},
		"a click": func(t *testing.T, h *harness, f *perm.Fake) {
			must(t, h.s.Authorize(FromTray(), perm.Keychain, Work{}))
		},
		"the system settings": func(t *testing.T, h *harness, f *perm.Fake) {
			f.Set(perm.Keychain, perm.Allowed)
			h.s.recheckPermissions()
		},
		"the background": func(t *testing.T, h *harness, f *perm.Fake) {
			f.Set(perm.Keychain, perm.Allowed)
			must(t, h.s.Authorize(OnSchedule, perm.Keychain, Work{}))
		},
		"many at once": func(t *testing.T, h *harness, f *perm.Fake) {
			f.Set(perm.Keychain, perm.Allowed)
			var wg sync.WaitGroup
			for range 8 {
				wg.Go(func() { _ = h.s.Authorize(OnSync, perm.Keychain, Work{}) })
				wg.Go(h.s.recheckPermissions)
				wg.Go(func() { _ = h.s.needPermission(perm.Keychain) })
			}
			wg.Wait()
		},
	} {
		t.Run(name, func(t *testing.T) {
			h, f := permHarness(t, perm.NotAsked)
			var n atomic.Int32
			onGiven(h, perm.Keychain, count(&n))
			h.s.recheckPermissions()
			for i := range int32(2) { // taken away and given again: again
				give(t, h, f)
				h.s.recheckPermissions()
				_ = h.s.needPermission(perm.Keychain)
				if !waitFor(func() bool { return n.Load() > i }) {
					t.Fatal("not followed")
				}
				time.Sleep(20 * time.Millisecond)
				if n.Load() != i+1 {
					t.Fatalf("followed %d times, want %d", n.Load(), i+1)
				}
				f.Set(perm.Keychain, perm.NotAsked)
				h.s.recheckPermissions()
			}
		})
	}

	// It was there when the service began: that is no change.
	h, f := permHarness(t, perm.Allowed)
	var n atomic.Int32
	onGiven(h, perm.Keychain, count(&n))
	must(t, h.s.Authorize(ByUser(), perm.Keychain, Work{}))
	h.s.recheckPermissions()
	// Nor is it that the system did not tell for a while.
	f.Set(perm.Keychain, perm.Unknown)
	h.s.recheckPermissions()
	f.Set(perm.Keychain, perm.Allowed)
	h.s.recheckPermissions()
	time.Sleep(20 * time.Millisecond)
	if n.Load() != 0 {
		t.Fatalf("followed %d times", n.Load())
	}
	for _, st := range []perm.State{perm.Blocked, perm.Unknown, perm.Allowed} { // but this is
		f.Set(perm.Keychain, st)
		h.s.recheckPermissions()
	}
	if !waitFor(func() bool { return n.Load() == 1 }) {
		t.Fatal("not followed")
	}
}

// What needs the permission begins after what the service does upon it: right
// away, resumed, or in the background. When that fails it does not begin.
func TestGivenComesFirst(t *testing.T) {
	for _, fails := range []error{nil, errors.New("boom")} {
		for name, run := range map[string]func(h *harness, f *perm.Fake, w Work) error{
			"prompt": func(h *harness, _ *perm.Fake, w Work) error { return h.s.Authorize(ByUser(), perm.Keychain, w) },
			"background": func(h *harness, f *perm.Fake, w Work) error {
				_ = h.s.Authorize(OnSchedule, perm.Keychain, w)
				f.Set(perm.Keychain, perm.Allowed)
				return h.s.Authorize(OnSchedule, perm.Keychain, w)
			},
			"resumed": func(h *harness, f *perm.Fake, w Work) error {
				f.Set(perm.Keychain, perm.Blocked)
				done := make(chan error, 1)
				w.Done = func(err error) { done <- err }
				_ = h.s.Authorize(ByUser(), perm.Keychain, w)
				f.Set(perm.Keychain, perm.Allowed)
				h.s.recheckPermissions()
				return <-done
			},
		} {
			h, f := permHarness(t, perm.NotAsked)
			var unlocked atomic.Bool
			onGiven(h, perm.Keychain, func(context.Context) error {
				time.Sleep(20 * time.Millisecond)
				unlocked.Store(true)
				return fails
			})
			ran := false
			err := run(h, f, Work{Name: "update", Do: func(Source) error {
				ran = true
				if !unlocked.Load() {
					t.Errorf("%s: began before", name)
				}
				return nil
			}})
			if err != fails || ran != (fails == nil) {
				t.Fatalf("%s, fails %v: err = %v, ran %v", name, fails, err, ran)
			}
			if st, _ := statusOf(h, perm.Keychain); (st.Problem == "boom") != (fails != nil) {
				t.Fatalf("%s, fails %v: status %+v", name, fails, st)
			}
			f.Set(perm.Keychain, perm.Denied)
			h.s.recheckPermissions()
			if st, _ := statusOf(h, perm.Keychain); st.Problem != "" {
				t.Fatalf("%s: missing again, status %+v", name, st)
			}
		}
	}
}

// An operation done from the list of what is left is done with what follows,
// as from the page of the feature. Something in the background sets off
// neither.
func TestOpIsFollowed(t *testing.T) {
	for _, op := range perm.Ops {
		h, f := permHarness(t, perm.Allowed)
		did := fakeOps(h, f)
		var n atomic.Int32
		opAfter(h, op, func(context.Context) error {
			if did[op].Load() == 0 {
				t.Errorf("%s: followed before it was done", op)
			}
			n.Add(1)
			return nil
		})
		_ = h.s.Prompt(OnSchedule, op)
		st, _ := statusOf(h, op.Permission())
		if len(st.Ops) != 1 || n.Load() != 0 {
			t.Fatalf("%s: left %v, followed %d times", op, st.Ops, n.Load())
		}
		must(t, h.s.RunPermissionOp(st.Ops[0]))
		if n.Load() != 1 {
			t.Fatalf("%s: followed %d times when the call returned", op, n.Load())
		}
		must(t, h.s.RunPermissionOp(op)) // nothing to do any more
		h.s.recheckPermissions()
		if st, _ := statusOf(h, op.Permission()); len(st.Ops) != 0 || n.Load() != 1 {
			t.Fatalf("%s: left %v, followed %d times", op, st.Ops, n.Load())
		}
	}

	// Closed: nothing to follow.
	h, f := permHarness(t, perm.Allowed)
	fakeOps(h, f)
	var n atomic.Int32
	opAfter(h, perm.RemoveHelper, count(&n))
	f.Answer = func(context.Context, Permission) (perm.State, error) { return perm.Dismissed, nil }
	if err := h.s.RunPermissionOp(perm.RemoveHelper); err != ErrAuthCanceled || n.Load() != 0 {
		t.Fatalf("err = %v, followed %d times", err, n.Load())
	}
}

// The user has agreed, and the window closes, or they call it off, before the
// system is through with it: it is done, so what follows is too.
func TestOpIsFollowedWithoutWaiters(t *testing.T) {
	for name, leave := range map[string]func(h *harness, closeWindow func()){
		"window closed": func(_ *harness, closeWindow func()) { closeWindow() },
		"called off":    func(h *harness, _ func()) { _ = h.s.CancelPermission(perm.Helper) },
	} {
		t.Run(name, func(t *testing.T) {
			h, f := permHarness(t, perm.Allowed)
			agreed, finish := make(chan struct{}), make(chan struct{})
			var removed atomic.Bool
			var n atomic.Int32
			h.s.d.permOps[perm.RemoveHelper] = permOp{
				needed: func(context.Context) bool { return !removed.Load() },
				run: func(context.Context) error {
					close(agreed)
					<-finish
					f.Set(perm.Helper, perm.NotAsked)
					removed.Store(true)
					return nil
				},
				after: count(&n),
			}
			window, closeWindow := context.WithCancel(context.Background())
			defer closeWindow()
			c := later(func() error { return h.s.RunPermissionOpFrom(window, perm.RemoveHelper) })
			<-agreed
			leave(h, closeWindow)
			if err := result(t, c); err != ErrAuthCanceled {
				t.Fatalf("err = %v", err)
			}
			close(finish)
			if !waitFor(func() bool { return n.Load() == 1 }) {
				t.Fatal("not followed")
			}
			if _, ok := statusOf(h, perm.Helper); ok {
				t.Fatalf("status %+v", h.s.Permissions())
			}
		})
	}
}

// What follows does not hold the queue up, and its failure is told to who
// waited, and kept for who did not.
func TestFollowOutsideTheQueue(t *testing.T) {
	h, f := permHarness(t, perm.NotAsked)
	f.Set(perm.Helper, perm.Allowed)
	fakeOps(h, f)
	in, out := make(chan struct{}), make(chan error)
	opAfter(h, perm.RegisterCore, func(context.Context) error { close(in); return <-out })
	c := later(func() error { return h.s.RunPermissionOp(perm.RegisterCore) })
	<-in
	must(t, h.s.RequestPermissions([]Permission{perm.Location})) // another prompt meanwhile
	select {
	case err := <-c:
		t.Fatalf("returned before what follows was over: %v", err)
	default:
	}
	boom := errors.New("boom")
	out <- boom
	if err := result(t, c); err != boom {
		t.Fatalf("err = %v", err)
	}
	if st, _ := statusOf(h, perm.Helper); st.Problem != "boom" || len(st.Ops) != 0 {
		t.Fatalf("status %+v", st)
	}
	if !slices.ContainsFunc(h.s.AppLogs(), func(e model.LogEntry) bool { return e.Level == "error" }) {
		t.Fatal("not in the log")
	}
}

// The user has done it while something in the background was still finding
// out that it was needed.
func TestStaleNeeded(t *testing.T) {
	h, f := permHarness(t, perm.Allowed)
	did := fakeOps(h, f)
	in, out := make(chan struct{}), make(chan struct{})
	o := h.s.d.permOps[perm.RegisterCore]
	var held atomic.Bool
	h.s.d.permOps[perm.RegisterCore] = permOp{run: o.run, needed: func(context.Context) bool {
		need := did[perm.RegisterCore].Load() == 0
		if held.CompareAndSwap(false, true) {
			close(in)
			<-out
		}
		return need
	}}
	c := later(func() error { return h.s.Prompt(OnSchedule, perm.RegisterCore) })
	<-in
	must(t, h.s.RunPermissionOp(perm.RegisterCore))
	close(out)
	_ = result(t, c)
	if st, _ := statusOf(h, perm.Helper); len(st.Ops) != 0 {
		t.Fatalf("still left: %+v", st)
	}
}

// Another core is wanted while the prompt for the first is there: that one is
// left to do, and who clicked for it gets a prompt of their own.
func TestOpForAnother(t *testing.T) {
	for _, calledOff := range []bool{false, true} {
		h, f := permHarness(t, perm.Allowed)
		var target, registered atomic.Value
		target.Store("A")
		registered.Store("")
		var n atomic.Int32
		h.s.d.permOps[perm.RegisterCore] = permOp{
			needed: func(context.Context) bool { return registered.Load() != target.Load() },
			run: func(ctx context.Context) error {
				want := target.Load()
				err := f.Do(ctx, perm.RegisterCore)
				if err == nil {
					registered.Store(want)
				}
				return err
			},
			after: count(&n),
		}
		p := holdPrompts(f)
		p.stuck = true
		op := Permission(perm.RegisterCore)
		a := later(func() error { return h.s.Prompt(ByUser(), perm.RegisterCore) })
		p.wait(t, op)
		if calledOff {
			must(t, h.s.CancelPermission(perm.Helper))
			if err := result(t, a); err != ErrAuthCanceled {
				t.Fatalf("err = %v", err)
			}
		}
		target.Store("B")
		_ = h.s.Prompt(OnSchedule, perm.RegisterCore)
		b := later(func() error { return h.s.Prompt(ByUser(), perm.RegisterCore) })
		if !waitFor(func() bool {
			h.s.perms.mu.Lock()
			defer h.s.perms.mu.Unlock()
			q := h.s.perms.asks[askKey{perm.Helper, perm.RegisterCore}]
			return q != nil && (calledOff || len(q.waiters) == 2)
		}) {
			t.Fatal("the second click does not wait")
		}
		p.answer <- perm.Allowed
		if !calledOff {
			must(t, result(t, a))
		}
		p.wait(t, op)
		if st, _ := statusOf(h, perm.Helper); !slices.Contains(st.Ops, perm.RegisterCore) || !st.Waiting || registered.Load() != "A" {
			t.Fatalf("registered %v, status %+v", registered.Load(), st)
		}
		p.answer <- perm.Allowed
		must(t, result(t, b))
		if st, _ := statusOf(h, perm.Helper); len(st.Ops) != 0 || registered.Load() != "B" || n.Load() != 2 || len(f.Requests()) != 2 {
			t.Fatalf("registered %v, followed %d times, prompts %v, status %+v", registered.Load(), n.Load(), f.Requests(), st)
		}
	}
}

// Somebody else clicked for the same thing meanwhile: it is one prompt, and
// they do not get another.
func TestOpJoined(t *testing.T) {
	h, f := permHarness(t, perm.Allowed)
	fakeOps(h, f)
	p := holdPrompts(f)
	a := later(func() error { return h.s.Prompt(ByUser(), perm.RegisterCore) })
	p.wait(t, Permission(perm.RegisterCore))
	b := later(func() error { return h.s.RunPermissionOp(perm.RegisterCore) })
	if !waitFor(func() bool {
		h.s.perms.mu.Lock()
		defer h.s.perms.mu.Unlock()
		return len(h.s.perms.open.waiters) == 2
	}) {
		t.Fatal("the second click does not wait")
	}
	p.answer <- perm.Allowed
	must(t, result(t, a))
	must(t, result(t, b))
	if len(f.Requests()) != 1 {
		t.Fatalf("prompts %v", f.Requests())
	}
}

// The window closes after the password, and the installation goes through:
// how it stands is found out, and followed.
func TestGivenThoughTakenBack(t *testing.T) {
	h, f := permHarness(t, perm.NotAsked)
	var n atomic.Int32
	onGiven(h, perm.Helper, count(&n))
	agreed := make(chan struct{})
	f.Answer = func(ctx context.Context, id Permission) (perm.State, error) {
		close(agreed)
		<-ctx.Done()
		f.Set(id, perm.Allowed)
		return "", ctx.Err()
	}
	window, closeWindow := context.WithCancel(context.Background())
	c := later(func() error { return h.s.RequestPermissionsFrom(window, []Permission{perm.Helper}) })
	<-agreed
	closeWindow()
	if err := result(t, c); err != ErrAuthCanceled {
		t.Fatalf("err = %v", err)
	}
	if !waitFor(func() bool { st, _ := statusOf(h, perm.Helper); return st.State == perm.Allowed && n.Load() == 1 }) {
		t.Fatalf("followed %d times, status %+v", n.Load(), h.s.Permissions())
	}
}

// What failed is over once it goes through, or the feature got there by
// itself; and the user gets no prompt for it.
func TestProblemIsOver(t *testing.T) {
	op, given := askKey{perm.Helper, perm.RegisterCore}, askKey{id: perm.Keychain}
	for _, key := range []askKey{op, given} {
		h, f := permHarness(t, perm.NotAsked)
		f.Set(perm.Helper, perm.Allowed)
		fakeOps(h, f)
		var fails atomic.Value
		fails.Store("switch failed")
		after := func(context.Context) error {
			if s := fails.Load().(string); s != "" {
				return errors.New(s)
			}
			return nil
		}
		opAfter(h, perm.RegisterCore, after)
		onGiven(h, perm.Keychain, after)
		first := func() error { return h.s.RunPermissionOp(perm.RegisterCore) }
		if key == given {
			first = func() error { return h.s.RequestPermissions([]Permission{perm.Keychain}) }
		}
		problem := func(want string) {
			t.Helper()
			h.s.recheckPermissions()
			if st, _ := statusOf(h, key.id); st.Problem != want {
				t.Fatalf("%v: status %+v, want the problem %q", key, st, want)
			}
		}
		if err := first(); err == nil || err.Error() != "switch failed" {
			t.Fatalf("%v: err = %v", key, err)
		}
		must(t, first()) // there is nothing to do for it any more
		problem("switch failed")

		fails.Store("still not")
		if err := h.s.followAgain(key); err == nil || err.Error() != "still not" {
			t.Fatalf("%v: err = %v", key, err)
		}
		problem("still not")
		fails.Store("")
		must(t, h.s.followAgain(key))
		problem("")

		fails.Store("again")
		_ = h.s.followAgain(key)
		problem("again")
		h.s.followSettled(key)
		problem("")
		if len(f.Requests()) != 1 {
			t.Fatalf("%v: prompts %v", key, f.Requests())
		}
	}
	h, _ := permHarness(t, perm.Allowed)
	must(t, h.s.followAgain(op)) // nothing follows it
	must(t, h.s.followAgain(given))
}

// It has its turn behind the one that is not over.
func TestFollowAgainWaits(t *testing.T) {
	h, f := permHarness(t, perm.Allowed)
	fakeOps(h, f)
	var running, most, n atomic.Int32
	in, out := make(chan struct{}, 3), make(chan struct{})
	opAfter(h, perm.RegisterCore, func(context.Context) error {
		if r := running.Add(1); r > most.Load() {
			most.Store(r)
		}
		defer running.Add(-1)
		n.Add(1)
		in <- struct{}{}
		<-out
		return nil
	})
	a := later(func() error { return h.s.RunPermissionOp(perm.RegisterCore) })
	<-in
	b := later(func() error { return h.s.followAgain(askKey{perm.Helper, perm.RegisterCore}) })
	time.Sleep(50 * time.Millisecond)
	if len(b) != 0 || n.Load() != 1 {
		t.Fatalf("began %d times", n.Load())
	}
	close(out)
	must(t, result(t, a))
	must(t, result(t, b))
	if most.Load() != 1 || n.Load() != 2 {
		t.Fatalf("%d at once, %d times", most.Load(), n.Load())
	}
}

// The permission is taken away: with it go the problems of its operations,
// but not that of the operation that took it away.
func TestProblemsOfWhatIsGone(t *testing.T) {
	h, f := permHarness(t, perm.Allowed)
	fakeOps(h, f)
	fail := func(context.Context) error { return errors.New("boom") }
	opAfter(h, perm.RegisterCore, fail)
	opAfter(h, perm.RemoveHelper, fail)
	opAfter(h, perm.RemoveCertificate, fail)
	_ = h.s.RunPermissionOp(perm.RegisterCore)
	_ = h.s.RunPermissionOp(perm.RemoveCertificate)
	f.Set(perm.Helper, perm.NotAsked)
	h.s.recheckPermissions()
	if st, ok := statusOf(h, perm.Helper); ok {
		t.Fatalf("still listed: %+v", st)
	}
	if st, _ := statusOf(h, perm.Certificate); st.Problem != "boom" {
		t.Fatalf("another permission: %+v", st)
	}
	f.Set(perm.Helper, perm.Allowed)
	h.s.recheckPermissions()
	if st, _ := statusOf(h, perm.Helper); st.Problem != "" {
		t.Fatalf("back: %+v", st)
	}

	h.s.d.permOps[perm.RemoveHelper] = permOp{
		needed: func(context.Context) bool { return h.s.d.perms.Query(context.Background(), perm.Helper).Given() },
		run:    func(context.Context) error { f.Set(perm.Helper, perm.NotAsked); return nil },
		after:  fail,
	}
	_ = h.s.RunPermissionOp(perm.RemoveHelper)
	h.s.recheckPermissions()
	if st, _ := statusOf(h, perm.Helper); st.Problem != "boom" {
		t.Fatalf("removed, but not what follows: %+v", st)
	}
}

// The permission is taken away while the service still does what it has to
// upon it: that this fails is no news.
func TestTakenAwayWhileFollowing(t *testing.T) {
	h, f := permHarness(t, perm.Blocked)
	in, out := make(chan struct{}, 2), make(chan error)
	onGiven(h, perm.Keychain, func(context.Context) error { in <- struct{}{}; return <-out })
	var n atomic.Int32
	_ = h.s.Authorize(FromTray(), perm.Keychain, Work{Name: "x", Do: func(Source) error { n.Add(1); return nil }})
	f.Set(perm.Keychain, perm.Allowed)
	h.s.recheckPermissions()
	<-in
	f.Set(perm.Keychain, perm.Blocked)
	h.s.recheckPermissions()
	out <- errors.New("boom")
	time.Sleep(50 * time.Millisecond)
	if st, _ := statusOf(h, perm.Keychain); st.Problem != "" || n.Load() != 0 {
		t.Fatalf("done %d times, status %+v", n.Load(), st)
	}
	f.Set(perm.Keychain, perm.Allowed) // and what was clicked waits on
	h.s.recheckPermissions()
	<-in
	out <- nil
	if !waitFor(func() bool { return n.Load() == 1 }) {
		t.Fatal("not resumed")
	}
}

// It is given again before the service is through with the first time: only
// how the last one ends counts for what was clicked.
func TestGivenAgainWhileFollowing(t *testing.T) {
	h, f := permHarness(t, perm.Blocked)
	in, out := make(chan struct{}, 2), make(chan error)
	onGiven(h, perm.Keychain, func(context.Context) error { in <- struct{}{}; return <-out })
	done := make(chan error, 2)
	_ = h.s.Authorize(FromTray(), perm.Keychain, Work{
		Name: "x", Do: func(Source) error { return nil }, Done: func(err error) { done <- err },
	})
	for _, st := range []perm.State{perm.Allowed, perm.Blocked, perm.Allowed} {
		f.Set(perm.Keychain, st)
		h.s.recheckPermissions()
	}
	<-in
	out <- errors.New("boom")
	<-in
	select {
	case err := <-done:
		t.Errorf("resumed before the last one: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	out <- nil
	if err := result(t, done); err != nil {
		t.Fatal(err)
	}
}

// While what was clicked for waits for what the service does first, the page
// may close, the user click again, or another look come.
func TestResumeWaits(t *testing.T) {
	for name, c := range map[string]struct {
		meanwhile   func(h *harness, open *atomic.Bool, again func())
		first, more int32 // times the first click is done, and the later one
	}{
		"nothing":       {func(*harness, *atomic.Bool, func()) {}, 1, 0},
		"page closed":   {func(_ *harness, open *atomic.Bool, _ func()) { open.Store(false) }, 0, 0},
		"clicked again": {func(_ *harness, _ *atomic.Bool, again func()) { again() }, 0, 1},
		"looked again": {func(h *harness, _ *atomic.Bool, _ func()) {
			for range 5 {
				h.s.recheckPermissions()
			}
		}, 1, 0},
	} {
		t.Run(name, func(t *testing.T) {
			h, f := permHarness(t, perm.Blocked)
			in, out := make(chan struct{}), make(chan struct{})
			onGiven(h, perm.Keychain, func(context.Context) error { close(in); <-out; return nil })
			var first, more atomic.Int32
			var open atomic.Bool
			open.Store(true)
			work := func(n *atomic.Int32) Work {
				return Work{Name: "update s1", PageOpen: open.Load, Do: func(Source) error { n.Add(1); return nil }}
			}
			_ = h.s.Authorize(ByUser(), perm.Keychain, work(&first))
			f.Set(perm.Keychain, perm.Allowed)
			h.s.recheckPermissions()
			<-in
			var second chan error
			c.meanwhile(h, &open, func() {
				second = make(chan error, 1)
				go func() { second <- h.s.Authorize(ByUser(), perm.Keychain, work(&more)) }()
				time.Sleep(50 * time.Millisecond)
			})
			close(out)
			if second != nil {
				must(t, <-second)
			}
			waitFor(func() bool { return first.Load() >= c.first && more.Load() >= c.more })
			time.Sleep(50 * time.Millisecond)
			h.s.recheckPermissions()
			time.Sleep(20 * time.Millisecond)
			if first.Load() != c.first || more.Load() != c.more {
				t.Fatalf("done %d and %d times, want %d and %d", first.Load(), more.Load(), c.first, c.more)
			}
		})
	}
}

// What the service does first fails, at once, or before the user is back:
// what they clicked for does not begin, and hears why.
func TestResumeAfterFailure(t *testing.T) {
	boom := errors.New("boom")
	for _, before := range []bool{false, true} {
		for range 50 {
			h, f := permHarness(t, perm.Blocked)
			onGiven(h, perm.Keychain, func(context.Context) error { return boom })
			done := make(chan error, 1)
			var did atomic.Bool
			_ = h.s.Authorize(FromTray(), perm.Keychain, Work{
				Name: "update", Done: func(err error) { done <- err },
				Do: func(Source) error { did.Store(true); return nil },
			})
			f.Set(perm.Keychain, perm.Allowed)
			if before {
				_ = h.s.Authorize(OnSchedule, perm.Keychain, Work{})
			}
			h.s.recheckPermissions()
			if err := result(t, done); err != boom || did.Load() {
				t.Fatalf("failed before %v: err = %v, done %v", before, err, did.Load())
			}
		}
	}
}

// The operation is done, and the service still finds out how the permission
// stands: another click for it waits for what follows, too.
func TestDoneBeforeFollowed(t *testing.T) {
	h, f := permHarness(t, perm.Allowed)
	did := fakeOps(h, f)
	in, out := make(chan struct{}), make(chan struct{})
	var once sync.Once
	h.s.d.perms[perm.Helper] = queryHook{h.s.d.perms[perm.Helper], func() {
		if did[perm.RegisterCore].Load() > 0 {
			once.Do(func() { close(in); <-out })
		}
	}}
	var n atomic.Int32
	opAfter(h, perm.RegisterCore, count(&n))
	a := later(func() error { return h.s.RunPermissionOp(perm.RegisterCore) })
	<-in
	b := later(func() error { return h.s.RunPermissionOp(perm.RegisterCore) })
	time.Sleep(50 * time.Millisecond)
	if len(b) != 0 {
		t.Fatal("returned before what follows")
	}
	close(out)
	must(t, result(t, a))
	must(t, result(t, b))
	if n.Load() != 1 {
		t.Fatalf("followed %d times", n.Load())
	}
}

type queryHook struct {
	perm.Item
	before func()
}

func (i queryHook) Query(ctx context.Context) perm.State { i.before(); return i.Item.Query(ctx) }
