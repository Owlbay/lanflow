package app

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/profile"
)

// What happens while the local vault key (configsecrets.go) cannot be read,
// or is not the one the data was sealed with (model.Unreadable):
//
//   - The sealed values stay on the disk as they are. In memory they are
//     empty: for links, node credentials and aggregate sources package
//     profile sees to that (profile/locked.go), for the proxy
//     authentication lockedAuth below.
//   - The core still demands a proxy authentication, one nobody knows
//     (lockedAuth.guard), so that 允许局域网 does not open the proxy, and
//     no older configuration without one runs (lacksLockedAuth).
//   - Configuration sync, backups and exports pause (configLocked): this
//     machine's configuration is incomplete, and lanflow.yaml carries the
//     authentication, which the other devices would lose as well.
//
// It ends when the key comes (unlock), or when the user has entered the values
// again: then a new key is made if there is none (vaultkey.go).

// errVaultLocked is what an operation that needs the unreadable values says
// when there is nothing to allow: every lockedError is one.
var errVaultLocked = i18n.Error("读不到本机的加密密钥。请先重新填写读不到的内容。")

// errAggregateLocked is errVaultLocked for the sources of an aggregate
// subscription, which cannot be entered again in their place.
var errAggregateLocked = i18n.Error("这个聚合订阅的来源读不到。请删除后重新创建。")

// lockedError is errVaultLocked with the reason (model.Unreadable.Reason).
type lockedError struct{ reason string }

func (e lockedError) Error() string {
	switch e.reason {
	case model.UnreadableMissing:
		return i18n.T("本机的加密密钥不见了。请先重新填写读不到的内容。")
	case model.UnreadableDamaged:
		return i18n.T("本机的加密密钥已损坏。请先重新填写读不到的内容。")
	case model.UnreadableChanged:
		return i18n.T("本机的加密密钥已更换。请先重新填写读不到的内容。")
	}
	return errVaultLocked.Error()
}

func (lockedError) Is(target error) bool { return target == errVaultLocked }

// errVaultKeyMissing: the disk has sealed values and the keychain no key.
var errVaultKeyMissing = errors.New("local vault key is missing while sealed data exists; not creating a new one")

// errVaultKeyDamaged: what the keychain has is no key.
var errVaultKeyDamaged = errors.New("local vault key has invalid length")

// lockedAuth is the part of Advanced.Authentication that could not be
// opened when the settings were read. unlock replaces it, with Service.mu held.
type lockedAuth struct {
	sealed []profile.Stored // as on the disk
	opened []string         // the entries that could be read
	guard  string           // "user:password" with a random password
}

// lockedAuthUser begins the guard.
const lockedAuthUser = "lanflow-locked:"

func newLockedAuth(sealed []profile.Stored, opened []string) lockedAuth {
	if len(sealed) == 0 {
		return lockedAuth{}
	}
	var b [24]byte
	_, _ = rand.Read(b[:]) // never fails (crypto/rand)
	return lockedAuth{sealed: sealed, opened: slices.Clone(opened), guard: lockedAuthUser + hex.EncodeToString(b[:])}
}

// kept returns the sealed entries that belong beside auth, the current
// Advanced.Authentication: all of them until the user enters another list.
// An empty one is no such list, whoever set it.
func (l lockedAuth) kept(auth []string) []profile.Stored {
	if len(auth) == 0 || slices.Equal(auth, l.opened) {
		return l.sealed
	}
	return nil
}

// effective returns the authentication for the core: auth, or the guard
// when all there is cannot be read.
func (l lockedAuth) effective(auth []string) []string {
	if len(auth) == 0 && len(l.sealed) > 0 {
		return []string{l.guard}
	}
	return auth
}

// authEntered forgets the entries that the key in use does not open once the
// user has entered others in their place, which are in force: an empty list after
// that is one they emptied. Without a key useVault sees to it when there is one.
func (s *Service) authEntered() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.localVault() != nil && len(s.lockedAuth.sealed) > 0 && s.lockedAuth.kept(s.state.settings.Advanced.Authentication) == nil {
		s.lockedAuth = lockedAuth{}
	}
}

// lockedStore is what *profile.Store says about its unreadable values.
type lockedStore interface {
	LinkLocked(id string) bool
	ManualNodeLocked(n model.ManualNode) bool
	AggregateLocked(id string) bool
	Locked() profile.Locked
	StoredSecrets() ([]string, error)
	InTheClear() bool
}

// sealedOnDisk reports whether the data directory holds values sealed with
// a local vault key; st was opened without one. A settings file that
// cannot be read counts as such: a new key is not worth the risk. So do old
// backups, which nothing but that key opens.
func sealedOnDisk(dir string, st profileStore, secrets *localSecrets) bool {
	if secrets.sealedOnDisk() {
		return true
	}
	if ls, ok := st.(lockedStore); ok && ls.Locked() != (profile.Locked{}) || oldBackups(dir) > 0 {
		return true
	}
	data, err := os.ReadFile(filepath.Join(dir, settingsFile))
	if err != nil {
		return !os.IsNotExist(err)
	}
	return bytes.Contains(data, []byte(`"`+profile.SealedPrefix))
}

func (s *Service) linkLocked(id string) bool {
	ls, ok := s.d.store.(lockedStore)
	return ok && ls.LinkLocked(id)
}

func (s *Service) aggregateLocked(id string) bool {
	ls, ok := s.d.store.(lockedStore)
	return ok && ls.AggregateLocked(id)
}

// usableNodes returns the nodes for the core, without those that lack a
// credential, and the IDs of those a credential of which cannot be read:
// they stay, to refuse their connections (profile.Input.LockedNodes).
func (s *Service) usableNodes(nodes []model.ManualNode) (out []model.ManualNode, locked map[string]bool) {
	ls, ok := s.d.store.(lockedStore)
	if !ok {
		return readyManualNodes(nodes), nil
	}
	locked = map[string]bool{}
	for _, n := range nodes {
		if ls.ManualNodeLocked(n) {
			locked[n.ID] = true
		} else if profile.ManualNodeMissingSecret(n) {
			continue
		}
		out = append(out, n)
	}
	return out, locked
}

// errOpenProxy is why takeOver does not adopt a core (lacksLockedAuth).
var errOpenProxy = errors.New("its configuration has no proxy authentication, but the settings have one that cannot be read")

// lacksLockedAuth reports whether the runtime configuration at path must not
// run: the settings have an authentication that cannot be read, and it has
// none, so that it is from before the user set one, or from a version that
// lost it.
func (s *Service) lacksLockedAuth(path string) bool {
	s.mu.Lock()
	locked := len(s.lockedAuth.kept(s.state.settings.Advanced.Authentication)) > 0
	s.mu.Unlock()
	if !locked {
		return false
	}
	var cfg struct {
		Authentication []string `yaml:"authentication"`
	}
	data, err := os.ReadFile(path)
	return err != nil || yaml.Unmarshal(data, &cfg) != nil || len(cfg.Authentication) == 0
}

// configLocked is the error while something lanflow.yaml carries cannot be
// read: an AuthError when the user only has to allow the keychain, else an
// errVaultLocked.
func (s *Service) configLocked() error {
	if !s.locked.Load() {
		return nil
	}
	s.mu.Lock()
	locked := len(s.lockedAuth.kept(s.state.settings.Advanced.Authentication)) > 0
	s.mu.Unlock()
	if ls, ok := s.d.store.(lockedStore); ok && !locked {
		l := ls.Locked()
		locked = l.Links || l.Nodes
	}
	if !locked {
		return nil
	}
	return s.whyLocked()
}

// loadsLocked is configLocked for what the user has the sync file loaded with:
// its links and passwords are sealed here.
func (s *Service) loadsLocked() error {
	if err := s.configLocked(); err != nil {
		return err
	}
	return s.needKey()
}

// whyLocked is why something sealed cannot be read, which is so: an AuthError or
// an errVaultLocked.
func (s *Service) whyLocked() error {
	if want := s.keyWanted(); want != nil {
		return want
	}
	return lockedError{s.unreadableReason()}
}

// lockedItems is a lockedError for the data bundle, which only the sources of
// aggregate subscriptions keep from being read.
type lockedItems struct {
	lockedError
	names string
}

func (e lockedItems) Error() string {
	return i18n.Tf("%s聚合订阅「%s」的来源读不到。请删除后重新创建。", UnreadableText(e.reason), e.names)
}

// itemsError is whyLocked when err is that an item of the data bundle cannot be
// read here, else err.
func (s *Service) itemsError(err error) error {
	if !errors.Is(err, profile.ErrVaultLocked) && !errors.Is(err, profile.ErrVaultDecrypt) {
		return err
	}
	why := s.whyLocked()
	s.mu.RLock()
	defer s.mu.RUnlock()
	var names []string
	for _, it := range s.state.unreadable.Aggregates {
		names = append(names, it.Name)
	}
	if e, ok := why.(lockedError); ok && len(names) > 0 {
		return lockedItems{e, strings.Join(names, i18n.T("、"))}
	}
	return why
}

// aggregateError is whyLocked for the sources of an aggregate subscription.
func (s *Service) aggregateError() error {
	if want := s.keyWanted(); want != nil {
		return want
	}
	return errAggregateLocked
}

// pausedForKey is configLocked for what Lanflow does by itself: it is left out,
// and the user finds the keychain among what waits for them.
func (s *Service) pausedForKey() error {
	err := s.configLocked()
	if heldBack(err) {
		s.skipped(string(perm.Keychain))
	}
	return err
}

// syncPaused is why configuration sync with the folder dir has to wait for the
// key, nil when it does not: something it carries cannot be read, or a new key
// waits for the user's yes, without which what it loads would be stored in the
// clear. It keeps the status in step. runMu held.
func (s *Service) syncPaused(dir string) error {
	err := s.pausedForKey()
	if err == nil {
		err = s.needKey()
	}
	s.pauseSync(dir, err)
	return err
}

// pauseSync has the status say that sync waits for the key, as err says, or no
// longer does (nil). Both sides may change meanwhile, so they are compared
// before anything is loaded or written again (noteStopped). runMu held.
func (s *Service) pauseSync(dir string, err error) {
	s.cs.mu.Lock()
	was := s.cs.locked
	s.cs.locked = err != nil
	if was && err == nil { // the error of before is no longer shown
		s.cs.unwritten.retryAt = time.Time{}
		if s.cs.held.path != "" && !s.cs.held.pending {
			s.cs.held, s.cs.readAt = heldFile{}, time.Time{} // looked at again, it says why
		}
	}
	s.cs.mu.Unlock()
	switch {
	case err != nil:
		s.noteStopped(dir)
		why, backups := err.Error(), 0
		if lost, ok := NewKeyNeeded(err); ok {
			why, backups = i18n.T("本机的加密密钥不见了。请先新建密钥。"), lost.Backups
			if s.unreadableReason() == model.UnreadableDamaged {
				why = i18n.T("本机的加密密钥已损坏。请先新建密钥。")
			}
		} else if heldBack(err) {
			why, _ = s.permissionText(perm.Keychain)
		}
		s.setSyncStatus(func(st *model.ConfigSyncStatus) {
			st.State, st.Error, st.ErrorLine, st.WriteFailed = model.SyncStateError, i18n.T("配置同步已暂停：")+why, 0, false
			st.Paused, st.NewKeyBackups = true, backups
		})
	case was:
		s.setSyncStatus(func(st *model.ConfigSyncStatus) {
			if !st.Paused {
				return // what the user did meanwhile has its own state
			}
			if st.State, st.Error = model.SyncStateOK, ""; st.Pending != nil {
				st.State = model.SyncStatePending
			}
		})
	}
}

// ---- what cannot be read ----

// Unreadable implements API.Unreadable.
func (s *Service) Unreadable() model.Unreadable {
	n := int(s.unsealed.Load())
	if s.localVault() != nil {
		n = 0 // it has just come in use
	}
	if !s.locked.Load() {
		return model.Unreadable{Backups: n}
	}
	reason := s.unreadableReason()
	s.mu.RLock()
	defer s.mu.RUnlock()
	u := s.unreadableLocked()
	if u.Count() > 0 {
		u.Reason = reason
	} else {
		u.Backups = n
	}
	return u
}

// unreadableLocked is Unreadable without the reason; mu held.
func (s *Service) unreadableLocked() model.Unreadable {
	u := s.state.unreadable
	u.Links, u.Nodes, u.Aggregates = slices.Clone(u.Links), slices.Clone(u.Nodes), slices.Clone(u.Aggregates)
	u.Auth = len(s.lockedAuth.kept(s.state.settings.Advanced.Authentication)) > 0
	u.Passwords = s.secrets.unreadable(s.localVault())
	return u
}

// unreadableIn is what of v, just read from the store, cannot be read. It may
// read the disk.
func (s *Service) unreadableIn(v storeView) (u model.Unreadable) {
	ls, ok := s.d.store.(lockedStore)
	if !ok || !s.locked.Load() {
		return u
	}
	for _, sub := range v.subs {
		it := model.UnreadableItem{ID: sub.ID, Name: sub.Name}
		switch {
		case sub.Source == urlSubscriptionK && sub.URL == "" && ls.LinkLocked(sub.ID):
			u.Links = append(u.Links, it)
		case sub.Source == model.SourceAggregate && ls.AggregateLocked(sub.ID):
			u.Aggregates = append(u.Aggregates, it)
		}
	}
	for _, n := range v.manualNodes {
		if ls.ManualNodeLocked(n) {
			u.Nodes = append(u.Nodes, model.UnreadableItem{ID: n.ID, Name: n.Name})
		}
	}
	return u
}

// unreadableReason is model.Unreadable.Reason while something is locked.
func (s *Service) unreadableReason() string {
	switch want := s.keyWanted(); {
	case s.localVault() != nil:
		return model.UnreadableChanged
	case want != nil:
		return model.UnreadableWaiting
	}
	switch why := s.whyNoKey(); {
	case errors.Is(why, errVaultKeyMissing):
		return model.UnreadableMissing
	case errors.Is(why, errVaultKeyDamaged):
		return model.UnreadableDamaged
	}
	return model.UnreadableNoStore
}

// UnreadableText is what is said of the key for u.Reason, "" for one that the
// user only has to allow.
func UnreadableText(reason string) string {
	switch reason {
	case model.UnreadableMissing:
		return i18n.T("本机的加密密钥不见了。")
	case model.UnreadableDamaged:
		return i18n.T("本机的加密密钥已损坏。")
	case model.UnreadableChanged:
		return i18n.T("本机的加密密钥已更换。")
	case model.UnreadableNoStore:
		return i18n.T("读不到本机的加密密钥。")
	}
	return ""
}
