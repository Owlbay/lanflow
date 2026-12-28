package app

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/syncfile"
)

// The passphrase, and a sync file that is not the one this machine has it from.

// plainDevices are bothDevices without a passphrase.
func plainDevices(t *testing.T) (a, b *harness, dir string) {
	t.Helper()
	a, _, dir = syncHarness(t)
	must(t, a.s.SetConfigSync(model.SyncFolder, dir, ""))
	b, _ = secondDevice(t, dir)
	stepsOf(t, a, 2)
	stepsOf(t, b, 2)
	return a, b, dir
}

func devices(t *testing.T, sealed bool) (a, b *harness, dir string) {
	t.Helper()
	if sealed {
		return bothDevices(t)
	}
	return plainDevices(t)
}

// changesTo is a change by the user of h that gets into the file.
func changesTo(t *testing.T, h *harness, dir, level string) {
	t.Helper()
	setLevel(t, h, level)
	h.s.markSyncDirty()
	stepsOf(t, h, 2)
	if got := fileLevel(t, dir); got != level {
		t.Fatalf("the file has %q, not %q: %+v", got, level, h.s.ConfigSyncStatus())
	}
}

// The passphrase was set, turned off or changed. The file from before, put back, is
// one under another passphrase, also where it was not there in between.
func TestFileFromBeforeAnotherPassphrase(t *testing.T) {
	for _, c := range []struct {
		name   string
		sealed bool // at first
		do     func(b *harness) error
		reason string
	}{
		{"set", false, func(b *harness) error { return b.s.SetSyncPassphrase(sealPass) }, model.SyncUnverifiedUnsigned},
		{"turned off", true, func(b *harness) error { return b.s.SetSyncPassphrase("") }, model.SyncUnverifiedLocked},
		{"changed", true, func(b *harness) error { return b.s.SetSyncPassphrase("another passphrase") }, model.SyncUnverifiedLocked},
		{"turned off, set", true, func(b *harness) error {
			return errors.Join(b.s.SetSyncPassphrase(""), b.s.SetSyncPassphrase(sealPass))
		}, model.SyncUnverifiedLocked},
	} {
		for _, how := range []string{"never gone", "written anew", "not written yet"} {
			for _, restart := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s, %s, restarted %v", c.name, how, restart), func(t *testing.T) {
					t.Parallel()
					_, b, dir := devices(t, c.sealed)
					before := syncBytes(t, dir)
					if how != "never gone" {
						must(t, os.Remove(syncPath(dir)))
					}
					if how == "written anew" {
						stepsOf(t, b, 2)
					}
					must(t, c.do(b))
					stepsOf(t, b, 2)
					on := b.s.ConfigSyncStatus().Encrypted
					must(t, os.WriteFile(syncPath(dir), []byte(before), 0o600))
					if restart {
						reopenAs(t, b)
					}
					stepsOf(t, b, 3)
					st := b.s.ConfigSyncStatus()
					if st.Pending == nil || st.Pending.Reason != c.reason && !b.s.askedAbout(syncPath(dir)) {
						t.Errorf("encrypted %v, was %v: %+v, pending %+v", st.Encrypted, on, st, st.Pending)
					}
					if syncBytes(t, dir) != before {
						t.Error("written over")
					}
				})
			}
		}
	}
}

// Started while the file was not there, and nothing could be written: the file that
// is back is this machine's own and keeps its passphrase.
func TestStartedWithoutTheFile(t *testing.T) {
	_, b, dir := bothDevices(t)
	withoutFile(t, dir, "folder", func() {
		undo := readOnly(t, dir)
		reopenAs(t, b)
		stepsOf(t, b, 2)
		undo()
	})
	setLevel(t, b, "debug")
	b.s.markSyncDirty()
	writeNow(b)
	stepsOf(t, b, 3)
	if fileLevel(t, dir) != "debug" {
		t.Errorf("not written: %+v", b.s.ConfigSyncStatus())
	}
	opensWith(t, dir, sealPass)
}

// While this device tries to get what the passphrase opens, the passphrase is
// changed on another. It says so, and cannot change it itself: only the file has
// the rest.
func TestPassphraseElsewhereWhileFilling(t *testing.T) {
	for _, manual := range []bool{true, false} {
		for _, seen := range []bool{true, false} {
			for _, to := range []string{"mine-now-pass", ""} {
				t.Run(fmt.Sprintf("by hand %v, seen %v, to %q", manual, seen, to), func(t *testing.T) {
					a, b, dir := lateDevice(t)
					must(t, b.s.StartCore())
					must(t, b.s.SetConfigSyncAuto(!manual))
					refuses(b, true)
					if b.s.UnlockSync(sealPass) == nil {
						t.Fatal("loaded")
					}
					must(t, a.s.SetSyncPassphrase("elsewhere-pass"))
					says := func() {
						t.Helper()
						if st := b.s.ConfigSyncStatus(); !st.Locked || !st.PassphraseChanged {
							t.Errorf("status = %+v", st)
						}
					}
					if seen {
						b.s.retrySecrets()
						stepsOf(t, b, 2)
						says()
					}
					if err := b.s.SetSyncPassphrase(to); !errors.Is(err, ErrSyncLocked) && !errors.Is(err, ErrSyncHeld) {
						t.Errorf("changed: %v", err)
					}
					says()
					must(t, second(b.s.SyncConfigNow(model.SyncDirPush)))
					d := readSync(t, dir)
					for _, sub := range d.Subscriptions {
						if sub.ID == "cafe0001" && !syncfile.IsSealed(sub.URL) {
							t.Errorf("the link is %q", sub.URL)
						}
					}
					if pw := d.ManualNodes[0].Password; !syncfile.IsSealed(pw) {
						t.Errorf("the password of the node is %q", pw)
					}
					refuses(b, false)
					must(t, b.s.UnlockSync("elsewhere-pass"))
					hasSecrets(t, b)
				})
			}
		}
	}
}

// opensWith fails unless pass opens all that the sync file has sealed, the link of
// cafe0001 among it.
func opensWith(t *testing.T, dir, pass string) {
	t.Helper()
	d := readSync(t, dir)
	if d.Encryption == nil {
		t.Error("the file has no passphrase")
		return
	}
	key, err := d.Encryption.Unlock(pass)
	if err != nil {
		t.Errorf("the file: %v", err)
		return
	}
	values := syncfile.SealedValues(d)
	for path, v := range values {
		if _, err := syncfile.Open(key, path, v); err != nil {
			t.Errorf("%s: %v", path, err)
		}
	}
	if link, err := syncfile.Open(key, syncfile.SubscriptionPath("cafe0001"), values[syncfile.SubscriptionPath("cafe0001")]); err != nil || link != sealLink {
		t.Errorf("the link is %q: %v", link, err)
	}
}

// Another version is seen and not loaded, and this machine's own file is back: it is
// written with what that has, not with what the other had.
func TestOwnFileAfterAnother(t *testing.T) {
	for _, manual := range []bool{true, false} {
		for _, works := range []bool{true, false} { // loading, by the time the other version comes
			for _, changed := range []bool{true, false} {
				t.Run(fmt.Sprintf("by hand %v, works %v, changed %v", manual, works, changed), func(t *testing.T) {
					t.Parallel()
					a, b, dir := lateDevice(t)
					must(t, b.s.StartCore())
					must(t, b.s.SetConfigSyncAuto(!manual))
					refuses(b, true)
					if b.s.UnlockSync(sealPass) == nil {
						t.Fatal("loaded")
					}
					own := syncBytes(t, dir)
					must(t, a.s.SetSyncPassphrase("elsewhere-pass"))
					refuses(b, !works)
					b.s.retrySecrets()
					stepsOf(t, b, 3)
					if st := b.s.ConfigSyncStatus(); !st.PassphraseChanged {
						t.Fatalf("not seen: %+v", st)
					}
					must(t, os.WriteFile(syncPath(dir), []byte(own), 0o600))
					refuses(b, false)
					if changed {
						setLevel(t, b, "debug")
						b.s.markSyncDirty()
					}
					stepsOf(t, b, 4)
					if manual {
						_ = second(b.s.SyncConfigNow(model.SyncDirBoth))
					}
					opensWith(t, dir, sealPass)
					if st := b.s.ConfigSyncStatus(); st.Locked || st.PassphraseChanged {
						t.Errorf("%+v", st)
					}
					must(t, b.s.UnlockSync(sealPass))
					hasSecrets(t, b)
					must(t, second(b.s.SyncConfigNow(model.SyncDirPush)))
					opensWith(t, dir, sealPass)
				})
			}
		}
	}
}

// The background has not seen that there was another: the file has the time it had.
func TestOwnFileWithItsTimeAfterAnother(t *testing.T) {
	a, b, dir := lateDevice(t)
	must(t, b.s.StartCore())
	refuses(b, true)
	if b.s.UnlockSync(sealPass) == nil {
		t.Fatal("loaded")
	}
	own, then := syncBytes(t, dir), time.Now().Add(-time.Hour)
	must(t, os.Chtimes(syncPath(dir), then, then))
	b.s.retrySecrets()
	stepsOf(t, b, 2)
	must(t, a.s.SetSyncPassphrase("elsewhere-pass"))
	if err := b.s.SetSyncPassphrase("mine-now-pass"); !errors.Is(err, ErrSyncLocked) {
		t.Fatalf("%v", err)
	}
	must(t, os.WriteFile(syncPath(dir), []byte(own), 0o600))
	must(t, os.Chtimes(syncPath(dir), then, then))
	refuses(b, false)
	setLevel(t, b, "debug")
	b.s.markSyncDirty()
	stepsOf(t, b, 3)
	if fileLevel(t, dir) != "debug" {
		t.Error("not written")
	}
	opensWith(t, dir, sealPass)
}

// The same where the other version has the passphrase and lacks a link, which this
// machine has only in its own file.
func TestOwnFileAfterOneWithoutTheLink(t *testing.T) {
	a, b, dir := lateDevice(t)
	must(t, b.s.StartCore())
	must(t, b.s.SetConfigSyncAuto(false))
	refuses(b, true)
	if b.s.UnlockSync(sealPass) == nil {
		t.Fatal("loaded")
	}
	own := syncBytes(t, dir)
	must(t, a.store.Delete("cafe0001"))
	a.s.refreshStore(TopicSubs)
	changesTo(t, a, dir, "warning")
	refuses(b, false)
	b.s.retrySecrets()
	stepsOf(t, b, 3)
	if b.s.filling(syncPath(dir)) {
		t.Fatal("still filling")
	}
	must(t, os.WriteFile(syncPath(dir), []byte(own), 0o600))
	stepsOf(t, b, 2)
	setLevel(t, b, "debug")
	must(t, second(b.s.SyncConfigNow(model.SyncDirPush)))
	if fileLevel(t, dir) != "debug" {
		t.Error("not written")
	}
	opensWith(t, dir, sealPass)
}

// Another version is seen under a passphrase that this machine does not have, and a
// third comes under the first one: written over by the user's choice, it keeps its
// passphrase and all that this opens.
func TestThirdVersionAfterAnother(t *testing.T) {
	for _, manual := range []bool{true, false} {
		for _, changed := range []bool{true, false} {
			t.Run(fmt.Sprintf("by hand %v, changed %v", manual, changed), func(t *testing.T) {
				t.Parallel()
				a, b, dir := lateDevice(t)
				c := otherDevice(t, a, dir)
				stepsOf(t, b, 2)
				must(t, b.s.StartCore())
				must(t, b.s.SetConfigSyncAuto(!manual))
				refuses(b, true)
				if b.s.UnlockSync(sealPass) == nil {
					t.Fatal("loaded")
				}
				must(t, a.s.SetSyncPassphrase("elsewhere-pass"))
				b.s.retrySecrets()
				stepsOf(t, b, 3)
				if st := b.s.ConfigSyncStatus(); !st.PassphraseChanged {
					t.Fatalf("not seen: %+v", st)
				}
				refuses(b, false)
				stepsOf(t, c, 2)
				addSub(t, c, "cafe0055", "https://new.example/x")
				must(t, second(c.s.SyncConfigNow(model.SyncDirPush)))
				opensWith(t, dir, sealPass)
				if changed {
					setLevel(t, b, "debug")
					b.s.markSyncDirty()
				}
				stepsOf(t, b, 3)
				must(t, second(b.s.SyncConfigNow(model.SyncDirPush)))
				if fileLevel(t, dir) != b.s.Settings().LogLevel {
					t.Error("not written")
				}
				opensWith(t, dir, sealPass)
				if d := readSync(t, dir); d.Encryption.MAC == "" {
					t.Error("not signed")
				}
				if st := b.s.ConfigSyncStatus(); st.Locked || st.PassphraseChanged {
					t.Errorf("%+v", st)
				}
			})
		}
	}
}

// Another version ends the filling, and this machine's own file is back: that still
// has what is missing here, so it comes before the passphrase is changed or turned
// off, or that is refused.
func TestPassphraseChangedWhereTheFileHasMore(t *testing.T) {
	for _, manual := range []bool{true, false} {
		for _, other := range []string{"another passphrase", "without the link"} {
			for _, looked := range []bool{false, true} { // "sync now", before
				for _, to := range []string{"mine-now-pass", ""} {
					t.Run(fmt.Sprintf("by hand %v, %s, looked %v, to %q", manual, other, looked, to), func(t *testing.T) {
						if !manual && other == "without the link" {
							t.Skip("then that is loaded, and the older one is asked about")
						}
						t.Parallel()
						a, b, dir := lateDevice(t)
						must(t, b.s.StartCore())
						must(t, b.s.SetConfigSyncAuto(!manual))
						refuses(b, true)
						if b.s.UnlockSync(sealPass) == nil {
							t.Fatal("loaded")
						}
						own := syncBytes(t, dir)
						if other == "without the link" {
							must(t, a.store.Delete("cafe0001"))
							a.s.refreshStore(TopicSubs)
							changesTo(t, a, dir, "warning")
							refuses(b, false)
						} else {
							must(t, a.s.SetSyncPassphrase("elsewhere-pass"))
						}
						b.s.retrySecrets()
						stepsOf(t, b, 3)
						if b.s.filling(syncPath(dir)) {
							t.Fatal("still filling")
						}
						must(t, os.WriteFile(syncPath(dir), []byte(own), 0o600))
						refuses(b, false)
						stepsOf(t, b, 3)
						if looked {
							must(t, second(b.s.SyncConfigNow(model.SyncDirBoth)))
						}
						if subURL(b, "cafe0001") != "" {
							t.Fatal("it has the link")
						}
						file := syncBytes(t, dir)
						refuses(b, true)
						if err := b.s.SetSyncPassphrase(to); !errors.Is(err, ErrSyncHeld) || syncBytes(t, dir) != file {
							t.Fatalf("not filled: %v", err)
						}
						refuses(b, false)
						must(t, b.s.SetSyncPassphrase(to))
						hasSecrets(t, b)
						if to != "" {
							opensWith(t, dir, to)
						} else if d := readSync(t, dir); d.Encryption != nil {
							t.Error("not turned off")
						}
					})
				}
			}
		}
	}
}

// This device has no key yet, and another one takes away a link or a node. Written
// over by the user's choice, the file keeps what is sealed of it: this device gets
// it with the passphrase.
func TestLockedKeepsWhatAnotherTookAway(t *testing.T) {
	for _, manual := range []bool{true, false} {
		for _, what := range []string{"link", "node"} {
			t.Run(fmt.Sprintf("by hand %v, %s", manual, what), func(t *testing.T) {
				t.Parallel()
				a, b, dir := lateDevice(t)
				must(t, b.s.SetConfigSyncAuto(!manual))
				stepsOf(t, b, 2)
				if what == "link" {
					must(t, a.store.Delete("cafe0001"))
					a.s.refreshStore(TopicSubs)
				} else {
					must(t, a.s.DeleteManualNode(a.s.ManualNodes()[0].ID))
				}
				changesTo(t, a, dir, "warning")
				stepsOf(t, b, 3)
				must(t, second(b.s.SyncConfigNow(model.SyncDirPush)))
				opensWith(t, dir, sealPass)
				must(t, b.s.UnlockSync(sealPass))
				stepsOf(t, b, 2)
				hasSecrets(t, b)
			})
		}
	}
}

// An older version has stored the key and not what it opens, and did not record what
// is missing: changed at once after the update, the passphrase does not take away
// the password of a node that only the file has.
func TestPassphraseChangedAfterAnUpdate(t *testing.T) {
	for _, manual := range []bool{true, false} {
		for _, typ := range []string{model.ProxyTypeSOCKS5, model.ProxyTypeTrojan} { // it may be without one, or not
			t.Run(fmt.Sprintf("by hand %v, %s", manual, typ), func(t *testing.T) {
				t.Parallel()
				a, _, dir := sealedDevice(t)
				addNode(t, a, "n0", typ)
				pw := passwordOf(a, "n0")
				b, _ := secondDevice(t, dir)
				step(b)
				must(t, b.s.StartCore())
				must(t, b.s.SetConfigSyncAuto(!manual))
				must(t, second(b.store.Put(model.Subscription{ID: "cafe0001", Name: "加密的订阅", Source: urlSubscriptionK, URL: sealLink})))
				enc := readSync(t, dir).Encryption
				key, err := enc.Unlock(sealPass)
				must(t, err)
				must(t, b.s.saveStoredKey(enc.Salt, key))
				must(t, b.s.changeSyncState(func() bool {
					clear(b.s.cs.missing)
					clear(b.s.cs.filling)
					b.s.cs.missingAll = false
					return true
				}))
				reopenAs(t, b)
				if passwordOf(b, "n0") != "" {
					t.Fatal("it has the password")
				}
				if err := b.s.SetSyncPassphrase("mine-now-pass"); err != nil && !errors.Is(err, ErrSyncHeld) {
					t.Fatal(err)
				}
				if got := passwordOf(b, "n0"); got != pw && !syncfile.IsSealed(readSync(t, dir).ManualNodes[0].Password) {
					t.Errorf("here %q, and not in the file", got)
				}
			})
		}
	}
}

// Older versions could store a machine's own ciphertext as the link. That is none
// here, so there is nothing to wait for.
func TestPassphraseChangedWithAUselessLink(t *testing.T) {
	for _, to := range []string{"mine-now-pass", ""} {
		a, _, dir := sealedDevice(t)
		b := otherDevice(t, a, dir)
		must(t, b.s.SetConfigSyncAuto(false))
		must(t, b.store.Delete("cafe0001"))
		b.s.refreshStore(TopicSubs)
		doc, junk := readSync(t, dir), "enc:v1:local:AAAA"
		if !profile.IsSealed(junk) {
			t.Fatal("not such a text")
		}
		key, err := doc.Encryption.Unlock(sealPass)
		must(t, err)
		for i := range doc.Subscriptions {
			if e := &doc.Subscriptions[i]; e.ID == "cafe0001" {
				e.URL, err = syncfile.Seal(key, syncfile.SubscriptionPath(e.ID), junk)
				must(t, err)
			}
		}
		must(t, syncfile.StampDoc(&doc, key, doc.Encryption.Seq+1))
		must(t, writeFileAtomic(syncPath(dir), syncfile.Encode(doc), 0o600))
		must(t, second(b.s.SyncConfigNow(model.SyncDirPull)))
		if subURL(b, "cafe0001") != "" {
			t.Fatal("it has a link")
		}
		must(t, b.s.SetSyncPassphrase(to))
	}
}

// What the user has taken away here, and the file still has, is not missing.
func TestPassphraseChangedWhereTheUserTookAway(t *testing.T) {
	for _, to := range []string{"mine-now-pass", ""} {
		a, _, dir := sealedDevice(t)
		addNode(t, a, "n0", model.ProxyTypeSOCKS5)
		b := otherDevice(t, a, dir)
		must(t, b.s.StartCore())
		must(t, b.s.SetConfigSyncAuto(false))
		n := b.s.ManualNodes()[0]
		if n.Password == "" {
			t.Fatal("no password")
		}
		n.Password = ""
		must(t, second(b.s.SaveManualNode(n)))
		must(t, b.s.SetWebDAVPassword(""))
		must(t, b.store.Delete("cafe0001"))
		b.s.refreshStore(TopicSubs)
		refuses(b, true) // nothing is to be loaded
		must(t, b.s.SetSyncPassphrase(to))
		if d := readSync(t, dir); (d.Encryption != nil) != (to != "") || d.ManualNodes[0].Password != "" {
			t.Errorf("to %q: encryption %v, password %q", to, d.Encryption, d.ManualNodes[0].Password)
		}
	}
}

// A passphrase set here goes into the file, also when that takes more than one try:
// the file is this machine's own, and under the one before.
func TestNewPassphraseNotWrittenAtOnce(t *testing.T) {
	for _, sealed := range []bool{true, false} {
		_, b, dir := devices(t, sealed)
		undo := readOnly(t, dir)
		if b.s.SetSyncPassphrase("another passphrase") == nil {
			t.Fatal("written")
		}
		stepsOf(t, b, 2)
		undo()
		writeNow(b)
		stepsOf(t, b, 2)
		if d := readSync(t, dir); d.Encryption == nil {
			t.Errorf("sealed %v: no passphrase", sealed)
		} else if _, err := d.Encryption.Unlock("another passphrase"); err != nil {
			t.Errorf("sealed %v: %v", sealed, err)
		}
	}
}

// What was not written waits for the file, too: once that has everything the
// passphrase may be changed, at the first try.
func TestPassphraseChangedAfterItIsWritten(t *testing.T) {
	for _, to := range []string{"mine-now-pass", ""} {
		_, b, dir := lateDevice(t)
		must(t, b.s.StartCore())
		undo := readOnly(t, dir)
		setLevel(t, b, "warning")
		b.s.markSyncDirty()
		stepsOf(t, b, 2)
		refuses(b, true)
		if b.s.UnlockSync(sealPass) == nil || !b.s.stoppedAt(syncPath(dir)) || !b.s.filling(syncPath(dir)) {
			t.Fatal("nothing is lacking")
		}
		refuses(b, false)
		undo()
		if err := b.s.SetSyncPassphrase(to); err != nil {
			t.Errorf("to %q: %v", to, err)
		}
		if d := readSync(t, dir); d.Settings.LogLevel != "warning" || (d.Encryption != nil) != (to != "") {
			t.Errorf("to %q: level %q, encryption %v", to, d.Settings.LogLevel, d.Encryption)
		}
		hasSecrets(t, b)
	}
}

// A version that this device has not loaded is not rewritten, so the passphrase
// stays what that has.
func TestPassphraseChangedWithANewerFile(t *testing.T) {
	const to = "mine-now-pass"
	for _, manual := range []bool{true, false} {
		for _, what := range []string{"set", "changed", "turned off", "changed, filling", "changed, filling, works"} {
			t.Run(fmt.Sprintf("by hand %v, %s", manual, what), func(t *testing.T) {
				t.Parallel()
				var a, b *harness
				var dir string
				switch what {
				case "set", "changed", "turned off":
					a, b, dir = devices(t, what != "set")
					must(t, b.s.SetConfigSyncAuto(!manual))
				default:
					if !manual && what == "changed, filling, works" {
						t.Skip("then it is loaded")
					}
					a, b, dir = lateDevice(t)
					must(t, b.s.StartCore())
					must(t, b.s.SetConfigSyncAuto(!manual))
					refuses(b, true)
					if b.s.UnlockSync(sealPass) == nil {
						t.Fatal("loaded")
					}
				}
				changesTo(t, a, dir, "warning")
				refuses(b, what == "changed, filling")
				file := syncBytes(t, dir)
				pass := to
				if what == "turned off" {
					pass = ""
				}
				for range 2 { // the first may have brought what was lacking
					if err := b.s.SetSyncPassphrase(pass); !errors.Is(err, ErrSyncHeld) {
						t.Errorf("%v", err)
					}
					if k, err := b.s.keyFor(readSync(t, dir)); err != nil || (k.key == nil) != (what == "set") || syncBytes(t, dir) != file {
						t.Errorf("it has another key than the file: %v", err)
					}
				}
				refuses(b, false)
				must(t, second(b.s.SyncConfigNow(model.SyncDirBoth)))
				must(t, b.s.SetSyncPassphrase(pass))
				if d := readSync(t, dir); d.Settings.LogLevel != "warning" || (d.Encryption != nil) != (pass != "") {
					t.Errorf("level %q, encryption %v", d.Settings.LogLevel, d.Encryption)
				} else if pass != "" {
					must(t, second(d.Encryption.Unlock(pass)))
				}
			})
		}
	}
}

// arrives has something come while this machine stores a key.
type arrives struct {
	SecretStore
	do func()
}

func (a *arrives) Set(key string, value []byte) error {
	if key == syncKeySecret && a.do != nil {
		a.do()
		a.do = nil
	}
	return a.SecretStore.Set(key, value)
}

// It comes in the very moment: that is not a success either.
func TestPassphraseChangedAsAnotherFileComes(t *testing.T) {
	a, b, dir := bothDevices(t)
	b.s.cs.secrets = &arrives{b.s.cs.secrets, func() { changesTo(t, a, dir, "warning") }}
	if err := b.s.SetSyncPassphrase("mine-now-pass"); !errors.Is(err, ErrSyncHeld) {
		t.Errorf("%v", err)
	}
	must(t, second(readSync(t, dir).Encryption.Unlock(sealPass)))
}
