package app

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"lanflow/internal/syncfile"
)

// The data bundle follows the sync passphrase (specs/data-bundle-sync §3
// 修改或关闭同步口令, acceptance 6).

// dataFiles is every file under dir's data/, by relative path.
func dataFiles(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	root := filepath.Join(dir, dataDirName)
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		rel, _ := filepath.Rel(root, p)
		out[rel] = b
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func sameFiles(a, b map[string][]byte) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if !bytes.Equal(v, b[k]) {
			return false
		}
	}
	return true
}

func readManifest(t *testing.T, dir string) syncfile.DataManifest {
	t.Helper()
	m, err := syncfile.DecodeDataManifest(manifestBytes(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// dataKeyOf is h's current data key.
func dataKeyOf(t *testing.T, h *harness) []byte {
	t.Helper()
	h.s.cs.seal.mu.Lock()
	k := h.s.cs.seal.key
	h.s.cs.seal.mu.Unlock()
	dk, err := syncfile.DeriveDataKey(k)
	if err != nil {
		t.Fatal(err)
	}
	return dk
}

func TestDataBundleChangePassphraseReseals(t *testing.T) {
	t.Parallel()
	a, sa, b, _, dir := migrated(t)
	mustApply(t, b, mustPlan(t, b), nil) // B is in step, with its base
	// A changes its local subscription without syncing it.
	if err := sa.SetContent(dataLocalID, []byte("proxies: [local-a2]\n")); err != nil {
		t.Fatal(err)
	}
	oldKey := dataKeyOf(t, a)
	oldYAML := []byte(syncBytes(t, dir))
	m0 := readManifest(t, dir)
	f0 := dataFiles(t, dir)

	if err := a.s.SetSyncPassphrase(sealPass2); err != nil {
		t.Fatal(err)
	}
	newKey := dataKeyOf(t, a)
	m1 := readManifest(t, dir)
	if m1.Generation != m0.Generation+1 || m1.KeyCheck == m0.KeyCheck || m1.CheckKey(newKey) != nil || m1.Disabled {
		t.Fatalf("manifest after the change = %+v (before %+v)", m1, m0)
	}
	if len(m1.Items) != len(m0.Items) {
		t.Fatalf("items %d → %d", len(m0.Items), len(m1.Items))
	}
	f1 := dataFiles(t, dir)
	for i, e := range m1.Items {
		old := m0.Items[i]
		rel := filepath.Join(dataItemsDir, dataItemFile(e.Kind, e.ID))
		if e.Kind != old.Kind || e.ID != old.ID || e.MAC == old.MAC || e.FileSha256 == old.FileSha256 || bytes.Equal(f0[rel], f1[rel]) {
			t.Fatalf("item %s/%s not sealed again", e.Kind, e.ID)
		}
		if dataSHA(f1[rel]) != e.FileSha256 {
			t.Fatalf("item %s/%s: fileSha256 does not match the file", e.Kind, e.ID)
		}
		plain, err := syncfile.OpenDataItem(newKey, e.Kind, e.ID, f1[rel])
		if err != nil || syncfile.DataItemMAC(newKey, e.Kind, e.ID, plain) != e.MAC {
			t.Fatalf("item %s/%s under the new key: %v", e.Kind, e.ID, err)
		}
		if _, err := syncfile.OpenDataItem(oldKey, e.Kind, e.ID, f1[rel]); err == nil {
			t.Fatalf("item %s/%s still opens with the old key", e.Kind, e.ID)
		}
	}
	// The base moved with the key: A's unsynced change is still only its own.
	got := planStates(mustPlan(t, a))
	if got["local/"+dataLocalID] != "localChanged" || got["aggregate/"+dataAggID] != "same" || got["template/"+dataTplID] != "same" {
		t.Fatalf("A's plan after the change: %v", got)
	}

	// B still holds the old key. While its lanflow.yaml is the old one
	// (the folder's data/ arrived first), the bundle's key does not match.
	newYAML := []byte(syncBytes(t, dir))
	if err := os.WriteFile(filepath.Join(dir, syncfile.FileName), oldYAML, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := b.s.DataBundlePlan(false); !errors.Is(err, syncfile.ErrDataKeyMismatch) {
		t.Fatalf("B with the old key: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, syncfile.FileName), newYAML, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := b.s.DataBundlePlan(false); !errors.Is(err, ErrDataNeedsPassphrase) {
		t.Fatalf("B before the new passphrase: %v", err)
	}
	if err := b.s.UnlockSync(sealPass2); err != nil {
		t.Fatal(err)
	}
	for k, st := range planStates(mustPlan(t, b)) {
		if st != "same" {
			t.Fatalf("B after the new passphrase: %s is %s", k, st)
		}
	}
}

func TestDataBundleTurnOffPassphraseDisables(t *testing.T) {
	t.Parallel()
	a, _, _, _, dir := migrated(t)
	m0 := readManifest(t, dir)
	f0 := dataFiles(t, dir)

	if err := a.s.SetSyncPassphrase(""); err != nil {
		t.Fatal(err)
	}
	m1 := readManifest(t, dir)
	if !m1.Disabled || m1.Generation != m0.Generation+1 || m1.KeyCheck != m0.KeyCheck {
		t.Fatalf("manifest after turning off = %+v", m1)
	}
	if len(m1.Items) != len(m0.Items) {
		t.Fatalf("items %d → %d", len(m0.Items), len(m1.Items))
	}
	for i, e := range m1.Items {
		if e != m0.Items[i] {
			t.Fatalf("item changed: %+v → %+v", m0.Items[i], e)
		}
	}
	f1 := dataFiles(t, dir)
	delete(f0, dataManifestName)
	delete(f1, dataManifestName)
	if !sameFiles(f0, f1) {
		t.Fatal("turning the passphrase off changed or removed item files")
	}
	if _, err := a.s.DataBundlePlan(false); !errors.Is(err, ErrDataNeedsPassphrase) {
		t.Fatalf("plan without a passphrase: %v", err)
	}

	// A new passphrase leaves the disabled bundle as it is.
	before := dataFiles(t, dir)
	if err := a.s.SetSyncPassphrase(sealPass); err != nil {
		t.Fatal(err)
	}
	if !sameFiles(before, dataFiles(t, dir)) {
		t.Fatal("a new passphrase rewrote the disabled bundle")
	}
}

// heldSync puts a refused version of the sync file in the way of h.
func heldSync(h *harness, dir string) {
	h.s.cs.mu.Lock()
	h.s.cs.held = heldFile{path: filepath.Join(dir, syncfile.FileName), hash: "refused"}
	h.s.cs.mu.Unlock()
}

func TestDataBundleSyncPassphraseHeld(t *testing.T) {
	t.Parallel()
	a, _, _, _, dir := migrated(t)
	key := dataKeyOf(t, a)
	yaml := syncBytes(t, dir)
	files := dataFiles(t, dir)
	heldSync(a, dir)
	for _, pass := range []string{sealPass2, ""} {
		if err := a.s.SetSyncPassphrase(pass); !errors.Is(err, ErrSyncHeld) {
			t.Fatalf("SetSyncPassphrase(%q) while held: %v", pass, err)
		}
		if syncBytes(t, dir) != yaml || !sameFiles(files, dataFiles(t, dir)) || !bytes.Equal(key, dataKeyOf(t, a)) {
			t.Fatalf("SetSyncPassphrase(%q) while held changed something", pass)
		}
	}
}

func TestDataBundlePassphraseIncompleteChangesNothing(t *testing.T) {
	t.Parallel()
	a, _, _, _, dir := migrated(t)
	a.s.cs.download = func(string) error { return nil }
	key := dataKeyOf(t, a)
	yaml := syncBytes(t, dir)
	// One item is only an iCloud placeholder here.
	items := filepath.Join(dir, dataDirName, dataItemsDir)
	name := dataItemFile(syncfile.DataLocal, dataLocalID)
	if err := os.Rename(filepath.Join(items, name), filepath.Join(items, syncfile.PlaceholderName(name))); err != nil {
		t.Fatal(err)
	}
	files := dataFiles(t, dir)
	if err := a.s.SetSyncPassphrase(sealPass2); !errors.Is(err, ErrDataIncomplete) {
		t.Fatalf("change with an item not downloaded: %v", err)
	}
	if syncBytes(t, dir) != yaml || !sameFiles(files, dataFiles(t, dir)) || !bytes.Equal(key, dataKeyOf(t, a)) {
		t.Fatal("a refused change changed something")
	}
}

// failingSecrets is a keychain that refuses to store.
type failingSecrets struct{ *fakeSecrets }

func (failingSecrets) Set(string, []byte) error { return errors.New("keychain locked") }

func TestDataBundlePassphraseKeychainFailurePutsBack(t *testing.T) {
	t.Parallel()
	a, _, _, _, dir := migrated(t)
	key := dataKeyOf(t, a)
	yaml := syncBytes(t, dir)
	files := dataFiles(t, dir)
	a.s.cs.secrets = failingSecrets{a.s.cs.secrets.(*fakeSecrets)}
	if err := a.s.SetSyncPassphrase(sealPass2); err == nil {
		t.Fatal("the change did not fail")
	}
	if syncBytes(t, dir) != yaml || !sameFiles(files, dataFiles(t, dir)) || !bytes.Equal(key, dataKeyOf(t, a)) {
		t.Fatal("the failed change was not put back")
	}
	if got := planStates(mustPlan(t, a)); got["local/"+dataLocalID] != "same" {
		t.Fatalf("A's plan after the failed change: %v", got)
	}
}
