package app

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"

	"lanflow/internal/platform/perm"
)

// fakeOps has h do every operation on the system of f, once each.
func fakeOps(h *harness, f *perm.Fake) map[PermissionOp]*atomic.Int32 {
	did := map[PermissionOp]*atomic.Int32{}
	for _, op := range perm.Ops {
		n := new(atomic.Int32)
		did[op] = n
		h.s.d.permOps[op] = permOp{
			needed: func(context.Context) bool { return n.Load() == 0 },
			run: func(ctx context.Context) error {
				err := f.Do(ctx, op)
				if err == nil {
					n.Add(1)
				}
				return err
			},
		}
	}
	return did
}

// The permission is given, and the operation prompts nevertheless: only for
// the user, whom the background leaves it to.
func TestOpNeverPromptsInBackground(t *testing.T) {
	for _, src := range []Source{AtStart, OnSchedule, OnSync, ByAgent, {}} {
		h, f := permHarness(t, perm.Allowed)
		did := fakeOps(h, f)
		h.s.TakeNotices()
		for _, op := range perm.Ops {
			for range 2 {
				e, ok := AuthNeeded(h.s.Prompt(src, op))
				if !ok || e.Op != op || e.Permission != op.Permission() || !e.CanAsk() {
					t.Fatalf("%s: %+v", op, e)
				}
			}
			if st, _ := statusOf(h, op.Permission()); !slices.Contains(st.Ops, op) || st.Pending {
				t.Fatalf("%s is not left to the user: %+v", op, st)
			}
		}
		if ns := h.s.TakeNotices(); len(ns) != len(perm.Ops) {
			t.Fatalf("notices %+v", ns)
		}
		h.s.recheckPermissions() // given, but not done
		if n := len(h.s.skippedSubjects()); n != len(perm.Ops) || len(f.Requests()) != 0 {
			t.Fatalf("%d are left, prompts %v", n, f.Requests())
		}
		// The user does one, and another one is over by itself.
		must(t, h.s.RunPermissionOp(perm.RegisterCore))
		did[perm.MergeKeychain].Add(1)
		h.s.recheckPermissions()
		if left := h.s.skippedSubjects(); len(left) != 2 || slices.Contains(left, string(perm.RegisterCore)) || slices.Contains(left, string(perm.MergeKeychain)) {
			t.Fatalf("left %v", left)
		}
		if !slices.Equal(f.Requests(), []Permission{Permission(perm.RegisterCore)}) {
			t.Fatalf("prompts %v", f.Requests())
		}
	}
}

// An agent's call stops with the operation; it is left to the user.
func TestOpForAgent(t *testing.T) {
	h, f := permHarness(t, perm.Allowed)
	did := fakeOps(h, f)
	e, ok := AuthNeeded(h.s.needOp(perm.RemoveHelper))
	if !ok || e.Op != perm.RemoveHelper {
		t.Fatalf("%+v", e)
	}
	h.s.SkippedForAgent(e)
	stands(t, h, EvAuthNeeded)
	did[perm.RemoveHelper].Add(1)
	must(t, h.s.needOp(perm.RemoveHelper))
	withdrawn(t, h, EvAuthNeeded)
	if len(f.Requests()) != 0 {
		t.Fatalf("prompts %v", f.Requests())
	}
}

// Operations and permissions share one place on the screen, and one click
// ends with the first of them that is turned down.
func TestOpsInTheQueue(t *testing.T) {
	h, f := permHarness(t, perm.NotAsked)
	f.Set(perm.Helper, perm.Allowed)
	did := fakeOps(h, f)
	p := holdPrompts(f)
	loc := later(func() error { return h.s.Authorize(ByUser(), perm.Location, Work{}) })
	p.wait(t, perm.Location)
	// Twice the same is one prompt.
	a := later(func() error { return h.s.Prompt(ByUser(), perm.RegisterCore) })
	b := later(func() error { return h.s.RunPermissionOp(perm.RegisterCore) })
	src := FromTray()
	x := later(func() error { return h.s.Prompt(src, perm.RemoveCertificate) })
	if !waitFor(func() bool {
		h.s.perms.mu.Lock()
		defer h.s.perms.mu.Unlock()
		q := h.s.perms.asks[askKey{perm.Helper, perm.RegisterCore}]
		return q != nil && len(q.waiters) == 2 && len(h.s.perms.queue) == 2
	}) {
		t.Fatalf("status %+v", h.s.Permissions())
	}
	if st, _ := statusOf(h, perm.Helper); !st.Waiting {
		t.Fatalf("status %+v", st)
	}
	p.answer <- perm.Allowed
	must(t, result(t, loc))
	for range 2 {
		switch id := <-p.shown; id {
		case Permission(perm.RegisterCore):
			p.answer <- perm.Allowed
			must(t, result(t, a))
			must(t, result(t, b))
		case Permission(perm.RemoveCertificate):
			p.answer <- perm.Dismissed
			if err := result(t, x); err != ErrAuthCanceled {
				t.Fatalf("err = %v", err)
			}
		default:
			t.Fatalf("prompt for %s", id)
		}
	}
	if err := h.s.Prompt(src, perm.MergeKeychain); err != ErrAuthCanceled {
		t.Fatalf("the click goes on: %v", err)
	}
	// Done already: nothing to ask.
	must(t, h.s.Prompt(ByUser(), perm.RegisterCore))
	if f.MostAtOnce() != 1 || len(f.Requests()) != 3 || did[perm.RegisterCore].Load() != 1 || did[perm.RemoveCertificate].Load() != 0 {
		t.Fatalf("%d at once, prompts %v", f.MostAtOnce(), f.Requests())
	}
}

// Calling an operation off leaves everything as it was, wherever it is.
func TestOpCanceled(t *testing.T) {
	h, f := permHarness(t, perm.Allowed)
	did := fakeOps(h, f)
	p := holdPrompts(f)
	c := later(func() error { return h.s.Prompt(ByUser(), perm.RemoveHelper) })
	p.wait(t, Permission(perm.RemoveHelper))
	must(t, h.s.CancelPermission(perm.Helper))
	if err := result(t, c); err != ErrAuthCanceled {
		t.Fatalf("err = %v", err)
	}

	// While the service sees whether there is anything to do.
	in, out := make(chan struct{}), make(chan struct{})
	o := h.s.d.permOps[perm.RemoveHelper]
	h.s.d.permOps[perm.RemoveHelper] = permOp{run: o.run, needed: func(context.Context) bool { in <- struct{}{}; <-out; return true }}
	c = later(func() error { return h.s.Prompt(ByUser(), perm.RemoveHelper) })
	<-in
	must(t, h.s.CancelPermission(perm.Helper))
	out <- struct{}{}
	if err := result(t, c); err != ErrAuthCanceled {
		t.Fatalf("err = %v", err)
	}
	if len(f.Requests()) != 1 || did[perm.RemoveHelper].Load() != 0 || len(h.s.skippedSubjects()) != 0 {
		t.Fatalf("prompts %v, done %d times, left %v", f.Requests(), did[perm.RemoveHelper].Load(), h.s.skippedSubjects())
	}
}

// One click for two: the first is called off while the service sees whether
// there is anything to do for the second, which then does not wait behind the
// prompt that stays.
func TestOpOfEndedClick(t *testing.T) {
	h, f := permHarness(t, perm.NotAsked)
	fakeOps(h, f)
	p := holdPrompts(f)
	p.stuck = true
	src := ByUser()
	a := later(func() error { return h.s.Authorize(src, perm.Keychain, mustNotRun(t)) })
	p.wait(t, perm.Keychain)
	in, out := make(chan struct{}), make(chan struct{})
	o := h.s.d.permOps[perm.RemoveHelper]
	h.s.d.permOps[perm.RemoveHelper] = permOp{run: o.run, needed: func(context.Context) bool { in <- struct{}{}; <-out; return true }}
	b := later(func() error { return h.s.Prompt(src, perm.RemoveHelper) })
	<-in
	must(t, h.s.CancelPermission(perm.Keychain))
	out <- struct{}{}
	if x, y := result(t, a), result(t, b); x != ErrAuthCanceled || y != ErrAuthCanceled {
		t.Fatalf("err = %v, %v", x, y)
	}
	p.answer <- perm.Dismissed
	if len(f.Requests()) != 1 {
		t.Fatalf("prompts %v", f.Requests())
	}
}

// The window closes under an operation's prompt, and another waits.
func TestOpWindowGone(t *testing.T) {
	h, f := permHarness(t, perm.Allowed)
	did := fakeOps(h, f)
	p := holdPrompts(f)
	window, closeWindow := context.WithCancel(context.Background())
	a := later(func() error { return h.s.RunPermissionOpFrom(window, perm.RemoveHelper) })
	p.wait(t, Permission(perm.RemoveHelper))
	b := later(func() error { return h.s.RunPermissionOpFrom(window, perm.RemoveCertificate) })
	if !waitFor(func() bool { st, _ := statusOf(h, perm.Certificate); return st.Waiting }) {
		t.Fatalf("status %+v", h.s.Permissions())
	}
	closeWindow()
	if x, y := result(t, a), result(t, b); x != ErrAuthCanceled || y != ErrAuthCanceled {
		t.Fatalf("err = %v, %v", x, y)
	}
	if len(f.Requests()) != 1 || did[perm.RemoveHelper].Load()+did[perm.RemoveCertificate].Load() != 0 {
		t.Fatalf("prompts %v", f.Requests())
	}
}

// What the operation did to the permission shows at once; its failure is an
// error, not a refusal.
func TestOpDone(t *testing.T) {
	h, f := permHarness(t, perm.Allowed)
	h.s.recheckPermissions()
	boom := errors.New("boom")
	fail := true
	h.s.d.permOps[perm.RemoveHelper] = permOp{
		needed: func(context.Context) bool { return true },
		run: func(ctx context.Context) error {
			if fail {
				return boom
			}
			f.Set(perm.Helper, perm.NotAsked)
			return f.Do(ctx, perm.RemoveHelper)
		},
	}
	if err := h.s.RunPermissionOp(perm.RemoveHelper); err != boom {
		t.Fatalf("err = %v", err)
	}
	fail = false
	must(t, h.s.RunPermissionOp(perm.RemoveHelper))
	if st, ok := statusOf(h, perm.Helper); ok {
		t.Fatalf("still there: %+v", st)
	}
}

// Only the kinds there are, and those this service does.
func TestOpUnknown(t *testing.T) {
	h, f := permHarness(t, perm.Allowed)
	clear(h.s.d.permOps) // as on a system that has none of them
	for _, op := range append(slices.Clone(perm.Ops), "", "x", "remove-helper; reboot") {
		if e, ok := AuthNeeded(h.s.RunPermissionOp(op)); !ok || e.State != perm.Unsupported || e.CanAsk() {
			t.Fatalf("%s: %+v", op, e)
		}
	}
	if len(f.Requests()) != 0 {
		t.Fatalf("prompts %v", f.Requests())
	}
	seen := map[string]bool{}
	for _, op := range perm.Ops {
		title, detail := PermissionOpText(op)
		if title == "" || detail == "" || seen[title] {
			t.Errorf("%s: %q, %q", op, title, detail)
		}
		seen[title] = true
	}
}
