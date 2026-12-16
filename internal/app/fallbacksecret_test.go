package app

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Fallback secret file v3 (specs/sync-integrity §5): sealed with a key
// derived from this installation's secret.key; v1 / v2 files are rewritten
// as v3 when read.

// freshService is a new service over h's data directory: it reads the
// secret files again instead of answering from h.s's cache.
func freshService(t *testing.T, h *harness) *Service {
	t.Helper()
	s, err := newServiceWith(Options{DataDir: h.dir, LogDir: h.dir, CacheDir: h.dir, ResourceDir: h.dir}, h.s.d)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Shutdown)
	return s
}

func readTrimmed(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(data))
}

func TestFallbackSecretV3Crypto(t *testing.T) {
	t.Parallel()
	dirA, dirB := t.TempDir(), t.TempDir()
	key := make([]byte, installKeySize)
	other := make([]byte, installKeySize)
	_, _ = rand.Read(key)
	_, _ = rand.Read(other)
	const secret = "p@ss wörd 密码"

	enc1, err := encryptFallbackSecretV3(dirA, key, secret)
	if err != nil {
		t.Fatal(err)
	}
	enc2, _ := encryptFallbackSecretV3(dirA, key, secret)
	if !strings.HasPrefix(enc1, fallbackSecretV3Prefix) || enc1 == enc2 || strings.Contains(enc1, secret) {
		t.Fatalf("v3 output %q / %q", enc1, enc2)
	}
	if got, ok := decryptFallbackSecretV3(dirA, key, enc1); !ok || got != secret {
		t.Fatalf("round trip = %q, %v", got, ok)
	}
	if got, ok := decryptFallbackSecretV3(dirA, other, enc1); ok || got != "" {
		t.Fatalf("another install key opened it: %q", got)
	}
	if got, ok := decryptFallbackSecretV3(dirB, key, enc1); ok || got != "" {
		t.Fatalf("another data directory opened it: %q", got)
	}
	if _, ok := decryptFallbackSecretV3(dirA, key[:16], enc1); ok {
		t.Fatal("a short install key was accepted")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(enc1, fallbackSecretV3Prefix))
	if err != nil {
		t.Fatal(err)
	}
	raw[len(raw)-1] ^= 1
	if _, ok := decryptFallbackSecretV3(dirA, key, fallbackSecretV3Prefix+base64.StdEncoding.EncodeToString(raw)); ok {
		t.Fatal("tampered v3 opened")
	}
	// machine entropy alone (the v2 reader) does not open v3
	if got := deobfuscateWithDir(dirA, enc1); got != "" {
		t.Fatalf("v2/v1 reader opened v3: %q", got)
	}
	// a v2 secret is not mistaken for v3
	if _, ok := decryptFallbackSecretV3(dirA, key, obfuscateWithDir(dirA, secret)); ok {
		t.Fatal("v2 opened as v3")
	}
}

// TestFallbackSecretWritesV3: the service writes v3 and creates secret.key
// (32 bytes, 0600); without that key, or with another one, the file reads
// as no password.
func TestFallbackSecretWritesV3(t *testing.T) {
	h, _ := webdavHarness(t) // SetWebDAVPassword("s3cret") into the file fallback
	p := filepath.Join(h.dir, webdavSecretFile)
	kp := filepath.Join(h.dir, installKeyFile)
	text := readTrimmed(t, p)
	if !strings.HasPrefix(text, fallbackSecretV3Prefix) || strings.Contains(text, "s3cret") {
		t.Fatalf("secret file = %q", text)
	}
	key, err := os.ReadFile(kp)
	if err != nil || len(key) != installKeySize {
		t.Fatalf("secret.key = %d bytes, %v", len(key), err)
	}
	if st, _ := os.Stat(kp); runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Fatalf("secret.key mode = %v", st.Mode().Perm())
	}
	// a second slot reuses the same key
	if err := h.s.SetFeedbackToken("tok"); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(kp); !bytes.Equal(again, key) {
		t.Fatal("secret.key was replaced by a second write")
	}
	if pw, err := freshService(t, h).loadPassword(); err != nil || pw != "s3cret" {
		t.Fatalf("reloaded = %q, %v", pw, err)
	}

	// secret.key missing: no password (not an error)
	if err := os.Rename(kp, kp+".away"); err != nil {
		t.Fatal(err)
	}
	if pw, err := freshService(t, h).loadPassword(); err != nil || pw != "" {
		t.Fatalf("without secret.key = %q, %v", pw, err)
	}
	// another installation's key: no password
	other := make([]byte, installKeySize)
	_, _ = rand.Read(other)
	if err := os.WriteFile(kp, other, 0o600); err != nil {
		t.Fatal(err)
	}
	if pw, err := freshService(t, h).loadPassword(); err != nil || pw != "" {
		t.Fatalf("with another secret.key = %q, %v", pw, err)
	}
	if got := readTrimmed(t, p); got != text {
		t.Fatal("an unreadable v3 file was rewritten")
	}
	// the right key back: readable again
	if err := os.Rename(kp+".away", kp); err != nil {
		t.Fatal(err)
	}
	if pw, err := freshService(t, h).loadPassword(); err != nil || pw != "s3cret" {
		t.Fatalf("key restored = %q, %v", pw, err)
	}
}

// TestFallbackSecretMigratesLegacy: v1 and v2 files read with their value
// and are rewritten as v3 holding the same value.
func TestFallbackSecretMigratesLegacy(t *testing.T) {
	const secret = "legacy-s3cret-密码"
	for _, tc := range []struct {
		name string
		make func(dir string) string
	}{
		{"v1", func(string) string { return obfuscateV1(secret) }},
		{"v2", func(dir string) string { return obfuscateWithDir(dir, secret) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, nil)
			p := filepath.Join(h.dir, webdavSecretFile)
			if err := os.WriteFile(p, []byte(tc.make(h.dir)+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if pw, err := h.s.loadPassword(); err != nil || pw != secret {
				t.Fatalf("read %s = %q, %v", tc.name, pw, err)
			}
			text := readTrimmed(t, p)
			if !strings.HasPrefix(text, fallbackSecretV3Prefix) {
				t.Fatalf("not migrated: %q", text)
			}
			if _, err := os.Stat(filepath.Join(h.dir, installKeyFile)); err != nil {
				t.Fatalf("secret.key: %v", err)
			}
			if pw, err := freshService(t, h).loadPassword(); err != nil || pw != secret {
				t.Fatalf("after migration = %q, %v", pw, err)
			}
			if got := readTrimmed(t, p); got != text {
				t.Fatal("a v3 file was rewritten on read")
			}
		})
	}
}

// TestFallbackSecretUnreadableLegacyKept: a v2 file that does not open
// here (another data directory) reads as no password and is left as is.
func TestFallbackSecretUnreadableLegacyKept(t *testing.T) {
	h := newHarness(t, nil)
	p := filepath.Join(h.dir, webdavSecretFile)
	v2 := obfuscateWithDir(t.TempDir(), "elsewhere")
	if err := os.WriteFile(p, []byte(v2+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if pw, err := h.s.loadPassword(); err != nil || pw != "" {
		t.Fatalf("read = %q, %v", pw, err)
	}
	if got := readTrimmed(t, p); got != v2 {
		t.Fatalf("unreadable file rewritten: %q", got)
	}
	if _, err := os.Stat(filepath.Join(h.dir, installKeyFile)); !os.IsNotExist(err) {
		t.Fatalf("secret.key created without a migration: %v", err)
	}
}

// TestFallbackSecretFixesMode: a secret file or secret.key that the group
// or others can read is narrowed to 0600 when read.
func TestFallbackSecretFixesMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no Unix modes on Windows")
	}
	h, _ := webdavHarness(t)
	p := filepath.Join(h.dir, webdavSecretFile)
	kp := filepath.Join(h.dir, installKeyFile)
	if err := os.Chmod(p, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(kp, 0o640); err != nil {
		t.Fatal(err)
	}
	if pw, err := freshService(t, h).loadPassword(); err != nil || pw != "s3cret" {
		t.Fatalf("read = %q, %v", pw, err)
	}
	for _, f := range []string{p, kp} {
		st, err := os.Stat(f)
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode().Perm() != 0o600 {
			t.Fatalf("%s mode = %v", filepath.Base(f), st.Mode().Perm())
		}
	}
	// a legacy file with loose bits: narrowed, then migrated as 0600
	h2 := newHarness(t, nil)
	p2 := filepath.Join(h2.dir, webdavSecretFile)
	if err := os.WriteFile(p2, []byte(obfuscateV1("x")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p2, 0o666); err != nil {
		t.Fatal(err)
	}
	if pw, _ := h2.s.loadPassword(); pw != "x" {
		t.Fatalf("legacy read = %q", pw)
	}
	if st, _ := os.Stat(p2); st.Mode().Perm() != 0o600 {
		t.Fatalf("migrated mode = %v", st.Mode().Perm())
	}
}
