package app

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"weak"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/syncfile"
)

// WebDAV backup and restore (Settings.WebDAV). A backup is the settings
// export with the subscriptions included (lanflow.yaml, settingsio.go).
// When a backup encryption passphrase is configured, the entire YAML
// document is sealed end-to-end (syncfile.SealBackupEnvelope) and uploaded
// as lanflow-backup-YYYYMMDD-HHMMSS.enc; otherwise it is uploaded as
// lanflow-backup-YYYYMMDD-HHMMSS.yaml (backups of earlier versions end in
// .json and still restore). Restore downloads, decrypts in memory when
// encrypted (never writing plaintext secrets to disk), and imports through
// importSettingsBytes so every part is validated like a manual import.
// Both the WebDAV password and the derived backup master key are in the
// SecretStore of the service (secretStore) and, where the system has no
// keychain, obfuscated in a 0600 file of the data directory.

const (
	backupPrefix          = "lanflow-backup-"
	backupSuffixEnc       = ".enc"
	backupSuffix          = ".yaml"
	backupSuffixJSON      = ".json" // backups of earlier versions
	backupTimeLayout      = "20060102-150405"
	webdavSecretKey       = "webdav-password"
	webdavSecretFile      = "webdav.secret"
	webdavBackupKeySecret = "webdav-backup-key"
	webdavBackupKeyFile   = "webdav-backup.key"
	autoBackupRetry       = time.Hour // wait between failed automatic attempts
)

// SecretStore keeps small secrets in the system's credential store.
// main sets Secrets to MyGo's keychain module; nil (tests, or a build
// without it) means the file fallback. Get returns ErrSecretNotFound for
// a key never set, and an error for which errors.Is(err,
// errors.ErrUnsupported) holds where the system has no store.
//
// None of the three makes the system ask the user. What it would ask about is
// ErrSecretLocked, and Set leaves an entry alone that Get cannot read
// (keychain.go; SecretAsker for a click of the user). Where the system does ask,
// the service has the local vault key alone in it, and the rest in a file
// (localsecrets.go).
type SecretStore interface {
	Get(key string) ([]byte, error)
	Set(key string, value []byte) error
	Delete(key string) error
}

// Secrets is the credential store the service uses; see SecretStore.
var Secrets SecretStore

// ErrSecretNotFound is what SecretStore.Get returns for a missing key.
var ErrSecretNotFound = errors.New("secret not found")

// ---- password storage ----

// webdavSlot is where the password is kept (configsecrets.go).
func (s *Service) webdavSlot() *secretSlot {
	return s.cs.webdavPW.init(webdavSecretKey, webdavSecretFile)
}

// backupKeySlots associates each live Service with its WebDAV E2E backup key
// secretSlot without retaining the Service (cleaned up on GC via AddCleanup).
var backupKeySlots sync.Map // weak.Pointer[Service] → *secretSlot

// webdavBackupKeySlot is where the derived {masterSalt, masterKey} JSON is
// kept (NEVER the raw passphrase).
func (s *Service) webdavBackupKeySlot() *secretSlot {
	wp := weak.Make(s)
	if v, ok := backupKeySlots.Load(wp); ok {
		return v.(*secretSlot)
	}
	sl := (&secretSlot{}).init(webdavBackupKeySecret, webdavBackupKeyFile)
	if actual, loaded := backupKeySlots.LoadOrStore(wp, sl); loaded {
		return actual.(*secretSlot)
	}
	runtime.AddCleanup(s, func(k weak.Pointer[Service]) {
		backupKeySlots.Delete(k)
	}, wp)
	return sl
}

// loadBackupKey reads the stored {masterSalt, masterKey} from the keychain
// (or 0600 file fallback). ok is false when no backup passphrase is set.
func (s *Service) loadBackupKey(user bool) (masterKey, masterSalt []byte, ok bool, err error) {
	raw, err := s.readSecret(s.webdavBackupKeySlot(), user)
	if err != nil && user {
		err = s.authNeeded(err)
	}
	if err != nil {
		return nil, nil, false, err
	}
	if raw == "" {
		return nil, nil, false, s.secretLost(s.webdavBackupKeySlot())
	}
	var sk storedKey
	if err := json.Unmarshal([]byte(raw), &sk); err != nil || sk.Salt == "" || sk.Key == "" {
		return nil, nil, false, syncfile.ErrBackupCorrupt
	}
	masterSalt, err = base64.StdEncoding.DecodeString(sk.Salt)
	if err != nil || len(masterSalt) < 16 {
		return nil, nil, false, syncfile.ErrBackupCorrupt
	}
	masterKey, err = base64.StdEncoding.DecodeString(sk.Key)
	if err != nil || len(masterKey) != 32 {
		return nil, nil, false, syncfile.ErrBackupCorrupt
	}
	return masterKey, masterSalt, true, nil
}

// SetWebDAVBackupPassphrase implements API.SetWebDAVBackupPassphrase:
// derives a master key with Argon2id and stores {masterSalt, masterKey}
// (never the raw passphrase) in the keychain/secret slot. "" clears it.
func (s *Service) SetWebDAVBackupPassphrase(passphrase string) (err error) {
	op := "set webdav backup passphrase"
	if passphrase == "" {
		op = "clear webdav backup passphrase"
	}
	defer func() { s.logOp(op, err) }()
	if passphrase == "" {
		if err := s.writeSecret(s.webdavBackupKeySlot(), ""); err != nil {
			return s.authNeeded(err)
		}
		s.em.emit(TopicSettings)
		return nil
	}
	if err := s.needKeyFor(webdavBackupKeySecret, passphrase); err != nil {
		return err
	}
	masterKey, masterSalt, err := syncfile.NewBackupMasterKey(passphrase)
	if err != nil {
		return err
	}
	defer clear(masterKey)
	data, err := json.Marshal(storedKey{
		Salt: base64.StdEncoding.EncodeToString(masterSalt),
		Key:  base64.StdEncoding.EncodeToString(masterKey),
	})
	if err != nil {
		return err
	}
	if err := s.writeSecret(s.webdavBackupKeySlot(), string(data)); err != nil {
		return s.authNeeded(err)
	}
	s.keyEntered()
	s.em.emit(TopicSettings)
	return nil
}

// HasWebDAVBackupPassphrase implements API.HasWebDAVBackupPassphrase (cheap
// read from the secret slot cache; triggers a lazy background read once).
func (s *Service) HasWebDAVBackupPassphrase() bool {
	has, _ := s.peekSecret(s.webdavBackupKeySlot())
	return has
}

// loadPassword returns the password, reading it once: from the keychain,
// or the file fallback when the system has no keychain. It is for
// automatic work: a read the keychain refused a moment ago is not tried
// again (secretRetry).
func (s *Service) loadPassword() (string, error) {
	return s.readSecret(s.webdavSlot(), false)
}

// enterPassword stores the password the user entered; one from the sync file
// that is due no longer is.
func (s *Service) enterPassword(pw string) error {
	s.cs.davMu.Lock()
	defer s.cs.davMu.Unlock()
	if err := s.writeSecret(s.webdavSlot(), pw); err != nil {
		return err
	}
	s.cs.davSaves.Add(1)
	if s.sealOn() || !s.sealPrimed() {
		s.forgetAgreed() // the sync file has it, or may: this side changed
	} else {
		s.noteGoneChanged() // one that is gone may come back with a passphrase, and another
	}
	s.setWebDAVDue("", "")
	return nil
}

// SetWebDAVPassword implements API.SetWebDAVPassword: "" removes it.
func (s *Service) SetWebDAVPassword(pw string) (err error) {
	defer func() { s.logOp("set webdav password", err) }()
	if err := s.needKeyFor(webdavSecretKey, pw); err != nil {
		return err
	}
	if err := s.enterPassword(pw); err != nil {
		return s.authNeeded(err)
	}
	s.keyEntered()
	s.confirmWebDAVOrigin() // entered on this machine, for the server set here
	s.em.emit(TopicSettings)
	return nil
}

// ---- file fallback for secrets (no system keychain) ----
//
// A secret kept in a file of the data directory is sealed with AES-256-GCM
// as prefix ‖ base64(salt16 ‖ nonce12 ‖ ciphertext). v3 (the only format
// written) derives the key from this installation's random key
// (<data directory>/secret.key) together with machine entropy, so the file
// alone cannot be opened from public facts about the machine. v2 (machine
// entropy only) and v1 (XOR) files are still read and are rewritten as v3
// (configsecrets.go fetchSecret).

const (
	fallbackSecretV2Prefix = "lfsec:v2:"
	fallbackSecretV2Info   = "lanflow-fallback-secret/v2"
	fallbackSecretV3Prefix = "lfsec:v3:"
	fallbackSecretV3Info   = "lanflow-fallback-secret/v3"
	fallbackSecretV2Salt   = 16 // the v3 layout is the same
	fallbackSecretV2Nonce  = 12

	installKeyFile = "secret.key" // this installation's random key, data directory
	installKeySize = 32
)

// obfuscate encrypts pw in the v2 format with no data directory (tests).
func obfuscate(pw string) string {
	return obfuscateWithDir("", pw)
}

// deobfuscate reverses obfuscate (v2 AES-256-GCM or legacy v1 XOR); "" for
// anything unreadable or failing authentication.
func deobfuscate(s string) string {
	return deobfuscateWithDir("", s)
}

// obfuscateWithDir encrypts pw in the v2 format: AES-256-GCM under a key
// derived via HKDF-SHA256 over machine/user/dataDir-scoped entropy and a
// random 16B salt. Nothing writes v2 any more; it stays for reading old
// files and for tests that make them.
func obfuscateWithDir(dataDir, pw string) string {
	out, err := sealFallbackSecret(fallbackSecretV2Prefix, dataDir, pw, func(salt []byte) ([]byte, error) {
		return deriveFallbackSecretKey(dataDir, salt)
	})
	if err != nil {
		return ""
	}
	return out
}

// deobfuscateWithDir decrypts a v2 fallback secret bound to dataDir, or a
// legacy v1 XOR one. Returns "" if unreadable, if GCM authentication
// fails, or for a v3 secret (openFallbackSecret reads those).
func deobfuscateWithDir(dataDir, s string) string {
	if strings.HasPrefix(s, fallbackSecretV3Prefix) {
		return ""
	}
	if b64, ok := strings.CutPrefix(s, fallbackSecretV2Prefix); ok {
		plain, _ := openFallbackSealed(b64, dataDir, func(salt []byte) ([]byte, error) {
			return deriveFallbackSecretKey(dataDir, salt)
		})
		return plain
	}
	// Legacy v1 format: base64(nonce[16] || xorStream(nonce, pw)).
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(raw) < 16 {
		return ""
	}
	return string(xorStream(raw[:16], raw[16:]))
}

// obfuscateV1 produces the legacy v1 XOR format (retained for backward-compat tests).
func obfuscateV1(pw string) string {
	nonce := make([]byte, 16)
	_, _ = rand.Read(nonce)
	return base64.StdEncoding.EncodeToString(append(nonce, xorStream(nonce, []byte(pw))...))
}

// encryptFallbackSecretV3 seals pw in the v3 format with installKey.
func encryptFallbackSecretV3(dataDir string, installKey []byte, pw string) (string, error) {
	return sealFallbackSecret(fallbackSecretV3Prefix, dataDir, pw, func(salt []byte) ([]byte, error) {
		return deriveFallbackSecretKeyV3(dataDir, installKey, salt)
	})
}

// decryptFallbackSecretV3 opens a v3 secret (prefix included) with
// installKey; ok is false when it is malformed or fails authentication.
func decryptFallbackSecretV3(dataDir string, installKey []byte, s string) (string, bool) {
	b64, ok := strings.CutPrefix(s, fallbackSecretV3Prefix)
	if !ok {
		return "", false
	}
	return openFallbackSealed(b64, dataDir, func(salt []byte) ([]byte, error) {
		return deriveFallbackSecretKeyV3(dataDir, installKey, salt)
	})
}

// sealFallbackSecret is the v2/v3 layout: prefix ‖ base64(salt ‖ nonce ‖
// GCM(key(salt), pw, AAD)).
func sealFallbackSecret(prefix, dataDir, pw string, derive func(salt []byte) ([]byte, error)) (string, error) {
	salt := make([]byte, fallbackSecretV2Salt)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	nonce := make([]byte, fallbackSecretV2Nonce)
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	key, err := derive(salt)
	if err != nil {
		return "", err
	}
	defer clear(key)
	aead, err := fallbackAEAD(key)
	if err != nil {
		return "", err
	}
	ct := aead.Seal(nil, nonce, []byte(pw), fallbackSecretAAD(dataDir))
	raw := make([]byte, 0, len(salt)+len(nonce)+len(ct))
	raw = append(raw, salt...)
	raw = append(raw, nonce...)
	raw = append(raw, ct...)
	return prefix + base64.StdEncoding.EncodeToString(raw), nil
}

// openFallbackSealed reverses sealFallbackSecret for the part after the prefix.
func openFallbackSealed(b64, dataDir string, derive func(salt []byte) ([]byte, error)) (string, bool) {
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(raw) < fallbackSecretV2Salt+fallbackSecretV2Nonce+16 {
		return "", false
	}
	salt := raw[:fallbackSecretV2Salt]
	nonce := raw[fallbackSecretV2Salt : fallbackSecretV2Salt+fallbackSecretV2Nonce]
	ct := raw[fallbackSecretV2Salt+fallbackSecretV2Nonce:]
	key, err := derive(salt)
	if err != nil {
		return "", false
	}
	defer clear(key)
	aead, err := fallbackAEAD(key)
	if err != nil {
		return "", false
	}
	plain, err := aead.Open(nil, nonce, ct, fallbackSecretAAD(dataDir))
	if err != nil {
		return "", false
	}
	return string(plain), true
}

func fallbackAEAD(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// fallbackSecretAAD is the associated data of both v2 and v3.
func fallbackSecretAAD(dataDir string) []byte {
	if dataDir == "" {
		return []byte(fallbackSecretV2Info)
	}
	return []byte(fallbackSecretV2Info + ":" + filepath.Clean(dataDir))
}

func deriveFallbackSecretKey(dataDir string, salt []byte) ([]byte, error) {
	ikm := fallbackMachineEntropy(dataDir)
	defer clear(ikm)
	return hkdf.Key(sha256.New, ikm, salt, fallbackSecretV2Info, 32)
}

// deriveFallbackSecretKeyV3 is HKDF-SHA256(installKey ‖ machine entropy,
// salt, "lanflow-fallback-secret/v3").
func deriveFallbackSecretKeyV3(dataDir string, installKey, salt []byte) ([]byte, error) {
	if len(installKey) != installKeySize {
		return nil, errors.New("install key has invalid length")
	}
	ent := fallbackMachineEntropy(dataDir)
	defer clear(ent)
	ikm := make([]byte, 0, len(installKey)+len(ent))
	ikm = append(ikm, installKey...)
	ikm = append(ikm, ent...)
	defer clear(ikm)
	return hkdf.Key(sha256.New, ikm, salt, fallbackSecretV3Info, 32)
}

// installKeyMu serializes creating secret.key: two slots writing their
// first v3 file at once must not each create a different key.
var installKeyMu sync.Mutex

// readInstallKey reads dataDir's secret.key; an error satisfying
// os.IsNotExist when there is none. A group- or world-accessible file is
// narrowed to 0600 first (POSIX).
func readInstallKey(dataDir string) ([]byte, error) {
	path := filepath.Join(dataDir, installKeyFile)
	_ = restrictSecretFile(path) // best effort; the read below still works
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) != installKeySize {
		clear(data)
		return nil, fmt.Errorf("%s: %d bytes, want %d", installKeyFile, len(data), installKeySize)
	}
	return data, nil
}

// loadOrCreateInstallKey returns dataDir's secret.key, creating it (32
// random bytes, 0600, written atomically) when there is none.
func loadOrCreateInstallKey(dataDir string) ([]byte, error) {
	installKeyMu.Lock()
	defer installKeyMu.Unlock()
	key, err := readInstallKey(dataDir)
	if err == nil || !os.IsNotExist(err) {
		return key, err
	}
	key = make([]byte, installKeySize)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	if err := writeFileAtomic(filepath.Join(dataDir, installKeyFile), key, 0o600); err != nil {
		clear(key)
		return nil, err
	}
	return key, nil
}

// restrictSecretFile narrows a secret file that the group or other users
// can access to 0600 (POSIX only; Windows has no such modes). It returns
// the error of a chmod that failed; a missing file is not an error.
func restrictSecretFile(path string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	st, err := os.Stat(path)
	if err != nil || st.Mode().Perm()&0o077 == 0 {
		return nil
	}
	return os.Chmod(path, 0o600)
}

func fallbackMachineEntropy(dataDir string) []byte {
	var buf bytes.Buffer
	appendPart := func(k, v string) {
		var lenBuf [4]byte
		binary.BigEndian.PutUint32(lenBuf[:], uint32(len(k)))
		buf.Write(lenBuf[:])
		buf.WriteString(k)
		binary.BigEndian.PutUint32(lenBuf[:], uint32(len(v)))
		buf.Write(lenBuf[:])
		buf.WriteString(v)
	}
	if dataDir != "" {
		appendPart("dataDir", filepath.Clean(dataDir))
	}
	if host, err := os.Hostname(); err == nil {
		appendPart("host", host)
	}
	if u, err := user.Current(); err == nil {
		appendPart("uid", u.Uid)
		appendPart("user", u.Username)
		appendPart("home", u.HomeDir)
	} else {
		appendPart("uid", strconv.Itoa(os.Getuid()))
		appendPart("user", os.Getenv("USER"))
	}
	appendPart("os", runtime.GOOS)
	appendPart("arch", runtime.GOARCH)
	if mid := readMachineID(); mid != "" {
		appendPart("machineId", mid)
	}
	return buf.Bytes()
}

func readMachineID() string {
	for _, p := range []string{"/etc/machine-id", "/var/lib/dbus/machine-id"} {
		if data, err := os.ReadFile(p); err == nil {
			if s := strings.TrimSpace(string(data)); s != "" {
				return s
			}
		}
	}
	return ""
}

func xorStream(nonce, data []byte) []byte {
	out := make([]byte, len(data))
	var block [32]byte
	for i := range data {
		if i%32 == 0 {
			block = sha256.Sum256(append(append([]byte("lanflow-webdav:"), nonce...), byte(i/32)))
		}
		out[i] = data[i] ^ block[i%32]
	}
	return out
}

// ---- API ----

// WebDAVInfo implements API.WebDAVInfo (cheap read: the password comes
// from the cache, read in the background the first time; peekSecret).
func (s *Service) WebDAVInfo() model.WebDAVInfo {
	s.mu.Lock()
	last := s.state.settings.WebDAV.LastBackupAt
	s.mu.Unlock()
	has, kind := s.peekSecret(s.webdavSlot())
	hasBackupKey, _ := s.peekSecret(s.webdavBackupKeySlot())
	st := feat2(s)
	st.mu.Lock()
	defer st.mu.Unlock()
	return model.WebDAVInfo{
		PasswordStore:       kind,
		HasPassword:         has,
		HasBackupPassphrase: hasBackupKey,
		Busy:                st.busy,
		LastBackupAt:        last,
		LastError:           st.lastError,
	}
}

// webdavDir returns the remote directory of set.
func webdavDir(set model.WebDAVSettings) string {
	d := strings.Trim(strings.TrimSpace(set.Dir), "/")
	if d == "" {
		d = model.WebDAVDefaultDir
	}
	return d
}

// webdavClient builds the client for the current settings. user says the
// user asked for the operation on this machine: the password is then read
// even after a recent refusal (secretRetry), and the server set here
// counts as confirmed for automatic backups (confirmWebDAVOrigin).
func (s *Service) webdavClient(user bool) (*webdavClient, model.WebDAVSettings, error) {
	s.mu.Lock()
	set := s.state.settings.WebDAV
	running := s.state.st.Core == model.CoreRunning
	port := s.state.settings.MixedPort
	s.mu.Unlock()
	if strings.TrimSpace(set.URL) == "" {
		return nil, set, errors.New(i18n.T("请先填写 WebDAV 服务器地址。"))
	}
	if _, err := newWebDAVClient(set.URL, set.User, "", nil); err != nil {
		return nil, set, err // before the keychain is asked for anything
	}
	pw, err := s.readSecret(s.webdavSlot(), user)
	if err == nil {
		err = s.secretLost(s.webdavSlot())
	}
	if err != nil && user {
		_, _ = s.readSecret(s.webdavBackupKeySlot(), true) // for the user to be asked about both at once
		err = s.authNeeded(err)
	}
	if err != nil {
		return nil, set, err
	}
	// The server may only be reachable through the proxy (or only
	// directly); go through the running core like the other downloads,
	// which honours the rules, and directly without one.
	hc := s.d.httpDirect(webdavTimeout)
	if running {
		hc = s.d.httpVia(port, webdavTimeout)
	}
	c, err := newWebDAVClient(set.URL, set.User, pw, hc)
	if err != nil {
		return nil, set, err
	}
	c.failed = func(err error) error { return s.localNetwork(err, set.URL, running) }
	if user {
		s.confirmWebDAVOrigin()
	}
	return c, set, nil
}

// ---- the server the password belongs to ----

// The WebDAV address, user and schedule travel with configuration sync
// and with imported files; the password stays on this machine (or comes
// sealed). Whoever can write the sync file could therefore point the
// address at a server of their own and turn the automatic backup on, and
// this machine would send them the password and a backup with every
// subscription link. So the password is tied to the server it was set up
// for: the scheme and host the user last confirmed on this machine, by
// saving the address here, entering the password, or running a test,
// backup, listing or restore by hand. While the address in the settings
// names another server (it arrived through sync or an import), automatic
// backups wait; WebDAVInfo.LastError says so.

const webdavOriginFile = "webdav.origin" // the confirmed scheme://host, in the data directory

// webdavOriginState caches webdavOriginFile.
type webdavOriginState struct {
	mu       sync.Mutex
	loaded   bool
	known    bool   // the file exists: an origin ("" = none) was confirmed
	origin   string // the confirmed origin
	notified string // the unconfirmed origin a notice was shown for
}

// webdavOrigin is the scheme://host[:port] of a WebDAV address, "" when
// it is empty or invalid.
func webdavOrigin(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return ""
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host)
}

func (s *Service) webdavOriginPath() string { return filepath.Join(s.opt.DataDir, webdavOriginFile) }

// confirmedOriginLocked reads the confirmed origin once; o.mu held.
func (s *Service) confirmedOriginLocked(o *webdavOriginState) {
	if o.loaded {
		return
	}
	o.loaded = true
	if data, err := os.ReadFile(s.webdavOriginPath()); err == nil {
		o.known, o.origin = true, strings.TrimSpace(string(data))
	}
}

// setWebDAVOrigin records origin as confirmed on this machine.
func (s *Service) setWebDAVOrigin(origin string) {
	o := &s.cs.origin
	o.mu.Lock()
	s.confirmedOriginLocked(o)
	same := o.known && o.origin == origin
	o.known, o.origin, o.notified = true, origin, ""
	o.mu.Unlock()
	s.Settle(UntilBackupAllowed)
	if same {
		return
	}
	if err := writeFileAtomic(s.webdavOriginPath(), []byte(origin+"\n"), 0o600); err != nil {
		s.alog.Warnf("webdav: remember the confirmed server: %v", err)
	}
	st := feat2(s)
	st.mu.Lock()
	if st.lastError == errWebDAVUnconfirmed.Error() {
		st.lastError = ""
	}
	st.mu.Unlock()
}

// confirmWebDAVOrigin records the server of the current settings as the
// one the user confirmed here.
func (s *Service) confirmWebDAVOrigin() {
	s.mu.Lock()
	raw := s.state.settings.WebDAV.URL
	s.mu.Unlock()
	s.setWebDAVOrigin(webdavOrigin(raw))
}

// adoptWebDAVOrigin records the current server when none was recorded
// yet: settings from before this record existed are the user's own. It
// runs before settings from a sync file or an import are applied, so what
// they bring is compared with what was here.
func (s *Service) adoptWebDAVOrigin() {
	o := &s.cs.origin
	o.mu.Lock()
	s.confirmedOriginLocked(o)
	known := o.known
	o.mu.Unlock()
	if !known {
		s.confirmWebDAVOrigin()
	}
}

// webdavOriginConfirmed reports whether set's server is the confirmed one.
func (s *Service) webdavOriginConfirmed(set model.WebDAVSettings) bool {
	s.adoptWebDAVOrigin()
	o := &s.cs.origin
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.origin == webdavOrigin(set.URL)
}

var errWebDAVUnconfirmed = i18n.Error("WebDAV 服务器地址是通过配置同步或导入更改的，自动备份已暂停。请在「设置 › 同步 › 备份与同步」中确认地址无误后，点一次「测试连接」或「立即备份」，自动备份即恢复。")

// begin marks the backup state busy; it returns false when another
// operation runs.
func (s *Service) webdavBegin() (func(), bool) {
	st := feat2(s)
	st.mu.Lock()
	was := st.busy
	st.busy = true
	st.mu.Unlock()
	if was {
		return nil, false
	}
	s.em.emit(TopicSettings) // with mu free: who hears of it looks at the state
	return func() {
		st.mu.Lock()
		st.busy = false
		st.mu.Unlock()
		s.em.emit(TopicSettings)
	}, true
}

var errWebDAVBusy = i18n.Error("正在进行其他备份操作，请稍候。")

// TestWebDAV implements API.TestWebDAV: connects, signs in and makes sure
// the remote directory exists (creating it).
func (s *Service) TestWebDAV() (err error) {
	defer func() { s.logOp("test webdav", err) }()
	c, set, err := s.webdavClient(true)
	if err != nil {
		return err
	}
	done, ok := s.webdavBegin()
	if !ok {
		return errWebDAVBusy
	}
	defer done()
	ctx, cancel := s.webdavCtx()
	defer cancel()
	if err := c.mkcol(ctx, webdavDir(set)); err != nil {
		return err
	}
	found, err := c.stat(ctx, webdavDir(set)+"/")
	if err != nil {
		return err
	}
	if !found {
		return errors.New(i18n.T("目录创建后仍不可见，服务器可能不支持 WebDAV。"))
	}
	return nil
}

func (s *Service) webdavCtx() (context.Context, context.CancelFunc) {
	return s.svcCtx(5 * time.Minute)
}

// backupDocument is a backup: the export with the subscription links. One
// without the secrets that cannot be read would push a complete one out.
func (s *Service) backupDocument() ([]byte, error) {
	if err := s.configLocked(); err != nil {
		return nil, err
	}
	return s.encodeExport(true), nil
}

// backupName is the file name of a plaintext backup taken at t.
func backupName(t time.Time) string {
	return backupPrefix + t.Format(backupTimeLayout) + backupSuffix
}

// backupFileName is the file name of a backup taken at t (.enc when encrypted).
func backupFileName(t time.Time, encrypted bool) string {
	if encrypted {
		return backupPrefix + t.Format(backupTimeLayout) + backupSuffixEnc
	}
	return backupName(t)
}

// isBackupName reports whether name is one of ours (.enc, .yaml, or .json
// from earlier versions).
func isBackupName(name string) bool {
	return backupStem(name) != ""
}

// isEncryptedBackupName reports whether name is an encrypted backup (.enc).
func isEncryptedBackupName(name string) bool {
	return isBackupName(name) && strings.HasSuffix(name, backupSuffixEnc)
}

// backupStem returns the time part of a backup name, "" for other names.
// The time part must be a time: RestoreBackup and DeleteBackup take the
// name from the caller (ctl and MCP reach them too) and build a local
// path and a server path from it, so nothing like "../" may pass.
func backupStem(name string) string {
	if strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
		return ""
	}
	for _, suf := range []string{backupSuffixEnc, backupSuffix, backupSuffixJSON} {
		stem, ok := strings.CutSuffix(name, suf)
		if !ok {
			continue
		}
		if stem, ok = strings.CutPrefix(stem, backupPrefix); !ok || len(stem) != len(backupTimeLayout) {
			continue
		}
		if _, err := time.Parse(backupTimeLayout, stem); err == nil {
			return stem
		}
	}
	return ""
}

// BackupNow implements API.BackupNow.
func (s *Service) BackupNow() error { return s.backup(false) }

// backup uploads one backup and prunes old ones; auto marks the
// scheduler's runs for the log and the error memory.
func (s *Service) backup(auto bool) (err error) {
	what := "backup"
	if auto {
		what = "automatic backup"
	}
	defer func() {
		s.logOp(what, err)
		if err == nil {
			s.Settle(UntilBackedUp)
		}
		if auto {
			st := feat2(s)
			st.mu.Lock()
			st.lastError = ""
			if err != nil {
				st.lastError = err.Error()
			}
			st.mu.Unlock()
		}
	}()
	c, set, err := s.webdavClient(!auto)
	if err != nil {
		return err
	}
	masterKey, masterSalt, encrypted, err := s.loadBackupKey(!auto)
	if err != nil {
		return err
	}
	defer clear(masterKey)
	done, ok := s.webdavBegin()
	if !ok {
		return errWebDAVBusy
	}
	defer done()
	data, err := s.backupDocument()
	if err != nil {
		return err
	}
	contentType := "application/yaml; charset=utf-8"
	if encrypted {
		sealed, err := syncfile.SealBackupEnvelope(data, masterKey, masterSalt)
		clear(data)
		if err != nil {
			return fmt.Errorf(i18n.T("加密备份失败：%v"), err)
		}
		data = sealed
		contentType = "application/octet-stream"
	}
	ctx, cancel := s.webdavCtx()
	defer cancel()
	dir := webdavDir(set)
	if err := c.mkcol(ctx, dir); err != nil {
		return err
	}
	name := backupFileName(s.d.now(), encrypted)
	if err := c.put(ctx, dir+"/"+name, data, contentType); errors.Is(err, ErrLocalNetwork) {
		return err // says it all, as mkcol's does
	} else if err != nil {
		return fmt.Errorf(i18n.T("上传备份失败：%v"), err)
	}
	s.alog.Infof("webdav: uploaded %s (%d bytes)", name, len(data))

	serr := s.updateSettings(func(set *model.Settings) { set.WebDAV.LastBackupAt = s.d.now() })
	s.em.emit(TopicSettings)
	if serr != nil {
		s.alog.Errorf("webdav: remember backup time: %v", serr)
	}

	if set.Keep > 0 {
		if n, err := s.prune(ctx, c, dir, set.Keep); err != nil {
			s.alog.Warnf("webdav: pruning old backups: %v", err)
		} else if n > 0 {
			s.alog.Infof("webdav: pruned %d old backup(s), keeping %d", n, set.Keep)
		}
	}
	return nil
}

// prune deletes the backups beyond the newest keep; it returns how many.
func (s *Service) prune(ctx context.Context, c *webdavClient, dir string, keep int) (int, error) {
	entries, err := c.list(ctx, dir)
	if err != nil {
		return 0, err
	}
	var names []string
	for _, e := range entries {
		if !e.Dir && isBackupName(e.Name) {
			names = append(names, e.Name)
		}
	}
	sort.SliceStable(names, func(i, j int) bool { return backupStem(names[i]) > backupStem(names[j]) }) // newest first (the name carries the time)
	n := 0
	for _, name := range names[min(keep, len(names)):] {
		if err := c.delete(ctx, dir+"/"+name); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// ListBackups implements API.ListBackups: newest first.
func (s *Service) ListBackups() (out []model.WebDAVBackup, err error) {
	defer func() { s.logOp("list backups", err) }()
	c, set, err := s.webdavClient(true)
	if err != nil {
		return nil, err
	}
	ctx, cancel := s.webdavCtx()
	defer cancel()
	dir := webdavDir(set)
	found, err := c.stat(ctx, dir+"/")
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, nil // nothing backed up yet
	}
	entries, err := c.list(ctx, dir)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if e.Dir || !isBackupName(e.Name) {
			continue
		}
		b := model.WebDAVBackup{
			Name:      e.Name,
			Size:      e.Size,
			Modified:  e.Modified,
			Encrypted: strings.HasSuffix(e.Name, backupSuffixEnc),
		}
		if t, err := time.ParseInLocation(backupTimeLayout, backupStem(e.Name), time.Local); err == nil {
			b.Modified = t
		}
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool { return backupStem(out[i].Name) > backupStem(out[j].Name) })
	return out, nil
}

// RestoreBackup implements API.RestoreBackup: download, decrypt in memory
// using the stored backup key when encrypted, and import directly without
// writing plaintext secrets to disk.
func (s *Service) RestoreBackup(name string) (summary string, err error) {
	return s.restoreBackup(name, "")
}

// RestoreBackupWithPassphrase implements API.RestoreBackupWithPassphrase:
// like RestoreBackup, using passphrase to decrypt an encrypted backup (e.g.,
// when restoring on another device).
func (s *Service) RestoreBackupWithPassphrase(name, passphrase string) (summary string, err error) {
	return s.restoreBackup(name, passphrase)
}

func (s *Service) restoreBackup(name, passphrase string) (summary string, err error) {
	defer func() { s.logOp("restore backup "+name, err) }()
	if !isBackupName(name) {
		return "", errors.New(i18n.T("不是 Lanflow 的备份文件名。"))
	}
	c, set, err := s.webdavClient(true)
	if err != nil {
		return "", err
	}
	done, ok := s.webdavBegin()
	if !ok {
		return "", errWebDAVBusy
	}
	defer done()
	ctx, cancel := s.webdavCtx()
	defer cancel()
	data, err := c.get(ctx, webdavDir(set)+"/"+name)
	if err != nil {
		return "", err
	}
	if isEncryptedBackupName(name) || syncfile.IsBackupEnvelope(data) {
		if !syncfile.IsBackupEnvelope(data) {
			return "", syncfile.ErrBackupCorrupt
		}
		envSalt, err := syncfile.PeekBackupEnvelopeSalt(data)
		if err != nil {
			return "", err
		}
		var plain []byte
		if passphrase != "" {
			plain, err = syncfile.OpenBackupEnvelopeWithPassphrase(data, passphrase)
			if err != nil {
				return "", err
			}
		} else {
			masterKey, masterSalt, hasKey, err := s.loadBackupKey(true)
			if err != nil {
				return "", err
			}
			defer clear(masterKey)
			if !hasKey || !bytes.Equal(masterSalt, envSalt) {
				return "", syncfile.ErrBackupPassphraseRequired
			}
			plain, err = syncfile.OpenBackupEnvelopeWithKey(data, masterKey)
			if err != nil {
				return "", err
			}
		}
		defer clear(plain)
		data = plain
	}
	return s.importSettingsBytes(name, data)
}

// DeleteBackup implements API.DeleteBackup.
func (s *Service) DeleteBackup(name string) (err error) {
	defer func() { s.logOp("delete backup "+name, err) }()
	if !isBackupName(name) {
		return errors.New(i18n.T("不是 Lanflow 的备份文件名。"))
	}
	c, set, err := s.webdavClient(true)
	if err != nil {
		return err
	}
	ctx, cancel := s.webdavCtx()
	defer cancel()
	return c.delete(ctx, webdavDir(set)+"/"+name)
}

// ---- scheduler ----

// autoBackupInterval returns the interval of an AutoBackup value, 0 = off.
func autoBackupInterval(v string) time.Duration {
	switch v {
	case model.WebDAVDaily:
		return 24 * time.Hour
	case model.WebDAVWeekly:
		return 7 * 24 * time.Hour
	}
	return 0
}

// autoBackupDue reports whether an automatic backup should run at now.
func autoBackupDue(set model.WebDAVSettings, lastAttempt, now time.Time) bool {
	iv := autoBackupInterval(set.AutoBackup)
	if iv == 0 || strings.TrimSpace(set.URL) == "" {
		return false
	}
	if !lastAttempt.IsZero() && now.Sub(lastAttempt) < autoBackupRetry {
		return false
	}
	return set.LastBackupAt.IsZero() || now.Sub(set.LastBackupAt) >= iv
}

// webdavTick runs from the system watcher (watch.go): it starts an
// automatic backup in the background when one is due. A server that
// arrived through sync or an import waits for the user's confirmation
// first (errWebDAVUnconfirmed).
func (s *Service) webdavTick() {
	s.mu.Lock()
	set := s.state.settings.WebDAV
	s.mu.Unlock()
	if autoBackupInterval(set.AutoBackup) == 0 || strings.TrimSpace(set.URL) == "" {
		return
	}
	confirmed := s.webdavOriginConfirmed(set)
	if confirmed {
		s.Settle(UntilBackupAllowed)
	}
	st := feat2(s)
	st.mu.Lock()
	due := !st.busy && autoBackupDue(set, st.lastAttempt, s.d.now())
	if due && confirmed {
		st.lastAttempt = s.d.now()
	}
	if due && !confirmed {
		st.lastError = errWebDAVUnconfirmed.Error()
	}
	st.mu.Unlock()
	if !due {
		return
	}
	if !confirmed {
		origin := webdavOrigin(set.URL)
		o := &s.cs.origin
		_, stands := s.standing(EvBackupPaused)
		o.mu.Lock()
		first := !stands || o.notified != origin // backups were off meanwhile
		o.notified = origin
		o.mu.Unlock()
		if first {
			s.alog.Warnf("webdav: the server changed to %s through sync or an import; automatic backups wait for a confirmation on this machine", origin)
			s.Raise(NewNotice(EvBackupPaused, i18n.T("自动备份已暂停"), i18n.T("WebDAV 地址变了，需要你确认。")).Because(errWebDAVUnconfirmed).ForCase(origin))
			s.em.emit(TopicSettings)
		}
		return
	}
	if s.pausedForKey() != nil {
		return // that is said once, not as a backup that failed
	}
	s.alog.Infof("webdav: automatic %s backup due", set.AutoBackup)
	s.goBackground(func() {
		switch err := s.backup(true); {
		case errors.Is(err, ErrSecretLocked): // likewise
			if err := s.keyWanted(); err != nil {
				s.skipped(string(perm.Keychain))
			}
		case err != nil:
			s.tellBackupFailed(err)
		}
	})
}

// staleAfter is how long updates or backups may keep failing before the user
// has to be told: most failures are gone by the next try, and what there is
// goes on working.
const staleAfter = 24 * time.Hour

// tellBackupFailed says that an automatic backup failed: with a system
// notification, once, when none has worked for staleAfter.
func (s *Service) tellBackupFailed(err error) {
	ev := EvBackupFailed
	if n, ok := s.standing(EvBackupFailed); ok && s.d.now().Sub(n.Since) >= staleAfter {
		if _, told := s.standing(EvBackupStale); !told {
			ev = EvBackupStale
		}
	}
	s.Raise(NewNotice(ev, i18n.T("WebDAV 备份失败"), "").Because(err))
}
