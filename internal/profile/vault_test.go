package profile

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"lanflow/internal/model"
)

func testVault(t *testing.T) *Vault {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	v, err := NewVault(key)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestVaultSealOpenBasics(t *testing.T) {
	if _, err := NewVault(make([]byte, 16)); !errors.Is(err, ErrInvalidVaultKey) {
		t.Fatalf("short key err = %v, want ErrInvalidVaultKey", err)
	}
	if _, err := NewVault(make([]byte, 33)); !errors.Is(err, ErrInvalidVaultKey) {
		t.Fatalf("long key err = %v, want ErrInvalidVaultKey", err)
	}

	v := testVault(t)
	other := testVault(t)
	const aad = "local-store/v1/profiles/abc/url"
	const secret = "https://sub.example.com/api/v1/client/subscribe?token=super-secret-token"

	// Empty stays empty.
	if got, err := v.SealString(aad, ""); err != nil || got != (Stored{}) {
		t.Fatalf("SealString empty = (%q, %v)", got.text, err)
	}
	if got, err := v.OpenString(aad, Stored{}); err != nil || got != "" {
		t.Fatalf("OpenString empty = (%q, %v)", got, err)
	}

	// Plaintext passes through OpenString for legacy migration.
	if got, err := v.OpenString(aad, Stored{secret}); err != nil || got != secret {
		t.Fatalf("OpenString legacy plaintext = (%q, %v)", got, err)
	}

	// Seal & open roundtrip.
	sealed, err := v.SealString(aad, secret)
	if err != nil {
		t.Fatal(err)
	}
	if !sealed.Sealed() {
		t.Fatalf("sealed lacks prefix: %q", sealed.text)
	}
	if strings.Contains(sealed.text, secret) {
		t.Fatalf("sealed contains plaintext: %q", sealed.text)
	}

	// Idempotent if already sealed.
	again, err := v.SealString(aad, sealed.text)
	if err != nil || again != sealed {
		t.Fatalf("idempotent SealString = (%q, %v), want %q", again.text, err, sealed.text)
	}

	opened, err := v.OpenString(aad, sealed)
	if err != nil || opened != secret {
		t.Fatalf("OpenString = (%q, %v), want %q", opened, err, secret)
	}

	// Wrong key fails authentication.
	if _, err := other.OpenString(aad, sealed); !errors.Is(err, ErrVaultDecrypt) {
		t.Fatalf("wrong key err = %v, want ErrVaultDecrypt", err)
	}

	// Wrong AAD (field transplant) fails authentication.
	if _, err := v.OpenString("local-store/v1/profiles/other/url", sealed); !errors.Is(err, ErrVaultDecrypt) {
		t.Fatalf("wrong AAD err = %v, want ErrVaultDecrypt", err)
	}

	// Tampered ciphertext fails authentication.
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(sealed.text, SealedPrefix))
	if err != nil {
		t.Fatal(err)
	}
	raw[len(raw)-1] ^= 0x01
	tampered := Stored{SealedPrefix + base64.StdEncoding.EncodeToString(raw)}
	if _, err := v.OpenString(aad, tampered); !errors.Is(err, ErrVaultDecrypt) {
		t.Fatalf("tampered ciphertext err = %v, want ErrVaultDecrypt", err)
	}

	// Truncated / bad base64 fails cleanly.
	if _, err := v.OpenString(aad, Stored{SealedPrefix + "!!!not-base64!!!"}); !errors.Is(err, ErrVaultDecrypt) {
		t.Fatalf("bad base64 err = %v, want ErrVaultDecrypt", err)
	}
	if _, err := v.OpenString(aad, Stored{SealedPrefix + base64.StdEncoding.EncodeToString([]byte("short"))}); !errors.Is(err, ErrVaultDecrypt) {
		t.Fatalf("short payload err = %v, want ErrVaultDecrypt", err)
	}
}

// A Stored is not a string, however it is written, and does not print what
// it holds: nothing can take the ciphertext for the value itself.
func TestStoredIsNoString(t *testing.T) {
	typ, str := reflect.TypeFor[Stored](), reflect.TypeFor[string]()
	if typ.AssignableTo(str) || typ.ConvertibleTo(str) || typ.ConvertibleTo(reflect.TypeFor[[]byte]()) {
		t.Fatal("Stored converts to a string")
	}
	sealed, err := testVault(t).SealString("aad", "secret")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"%s", "%v", "%+v", "%#v", "%q"} {
		if got := fmt.Sprintf(f, sealed); strings.Contains(got, SealedPrefix) {
			t.Errorf("%s prints the ciphertext: %s", f, got)
		}
	}
	// In the file it is the plain JSON string it always was.
	data, err := json.Marshal(sealed)
	if err != nil || string(data) != `"`+sealed.text+`"` {
		t.Fatalf("JSON = %s, %v", data, err)
	}
	var back Stored
	if err := json.Unmarshal(data, &back); err != nil || back != sealed {
		t.Fatalf("read back = %q, %v", back.text, err)
	}
}

// The files keep the names and values of the model's JSON: what an older
// version wrote is read, and what this one writes an older one reads.
func TestDiskFormatUnchanged(t *testing.T) {
	node := model.ManualNode{
		ID: "n1", Name: "n", Type: model.ProxyTypeSS, Server: "s", Port: 1, Password: "1", UUID: "2", Token: "3",
		AuthStr: "4", SSOptsPassword: "5", ObfsPassword: "6", RealityShortID: "7",
	}
	spec := model.AggregateSpec{Version: model.AggregateSpecVersion, Sources: []model.AggregateSource{
		{ID: "a", Kind: model.AggSourceURL, URL: "u"}, {ID: "b", Kind: model.AggSourceLinks, Links: "l"},
		{ID: "c", Kind: model.AggSourceYAML, YAML: "y"}}}
	entry := indexEntry{ID: "x", Name: "x", Source: "url", URL: "u"}
	s := &store{locked: lockedFields{}, sealed: map[string]Stored{}, sealedBefore: map[string]Stored{}}
	nodes, err := s.sealManualNodes([]model.ManualNode{node, {ID: "n2"}})
	if err != nil {
		t.Fatal(err)
	}
	entries, err := s.sealIndexEntries([]indexEntry{entry, {ID: "y"}})
	if err != nil {
		t.Fatal(err)
	}
	disk, err := sealAggregateSpec(nil, "x", spec)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ got, want any }{
		{nodes, []model.ManualNode{node, {ID: "n2"}}}, {entries, []indexEntry{entry, {ID: "y"}}}, {disk, spec},
	} {
		var maps [2]any
		for i, v := range []any{c.got, c.want} {
			data, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(data, &maps[i]); err != nil {
				t.Fatal(err)
			}
		}
		if !reflect.DeepEqual(maps[0], maps[1]) {
			t.Errorf("%T on the disk:\n%v\nwant\n%v", c.got, maps[0], maps[1])
		}
	}
	back, err := s.openManualNodes(nodes)
	if err != nil || !reflect.DeepEqual(back[0], node) {
		t.Errorf("read back = %+v, %v", back, err)
	}
	if got, err := openAggregateSpec(nil, "x", disk); err != nil || !reflect.DeepEqual(got, spec) {
		t.Errorf("read back = %+v, %v", got, err)
	}
}

func TestStoreVaultEncryptsAtRestAndRoundtrips(t *testing.T) {
	dir := t.TempDir()
	v := testVault(t)

	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetVault(v); err != nil {
		t.Fatal(err)
	}

	// 1. profiles.json
	const subURL = "https://airport.example.com/sub?token=ultra-secret-sub-token"
	sub, err := s.Put(model.Subscription{
		Name:   "Encrypted Sub",
		Source: "url",
		URL:    subURL,
	})
	if err != nil {
		t.Fatal(err)
	}
	if sub.URL != subURL {
		t.Fatalf("Put mutated in-memory URL: got %q", sub.URL)
	}
	rawProfiles, err := os.ReadFile(filepath.Join(dir, indexFile))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawProfiles), subURL) || strings.Contains(string(rawProfiles), "ultra-secret-sub-token") {
		t.Fatalf("profiles.json leaked plaintext URL:\n%s", rawProfiles)
	}
	if !strings.Contains(string(rawProfiles), SealedPrefix) {
		t.Fatalf("profiles.json missing sealed prefix:\n%s", rawProfiles)
	}

	// 2. manual-nodes.json (all 7 secret fields)
	wantNode := model.ManualNode{
		Name:           "Secret Node",
		Type:           model.ProxyTypeVLESS,
		Server:         "node.example.com",
		Port:           443,
		Username:       "public-user",
		Password:       "secret-pass-01",
		UUID:           "11111111-2222-3333-4444-555555555555",
		Token:          "secret-tuic-token-02",
		AuthStr:        "secret-hy1-auth-03",
		SSOptsPassword: "secret-ssopts-pw-04",
		ObfsPassword:   "secret-obfs-pw-05",
		RealityShortID: "deadbeef01234567",
	}
	savedNodes, err := s.SetManualNodes([]model.ManualNode{wantNode})
	if err != nil {
		t.Fatal(err)
	}
	if len(savedNodes) != 1 || savedNodes[0].Password != wantNode.Password || savedNodes[0].RealityShortID != wantNode.RealityShortID {
		t.Fatalf("SetManualNodes mutated in-memory node: %+v", savedNodes)
	}
	rawNodes, err := os.ReadFile(filepath.Join(dir, manualNodesFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{
		wantNode.Password,
		wantNode.UUID,
		wantNode.Token,
		wantNode.AuthStr,
		wantNode.SSOptsPassword,
		wantNode.ObfsPassword,
		wantNode.RealityShortID,
	} {
		if strings.Contains(string(rawNodes), secret) {
			t.Fatalf("manual-nodes.json leaked plaintext %q:\n%s", secret, rawNodes)
		}
	}

	// 3. profiles/<id>.aggregate.json
	aggSub, err := s.Put(model.Subscription{
		Name:   "Aggregate Sub",
		Source: model.SourceAggregate,
	})
	if err != nil {
		t.Fatal(err)
	}
	wantSpec := model.AggregateSpec{
		Version: model.AggregateSpecVersion,
		Sources: []model.AggregateSource{
			{ID: "src1", Kind: model.AggSourceURL, URL: "https://agg.example.com/sub?key=agg-secret-url"},
			{ID: "src2", Kind: model.AggSourceLinks, Links: "vless://secret-uuid@1.2.3.4:443#NodeA"},
			{ID: "src3", Kind: model.AggSourceYAML, YAML: "proxies:\n  - name: p1\n    type: ss\n    server: 1.2.3.4\n    port: 8388\n    cipher: aes-128-gcm\n    password: yaml-secret-pw\n"},
		},
	}
	if err := s.SetAggregateSpec(aggSub.ID, wantSpec); err != nil {
		t.Fatal(err)
	}
	rawAgg, err := os.ReadFile(filepath.Join(dir, profilesDir, aggSub.ID+".aggregate.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"agg-secret-url", "secret-uuid", "yaml-secret-pw"} {
		if strings.Contains(string(rawAgg), secret) {
			t.Fatalf("aggregate.json leaked plaintext %q:\n%s", secret, rawAgg)
		}
	}

	// Reload via Open + SetVault (production startup path).
	s2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s2.SetVault(v); err != nil {
		t.Fatalf("reload SetVault: %v", err)
	}
	gotSub, ok := s2.Get(sub.ID)
	if !ok || gotSub.URL != subURL {
		t.Fatalf("reloaded sub = (%+v, %v), want URL %q", gotSub, ok, subURL)
	}
	gotNodes := s2.ManualNodes()
	if len(gotNodes) != 1 {
		t.Fatalf("reloaded nodes len = %d", len(gotNodes))
	}
	gn := gotNodes[0]
	if gn.Password != wantNode.Password ||
		gn.UUID != wantNode.UUID ||
		gn.Token != wantNode.Token ||
		gn.AuthStr != wantNode.AuthStr ||
		gn.SSOptsPassword != wantNode.SSOptsPassword ||
		gn.ObfsPassword != wantNode.ObfsPassword ||
		gn.RealityShortID != wantNode.RealityShortID {
		t.Fatalf("reloaded manual node mismatch:\ngot  %+v\nwant %+v", gn, wantNode)
	}
	gotSpec, ok := s2.AggregateSpec(aggSub.ID)
	if !ok || len(gotSpec.Sources) != 3 {
		t.Fatalf("reloaded aggregate spec = (%+v, %v)", gotSpec, ok)
	}
	if gotSpec.Sources[0].URL != wantSpec.Sources[0].URL ||
		gotSpec.Sources[1].Links != wantSpec.Sources[1].Links ||
		gotSpec.Sources[2].YAML != wantSpec.Sources[2].YAML {
		t.Fatalf("reloaded aggregate sources mismatch:\ngot  %+v\nwant %+v", gotSpec.Sources, wantSpec.Sources)
	}

	// Reload via OpenWithVault directly.
	s3, err := OpenWithVault(dir, v)
	if err != nil {
		t.Fatalf("OpenWithVault: %v", err)
	}
	if g, ok := s3.Get(sub.ID); !ok || g.URL != subURL {
		t.Fatalf("OpenWithVault sub = (%+v, %v)", g, ok)
	}
}

func TestStoreVaultTransparentMigrationFromPlaintext(t *testing.T) {
	dir := t.TempDir()

	// Write legacy plaintext files using a store with vault == nil.
	legacy, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	const subURL = "https://legacy.example.com/sub?token=legacy-plain-token"
	sub, err := legacy.Put(model.Subscription{Name: "Legacy", Source: "url", URL: subURL})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.SetManualNodes([]model.ManualNode{{
		Name: "LegacyNode", Type: model.ProxyTypeSS, Server: "s.example.com", Port: 443,
		Password: "legacy-node-password", RealityShortID: "abcd1234",
	}}); err != nil {
		t.Fatal(err)
	}
	aggSub, err := legacy.Put(model.Subscription{Name: "LegacyAgg", Source: model.SourceAggregate})
	if err != nil {
		t.Fatal(err)
	}
	aggSpec := model.AggregateSpec{
		Version: model.AggregateSpecVersion,
		Sources: []model.AggregateSource{{ID: "s1", Kind: model.AggSourceURL, URL: "https://legacy-agg.example.com/feed"}},
	}
	if err := legacy.SetAggregateSpec(aggSub.ID, aggSpec); err != nil {
		t.Fatal(err)
	}

	// Confirm legacy files are plaintext on disk.
	if b, _ := os.ReadFile(filepath.Join(dir, indexFile)); !strings.Contains(string(b), "legacy-plain-token") {
		t.Fatal("expected legacy profiles.json to contain plaintext before migration")
	}

	// Open with vault enabled -> transparently reads legacy plaintext.
	v := testVault(t)
	migrated, err := OpenWithVault(dir, v)
	if err != nil {
		t.Fatalf("OpenWithVault on legacy files: %v", err)
	}
	if g, ok := migrated.Get(sub.ID); !ok || g.URL != subURL {
		t.Fatalf("migrated sub = (%+v, %v)", g, ok)
	}
	nodes := migrated.ManualNodes()
	if len(nodes) != 1 || nodes[0].Password != "legacy-node-password" || nodes[0].RealityShortID != "abcd1234" {
		t.Fatalf("migrated nodes = %+v", nodes)
	}
	spec, ok := migrated.AggregateSpec(aggSub.ID)
	if !ok || len(spec.Sources) != 1 || spec.Sources[0].URL != aggSpec.Sources[0].URL {
		t.Fatalf("migrated agg = (%+v, %v)", spec, ok)
	}

	// Next write seals files on disk.
	if _, err := migrated.Update(sub.ID, func(s *model.Subscription) { s.Name = "Migrated" }); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, indexFile)); strings.Contains(string(b), "legacy-plain-token") {
		t.Fatalf("profiles.json still plaintext after re-save:\n%s", b)
	}
}

func TestStoreVaultWrongKeyAndTamperedCiphertextFail(t *testing.T) {
	dir := t.TempDir()
	v1 := testVault(t)
	v2 := testVault(t)

	s, err := OpenWithVault(dir, v1)
	if err != nil {
		t.Fatal(err)
	}
	sub, err := s.Put(model.Subscription{Name: "S1", Source: "url", URL: "https://example.com/secret"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetManualNodes([]model.ManualNode{{
		Name: "N1", Type: model.ProxyTypeTrojan, Server: "t.example.com", Port: 443, Password: "pw1",
	}}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAggregateSpec(sub.ID, model.AggregateSpec{
		Version: model.AggregateSpecVersion,
		Sources: []model.AggregateSource{{ID: "s1", Kind: model.AggSourceURL, URL: "https://agg.example.com/secret"}},
	}); err != nil {
		t.Fatal(err)
	}

	// Wrong key fails OpenWithVault.
	if _, err := OpenWithVault(dir, v2); !errors.Is(err, ErrVaultDecrypt) {
		t.Fatalf("OpenWithVault wrong key err = %v, want ErrVaultDecrypt", err)
	}

	// Wrong key fails SetVault on an already-opened store.
	sWrong, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := sWrong.SetVault(v2); !errors.Is(err, ErrVaultDecrypt) {
		t.Fatalf("SetVault wrong key err = %v, want ErrVaultDecrypt", err)
	}

	// Tampered aggregate.json fails AggregateSpec cleanly.
	aggPath := filepath.Join(dir, profilesDir, sub.ID+".aggregate.json")
	rawAgg, err := os.ReadFile(aggPath)
	if err != nil {
		t.Fatal(err)
	}
	var disk diskSpec
	if err := json.Unmarshal(rawAgg, &disk); err != nil {
		t.Fatal(err)
	}
	ctBytes, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(disk.Sources[0].URL.text, SealedPrefix))
	if err != nil {
		t.Fatal(err)
	}
	ctBytes[len(ctBytes)-1] ^= 0xFF
	disk.Sources[0].URL = Stored{SealedPrefix + base64.StdEncoding.EncodeToString(ctBytes)}
	tamperedAgg, _ := json.MarshalIndent(disk, "", "  ")
	if err := os.WriteFile(aggPath, tamperedAgg, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.AggregateSpec(sub.ID); ok {
		t.Fatal("tampered aggregate.json unexpectedly decrypted")
	}

	// Tampered profiles.json fails OpenWithVault cleanly.
	idxPath := filepath.Join(dir, indexFile)
	rawIdx, err := os.ReadFile(idxPath)
	if err != nil {
		t.Fatal(err)
	}
	var diskIdx diskIndex
	if err := json.Unmarshal(rawIdx, &diskIdx); err != nil {
		t.Fatal(err)
	}
	idxCT, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(diskIdx.Subscriptions[0].URL.text, SealedPrefix))
	if err != nil {
		t.Fatal(err)
	}
	idxCT[len(idxCT)-1] ^= 0xFF
	diskIdx.Subscriptions[0].URL = Stored{SealedPrefix + base64.StdEncoding.EncodeToString(idxCT)}
	tamperedIdx, _ := json.MarshalIndent(diskIdx, "", "  ")
	if err := os.WriteFile(idxPath, tamperedIdx, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenWithVault(dir, v1); !errors.Is(err, ErrVaultDecrypt) {
		t.Fatalf("tampered profiles.json err = %v, want ErrVaultDecrypt", err)
	}
}

// TestReseal goes by what each file has on the disk: one in the clear is
// sealed, and one that is not in the clear, or damaged, is not touched.
func TestReseal(t *testing.T) {
	v := testVault(t)
	files := func(agg string) map[string]string {
		return map[string]string{
			indexFile: "https://sub.example.com/PLAIN", manualNodesFile: "node-PLAIN",
			filepath.Join(profilesDir, agg+".aggregate.json"): "https://agg.example.com/PLAIN",
		}
	}
	fill := func(t *testing.T, s *Store) (agg string) {
		t.Helper()
		if _, err := s.Put(model.Subscription{Name: "s", Source: "url", URL: "https://sub.example.com/PLAIN"}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.SetManualNodes([]model.ManualNode{{Name: "n", Type: model.ProxyTypeTrojan, Server: "s", Port: 1, Password: "node-PLAIN"}}); err != nil {
			t.Fatal(err)
		}
		sub, err := s.Put(model.Subscription{Name: "a", Source: model.SourceAggregate})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.SetAggregateSpec(sub.ID, model.AggregateSpec{Version: model.AggregateSpecVersion,
			Sources: []model.AggregateSource{{ID: "1", Kind: model.AggSourceURL, URL: "https://agg.example.com/PLAIN"}}}); err != nil {
			t.Fatal(err)
		}
		return sub.ID
	}
	read := func(t *testing.T, path string) string {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	for i := range 3 { // each file alone in the clear
		dir := t.TempDir()
		s, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		agg := fill(t, s)
		plain := map[string]string{}
		for f := range files(agg) {
			plain[f] = read(t, filepath.Join(dir, f))
		}
		if err := s.SetVault(v); err != nil {
			t.Fatal(err)
		}
		if err := s.Reseal(); err != nil {
			t.Fatal(err)
		}
		for f, secret := range files(agg) {
			if got := read(t, filepath.Join(dir, f)); strings.Contains(got, secret) || !strings.Contains(got, SealedPrefix) {
				t.Fatalf("%s: %s", f, got)
			}
		}
		only := []string{indexFile, manualNodesFile, filepath.Join(profilesDir, agg+".aggregate.json")}[i]
		if err := os.WriteFile(filepath.Join(dir, only), []byte(plain[only]), 0o600); err != nil {
			t.Fatal(err)
		}
		before := map[string]string{}
		for f := range files(agg) {
			before[f] = read(t, filepath.Join(dir, f))
		}
		if s, err = OpenWithVault(dir, v); err != nil {
			t.Fatal(err)
		}
		if err := s.Reseal(); err != nil {
			t.Fatal(err)
		}
		for f, secret := range files(agg) {
			got := read(t, filepath.Join(dir, f))
			if strings.Contains(got, secret) {
				t.Errorf("%s stays in the clear", f)
			}
			if (got != before[f]) != (f == only) { // a new nonce shows a write
				t.Errorf("only %s was in the clear; %s written: %v", only, f, got != before[f])
			}
		}
		if spec, ok := s.AggregateSpec(agg); !ok || spec.Sources[0].URL != "https://agg.example.com/PLAIN" {
			t.Errorf("aggregate = %+v", spec)
		}
	}

	dir := t.TempDir()
	s, err := OpenWithVault(dir, v)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, profilesDir, fill(t, s)+".aggregate.json")
	if err := os.WriteFile(path, []byte(`{"sources":[{"url":"PLAIN"`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Reseal(); err != nil || !strings.HasSuffix(read(t, path), `"PLAIN"`) {
		t.Errorf("a damaged file: %v, %q", err, read(t, path))
	}
}
