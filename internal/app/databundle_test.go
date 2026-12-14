package app

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/syncfile"
)

// Two devices with their own data directories share one sync folder
// (specs/data-bundle-sync, acceptance 4).

const (
	dataLocalID = "a1a1a1a1"
	dataAggID   = "b2b2b2b2"
	dataTplID   = "c3c3c3c3"
	dataAggLink = "https://agg.example/sub?token=AGG-SECRET"
)

// dataDevice is a device on a real profile store with sync in dir: the
// first sets the sync passphrase, the others take the file and unlock.
func dataDevice(t *testing.T, dir string, first bool) (*harness, *profile.Store) {
	t.Helper()
	h, _, _ := syncHarness(t)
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
	return h, store
}

func dataSpec() model.AggregateSpec {
	return model.AggregateSpec{Sources: []model.AggregateSource{{ID: "s1", Kind: model.AggSourceURL, URL: dataAggLink}}}
}

// dataFixture gives st a local file subscription, an aggregate
// subscription and a template.
func dataFixture(t *testing.T, st *profile.Store) {
	t.Helper()
	if _, err := st.Put(model.Subscription{ID: dataLocalID, Name: "本地订阅甲", Source: "file", FilePath: "/tmp/a.yaml"}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetContent(dataLocalID, []byte("proxies: [local-a]\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Put(model.Subscription{ID: dataAggID, Name: "聚合订阅乙", Source: model.SourceAggregate}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetAggregateSpec(dataAggID, dataSpec()); err != nil {
		t.Fatal(err)
	}
	if err := st.SetAggregateTemplates([]model.AggregateTemplate{{ID: dataTplID, Name: "模板丙", Spec: model.AggregateSpec{}}}); err != nil {
		t.Fatal(err)
	}
}

func planStates(p model.DataPlan) map[string]string {
	m := map[string]string{}
	for _, it := range p.Items {
		m[it.Key] = it.State
	}
	return m
}

func manifestBytes(t *testing.T, dir string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, dataDirName, dataManifestName))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func mustPlan(t *testing.T, h *harness) model.DataPlan {
	t.Helper()
	p, err := h.s.DataBundlePlan(false)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	return p
}

func mustApply(t *testing.T, h *harness, p model.DataPlan, choices map[string]string) model.DataApplyResult {
	t.Helper()
	res, err := h.s.DataBundleApply(p.ID, choices)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	return res
}

// migrated is device A with the fixture migrated into dir, and device B
// with sync on in the same folder.
func migrated(t *testing.T) (a *harness, sa *profile.Store, b *harness, sb *profile.Store, dir string) {
	t.Helper()
	dir = t.TempDir()
	a, sa = dataDevice(t, dir, true)
	dataFixture(t, sa)
	p := mustPlan(t, a)
	mustApply(t, a, p, nil)
	b, sb = dataDevice(t, dir, false)
	return a, sa, b, sb, dir
}

func TestDataBundleMigrateThenDownload(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, sa := dataDevice(t, dir, true)
	dataFixture(t, sa)
	yamlBefore := syncBytes(t, dir)

	p := mustPlan(t, a)
	if p.Target != model.DataTargetFolder || p.ID == "" {
		t.Fatalf("plan = %+v", p)
	}
	if _, err := os.Stat(filepath.Join(dir, dataDirName)); !os.IsNotExist(err) {
		t.Fatalf("the plan wrote data/: %v", err)
	}
	want := map[string]string{"local/" + dataLocalID: "localOnly", "aggregate/" + dataAggID: "localOnly", "template/" + dataTplID: "localOnly"}
	if got := planStates(p); len(got) != 3 || got["local/"+dataLocalID] != want["local/"+dataLocalID] || got["aggregate/"+dataAggID] != "localOnly" || got["template/"+dataTplID] != "localOnly" {
		t.Fatalf("A's plan = %v", got)
	}
	res := mustApply(t, a, p, nil)
	if res.Applied != 3 || len(res.Errors) != 0 {
		t.Fatalf("A's apply = %+v", res)
	}

	// The folder: a manifest without names, links or contents, and one
	// sealed file per item.
	mb := manifestBytes(t, dir)
	for _, leak := range []string{"本地订阅甲", "聚合订阅乙", "模板丙", "AGG-SECRET", "local-a"} {
		if bytes.Contains(mb, []byte(leak)) {
			t.Fatalf("manifest holds %q:\n%s", leak, mb)
		}
	}
	m, err := syncfile.DecodeDataManifest(mb)
	if err != nil || m.Generation != 1 || len(m.Items) != 3 {
		t.Fatalf("manifest = %+v, %v", m, err)
	}
	for _, e := range m.Items {
		f, err := os.ReadFile(filepath.Join(dir, dataDirName, dataItemsDir, dataItemFile(e.Kind, e.ID)))
		if err != nil || bytes.Contains(f, []byte("AGG-SECRET")) || !bytes.HasPrefix(f, []byte("LFD1")) {
			t.Fatalf("item file %s/%s: %v", e.Kind, e.ID, err)
		}
	}
	// What an older version reads is untouched.
	if got := syncBytes(t, dir); got != yamlBefore {
		t.Fatalf("lanflow.yaml changed:\n%s", got)
	}
	if again := mustPlan(t, a); len(again.Items) != 3 || planStates(again)["local/"+dataLocalID] != "same" {
		t.Fatalf("A after migrating: %v", planStates(again))
	}

	// B: everything to download.
	b, sb := dataDevice(t, dir, false)
	yamlB := syncBytes(t, dir)
	pb := mustPlan(t, b)
	for k, st := range planStates(pb) {
		if st != "remoteOnly" {
			t.Fatalf("B's plan: %s is %s", k, st)
		}
	}
	for _, it := range pb.Items {
		if it.Name == it.ID || it.Name == "" {
			t.Fatalf("B's plan item without its name: %+v", it)
		}
	}
	if res := mustApply(t, b, pb, nil); res.Applied != 3 || len(res.Errors) != 0 {
		t.Fatalf("B's apply = %+v", res)
	}
	sub, ok := sb.Get(dataLocalID)
	if !ok || sub.Source != "file" || sub.Name != "本地订阅甲" {
		t.Fatalf("B's local subscription = %+v, %v", sub, ok)
	}
	if c, _ := sb.Content(dataLocalID); string(c) != "proxies: [local-a]\n" {
		t.Fatalf("B's content = %q", c)
	}
	agg, ok := sb.Get(dataAggID)
	spec, okSpec := sb.AggregateSpec(dataAggID)
	if !ok || agg.Source != model.SourceAggregate || !okSpec || len(spec.Sources) != 1 || spec.Sources[0].URL != dataAggLink {
		t.Fatalf("B's aggregate = %+v %+v", agg, spec)
	}
	if tpls, _ := sb.AggregateTemplates(); len(tpls) != 1 || tpls[0].Name != "模板丙" {
		t.Fatalf("B's templates = %+v", tpls)
	}
	for k, st := range planStates(mustPlan(t, b)) {
		if st != "same" {
			t.Fatalf("B after the download: %s is %s", k, st)
		}
	}
	if got := syncBytes(t, dir); got != yamlB {
		t.Fatalf("lanflow.yaml changed by B's apply:\n%s", got)
	}
	// Nothing but the data bundle: lanflow.yaml still loads as before.
	step(b)
	if st := b.s.ConfigSyncStatus(); st.State == model.SyncStateError {
		t.Fatalf("sync status = %+v", st)
	}
}

func TestDataBundleConflictDefaultsToSkip(t *testing.T) {
	t.Parallel()
	a, sa, b, sb, dir := migrated(t)
	mustApply(t, b, mustPlan(t, b), nil)

	if err := sa.SetContent(dataLocalID, []byte("proxies: [from-a]\n")); err != nil {
		t.Fatal(err)
	}
	if err := sb.SetContent(dataLocalID, []byte("proxies: [from-b]\n")); err != nil {
		t.Fatal(err)
	}
	pa := mustPlan(t, a)
	if st := planStates(pa)["local/"+dataLocalID]; st != "localChanged" {
		t.Fatalf("A: %s", st)
	}
	mustApply(t, a, pa, nil)

	pb := mustPlan(t, b)
	key := "local/" + dataLocalID
	var item model.DataPlanItem
	for _, it := range pb.Items {
		if it.Key == key {
			item = it
		}
	}
	if item.State != "conflict" || item.Default != "skip" {
		t.Fatalf("B's item = %+v", item)
	}
	before := manifestBytes(t, dir)
	res := mustApply(t, b, pb, nil)
	if res.Applied != 0 || res.Skipped != 1 {
		t.Fatalf("default apply = %+v", res)
	}
	if !bytes.Equal(before, manifestBytes(t, dir)) {
		t.Fatal("a skipped conflict rewrote the manifest")
	}
	if c, _ := sb.Content(dataLocalID); string(c) != "proxies: [from-b]\n" {
		t.Fatalf("a skipped conflict changed B: %q", c)
	}

	// keepBoth: A's copy comes here as a copy, B's goes up.
	pb = mustPlan(t, b)
	mustApply(t, b, pb, map[string]string{key: "keepBoth"})
	var copyID string
	for _, s := range sb.List() {
		if s.ID != dataLocalID && strings.Contains(s.Name, "本地订阅甲") && strings.Contains(s.Name, "副本") {
			copyID = s.ID
		}
	}
	if copyID == "" {
		t.Fatalf("no copy: %+v", sb.List())
	}
	if c, _ := sb.Content(copyID); string(c) != "proxies: [from-a]\n" {
		t.Fatalf("copy content = %q", c)
	}
	st := planStates(mustPlan(t, b))
	if st[key] != "same" || st["local/"+copyID] != "localOnly" {
		t.Fatalf("B after keepBoth: %v", st)
	}
	if st := planStates(mustPlan(t, a)); st[key] != "remoteChanged" {
		t.Fatalf("A after B's keepBoth: %v", st)
	}
}

func TestDataBundlePlanStale(t *testing.T) {
	t.Parallel()
	a, sa, b, sb, _ := migrated(t)
	pb := mustPlan(t, b)
	// A changes the folder after B's plan.
	if err := sa.SetContent(dataLocalID, []byte("proxies: [changed]\n")); err != nil {
		t.Fatal(err)
	}
	mustApply(t, a, mustPlan(t, a), nil)
	if _, err := b.s.DataBundleApply(pb.ID, nil); !errors.Is(err, ErrDataPlanStale) {
		t.Fatalf("apply after a remote change: %v", err)
	}
	if _, ok := sb.Get(dataLocalID); ok {
		t.Fatal("a stale plan wrote B's items")
	}
	// A plan is used once; an unknown one is stale too.
	if _, err := b.s.DataBundleApply(pb.ID, nil); !errors.Is(err, ErrDataPlanStale) {
		t.Fatalf("second apply: %v", err)
	}
	// A choice the item does not allow is refused before anything is written.
	pb = mustPlan(t, b)
	if _, err := b.s.DataBundleApply(pb.ID, map[string]string{"local/" + dataLocalID: "keepLocal"}); err == nil {
		t.Fatal("keepLocal accepted for an item B does not have")
	}
	if _, ok := sb.Get(dataLocalID); ok {
		t.Fatal("a refused choice wrote B's items")
	}
}

func TestDataBundleNeedsPassphrase(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, sa := dataDevice(t, dir, true)
	dataFixture(t, sa)
	mustApply(t, a, mustPlan(t, a), nil)

	// B takes the file but does not unlock.
	h, _, _ := syncHarness(t)
	store, err := profile.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h.s.d.store = store
	h.s.refreshStore(TopicSubs)
	if err := h.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseFile); err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.DataBundlePlan(false); !errors.Is(err, ErrDataNeedsPassphrase) {
		t.Fatalf("locked device: %v", err)
	}

	// Sync without a passphrase at all.
	c, _, _ := syncHarness(t)
	store2, err := profile.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c.s.d.store = store2
	if err := c.s.SetConfigSync(model.SyncFolder, t.TempDir(), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := c.s.DataBundlePlan(false); !errors.Is(err, ErrDataNeedsPassphrase) {
		t.Fatalf("no passphrase: %v", err)
	}
}

func TestDataBundleApplyFailureRollsBack(t *testing.T) {
	t.Parallel()
	_, _, b, sb, dir := migrated(t)
	before := manifestBytes(t, dir)
	pb := mustPlan(t, b)
	// The items apply in plan order (aggregate, local, template): fail at
	// the template, after two changes.
	b.s.dbs.failLocal = func(kind, id string) error {
		if kind == string(syncfile.DataTemplate) {
			return errors.New("disk full")
		}
		return nil
	}
	res, err := b.s.DataBundleApply(pb.ID, nil)
	if err == nil {
		t.Fatal("apply did not fail")
	}
	if _, ok := sb.Get(dataLocalID); ok {
		t.Fatal("local subscription left after the rollback")
	}
	if _, ok := sb.Get(dataAggID); ok {
		t.Fatal("aggregate subscription left after the rollback")
	}
	if tpls, _ := sb.AggregateTemplates(); len(tpls) != 0 {
		t.Fatalf("templates after the rollback: %+v", tpls)
	}
	if res.BackupDir == "" {
		t.Fatal("no backup folder")
	}
	if fi, err := os.Stat(res.BackupDir); err != nil || !fi.IsDir() {
		t.Fatalf("backup folder: %v", err)
	}
	if !bytes.Equal(before, manifestBytes(t, dir)) {
		t.Fatal("a failed apply rewrote the manifest")
	}
	if _, err := os.Stat(filepath.Join(b.s.opt.DataDir, dataStateFile)); !os.IsNotExist(err) {
		t.Fatalf("a failed apply wrote the base: %v", err)
	}

	// Without the failure the same plan applies.
	b.s.dbs.failLocal = nil
	mustApply(t, b, mustPlan(t, b), nil)
	if _, ok := sb.Get(dataLocalID); !ok {
		t.Fatal("not applied after the failure went away")
	}
}

func TestDataBundleDeleteSyncs(t *testing.T) {
	t.Parallel()
	a, sa, b, sb, dir := migrated(t)
	mustApply(t, b, mustPlan(t, b), nil)
	if err := sa.Delete(dataLocalID); err != nil {
		t.Fatal(err)
	}
	pa := mustPlan(t, a)
	if st := planStates(pa)["local/"+dataLocalID]; st != "localDeleted" {
		t.Fatalf("A: %s", st)
	}
	mustApply(t, a, pa, nil)
	m, err := syncfile.DecodeDataManifest(manifestBytes(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	tomb := false
	for _, e := range m.Items {
		tomb = tomb || (e.Kind == syncfile.DataLocal && e.ID == dataLocalID && e.Deleted)
	}
	if !tomb {
		t.Fatalf("no tombstone: %+v", m.Items)
	}
	pb := mustPlan(t, b)
	if st := planStates(pb)["local/"+dataLocalID]; st != "remoteDeleted" {
		t.Fatalf("B: %s", st)
	}
	res := mustApply(t, b, pb, nil)
	if _, ok := sb.Get(dataLocalID); ok {
		t.Fatal("B kept the deleted subscription")
	}
	if res.BackupDir == "" {
		t.Fatal("no backup of the deleted item")
	}
	if _, err := os.Stat(filepath.Join(res.BackupDir, "local", "local-"+dataLocalID+".json")); err != nil {
		t.Fatalf("backup of the deleted item: %v", err)
	}
}
