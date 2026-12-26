package app

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/syncfile"
)

// Secrets sealed with the sync passphrase (docs/config-sync.md 用口令加密
// 链接; the format is syncfile/seal.go). With it on, lanflow.yaml carries
// the subscription links and the WebDAV password as enc:v1: values
// instead of keychain references, so a device whose keychain does not
// have them (Windows ↔ Mac, or a Mac without iCloud Keychain) gets them
// from the file once the user enters the passphrase there.
//
// The passphrase itself is never stored: the key derived from it (with
// the file's salt) goes into this machine's keychain as sync-key, so
// later starts need no passphrase. The file's encryption block is the
// source of truth: whether encryption is on, and which key opens it. A
// key that no longer opens the check value means the passphrase was
// changed on another device, and the user is asked for the new one.
//
// A device without a valid key (locked) still loads everything else; it
// keeps the links it has, and when it rewrites the file it passes the
// sealed values through unchanged so it never drops another device's
// secrets. A value is sealed again only when its plaintext changes: the
// nonce is random, and the canonical writer compares texts.

const syncKeySecret = "sync-key" // keychain key of the derived key

// ErrSyncLocked is what changing the passphrase says on a device that
// cannot open the file's secrets.
var ErrSyncLocked = i18n.Error("请先输入当前的同步口令解锁，再修改口令。")

// ErrSyncPassphraseRequired is returned by ImportConfigFile when the file
// contains secrets sealed with a sync passphrase that this device lacks.
var ErrSyncPassphraseRequired = i18n.Error("配置文件中的订阅链接或密码已用同步口令加密，请输入同步口令以导入。")

// sealState is the encryption state of the sync file; under its own mu
// (a leaf, never held across I/O or the KDF).
type sealState struct {
	mu      sync.Mutex
	primed  bool                  // header read from the file of this run's folder
	header  *syncfile.Encryption  // the file's encryption block, nil = off
	key     []byte                // the derived key, when it opens header
	stale   bool                  // a stored key that does not open header (passphrase changed elsewhere)
	values  map[string]sealedItem // field path → the sealed value in the file and its plaintext
	keyRead bool                  // sync-key read from the keychain this run
	stored  *storedKey            // what the keychain had
	// webdavDue is the WebDAV password of the sync file while this machine
	// could not store it: its own older one must not go into the file for it.
	// That it is due is kept on the disk (syncPersist.WebDAVDue), the password
	// is not: the file has it, and what the file has now counts (primeSeal).
	webdavDue string
}

// sealedItem is one sealed value; plain is "" while it cannot be opened.
type sealedItem struct {
	sealed, plain string
}

// storedKey is the keychain entry: the key and the salt it belongs to.
type storedKey struct {
	Salt string `json:"salt"`
	Key  string `json:"key"` // base64
}

// ---- keychain ----

// readStoredKey reads sync-key once per run (nil when there is none). A read
// that failed is an error, not none: the key may well be there, and the next
// call tries again.
func (s *Service) readStoredKey() (*storedKey, error) {
	ss := &s.cs.seal
	ss.mu.Lock()
	if ss.keyRead {
		k := ss.stored
		ss.mu.Unlock()
		return k, nil
	}
	ss.mu.Unlock()
	var k *storedKey
	var failed error
	if st := s.secretStore(); st != nil {
		v, err := st.Get(syncKeySecret)
		switch {
		case err == nil:
			var sk storedKey
			if json.Unmarshal(v, &sk) == nil && sk.Key != "" {
				k = &sk
			}
		case errors.Is(err, errSecretLost):
			return nil, nil // the passphrase is asked for; not kept, should the key come back
		case !errors.Is(err, ErrSecretNotFound):
			if !errors.Is(err, errors.ErrUnsupported) {
				failed = secretReadError(err)
			}
			s.alog.Warnf("config sync: keychain read %s: %v", syncKeySecret, err)
		}
	}
	ss.mu.Lock()
	defer ss.mu.Unlock()
	if ss.keyRead {
		return ss.stored, nil // stored or removed meanwhile
	}
	if failed != nil {
		return nil, failed
	}
	ss.keyRead, ss.stored = true, k
	return k, nil
}

// saveStoredKey puts the derived key into the keychain.
func (s *Service) saveStoredKey(salt string, key []byte) error {
	st := s.secretStore()
	if st == nil {
		return errors.New(i18n.T("本机没有可用的钥匙串，无法保存同步口令派生的密钥。"))
	}
	sk := storedKey{Salt: salt, Key: base64.StdEncoding.EncodeToString(key)}
	data, _ := json.Marshal(sk)
	if err := st.Set(syncKeySecret, data); err != nil {
		return secretWriteError(err)
	}
	s.keyEntered()
	ss := &s.cs.seal
	ss.mu.Lock()
	ss.keyRead, ss.stored = true, &sk
	ss.mu.Unlock()
	return nil
}

func (s *Service) deleteStoredKey() {
	if st := s.secretStore(); st != nil {
		if err := st.Delete(syncKeySecret); err != nil && !errors.Is(err, ErrSecretNotFound) {
			s.alog.Warnf("config sync: keychain delete %s: %v", syncKeySecret, err)
		}
	}
	ss := &s.cs.seal
	ss.mu.Lock()
	ss.keyRead, ss.stored = true, nil
	ss.mu.Unlock()
}

// ---- state ----

// docKey is this machine's key for one content of the sync file. Whatever
// loads a content takes it once (keyFor) and uses it to the end: with the key
// for one step and without it for another, what did not open would be taken
// for loaded, and this machine's older values written over it.
type docKey struct {
	key   []byte // nil: this machine has none that opens the file
	stale bool   // it has one that does not (the passphrase was changed on another device, or encryption turned off and on again)
}

// keyFor returns this machine's key for doc. With an error nobody knows
// whether it has one: then doc is not loaded, nothing is written, and it is
// tried again.
func (s *Service) keyFor(doc syncfile.Doc) (docKey, error) {
	if doc.Encryption == nil {
		return docKey{}, nil
	}
	sk, err := s.readStoredKey()
	if sk == nil {
		return docKey{}, err
	}
	k, err := base64.StdEncoding.DecodeString(sk.Key)
	if err == nil && sk.Salt == doc.Encryption.Salt && doc.Encryption.Verify(k) {
		return docKey{key: k}, nil
	}
	return docKey{stale: true}, nil
}

// primeSeal takes the encryption state of the sync file's doc: its
// block, its sealed values, and what key, this machine's for doc, opens.
// accepted is false for a content that nobody has let in (fileAccepted): then
// its WebDAV password is not the one that is due, and does not take the place
// of the one this machine saw in the file last.
func (s *Service) primeSeal(doc syncfile.Doc, dk docKey, accepted bool) {
	key, stale := dk.key, dk.stale
	values := map[string]sealedItem{}
	for path, v := range syncfile.SealedValues(doc) {
		it := sealedItem{sealed: v}
		if key != nil {
			if p, err := syncfile.Open(key, path, v); err == nil {
				it.plain = p
			} else {
				s.alog.Warnf("config sync: the sealed value of %s does not open: %v", path, err)
			}
		}
		values[path] = it
	}
	var header *syncfile.Encryption
	if doc.Encryption != nil {
		h := *doc.Encryption
		header = &h
	}
	due, _ := s.webdavDue()
	ss := &s.cs.seal
	ss.mu.Lock()
	if last := ss.values[syncfile.WebDAVPasswordPath]; !accepted && last.sealed != "" &&
		header != nil && ss.header != nil && header.Salt == ss.header.Salt {
		if last.plain == "" && key != nil {
			last.plain, _ = syncfile.Open(key, syncfile.WebDAVPasswordPath, last.sealed)
		}
		values[syncfile.WebDAVPasswordPath] = last
	}
	ss.primed, ss.header, ss.key, ss.stale, ss.values = true, header, key, stale, values
	if pw := values[syncfile.WebDAVPasswordPath].plain; due && accepted && pw != "" && !profile.IsSealed(pw) {
		ss.webdavDue = pw // not the one it had before a restart, or while sync was off
	}
	ss.mu.Unlock()
}

// resetSeal forgets the file's state (sync off, or another folder).
func (s *Service) resetSeal() {
	ss := &s.cs.seal
	ss.mu.Lock()
	ss.primed, ss.header, ss.key, ss.stale, ss.values = false, nil, nil, false, nil
	ss.mu.Unlock()
}

// sealOn reports whether the sync file is sealed.
func (s *Service) sealOn() bool {
	ss := &s.cs.seal
	ss.mu.Lock()
	defer ss.mu.Unlock()
	return ss.header != nil
}

// sealKey returns this machine's key for the sync file's encryption, nil
// when it is not sealed or this machine is locked.
func (s *Service) sealKey() []byte {
	ss := &s.cs.seal
	ss.mu.Lock()
	defer ss.mu.Unlock()
	if ss.header == nil {
		return nil
	}
	return ss.key
}

// sealPrimed reports whether the file's encryption state is known.
func (s *Service) sealPrimed() bool {
	ss := &s.cs.seal
	ss.mu.Lock()
	defer ss.mu.Unlock()
	return ss.primed
}

// unsealDocWithKey returns doc with the sealed values key opens replaced by
// their plaintext and the others by "" (the local value stays, as for a
// keychain reference this machine lacks), and the WebDAV password it opened.
// Without a key it opens nothing.
func unsealDocWithKey(doc syncfile.Doc, key []byte) (out syncfile.Doc, webdav string) {
	open := func(path, v string) string {
		if key == nil {
			return ""
		}
		p, err := syncfile.Open(key, path, v)
		if err != nil || profile.IsSealed(p) { // the latter: as in resolveRef
			return ""
		}
		return p
	}
	out = doc
	out.Subscriptions = append([]syncfile.Subscription(nil), doc.Subscriptions...)
	for i, sub := range out.Subscriptions {
		if syncfile.IsSealed(sub.URL) {
			out.Subscriptions[i].URL = open(syncfile.SubscriptionPath(sub.ID), sub.URL)
		}
	}
	out.ManualNodes = append([]syncfile.ManualNode(nil), doc.ManualNodes...)
	for i := range out.ManualNodes {
		n := &out.ManualNodes[i]
		for _, f := range syncfile.ManualNodeSecretFields {
			p := n.SecretFieldPtr(f)
			if p == nil || !syncfile.IsSealed(*p) {
				continue
			}
			if opened := open(syncfile.ManualNodeSecretPath(n.ID, f), *p); opened != "" {
				*p = opened
			} else {
				// Keep a keychain reference placeholder so planDoc treats this
				// locked/unreadable secret as missing rather than cleared.
				*p = syncfile.ManualNodeSecretRef(n.ID, f)
			}
		}
	}
	if syncfile.IsSealed(doc.WebDAVPassword) {
		webdav = open(syncfile.WebDAVPasswordPath, doc.WebDAVPassword)
		out.WebDAVPassword = ""
	}
	return out, webdav
}

// adoptWebDAVPassword stores a password opened from the file when this
// machine has none or another one. Unlike SetWebDAVPassword it does not
// confirm the server in the settings: the file may have changed that
// address too, and a sealed value is bound to its field, not to the
// server, so automatic backups still wait for the user to confirm it
// here (backup.go, webdavOriginConfirmed). It reports whether this machine
// has pw now, or there is none. davMu held: only takePassword decides whether
// a password is to be stored.
func (s *Service) adoptWebDAVPassword(pw string) bool {
	if pw == "" {
		return true // one that is due still is
	}
	if cur, err := s.loadPassword(); err == nil && cur == pw {
		s.setWebDAVDue("", "")
		return true
	}
	if err := s.writeSecret(s.webdavSlot(), pw); err != nil {
		s.alog.Warnf("config sync: store the WebDAV password from the file: %v", err)
		return false
	}
	s.setWebDAVDue("", "")
	s.em.emit(TopicSettings)
	return true
}

// passwordFrom says where a password that takePassword is offered comes from.
type passwordFrom int

const (
	// a content the user or its MAC let in, and that was loaded
	passwordLoaded passwordFrom = iota
	// a sync file that looks the same as this machine's configuration
	passwordFound
	// a sync file that the user has this machine's configuration replace
	// (upload)
	passwordReplaced
	// the same when sync is turned on: this machine's counts even while
	// another is due
	passwordOverruled
	// no new content: the one that is due is tried again
	passwordDue
)

// passwordOffer is a content whose WebDAV password this machine may have to
// take over.
type passwordOffer struct {
	from  passwordFrom
	path  string // of the sync file; "" for another file, whose password is never due
	hash  string
	doc   syncfile.Doc
	key   []byte // this machine's for doc
	saves uint64 // davSaves before doc was read or compared
}

// passwordTaken is what takePassword did.
type passwordTaken int

const (
	// this machine has the password of the file, or notes it as due, or
	// there is none
	tookFiles passwordTaken = iota
	// what this machine has, or waits for, counts and not the file's
	keptOwn
	// the file differs from this machine in the password, and may not be
	// taken over unasked
	notTaken
)

// takePassword is the one place that decides whether the WebDAV password of a
// file becomes this machine's, and stores it. It decides and stores under
// davMu, on what is there then: the user may have saved another one since the
// caller looked, and that one stays.
//
// A sync file that nobody has let in (found, replaced, overruled) must be
// accepted (fileAccepted): an older version put back, or a changed one, would
// have its old password replace the newer one that this machine has, waits
// for, or saw in the file last (sealState.values).
//
// The error is that this machine's password cannot be read, which is not that
// it has none: it would go over the file's later without a word.
func (s *Service) takePassword(o passwordOffer) (passwordTaken, error) {
	s.cs.davMu.Lock()
	defer s.cs.davMu.Unlock()
	due, duePW := s.webdavDue()
	if o.from == passwordDue {
		if due && duePW == "" && !s.sealsPassword() {
			s.setWebDAVDue("", "") // the file no longer has one to wait for
		} else if due {
			s.adoptWebDAVPassword(duePW)
		}
		return tookFiles, nil
	}
	_, pw := unsealDocWithKey(o.doc, o.key)
	locked := o.key == nil && syncfile.IsSealed(o.doc.WebDAVPassword)
	accepted := func() bool { return s.fileAccepted(o.path, o.hash, o.doc, o.key) }
	saved := s.cs.davSaves.Load() != o.saves
	switch o.from {
	case passwordLoaded:
		if saved {
			return keptOwn, nil
		}
	case passwordFound:
		if o.hash == s.knownHash(o.path) || pw == "" && !locked {
			if saved {
				return keptOwn, nil
			}
			return tookFiles, nil // before; what differs now the user has entered here since
		}
		if own, err := s.loadPassword(); pw != "" && err == nil && own == pw {
			break
		}
		if locked {
			// Nothing here can verify it. Its number still tells an older one.
			if seq := o.doc.Encryption.Seq; seq > 0 && seq < s.acceptedSeq(filepath.Dir(o.path)) {
				return notTaken, nil
			}
		} else if !accepted() {
			return notTaken, nil
		}
		if saved {
			return keptOwn, nil
		}
	case passwordReplaced:
		if pw == "" || o.hash == s.knownHash(o.path) {
			return keptOwn, nil
		}
		if !due {
			if own, err := s.readSecret(s.webdavSlot(), true); err != nil || own != "" {
				return keptOwn, err
			}
		}
		if !accepted() {
			return keptOwn, nil
		}
	case passwordOverruled:
		own, err := s.loadPassword()
		if pw == "" || err != nil || own != "" {
			s.setWebDAVDue("", "")
			return keptOwn, nil
		}
		if !accepted() {
			if !due {
				s.setWebDAVDue("", "") // of another folder
			}
			return keptOwn, nil
		}
	}
	dir := ""
	if o.path != "" {
		dir = filepath.Dir(o.path)
	}
	switch {
	case locked && dir != "" && !due:
		s.setWebDAVDue(dir, "") // until this machine can open it
	case !s.adoptWebDAVPassword(pw) && dir != "":
		s.setWebDAVDue(dir, pw)
	}
	return tookFiles, nil
}

// fileAccepted reports whether doc, the content hash of the sync file at path,
// is this machine's already, or a verified one that is not older than what it
// has accepted (verifySyncDoc). key is this machine's for doc.
func (s *Service) fileAccepted(path, hash string, doc syncfile.Doc, key []byte) bool {
	return hash == s.knownHash(path) || s.verifySyncDoc(filepath.Dir(path), doc, key) == ""
}

// sealsPassword reports whether the sync file has a sealed WebDAV password.
func (s *Service) sealsPassword() bool {
	ss := &s.cs.seal
	ss.mu.Lock()
	defer ss.mu.Unlock()
	return ss.values[syncfile.WebDAVPasswordPath].sealed != ""
}

// setWebDAVDue notes that pw, of the sync file in the folder dir, is still to
// be stored here ("": this machine cannot open it yet). Without a dir none is:
// it was stored, or the user has decided on this machine's. davMu held.
func (s *Service) setWebDAVDue(dir, pw string) {
	ss := &s.cs.seal
	ss.mu.Lock()
	ss.webdavDue = pw
	ss.mu.Unlock()
	key := ""
	if dir != "" {
		key = syncPathKey(dir)
	}
	s.changeSyncState(func() bool {
		changed := s.cs.webdavDue != key
		s.cs.webdavDue = key
		return changed
	})
}

// webdavDue reports whether the password of the sync file in use is still to
// be stored here, and which it is: "" when the file does not say.
func (s *Service) webdavDue() (bool, string) {
	dir := s.syncDir(s.Settings().Sync)
	s.cs.mu.Lock()
	s.loadSyncHashesLocked()
	// Without a folder, as when iCloud Drive is away for a moment, it is the
	// one that was in use.
	due := s.cs.webdavDue != "" && (dir == "" || s.cs.webdavDue == syncPathKey(dir))
	s.cs.mu.Unlock()
	if !due {
		return false, ""
	}
	ss := &s.cs.seal
	ss.mu.Lock()
	defer ss.mu.Unlock()
	return true, ss.webdavDue
}

// passwordToSeal is the WebDAV password for the sync file: this machine's,
// when it has one, but not before the one of the file is stored here. "" leaves
// what is there.
func (s *Service) passwordToSeal(has bool) string {
	if due, _ := s.webdavDue(); due {
		_, _ = s.takePassword(passwordOffer{from: passwordDue})
		if due, pw := s.webdavDue(); due {
			return pw
		}
		has = true
	}
	if !has {
		return ""
	}
	pw, _ := s.loadPassword()
	return pw
}

// sealDoc turns the references of a document about to be written into
// sealed values when the file is encrypted. subs are this machine's
// subscriptions, nodes its manual nodes (for credentials), webdav its WebDAV
// password.
func (s *Service) sealDoc(doc *syncfile.Doc, subs []model.Subscription, nodes []model.ManualNode, webdav string) {
	ss := &s.cs.seal
	ss.mu.Lock()
	defer ss.mu.Unlock()
	if ss.header == nil {
		return
	}
	h := *ss.header
	// the stamp of the file it was read from is not this document's:
	// stampLocalDoc gives it a new one when this machine has the key
	h.Seq, h.MAC = 0, ""
	doc.Encryption = &h
	if ss.values == nil {
		ss.values = map[string]sealedItem{}
	}
	links := map[string]string{}
	for _, sub := range subs {
		links[sub.ID] = sub.URL
	}
	for i, e := range doc.Subscriptions {
		doc.Subscriptions[i].URL = ss.sealLocked(syncfile.SubscriptionPath(e.ID), links[e.ID], e.URL)
	}
	nodeByID := map[string]model.ManualNode{}
	for _, n := range nodes {
		nodeByID[n.ID] = n
	}
	for i := range doc.ManualNodes {
		e := &doc.ManualNodes[i]
		local, hasLocal := nodeByID[e.ID]
		for _, f := range syncfile.ManualNodeSecretFields {
			path := syncfile.ManualNodeSecretPath(e.ID, f)
			plain := ""
			if hasLocal {
				if mp := modelSecretPtr(&local, f); mp != nil {
					plain = *mp
				}
			}
			fp := e.SecretFieldPtr(f)
			*fp = ss.sealNodeLocked(path, plain, *fp)
		}
	}
	if v := ss.sealLocked(syncfile.WebDAVPasswordPath, webdav, doc.WebDAVPassword); v != "" {
		doc.WebDAVPassword = v
	}
	// values of entries no longer in the file are dropped
	keep := map[string]bool{syncfile.WebDAVPasswordPath: doc.WebDAVPassword != ""}
	for _, e := range doc.Subscriptions {
		keep[syncfile.SubscriptionPath(e.ID)] = true
	}
	for i := range doc.ManualNodes {
		e := &doc.ManualNodes[i]
		for _, f := range syncfile.ManualNodeSecretFields {
			if fp := e.SecretFieldPtr(f); fp != nil && *fp != "" {
				keep[syncfile.ManualNodeSecretPath(e.ID, f)] = true
			}
		}
	}
	for p := range ss.values {
		if !keep[p] {
			delete(ss.values, p)
		}
	}
}

// sealNodeLocked seals a manual node credential field; unlike sealLocked, when
// an unlocked device that previously knew the plaintext sees plain == "" (the
// user explicitly cleared an optional credential), it returns "" instead of
// preserving the old ciphertext. ss.mu held.
func (ss *sealState) sealNodeLocked(path, plain, fallback string) string {
	if it, had := ss.values[path]; had && plain == "" && ss.key != nil && it.plain != "" {
		delete(ss.values, path)
		return ""
	}
	return ss.sealLocked(path, plain, fallback)
}

// sealLocked returns what the file holds for the secret at path:
// the previous sealed value while its plaintext is unchanged (or unknown:
// a locked device passes it through), a new one for a changed plaintext,
// fallback (the keychain reference) when it cannot be sealed. ss.mu held.
func (ss *sealState) sealLocked(path, plain, fallback string) string {
	it, had := ss.values[path]
	switch {
	case had && (it.plain == plain || plain == "" || (it.plain == "" && ss.key == nil)):
		// unchanged, or this machine lacks the plaintext (never drop
		// another device's secret), or locked (cannot seal the change)
		return it.sealed
	case plain == "":
		return fallback
	case ss.key == nil:
		return fallback // locked: a new link stays a keychain reference until unlocked
	}
	v, err := syncfile.Seal(ss.key, path, plain)
	if err != nil {
		return fallback
	}
	ss.values[path] = sealedItem{sealed: v, plain: plain}
	return v
}

// sealStatus fills the encryption part of the status.
func (s *Service) sealStatus(st *model.ConfigSyncStatus) {
	ss := &s.cs.seal
	ss.mu.Lock()
	defer ss.mu.Unlock()
	if ss.header == nil {
		return
	}
	st.Encrypted = true
	st.Locked = ss.key == nil
	st.PassphraseChanged = st.Locked && ss.stale
	if st.Locked {
		st.LockedSecrets = len(ss.values)
	}
}

// ensureSealPrimed reads the encryption block of the sync file at path
// when this run has not seen it yet (the file is this machine's own
// write, so it was not loaded). After an error the file must not be written
// (keyFor). runMu held.
func (s *Service) ensureSealPrimed(path string, data []byte) error {
	if s.sealPrimed() {
		return nil
	}
	doc, err := syncfile.Decode(data, defaultSettings())
	if err != nil {
		return nil // loading reports it
	}
	key, err := s.keyFor(doc)
	if err != nil {
		return err
	}
	s.primeSeal(doc, key, s.fileAccepted(path, syncfile.Hash(data), doc, key.key))
	return nil
}

// ---- API ----

// syncFileForSeal returns the folder and the current sync file; runMu held.
func (s *Service) syncFileForSeal() (dir string, doc syncfile.Doc, data []byte, err error) {
	dir = s.syncDir(s.Settings().Sync)
	if dir == "" {
		return "", doc, nil, errors.New(i18n.T("配置同步未开启。"))
	}
	data, err = readSyncFile(filepath.Join(dir, syncfile.FileName))
	if err != nil {
		if os.IsNotExist(err) {
			return dir, doc, nil, nil
		}
		return "", doc, nil, fmt.Errorf(i18n.T("读取同步文件失败：%v"), err)
	}
	doc, err = syncfile.Decode(data, defaultSettings())
	if err != nil {
		return "", doc, nil, fmt.Errorf(i18n.T("同步文件无效：%v"), err)
	}
	return dir, doc, data, nil
}

// SetSyncPassphrase implements API.SetSyncPassphrase: a passphrase turns
// sealing on, or changes the passphrase (every secret is sealed again
// under a new salt and the file rewritten atomically; other devices are
// asked for the new one); "" turns it off, the file going back to
// keychain references. The data bundle of the folder follows
// (databundle_seal.go): sealed again under the new passphrase, or marked
// disabled when it is turned off.
func (s *Service) SetSyncPassphrase(passphrase string) (err error) {
	op := "set sync passphrase"
	if passphrase == "" {
		op = "turn off sync passphrase"
	}
	defer func() { s.logOp(op, err) }()
	if err := s.configLocked(); err != nil {
		return err
	}
	if err := s.needKeyFor(syncKeySecret, passphrase); err != nil {
		return err
	}
	s.dbs.runMu.Lock()
	defer s.dbs.runMu.Unlock()
	s.cs.runMu.Lock()
	defer s.cs.runMu.Unlock()
	dir, _, data, err := s.syncFileForSeal()
	if err != nil {
		return err
	}
	path := filepath.Join(dir, syncfile.FileName)
	if _, held := s.syncHeld(path); held || s.askedAbout(path) {
		// the file cannot be rewritten now (configsync.go): changing the
		// key here would leave this machine and the file apart
		return ErrSyncHeld
	}
	if data != nil {
		if err := s.ensureSealPrimed(path, data); err != nil {
			return s.authNeeded(err)
		}
	}
	// A device that cannot open the file's secrets may neither change the
	// passphrase nor turn sealing off: it does not have the links it would
	// have to write back, and the file would lose every other device's
	// sealed values together with the encryption block.
	ss := &s.cs.seal
	ss.mu.Lock()
	sealed := ss.header != nil
	locked := sealed && ss.key == nil
	oldKey := ss.key
	ss.mu.Unlock()
	if locked {
		return ErrSyncLocked
	}
	// The data bundle is under the current passphrase's key: read it all
	// before anything changes (nothing to do while sealing is off).
	var rs *dataReseal
	if sealed {
		if rs, err = s.prepareDataReseal(dir, oldKey, passphrase == ""); err != nil {
			return err
		}
	}
	var newKey []byte
	if passphrase == "" {
		if rs != nil {
			if err := rs.disable(); err != nil {
				return err
			}
		}
		s.resetSeal()
		s.deleteStoredKey()
		s.markSealedPrimed()
	} else {
		enc, key, err := syncfile.NewEncryption(passphrase)
		if err != nil {
			return err
		}
		if rs != nil && rs.key != nil {
			if err := rs.reseal(key); err != nil {
				return err
			}
			newKey = key
		}
		if err := s.saveStoredKey(enc.Salt, key); err != nil {
			if newKey != nil {
				rs.restore()
			}
			return s.authNeeded(err)
		}
		ss.mu.Lock()
		ss.primed, ss.header, ss.key, ss.stale, ss.values = true, &enc, key, false, map[string]sealedItem{}
		ss.mu.Unlock()
	}
	s.cs.mu.Lock()
	s.cs.dirty = true
	s.cs.mu.Unlock()
	s.writeSyncFile(dir)
	if newKey != nil {
		rs.rebase(newKey)
	}
	s.em.emit(TopicSettings)
	if st := s.ConfigSyncStatus(); st.State == model.SyncStateError && st.Error != "" {
		return errors.New(st.Error)
	}
	return nil
}

// markSealedPrimed records that the file's state is known (off).
func (s *Service) markSealedPrimed() {
	ss := &s.cs.seal
	ss.mu.Lock()
	ss.primed = true
	ss.mu.Unlock()
}

// UnlockSync implements API.UnlockSync: the passphrase of the sync
// file's secrets on this device. Right, the derived key goes into the
// keychain and the file is loaded again with its secrets; wrong, it
// returns syncfile.ErrWrongPassphrase and changes nothing.
func (s *Service) UnlockSync(passphrase string) (err error) {
	defer func() { s.logOp("unlock sync", err) }()
	if err := s.loadsLocked(); err != nil {
		return err
	}
	s.cs.runMu.Lock()
	defer s.cs.runMu.Unlock()
	saves := s.cs.davSaves.Load()
	dir, doc, data, err := s.syncFileForSeal()
	if err != nil {
		return err
	}
	if doc.Encryption == nil {
		return errors.New(i18n.T("同步文件中没有用口令加密的链接。"))
	}
	key, err := doc.Encryption.Unlock(passphrase)
	if err != nil {
		return err
	}
	if err := s.saveStoredKey(doc.Encryption.Salt, key); err != nil {
		return s.authNeeded(err)
	}
	path := filepath.Join(dir, syncfile.FileName)
	s.primeSeal(doc, docKey{key: key}, s.fileAccepted(path, syncfile.Hash(data), doc, key))
	if s.stoppedAt(path) {
		// The file is not all that may have changed (syncdenied.go).
		if err := s.resumeSyncLocked(dir, path, syncfile.Look(dir), saves, false); err != nil && !errors.Is(err, ErrConfigSyncChoice) {
			return err
		}
		if data, err = readSyncFile(path); err != nil {
			return fmt.Errorf(i18n.T("读取同步文件失败：%v"), err)
		}
	}
	if !s.stoppedAt(path) { // else it was just refused
		s.loadExternal(path, data, syncfile.Hash(data), saves, false)
	}
	if st := s.ConfigSyncStatus(); st.State == model.SyncStateError && st.Error != "" {
		return errors.New(st.Error)
	}
	return nil
}

// ForgetSyncPassphrase implements API.ForgetSyncPassphrase: removes the
// derived key from this machine's keychain. Links already here stay;
// new or changed ones from the file wait for the passphrase again.
func (s *Service) ForgetSyncPassphrase() (err error) {
	defer func() { s.logOp("forget sync passphrase", err) }()
	s.cs.runMu.Lock()
	defer s.cs.runMu.Unlock()
	s.deleteStoredKey()
	ss := &s.cs.seal
	ss.mu.Lock()
	ss.key, ss.stale = nil, false
	for p, it := range ss.values {
		ss.values[p] = sealedItem{sealed: it.sealed}
	}
	ss.mu.Unlock()
	s.em.emit(TopicSettings)
	return nil
}
