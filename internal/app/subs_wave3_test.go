package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"lanflow/internal/controller"
	"lanflow/internal/model"
	"lanflow/internal/profile"
)

const wave3SubYAML1 = "proxies:\n  - {name: node-a, type: ss, server: 1.1.1.1, port: 443, cipher: aes-128-gcm, password: p1}\n"
const wave3SubYAML2 = "proxies:\n  - {name: node-b, type: ss, server: 2.2.2.2, port: 443, cipher: aes-128-gcm, password: p2}\n"

// newRealStoreHarness creates a Service backed by a real *profile.Store and
// realProfile{} so conditional HTTP fetches and atomic Store.Update are
// exercised end-to-end.
func newRealStoreHarness(t *testing.T) (*harness, *profile.Store) {
	t.Helper()
	h := newHarness(t, nil)
	store, err := profile.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h.s.d.store = store
	h.s.d.prof = realProfile{}
	h.s.d.httpDirect = func(timeout time.Duration) *http.Client {
		return &http.Client{Timeout: timeout}
	}
	h.s.refreshStore(TopicSubs)
	return h, store
}

func TestSubUpdate304SkipsValidationAndReload(t *testing.T) {
	h, store := newRealStoreHarness(t)

	var (
		mu             sync.Mutex
		mode           = "200"
		gotIfNoneMatch string
		gotIfModSince  string
		hits           int
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits++
		gotIfNoneMatch = r.Header.Get("If-None-Match")
		gotIfModSince = r.Header.Get("If-Modified-Since")
		m := mode
		mu.Unlock()

		switch m {
		case "200":
			w.Header().Set("ETag", `"etag-1"`)
			w.Header().Set("Last-Modified", "Mon, 01 Jan 2026 00:00:00 GMT")
			w.Header().Set("Subscription-Userinfo", "upload=111; download=222; total=1000; expire=1800000000")
			_, _ = w.Write([]byte(wave3SubYAML1))
		case "304-plain":
			w.Header().Set("ETag", `"etag-2"`)
			w.WriteHeader(http.StatusNotModified)
		case "304-userinfo":
			w.Header().Set("Subscription-Userinfo", "upload=333; download=444; total=1000; expire=1800000000")
			w.WriteHeader(http.StatusNotModified)
		}
	}))
	defer srv.Close()

	now := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	h.s.d.now = func() time.Time { return now }

	sub, err := h.s.ImportSubscriptionURL(srv.URL, "Sub304", "", false, true)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if sub.ETag != `"etag-1"` || sub.LastModified != "Mon, 01 Jan 2026 00:00:00 GMT" || sub.ContentHash == "" {
		t.Fatalf("imported metadata incomplete: %+v", sub)
	}

	// Ensure core is running so ReloadConfig would be invoked if reload wasn't skipped.
	if err := h.s.StartCore(); err != nil {
		t.Fatalf("start core: %v", err)
	}
	// Seed a LastError to confirm 304 clears it.
	if _, err := store.Update(sub.ID, func(cur *model.Subscription) { cur.LastError = "old error" }); err != nil {
		t.Fatal(err)
	}

	h.core.mu.Lock()
	valBefore := len(h.core.validated)
	h.core.mu.Unlock()
	h.ctrl.mu.Lock()
	relBefore := h.ctrl.reloads
	h.ctrl.mu.Unlock()

	// 1. 304 without Subscription-Userinfo: skips validation & reload, updates UpdatedAt & ETag, keeps usage info.
	mu.Lock()
	mode = "304-plain"
	mu.Unlock()
	now = now.Add(time.Hour)
	if err := h.s.UpdateSubscription(sub.ID); err != nil {
		t.Fatalf("304-plain update: %v", err)
	}

	mu.Lock()
	inm, ims := gotIfNoneMatch, gotIfModSince
	mu.Unlock()
	if inm != `"etag-1"` || ims != "Mon, 01 Jan 2026 00:00:00 GMT" {
		t.Fatalf("conditional headers not sent: If-None-Match=%q If-Modified-Since=%q", inm, ims)
	}

	h.core.mu.Lock()
	valAfter1 := len(h.core.validated)
	h.core.mu.Unlock()
	h.ctrl.mu.Lock()
	relAfter1 := h.ctrl.reloads
	h.ctrl.mu.Unlock()
	if valAfter1 != valBefore || relAfter1 != relBefore {
		t.Fatalf("304 triggered validate/reload: val %d->%d rel %d->%d", valBefore, valAfter1, relBefore, relAfter1)
	}

	got1, _ := store.Get(sub.ID)
	if !got1.UpdatedAt.Equal(now) || got1.LastError != "" {
		t.Fatalf("UpdatedAt/LastError not updated: %+v", got1)
	}
	if got1.ETag != `"etag-2"` || got1.LastModified != "Mon, 01 Jan 2026 00:00:00 GMT" {
		t.Fatalf("ETag/LastModified unexpected: %+v", got1)
	}
	if got1.Upload != 111 || got1.Download != 222 || got1.Total != 1000 {
		t.Fatalf("usage info clobbered on 304 without userinfo: %+v", got1)
	}

	// 2. 304 WITH Subscription-Userinfo: updates usage info, still skips validation & reload.
	mu.Lock()
	mode = "304-userinfo"
	mu.Unlock()
	now = now.Add(time.Hour)
	if err := h.s.UpdateSubscription(sub.ID); err != nil {
		t.Fatalf("304-userinfo update: %v", err)
	}
	mu.Lock()
	inm = gotIfNoneMatch
	mu.Unlock()
	if inm != `"etag-2"` {
		t.Fatalf("updated ETag not sent: got %q", inm)
	}
	h.core.mu.Lock()
	valAfter2 := len(h.core.validated)
	h.core.mu.Unlock()
	h.ctrl.mu.Lock()
	relAfter2 := h.ctrl.reloads
	h.ctrl.mu.Unlock()
	if valAfter2 != valBefore || relAfter2 != relBefore {
		t.Fatalf("second 304 triggered validate/reload: val %d->%d rel %d->%d", valBefore, valAfter2, relBefore, relAfter2)
	}
	got2, _ := store.Get(sub.ID)
	if got2.Upload != 333 || got2.Download != 444 || !got2.UpdatedAt.Equal(now) {
		t.Fatalf("304 userinfo not updated: %+v", got2)
	}
}

func TestSubUpdate200SameSHA256SkipsValidationAndReload(t *testing.T) {
	h, store := newRealStoreHarness(t)

	var (
		mu       sync.Mutex
		body     = wave3SubYAML1
		userinfo = "upload=10; download=20; total=500; expire=1800000000"
		etag     = `"same-1"`
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		b, ui, et := body, userinfo, etag
		mu.Unlock()
		w.Header().Set("ETag", et)
		w.Header().Set("Subscription-Userinfo", ui)
		_, _ = w.Write([]byte(b))
	}))
	defer srv.Close()

	now := time.Date(2026, 5, 2, 10, 0, 0, 0, time.UTC)
	h.s.d.now = func() time.Time { return now }

	sub, err := h.s.ImportSubscriptionURL(srv.URL, "SubHash", "", false, true)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if err := h.s.StartCore(); err != nil {
		t.Fatalf("start core: %v", err)
	}
	h.core.mu.Lock()
	valBefore := len(h.core.validated)
	h.core.mu.Unlock()
	h.ctrl.mu.Lock()
	relBefore := h.ctrl.reloads
	h.ctrl.mu.Unlock()

	// 200 OK with identical YAML bytes but fresh Subscription-Userinfo and ETag -> skip validate & reload.
	mu.Lock()
	userinfo = "upload=55; download=66; total=500; expire=1800000000"
	etag = `"same-2"`
	mu.Unlock()
	now = now.Add(30 * time.Minute)
	if err := h.s.UpdateSubscription(sub.ID); err != nil {
		t.Fatalf("identical-body update: %v", err)
	}

	h.core.mu.Lock()
	valAfterSame := len(h.core.validated)
	h.core.mu.Unlock()
	h.ctrl.mu.Lock()
	relAfterSame := h.ctrl.reloads
	h.ctrl.mu.Unlock()
	if valAfterSame != valBefore || relAfterSame != relBefore {
		t.Fatalf("identical SHA-256 triggered validate/reload: val %d->%d rel %d->%d", valBefore, valAfterSame, relBefore, relAfterSame)
	}
	gotSame, _ := store.Get(sub.ID)
	if gotSame.Upload != 55 || gotSame.Download != 66 || gotSame.ETag != `"same-2"` || !gotSame.UpdatedAt.Equal(now) {
		t.Fatalf("metadata not updated on SHA-256 skip: %+v", gotSame)
	}

	// Now return different YAML bytes -> MUST validate and reload.
	mu.Lock()
	body = wave3SubYAML2
	etag = `"diff-3"`
	mu.Unlock()
	now = now.Add(30 * time.Minute)
	if err := h.s.UpdateSubscription(sub.ID); err != nil {
		t.Fatalf("changed-body update: %v", err)
	}
	h.core.mu.Lock()
	valAfterDiff := len(h.core.validated)
	h.core.mu.Unlock()
	h.ctrl.mu.Lock()
	relAfterDiff := h.ctrl.reloads
	h.ctrl.mu.Unlock()
	if valAfterDiff != valBefore+1 || relAfterDiff != relBefore+1 {
		t.Fatalf("changed body did not validate+reload once: val %d->%d rel %d->%d", valBefore, valAfterDiff, relBefore, relAfterDiff)
	}
	gotDiff, _ := store.Get(sub.ID)
	if gotDiff.ContentHash == gotSame.ContentHash || gotDiff.ContentHash == "" {
		t.Fatalf("ContentHash did not change: old=%q new=%q", gotSame.ContentHash, gotDiff.ContentHash)
	}
}

// wave3BatchProf implements composer + conditionalFetcher to verify bounded
// concurrency, Phase 1 -> Phase 2 barrier ordering, and deterministic errors.
type wave3BatchProf struct {
	fakeProf
	fetchFn func(ctx context.Context, rawURL string, opts profile.FetchOptions) (profile.Fetched, error)
}

func (p *wave3BatchProf) FetchConditional(ctx context.Context, _ *http.Client, rawURL string, opts profile.FetchOptions) (profile.Fetched, error) {
	return p.fetchFn(ctx, rawURL, opts)
}

func TestUpdateAllSubscriptionsBoundedParallelAndBarrier(t *testing.T) {
	h := newHarness(t, nil)
	// Remove default sub so we have full control.
	cur, _ := h.store.Current()
	_ = h.store.SetCurrent("")
	_ = h.store.Delete(cur.ID)

	const numURL = 6
	var urlIDs []string
	for i := 0; i < numURL; i++ {
		sub, err := h.store.Put(model.Subscription{
			Name:   fmt.Sprintf("URL-%d", i),
			Source: urlSubscriptionK,
			URL:    fmt.Sprintf("https://example.com/u%d", i),
		})
		if err != nil {
			t.Fatal(err)
		}
		_ = h.store.SetContent(sub.ID, []byte("proxies:\n  - {name: old, type: ss, server: 1.1.1.1, port: 1, cipher: aes-128-gcm, password: p}\n"))
		urlIDs = append(urlIDs, sub.ID)
	}

	// Add 2 aggregate subscriptions referencing URL-0 and URL-1.
	for i := 0; i < 2; i++ {
		agg, err := h.store.Put(model.Subscription{
			Name:   fmt.Sprintf("Agg-%d", i),
			Source: model.SourceAggregate,
		})
		if err != nil {
			t.Fatal(err)
		}
		spec := profile.DefaultAggregateSpec()
		spec.Sources = []model.AggregateSource{{ID: "s1", Kind: model.AggSourceSub, SubID: urlIDs[i]}}
		if err := h.store.SetAggregateSpec(agg.ID, spec); err != nil {
			t.Fatal(err)
		}
		_ = h.store.SetContent(agg.ID, []byte(wave3SubYAML1))
	}

	var (
		inFlight      atomic.Int32
		maxInFlight   atomic.Int32
		urlCompleted  atomic.Int32
		phase1DoneAll atomic.Bool
		sawStartTotal atomic.Bool
		sawProgress   atomic.Bool
	)

	// Observe Status().SubsUpdatingDone / SubsUpdatingTotal via OnChange.
	// Note: emitter coalesces TopicStatus/TopicSubs within coalesceWindow (100ms),
	// so intermediate done increments are also sampled deterministically inside fetchFn.
	off := h.s.OnChange(func(topic Topic) {
		if topic == TopicStatus || topic == TopicSubs {
			st := h.s.Status()
			if st.SubsUpdatingTotal == numURL+2 {
				sawStartTotal.Store(true)
				if st.SubsUpdatingDone > 0 && st.SubsUpdatingDone <= numURL+2 {
					sawProgress.Store(true)
				}
			}
		}
	})
	defer off()

	bp := &wave3BatchProf{
		fetchFn: func(_ context.Context, rawURL string, _ profile.FetchOptions) (profile.Fetched, error) {
			cur := inFlight.Add(1)
			for {
				prev := maxInFlight.Load()
				if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
					break
				}
			}
			// Once any earlier worker has finished, Status() must reflect SubsUpdatingDone > 0.
			if st := h.s.Status(); st.SubsUpdatingTotal == numURL+2 && st.SubsUpdatingDone > 0 && st.SubsUpdatingDone <= numURL+2 {
				sawProgress.Store(true)
			}
			time.Sleep(40 * time.Millisecond)
			if st := h.s.Status(); st.SubsUpdatingTotal == numURL+2 && st.SubsUpdatingDone > 0 && st.SubsUpdatingDone <= numURL+2 {
				sawProgress.Store(true)
			}
			inFlight.Add(-1)
			if urlCompleted.Add(1) == numURL {
				phase1DoneAll.Store(true)
			}
			if strings.HasSuffix(rawURL, "/u2") || strings.HasSuffix(rawURL, "/u4") {
				return profile.Fetched{}, errors.New("boom")
			}
			// Return a unique valid Clash YAML carrying a marker that aggregates can read.
			nodeName := "node-" + rawURL[len(rawURL)-2:]
			yamlBody := fmt.Sprintf("proxies:\n  - {name: %s, type: ss, server: 1.1.1.1, port: 443, cipher: aes-128-gcm, password: p}\n", nodeName)
			return profile.Fetched{Data: []byte(yamlBody)}, nil
		},
	}
	h.s.d.prof = bp

	err := h.s.UpdateAllSubscriptions()
	if err == nil {
		t.Fatal("expected error for failing URL-2 and URL-4")
	}
	// Deterministic error order: URL-2 must appear before URL-4.
	idx2 := strings.Index(err.Error(), "URL-2")
	idx4 := strings.Index(err.Error(), "URL-4")
	if idx2 < 0 || idx4 < 0 || idx2 >= idx4 {
		t.Fatalf("non-deterministic or missing failure names in %q", err.Error())
	}

	if got := maxInFlight.Load(); got < 2 || got > batchUpdateConcurrency {
		t.Fatalf("maxInFlight = %d, want in [2, %d]", got, batchUpdateConcurrency)
	}
	if !phase1DoneAll.Load() {
		t.Fatal("Phase 1 did not finish all URL subs")
	}

	// Verify Aggregate subs built from freshly updated Phase 1 URL content (barrier check!).
	for _, sub := range h.store.List() {
		if sub.Source != model.SourceAggregate {
			continue
		}
		raw, err := h.store.Content(sub.ID)
		if err != nil {
			t.Fatal(err)
		}
		wantNode := "node-u0"
		if sub.Name == "Agg-1" {
			wantNode = "node-u1"
		}
		if !strings.Contains(string(raw), wantNode) {
			t.Fatalf("%s did not see Phase 1 content %q:\n%s", sub.Name, wantNode, raw)
		}
	}

	// Progress must have been observed during batch and cleared after return.
	if !sawStartTotal.Load() {
		t.Fatal("expected OnChange to observe SubsUpdatingTotal at start of UpdateAllSubscriptions")
	}
	if !sawProgress.Load() {
		t.Fatal("expected SubsUpdatingDone/SubsUpdatingTotal progress during UpdateAllSubscriptions")
	}
	st := h.s.Status()
	if st.SubsUpdatingDone != 0 || st.SubsUpdatingTotal != 0 {
		t.Fatalf("progress not reset after UpdateAllSubscriptions: %d/%d", st.SubsUpdatingDone, st.SubsUpdatingTotal)
	}
}

func TestSubTryBeginUpdatingPreventsDuplicateConcurrentUpdates(t *testing.T) {
	h := newHarness(t, nil)
	cur, _ := h.store.Current()
	cur.AutoUpdateHours = 6
	cur.UpdatedAt = time.Now().Add(-12 * time.Hour)
	_, _ = h.store.Put(cur)

	started := make(chan struct{})
	release := make(chan struct{})
	var fetchCalls atomic.Int32

	h.s.d.prof = &wave3BatchProf{
		fetchFn: func(context.Context, string, profile.FetchOptions) (profile.Fetched, error) {
			if fetchCalls.Add(1) == 1 {
				close(started)
				<-release
			}
			return profile.Fetched{Data: []byte(wave3SubYAML1)}, nil
		},
	}

	done := make(chan error, 1)
	go func() {
		done <- h.s.UpdateSubscription(cur.ID)
	}()

	<-started

	// Concurrent manual update and autoUpdate must NOT duplicate the fetch or fail.
	if err := h.s.UpdateSubscription(cur.ID); err != nil {
		t.Fatalf("duplicate UpdateSubscription returned error: %v", err)
	}
	h.s.runAutoUpdates()

	if n := fetchCalls.Load(); n != 1 {
		t.Fatalf("duplicate concurrent fetch occurred: calls=%d, want 1", n)
	}
	h.s.mu.Lock()
	_, hasFail := h.s.state.autoFail[cur.ID]
	h.s.mu.Unlock()
	if hasFail {
		t.Fatal("runAutoUpdates recorded a failure while subscription was already updating")
	}

	close(release)
	if err := <-done; err != nil {
		t.Fatalf("first UpdateSubscription failed: %v", err)
	}
	if n := fetchCalls.Load(); n != 1 {
		t.Fatalf("total fetchCalls = %d, want 1", n)
	}
}

func TestSubAutoUpdateLoopCatchesUpOverdueOnStart(t *testing.T) {
	origDelay := autoUpdateStartDelay
	autoUpdateStartDelay = 15 * time.Millisecond
	t.Cleanup(func() { autoUpdateStartDelay = origDelay })

	h := newHarness(t, nil)
	cur, _ := h.store.Current()
	cur.AutoUpdateHours = 6
	cur.UpdatedAt = time.Now().Add(-8 * time.Hour) // overdue by 2h
	_, _ = h.store.Put(cur)

	var updated atomic.Bool
	h.s.d.prof = &wave3BatchProf{
		fetchFn: func(context.Context, string, profile.FetchOptions) (profile.Fetched, error) {
			updated.Store(true)
			return profile.Fetched{Data: []byte(wave3SubYAML1)}, nil
		},
	}

	h.s.goBackground(h.s.autoUpdateLoop)

	if !waitFor(func() bool { return updated.Load() }) {
		t.Fatal("autoUpdateLoop did not catch up overdue subscription shortly after start")
	}
}

// providerTestCtrl wraps *fakeCtrl to measure concurrency, refresh counts, and
// simulate per-provider failures for proxy/rule provider batch updates.
type providerTestCtrl struct {
	*fakeCtrl
	mu             sync.Mutex
	proxyInFlight  int
	proxyMaxFlight int
	proxyUpdated   []string
	proxyRefresh   int
	proxyFail      map[string]error

	ruleInFlight  int
	ruleMaxFlight int
	ruleUpdated   []string
	ruleRefresh   int
	ruleFail      map[string]error
}

func (c *providerTestCtrl) Proxies(ctx context.Context) (map[string]controller.Proxy, error) {
	c.mu.Lock()
	c.proxyRefresh++
	c.mu.Unlock()
	return c.fakeCtrl.Proxies(ctx)
}

func (c *providerTestCtrl) UpdateProxyProvider(_ context.Context, name string) error {
	c.mu.Lock()
	c.proxyInFlight++
	if c.proxyInFlight > c.proxyMaxFlight {
		c.proxyMaxFlight = c.proxyInFlight
	}
	err := c.proxyFail[name]
	c.mu.Unlock()

	time.Sleep(35 * time.Millisecond)

	c.mu.Lock()
	c.proxyInFlight--
	c.proxyUpdated = append(c.proxyUpdated, name)
	c.mu.Unlock()
	return err
}

func (c *providerTestCtrl) RuleProviders(ctx context.Context) (map[string]controller.RuleProvider, error) {
	c.mu.Lock()
	c.ruleRefresh++
	c.mu.Unlock()
	return c.fakeCtrl.RuleProviders(ctx)
}

func (c *providerTestCtrl) UpdateRuleProvider(_ context.Context, name string) error {
	c.mu.Lock()
	c.ruleInFlight++
	if c.ruleInFlight > c.ruleMaxFlight {
		c.ruleMaxFlight = c.ruleInFlight
	}
	err := c.ruleFail[name]
	c.mu.Unlock()

	time.Sleep(35 * time.Millisecond)

	c.mu.Lock()
	c.ruleInFlight--
	c.ruleUpdated = append(c.ruleUpdated, name)
	c.mu.Unlock()
	return err
}

func TestUpdateAllProxyProvidersBoundedParallel(t *testing.T) {
	h := newHarness(t, nil)
	pctrl := &providerTestCtrl{
		fakeCtrl:  h.ctrl,
		proxyFail: map[string]error{"p2": errors.New("timeout"), "p5": errors.New("500")},
	}
	h.s.d.ctrl = pctrl

	// Core stopped -> errCoreNotRunning.
	if err := h.s.UpdateAllProxyProviders(); !errors.Is(err, errCoreNotRunning) {
		t.Fatalf("stopped core err = %v, want errCoreNotRunning", err)
	}

	h.ctrl.pprovs = map[string]controller.ProxyProvider{
		"p1":         {Name: "p1", VehicleType: "HTTP"},
		"p2":         {Name: "p2", VehicleType: "HTTP"},
		"p3":         {Name: "p3", VehicleType: "File"},
		"p4":         {Name: "p4", VehicleType: "HTTP"},
		"p5":         {Name: "p5", VehicleType: "HTTP"},
		"p6":         {Name: "p6", VehicleType: "HTTP"},
		"inline":     {Name: "inline", VehicleType: "Inline"},
		"compatible": {Name: "compatible", VehicleType: "Compatible"},
	}
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	h.s.refreshProxies()

	pctrl.mu.Lock()
	refBefore := pctrl.proxyRefresh
	pctrl.mu.Unlock()

	err := h.s.UpdateAllProxyProviders()
	if err == nil {
		t.Fatal("expected error for failing p2 and p5")
	}
	i2, i5 := strings.Index(err.Error(), "p2"), strings.Index(err.Error(), "p5")
	if i2 < 0 || i5 < 0 || i2 >= i5 {
		t.Fatalf("unexpected error ordering/content: %q", err.Error())
	}

	pctrl.mu.Lock()
	gotUpdated := append([]string(nil), pctrl.proxyUpdated...)
	maxFlight := pctrl.proxyMaxFlight
	refDelta := pctrl.proxyRefresh - refBefore
	pctrl.mu.Unlock()

	sort.Strings(gotUpdated)
	want := []string{"p1", "p2", "p3", "p4", "p5", "p6"}
	if strings.Join(gotUpdated, ",") != strings.Join(want, ",") {
		t.Fatalf("updated = %v, want %v", gotUpdated, want)
	}
	if maxFlight < 2 || maxFlight > providerUpdateConcurrency {
		t.Fatalf("proxy provider concurrency = %d, want in [2, %d]", maxFlight, providerUpdateConcurrency)
	}
	if refDelta != 1 {
		t.Fatalf("refreshProxies called %d times, want 1", refDelta)
	}
}

func TestUpdateAllRuleProvidersBoundedParallel(t *testing.T) {
	h := newHarness(t, nil)
	pctrl := &providerTestCtrl{
		fakeCtrl: h.ctrl,
		ruleFail: map[string]error{"r1": errors.New("404"), "r4": errors.New("timeout")},
	}
	h.s.d.ctrl = pctrl

	if err := h.s.UpdateAllRuleProviders(); !errors.Is(err, errCoreNotRunning) {
		t.Fatalf("stopped core err = %v, want errCoreNotRunning", err)
	}

	h.ctrl.provs = map[string]controller.RuleProvider{
		"r1":     {Name: "r1", VehicleType: "HTTP"},
		"r2":     {Name: "r2", VehicleType: "HTTP"},
		"r3":     {Name: "r3", VehicleType: "File"},
		"r4":     {Name: "r4", VehicleType: "HTTP"},
		"r5":     {Name: "r5", VehicleType: "HTTP"},
		"r6":     {Name: "r6", VehicleType: "HTTP"},
		"inline": {Name: "inline", VehicleType: "Inline"},
	}
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	h.s.refreshProviders()

	pctrl.mu.Lock()
	refBefore := pctrl.ruleRefresh
	pctrl.mu.Unlock()

	err := h.s.UpdateAllRuleProviders()
	if err == nil {
		t.Fatal("expected error for failing r1 and r4")
	}
	i1, i4 := strings.Index(err.Error(), "r1"), strings.Index(err.Error(), "r4")
	if i1 < 0 || i4 < 0 || i1 >= i4 {
		t.Fatalf("unexpected error ordering/content: %q", err.Error())
	}

	pctrl.mu.Lock()
	gotUpdated := append([]string(nil), pctrl.ruleUpdated...)
	maxFlight := pctrl.ruleMaxFlight
	refDelta := pctrl.ruleRefresh - refBefore
	pctrl.mu.Unlock()

	sort.Strings(gotUpdated)
	want := []string{"r1", "r2", "r3", "r4", "r5", "r6"}
	if strings.Join(gotUpdated, ",") != strings.Join(want, ",") {
		t.Fatalf("updated = %v, want %v", gotUpdated, want)
	}
	if maxFlight < 2 || maxFlight > providerUpdateConcurrency {
		t.Fatalf("rule provider concurrency = %d, want in [2, %d]", maxFlight, providerUpdateConcurrency)
	}
	if refDelta != 1 {
		t.Fatalf("refreshProviders called %d times, want 1", refDelta)
	}
}
