package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"lanflow/internal/syncfile"
)

// evictData turns the file at path into an iCloud placeholder
// (".x.icloud"), as iCloud does when it has not downloaded it yet; the
// returned func downloads it back.
func evictData(t *testing.T, path string) (download func()) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ph := filepath.Join(filepath.Dir(path), syncfile.PlaceholderName(filepath.Base(path)))
	if err := os.WriteFile(ph, []byte("bplist00"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(ph); err != nil {
			t.Fatal(err)
		}
	}
}

// recordDownloads makes h's iCloud download requests land in the returned
// list.
func recordDownloads(h *harness) func() []string {
	var mu sync.Mutex
	var asked []string
	h.s.cs.mu.Lock()
	h.s.cs.download = func(p string) error {
		mu.Lock()
		asked = append(asked, p)
		mu.Unlock()
		return nil
	}
	h.s.cs.mu.Unlock()
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(asked)
	}
}

func TestDataBundleICloudPlaceholders(t *testing.T) {
	t.Parallel()
	_, _, b, sb, dir := migrated(t)
	asked := recordDownloads(b)
	dataDir := filepath.Join(dir, dataDirName)
	itemPath := func(kind syncfile.DataKind, id string) string {
		return filepath.Join(dataDir, dataItemsDir, dataItemFile(kind, id))
	}
	localPath, tplPath := itemPath(syncfile.DataLocal, dataLocalID), itemPath(syncfile.DataTemplate, dataTplID)
	manifestPath := filepath.Join(dataDir, dataManifestName)

	if got := dataPendingFiles(dataDir); len(got) != 0 {
		t.Fatalf("pending before eviction: %q", got)
	}
	dlLocal := evictData(t, localPath)
	dlTpl := evictData(t, tplPath)
	want := []string{localPath, tplPath}
	slices.Sort(want)
	if got := dataPendingFiles(dataDir); !slices.Equal(got, want) {
		t.Fatalf("pending = %q, want %q", got, want)
	}

	// The plan: every evicted file asked for, once; their items incomplete
	// (skip only), the rest planned as usual.
	p := mustPlan(t, b)
	st := planStates(p)
	if st["local/"+dataLocalID] != "incomplete" || st["template/"+dataTplID] != "incomplete" || st["aggregate/"+dataAggID] != "remoteOnly" {
		t.Fatalf("plan with placeholders = %v", st)
	}
	if got := asked(); !slices.Equal(got, want) {
		t.Fatalf("download requests = %q, want %q", got, want)
	}
	for _, it := range p.Items {
		if it.State == "incomplete" && (it.Default != "skip" || len(it.Allowed) != 1) {
			t.Fatalf("incomplete item choices: %+v", it)
		}
	}
	res := mustApply(t, b, p, nil) // collects again: asks again
	if res.Applied != 1 || len(res.Errors) != 0 {
		t.Fatalf("apply = %+v", res)
	}
	if _, ok := sb.Get(dataLocalID); ok {
		t.Fatal("applied an item not downloaded")
	}
	if _, ok := sb.Get(dataAggID); !ok {
		t.Fatal("the downloaded item was not applied")
	}

	// Downloaded: all ready, nothing more asked, the items plan again.
	n := len(asked())
	dlLocal()
	dlTpl()
	if got := dataPendingFiles(dataDir); len(got) != 0 {
		t.Fatalf("pending after download: %q", got)
	}
	st = planStates(mustPlan(t, b))
	if st["local/"+dataLocalID] != "remoteOnly" || st["template/"+dataTplID] != "remoteOnly" || st["aggregate/"+dataAggID] != "same" {
		t.Fatalf("plan after download = %v", st)
	}
	if got := asked(); len(got) != n {
		t.Fatalf("asked again with all ready: %q", got)
	}

	// The manifest itself a placeholder: no plan, and the items behind it
	// are asked for too.
	evictData(t, manifestPath)
	evictData(t, localPath)
	if _, err := b.s.DataBundlePlan(false); !errors.Is(err, ErrDataIncomplete) {
		t.Fatalf("plan with the manifest a placeholder: %v", err)
	}
	if got := asked()[n:]; !slices.Equal(got, []string{localPath, manifestPath}) {
		t.Fatalf("download requests = %q", got)
	}
}

func TestDataBundleICloudReadTimeout(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	defer close(release)
	blocked := func(string) ([]byte, error) { <-release; return []byte("late"), nil }
	start := time.Now()
	if _, err := readWithin(blocked, "items/local-x.lfd", time.Now().Add(20*time.Millisecond)); !errors.Is(err, errDataPlaceholder) {
		t.Fatalf("a read past its deadline: %v", err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("gave up after %v", d)
	}
	// a deadline already passed (the download was asked for long ago)
	if _, err := readWithin(blocked, "items/local-x.lfd", time.Now().Add(-time.Second)); !errors.Is(err, errDataPlaceholder) {
		t.Fatalf("a read past an old deadline: %v", err)
	}
	quick := func(string) ([]byte, error) { return []byte("data"), nil }
	if b, err := readWithin(quick, "x", time.Now().Add(dataHydrateTimeout)); err != nil || string(b) != "data" {
		t.Fatalf("a quick read = %q, %v", b, err)
	}
	empty := t.TempDir()
	gone := func(p string) ([]byte, error) { return os.ReadFile(filepath.Join(empty, p)) }
	if _, err := readWithin(gone, "x", time.Now().Add(dataHydrateTimeout)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a missing file: %v", err)
	}
}
