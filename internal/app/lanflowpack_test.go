package app

import (
	"bytes"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/syncfile"
)

// .lanflow export and import (specs/data-bundle-sync, acceptance 5).

const packPass = "pack-export-passphrase-9"

// packDevice is a device on a real profile store, its fields sealed at
// rest when vault, without sync.
func packDevice(t *testing.T, vault bool) (*harness, *profile.Store) {
	t.Helper()
	h := newHarness(t, nil)
	var v *profile.Vault
	if vault {
		key := make([]byte, 32)
		_, _ = rand.Read(key)
		var err error
		if v, err = profile.NewVault(key); err != nil {
			t.Fatal(err)
		}
	}
	store, err := profile.OpenWithVault(t.TempDir(), v)
	if err != nil {
		t.Fatal(err)
	}
	h.s.d.store = store
	h.s.refreshStore(TopicSubs)
	return h, store
}

func TestLanflowPackSealedRoundTrip(t *testing.T) {
	t.Parallel()
	a, sa := packDevice(t, true)
	dataFixture(t, sa)
	path := filepath.Join(t.TempDir(), "export.lanflow")
	if err := a.s.ExportLanflowPack(path, packPass, false); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !syncfile.IsBackupEnvelope(raw) || bytes.Contains(raw, []byte("AGG-SECRET")) || bytes.Contains(raw, []byte("本地订阅甲")) {
		t.Fatal("the sealed pack shows its contents")
	}

	b, sb := packDevice(t, false)
	if _, err := b.s.ImportLanflowPackPlan(path, ""); !errors.Is(err, syncfile.ErrBackupPassphraseRequired) {
		t.Fatalf("no passphrase: %v", err)
	}
	if _, err := b.s.ImportLanflowPackPlan(path, "wrong passphrase 1"); !errors.Is(err, syncfile.ErrBackupWrongPassphrase) {
		t.Fatalf("wrong passphrase: %v", err)
	}
	p, err := b.s.ImportLanflowPackPlan(path, packPass)
	if err != nil {
		t.Fatal(err)
	}
	if p.Target != model.DataTargetPack || len(p.Items) != 3 {
		t.Fatalf("plan = %+v", p)
	}
	for _, it := range p.Items {
		if it.State != "remoteOnly" {
			t.Fatalf("item %s is %s", it.Key, it.State)
		}
	}
	if _, ok := sb.Get(dataLocalID); ok {
		t.Fatal("the plan wrote the store")
	}
	res, err := b.s.ImportLanflowPackApply(p.ID, nil)
	if err != nil || res.Applied != 3 {
		t.Fatalf("apply = %+v, %v", res, err)
	}
	if c, _ := sb.Content(dataLocalID); string(c) != "proxies: [local-a]\n" {
		t.Fatalf("content = %q", c)
	}
	if spec, ok := sb.AggregateSpec(dataAggID); !ok || len(spec.Sources) != 1 || spec.Sources[0].URL != dataAggLink {
		t.Fatalf("aggregate spec = %+v", spec)
	}

	// Importing again: everything the same; a changed item is a conflict,
	// and keepBoth stores the pack's copy beside this machine's.
	if err := sb.SetContent(dataLocalID, []byte("proxies: [changed]\n")); err != nil {
		t.Fatal(err)
	}
	p, err = b.s.ImportLanflowPackPlan(path, packPass)
	if err != nil {
		t.Fatal(err)
	}
	st := planStates(p)
	if st["local/"+dataLocalID] != "conflict" || st["aggregate/"+dataAggID] != "same" {
		t.Fatalf("second import: %v", st)
	}
	if _, err := b.s.ImportLanflowPackApply(p.ID, map[string]string{"local/" + dataLocalID: "keepBoth"}); err != nil {
		t.Fatal(err)
	}
	if c, _ := sb.Content(dataLocalID); string(c) != "proxies: [changed]\n" {
		t.Fatalf("keepBoth replaced this machine's item: %q", c)
	}
	found := false
	for _, s := range sb.List() {
		if s.ID != dataLocalID && strings.Contains(s.Name, "副本") {
			c, _ := sb.Content(s.ID)
			found = string(c) == "proxies: [local-a]\n"
		}
	}
	if !found {
		t.Fatalf("no copy: %+v", sb.List())
	}
}

func TestLanflowPackPlaintextImports(t *testing.T) {
	t.Parallel()
	a, sa := packDevice(t, true)
	dataFixture(t, sa)
	_, err := sa.Put(model.Subscription{Name: "链接订阅", Source: urlSubscriptionK, URL: "https://link.example/sub?token=LINK1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sa.SetCustomRules([]model.CustomRule{{Type: "DOMAIN-SUFFIX", Payload: "pack.example", Target: "DIRECT"}}); err != nil {
		t.Fatal(err)
	}
	a.s.refreshStore(TopicSubs)
	path := filepath.Join(t.TempDir(), "plain.lanflow")
	if err := a.s.ExportLanflowPack(path, "", true); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if syncfile.IsBackupEnvelope(raw) {
		t.Fatal("a plaintext export was sealed")
	}
	yaml, items, err := syncfile.UnpackLanflow(raw)
	if err != nil {
		t.Fatal(err)
	}
	all := append([]byte(nil), yaml...)
	for _, it := range items {
		all = append(all, it.Plain...)
	}
	// (lanflow.yaml's header comment names the enc:v1: form; no value has it)
	if regexp.MustCompile(`enc:v1:[A-Za-z0-9+/=]`).Match(all) {
		t.Fatalf("plaintext export holds sealed values:\n%s", all)
	}
	if !bytes.Contains(all, []byte("AGG-SECRET")) || !bytes.Contains(yaml, []byte("LINK1")) {
		t.Fatal("plaintext export with secrets lacks them")
	}

	b, sb := packDevice(t, false)
	p, err := b.s.ImportLanflowPackPlan(path, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.s.ImportLanflowPackApply(p.ID, nil); err != nil {
		t.Fatal(err)
	}
	if _, ok := sb.Get(dataLocalID); !ok {
		t.Fatal("local subscription not imported")
	}
	// lanflow.yaml went through ImportSettings' merge: its rule is here (the
	// link subscription is downloaded there, which this harness cannot do).
	ruled := false
	for _, r := range sb.CustomRules() {
		ruled = ruled || r.Payload == "pack.example"
	}
	if !ruled {
		t.Fatalf("lanflow.yaml's custom rule not imported: %+v", sb.CustomRules())
	}
	// A plan is used once.
	if _, err := b.s.ImportLanflowPackApply(p.ID, nil); !errors.Is(err, ErrDataPlanStale) {
		t.Fatalf("second apply: %v", err)
	}
}

func TestLanflowPackRefusesDamagedFile(t *testing.T) {
	t.Parallel()
	b, _ := packDevice(t, false)
	path := filepath.Join(t.TempDir(), "bad.lanflow")
	if err := os.WriteFile(path, []byte("not a pack"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := b.s.ImportLanflowPackPlan(path, ""); !errors.Is(err, syncfile.ErrLanflowPackInvalid) {
		t.Fatalf("damaged file: %v", err)
	}
}
