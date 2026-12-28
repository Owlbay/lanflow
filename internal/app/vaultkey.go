package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/profile"
	"lanflow/internal/syncfile"
)

// The local vault key while Lanflow runs: putting one in use that came after
// the start (unlock), and making a new one in place of one that is lost
// (rekey), which waits until nothing is left that only the old one opens
// (specs/permission-on-use §3.1).

// ErrNewKey is matched by every NewKeyError.
var ErrNewKey = i18n.Error("需要新建加密密钥")

// NewKeyError stops what would store a link or a password while the key is
// lost and all it could still open are old backups: the user has to agree to a
// new one (API.NewLocalKey), with which those stay closed. Nothing was changed.
type NewKeyError struct {
	Backups int // how many there are
}

func (e *NewKeyError) Error() string {
	return i18n.Tn(e.Backups, "需要先在 Lanflow 窗口里确认新建加密密钥：原来的密钥读不出来了，%d 份旧备份用它加密。", e.Backups)
}

func (*NewKeyError) Is(target error) bool { return target == ErrNewKey }

// NewKeyNeeded finds the NewKeyError in err, here and in the window's process.
func NewKeyNeeded(err error) (*NewKeyError, bool) {
	var e *NewKeyError
	ok := errors.As(err, &e)
	return e, ok
}

// ---- a key that came ----

// unlock puts the key in use that the keychain has given since the start, opens
// what is sealed with it, and reports whether there was one. A value the user
// has entered meanwhile stays. opMu must be held: no change that was made of the
// values as they were, empty, may be stored after it.
func (s *Service) unlock() bool {
	k, ok := s.d.perms[perm.Keychain].(*keychainItem)
	if !ok || s.localVault() != nil || k.opened() == nil {
		return false
	}
	s.useVault(k.opened())
	return true
}

// useVault is unlock with v; opMu must be held.
func (s *Service) useVault(v *profile.Vault) {
	if st, ok := s.d.store.(interface{ SetVault(*profile.Vault) error }); ok {
		if err := st.SetVault(v); err != nil {
			s.alog.Errorf("local vault: unlock profile store: %v", err) // the rest is open
		}
	}
	s.settingsMu.Lock() // no save in between writes the settings without what is opened here
	defer s.settingsMu.Unlock()
	s.mu.Lock()
	auth := &s.state.settings.Advanced.Authentication
	if kept := s.lockedAuth.kept(*auth); len(kept) > 0 {
		opened, sealed, err := openSettingsAuth(kept, v)
		if err != nil {
			s.alog.Errorf("local vault: unlock the proxy authentication: %v", err)
		}
		*auth = append(opened, s.lockedAuth.opened...)
		s.lockedAuth = newLockedAuth(sealed, *auth)
	} else {
		if opened, sealed, _ := openSettingsAuth(s.lockedAuth.sealed, v); len(opened) > 0 && len(sealed) == 0 {
			s.hadAuth = append(opened, s.lockedAuth.opened...)
		}
		s.lockedAuth = lockedAuth{}
	}
	left := len(s.lockedAuth.sealed) > 0
	s.mu.Unlock()
	if ls, ok := s.d.store.(lockedStore); ok {
		left = left || ls.Locked() != (profile.Locked{})
	}
	left = left || len(s.secrets.unreadable(v)) > 0
	s.locked.Store(left)
	s.vault.Store(v)
	s.unsealed.Store(0) // sealStored comes next
}

// keyInUse is what follows unlock: everything goes on with what it opened. The
// core that runs without it loads its configuration again; one that waits is
// left for the user to start. Not with opMu held.
func (s *Service) keyInUse() {
	s.mu.Lock()
	held := s.state.autoHeld
	s.state.autoHeld = nil
	s.mu.Unlock()
	s.refreshStore(TopicSubs, TopicSettings, TopicProxies, TopicPerms)
	s.opMu.Lock()
	if s.rootCtx.Err() == nil {
		s.reapplyLayers(i18n.T("解锁后的配置没有生效"))
	}
	s.opMu.Unlock()
	if len(held) > 0 {
		s.goBackground(s.runAutoUpdates) // those that were left out
	}
}

// ---- a lost key ----

// whyNoKey is why there is no key in use: what the last look at the keychain
// found, or the start where no other look comes.
func (s *Service) whyNoKey() error {
	if k, ok := s.d.perms[perm.Keychain].(*keychainItem); ok {
		return k.whyLost()
	}
	return s.vaultErr
}

func (s *Service) keyLost() bool {
	why := s.whyNoKey()
	return s.localVault() == nil && (errors.Is(why, errVaultKeyMissing) || errors.Is(why, errVaultKeyDamaged))
}

// What the user enters again, for needKey.
const (
	fillsAuth     = "auth"
	fillsLink     = "link:"
	fillsNode     = "node:"
	fillsPassword = "password:" // of model.Unreadable.Passwords
)

// needKeyFor is needKey for value of the secret key, "" for one that is removed.
func (s *Service) needKeyFor(key, value string) error {
	if value == "" || s.secrets == nil {
		return nil
	}
	return s.needKey(fillsPassword + localPasswords[key])
}

// needKey is what stops storing a link or a password that the user has just
// entered in the places of fills: a NewKeyError when the key is lost and what is
// left of it are old backups. Without them a new key is made once the last value
// has been entered (keyEntered). Until then, and while the keychain only has to
// be allowed, what was entered is in the clear.
func (s *Service) needKey(fills ...string) error {
	if s.localVault() != nil || !s.keyLost() {
		return nil
	}
	s.mu.RLock()
	left := s.unreadableLocked()
	s.mu.RUnlock()
	n := left.Count()
	for _, f := range fills {
		id := func(prefix string) func(model.UnreadableItem) bool {
			return func(it model.UnreadableItem) bool { return prefix+it.ID == f }
		}
		if f == fillsAuth && left.Auth || slices.ContainsFunc(left.Passwords, func(name string) bool { return fillsPassword+name == f }) || slices.ContainsFunc(left.Links, id(fillsLink)) || slices.ContainsFunc(left.Nodes, id(fillsNode)) {
			n--
		}
	}
	if n > 0 {
		return nil
	}
	if b := oldBackups(s.opt.DataDir); b > 0 {
		return &NewKeyError{Backups: b}
	}
	return nil
}

// keyEntered looks, after a change of what is stored, whether nothing is left
// that only the lost key opens: then a new one takes its place, by itself unless
// old backups are sealed with that (needKey). The user is asked about those then
// (model.Unreadable.Backups), if there is anything to seal.
func (s *Service) keyEntered() {
	if s.localVault() != nil || !s.keyLost() || s.leftLocked() > 0 || s.rekeying.Add(1) > 1 {
		return // or the one under way starts over
	}
	s.goBackground(func() {
		for {
			n := s.rekeying.Load()
			err := s.rekey(func() bool { // the change may have been taken back, and the settings file be one that cannot be read
				return s.leftLocked() == 0 && !s.firstKey() && !sealedOnDisk(s.opt.DataDir, s.d.store, s.secrets)
			})
			if err != nil {
				s.alog.Errorf("local vault: make a new key: %v", err)
			}
			s.lookUnsealed()
			if s.rekeying.CompareAndSwap(n, 0) {
				return
			}
		}
	})
}

// firstKey reports whether no key was lost, only none made yet: looking at the
// permission makes that one, which must not find another at it.
func (s *Service) firstKey() bool {
	k, ok := s.d.perms[perm.Keychain].(*keychainItem)
	return ok && k.first()
}

// lookUnsealed notes how many old backups keep a new key from being made for
// what the disk has in the clear, 0 when nothing is. Not with opMu held, which
// keeps a key from coming in use meanwhile.
func (s *Service) lookUnsealed() {
	n := 0
	s.opMu.Lock()
	if s.localVault() == nil && s.keyLost() && inTheClear(s.opt.DataDir, s.d.store, s.secrets) {
		n = oldBackups(s.opt.DataDir)
	}
	was := s.unsealed.Swap(int32(n))
	s.opMu.Unlock()
	if was != int32(n) {
		s.em.emit(TopicSubs, TopicSettings, TopicProxies)
	}
}

// inTheClear reports whether the data directory holds a link or a password that
// is not sealed.
func inTheClear(dir string, st profileStore, secrets *localSecrets) bool {
	if secrets.inTheClear() {
		return true
	}
	if ls, ok := st.(lockedStore); ok && ls.InTheClear() {
		return true
	}
	auth, _ := storedAuth(dir) // one that cannot be read has nothing to seal
	return slices.ContainsFunc(auth, profile.Stored.InTheClear)
}

// leftLocked counts what cannot be read.
func (s *Service) leftLocked() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.unreadableLocked().Count()
}

// rekey makes a key in place of the lost one, without a prompt, unless there is
// one or still says no, and seals what is in the clear. Not with a lock of the
// service held.
func (s *Service) rekey(still func() bool) error {
	k, asks := s.d.perms[perm.Keychain].(*keychainItem)
	s.opMu.Lock()
	if s.localVault() != nil || !still() {
		s.opMu.Unlock()
		return nil
	}
	if !asks {
		v, err := newLocalVaultKey(Secrets.Set)
		if err == nil {
			s.useVault(v)
		}
		s.opMu.Unlock()
		if err != nil {
			return secretWriteError(err)
		}
		err = s.sealStored(s.rootCtx)
		s.keyInUse()
		return err
	}
	k.giveUp()
	st, f := s.look(perm.Keychain)
	s.opMu.Unlock()
	if err := s.waitFollow(nil, f); err != nil { // keychainGiven
		return err
	}
	if s.localVault() == nil && !st.Given() { // else it is another entry that is refused
		title, _ := s.permissionText(perm.Keychain)
		return &AuthError{Permission: perm.Keychain, State: st, title: title}
	}
	return nil
}

// NewLocalKey implements API.NewLocalKey.
func (s *Service) NewLocalKey() (err error) {
	defer func() { s.logOp("make a new local key", err) }()
	if err := s.keyWanted(); err != nil {
		return err // it is there after all
	}
	return s.rekey(s.keyLost)
}

// ---- the backups of the data bundle ----

// localBackups are the files of <DataDir>/sync-backups that hold items of this
// machine (dataApplier.backup), by their folder; those of the sync folder,
// beside them in remote/, have nothing to do with the local key.
func localBackups(dir string) map[string][]string {
	files, _ := filepath.Glob(filepath.Join(globEscape(dir), syncBackupDir, "*", "local", "*.json"))
	out := map[string][]string{}
	for _, f := range files {
		at := filepath.Dir(filepath.Dir(f))
		out[at] = append(out[at], f)
	}
	return out
}

// globEscape returns path for filepath.Glob to take as it is.
func globEscape(path string) string {
	if os.PathSeparator == '\\' {
		return path // Glob knows no escape there, nor may a name have * or ?
	}
	return strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`).Replace(path)
}

// oldBackups counts what is kept that only the local key opens and that nobody
// can enter again: the backups of the data bundle, and files of the settings and
// the passwords set aside (keepAside). One that cannot be read counts.
func oldBackups(dir string) int {
	n := 0
	for _, files := range localBackups(dir) {
		if slices.ContainsFunc(files, func(f string) bool {
			data, err := readHead(f, len(profile.SealedPrefix))
			return err != nil && !os.IsNotExist(err) || profile.IsSealed(string(data))
		}) {
			n++
		}
	}
	aside, _ := filepath.Glob(filepath.Join(globEscape(dir), settingsFile+".unread-*"))
	passwords, _ := filepath.Glob(filepath.Join(globEscape(dir), localSecretsFile+".unread-*"))
	for _, f := range append(aside, passwords...) {
		data, err := os.ReadFile(f)
		if err != nil && !os.IsNotExist(err) || strings.Contains(string(data), `"`+profile.SealedPrefix) {
			n++
		}
	}
	return n
}

// readHead reads the first n bytes of the file, or all it has.
func readHead(path string, n int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buf := make([]byte, n)
	got, err := f.Read(buf)
	if got > 0 {
		err = nil
	}
	return buf[:got], err
}

func backupAAD(kind, id string) string { return "sync-backup/" + kind + "/" + id }

// sealBackups seals what the backups have in the clear, from when there was no
// key.
func (s *Service) sealBackups() error {
	v := s.localVault()
	var errs []error
	for _, files := range localBackups(s.opt.DataDir) {
		for _, f := range files {
			errs = append(errs, sealBackup(v, f))
		}
	}
	return errors.Join(errs...)
}

func sealBackup(v *profile.Vault, path string) error {
	kind, id, _ := strings.Cut(strings.TrimSuffix(filepath.Base(path), ".json"), "-")
	if _, _, ok := syncfile.ParseDataKey(syncfile.DataKey(syncfile.DataKind(kind), id)); !ok {
		return nil // none of ours
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) || err == nil && (len(data) == 0 || profile.IsSealed(string(data))) {
		return nil
	}
	var sealed profile.Stored
	if err == nil {
		sealed, err = v.SealString(backupAAD(kind, id), string(data))
	}
	if err == nil {
		data, _ = sealed.MarshalText() // never fails
		err = writeFileAtomic(path, data, 0o600)
	}
	if err != nil {
		return fmt.Errorf(i18n.T("备份数据包失败：%v"), err)
	}
	return nil
}
