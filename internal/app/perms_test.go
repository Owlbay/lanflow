package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"lanflow/internal/model"
	"lanflow/internal/platform/helper"
	"lanflow/internal/platform/perm"
)

// permHarness is a service on a system where every permission is at st.
func permHarness(t *testing.T, st perm.State) (*harness, *perm.Fake) {
	t.Helper()
	h := newHarness(t, nil)
	f := perm.NewFake(st)
	h.s.d.perms = f.Items()
	return h, f
}

// userPrompts are prompts that wait for the test to answer. stuck ones cannot
// be taken back, like those of the keychain.
type userPrompts struct {
	shown  chan Permission
	answer chan perm.State
	stuck  bool
}

func holdPrompts(f *perm.Fake) *userPrompts {
	p := &userPrompts{shown: make(chan Permission, 16), answer: make(chan perm.State)}
	f.Answer = func(ctx context.Context, id Permission) (perm.State, error) {
		p.shown <- id
		done := ctx.Done()
		if p.stuck {
			done = nil
		}
		select {
		case st := <-p.answer:
			return st, nil
		case <-done:
			return "", ctx.Err() // taken back
		}
	}
	return p
}

func (p *userPrompts) wait(t *testing.T, want Permission) {
	t.Helper()
	select {
	case id := <-p.shown:
		if id != want {
			t.Fatalf("the prompt is for %s, want %s", id, want)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("no prompt for %s", want)
	}
}

func result(t *testing.T, c chan error) error {
	t.Helper()
	select {
	case err := <-c:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("still waiting")
		return nil
	}
}

func later(fn func() error) chan error {
	c := make(chan error, 1)
	go func() { c <- fn() }()
	return c
}

func statusOf(h *harness, id Permission) (PermissionStatus, bool) {
	for _, p := range h.s.Permissions() {
		if p.ID == id {
			return p, true
		}
	}
	return PermissionStatus{}, false
}

func mustNotRun(t *testing.T) Work {
	return Work{Name: "x", Do: func(Source) error { t.Error("the work was done"); return nil }}
}

// Nothing in the background makes the system prompt, whatever it lacks: it is
// left as 待授权, once.
func TestBackgroundNeverPrompts(t *testing.T) {
	for name, src := range map[string]Source{"start": AtStart, "schedule": OnSchedule, "sync": OnSync, "agent": ByAgent, "unsaid": {}} {
		for _, st := range []perm.State{perm.NotAsked, perm.Denied, perm.Blocked, perm.Unknown} {
			t.Run(name+"/"+string(st), func(t *testing.T) {
				h, f := permHarness(t, st)
				h.s.TakeNotices()
				for _, id := range perm.All {
					for range 2 {
						err := h.s.Authorize(src, id, mustNotRun(t))
						var e *AuthError
						if !errors.As(err, &e) || e.Permission != id || e.State != st || !errors.Is(err, ErrAuthNeeded) {
							t.Fatalf("%s: %v", id, err)
						}
					}
					if p, ok := statusOf(h, id); !ok || !p.Pending || p.Waiting {
						t.Errorf("%s is not left to be given: %+v", id, p)
					}
				}
				if r := f.Requests(); len(r) != 0 {
					t.Fatalf("prompts for %v", r)
				}
				ns := h.s.TakeNotices()
				if len(ns) != len(perm.All) {
					t.Fatalf("%d notices for %d permissions", len(ns), len(perm.All))
				}
				for _, n := range ns {
					if n.Event != EvAuthNeeded || n.System || n.Title == "" || n.Form != FormBadge {
						t.Errorf("notice %+v", n)
					}
				}
			})
		}
	}

	// What the user cannot give is not asked of them either.
	for _, st := range []perm.State{perm.Restricted, perm.Unsupported} {
		h, f := permHarness(t, st)
		if err := h.s.Authorize(OnSchedule, perm.VPN, mustNotRun(t)); !errors.Is(err, ErrAuthNeeded) {
			t.Fatalf("%s: %v", st, err)
		}
		if p, _ := statusOf(h, perm.VPN); p.Pending || len(f.Requests()) != 0 {
			t.Fatalf("%s: %+v, prompts %v", st, p, f.Requests())
		}
	}
}

// An agent's call only returns the error; what is left for the user is noted
// by the interface it came through.
func TestSkippedForAgent(t *testing.T) {
	h, f := permHarness(t, perm.NotAsked)
	err := h.s.needPermission(perm.Keychain)
	if e, ok := AuthNeeded(err); !ok || e.Permission != perm.Keychain || !e.CanAsk() {
		t.Fatalf("err = %v", err)
	}
	if p, _ := statusOf(h, perm.Keychain); p.Pending {
		t.Fatal("a check alone left it to be given")
	}
	h.s.SkippedForAgent(err.(*AuthError))
	stands(t, h, EvAuthNeeded)
	f.Set(perm.Keychain, perm.Allowed)
	if err := h.s.needPermission(perm.Keychain); err != nil {
		t.Fatal(err)
	}
	withdrawn(t, h, EvAuthNeeded)
	if len(f.Requests()) != 0 {
		t.Fatalf("prompts %v", f.Requests())
	}
}

// What was clicked is done at once when it is allowed in the prompt, and,
// after the system settings, when the user comes back: once.
func TestResumeAfterGrant(t *testing.T) {
	t.Run("in the prompt", func(t *testing.T) {
		h, f := permHarness(t, perm.NotAsked)
		boom := errors.New("boom")
		n := 0
		if err := h.s.Authorize(ByUser(), perm.VPN, Work{Do: func(Source) error { n++; return boom }}); err != boom || n != 1 {
			t.Fatalf("done %d times, %v", n, err)
		}
		if !slices.Equal(f.Requests(), []Permission{perm.VPN}) {
			t.Fatalf("prompts %v", f.Requests())
		}
		// Given now, so no prompt.
		if err := h.s.Authorize(OnSchedule, perm.VPN, Work{Do: func(Source) error { n++; return nil }}); err != nil || n != 2 || len(f.Requests()) != 1 {
			t.Fatalf("done %d times, %v, prompts %v", n, err, f.Requests())
		}
	})

	type click struct {
		src       func() Source
		pageOpen  bool
		conflict  bool
		away      time.Duration
		wantDone  int32
		refusedAt perm.State
	}
	for name, c := range map[string]click{
		"from the settings": {src: ByUser, pageOpen: true, away: workKept, wantDone: 1, refusedAt: perm.Blocked},
		"refused just now":  {src: ByUser, pageOpen: true, away: time.Minute, wantDone: 1, refusedAt: perm.NotAsked},
		"page closed":       {src: ByUser, pageOpen: false, away: time.Minute, refusedAt: perm.Blocked},
		"too late":          {src: ByUser, pageOpen: true, away: workKept + time.Second, refusedAt: perm.Blocked},
		"conflict":          {src: ByUser, pageOpen: true, conflict: true, away: time.Minute, refusedAt: perm.Blocked},
		"panel closed":      {src: FromTray, pageOpen: false, away: time.Minute, wantDone: 1, refusedAt: perm.Blocked},
		"panel, too late":   {src: FromTray, pageOpen: false, away: workKept + time.Second, refusedAt: perm.Blocked},
	} {
		t.Run(name, func(t *testing.T) {
			h, f := permHarness(t, c.refusedAt)
			clock := fakeClock(h)
			f.Answer = func(context.Context, Permission) (perm.State, error) { return perm.Blocked, nil }
			var done, told atomic.Int32
			w := Work{
				Name:     "x",
				Do:       func(Source) error { done.Add(1); return nil },
				Done:     func(error) { told.Add(1) },
				PageOpen: func() bool { return c.pageOpen },
				Conflict: func() bool { return c.conflict },
			}
			// Twice, as the impatient do: it is one thing to do.
			for range 2 {
				err := h.s.Authorize(c.src(), perm.Location, w)
				if e, ok := AuthNeeded(err); !ok || e.CanAsk() {
					t.Fatalf("err = %v", err)
				}
			}
			clock.pass(c.away)
			h.s.recheckPermissions() // back, but it was not given
			if done.Load() != 0 {
				t.Fatal("done without the permission")
			}
			f.Set(perm.Location, perm.Allowed)
			h.s.SetBackground(true)
			h.s.SetBackground(false)
			if !waitFor(func() bool {
				p, _ := statusOf(h, perm.Location)
				return p.State == perm.Allowed && told.Load() == c.wantDone
			}) {
				t.Fatalf("status %v, done %d times", h.s.Permissions(), done.Load())
			}
			h.s.recheckPermissions()
			time.Sleep(20 * time.Millisecond)
			if done.Load() != c.wantDone || told.Load() != c.wantDone {
				t.Fatalf("done %d times, told %d times, want %d", done.Load(), told.Load(), c.wantDone)
			}
		})
	}

	// The page is closed while the prompt is there: only the state changes.
	t.Run("page closed under the prompt", func(t *testing.T) {
		h, f := permHarness(t, perm.NotAsked)
		p := holdPrompts(f)
		var closed atomic.Bool
		w := mustNotRun(t)
		w.PageOpen = func() bool { return !closed.Load() }
		c := later(func() error { return h.s.Authorize(ByUser(), perm.VPN, w) })
		p.wait(t, perm.VPN)
		closed.Store(true)
		p.answer <- perm.Allowed
		if err := result(t, c); err != ErrAuthCanceled {
			t.Fatalf("err = %v", err)
		}
		if st, _ := statusOf(h, perm.VPN); st.State != perm.Allowed {
			t.Fatalf("status %+v", st)
		}
	})
}

// There is one prompt on the screen at most, the others wait behind it, and
// two for the same permission are one.
func TestOnePromptAtATime(t *testing.T) {
	t.Run("queue", func(t *testing.T) {
		h, f := permHarness(t, perm.NotAsked)
		f.Answer = func(context.Context, Permission) (perm.State, error) {
			time.Sleep(5 * time.Millisecond)
			return perm.Allowed, nil
		}
		var wg sync.WaitGroup
		var done atomic.Int32
		for range 4 {
			for _, id := range perm.All {
				wg.Go(func() {
					if err := h.s.Authorize(ByUser(), id, Work{Do: func(Source) error { done.Add(1); return nil }}); err != nil {
						t.Errorf("%s: %v", id, err)
					}
				})
			}
		}
		wg.Wait()
		if f.MostAtOnce() != 1 || len(f.Requests()) != len(perm.All) || int(done.Load()) != 4*len(perm.All) {
			t.Fatalf("%d at once, prompts %v, %d done", f.MostAtOnce(), f.Requests(), done.Load())
		}
	})

	t.Run("one click, first closed", func(t *testing.T) {
		for _, answer := range []perm.State{perm.Dismissed, perm.Denied} {
			h, f := permHarness(t, perm.NotAsked)
			f.Answer = func(context.Context, Permission) (perm.State, error) { return answer, nil }
			if err := h.s.RequestPermissions([]Permission{perm.Keychain, perm.Helper}); err == nil {
				t.Fatal("no error")
			}
			// Also when the caller goes on regardless, or asks for both at once.
			src := ByUser()
			_ = h.s.Authorize(src, perm.VPN, mustNotRun(t))
			if err := h.s.Authorize(src, perm.Location, mustNotRun(t)); err != ErrAuthCanceled {
				t.Fatalf("%s: err = %v", answer, err)
			}
			if !slices.Equal(f.Requests(), []Permission{perm.Keychain, perm.VPN}) {
				t.Fatalf("%s: prompts %v", answer, f.Requests())
			}
		}
	})

	t.Run("one click, queued behind", func(t *testing.T) {
		h, f := permHarness(t, perm.NotAsked)
		p := holdPrompts(f)
		src := ByUser()
		first := later(func() error { return h.s.Authorize(src, perm.VPN, mustNotRun(t)) })
		p.wait(t, perm.VPN)
		second := later(func() error { return h.s.Authorize(src, perm.Location, mustNotRun(t)) })
		other := later(func() error { return h.s.Authorize(ByUser(), perm.Certificate, Work{}) })
		if !waitFor(func() bool {
			a, _ := statusOf(h, perm.Location)
			b, _ := statusOf(h, perm.Certificate)
			return a.Waiting && b.Waiting
		}) {
			t.Fatalf("status %+v", h.s.Permissions())
		}
		p.answer <- perm.Dismissed
		if a, b := result(t, first), result(t, second); a != ErrAuthCanceled || b != ErrAuthCanceled {
			t.Fatalf("err = %v, %v", a, b)
		}
		p.wait(t, perm.Certificate) // another click has nothing to do with it
		p.answer <- perm.Allowed
		if err := result(t, other); err != nil {
			t.Fatal(err)
		}
		if f.MostAtOnce() != 1 || len(f.Requests()) != 2 {
			t.Fatalf("%d at once, prompts %v", f.MostAtOnce(), f.Requests())
		}
	})
}

// A prompt that is closed or called off changes nothing: the work has not
// begun, is not remembered, and the permission is as before.
func TestPromptCanceled(t *testing.T) {
	for name, cancel := range map[string]func(*harness, *userPrompts){
		"closed":     func(_ *harness, p *userPrompts) { p.answer <- perm.Dismissed },
		"called off": func(h *harness, _ *userPrompts) { _ = h.s.CancelPermission(perm.Helper) },
	} {
		t.Run(name, func(t *testing.T) {
			h, f := permHarness(t, perm.NotAsked)
			h.s.TakeNotices()
			p := holdPrompts(f)
			c := later(func() error { return h.s.Authorize(ByUser(), perm.Helper, mustNotRun(t)) })
			p.wait(t, perm.Helper)
			if st, ok := statusOf(h, perm.Helper); !ok || !st.Waiting {
				t.Fatalf("status %+v", st)
			}
			cancel(h, p)
			if err := result(t, c); err != ErrAuthCanceled || !errors.Is(err, helper.ErrCanceled) {
				t.Fatalf("err = %v", err)
			}
			if st, ok := statusOf(h, perm.Helper); ok {
				t.Fatalf("listed: %+v", st)
			}
			if ns := h.s.TakeNotices(); len(ns) != 0 {
				t.Fatalf("notices %+v", ns)
			}
			if _, err := os.Stat(filepath.Join(h.dir, permsAskedFile)); !os.IsNotExist(err) {
				t.Fatalf("noted as asked: %v", err)
			}
			// Given later by other means, it still does not do the work.
			f.Set(perm.Helper, perm.Allowed)
			h.s.recheckPermissions()
			time.Sleep(20 * time.Millisecond)
		})
	}
}

// A prompt that cannot be taken back stays the only one after it was called
// off. A late answer is noted, and does the work only of a click since.
func TestLateAnswer(t *testing.T) {
	h, f := permHarness(t, perm.NotAsked)
	p := holdPrompts(f)
	p.stuck = true
	first := later(func() error { return h.s.Authorize(ByUser(), perm.Keychain, mustNotRun(t)) })
	p.wait(t, perm.Keychain)
	must(t, h.s.CancelPermission(perm.Keychain))
	if err := result(t, first); err != ErrAuthCanceled {
		t.Fatalf("err = %v", err)
	}
	if st, ok := statusOf(h, perm.Keychain); ok && st.Waiting {
		t.Fatal("still waiting")
	}
	other := later(func() error { return h.s.Authorize(ByUser(), perm.Location, Work{}) })
	again := later(func() error { return h.s.Authorize(ByUser(), perm.Keychain, mustNotRun(t)) })
	if !waitFor(func() bool {
		a, _ := statusOf(h, perm.Location)
		b, _ := statusOf(h, perm.Keychain)
		return a.Waiting && b.Waiting
	}) {
		t.Fatalf("status %+v", h.s.Permissions())
	}
	if r := f.Requests(); len(r) != 1 {
		t.Fatalf("prompts %v", r)
	}
	p.answer <- perm.Denied // the old prompt, answered at last
	go func() {
		p.answer <- perm.Allowed // Location
	}()
	if err := result(t, other); err != nil {
		t.Fatal(err)
	}
	if e, ok := AuthNeeded(result(t, again)); !ok || e.State != perm.Denied {
		t.Fatalf("err = %v", e)
	}
	if !slices.Equal(f.Requests(), []Permission{perm.Keychain, perm.Location}) || f.MostAtOnce() != 1 {
		t.Fatalf("prompts %v, %d at once", f.Requests(), f.MostAtOnce())
	}
}

// The service ends under a prompt: nobody waits on, and nothing is done.
func TestShutdownUnderPrompt(t *testing.T) {
	h, f := permHarness(t, perm.NotAsked)
	p := holdPrompts(f)
	p.stuck = true
	c := later(func() error { return h.s.Authorize(ByUser(), perm.VPN, mustNotRun(t)) })
	p.wait(t, perm.VPN)
	next := later(func() error { return h.s.Authorize(ByUser(), perm.Location, mustNotRun(t)) })
	h.s.Shutdown()
	if a, b := result(t, c), result(t, next); a != ErrAuthCanceled || b != ErrAuthCanceled {
		t.Fatalf("err = %v, %v", a, b)
	}
	p.answer <- perm.Allowed
	if !waitFor(func() bool { h.s.perms.mu.Lock(); defer h.s.perms.mu.Unlock(); return h.s.perms.open == nil }) {
		t.Fatal("the late answer was not taken")
	}
	if r := f.Requests(); len(r) != 1 {
		t.Fatalf("prompts %v", r)
	}
}

// An error of asking is not a refusal, and the next in the queue follows.
func TestRequestFails(t *testing.T) {
	h, f := permHarness(t, perm.NotAsked)
	boom := errors.New("boom")
	f.Answer = func(_ context.Context, id Permission) (perm.State, error) {
		if id == perm.Helper {
			return "", boom
		}
		return "", perm.ErrCanceled
	}
	if err := h.s.Authorize(ByUser(), perm.Helper, mustNotRun(t)); err != boom {
		t.Fatalf("err = %v", err)
	}
	if err := h.s.Authorize(ByUser(), perm.Certificate, mustNotRun(t)); err != ErrAuthCanceled {
		t.Fatalf("err = %v", err)
	}
}

// Where the system does not tell, a permission is listed once it was asked
// for, in the next run too.
func TestAskedIsKept(t *testing.T) {
	h, f := permHarness(t, perm.Unknown)
	f.Answer = func(context.Context, Permission) (perm.State, error) { return perm.Unknown, nil }
	if _, ok := statusOf(h, perm.LocalNetwork); ok {
		t.Fatal("listed before it was used")
	}
	if err := h.s.Authorize(ByUser(), perm.LocalNetwork, Work{}); !errors.Is(err, ErrAuthNeeded) {
		t.Fatalf("err = %v", err)
	}
	if _, ok := statusOf(h, perm.LocalNetwork); !ok {
		t.Fatal("not listed")
	}
	next := &Service{opt: Options{DataDir: h.dir}, alog: h.s.alog}
	next.readAsked()
	if !next.perms.asked[perm.LocalNetwork] || len(next.perms.asked) != 1 {
		t.Fatalf("read back %v", next.perms.asked)
	}
}

// 待授权 of the previous run ends when the user has given it since.
func TestSkippedInPreviousRun(t *testing.T) {
	h, _ := permHarness(t, perm.NotAsked)
	_ = h.s.Authorize(AtStart, perm.Keychain, Work{})
	_ = h.s.Authorize(AtStart, perm.VPN, Work{})
	old := h.s.TakeNotices()

	next, f := permHarness(t, perm.NotAsked)
	f.Set(perm.Keychain, perm.Allowed)
	next.s.resumeNotices(old)
	next.s.recheckSkipped()
	if a, b := slices.Contains(next.s.skippedSubjects(), string(perm.Keychain)), slices.Contains(next.s.skippedSubjects(), string(perm.VPN)); a || !b {
		t.Fatalf("still skipped: keychain %v, vpn %v", a, b)
	}
}

// cancelCases has, for every permission, what the user does that needs it,
// with the prompt of the system canceled each time. The card that connects a
// permission (specs/permission-on-use/tasks) puts its operations in place of
// waits. prepare makes the system cancel; do is what is clicked.
var cancelCases = map[Permission]struct {
	waits string
	cases map[string]cancelCase
}{
	perm.Keychain: {waits: "permission-on-use/T03c"},
	perm.Helper: {cases: map[string]cancelCase{
		"install": {
			prepare: func(h *harness) { h.helper.installErr = helper.ErrCanceled },
			do:      func(h *harness) error { return h.s.InstallTUNHelper() },
		},
		// Removing it and registering a new core: T06, T07.
	}},
	perm.Certificate: {cases: certificateCancelCases},
	perm.VPN:         {waits: "permission-on-use/T05"},
	perm.Notifications: {cases: map[string]cancelCase{
		"turn on, from 概览": {
			prepare: func(h *harness) {
				f := perm.NewFake(perm.NotAsked)
				f.Answer = func(context.Context, Permission) (perm.State, error) { return perm.Dismissed, nil }
				h.s.d.perms = perm.Items{perm.Notifications: f.Items()[perm.Notifications]}
			},
			do: func(h *harness) error { return h.s.RequestPermissions([]Permission{perm.Notifications}) },
		},
	}},
	perm.SyncFolder:   {waits: "permission-on-use/T11"},
	perm.ICloud:       {cases: map[string]cancelCase{"asked for": dismissedCase(perm.ICloud)}},
	perm.LocalNetwork: {cases: map[string]cancelCase{"asked for": dismissedCase(perm.LocalNetwork)}},
	perm.InstallApps:  {cases: map[string]cancelCase{"asked for": dismissedCase(perm.InstallApps)}},
	perm.Shortcuts:    {waits: "permission-on-use/T11"},
	perm.LoginItem:    {waits: "permission-on-use/T11"},
	perm.Location: {cases: map[string]cancelCase{
		"add Wi-Fi rule": {
			prepare: func(h *harness) {
				f := perm.NewFake(perm.NotAsked)
				f.Answer = func(context.Context, Permission) (perm.State, error) { return perm.Dismissed, nil }
				h.s.d.perms = perm.Items{perm.Location: f.Items()[perm.Location]}
				onWiFi(h, "Office")
			},
			do: func(h *harness) error { // as the window: the call, the prompt, the call again
				_, err := h.s.CurrentWiFi()
				if auth := (*AuthError)(nil); !errors.As(err, &auth) {
					return err
				}
				if err := h.s.RequestPermissions([]Permission{perm.Location}); err != nil {
					return err
				}
				_, err = h.s.CurrentWiFi()
				return err
			},
		},
	}},
}

// dismissedCase is for a permission the system has no prompt for today
// (perm.settingsItem): the coordinator alone, with a system that had one.
func dismissedCase(id Permission) cancelCase {
	return cancelCase{
		prepare: func(h *harness) {
			f := perm.NewFake(perm.NotAsked)
			f.Answer = func(context.Context, Permission) (perm.State, error) { return perm.Dismissed, nil }
			h.s.d.perms = perm.Items{id: f.Items()[id]}
		},
		do: func(h *harness) error { return h.s.RequestPermissions([]Permission{id}) },
	}
}

type cancelCase struct {
	setup   func(t *testing.T) // before there is a service; nil for nothing
	prepare func(h *harness)
	do      func(h *harness) error
}

// TestCancelChangesNothing: whatever the permission was for, the settings,
// the files and the core are after cancelling as before the click, and the
// user is told of no error.
func TestCancelChangesNothing(t *testing.T) {
	for _, id := range perm.All {
		row, ok := cancelCases[id]
		if !ok || (row.waits == "") == (len(row.cases) == 0) {
			t.Errorf("%s needs its operations, or the card that adds them", id)
			continue
		}
		if row.waits != "" {
			t.Run(string(id), func(t *testing.T) { t.Skipf("待接入：%s", row.waits) })
			continue
		}
		for name, c := range row.cases {
			for _, running := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%s/running=%v", id, name, running), func(t *testing.T) {
					if c.setup != nil {
						c.setup(t)
					}
					h := newHarness(t, nil)
					if running {
						must(t, h.s.StartCore())
						must(t, h.s.SetSystemProxy(true))
						// That settles the bubble about the proxy, which
						// is written down in the background.
						if !waitFor(func() bool { h.s.Status(); _, err := os.Stat(h.s.hintPath()); return err == nil }) {
							t.Fatal("no " + hintFile)
						}
					}
					c.prepare(h)
					before := clickStateOf(t, h)
					h.s.TakeNotices()
					if err := c.do(h); !errors.Is(err, ErrAuthCanceled) {
						t.Fatalf("err = %v, which the user is told", err)
					}
					if after := clickStateOf(t, h); !reflect.DeepEqual(before, after) {
						t.Fatalf("before: %+v\n\nafter: %+v", before, after)
					}
					if ns := h.s.TakeNotices(); len(ns) != 0 {
						t.Fatalf("notices %+v", ns)
					}
				})
			}
		}
	}
}

// clickState is what a click may have changed.
type clickState struct {
	settings  model.Settings
	core      model.CoreState
	started   time.Time
	proxy     bool
	tun       bool
	installed bool
	starts    int
	files     map[string]string
}

// clickStateOf waits for what the service still does of its own to end.
func clickStateOf(t *testing.T, h *harness) clickState {
	t.Helper()
	last := readClickState(t, h)
	if !waitFor(func() bool {
		time.Sleep(50 * time.Millisecond)
		now := readClickState(t, h)
		same := reflect.DeepEqual(last, now)
		last = now
		return same
	}) {
		t.Fatal("the service does not come to rest")
	}
	return last
}

func readClickState(t *testing.T, h *harness) clickState {
	t.Helper()
	st := h.s.Status()
	out := clickState{
		settings: h.s.Settings(), core: st.Core, started: st.StartedAt, proxy: st.SystemProxy, tun: st.TUN,
		installed: h.s.TUNHelperInstalled(), starts: mgrStarts(h), files: map[string]string{},
	}
	must(t, filepath.WalkDir(h.dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) == ".log" { // the log may say so
			return err
		}
		if strings.Contains(path, ".tmp-") { // of an atomic write
			return nil
		}
		data, err := os.ReadFile(path)
		out.files[path] = string(data)
		return err
	}))
	return out
}

// An installation that fails is not one the user canceled.
func TestInstallHelperFails(t *testing.T) {
	h := newHarness(t, nil)
	h.helper.installErr = errors.New("boom")
	if err := h.s.InstallTUNHelper(); err == nil || errors.Is(err, ErrAuthCanceled) {
		t.Fatalf("err = %v", err)
	}
}

// However much in the background lacks a permission, it is one thing to give,
// and gone once it is given.
func TestOnePendingPerPermission(t *testing.T) {
	h, f := permHarness(t, perm.NotAsked)
	h.s.TakeNotices()
	var wg sync.WaitGroup
	for range 8 {
		for _, src := range []Source{AtStart, OnSchedule, OnSync, ByAgent} {
			wg.Go(func() { _ = h.s.Authorize(src, perm.Keychain, Work{}) })
		}
	}
	wg.Wait()
	if ns := h.s.TakeNotices(); len(ns) != 1 || ns[0].Count > 1 {
		t.Fatalf("notices %+v", ns)
	}
	if ps := h.s.Permissions(); len(ps) != 1 || !ps[0].Pending {
		t.Fatalf("status %+v", ps)
	}
	f.Set(perm.Keychain, perm.Allowed)
	h.s.recheckPermissions()
	if p, _ := statusOf(h, perm.Keychain); p.Pending || p.State != perm.Allowed {
		t.Fatalf("status %+v", p)
	}
	withdrawn(t, h, EvAuthNeeded)
}

// Who wants the permission cannot be left out: it is the first parameter, not
// a field.
func TestSourceIsRequired(t *testing.T) {
	m := reflect.TypeOf((*Service).Authorize)
	if m.IsVariadic() || m.In(1) != reflect.TypeFor[Source]() {
		t.Fatalf("Authorize is %v", m)
	}
}

// Every permission has words for when it is missing.
func TestPermissionText(t *testing.T) {
	seen := map[string]bool{}
	for _, id := range perm.All {
		title, detail := PermissionText(id)
		if title == "" || detail == "" || seen[title] {
			t.Errorf("%s: %q, %q", id, title, detail)
		}
		seen[title] = true
	}
}
