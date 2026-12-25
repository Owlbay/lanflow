package profile

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"time"

	"lanflow/internal/model"
)

func bundleFixture(t *testing.T, s *Store) {
	t.Helper()
	loc, err := s.Put(model.Subscription{
		ID: "a1", Name: "本地", Source: "file", FilePath: "/tmp/x.yaml",
		Upload: 5, Total: 9, UpdatedAt: time.Now(), ETag: "e",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetContent(loc.ID, []byte("proxies: []\n")); err != nil {
		t.Fatal(err)
	}
	if err := s.SetOverride(loc.ID, "", "mode: rule\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Put(model.Subscription{ID: "b2", Name: "聚合", Source: model.SourceAggregate}); err != nil {
		t.Fatal(err)
	}
	spec := model.AggregateSpec{Sources: []model.AggregateSource{{ID: "s1", Kind: model.AggSourceURL, URL: "https://x/sub?token=secret"}}}
	if err := s.SetAggregateSpec("b2", spec); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Put(model.Subscription{ID: "c3", Name: "链接", Source: "url", URL: "https://y/sub?token=zzz"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetContent("c3", []byte("proxies: [a]\n")); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAggregateTemplates([]model.AggregateTemplate{{ID: "t1", Name: "模板", Spec: spec, Created: time.Unix(100, 0).UTC()}}); err != nil {
		t.Fatal(err)
	}
}

func bundleKinds(items []BundleItem) map[string]BundleItem {
	m := map[string]BundleItem{}
	for _, it := range items {
		m[it.Kind+"/"+it.ID] = it
	}
	return m
}

func testBundleRoundTrip(t *testing.T, vault bool) {
	open := func() *Store {
		dir := t.TempDir()
		var v *Vault
		if vault {
			v = testVault(t)
		}
		s, err := OpenWithVault(dir, v)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	a, b := open(), open()
	bundleFixture(t, a)

	items, err := a.BundleItems(false)
	if err != nil {
		t.Fatal(err)
	}
	m := bundleKinds(items)
	if len(items) != 3 || m["local/a1"].ID == "" || m["aggregate/b2"].ID == "" || m["template/t1"].ID == "" {
		t.Fatalf("items = %v", m)
	}
	for _, it := range items {
		if bytes.Contains(it.Plain, []byte(SealedPrefix)) {
			t.Fatalf("%s holds sealed text: %s", it.Kind, it.Plain)
		}
	}
	if !strings.Contains(string(m["aggregate/b2"].Plain), "token=secret") {
		t.Fatalf("aggregate plain lacks source URL: %s", m["aggregate/b2"].Plain)
	}
	if p := string(m["local/a1"].Plain); strings.Contains(p, "/tmp/x.yaml") || strings.Contains(p, `"ETag":"e"`) {
		t.Fatalf("runtime fields remain: %s", p)
	}
	withContent, err := a.BundleItems(true)
	if err != nil {
		t.Fatal(err)
	}
	if c := bundleKinds(withContent)["content/c3"]; string(c.Plain) != "proxies: [a]\n" {
		t.Fatalf("content item = %q", c.Plain)
	}

	for _, it := range withContent {
		if it.Kind == BundleContent {
			if err := b.Put0(t, "c3"); err != nil {
				t.Fatal(err)
			}
		}
		if err := b.ApplyBundleItem(it, ""); err != nil {
			t.Fatalf("apply %s/%s: %v", it.Kind, it.ID, err)
		}
	}
	again, err := b.BundleItems(true)
	if err != nil {
		t.Fatal(err)
	}
	got := bundleKinds(again)
	for k, it := range bundleKinds(withContent) {
		if !bytes.Equal(got[k].Plain, it.Plain) {
			t.Fatalf("%s differs after round trip:\n%s\n%s", k, it.Plain, got[k].Plain)
		}
	}
	if sub, _ := b.Get("a1"); sub.FilePath != "" || sub.Source != "file" {
		t.Fatalf("applied local = %+v", sub)
	}
	if spec, ok := b.AggregateSpec("b2"); !ok || spec.Sources[0].URL != "https://x/sub?token=secret" {
		t.Fatalf("spec = %+v %v", spec, ok)
	}
	if b.Override("a1") != "mode: rule\n" {
		t.Fatalf("legacy override = %q", b.Override("a1"))
	}
}

// Put0 registers a link subscription so its content item has a home.
func (s *Store) Put0(t *testing.T, id string) error {
	_, err := s.Put(model.Subscription{ID: id, Name: "链接", Source: "url", URL: "https://y/sub"})
	return err
}

func TestBundleRoundTrip(t *testing.T)      { testBundleRoundTrip(t, false) }
func TestBundleRoundTripVault(t *testing.T) { testBundleRoundTrip(t, true) }

func TestBundleVaultDiskSealed(t *testing.T) {
	s, err := OpenWithVault(t.TempDir(), testVault(t))
	if err != nil {
		t.Fatal(err)
	}
	bundleFixture(t, s)
	items, _ := s.BundleItems(false)
	b, _ := OpenWithVault(t.TempDir(), testVault(t))
	for _, it := range items {
		if err := b.ApplyBundleItem(it, ""); err != nil {
			t.Fatal(err)
		}
	}
	// On disk the target's aggregate source is sealed again (written like any other).
	raw, _ := readFileT(b.Dir() + "/profiles/b2.aggregate.json")
	if strings.Contains(raw, "token=secret") {
		t.Fatalf("aggregate spec stored in plain: %s", raw)
	}
}

func TestBundleApplyAsCopy(t *testing.T) {
	s, err := OpenWithVault(t.TempDir(), testVault(t))
	if err != nil {
		t.Fatal(err)
	}
	bundleFixture(t, s)
	items, _ := s.BundleItems(false)
	for _, it := range items {
		if err := s.ApplyBundleItem(it, "ff"+it.ID); err != nil {
			t.Fatalf("copy %s: %v", it.Kind, err)
		}
	}
	for _, id := range []string{"a1", "b2", "ffa1", "ffb2"} {
		if _, ok := s.Get(id); !ok {
			t.Fatalf("missing %s", id)
		}
	}
	if sub, _ := s.Get("ffa1"); sub.Name != "本地（副本）" {
		t.Fatalf("copy name = %q", sub.Name)
	}
	if sub, _ := s.Get("a1"); sub.Name != "本地" {
		t.Fatalf("original renamed: %q", sub.Name)
	}
	if c, _ := s.Content("ffa1"); string(c) != "proxies: []\n" {
		t.Fatalf("copy content = %q", c)
	}
	if s.Override("ffa1") != "mode: rule\n" {
		t.Fatalf("copy override = %q", s.Override("ffa1"))
	}
	if sub, _ := s.Get("ffa1"); hasID(sub.Overrides, "a1") {
		t.Fatalf("copy selects the original's override: %v", sub.Overrides)
	}
	if _, ok := s.AggregateSpec("ffb2"); !ok {
		t.Fatal("copy spec missing")
	}
	tpls, _ := s.AggregateTemplates()
	if len(tpls) != 2 || tpls[1].ID != "fft1" || tpls[1].Name != "模板（副本）" {
		t.Fatalf("templates = %+v", tpls)
	}
}

func TestBundleDeleteAndInvalid(t *testing.T) {
	s, _ := Open(t.TempDir())
	bundleFixture(t, s)
	for _, k := range [][2]string{{"local", "a1"}, {"aggregate", "b2"}, {"template", "t1"}, {"content", "c3"}, {"local", "zz"}} {
		if err := s.DeleteBundleItem(k[0], k[1]); err != nil {
			t.Fatalf("delete %v: %v", k, err)
		}
	}
	if _, ok := s.Get("a1"); ok {
		t.Fatal("a1 remains")
	}
	if _, err := s.Content("c3"); err == nil {
		t.Fatal("content remains")
	}
	if _, ok := s.Get("c3"); !ok {
		t.Fatal("content delete removed the subscription")
	}
	if tpls, _ := s.AggregateTemplates(); len(tpls) != 0 {
		t.Fatalf("templates = %v", tpls)
	}
	if err := s.ApplyBundleItem(BundleItem{Kind: "x", ID: "a"}, ""); err == nil {
		t.Fatal("unknown kind accepted")
	}
	if err := s.ApplyBundleItem(BundleItem{Kind: "local", ID: "../x", Plain: []byte("{}")}, ""); err == nil {
		t.Fatal("bad ID accepted")
	}
	if err := s.ApplyBundleItem(BundleItem{Kind: "local", ID: "ab", Plain: []byte("nope")}, ""); err == nil {
		t.Fatal("bad plain accepted")
	}
}

func readFileT(p string) (string, error) {
	b, err := os.ReadFile(p)
	return string(b), err
}

func TestBundleScriptOverrideKeepsType(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	bundleFixture(t, s)
	const script = "function main(config) { return config }\n"
	if err := s.SetOverride("a1", model.OverrideJS, script); err != nil {
		t.Fatal(err)
	}
	items, err := s.BundleItems(false)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.Kind == BundleLocal && it.ID == "a1" {
			if err := s.ApplyBundleItem(it, "ffa1"); err != nil {
				t.Fatal(err)
			}
		}
	}
	o, ok := s.s.getOverride("ffa1")
	if !ok || o.Text != script || o.Type != model.OverrideJS {
		t.Fatalf("copy override = %+v, %v; want the script with type %q", o, ok, model.OverrideJS)
	}
}

// SetSubscriptionUpdatedAt only moves UpdatedAt forward
// (specs/sync-use-saved-content §3), and survives a reopen.
func TestBundleSetSubscriptionUpdatedAt(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	if _, err := s.Put(model.Subscription{ID: "c3", Name: "链接", Source: "url", URL: "https://y/sub", UpdatedAt: t0}); err != nil {
		t.Fatal(err)
	}
	at := func() time.Time { sub, _ := s.Get("c3"); return sub.UpdatedAt }

	for _, older := range []time.Time{t0.Add(-time.Hour), t0, {}} {
		if err := s.SetSubscriptionUpdatedAt("c3", older); err != nil {
			t.Fatal(err)
		}
		if !at().Equal(t0) {
			t.Fatalf("set to %v: UpdatedAt moved to %v", older, at())
		}
	}
	later := t0.Add(6 * time.Hour)
	if err := s.SetSubscriptionUpdatedAt("c3", later); err != nil {
		t.Fatal(err)
	}
	if !at().Equal(later) {
		t.Fatalf("UpdatedAt = %v, want %v", at(), later)
	}
	if err := s.SetSubscriptionUpdatedAt("nope", later); err == nil {
		t.Fatal("an unknown subscription is not an error")
	}
	re, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if sub, _ := re.Get("c3"); !sub.UpdatedAt.Equal(later) {
		t.Fatalf("after reopening: %v", sub.UpdatedAt)
	}
}

// That an aggregate was updated without some of its sources is kept with the
// text that says so, on this machine alone: a bundle neither carries it nor
// changes it, and its items read as before the field existed.
func TestBundleSourceProblems(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	bundleFixture(t, s)
	sub, _ := s.Get("b2")
	sub.LastError, sub.SourceProblems = "有 1 个来源失败", true
	if _, err := s.Put(sub); err != nil {
		t.Fatal(err)
	}
	items, err := s.BundleItems(false)
	if err != nil {
		t.Fatal(err)
	}
	it := bundleKinds(items)["aggregate/b2"]
	if p := string(it.Plain); strings.Contains(p, "SourceProblems") || strings.Contains(p, sub.LastError) {
		t.Fatalf("runtime fields remain: %s", p)
	}
	if err := s.ApplyBundleItem(it, ""); err != nil {
		t.Fatal(err)
	}
	re, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := re.Get("b2"); got.LastError != sub.LastError || !got.SourceProblems {
		t.Fatalf("after applying and reopening: %+v", got)
	}
}
