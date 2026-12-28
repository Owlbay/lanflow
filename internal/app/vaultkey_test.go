package app

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"lanflow/internal/core"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/profile"
	"lanflow/internal/syncfile"
)

func allowKeychain(s *Service) error { return s.RequestPermissions([]Permission{perm.Keychain}) }

// mergeEntries is the user's click for the entries of earlier versions.
func mergeEntries(s *Service) error { return s.RunPermissionOp(perm.MergeKeychain) }

// allowing is a keychain with the key of l that the user allows once asked.
func (l *lockedData) allowing() *lockedKeychain {
	ks := newLockedKeychain(l.ks.m)
	ks.user = func() error { return nil }
	return ks
}

// openAgain checks that all of l is read with the secrets in ks, by a service
// that starts anew.
func (l *lockedData) openAgain(t *testing.T, ks SecretStore, auth, link, pass string) {
	t.Helper()
	s, store := l.openWithSecrets(ks)
	defer s.Shutdown()
	if got := s.Settings().Advanced.Authentication; !slices.Equal(got, []string{auth}) {
		t.Errorf("authentication = %v", got)
	}
	if sub, _ := store.Get(l.subID); sub.URL != link {
		t.Errorf("link = %q", sub.URL)
	}
	if n := store.ManualNodes(); len(n) == 0 || n[0].Password != pass {
		t.Errorf("nodes = %+v", n)
	}
}

// TestUnlockWhileRunning: once the user allows the keychain everything opens in
// this run: the core loads it, updates and sync go on, and what the user has
// entered meanwhile stays.
func TestUnlockWhileRunning(t *testing.T) {
	const newAuth, newPass = "new:pw", "new-pass"
	for name, replaced := range map[string]bool{"as it was": false, "entered meanwhile": true} {
		t.Run(name, func(t *testing.T) {
			folder := t.TempDir()
			l := newHeldData(t, func(set *model.Settings) {
				set.Sync = model.ConfigSyncSettings{Mode: model.SyncFolder, Dir: folder}
			})
			l.runs(t, nil)
			ks := l.allowing()
			s, store := l.open(ks)
			s.cs.debounce = 1
			s.bootstrap()
			if !s.running() { // with what ran last
				t.Fatalf("status %+v", s.Status())
			}
			s.syncStep()
			if st := s.ConfigSyncStatus(); !st.Paused {
				t.Errorf("sync: %+v", st)
			}
			auth, pass := lockedCred, lockedPass
			if replaced { // as an import does, which asks nobody
				auth, pass = newAuth, newPass
				must(t, s.updateSettings(func(set *model.Settings) { set.Advanced.Authentication = []string{newAuth} }))
				nodes := store.ManualNodes()
				nodes[0].Password = newPass
				must(t, second(store.SetManualNodes(nodes)))
				s.refreshStore(TopicProxies)
			}
			reloads := l.h.ctrl.reloadCount()

			// everything that reads or changes them goes on beside it
			stop, wg := make(chan struct{}), sync.WaitGroup{}
			for _, f := range []func(){
				func() { s.Status() }, func() { s.Unreadable() }, func() { s.Settings() }, func() { s.refreshStore(TopicSubs) },
				func() { _, _, _ = s.buildInput(composeArgs{}) }, func() { _ = s.configLocked() },
				func() { _ = s.updateSettings(func(set *model.Settings) { set.CloseToTray = !set.CloseToTray }) },
			} {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for {
						select {
						case <-stop:
							return
						default:
							f()
						}
					}
				}()
			}
			err := allowKeychain(s)
			close(stop)
			wg.Wait()
			must(t, err)

			if u := s.Unreadable(); !reflect.DeepEqual(u, model.Unreadable{}) || s.Status().AuthLocked || s.locked.Load() {
				t.Errorf("still unreadable: %+v", u)
			}
			if got := s.Settings().Advanced.Authentication; !slices.Equal(got, []string{auth}) {
				t.Errorf("authentication = %v", got)
			}
			if n := s.ManualNodes(); n[0].Password != pass {
				t.Errorf("node = %+v", n[0])
			}
			if spec, err := s.AggregateSpec(l.aggID); err != nil || spec.Sources[0].URL != lockedAgg {
				t.Errorf("aggregate = %+v, %v", spec, err)
			}
			if subs := s.Subscriptions(); subs[0].URL != lockedURL || subs[0].LinkLocked {
				t.Errorf("subscription = %+v", subs[0])
			}
			if got := l.h.ctrl.reloadCount(); got != reloads+1 {
				t.Errorf("%d reloads, want 1", got-reloads)
			}
			config, err := os.ReadFile(s.runtime)
			if err != nil || !strings.Contains(string(config), auth) || !strings.Contains(string(config), pass) {
				t.Errorf("runtime.yaml (%v):\n%s", err, config)
			}
			for f, v := range l.sealed(t) {
				if len(v) != 1 {
					t.Errorf("%s: sealed %v", f, v)
				}
			}
			s.syncStep()
			s.syncStep()
			if st := s.ConfigSyncStatus(); st.State != model.SyncStateOK || st.Paused {
				t.Errorf("sync: %+v", st)
			}
			if data, _ := os.ReadFile(filepath.Join(folder, "lanflow.yaml")); !strings.Contains(string(data), "n.example.com") {
				t.Errorf("sync file:\n%s", data)
			}
			if ks.asked() != 1 {
				t.Errorf("%d prompts", ks.asked())
			}
			if !waitFor(func() bool { return len(s.skippedSubjects()) == 0 }) {
				t.Error("待授权 stays")
			}
			s.Shutdown()
			l.openAgain(t, l.ks, auth, lockedURL, pass)
		})
	}
}

// TestUnlockPartOfAuthentication: an account that is stored in the clear, from
// before there was a key, stays beside those that were sealed.
func TestUnlockPartOfAuthentication(t *testing.T) {
	const plain = "plain:pw"
	l := newLockedData(t, nil)
	file := filepath.Join(l.dir, settingsFile)
	data, err := os.ReadFile(file)
	must(t, err)
	with := regexp.MustCompile(`("[Aa]uthentication": ?\[)`).ReplaceAll(data, []byte(`$1"`+plain+`",`))
	if len(with) == len(data) {
		t.Fatalf("no authentication in %s", data)
	}
	must(t, os.WriteFile(file, with, 0o600))
	s, _ := l.openWithSecrets(l.allowing())
	if got := s.Settings().Advanced.Authentication; !slices.Equal(got, []string{plain}) {
		t.Fatalf("authentication = %v", got)
	}
	must(t, allowKeychain(s))
	if got := s.Settings().Advanced.Authentication; len(got) != 2 || !slices.Contains(got, plain) || !slices.Contains(got, lockedCred) {
		t.Errorf("after unlocking: %v", got)
	}
}

// A click on what was held back starts the core at once after the answer, not
// with an error of a key that is allowed and not in use.
func TestStartAfterUnlock(t *testing.T) {
	l := newHeldData(t, nil)
	l.runs(t, func(s *Service, _ *profile.Store) {
		must(t, s.updateSettings(func(set *model.Settings) { set.MixedPort++ }))
	})
	s, _ := l.open(l.allowing())
	s.bootstrap()
	l.held(t, s)
	must(t, allowKeychain(s))
	if s.Status().NeedsKeychain {
		t.Error("NeedsKeychain after the answer")
	}
	must(t, s.StartCore())
	if len(l.ran) != 1 || !strings.Contains(l.ran[0], lockedPass) || !strings.Contains(l.ran[0], lockedCred) {
		t.Fatalf("started with %v", l.ran)
	}
}

// What the keychain has allowed and is not in use yet waits like before: an
// operation asks, which waits for it.
func TestKeyNotInUseYet(t *testing.T) {
	l := newHeldData(t, func(set *model.Settings) { set.MixedPort = 7999 })
	s, _ := l.open(l.allowing())
	s.opMu.Lock() // an operation is going on
	done := make(chan error, 1)
	go func() { done <- allowKeychain(s) }()
	k := s.d.perms[perm.Keychain].(*keychainItem)
	if !waitFor(func() bool { return k.opened() != nil }) {
		t.Fatal("not opened")
	}
	if err := s.keyWanted(); !heldBack(err) {
		t.Errorf("keyWanted = %v", err)
	}
	select {
	case err := <-done:
		t.Errorf("asked, and back with %v before it is in use", err)
	case <-time.After(20 * time.Millisecond):
	}
	s.opMu.Unlock()
	must(t, <-done)
	must(t, s.keyWanted())
	if s.localVault() == nil {
		t.Error("not in use")
	}
}

// TestKeyRefused: what the user clicks for asks, and changes nothing before.
func TestKeyRefused(t *testing.T) {
	l := newLockedData(t, nil)
	s, _ := l.openWithSecrets(newLockedKeychain(l.ks.m))
	before := l.sealed(t)
	for name, err := range map[string]error{
		"update":           s.UpdateSubscription(l.subID),
		"update aggregate": s.UpdateSubscription(l.aggID),
		"update all":       s.UpdateAllSubscriptions(),
		"sources":          second(s.AggregateSpec(l.aggID)),
		"push":             second(s.SyncConfigNow(model.SyncDirPush)),
		"sync folder":      s.SetConfigSync(model.SyncFolder, t.TempDir(), ""),
		"export":           s.ExportSettings(filepath.Join(t.TempDir(), "x.yaml"), true),
		"pack":             s.ExportLanflowPack(filepath.Join(t.TempDir(), "x.lanflow"), "", true),
	} {
		if !heldBack(err) {
			t.Errorf("%s = %v, want an AuthError", name, err)
		}
	}
	if got := l.sealed(t); !maps.EqualFunc(got, before, slices.Equal) {
		t.Errorf("sealed values changed: %v", got)
	}
	for _, sub := range s.Subscriptions() {
		if sub.LastError != "" {
			t.Errorf("%s: %s", sub.Name, sub.LastError)
		}
	}
	if s.Settings().Sync.Mode != model.SyncOff {
		t.Error("sync is on")
	}
}

// TestKeychainTextWithoutSubs: with no subscription left that waits for the
// key, the notice does not say that the updates are paused.
func TestKeychainTextWithoutSubs(t *testing.T) {
	l := newLockedData(t, nil)
	s, _ := l.openWithSecrets(l.allowing())
	if _, detail := s.permissionText(perm.Keychain); detail != "订阅暂停更新。" {
		t.Errorf("with locked subscriptions: %q", detail)
	}
	s.mu.Lock()
	s.state.unreadable.Links, s.state.unreadable.Aggregates = nil, nil
	s.mu.Unlock()
	if u := s.Unreadable(); len(u.Nodes) == 0 {
		t.Fatalf("unreadable = %+v", u)
	}
	if title, detail := s.permissionText(perm.Keychain); title == "" || detail != "" {
		t.Errorf("with a locked node alone: %q, %q", title, detail)
	}
}

// TestKeyWaitsOnce: updates, sync and backups in the background wait, and that
// is one thing the user finds, not failures.
func TestKeyWaitsOnce(t *testing.T) {
	l := newLockedData(t, func(set *model.Settings) {
		set.Sync = model.ConfigSyncSettings{Mode: model.SyncFolder, Dir: t.TempDir()}
		set.WebDAV = model.WebDAVSettings{URL: "https://dav.example.com", User: "u", AutoBackup: model.WebDAVDaily}
	})
	ks := l.allowing()
	s, _ := l.openWithSecrets(ks)
	for _, id := range []string{l.subID, l.aggID} {
		must(t, second(s.mergeSub(id, func(cur *model.Subscription) { cur.AutoUpdateHours = 1 })))
	}
	s.setWebDAVOrigin(webdavOrigin("https://dav.example.com"))
	for range 3 {
		s.runAutoUpdates()
		s.syncStep()
		s.webdavTick()
		feat2(s).lastAttempt = time.Time{}
	}
	if n := s.TakeNotices(); len(n) != 1 || n[0].Event != EvAuthNeeded || n[0].System || n[0].Detail != "订阅暂停更新。" {
		t.Errorf("notices = %+v", n)
	}
	if ks.asked() != 0 {
		t.Errorf("%d prompts", ks.asked())
	}
	s.mu.Lock()
	held, failed := len(s.state.autoHeld), len(s.state.autoFail)
	s.mu.Unlock()
	if held != 2 || failed != 0 {
		t.Errorf("%d updates wait and %d failed", held, failed)
	}
	for _, sub := range s.Subscriptions() {
		if sub.LastError != "" {
			t.Errorf("%s: %s", sub.Name, sub.LastError)
		}
	}
	// What waited is made up for at once, not at the next interval.
	must(t, allowKeychain(s))
	if !waitFor(func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return len(s.state.autoFail) == 2 || slices.ContainsFunc(s.state.subs, func(sub model.Subscription) bool { return !sub.UpdatedAt.IsZero() })
	}) {
		t.Error("no update after the answer")
	}
}

// TestKeyMissingAsks: a key that is gone is not made anew while something is
// sealed with it. The user enters that again, one after the other, and with the
// last of it a new key is made and seals everything.
func TestKeyMissingAsks(t *testing.T) {
	enterAgain(t, model.UnreadableMissing, newLockedKeychain(nil))
}

// TestKeyDamaged: the same for an entry that is no key, which the new one takes
// the place of. Nothing of it is a permission to give.
func TestKeyDamaged(t *testing.T) {
	ks := newLockedKeychain(map[string]string{localVaultKey: "no key"})
	ks.free[localVaultKey] = true
	enterAgain(t, model.UnreadableDamaged, ks)
}

func enterAgain(t *testing.T, reason string, ks *lockedKeychain) {
	const auth, link, pass = "new:pw", "https://provider.example.com/new", "new-pass"
	l := newLockedData(t, nil)
	was := ks.get(localVaultKey)
	s, store := l.openWithSecrets(ks)
	noKey := func(when string) {
		t.Helper()
		s.wg.Wait() // of the background
		if len(ks.writes) != 0 || ks.get(localVaultKey) != was || s.localVault() != nil {
			t.Fatalf("%s: a new key: %v", when, ks.writes)
		}
	}
	noKey("at the start")
	if u := s.Unreadable(); u.Reason != reason || u.Count() != 4 {
		t.Fatalf("Unreadable = %+v", u)
	}
	// It is nothing to allow, so no page offers 重试.
	if st := s.lookAtPermission(perm.Keychain); !st.Given() || s.keyWanted() != nil {
		t.Errorf("permission %v, wanted %v", st, s.keyWanted())
	}
	if err := s.UpdateSubscription(l.subID); !errors.Is(err, errVaultLocked) || heldBack(err) || !strings.Contains(err.Error(), UnreadableText(reason)[:len("本机的加密密钥")]) {
		t.Errorf("update = %v", err)
	}
	noKey("after a click")

	set := s.Settings()
	set.Advanced.Authentication = []string{auth}
	must(t, s.UpdateSettings(s.Settings(), set))
	noKey("the authentication")
	sub, _ := store.Get(l.subID)
	sub.URL = link
	must(t, s.EditSubscription(sub))
	noKey("the link")
	must(t, s.DeleteSubscription(l.aggID))
	noKey("the aggregate")
	if u := s.Unreadable(); u.Reason != reason || u.Count() != 1 || !u.NodeLocked(l.nodeID) {
		t.Fatalf("Unreadable = %+v", u)
	}
	node := store.ManualNodes()[0]
	node.Password = pass
	must(t, second(s.SaveManualNode(node)))
	if !waitFor(func() bool {
		left := 0
		for _, f := range []string{settingsFile, "profiles.json", "manual-nodes.json"} {
			data, _ := os.ReadFile(filepath.Join(l.dir, f))
			if strings.Contains(string(data), auth) || strings.Contains(string(data), link) || strings.Contains(string(data), pass) {
				left++
			}
		}
		return left == 0 && s.localVault() != nil
	}) {
		t.Fatalf("no new key, or not everything sealed: %v", ks.writes)
	}
	if !reflect.DeepEqual(s.Unreadable(), model.Unreadable{}) || ks.asked() != 0 || len(ks.writes) != 1 {
		t.Errorf("%+v, %d prompts, writes %v", s.Unreadable(), ks.asked(), ks.writes)
	}
	s.Shutdown()
	l.openAgain(t, ks, auth, link, pass)
}

// TestKeyChanged: another key is there and good. What it does not open is
// entered again and sealed with it; none is made.
func TestKeyChanged(t *testing.T) {
	l := newLockedData(t, nil)
	ks := newLockedKeychain(nil)
	must(t, second(newLocalVaultKey(ks.Set)))
	s, store := l.openWithSecrets(ks)
	if u := s.Unreadable(); u.Reason != model.UnreadableChanged || u.Count() != 4 {
		t.Fatalf("Unreadable = %+v", u)
	}
	node := store.ManualNodes()[0]
	node.Password = "new-pass"
	must(t, second(s.SaveManualNode(node)))
	if u := s.Unreadable(); u.Count() != 3 || u.NodeLocked(l.nodeID) {
		t.Errorf("Unreadable = %+v", u)
	}
	if got := l.sealed(t)["manual-nodes.json"]; len(got) != 1 {
		t.Errorf("node sealed as %v", got)
	}
	if len(ks.writes) != 1 {
		t.Errorf("writes %v", ks.writes)
	}
}

// oldBackup is a data directory where all that is left of the lost key is a
// backup of the data bundle.
func oldBackup(t *testing.T) (l *lockedData, file, content string) {
	t.Helper()
	l = newLockedData(t, nil)
	s, store := l.openWithSecrets(l.ks)
	must(t, second(store.SetManualNodes(nil)))
	must(t, store.Delete(l.subID))
	must(t, store.Delete(l.aggID))
	must(t, s.updateSettings(func(set *model.Settings) { set.Advanced.Authentication = nil }))
	sealed, err := s.localVault().SealString(backupAAD("aggregate", l.aggID), "{}")
	must(t, err)
	s.Shutdown()
	text, _ := sealed.MarshalText()
	at := filepath.Join(l.dir, syncBackupDir, "20261201-100000")
	file = filepath.Join(at, "local", "aggregate-"+l.aggID+".json")
	must(t, os.MkdirAll(filepath.Dir(file), 0o700))
	must(t, os.MkdirAll(filepath.Join(at, "remote"), 0o700))
	must(t, os.WriteFile(file, text, 0o600))
	must(t, os.WriteFile(filepath.Join(at, "remote", "aggregate-x.json"), []byte("sealed with the sync key"), 0o600))
	return l, file, string(text)
}

// TestOldBackupsKeepKey: with old backups left the user agrees to a new key
// first; a no stores nothing. The backups stay in any case.
func TestOldBackupsKeepKey(t *testing.T) {
	damaged := newLockedKeychain(map[string]string{localVaultKey: "no key"})
	damaged.free[localVaultKey] = true
	for name, ks := range map[string]*lockedKeychain{"missing": newLockedKeychain(nil), "damaged": damaged} {
		t.Run(name, func(t *testing.T) {
			l, file, content := oldBackup(t)
			key := ks.get(localVaultKey)
			s, _ := l.openWithSecrets(ks)
			node := model.ManualNode{Name: "N2", Type: model.ProxyTypeTrojan, Server: "m.example.com", Port: 443, Password: "new-pass"}
			set := s.Settings()
			set.Advanced.Authentication = []string{"new:pw"}
			read := func() map[string]string {
				out := map[string]string{}
				must(t, filepath.WalkDir(l.dir, func(p string, d os.DirEntry, err error) error {
					if err != nil || d.IsDir() || filepath.Ext(p) == ".log" {
						return err
					}
					data, err := os.ReadFile(p)
					out[p] = string(data)
					return err
				}))
				return out
			}
			s.refreshStore(TopicSubs) // nor does the background make one
			s.wg.Wait()
			before := read()
			for what, err := range map[string]error{
				"node": second(s.SaveManualNode(node)),
				"auth": s.UpdateSettings(s.Settings(), set),
				"link": second(s.ImportSubscriptionURL("https://provider.example.com/b", "", "", false, false)),
			} {
				if e, ok := NewKeyNeeded(err); !ok || e.Backups != 1 {
					t.Errorf("%s = %v, want a NewKeyError about one backup", what, err)
				}
			}
			s.wg.Wait()
			if after := read(); !maps.Equal(before, after) {
				t.Errorf("without a yes the files changed:\n%v\n%v", before, after)
			}
			if len(ks.writes) != 0 || ks.get(localVaultKey) != key {
				t.Fatalf("a new key: %v", ks.writes)
			}

			must(t, s.NewLocalKey())
			must(t, second(s.SaveManualNode(node)))
			data, _ := os.ReadFile(filepath.Join(l.dir, "manual-nodes.json"))
			if s.localVault() == nil || strings.Contains(string(data), "new-pass") || !strings.Contains(string(data), profile.SealedPrefix) {
				t.Errorf("saved as %s", data)
			}
			if got, _ := os.ReadFile(file); string(got) != content {
				t.Errorf("the backup became %q", got)
			}
			must(t, s.NewLocalKey()) // there is one
			if len(ks.writes) != 1 {
				t.Errorf("writes %v", ks.writes)
			}
		})
	}
	t.Run("of the sync folder only", func(t *testing.T) {
		l, file, _ := oldBackup(t)
		must(t, os.Remove(file))
		ks := newLockedKeychain(nil)
		s, _ := l.openWithSecrets(ks)
		if s.localVault() == nil || len(ks.writes) != 1 {
			t.Errorf("no key: %v", ks.writes)
		}
	})
	t.Run("settings set aside", func(t *testing.T) {
		l, file, _ := oldBackup(t)
		must(t, os.Remove(file))
		must(t, os.WriteFile(filepath.Join(l.dir, settingsFile+".unread-20261201-100000.000"), []byte(`{"a": "`+profile.SealedPrefix+`x"`), 0o600))
		if n := oldBackups(l.dir); n != 1 {
			t.Errorf("oldBackups = %d", n)
		}
	})
	t.Run("the last value entered again", func(t *testing.T) {
		l, _, _ := oldBackup(t)
		s, store := l.openWithSecrets(l.ks)
		nodes, err := store.SetManualNodes([]model.ManualNode{{Name: "N1", Type: model.ProxyTypeTrojan, Server: "n.example.com", Port: 443, Password: lockedPass}})
		must(t, err)
		s.Shutdown()
		ks := newLockedKeychain(nil)
		s, _ = l.openWithSecrets(ks)
		nodes[0].Password = "new-pass"
		if _, ok := NewKeyNeeded(second(s.SaveManualNode(nodes[0]))); !ok {
			t.Fatal("not asked")
		}
		must(t, s.NewLocalKey())
		must(t, second(s.SaveManualNode(nodes[0])))
		if u := s.Unreadable(); u.Count() != 0 || s.ManualNodes()[0].Password != "new-pass" {
			t.Errorf("%+v, %+v", u, s.ManualNodes())
		}
	})
}

// TestBackupsSealed: what the backups have in the clear is sealed once there is
// a key, and what else is there is left alone.
func TestBackupsSealed(t *testing.T) {
	l := newLockedData(t, nil)
	at := filepath.Join(l.dir, syncBackupDir, "20261201-100000")
	files := map[string]string{
		"local/aggregate-" + l.aggID + ".json":  `{"clear": true}`,
		"local/notes.json":                      "mine",
		"remote/aggregate-" + l.aggID + ".json": "sealed otherwise",
	}
	for f, text := range files {
		must(t, os.MkdirAll(filepath.Dir(filepath.Join(at, f)), 0o700))
		must(t, os.WriteFile(filepath.Join(at, f), []byte(text), 0o600))
	}
	s, _ := l.openWithSecrets(l.allowing())
	must(t, allowKeychain(s))
	for f, text := range files {
		data, _ := os.ReadFile(filepath.Join(at, f))
		if !strings.HasPrefix(f, "local/aggregate-") {
			if string(data) != text {
				t.Errorf("%s became %q", f, data)
			}
			continue
		}
		var sealed profile.Stored
		must(t, sealed.UnmarshalText(data))
		if got, err := s.localVault().OpenString(backupAAD("aggregate", l.aggID), sealed); !profile.IsSealed(string(data)) || err != nil || got != text {
			t.Errorf("%s: %q, %v", f, got, err)
		}
	}
}

// TestLockedNodeMarked: which nodes cannot be read is said beside them, never
// in what is stored or synced, and ends when they are entered again.
func TestLockedNodeMarked(t *testing.T) {
	l := newLockedData(t, nil)
	ks := l.allowing()
	s, store := l.openWithSecrets(ks)
	if u := s.Unreadable(); u.Reason != model.UnreadableWaiting || !u.NodeLocked(l.nodeID) {
		t.Fatalf("Unreadable = %+v", u)
	}
	if n := store.ManualNodes()[0]; !reflect.DeepEqual(n, model.ManualNode{ID: n.ID, Name: n.Name, Type: n.Type, Server: n.Server, Port: n.Port}) {
		t.Errorf("the node itself says it: %+v", n)
	}
	must(t, allowKeychain(s))
	if u := s.Unreadable(); u.NodeLocked(l.nodeID) {
		t.Errorf("after unlocking: %+v", u)
	}
}

// keychainCancelCases: what needs a sealed value, with the prompt closed.
var keychainCancelCases = func() map[string]cancelCase {
	const id = "locked-sub"
	node := model.ManualNode{ID: "locked-node", Name: "N1", Type: model.ProxyTypeTrojan, Server: "n.example.com", Port: 443}
	prepare := func(h *harness) {
		sub, err := h.s.d.store.Put(model.Subscription{ID: id, Name: "Locked", Source: urlSubscriptionK, URL: "https://x.example"})
		if err != nil {
			panic(err)
		}
		if _, err := h.s.d.store.SetManualNodes([]model.ManualNode{node}); err != nil {
			panic(err)
		}
		ks := newLockedKeychain(map[string]string{localVaultKey: "x"})
		ks.user = func() error { return perm.ErrCanceled }
		h.s.d.store = &lockedFakeStore{profileStore: h.s.d.store, sub: sub.ID, node: node.ID}
		h.s.d.perms = perm.Items{perm.Keychain: &keychainItem{st: ks, hasSealed: true}}
		h.s.locked.Store(true)
		h.s.lookAtPermission(perm.Keychain)
		h.s.refreshStore(TopicSubs)
	}
	click := func(op func(h *harness) error) func(h *harness) error { // as the window: the call, the prompt, the call again
		return func(h *harness) error {
			if err := op(h); !heldBack(err) {
				return errors.Join(errors.New("not an AuthError"), err)
			}
			if err := allowKeychain(h.s); err != nil {
				return err
			}
			return op(h)
		}
	}
	return map[string]cancelCase{
		"update":      {prepare: prepare, do: click(func(h *harness) error { return h.s.UpdateSubscription(h.lockedSub()) })},
		"update all":  {prepare: prepare, do: click(func(h *harness) error { return h.s.UpdateAllSubscriptions() })},
		"export":      {prepare: prepare, do: click(func(h *harness) error { return h.s.ExportSettings(filepath.Join(h.dir, "x.yaml"), true) })},
		"sync folder": {prepare: prepare, do: click(func(h *harness) error { return h.s.SetConfigSync(model.SyncFolder, filepath.Join(h.dir, "sync"), "") })},
		"backup":      {prepare: prepare, do: click(func(h *harness) error { return second(h.s.backupDocument()) })},
	}
}()

func (h *harness) lockedSub() string { return h.s.d.store.(*lockedFakeStore).sub }

// lockedFakeStore has a link and a node that cannot be read.
type lockedFakeStore struct {
	profileStore
	sub, node string
}

func (l *lockedFakeStore) blank(s model.Subscription) model.Subscription {
	if s.ID == l.sub {
		s.URL = ""
	}
	return s
}

func (l *lockedFakeStore) List() []model.Subscription {
	out := l.profileStore.List()
	for i := range out {
		out[i] = l.blank(out[i])
	}
	return out
}

func (l *lockedFakeStore) Get(id string) (model.Subscription, bool) {
	s, ok := l.profileStore.Get(id)
	return l.blank(s), ok
}

func (l *lockedFakeStore) LinkLocked(id string) bool { return id == l.sub }
func (l *lockedFakeStore) ManualNodeLocked(n model.ManualNode) bool {
	return n.ID == l.node && n.Password == ""
}
func (l *lockedFakeStore) AggregateLocked(string) bool      { return false }
func (l *lockedFakeStore) Locked() profile.Locked           { return profile.Locked{Links: true, Nodes: true} }
func (l *lockedFakeStore) StoredSecrets() ([]string, error) { return nil, nil }
func (l *lockedFakeStore) InTheClear() bool                 { return false }

var _ lockedStore = (*lockedFakeStore)(nil)

// clearIn names the files of dir that have word in them, but for the logs.
func clearIn(t *testing.T, dir, word string) (in []string) {
	t.Helper()
	must(t, filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(p) == ".log" {
			return err
		}
		data, err := os.ReadFile(p)
		if strings.Contains(string(data), word) {
			in = append(in, filepath.Base(p))
		}
		return err
	}))
	return in
}

// sealedAuth is how often settings.json has something sealed.
func (l *lockedData) sealedAuth(t *testing.T) int {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(l.dir, settingsFile))
	must(t, err)
	return strings.Count(string(data), profile.SealedPrefix)
}

// TestAuthenticationEnteredLast: the last value may be the proxy
// authentication, which is stored in another place than the rest. One that the
// core does not take is taken back: the old one is still what only the lost key
// opens, and no other is made.
func TestAuthenticationEnteredLast(t *testing.T) {
	const auth, link, pass = "new:last-pw", "https://provider.example.com/last-link", "last-pass"
	for name, c := range map[string]struct{ running, refused bool }{
		"stopped": {}, "running": {running: true}, "taken back": {running: true, refused: true},
	} {
		t.Run(name, func(t *testing.T) {
			l := newLockedData(t, nil)
			l.h.mgr.startFn = func(core.Spec) error { return nil }
			ks := newLockedKeychain(nil)
			s, store := l.openWithSecrets(ks)
			if c.running {
				must(t, s.StartCore())
			}
			sub, _ := store.Get(l.subID)
			sub.URL = link
			must(t, s.EditSubscription(sub))
			must(t, s.DeleteSubscription(l.aggID))
			node := store.ManualNodes()[0]
			node.Password = pass
			must(t, second(s.SaveManualNode(node)))
			s.wg.Wait()
			if u := s.Unreadable(); !u.Auth || u.Count() != 1 || s.localVault() != nil {
				t.Fatalf("before: %+v, writes %v", u, ks.writes)
			}
			if c.refused {
				l.h.ctrl.hook(func(f *fakeCtrl) { f.reloadFn = func(string) error { return errors.New("refused") } })
			}
			set := s.Settings()
			set.Advanced.Authentication = []string{auth}
			err := s.UpdateSettings(s.Settings(), set)
			s.wg.Wait()
			if c.refused {
				if err == nil || s.localVault() != nil || len(ks.writes) != 0 {
					t.Errorf("saved with %v, writes %v", err, ks.writes)
				}
				if u := s.Unreadable(); !u.Auth || l.sealedAuth(t) != 1 {
					t.Errorf("the old one: %+v, %d on the disk", u, l.sealedAuth(t))
				}
				return
			}
			must(t, err)
			for _, word := range []string{auth, link, pass} {
				if in := clearIn(t, l.dir, word); len(in) > 0 {
					t.Errorf("in the clear: %q in %v", word, in)
				}
			}
			if s.localVault() == nil || len(ks.writes) != 1 {
				t.Errorf("writes %v", ks.writes)
			}
		})
	}
}

// TestClearedAfterEntering: with another key in use, an authentication the user
// has entered in place of the old one and then empties is empty, in this run and
// the next.
func TestClearedAfterEntering(t *testing.T) {
	l := newLockedData(t, nil)
	ks := newLockedKeychain(nil)
	must(t, second(newLocalVaultKey(ks.Set)))
	s, _ := l.openWithSecrets(ks)
	save := func(auth []string) {
		t.Helper()
		set := s.Settings()
		set.Advanced.Authentication = auth
		must(t, s.UpdateSettings(s.Settings(), set))
	}
	save(nil) // nothing was entered: it stays
	if u := s.Unreadable(); !u.Auth || u.Reason != model.UnreadableChanged || l.sealedAuth(t) != 1 {
		t.Fatalf("Unreadable = %+v", u)
	}
	save([]string{"new:pw"})
	save(nil)
	for _, when := range []string{"cleared", "after a restart"} {
		if u := s.Unreadable(); u.Auth || s.Status().AuthLocked || l.sealedAuth(t) != 0 {
			t.Errorf("%s: %+v, %d stored", when, u, l.sealedAuth(t))
		}
		if y := composed(t, s); strings.Contains(y, lockedAuthUser) {
			t.Errorf("%s: the core asks for a password:\n%s", when, y)
		}
		s.Shutdown()
		s, _ = l.openWithSecrets(ks)
	}
}

// TestUnsealedIsTold: when the last value that cannot be read is deleted, not
// entered, nothing asked about the old backups. What was entered before is in
// the clear then, and the user finds that, after a restart too, until they
// agree to a new key.
func TestUnsealedIsTold(t *testing.T) {
	const pass = "entered-pass"
	l, file, content := oldBackup(t)
	s, store := l.openWithSecrets(l.ks)
	sub, err := store.Put(model.Subscription{Name: "Main", Source: urlSubscriptionK, URL: lockedURL})
	must(t, err)
	node, err := store.SetManualNodes([]model.ManualNode{{Name: "N1", Type: model.ProxyTypeTrojan, Server: "n.example.com", Port: 443, Password: lockedPass}})
	must(t, err)
	s.Shutdown()

	ks := newLockedKeychain(nil)
	s, _ = l.openWithSecrets(ks)
	s.wg.Wait()
	node[0].Password = pass
	must(t, second(s.SaveManualNode(node[0]))) // the link is still to come
	s.wg.Wait()
	if u := s.Unreadable(); u.Count() != 1 || u.Backups != 0 {
		t.Fatalf("with the link left: %+v", u)
	}
	must(t, s.DeleteSubscription(sub.ID))
	for _, when := range []string{"deleted", "after a restart"} {
		s.wg.Wait()
		if u := s.Unreadable(); !reflect.DeepEqual(u, model.Unreadable{Backups: 1}) || u.ToEnter() {
			t.Fatalf("%s: %+v, in the clear in %v", when, u, clearIn(t, l.dir, pass))
		}
		if when == "deleted" {
			s.Shutdown()
			s, _ = l.openWithSecrets(ks)
		}
	}
	if len(ks.writes) != 0 {
		t.Fatalf("a new key without a yes: %v", ks.writes)
	}

	must(t, s.NewLocalKey())
	s.wg.Wait()
	if u := s.Unreadable(); !reflect.DeepEqual(u, model.Unreadable{}) {
		t.Errorf("after the yes: %+v", u)
	}
	if in := clearIn(t, l.dir, pass); len(in) > 0 || s.localVault() == nil {
		t.Errorf("in the clear in %v", in)
	}
	if got, _ := os.ReadFile(file); string(got) != content {
		t.Errorf("the backup became %q", got)
	}
}

// Old backups alone are nothing to tell, nor once what was in the clear is gone.
func TestUnsealedOver(t *testing.T) {
	l, _, _ := oldBackup(t)
	s, store := l.openWithSecrets(newLockedKeychain(nil))
	s.wg.Wait()
	if u := s.Unreadable(); u.Backups != 0 {
		t.Errorf("nothing is in the clear: %+v", u)
	}
	for what, put := range map[string]func() (gone func()){
		"a node": func() func() { // as an import in the background does, which asks nobody
			n, err := store.SetManualNodes([]model.ManualNode{{Name: "N", Type: model.ProxyTypeTrojan, Server: "n.example.com", Port: 443, Password: "p"}})
			must(t, err)
			s.refreshStore(TopicProxies)
			return func() { must(t, s.DeleteManualNode(n[0].ID)) }
		},
		"a link": func() func() {
			sub, err := store.Put(model.Subscription{Name: "S", Source: urlSubscriptionK, URL: lockedURL})
			must(t, err)
			s.refreshStore(TopicSubs)
			return func() { must(t, s.DeleteSubscription(sub.ID)) }
		},
		"the sources of an aggregate": func() func() {
			sub, err := store.Put(model.Subscription{Name: "A", Source: model.SourceAggregate})
			must(t, err)
			must(t, store.SetAggregateSpec(sub.ID, model.AggregateSpec{Version: model.AggregateSpecVersion, Sources: []model.AggregateSource{{ID: "s1", Kind: model.AggSourceURL, URL: lockedAgg}}}))
			s.refreshStore(TopicSubs)
			return func() { must(t, s.DeleteSubscription(sub.ID)) }
		},
		"the authentication": func() func() {
			must(t, s.updateSettings(func(set *model.Settings) { set.Advanced.Authentication = []string{"u:pw"} }))
			return func() {
				set := s.Settings()
				set.Advanced.Authentication = nil
				must(t, s.UpdateSettings(s.Settings(), set))
			}
		},
	} {
		gone := put()
		s.wg.Wait()
		if u := s.Unreadable(); u.Backups != 1 {
			t.Errorf("%s: %+v", what, u)
		}
		gone()
		s.wg.Wait()
		if u := s.Unreadable(); u.Backups != 0 {
			t.Errorf("%s, gone again: %+v", what, u)
		}
	}
}

// TestKeyGivenOtherEntryRefused: the user allows the key and refuses the next
// entry. The key is in use at once, what needs nothing else goes on, and the
// entry is still left to the user.
func TestKeyGivenOtherEntryRefused(t *testing.T) {
	l := newLockedData(t, nil)
	ks := newLockedKeychain(l.ks.m)
	ks.m[webdavSecretKey] = "of another build"
	ks.onlyKey()
	s, _ := l.openWithSecrets(ks)
	if err := s.authNeeded(second(s.loadPassword())); !heldBack(err) {
		t.Fatalf("the password = %v", err)
	}
	if _, err := s.AggregateSpec(l.aggID); !heldBack(err) {
		t.Fatalf("the sources = %v", err)
	}
	must(t, allowKeychain(s)) // which asks about the key alone
	if err := mergeEntries(s); !heldBack(err) || ks.asked() != 2 {
		t.Errorf("the entry = %v, asked for %v", err, ks.asks)
	}
	if spec, err := s.AggregateSpec(l.aggID); err != nil || spec.Sources[0].URL != lockedAgg {
		t.Errorf("the sources = %+v, %v", spec, err)
	}
	if u := s.Unreadable(); u.Count() != 0 || s.localVault() == nil {
		t.Errorf("Unreadable = %+v", u)
	}
	if err := s.authNeeded(second(s.loadPassword())); !heldBack(err) {
		t.Errorf("the password = %v", err)
	}
	s.wg.Wait()
	if p := s.Permissions(); len(p) != 1 || p[0].State != perm.Allowed || !slices.Equal(p[0].Ops, []PermissionOp{perm.MergeKeychain}) || p[0].Problem != "" {
		t.Errorf("permissions = %+v", p)
	}
	must(t, allowKeychain(s))
	if ks.asked() != 2 {
		t.Errorf("asked for %v", ks.asks)
	}
	ks.mu.Lock()
	ks.user, ks.always = func() error { return nil }, true
	ks.mu.Unlock()
	must(t, mergeEntries(s))
	if pw, err := s.loadPassword(); pw != "of another build" {
		t.Errorf("the password = %q, %v", pw, err)
	}
	if p := s.Permissions(); len(p) != 1 || p[0].State != perm.Allowed || len(p[0].Ops) != 0 {
		t.Errorf("permissions = %+v", p)
	}
}

// onlyKey has the user allow the key and refuse every other entry.
func (k *lockedKeychain) onlyKey() {
	k.user = func() error {
		k.mu.Lock()
		defer k.mu.Unlock()
		if strings.HasSuffix(k.asks[len(k.asks)-1], localVaultKey) {
			return nil
		}
		return ErrSecretLocked
	}
}

// otherRefused has the service come upon an entry of another build, as the sync
// page does when it opens.
func otherRefused(t *testing.T, s *Service) {
	t.Helper()
	s.WebDAVInfo()
	s.wg.Wait()
	if err := s.authNeeded(ErrSecretLocked); !heldBack(err) {
		t.Fatalf("the other entry is not refused: %v", err)
	}
}

// TestKeyLostOtherEntryRefused: with the key gone or damaged there is nothing to
// allow, whatever else the keychain refuses: what is to be entered again is still
// told, and the core starts.
func TestKeyLostOtherEntryRefused(t *testing.T) {
	for reason, key := range map[string]string{model.UnreadableMissing: "", model.UnreadableDamaged: "no key"} {
		t.Run(reason, func(t *testing.T) {
			l := newHeldData(t, nil)
			ks := newLockedKeychain(map[string]string{webdavSecretKey: "of another build"})
			if key != "" {
				ks.m[localVaultKey], ks.free[localVaultKey] = key, true
			}
			s, _ := l.open(ks)
			otherRefused(t, s)
			told := func(when string) {
				t.Helper()
				if u := s.Unreadable(); u.Reason != reason || !u.ToEnter() || u.Count() == 0 {
					t.Errorf("%s: %+v", when, u)
				}
			}
			told("at the start")
			s.bootstrap()
			if st := s.Status(); st.Core != model.CoreRunning || st.NeedsKeychain {
				t.Errorf("core %v, %q, NeedsKeychain %v", st.Core, st.CoreError, st.NeedsKeychain)
			}
			if err := mergeEntries(s); !heldBack(err) {
				t.Errorf("the other entry refused = %v", err)
			}
			told("after a no")
			must(t, s.StartCore())
		})
	}
	t.Run(model.UnreadableWaiting, func(t *testing.T) { // the key too
		l := newHeldData(t, nil)
		ks := newLockedKeychain(l.ks.m)
		ks.m[webdavSecretKey] = "of another build"
		s, _ := l.open(ks)
		otherRefused(t, s)
		if u := s.Unreadable(); u.Reason != model.UnreadableWaiting || !heldBack(s.keyWanted()) {
			t.Errorf("%+v", u)
		}
	})
}

// TestNewKeyOtherEntryRefused: the new key the user agreed to is in use, and
// they are not asked about an entry that has nothing to do with it.
func TestNewKeyOtherEntryRefused(t *testing.T) {
	l, _, _ := oldBackup(t)
	ks := newLockedKeychain(map[string]string{webdavSecretKey: "of another build"})
	s, _ := l.openWithSecrets(ks)
	otherRefused(t, s)
	node := model.ManualNode{Name: "N2", Type: model.ProxyTypeTrojan, Server: "m.example.com", Port: 443, Password: "new-pass"}
	if _, ok := NewKeyNeeded(second(s.SaveManualNode(node))); !ok {
		t.Fatal("not asked about the backups")
	}
	must(t, s.NewLocalKey())
	if s.localVault() == nil || !slices.Equal(ks.writes, []string{"set " + localVaultKey}) {
		t.Errorf("in use %v, writes %v", s.localVault() != nil, ks.writes)
	}
	must(t, second(s.SaveManualNode(node)))
	s.wg.Wait()
	if in := clearIn(t, l.dir, "new-pass"); len(in) > 0 || ks.asked() != 0 {
		t.Errorf("in the clear in %v, asked for %v", in, ks.asks)
	}
}

// slowClear is a store whose first InTheClear is held up once it has looked.
type slowClear struct {
	*profile.Store
	in, goOn chan struct{}
	once     sync.Once
}

func (s *slowClear) InTheClear() bool {
	out := s.Store.InTheClear()
	s.once.Do(func() { close(s.in); <-s.goOn })
	return out
}

// TestUnsealedLookOvertaken: a look for what is in the clear that began before the
// new key says nothing after it.
func TestUnsealedLookOvertaken(t *testing.T) {
	l, _, _ := oldBackup(t)
	s, store := l.openWithSecrets(newLockedKeychain(nil))
	s.wg.Wait()
	must(t, second(store.SetManualNodes([]model.ManualNode{{Name: "N", Type: model.ProxyTypeTrojan, Server: "n.example.com", Port: 443, Password: "p-clear"}})))
	slow := &slowClear{Store: store, in: make(chan struct{}), goOn: make(chan struct{})}
	s.d.store = slow
	s.refreshStore(TopicProxies)
	<-slow.in
	made := make(chan error, 1)
	go func() { made <- s.NewLocalKey() }()
	select {
	case err := <-made: // it did not wait for the look
		made <- err
	case <-time.After(300 * time.Millisecond):
	}
	close(slow.goOn)
	must(t, <-made)
	s.wg.Wait()
	if n := s.unsealed.Load(); n != 0 || s.localVault() == nil {
		t.Errorf("%d backups are told, key in use %v", n, s.localVault() != nil)
	}
	s.unsealed.Store(1) // read just before the key came in use
	if u := s.Unreadable(); u.Backups != 0 {
		t.Errorf("with a key: %+v", u)
	}
}

// TestRestoreWhileRunning: taking an authentication back needs the one that
// cannot be read. A core that runs keeps the present one until the user allows
// the keychain.
func TestRestoreWhileRunning(t *testing.T) {
	l := newHeldData(t, nil)
	l.runs(t, func(s *Service, store *profile.Store) { must(t, s.DeleteManualNode(store.ManualNodes()[0].ID)) })
	s, _ := l.open(l.allowing())
	s.bootstrap()
	old, now := s.Settings(), s.Settings()
	now.Advanced.Authentication = []string{"n:pw"}
	must(t, s.UpdateSettings(old, now))
	must(t, s.StartCore())
	lost, err := s.RestoreSettings(now, old)
	if got := s.Settings().Advanced.Authentication; !heldBack(err) || lost || !slices.Equal(got, now.Advanced.Authentication) || !s.running() {
		t.Errorf("restored = %v, %v: %q, running %v", lost, err, got, s.running())
	}
	inForce := func(cred string) {
		t.Helper()
		config, err := os.ReadFile(s.runtime)
		if err != nil || !strings.Contains(string(config), cred) {
			t.Errorf("runtime.yaml without %s (%v):\n%s", cred, err, config)
		}
	}
	inForce("n:pw")

	// Once the keychain is allowed, it comes back.
	must(t, allowKeychain(s))
	inForce("n:pw")
	lost, err = s.RestoreSettings(now, old)
	if got := s.Settings().Advanced.Authentication; err != nil || lost || !slices.Equal(got, []string{LockedCred}) || !s.running() {
		t.Errorf("then restored = %v, %v: %q, running %v", lost, err, got, s.running())
	}
	inForce(LockedCred)
	if in := clearIn(t, l.dir, LockedCred); !slices.Equal(in, []string{filepath.Base(s.runtime)}) { // the core's
		t.Errorf("in the clear in %q", in)
	}
}

// TestRefusedIsTheUsers: an entry that the system does not give without a prompt
// is missing, but nobody has refused it until the user has.
func TestRefusedIsTheUsers(t *testing.T) {
	l := newLockedData(t, nil)
	ks := newLockedKeychain(l.ks.m)
	s, _ := l.openWithSecrets(ks)
	stands := func(when string, want perm.State) {
		t.Helper()
		for range 2 { // a look at it changes nothing
			p := s.Permissions()
			if len(p) != 1 || p[0].State != want || s.Unreadable().Reason != model.UnreadableWaiting {
				t.Errorf("%s: %+v, want %s", when, p, want)
			}
			_ = s.lookAtPermission(perm.Keychain)
		}
	}
	stands("at the start", perm.NotAsked)
	if err := allowKeychain(s); !heldBack(err) {
		t.Fatalf("refused, and yet %v", err)
	}
	stands("refused", perm.Denied)
}

// TestLoadsAskFirst: every way the user has a file loaded asks about the old
// backups first, and what they were to load is still there after the yes.
func TestLoadsAskFirst(t *testing.T) {
	const link = "https://other.example.com/sub?token=loaded-secret"
	with := func(t *testing.T, s *Service, path string) {
		t.Helper()
		doc, _ := s.localSyncDoc()
		doc.Subscriptions = append(doc.Subscriptions, syncfile.Subscription{ID: "abcd1234", Name: "Other", URL: link})
		must(t, os.WriteFile(path, syncfile.Encode(doc), 0o600))
	}
	for name, prepare := range map[string]func(t *testing.T, s *Service, folder string) (load func() error){
		"import": func(t *testing.T, s *Service, _ string) func() error {
			f := filepath.Join(t.TempDir(), "x.yaml")
			with(t, s, f)
			return func() error { return second(s.ImportConfigFile(f, "")) }
		},
		"apply": func(t *testing.T, s *Service, _ string) func() error {
			f := filepath.Join(t.TempDir(), "x.yaml")
			with(t, s, f)
			must(t, second(s.ApplyConfigFile(f, true))) // looking changes nothing
			return func() error { return second(s.ApplyConfigFile(f, false)) }
		},
		"conflict copy": func(t *testing.T, s *Service, folder string) func() error {
			with(t, s, filepath.Join(folder, "lanflow 2.yaml"))
			return func() error { return s.ResolveConfigConflict("lanflow 2.yaml", true) }
		},
		"pending change": func(t *testing.T, s *Service, folder string) func() error {
			with(t, s, filepath.Join(folder, syncfile.FileName))
			// Seen before the key was found to be lost; after that sync waits.
			k := s.d.perms[perm.Keychain].(*keychainItem)
			found := func(why error) {
				k.mu.Lock()
				defer k.mu.Unlock()
				k.lost = why
			}
			why := k.whyLost()
			found(nil)
			for range 4 {
				s.syncStep()
				time.Sleep(2 * time.Millisecond)
			}
			found(why)
			p := s.ConfigSyncStatus().Pending
			if p == nil {
				t.Fatalf("nothing is pending: %+v", s.ConfigSyncStatus())
			}
			return func() error { return second(s.ConfirmSyncFile(p.Hash)) }
		},
	} {
		t.Run(name, func(t *testing.T) {
			folder := t.TempDir()
			l, _, _ := oldBackup(t)
			s, store := l.openWithSecrets(newLockedKeychain(nil))
			s.cs.paused.Store(true)
			s.cs.debounce, s.cs.home = time.Nanosecond, t.TempDir()
			must(t, s.updateSettings(func(set *model.Settings) { set.Sync = model.ConfigSyncSettings{Mode: model.SyncFolder, Dir: folder} }))
			for range 2 {
				s.syncStep()
				time.Sleep(2 * time.Millisecond)
			}
			load := prepare(t, s, folder)
			err := load()
			s.wg.Wait()
			if e, ok := NewKeyNeeded(err); !ok || e.Backups != 1 || !strings.Contains(err.Error(), "Lanflow 窗口") {
				t.Errorf("load = %v, want a NewKeyError about one backup", err)
			}
			if _, ok := store.Get("abcd1234"); ok || len(clearIn(t, l.dir, "loaded-secret")) > 0 {
				t.Error("loaded without a yes")
			}
			must(t, s.NewLocalKey())
			must(t, load())
			s.wg.Wait()
			if sub, _ := store.Get("abcd1234"); sub.URL != link || slices.Contains(clearIn(t, l.dir, "loaded-secret"), "profiles.json") {
				t.Errorf("after the yes: %+v", sub)
			}
		})
	}
	t.Run("data bundle", func(t *testing.T) {
		saved := Secrets
		t.Cleanup(func() { Secrets = saved })
		Secrets = unsupportedSecrets{}
		a, sa, b, sb, _ := migrated(t)
		Secrets = newFakeSecrets()
		mustApply(t, b, mustPlan(t, b), nil)
		spec := dataSpec()
		spec.Sources[0].URL += "&k=loaded-secret"
		must(t, sa.SetAggregateSpec(dataAggID, spec))
		mustApply(t, a, mustPlan(t, a), nil)
		b.s.vaultErr = errVaultKeyMissing
		f := filepath.Join(b.s.opt.DataDir, syncBackupDir, "20261201-100000", "local", "aggregate-b2.json")
		must(t, os.MkdirAll(filepath.Dir(f), 0o700))
		must(t, os.WriteFile(f, []byte(profile.SealedPrefix+"AAAA"), 0o600))
		p := mustPlan(t, b)
		if _, ok := NewKeyNeeded(second(b.s.DataBundleApply(p.ID, nil))); !ok {
			t.Error("not asked")
		}
		if got, _ := sb.AggregateSpec(dataAggID); got.Sources[0].URL == spec.Sources[0].URL {
			t.Error("loaded without a yes")
		}
		must(t, os.Remove(f)) // as good as a yes
		mustApply(t, b, p, nil)
	})
}

// TestPlansSayWhy: planning an import or the data bundle needs the sources of
// the aggregate subscriptions here: it asks for the keychain, or says why they
// cannot be read, and not with an error of the store.
func TestPlansSayWhy(t *testing.T) {
	l := newLockedData(t, nil)
	pack, folder := filepath.Join(t.TempDir(), "x.lanflow"), t.TempDir()
	s, _ := l.openWithSecrets(l.ks)
	s.cs.paused.Store(true)
	must(t, s.ExportLanflowPack(pack, "", true))
	must(t, s.SetConfigSync(model.SyncFolder, folder, ""))
	must(t, s.SetSyncPassphrase(sealPass))
	plans := map[string]func(*Service) error{
		"import": func(s *Service) error { return second(s.ImportLanflowPackPlan(pack, "")) },
		"bundle": func(s *Service) error { return second(s.DataBundlePlan(false)) },
	}
	for name, plan := range plans {
		if err := plan(s); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	s.Shutdown()

	lost := newLockedKeychain(l.ks.m)
	delete(lost.m, localVaultKey)
	for key := range lost.m {
		lost.free[key] = true
	}
	waiting := l.allowing()
	for key := range l.ks.m {
		waiting.free[key] = key != localVaultKey
	}
	s, _ = l.openWithSecrets(lost)
	s.cs.paused.Store(true)
	for name, plan := range plans {
		err := plan(s)
		if !errors.Is(err, errVaultLocked) || heldBack(err) || err.Error() != "本机的加密密钥不见了。聚合订阅「Agg」的来源读不到。请删除后重新创建。" {
			t.Errorf("%s, the key lost: %v", name, err)
		}
	}
	s.Shutdown()
	s, _ = l.openWithSecrets(waiting)
	s.cs.paused.Store(true)
	for name, plan := range plans {
		if err := plan(s); !heldBack(err) {
			t.Errorf("%s, waiting: %v", name, err)
		}
	}
	must(t, allowKeychain(s))
	for name, plan := range plans {
		if err := plan(s); err != nil {
			t.Errorf("%s, allowed: %v", name, err)
		}
	}
}
