package app

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"lanflow/internal/model"
	"lanflow/internal/profile"
)

func testAppVault(t *testing.T) *profile.Vault {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	v, err := profile.NewVault(key)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

type unsupportedSecrets struct{}

func (unsupportedSecrets) Get(string) ([]byte, error)   { return nil, errors.ErrUnsupported }
func (unsupportedSecrets) Set(string, []byte) error     { return errors.ErrUnsupported }
func (unsupportedSecrets) Delete(string) error          { return errors.ErrUnsupported }

func TestVaultSettingsAuthRoundtripAndMigration(t *testing.T) {
	dir := t.TempDir()
	v := testAppVault(t)
	other := testAppVault(t)

	// 1. Legacy plaintext settings.json migrates transparently when loaded with vault.
	legacy := defaultSettings()
	legacy.Advanced.Authentication = []string{"alice:legacy-secret-pw", "bob:second-secret"}
	if err := saveSettings(dir, legacy); err != nil {
		t.Fatal(err)
	}
	rawLegacy, err := os.ReadFile(filepath.Join(dir, settingsFile))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawLegacy), "legacy-secret-pw") {
		t.Fatal("expected legacy settings.json to contain plaintext before migration")
	}

	got, err := loadSettingsWithVault(dir, v)
	if err != nil {
		t.Fatalf("loadSettingsWithVault legacy: %v", err)
	}
	if !slices.Equal(got.Advanced.Authentication, legacy.Advanced.Authentication) {
		t.Fatalf("legacy auth = %v, want %v", got.Advanced.Authentication, legacy.Advanced.Authentication)
	}

	// 2. Saving with vault seals Advanced.Authentication on disk without mutating caller's struct.
	if err := saveSettingsWithVault(dir, got, v); err != nil {
		t.Fatalf("saveSettingsWithVault: %v", err)
	}
	if !slices.Equal(got.Advanced.Authentication, legacy.Advanced.Authentication) {
		t.Fatalf("saveSettingsWithVault mutated caller slice: %v", got.Advanced.Authentication)
	}
	rawSealed, err := os.ReadFile(filepath.Join(dir, settingsFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"alice:legacy-secret-pw", "legacy-secret-pw", "second-secret"} {
		if strings.Contains(string(rawSealed), secret) {
			t.Fatalf("settings.json leaked plaintext %q:\n%s", secret, rawSealed)
		}
	}
	if !strings.Contains(string(rawSealed), profile.SealedPrefix) {
		t.Fatalf("settings.json missing sealed prefix:\n%s", rawSealed)
	}

	// 3. Reloading with the right vault restores plaintext identically.
	reloaded, err := loadSettingsWithVault(dir, v)
	if err != nil {
		t.Fatalf("loadSettingsWithVault sealed: %v", err)
	}
	if !slices.Equal(reloaded.Advanced.Authentication, legacy.Advanced.Authentication) {
		t.Fatalf("reloaded auth = %v, want %v", reloaded.Advanced.Authentication, legacy.Advanced.Authentication)
	}

	// 4. Reloading with wrong key fails authentication cleanly and never passes enc:v1: through.
	wrongSet, err := loadSettingsWithVault(dir, other)
	if !errors.Is(err, profile.ErrVaultDecrypt) {
		t.Fatalf("wrong key err = %v, want ErrVaultDecrypt", err)
	}
	if len(wrongSet.Advanced.Authentication) != 0 {
		t.Fatalf("wrong key leaked entries into Authentication: %v", wrongSet.Advanced.Authentication)
	}

	// 5. Tampered ciphertext fails authentication cleanly.
	var disk model.Settings
	if err := json.Unmarshal(rawSealed, &disk); err != nil {
		t.Fatal(err)
	}
	ct, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(disk.Advanced.Authentication[0], profile.SealedPrefix))
	if err != nil {
		t.Fatal(err)
	}
	ct[len(ct)-1] ^= 0x80
	disk.Advanced.Authentication[0] = profile.SealedPrefix + base64.StdEncoding.EncodeToString(ct)
	tampered, _ := json.MarshalIndent(disk, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, settingsFile), tampered, 0o600); err != nil {
		t.Fatal(err)
	}
	tamperedSet, err := loadSettingsWithVault(dir, v)
	if !errors.Is(err, profile.ErrVaultDecrypt) {
		t.Fatalf("tampered settings err = %v, want ErrVaultDecrypt", err)
	}
	if len(tamperedSet.Advanced.Authentication) != 1 || tamperedSet.Advanced.Authentication[0] != "bob:second-secret" {
		t.Fatalf("tampered settings auth = %v, want only untampered second entry", tamperedSet.Advanced.Authentication)
	}
}

func TestVaultServiceWiringSingleKeychainEntryAndReload(t *testing.T) {
	ks := newFakeSecrets()
	savedSecrets := Secrets
	Secrets = ks
	t.Cleanup(func() { Secrets = savedSecrets })

	dir := t.TempDir()
	store1, err := profile.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, nil)
	d := nextDeps(h.s)
	d.store = store1

	opt := Options{DataDir: dir, LogDir: dir, CacheDir: dir, ResourceDir: dir}
	s1, err := newServiceWith(opt, d)
	if err != nil {
		t.Fatalf("newServiceWith(1): %v", err)
	}
	t.Cleanup(s1.Shutdown)

	// Exactly ONE keychain entry (local-vault-key) created.
	ks.mu.Lock()
	keyCount := len(ks.m)
	_, hasVaultKey := ks.m[localVaultKey]
	ks.mu.Unlock()
	if keyCount != 1 || !hasVaultKey {
		t.Fatalf("expected exactly 1 keychain entry (%q), got %d entries", localVaultKey, keyCount)
	}

	// Write sensitive data across profiles.json, manual-nodes.json, aggregate.json, and settings.json.
	const (
		subURL      = "https://provider.example.com/sub?token=svc-sub-secret"
		nodePass    = "svc-node-password"
		nodeShortID = "0123456789abcdef"
		aggURL      = "https://agg.example.com/list?key=svc-agg-secret"
		authEntry   = "proxyuser:svc-proxy-auth-secret"
	)
	sub, err := store1.Put(model.Subscription{Name: "Main", Source: "url", URL: subURL})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store1.SetManualNodes([]model.ManualNode{{
		Name: "N1", Type: model.ProxyTypeVLESS, Server: "n.example.com", Port: 443,
		Password: nodePass, RealityShortID: nodeShortID,
	}}); err != nil {
		t.Fatal(err)
	}
	aggSub, err := store1.Put(model.Subscription{Name: "Agg", Source: model.SourceAggregate})
	if err != nil {
		t.Fatal(err)
	}
	if err := store1.SetAggregateSpec(aggSub.ID, model.AggregateSpec{
		Version: model.AggregateSpecVersion,
		Sources: []model.AggregateSource{{ID: "s1", Kind: model.AggSourceURL, URL: aggURL}},
	}); err != nil {
		t.Fatal(err)
	}
	set := s1.Settings()
	set.Advanced.Authentication = []string{authEntry}
	if err := s1.SaveSettings(set); err != nil {
		t.Fatal(err)
	}

	// Verify NO plaintext secrets appear on disk.
	checks := []struct {
		path   string
		secret string
	}{
		{filepath.Join(dir, "profiles.json"), "svc-sub-secret"},
		{filepath.Join(dir, "manual-nodes.json"), nodePass},
		{filepath.Join(dir, "manual-nodes.json"), nodeShortID},
		{filepath.Join(dir, "profiles", aggSub.ID+".aggregate.json"), "svc-agg-secret"},
		{filepath.Join(dir, settingsFile), "svc-proxy-auth-secret"},
	}
	for _, c := range checks {
		raw, err := os.ReadFile(c.path)
		if err != nil {
			t.Fatalf("read %s: %v", c.path, err)
		}
		if strings.Contains(string(raw), c.secret) {
			t.Fatalf("%s leaked plaintext secret %q:\n%s", c.path, c.secret, raw)
		}
	}

	// Restart service with a freshly opened store and the same keychain -> everything decrypts cleanly.
	store2, err := profile.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	d2 := d
	d2.store = store2
	s2, err := newServiceWith(opt, d2)
	if err != nil {
		t.Fatalf("newServiceWith(2): %v", err)
	}
	t.Cleanup(s2.Shutdown)

	// Still only 1 keychain Set call across both startups!
	ks.mu.Lock()
	sets := ks.sets
	ks.mu.Unlock()
	if sets != 1 {
		t.Fatalf("keychain Set count = %d, want 1", sets)
	}

	gotSub, ok := store2.Get(sub.ID)
	if !ok || gotSub.URL != subURL {
		t.Fatalf("reloaded sub = (%+v, %v), want URL %q", gotSub, ok, subURL)
	}
	gotNodes := store2.ManualNodes()
	if len(gotNodes) != 1 || gotNodes[0].Password != nodePass || gotNodes[0].RealityShortID != nodeShortID {
		t.Fatalf("reloaded manual nodes = %+v", gotNodes)
	}
	gotAgg, ok := store2.AggregateSpec(aggSub.ID)
	if !ok || len(gotAgg.Sources) != 1 || gotAgg.Sources[0].URL != aggURL {
		t.Fatalf("reloaded aggregate spec = (%+v, %v)", gotAgg, ok)
	}
	if !slices.Equal(s2.Settings().Advanced.Authentication, []string{authEntry}) {
		t.Fatalf("reloaded settings auth = %v, want [%q]", s2.Settings().Advanced.Authentication, authEntry)
	}
}

func TestVaultGracefulFallbackWithoutKeychain(t *testing.T) {
	savedSecrets := Secrets
	Secrets = unsupportedSecrets{}
	t.Cleanup(func() { Secrets = savedSecrets })

	dir := t.TempDir()
	store, err := profile.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, nil)
	d := nextDeps(h.s)
	d.store = store

	opt := Options{DataDir: dir, LogDir: dir, CacheDir: dir, ResourceDir: dir}
	s, err := newServiceWith(opt, d)
	if err != nil {
		t.Fatalf("startup failed when keychain is unsupported: %v", err)
	}
	t.Cleanup(s.Shutdown)

	if s.localVault() != nil {
		t.Fatal("expected nil localVault when keychain is unsupported")
	}
	set := s.Settings()
	set.Advanced.Authentication = []string{"u:p"}
	if err := s.SaveSettings(set); err != nil {
		t.Fatalf("SaveSettings in fallback mode: %v", err)
	}
	got, err := loadSettings(dir)
	if err != nil || !slices.Equal(got.Advanced.Authentication, []string{"u:p"}) {
		t.Fatalf("fallback reload = (%v, %v)", got.Advanced.Authentication, err)
	}
}

func TestSecretFallbackV2AndLegacyV1Compat(t *testing.T) {
	dirA := t.TempDir()
	dirB := t.TempDir()
	const secret = "webdav-super-s3cret-密码!"

	// v2 encryption produces lfsec:v2: prefix, randomized output, and roundtrips.
	enc1 := obfuscateWithDir(dirA, secret)
	enc2 := obfuscateWithDir(dirA, secret)
	if !strings.HasPrefix(enc1, fallbackSecretV2Prefix) {
		t.Fatalf("expected v2 prefix %q, got %q", fallbackSecretV2Prefix, enc1)
	}
	if enc1 == enc2 {
		t.Fatal("expected randomized salt/nonce across encryptions")
	}
	if strings.Contains(enc1, secret) {
		t.Fatalf("v2 output leaked plaintext: %q", enc1)
	}
	if got := deobfuscateWithDir(dirA, enc1); got != secret {
		t.Fatalf("v2 roundtrip = %q, want %q", got, secret)
	}

	// Wrong DataDir fails GCM authentication.
	if got := deobfuscateWithDir(dirB, enc1); got != "" {
		t.Fatalf("wrong DataDir decrypted to %q, want empty", got)
	}

	// Tampered v2 ciphertext fails GCM authentication.
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(enc1, fallbackSecretV2Prefix))
	if err != nil {
		t.Fatal(err)
	}
	raw[len(raw)-1] ^= 0x01
	tampered := fallbackSecretV2Prefix + base64.StdEncoding.EncodeToString(raw)
	if got := deobfuscateWithDir(dirA, tampered); got != "" {
		t.Fatalf("tampered v2 decrypted to %q, want empty", got)
	}

	// Legacy v1 XOR secret remains transparently readable via deobfuscateWithDir and Service.
	v1 := obfuscateV1(secret)
	if strings.HasPrefix(v1, fallbackSecretV2Prefix) {
		t.Fatalf("v1 unexpectedly had v2 prefix: %q", v1)
	}
	if got := deobfuscateWithDir(dirA, v1); got != secret {
		t.Fatalf("v1 compat read = %q, want %q", got, secret)
	}

	// End-to-end Service reading a pre-existing legacy v1 webdav.secret file.
	h := newHarness(t, nil)
	secretPath := filepath.Join(h.dir, webdavSecretFile)
	if err := os.WriteFile(secretPath, []byte(v1+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	pw, err := h.s.loadPassword()
	if err != nil || pw != secret {
		t.Fatalf("Service read legacy v1 webdav.secret = (%q, %v), want %q", pw, err, secret)
	}

	// Writing a new password writes the on-disk file as v3 (spec sync-integrity §5).
	if err := h.s.SetWebDAVPassword("upgraded-pw"); err != nil {
		t.Fatal(err)
	}
	diskBytes, err := os.ReadFile(secretPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(strings.TrimSpace(string(diskBytes)), fallbackSecretV3Prefix) {
		t.Fatalf("expected upgraded webdav.secret to use v3 format, got %q", string(diskBytes))
	}
}
