package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"lanflow/internal/model"
	"lanflow/internal/platform/keychain"
	"lanflow/internal/syncfile"
)

// The sync file is not there for a while, is written anew, and another one comes:
// the one before, or what the other device made of it or of the new one.

// withoutFile has b without the file while do runs: a folder in its place, no
// folder, or the file alone. What b wrote there meanwhile goes.
func withoutFile(t *testing.T, dir, what string, do func()) {
	t.Helper()
	real := dir
	if what == "file" {
		real = syncPath(dir)
	}
	must(t, os.Rename(real, dir+"-real"))
	if what == "folder" {
		must(t, os.Mkdir(dir, 0o700))
	}
	do()
	must(t, os.RemoveAll(real))
	must(t, os.Rename(dir+"-real", real))
}

// goneState is what h has recorded of the file in dir that was gone.
func goneState(h *harness, dir string) (goneFile, bool) {
	h.s.cs.mu.Lock()
	defer h.s.cs.mu.Unlock()
	h.s.loadSyncHashesLocked()
	was, ok := h.s.cs.gone[syncPathKey(syncPath(dir))]
	return was, ok
}

// decides has the user of h, who is asked about the file in dir, choose a side: that
// is what both have then, and nobody is asked again.
func decides(t *testing.T, h *harness, dir string, own bool) {
	t.Helper()
	want, sealed := fileLevel(t, dir), h.s.sealedOnce(syncPath(dir))
	if own {
		want = h.s.Settings().LogLevel
		must(t, second(h.s.SyncConfigNow(model.SyncDirPush)))
	} else {
		p := h.s.ConfigSyncStatus().Pending
		if p == nil {
			t.Fatal("nothing is pending")
		}
		must(t, second(h.s.ConfirmSyncFile(p.Hash)))
	}
	stepsOf(t, h, 3)
	st := h.s.ConfigSyncStatus()
	if st.Pending != nil || h.s.askedAbout(syncPath(dir)) || h.s.Settings().LogLevel != want || fileLevel(t, dir) != want {
		t.Errorf("own %v: level %q, file %q, want %q: %+v", own, h.s.Settings().LogLevel, fileLevel(t, dir), want, st)
	}
	if was, ok := goneState(h, dir); ok {
		t.Errorf("own %v: still recorded: %+v", own, was)
	}
	if own && sealed && readSync(t, dir).Encryption == nil {
		t.Error("the file has lost its passphrase")
	}
}

// Whatever comes, nothing of either side goes without the user having chosen, and
// where nothing was changed here nobody is asked. All of it: LANFLOW_SYNC_ALL=1.
func TestFileGoneAndBack(t *testing.T) {
	n := 0
	for _, sealed := range []bool{true, false} {
		for _, how := range []string{"", "sync now", "by hand"} {
			for _, what := range []string{"deleted", "folder", "file", "no folder"} {
				for _, times := range []string{"once", "twice", "again"} {
					for _, restart := range []string{"", "before it is written", "while away", "after"} {
						for _, here := range []string{"", "changed", "changed back"} {
							for _, there := range []string{"", "changed", "changed back"} {
								if n++; os.Getenv("LANFLOW_SYNC_ALL") == "" && n%73 != 0 {
									continue // prime stride coprime to 2, 3, 4; set LANFLOW_SYNC_ALL=1 for all combinations
								}
								if sealed && what == "deleted" && restart == "before it is written" && there != "" {
									continue // it is written without a passphrase, which the other device does not take
								}
								t.Run(fmt.Sprintf("passphrase %v, %q, %s, %s, restarted %q, here %q, there %q", sealed, how, what, times, restart, here, there), func(t *testing.T) {
									t.Parallel()
									goneAndBack(t, sealed, how, what, times, restart, here, there, n%2 == 0)
								})
							}
						}
					}
				}
			}
		}
	}
}

func goneAndBack(t *testing.T, sealed bool, how, what, times, restart, here, there string, own bool) {
	a, b, dir := devices(t, sealed)
	must(t, b.s.SetConfigSyncAuto(how != "by hand"))
	was := b.s.Settings().LogLevel
	write := func() {
		t.Helper()
		if how == "by hand" {
			must(t, second(b.s.SyncConfigNow(model.SyncDirBoth)))
		}
		stepsOf(t, b, 2)
	}
	away := func(do func()) {
		t.Helper()
		if what == "deleted" {
			must(t, os.Remove(syncPath(dir)))
			do()
		} else {
			withoutFile(t, dir, what, do)
		}
	}
	if times == "again" { // that was over
		away(write)
		write()
	}
	before, written, first := syncBytes(t, dir), "", 0 // by b; the number of its change
	away(func() {
		if restart == "before it is written" {
			reopenAs(t, b)
		}
		write()
		if here != "" {
			setLevel(t, b, "debug")
			write()
			first = numberOf(t, dir)
		}
		if here == "changed back" {
			setLevel(t, b, was)
			write()
		}
		if times == "twice" {
			must(t, os.Remove(syncPath(dir)))
			write()
		}
		if restart == "while away" {
			reopenAs(t, b)
			write()
		}
		written = syncBytes(t, dir)
	})
	if there != "" {
		must(t, second(a.s.SyncConfigNow(model.SyncDirBoth)))
		if there == "changed" {
			changesTo(t, a, dir, "warning")
		} else if a.s.Settings().LogLevel == was {
			changesTo(t, a, dir, "error")
			changesTo(t, a, dir, was)
		} else {
			changesTo(t, a, dir, was)
		}
	}
	mine, theirs, file, number := b.s.Settings().LogLevel, fileLevel(t, dir), syncBytes(t, dir), numberOf(t, dir)
	if restart == "after" {
		reopenAs(t, b)
	}
	look := func() {
		t.Helper()
		if how != "" {
			if err := second(b.s.SyncConfigNow(model.SyncDirBoth)); err != nil && !errors.Is(err, ErrConfigSyncChoice) {
				t.Fatal(err)
			}
		}
		stepsOf(t, b, 3)
	}
	look()
	st := b.s.ConfigSyncStatus()
	asked, level, now := b.s.askedAbout(syncPath(dir)), b.s.Settings().LogLevel, fileLevel(t, dir)
	switch {
	case mine == theirs: // the same, or its own
		if asked || st.Pending != nil || level != mine || now != mine {
			t.Errorf("nothing differs: level %q, file %q: %+v", level, now, st.Pending)
		}
	case sealed && file == before && times != "twice": // nobody has touched it since
		if asked || st.Pending != nil || level != mine || now != mine {
			t.Errorf("changed here alone: level %q, want %q; file %q: %+v", level, mine, now, st.Pending)
		}
	case sealed && here != "" && theirs == was && number <= first: // it has what the two had, and is not made of what was written here
		if asked || st.Pending != nil || level != mine || now != mine {
			t.Errorf("only written once more there: level %q, want %q; file %q: %+v", level, mine, now, st.Pending)
		}
	case here == "" && !sealed && how == "": // as any without a passphrase
		if asked || st.Pending == nil || st.Pending.Reason != model.SyncUnverifiedUnsigned || level != mine || syncBytes(t, dir) != file {
			t.Errorf("level %q, asked %v, written %v: %+v", level, asked, syncBytes(t, dir) != file, st.Pending)
		}
		return
	case here == "":
		if asked || st.Pending != nil || level != theirs || now != theirs {
			t.Errorf("changed there alone: level %q, file %q, want %q: %+v", level, now, theirs, st.Pending)
		}
	default:
		stays := func(when string) {
			t.Helper()
			st, asked := b.s.ConfigSyncStatus(), b.s.askedAbout(syncPath(dir))
			if !asked || st.Pending == nil || b.s.Settings().LogLevel != mine || syncBytes(t, dir) != file {
				t.Fatalf("%s: asked %v, level %q, want %q; written %v: %+v", when, asked, b.s.Settings().LogLevel, mine, syncBytes(t, dir) != file, st.Pending)
			}
		}
		stays("at once")
		reopenAs(t, b)
		look()
		stays("restarted")
		decides(t, b, dir, own)
		return
	}
	if (readSync(t, dir).Encryption != nil) != sealed && (what != "deleted" || restart != "before it is written") {
		t.Error("the passphrase is not as it was")
	}
	if was, ok := goneState(b, dir); ok && file != written {
		t.Errorf("still recorded: %+v", was)
	}
}

// Another passphrase meanwhile, set, changed or turned off here, also when it could
// not be written at once: the file from before is asked about, and this side keeps
// its passphrase and what was changed.
func TestFileBackAfterAnotherPassphrase(t *testing.T) {
	n := 0
	for _, to := range []string{"set", "changed", "turned off"} {
		for _, how := range []string{"", "sync now", "by hand"} {
			for _, fails := range []bool{false, true} {
				for _, restart := range []bool{false, true} {
					for _, changed := range []bool{false, true} {
						for _, own := range []bool{false, true} {
							if n++; os.Getenv("LANFLOW_SYNC_ALL") == "" && n%7 != 0 {
								continue // prime stride coprime to 2, 3; set LANFLOW_SYNC_ALL=1 for all 144
							}
							t.Run(fmt.Sprintf("%s, %q, not written at once %v, restarted %v, changed %v, own %v", to, how, fails, restart, changed, own), func(t *testing.T) {
								t.Parallel()
								_, b, dir := devices(t, to != "set")
								must(t, b.s.SetConfigSyncAuto(how != "by hand"))
								before, was := syncBytes(t, dir), b.s.Settings().LogLevel
								must(t, os.Remove(syncPath(dir)))
								undo := func() {}
								if fails {
									undo = readOnly(t, dir)
								}
								pass := map[string]string{"set": sealPass, "changed": "another passphrase"}[to]
								if err := b.s.SetSyncPassphrase(pass); (err != nil) != fails {
									t.Fatal(err)
								}
								undo()
								write := func() {
									t.Helper()
									writeNow(b)
									if how == "by hand" {
										must(t, second(b.s.SyncConfigNow(model.SyncDirBoth)))
									}
									stepsOf(t, b, 2)
								}
								write()
								level := was
								if changed {
									level = "debug"
									changesHere(t, b)
									write()
								}
								opens := func(when string) {
									t.Helper()
									if d := readSync(t, dir); (d.Encryption != nil) != (pass != "") {
										t.Errorf("%s: encryption %v", when, d.Encryption)
									} else if pass != "" {
										if _, err := d.Encryption.Unlock(pass); err != nil {
											t.Errorf("%s: %v", when, err)
										}
									}
								}
								if opens("written"); t.Failed() {
									return
								}
								must(t, os.WriteFile(syncPath(dir), []byte(before), 0o600))
								if restart {
									reopenAs(t, b)
								}
								for range 2 {
									if how != "" {
										if err := second(b.s.SyncConfigNow(model.SyncDirBoth)); !errors.Is(err, ErrConfigSyncChoice) {
											t.Errorf("sync now: %v", err)
										}
									}
									stepsOf(t, b, 2)
									if !b.s.askedAbout(syncPath(dir)) || b.s.ConfigSyncStatus().Pending == nil || syncBytes(t, dir) != before || b.s.Settings().LogLevel != level {
										t.Fatalf("level %q, written %v: %+v", b.s.Settings().LogLevel, syncBytes(t, dir) != before, b.s.ConfigSyncStatus())
									}
								}
								if decides(t, b, dir, own); !own {
									return
								}
								if to == "turned off" { // not for the others, by this choice
									pass = sealPass
								}
								opens("chosen")
								if _, ok := b.store.Get("cafe0009"); ok != changed {
									t.Errorf("the subscription is there: %v", ok)
								}
							})
						}
					}
				}
			}
		}
	}
}

// rewritten has h without the file, which it writes anew, and returns the one before.
func rewritten(t *testing.T, h *harness, dir string) (before string) {
	t.Helper()
	before = syncBytes(t, dir)
	must(t, os.Remove(syncPath(dir)))
	stepsOf(t, h, 2)
	if _, ok := goneState(h, dir); !ok {
		t.Fatal("not recorded")
	}
	return before
}

func putsBack(t *testing.T, dir, data string) {
	t.Helper()
	must(t, os.WriteFile(syncPath(dir), []byte(data), 0o600))
}

// The WebDAV password that was entered meanwhile stays. It is in no digest: one that
// was gone is written over, another version is asked about.
func TestFileBackAfterAPassword(t *testing.T) {
	for _, there := range []string{"", "changed", "changed back"} { // later than what is written here
		for _, restart := range []bool{false, true} {
			t.Run(fmt.Sprintf("there %q, restarted %v", there, restart), func(t *testing.T) {
				t.Parallel()
				a, b, dir := bothDevices(t)
				before := rewritten(t, b, dir)
				must(t, b.s.SetWebDAVPassword("dav-entered"))
				b.s.markSyncDirty()
				stepsOf(t, b, 2)
				putsBack(t, dir, before)
				ask := there != ""
				if ask {
					was := a.s.Settings().LogLevel
					for _, level := range []string{"warning", "error", "silent"} {
						changesTo(t, a, dir, level)
					}
					if there == "changed back" {
						changesTo(t, a, dir, was)
					}
				}
				if restart {
					reopenAs(t, b)
				}
				stepsOf(t, b, 3)
				if err := second(b.s.SyncConfigNow(model.SyncDirBoth)); errors.Is(err, ErrConfigSyncChoice) != ask {
					t.Errorf("sync now: %v", err)
				}
				if pw, _ := b.s.loadPassword(); pw != "dav-entered" || b.s.askedAbout(syncPath(dir)) != ask {
					t.Errorf("it has %q now: %+v", pw, b.s.ConfigSyncStatus().Pending)
				}
				if !ask && filePassword(t, b, dir) != "dav-entered" {
					t.Errorf("the file has %q", filePassword(t, b, dir))
				}
			})
		}
	}
}

// Without its signature the file that was gone may be one that somebody has touched:
// a device without the key writes the same one again.
func TestFileBackUnsigned(t *testing.T) {
	_, b, dir := bothDevices(t)
	unsigned := syncBytes(t, dir)
	d := readSync(t, dir)
	unsigned = strings.Replace(unsigned, "  mac: "+d.Encryption.MAC+"\n", "", 1)
	if unsigned == syncBytes(t, dir) {
		t.Fatal("no mac")
	}
	putsBack(t, dir, unsigned)
	stepsOf(t, b, 2)
	p := b.s.ConfigSyncStatus().Pending
	if p == nil {
		t.Fatal("not pending")
	}
	must(t, second(b.s.ConfirmSyncFile(p.Hash)))
	if b.s.knownHash(syncPath(dir)) != syncfile.Hash([]byte(unsigned)) {
		t.Fatal("not its own")
	}
	rewritten(t, b, dir)
	changesTo(t, b, dir, "debug")
	putsBack(t, dir, unsigned)
	stepsOf(t, b, 3)
	if !b.s.askedAbout(syncPath(dir)) || syncBytes(t, dir) != unsigned || b.s.Settings().LogLevel != "debug" {
		t.Errorf("level %q, written %v: %+v", b.s.Settings().LogLevel, syncBytes(t, dir) != unsigned, b.s.ConfigSyncStatus().Pending)
	}
}

// Changed and back again between three files: what the one in the middle has is not
// what was gone first, nor last.
func TestFileBackFromBetween(t *testing.T) {
	for _, sealed := range []bool{false, true} {
		_, b, dir := devices(t, sealed)
		was := b.s.Settings().LogLevel
		rewritten(t, b, dir)
		changesTo(t, b, dir, "debug")
		between := rewritten(t, b, dir)
		changesTo(t, b, dir, was)
		rewritten(t, b, dir)
		putsBack(t, dir, between)
		if err := second(b.s.SyncConfigNow(model.SyncDirBoth)); !errors.Is(err, ErrConfigSyncChoice) || b.s.Settings().LogLevel != was {
			t.Errorf("sealed %v: level %q: %v", sealed, b.s.Settings().LogLevel, err)
		}
	}
}

// What was changed here and not written yet counts, also where that is as it was when
// the file was gone.
func TestFileBackBeforeAChangeIsWritten(t *testing.T) {
	for _, to := range []string{"", "warning"} {
		a, b, dir := bothDevices(t)
		was := b.s.Settings().LogLevel
		rewritten(t, b, dir)
		if to == "" {
			changesTo(t, b, dir, "debug")
			to = was
		}
		must(t, second(a.s.SyncConfigNow(model.SyncDirBoth)))
		must(t, b.s.SetConfigSyncAuto(false))
		setLevel(t, b, to)
		reopenAs(t, b)
		must(t, a.s.SaveSettings(func() model.Settings {
			set := a.s.Settings()
			set.Bypass = []string{"other.example"}
			return set
		}()))
		a.s.markSyncDirty()
		stepsOf(t, a, 2)
		if err := second(b.s.SyncConfigNow(model.SyncDirBoth)); !errors.Is(err, ErrConfigSyncChoice) || b.s.Settings().LogLevel != to {
			t.Errorf("to %q: level %q: %v", to, b.s.Settings().LogLevel, err)
		}
	}
}

// Nothing was changed here: the numbers that this machine gave itself, writing the
// file anew, do not make the other's look old. One from before the first is.
func TestFileBackIsNotOlder(t *testing.T) {
	for _, restart := range []bool{false, true} {
		a, b, dir := bothDevices(t)
		older := syncBytes(t, dir)
		changesTo(t, a, dir, "error")
		stepsOf(t, b, 2)
		withoutFile(t, dir, "folder", func() {
			stepsOf(t, b, 2)
			for range 2 {
				rewritten(t, b, dir)
			}
		})
		changesTo(t, a, dir, "warning")
		newer := syncBytes(t, dir)
		if restart {
			reopenAs(t, b)
		}
		putsBack(t, dir, older)
		stepsOf(t, b, 3)
		if p := b.s.ConfigSyncStatus().Pending; p == nil || p.Reason != model.SyncUnverifiedRollback || b.s.Settings().LogLevel != "error" {
			t.Errorf("restarted %v: an older one: %q, %+v", restart, b.s.Settings().LogLevel, p)
		}
		putsBack(t, dir, newer)
		stepsOf(t, b, 3)
		if st := b.s.ConfigSyncStatus(); st.Pending != nil || b.s.Settings().LogLevel != "warning" {
			t.Errorf("restarted %v: level %q: %+v", restart, b.s.Settings().LogLevel, st.Pending)
		}
	}
}

// The state of another version says nothing of what this machine had: it is asked.
func TestFileBackAfterAnUpdate(t *testing.T) {
	a, b, dir := bothDevices(t)
	rewritten(t, b, dir)
	b.s.Shutdown()
	state, err := os.ReadFile(b.s.syncStatePath())
	must(t, err)
	older := strings.ReplaceAll(string(state), `"`+syncfile.EncodingID()+":", `"0123456789ab:`)
	if older == string(state) {
		t.Fatal("no digest")
	}
	must(t, os.WriteFile(b.s.syncStatePath(), []byte(older), 0o600))
	reopenAs(t, b)
	must(t, second(a.s.SyncConfigNow(model.SyncDirBoth)))
	changesTo(t, a, dir, "warning")
	stepsOf(t, b, 3)
	if !b.s.askedAbout(syncPath(dir)) {
		t.Errorf("not asked: level %q", b.s.Settings().LogLevel)
	}
}

// Recorded is only a file that was synced with and is written anew: not the first
// one, not one that is missing for a while, and not when writing fails.
func TestFileGoneIsRecordedOnceWritten(t *testing.T) {
	a, _, dir := syncHarness(t)
	must(t, a.s.SetConfigSync(model.SyncFolder, dir, ""))
	stepsOf(t, a, 2)
	never := func(when string) {
		t.Helper()
		if was, ok := goneState(a, dir); ok {
			t.Errorf("%s: %+v", when, was)
		}
	}
	never("the first one")
	must(t, a.s.SetConfigSyncAuto(false))
	withoutFile(t, dir, "folder", func() { stepsOf(t, a, 3) })
	never("by hand")
	must(t, a.s.SetConfigSyncAuto(true))
	withoutFile(t, dir, "file", func() {
		undo := readOnly(t, dir)
		stepsOf(t, a, 3)
		undo()
	})
	never("not written")
}

// Nothing was changed here, however often the file was gone, back in between or not:
// each version of the other's is loaded, and nobody is asked.
func TestFileGoneOftenAndUnchanged(t *testing.T) {
	for _, back := range []bool{true, false} {
		for _, restart := range []bool{false, true} {
			a, b, dir := bothDevices(t)
			gone := func(do func()) {
				withoutFile(t, dir, "folder", func() {
					stepsOf(t, b, 2)
					do()
				})
			}
			if back {
				for range 4 {
					gone(func() {})
					stepsOf(t, b, 2)
				}
			} else {
				gone(func() {
					for range 3 {
						rewritten(t, b, dir)
					}
				})
			}
			for _, level := range []string{"warning", "error", "debug"} {
				changesTo(t, a, dir, level)
				if restart {
					reopenAs(t, b)
				}
				stepsOf(t, b, 3)
				if st := b.s.ConfigSyncStatus(); st.Pending != nil || b.s.Settings().LogLevel != level {
					t.Errorf("back %v, restarted %v: level %q, want %q: %+v", back, restart, b.s.Settings().LogLevel, level, st.Pending)
				}
			}
		}
	}
}

// Here without a passphrase, the WebDAV password is entered meanwhile, and the file
// comes back with a passphrase and a password that were set on the other device.
func TestFileBackSealedAfterAPassword(t *testing.T) {
	for _, restart := range []bool{false, true} {
		a, b, dir := devices(t, false)
		must(t, a.s.SetWebDAVPassword("dav-there"))
		withoutFile(t, dir, "folder", func() {
			stepsOf(t, b, 2)
			must(t, b.s.SetWebDAVPassword("dav-entered"))
			stepsOf(t, b, 2)
		})
		must(t, a.s.SetSyncPassphrase(sealPass))
		stepsOf(t, a, 2)
		if restart {
			reopenAs(t, b)
		}
		stepsOf(t, b, 3)
		err := b.s.UnlockSync(sealPass)
		stepsOf(t, b, 3)
		if err != nil || !b.s.askedAbout(syncPath(dir)) {
			t.Errorf("restarted %v: not asked: %v", restart, err)
		}
		if pw, _ := b.s.loadPassword(); pw != "dav-entered" || filePassword(t, a, dir) != "dav-there" {
			t.Errorf("restarted %v: it has %q, the file %q", restart, pw, filePassword(t, a, dir))
		}
	}
}

// The passphrase was changed on the other device, this one has written the file anew
// with that, and the file from before is back: all else is the same, so only the
// passphrase tells them apart. It is not the old one again without a question.
func TestFileBackUnderThePassphraseBefore(t *testing.T) {
	a, b, dir := lateDevice(t)
	must(t, b.s.StartCore())
	must(t, b.s.SetConfigSyncAuto(false))
	refuses(b, true)
	if b.s.UnlockSync(sealPass) == nil {
		t.Fatal("loaded")
	}
	before := syncBytes(t, dir)
	must(t, a.s.SetSyncPassphrase("elsewhere-pass"))
	b.s.retrySecrets()
	stepsOf(t, b, 3)
	if st := b.s.ConfigSyncStatus(); !st.PassphraseChanged {
		t.Fatalf("not seen: %+v", st)
	}
	refuses(b, false)
	sub, _ := b.store.Get("cafe0001")
	sub.URL = sealLink // the user enters what is missing
	must(t, second(b.store.Put(sub)))
	b.s.refreshStore(TopicSubs)
	n := b.s.ManualNodes()[0]
	n.Password = "node-pw"
	must(t, second(b.s.SaveManualNode(n)))
	must(t, b.s.SetWebDAVPassword(sealDAV))
	must(t, os.Remove(syncPath(dir)))
	must(t, second(b.s.SyncConfigNow(model.SyncDirBoth)))
	if _, err := readSync(t, dir).Encryption.Unlock("elsewhere-pass"); err != nil {
		t.Fatal(err)
	}
	putsBack(t, dir, before)
	if err := second(b.s.SyncConfigNow(model.SyncDirBoth)); !errors.Is(err, ErrConfigSyncChoice) || syncBytes(t, dir) != before {
		t.Errorf("sync now: %v, %+v", err, b.s.ConfigSyncStatus())
	}
}

// Restarted with the file from before a passphrase was set or changed here, the user
// picks the folder once more, and this machine's configuration: under its passphrase.
func TestFileBackAndTheFolderPickedAgain(t *testing.T) {
	for _, sealed := range []bool{false, true} {
		_, b, dir := devices(t, sealed)
		before := syncBytes(t, dir)
		must(t, os.Remove(syncPath(dir)))
		must(t, b.s.SetSyncPassphrase("mine-now-pass"))
		stepsOf(t, b, 2)
		if _, ok := goneState(b, dir); !ok {
			t.Fatal("not recorded")
		}
		putsBack(t, dir, before)
		reopenAs(t, b)
		if err := b.s.SetConfigSync(model.SyncFolder, dir, ""); !errors.Is(err, ErrConfigSyncChoice) {
			t.Fatalf("sealed %v: %v", sealed, err)
		}
		reopenAs(t, b)
		must(t, b.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseLocal))
		stepsOf(t, b, 2)
		if d := readSync(t, dir); d.Encryption == nil {
			t.Errorf("sealed %v: the passphrase is gone", sealed)
		} else if _, err := d.Encryption.Unlock("mine-now-pass"); err != nil {
			t.Errorf("sealed %v: %v", sealed, err)
		}
	}
}

// Entering the passphrase brings links and passwords. That is no change by the user,
// so nobody is asked when the file is back.
func TestFileBackAfterUnlocking(t *testing.T) {
	for _, edited := range []bool{false, true} { // on this device, before: then all else stays
		for _, there := range []bool{false, true} {
			a, b, dir := lateDevice(t)
			stepsOf(t, b, 2)
			withoutFile(t, dir, "folder", func() {
				stepsOf(t, b, 2)
				if edited {
					setLevel(t, b, "debug")
				}
				must(t, b.s.UnlockSync(sealPass))
				stepsOf(t, b, 2)
				hasSecrets(t, b)
			})
			if there {
				changesTo(t, a, dir, "warning")
			}
			stepsOf(t, b, 3)
			t.Logf("edited %v, there %v: asked %v, level %q, file %q, %+v", edited, there, b.s.askedAbout(syncPath(dir)), b.s.Settings().LogLevel, fileLevel(t, dir), b.s.ConfigSyncStatus().Pending)
			if asked := b.s.askedAbout(syncPath(dir)); asked != (edited && there) || !asked && b.s.Settings().LogLevel != fileLevel(t, dir) {
				t.Errorf("edited %v, changed there %v: asked %v, level %q, file %q", edited, there, asked, b.s.Settings().LogLevel, fileLevel(t, dir))
			}
		}
	}
}

// By hand, another version gives no more than what is missing here. That is no change
// by the user either, also when the file is gone once more after it.
func TestFileBackAfterUnlockingByHand(t *testing.T) {
	a, b, dir := lateDevice(t)
	must(t, b.s.SetConfigSyncAuto(false))
	gone := func() {
		withoutFile(t, dir, "folder", func() {
			must(t, second(b.s.SyncConfigNow(model.SyncDirBoth)))
			if _, ok := goneState(b, dir); !ok {
				t.Fatal("not recorded")
			}
		})
	}
	gone()
	changesTo(t, a, dir, "warning")
	must(t, b.s.UnlockSync(sealPass))
	hasSecrets(t, b)
	if b.s.Settings().LogLevel == "warning" {
		t.Fatal("loaded")
	}
	gone()
	must(t, second(b.s.SyncConfigNow(model.SyncDirBoth)))
	if b.s.Settings().LogLevel != "warning" || fileLevel(t, dir) != "warning" {
		t.Errorf("level %q, file %q", b.s.Settings().LogLevel, fileLevel(t, dir))
	}
}

func numberOf(t *testing.T, dir string) int {
	t.Helper()
	if e := readSync(t, dir).Encryption; e != nil {
		return e.Seq
	}
	return 0
}

// The numbers that this machine gave itself while the file was gone are not given
// again: what it wrote with one of them is old from then on, whoever puts it back and
// whichever device has gone on with the file.
func TestFileBackNumbersAreNotGivenAgain(t *testing.T) {
	for _, by := range []string{"here", "here, a password", "there"} {
		for _, restart := range []bool{false, true} {
			t.Run(fmt.Sprintf("changed %s, restarted %v", by, restart), func(t *testing.T) {
				t.Parallel()
				a, b, dir := bothDevices(t)
				before, kept := syncBytes(t, dir), []string{}
				for range 4 {
					rewritten(t, b, dir)
					kept = append(kept, syncBytes(t, dir))
				}
				last := numberOf(t, dir)
				putsBack(t, dir, before)
				if step(b); numberOf(t, dir) != last+1 || b.s.ConfigSyncStatus().Pending != nil {
					t.Errorf("number %d after %d: %+v", numberOf(t, dir), last, b.s.ConfigSyncStatus().Pending)
				}
				for _, level := range []string{"debug", "error", "warning"} {
					switch by {
					case "here":
						changesTo(t, b, dir, level)
					case "there":
						changesTo(t, a, dir, level)
						stepsOf(t, b, 2)
					default:
						must(t, b.s.SetWebDAVPassword("dav-"+level))
						b.s.markSyncDirty()
						stepsOf(t, b, 2)
					}
				}
				if restart {
					reopenAs(t, b)
				}
				level := b.s.Settings().LogLevel
				pw, _ := b.s.loadPassword()
				for i, old := range kept {
					putsBack(t, dir, old)
					stepsOf(t, b, 2)
					now, _ := b.s.loadPassword()
					if p := b.s.ConfigSyncStatus().Pending; p == nil || p.Reason != model.SyncUnverifiedRollback || b.s.Settings().LogLevel != level || now != pw {
						t.Errorf("%d: level %q, want %q; password %q, want %q: %+v", i, b.s.Settings().LogLevel, level, now, pw, p)
					}
				}
			})
		}
	}
}

// The drive is away, back, and away again: where it was, there is what this machine
// had written the first time.
func TestFileBackThenItsOwnOlderOne(t *testing.T) {
	_, b, dir := bothDevices(t)
	real, local := dir+"-real", dir+"-local"
	swap := func(to, from string) {
		t.Helper()
		must(t, os.Rename(dir, to))
		must(t, os.Rename(from, dir))
		stepsOf(t, b, 3)
	}
	must(t, os.Mkdir(local, 0o700))
	swap(real, local)
	swap(local, real)
	changesTo(t, b, dir, "debug")
	swap(real, local)
	if p := b.s.ConfigSyncStatus().Pending; p == nil || b.s.Settings().LogLevel != "debug" {
		t.Errorf("away: level %q: %+v", b.s.Settings().LogLevel, p)
	}
	swap(local, real)
	if p := b.s.ConfigSyncStatus().Pending; p != nil || b.s.Settings().LogLevel != "debug" || fileLevel(t, dir) != "debug" {
		t.Errorf("back: level %q, file %q: %+v", b.s.Settings().LogLevel, fileLevel(t, dir), p)
	}
}

// Both devices were without the file, one more often than the other: each may write
// it once more for its number, and that is all. Nobody is asked, nor about what one of
// them has changed meanwhile, or changes next. Only where the one that has changed
// nothing had it gone more often, and is the first: by its number, the file may then be
// what it has made of that change.
func TestFileBackOnBothDevices(t *testing.T) {
	for _, often := range [][2]int{{1, 1}, {1, 4}, {4, 1}, {2, 2}} {
		for _, changed := range []string{"nothing", "on A", "on B", "the file"} {
			for _, turns := range []bool{false, true} { // B is the first to see it back
				for _, restart := range []bool{false, true} {
					t.Run(fmt.Sprintf("gone %v, changed: %s, B first %v, restarted %v", often, changed, turns, restart), func(t *testing.T) {
						t.Parallel()
						a, b, dir := bothDevices(t)
						back, level := syncBytes(t, dir), a.s.Settings().LogLevel
						if changed == "the file" { // by a third device
							c := otherDevice(t, a, dir)
							level = "warning"
							changesTo(t, c, dir, level)
							c.s.Shutdown()
							back = strings.Clone(syncBytes(t, dir))
							must(t, os.Remove(syncPath(dir)))
						}
						two, most := []*harness{a, b}, 0
						for i, h := range two {
							for n := range often[i] {
								_ = os.Remove(syncPath(dir))
								stepsOf(t, h, 1)
								if n == 0 && changed == []string{"on A", "on B"}[i] {
									level = "debug"
									changesTo(t, h, dir, level)
								}
							}
							most = max(most, numberOf(t, dir))
							must(t, os.Remove(syncPath(dir)))
						}
						putsBack(t, dir, back)
						if turns {
							two[0], two[1] = b, a
						}
						ask := changed == "on A" && turns && often[1] > 1 || changed == "on B" && !turns && often[0] > 1
						writes, was := 0, back
						for round := range 6 {
							for _, h := range two {
								if restart {
									reopenAs(t, h)
								}
								if step(h); syncBytes(t, dir) != was {
									writes++
								}
								st := h.s.ConfigSyncStatus()
								if ask && h == two[1] {
									if !h.s.askedAbout(syncPath(dir)) || h.s.Settings().LogLevel != level {
										t.Fatalf("not asked: level %q", h.s.Settings().LogLevel)
									}
									must(t, second(h.s.SyncConfigNow(model.SyncDirPush)))
									ask, st = false, h.s.ConfigSyncStatus()
								}
								if st.Pending != nil || round > 0 && (h.s.Settings().LogLevel != level || fileLevel(t, dir) != level) {
									t.Fatalf("level %q, file %q, want %q: %+v", h.s.Settings().LogLevel, fileLevel(t, dir), level, st.Pending)
								}
								was = syncBytes(t, dir)
							}
						}
						old, err := syncfile.Decode([]byte(back), defaultSettings())
						must(t, err)
						low := 0
						if old.Encryption.Seq < most {
							low = 1 // else it is taken as it is
						}
						if writes < low || writes > 2 { // of what the devices do by themselves
							t.Errorf("written %d times", writes)
						}
						if n := numberOf(t, dir); n < most+low {
							t.Errorf("number %d, %d was given before", n, most)
						}
						for i, to := range []string{"silent", "error"} {
							changesTo(t, two[i], dir, to)
							stepsOf(t, two[1-i], 2)
							if st := two[1-i].s.ConfigSyncStatus(); st.Pending != nil || two[1-i].s.Settings().LogLevel != to {
								t.Errorf("the next change: level %q, want %q: %+v", two[1-i].s.Settings().LogLevel, to, st.Pending)
							}
						}
					})
				}
			}
		}
	}
}

// By hand, the file is written once more by what the user does, not by the
// background, and not with a change that they have not uploaded.
func TestFileBackIsNumberedByTheUser(t *testing.T) {
	for _, how := range []string{"sync now", "sync now, changed there", "picked again", "passphrase"} {
		a, b, dir := bothDevices(t)
		must(t, b.s.SetConfigSyncAuto(false))
		withoutFile(t, dir, "folder", func() {
			for range 3 {
				_ = os.Remove(syncPath(dir))
				must(t, second(b.s.SyncConfigNow(model.SyncDirBoth)))
			}
		})
		if how == "sync now, changed there" {
			changesTo(t, a, dir, "warning")
		}
		back, high := syncBytes(t, dir), b.s.acceptedSeq(dir)
		if stepsOf(t, b, 3); syncBytes(t, dir) != back {
			t.Fatal("written by the background")
		}
		switch how {
		case "picked again":
			must(t, b.s.SetConfigSync(model.SyncFolder, dir, ""))
		case "passphrase":
			must(t, b.s.UnlockSync(sealPass))
		default:
			must(t, second(b.s.SyncConfigNow(model.SyncDirBoth)))
		}
		if n := numberOf(t, dir); n != high+1 || b.s.Settings().LogLevel != a.s.Settings().LogLevel {
			t.Errorf("%s: number %d after %d, level %q", how, n, high, b.s.Settings().LogLevel)
		}
	}
	_, b, dir := bothDevices(t)
	must(t, b.s.SetConfigSyncAuto(false))
	looked(t, b, dir)
	setLevel(t, b, "debug")
	b.s.markSyncDirty()
	stepsOf(t, b, 2)
	b.s.cs.runMu.Lock()
	b.s.renumber(dir)
	b.s.cs.runMu.Unlock()
	if fileLevel(t, dir) == "debug" {
		t.Error("the change was uploaded")
	}
}

// looked has the file in dir gone and back, and h look at it, but not write it yet.
func looked(t *testing.T, h *harness, dir string) {
	t.Helper()
	data := []byte(syncBytes(t, dir))
	must(t, os.Remove(syncPath(dir)))
	must(t, second(h.s.SyncConfigNow(model.SyncDirBoth)))
	putsBack(t, dir, string(data))
	h.s.cs.runMu.Lock()
	defer h.s.cs.runMu.Unlock()
	ask, err := h.s.fileReturned(syncPath(dir), syncfile.Hash(data), data, h.s.cs.davSaves.Load())
	if ask || err != nil || !h.s.isLow(syncPath(dir)) {
		t.Fatalf("asked %v, low %v: %v", ask, h.s.isLow(syncPath(dir)), err)
	}
}

// Another version that comes just before the file is written once more stays.
func TestFileBackIsNotNumberedOverAnother(t *testing.T) {
	a, b, dir := bothDevices(t)
	looked(t, b, dir)
	changesTo(t, a, dir, "warning")
	file := syncBytes(t, dir)
	b.s.cs.runMu.Lock()
	b.s.renumber(dir)
	b.s.cs.runMu.Unlock()
	if syncBytes(t, dir) != file {
		t.Error("written over")
	}
}

// That the file cannot be written once more is no failure: it has all of it. The
// next change is written with a number that is high enough.
func TestFileBackAndNotNumbered(t *testing.T) {
	_, b, dir := bothDevices(t)
	before := rewritten(t, b, dir)
	rewritten(t, b, dir)
	high := numberOf(t, dir)
	putsBack(t, dir, before)
	undo := readOnly(t, dir)
	stepsOf(t, b, 3)
	if st := b.s.ConfigSyncStatus(); syncBytes(t, dir) != before || st.State != model.SyncStateOK || st.WriteFailed || st.Pending != nil {
		t.Errorf("%+v", st)
	}
	undo()
	changesTo(t, b, dir, "debug")
	if n := numberOf(t, dir); n <= high {
		t.Errorf("number %d after %d", n, high)
	}
}

// The other device has written the file once more and changed nothing: what was changed
// here, in the same second, by hand or before a restart, is written over it. Whatever
// else the other side has done counts as its change.
func TestFileOnlyWrittenOnceMore(t *testing.T) {
	const loaded, asked, written = "loaded", "asked", "written"
	for _, c := range []struct {
		name  string
		plain bool
		there func(t *testing.T, a, b *harness, dir string)
		// what comes of the change here, in the same second, and not looked after
		followed, missed string
	}{
		{"once more", false, nil, written, written},
		{"once more, without a passphrase", true, nil, "", asked},
		{"changed", false, func(t *testing.T, a, b *harness, dir string) { changesTo(t, a, dir, "warning") }, loaded, asked},
		{"changed and back", false, func(t *testing.T, a, b *harness, dir string) {
			was := a.s.Settings().LogLevel
			changesTo(t, a, dir, "warning")
			changesTo(t, a, dir, was)
		}, written, written},
		{"a password", false, func(t *testing.T, a, b *harness, dir string) {
			must(t, a.s.SetWebDAVPassword("dav-there"))
			a.s.markSyncDirty()
			stepsOf(t, a, 2)
		}, loaded, asked},
		{"changed and back, but the password", false, func(t *testing.T, a, b *harness, dir string) {
			was := a.s.Settings().LogLevel
			changesTo(t, a, dir, "warning")
			must(t, a.s.SetWebDAVPassword("dav-there"))
			changesTo(t, a, dir, was)
		}, loaded, asked},
		{"another passphrase", false, func(t *testing.T, a, b *harness, dir string) { must(t, a.s.SetSyncPassphrase("elsewhere-pass")) }, asked, asked},
		{"an older one", false, func(t *testing.T, a, b *harness, dir string) {
			old := syncBytes(t, dir)
			changesTo(t, a, dir, "warning")
			changesTo(t, a, dir, b.s.Settings().LogLevel)
			must(t, second(b.s.SyncConfigNow(model.SyncDirBoth)))
			putsBack(t, dir, old)
		}, asked, asked},
		{"signed by nobody", false, func(t *testing.T, a, b *harness, dir string) {
			mac := readSync(t, dir).Encryption.MAC
			putsBack(t, dir, strings.Replace(syncBytes(t, dir), mac, strings.Repeat("0", len(mac)), 1))
		}, asked, asked},
		{"a password entered here", false, func(t *testing.T, a, b *harness, dir string) { must(t, b.s.SetWebDAVPassword("dav-here")) }, "", asked},
		{"a password to store here", false, func(t *testing.T, a, b *harness, dir string) {
			b.s.cs.davMu.Lock()
			b.s.setWebDAVDue(dir, "")
			b.s.cs.davMu.Unlock()
		}, loaded, asked},
		{"a password that is missing here", false, func(t *testing.T, a, b *harness, dir string) {
			b.s.changeSyncState(func() bool { b.s.cs.missing["manualNodes.x.password"] = "keychain:x"; return true })
		}, loaded, asked},
		{"a password emptied here", false, func(t *testing.T, a, b *harness, dir string) {
			b.s.changeSyncState(func() bool { b.s.cs.missing["manualNodes.x.password"] = ""; return true })
		}, written, written},
		{"stopped", false, func(t *testing.T, a, b *harness, dir string) { b.s.noteStopped(dir) }, asked, asked},
		{"asked about one before", false, func(t *testing.T, a, b *harness, dir string) {
			was := a.s.Settings().LogLevel
			setLevel(t, b, "error")
			changesTo(t, a, dir, "warning")
			if err := second(b.s.SyncConfigNow(model.SyncDirBoth)); !errors.Is(err, ErrConfigSyncChoice) {
				t.Fatal(err)
			}
			changesTo(t, a, dir, was)
		}, asked, asked},
		{"not all taken from it yet", false, func(t *testing.T, a, b *harness, dir string) { b.s.noteFilling(syncPath(dir), true) }, "", asked},
		{"not known what the two had", false, func(t *testing.T, a, b *harness, dir string) {
			b.s.changeSyncState(func() bool { b.s.cs.agreed[syncPathKey(syncPath(dir))] = ""; return true })
		}, "", asked},
	} {
		for _, how := range []string{"in the same second", "sync now", "by hand", "restarted"} {
			t.Run(c.name+", "+how, func(t *testing.T) {
				t.Parallel()
				a, b, dir := devices(t, !c.plain)
				if how == "by hand" || how == "sync now" {
					must(t, b.s.SetConfigSyncAuto(false))
				}
				before := syncBytes(t, dir)
				must(t, os.Remove(syncPath(dir)))
				stepsOf(t, a, 1)
				if syncBytes(t, dir) == before && !c.plain {
					t.Fatal("the same file")
				}
				if c.there != nil {
					c.there(t, a, b, dir)
				}
				if c.plain { // by hand: the same content is the same file
					putsBack(t, dir, "# once more\n"+before)
				}
				file := syncBytes(t, dir)
				setLevel(t, b, "debug")
				b.s.markSyncDirty()
				want := c.missed
				switch how {
				case "in the same second":
					want = c.followed
					if b.s.cs.followed == "" && want != asked {
						t.Fatal("not followed")
					}
				case "sync now":
					must(t, b.s.SetConfigSyncAuto(true))
				case "restarted":
					reopenAs(t, b)
				default:
					if stepsOf(t, b, 3); syncBytes(t, dir) != file || b.s.Settings().LogLevel != "debug" {
						t.Fatal("not by hand")
					}
				}
				if how == "by hand" || how == "sync now" {
					if err := second(b.s.SyncConfigNow(model.SyncDirBoth)); errors.Is(err, ErrConfigSyncChoice) != (want == asked) {
						t.Errorf("sync now: %v", err)
					}
				}
				stepsOf(t, b, 3)
				level, now, st := b.s.Settings().LogLevel, syncBytes(t, dir), b.s.ConfigSyncStatus()
				got := ""
				switch {
				case st.Pending != nil && level == "debug" && now == file:
					got = asked
				case st.Pending == nil && level == "debug" && fileLevel(t, dir) == "debug":
					got = written
				case st.Pending == nil && level == fileLevel(t, dir):
					got = loaded
				}
				if want != "" && got != want {
					t.Errorf("%q, want %q: level %q, file %q: %+v", got, want, level, fileLevel(t, dir), st)
				}
			})
		}
	}
}

// The WebDAV password of the other device could not be stored here yet. The file that
// is back has it, and goes on having it.
func TestFileBackWithAPasswordToStore(t *testing.T) {
	for _, restart := range []string{"", "while away", "after"} {
		for _, here := range []bool{false, true} {
			for _, there := range []bool{false, true} {
				for _, push := range []bool{false, true} {
					t.Run(fmt.Sprintf("restarted %q, changed here %v, there %v, uploaded %v", restart, here, there, push), func(t *testing.T) {
						t.Parallel()
						a, b, ks, _, dir := changedByOther(t)
						ks.sets[webdavSecretKey] = 1 << 30
						step(b)
						if due, _ := b.s.webdavDue(); !due {
							t.Fatal("nothing to store")
						}
						withoutFile(t, dir, "folder", func() {
							stepsOf(t, b, 2)
							if here {
								changesTo(t, b, dir, "debug")
							}
							if restart == "while away" {
								reopenAs(t, b)
								stepsOf(t, b, 2)
							}
						})
						if there {
							changesTo(t, a, dir, "warning")
						}
						if restart == "after" {
							reopenAs(t, b)
						}
						if push {
							must(t, second(b.s.SyncConfigNow(model.SyncDirPush)))
						}
						stepsOf(t, b, 3)
						stepsOf(t, a, 2)
						ks.mu.Lock()
						clear(ks.sets)
						ks.mu.Unlock()
						reopenAs(t, b)
						stepsOf(t, b, 2)
						pa, _ := a.s.loadPassword()
						pb, _ := b.s.loadPassword()
						if file := filePassword(t, a, dir); file != newValues.webdav || pa != newValues.webdav || pb != newValues.webdav && !b.s.askedAbout(syncPath(dir)) {
							t.Errorf("the file has %q, A %q, B %q", file, pa, pb)
						}
					})
				}
			}
		}
	}
}

// What the passphrase opens is not here yet, and the user is asked. After a restart
// this machine's configuration is uploaded: what is sealed in the file stays there.
func TestFileBackAndNotAllOfItHere(t *testing.T) {
	a, b, dir := lateDevice(t)
	must(t, b.s.StartCore())
	withoutFile(t, dir, "folder", func() {
		stepsOf(t, b, 2)
		changesTo(t, b, dir, "debug")
	})
	changesTo(t, a, dir, "warning")
	refuses(b, true)
	_ = b.s.UnlockSync(sealPass)
	stepsOf(t, b, 2)
	if !b.s.askedAbout(syncPath(dir)) || !b.s.filling(syncPath(dir)) {
		t.Fatalf("%+v", b.s.ConfigSyncStatus())
	}
	reopenAs(t, b)
	stepsOf(t, b, 2)
	before := readSync(t, dir)
	must(t, second(b.s.SyncConfigNow(model.SyncDirPush)))
	after := readSync(t, dir)
	if fileLevel(t, dir) != "debug" || after.Subscriptions[0].URL != before.Subscriptions[0].URL ||
		after.ManualNodes[0].Password != before.ManualNodes[0].Password || after.WebDAVPassword != before.WebDAVPassword {
		t.Errorf("level %q: %q, %q, %q", fileLevel(t, dir), after.Subscriptions[0].URL, after.ManualNodes[0].Password, after.WebDAVPassword)
	}
}

// Nothing was changed here. The other device sets a passphrase after the file was gone,
// or not: entering it is no change either.
func TestFileBackAndAPassphraseSetThere(t *testing.T) {
	for _, gone := range []bool{true, false} {
		for _, manual := range []bool{true, false} {
			for _, there := range []string{"", "before", "after"} { // what else it changes
				for _, seen := range []bool{true, false} { // by the background, without the passphrase
					for _, refused := range []bool{false, true} { // at first
						t.Run(fmt.Sprintf("gone %v, by hand %v, changed there %q, seen %v, refused %v", gone, manual, there, seen, refused), func(t *testing.T) {
							t.Parallel()
							a, b, dir := plainDevices(t)
							must(t, b.s.SetConfigSyncAuto(!manual))
							if gone {
								withoutFile(t, dir, "folder", func() {
									if manual {
										must(t, second(b.s.SyncConfigNow(model.SyncDirBoth)))
									}
									stepsOf(t, b, 2)
								})
								stepsOf(t, b, 2)
							}
							if there == "before" {
								changesTo(t, a, dir, "warning")
							}
							must(t, a.s.SetSyncPassphrase(sealPass))
							stepsOf(t, a, 2)
							if there == "after" {
								changesTo(t, a, dir, "warning")
							}
							if seen {
								stepsOf(t, b, 3)
							}
							if refused {
								must(t, b.s.StartCore())
								refuses(b, true)
							}
							err := b.s.UnlockSync(sealPass)
							if refused {
								stepsOf(t, b, 2)
								refuses(b, false)
								b.s.retrySecrets()
								err = nil
							}
							stepsOf(t, b, 3)
							if manual {
								err = errors.Join(err, second(b.s.SyncConfigNow(model.SyncDirBoth)))
							}
							if err != nil || b.s.askedAbout(syncPath(dir)) || b.s.Settings().LogLevel != fileLevel(t, dir) {
								t.Errorf("level %q, file %q: %v, %+v", b.s.Settings().LogLevel, fileLevel(t, dir), err, b.s.ConfigSyncStatus().Pending)
							}
						})
					}
				}
			}
		}
	}
}

// The key cannot be read at first, and then it can: nothing is loaded or written before
// it is known whether to ask.
func TestFileBackAndTheKeyIsNotRead(t *testing.T) {
	for _, how := range []string{"", "sync now", "by hand", "picked again"} {
		for _, fails := range []string{"0", "1", "2", "3", "slow"} {
			t.Run(fmt.Sprintf("%q, not read %s", how, fails), func(t *testing.T) {
				t.Parallel()
				a, b, dir := bothDevices(t)
				withoutFile(t, dir, "folder", func() {
					stepsOf(t, b, 2)
					changesTo(t, b, dir, "debug")
				})
				for _, level := range []string{"warning", "error", "silent"} {
					changesTo(t, a, dir, level)
				}
				must(t, b.s.SetConfigSyncAuto(how != "by hand"))
				reopenAs(t, b)
				ks := b.s.cs.secrets.(*fakeSecrets)
				if fails == "slow" {
					b.s.cs.secrets = secretsBehindGate{keychain.NewGateFor(quietSystem{}, 300*time.Millisecond).Store(&slowOnce{fakeSecrets: ks, wait: 500 * time.Millisecond})}
				} else {
					b.s.cs.secrets = &flakySecrets{fakeSecrets: ks, gets: map[string]int{syncKeySecret: int(fails[0] - '0')}, sets: map[string]int{}}
				}
				file := syncBytes(t, dir)
				for range 5 {
					var err error
					switch how {
					case "":
						b.s.retrySecrets()
					case "picked again":
						err = b.s.SetConfigSync(model.SyncFolder, dir, "")
					default:
						err = second(b.s.SyncConfigNow(model.SyncDirBoth))
					}
					if err == nil && how != "" {
						t.Error("nothing was said")
					}
					if stepsOf(t, b, 2); b.s.Settings().LogLevel != "debug" || syncBytes(t, dir) != file {
						t.Fatalf("level %q, written %v", b.s.Settings().LogLevel, syncBytes(t, dir) != file)
					}
				}
				if !b.s.askedAbout(syncPath(dir)) {
					t.Errorf("not asked: %+v", b.s.ConfigSyncStatus())
				}
			})
		}
	}
}

// crashes has h, by the func, be as if it had been killed when it had written the file
// and nothing else: its state is the one before with what noteWriting adds.
func crashes(t *testing.T, h *harness) func(file string) {
	t.Helper()
	state := func() (p syncPersist) {
		data, err := os.ReadFile(h.s.syncStatePath())
		must(t, err)
		must(t, json.Unmarshal(data, &p))
		return p
	}
	before := state()
	return func(file string) {
		t.Helper()
		after := state()
		for key, now := range after.Gone {
			now.Changed, now.Seal = before.Gone[key].Changed, before.Gone[key].Seal
			if before.Gone == nil {
				before.Gone = map[string]goneFile{}
			}
			before.Gone[key] = now
		}
		before.Sealed = after.Sealed // SetSyncPassphrase records it first
		for key := range after.Hashes {
			before.Writing = map[string]string{key: syncfile.Hash([]byte(file))}
		}
		h.s.Shutdown()
		data, _ := json.Marshal(before)
		must(t, os.WriteFile(h.s.syncStatePath(), data, 0o600))
	}
}

// Lanflow is killed when the file is written and that is not recorded yet: it is this
// machine's all the same, and the one that was gone may still come back.
func TestFileBackAfterACrash(t *testing.T) {
	for _, sealed := range []bool{true, false} {
		for _, at := range []string{"written anew", "written over", "another passphrase"} {
			for _, back := range []bool{false, true} { // when it starts again
				if back && at == "another passphrase" {
					continue // nothing tells of that then
				}
				t.Run(fmt.Sprintf("passphrase %v, %s, back by then %v", sealed, at, back), func(t *testing.T) {
					t.Parallel()
					a, b, dir := devices(t, sealed)
					withoutFile(t, dir, "folder", func() {
						if at == "written over" {
							stepsOf(t, b, 2)
						}
						crash := crashes(t, b)
						if at == "another passphrase" {
							must(t, b.s.SetSyncPassphrase("mine-now-pass"))
						} else {
							changesTo(t, b, dir, "debug")
						}
						crash(syncBytes(t, dir))
						if !back {
							reopenAs(t, b)
							stepsOf(t, b, 2)
							if _, ok := goneState(b, dir); !ok || b.s.ConfigSyncStatus().Pending != nil {
								t.Errorf("recorded %v: %+v", ok, b.s.ConfigSyncStatus())
							}
						}
					})
					for _, level := range []string{"warning", "error", "silent"} {
						changesTo(t, a, dir, level)
					}
					if back {
						reopenAs(t, b)
					}
					stepsOf(t, b, 3)
					level := b.s.Settings().LogLevel
					if err := second(b.s.SyncConfigNow(model.SyncDirBoth)); !errors.Is(err, ErrConfigSyncChoice) || b.s.Settings().LogLevel != level || level == "silent" {
						t.Errorf("level %q: %v", level, err)
					}
				})
			}
		}
	}
}

// A passphrase was set or changed here while the file was gone, which is gone once more
// when Lanflow starts: it is written with that, and so it stays.
func TestFileGoneAtTheStart(t *testing.T) {
	opens := func(t *testing.T, dir string) {
		t.Helper()
		if d := readSync(t, dir); d.Encryption == nil {
			t.Error("without a passphrase")
		} else if _, err := d.Encryption.Unlock("mine-now-pass"); err != nil || d.Encryption.MAC == "" {
			t.Errorf("mac %q: %v", d.Encryption.MAC, err)
		}
	}
	for _, sealed := range []bool{false, true} {
		for _, start := range []bool{false, true} {
			for _, first := range []string{"background", "upload", "picked", "no key"} {
				for _, how := range []string{"upload", "picked"} {
					t.Run(fmt.Sprintf("passphrase %v, started without %v, written by %s, %s", sealed, start, first, how), func(t *testing.T) {
						t.Parallel()
						_, b, dir := devices(t, sealed)
						before := syncBytes(t, dir)
						must(t, os.Remove(syncPath(dir)))
						must(t, b.s.SetSyncPassphrase("mine-now-pass"))
						stepsOf(t, b, 2)
						must(t, os.Remove(syncPath(dir)))
						if start {
							reopenAs(t, b)
						}
						switch first {
						case "upload":
							must(t, second(b.s.SyncConfigNow(model.SyncDirPush)))
						case "picked":
							must(t, b.s.SetConfigSync(model.SyncFolder, dir, ""))
						case "no key":
							if !start {
								return
							}
							ks := &flakySecrets{fakeSecrets: b.s.cs.secrets.(*fakeSecrets), gets: map[string]int{syncKeySecret: 1 << 30}, sets: map[string]int{}}
							b.s.cs.secrets = ks
							stepsOf(t, b, 2)
							if _, err := os.Stat(syncPath(dir)); err == nil {
								t.Fatal("written")
							}
							ks.mu.Lock()
							clear(ks.gets)
							ks.mu.Unlock()
							writeNow(b)
						}
						stepsOf(t, b, 2)
						opens(t, dir)
						putsBack(t, dir, before)
						stepsOf(t, b, 3)
						if how == "upload" {
							must(t, second(b.s.SyncConfigNow(model.SyncDirPush)))
						} else {
							must(t, b.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseLocal))
						}
						stepsOf(t, b, 2)
						opens(t, dir)
					})
				}
			}
		}
	}
	// Its key is gone, too: the passphrase is not, and is asked for.
	_, b, dir := bothDevices(t)
	rewritten(t, b, dir)
	must(t, b.s.ForgetSyncPassphrase())
	must(t, os.Remove(syncPath(dir)))
	reopenAs(t, b)
	stepsOf(t, b, 2)
	if d := readSync(t, dir); d.Encryption == nil || !b.s.ConfigSyncStatus().Locked {
		t.Errorf("without a passphrase: %+v", b.s.ConfigSyncStatus())
	}
	must(t, b.s.UnlockSync(sealPass))
}

// The passphrase was turned off here, the file from before has it, and the user picks
// the folder once more before anything has looked at that.
func TestFileBackAndPickedAfterTurningOff(t *testing.T) {
	for _, manual := range []bool{false, true} {
		for _, restart := range []bool{false, true} {
			_, b, dir := bothDevices(t)
			must(t, b.s.SetConfigSyncAuto(!manual))
			before := syncBytes(t, dir)
			must(t, os.Remove(syncPath(dir)))
			must(t, b.s.SetSyncPassphrase(""))
			putsBack(t, dir, before)
			if restart {
				reopenAs(t, b)
			}
			if err := b.s.SetConfigSync(model.SyncFolder, dir, ""); !errors.Is(err, ErrConfigSyncChoice) || b.s.ConfigSyncStatus().Pending == nil || syncBytes(t, dir) != before {
				t.Errorf("by hand %v, restarted %v: %v, %+v", manual, restart, err, b.s.ConfigSyncStatus())
			}
		}
	}
}

// The WebDAV password is entered while writing the file anew fails: it is a change here,
// also once that has worked.
func TestFileBackAfterAPasswordWhileWritingFails(t *testing.T) {
	a, b, dir := bothDevices(t)
	before := rewritten(t, b, dir)
	was, _ := goneState(b, dir)
	must(t, os.Remove(syncPath(dir)))
	undo := b.s.noteWriting(syncPath(dir), "1", syncfile.Doc{Encryption: &syncfile.Encryption{Salt: was.Salt, Seq: 7}}, "", true) // writeChosen, up to the write
	must(t, b.s.SetWebDAVPassword("dav-entered"))
	undo()
	if now, ok := goneState(b, dir); !ok || !now.Changed || now.Hash != was.Hash || now.First != 0 || b.s.writingAt(syncPath(dir)) != "" {
		t.Errorf("recorded %v: %+v", ok, now)
	}
	b.s.markSyncDirty()
	stepsOf(t, b, 2)
	putsBack(t, dir, before)
	for _, level := range []string{"warning", "error", "silent"} {
		changesTo(t, a, dir, level)
	}
	stepsOf(t, b, 3)
	if pw, _ := b.s.loadPassword(); pw != "dav-entered" || !b.s.askedAbout(syncPath(dir)) {
		t.Errorf("it has %q: %+v", pw, b.s.ConfigSyncStatus().Pending)
	}

	// and for real, at any moment of it
	_, b, dir = bothDevices(t)
	rewritten(t, b, dir)
	must(t, os.Remove(syncPath(dir)))
	defer readOnly(t, dir)()
	key := syncPathKey(syncPath(dir))
	for i := range 60 {
		b.s.changeSyncState(func() bool {
			was := b.s.cs.gone[key]
			was.Changed = false
			b.s.cs.gone[key] = was
			return true
		})
		done := make(chan error)
		go func() { done <- second(b.s.SyncConfigNow(model.SyncDirPush)) }()
		time.Sleep(time.Duration(i%30) * 300 * time.Microsecond)
		must(t, b.s.SetWebDAVPassword(fmt.Sprint("dav-", i)))
		if err := <-done; err == nil {
			t.Fatal("written")
		}
		if was, ok := goneState(b, dir); !ok || !was.Changed {
			t.Fatalf("%d: recorded %v: %+v", i, ok, was)
		}
	}
}

// Without the passphrase, a link that is changed here does not get into the file, and
// the file's text stays: that is a change here, and nothing that came from the file.
func TestFileBackAfterALinkWithoutThePassphrase(t *testing.T) {
	const mine = "https://mine.example/new"
	for _, how := range []string{"", "by hand"} {
		a, b, dir := lateDevice(t)
		must(t, b.s.SetConfigSyncAuto(how != "by hand"))
		look := func() {
			t.Helper()
			if how == "by hand" {
				must(t, second(b.s.SyncConfigNow(model.SyncDirBoth)))
			}
			stepsOf(t, b, 2)
		}
		withoutFile(t, dir, "folder", func() {
			look()
			sub, _ := b.store.Get("cafe0001")
			sub.URL = mine
			must(t, second(b.store.Put(sub)))
			b.s.refreshStore(TopicSubs)
			b.s.markSyncDirty()
			look()
		})
		if was, ok := goneState(b, dir); !ok || !was.Changed {
			t.Errorf("%q: recorded %v: %+v", how, ok, was)
		}
		changesTo(t, a, dir, "warning")
		stepsOf(t, b, 2)
		_ = b.s.UnlockSync(sealPass)
		stepsOf(t, b, 3)
		if got := subURL(b, "cafe0001"); got != mine || !b.s.askedAbout(syncPath(dir)) {
			t.Errorf("%q: the link is %q: %+v", how, got, b.s.ConfigSyncStatus().Pending)
		}
	}

	// So where there is no passphrase, and the folder is picked again after sync was off.
	_, b, dir := plainDevices(t)
	addSub(t, b, "cafe0009", "https://b.example/x")
	b.s.markSyncDirty()
	stepsOf(t, b, 2)
	rewritten(t, b, dir)
	must(t, b.s.SetConfigSync(model.SyncOff, "", ""))
	sub, _ := b.store.Get("cafe0009")
	sub.URL = mine
	must(t, second(b.store.Put(sub)))
	b.s.refreshStore(TopicSubs)
	must(t, b.s.SetConfigSync(model.SyncFolder, dir, ""))
	if was, ok := goneState(b, dir); !ok || !was.Changed {
		t.Errorf("recorded %v: %+v", ok, was)
	}
}

// What noteWriting records is on the disk before the file is written.
func TestFileIsRecordedBeforeItIsWritten(t *testing.T) {
	_, b, dir := bothDevices(t)
	rewritten(t, b, dir)
	path := syncPath(dir)
	doc := readSync(t, dir)
	doc.Encryption.Seq = 9
	another := doc
	another.Encryption = &syncfile.Encryption{Salt: "another", Seq: 9}
	saved := func() (goneFile, string) {
		data, err := os.ReadFile(b.s.syncStatePath())
		must(t, err)
		var p syncPersist
		must(t, json.Unmarshal(data, &p))
		return p.Gone[syncPathKey(path)], p.Writing[syncPathKey(path)]
	}
	same := b.s.agreedDigest(path)
	for _, c := range []struct {
		name   string
		doc    syncfile.Doc
		digest string
		first  int
	}{
		{"nothing changed", doc, same, 0},
		{"a setting", doc, "another", 9},
		{"the passphrase", another, same, 9},
		{"the password", doc, same, 9}, // which no digest shows
	} {
		if c.name == "the password" {
			must(t, b.s.SetWebDAVPassword("dav-here"))
		}
		undo := b.s.noteWriting(path, "abc", c.doc, c.digest, false)
		if was, writing := saved(); was.First != c.first || writing != "abc" {
			t.Errorf("%s: %+v, %q", c.name, was, writing)
		}
		undo()
		if was, writing := saved(); was.First != 0 || writing != "" {
			t.Errorf("%s, not written: %+v, %q", c.name, was, writing)
		}
	}
}

// The other device goes on with what was written here and changes it back to what the
// two had before that: it is its change, and does not go unasked. Also where Lanflow was
// killed before it had recorded that it was written.
func TestFileChangedBackThere(t *testing.T) {
	for _, gone := range []bool{true, false} { // before the change here
		for _, crash := range []bool{false, true} {
			for _, here := range []string{"a setting", "a setting, back and again", "a password and a setting"} {
				for _, how := range []string{"background", "sync now", "restarted"} {
					t.Run(fmt.Sprintf("gone %v, killed %v, changed %s, %s", gone, crash, here, how), func(t *testing.T) {
						t.Parallel()
						a, b, dir := bothDevices(t)
						was := b.s.Settings().LogLevel
						if gone {
							rewritten(t, b, dir)
							stepsOf(t, a, 2)
						}
						switch here {
						case "a setting, back and again":
							changesTo(t, b, dir, "debug")
							changesTo(t, b, dir, was)
						case "a password and a setting":
							must(t, b.s.SetWebDAVPassword("dav-here"))
							b.s.markSyncDirty()
							stepsOf(t, b, 2)
						}
						killed := crashes(t, b)
						changesTo(t, b, dir, "debug")
						if crash {
							killed(syncBytes(t, dir))
						}
						stepsOf(t, a, 2)
						if changesTo(t, a, dir, was); here == "a password and a setting" {
							must(t, a.s.SetWebDAVPassword(sealDAV))
							a.s.markSyncDirty()
							stepsOf(t, a, 2)
						}
						file := syncBytes(t, dir)
						if crash || how == "restarted" {
							reopenAs(t, b)
						}
						var err error
						if how == "sync now" {
							err = second(b.s.SyncConfigNow(model.SyncDirBoth))
						}
						stepsOf(t, b, 3)
						asked := b.s.ConfigSyncStatus().Pending != nil
						if asked != (gone || crash) || err != nil && !errors.Is(err, ErrConfigSyncChoice) || fileLevel(t, dir) != was || asked && (syncBytes(t, dir) != file || b.s.Settings().LogLevel != "debug") ||
							!asked && b.s.Settings().LogLevel != was {
							t.Errorf("asked %v, level %q, file %q: %v", asked, b.s.Settings().LogLevel, fileLevel(t, dir), err)
						}
					})
				}
			}
		}
	}
}

// The same, where this device had no key for a while, and the content it has written has
// no number: any file may have been made of that.
func TestFileChangedBackThereAfterOneWithoutNumber(t *testing.T) {
	a, b, dir := bothDevices(t)
	was := b.s.Settings().LogLevel
	rewritten(t, b, dir)
	stepsOf(t, a, 2)
	must(t, b.s.ForgetSyncPassphrase())
	changesTo(t, b, dir, "debug")
	if readSync(t, dir).Encryption.MAC != "" {
		t.Fatal("written with the key")
	}
	must(t, b.s.UnlockSync(sealPass))
	stepsOf(t, a, 2)
	if a.s.ConfigSyncStatus().Pending == nil || a.s.Settings().LogLevel != was {
		t.Fatalf("A: level %q: %+v", a.s.Settings().LogLevel, a.s.ConfigSyncStatus())
	}
	must(t, second(a.s.SyncConfigNow(model.SyncDirPush))) // its own is what the two had
	file := syncBytes(t, dir)
	stepsOf(t, b, 3)
	if syncBytes(t, dir) != file || b.s.Settings().LogLevel != "debug" || b.s.ConfigSyncStatus().Pending == nil {
		t.Errorf("level %q, file %q: %+v", b.s.Settings().LogLevel, fileLevel(t, dir), b.s.ConfigSyncStatus().Pending)
	}
}

// One that is older than that which was gone is let in by the user, and stays as it is.
func TestFileBackAndOlderIsLetIn(t *testing.T) {
	a, b, dir := bothDevices(t)
	old := syncBytes(t, dir)
	changesTo(t, a, dir, "debug")
	stepsOf(t, b, 2)
	rewritten(t, b, dir)
	putsBack(t, dir, old)
	stepsOf(t, b, 2)
	p := b.s.ConfigSyncStatus().Pending
	if p == nil || p.Reason != model.SyncUnverifiedRollback {
		t.Fatalf("%+v", b.s.ConfigSyncStatus())
	}
	must(t, second(b.s.ConfirmSyncFile(p.Hash)))
	must(t, second(b.s.SyncConfigNow(model.SyncDirBoth)))
	stepsOf(t, b, 3)
	if syncBytes(t, dir) != old || b.s.Settings().LogLevel == "debug" || b.s.ConfigSyncStatus().Pending != nil {
		t.Errorf("written %v, level %q: %+v", syncBytes(t, dir) != old, b.s.Settings().LogLevel, b.s.ConfigSyncStatus().Pending)
	}
}

// Lanflow is killed while it loads what the other device has changed, and that is
// changed back there: here it looks as if it had been changed on this device alone.
func TestFileChangedBackThereWhileLoading(t *testing.T) {
	a, b, dir := bothDevices(t)
	was, state := b.s.Settings().LogLevel, []byte(nil)
	must(t, b.s.StartCore())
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
	stepsOf(t, b, 3)
	if syncBytes(t, dir) != file || b.s.ConfigSyncStatus().Pending == nil {
		t.Errorf("level %q, file %q: %+v", b.s.Settings().LogLevel, fileLevel(t, dir), b.s.ConfigSyncStatus().Pending)
	}
}

// The file is another one when this machine is about to write: the same goes for it as
// where the background sees it first.
func TestFileOnlyWrittenOnceMoreBeforeWriting(t *testing.T) {
	for _, there := range []string{"once more", "once more, restarted", "changed"} {
		a, b, dir := bothDevices(t)
		if there == "once more, restarted" {
			reopenAs(t, b)
		}
		if there == "changed" {
			changesTo(t, a, dir, "warning")
		} else {
			must(t, os.Remove(syncPath(dir)))
			stepsOf(t, a, 1)
		}
		file := syncBytes(t, dir)
		setLevel(t, b, "debug")
		b.s.cs.runMu.Lock()
		err := b.s.writeSyncFile(dir)
		b.s.cs.runMu.Unlock()
		if written := syncBytes(t, dir) != file; written != (there != "changed") || (err == nil) != written || written && fileLevel(t, dir) != "debug" {
			t.Errorf("%s: written %v, %v", there, written, err)
		}
	}
}

// The file from before the one that was gone, with the same content: it is older, and
// so none that another device has only written once more.
func TestFileBackAndOlderWithTheSame(t *testing.T) {
	a, b, dir := bothDevices(t)
	old, was := syncBytes(t, dir), a.s.Settings().LogLevel
	changesTo(t, a, dir, "error")
	changesTo(t, a, dir, was)
	stepsOf(t, b, 2)
	rewritten(t, b, dir)
	changesTo(t, b, dir, "debug")
	putsBack(t, dir, old)
	stepsOf(t, b, 3)
	if syncBytes(t, dir) != old || !b.s.askedAbout(syncPath(dir)) || b.s.Settings().LogLevel != "debug" {
		t.Errorf("level %q, file %q: %+v", b.s.Settings().LogLevel, fileLevel(t, dir), b.s.ConfigSyncStatus().Pending)
	}
}

// Meanwhile the other device has set another passphrase and nothing else, and that is
// entered here before anything has looked at the file: it is not the same as before.
func TestFileBackUnderAnotherPassphraseEntered(t *testing.T) {
	a, b, dir := bothDevices(t)
	withoutFile(t, dir, "folder", func() {
		for _, level := range []string{"error", "debug"} {
			changesTo(t, b, dir, level)
		}
	})
	must(t, a.s.SetSyncPassphrase("elsewhere-pass"))
	stepsOf(t, a, 2)
	file := syncBytes(t, dir)
	must(t, b.s.UnlockSync("elsewhere-pass"))
	stepsOf(t, b, 2)
	if syncBytes(t, dir) != file || !b.s.askedAbout(syncPath(dir)) || b.s.Settings().LogLevel != "debug" {
		t.Errorf("level %q, file %q: %+v", b.s.Settings().LogLevel, fileLevel(t, dir), b.s.ConfigSyncStatus().Pending)
	}
}

// The password in the file, or that of this machine, is not known: then nor is it that
// the other device has only written the file once more.
func TestFileOnlyWrittenOnceMoreWithAPasswordNotKnown(t *testing.T) {
	for _, what := range []string{"not opened", "not read"} {
		_, b, dir := bothDevices(t)
		if what == "not opened" { // and this machine has none
			must(t, b.s.SetWebDAVPassword(""))
			must(t, second(b.s.SyncConfigNow(model.SyncDirBoth)))
		}
		doc := readSync(t, dir)
		if n := len(doc.WebDAVPassword); what == "not opened" {
			doc.WebDAVPassword = doc.WebDAVPassword[:n-6] + "AAAA" + doc.WebDAVPassword[n-2:]
		} else { // where that is not read, it is no other than the file's
			doc.WebDAVPassword = ""
		}
		must(t, syncfile.StampDoc(&doc, b.s.sealKey(), doc.Encryption.Seq+1))
		must(t, os.WriteFile(syncPath(dir), syncfile.Encode(doc), 0o600))
		file := syncBytes(t, dir)
		setLevel(t, b, "debug")
		b.s.markSyncDirty()
		if what == "not read" {
			b.s.cs.secrets = &flakySecrets{fakeSecrets: b.s.cs.secrets.(*fakeSecrets), gets: map[string]int{webdavSecretKey: 1 << 30}}
			reopenAs(t, b)
		}
		stepsOf(t, b, 3)
		if syncBytes(t, dir) != file {
			t.Errorf("%s: written: %+v", what, b.s.ConfigSyncStatus())
		}
	}
}

// The user is asked about the file, which was read a while after it had been written, so
// it is known by its time and size. The folder is gone when the answer comes, and this
// machine's is written: once the file is back, those do not make it that one.
func TestFileBackIsReadAgain(t *testing.T) {
	a, b, dir := bothDevices(t)
	setLevel(t, b, "debug")
	b.s.cs.mu.Lock()
	b.s.cs.followed = "" // not in the same second
	b.s.cs.mu.Unlock()
	changesTo(t, a, dir, "warning")
	old := time.Now().Add(-time.Hour)
	must(t, os.Chtimes(syncPath(dir), old, old))
	b.s.markSyncDirty()
	stepsOf(t, b, 2)
	if !b.s.askedAbout(syncPath(dir)) {
		t.Fatal("not asked")
	}
	withoutFile(t, dir, "folder", func() {
		stepsOf(t, b, 1)
		must(t, second(b.s.SyncConfigNow(model.SyncDirPush)))
	})
	stepsOf(t, b, 2)
	if !b.s.askedAbout(syncPath(dir)) || fileLevel(t, dir) != "warning" || b.s.Settings().LogLevel != "debug" {
		t.Errorf("level %q, file %q: %+v", b.s.Settings().LogLevel, fileLevel(t, dir), b.s.ConfigSyncStatus())
	}
}

// This device is still taking what the passphrase opens, and has lost its key by then:
// it stops at that, and goes on with what else is new in the file.
func TestFileIsReadAgainAfterFilling(t *testing.T) {
	a, b, dir := bothDevices(t)
	changesTo(t, a, dir, "warning")
	old := time.Now().Add(-time.Hour)
	must(t, os.Chtimes(syncPath(dir), old, old))
	b.s.noteFilling(syncPath(dir), true)
	b.s.deleteStoredKey()
	stepsOf(t, b, 3)
	if st := b.s.ConfigSyncStatus(); st.Pending == nil || b.s.filling(syncPath(dir)) {
		t.Errorf("%+v", st)
	}
}
