package app

import (
	"errors"
	"maps"
	"os"
	"testing"

	"lanflow/internal/model"
	"lanflow/internal/syncfile"
)

// Whoever can write the sync folder can take the passphrase off the file and
// leave all else as it is. This machine then goes on without one only when its
// user lets that file in. Where there never was a passphrase nobody is asked
// about the same configuration.

// unseal is someone taking the passphrase off the file; one that has none is
// only written in another way.
func unseal(t *testing.T, dir string) {
	t.Helper()
	d := readSync(t, dir)
	text := syncfile.Encode(stripPassword(refsOnly(d)))
	if d.Encryption == nil {
		text = append(text, "# another way\n"...)
	}
	must(t, os.WriteFile(syncPath(dir), text, 0o600))
}

// forgetSealed has the state of h as a version before syncPersist.Sealed left it.
func forgetSealed(h *harness) {
	h.s.changeSyncState(func() bool {
		clear(h.s.cs.sealed)
		clear(h.s.cs.seqs)
		return true
	})
}

func TestPassphraseTakenOffTheFile(t *testing.T) {
	again := func(b *harness, dir string) error { return b.s.SetConfigSync(model.SyncFolder, dir, "") }
	restart := func(t *testing.T, b *harness, dir string) {
		b.s.Shutdown()
		unseal(t, dir)
		reopenAs(t, b)
		stepsOf(t, b, 2)
	}
	for _, c := range []struct {
		name string
		// do is what happens to b, which has what the file has
		do func(t *testing.T, b *harness, dir string) error
		// older: it cannot be told whether there was one, so the user is asked
		older bool
	}{
		{name: "running", do: func(t *testing.T, b *harness, dir string) error {
			unseal(t, dir)
			stepsOf(t, b, 2)
			return nil
		}},
		{name: "restarted", do: func(t *testing.T, b *harness, dir string) error {
			restart(t, b, dir)
			return nil
		}},
		{name: "stopped, restarted", do: func(t *testing.T, b *harness, dir string) error { // no permission, or waiting for the keychain
			b.s.noteStopped(dir)
			restart(t, b, dir)
			return nil
		}},
		{name: "not written, restarted", do: func(t *testing.T, b *harness, dir string) error {
			was, undo := b.s.Settings().LogLevel, readOnly(t, dir)
			setLevel(t, b, "error")
			b.s.markSyncDirty()
			stepsOf(t, b, 1)
			if !b.s.stoppedAt(syncPath(dir)) {
				t.Fatal("not stopped")
			}
			undo()
			setLevel(t, b, was)
			restart(t, b, dir)
			return nil
		}},
		{name: "stopped, picked again", do: func(t *testing.T, b *harness, dir string) error {
			b.s.noteStopped(dir)
			b.s.Shutdown()
			unseal(t, dir)
			reopenAs(t, b)
			return again(b, dir)
		}},
		{name: "picked again", do: func(t *testing.T, b *harness, dir string) error {
			unseal(t, dir)
			return again(b, dir)
		}},
		{name: "picked again while it waits", do: func(t *testing.T, b *harness, dir string) error {
			unseal(t, dir)
			stepsOf(t, b, 2)
			return again(b, dir)
		}},
		{name: "restarted, picked again", do: func(t *testing.T, b *harness, dir string) error {
			b.s.Shutdown()
			unseal(t, dir)
			reopenAs(t, b)
			return again(b, dir)
		}},
		{name: "off and on", do: func(t *testing.T, b *harness, dir string) error {
			must(t, b.s.SetConfigSync(model.SyncOff, "", ""))
			unseal(t, dir)
			return again(b, dir)
		}},
		{name: "by hand, then automatic", do: func(t *testing.T, b *harness, dir string) error {
			must(t, b.s.SetConfigSyncAuto(false))
			restart(t, b, dir)
			must(t, b.s.SetConfigSyncAuto(true))
			stepsOf(t, b, 2)
			return nil
		}},
		{name: "while the user is asked", do: func(t *testing.T, b *harness, dir string) error {
			b.s.noteAsking(syncPath(dir), true)
			restart(t, b, dir)
			return nil
		}},
		{name: "older state", older: true, do: func(t *testing.T, b *harness, dir string) error {
			forgetSealed(b)
			restart(t, b, dir)
			return nil
		}},
		{name: "older state, stopped", older: true, do: func(t *testing.T, b *harness, dir string) error {
			forgetSealed(b)
			b.s.noteStopped(dir)
			restart(t, b, dir)
			return nil
		}},
		{name: "older state, seen once", do: func(t *testing.T, b *harness, dir string) error {
			forgetSealed(b)
			reopenAs(t, b)
			stepsOf(t, b, 1)
			restart(t, b, dir)
			return nil
		}},
	} {
		for _, kind := range []string{"unlocked", "locked", "never had one"} {
			t.Run(c.name+"/"+kind, func(t *testing.T) {
				t.Parallel()
				var b *harness
				var dir string
				switch kind {
				case "unlocked":
					_, b, dir = bothDevices(t)
				case "locked":
					_, _, dir = sealedDevice(t)
					b, _ = secondDevice(t, dir)
				default:
					a, _, folder := syncHarness(t)
					must(t, a.s.SetConfigSync(model.SyncFolder, folder, ""))
					b, _ = secondDevice(t, folder)
					dir = folder
				}
				stepsOf(t, b, 2)
				err := c.do(t, b, dir)
				st := b.s.ConfigSyncStatus()
				asked := st.Pending != nil || errors.Is(err, ErrConfigSyncChoice)
				if want := kind != "never had one" || c.older; asked != want {
					t.Errorf("asked %v: %v, %+v", asked, err, st)
				}
				if kind != "never had one" && b.s.syncActive() && b.s.sealPrimed() && !b.s.sealOn() {
					t.Error("it takes the file for one that has none")
				}
				setLevel(t, b, "debug")
				b.s.markSyncDirty()
				stepsOf(t, b, 3)
				if got := fileLevel(t, dir) == "debug"; got == asked {
					t.Errorf("asked %v, written %v", asked, got)
				}
			})
		}
	}
}

// Every start waits for the keychain, and the file is another meanwhile.
func TestPassphraseTakenOffWhileKeychainWaits(t *testing.T) {
	for _, restart := range []bool{false, true} {
		l, _, folder, _ := waitingDevice(t, false)
		asks := l.allowing()
		asks.free[syncKeySecret] = true
		s, _ := l.openWithSecrets(asks)
		s.cs.debounce = 1
		s.markSyncDirty()
		s.syncStep()
		if !s.ConfigSyncStatus().Paused || !s.stoppedAt(syncPath(folder)) {
			t.Fatalf("it does not wait: %+v", s.ConfigSyncStatus())
		}
		unseal(t, folder)
		if restart {
			s.Shutdown()
			s, _ = l.openWithSecrets(l.ks)
			s.cs.debounce = 1
		} else {
			must(t, allowKeychain(s))
		}
		s.markSyncDirty()
		for range 3 {
			stepNow(s)
		}
		if st := s.ConfigSyncStatus(); st.Pending == nil || st.Pending.Reason != model.SyncUnverifiedUnsigned {
			t.Errorf("restarted %v: %+v", restart, st)
		}
	}
}

// What was known before the file got a passphrase is not known after: put back,
// it is a file that has lost it. This device never had the passphrase.
func TestFileFromBeforeThePassphrase(t *testing.T) {
	a, _, dir := syncHarness(t)
	must(t, a.s.SetConfigSync(model.SyncFolder, dir, ""))
	b, _ := secondDevice(t, dir)
	stepsOf(t, b, 2)
	before := syncBytes(t, dir)
	must(t, a.s.SetSyncPassphrase(sealPass))
	stepsOf(t, b, 2)
	must(t, os.WriteFile(syncPath(dir), []byte(before), 0o600))
	stepsOf(t, b, 2)
	if st := b.s.ConfigSyncStatus(); st.Pending == nil || st.Pending.Reason != model.SyncUnverifiedUnsigned {
		t.Errorf("%+v", st)
	}
}

// The user decides about such a file: let in, there is none from then on, and
// what they turned off themselves is not asked about.
func TestPassphraseTakenOffIsLetIn(t *testing.T) {
	for name, do := range map[string]func(b *harness, dir string) error{
		"confirmed": func(b *harness, _ string) error { return loadsWhatWaits(b) },
		"sync now":  func(b *harness, _ string) error { return second(b.s.SyncConfigNow(model.SyncDirBoth)) },
		"sync now, restarted": func(b *harness, _ string) error {
			reopenAs(t, b)
			return second(b.s.SyncConfigNow(model.SyncDirBoth))
		},
		"download": func(b *harness, _ string) error { return second(b.s.SyncConfigNow(model.SyncDirPull)) },
		"used": func(b *harness, dir string) error {
			return b.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseFile)
		},
		"turned off here": func(b *harness, dir string) error {
			return errors.Join(second(b.s.SyncConfigNow(model.SyncDirPush)), b.s.SetSyncPassphrase(""))
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, b, dir := bothDevices(t)
			unseal(t, dir)
			stepsOf(t, b, 2)
			must(t, do(b, dir))
			if st := b.s.ConfigSyncStatus(); st.Pending != nil || st.Encrypted {
				t.Fatalf("%+v", st)
			}
			unseal(t, dir) // another file with the same in it
			reopenAs(t, b)
			stepsOf(t, b, 2)
			if st := b.s.ConfigSyncStatus(); st.Pending != nil || st.State != model.SyncStateOK {
				t.Errorf("asked again: %+v", st)
			}
		})
	}
}

// This side chosen over such a file, or over one that got its passphrase while
// this machine wrote without, is no decision against the passphrase.
func TestOwnSideKeepsThePassphrase(t *testing.T) {
	own := map[string]func(b *harness, dir string) error{
		"upload": func(b *harness, _ string) error { return second(b.s.SyncConfigNow(model.SyncDirPush)) },
		"picked again": func(b *harness, dir string) error {
			return b.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseLocal)
		},
	}
	for name, do := range own {
		t.Run("taken off/"+name, func(t *testing.T) {
			_, b, dir := bothDevices(t)
			unseal(t, dir)
			stepsOf(t, b, 2)
			setLevel(t, b, "debug")
			must(t, do(b, dir))
			if d := readSync(t, dir); d.Encryption == nil || d.Settings.LogLevel != "debug" {
				t.Errorf("encryption %v, level %q", d.Encryption, d.Settings.LogLevel)
			}
		})
		t.Run("set elsewhere/"+name, func(t *testing.T) {
			a, _, dir := syncHarness(t)
			must(t, a.s.SetConfigSync(model.SyncFolder, dir, ""))
			b, _ := secondDevice(t, dir)
			stepsOf(t, b, 2)
			must(t, a.s.SetSyncPassphrase(sealPass))
			setLevel(t, b, "debug")
			must(t, do(b, dir))
			if d := readSync(t, dir); d.Encryption == nil || d.Settings.LogLevel != "debug" {
				t.Errorf("encryption %v, level %q", d.Encryption, d.Settings.LogLevel)
			}
		})
	}
}

// The mark is on the disk with the first look at a sealed file.
func TestSealedIsKept(t *testing.T) {
	_, b, dir := bothDevices(t)
	was := maps.Clone(b.s.cs.sealed)
	if !was[syncPathKey(syncPath(dir))] {
		t.Fatalf("sealed = %v", was)
	}
	reopenAs(t, b)
	b.s.knownHash("") // reads the state
	if got := b.s.cs.sealed; !maps.Equal(got, was) {
		t.Errorf("sealed = %v, was %v", got, was)
	}
}
