package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"lanflow/internal/model"
	"lanflow/internal/syncfile"
)

// The folder is on a drive that is not mounted: there is no file, and none can be
// written. What was prepared for writing it says nothing of the one that comes back.

// unmounted has the folder dir away, and nothing can be made in its place: not allowed
// ("denied", as in /Volumes), or not possible ("no target").
func unmounted(t *testing.T, dir, how string) (mount func()) {
	t.Helper()
	real, parent := dir+"-real", filepath.Dir(dir)
	must(t, os.Rename(dir, real))
	if how == "denied" {
		undo := readOnly(t, parent)
		return func() {
			undo()
			must(t, os.Rename(real, dir))
		}
	}
	must(t, os.Symlink(dir+"-nowhere/x", dir))
	return func() {
		must(t, os.Remove(dir))
		must(t, os.Rename(real, dir))
	}
}

var unmountedHow = []string{"denied", "no target"}

// secretsIn are the link, the password of the node and the WebDAV password in the sync
// file, as sealPass opens them, or as they are there.
func secretsIn(t *testing.T, dir string) (v syncedValues) {
	t.Helper()
	doc := readSync(t, dir)
	if doc.Encryption != nil {
		key, err := doc.Encryption.Unlock(sealPass)
		must(t, err)
		sealed := syncfile.SealedValues(doc)
		open := func(at, is string) string {
			if sealed[at] == "" {
				return is
			}
			p, err := syncfile.Open(key, at, sealed[at])
			must(t, err)
			return p
		}
		v.link = open(syncfile.SubscriptionPath("cafe0001"), "")
		v.node = open(syncfile.ManualNodeSecretPath(doc.ManualNodes[0].ID, "password"), "")
		v.webdav = open(syncfile.WebDAVPasswordPath, "")
		return v
	}
	return syncedValues{doc.Subscriptions[0].URL, doc.ManualNodes[0].Password, doc.WebDAVPassword}
}

func enters(t *testing.T, h *harness, password string) {
	t.Helper()
	must(t, h.s.SetWebDAVPassword(password))
	h.s.markSyncDirty()
	waitEmitterIdle(t, h.s.em)
}

// All of it: LANFLOW_SYNC_ALL=1.
func TestFolderNotMounted(t *testing.T) {
	n := 0
	for _, device := range []string{"all here", "no passphrase entered", "password to store", "credential missing"} {
		for _, how := range unmountedHow {
			for _, before := range []string{"", "written anew once", "written anew when started without"} {
				for _, restart := range []bool{false, true} {
					for _, here := range []string{"", "setting", "password"} {
						for _, there := range []bool{false, true} {
							for _, choice := range []string{"upload", "use local"} {
								if n++; os.Getenv("LANFLOW_SYNC_ALL") == "" && n%19 != 0 {
									continue // prime stride coprime to 2, 3, 4: every option value still gets covered
								}
								if here == "password" && (device == "password to store" || device == "credential missing") {
									continue // it cannot be stored, or is not in the file
								}
								t.Run(fmt.Sprintf("%s, %s, before %q, restarted %v, here %q, there %v, %s", device, how, before, restart, here, there, choice), func(t *testing.T) {
									t.Parallel()
									notMounted(t, device, how, before, restart, here, there, choice)
								})
							}
						}
					}
				}
			}
		}
	}
}

func notMounted(t *testing.T, device, how, before string, restart bool, here string, there bool, choice string) {
	var a, b *harness
	var ks *flakySecrets
	var dir string
	switch device {
	case "all here", "password to store":
		a, b, ks, _, dir = changedByOther(t)
		if device == "password to store" {
			ks.sets[webdavSecretKey] = 1 << 30
		}
		stepsOf(t, b, 2)
		if due, _ := b.s.webdavDue(); due != (device == "password to store") {
			t.Fatal("due:", due)
		}
	case "no passphrase entered":
		a, b, dir = lateDevice(t)
	default:
		a, _, dir = syncHarness(t)
		must(t, a.s.SetConfigSync(model.SyncFolder, dir, ""))
		addSub(t, a, "cafe0001", sealLink)
		addNode(t, a, "N1", model.ProxyTypeTrojan)
		b, _ = secondDevice(t, dir)
		stepsOf(t, b, 1)
		if b.s.ManualNodes()[0].Password != "" {
			t.Fatal("not missing")
		}
	}
	path := syncPath(dir)
	if before != "" { // the record of that stays
		text := syncBytes(t, dir)
		must(t, os.Remove(path))
		stepsOf(t, b, 2)
		if before == "written anew when started without" {
			must(t, os.Remove(path))
			reopenAs(t, b)
			stepsOf(t, b, 2)
			putsBack(t, dir, text)
			stepsOf(t, b, 3)
			if p := b.s.ConfigSyncStatus().Pending; p != nil {
				must(t, second(b.s.ConfirmSyncFile(p.Hash)))
				stepsOf(t, b, 2)
			}
		}
	}
	want, had, was := secretsIn(t, dir), valuesOf(b), b.s.Settings().LogLevel

	mount := unmounted(t, dir, how)
	if restart {
		reopenAs(t, b)
	}
	writeNow(b)
	stepsOf(t, b, 2)
	if b.s.ConfigSyncStatus().Error == "" {
		t.Error("nothing says that it is not written")
	}
	mine := was
	switch here {
	case "setting":
		mine = "debug"
		setLevel(t, b, mine)
	case "password":
		enters(t, b, "dav-entered")
		had.webdav = "dav-entered"
	}
	writeNow(b)
	stepsOf(t, b, 2)
	mount()
	theirs := was
	if there {
		stepsOf(t, a, 1)
		if p := a.s.ConfigSyncStatus().Pending; p != nil { // written by one without the key
			must(t, second(a.s.ConfirmSyncFile(p.Hash)))
		}
		theirs = "warning"
		changesTo(t, a, dir, theirs)
	}
	file := syncBytes(t, dir)
	stepsOf(t, b, 4)

	st := b.s.ConfigSyncStatus()
	switch {
	case st.Pending != nil:
		if !there {
			t.Errorf("asked about its own: %+v", st.Pending)
		}
		if syncBytes(t, dir) != file || b.s.Settings().LogLevel != mine {
			t.Errorf("written %v, level %q: %+v", syncBytes(t, dir) != file, b.s.Settings().LogLevel, st.Pending)
		}
	case there && here != "":
		t.Errorf("both were changed, and nobody was asked: level %q, file %q", b.s.Settings().LogLevel, fileLevel(t, dir))
	default:
		if there {
			mine = theirs
		}
		if b.s.Settings().LogLevel != mine || fileLevel(t, dir) != mine {
			t.Errorf("level %q, file %q, want %q: %+v", b.s.Settings().LogLevel, fileLevel(t, dir), mine, st)
		}
	}
	if got := valuesOf(b); got != had {
		t.Errorf("it has %+v, not %+v", got, had)
	}
	entered := func() {
		if here == "password" && b.s.sealKey() != nil {
			want.webdav = "dav-entered"
		}
	}
	if st.Pending == nil {
		entered()
	}
	if got := secretsIn(t, dir); got != want {
		t.Fatalf("the file has %+v, not %+v", got, want)
	}
	if st.Pending != nil {
		if choice == "upload" {
			must(t, second(b.s.SyncConfigNow(model.SyncDirPush)))
		} else {
			must(t, b.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseLocal))
		}
		stepsOf(t, b, 2)
		entered()
		if device == "password to store" && choice == "use local" {
			want.webdav = sealDAV // this machine's own counts then (passwordOverruled)
		}
		if got := secretsIn(t, dir); got != want || fileLevel(t, dir) != mine {
			t.Errorf("chosen: the file has %+v, not %+v; level %q", got, want, fileLevel(t, dir))
		}
	}
	if want.link == sealLink || device == "credential missing" {
		return // a's
	}
	stepsOf(t, a, 2)
	if p := a.s.ConfigSyncStatus().Pending; p != nil {
		t.Errorf("a: %+v", p)
	}
	if got := valuesOf(a); got != want {
		t.Errorf("a has %+v, not %+v", got, want)
	}
}

// Lanflow started without the file, and has written it anew without what only that one
// has. It is back, or what the other device made of it: whatever is written over it has
// that again.
func TestFileBackAfterStartingWithout(t *testing.T) {
	n := 0
	for _, device := range []string{"no passphrase entered", "password to store"} {
		for _, again := range []bool{false, true} {
			for _, here := range []bool{false, true} {
				for _, there := range []bool{false, true} {
					for _, choice := range []string{"upload", "use local", "pick, upload"} {
						if n++; os.Getenv("LANFLOW_SYNC_ALL") == "" && n%5 != 0 {
							continue // prime stride coprime to 2, 3; set LANFLOW_SYNC_ALL=1 for all 48
						}
						t.Run(fmt.Sprintf("%s, restarted once more %v, changed here %v, there %v, %s", device, again, here, there, choice), func(t *testing.T) {
							t.Parallel()
							var a, b *harness
							var dir string
							if device == "password to store" {
								var ks *flakySecrets
								a, b, ks, _, dir = changedByOther(t)
								ks.sets[webdavSecretKey] = 1 << 30
								stepsOf(t, b, 1)
							} else {
								a, b, dir = lateDevice(t)
							}
							before, want := syncBytes(t, dir), secretsIn(t, dir)
							rewritten(t, b, dir)
							must(t, os.Remove(syncPath(dir)))
							reopenAs(t, b)
							stepsOf(t, b, 2)
							if got := secretsIn(t, dir); got == want {
								t.Fatal("it knows all of it")
							}
							if here {
								changesTo(t, b, dir, "debug")
							}
							if again {
								reopenAs(t, b)
								stepsOf(t, b, 2)
							}
							putsBack(t, dir, before)
							if there {
								changesTo(t, a, dir, "warning")
							}
							stepsOf(t, b, 3)
							if got := secretsIn(t, dir); got != want {
								t.Fatalf("the file has %+v, not %+v", got, want)
							}
							switch choice {
							case "upload":
								must(t, second(b.s.SyncConfigNow(model.SyncDirPush)))
							case "pick, upload":
								if err := b.s.SetConfigSync(model.SyncFolder, dir, ""); err != nil && !errors.Is(err, ErrConfigSyncChoice) {
									t.Fatal(err)
								}
								must(t, second(b.s.SyncConfigNow(model.SyncDirPush)))
							default:
								must(t, b.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseLocal))
								if device == "password to store" {
									want.webdav = sealDAV // passwordOverruled
								}
							}
							stepsOf(t, b, 2)
							if got := secretsIn(t, dir); got != want || fileLevel(t, dir) != b.s.Settings().LogLevel {
								t.Errorf("written: the file has %+v, not %+v; level %q", got, want, fileLevel(t, dir))
							}
						})
					}
				}
			}
		}
	}
}

// The passphrase is set, changed or turned off, which cannot be written, and Lanflow
// starts again: what the user chose last stands, whether the file is back or not.
func TestPassphraseNotWrittenAndRestarted(t *testing.T) {
	for _, to := range []string{"set", "changed", "turned off"} {
		for _, how := range []string{"read-only", "denied", "no target"} {
			for _, first := range []bool{false, true} { // else the file was never gone: only turning it off is known then
				for _, back := range []bool{false, true} {
					if !first && to != "turned off" {
						continue
					}
					t.Run(fmt.Sprintf("%s, %s, written anew before %v, back %v", to, how, first, back), func(t *testing.T) {
						t.Parallel()
						_, b, dir := devices(t, to != "set")
						if first {
							rewritten(t, b, dir)
						}
						own := syncBytes(t, dir)
						if how == "read-only" || !back {
							must(t, os.Remove(syncPath(dir)))
						}
						var mount func()
						if how == "read-only" {
							mount = readOnly(t, dir)
						} else {
							mount = unmounted(t, dir, how)
						}
						stepsOf(t, b, 2)
						pass := map[string]string{"set": sealPass, "changed": "another passphrase"}[to]
						if err := b.s.SetSyncPassphrase(pass); err == nil {
							t.Fatal("written")
						}
						stepsOf(t, b, 1)
						reopenAs(t, b)
						stepsOf(t, b, 1)
						mount()
						if back {
							putsBack(t, dir, own)
						}
						writeNow(b)
						stepsOf(t, b, 4)
						st, d := b.s.ConfigSyncStatus(), readSync(t, dir)
						if (d.Encryption != nil) != (pass != "") || st.Encrypted != (pass != "") || st.Locked || st.Pending != nil {
							t.Fatalf("encryption %v: %+v", d.Encryption, st)
						}
						if pass != "" {
							if _, err := d.Encryption.Unlock(pass); err != nil || d.Encryption.MAC == "" {
								t.Errorf("mac %q: %v", d.Encryption.MAC, err)
							}
						}
					})
				}
			}
		}
	}
}

// The folder is picked again while the file is not there: the passphrase stays as it is,
// also when it was turned off and that is not written.
func TestPickedAgainWithoutTheFile(t *testing.T) {
	for _, manual := range []bool{false, true} {
		for _, before := range []bool{false, true} {
			_, b, dir := bothDevices(t)
			must(t, b.s.SetConfigSyncAuto(!manual))
			if before {
				must(t, os.Remove(syncPath(dir)))
				must(t, second(b.s.SyncConfigNow(model.SyncDirPush)))
			}
			must(t, os.Remove(syncPath(dir)))
			must(t, b.s.SetConfigSync(model.SyncFolder, dir, ""))
			stepsOf(t, b, 2)
			if d := readSync(t, dir); d.Encryption == nil || d.Encryption.MAC == "" || b.s.ConfigSyncStatus().Locked {
				t.Errorf("by hand %v, before %v: %+v", manual, before, b.s.ConfigSyncStatus())
			}

			own := syncBytes(t, dir)
			must(t, os.Remove(syncPath(dir)))
			undo := readOnly(t, dir)
			if b.s.SetSyncPassphrase("") == nil || b.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseLocal) == nil {
				t.Fatal("written")
			}
			undo()
			putsBack(t, dir, own)
			must(t, second(b.s.SyncConfigNow(model.SyncDirPush)))
			stepsOf(t, b, 2)
			if st := b.s.ConfigSyncStatus(); readSync(t, dir).Encryption != nil || st.Encrypted {
				t.Errorf("by hand %v, before %v: on again: %+v", manual, before, st)
			}
		}
	}
}

// Picked again after a start without the file, and not written: it is not taken to have
// no passphrase, so the WebDAV password entered then is a change.
func TestPickedAgainAndNotWritten(t *testing.T) {
	a, b, dir := bothDevices(t)
	before := syncBytes(t, dir)
	must(t, os.Remove(syncPath(dir)))
	must(t, b.s.SetConfigSyncAuto(false))
	undo := readOnly(t, dir)
	reopenAs(t, b)
	if err := b.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseLocal); err == nil {
		t.Fatal("written")
	}
	enters(t, b, "dav-entered")
	undo()
	putsBack(t, dir, before)
	changesTo(t, a, dir, "warning")
	if err := second(b.s.SyncConfigNow(model.SyncDirBoth)); !errors.Is(err, ErrConfigSyncChoice) {
		t.Error(err)
	}
	if pw, _ := b.s.loadPassword(); pw != "dav-entered" {
		t.Errorf("it has %q", pw)
	}
}

// The file comes just when this machine, started without it, is about to write it anew:
// it is looked at first.
func TestFileBackBeforeItIsWritten(t *testing.T) {
	_, b, dir := lateDevice(t)
	rewritten(t, b, dir)
	own, want := syncBytes(t, dir), secretsIn(t, dir)
	must(t, os.Remove(syncPath(dir)))
	reopenAs(t, b)
	ks := &onGet{fakeSecrets: b.s.cs.secrets.(*fakeSecrets), do: func() { putsBack(t, dir, own) }}
	b.s.cs.secrets = ks
	setLevel(t, b, "debug")
	b.s.markSyncDirty()
	stepsOf(t, b, 3)
	if !ks.done {
		t.Fatal("not in the middle of it")
	}
	if got := secretsIn(t, dir); got != want || fileLevel(t, dir) != "debug" {
		t.Errorf("the file has %+v, not %+v; level %q", got, want, fileLevel(t, dir))
	}
}

// onGet does something once, when the first secret is read.
type onGet struct {
	*fakeSecrets
	do   func()
	done bool
}

func (o *onGet) Get(key string) ([]byte, error) {
	if !o.done {
		o.done = true
		o.do()
	}
	return o.fakeSecrets.Get(key)
}

// Sync is turned off and on again, or changed to another folder and back. The passphrase
// is the file's, or, where there is none, not on: also later, when Lanflow starts without
// it. That this machine was changed while the file was gone is not forgotten.
func TestFileBackAfterSyncWasOff(t *testing.T) {
	for _, way := range []string{"off", "another folder"} {
		offAndOn := func(t *testing.T, b *harness, dir string, away func()) {
			t.Helper()
			if way == "off" {
				must(t, b.s.SetConfigSync(model.SyncOff, "", ""))
			} else {
				must(t, b.s.SetConfigSync(model.SyncFolder, t.TempDir(), ""))
			}
			stepsOf(t, b, 1)
			away()
			must(t, b.s.SetConfigSync(model.SyncFolder, dir, ""))
			stepsOf(t, b, 2)
		}
		t.Run(way+", changed before", func(t *testing.T) {
			a, b, dir := bothDevices(t)
			withoutFile(t, dir, "folder", func() {
				stepsOf(t, b, 2)
				changesTo(t, b, dir, "debug")
				offAndOn(t, b, dir, func() {})
				if d := readSync(t, dir); d.Encryption == nil || d.Encryption.MAC == "" {
					t.Error("the passphrase is off")
				}
			})
			for _, level := range []string{"warning", "error", "silent", "warning"} {
				changesTo(t, a, dir, level)
			}
			stepsOf(t, b, 3)
			if !b.s.askedAbout(syncPath(dir)) || b.s.Settings().LogLevel != "debug" || fileLevel(t, dir) != "warning" {
				t.Errorf("level %q, file %q: %+v", b.s.Settings().LogLevel, fileLevel(t, dir), b.s.ConfigSyncStatus().Pending)
			}
		})
		t.Run(way+", the passphrase is lost", func(t *testing.T) {
			_, b, dir := bothDevices(t)
			rewritten(t, b, dir)
			must(t, b.s.ForgetSyncPassphrase())
			stepsOf(t, b, 1)
			offAndOn(t, b, dir, func() { must(t, os.Remove(syncPath(dir))) })
			for range 2 {
				if st := b.s.ConfigSyncStatus(); readSync(t, dir).Encryption != nil || st.Encrypted {
					t.Fatalf("the old passphrase is on: %+v", st)
				}
				must(t, os.Remove(syncPath(dir)))
				reopenAs(t, b)
				stepsOf(t, b, 2)
			}
			must(t, b.s.SetSyncPassphrase("a new passphrase"))
			must(t, os.Remove(syncPath(dir)))
			reopenAs(t, b)
			stepsOf(t, b, 2)
			if _, err := readSync(t, dir).Encryption.Unlock("a new passphrase"); err != nil || b.s.ConfigSyncStatus().Locked {
				t.Errorf("%v: %+v", err, b.s.ConfigSyncStatus())
			}
		})
	}
}

// Lanflow was killed while it loaded what the other device had changed, after the file
// was gone, and that is changed back there: it is not only written once more.
func TestFileBackAndChangedBackThereWhileLoading(t *testing.T) {
	a, b, dir := bothDevices(t)
	was, state := b.s.Settings().LogLevel, []byte(nil)
	must(t, b.s.StartCore())
	withoutFile(t, dir, "folder", func() { stepsOf(t, b, 2) })
	b.ctrl.hook(func(f *fakeCtrl) {
		f.reloadFn = func(string) error {
			state, _ = os.ReadFile(b.s.syncStatePath())
			return nil
		}
	})
	changesTo(t, a, dir, "debug")
	stepsOf(t, b, 2)
	if state == nil || b.s.Settings().LogLevel != "debug" {
		t.Fatal("not loaded")
	}
	changesTo(t, a, dir, was)
	file := syncBytes(t, dir)
	b.s.Shutdown()
	must(t, os.WriteFile(b.s.syncStatePath(), state, 0o600))
	reopenAs(t, b)
	if _, gone := goneState(b, dir); !gone {
		t.Fatal("not recorded")
	}
	stepsOf(t, b, 3)
	if syncBytes(t, dir) != file || b.s.ConfigSyncStatus().Pending == nil {
		t.Errorf("level %q, file %q: %+v", b.s.Settings().LogLevel, fileLevel(t, dir), b.s.ConfigSyncStatus().Pending)
	}
}

// A WebDAV password was entered in the second before the other device's version comes:
// the user is asked. Of anything else changed in that second the file wins, as ever.
func TestPasswordEnteredJustBefore(t *testing.T) {
	for _, there := range []string{"once more", "changed"} {
		for _, here := range []string{"password", "password, setting", "setting"} {
			t.Run(fmt.Sprintf("%s, %s", there, here), func(t *testing.T) {
				a, b, dir := bothDevices(t)
				stepsOf(t, a, 2)
				if there == "once more" {
					withoutFile(t, dir, "folder", func() { stepsOf(t, b, 2) })
				}
				if here != "setting" {
					enters(t, a, "dav-entered")
				}
				if here != "password" {
					setLevel(t, a, "error")
				}
				if there == "once more" {
					before := syncBytes(t, dir)
					stepsOf(t, b, 1)
					if syncBytes(t, dir) == before {
						t.Fatal("not written once more")
					}
				} else {
					changesTo(t, b, dir, "warning")
				}
				stepsOf(t, a, 3)
				pw, _ := a.s.loadPassword()
				level, asked := a.s.Settings().LogLevel, a.s.askedAbout(syncPath(dir))
				switch {
				case here == "setting":
					if want := map[string]string{"once more": "error", "changed": "warning"}[there]; asked || level != want {
						t.Errorf("asked %v, level %q, want %q", asked, level, want)
					}
				case !asked || pw != "dav-entered" || here != "password" && level != "error" || filePassword(t, b, dir) != sealDAV:
					t.Errorf("asked %v, password %q, level %q; the file has %q", asked, pw, level, filePassword(t, b, dir))
				}
			})
		}
	}
}

// Started without the drive, a device without the key does not set a passphrase of its
// own: the file has one.
func TestPassphraseWhileNotMounted(t *testing.T) {
	_, b, dir := lateDevice(t)
	rewritten(t, b, dir)
	want := secretsIn(t, dir)
	mount := unmounted(t, dir, "denied")
	reopenAs(t, b)
	stepsOf(t, b, 2)
	for _, pass := range []string{"mine-now-pass", ""} {
		if err := b.s.SetSyncPassphrase(pass); !errors.Is(err, ErrSyncLocked) {
			t.Errorf("%q: %v", pass, err)
		}
		if b.s.sealOn() {
			t.Error("prepared without a file")
		}
	}
	mount()
	writeNow(b)
	stepsOf(t, b, 3)
	if got := secretsIn(t, dir); got != want || b.s.ConfigSyncStatus().Pending != nil {
		t.Errorf("the file has %+v, not %+v: %+v", got, want, b.s.ConfigSyncStatus())
	}
}

// The same where the file was never gone before: nothing but that it had a passphrase is
// known of it. That goes for the device that has the key, too: what it waits for is in
// the file.
func TestPassphraseBeforeTheFileIsRead(t *testing.T) {
	for _, how := range unmountedHow {
		for _, key := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, key %v", how, key), func(t *testing.T) {
				_, b, dir := lateDevice(t)
				if key {
					must(t, b.s.UnlockSync(sealPass))
					stepsOf(t, b, 2)
				}
				want := secretsIn(t, dir)
				mount := unmounted(t, dir, how)
				reopenAs(t, b)
				stepsOf(t, b, 2)
				for _, pass := range []string{"mine-now-pass", ""} {
					if err := b.s.SetSyncPassphrase(pass); !errors.Is(err, ErrSyncFileNotRead) {
						t.Errorf("%q: %v", pass, err)
					}
				}
				mount()
				writeNow(b)
				stepsOf(t, b, 3)
				st := b.s.ConfigSyncStatus()
				if got := secretsIn(t, dir); got != want || st.Pending != nil || !st.Encrypted || st.Locked == key {
					t.Errorf("the file has %+v, not %+v: %+v", got, want, st)
				}
				if err := b.s.SetSyncPassphrase("mine-now-pass"); errors.Is(err, ErrSyncLocked) == key || key && err != nil {
					t.Errorf("then: %v", err) // as ever
				}
			})
		}
	}
}

// The WebDAV password is entered just when the file, which is not there, is about to be
// written: the one that comes back may have another.
func TestPasswordEnteredWhileWritingWithoutTheFile(t *testing.T) {
	_, b, dir := bothDevices(t)
	mount := unmounted(t, dir, "denied")
	defer mount()
	reopenAs(t, b)
	stepsOf(t, b, 1)
	b.s.useSeal(nil, docKey{}, true) // writeChosen, up to the write
	must(t, b.s.SetWebDAVPassword("dav-entered"))
	b.s.dropAssumed()
	if got := b.s.agreedDigest(syncPath(dir)); got != "" {
		t.Error("it is not known as a change here")
	}
}
