package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/syncfile"
)

// The data bundle's continuous sync (specs/data-bundle-sync, decision 16,
// acceptance 13): two devices with their own data directories share one
// sync folder; dataSyncStep is driven by hand, as the loop would.

// dataStep runs h's data bundle step past the (nanosecond) debounce, in
// the mode h's settings say.
func dataStep(h *harness) {
	auto := h.s.syncAutoActive()
	time.Sleep(2 * time.Millisecond)
	h.s.dataSyncStep(auto)
	time.Sleep(2 * time.Millisecond)
	h.s.dataSyncStep(auto)
}

// dataRecheck makes h's next step plan again even when nothing changed.
func dataRecheck(h *harness) {
	h.s.cs.mu.Lock()
	h.s.cs.data.recheckAt = time.Now().Add(-time.Second)
	h.s.cs.data.appliedFP = ""
	h.s.cs.mu.Unlock()
}

// syncedPair is migrated with B's first plan confirmed: both devices have
// synced the bundle once.
func syncedPair(t *testing.T) (a *harness, b *harness, dir string, sa, sb *profile.Store) {
	t.Helper()
	a, psa, b, psb, dir := migrated(t)
	mustApply(t, b, mustPlan(t, b), nil)
	dataStep(a)
	dataStep(b)
	a.s.TakeNotices()
	b.s.TakeNotices()
	return a, b, dir, psa, psb
}

func changedSpec() model.AggregateSpec {
	spec := dataSpec()
	spec.Sources = append(spec.Sources, model.AggregateSource{ID: "s2", Kind: model.AggSourceLinks, Links: "ss://changed"})
	return spec
}

func noticeTitles(ns []Notice) []string {
	var out []string
	for _, n := range ns {
		out = append(out, n.Title)
	}
	return out
}

func hasNotice(ns []Notice, title string) bool {
	for _, n := range ns {
		if n.Title == title {
			return true
		}
	}
	return false
}

func dataStatus(h *harness) model.DataSyncStatus { return h.s.ConfigSyncStatus().Data }

// Automatic mode: before B synced the bundle once it only counts; after,
// a change on A reaches B by the steps alone.
func TestDataBundleSyncAutoFollows(t *testing.T) {
	t.Parallel()
	_, _, b, sb0, _ := migrated(t)

	// B has never synced the bundle: the banner, nothing written.
	dataStep(b)
	if st := dataStatus(b); !st.Enabled || st.Pending != 3 || st.Conflicts != 0 || st.Generation != 1 || st.Error != "" {
		t.Fatalf("B before its first sync: %+v", st)
	}
	if _, ok := sb0.Get(dataLocalID); ok {
		t.Fatal("B's first sync was applied without a confirmation")
	}
	if _, err := os.Stat(b.s.dataStatePath()); !os.IsNotExist(err) {
		t.Fatalf("B's base written before a confirmation: %v", err)
	}
}

func TestDataBundleSyncAutoAppliesOneSidedChanges(t *testing.T) {
	t.Parallel()
	a, b, dir, sa, sb := syncedPair(t)
	if st := dataStatus(b); !st.Enabled || st.Pending != 0 || st.Conflicts != 0 {
		t.Fatalf("B after its first sync: %+v", st)
	}
	before := manifestBytes(t, dir)
	dataRecheck(a)
	dataStep(a)
	if !bytes.Equal(before, manifestBytes(t, dir)) {
		t.Fatal("a step without a change rewrote the manifest")
	}

	// A changes the aggregate's spec: A's step writes it out…
	if err := sa.SetAggregateSpec(dataAggID, changedSpec()); err != nil {
		t.Fatal(err)
	}
	a.s.markDataDirty()
	dataStep(a)
	m := readManifest(t, dir)
	if m.Generation != 2 {
		t.Fatalf("A's change not written: generation %d", m.Generation)
	}
	if st := dataStatus(a); st.Pending != 0 || st.Generation != 2 {
		t.Fatalf("A after writing: %+v", st)
	}
	// …and B's step applies it.
	dataStep(b)
	spec, ok := sb.AggregateSpec(dataAggID)
	if !ok || len(spec.Sources) != 2 || spec.Sources[1].Links != "ss://changed" {
		t.Fatalf("B's spec = %+v", spec)
	}
	if st := dataStatus(b); !st.Enabled || st.Pending != 0 || st.Conflicts != 0 || st.Generation != 2 {
		t.Fatalf("B after the change: %+v", st)
	}
	if ns := b.s.TakeNotices(); !hasNotice(ns, "已同步其他设备的订阅数据") {
		t.Fatalf("B's notices = %v", noticeTitles(ns))
	}
	if m2 := readManifest(t, dir); m2.Generation != 2 {
		t.Fatalf("B's apply rewrote the manifest: generation %d", m2.Generation)
	}

	// A deletes the template: B deletes it too.
	if err := sa.SetAggregateTemplates(nil); err != nil {
		t.Fatal(err)
	}
	a.s.markDataDirty()
	dataStep(a)
	dataStep(b)
	if tpls, _ := sb.AggregateTemplates(); len(tpls) != 0 {
		t.Fatalf("B's templates after A deleted it: %+v", tpls)
	}
}

// A local change is written dataLocalDelay (here the debounce) after it,
// and a folder change once it has been stable for the debounce.
func TestDataBundleSyncDebounce(t *testing.T) {
	t.Parallel()
	a, b, dir, sa, sb := syncedPair(t)
	const wait = 150 * time.Millisecond
	a.s.cs.debounce, b.s.cs.debounce = wait, wait
	time.Sleep(wait + 20*time.Millisecond) // the folder is stable: only the local delay counts

	if err := sa.SetContent(dataLocalID, []byte("proxies: [debounced]\n")); err != nil {
		t.Fatal(err)
	}
	a.s.markDataDirty()
	a.s.dataSyncStep(true)
	if g := readManifest(t, dir).Generation; g != 1 {
		t.Fatalf("written at once: generation %d", g)
	}
	time.Sleep(wait + 20*time.Millisecond)
	a.s.dataSyncStep(true)
	if g := readManifest(t, dir).Generation; g != 2 {
		t.Fatalf("not written after the delay: generation %d", g)
	}

	b.s.dataSyncStep(true) // sees the change
	b.s.dataSyncStep(true)
	if c, _ := sb.Content(dataLocalID); string(c) == "proxies: [debounced]\n" {
		t.Fatal("B applied a change that was not stable yet")
	}
	time.Sleep(wait + 20*time.Millisecond)
	b.s.dataSyncStep(true)
	if c, _ := sb.Content(dataLocalID); string(c) != "proxies: [debounced]\n" {
		t.Fatalf("B's content after the debounce = %q", c)
	}
}

// Manual mode counts what waits and writes nothing, on either side.
func TestDataBundleSyncManualOnlyCounts(t *testing.T) {
	t.Parallel()
	a, b, dir, sa, sb := syncedPair(t)
	if err := b.s.SetConfigSyncAuto(false); err != nil {
		t.Fatal(err)
	}
	if err := sa.SetAggregateSpec(dataAggID, changedSpec()); err != nil {
		t.Fatal(err)
	}
	a.s.markDataDirty()
	dataStep(a)

	dataStep(b)
	if st := dataStatus(b); !st.Enabled || st.Pending != 1 || st.Conflicts != 0 {
		t.Fatalf("B in manual mode: %+v", st)
	}
	if spec, _ := sb.AggregateSpec(dataAggID); len(spec.Sources) != 1 {
		t.Fatalf("manual mode applied the change: %+v", spec)
	}
	// A local change in manual mode is counted, not written.
	before := manifestBytes(t, dir)
	if err := sb.SetContent(dataLocalID, []byte("proxies: [manual-b]\n")); err != nil {
		t.Fatal(err)
	}
	b.s.markDataDirty()
	dataStep(b)
	if !bytes.Equal(before, manifestBytes(t, dir)) {
		t.Fatal("manual mode wrote the folder")
	}
	if st := dataStatus(b); st.Pending != 2 {
		t.Fatalf("B after a local change in manual mode: %+v", st)
	}
	if ns := b.s.TakeNotices(); len(ns) != 0 {
		t.Fatalf("manual mode showed notices: %v", noticeTitles(ns))
	}

	// Back to automatic: both changes go through.
	if err := b.s.SetConfigSyncAuto(true); err != nil {
		t.Fatal(err)
	}
	dataRecheck(b)
	dataStep(b)
	if spec, _ := sb.AggregateSpec(dataAggID); len(spec.Sources) != 2 {
		t.Fatalf("automatic mode did not apply A's change: %+v", spec)
	}
	if st := dataStatus(b); st.Pending != 0 || readManifest(t, dir).Generation != 3 {
		t.Fatalf("after automatic mode: %+v, generation %d", st, readManifest(t, dir).Generation)
	}
}

// A conflict is left for the user, counted and shown once; the items
// changed on one side are applied meanwhile.
func TestDataBundleSyncConflictNotifies(t *testing.T) {
	t.Parallel()
	a, b, dir, sa, sb := syncedPair(t)
	if err := sa.SetContent(dataLocalID, []byte("proxies: [from-a]\n")); err != nil {
		t.Fatal(err)
	}
	if err := sa.SetAggregateSpec(dataAggID, changedSpec()); err != nil {
		t.Fatal(err)
	}
	a.s.markDataDirty()
	dataStep(a)
	if err := sb.SetContent(dataLocalID, []byte("proxies: [from-b]\n")); err != nil {
		t.Fatal(err)
	}
	b.s.markDataDirty()
	m := readManifest(t, dir)

	dataStep(b)
	if c, _ := sb.Content(dataLocalID); string(c) != "proxies: [from-b]\n" {
		t.Fatalf("the conflict was overwritten on B: %q", c)
	}
	if spec, _ := sb.AggregateSpec(dataAggID); len(spec.Sources) != 2 {
		t.Fatalf("the one-sided change beside the conflict was not applied: %+v", spec)
	}
	for _, e := range readManifest(t, dir).Items {
		if e.Kind == syncfile.DataLocal && e.ID == dataLocalID {
			for _, old := range m.Items {
				if old.Kind == e.Kind && old.ID == e.ID && old.MAC != e.MAC {
					t.Fatal("the conflict was uploaded from B")
				}
			}
		}
	}
	st := b.s.ConfigSyncStatus()
	if st.Data.Conflicts != 1 || st.Data.Pending != 0 || !st.Data.Enabled {
		t.Fatalf("B's status: %+v", st.Data)
	}
	ns := b.s.TakeNotices()
	if !hasNotice(ns, "订阅数据有冲突") {
		t.Fatalf("no conflict notice: %v", noticeTitles(ns))
	}
	dataRecheck(b)
	dataStep(b)
	if ns := b.s.TakeNotices(); hasNotice(ns, "订阅数据有冲突") {
		t.Fatal("the same conflict was shown twice")
	}

	// The user decides in the plan: the conflict is gone.
	p := mustPlan(t, b)
	mustApply(t, b, p, map[string]string{"local/" + dataLocalID: "keepLocal"})
	dataStep(b)
	if st := dataStatus(b); st.Conflicts != 0 || st.Pending != 0 {
		t.Fatalf("after the user's choice: %+v", st)
	}
	dataStep(a)
	if c, _ := sa.Content(dataLocalID); string(c) != "proxies: [from-b]\n" {
		t.Fatalf("A after B kept its copy: %q", c)
	}
}

// Conflict copies of the bundle pause the automatic apply until they are
// moved away; nothing is deleted.
func TestDataBundleSyncConflictCopiesPause(t *testing.T) {
	t.Parallel()
	a, b, dir, sa, sb := syncedPair(t)
	if err := sa.SetAggregateSpec(dataAggID, changedSpec()); err != nil {
		t.Fatal(err)
	}
	a.s.markDataDirty()
	dataStep(a)
	cp := filepath.Join(dir, dataDirName, "manifest 2.json")
	if err := os.WriteFile(cp, manifestBytes(t, dir), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "data 2"), 0o700); err != nil {
		t.Fatal(err)
	}

	dataStep(b)
	if spec, _ := sb.AggregateSpec(dataAggID); len(spec.Sources) != 1 {
		t.Fatalf("applied beside conflict copies: %+v", spec)
	}
	st := dataStatus(b)
	if st.Pending != 1 || !strings.Contains(st.Error, "manifest 2.json") || !strings.Contains(st.Error, "data 2/") {
		t.Fatalf("B's status with copies: %+v", st)
	}
	if ns := b.s.TakeNotices(); !hasNotice(ns, "数据包有冲突副本") {
		t.Fatalf("no notice of the copies: %v", noticeTitles(ns))
	}
	if _, err := os.Stat(cp); err != nil {
		t.Fatalf("the copy was touched: %v", err)
	}

	if err := os.Remove(cp); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "data 2")); err != nil {
		t.Fatal(err)
	}
	dataStep(b)
	if spec, _ := sb.AggregateSpec(dataAggID); len(spec.Sources) != 2 {
		t.Fatalf("not applied after the copies went: %+v", spec)
	}
	if st := dataStatus(b); st.Error != "" || st.Pending != 0 {
		t.Fatalf("B's status after the copies went: %+v", st)
	}
}

// A refused (held) lanflow.yaml does not stop the data bundle, and the
// bundle does not touch lanflow.yaml.
func TestDataBundleSyncHeldFileDoesNotBlock(t *testing.T) {
	t.Parallel()
	a, b, dir, sa, sb := syncedPair(t)
	yaml := syncBytes(t, dir)
	heldSync(b, dir)
	if err := sa.SetAggregateSpec(dataAggID, changedSpec()); err != nil {
		t.Fatal(err)
	}
	a.s.markDataDirty()
	dataStep(a)
	dataStep(b)
	if spec, _ := sb.AggregateSpec(dataAggID); len(spec.Sources) != 2 {
		t.Fatalf("a held lanflow.yaml stopped the data bundle: %+v", spec)
	}
	if h, held := b.s.syncHeld(filepath.Join(dir, syncfile.FileName)); !held || h.hash != "refused" {
		t.Fatal("the data step released the held file")
	}
	if syncBytes(t, dir) != yaml {
		t.Fatal("the data step changed lanflow.yaml")
	}
}

// Without data/manifest.json there is no bundle: nothing is planned or
// written (moving data in is the user's migration), and turning sync off
// clears the status.
func TestDataBundleSyncNoBundleWritesNothing(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, sa := dataDevice(t, dir, true)
	dataFixture(t, sa)
	a.s.markDataDirty()
	dataStep(a)
	if _, err := os.Stat(filepath.Join(dir, dataDirName)); !os.IsNotExist(err) {
		t.Fatalf("data/ written without a migration: %v", err)
	}
	if st := dataStatus(a); st != (model.DataSyncStatus{}) {
		t.Fatalf("status without a bundle: %+v", st)
	}

	mustApply(t, a, mustPlan(t, a), nil)
	dataStep(a)
	if st := dataStatus(a); !st.Enabled || st.Generation != 1 {
		t.Fatalf("status after the migration: %+v", st)
	}
	if err := a.s.SetConfigSync(model.SyncOff, "", ""); err != nil {
		t.Fatal(err)
	}
	a.s.dataSyncStep(true)
	if st := dataStatus(a); st != (model.DataSyncStatus{}) {
		t.Fatalf("status with sync off: %+v", st)
	}
}

// Without the passphrase the step says why, and writes nothing.
func TestDataBundleSyncNeedsPassphrase(t *testing.T) {
	t.Parallel()
	_, _, _, _, dir := migrated(t)
	// C takes the file but does not unlock.
	c, _, _ := syncHarness(t)
	store, err := profile.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c.s.d.store = store
	if err := c.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseFile); err != nil {
		t.Fatal(err)
	}
	before := manifestBytes(t, dir)
	dataStep(c)
	st := dataStatus(c)
	if st.Enabled || st.Error != ErrDataNeedsPassphrase.Error() {
		t.Fatalf("status without the key: %+v", st)
	}
	if !bytes.Equal(before, manifestBytes(t, dir)) {
		t.Fatal("written without the key")
	}
	if ns := c.s.TakeNotices(); hasNotice(ns, "订阅数据未能同步") {
		t.Fatalf("notices = %v", noticeTitles(ns))
	}
	// Unlocking is picked up by the retry.
	if err := c.s.UnlockSync(sealPass); err != nil {
		t.Fatal(err)
	}
	c.s.cs.mu.Lock()
	retry := c.s.cs.data.recheckAt
	c.s.cs.mu.Unlock()
	if d := time.Until(retry); d > syncDownloadRetry {
		t.Fatalf("no early retry after an error: %v", d)
	}
	dataRecheck(c)
	dataStep(c)
	if st := dataStatus(c); !st.Enabled || st.Error != "" || st.Pending != 3 {
		t.Fatalf("status after unlocking: %+v", st)
	}
}

// A first sync with nothing to write records the base, so later changes
// are one-sided rather than conflicts.
func TestDataBundleSyncFirstSameRecordsBase(t *testing.T) {
	t.Parallel()
	a, _, b, sb, _ := migrated(t)
	// B already has the same items (e.g. from a .lanflow import).
	mustApply(t, b, mustPlan(t, b), nil)
	if err := os.Remove(b.s.dataStatePath()); err != nil {
		t.Fatal(err)
	}
	dataStep(b)
	if _, err := os.Stat(b.s.dataStatePath()); err != nil {
		t.Fatalf("no base after a first sync with nothing to write: %v", err)
	}
	if err := sb.SetContent(dataLocalID, []byte("proxies: [b-only]\n")); err != nil {
		t.Fatal(err)
	}
	b.s.markDataDirty()
	dataStep(b)
	dataStep(a)
	if st := dataStatus(b); st.Conflicts != 0 || st.Pending != 0 {
		t.Fatalf("B after its change: %+v", st)
	}
}

// The manifest's MAC and generation (specs/sync-integrity §4,
// acceptance 3): a manifest this machine cannot verify is planned but not
// applied automatically; the user's confirmed plan still is.

const unverifiedTitle = "数据包清单未通过验证"

// writeManifest replaces the folder's manifest with m as it is (its MAC
// left as given).
func writeManifest(t *testing.T, dir string, m syncfile.DataManifest) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, dataDirName, dataManifestName), m.Encode(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func countNotices(ns []Notice, title string) int {
	n := 0
	for _, x := range ns {
		if x.Title == title {
			n++
		}
	}
	return n
}

// Every manifest written is signed under the data key, and a signed one
// is synced automatically as before.
func TestDataBundleSyncManifestMAC(t *testing.T) {
	t.Parallel()
	a, b, dir, sa, sb := syncedPair(t)
	key := dataKeyOf(t, a)
	m := readManifest(t, dir)
	if m.MAC == "" || syncfile.VerifyDataManifest(m, key) != nil {
		t.Fatalf("the migrated manifest is not signed: %+v", m)
	}
	if strings.Count(string(manifestBytes(t, dir)), `"mac"`) < 1 {
		t.Fatal("no mac in the manifest file")
	}

	if err := sa.SetAggregateSpec(dataAggID, changedSpec()); err != nil {
		t.Fatal(err)
	}
	a.s.markDataDirty()
	dataStep(a)
	m2 := readManifest(t, dir)
	if m2.Generation != m.Generation+1 || syncfile.VerifyDataManifest(m2, key) != nil {
		t.Fatalf("A's automatic write is not signed: generation %d, %v", m2.Generation, syncfile.VerifyDataManifest(m2, key))
	}
	dataStep(b)
	if spec, _ := sb.AggregateSpec(dataAggID); len(spec.Sources) != 2 {
		t.Fatalf("a signed manifest was not applied automatically: %+v", spec)
	}
	if st := dataStatus(b); st.Unverified != "" || st.Pending != 0 || st.Generation != m2.Generation {
		t.Fatalf("B's status: %+v", st)
	}
	if ns := b.s.TakeNotices(); hasNotice(ns, unverifiedTitle) {
		t.Fatalf("B's notices = %v", noticeTitles(ns))
	}
	for _, h := range []*harness{a, b} {
		if st := dataStatus(h); st.Unverified != "" {
			t.Fatalf("status = %+v", st)
		}
	}
}

// A passphrase change signs the resealed manifest under the new data key;
// turning the passphrase off signs the disabled one under the old.
func TestDataBundleManifestMACPassphrase(t *testing.T) {
	t.Parallel()
	a, _, _, _, dir := migrated(t)
	oldKey := dataKeyOf(t, a)
	if err := a.s.SetSyncPassphrase(sealPass2); err != nil {
		t.Fatal(err)
	}
	newKey := dataKeyOf(t, a)
	m := readManifest(t, dir)
	if err := syncfile.VerifyDataManifest(m, newKey); err != nil {
		t.Fatalf("the resealed manifest under the new key: %v", err)
	}
	if err := syncfile.VerifyDataManifest(m, oldKey); err == nil {
		t.Fatal("the resealed manifest verifies under the old key")
	}

	if err := a.s.SetSyncPassphrase(""); err != nil {
		t.Fatal(err)
	}
	off := readManifest(t, dir)
	if !off.Disabled || off.Generation != m.Generation+1 || off.MAC == m.MAC {
		t.Fatalf("disabled manifest = %+v", off)
	}
	if err := syncfile.VerifyDataManifest(off, newKey); err != nil {
		t.Fatalf("the disabled manifest: %v", err)
	}
}

// A manifest that does not verify is not applied automatically: a
// tombstone added, its MAC taken out, an older generation put back. The
// status says why, the notice is shown once, and the plan the user
// confirms is applied.
func TestDataBundleSyncUnverified(t *testing.T) {
	t.Parallel()

	t.Run("tombstone", func(t *testing.T) {
		t.Parallel()
		_, b, dir, _, sb := syncedPair(t)
		before := readManifest(t, dir)
		m := before
		m.Items = append([]syncfile.DataEntry(nil), before.Items...)
		for i, e := range m.Items {
			if e.Kind == syncfile.DataTemplate {
				m.Items[i] = syncfile.DataEntry{Kind: e.Kind, ID: e.ID, Deleted: true, ModifiedAt: time.Now().UTC()}
			}
		}
		writeManifest(t, dir, m) // the old MAC no longer matches
		yaml := syncBytes(t, dir)

		dataStep(b)
		if tpls, _ := sb.AggregateTemplates(); len(tpls) != 1 {
			t.Fatalf("a tampered tombstone deleted the template: %+v", tpls)
		}
		st := dataStatus(b)
		if st.Unverified != dataUnverifiedNote(model.SyncUnverifiedBadMAC) || st.Unverified == "" || st.Pending != 1 || !st.Enabled {
			t.Fatalf("B's status: %+v", st)
		}
		if ns := b.s.TakeNotices(); countNotices(ns, unverifiedTitle) != 1 {
			t.Fatalf("B's notices = %v", noticeTitles(ns))
		}
		dataRecheck(b)
		dataStep(b)
		if ns := b.s.TakeNotices(); hasNotice(ns, unverifiedTitle) {
			t.Fatal("the same manifest was shown twice")
		}
		if tpls, _ := sb.AggregateTemplates(); len(tpls) != 1 {
			t.Fatalf("deleted on the recheck: %+v", tpls)
		}
		if syncBytes(t, dir) != yaml {
			t.Fatal("the data step changed lanflow.yaml")
		}

		// The user sees the plan and confirms it.
		p := mustPlan(t, b)
		if got := planStates(p)["template/"+dataTplID]; got == "same" || got == "" {
			t.Fatalf("the plan does not show the deletion: %v", planStates(p))
		}
		mustApply(t, b, p, nil)
		if tpls, _ := sb.AggregateTemplates(); len(tpls) != 0 {
			t.Fatalf("the confirmed plan was not applied: %+v", tpls)
		}
	})

	t.Run("nomac", func(t *testing.T) {
		t.Parallel()
		a, b, dir, sa, sb := syncedPair(t)
		if err := sa.SetAggregateSpec(dataAggID, changedSpec()); err != nil {
			t.Fatal(err)
		}
		a.s.markDataDirty()
		dataStep(a)
		m := readManifest(t, dir)
		m.MAC = ""
		writeManifest(t, dir, m)

		dataStep(b)
		if spec, _ := sb.AggregateSpec(dataAggID); len(spec.Sources) != 1 {
			t.Fatalf("a manifest without a MAC was applied: %+v", spec)
		}
		if st := dataStatus(b); st.Unverified != dataUnverifiedNote(model.SyncUnverifiedUnsigned) || st.Pending != 1 {
			t.Fatalf("B's status: %+v", st)
		}
		if ns := b.s.TakeNotices(); countNotices(ns, unverifiedTitle) != 1 {
			t.Fatalf("B's notices = %v", noticeTitles(ns))
		}
		// Manual mode says why as well, without a notice.
		if err := b.s.SetConfigSyncAuto(false); err != nil {
			t.Fatal(err)
		}
		dataRecheck(b)
		dataStep(b)
		if st := dataStatus(b); st.Unverified == "" {
			t.Fatalf("manual mode: %+v", st)
		}
		mustApply(t, b, mustPlan(t, b), nil)
		if spec, _ := sb.AggregateSpec(dataAggID); len(spec.Sources) != 2 {
			t.Fatalf("the confirmed plan was not applied: %+v", spec)
		}
	})

	t.Run("nomac local change", func(t *testing.T) {
		// Nor is this machine's change written over an unverified manifest.
		t.Parallel()
		_, b, dir, _, sb := syncedPair(t)
		m := readManifest(t, dir)
		m.MAC = ""
		writeManifest(t, dir, m)
		before := manifestBytes(t, dir)
		if err := sb.SetContent(dataLocalID, []byte("proxies: [b-unverified]\n")); err != nil {
			t.Fatal(err)
		}
		b.s.markDataDirty()
		dataStep(b)
		if !bytes.Equal(before, manifestBytes(t, dir)) {
			t.Fatal("a local change was written automatically over an unverified manifest")
		}
		if st := dataStatus(b); st.Unverified == "" || st.Pending != 1 {
			t.Fatalf("B's status: %+v", st)
		}
		// Confirmed, it is written, and the manifest is signed again.
		mustApply(t, b, mustPlan(t, b), nil)
		if err := syncfile.VerifyDataManifest(readManifest(t, dir), dataKeyOf(t, b)); err != nil {
			t.Fatalf("the manifest written from the confirmed plan: %v", err)
		}
		dataRecheck(b)
		dataStep(b)
		if st := dataStatus(b); st.Unverified != "" {
			t.Fatalf("B's status after the confirmed write: %+v", st)
		}
	})
}

// An older manifest put back with its own (valid) MAC is a rollback: not
// applied automatically, applied when the user confirms the plan.
func TestDataBundleSyncRollback(t *testing.T) {
	t.Parallel()
	a, b, dir, sa, sb := syncedPair(t)
	old := dataFiles(t, dir)
	if err := sa.SetAggregateSpec(dataAggID, changedSpec()); err != nil {
		t.Fatal(err)
	}
	a.s.markDataDirty()
	dataStep(a)
	dataStep(b)
	if spec, _ := sb.AggregateSpec(dataAggID); len(spec.Sources) != 2 {
		t.Fatalf("B did not take A's change: %+v", spec)
	}
	seen := readManifest(t, dir).Generation
	b.s.TakeNotices()

	// Every file of the older generation put back.
	for rel, data := range old {
		if err := os.WriteFile(filepath.Join(dir, dataDirName, rel), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	m := readManifest(t, dir)
	if m.Generation >= seen || syncfile.VerifyDataManifest(m, dataKeyOf(t, b)) != nil {
		t.Fatalf("the replayed manifest: generation %d (seen %d), %v", m.Generation, seen, syncfile.VerifyDataManifest(m, dataKeyOf(t, b)))
	}

	dataStep(b)
	if spec, _ := sb.AggregateSpec(dataAggID); len(spec.Sources) != 2 {
		t.Fatalf("a replayed manifest was applied automatically: %+v", spec)
	}
	st := dataStatus(b)
	if st.Unverified != dataUnverifiedNote(model.SyncUnverifiedRollback) || st.Pending != 1 {
		t.Fatalf("B's status: %+v", st)
	}
	if ns := b.s.TakeNotices(); countNotices(ns, unverifiedTitle) != 1 {
		t.Fatalf("B's notices = %v", noticeTitles(ns))
	}
	// The user confirms the plan: it is applied.
	mustApply(t, b, mustPlan(t, b), nil)
	if spec, _ := sb.AggregateSpec(dataAggID); len(spec.Sources) != 1 {
		t.Fatalf("the confirmed plan was not applied: %+v", spec)
	}
}

// Decision 14: the user's confirmed plan over an unverified manifest
// writes the manifest again, signed (decision 15 for its generation): the
// automatic sync goes on, on every device.
func TestDataBundleSyncUnverifiedConfirmSigns(t *testing.T) {
	t.Parallel()
	a, b, dir, sa, sb := syncedPair(t)
	if err := sa.SetAggregateSpec(dataAggID, changedSpec()); err != nil {
		t.Fatal(err)
	}
	a.s.markDataDirty()
	dataStep(a)
	m := readManifest(t, dir)
	m.MAC = ""
	writeManifest(t, dir, m)
	dataStep(b)
	dataStep(a)
	if sa, sb := dataStatus(a), dataStatus(b); sa.Unverified == "" || sb.Unverified == "" {
		t.Fatalf("before confirming: A %+v, B %+v", sa, sb)
	}

	// B's plan only changes B; confirmed, the manifest is written again.
	mustApply(t, b, mustPlan(t, b), nil)
	if spec, _ := sb.AggregateSpec(dataAggID); len(spec.Sources) != 2 {
		t.Fatalf("the confirmed plan was not applied: %+v", spec)
	}
	m2 := readManifest(t, dir)
	if m2.Generation != m.Generation+1 || syncfile.VerifyDataManifest(m2, dataKeyOf(t, b)) != nil {
		t.Fatalf("after confirming: generation %d (was %d), %v", m2.Generation, m.Generation, syncfile.VerifyDataManifest(m2, dataKeyOf(t, b)))
	}
	if len(m2.Items) != len(m.Items) {
		t.Fatalf("entries %d → %d", len(m.Items), len(m2.Items))
	}
	for i, e := range m2.Items {
		if old := m.Items[i]; e.Kind != old.Kind || e.ID != old.ID || e.MAC != old.MAC || e.FileSha256 != old.FileSha256 {
			t.Fatalf("an entry the user took changed: %+v → %+v", old, e)
		}
	}
	b.s.TakeNotices()
	a.s.TakeNotices()

	// Both devices sync automatically again.
	for _, h := range []*harness{a, b} {
		dataRecheck(h)
		dataStep(h)
		if st := dataStatus(h); st.Unverified != "" || st.Pending != 0 {
			t.Fatalf("after B confirmed: %+v", st)
		}
		if ns := h.s.TakeNotices(); hasNotice(ns, unverifiedTitle) {
			t.Fatalf("notices = %v", noticeTitles(ns))
		}
	}
	if err := sa.SetContent(dataLocalID, []byte("proxies: [a-after-confirm]\n")); err != nil {
		t.Fatal(err)
	}
	a.s.markDataDirty()
	dataStep(a)
	dataStep(b)
	if c, _ := sb.Content(dataLocalID); string(c) != "proxies: [a-after-confirm]\n" {
		t.Fatalf("A's change did not reach B automatically: %q", c)
	}
}

// Decision 14: a tombstone of an unverified manifest the user skipped is
// not signed into the manifest written; the other device keeps the item.
func TestDataBundleSyncUnverifiedSkippedTombstone(t *testing.T) {
	t.Parallel()
	a, b, dir, sa, sb := syncedPair(t)
	m := readManifest(t, dir)
	for i, e := range m.Items {
		if e.Kind == syncfile.DataTemplate {
			m.Items[i] = syncfile.DataEntry{Kind: e.Kind, ID: e.ID, Deleted: true, ModifiedAt: time.Now().UTC()}
		}
	}
	writeManifest(t, dir, m)
	dataStep(b)
	if st := dataStatus(b); st.Unverified != dataUnverifiedNote(model.SyncUnverifiedBadMAC) {
		t.Fatalf("B's status: %+v", st)
	}

	mustApply(t, b, mustPlan(t, b), map[string]string{"template/" + dataTplID: "skip"})
	m2 := readManifest(t, dir)
	if syncfile.VerifyDataManifest(m2, dataKeyOf(t, b)) != nil {
		t.Fatal("the manifest written after confirming is not signed")
	}
	for _, e := range m2.Items {
		if e.Kind == syncfile.DataTemplate && e.ID == dataTplID && e.Deleted {
			t.Fatalf("the skipped tombstone was signed: %+v", e)
		}
	}
	if tpls, _ := sb.AggregateTemplates(); len(tpls) != 1 {
		t.Fatalf("B lost the template it skipped: %+v", tpls)
	}

	// Neither device deletes the template afterwards.
	for i := 0; i < 2; i++ {
		for _, h := range []*harness{a, b} {
			dataRecheck(h)
			dataStep(h)
			if st := dataStatus(h); st.Unverified != "" {
				t.Fatalf("status: %+v", st)
			}
		}
	}
	if tpls, _ := sa.AggregateTemplates(); len(tpls) != 1 {
		t.Fatalf("A deleted the template: %+v", tpls)
	}
	if tpls, _ := sb.AggregateTemplates(); len(tpls) != 1 {
		t.Fatalf("B deleted the template: %+v", tpls)
	}
}

// Decision 14: an older item of an unverified manifest the user skipped
// is replaced by this machine's version (sealed again, the base moved).
func TestDataBundleSyncUnverifiedSkippedOldItem(t *testing.T) {
	t.Parallel()
	a, b, dir, sa, sb := syncedPair(t)
	old := dataFiles(t, dir)
	if err := sa.SetAggregateSpec(dataAggID, changedSpec()); err != nil {
		t.Fatal(err)
	}
	a.s.markDataDirty()
	dataStep(a)
	dataStep(b)
	current := readManifest(t, dir)
	for rel, data := range old { // the older generation put back
		if err := os.WriteFile(filepath.Join(dir, dataDirName, rel), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	dataStep(b)
	if st := dataStatus(b); st.Unverified != dataUnverifiedNote(model.SyncUnverifiedRollback) {
		t.Fatalf("B's status: %+v", st)
	}

	mustApply(t, b, mustPlan(t, b), map[string]string{"aggregate/" + dataAggID: "skip"})
	if spec, _ := sb.AggregateSpec(dataAggID); len(spec.Sources) != 2 {
		t.Fatalf("B took the skipped item: %+v", spec)
	}
	m2 := readManifest(t, dir)
	key := dataKeyOf(t, b)
	if syncfile.VerifyDataManifest(m2, key) != nil || m2.Generation != current.Generation+1 {
		t.Fatalf("after confirming: generation %d (seen %d), %v", m2.Generation, current.Generation, syncfile.VerifyDataManifest(m2, key))
	}
	var want string
	for _, e := range current.Items {
		if e.Kind == syncfile.DataAggregate && e.ID == dataAggID {
			want = e.MAC
		}
	}
	found := false
	for _, e := range m2.Items {
		if e.Kind != syncfile.DataAggregate || e.ID != dataAggID {
			continue
		}
		found = true
		if e.MAC != want {
			t.Fatalf("the skipped old item was kept: MAC %s, want B's %s", e.MAC, want)
		}
		f, err := os.ReadFile(filepath.Join(dir, dataDirName, dataItemsDir, dataItemFile(e.Kind, e.ID)))
		if err != nil || dataSHA(f) != e.FileSha256 {
			t.Fatalf("the item file: %v", err)
		}
		if plain, err := syncfile.OpenDataItem(key, e.Kind, e.ID, f); err != nil || syncfile.DataItemMAC(key, e.Kind, e.ID, plain) != want {
			t.Fatalf("the item file does not hold B's version: %v", err)
		}
	}
	if !found {
		t.Fatal("the skipped item is gone from the manifest though B has it")
	}
	if got := b.s.readDataState().Items["aggregate/"+dataAggID]; got != want {
		t.Fatalf("B's base %s, want %s", got, want)
	}

	// Nothing waits on either device; A keeps its (= B's) version.
	for _, h := range []*harness{a, b} {
		dataRecheck(h)
		dataStep(h)
		if st := dataStatus(h); st.Unverified != "" || st.Pending != 0 || st.Conflicts != 0 {
			t.Fatalf("status: %+v", st)
		}
	}
	if spec, _ := sa.AggregateSpec(dataAggID); len(spec.Sources) != 2 {
		t.Fatalf("A's spec: %+v", spec)
	}
}

// Decision 15: a manifest written is past both the folder's generation
// and the one this machine synced: after a rollback the user confirmed,
// the other devices do not take it for a rollback.
func TestDataBundleSyncRollbackGeneration(t *testing.T) {
	t.Parallel()
	a, b, dir, sa, sb := syncedPair(t)
	old := dataFiles(t, dir)
	if err := sa.SetAggregateSpec(dataAggID, changedSpec()); err != nil {
		t.Fatal(err)
	}
	a.s.markDataDirty()
	dataStep(a)
	dataStep(b)
	seen := readManifest(t, dir).Generation
	for rel, data := range old {
		if err := os.WriteFile(filepath.Join(dir, dataDirName, rel), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if replayed := readManifest(t, dir).Generation; replayed >= seen {
		t.Fatalf("replayed generation %d, seen %d", replayed, seen)
	}
	dataStep(b)
	if st := dataStatus(b); st.Unverified != dataUnverifiedNote(model.SyncUnverifiedRollback) {
		t.Fatalf("B's status: %+v", st)
	}
	mustApply(t, b, mustPlan(t, b), nil) // the user takes the older version
	if spec, _ := sb.AggregateSpec(dataAggID); len(spec.Sources) != 1 {
		t.Fatalf("B's spec: %+v", spec)
	}
	if g := readManifest(t, dir).Generation; g != seen+1 {
		t.Fatalf("generation written %d, want %d", g, seen+1)
	}
	if g := b.s.readDataState().Generation; g != seen+1 {
		t.Fatalf("B's recorded generation %d, want %d", g, seen+1)
	}
	dataStep(a)
	if st := dataStatus(a); st.Unverified != "" {
		t.Fatalf("A takes B's write for a rollback: %+v", st)
	}
	if spec, _ := sa.AggregateSpec(dataAggID); len(spec.Sources) != 1 {
		t.Fatalf("A did not take B's confirmed version automatically: %+v", spec)
	}
}

// Decision 15 for a passphrase change: the resealed manifest is past the
// generation this machine synced, even when the folder's is older.
func TestDataBundleManifestMACResealGeneration(t *testing.T) {
	t.Parallel()
	a, _, _, _, dir := migrated(t)
	st := a.s.readDataState()
	st.Generation = 7 // this machine synced a later generation than the folder's
	data, _ := json.Marshal(st)
	if err := os.WriteFile(a.s.dataStatePath(), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := a.s.SetSyncPassphrase(sealPass2); err != nil {
		t.Fatal(err)
	}
	m := readManifest(t, dir)
	if m.Generation != 8 || syncfile.VerifyDataManifest(m, dataKeyOf(t, a)) != nil {
		t.Fatalf("resealed manifest: generation %d, %v", m.Generation, syncfile.VerifyDataManifest(m, dataKeyOf(t, a)))
	}
	if g := a.s.readDataState().Generation; g != 8 {
		t.Fatalf("A's recorded generation %d, want 8", g)
	}
}
