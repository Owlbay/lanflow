package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"lanflow/internal/model"
	"lanflow/internal/syncfile"
)

// recordingDAV wraps davFake and records PUT Content-Type headers per path.
type recordingDAV struct {
	*davFake
	ctMu sync.Mutex
	cts  map[string]string
}

func newRecordingDAV(user, pass string) *recordingDAV {
	return &recordingDAV{
		davFake: newDAVFake(user, pass),
		cts:     map[string]string{},
	}
}

func (r *recordingDAV) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	if req.Method == http.MethodPut {
		p := strings.TrimSuffix(req.URL.Path, "/")
		r.ctMu.Lock()
		r.cts[p] = req.Header.Get("Content-Type")
		r.ctMu.Unlock()
	}
	r.davFake.ServeHTTP(w, req)
}

func (r *recordingDAV) contentType(p string) string {
	r.ctMu.Lock()
	defer r.ctMu.Unlock()
	return r.cts[p]
}

func encryptedWebDAVHarness(t *testing.T, dav *recordingDAV) (*harness, string) {
	t.Helper()
	srv := httptest.NewServer(dav)
	t.Cleanup(srv.Close)
	h := newHarness(t, nil)
	h.s.cs.secrets = newFakeSecrets()
	set := h.s.Settings()
	set.WebDAV = model.WebDAVSettings{URL: srv.URL + "/dav", User: "alice", Dir: "lanflow", Keep: 5}
	if err := h.s.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	if err := h.s.SetWebDAVPassword("s3cret-dav-pw"); err != nil {
		t.Fatal(err)
	}
	return h, srv.URL + "/dav"
}

func TestWebDAVEncryptedBackupSameAndCrossDeviceRestore(t *testing.T) {
	dav := newRecordingDAV("alice", "s3cret-dav-pw")
	h, davURL := encryptedWebDAVHarness(t, dav)

	const backupPass = "super-secret-backup-passphrase"

	// Short passphrase must be rejected.
	if err := h.s.SetWebDAVBackupPassphrase("short"); !errors.Is(err, syncfile.ErrShortBackupPassphrase) {
		t.Fatalf("short passphrase: got %v, want ErrShortBackupPassphrase", err)
	}
	if h.s.HasWebDAVBackupPassphrase() {
		t.Fatal("HasWebDAVBackupPassphrase should be false before setting")
	}

	// Configure backup encryption passphrase.
	if err := h.s.SetWebDAVBackupPassphrase(backupPass); err != nil {
		t.Fatalf("SetWebDAVBackupPassphrase: %v", err)
	}
	if !h.s.HasWebDAVBackupPassphrase() {
		t.Fatal("HasWebDAVBackupPassphrase should be true after setting")
	}
	if !h.s.WebDAVInfo().HasBackupPassphrase {
		t.Fatal("WebDAVInfo().HasBackupPassphrase should be true after setting")
	}

	// Verify keychain stores derived {salt, key}, NEVER raw passphrase.
	ks := h.s.cs.secrets.(*fakeSecrets)
	rawStored, err := ks.Get(webdavBackupKeySecret)
	if err != nil {
		t.Fatalf("keychain missing %s: %v", webdavBackupKeySecret, err)
	}
	if strings.Contains(string(rawStored), backupPass) {
		t.Fatalf("keychain stored raw passphrase: %q", rawStored)
	}

	// Add sensitive manual node and tweak a setting to verify full restore.
	const nodeUUID = "99999999-8888-7777-6666-555555555555"
	n, err := h.s.SaveManualNode(model.ManualNode{
		Name: "e2e-node", Type: model.ProxyTypeVLESS, Server: "vless.secret.example", Port: 443,
		UUID: nodeUUID, TLS: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	set := h.s.Settings()
	set.MixedPort = 7895
	if err := h.s.SaveSettings(set); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.Local)
	h.s.d.now = func() time.Time { return now }
	if err := h.s.BackupNow(); err != nil {
		t.Fatalf("BackupNow: %v", err)
	}

	const expectedPath = "/dav/lanflow/lanflow-backup-20261201-100000.enc"
	const expectedName = "lanflow-backup-20261201-100000.enc"

	names := dav.names()
	if len(names) != 1 || names[0] != expectedPath {
		t.Fatalf("remote files = %q, want [%s]", names, expectedPath)
	}
	if ct := dav.contentType(expectedPath); ct != "application/octet-stream" {
		t.Fatalf("PUT Content-Type = %q, want application/octet-stream", ct)
	}

	uploaded := dav.files[expectedPath]
	if !syncfile.IsBackupEnvelope(uploaded) {
		t.Fatalf("uploaded payload is not an encrypted backup envelope: %q", uploaded)
	}
	// Verify uploaded body is NOT plaintext YAML and contains no secret strings.
	for _, secret := range []string{
		"https://example.com/sub",
		"vless.secret.example",
		nodeUUID,
		"s3cret-dav-pw",
		backupPass,
		"mixedPort",
		"subscriptions:",
	} {
		if strings.Contains(string(uploaded), secret) {
			t.Fatalf("encrypted backup leaked %q", secret)
		}
	}

	// ListBackups must report Encrypted: true for .enc.
	list, err := h.s.ListBackups()
	if err != nil {
		t.Fatalf("ListBackups: %v", err)
	}
	if len(list) != 1 || list[0].Name != expectedName || !list[0].Encrypted {
		t.Fatalf("ListBackups = %+v", list)
	}

	// Same-device restore using stored key (without passing passphrase).
	set = h.s.Settings()
	set.MixedPort = 7999
	if err := h.s.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	if err := h.s.DeleteManualNode(n.ID); err != nil {
		t.Fatal(err)
	}
	// Point CacheDir to an unwritable/non-existent path to prove restore never writes temp files to disk!
	h.s.opt.CacheDir = filepath.Join(t.TempDir(), "does-not-exist", "nested")
	summary, err := h.s.RestoreBackup(expectedName)
	if err != nil {
		t.Fatalf("same-device RestoreBackup: %v", err)
	}
	if !strings.Contains(summary, "设置") || !strings.Contains(summary, "1 个手动节点") {
		t.Fatalf("summary = %q", summary)
	}
	if h.s.Settings().MixedPort != 7895 {
		t.Fatalf("MixedPort after restore = %d, want 7895", h.s.Settings().MixedPort)
	}
	if nodes := h.s.ManualNodes(); len(nodes) != 1 || nodes[0].UUID != nodeUUID {
		t.Fatalf("manual nodes after restore = %+v", nodes)
	}
	// Double check no restore-* file exists in DataDir either.
	matches, _ := filepath.Glob(filepath.Join(h.dir, "restore-*"))
	if len(matches) > 0 {
		t.Fatalf("restore left plaintext temp files: %v", matches)
	}

	// Cross-device restore: a fresh device with its own empty keychain.
	dev2 := newHarness(t, nil)
	dev2.s.cs.secrets = newFakeSecrets()
	d2set := dev2.s.Settings()
	d2set.WebDAV = model.WebDAVSettings{URL: davURL, User: "alice", Dir: "lanflow"}
	if err := dev2.s.SaveSettings(d2set); err != nil {
		t.Fatal(err)
	}
	if err := dev2.s.SetWebDAVPassword("s3cret-dav-pw"); err != nil {
		t.Fatal(err)
	}

	// Without passphrase -> ErrBackupPassphraseRequired.
	if _, err := dev2.s.RestoreBackup(expectedName); !errors.Is(err, syncfile.ErrBackupPassphraseRequired) {
		t.Fatalf("cross-device RestoreBackup without key: got %v, want ErrBackupPassphraseRequired", err)
	}
	// Wrong passphrase -> ErrBackupWrongPassphrase.
	if _, err := dev2.s.RestoreBackupWithPassphrase(expectedName, "wrong-passphrase"); !errors.Is(err, syncfile.ErrBackupWrongPassphrase) {
		t.Fatalf("cross-device wrong passphrase: got %v, want ErrBackupWrongPassphrase", err)
	}
	// Even if device 2 sets a DIFFERENT backup passphrase (different salt), RestoreBackup must ask for passphrase.
	if err := dev2.s.SetWebDAVBackupPassphrase("another-device-passphrase"); err != nil {
		t.Fatal(err)
	}
	if _, err := dev2.s.RestoreBackup(expectedName); !errors.Is(err, syncfile.ErrBackupPassphraseRequired) {
		t.Fatalf("cross-device salt mismatch: got %v, want ErrBackupPassphraseRequired", err)
	}
	// Correct passphrase succeeds!
	summary2, err := dev2.s.RestoreBackupWithPassphrase(expectedName, backupPass)
	if err != nil {
		t.Fatalf("cross-device RestoreBackupWithPassphrase: %v", err)
	}
	if !strings.Contains(summary2, "设置") || !strings.Contains(summary2, "1 个手动节点") {
		t.Fatalf("cross-device summary = %q", summary2)
	}
	if dev2.s.Settings().MixedPort != 7895 {
		t.Fatalf("dev2 MixedPort = %d, want 7895", dev2.s.Settings().MixedPort)
	}
	if nodes := dev2.s.ManualNodes(); len(nodes) != 1 || nodes[0].UUID != nodeUUID {
		t.Fatalf("dev2 manual nodes = %+v", nodes)
	}

	// Clearing backup passphrase removes key from keychain and restores plaintext .yaml uploads with proper Content-Type.
	if err := h.s.SetWebDAVBackupPassphrase(""); err != nil {
		t.Fatalf("clear passphrase: %v", err)
	}
	if h.s.HasWebDAVBackupPassphrase() || h.s.WebDAVInfo().HasBackupPassphrase {
		t.Fatal("HasWebDAVBackupPassphrase should be false after clearing")
	}
	now = now.Add(time.Hour)
	if err := h.s.BackupNow(); err != nil {
		t.Fatalf("plaintext BackupNow: %v", err)
	}
	const yamlPath = "/dav/lanflow/lanflow-backup-20261201-110000.yaml"
	if ct := dav.contentType(yamlPath); ct != "application/yaml; charset=utf-8" {
		t.Fatalf("plaintext PUT Content-Type = %q, want application/yaml; charset=utf-8", ct)
	}
}

func TestWebDAVLegacyPlaintextRestoreWithEncryptionEnabled(t *testing.T) {
	dav := newRecordingDAV("alice", "s3cret-dav-pw")
	h, _ := encryptedWebDAVHarness(t, dav)

	// Upload a plaintext YAML backup first (before enabling encryption).
	set := h.s.Settings()
	set.MixedPort = 7891
	if err := h.s.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 20, 8, 0, 0, 0, time.Local)
	h.s.d.now = func() time.Time { return now }
	if err := h.s.BackupNow(); err != nil {
		t.Fatal(err)
	}
	// Also seed a legacy .json backup on the server.
	legacyJSON := `{"app":"lanflow","format":1,"exportedAt":"2026-01-01T00:00:00Z","settings":{"MixedPort":7892}}`
	dav.mu.Lock()
	dav.files["/dav/lanflow/lanflow-backup-20261119-080000.json"] = []byte(legacyJSON)
	dav.mu.Unlock()

	// Now enable E2E encryption on this device and create an encrypted backup too.
	if err := h.s.SetWebDAVBackupPassphrase("encrypt-passphrase"); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Hour)
	if err := h.s.BackupNow(); err != nil {
		t.Fatal(err)
	}

	// ListBackups should show .enc as Encrypted=true and .yaml/.json as Encrypted=false.
	list, err := h.s.ListBackups()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 {
		t.Fatalf("list len = %d, want 3: %+v", len(list), list)
	}
	if !list[0].Encrypted || list[1].Encrypted || list[2].Encrypted {
		t.Fatalf("Encrypted flags wrong: %+v", list)
	}

	// Change port and restore legacy .yaml backup -> succeeds.
	set = h.s.Settings()
	set.MixedPort = 7950
	_ = h.s.SaveSettings(set)
	if _, err := h.s.RestoreBackup("lanflow-backup-20261120-080000.yaml"); err != nil {
		t.Fatalf("restore legacy .yaml: %v", err)
	}
	if h.s.Settings().MixedPort != 7891 {
		t.Fatalf("port after .yaml restore = %d, want 7891", h.s.Settings().MixedPort)
	}

	// Restore legacy .json backup -> succeeds.
	if _, err := h.s.RestoreBackup("lanflow-backup-20261119-080000.json"); err != nil {
		t.Fatalf("restore legacy .json: %v", err)
	}
	if h.s.Settings().MixedPort != 7892 {
		t.Fatalf("port after .json restore = %d, want 7892", h.s.Settings().MixedPort)
	}
}

func TestWebDAVBackupKeyFileFallback(t *testing.T) {
	// Default harness has Secrets == nil -> uses 0600 obfuscated file fallback.
	h, dav := webdavHarness(t)
	const pass = "file-fallback-passphrase"
	if err := h.s.SetWebDAVBackupPassphrase(pass); err != nil {
		t.Fatalf("SetWebDAVBackupPassphrase: %v", err)
	}
	p := filepath.Join(h.dir, webdavBackupKeyFile)
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("key file missing: %v", err)
	}
	if strings.Contains(string(raw), pass) {
		t.Fatal("raw passphrase leaked into key file")
	}
	if err := h.s.BackupNow(); err != nil {
		t.Fatalf("BackupNow: %v", err)
	}
	names := dav.names()
	if len(names) != 1 || !strings.HasSuffix(names[0], ".enc") {
		t.Fatalf("expected .enc backup, got %q", names)
	}
	// A fresh Service sharing DataDir reloads the backup key and restores seamlessly.
	s2, err := newServiceWith(Options{DataDir: h.dir, LogDir: h.dir, CacheDir: h.dir, ResourceDir: h.dir}, h.s.d)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s2.Shutdown)
	if _, err := s2.RestoreBackup(path.Base(names[0])); err != nil {
		t.Fatalf("reloaded service RestoreBackup: %v", err)
	}
}

func TestWebDAVBackupKeychainErrorDoesNotDowngradeToPlaintext(t *testing.T) {
	dav := newRecordingDAV("alice", "s3cret-dav-pw")
	h, _ := encryptedWebDAVHarness(t, dav)

	ks := newGatedSecrets()
	ks.m[webdavSecretKey] = "s3cret-dav-pw"
	close(ks.gate)
	h.s.cs.secrets = ks
	// Prime WebDAV password read while keychain works.
	if _, err := h.s.loadPassword(); err != nil {
		t.Fatal(err)
	}
	// Now simulate keychain error when reading backup key.
	ks.fail(errors.New("keychain locked"), nil)
	if err := h.s.BackupNow(); err == nil {
		t.Fatal("BackupNow succeeded despite keychain read error on backup key")
	}
	if got := dav.names(); len(got) != 0 {
		t.Fatalf("BackupNow downgraded to plaintext upload: %q", got)
	}
}

func TestWebDAVBackupSizeLimits(t *testing.T) {
	// 1. Download larger than maxBackupBytes (16 MiB) is rejected by webdavClient.get.
	oversized := bytes.Repeat([]byte("A"), maxBackupBytes+1024)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(oversized)
	}))
	t.Cleanup(srv.Close)

	c, err := newWebDAVClient(srv.URL, "", "", srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.get(context.Background(), "huge.enc"); err == nil {
		t.Fatal("webdavClient.get accepted payload > maxBackupBytes")
	}

	// 2. Decrypted/plaintext YAML larger than maxImportBytes (8 MiB) is rejected by importSettingsBytes / RestoreBackup.
	h := newHarness(t, nil)
	hugePlain := bytes.Repeat([]byte("x"), maxImportBytes+1)
	if _, err := h.s.importSettingsBytes("huge.yaml", hugePlain); err == nil {
		t.Fatal("importSettingsBytes accepted payload > maxImportBytes")
	}

	// Also verify an encrypted backup whose decrypted plaintext exceeds 8 MiB is rejected on RestoreBackup.
	dav := newRecordingDAV("alice", "s3cret-dav-pw")
	h2, _ := encryptedWebDAVHarness(t, dav)
	const pass = "size-limit-passphrase"
	if err := h2.s.SetWebDAVBackupPassphrase(pass); err != nil {
		t.Fatal(err)
	}
	masterKey, masterSalt, ok, err := h2.s.loadBackupKey(true)
	if err != nil || !ok {
		t.Fatalf("loadBackupKey: ok=%v err=%v", ok, err)
	}
	// ~8.1 MiB plaintext -> ~10.8 MiB base64 JSON envelope (< 16 MiB download limit, > 8 MiB plaintext limit).
	sealedHuge, err := syncfile.SealBackupEnvelope(hugePlain, masterKey, masterSalt)
	if err != nil {
		t.Fatal(err)
	}
	dav.mu.Lock()
	dav.dirs["/dav/lanflow"] = true
	dav.files["/dav/lanflow/lanflow-backup-20261202-120000.enc"] = sealedHuge
	dav.mu.Unlock()
	if _, err := h2.s.RestoreBackup("lanflow-backup-20261202-120000.enc"); err == nil {
		t.Fatal("RestoreBackup accepted decrypted payload > maxImportBytes")
	}
}

func TestWebDAVRedirectPolicy(t *testing.T) {
	// 1. Cross-origin redirect must be rejected and NEVER receive Authorization or body.
	var evilHits int
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		evilHits++
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(evil.Close)

	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, evil.URL+"/steal", http.StatusFound)
	}))
	t.Cleanup(redirector.Close)

	c, err := newWebDAVClient(redirector.URL+"/dav", "alice", "s3cret", redirector.Client())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.get(context.Background(), "lanflow/backup.enc"); err == nil {
		t.Fatal("cross-origin redirect was followed")
	}
	if evilHits != 0 {
		t.Fatalf("evil server received %d request(s) after cross-origin redirect", evilHits)
	}

	// 2. HTTPS -> HTTP downgrade redirect must be rejected.
	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, evil.URL+"/downgrade", http.StatusFound)
	}))
	t.Cleanup(tlsSrv.Close)

	cTLS, err := newWebDAVClient(tlsSrv.URL+"/dav", "alice", "s3cret", tlsSrv.Client())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cTLS.get(context.Background(), "lanflow/backup.enc"); err == nil || !strings.Contains(err.Error(), "HTTPS") {
		t.Fatalf("HTTPS->HTTP downgrade: err = %v", err)
	}
	if evilHits != 0 {
		t.Fatalf("evil server received %d request(s) after HTTPS->HTTP downgrade", evilHits)
	}

	// 3. Same-origin HTTPS -> HTTP downgrade (same host, scheme downgrade) must also be rejected.
	baseHTTPS, _ := url.Parse("https://dav.example.com/dav")
	reqHTTP, _ := http.NewRequest(http.MethodGet, "http://dav.example.com/dav/file", nil)
	if err := checkWebDAVRedirect(baseHTTPS, reqHTTP, nil); err == nil {
		t.Fatal("same-host HTTPS->HTTP downgrade accepted")
	}

	// 4. Same-origin redirect (same scheme + host + port) is allowed.
	sameOriginSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/dav/old" {
			http.Redirect(w, r, "/dav/new", http.StatusFound)
			return
		}
		_, _ = io.WriteString(w, "ok-body")
	}))
	t.Cleanup(sameOriginSrv.Close)

	cSame, err := newWebDAVClient(sameOriginSrv.URL+"/dav", "alice", "s3cret", sameOriginSrv.Client())
	if err != nil {
		t.Fatal(err)
	}
	got, err := cSame.get(context.Background(), "old")
	if err != nil || string(got) != "ok-body" {
		t.Fatalf("same-origin redirect failed: got=%q err=%v", got, err)
	}
}

func TestWebDAVCorruptEncryptedBackupRejected(t *testing.T) {
	dav := newRecordingDAV("alice", "s3cret-dav-pw")
	h, _ := encryptedWebDAVHarness(t, dav)
	if err := h.s.SetWebDAVBackupPassphrase("corrupt-test-passphrase"); err != nil {
		t.Fatal(err)
	}
	dav.mu.Lock()
	dav.dirs["/dav/lanflow"] = true
	dav.files["/dav/lanflow/lanflow-backup-20261203-010203.enc"] = []byte("not-a-valid-envelope")
	dav.mu.Unlock()

	if _, err := h.s.RestoreBackup("lanflow-backup-20261203-010203.enc"); !errors.Is(err, syncfile.ErrBackupCorrupt) {
		t.Fatalf("corrupt .enc: got %v, want ErrBackupCorrupt", err)
	}
}

// TestBackupTellsUnlocked: who hears that a backup begins can look at the
// settings and at the backup at once, while others take the locks of both.
func TestBackupTellsUnlocked(t *testing.T) {
	h := newHarness(t, nil)
	heard := make(chan bool, 1)
	defer h.s.OnChange(func(tp Topic) {
		if tp == TopicSettings {
			st := feat2(h.s)
			free := st.mu.TryLock()
			if free {
				st.mu.Unlock()
			}
			select {
			case heard <- free:
			default:
			}
		}
	})()
	end, ok := h.s.webdavBegin()
	if !ok {
		t.Fatal("busy")
	}
	defer end()
	if _, again := h.s.webdavBegin(); again {
		t.Error("two at once")
	}
	if !<-heard {
		t.Error("told with the lock held")
	}
}
