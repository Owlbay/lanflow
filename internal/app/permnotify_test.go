package app

import (
	"context"
	"errors"
	"sync"
	"testing"

	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
)

// TestNotificationPermission: how notifications stand is known without asking
// for them, follows the system settings, and an answer that is none leaves
// them to be offered again.
func TestNotificationPermission(t *testing.T) {
	h, f := permHarness(t, perm.NotAsked)
	want := func(when string, st perm.State) {
		t.Helper()
		if got := h.s.NotificationPermission(); got != st {
			t.Errorf("%s: %s, want %s", when, got, st)
		}
	}
	h.s.recheckPermissions()
	want("not asked", perm.NotAsked)
	if _, ok := statusOf(h, perm.Notifications); ok {
		t.Error("listed before it was ever used")
	}
	if len(h.s.skippedSubjects()) != 0 || len(f.Requests()) != 0 {
		t.Errorf("looking left %v and asked for %v", h.s.skippedSubjects(), f.Requests())
	}

	f.Answer = func(context.Context, Permission) (perm.State, error) { return perm.Dismissed, nil }
	if err := h.s.RequestPermissions([]Permission{perm.Notifications}); !errors.Is(err, ErrAuthCanceled) {
		t.Fatalf("err = %v", err)
	}
	want("closed", perm.NotAsked)

	f.Answer = func(context.Context, Permission) (perm.State, error) { return perm.Blocked, nil }
	if e, ok := AuthNeeded(h.s.RequestPermissions([]Permission{perm.Notifications})); !ok || e.State != perm.Blocked {
		t.Fatalf("err = %v", e)
	}
	want("refused", perm.Blocked)
	if p, ok := statusOf(h, perm.Notifications); !ok || p.State != perm.Blocked || p.Pending {
		t.Errorf("listed as %+v", p)
	}

	for _, st := range []perm.State{perm.Allowed, perm.Blocked} { // in the system settings
		f.Set(perm.Notifications, st)
		h.s.recheckPermissions()
		want("changed in the system", st)
	}
	if n := len(f.Requests()); n != 2 {
		t.Errorf("%d prompts, want the 2 that were clicked for", n)
	}
	h.s.d.perms = perm.Items{}
	want("a system without", perm.NotNeeded)
}

// TestNotificationPermissionAtStart: the service looks as it starts, without
// asking, as neither a window nor a page may come up to do it.
func TestNotificationPermissionAtStart(t *testing.T) {
	h, f := permHarness(t, perm.Allowed)
	h.s.run()
	if !waitFor(func() bool { return h.s.NotificationPermission() == perm.Allowed }) {
		t.Fatalf("stands at %s", h.s.NotificationPermission())
	}
	if r := f.Requests(); len(r) != 0 {
		t.Errorf("asked for %v", r)
	}
}

// TestNotificationPermissionAtOnce: several clicks while the prompt is up are
// one prompt, with looks from the outside meanwhile.
func TestNotificationPermissionAtOnce(t *testing.T) {
	h, f := permHarness(t, perm.NotAsked)
	h.s.recheckPermissions()
	p := holdPrompts(f)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if err := h.s.RequestPermissions([]Permission{perm.Notifications}); err != nil {
				t.Errorf("err = %v", err)
			}
		})
	}
	p.wait(t, perm.Notifications)
	for range 4 {
		wg.Go(func() {
			h.s.RecheckPermissions()
			_ = h.s.NotificationPermission()
		})
	}
	p.answer <- perm.Allowed
	wg.Wait()
	if n := len(f.Requests()); n != 1 {
		t.Errorf("%d prompts", n)
	}
	if st := h.s.NotificationPermission(); st != perm.Allowed {
		t.Errorf("stands at %s", st)
	}
}

// TestNotificationPromptGone: nobody answers a prompt that went with the
// phone's task. The system gives up on it, and then the next click asks again,
// what waited behind it has its turn, and the system settings count.
func TestNotificationPromptGone(t *testing.T) {
	h, f := permHarness(t, perm.NotAsked)
	h.s.recheckPermissions()
	giveUp := make(chan struct{})
	f.Answer = func(_ context.Context, id Permission) (perm.State, error) {
		if id == perm.Notifications {
			<-giveUp
			return perm.NotAsked, nil
		}
		return perm.Allowed, nil
	}
	first := later(func() error { return h.s.RequestPermissions([]Permission{perm.Notifications}) })
	if !waitFor(func() bool { return len(f.Requests()) == 1 }) {
		t.Fatal("no prompt")
	}
	vpn := later(func() error { return h.s.RequestPermissions([]Permission{perm.VPN}) })
	close(giveUp)
	if err := result(t, first); !errors.Is(err, ErrAuthCanceled) {
		t.Errorf("err = %v", err)
	}
	if err := result(t, vpn); err != nil {
		t.Errorf("what waited: %v", err)
	}
	if p, _ := statusOf(h, perm.Notifications); p.Waiting || p.Pending {
		t.Errorf("listed as %+v", p)
	}
	if st := h.s.NotificationPermission(); st != perm.NotAsked {
		t.Errorf("stands at %s", st)
	}
	_ = h.s.RequestPermissions([]Permission{perm.Notifications})
	if r := f.Requests(); len(r) != 3 || r[2] != perm.Notifications {
		t.Errorf("prompts %v", r)
	}
	f.Set(perm.Notifications, perm.Allowed) // in the system settings
	h.s.recheckPermissions()
	if st := h.s.NotificationPermission(); st != perm.Allowed {
		t.Errorf("allowed in the settings: %s", st)
	}
}

// TestNotificationOfferIsKept: that the line of 概览 was closed is there in
// the next run.
func TestNotificationOfferIsKept(t *testing.T) {
	h := newHarness(t, nil)
	must(t, h.s.UpdateUIState(func(u *model.UIState) { u.NotificationOfferClosed = true }))
	if u, ok := loadUIStateFile(h.dir); !ok || !u.NotificationOfferClosed {
		t.Errorf("read back %+v, %v", u, ok)
	}
}
