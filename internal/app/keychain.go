package app

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"

	"lanflow/internal/i18n"
	"lanflow/internal/platform/keychain"
	"lanflow/internal/platform/perm"
	"lanflow/internal/profile"
)

// ErrSecretLocked is what a SecretStore returns for an entry that may be
// there, but that the system does not give without asking the user. It is not
// ErrSecretNotFound: nothing is lost, and nothing may take its place.
var ErrSecretLocked = i18n.Error("钥匙串没有授权")

// SecretAsker is a SecretStore of a system that asks the user. Only
// keychainItem.Request calls Ask and AskSet, upon a click.
type SecretAsker interface {
	SecretStore
	// Ask is Get with the system's prompt; it takes as long as the user does.
	Ask(key string) ([]byte, error)
	// AskSet is Set with it, for a key that Ask did not find: to unlock the
	// keychain, or to make one.
	AskSet(key string, value []byte) error
	// Writable is ErrSecretLocked while storing any new entry would take a
	// prompt.
	Writable() error
}

// keychainItem is perm.Keychain: whether the local vault key can be read, or
// made where there is none yet, and whether the passwords the user keeps in
// the keychain can be read and stored (watchedSecrets).
type keychainItem struct {
	st SecretAsker

	making sync.Mutex // held while a key is made

	mu sync.Mutex
	// hasSealed: a key that is not there, or is damaged, is lost, and no other
	// is made in its place (loadOrCreateLocalVault) until giveUp.
	hasSealed bool
	lost      error          // why there is none, as last seen; nil while it may only not be read
	vault     *profile.Vault // of the key, once this run has read or made it
	// waits are the entries that were refused since; "" stands for storing
	// new ones.
	waits map[string]bool
	// refused: the user turned the last prompt of this run down. The system
	// refuses a read without a prompt the same way, which is nobody's answer.
	refused bool
}

// Query implements perm.Item. A key read in this run is enough: the user may
// have allowed it for this once, and the next read says no again.
func (k *keychainItem) Query(ctx context.Context) perm.State {
	ch := make(chan perm.State, 1)
	go func() { ch <- k.look() }()
	select {
	case st := <-ch:
		return st
	case <-ctx.Done():
		return perm.Unknown
	}
}

func (k *keychainItem) look() perm.State {
	st := perm.Allowed
	if k.opened() == nil {
		raw, err := k.st.Get(localVaultKey)
		if st, _ = k.stands(raw, err, false); !st.Given() {
			return k.unasked(st)
		}
	}
	for _, key := range k.waiting() {
		if st := k.entry(key); !st.Given() {
			return k.unasked(st)
		}
	}
	return st
}

// unasked is st of a look, NotAsked for a refusal that is not the user's.
func (k *keychainItem) unasked(st perm.State) perm.State {
	k.mu.Lock()
	defer k.mu.Unlock()
	if st == perm.Denied && !k.refused {
		return perm.NotAsked
	}
	return st
}

// Request implements perm.Item. The system cannot take its prompt back, so it
// waits for the answer whatever ctx says. One entry may be refused after the
// key was allowed: that is Denied, and the key is there (opened).
func (k *keychainItem) Request(context.Context) (perm.State, error) {
	st, err := k.request()
	k.mu.Lock()
	defer k.mu.Unlock()
	k.refused = st == perm.Denied
	return st, err
}

func (k *keychainItem) request() (perm.State, error) {
	if k.opened() == nil {
		raw, err := k.st.Ask(localVaultKey)
		if st, err := k.stands(raw, err, true); !st.Given() {
			return st, err
		}
	}
	for _, key := range k.waiting() {
		if k.entry(key).Given() {
			continue // the prompt before was enough
		}
		err := error(ErrSecretNotFound)
		if key != "" {
			_, err = k.st.Ask(key)
		}
		if errors.Is(err, ErrSecretNotFound) {
			// There is nothing to read, only the keychain is locked:
			// reading what is there has the user unlock it.
			if _, err = k.st.Ask(localVaultKey); err == nil {
				err = k.st.Writable()
			}
		}
		switch {
		case err == nil:
			k.forget(key)
		case errors.Is(err, ErrSecretLocked), errors.Is(err, ErrSecretNotFound):
			return perm.Denied, nil // the latter: there is nothing to unlock it with
		default:
			return perm.Unknown, err
		}
	}
	if st := k.look(); st != perm.NotAsked {
		return st, nil
	}
	return perm.Denied, nil // an entry was refused meanwhile
}

// OpenSettings implements perm.Item: there is no such page.
func (k *keychainItem) OpenSettings(ctx context.Context) error {
	return perm.Items{}.OpenSettings(ctx, perm.Keychain)
}

// stands is the state that reading the key came to, with the error of an
// Unknown one. A key that is lost is nothing to allow; the first one is made
// now, with ask in front of the user.
func (k *keychainItem) stands(raw []byte, err error, ask bool) (perm.State, error) {
	var v *profile.Vault
	var damaged error
	if err == nil {
		v, damaged = openLocalVaultKey(raw)
	}
	k.mu.Lock()
	keep := k.hasSealed
	switch {
	case errors.Is(err, ErrSecretNotFound):
		k.lost = errVaultKeyMissing
	case errors.Is(err, errors.ErrUnsupported):
		k.lost = err
	default:
		k.lost = damaged
	}
	k.mu.Unlock()
	switch {
	case v != nil:
		k.open(v)
	case !keep && (damaged != nil || errors.Is(err, ErrSecretNotFound)):
		err = k.makeKey(ask)
	}
	switch {
	case err == nil:
		return perm.Allowed, nil
	case errors.Is(err, ErrSecretNotFound), errors.Is(err, errors.ErrUnsupported):
		return perm.NotNeeded, nil
	case errors.Is(err, ErrSecretLocked):
		return perm.Denied, nil
	}
	return perm.Unknown, err
}

// giveUp has the next look make a new key in place of the one that is lost.
func (k *keychainItem) giveUp() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.hasSealed = false
}

// first reports whether a look makes a key when there is none.
func (k *keychainItem) first() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return !k.hasSealed
}

// whyLost is errVaultKeyMissing, errVaultKeyDamaged or errors.ErrUnsupported
// when the last look found no key that could be read, else nil.
func (k *keychainItem) whyLost() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.lost
}

// makeKey makes the first key. Only one at a time does: a second key would
// take the place of the first, and what that has sealed would be lost.
func (k *keychainItem) makeKey(ask bool) error {
	if ask {
		k.making.Lock()
	} else if !k.making.TryLock() {
		return keychain.ErrNoAnswer // not yet; nobody waits for the user here
	}
	defer k.making.Unlock()
	if k.opened() != nil {
		return nil
	}
	if raw, err := k.st.Get(localVaultKey); err == nil {
		if v, err := openLocalVaultKey(raw); err == nil { // made meanwhile
			k.open(v)
			return nil
		}
	} else if !errors.Is(err, ErrSecretNotFound) {
		return err
	}
	set := k.st.Set
	if ask {
		set = k.st.AskSet
	}
	v, err := newLocalVaultKey(set)
	if err == nil {
		k.open(v)
	}
	return err
}

// entry is whether what was refused about key (waits) would be now.
func (k *keychainItem) entry(key string) perm.State {
	err := error(ErrSecretNotFound)
	if key != "" {
		_, err = k.st.Get(key)
	}
	if errors.Is(err, ErrSecretNotFound) {
		err = k.st.Writable()
	}
	switch {
	case errors.Is(err, ErrSecretLocked):
		return perm.Denied
	case errors.Is(err, keychain.ErrNoAnswer):
		return perm.Unknown
	}
	k.forget(key) // another error is none that the user could help
	return perm.Allowed
}

func (k *keychainItem) waiting() []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Sorted(maps.Keys(k.waits))
}

func (k *keychainItem) forget(key string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.waits, key)
}

// note keeps what an access to key by the service came to.
func (k *keychainItem) note(key string, err error) {
	if errors.Is(err, ErrSecretLocked) {
		k.mu.Lock()
		defer k.mu.Unlock()
		if k.waits == nil {
			k.waits = map[string]bool{}
		}
		k.waits[key] = true
	} else if err == nil {
		k.forget(key)
	}
}

func (k *keychainItem) open(v *profile.Vault) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.vault, k.lost = v, nil
}

// opened returns the vault of the key, nil while it was not read.
func (k *keychainItem) opened() *profile.Vault {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.vault
}

// keychainAtStart is how the permission stands when the start could not read
// or make the key, with vaultErr, and a later look may; else "".
func keychainAtStart(vaultErr error) perm.State {
	switch {
	case vaultErr == nil, errors.Is(vaultErr, errVaultKeyMissing), errors.Is(vaultErr, errVaultKeyDamaged),
		errors.Is(vaultErr, errors.ErrUnsupported):
		return ""
	case errors.Is(vaultErr, ErrSecretLocked):
		return perm.NotAsked
	}
	return perm.Unknown // no answer in time, or an error of the system
}

// watchedSecrets is the keychain as the service uses it: what it refuses
// makes perm.Keychain missing.
type watchedSecrets struct {
	SecretStore
	k *keychainItem
}

// isCopy reports whether key is a link or a node's credential. Lanflow has
// those on its disk too, so the user is not asked about each of them.
func isCopy(key string) bool {
	return strings.HasPrefix(key, "sub-") || strings.HasPrefix(key, "node-")
}

func (w watchedSecrets) Get(key string) ([]byte, error) {
	v, err := w.SecretStore.Get(key)
	if !isCopy(key) {
		w.k.note(key, err)
	}
	return v, err
}

func (w watchedSecrets) Set(key string, value []byte) error {
	err := w.SecretStore.Set(key, value)
	if isCopy(key) {
		key = ""
	}
	w.k.note(key, err)
	return err
}

// authNeeded makes an AuthError of err, of an API method, when the keychain
// refused: the page asks the user and calls again.
func (s *Service) authNeeded(err error) error {
	if errors.Is(err, ErrSecretLocked) {
		if aerr := s.needPermission(perm.Keychain); aerr != nil {
			return aerr
		}
	}
	return err
}

// keyCame reports whether there is a key that is not in use yet: found where
// it was lost before, or made in its place, when the permission was not missing,
// or allowed while another entry is still refused, when it stays missing.
func (s *Service) keyCame() bool {
	k, ok := s.d.perms[perm.Keychain].(*keychainItem)
	return ok && s.localVault() == nil && k.opened() != nil
}

// keychainGiven is what follows perm.Keychain (deps.permGiven).
func (s *Service) keychainGiven(ctx context.Context) error {
	s.opMu.Lock()
	came := s.unlock()
	s.opMu.Unlock()
	err := s.sealStored(ctx)
	if came {
		s.keyInUse()
	}
	s.keyEntered() // there may be no key at all
	s.retrySecrets()
	// Now, too: with automatic sync off nothing else comes to it.
	if due, pw := s.webdavDue(); due && pw != "" {
		_, _ = s.takePassword(passwordOffer{from: passwordDue})
	}
	return err
}

// sealAtStart does sealStored for what earlier runs have left, beside the
// start. A failure is a Problem of the permission, where there is one.
func (s *Service) sealAtStart() {
	if s.localVault() == nil {
		return
	}
	if _, ok := s.d.perms[perm.Keychain].(*keychainItem); !ok {
		s.goBackground(func() {
			if err := s.sealStored(s.rootCtx); err != nil {
				s.alog.Errorf("local vault: seal what is in the clear: %v", err)
			}
		})
		return
	}
	a := &s.perms
	a.mu.Lock()
	f := a.followLocked(askKey{id: perm.Keychain})
	a.mu.Unlock()
	s.follow(f, s.sealStored)
}

// sealAgain does what follows perm.Keychain once more when it failed: the
// user has clicked for the permission again, which is given.
func (s *Service) sealAgain() error {
	if _, ok := s.d.perms[perm.Keychain].(*keychainItem); !ok {
		return nil
	}
	key := askKey{id: perm.Keychain}
	a := &s.perms
	a.mu.Lock()
	failed := a.problems[key] != nil
	a.mu.Unlock()
	if !failed {
		return nil
	}
	return s.followAgain(key)
}

// sealStored seals what the disk has in the clear, from when there was no key,
// once the key is in use (unlock). It goes by what is on the disk, so it makes
// up for one that failed or did not come to its end. What the key does not open
// stays as it is.
func (s *Service) sealStored(context.Context) error {
	if s.localVault() == nil {
		return nil
	}
	err := s.sealSettings()
	if st, ok := s.d.store.(interface{ Reseal() error }); ok {
		err = errors.Join(err, st.Reseal())
	}
	return errors.Join(err, s.sealBackups())
}

// retrySecrets has what the keychain refused tried again now, not when its
// time is up.
func (s *Service) retrySecrets() {
	for _, sl := range []*secretSlot{s.webdavSlot(), s.webdavBackupKeySlot(), s.tokenSlot(), s.tsKeySlot()} {
		sl.mu.Lock()
		if sl.err != nil {
			sl.err, sl.asked = nil, false
		}
		sl.mu.Unlock()
	}
	ls := &s.cs.links
	ls.mu.Lock()
	clear(ls.failed)
	ls.mu.Unlock()
	s.cs.mu.Lock()
	if !s.cs.held.retryAt.IsZero() {
		s.cs.held.retryAt = s.d.now()
	}
	s.cs.dirty = true
	s.cs.mu.Unlock()
	s.em.emit(TopicSettings)
}
