package profile

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"lanflow/internal/model"
)

func TestFetchConditional304AndHeaders(t *testing.T) {
	t.Parallel()
	const (
		etagV1   = `"sub-etag-v1"`
		etagV2   = `"sub-etag-v2"`
		lastMod1 = "Mon, 01 Jan 2026 00:00:00 GMT"
		lastMod2 = "Tue, 02 Jan 2026 00:00:00 GMT"
	)

	var (
		mu             sync.Mutex
		gotIfNoneMatch string
		gotIfModSince  string
		mode           = "200"
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotIfNoneMatch = r.Header.Get("If-None-Match")
		gotIfModSince = r.Header.Get("If-Modified-Since")
		m := mode
		mu.Unlock()

		switch m {
		case "200":
			w.Header().Set("ETag", etagV1)
			w.Header().Set("Last-Modified", lastMod1)
			w.Header().Set("Subscription-Userinfo", "upload=100; download=200; total=1000; expire=1800000000")
			_, _ = w.Write([]byte(validSub))
		case "304-no-userinfo":
			w.Header().Set("ETag", etagV2)
			w.Header().Set("Last-Modified", lastMod2)
			w.WriteHeader(http.StatusNotModified)
		case "304-with-userinfo":
			w.Header().Set("Subscription-Userinfo", "upload=300; download=400; total=1000; expire=1800000000")
			w.WriteHeader(http.StatusNotModified)
		}
	}))
	defer srv.Close()

	// 1. Initial 200 OK captures ETag, Last-Modified, and HasUserInfo.
	f1, err := FetchConditional(context.Background(), srv.Client(), srv.URL, FetchOptions{UserAgent: "TestUA/1"})
	if err != nil {
		t.Fatalf("initial fetch: %v", err)
	}
	if f1.NotModified || !f1.HasUserInfo || f1.ETag != etagV1 || f1.LastModified != lastMod1 {
		t.Fatalf("f1 = %+v", f1)
	}
	if f1.Upload != 100 || f1.Download != 200 || f1.Total != 1000 {
		t.Fatalf("f1 userinfo = %d/%d/%d", f1.Upload, f1.Download, f1.Total)
	}

	// 2. Conditional 304 without Subscription-Userinfo: NotModified=true, HasUserInfo=false, updated ETag/LastModified.
	mu.Lock()
	mode = "304-no-userinfo"
	mu.Unlock()
	f2, err := FetchConditional(context.Background(), srv.Client(), srv.URL, FetchOptions{
		ETag:         etagV1,
		LastModified: lastMod1,
	})
	if err != nil {
		t.Fatalf("304 fetch: %v", err)
	}
	mu.Lock()
	inm, ims := gotIfNoneMatch, gotIfModSince
	mu.Unlock()
	if inm != etagV1 || ims != lastMod1 {
		t.Fatalf("sent headers: If-None-Match=%q If-Modified-Since=%q", inm, ims)
	}
	if !f2.NotModified || len(f2.Data) != 0 {
		t.Fatalf("expected NotModified with nil body: %+v", f2)
	}
	if f2.HasUserInfo {
		t.Fatalf("expected HasUserInfo=false on 304 without header")
	}
	if f2.ETag != etagV2 || f2.LastModified != lastMod2 {
		t.Fatalf("304 headers not captured: ETag=%q LastModified=%q", f2.ETag, f2.LastModified)
	}

	// 3. Conditional 304 with Subscription-Userinfo: HasUserInfo=true and parsed values.
	mu.Lock()
	mode = "304-with-userinfo"
	mu.Unlock()
	f3, err := FetchConditional(context.Background(), srv.Client(), srv.URL, FetchOptions{ETag: etagV2})
	if err != nil {
		t.Fatalf("304 with userinfo: %v", err)
	}
	if !f3.NotModified || !f3.HasUserInfo || f3.Upload != 300 || f3.Download != 400 || f3.Total != 1000 {
		t.Fatalf("f3 = %+v", f3)
	}

	// 4. Unconditional request receiving 304 must fail (cannot accept empty body without cached content).
	if _, err := Fetch(context.Background(), srv.Client(), srv.URL, ""); err == nil {
		t.Fatal("expected error when unconditional Fetch gets 304")
	}
}

func TestStoreUpdateConcurrentAndMetadataPersistence(t *testing.T) {
	t.Parallel()
	s, dir := openTestStore(t)

	sub, err := s.Put(model.Subscription{
		Name:         "Main",
		Source:       "url",
		URL:          "https://example.com/sub",
		ETag:         `"v1"`,
		LastModified: "Mon, 01 Jan 2026 00:00:00 GMT",
		ContentHash:  "deadbeef",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Verify metadata persists across reopen.
	sReopen, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := sReopen.Get(sub.ID)
	if !ok {
		t.Fatal("missing sub after reopen")
	}
	if got.ETag != `"v1"` || got.LastModified != "Mon, 01 Jan 2026 00:00:00 GMT" || got.ContentHash != "deadbeef" {
		t.Fatalf("metadata lost across reopen: %+v", got)
	}

	// Concurrent Store.Update calls touching disjoint fields must not clobber each other.
	const iters = 30
	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		for i := 1; i <= iters; i++ {
			if _, err := s.Update(sub.ID, func(cur *model.Subscription) {
				cur.Upload = int64(i)
				cur.ETag = fmt.Sprintf(`"e%d"`, i)
			}); err != nil {
				t.Errorf("worker 1: %v", err)
				return
			}
		}
	}()
	go func() {
		defer wg.Done()
		for i := 1; i <= iters; i++ {
			if _, err := s.Update(sub.ID, func(cur *model.Subscription) {
				cur.Download = int64(i * 10)
				cur.ContentHash = fmt.Sprintf("hash-%d", i)
			}); err != nil {
				t.Errorf("worker 2: %v", err)
				return
			}
		}
	}()
	go func() {
		defer wg.Done()
		for i := 1; i <= iters; i++ {
			now := time.Unix(int64(1700000000+i), 0)
			if _, err := s.Update(sub.ID, func(cur *model.Subscription) {
				cur.Name = fmt.Sprintf("Name-%d", i)
				cur.UpdatedAt = now
			}); err != nil {
				t.Errorf("worker 3: %v", err)
				return
			}
		}
	}()
	wg.Wait()

	final, ok := s.Get(sub.ID)
	if !ok {
		t.Fatal("sub vanished")
	}
	if final.Upload != iters || final.ETag != fmt.Sprintf(`"e%d"`, iters) {
		t.Fatalf("worker 1 updates clobbered: Upload=%d ETag=%q", final.Upload, final.ETag)
	}
	if final.Download != iters*10 || final.ContentHash != fmt.Sprintf("hash-%d", iters) {
		t.Fatalf("worker 2 updates clobbered: Download=%d ContentHash=%q", final.Download, final.ContentHash)
	}
	if final.Name != fmt.Sprintf("Name-%d", iters) || final.UpdatedAt.Unix() != 1700000000+iters {
		t.Fatalf("worker 3 updates clobbered: Name=%q UpdatedAt=%v", final.Name, final.UpdatedAt)
	}

	// Update on deleted/missing ID returns error and does not resurrect.
	if err := s.Delete(sub.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update(sub.ID, func(cur *model.Subscription) { cur.Name = "ghost" }); err == nil {
		t.Fatal("expected error updating deleted subscription")
	}
	if _, ok := s.Get(sub.ID); ok {
		t.Fatal("deleted subscription was resurrected")
	}
}
