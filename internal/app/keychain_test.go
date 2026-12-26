package app

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"lanflow/internal/model"
	"lanflow/internal/platform/keychain"
	"lanflow/internal/platform/perm"
	"lanflow/internal/profile"
)

// lockedKeychain is a keychain with entries of another build of Lanflow: the
// system gives none of them without asking the user.
type lockedKeychain struct {
	mu     sync.Mutex
	m      map[string]string
	free   map[string]bool // read without asking: allowed for good, or its own
	gets   map[string]int
	writes []string
	asks   []string
	getErr error
	user   func() error // in front of the prompt; nil: refuses
	always bool         // the user allows it for good
	shut   bool         // the keyring is locked, or there is none: nothing new is stored without asking
}

func newLockedKeychain(m map[string]string) *lockedKeychain {
	k := maps.Clone(m)
	if k == nil {
		k = map[string]string{}
	}
	return &lockedKeychain{m: k, free: map[string]bool{}, gets: map[string]int{}}
}

func (k *lockedKeychain) Get(key string) ([]byte, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.gets[key]++
	if k.getErr != nil {
		return nil, k.getErr
	}
	return k.readLocked(key, k.free[key])
}

func (k *lockedKeychain) readLocked(key string, free bool) ([]byte, error) {
	v, ok := k.m[key]
	switch {
	case !ok:
		return nil, ErrSecretNotFound
	case !free:
		return nil, ErrSecretLocked
	}
	return []byte(v), nil
}

func (k *lockedKeychain) Ask(key string) ([]byte, error) {
	k.mu.Lock()
	k.asks = append(k.asks, key)
	user := k.user
	k.mu.Unlock()
	if user == nil {
		return nil, ErrSecretLocked
	}
	if err := user(); err != nil {
		return nil, err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.free[key] = k.always
	if len(k.m) > 0 {
		k.shut = false // to read what is there it was unlocked
	}
	return k.readLocked(key, true)
}

func (k *lockedKeychain) AskSet(key string, value []byte) error {
	k.mu.Lock()
	k.asks = append(k.asks, "set "+key)
	user := k.user
	k.mu.Unlock()
	if user == nil {
		return ErrSecretLocked
	}
	if err := user(); err != nil {
		return err
	}
	k.mu.Lock()
	k.shut = false
	k.mu.Unlock()
	return k.Set(key, value)
}

func (k *lockedKeychain) Writable() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.shut {
		return ErrSecretLocked
	}
	return nil
}

func (k *lockedKeychain) get(key string) string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.m[key]
}

func (k *lockedKeychain) Set(key string, value []byte) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, err := k.readLocked(key, k.free[key]); errors.Is(err, ErrSecretLocked) || k.shut {
		return ErrSecretLocked
	}
	k.writes = append(k.writes, "set "+key)
	k.m[key], k.free[key] = string(value), true
	return nil
}

func (k *lockedKeychain) Delete(key string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.writes = append(k.writes, "delete "+key)
	delete(k.m, key)
	return nil
}

func (k *lockedKeychain) asked() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return len(k.asks)
}

// TestKeychainDenied: the vault key is there and the system would ask about
// it. Lanflow starts without a prompt; the ciphertexts go back to the disk as
// they are whatever is saved, and are not synced, not in the configuration of
// the core, not downloaded with and not written to the keychain.
// (What the core does then is T03b's part.)
func TestKeychainDenied(t *testing.T) {
	l := newLockedData(t, nil)
	folder := t.TempDir()
	s, _ := l.openWithSecrets(l.ks)
	if err := s.SetConfigSync(model.SyncFolder, folder, ""); err != nil {
		t.Fatal(err)
	}
	s.Shutdown()
	synced, err := os.ReadFile(filepath.Join(folder, "lanflow.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	want := l.sealed(t)

	ks := newLockedKeychain(l.ks.m)
	before := maps.Clone(ks.m)
	s, store := l.openWithSecrets(ks)
	if n := ks.gets[localVaultKey]; n != 1 {
		t.Errorf("the key was read %d times at the start, want 1", n)
	}
	if s.localVault() != nil {
		t.Error("a vault without the key")
	}

	// saving
	if err := s.persistSettings(); err != nil {
		t.Fatal(err)
	}
	set := s.Settings()
	set.CloseToTray = !set.CloseToTray
	if err := s.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	if _, err := s.mergeSub(l.subID, func(cur *model.Subscription) { cur.Name = "Renamed" }); err != nil {
		t.Fatal(err)
	}
	nodes := store.ManualNodes()
	nodes[0].Name = "Renamed"
	if _, err := store.SetManualNodes(nodes); err != nil {
		t.Fatal(err)
	}
	if got := l.sealed(t); !maps.EqualFunc(got, want, slices.Equal) {
		t.Fatalf("sealed values changed:\n got %v\nwant %v", got, want)
	}

	// everything that takes them elsewhere
	if y := composed(t, s); strings.Contains(y, profile.SealedPrefix) || strings.Contains(y, "n.example.com") {
		t.Errorf("configuration:\n%s", y)
	}
	if err := s.UpdateSubscription(l.subID); !heldBack(err) {
		t.Errorf("update = %v", err)
	}
	s.markSyncDirty()
	s.syncStep()
	s.writeSyncFile(folder)
	if err := second(s.SyncConfigNow(model.SyncDirPush)); !heldBack(err) {
		t.Errorf("push = %v", err)
	}
	if after, _ := os.ReadFile(filepath.Join(folder, "lanflow.yaml")); string(after) != string(synced) {
		t.Errorf("sync file changed:\n%s", after)
	}
	_ = s.storeLinkSecrets(store.List())
	_ = s.storeManualNodeSecrets(store.ManualNodes())
	if len(ks.writes) != 0 || !maps.Equal(ks.m, before) {
		t.Errorf("the keychain was written: %v", ks.writes)
	}

	// how the permission stands
	if err := s.needPermission(perm.Keychain); !errors.As(err, new(*AuthError)) {
		t.Errorf("needPermission = %v", err)
	}
	if p := s.Permissions(); len(p) != 1 || p[0].ID != perm.Keychain || p[0].State != perm.NotAsked || !p[0].Needed { // nobody was asked: that is no refusal
		t.Errorf("permissions = %+v", p)
	}
	if n := s.TakeNotices(); len(n) != 1 || n[0].Event != EvAuthNeeded || n[0].Subject != string(perm.Keychain) || n[0].System {
		t.Errorf("notices = %+v", n)
	}
	if n := ks.asked(); n != 0 {
		t.Errorf("%d prompts without a click", n)
	}

	// with the key, all of it opens again
	s.Shutdown()
	s, store = l.openWithSecrets(l.ks)
	if got := s.Settings().Advanced.Authentication; !slices.Equal(got, []string{lockedCred}) {
		t.Errorf("authentication = %v", got)
	}
	if sub, _ := store.Get(l.subID); sub.URL != lockedURL || sub.Name != "Renamed" {
		t.Errorf("subscription = %+v", sub)
	}
	if n := store.ManualNodes(); n[0].Password != lockedPass || n[0].Name != "Renamed" {
		t.Errorf("nodes = %+v", n)
	}
}

// TestKeychainPromptHoldsUpNothing: while the user has the prompt in front of
// them, what runs in the background learns at once that the keychain is not
// allowed, and the rest of Lanflow goes on.
func TestKeychainPromptHoldsUpNothing(t *testing.T) {
	l := newLockedData(t, nil)
	ks := newLockedKeychain(l.ks.m)
	shown, answer := make(chan struct{}), make(chan error)
	ks.user = func() error { close(shown); return <-answer }
	s, _ := l.openWithSecrets(ks)
	asked := make(chan error, 1)
	go func() { asked <- s.RequestPermissions([]Permission{perm.Keychain}) }()
	<-shown
	within(t, "background work", func() {
		if err := s.Authorize(OnSync, perm.Keychain, Work{Do: func(Source) error { t.Error("done without the key"); return nil }}); !errors.As(err, new(*AuthError)) {
			t.Errorf("Authorize = %v", err)
		}
	})
	within(t, "a call of the API", func() {
		if err := s.needPermission(perm.Keychain); !errors.As(err, new(*AuthError)) {
			t.Errorf("needPermission = %v", err)
		}
	})
	within(t, "a password", func() {
		if _, err := s.loadPassword(); err != nil { // none is stored
			t.Errorf("loadPassword = %v", err)
		}
	})
	within(t, "saving", func() {
		if err := s.persistSettings(); err != nil {
			t.Error(err)
		}
	})
	answer <- nil
	if err := <-asked; err != nil {
		t.Errorf("RequestPermissions = %v", err)
	}
	if n := ks.asked(); n != 1 {
		t.Errorf("%d prompts, want 1", n)
	}
	if err := s.needPermission(perm.Keychain); err != nil { // allowed for this once
		t.Errorf("allowed, and yet: %v", err)
	}
}

// TestGivenWithAKeychain: where the keychain has a prompt, what follows the
// other permissions still does.
func TestGivenWithAKeychain(t *testing.T) {
	saved := Secrets
	t.Cleanup(func() { Secrets = saved })
	Secrets = newLockedKeychain(nil)
	h := newHarness(t, nil)
	for _, id := range []Permission{perm.Keychain, perm.Location, perm.Helper} {
		if h.s.d.permGiven[id] == nil {
			t.Errorf("nothing follows %s", id)
		}
	}
}

// TestKeychainGivenIsAChange: the start notes that the permission is missing,
// so that what follows it (deps.permGiven) runs when it comes.
func TestKeychainGivenIsAChange(t *testing.T) {
	l := newLockedData(t, nil)
	for name, c := range map[string]struct {
		getErr error // at the start
		give   func(*Service, *lockedKeychain) error
	}{
		"in the prompt": {nil, func(s *Service, ks *lockedKeychain) error {
			ks.user = func() error { return nil }
			return s.RequestPermissions([]Permission{perm.Keychain})
		}},
		"outside Lanflow": {nil, func(s *Service, ks *lockedKeychain) error {
			ks.free[localVaultKey] = true // the keyring was unlocked, say
			return s.needPermission(perm.Keychain)
		}},
		"an error at the start": {errors.New("secret service: disconnected"), func(s *Service, ks *lockedKeychain) error {
			ks.getErr, ks.free[localVaultKey] = nil, true
			return s.needPermission(perm.Keychain)
		}},
		"no answer at the start": {keychain.ErrNoAnswer, func(s *Service, ks *lockedKeychain) error {
			ks.getErr, ks.free[localVaultKey] = nil, true
			return s.needPermission(perm.Keychain)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			ks := newLockedKeychain(l.ks.m)
			ks.getErr = c.getErr
			s, _ := l.openWithSecrets(ks)
			came := make(chan bool, 1)
			s.d.permGiven = map[Permission]permAfter{perm.Keychain: func(context.Context) error {
				came <- s.d.perms[perm.Keychain].(*keychainItem).opened() != nil
				return nil
			}}
			if err := c.give(s, ks); err != nil {
				t.Fatal(err)
			}
			select {
			case ok := <-came:
				if !ok {
					t.Error("given without the vault")
				}
			case <-time.After(10 * time.Second):
				t.Fatal("nothing followed")
			}
		})
	}
}

// TestKeychainItem: what reading the key says about the permission.
func TestKeychainItem(t *testing.T) {
	good := newFakeSecrets()
	if _, err := loadOrCreateLocalVault(good, false); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("keychain: read: no data")
	for name, c := range map[string]struct {
		m      map[string]string
		free   bool
		getErr error
		sealed bool // something on the disk is
		shut   bool
		user   func() error
		query  perm.State
		answer perm.State
		err    error
		after  perm.State // Query again
	}{
		"allowed before": {m: good.m, free: true, user: func() error { return nil }, query: perm.Allowed, answer: perm.Allowed, after: perm.Allowed},
		"allowed once":   {m: good.m, user: func() error { return nil }, query: perm.NotAsked, answer: perm.Allowed, after: perm.Allowed},
		"refused":        {m: good.m, query: perm.NotAsked, answer: perm.Denied, after: perm.Denied},
		"key lost":       {sealed: true, query: perm.NotNeeded, user: func() error { return nil }, answer: perm.NotNeeded, after: perm.NotNeeded},
		"key lost, keyring locked": {sealed: true, shut: true, query: perm.NotNeeded, user: func() error { return nil },
			answer: perm.NotNeeded, after: perm.NotNeeded},
		"no key yet":                  {query: perm.Allowed, user: func() error { return nil }, answer: perm.Allowed, after: perm.Allowed},
		"no key yet, no keyring":      {shut: true, query: perm.NotAsked, user: func() error { return nil }, answer: perm.Allowed, after: perm.Allowed},
		"no key yet, keyring refused": {shut: true, query: perm.NotAsked, answer: perm.Denied, after: perm.Denied},
		"no keychain": {getErr: errors.ErrUnsupported, user: func() error { return errors.ErrUnsupported },
			query: perm.NotNeeded, answer: perm.NotNeeded, after: perm.NotNeeded},
		"no answer": {m: good.m, getErr: keychain.ErrNoAnswer, user: func() error { return boom },
			query: perm.Unknown, answer: perm.Unknown, err: boom, after: perm.Unknown},
	} {
		t.Run(name, func(t *testing.T) {
			ks := newLockedKeychain(c.m)
			ks.free[localVaultKey], ks.getErr, ks.user = c.free, c.getErr, c.user
			ks.shut = c.shut
			k := &keychainItem{st: ks, hasSealed: c.sealed}
			ctx := context.Background()
			if got := k.Query(ctx); got != c.query || ks.asked() != 0 {
				t.Errorf("Query = %v with %d prompts, want %v", got, ks.asked(), c.query)
			}
			if got, err := k.Request(ctx); got != c.answer || !errors.Is(err, c.err) {
				t.Errorf("Request = %v, %v, want %v, %v", got, err, c.answer, c.err)
			}
			if got := k.Query(ctx); got != c.after {
				t.Errorf("Query after = %v, want %v", got, c.after)
			}
			if (k.opened() != nil) != (c.after == perm.Allowed) {
				t.Errorf("vault = %v", k.opened())
			}
		})
	}
	// A keychain that hangs does not hold Query up.
	stuck := &stuckSecrets{ch: make(chan struct{})}
	defer close(stuck.ch)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	within(t, "Query", func() {
		if got := (&keychainItem{st: stuck}).Query(ctx); got != perm.Unknown {
			t.Errorf("Query = %v", got)
		}
	})
}

type stuckSecrets struct {
	lockedKeychain
	ch chan struct{}
}

func (s *stuckSecrets) Get(string) ([]byte, error) { <-s.ch; return nil, ErrSecretLocked }

// TestSyncKeyIsReadAgain: a sync-key that could not be read is not taken for
// none for the rest of the run.
func TestSyncKeyIsReadAgain(t *testing.T) {
	h := newHarness(t, nil)
	ks := newLockedKeychain(map[string]string{syncKeySecret: `{"salt":"s","key":"a2V5"}`})
	h.s.cs.secrets = ks
	if k, err := h.s.readStoredKey(); k != nil || !errors.Is(err, ErrSecretLocked) {
		t.Fatalf("key = %+v, %v", k, err)
	}
	ks.free[syncKeySecret] = true
	for range 2 {
		if k, err := h.s.readStoredKey(); err != nil || k == nil || k.Salt != "s" {
			t.Fatalf("key = %+v, %v once it is allowed", k, err)
		}
	}
	if n := ks.gets[syncKeySecret]; n != 2 {
		t.Errorf("%d reads, want 2", n)
	}
}

// TestUnreadSettingsAreKept: when settings.json cannot be read, saving puts
// it aside with the sealed values in it, and does not write the defaults over
// it.
func TestUnreadSettingsAreKept(t *testing.T) {
	l := newLockedData(t, nil)
	path := filepath.Join(l.dir, settingsFile)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	broken := data[:len(data)-3]
	if err := os.WriteFile(path, broken, 0o600); err != nil {
		t.Fatal(err)
	}
	s, _ := l.openWithSecrets(l.ks)
	if err := s.sealStored(context.Background()); err != nil {
		t.Errorf("nothing of it is to be sealed: %v", err)
	}
	// A save that fails leaves the file where it is, whichever step fails: the
	// copy, or with that there the new file.
	for _, kept := range []bool{false, true} {
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			break // a directory nobody can write in takes more there
		}
		copied := ""
		if kept {
			if copied, err = keepAside(path, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Chmod(l.dir, 0o500); err != nil {
			t.Fatal(err)
		}
		err := s.persistSettings()
		if cerr := os.Chmod(l.dir, 0o700); cerr != nil {
			t.Fatal(cerr)
		}
		if err == nil {
			t.Fatal("saved")
		}
		if got, _ := os.ReadFile(path); string(got) != string(broken) {
			t.Fatalf("after a failed save (copy there: %v): %q", kept, got)
		}
		if !s.settingsUnread {
			t.Error("the next save would not keep it")
		}
		if kept { // the save that works makes its own
			if err := os.Remove(copied); err != nil {
				t.Fatal(err)
			}
		}
	}
	for range 2 {
		if err := s.persistSettings(); err != nil {
			t.Fatal(err)
		}
	}
	kept, _ := filepath.Glob(path + ".unread-*")
	if len(kept) != 1 {
		t.Fatalf("kept files = %v", kept)
	}
	if got, _ := os.ReadFile(kept[0]); string(got) != string(broken) {
		t.Errorf("kept:\n%s", got)
	}
	if _, err := loadSettings(l.dir); err != nil {
		t.Errorf("the new file: %v", err)
	}
}

// TestKeepAside: the copy is made before anything else, once, and never in
// place of another one.
func TestKeepAside(t *testing.T) {
	dir := t.TempDir()
	path, now := filepath.Join(dir, settingsFile), time.Now()
	if aside, err := keepAside(path, now); err != nil || aside != "" {
		t.Errorf("no file: %q, %v", aside, err)
	}
	for i, text := range []string{"first", "second"} {
		mode := os.FileMode(0) // not readable either
		if runtime.GOOS == "windows" {
			mode = 0o600
		}
		if err := writeFileAtomic(path, []byte(text), mode); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if _, err := keepAside(path, now.Add(time.Duration(i)*time.Second)); err != nil {
				t.Fatal(err)
			}
		}
		if names, _ := filepath.Glob(path + ".unread-*"); len(names) != i+1 {
			t.Errorf("kept %v", names)
		}
	}
	if err := writeFileAtomic(path, []byte("third"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := keepAside(path, now); err == nil {
		t.Error("a copy took the place of another")
	}
}

// TestFirstKeyNeedsConsent: there is no key yet, and storing one would take a
// prompt (a locked keyring, or none). The start does not prompt, and the
// permission is missing, not needless. Once the user agrees the key is made,
// and what was stored in the clear meanwhile is sealed.
func TestFirstKeyNeedsConsent(t *testing.T) {
	const link, pass, cred, source = "https://x.example/tok", "node-pass", "u:p4ssw0rd", "https://agg.example/tok"
	for name, give := range map[string]func(*testing.T, *Service, *lockedKeychain){
		"in the prompt": func(t *testing.T, s *Service, ks *lockedKeychain) {
			if err := s.RequestPermissions([]Permission{perm.Keychain}); err == nil {
				t.Error("refused, and yet given")
			}
			if s.localVault() != nil || ks.get(localVaultKey) != "" {
				t.Error("a key that was refused")
			}
			ks.user = func() error { return nil }
			if err := s.RequestPermissions([]Permission{perm.Keychain}); err != nil {
				t.Errorf("RequestPermissions = %v", err)
			}
		},
		"outside Lanflow": func(t *testing.T, s *Service, ks *lockedKeychain) {
			ks.mu.Lock()
			ks.shut = false
			ks.mu.Unlock()
			if err := s.Authorize(OnSync, perm.Keychain, Work{Do: func(Source) error { return nil }}); err != nil {
				t.Errorf("Authorize = %v", err)
			}
			if n := ks.asked(); n != 0 {
				t.Errorf("%d prompts", n)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			saved := Secrets
			t.Cleanup(func() { Secrets = saved })
			h, dir := newHarness(t, nil), t.TempDir()
			ks := newLockedKeychain(nil)
			ks.shut = true
			Secrets = ks
			open := func() (*Service, *profile.Store) {
				store, err := profile.Open(dir)
				if err != nil {
					t.Fatal(err)
				}
				d := h.s.d
				d.store = store
				s, err := newServiceWith(Options{DataDir: dir, LogDir: t.TempDir(), CacheDir: t.TempDir(), ResourceDir: t.TempDir()}, d)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(s.Shutdown)
				return s, store
			}
			s, store := open()
			if n := ks.asked(); n != 0 {
				t.Fatalf("%d prompts at the start", n)
			}
			if p := s.Permissions(); len(p) != 1 || p[0].State != perm.NotAsked {
				t.Errorf("permissions = %+v", p)
			}
			if err := s.needPermission(perm.Keychain); !errors.As(err, new(*AuthError)) {
				t.Errorf("needPermission = %v", err)
			}
			if _, err := store.Put(model.Subscription{Name: "Main", Source: urlSubscriptionK, URL: link}); err != nil {
				t.Fatal(err)
			}
			if _, err := store.SetManualNodes([]model.ManualNode{{Name: "N1", Type: model.ProxyTypeTrojan, Server: "n.example.com", Port: 443, Password: pass}}); err != nil {
				t.Fatal(err)
			}
			agg, err := store.Put(model.Subscription{Name: "Agg", Source: model.SourceAggregate})
			if err != nil {
				t.Fatal(err)
			}
			spec := model.AggregateSpec{Version: model.AggregateSpecVersion, Sources: []model.AggregateSource{{ID: "s1", Kind: model.AggSourceURL, URL: source}}}
			if err := store.SetAggregateSpec(agg.ID, spec); err != nil {
				t.Fatal(err)
			}
			set := s.Settings()
			set.Advanced.Authentication = []string{cred}
			if err := s.SaveSettings(set); err != nil {
				t.Fatal(err)
			}
			clearText := func() (found []string) {
				_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
					if err != nil || d.IsDir() || filepath.Ext(p) != ".json" {
						return err
					}
					data, _ := os.ReadFile(p)
					for _, v := range []string{link, pass, cred, source} {
						if strings.Contains(string(data), v) {
							found = append(found, v)
						}
					}
					return nil
				})
				return found
			}
			if got := clearText(); len(got) != 4 {
				t.Fatalf("in the clear: %v", got)
			}

			give(t, s, ks)
			if err := s.needPermission(perm.Keychain); err != nil {
				t.Errorf("needPermission afterwards = %v", err)
			}
			if s.localVault() == nil || ks.get(localVaultKey) == "" {
				t.Fatal("no key")
			}
			if got := clearText(); len(got) != 0 {
				t.Errorf("still in the clear: %v", got)
			}
			s.Shutdown()
			s, store = open()
			if got := s.Settings().Advanced.Authentication; !slices.Equal(got, []string{cred}) {
				t.Errorf("authentication = %v", got)
			}
			if n := store.ManualNodes(); n[0].Password != pass {
				t.Errorf("nodes = %+v", n)
			}
			if got, ok := store.AggregateSpec(agg.ID); !ok || got.Sources[0].URL != source {
				t.Errorf("aggregate = %+v", got)
			}
			if got := store.List()[0].URL; got != link {
				t.Errorf("link = %q", got)
			}
		})
	}
}

// clearData is a data directory with a secret in each of the four files, in
// the clear: there was no key, and the user did not allow one.
type clearData struct {
	dir  string
	ks   *lockedKeychain
	open func(SecretStore) *Service
}

func newClearData(t *testing.T) *clearData {
	t.Helper()
	saved := Secrets
	t.Cleanup(func() { Secrets = saved })
	Secrets = nil
	c := &clearData{dir: t.TempDir(), ks: newLockedKeychain(nil)}
	c.ks.shut = true
	h := newHarness(t, nil)
	opt := Options{DataDir: c.dir, LogDir: t.TempDir(), CacheDir: t.TempDir(), ResourceDir: t.TempDir()}
	var store *profile.Store
	c.open = func(st SecretStore) *Service {
		t.Helper()
		Secrets = st
		var err error
		if store, err = profile.Open(c.dir); err != nil {
			t.Fatal(err)
		}
		d := h.s.d
		d.store = store
		s, err := newServiceWith(opt, d)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Shutdown)
		return s
	}
	s := c.open(c.ks)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(second(store.Put(model.Subscription{Name: "Main", Source: urlSubscriptionK, URL: "https://CLEAR-link.example"})))
	must(second(store.SetManualNodes([]model.ManualNode{{Name: "N1", Type: model.ProxyTypeTrojan, Server: "n.example.com", Port: 443, Password: "CLEAR-node"}})))
	agg, err := store.Put(model.Subscription{Name: "Agg", Source: model.SourceAggregate})
	must(err)
	must(store.SetAggregateSpec(agg.ID, model.AggregateSpec{Version: model.AggregateSpecVersion,
		Sources: []model.AggregateSource{{ID: "s1", Kind: model.AggSourceURL, URL: "https://CLEAR-agg.example"}}}))
	set := s.Settings()
	set.Advanced.Authentication = []string{"u:CLEAR-auth"}
	must(s.SaveSettings(set))
	s.Shutdown()
	if got := c.files(); len(got) != 4 {
		t.Fatalf("in the clear: %v", got)
	}
	return c
}

// files are those with a secret in the clear.
func (c *clearData) files() (out []string) {
	_ = filepath.WalkDir(c.dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if data, _ := os.ReadFile(p); strings.Contains(string(data), "CLEAR-") {
			out = append(out, filepath.Base(p))
		}
		return nil
	})
	return out
}

// sealed waits for the work beside the start.
func (c *clearData) sealed(t *testing.T) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); len(c.files()) > 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("still in the clear: %v", c.files())
		}
	}
}

// keychainProblem is PermissionStatus.Problem of the keychain.
func keychainProblem(s *Service) string {
	for _, p := range s.Permissions() {
		if p.ID == perm.Keychain {
			return p.Problem
		}
	}
	return ""
}

// TestSealsWhatEarlierRunsLeft: what the disk has in the clear is sealed by
// any start that has the key, without a click and without a prompt.
func TestSealsWhatEarlierRunsLeft(t *testing.T) {
	for name, prepare := range map[string]func(t *testing.T, c *clearData) SecretStore{
		"the key is made at the next start": func(_ *testing.T, c *clearData) SecretStore {
			c.ks.shut = false
			return c.ks
		},
		"ended between the key and sealing": func(t *testing.T, c *clearData) SecretStore {
			s := c.open(c.ks)
			c.ks.user = func() error { return nil }
			if st, err := s.d.perms[perm.Keychain].Request(context.Background()); st != perm.Allowed {
				t.Fatal(st, err)
			}
			s.Shutdown()
			c.ks.user = nil
			if got := c.files(); len(got) != 4 || c.ks.get(localVaultKey) == "" {
				t.Fatalf("in the clear: %v", got)
			}
			return c.ks
		},
		"a system that does not ask": func(*testing.T, *clearData) SecretStore { return newFakeSecrets() },
	} {
		t.Run(name, func(t *testing.T) {
			c := newClearData(t)
			st := prepare(t, c)
			asked := c.ks.asked()
			s := c.open(st)
			c.sealed(t)
			if n := c.ks.asked(); n != asked {
				t.Errorf("%d prompts at the start", n-asked)
			}
			if err := s.needPermission(perm.Keychain); err != nil {
				t.Errorf("needPermission = %v", err)
			}
			if p := keychainProblem(s); p != "" {
				t.Errorf("problem = %q", p)
			}
			s.Shutdown()
			s = c.open(st)
			nodes := s.d.store.ManualNodes()
			if got := s.Settings().Advanced.Authentication; !slices.Equal(got, []string{"u:CLEAR-auth"}) || nodes[0].Password != "CLEAR-node" {
				t.Errorf("read back: %v, %+v", got, nodes)
			}
		})
	}
}

// TestSealingFails: the Problem stays and another click tries again, until
// everything is sealed; so does the next start.
func TestSealingFails(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("a directory nobody can write in takes more there")
	}
	c := newClearData(t)
	profiles := filepath.Join(c.dir, "profiles") // the aggregate alone
	writable := func(mode os.FileMode) {
		t.Helper()
		if err := os.Chmod(profiles, mode); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _ = os.Chmod(profiles, 0o700) })
	writable(0o500)
	c.ks.user, c.ks.always = func() error { return nil }, true
	ask := func(s *Service) error { return s.RequestPermissions([]Permission{perm.Keychain}) }
	failed := func(when string, s *Service, err error) {
		t.Helper()
		if err == nil || keychainProblem(s) == "" {
			t.Errorf("%s: %v, problem %q", when, err, keychainProblem(s))
		}
		if got := c.files(); len(got) != 1 {
			t.Errorf("%s: in the clear %v, want the aggregate", when, got)
		}
	}
	s := c.open(c.ks)
	failed("the first click", s, ask(s))
	failed("the second click", s, ask(s))
	s.Shutdown()
	s = c.open(c.ks)
	failed("a click after a restart", s, ask(s)) // or the start, which it waits for
	writable(0o700)
	if err := ask(s); err != nil || keychainProblem(s) != "" || len(c.files()) != 0 {
		t.Errorf("writable again: %v, problem %q, in the clear %v", err, keychainProblem(s), c.files())
	}
}

// TestSealedBesideLocked: what the key does not open stays as it is, and what
// is in the clear beside it is sealed.
func TestSealedBesideLocked(t *testing.T) {
	l := newLockedData(t, nil)
	s, store := l.openWithSecrets(newLockedKeychain(l.ks.m))
	if _, err := store.SetManualNodes(append(store.ManualNodes(),
		model.ManualNode{Name: "N2", Type: model.ProxyTypeTrojan, Server: "m.example.com", Port: 443, Password: "CLEAR"})); err != nil {
		t.Fatal(err)
	}
	s.Shutdown()
	before := l.sealed(t)
	other := newLockedKeychain(nil)
	if err := second(newLocalVaultKey(other.Set)); err != nil {
		t.Fatal(err)
	}
	s, _ = l.openWithSecrets(other)
	if s.localVault() == nil || !s.locked.Load() {
		t.Fatal("not the case")
	}
	if err := s.RequestPermissions([]Permission{perm.Keychain}); err != nil {
		t.Error(err)
	}
	if err := s.followAgain(askKey{id: perm.Keychain}); err != nil {
		t.Error(err)
	}
	s.Shutdown()
	after := l.sealed(t)
	for f, was := range before {
		if got := after[f]; !slices.Equal(got[:len(was)], was) {
			t.Errorf("%s: %v became %v", f, was, got)
		}
	}
	if n := after["manual-nodes.json"]; len(n) != 2 {
		t.Errorf("sealed credentials: %v, want both", n)
	}
}

// TestKeychainAtStart: any error that a later look may be without counts, and
// none of a key that no look will find.
func TestKeychainAtStart(t *testing.T) {
	_, damaged := openLocalVaultKey([]byte("no key"))
	for err, want := range map[error]perm.State{
		nil: "", errVaultKeyMissing: "", damaged: "", errors.ErrUnsupported: "",
		ErrSecretLocked: perm.NotAsked, keychain.ErrNoAnswer: perm.Unknown, errNoSecret: perm.Unknown,
	} {
		if got := keychainAtStart(err); got != want {
			t.Errorf("%v: %q, want %q", err, got, want)
		}
	}
}

// TestOneFirstKey: looks at the same time do not make two keys.
func TestOneFirstKey(t *testing.T) {
	ks := newLockedKeychain(nil)
	ks.user = func() error { time.Sleep(5 * time.Millisecond); return nil } // all see that there is none
	ks.shut = true
	k := &keychainItem{st: ks}
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Go(func() {
			if i%4 == 0 {
				_, _ = k.Request(context.Background())
			} else {
				k.Query(context.Background())
			}
		})
	}
	wg.Wait()
	if len(ks.writes) != 1 || k.Query(context.Background()) != perm.Allowed {
		t.Errorf("writes = %v", ks.writes)
	}
}

// TestRefusedPasswordsAreMissingPermission: a password that cannot be read or
// stored without the user makes the permission missing, for whoever asks;
// after their consent it works. Links the keychain does not take do not have
// the user asked about each.
func TestRefusedPasswordsAreMissingPermission(t *testing.T) {
	for name, c := range map[string]struct {
		prepare func(ks *lockedKeychain)
		do      func(s *Service) error
		key     string
	}{
		"WebDAV password, keyring locked": {func(ks *lockedKeychain) { ks.shut = true },
			func(s *Service) error { return s.SetWebDAVPassword("pw") }, webdavSecretKey},
		"WebDAV password of another build": {func(ks *lockedKeychain) { ks.m[webdavSecretKey] = "old" },
			func(s *Service) error { return s.SetWebDAVPassword("pw") }, webdavSecretKey},
		"sync passphrase, keyring locked": {func(ks *lockedKeychain) { ks.shut = true },
			func(s *Service) error { return s.SetSyncPassphrase(sealPass) }, syncKeySecret},
		"sync passphrase of another build": {func(ks *lockedKeychain) { ks.m[syncKeySecret] = `{"salt":"s","key":"a2V5"}` },
			func(s *Service) error { return s.SetSyncPassphrase(sealPass) }, syncKeySecret},
		"feedback token of another build": {func(ks *lockedKeychain) { ks.m[feedbackTokenKey] = "old" },
			func(s *Service) error { return s.SetFeedbackToken("new") }, feedbackTokenKey},
		"feedback token of another build, cleared": {func(ks *lockedKeychain) { ks.m[feedbackTokenKey] = "old" },
			func(s *Service) error { return s.SetFeedbackToken("") }, feedbackTokenKey},
		"Tailscale key of another build": {func(ks *lockedKeychain) { ks.m[tsAuthKeyKey] = "old" },
			func(s *Service) error { return s.SetTailscaleAuthKey("tskey-new") }, tsAuthKeyKey},
		"Tailscale key of another build, cleared": {func(ks *lockedKeychain) { ks.m[tsAuthKeyKey] = "old" },
			func(s *Service) error { return s.SetTailscaleAuthKey("") }, tsAuthKeyKey},
	} {
		t.Run(name, func(t *testing.T) {
			l := newLockedData(t, nil)
			ks := newLockedKeychain(l.ks.m)
			ks.free[localVaultKey], ks.always = true, true
			s, _ := l.openWithSecrets(ks)
			if err := s.SetConfigSync(model.SyncFolder, t.TempDir(), ""); err != nil {
				t.Fatal(err)
			}
			if err := s.needPermission(perm.Keychain); err != nil {
				t.Fatalf("before: %v", err)
			}
			ks.mu.Lock()
			c.prepare(ks)
			ks.mu.Unlock()
			had := ks.get(c.key)
			if err := c.do(s); !errors.As(err, new(*AuthError)) {
				t.Errorf("error = %v", err)
			}
			if ks.get(c.key) != had {
				t.Error("it was written")
			}
			if err := s.needPermission(perm.Keychain); !errors.As(err, new(*AuthError)) {
				t.Errorf("needPermission = %v", err)
			}
			if n := ks.asked(); n != 0 {
				t.Errorf("%d prompts without a click", n)
			}
			if err := s.RequestPermissions([]Permission{perm.Keychain}); err == nil {
				t.Error("refused, and yet given")
			}
			ks.mu.Lock()
			ks.user = func() error { return nil }
			ks.mu.Unlock()
			if err := s.RequestPermissions([]Permission{perm.Keychain}); err != nil {
				t.Errorf("RequestPermissions = %v", err)
			}
			if err := s.needPermission(perm.Keychain); err != nil {
				t.Errorf("needPermission afterwards = %v", err)
			}
			if err := c.do(s); err != nil || ks.get(c.key) == had {
				t.Errorf("again: %v, stored %q", err, ks.get(c.key))
			}
		})
	}
	l := newLockedData(t, nil)
	ks := newLockedKeychain(l.ks.m)
	ks.free[localVaultKey] = true
	s, store := l.openWithSecrets(ks)
	ks.m["sub-"+l.subID] = "https://older.example"
	if err := s.storeLinkSecrets(store.List()); !errors.Is(err, ErrSecretLocked) {
		t.Errorf("link = %v", err)
	}
	if err := s.needPermission(perm.Keychain); err != nil {
		t.Errorf("a link: %v", err)
	}
	ks.shut = true
	s.retrySecrets()
	if err := s.storeLinkSecrets(store.List()); !errors.Is(err, ErrSecretLocked) {
		t.Errorf("link = %v", err)
	}
	if err := s.needPermission(perm.Keychain); err == nil {
		t.Error("the keyring is locked, and nobody is told")
	}
}

// TestSendingNeedsToken: a report is not sent without the token that the keychain
// refuses. The user is asked, and the same report goes out then.
func TestSendingNeedsToken(t *testing.T) {
	rs, url := newReportServer(t)
	l := newLockedData(t, func(set *model.Settings) { set.Feedback.Endpoint = url })
	ks := l.allowing()
	ks.free[localVaultKey], ks.m[feedbackTokenKey], ks.always = true, "bearer-secret-xyz", true
	s, _ := l.openWithSecrets(ks)
	rep, err := s.BuildFeedback(model.FeedbackOptions{Description: "x"})
	must(t, err)
	if err := second(s.SendFeedback(rep.ID)); !heldBack(err) || len(rs.requests) != 0 {
		t.Fatalf("refused: %v, %d requests", err, len(rs.requests))
	}
	must(t, allowKeychain(s))
	must(t, second(s.SendFeedback(rep.ID)))
	if len(rs.requests) != 1 || rs.requests[0].header.Get("Authorization") != "Bearer bearer-secret-xyz" {
		t.Errorf("%d requests", len(rs.requests))
	}
}

// TestRefusedPasswordIsReadOnceAllowed: at once, not when the refusal has been
// remembered long enough.
func TestRefusedPasswordIsReadOnceAllowed(t *testing.T) {
	l := newLockedData(t, nil)
	ks := newLockedKeychain(l.ks.m)
	ks.free[localVaultKey], ks.always = true, true
	ks.m[webdavSecretKey] = "pw"
	ks.user = func() error { return nil }
	s, _ := l.openWithSecrets(ks)
	if _, err := s.loadPassword(); !errors.Is(err, ErrSecretLocked) {
		t.Fatalf("loadPassword = %v", err)
	}
	if err := s.RequestPermissions([]Permission{perm.Keychain}); err != nil {
		t.Fatal(err)
	}
	if pw, err := s.loadPassword(); err != nil || pw != "pw" {
		t.Errorf("loadPassword = %q, %v", pw, err)
	}
}

// TestSealedSettingsType: the authentication read from the disk is no string.
func TestSealedSettingsType(t *testing.T) {
	l := newLockedData(t, nil)
	set, sealed, err := readSettings(l.dir, nil)
	if err == nil || len(set.Advanced.Authentication) != 0 || len(sealed) != 1 || !sealed[0].Sealed() {
		t.Fatalf("settings %v, sealed %v, %v", set.Advanced.Authentication, sealed, err)
	}
	if err := saveSettingsWithVault(l.dir, set, nil, sealed...); err != nil {
		t.Fatal(err)
	}
	if _, again, _ := readSettings(l.dir, nil); !slices.Equal(again, sealed) {
		t.Error("the ciphertext changed on the way through")
	}
}
