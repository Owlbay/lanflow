package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/keychain"
	"lanflow/internal/platform/perm"
	"lanflow/internal/profile"
)

// The passwords of this machine where the system asks about its keychain
// (SecretAsker: macOS, Linux; specs/permission-on-use §3.1). The keychain has
// one entry, the local vault key, for the user to allow once; what else was
// there is sealed with that key in <DataDir>/secrets.json (0600). The entries
// of earlier versions move there one by one, each the first time it is used:
//
//  1. read the entry, without a prompt
//  2. write the value to the file, marked old: the keychain may have it too
//  3. read the file back and compare
//  4. delete the entry
//  5. take the mark off
//
// Whatever ends in between, the value is in the entry, in the file or, the
// same, in both. From step 2 on the file counts and the entry is only there to
// be deleted: a value stored since is not written over, and one that was
// removed (gone) does not come back with the entry. Only when the local vault
// key is lost before step 4 the entry counts once more.

const localSecretsFile = "secrets.json"

// errSecretLost is of a value that is sealed with a key that is gone.
var errSecretLost = errors.New("sealed with a local vault key that is gone")

// localPasswords are the keys that model.Unreadable.Passwords names, which the
// user enters again. The key of the sync passphrase is not among them: the sync
// page asks for the passphrase by itself. Nor is the one of the backup
// passphrase, which no page has a place for: backups say so (secretLost).
var localPasswords = map[string]string{
	webdavSecretKey:  model.UnreadableWebDAV,
	tsAuthKeyKey:     model.UnreadableTailscale,
	feedbackTokenKey: model.UnreadableFeedback,
}

// isCopy reports whether key is a link or a node's credential. Lanflow has
// those with the subscription or the node too, so the user is not asked about
// each of them.
func isCopy(key string) bool {
	return strings.HasPrefix(key, "sub-") || strings.HasPrefix(key, "node-")
}

// localSecret is one record of the file. Without one, the keychain may have an
// entry.
type localSecret struct {
	Value profile.Stored `json:"value"`          // in the clear until there is a key
	Gone  bool           `json:"gone,omitempty"` // removed by the user, with Old
	Old   oldEntry       `json:"old,omitempty"`
}

// oldEntry is what the keychain may still have beside a record, for dropOld.
type oldEntry string

const (
	oldSame  oldEntry = "same"  // the value of the record, which came from there
	oldStale oldEntry = "stale" // one that the user has replaced or removed since
)

// localSecretMark is before every value that is stored: one that looks sealed is
// sealed like the others.
const localSecretMark = "v:"

func localSecretAAD(key string) string { return "local-secrets/v1/" + key }

func sealLocalSecret(v *profile.Vault, key string, value []byte) (profile.Stored, error) {
	return v.SealString(localSecretAAD(key), localSecretMark+string(value))
}

func (r localSecret) open(v *profile.Vault, key string) ([]byte, error) {
	text, err := v.OpenString(localSecretAAD(key), r.Value)
	if err != nil {
		return nil, err
	}
	text, ok := strings.CutPrefix(text, localSecretMark)
	if !ok {
		return nil, profile.ErrVaultDecrypt
	}
	return []byte(text), nil
}

// localSecretsError is one of the file, not of the keychain.
type localSecretsError struct{ error }

func (e localSecretsError) Unwrap() error { return e.error }

// localSecrets is the SecretStore of the service where the system asks.
type localSecrets struct {
	s    *Service
	st   SecretAsker
	k    *keychainItem
	path string

	// op is held while something moves or is written, also across the keychain,
	// which answers within seconds as it does not prompt. A service lock may be
	// held outside of it, and none is taken inside.
	op sync.Mutex

	mu      sync.Mutex // innermost
	loaded  bool
	err     error // why the file could not be read; nothing is written over it
	recs    map[string]localSecret
	waits   map[string]bool   // entries the keychain has refused since
	given   map[string][]byte // entries the user allowed, for this once maybe, that are not in the file yet
	turn    map[string]int    // counts Set and Delete
	denied  map[string]int    // entries the user refused in this run, in the order of that: asked about last
	denials int
}

func newLocalSecrets(dir string, st SecretAsker) *localSecrets {
	return &localSecrets{st: st, path: filepath.Join(dir, localSecretsFile),
		waits: map[string]bool{}, given: map[string][]byte{}, turn: map[string]int{}, denied: map[string]int{}}
}

func (l *localSecrets) logf(format string, args ...any) {
	if l.s != nil && l.s.alog != nil {
		l.s.alog.Warnf("local secrets: "+format, args...)
	}
}

func (l *localSecrets) vault() *profile.Vault { return l.s.localVault() }

// ---- the file ----

// all returns the records, which nobody changes in place.
func (l *localSecrets) all() (map[string]localSecret, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.loaded {
		l.recs, l.err = readLocalSecrets(l.path)
		if errors.Is(l.err, errLocalSecretsDamaged) {
			// Nothing in it can be told from the rest: it is kept, and what the
			// keychain still has is used.
			aside, err := keepAside(l.path, time.Now())
			if err != nil {
				l.err = err
			} else {
				l.logf("the file is damaged and kept as %s", filepath.Base(aside))
				l.recs, l.err = map[string]localSecret{}, nil
			}
		}
		l.loaded = l.err == nil
	}
	if l.err != nil {
		return nil, localSecretsError{fmt.Errorf(strings.Replace(i18n.T("读取密码文件失败：%v"), "%v", "%w", 1), l.err)}
	}
	return l.recs, nil
}

var errLocalSecretsDamaged = errors.New("not a file of Lanflow's")

func readLocalSecrets(path string) (map[string]localSecret, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return map[string]localSecret{}, nil
	}
	if err != nil {
		return nil, err
	}
	return parseLocalSecrets(data)
}

func parseLocalSecrets(data []byte) (map[string]localSecret, error) {
	var recs map[string]localSecret
	if json.Unmarshal(data, &recs) != nil || recs == nil {
		return nil, errLocalSecretsDamaged // what json says may quote the file
	}
	return recs, nil
}

// save has change made to the records, on the disk first, and reads them back:
// want are the values that have to be there then. op held.
func (l *localSecrets) save(change func(recs map[string]localSecret), want map[string][]byte) error {
	recs, err := l.all()
	if err != nil {
		return err
	}
	recs = maps.Clone(recs)
	change(recs)
	data, err := json.MarshalIndent(recs, "", "  ")
	if err == nil {
		err = writeFileAtomic(l.path, append(data, '\n'), 0o600)
	}
	var got []byte
	if err == nil {
		got, err = os.ReadFile(l.path)
	}
	if err == nil {
		if recs, err = parseLocalSecrets(got); err == nil {
			for key, value := range want {
				if has, oerr := recs[key].open(l.vault(), key); oerr != nil || !bytes.Equal(has, value) {
					err = errors.New("read back differently")
				}
			}
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err != nil {
		l.loaded = false // the disk says what became of it
		return localSecretsError{fmt.Errorf(strings.Replace(i18n.T("保存密码文件失败：%v"), "%v", "%w", 1), err)}
	}
	l.recs = recs
	return nil
}

// ---- SecretStore ----

// lookup is Get of what the file has; known is false when it has nothing about
// key, or lost what the keychain may still have.
func (l *localSecrets) lookup(key string) (value []byte, known bool, err error) {
	recs, err := l.all()
	if err != nil {
		return nil, true, err
	}
	r, ok := recs[key]
	switch {
	case !ok:
		return nil, false, nil
	case r.Gone:
		return nil, true, ErrSecretNotFound
	}
	v := l.vault()
	if value, err = r.open(v, key); err == nil {
		return value, true, nil
	}
	if v == nil && l.k.whyLost() == nil {
		return nil, true, ErrSecretLocked // the key is what is to be allowed
	}
	return nil, r.Old != oldSame, errSecretLost
}

// Get returns the value of the file, or of the entry in the keychain, which
// moves to the file once there is a key to seal it with.
func (l *localSecrets) Get(key string) ([]byte, error) {
	if key == localVaultKey {
		return nil, ErrSecretNotFound // sealed with itself it would be lost
	}
	if v, known, err := l.lookup(key); known {
		return v, err
	}
	l.op.Lock()
	defer l.op.Unlock()
	_, known, lost := l.lookup(key)
	if known { // meanwhile
		v, _, err := l.lookup(key)
		return v, err
	}
	v, err := l.entry(key)
	if lost != nil && errors.Is(err, ErrSecretNotFound) {
		err = errSecretLost
		if serr := l.save(func(recs map[string]localSecret) { recs[key] = localSecret{Value: recs[key].Value} }, nil); serr != nil {
			l.logf("%v", serr)
		}
	}
	if lost != nil && errors.Is(err, errors.ErrUnsupported) {
		err = errSecretLost // for now: the keychain is not there to be asked
	}
	if err != nil {
		l.refused(key, err)
		return nil, err
	}
	l.move(key, v)
	return v, nil
}

// entry reads what is in the keychain, or what the user has allowed of it. op
// held.
func (l *localSecrets) entry(key string) ([]byte, error) {
	l.mu.Lock()
	v, ok := l.given[key]
	l.mu.Unlock()
	if ok {
		return v, nil
	}
	return l.st.Get(key)
}

// move puts value, of the entry of key, into the file and deletes the entry. On
// a failure that stays, and the next use tries again. op held.
func (l *localSecrets) move(key string, value []byte) {
	l.settled(key)
	v := l.vault()
	if v == nil {
		return // seal comes back to it, or the next use
	}
	sealed, err := sealLocalSecret(v, key, value)
	if err == nil {
		err = l.save(func(recs map[string]localSecret) { recs[key] = localSecret{Value: sealed, Old: oldSame} },
			map[string][]byte{key: value})
	}
	if err != nil {
		l.logf("%s stays in the keychain: %v", key, err)
		return
	}
	l.forget(key)
	l.dropOld(key)
}

// dropOld deletes the entries of keys, where the file has the value, and can be
// read, or a later one. Those that the keychain does not confirm to be gone keep
// their mark, for seal: at the next start, or when the key is given. op held.
func (l *localSecrets) dropOld(keys ...string) {
	recs, _ := l.all()
	v := l.vault()
	var done []string
	for _, key := range keys {
		r := recs[key]
		if _, err := r.open(v, key); r.Old == "" || r.Old == oldSame && err != nil {
			continue
		}
		var err error
		for range 2 { // Get may find a copy of a version before (main_secrets.go), and brings it here
			if err = l.st.Delete(key); err != nil && !errors.Is(err, ErrSecretNotFound) {
				break
			}
			if _, err = l.st.Get(key); err != nil {
				break
			}
		}
		if errors.Is(err, ErrSecretNotFound) {
			done = append(done, key)
			continue
		}
		l.logf("the entry of %s is still in the keychain: %v", key, err)
		if errors.Is(err, keychain.ErrNoAnswer) {
			break // nor would it for the others
		}
	}
	if len(done) == 0 {
		return
	}
	if err := l.save(func(recs map[string]localSecret) {
		for _, key := range done {
			if r := recs[key]; r.Gone {
				delete(recs, key)
			} else {
				r.Old = ""
				recs[key] = r
			}
		}
	}, nil); err != nil {
		l.logf("%v", err)
	}
}

// Set stores value in the file, in the clear while there is no key (seal). The
// keychain need not give an entry of key for that: it is only deleted.
func (l *localSecrets) Set(key string, value []byte) error {
	if key == localVaultKey {
		return errors.ErrUnsupported
	}
	l.op.Lock()
	defer l.op.Unlock()
	recs, err := l.all()
	if err != nil {
		return err
	}
	v := l.vault()
	r, known := recs[key]
	old, reachable := r.Old != "", true
	if known {
		if has, err := r.open(v, key); err == nil && !r.Gone && !old && bytes.Equal(has, value) && (v == nil || r.Value.Sealed()) {
			return nil
		}
	} else {
		switch _, err := l.entry(key); {
		case err == nil:
			old = true
		case errors.Is(err, ErrSecretNotFound):
		case errors.Is(err, errors.ErrUnsupported):
			return err // the caller has a place for it
		default:
			old, reachable = true, !errors.Is(err, keychain.ErrNoAnswer)
		}
	}
	sealed, err := sealLocalSecret(v, key, value)
	if err != nil {
		return localSecretsError{err}
	}
	r = localSecret{Value: sealed}
	if old {
		r.Old = oldStale
	}
	if err := l.save(func(recs map[string]localSecret) { recs[key] = r },
		map[string][]byte{key: value}); err != nil {
		return err
	}
	l.changed(key)
	if old && reachable {
		l.dropOld(key)
	}
	return nil
}

// Delete removes key from the file and the keychain, which need not give it for
// that. That it is gone is in the file until the keychain has confirmed it.
func (l *localSecrets) Delete(key string) error {
	if key == localVaultKey {
		return errors.ErrUnsupported
	}
	l.op.Lock()
	defer l.op.Unlock()
	recs, err := l.all()
	if err != nil {
		return err
	}
	r, known := recs[key]
	// An earlier version may have stored one since, also beside a record. A
	// keychain that is not there today may still have the entry of Old.
	if _, err = l.st.Get(key); errors.Is(err, ErrSecretNotFound) || errors.Is(err, errors.ErrUnsupported) && r.Old == "" {
		if known {
			err = l.save(func(recs map[string]localSecret) { delete(recs, key) }, nil)
		}
		if err == nil || !known {
			l.changed(key)
		}
		return err
	}
	if err := l.save(func(recs map[string]localSecret) { recs[key] = localSecret{Gone: true, Old: oldStale} }, nil); err != nil {
		return err
	}
	l.changed(key)
	l.dropOld(key)
	return nil
}

// ---- entries the user has to allow ----

// refused notes that the keychain does not give key without asking the user,
// who finds it among what waits for them.
func (l *localSecrets) refused(key string, err error) {
	if !errors.Is(err, ErrSecretLocked) || isCopy(key) {
		return
	}
	l.mu.Lock()
	was := l.waits[key]
	l.waits[key] = true
	l.mu.Unlock()
	if !was {
		l.tell()
	}
}

// tell has the user find what waits for them, or no longer does. The key comes
// first.
func (l *localSecrets) tell() {
	if l.k.opened() != nil || l.k.whyLost() != nil {
		l.s.goBackground(l.s.secretsWait)
	}
}

func (l *localSecrets) settled(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.waits, key)
}

func (l *localSecrets) forget(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.waits, key)
	delete(l.given, key)
}

// changed is forget of what a value stored or removed has taken the place of.
func (l *localSecrets) changed(key string) {
	l.mu.Lock()
	waited := l.waits[key]
	l.turn[key]++
	l.mu.Unlock()
	l.forget(key)
	if waited {
		l.tell()
	}
}

// waiting are the entries that are still refused. It moves those that no longer
// are.
func (l *localSecrets) waiting() (out []string) {
	l.mu.Lock()
	keys := slices.Sorted(maps.Keys(l.waits))
	l.mu.Unlock()
	for i, key := range keys {
		_, err := l.Get(key)
		switch {
		case errors.Is(err, keychain.ErrNoAnswer):
			return append(out, keys[i:]...) // nor would it for the others: they still are, for all that is known
		case errors.Is(err, ErrSecretLocked):
			out = append(out, key)
		default:
			l.settled(key) // any other error is none that the user could help
		}
	}
	return out
}

// ask has the system ask about each entry that waits, and moves what the user
// allows. ErrSecretLocked is a refusal: what was allowed before it has moved, and
// the next time the others come first. There is no other prompt once ctx has
// ended.
func (l *localSecrets) ask(ctx context.Context) error {
	keys := l.waiting()
	l.mu.Lock()
	slices.SortStableFunc(keys, func(a, b string) int { return l.denied[a] - l.denied[b] })
	l.mu.Unlock()
	for _, key := range keys {
		if err := ctx.Err(); err != nil {
			return err
		}
		l.mu.Lock()
		turn := l.turn[key]
		l.mu.Unlock()
		v, err := l.st.Ask(key)
		if errors.Is(err, ErrSecretLocked) {
			l.mu.Lock()
			l.denials++
			l.denied[key] = l.denials
			l.mu.Unlock()
		}
		if errors.Is(err, ErrSecretNotFound) {
			l.settled(key)
			continue
		}
		if err != nil {
			return err
		}
		l.op.Lock()
		l.mu.Lock()
		over := l.turn[key] != turn // stored or removed meanwhile, which counts
		if !over {
			l.given[key] = v
		}
		l.mu.Unlock()
		if _, known, _ := l.lookup(key); !over && !known {
			l.move(key, v)
		}
		l.op.Unlock()
	}
	return nil
}

// ---- the key ----

// seal seals what the file has in the clear, from when there was no key, and
// finishes what an earlier run or refusal has left.
func (l *localSecrets) seal() error {
	v := l.vault()
	if v == nil {
		return nil
	}
	l.waiting()
	l.op.Lock()
	defer l.op.Unlock()
	recs, err := l.all()
	if err != nil {
		return err
	}
	l.mu.Lock()
	given := maps.Clone(l.given)
	l.mu.Unlock()
	for key, value := range given {
		if _, known := recs[key]; !known {
			l.move(key, value)
		}
	}
	if recs, err = l.all(); err != nil {
		return err
	}
	sealed, want := map[string]localSecret{}, map[string][]byte{}
	var old []string
	for key, r := range recs {
		if r.Old != "" {
			old = append(old, key)
		}
		if !r.Value.InTheClear() {
			continue
		}
		value, err := r.open(v, key)
		if err != nil {
			continue // nothing of ours
		}
		if r.Value, err = sealLocalSecret(v, key, value); err != nil {
			return localSecretsError{err}
		}
		sealed[key], want[key] = r, value
	}
	if len(sealed) > 0 {
		if err := l.save(func(recs map[string]localSecret) { maps.Copy(recs, sealed) }, want); err != nil {
			return err
		}
	}
	if len(old) > 0 {
		slices.Sort(old)
		l.dropOld(l.takeNewer(old)...)
	}
	return nil
}

// takeNewer takes the values of the entries that still are what the record came
// from, or were: an earlier version, installed again for a while, may have
// stored another one since. It returns the keys whose entries are done with; one
// that is refused is, as it nearly always is what the record came from. op held.
func (l *localSecrets) takeNewer(keys []string) (done []string) {
	recs, _ := l.all()
	v := l.vault()
	for _, key := range keys {
		has, err := recs[key].open(v, key)
		if recs[key].Old != oldSame || err != nil {
			done = append(done, key)
			continue
		}
		now, err := l.st.Get(key)
		if errors.Is(err, keychain.ErrNoAnswer) {
			break // nor would it for the others
		}
		if err != nil || bytes.Equal(now, has) {
			done = append(done, key)
			continue
		}
		sealed, err := sealLocalSecret(v, key, now)
		if err == nil {
			err = l.save(func(recs map[string]localSecret) { recs[key] = localSecret{Value: sealed, Old: oldSame} },
				map[string][]byte{key: now})
		}
		if err != nil {
			l.logf("%s: %v", key, err)
			continue
		}
		done = append(done, key)
	}
	return done
}

// unreadable are the passwords that v does not open (localPasswords), by their
// names in model.Unreadable. It reads neither the disk nor the keychain.
func (l *localSecrets) unreadable(v *profile.Vault) (out []string) {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for key, name := range localPasswords {
		if r := l.recs[key]; r.Value.Sealed() && r.Old != oldSame {
			if _, err := r.open(v, key); err != nil {
				out = append(out, name)
			}
		}
	}
	slices.Sort(out)
	return out
}

// sealedOnDisk is the function of the same name for the passwords.
func (l *localSecrets) sealedOnDisk() bool {
	if l == nil {
		return false
	}
	recs, err := l.all()
	if err != nil {
		return true
	}
	for key := range localPasswords {
		if r := recs[key]; r.Value.Sealed() && r.Old != oldSame {
			return true
		}
	}
	return false
}

// unprotected reports whether the value of key is in the file in the clear, and
// stays so: there is no keychain to have a key in.
func (l *localSecrets) unprotected(key string) bool {
	if l == nil || l.vault() != nil || !errors.Is(l.k.whyLost(), errors.ErrUnsupported) {
		return false
	}
	recs, _ := l.all()
	return recs[key].Value.InTheClear()
}

// inTheClear is the function of the same name for the file.
func (l *localSecrets) inTheClear() bool {
	if l == nil {
		return false
	}
	recs, _ := l.all()
	for _, r := range recs {
		if r.Value.InTheClear() {
			return true
		}
	}
	return false
}

// secretsWait leaves the entries that the keychain refuses to the user.
func (s *Service) secretsWait() {
	if s.opNeeded(perm.MergeKeychain) {
		s.lookAtPermission(perm.Keychain) // which is given, for the page that has it
		s.skipped(string(perm.MergeKeychain))
	}
}

// mergeKeychain is what the user does for perm.MergeKeychain. One entry may be
// refused after others were allowed, which are in use then.
func (s *Service) mergeKeychain(ctx context.Context) error {
	err := s.secrets.ask(ctx)
	if err != nil {
		s.goBackground(s.secretsCame)
	}
	if errors.Is(err, ErrSecretLocked) {
		return &AuthError{Permission: perm.Keychain, State: perm.Denied, Op: perm.MergeKeychain}
	}
	return err
}

// secretsCame has everything go on that a password was missing for.
func (s *Service) secretsCame() {
	sl := s.tsKeySlot()
	sl.mu.Lock()
	node := sl.err != nil
	sl.mu.Unlock()
	s.retrySecrets()
	// Now, too: with automatic sync off nothing else comes to it.
	if due, pw := s.webdavDue(); due && pw != "" {
		_, _ = s.takePassword(passwordOffer{from: passwordDue})
	}
	if !node || s.tailscaleAuthKey() == "" {
		return
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.rootCtx.Err() == nil {
		s.reapplyLayers(i18n.T("内置 Tailscale 设置没有生效"))
	}
}
