package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"lanflow/internal/model"
	"lanflow/internal/profile"
)

// Server-sent intervals land on the offered choices (关闭 / 6 / 12 / 24 h).
func TestSnapAutoUpdate(t *testing.T) {
	cases := map[int]int{-3: 0, 0: 0, 1: 6, 6: 6, 8: 6, 9: 6, 10: 12, 12: 12, 17: 12, 18: 12, 19: 24, 24: 24, 48: 24, 720: 24}
	for in, want := range cases {
		if got := snapAutoUpdate(in); got != want {
			t.Errorf("snapAutoUpdate(%d) = %d, want %d", in, got, want)
		}
	}
}

// An imported subscription with profile-update-interval: 8 is stored as
// 6 h (not 8, which the dialog could not show), an update of a
// subscription without an interval adopts the snapped server value, and
// editing snaps too.
func TestImportSnapsAutoUpdateInterval(t *testing.T) {
	h := newHarness(t, nil)
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	h.prof.fetched = profile.Fetched{Data: []byte("proxies: [a]\n"), Name: "机场 B", UpdateInterval: 8}
	sub, err := h.s.ImportSubscriptionURL("https://example.com/b", "", "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if sub.AutoUpdateHours != 6 {
		t.Fatalf("imported AutoUpdateHours = %d, want 6", sub.AutoUpdateHours)
	}

	cur, _ := h.store.Current() // the harness subscription has no interval yet
	h.prof.fetched = profile.Fetched{Data: []byte("proxies: [b]\n"), UpdateInterval: 20}
	if err := h.s.UpdateSubscription(cur.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := h.store.Get(cur.ID); got.AutoUpdateHours != 24 {
		t.Fatalf("updated AutoUpdateHours = %d, want 24", got.AutoUpdateHours)
	}

	if err := h.s.EditSubscription(model.Subscription{ID: cur.ID, Name: cur.Name, URL: cur.URL, AutoUpdateHours: 11}); err != nil {
		t.Fatal(err)
	}
	if got, _ := h.store.Get(cur.ID); got.AutoUpdateHours != 12 {
		t.Fatalf("edited AutoUpdateHours = %d, want 12", got.AutoUpdateHours)
	}
	if err := h.s.EditSubscription(model.Subscription{ID: cur.ID, Name: cur.Name, URL: cur.URL, AutoUpdateHours: -1}); err != nil {
		t.Fatal(err)
	}
	if got, _ := h.store.Get(cur.ID); got.AutoUpdateHours != 0 {
		t.Fatalf("negative must turn auto-update off, got %d", got.AutoUpdateHours)
	}
}

// A failing auto update is retried with a backoff of at least an hour, not
// on every tick, and the user is told once, a day after the first failure:
// until then the messages alone have it.
func TestAutoUpdateFailureBacksOff(t *testing.T) {
	h := newHarness(t, nil)
	cur, _ := h.store.Current()
	cur.AutoUpdateHours = 6
	_, _ = h.store.Put(cur)
	now := time.Now()
	h.s.d.now = func() time.Time { return now }
	h.prof.mu.Lock()
	h.prof.fetchErr = errors.New("connection refused")
	h.prof.mu.Unlock()
	attempts := func() int {
		h.s.mu.Lock()
		defer h.s.mu.Unlock()
		return h.s.state.autoFail[cur.ID].failures
	}
	systemNotices := func() int {
		n := 0
		for _, x := range h.s.TakeNotices() {
			if x.System {
				n++
			}
		}
		return n
	}

	h.s.runAutoUpdates()
	if attempts() != 1 || systemNotices() != 0 {
		t.Fatalf("first failure: attempts %d", attempts())
	}
	for i := 0; i < 5; i++ { // 10-minute ticks within the hour: no retry
		now = now.Add(autoUpdateTick)
		h.s.runAutoUpdates()
	}
	if attempts() != 1 {
		t.Fatalf("retried within the backoff: %d attempts", attempts())
	}
	now = now.Add(time.Hour)
	h.s.runAutoUpdates()
	if attempts() != 2 || systemNotices() != 0 {
		t.Fatalf("second failure: attempts %d (or a repeated notification)", attempts())
	}
	now = now.Add(time.Hour) // the backoff doubled to 2 h
	h.s.runAutoUpdates()
	if attempts() != 2 {
		t.Fatalf("backoff did not double: %d attempts", attempts())
	}
	told := 0
	for range 24 * 6 { // a day of ticks
		now = now.Add(autoUpdateTick)
		h.s.runAutoUpdates()
		told += systemNotices()
	}
	if told != 1 {
		t.Fatalf("%d system notifications over a day and more of failures, want one", told)
	}

	h.prof.mu.Lock()
	h.prof.fetchErr = nil
	h.prof.fetched = profile.Fetched{Data: []byte("proxies: []\n")}
	h.prof.mu.Unlock()
	now = now.Add(6 * time.Hour)
	h.s.runAutoUpdates()
	h.s.mu.Lock()
	_, still := h.s.state.autoFail[cur.ID]
	h.s.mu.Unlock()
	if still {
		t.Fatal("success did not clear the failure record")
	}
}

func TestRetryAfter(t *testing.T) {
	for n, want := range map[int]time.Duration{1: time.Hour, 2: 2 * time.Hour, 3: 4 * time.Hour, 4: 6 * time.Hour, 9: 6 * time.Hour} {
		if got := retryAfter(n, 6*time.Hour); got != want {
			t.Errorf("retryAfter(%d) = %v, want %v", n, got, want)
		}
	}
}

// staleSubs is a service with two subscriptions, 测试机场 and 乙机场: the
// second one began to fail 12 hours after the first, which has failed for a
// day now.
func staleSubs(t *testing.T) (h *harness, clock *testClock, first, second model.Subscription) {
	t.Helper()
	h, clock = failingSub(t)
	first, _ = h.store.Current()
	h.s.runAutoUpdates()
	clock.pass(12 * time.Hour)
	second, _ = h.store.Put(model.Subscription{Name: "乙机场", Source: "url", URL: "https://example.com/b", AutoUpdateHours: 6})
	h.s.runAutoUpdates()
	clock.pass(12 * time.Hour)
	h.s.runAutoUpdates()
	if n := stands(t, h, EvSubStale); n.Title != "「测试机场」更新失败" || !n.System {
		t.Fatalf("notice %+v", n)
	}
	return h, clock, first, second
}

// fetchFails makes every download fail again.
func fetchFails(h *harness) {
	h.prof.mu.Lock()
	defer h.prof.mu.Unlock()
	h.prof.fetchErr = errors.New("connection refused")
}

// taken are the notices of ev handed out since the last look, without the
// withdrawals.
func taken(h *harness, ev EventID) (out []Notice) {
	for _, n := range h.s.TakeNotices() {
		if n.Event == ev && !n.Resolved {
			out = append(out, n)
		}
	}
	return out
}

// The notice names the subscriptions that fail for a day now, and each of
// them is told once.
func TestStaleSubsNamed(t *testing.T) {
	t.Run("the first recovers", func(t *testing.T) {
		h, clock, first, _ := staleSubs(t)
		updatesAgain(h)
		must(t, h.s.UpdateSubscription(first.ID))
		withdrawn(t, h, EvSubStale)
		if _, ok := h.s.standing(EvSubFailed); !ok {
			t.Fatal("the other one still fails")
		}
		fetchFails(h)
		clock.pass(12 * time.Hour)
		h.s.runAutoUpdates()
		if ns := taken(h, EvSubStale); len(ns) != 1 || ns[0].Title != "「乙机场」更新失败" || !ns[0].System || ns[0].Count != 1 {
			t.Fatalf("notices %+v", ns)
		}
	})
	t.Run("a second one joins", func(t *testing.T) {
		h, clock, first, second := staleSubs(t)
		clock.pass(12 * time.Hour)
		h.s.runAutoUpdates()
		if ns := taken(h, EvSubStale); len(ns) != 1 || ns[0].Title != "2 个订阅更新失败" || !ns[0].System || ns[0].Count != 1 {
			t.Fatalf("notices %+v", ns)
		}
		clock.pass(12 * time.Hour)
		h.s.runAutoUpdates()
		if ns := taken(h, EvSubStale); len(ns) != 0 {
			t.Fatalf("told again: %+v", ns)
		}
		// One recovers: the notice names the other, quietly.
		updatesAgain(h)
		must(t, h.s.UpdateSubscription(first.ID))
		if ns := taken(h, EvSubStale); len(ns) != 1 || ns[0].Title != "「乙机场」更新失败" || ns[0].System {
			t.Fatalf("notices %+v", ns)
		}
		must(t, h.s.DeleteSubscription(second.ID))
		withdrawn(t, h, EvSubStale)
	})
	t.Run("across a restart", func(t *testing.T) {
		h, clock, _, _ := staleSubs(t)
		clock.pass(12 * time.Hour)
		h.s.runAutoUpdates()
		h2 := restarted(t, h, clock)
		if _, ok := h2.s.standing(EvSubStale); !ok {
			t.Fatal("withdrawn before the subscriptions were tried again")
		}
		h2.s.runAutoUpdates()
		if ns := taken(h2, EvSubStale); len(ns) != 0 {
			t.Fatalf("told again after the restart: %+v", ns)
		}
	})
	t.Run("one goes after a restart", func(t *testing.T) {
		h, clock, _, second := staleSubs(t)
		clock.pass(12 * time.Hour)
		h.s.runAutoUpdates()
		h2 := restarted(t, h, clock)
		must(t, h.store.Delete(second.ID))
		h2.s.runAutoUpdates()
		if ns := taken(h2, EvSubStale); len(ns) != 1 || ns[0].Title != "「测试机场」更新失败" || ns[0].System {
			t.Fatalf("notices %+v", ns)
		}
	})
	t.Run("one joins after a restart", func(t *testing.T) {
		h, clock, _, second := staleSubs(t) // told of the first alone
		// The second worked until now: only what the notices say is older.
		_, err := h.s.mergeSub(second.ID, func(cur *model.Subscription) { cur.UpdatedAt = clock.now().Add(-18 * time.Hour) })
		must(t, err)
		h2 := restarted(t, h, clock)
		h2.s.runAutoUpdates()
		clock.pass(24 * time.Hour)
		h2.s.runAutoUpdates()
		ns := taken(h2, EvSubStale)
		if len(ns) == 0 || ns[len(ns)-1].Title != "2 个订阅更新失败" || !ns[len(ns)-1].System {
			t.Fatalf("notices %+v", ns)
		}
	})
	// told counts the system notifications of the next days.
	told := func(h *harness, clock *testClock) (n int) {
		for range 72 {
			h.s.runAutoUpdates()
			for _, x := range taken(h, EvSubStale) {
				if x.System {
					n++
				}
			}
			clock.pass(time.Hour)
		}
		return n
	}
	for name, updated := range map[string]time.Duration{"never updated": 0, "off for a month": 30 * 24 * time.Hour} {
		t.Run("one joins before a restart, "+name, func(t *testing.T) {
			h, clock := failingSub(t)
			if n := told(h, clock); n != 1 {
				t.Fatalf("told %d times of the first", n)
			}
			second := model.Subscription{Name: "乙机场", Source: "url", URL: "https://example.com/b", AutoUpdateHours: 6}
			if updated > 0 {
				second.UpdatedAt = clock.now().Add(-updated)
			}
			_, err := h.store.Put(second)
			must(t, err)
			h.s.runAutoUpdates()
			h2 := restarted(t, h, clock)
			if n := told(h2, clock); n != 1 {
				t.Fatalf("told %d times of the second", n)
			}
		})
	}
	t.Run("another interval before a restart", func(t *testing.T) {
		h, clock := failingSub(t)
		cur, _ := h.store.Current()
		cur.UpdatedAt = clock.now()
		_, err := h.store.Put(cur)
		must(t, err)
		if n := told(h, clock); n != 1 {
			t.Fatalf("told %d times", n)
		}
		must(t, h.s.EditSubscription(model.Subscription{ID: cur.ID, Name: cur.Name, URL: cur.URL, AutoUpdateHours: 24}))
		if n := told(restarted(t, h, clock), clock); n != 0 {
			t.Fatalf("told %d times again", n)
		}
	})
	t.Run("a notice that names nobody", func(t *testing.T) { // kept before Subjects was
		h, clock, _, _ := staleSubs(t)
		h.s.notes.mu.Lock()
		for id, n := range h.s.notes.live {
			n.Subjects = nil
			h.s.notes.live[id] = n
		}
		h.s.notes.mu.Unlock()
		h2 := restarted(t, h, clock)
		h2.s.runAutoUpdates()
		if ns := taken(h2, EvSubStale); len(ns) != 1 || !ns[0].System {
			t.Fatalf("notices %+v", ns)
		}
	})
}

// restarted is the service of the next run, which found the notices about
// subscriptions that stood in h.
func restarted(t *testing.T, h *harness, clock *testClock) *harness {
	t.Helper()
	var kept []Notice
	for _, ev := range []EventID{EvSubFailed, EvSubStale} {
		if n, ok := h.s.standing(ev); ok {
			kept = append(kept, n)
		}
	}
	data, err := json.Marshal(kept) // as they are kept
	must(t, err)
	kept = nil
	must(t, json.Unmarshal(data, &kept))
	clock.pass(time.Minute)
	s2, err := newServiceWith(h.s.opt, h.s.d)
	must(t, err)
	t.Cleanup(s2.Shutdown)
	s2.started = clock.now()
	s2.resumeNotices(kept)
	return &harness{s: s2}
}

// manyStale is a service with n subscriptions that fail for a day, told.
func manyStale(t *testing.T, n int) (*harness, *testClock) {
	t.Helper()
	h, clock := failingSub(t)
	for i := range n - 1 {
		_, err := h.store.Put(model.Subscription{Name: fmt.Sprint("机场", i), Source: "url", URL: fmt.Sprintf("https://example.com/%d", i), AutoUpdateHours: 6})
		must(t, err)
	}
	staleAgain(t, h, clock)
	return h, clock
}

func staleAgain(t *testing.T, h *harness, clock *testClock) {
	t.Helper()
	fetchFails(h)
	clock.pass(7 * time.Hour)
	h.s.runAutoUpdates()
	clock.pass(staleAfter)
	h.s.runAutoUpdates()
	stands(t, h, EvSubStale)
	h.s.TakeNotices()
}

// All of them work again: the notice goes, without first naming the ones
// that are still waiting for their turn.
func TestStaleSubsRecoverTogether(t *testing.T) {
	for name, update := range map[string]func(h *harness) error{
		"by themselves": func(h *harness) error { h.s.runAutoUpdates(); return nil },
		"by the user":   func(h *harness) error { return h.s.UpdateAllSubscriptions() },
	} {
		t.Run(name, func(t *testing.T) {
			h, clock := manyStale(t, 4)
			was, _ := h.s.standing(EvSubStale)
			records := len(h.s.elog.Recent(0))
			updatesAgain(h)
			clock.pass(7 * time.Hour)
			must(t, update(h))
			var over []Notice
			for _, n := range h.s.TakeNotices() {
				if n.Event != EvSubStale && n.Event != EvSubFailed {
					continue
				}
				if !n.Resolved {
					t.Errorf("told %+v", n)
				}
				if n.Event == EvSubStale {
					over = append(over, n)
				}
			}
			if len(over) != 1 || over[0].Count != was.Count {
				t.Errorf("withdrawn %+v, was %+v", over, was)
			}
			if now := h.s.elog.Recent(0); len(now) != records {
				t.Errorf("%d records, were %d: %+v", len(now), records, now)
			}
		})
	}
	t.Run("but one", func(t *testing.T) {
		h, clock := manyStale(t, 3)
		records := len(h.s.elog.Recent(0))
		updatesAgain(h)
		cur, _ := h.store.Current()
		h.s.d.prof = failingURL{h.prof, cur.URL}
		clock.pass(7 * time.Hour)
		if h.s.UpdateAllSubscriptions() == nil {
			t.Fatal("no error")
		}
		if ns := taken(h, EvSubStale); len(ns) != 1 || ns[0].Title != "「测试机场」更新失败" || ns[0].System {
			t.Fatalf("notices %+v", ns)
		}
		for _, r := range h.s.elog.Recent(0)[:len(h.s.elog.Recent(0))-records] {
			if strings.Contains(r.Message, string(EvSubStale)) {
				t.Errorf("recorded again: %+v", r)
			}
		}
	})
}

// Updates that end at once: none tells of a subscription another one has
// updated meanwhile, wherever it is held up.
func TestSettleSubsOneAtATime(t *testing.T) {
	for held := int32(1); held <= 5; held++ {
		h, clock, first, second := staleSubs(t)
		clock.pass(12 * time.Hour)
		h.s.runAutoUpdates()
		updatesAgain(h)
		must(t, h.s.updateSubForUser(first.ID))
		var asked atomic.Int32
		in, out, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
		h.s.d.now = func() time.Time { // settling and telling ask for the time
			if asked.Add(1) == held {
				close(in)
				<-out
			}
			return clock.now()
		}
		go func() { h.s.settleSubs(); close(done) }()
		select {
		case <-in:
		case <-done:
			asked.Store(100) // it asked less often
		}
		other := make(chan error, 1)
		go func() { other <- h.s.UpdateSubscription(second.ID) }()
		var err error
		select { // it waits for the first
		case err = <-other:
			close(out)
		case <-time.After(50 * time.Millisecond):
			close(out)
			err = <-other
		}
		must(t, err)
		<-done
		if n, ok := h.s.standing(EvSubStale); ok {
			t.Fatalf("held at %d: %+v stands though both were updated", held, n)
		}
	}
}

// An aggregate that was updated without one of its sources is updated.
func TestAggregateSourceProblemsAreNoFailure(t *testing.T) {
	h, clock := failingSub(t)
	agg, err := h.store.Put(model.Subscription{Name: "agg", Source: model.SourceAggregate, AutoUpdateHours: 6})
	must(t, err)
	built := func() {
		t.Helper()
		_, err := h.s.mergeSub(agg.ID, func(cur *model.Subscription) {
			applyAggregateReport(cur, model.AggregatePreview{Sources: []model.AggregateSourceReport{{Error: "x"}}}, clock.now())
		})
		must(t, err)
	}
	built()
	h.s.runAutoUpdates()
	stands(t, h, EvSubFailed)
	clock.pass(staleAfter)
	built()
	h.s.runAutoUpdates()
	stands(t, h, EvSubStale)
	updatesAgain(h)
	clock.pass(7 * time.Hour)
	built()
	h.s.runAutoUpdates()
	if cur, _ := h.store.Get(agg.ID); cur.LastError == "" || !cur.SourceProblems {
		t.Fatalf("aggregate %+v", cur)
	}
	for _, ev := range []EventID{EvSubFailed, EvSubStale} {
		if n, ok := h.s.standing(ev); ok {
			t.Errorf("still stands: %+v", n)
		}
	}

	// One that really fails keeps them.
	fetchFails(h)
	clock.pass(7 * time.Hour)
	h.s.runAutoUpdates() // the aggregate has no settings to build it from
	if cur, _ := h.store.Get(agg.ID); !updateFailed(cur) {
		t.Fatalf("aggregate %+v", cur)
	}
	updatesAgain(h)
	cur, _ := h.store.Current()
	must(t, h.s.UpdateSubscription(cur.ID))
	if _, ok := h.s.standing(EvSubFailed); !ok {
		t.Fatal("withdrawn while the aggregate fails")
	}
}

// A day of content that does not work counts across restarts too, though
// EvSubInvalid is all that was told of it.
func TestInvalidContentDayAcrossRestart(t *testing.T) {
	h, clock := failingSub(t)
	updatesAgain(h)
	h.prof.fetched = profile.Fetched{Data: []byte("proxies: [bad]\n")}
	h.core.validateErr = errors.New("proxy 'xx' not found")
	h.s.runAutoUpdates()
	kept := stands(t, h, EvSubInvalid)
	clock.pass(staleAfter - time.Hour)
	s2, err := newServiceWith(h.s.opt, h.s.d)
	must(t, err)
	defer s2.Shutdown()
	s2.started = clock.now()
	s2.resumeNotices([]Notice{kept})
	clock.pass(time.Hour)
	s2.runAutoUpdates()
	if _, ok := s2.standing(EvSubStale); !ok {
		t.Fatal("the day began again with the restart")
	}
}
