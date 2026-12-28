package app

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"lanflow/internal/model"
	"lanflow/internal/platform/keychain"
	"lanflow/internal/platform/perm"
	"lanflow/internal/profile"
	"lanflow/internal/syncfile"
)

// olderEntries are what a version before had in the keychain beside the key.
var olderEntries = map[string]string{
	webdavSecretKey:       "dav-pass-older",
	webdavBackupKeySecret: `{"salt":"YmFja3VwLXNhbHQtMTYtYg==","key":"YmFja3VwLWtleS1iYWNrdXAta2V5LWJhY2t1cC0zMi0="}`,
	tsAuthKeyKey:          "tskey-older",
	feedbackTokenKey:      "feedback-older",
	syncKeySecret:         `{"salt":"c3luYy1zYWx0","key":"c3luYy1rZXktb2xkZXI="}`,
}

// useEntry reads the password of key as the service does where it needs it.
func useEntry(s *Service, key string) (string, error) {
	switch key {
	case webdavSecretKey:
		return s.readSecret(s.webdavSlot(), true)
	case webdavBackupKeySecret:
		return s.readSecret(s.webdavBackupKeySlot(), true)
	case tsAuthKeyKey:
		return s.readSecret(s.tsKeySlot(), true)
	case feedbackTokenKey:
		return s.readSecret(s.tokenSlot(), true)
	}
	k, err := s.readStoredKey()
	if k == nil {
		return "", err
	}
	return fmt.Sprintf(`{"salt":%q,"key":%q}`, k.Salt, k.Key), err
}

func useEntries(t *testing.T, s *Service, want map[string]string) {
	t.Helper()
	for _, key := range slices.Sorted(maps.Keys(want)) {
		if v, err := useEntry(s, key); err != nil || v != want[key] {
			t.Errorf("%s = %q, %v; want %q", key, v, err, want[key])
		}
	}
}

// older is a keychain with the key of l and olderEntries, none of which it asks
// about.
func (l *lockedData) older() *lockedKeychain {
	ks := newLockedKeychain(l.ks.m)
	maps.Copy(ks.m, olderEntries)
	for key := range ks.m {
		ks.free[key] = true
	}
	return ks
}

func (l *lockedData) secretsFile() string { return filepath.Join(l.dir, localSecretsFile) }

// merged checks that the keychain has the key alone, and the file the rest,
// sealed, and nothing left to do.
func (l *lockedData) merged(t *testing.T, ks *lockedKeychain, keys int) {
	t.Helper()
	ks.mu.Lock()
	left := slices.Collect(maps.Keys(ks.m))
	ks.mu.Unlock()
	if !slices.Equal(left, []string{localVaultKey}) {
		t.Errorf("left in the keychain: %v", left)
	}
	recs, err := readLocalSecrets(l.secretsFile())
	if err != nil || len(recs) != keys {
		t.Errorf("%d in the file, want %d: %v", len(recs), keys, err)
	}
	for key, r := range recs {
		if !r.Value.Sealed() || r.Gone || r.Old != "" {
			t.Errorf("%s: sealed %v, gone %v, old %q", key, r.Value.Sealed(), r.Gone, r.Old)
		}
	}
	if fi, err := os.Stat(l.secretsFile()); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, %v", fi, err)
	}
}

// moment is what the disk and the keychain have when Lanflow ends.
type moment struct {
	file string // "" when there is none
	ks   map[string]string
}

func (m moment) has(key string) (inFile, inKeychain bool) {
	recs, _ := parseLocalSecrets([]byte(m.file))
	r, ok := recs[key]
	_, inKeychain = m.ks[key]
	return ok && !r.Gone, inKeychain
}

// moments is a keychain that takes note of every state that Lanflow could end
// in: the file is replaced as a whole, so there is one between any two calls of
// the keychain, before and after.
type moments struct {
	*lockedKeychain
	path string

	mu  sync.Mutex
	all []moment
}

func (k *moments) note() {
	data, _ := os.ReadFile(k.path)
	k.lockedKeychain.mu.Lock()
	m := moment{string(data), maps.Clone(k.m)}
	k.lockedKeychain.mu.Unlock()
	k.mu.Lock()
	defer k.mu.Unlock()
	if n := len(k.all); n == 0 || k.all[n-1].file != m.file || !maps.Equal(k.all[n-1].ks, m.ks) {
		k.all = append(k.all, m)
	}
}

func (k *moments) Get(key string) ([]byte, error) {
	k.note()
	defer k.note()
	return k.lockedKeychain.Get(key)
}

func (k *moments) Ask(key string) ([]byte, error) {
	k.note()
	defer k.note()
	return k.lockedKeychain.Ask(key)
}

func (k *moments) Delete(key string) error {
	k.note()
	defer k.note()
	return k.lockedKeychain.Delete(key)
}

// from puts m back, for a service that starts with it. The keychain asks about
// none of it.
func (l *lockedData) from(t *testing.T, m moment) *moments {
	t.Helper()
	must(t, os.RemoveAll(l.secretsFile()))
	if m.file != "" {
		must(t, os.WriteFile(l.secretsFile(), []byte(m.file), 0o600))
	}
	ks := newLockedKeychain(m.ks)
	for key := range ks.m {
		ks.free[key] = true
	}
	return &moments{lockedKeychain: ks, path: l.secretsFile()}
}

// during returns the states that Lanflow goes through from m while do runs, the
// last one included.
func (l *lockedData) during(t *testing.T, m moment, do func(*Service)) []moment {
	t.Helper()
	ks := l.from(t, m)
	s, _ := l.openWithSecrets(ks)
	do(s)
	s.Shutdown()
	ks.note()
	return ks.all
}

// TestMoveInterrupted: wherever Lanflow ends while the passwords move to the
// file, the next run has all of them, and leaves the key alone in the keychain.
func TestMoveInterrupted(t *testing.T) {
	l := newLockedData(t, nil)
	all := l.during(t, moment{ks: l.older().m}, func(s *Service) { useEntries(t, s, olderEntries) })
	both := 0
	for i, m := range all {
		for key := range olderEntries {
			inFile, inKeychain := m.has(key)
			if !inFile && !inKeychain {
				t.Errorf("%d: %s is in neither", i, key)
			}
			if inFile && inKeychain {
				both++
			}
		}
	}
	if len(all) < 3*len(olderEntries) || both == 0 {
		t.Fatalf("%d states, %d with a value in both: not the steps", len(all), both)
	}
	for i, m := range all {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			ks := l.from(t, m)
			s, _ := l.openWithSecrets(ks)
			useEntries(t, s, olderEntries)
			s.wg.Wait()
			l.merged(t, ks.lockedKeychain, len(olderEntries))
			s.Shutdown()

			// Once more: nothing to do.
			file, _ := os.ReadFile(l.secretsFile())
			clear(ks.gets)
			ks.writes = nil
			s, _ = l.openWithSecrets(ks)
			useEntries(t, s, olderEntries)
			s.Shutdown()
			if again, _ := os.ReadFile(l.secretsFile()); !bytes.Equal(again, file) || len(ks.writes) != 0 || len(ks.gets) != 1 {
				t.Errorf("again: file changed %v, writes %v, reads %v", !bytes.Equal(again, file), ks.writes, ks.gets)
			}
		})
	}
}

// TestChangedInterrupted: a password stored or cleared after a move that did not
// end is not undone by the entry it came from, wherever that ends in turn.
func TestChangedInterrupted(t *testing.T) {
	l := newLockedData(t, nil)
	const old = "dav-pass-older"
	start := moment{ks: maps.Clone(l.ks.m)}
	start.ks[webdavSecretKey] = old
	for i, m := range l.during(t, start, func(s *Service) { useEntries(t, s, map[string]string{webdavSecretKey: old}) }) {
		for what, value := range map[string]string{"stored": "new-pass", "cleared": ""} {
			t.Run(fmt.Sprint(what, i), func(t *testing.T) {
				var before int // states until the call returned
				ks := l.from(t, m)
				s, _ := l.openWithSecrets(ks)
				must(t, s.SetWebDAVPassword(value))
				ks.note()
				before = len(ks.all) - 1
				s.Shutdown()
				ks.note()
				changed := false
				for j, m := range ks.all {
					next := l.from(t, m)
					s, _ := l.openWithSecrets(next)
					v, err := useEntry(s, webdavSecretKey)
					s.Shutdown()
					switch {
					case err != nil || v != value && v != old:
						t.Errorf("%d: %q, %v", j, v, err)
					case v == value:
						changed = true
					case changed || j >= before:
						t.Errorf("%d: the older one is back", j)
					}
					if changed && next.get(webdavSecretKey) != "" {
						t.Errorf("%d: the older one is still there", j)
					}
				}
			})
		}
	}
}

// TestKeyLostDuringMove: with the key gone before an entry was deleted, it
// counts again. After that the password is among what is entered again, and
// never taken for one that is not set.
func TestKeyLostDuringMove(t *testing.T) {
	l := newLockedData(t, nil)
	lost, found := 0, 0
	for i, m := range l.during(t, moment{ks: l.older().m}, func(s *Service) { useEntries(t, s, olderEntries) }) {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			ks := l.from(t, m)
			delete(ks.m, localVaultKey)
			s, _ := l.openWithSecrets(ks)
			var names []string
			for key, want := range olderEntries {
				_, there := m.has(key)
				v, err := useEntry(s, key)
				switch {
				case there && (err != nil || v != want):
					t.Errorf("%s is in the keychain: %q, %v", key, v, err)
				case !there && v != "":
					t.Errorf("%s = %q", key, v)
				case !there && localPasswords[key] != "":
					names = append(names, localPasswords[key])
				}
				if !there {
					lost++
				} else {
					found++
				}
			}
			slices.Sort(names)
			if u := s.Unreadable(); u.Reason != model.UnreadableMissing || !slices.Equal(u.Passwords, names) || u.Count() != 4+len(names) {
				t.Errorf("Unreadable = %+v, want %v", u, names)
			}
			s.wg.Wait()
			if len(ks.writes) != 0 || !maps.Equal(ks.m, func() map[string]string { d := maps.Clone(m.ks); delete(d, localVaultKey); return d }()) {
				t.Errorf("the keychain was written: %v", ks.writes)
			}
		})
	}
	if lost == 0 || found == 0 {
		t.Errorf("%d lost, %d found", lost, found)
	}
}

// TestLostPasswordStopsItsUse: what needs a password that is lost says so, and
// does not go on as if none was set: a backup would go up in the clear.
func TestLostPasswordStopsItsUse(t *testing.T) {
	dav := newDAVFake("u", olderEntries[webdavSecretKey])
	srv := httptest.NewServer(dav)
	t.Cleanup(srv.Close)
	rs, url := newReportServer(t)
	l, file, _ := oldBackup(t) // nothing else is sealed
	must(t, os.Remove(file))
	s, _ := l.openWithSecrets(l.older())
	must(t, s.updateSettings(func(set *model.Settings) {
		set.WebDAV.URL, set.WebDAV.User, set.WebDAV.Dir = srv.URL+"/dav", "u", "lanflow"
		set.Feedback.Endpoint = url
	}))
	useEntries(t, s, olderEntries)
	s.Shutdown()

	s, _ = l.openWithSecrets(newLockedKeychain(nil))
	rep, err := s.BuildFeedback(model.FeedbackOptions{Description: "x"})
	must(t, err)
	stops := func(what string, err error) {
		t.Helper()
		if !errors.Is(err, errVaultLocked) || heldBack(err) {
			t.Errorf("%s = %v", what, err)
		}
	}
	stops("the test", s.TestWebDAV())
	stops("a backup", s.BackupNow())
	stops("a report", second(s.SendFeedback(rep.ID)))
	must(t, s.SetWebDAVPassword(olderEntries[webdavSecretKey]))
	must(t, s.TestWebDAV())
	stops("a backup without its passphrase", s.BackupNow())
	if len(rs.requests) != 0 || len(dav.names()) != 0 {
		t.Errorf("%d reports, uploaded %v", len(rs.requests), dav.names())
	}
	must(t, s.SetWebDAVBackupPassphrase(""))
	must(t, s.BackupNow())
}

// TestPasswordsEnteredAgain: with the key lost the passwords are entered again
// like the rest, and only with the last of them a new key is made.
func TestPasswordsEnteredAgain(t *testing.T) {
	for reason, key := range map[string]string{model.UnreadableMissing: "", model.UnreadableDamaged: "no key", model.UnreadableChanged: "other"} {
		t.Run(reason, func(t *testing.T) {
			l, file, _ := oldBackup(t) // nothing else is sealed
			s, _ := l.openWithSecrets(l.older())
			useEntries(t, s, olderEntries)
			s.Shutdown()
			must(t, os.Remove(file))

			ks := newLockedKeychain(nil)
			switch key {
			case "other":
				must(t, second(newLocalVaultKey(ks.Set)))
			case "no key":
				ks.m[localVaultKey], ks.free[localVaultKey] = key, true
			}
			was := ks.get(localVaultKey)
			s, _ = l.openWithSecrets(ks)
			enter := []struct {
				name string
				set  func(string) error
			}{{model.UnreadableFeedback, s.SetFeedbackToken}, {model.UnreadableTailscale, s.SetTailscaleAuthKey}, {model.UnreadableWebDAV, s.SetWebDAVPassword}}
			for i, e := range enter {
				var left []string
				for _, e := range enter[i:] {
					left = append(left, e.name)
				}
				s.wg.Wait()
				if u := s.Unreadable(); u.Reason != reason || !slices.Equal(u.Passwords, left) || u.Count() != len(left) {
					t.Errorf("Unreadable = %+v, want %v", u, left)
				}
				if ks.get(localVaultKey) != was {
					t.Fatalf("a new key with %v left", left)
				}
				must(t, e.set("again-"+e.name))
			}
			if !waitFor(func() bool { return s.localVault() != nil && !s.secrets.inTheClear() }) {
				t.Fatalf("not sealed: writes %v", ks.writes)
			}
			if u := s.Unreadable(); u.Count() != 0 || (ks.get(localVaultKey) == was) != (key == "other") {
				t.Errorf("Unreadable = %+v, writes %v", u, ks.writes)
			}
			s.Shutdown()
			s, _ = l.openWithSecrets(ks)
			useEntries(t, s, map[string]string{webdavSecretKey: "again-webdav", tsAuthKeyKey: "again-tailscale", feedbackTokenKey: "again-feedback", syncKeySecret: ""})
			if in := clearIn(t, l.dir, "again-"); len(in) > 0 {
				t.Errorf("in the clear in %v", in)
			}
		})
	}
	t.Run("cleared", func(t *testing.T) { // what is not needed any more is in nobody's way
		l, file, _ := oldBackup(t)
		s, _ := l.openWithSecrets(l.older())
		useEntries(t, s, olderEntries)
		s.Shutdown()
		must(t, os.Remove(file))
		ks := newLockedKeychain(nil)
		s, _ = l.openWithSecrets(ks)
		must(t, s.SetFeedbackToken(""))
		must(t, s.SetWebDAVPassword("again"))
		must(t, s.SetTailscaleAuthKey(""))
		if !waitFor(func() bool { return s.localVault() != nil && !s.secrets.inTheClear() }) {
			t.Fatalf("not sealed: %+v, writes %v", s.Unreadable(), ks.writes)
		}
		s.Shutdown()
		s, _ = l.openWithSecrets(ks)
		useEntries(t, s, map[string]string{webdavSecretKey: "again", tsAuthKeyKey: "", feedbackTokenKey: "", syncKeySecret: ""})
	})
	t.Run("old backups", func(t *testing.T) {
		l, _, _ := oldBackup(t)
		s, _ := l.openWithSecrets(l.older())
		useEntries(t, s, olderEntries)
		s.Shutdown()
		file, _ := os.ReadFile(l.secretsFile())
		ks := newLockedKeychain(nil)
		s, _ = l.openWithSecrets(ks)
		if err := s.SetWebDAVPassword("pw"); err != nil { // not the last one
			t.Fatal(err)
		}
		must(t, s.SetTailscaleAuthKey("tskey-pw"))
		if _, ok := NewKeyNeeded(s.SetFeedbackToken("pw")); !ok || len(ks.writes) != 0 {
			t.Errorf("not asked, writes %v", ks.writes)
		}
		if after, _ := os.ReadFile(l.secretsFile()); bytes.Equal(after, file) {
			t.Error("nothing was stored")
		}
		must(t, s.NewLocalKey())
		must(t, s.SetFeedbackToken("pw"))
		if s.localVault() == nil || s.secrets.inTheClear() {
			t.Error("not sealed")
		}
	})
}

// TestOneEntryRefused: each entry that is refused stays for the user, and the
// others move without it.
func TestOneEntryRefused(t *testing.T) {
	l := newLockedData(t, nil)
	for refused := range olderEntries {
		t.Run(refused, func(t *testing.T) {
			must(t, os.RemoveAll(l.secretsFile()))
			ks := l.older()
			ks.free[refused] = false
			s, _ := l.openWithSecrets(ks)
			others := maps.Clone(olderEntries)
			delete(others, refused)
			useEntries(t, s, others)
			if v, err := useEntry(s, refused); !errors.Is(err, ErrSecretLocked) {
				t.Errorf("refused: %q, %v", v, err)
			}
			s.wg.Wait()
			left := maps.Clone(l.ks.m)
			left[refused] = olderEntries[refused]
			if !maps.Equal(ks.m, left) || ks.asked() != 0 {
				t.Errorf("in the keychain: %v, asked for %v", ks.m, ks.asks)
			}
			if p := s.Permissions(); len(p) != 1 || p[0].State != perm.Allowed || !slices.Equal(p[0].Ops, []PermissionOp{perm.MergeKeychain}) {
				t.Errorf("permissions = %+v", p)
			}
			if err := mergeEntries(s); !heldBack(err) || ks.get(refused) == "" {
				t.Errorf("a no = %v", err)
			}
			s.Shutdown()

			// In the next run they allow it, for once.
			ks.user = func() error { return nil }
			s, _ = l.openWithSecrets(ks)
			if _, err := useEntry(s, refused); !errors.Is(err, ErrSecretLocked) {
				t.Errorf("the next run = %v", err)
			}
			must(t, mergeEntries(s))
			useEntries(t, s, olderEntries)
			l.merged(t, ks, len(olderEntries))
			if n := ks.asked(); n != 2 {
				t.Errorf("asked %d times", n)
			}
		})
	}
	for name, failure := range map[string]error{"an error": errors.New("secret service: disconnected"), "no answer": keychain.ErrNoAnswer} {
		t.Run(name, func(t *testing.T) { // nothing the user could allow, and it is not "not set"
			must(t, os.RemoveAll(l.secretsFile()))
			ks := l.older()
			s, _ := l.openWithSecrets(ks)
			ks.mu.Lock()
			ks.getErr = failure
			ks.mu.Unlock()
			for key := range olderEntries {
				if v, err := useEntry(s, key); !errors.Is(err, failure) || v != "" {
					t.Errorf("%s = %q, %v", key, v, err)
				}
			}
			s.wg.Wait()
			if left := s.skippedSubjects(); len(left) != 0 || len(ks.writes) != 0 {
				t.Errorf("left to the user %v, writes %v", left, ks.writes)
			}
			ks.mu.Lock()
			ks.getErr = nil
			ks.mu.Unlock()
			useEntries(t, s, olderEntries)
			l.merged(t, ks, len(olderEntries))
		})
	}
}

// TestAskedInARow: one click goes through all that is refused. What was allowed
// before a no is in use, and the next click asks about the rest.
func TestAskedInARow(t *testing.T) {
	l := newLockedData(t, nil)
	ks := l.older()
	clear(ks.free)
	ks.free[localVaultKey] = true
	n := 0
	ks.user = func() error {
		if n++; n == 3 {
			return ErrSecretLocked
		}
		return nil
	}
	s, _ := l.openWithSecrets(ks)
	for key := range olderEntries {
		_, _ = useEntry(s, key)
	}
	s.wg.Wait()
	if err := mergeEntries(s); !heldBack(err) || len(ks.m) != 1+3 {
		t.Errorf("the third refused: %v, %d entries left", err, len(ks.m)-1)
	}
	must(t, mergeEntries(s))
	useEntries(t, s, olderEntries)
	l.merged(t, ks, len(olderEntries))
	if len(ks.asks) != len(olderEntries)+1 {
		t.Errorf("asked for %v", ks.asks)
	}
}

// TestAllowedOnceNotStored: an entry that the user allowed for this once is in
// use although the file cannot be written, and moves when it can.
func TestAllowedOnceNotStored(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a directory that cannot be written")
	}
	l := newLockedData(t, nil)
	ks := l.allowing()
	ks.free[localVaultKey], ks.m[webdavSecretKey] = true, "older"
	s, _ := l.openWithSecrets(ks)
	_, _ = useEntry(s, webdavSecretKey)
	s.wg.Wait()
	must(t, os.Chmod(l.dir, 0o500))
	t.Cleanup(func() { _ = os.Chmod(l.dir, 0o700) })
	must(t, mergeEntries(s))
	useEntries(t, s, map[string]string{webdavSecretKey: "older"})
	s.wg.Wait()
	if ks.get(webdavSecretKey) != "older" || ks.asked() != 1 {
		t.Errorf("in the keychain %q, asked for %v", ks.get(webdavSecretKey), ks.asks)
	}
	must(t, os.Chmod(l.dir, 0o700))
	if v, err := s.secrets.Get(webdavSecretKey); string(v) != "older" || ks.asked() != 1 {
		t.Errorf("Get = %q, %v, asked for %v", v, err, ks.asks)
	}
	l.merged(t, ks, 1)
}

// TestEnteredWhileKeyWaits: what is stored while the key has yet to be allowed is
// kept and sealed with it then, and the entry of an earlier version does not
// come back over it.
func TestEnteredWhileKeyWaits(t *testing.T) {
	l := newLockedData(t, nil)
	ks := l.allowing()
	maps.Copy(ks.m, olderEntries)
	s, _ := l.openWithSecrets(ks)
	must(t, s.SetWebDAVPassword("new-pass"))
	must(t, s.SetFeedbackToken(""))
	s.wg.Wait()
	want := map[string]string{webdavSecretKey: "new-pass", feedbackTokenKey: ""}
	useEntries(t, s, want)
	if recs, err := readLocalSecrets(l.secretsFile()); err != nil || !recs[webdavSecretKey].Value.InTheClear() || ks.asked() != 0 {
		t.Fatalf("stored as %+v, %v, asked for %v", recs, err, ks.asks)
	}
	s.Shutdown()

	s, _ = l.openWithSecrets(ks) // still waits
	useEntries(t, s, want)
	must(t, allowKeychain(s))
	useEntries(t, s, want)
	if in := clearIn(t, l.dir, "new-pass"); len(in) > 0 {
		t.Errorf("in the clear in %v", in)
	}
	if ks.get(webdavSecretKey) != "" || ks.get(feedbackTokenKey) != "" || !slices.Equal(ks.asks, []string{localVaultKey}) {
		t.Errorf("in the keychain %v, asked for %v", ks.m, ks.asks)
	}
}

// TestChangedDuringPrompt: what the user stores or clears while the prompt about
// the older one is there stays.
func TestChangedDuringPrompt(t *testing.T) {
	for what, value := range map[string]string{"stored": "new-pass", "cleared": ""} {
		t.Run(what, func(t *testing.T) {
			l := newLockedData(t, nil)
			ks := newLockedKeychain(l.ks.m)
			ks.free[localVaultKey], ks.m[webdavSecretKey] = true, "older"
			shown, answer := make(chan struct{}), make(chan struct{})
			s, _ := l.openWithSecrets(ks)
			_, _ = useEntry(s, webdavSecretKey)
			s.wg.Wait()
			ks.user = func() error {
				close(shown)
				<-answer
				ks.mu.Lock()
				defer ks.mu.Unlock()
				ks.m[webdavSecretKey] = "older" // it was read before it was deleted
				return nil
			}
			asked := make(chan error, 1)
			go func() { asked <- mergeEntries(s) }()
			<-shown
			within(t, "storing", func() { must(t, s.SetWebDAVPassword(value)) })
			close(answer)
			must(t, <-asked)
			useEntries(t, s, map[string]string{webdavSecretKey: value})
			if v, _ := s.secrets.Get(webdavSecretKey); string(v) != value {
				t.Errorf("stored %q", v)
			}
		})
	}
}

// TestSecretsAtOnce: readers, writers and the prompt at the same time; the last
// value stored of each key is there in the end, here and in the next run.
func TestSecretsAtOnce(t *testing.T) {
	l := newLockedData(t, nil)
	ks := l.older()
	ks.free[tsAuthKeyKey], ks.free[webdavSecretKey] = false, false
	ks.user = func() error { return nil }
	s, _ := l.openWithSecrets(ks)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for key := range olderEntries {
				if _, err := s.secrets.Get(key); err != nil && !errors.Is(err, ErrSecretLocked) && !errors.Is(err, ErrSecretNotFound) {
					t.Errorf("%s: %v", key, err)
				}
				s.Unreadable()
			}
		})
	}
	wg.Go(func() { _ = mergeEntries(s) })
	wg.Go(func() {
		for i := range 5 {
			must(t, s.secrets.Set(webdavSecretKey, fmt.Append(nil, "pass-", i)))
		}
	})
	wg.Go(func() {
		must(t, s.secrets.Set(feedbackTokenKey, []byte("x")))
		must(t, s.secrets.Delete(feedbackTokenKey))
	})
	wg.Wait()
	s.wg.Wait()
	must(t, mergeEntries(s))
	want := maps.Clone(olderEntries)
	want[webdavSecretKey] = "pass-4"
	delete(want, feedbackTokenKey)
	for range 2 {
		for key, value := range want {
			if v, err := s.secrets.Get(key); err != nil || string(v) != value {
				t.Errorf("%s = %q, %v", key, v, err)
			}
		}
		if _, err := s.secrets.Get(feedbackTokenKey); !errors.Is(err, ErrSecretNotFound) {
			t.Errorf("the cleared one: %v", err)
		}
		s.wg.Wait()
		l.merged(t, ks, len(want))
		s.Shutdown()
		s, _ = l.openWithSecrets(ks)
	}
}

// keepsEntries is a keychain that deletes nothing, or says it did.
type keepsEntries struct {
	*lockedKeychain
	err error
}

func (k *keepsEntries) Delete(string) error { return k.err }

// TestEntryNotDeleted: an entry that stays although it was to be deleted does not
// count, whatever happens to the password, and is deleted once that works.
func TestEntryNotDeleted(t *testing.T) {
	for name, err := range map[string]error{"an error": errors.New("no"), "without a word": nil} {
		t.Run(name, func(t *testing.T) {
			l := newLockedData(t, nil)
			ks := l.older()
			keeps := &keepsEntries{ks, err}
			s, _ := l.openWithSecrets(keeps)
			useEntries(t, s, olderEntries)
			must(t, s.SetWebDAVPassword("new-pass"))
			must(t, s.SetFeedbackToken(""))
			want := maps.Clone(olderEntries)
			want[webdavSecretKey], want[feedbackTokenKey] = "new-pass", ""
			useEntries(t, s, want)
			s.Shutdown()
			s, _ = l.openWithSecrets(keeps)
			useEntries(t, s, want)
			s.Shutdown()
			if len(ks.m) != 1+len(olderEntries) {
				t.Fatalf("in the keychain: %v", ks.m)
			}
			s, _ = l.openWithSecrets(ks)
			useEntries(t, s, want)
			s.wg.Wait() // which may be at it
			l.merged(t, ks, len(olderEntries)-1)
		})
	}
}

// TestReadBackDifferently: an entry is deleted only when the file is read back
// with its value.
func TestReadBackDifferently(t *testing.T) {
	l := newLockedData(t, nil)
	ks := l.older()
	s, _ := l.openWithSecrets(ks)
	x := s.secrets
	x.op.Lock()
	err := x.save(func(recs map[string]localSecret) { recs["k"] = localSecret{Old: oldSame} }, map[string][]byte{"k": []byte("v")})
	x.op.Unlock()
	if !errors.As(err, new(localSecretsError)) {
		t.Errorf("save = %v", err)
	}
	// and what of it does not open does not have the entry deleted
	ks.m["k"], ks.free["k"] = "v", true
	x.op.Lock()
	x.dropOld("k")
	x.op.Unlock()
	if ks.get("k") != "v" {
		t.Error("the entry was deleted")
	}
}

// TestSecretsFileUnreadable: a file that cannot be read is an error, not "not
// set", and nothing is written over it. One that is damaged is kept beside.
func TestSecretsFileUnreadable(t *testing.T) {
	l := newLockedData(t, nil)
	must(t, os.MkdirAll(filepath.Join(l.secretsFile(), "x"), 0o700))
	ks := l.older()
	s, _ := l.openWithSecrets(ks)
	if v, err := useEntry(s, webdavSecretKey); !errors.As(err, new(localSecretsError)) || v != "" {
		t.Errorf("read: %q, %v", v, err)
	}
	if err := s.SetWebDAVPassword("pw"); !errors.As(err, new(localSecretsError)) {
		t.Errorf("stored: %v", err)
	}
	if err := s.SetWebDAVPassword(""); !errors.As(err, new(localSecretsError)) {
		t.Errorf("cleared: %v", err)
	}
	if len(ks.writes) != 0 {
		t.Errorf("writes %v", ks.writes)
	}
	s.Shutdown()

	must(t, os.RemoveAll(l.secretsFile()))
	const damaged = `{"webdav-password": {"value": "enc:v1:abc`
	must(t, os.WriteFile(l.secretsFile(), []byte(damaged), 0o600))
	s, _ = l.openWithSecrets(ks)
	useEntries(t, s, olderEntries)
	l.merged(t, ks, len(olderEntries))
	aside, _ := filepath.Glob(l.secretsFile() + ".unread-*")
	if len(aside) != 1 {
		t.Fatalf("kept as %v", aside)
	}
	if data, _ := os.ReadFile(aside[0]); string(data) != damaged {
		t.Errorf("kept: %s", data)
	}
	if n := oldBackups(l.dir); n != 1 {
		t.Errorf("oldBackups = %d", n)
	}
}

// TestSecretsStayElsewhere: where the system does not ask about its store, each
// password keeps its own entry, or its file when there is no store.
func TestSecretsStayElsewhere(t *testing.T) {
	l := newLockedData(t, nil)
	ks := newFakeSecrets()
	maps.Copy(ks.m, l.ks.m)
	maps.Copy(ks.m, olderEntries)
	s, _ := l.openWithSecrets(ks)
	useEntries(t, s, olderEntries)
	must(t, s.SetWebDAVPassword("new-pass"))
	want := maps.Clone(olderEntries)
	want[webdavSecretKey] = "new-pass"
	maps.Copy(want, l.ks.m)
	if !maps.Equal(ks.m, want) || s.secrets != nil || s.d.permOps[perm.MergeKeychain].run != nil {
		t.Errorf("in the store: %v", ks.m)
	}
	s.Shutdown()
	s, _ = l.openWithSecrets(unsupportedSecrets{})
	must(t, s.SetWebDAVPassword("new-pass"))
	useEntries(t, s, map[string]string{webdavSecretKey: "new-pass"})
	if _, err := os.Stat(filepath.Join(l.dir, webdavSecretFile)); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(l.secretsFile()); !os.IsNotExist(err) {
		t.Errorf("there is a file: %v", err)
	}
}

// TestSecretsStayHere: neither the passwords nor their file leave the machine
// with anything that Lanflow writes or sends, sealed or before there is a key.
func TestSecretsStayHere(t *testing.T) {
	dav := newDAVFake("u", olderEntries[webdavSecretKey])
	srv := httptest.NewServer(dav)
	t.Cleanup(srv.Close)
	l := newLockedData(t, func(set *model.Settings) {
		set.WebDAV.URL, set.WebDAV.User, set.WebDAV.Dir = srv.URL+"/dav", "u", "lanflow"
	})
	words := []string{localSecretsFile, "local-secrets/", "dav-pass-older", "tskey-older", "feedback-older", "c3luYy1rZXktb2xkZXI", "YmFja3VwLWtleS1iYWNrdXA"}
	for _, waits := range []bool{false, true} {
		t.Run(fmt.Sprint("waits=", waits), func(t *testing.T) {
			must(t, os.RemoveAll(l.secretsFile()))
			ks := l.older()
			s, _ := l.openWithSecrets(ks)
			useEntries(t, s, olderEntries)
			if waits { // in the clear, on the disk
				s.Shutdown()
				ks.free[localVaultKey] = false
				s, _ = l.openWithSecrets(ks)
				must(t, s.SetWebDAVPassword("dav-pass-older"))
				must(t, s.SetTailscaleAuthKey("tskey-older"))
				must(t, s.SetFeedbackToken("feedback-older"))
			}
			sealed := words
			recs, err := readLocalSecrets(l.secretsFile())
			must(t, err)
			for _, r := range recs {
				text, _ := r.Value.MarshalText()
				sealed = append(slices.Clone(sealed), string(text))
			}
			out, folder := t.TempDir(), t.TempDir()
			must(t, s.ExportDiagnostics(filepath.Join(out, "diag.zip")))
			rep, err := s.BuildFeedback(model.FeedbackOptions{Description: "x", IncludeDiagnostics: true, IncludeLog: true})
			must(t, err)
			must(t, s.SaveFeedback(rep.ID, filepath.Join(out, "feedback.zip")))
			if !waits { // else they wait for the key
				must(t, s.ExportSettings(filepath.Join(out, "settings.yaml"), true))
				must(t, s.ExportLanflowPack(filepath.Join(out, "all.lanflow"), "", true))
				must(t, s.SetConfigSync(model.SyncFolder, folder, ""))
				must(t, second(s.SyncConfigNow(model.SyncDirPush)))
				must(t, s.SetWebDAVBackupPassphrase(""))
				must(t, s.BackupNow())
			}
			n := 0
			look := func(name string, data []byte) {
				t.Helper()
				n++
				for _, w := range sealed {
					if bytes.Contains(data, []byte(w)) || strings.Contains(name, localSecretsFile) {
						t.Errorf("%s has %.12s…", name, w)
					}
				}
			}
			for _, dir := range []string{out, folder, s.opt.LogDir} {
				must(t, filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
					if err != nil || d.IsDir() {
						return err
					}
					data, err := os.ReadFile(p)
					if err != nil {
						return err
					}
					look(p, data)
					if z, err := zip.NewReader(bytes.NewReader(data), int64(len(data))); err == nil {
						for _, f := range z.File {
							r, err := f.Open()
							must(t, err)
							data, err := io.ReadAll(r)
							must(t, err)
							look(p+"/"+f.Name, data)
						}
					}
					return nil
				}))
			}
			for name, data := range dav.files {
				look(name, data)
			}
			if n < 5 || !waits && len(dav.files) == 0 {
				t.Errorf("looked at %d files", n)
			}
			s.Shutdown()
		})
	}
}

// TestLinkEntriesAreMerged: the entries of links and nodes go the same way, and
// one that is refused is replaced by what Lanflow has, without a question.
func TestLinkEntriesAreMerged(t *testing.T) {
	for _, free := range []bool{true, false} {
		t.Run(fmt.Sprint("free=", free), func(t *testing.T) {
			l := newLockedData(t, nil)
			ks := newLockedKeychain(l.ks.m)
			ks.free[localVaultKey] = true
			ks.m["sub-"+l.subID], ks.free["sub-"+l.subID] = lockedURL, free
			s, store := l.openWithSecrets(ks)
			must(t, s.storeLinkSecrets(store.List()))
			s.wg.Wait()
			if len(ks.m) != 1 || len(s.skippedSubjects()) != 0 || ks.asked() != 0 {
				t.Errorf("in the keychain %v, left %v", ks.m, s.skippedSubjects())
			}
			if v, err := s.secrets.Get("sub-" + l.subID); string(v) != lockedURL {
				t.Errorf("link = %q, %v", v, err)
			}
		})
	}
}

// TestSealedLooksLikeAValue: a password that begins like a sealed value is one.
func TestSealedLooksLikeAValue(t *testing.T) {
	l := newLockedData(t, nil)
	ks := l.allowing()
	s, _ := l.openWithSecrets(ks)
	const value = profile.SealedPrefix + "abc"
	must(t, s.SetWebDAVPassword(value))
	useEntries(t, s, map[string]string{webdavSecretKey: value})
	must(t, allowKeychain(s))
	s.Shutdown()
	s, _ = l.openWithSecrets(ks)
	must(t, allowKeychain(s))
	useEntries(t, s, map[string]string{webdavSecretKey: value})
}

// A file from elsewhere names the key itself as a link, a credential or the
// password: it is neither given nor touched.
func TestKeyIsNoReference(t *testing.T) {
	ref := syncfile.KeychainPrefix + localVaultKey
	for name, put := range map[string]func(doc *syncfile.Doc){
		"link":       func(doc *syncfile.Doc) { doc.Subscriptions[0].URL = ref },
		"credential": func(doc *syncfile.Doc) { doc.ManualNodes[0].Password = ref },
		"password":   func(doc *syncfile.Doc) { doc.WebDAVPassword = ref },
		"another":    func(doc *syncfile.Doc) { doc.Subscriptions[0].URL = syncfile.KeychainPrefix + feedbackTokenKey },
	} {
		for how, load := range map[string]func(s *Service, file string) error{
			"preview": func(s *Service, file string) error { return second(s.ApplyConfigFile(file, true)) },
			"load":    func(s *Service, file string) error { return second(s.ApplyConfigFile(file, false)) },
			"import":  func(s *Service, file string) error { return second(s.ImportSettings(file)) },
		} {
			t.Run(name+" "+how, func(t *testing.T) {
				l := newLockedData(t, nil)
				ks := l.older()
				s, store := l.openWithSecrets(ks)
				folder := t.TempDir()
				must(t, s.SetConfigSync(model.SyncFolder, folder, ""))
				data, err := os.ReadFile(filepath.Join(folder, syncfile.FileName))
				must(t, err)
				doc, err := syncfile.Decode(data, defaultSettings())
				must(t, err)
				put(&doc)
				file := filepath.Join(t.TempDir(), "other.yaml")
				must(t, os.WriteFile(file, syncfile.Encode(doc), 0o600))
				if err := load(s, file); err != nil {
					t.Logf("load: %v", err)
				}
				if ks.get(localVaultKey) == "" || slices.ContainsFunc(ks.writes, func(w string) bool { return strings.Contains(w, localVaultKey) }) {
					t.Errorf("the key was touched: %v", ks.writes)
				}
				for _, sub := range store.List() {
					if sub.URL == ks.get(localVaultKey) || sub.URL == olderEntries[feedbackTokenKey] {
						t.Errorf("a secret became the link of %s", sub.Name)
					}
				}
				s.Shutdown()
				s, _ = l.openWithSecrets(ks)
				if u := s.Unreadable(); u.Count() != 0 {
					t.Errorf("next run: %+v", u)
				}
			})
		}
	}
	l := newLocalSecrets(t.TempDir(), nil)
	if _, err := l.Get(localVaultKey); !errors.Is(err, ErrSecretNotFound) {
		t.Errorf("get = %v", err)
	}
	if l.Set(localVaultKey, []byte("x")) == nil || l.Delete(localVaultKey) == nil {
		t.Error("written or deleted")
	}
}

// What the user starts asks for the keychain, the automatic backup does not.
func TestBackupAsks(t *testing.T) {
	for _, mode := range []string{"entry refused", "key refused, moved", "key refused, not moved"} {
		t.Run(mode, func(t *testing.T) {
			dav := newDAVFake("u", olderEntries[webdavSecretKey])
			srv := httptest.NewServer(dav)
			t.Cleanup(srv.Close)
			l := newLockedData(t, func(set *model.Settings) {
				set.WebDAV.URL, set.WebDAV.User, set.WebDAV.Dir = srv.URL+"/dav", "u", "lanflow"
			})
			ks := l.older()
			if mode == "key refused, moved" {
				s, _ := l.openWithSecrets(ks)
				useEntries(t, s, olderEntries)
				s.Shutdown()
			}
			clear(ks.free)
			ks.free[localVaultKey] = mode == "entry refused"
			s, _ := l.openWithSecrets(ks)
			for name, do := range map[string]func() error{"test": s.TestWebDAV, "backup": s.BackupNow,
				"list":    func() error { return second(s.ListBackups()) },
				"restore": func() error { return second(s.RestoreBackup("lanflow-backup-20260101-000000.yaml")) },
				"delete":  func() error { return s.DeleteBackup("lanflow-backup-20260101-000000.yaml") }} {
				err := do()
				if _, ok := AuthNeeded(err); !ok {
					t.Errorf("%s = %v", name, err)
				}
			}
			err := s.backup(true)
			if _, ok := AuthNeeded(err); ok || err == nil {
				t.Errorf("automatic backup = %v", err)
			}
			if mode != "entry refused" {
				return
			}
			s.Shutdown()
			ks.user = func() error { return nil }
			s, _ = l.openWithSecrets(ks) // nothing has looked at the entries yet
			if _, ok := AuthNeeded(s.BackupNow()); !ok {
				t.Error("not asked for")
			}
			must(t, mergeEntries(s))
			if err := s.BackupNow(); err != nil {
				t.Errorf("after all that was asked for: %v; %v", err, ks.asks)
			}
		})
	}
}

// Called off while the system asks about the first entry: that one still moves,
// as the user allowed it, and there is no other prompt.
func TestMergeCalledOff(t *testing.T) {
	l := newLockedData(t, nil)
	ks := l.older()
	clear(ks.free)
	ks.free[localVaultKey] = true
	ctx, cancel := context.WithCancel(t.Context())
	ks.user = func() error { cancel(); return nil }
	s, _ := l.openWithSecrets(ks)
	for key := range olderEntries {
		_, _ = useEntry(s, key)
	}
	s.wg.Wait()
	if err := s.mergeKeychain(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("merge = %v", err)
	}
	if n := ks.asked(); n != 1 {
		t.Fatalf("asked for %v", ks.asks)
	}
	if ks.get(ks.asks[0]) != "" {
		t.Errorf("%s is still in the keychain", ks.asks[0])
	}
}

// One entry that the user keeps refusing is in no other's way.
func TestRefusedEntryLast(t *testing.T) {
	l := newLockedData(t, nil)
	ks := l.older()
	ks.free[feedbackTokenKey], ks.free[webdavSecretKey] = false, false
	ks.user = func() error {
		if ks.asks[len(ks.asks)-1] == feedbackTokenKey || len(ks.asks) == 2 { // the other one by mistake
			return ErrSecretLocked
		}
		return nil
	}
	s, _ := l.openWithSecrets(ks)
	_, _ = useEntry(s, feedbackTokenKey)
	_, _ = useEntry(s, webdavSecretKey)
	s.wg.Wait()
	for range 4 {
		if _, ok := AuthNeeded(mergeEntries(s)); !ok {
			t.Error("the refusal is not told")
		}
	}
	if v, err := useEntry(s, webdavSecretKey); err != nil || v != olderEntries[webdavSecretKey] {
		t.Errorf("webdav = %q, %v; asked for %v", v, err, ks.asks)
	}
}

// A keychain that does not answer is asked once, and what was refused before
// stays with the user.
func TestNoAnswerKeepsWaiting(t *testing.T) {
	l := newLockedData(t, nil)
	ks := l.older()
	clear(ks.free)
	ks.free[localVaultKey] = true
	s, _ := l.openWithSecrets(ks)
	for key := range olderEntries {
		_, _ = useEntry(s, key)
	}
	s.wg.Wait()
	left := s.skippedSubjects()
	ks.getErr = keychain.ErrNoAnswer
	if out := s.secrets.waiting(); len(out) != len(olderEntries) {
		t.Errorf("waiting %v", out)
	}
	if now := s.skippedSubjects(); len(left) == 0 || !slices.Equal(now, left) {
		t.Errorf("left to the user %v, then %v", left, now)
	}
}

// An earlier version, installed again, stored another password in the entry that
// could not be deleted.
func TestNewerEntryCounts(t *testing.T) {
	l := newLockedData(t, nil)
	ks := l.older()
	s, _ := l.openWithSecrets(&keepsEntries{ks, errors.New("no")})
	useEntries(t, s, olderEntries)
	s.Shutdown()
	ks.m[webdavSecretKey] = "typed later"
	s, _ = l.openWithSecrets(ks)
	if !waitFor(func() bool { return ks.get(webdavSecretKey) == "" }) {
		t.Fatal("the entry stays")
	}
	if v, err := useEntry(s, webdavSecretKey); v != "typed later" {
		t.Errorf("webdav = %q, %v", v, err)
	}
}

// As long as that value has not come over, the entry stays.
func TestNewerEntryStays(t *testing.T) {
	const key = feedbackTokenKey // the first that would be deleted
	for name, fail := range map[string]func(t *testing.T, l *lockedData, ks *lockedKeychain) (over func()){
		"no answer": func(_ *testing.T, _ *lockedData, ks *lockedKeychain) func() {
			ks.getErr = keychain.ErrNoAnswer
			return func() { ks.getErr = nil }
		},
		"not written": func(t *testing.T, l *lockedData, _ *lockedKeychain) func() {
			if runtime.GOOS == "windows" || os.Geteuid() == 0 {
				t.Skip("the directory takes a file all the same")
			}
			must(t, os.Chmod(l.dir, 0o500))
			t.Cleanup(func() { _ = os.Chmod(l.dir, 0o700) })
			return func() { must(t, os.Chmod(l.dir, 0o700)) }
		},
	} {
		t.Run(name, func(t *testing.T) {
			l := newLockedData(t, nil)
			ks := l.older()
			s, _ := l.openWithSecrets(&keepsEntries{ks, errors.New("no")})
			useEntries(t, s, olderEntries)
			s.wg.Wait()
			s.secrets.st = ks // which deletes from now on
			ks.m[key] = "typed later"
			over := fail(t, l, ks)
			_ = s.secrets.seal()
			if ks.m[key] != "typed later" {
				t.Fatal("deleted, and nowhere else")
			}
			over()
			must(t, s.secrets.seal())
			if v, err := s.secrets.Get(key); string(v) != "typed later" || ks.get(key) != "" {
				t.Errorf("the token = %q, %v; the entry %q", v, err, ks.get(key))
			}
		})
	}
}

// goneKeychain is one that is not there for a while (Linux without a Secret
// Service).
type goneKeychain struct {
	*lockedKeychain
	gone bool
}

func (g *goneKeychain) Get(key string) ([]byte, error) {
	if g.gone {
		return nil, errors.ErrUnsupported
	}
	return g.lockedKeychain.Get(key)
}

func (g *goneKeychain) Delete(key string) error {
	if g.gone {
		return errors.ErrUnsupported
	}
	return g.lockedKeychain.Delete(key)
}

func TestClearedWithoutKeychain(t *testing.T) {
	l := newLockedData(t, nil)
	g := &goneKeychain{lockedKeychain: l.older()}
	s, _ := l.openWithSecrets(&keepsEntries{g.lockedKeychain, ErrSecretLocked})
	must(t, s.SetWebDAVPassword("new")) // the entry is replaced, and still there
	s.Shutdown()
	g.gone = true
	s, _ = l.openWithSecrets(g)
	must(t, s.SetWebDAVPassword(""))
	s.Shutdown()
	g.gone = false
	s, _ = l.openWithSecrets(g)
	if v, err := useEntry(s, webdavSecretKey); v != "" || err != nil {
		t.Errorf("cleared, and back: %q, %v", v, err)
	}
}

// Without a keychain nothing is encrypted, which the settings page says.
func TestStoredWithoutKeychain(t *testing.T) {
	l, file, _ := oldBackup(t)
	g := &goneKeychain{lockedKeychain: l.older()}
	s, _ := l.openWithSecrets(g)
	useEntries(t, s, olderEntries)
	s.Shutdown()
	must(t, os.Remove(file))
	g.gone = true
	s, _ = l.openWithSecrets(g)
	must(t, s.SetWebDAVPassword("typed"))
	if kind := s.WebDAVInfo().PasswordStore; kind != model.PasswordStoreFile {
		t.Errorf("without a keychain: %s", kind)
	}
	s.Shutdown()
	g.gone = false
	s, _ = l.openWithSecrets(g)
	if v, err := useEntry(s, webdavSecretKey); v != "typed" || err != nil {
		t.Errorf("back again: %q, %v", v, err)
	}
	if kind := s.WebDAVInfo().PasswordStore; kind != model.PasswordStoreKeychain {
		t.Errorf("with the keychain: %s", kind)
	}
}
