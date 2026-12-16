package app

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/syncfile"
)

// A link subscription that arrives through lanflow.yaml on a new device
// uses the content saved in the data bundle instead of being downloaded
// (specs/sync-use-saved-content).

const (
	savedID      = "d4d4d4d4"
	savedLink    = "https://saved.example/sub?token=SAVED"
	savedContent = "proxies: [saved-on-a]\n"
	downloaded   = "proxies: [downloaded-on-b]\n"
)

// countingProf counts the subscription downloads of a device; while
// fail is set they fail.
type countingProf struct {
	*fakeProf
	mu   sync.Mutex
	n    int
	fail error
}

func (p *countingProf) Fetch(context.Context, *http.Client, string, string) (profile.Fetched, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.n++
	if p.fail != nil {
		return profile.Fetched{}, p.fail
	}
	return profile.Fetched{Data: []byte(downloaded)}, nil
}

func (p *countingProf) setFail(err error) {
	p.mu.Lock()
	p.fail = err
	p.mu.Unlock()
}

func (p *countingProf) fetches() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.n
}

// contentDevice is dataDevice with its downloads counted; before, when
// set, prepares the device before it joins dir.
func contentDevice(t *testing.T, dir string, first bool, before func(*harness)) (*harness, *profile.Store, *countingProf) {
	t.Helper()
	h, _, _ := syncHarness(t)
	if before != nil {
		before(h)
	}
	cp := &countingProf{fakeProf: h.prof}
	h.s.d.prof = cp
	store, err := profile.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h.s.d.store = store
	h.s.refreshStore(TopicSubs)
	if first {
		if err := h.s.SetConfigSync(model.SyncFolder, dir, ""); err != nil {
			t.Fatal(err)
		}
		if err := h.s.SetSyncPassphrase(sealPass); err != nil {
			t.Fatal(err)
		}
	} else {
		if err := h.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseFile); err != nil {
			t.Fatal(err)
		}
		if err := h.s.UnlockSync(sealPass); err != nil {
			t.Fatal(err)
		}
	}
	return h, store, cp
}

// savedPair is device A with a downloaded link subscription (24 h auto
// update) migrated into dir, the content included when withContent, and
// device B unlocked in the same folder. It returns the content item's
// manifest entry (zero without content).
func savedPair(t *testing.T, withContent bool) (b *harness, sb *profile.Store, cb *countingProf, entry syncfile.DataEntry, dir string) {
	t.Helper()
	return savedPairWith(t, withContent, nil, nil)
}

// savedPairWith is savedPair with folder changing dir after A's
// migration (as iCloud may not have delivered it to B yet) and before
// preparing B ahead of its joining; either may be nil.
func savedPairWith(t *testing.T, withContent bool, folder func(dir string), before func(*harness)) (b *harness, sb *profile.Store, cb *countingProf, entry syncfile.DataEntry, dir string) {
	t.Helper()
	dir = t.TempDir()
	a, sa, _ := contentDevice(t, dir, true, nil)
	if _, err := sa.Put(model.Subscription{ID: savedID, Name: "赔钱机场", Source: urlSubscriptionK, URL: savedLink,
		AutoUpdateHours: 24, UpdatedAt: time.Now().Add(-6 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := sa.SetContent(savedID, []byte(savedContent)); err != nil {
		t.Fatal(err)
	}
	a.s.refreshStore(TopicSubs)
	markDirty(a)
	step(a)
	p, err := a.s.DataBundlePlan(withContent)
	if err != nil {
		t.Fatal(err)
	}
	mustApply(t, a, p, nil)
	for _, e := range readManifest(t, dir).Items {
		if e.Kind == syncfile.DataContent && e.ID == savedID {
			entry = e
		}
	}
	if withContent && entry.ModifiedAt.IsZero() {
		t.Fatalf("A's manifest has no content item: %+v", readManifest(t, dir).Items)
	}
	if folder != nil {
		folder(dir)
	}
	b, sb, cb = contentDevice(t, dir, false, before)
	if sub, _ := sb.Get(savedID); sub.URL != savedLink {
		t.Fatalf("B's link after unlocking = %q", sub.URL)
	}
	return b, sb, cb, entry, dir
}

func storedContent(st *profile.Store, id string) string {
	data, _ := st.Content(id)
	return string(data)
}

// noDownload checks, after a moment for background work, that cp
// downloaded nothing.
func noDownload(t *testing.T, cp *countingProf, when string) {
	t.Helper()
	time.Sleep(50 * time.Millisecond)
	if n := cp.fetches(); n != 0 {
		t.Fatalf("%s: %d download(s)", when, n)
	}
}

func TestSyncedContentUsedWithoutDownload(t *testing.T) {
	t.Parallel()
	b, sb, cb, entry, _ := savedPair(t, true)
	if !b.s.contentWaiting(savedID) {
		t.Fatal("the new subscription does not wait for the bundle's content")
	}
	noDownload(t, cb, "while waiting")

	// B's first sync of the bundle, confirmed: the content arrives.
	res := mustApply(t, b, mustPlan(t, b), nil)
	if len(res.Errors) > 0 {
		t.Fatalf("apply errors: %v", res.Errors)
	}
	if got := storedContent(sb, savedID); got != savedContent {
		t.Fatalf("B's content = %q", got)
	}
	sub, _ := sb.Get(savedID)
	if !sub.UpdatedAt.Equal(entry.ModifiedAt) {
		t.Fatalf("UpdatedAt = %v, want the manifest's modifiedAt %v", sub.UpdatedAt, entry.ModifiedAt)
	}
	if b.s.contentWaiting(savedID) {
		t.Fatal("still waiting after the content was written")
	}
	if !waitFor(func() bool { cur, ok := sb.Current(); return ok && cur.ID == savedID }) {
		t.Fatal("the subscription did not become the current one")
	}
	// saved 0–1 s ago with a 24 h interval: the automatic update leaves it
	b.s.runAutoUpdates()
	noDownload(t, cb, "after the content arrived")
}

func TestSyncedContentMissingDownloads(t *testing.T) {
	t.Parallel()
	b, sb, cb, _, _ := savedPair(t, false)
	if b.s.contentWaiting(savedID) {
		t.Fatal("waiting for content the bundle does not have")
	}
	if !waitFor(func() bool { return cb.fetches() > 0 && storedContent(sb, savedID) == downloaded }) {
		t.Fatalf("not downloaded: %d download(s), content %q", cb.fetches(), storedContent(sb, savedID))
	}
}

func TestSyncedContentTimeoutDownloads(t *testing.T) {
	t.Parallel()
	b, sb, cb, _, _ := savedPair(t, true)
	if !b.s.contentWaiting(savedID) {
		t.Fatal("not waiting")
	}
	setWait := func(at time.Time) {
		b.s.dbs.waitMu.Lock()
		b.s.dbs.waits[savedID] = at
		b.s.dbs.waitMu.Unlock()
	}
	waitStart := func() time.Time {
		b.s.dbs.waitMu.Lock()
		defer b.s.dbs.waitMu.Unlock()
		return b.s.dbs.waits[savedID]
	}

	// Locked, the wait goes on however long it took; the clock starts at the unlock.
	setWait(time.Now().Add(-time.Hour))
	ss := &b.s.cs.seal
	ss.mu.Lock()
	key := ss.key
	ss.key = nil
	ss.mu.Unlock()
	if !b.s.checkContentWaits() || !b.s.contentWaiting(savedID) || !waitStart().IsZero() {
		t.Fatalf("locked: waiting %t, start %v", b.s.contentWaiting(savedID), waitStart())
	}
	ss.mu.Lock()
	ss.key = key
	ss.mu.Unlock()
	b.s.checkContentWaits()
	if start := waitStart(); start.IsZero() || time.Since(start) > time.Minute {
		t.Fatalf("the clock did not start at the unlock: %v", start)
	}
	noDownload(t, cb, "before the timeout")

	// Unlocked for more than 10 minutes without the content: downloaded.
	setWait(time.Now().Add(-contentWaitMax - time.Second))
	if b.s.checkContentWaits() {
		t.Fatal("a wait is left after the timeout")
	}
	if b.s.contentWaiting(savedID) {
		t.Fatal("still waiting after the timeout")
	}
	if !waitFor(func() bool { return cb.fetches() > 0 && storedContent(sb, savedID) == downloaded }) {
		t.Fatalf("not downloaded after the timeout: %d download(s)", cb.fetches())
	}
	if !waitFor(func() bool { cur, ok := sb.Current(); return ok && cur.ID == savedID }) {
		t.Fatal("the downloaded subscription did not become the current one")
	}
}

func TestSyncedContentDeletedEndsWait(t *testing.T) {
	t.Parallel()
	b, sb, cb, _, _ := savedPair(t, true)
	if err := sb.Delete(savedID); err != nil {
		t.Fatal(err)
	}
	if b.s.checkContentWaits() || b.s.contentWaiting(savedID) {
		t.Fatal("a deleted subscription still waits")
	}
	noDownload(t, cb, "after the deletion")
}

func TestSyncedContentAutoUpdateSkipsWaiting(t *testing.T) {
	t.Parallel()
	b, sb, cb, _, _ := savedPair(t, true)
	if sub, _ := sb.Get(savedID); !sub.UpdatedAt.IsZero() || sub.AutoUpdateHours != 24 {
		t.Fatalf("B's subscription = %+v", sub)
	}
	// never updated here and due, but waiting: skipped
	b.s.runAutoUpdates()
	if n := cb.fetches(); n != 0 {
		t.Fatalf("the automatic update downloaded a waiting subscription (%d)", n)
	}
	// without the wait the same tick downloads it
	b.s.endContentWait(savedID)
	b.s.runAutoUpdates()
	if n := cb.fetches(); n != 1 {
		t.Fatalf("downloads after the wait ended = %d", n)
	}
}

func TestSyncedContentKeepsNewerUpdatedAt(t *testing.T) {
	t.Parallel()
	b, sb, _, entry, _ := savedPair(t, true)
	newer := entry.ModifiedAt.Add(time.Hour).UTC().Truncate(time.Second)
	if _, err := sb.Update(savedID, func(s *model.Subscription) { s.UpdatedAt = newer }); err != nil {
		t.Fatal(err)
	}
	mustApply(t, b, mustPlan(t, b), nil)
	if got := storedContent(sb, savedID); got != savedContent {
		t.Fatalf("B's content = %q", got)
	}
	if sub, _ := sb.Get(savedID); !sub.UpdatedAt.Equal(newer) {
		t.Fatalf("UpdatedAt = %v, want this machine's newer %v", sub.UpdatedAt, newer)
	}
	if b.s.contentWaiting(savedID) {
		t.Fatal("still waiting after the content was written")
	}
}

// The data step writes the first manifest with content; a manifest that
// says otherwise is followed (specs/sync-use-saved-content §1).
func TestSyncedContentDataStepDefault(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, _, _ := contentDevice(t, dir, true, nil)
	rec, _, err := a.s.dataSyncPlan()
	if err != nil {
		t.Fatal(err)
	}
	if !rec.includeContent {
		t.Fatal("no manifest yet: the step does not include content")
	}
	p, err := a.s.DataBundlePlan(false)
	if err != nil {
		t.Fatal(err)
	}
	mustApply(t, a, p, nil)
	if readManifest(t, dir).Options.IncludeContent {
		t.Fatal("the user's migration without content wrote includeContent")
	}
	if rec, _, err = a.s.dataSyncPlan(); err != nil {
		t.Fatal(err)
	}
	if rec.includeContent {
		t.Fatal("the step overrode the manifest's includeContent=false")
	}
}

// waitOverdue backdates subscription id's wait on h past contentWaitMax.
func waitOverdue(h *harness, id string) {
	h.s.dbs.waitMu.Lock()
	if _, ok := h.s.dbs.waits[id]; ok {
		h.s.dbs.waits[id] = time.Now().Add(-contentWaitMax - time.Second)
	}
	h.s.dbs.waitMu.Unlock()
}

// The folder has data/ but B cannot read its manifest yet: the new link
// waits too (iCloud asked for a placeholder manifest), and the timeout
// still downloads it (specs/sync-use-saved-content, decision 6).
func TestSyncedContentUnreadManifestWaits(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		folder   func(t *testing.T, dir string)
		askWants bool
	}{
		{"placeholder", func(t *testing.T, dir string) {
			data := filepath.Join(dir, dataDirName)
			if err := os.Rename(filepath.Join(data, dataManifestName), filepath.Join(data, syncfile.PlaceholderName(dataManifestName))); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"missing", func(t *testing.T, dir string) {
			if err := os.Remove(filepath.Join(dir, dataDirName, dataManifestName)); err != nil {
				t.Fatal(err)
			}
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var mu sync.Mutex
			var asked []string
			b, sb, cb, _, dir := savedPairWith(t, true, func(dir string) { tc.folder(t, dir) }, func(h *harness) {
				h.s.cs.download = func(p string) error {
					mu.Lock()
					asked = append(asked, p)
					mu.Unlock()
					return nil
				}
			})
			if !b.s.contentWaiting(savedID) {
				t.Fatal("the new subscription does not wait while the manifest cannot be read")
			}
			noDownload(t, cb, "while waiting")
			manifest := filepath.Join(dir, dataDirName, dataManifestName)
			mu.Lock()
			got := false
			for _, p := range asked {
				got = got || p == manifest
			}
			mu.Unlock()
			if got != tc.askWants {
				t.Fatalf("iCloud asked for the manifest: %t, want %t (asked %v)", got, tc.askWants, asked)
			}

			waitOverdue(b, savedID)
			if b.s.checkContentWaits() || b.s.contentWaiting(savedID) {
				t.Fatal("still waiting after the timeout")
			}
			if !waitFor(func() bool { return cb.fetches() > 0 && storedContent(sb, savedID) == downloaded }) {
				t.Fatalf("not downloaded after the timeout: %d download(s)", cb.fetches())
			}
		})
	}
}

// No data/ in the folder at all: no bundle to wait for, downloaded at once.
func TestSyncedContentNoDataDirDownloads(t *testing.T) {
	t.Parallel()
	b, sb, cb, _, _ := savedPairWith(t, true, func(dir string) {
		if err := os.RemoveAll(filepath.Join(dir, dataDirName)); err != nil {
			t.Fatal(err)
		}
	}, nil)
	if b.s.contentWaiting(savedID) {
		t.Fatal("waiting without data/ in the folder")
	}
	if !waitFor(func() bool { return cb.fetches() > 0 && storedContent(sb, savedID) == downloaded }) {
		t.Fatalf("not downloaded: %d download(s), content %q", cb.fetches(), storedContent(sb, savedID))
	}
}

// A manual update while waiting: a failed one keeps the wait, a
// successful one ends it, and the timeout does not download again
// (specs/sync-use-saved-content, decision 7).
func TestSyncedContentUpdateEndsWait(t *testing.T) {
	t.Parallel()
	b, sb, cb, _, _ := savedPair(t, true)
	if !b.s.contentWaiting(savedID) {
		t.Fatal("not waiting")
	}
	cb.setFail(errors.New("offline"))
	if err := b.s.UpdateSubscription(savedID); err == nil {
		t.Fatal("the failing update succeeded")
	}
	if !b.s.contentWaiting(savedID) {
		t.Fatal("a failed update ended the wait")
	}
	cb.setFail(nil)
	if err := b.s.UpdateSubscription(savedID); err != nil {
		t.Fatal(err)
	}
	if b.s.contentWaiting(savedID) {
		t.Fatal("still waiting after a successful update")
	}
	if got := storedContent(sb, savedID); got != downloaded {
		t.Fatalf("content after the update = %q", got)
	}
	// ten minutes on: nothing is left to time out, nothing downloads again
	waitOverdue(b, savedID)
	if b.s.checkContentWaits() {
		t.Fatal("a wait is left")
	}
	b.s.runAutoUpdates()
	time.Sleep(50 * time.Millisecond)
	if n := cb.fetches(); n != 2 {
		t.Fatalf("downloads = %d, want the 2 manual ones", n)
	}
}
