package app

import (
	"cmp"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"lanflow/internal/model"
	"lanflow/internal/syncfile"
)

// What a sync folder that could not be read is taken up with: whatever comes
// in between, a change of this side's is never replaced without a question.

func syncPath(dir string) string { return filepath.Join(dir, syncfile.FileName) }

// isStopped reports whether the folder is still one to take up, in
// sync-state.json.
func isStopped(t *testing.T, h *harness, dir string) bool {
	t.Helper()
	data, err := os.ReadFile(h.s.syncStatePath())
	must(t, err)
	var p struct{ Stopped map[string]bool }
	must(t, json.Unmarshal(data, &p))
	return p.Stopped[syncPathKey(syncPath(dir))]
}

// asksWithout: h asks which side counts, and neither has moved.
func asksWithout(t *testing.T, h *harness, dir, here, file string) {
	t.Helper()
	st := h.s.ConfigSyncStatus()
	if got := h.s.Settings().LogLevel; got != here {
		t.Errorf("this side is %q, want %q", got, here)
	}
	if file != "" && syncBytes(t, dir) != file {
		t.Error("the file was written")
	}
	if st.Pending == nil || !h.s.askedAbout(syncPath(dir)) {
		t.Errorf("not asked: pending %+v, state %s %q", st.Pending, st.State, st.Error)
	}
}

// takeUp are the ways a denied folder comes to be read again.
var takeUp = map[string]func(t *testing.T, h *harness, dir string){
	"picked again": func(_ *testing.T, h *harness, dir string) { _ = h.s.SetConfigSync(model.SyncFolder, dir, "") },
	"window":       func(_ *testing.T, h *harness, _ string) { h.s.recheckPermissions() },
	"sync now":     func(_ *testing.T, h *harness, _ string) { _, _ = h.s.SyncConfigNow(model.SyncDirBoth) },
	"restart":      func(t *testing.T, h *harness, _ string) { reopenAs(t, h) },
}

// The folder can be read again, but its file cannot be judged yet. That is no
// conclusion: once it can, both sides count, not the file alone.
func TestSyncResumeWaitsForTheFile(t *testing.T) {
	hinder := map[string]func(t *testing.T, h *harness, dir string) (undo func()){
		"not downloaded": func(t *testing.T, _ *harness, dir string) func() {
			ph := filepath.Join(dir, syncfile.PlaceholderName(syncfile.FileName))
			must(t, os.Rename(syncPath(dir), ph))
			return func() { must(t, os.Rename(ph, syncPath(dir))) }
		},
		"key not read": func(_ *testing.T, h *harness, _ string) func() {
			forgetSeal(h)
			ks := h.s.cs.secrets.(*fakeSecrets)
			h.s.cs.secrets = &flakySecrets{fakeSecrets: ks, gets: map[string]int{syncKeySecret: 1 << 30}, sets: map[string]int{}}
			return func() { h.s.cs.secrets = ks; h.s.retrySecrets() }
		},
		"file not read": func(t *testing.T, _ *harness, dir string) func() {
			if runtime.GOOS == "windows" || os.Getuid() == 0 {
				t.Skip("no file that cannot be read")
			}
			must(t, os.Chmod(syncPath(dir), 0))
			return func() { must(t, os.Chmod(syncPath(dir), 0o600)) }
		},
	}
	for why, hind := range hinder {
		for how, take := range takeUp {
			t.Run(why+", "+how, func(t *testing.T) {
				h, dir, allow, change := deniedDevice(t, true, false)
				h.s.cs.download = func(string) error { return nil }
				setLevel(t, h, "debug")
				change("warning")
				file := syncBytes(t, dir)
				allow()
				undo := hind(t, h, dir)
				take(t, h, dir)
				step(h)
				if h.s.ConfigSyncStatus().Denied || !isStopped(t, h, dir) {
					t.Fatalf("before it can be judged: %+v, stopped %v", h.s.ConfigSyncStatus(), isStopped(t, h, dir))
				}
				reopenAs(t, h) // and for as long as it takes
				step(h)
				undo()
				h.s.retrySecrets()
				step(h)
				asksWithout(t, h, dir, "debug", file)
				if isStopped(t, h, dir) {
					t.Error("asked, and still to be taken up")
				}
			})
		}
	}
}

// Allowed in the system settings, which may have Lanflow opened again: the
// first look after the start goes by the same rules, whichever side changed.
func TestSyncResumeAfterRestart(t *testing.T) {
	for _, sealed := range []bool{true, false} {
		for _, c := range []struct{ name, here, there string }{
			{"nothing changed", "", ""},
			{"changed here", "debug", ""},
			{"changed there", "", "warning"},
			{"both", "debug", "warning"},
		} {
			t.Run(c.name+map[bool]string{true: ", sealed"}[sealed], func(t *testing.T) {
				h, dir, allow, change := deniedDevice(t, sealed, false)
				want := h.s.Settings().LogLevel
				if c.here != "" {
					setLevel(t, h, c.here)
				}
				reopenAs(t, h)
				step(h) // still denied
				if c.there != "" {
					change(c.there)
				}
				file := syncBytes(t, dir)
				allow()
				reopenAs(t, h)
				step(h)
				step(h)
				switch {
				case c.here != "" && c.there != "":
					asksWithout(t, h, dir, c.here, file)
				case c.there != "" && !sealed:
					st := h.s.ConfigSyncStatus()
					if st.Pending == nil || st.Pending.Reason != model.SyncUnverifiedUnsigned || h.s.Settings().LogLevel != want || syncBytes(t, dir) != file {
						t.Errorf("not verified: %+v, here %q", st.Pending, h.s.Settings().LogLevel)
					}
				default:
					if c.here+c.there != "" {
						want = c.here + c.there
					}
					here, there := h.s.Settings().LogLevel, readSync(t, dir).Settings.LogLevel
					if st := h.s.ConfigSyncStatus(); here != want || there != want || st.Pending != nil || st.State != model.SyncStateOK {
						t.Errorf("here %q, there %q, want %q; %+v", here, there, want, st)
					}
				}
				if isStopped(t, h, dir) {
					t.Error("judged, and still to be taken up")
				}
			})
		}
	}
}

// Nothing changed, also not the file's time: it is looked at all the same, and
// the folder is as any other at once.
func TestSyncResumeOfAnUnchangedFile(t *testing.T) {
	h, _, dir := syncHarness(t)
	must(t, h.s.SetConfigSync(model.SyncFolder, dir, ""))
	old := time.Now().Add(-time.Hour)
	must(t, os.Chtimes(syncPath(dir), old, old))
	step(h)
	syncReadDir = func(d string) ([]os.DirEntry, error) {
		return nil, &fs.PathError{Op: "open", Path: d, Err: fs.ErrPermission}
	}
	t.Cleanup(func() { syncReadDir = os.ReadDir })
	step(h)
	if !isStopped(t, h, dir) {
		t.Fatal("not stopped")
	}
	syncReadDir = os.ReadDir
	h.s.recheckPermissions()
	h.s.cs.mu.Lock()
	h.s.cs.dirty = false
	h.s.cs.mu.Unlock()
	step(h)
	if isStopped(t, h, dir) {
		t.Error("still to be taken up")
	}
}

// Neither side changed, but the file is not as this machine writes it (a link
// in it as it is): sync goes on, and rewrites it. With automatic sync off it
// is the data step that finds the folder denied.
func TestSyncResumeRewritesTheFile(t *testing.T) {
	h, _, dir := syncHarness(t)
	must(t, h.s.SetConfigSync(model.SyncFolder, dir, ""))
	step(h)
	must(t, h.s.SetConfigSyncAuto(false))
	const link = "https://c.example/sub?token=PLAIN"
	writeExternal(t, dir, func(d *syncfile.Doc) { d.Subscriptions[0].URL = link })
	must(t, second(h.s.SyncConfigNow(model.SyncDirPull)))
	syncReadDir = func(d string) ([]os.DirEntry, error) {
		return nil, &fs.PathError{Op: "open", Path: d, Err: fs.ErrPermission}
	}
	t.Cleanup(func() { syncReadDir = os.ReadDir })
	h.s.dataSyncStep(false)
	if !isStopped(t, h, dir) {
		t.Fatal("not stopped")
	}
	syncReadDir = os.ReadDir
	must(t, h.s.SetConfigSyncAuto(true))
	h.s.recheckPermissions()
	step(h)
	if got := readSync(t, dir).Subscriptions[0]; got.URL != syncfile.SubscriptionRef(got.ID) || subURL(h, got.ID) != link {
		t.Errorf("the file has %q, this side %q", got.URL, subURL(h, got.ID))
	}
	if st := h.s.ConfigSyncStatus(); st.Pending != nil || isStopped(t, h, dir) {
		t.Errorf("status %+v, stopped %v", st, isStopped(t, h, dir))
	}
}

// A change of the file's that does not load is no conclusion either: what is
// changed here while it waits for its retry is asked about, not replaced.
func TestSyncResumeOfARefusedFile(t *testing.T) {
	h, dir, allow, change := deniedDevice(t, true, false)
	change("warning")
	file := syncBytes(t, dir)
	allow()
	setSyncPort(t, h, true)
	h.s.recheckPermissions()
	step(h)
	if held, ok := h.s.syncHeld(syncPath(dir)); !ok || held.retryAt.IsZero() || !isStopped(t, h, dir) {
		t.Fatalf("held %+v %v, stopped %v", held, ok, isStopped(t, h, dir))
	}
	setSyncPort(t, h, false)
	setLevel(t, h, "debug")
	h.s.retrySecrets() // the retry is due
	step(h)
	asksWithout(t, h, dir, "debug", file)
}

// setSyncPort has the check of a loaded configuration fail, or pass.
func setSyncPort(t *testing.T, h *harness, fail bool) {
	t.Helper()
	h.core.mu.Lock()
	defer h.core.mu.Unlock()
	h.core.validateErr = nil
	if fail {
		h.core.validateErr = errors.New("refused")
	}
}

// Not known whether this side changed (secret.key cannot be read, or nothing
// was recorded), a change of the file's is asked about.
func TestSyncResumeAsksWhenNotKnown(t *testing.T) {
	for name, forget := range map[string]func(t *testing.T, h *harness, dir string){
		"nothing recorded": func(t *testing.T, h *harness, dir string) {
			h.s.changeSyncState(func() bool { delete(h.s.cs.agreed, syncPathKey(syncPath(dir))); return true })
		},
		"no key": func(t *testing.T, h *harness, _ string) {
			must(t, os.WriteFile(filepath.Join(h.s.opt.DataDir, installKeyFile), []byte("short"), 0o600))
		},
	} {
		for how, take := range takeUp {
			t.Run(name+", "+how, func(t *testing.T) {
				h, dir, allow, change := deniedDevice(t, true, false)
				here := h.s.Settings().LogLevel
				change("warning")
				file := syncBytes(t, dir)
				forget(t, h, dir)
				allow()
				take(t, h, dir)
				step(h)
				asksWithout(t, h, dir, here, file)
			})
		}
	}
}

// With automatic sync off a folder that can be read again is not taken up by
// itself, also after a restart; asked for, the sync goes by the same rules.
func TestSyncResumeByHand(t *testing.T) {
	h, dir, allow, change := deniedDevice(t, true, false)
	must(t, h.s.SetConfigSyncAuto(false))
	setLevel(t, h, "debug")
	change("warning")
	file := syncBytes(t, dir)
	allow()
	h.s.recheckPermissions()
	for range 2 {
		step(h)
		st := h.s.ConfigSyncStatus()
		if st.Denied || st.Pending != nil || h.s.Settings().LogLevel != "debug" || syncBytes(t, dir) != file || !isStopped(t, h, dir) {
			t.Fatalf("by itself: %+v, here %q", st, h.s.Settings().LogLevel)
		}
		reopenAs(t, h)
	}
	if _, err := h.s.SyncConfigNow(model.SyncDirBoth); !errors.Is(err, ErrConfigSyncChoice) {
		t.Fatalf("sync now: %v", err)
	}
	asksWithout(t, h, dir, "debug", file)
}

// Unlocking brings the secrets that only the file has, and asks where both sides
// changed while the folder could not be read.
func TestSyncResumeByUnlocking(t *testing.T) {
	for _, c := range []struct{ name, here, there string }{
		{"nothing changed", "", ""},
		{"changed here", "debug", ""},
		{"changed there", "", "warning"},
		{"both", "debug", "warning"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, dir, allow, change := deniedDevice(t, true, false)
			want := h.s.Settings().LogLevel
			must(t, h.s.SetConfigSyncAuto(false))
			must(t, h.s.ForgetSyncPassphrase())
			if c.here != "" {
				setLevel(t, h, c.here)
			}
			if c.there != "" {
				change(c.there)
			}
			file := syncBytes(t, dir)
			allow()
			h.s.recheckPermissions()
			// Its link is only in the file, as on a device that was locked
			// from the start.
			sub, _ := h.store.Get("cafe0001")
			sub.URL = ""
			_, err := h.store.Put(sub)
			must(t, err)
			must(t, h.s.cs.secrets.Delete(syncfile.SubscriptionKey(sub.ID)))
			h.s.refreshStore(TopicSubs)
			if c.here == "" {
				h.s.noteAgreed(syncPath(dir), h.s.localDigest(), h.s.cs.davSaves.Load())
				h.s.noteStopped(dir)
			}
			must(t, h.s.UnlockSync(sealPass))
			if c.here != "" && c.there != "" {
				asksWithout(t, h, dir, "debug", file)
				return
			}
			if got := subURL(h, sub.ID); got != sealLink {
				t.Errorf("the link is %q", got)
			}
			// By hand, the rest is the user's to upload or to load.
			if syncBytes(t, dir) != file || h.s.Settings().LogLevel != cmp.Or(c.here, want) {
				t.Errorf("not left as it was: here %q, there %q", h.s.Settings().LogLevel, fileLevel(t, dir))
			}
			must(t, second(h.s.SyncConfigNow(model.SyncDirBoth)))
			want = cmp.Or(c.here+c.there, want)
			here, there := h.s.Settings().LogLevel, fileLevel(t, dir)
			if here != want || there != want || h.s.ConfigSyncStatus().Pending != nil {
				t.Errorf("here %q, there %q, want %q", here, there, want)
			}
		})
	}
}

// The user picks another folder while the old one is looked at again: the one
// left behind is neither written nor loaded.
func TestSyncFolderLeftBehind(t *testing.T) {
	for name, there := range map[string]string{"changed here": "", "changed there": "warning"} {
		t.Run(name, func(t *testing.T) {
			h, dir, _, change := deniedDevice(t, true, false)
			if there != "" {
				change(there)
			} else {
				setLevel(t, h, "debug")
			}
			here, file, other := h.s.Settings().LogLevel, syncBytes(t, dir), t.TempDir()
			picked := make(chan error, 1)
			once := false
			syncReadDir = func(d string) ([]os.DirEntry, error) {
				if d == dir && !once { // allowed just now
					once = true
					go func() { picked <- h.s.SetConfigSync(model.SyncFolder, other, "") }()
					select { // before the reading is over, when it can be
					case err := <-picked:
						picked <- err
					case <-time.After(200 * time.Millisecond):
					}
				}
				return os.ReadDir(d)
			}
			h.s.retrySyncDenied()
			must(t, <-picked)
			step(h)
			if h.s.Settings().Sync.Dir != other {
				t.Fatal("not the folder picked")
			}
			if syncBytes(t, dir) != file {
				t.Error("the folder left behind was written")
			}
			if got := h.s.Settings().LogLevel; got != here || readSync(t, other).Settings.LogLevel != here {
				t.Errorf("loaded from the folder left behind: %q", got)
			}
		})
	}
}

// Another device writes the file while this side's change is about to go over
// it: the new version is not replaced.
func TestSyncResumeOverANewVersion(t *testing.T) {
	h, dir, allow, change := deniedDevice(t, true, false)
	sub, _ := h.store.Get("cafe0001")
	sub.URL = newValues.link // stored in the keychain before the file is written
	must(t, h.s.EditSubscription(sub))
	allow()
	hk := &onSecret{fakeSecrets: h.s.cs.secrets.(*fakeSecrets), key: syncfile.SubscriptionKey("cafe0001"), then: func() { change("warning") }}
	h.s.cs.secrets = hk
	if err := h.s.SetConfigSync(model.SyncFolder, dir, ""); !errors.Is(err, ErrConfigSyncChoice) {
		t.Fatalf("picked again: %v", err)
	}
	if hk.then != nil {
		t.Fatal("no new version came")
	}
	if got := readSync(t, dir).Settings.LogLevel; got != "warning" || subURL(h, "cafe0001") != newValues.link {
		t.Errorf("the file has %q, this side %q", got, subURL(h, "cafe0001"))
	}
	asksWithout(t, h, dir, h.s.Settings().LogLevel, "")
}

// onSecret calls then once, as key is written.
type onSecret struct {
	*fakeSecrets
	key  string
	then func()
}

func (o *onSecret) Set(key string, value []byte) error {
	if f := o.then; f != nil && key == o.key {
		o.then = nil
		f()
	}
	return o.fakeSecrets.Set(key, value)
}

// A WebDAV password entered here goes through the sealed file too: the one of
// a file changed there does not take its place unasked.
func TestSyncResumeKeepsTheWebDAVPassword(t *testing.T) {
	for _, restarted := range []bool{false, true} {
		h, dir, allow, change := deniedDevice(t, true, restarted)
		must(t, h.s.SetWebDAVPassword("dav-entered"))
		change("warning")
		file := syncBytes(t, dir)
		here := h.s.Settings().LogLevel
		allow()
		reopenAs(t, h)
		step(h)
		asksWithout(t, h, dir, here, file)
		if pw, err := h.s.loadPassword(); pw != "dav-entered" {
			t.Errorf("restarted %v: the password is %q, %v", restarted, pw, err)
		}
	}
}

// Writing over the file may fail while the folder can be read: it is tried
// again later, not every second, and until it worked nothing is settled.
func TestSyncResumeWriteFails(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("no folder that cannot be written")
	}
	h, dir, allow, change := deniedDevice(t, true, false)
	setLevel(t, h, "debug")
	allow()
	must(t, os.Chmod(dir, 0o500))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	h.s.recheckPermissions()
	step(h)
	waits := h.s.writeWaits(syncPath(dir), syncfile.Look(dir), time.Now())
	if st := h.s.ConfigSyncStatus(); !waits || st.State != model.SyncStateError || !isStopped(t, h, dir) {
		t.Fatalf("waits %v, status %+v, stopped %v", waits, st, isStopped(t, h, dir))
	}
	must(t, os.Chmod(dir, 0o700))
	h.s.retrySecrets() // the retry is due
	step(h)
	if st := h.s.ConfigSyncStatus(); readSync(t, dir).Settings.LogLevel != "debug" || st.State != model.SyncStateOK || st.Error != "" || isStopped(t, h, dir) {
		t.Fatalf("written later: %+v", st)
	}
	change("warning") // the other device loads this side's first
	change("warning")
	step(h)
	if got := h.s.Settings().LogLevel; got != "warning" {
		t.Errorf("loaded afterwards: %q", got)
	}
}

// Which of its folders iCloud sync uses depends on what can be read of them:
// denied and allowed again it may be another one, and is taken up all the same.
func TestSyncResumeICloudInAnotherFolder(t *testing.T) {
	h, _, _ := syncHarness(t)
	container := syncfile.ICloudContainerDir(h.s.cs.home)
	must(t, os.MkdirAll(syncfile.ICloudDrive(h.s.cs.home), 0o700))
	must(t, os.MkdirAll(container, 0o700))
	must(t, os.WriteFile(syncPath(container), syncfile.Encode(buildDoc(h.s.snapshotLocal(), linksKeychain)), 0o600))
	h.s.LookForICloud()
	must(t, h.s.SetConfigSync(model.SyncICloud, "", ""))
	must(t, h.s.SetSyncPassphrase(sealPass))
	step(h)
	if h.s.ConfigSyncStatus().Dir != container {
		t.Fatalf("syncs with %q", h.s.ConfigSyncStatus().Dir)
	}
	// Denied, its file is not seen, so the other one is taken for it.
	away := filepath.Join(t.TempDir(), "away")
	must(t, os.Rename(syncPath(container), away))
	syncReadDir = func(d string) ([]os.DirEntry, error) {
		return nil, &fs.PathError{Op: "open", Path: d, Err: fs.ErrPermission}
	}
	t.Cleanup(func() { syncReadDir = os.ReadDir })
	reopenAs(t, h)
	step(h)
	if st := h.s.ConfigSyncStatus(); !st.Denied || st.Dir == container {
		t.Fatalf("status %+v", st)
	}
	setLevel(t, h, "debug")
	doc := func() syncfile.Doc { d := readDoc(t, away); d.Settings.LogLevel = "warning"; return d }()
	key, err := h.s.keyFor(doc)
	must(t, err)
	must(t, syncfile.StampDoc(&doc, key.key, doc.Encryption.Seq+1))
	must(t, os.WriteFile(syncPath(container), syncfile.Encode(doc), 0o600))
	syncReadDir = os.ReadDir
	reopenAs(t, h)
	step(h)
	step(h)
	if st := h.s.ConfigSyncStatus(); st.Dir != container {
		t.Fatalf("syncs with %q", st.Dir)
	}
	asksWithout(t, h, container, "debug", "")
}

// asked is a device that asks which side counts, both changed: this side has
// "debug", the file "warning".
func asked(t *testing.T) (h *harness, dir string, change func(string)) {
	t.Helper()
	h, dir, allow, change := deniedDevice(t, true, true)
	setLevel(t, h, "debug")
	change("warning")
	allow()
	h.s.recheckPermissions()
	step(h)
	asksWithout(t, h, dir, "debug", "")
	return h, dir, change
}

// Every way out of a question ends it, what was chosen stands on both sides,
// and sync goes on.
func TestSyncQuestionEnds(t *testing.T) {
	for name, c := range map[string]struct {
		do   func(t *testing.T, h *harness, dir string) error
		want string
	}{
		"use the file": {func(_ *testing.T, h *harness, dir string) error {
			return h.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseFile)
		}, "warning"},
		"use this side": {func(_ *testing.T, h *harness, dir string) error {
			return h.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseLocal)
		}, "debug"},
		"pull": {func(_ *testing.T, h *harness, _ string) error { return second(h.s.SyncConfigNow(model.SyncDirPull)) }, "warning"},
		"push": {func(_ *testing.T, h *harness, _ string) error { return second(h.s.SyncConfigNow(model.SyncDirPush)) }, "debug"},
		"load": {func(_ *testing.T, h *harness, _ string) error {
			return second(h.s.ConfirmSyncFile(h.s.ConfigSyncStatus().Pending.Hash))
		}, "warning"},
		"apply": {func(_ *testing.T, h *harness, _ string) error { return second(h.s.ApplyConfigFile("", false)) }, "warning"},
		"off and on": {func(_ *testing.T, h *harness, dir string) error {
			if err := h.s.SetConfigSync(model.SyncOff, "", ""); err != nil {
				return err
			}
			return h.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseLocal)
		}, "debug"},
		"elsewhere and back": {func(t *testing.T, h *harness, dir string) error {
			if err := h.s.SetConfigSync(model.SyncFolder, t.TempDir(), ""); err != nil {
				return err
			}
			step(h)
			if h.s.ConfigSyncStatus().Pending != nil {
				return errors.New("asked about another folder")
			}
			return h.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseFile)
		}, "warning"},
		"a conflict copy": {func(t *testing.T, h *harness, dir string) error {
			doc := readSync(t, dir)
			doc.Settings.LogLevel = "error"
			must(t, os.WriteFile(filepath.Join(dir, "lanflow 2.yaml"), syncfile.Encode(doc), 0o600))
			return h.s.ResolveConfigConflict("lanflow 2.yaml", true)
		}, "error"},
	} {
		t.Run(name, func(t *testing.T) {
			h, dir, change := asked(t)
			must(t, c.do(t, h, dir))
			for range 2 {
				markDirty(h)
				step(h)
			}
			if st := h.s.ConfigSyncStatus(); st.Pending != nil || st.Error != "" || h.s.askedAbout(syncPath(dir)) {
				t.Errorf("status %+v, asked %v", st, h.s.askedAbout(syncPath(dir)))
			}
			if here, there := h.s.Settings().LogLevel, readSync(t, dir).Settings.LogLevel; here != c.want || there != c.want {
				t.Errorf("here %q, there %q, want %q", here, there, c.want)
			}
			if h.s.agreedDigest(syncPath(dir)) != h.s.localDigest() {
				t.Error("what both sides had is not what they have")
			}
			change("silent") // the other device loads this side's first
			change("silent")
			step(h)
			if got := h.s.Settings().LogLevel; got != "silent" {
				t.Errorf("sync does not go on: %q, %+v", got, h.s.ConfigSyncStatus())
			}
		})
	}
}

// Nothing but the choice ends it: not a write that failed, the file gone, a
// conflict copy moved away, a new passphrase or the folder denied again, and
// not a restart after any of them.
func TestSyncQuestionStands(t *testing.T) {
	stands := func(t *testing.T, h *harness, dir, file string) {
		t.Helper()
		for range 2 {
			markDirty(h)
			step(h)
			asksWithout(t, h, dir, "debug", file)
			reopenAs(t, h)
		}
	}
	t.Run("the write fails", func(t *testing.T) {
		if runtime.GOOS == "windows" || os.Getuid() == 0 {
			t.Skip("no folder that cannot be written")
		}
		h, dir, _ := asked(t)
		file := syncBytes(t, dir)
		must(t, os.Chmod(dir, 0o500))
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
		_ = h.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseLocal)
		must(t, os.Chmod(dir, 0o700))
		stands(t, h, dir, file)
	})
	t.Run("the file is gone", func(t *testing.T) {
		h, dir, _ := asked(t)
		file := syncBytes(t, dir)
		must(t, os.Remove(syncPath(dir)))
		for range 2 {
			markDirty(h)
			step(h)
			if _, err := os.Stat(syncPath(dir)); err == nil {
				t.Fatal("written without a choice")
			}
			asksWithout(t, h, dir, "debug", "")
			reopenAs(t, h)
		}
		must(t, os.WriteFile(syncPath(dir), []byte(file), 0o600)) // and back
		stands(t, h, dir, file)
		must(t, os.Remove(syncPath(dir)))
		must(t, second(h.s.SyncConfigNow(model.SyncDirPush)))
		if readSync(t, dir).Settings.LogLevel != "debug" || h.s.askedAbout(syncPath(dir)) || h.s.ConfigSyncStatus().Pending != nil {
			t.Error("chosen, and not over")
		}
	})
	t.Run("a copy is moved away", func(t *testing.T) {
		h, _, dir := syncHarness(t)
		must(t, h.s.SetConfigSync(model.SyncFolder, dir, ""))
		step(h)
		setLevel(t, h, "debug")
		file := syncBytes(t, dir)
		if err := h.s.SetConfigSync(model.SyncFolder, dir, ""); !errors.Is(err, ErrConfigSyncChoice) {
			t.Fatal(err)
		}
		must(t, os.WriteFile(filepath.Join(dir, "lanflow 2.yaml"), []byte(file), 0o600))
		must(t, h.s.ResolveConfigConflict("lanflow 2.yaml", false))
		stands(t, h, dir, file)
	})
	t.Run("a new passphrase", func(t *testing.T) {
		h, dir, _ := asked(t)
		file := syncBytes(t, dir)
		must(t, h.s.SetConfigSyncAuto(false))
		reopenAs(t, h) // not shown yet
		if err := h.s.SetSyncPassphrase(sealPass2); !errors.Is(err, ErrSyncHeld) {
			t.Fatalf("err = %v", err)
		}
		must(t, h.s.SetConfigSyncAuto(true))
		stands(t, h, dir, file)
	})
	t.Run("denied again", func(t *testing.T) {
		h, dir, _ := asked(t)
		file := syncBytes(t, dir)
		read := syncReadDir
		syncReadDir = func(d string) ([]os.DirEntry, error) {
			return nil, &fs.PathError{Op: "open", Path: d, Err: fs.ErrPermission}
		}
		step(h)
		syncReadDir = read
		h.s.recheckPermissions()
		if err := h.s.SetConfigSync(model.SyncFolder, dir, ""); !errors.Is(err, ErrConfigSyncChoice) {
			t.Fatalf("picked again: %v", err)
		}
		stands(t, h, dir, file)
	})
}

// Asked about a file that is this machine's own last one (the folder picked
// again with changes not written yet), it is not written over either.
func TestAskedAboutItsOwnFile(t *testing.T) {
	for _, how := range []string{"at once", "read again", "restart", "denied and picked again"} {
		t.Run(how, func(t *testing.T) {
			h, _, dir := syncHarness(t)
			must(t, h.s.SetConfigSync(model.SyncFolder, dir, ""))
			step(h)
			must(t, h.s.SetConfigSyncAuto(false))
			setLevel(t, h, "debug")
			file := syncBytes(t, dir)
			if err := h.s.SetConfigSync(model.SyncFolder, dir, ""); !errors.Is(err, ErrConfigSyncChoice) {
				t.Fatal(err)
			}
			must(t, h.s.SetConfigSyncAuto(true))
			switch how {
			case "read again":
				h.s.cs.mu.Lock()
				h.s.cs.readAt = h.s.cs.readAt.Add(-2 * syncRecheck)
				h.s.cs.mu.Unlock()
			case "restart":
				reopenAs(t, h)
			case "denied and picked again":
				syncReadDir = func(d string) ([]os.DirEntry, error) {
					return nil, &fs.PathError{Op: "open", Path: d, Err: fs.ErrPermission}
				}
				t.Cleanup(func() { syncReadDir = os.ReadDir })
				step(h)
				syncReadDir = os.ReadDir
				if err := h.s.SetConfigSync(model.SyncFolder, dir, ""); !errors.Is(err, ErrConfigSyncChoice) {
					t.Fatal(err)
				}
			}
			for range 2 {
				markDirty(h)
				step(h)
				asksWithout(t, h, dir, "debug", file)
			}
		})
	}
}

// With automatic sync off, a question left open is shown again after a
// restart, by the loop, and nothing moves for it. Not while the folder may not
// be read.
func TestAskedAgainAfterRestartByHand(t *testing.T) {
	h, _, dir := syncHarness(t)
	must(t, h.s.SetConfigSync(model.SyncFolder, dir, ""))
	step(h)
	must(t, h.s.SetConfigSyncAuto(false))
	setLevel(t, h, "debug")
	writeExternal(t, dir, func(d *syncfile.Doc) { d.Settings.LogLevel = "warning" })
	if _, err := h.s.SyncConfigNow(model.SyncDirBoth); !errors.Is(err, ErrConfigSyncChoice) {
		t.Fatal(err)
	}
	file := syncBytes(t, dir)
	reopenAs(t, h)
	syncReadDir = func(d string) ([]os.DirEntry, error) {
		return nil, &fs.PathError{Op: "open", Path: d, Err: fs.ErrPermission}
	}
	t.Cleanup(func() { syncReadDir = os.ReadDir })
	step(h)
	if st := h.s.ConfigSyncStatus(); !st.Denied || st.Pending != nil {
		t.Fatalf("denied: %+v", st)
	}
	syncReadDir = os.ReadDir
	reopenAs(t, h)
	h.s.cs.paused.Store(false)
	h.s.goBackground(h.s.configSyncLoop)
	waitFor(func() bool { return h.s.ConfigSyncStatus().Pending != nil })
	asksWithout(t, h, dir, "debug", file)
}

// What is changed here while the keychain stores what a file brought, which
// may wait for the user, is not in what both sides had: the next change of the
// file's is asked about.
func TestChangedHereWhileLoading(t *testing.T) {
	for name, load := range map[string]func(b *harness, dir string) error{
		"pull": func(b *harness, _ string) error { return second(b.s.SyncConfigNow(model.SyncDirPull)) },
		"both": func(b *harness, _ string) error { return second(b.s.SyncConfigNow(model.SyncDirBoth)) },
		"use the file": func(b *harness, dir string) error {
			return b.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseFile)
		},
		"apply": func(b *harness, _ string) error { return second(b.s.ApplyConfigFile("", false)) },
		"background": func(b *harness, _ string) error {
			must(t, b.s.SetConfigSyncAuto(true))
			time.Sleep(2 * time.Millisecond)
			b.s.syncStep()
			time.Sleep(2 * time.Millisecond)
			b.s.cs.mu.Lock()
			b.s.cs.changedAt = time.Time{}
			b.s.cs.mu.Unlock()
			if b.s.Settings().LogLevel != "debug" {
				b.s.syncStep()
			}
			return b.s.SetConfigSyncAuto(false)
		},
	} {
		t.Run(name, func(t *testing.T) {
			a, _, dir := sealedDevice(t)
			b, ks := secondDevice(t, dir)
			must(t, b.s.UnlockSync(sealPass))
			step(b)
			step(a)
			must(t, b.s.SetConfigSyncAuto(false))
			must(t, a.s.SetWebDAVPassword("dav-2"))
			markDirty(a)
			step(a)
			hk := &onSecret{fakeSecrets: ks, key: webdavSecretKey, then: func() { setLevel(t, b, "debug") }}
			b.s.cs.secrets = hk
			must(t, load(b, dir))
			if hk.then != nil {
				t.Fatal("nothing was stored")
			}
			agreed, now := b.s.agreedDigest(syncPath(dir)), b.s.localDigest()
			if readSync(t, dir).Settings.LogLevel == "debug" { // written at once: one again
				if agreed != now {
					t.Error("written, and not what both sides have")
				}
				return
			}
			if agreed == now {
				t.Error("the change counts as what both sides had")
			}
			if name == "pull" && !b.s.ConfigSyncStatus().PendingLocal {
				t.Error("does not say that a change waits")
			}
			setLevel(t, a, "warning")
			step(a)
			if _, err := b.s.SyncConfigNow(model.SyncDirBoth); !errors.Is(err, ErrConfigSyncChoice) || b.s.Settings().LogLevel != "debug" {
				t.Errorf("both changed: %v, here %q", err, b.s.Settings().LogLevel)
			}
		})
	}
}

// What a load leaves here is what is recorded, whatever the file has and in
// whatever order: else every sync after it would ask.
func TestAgreedAfterLoading(t *testing.T) {
	h, _, dir := syncHarness(t)
	must(t, h.s.SetConfigSync(model.SyncFolder, dir, ""))
	step(h)
	must(t, h.s.SetConfigSyncAuto(false))
	writeExternal(t, dir, func(d *syncfile.Doc) {
		d.Settings.LogLevel = "warning"
		d.Overrides = append(d.Overrides, syncfile.Override{ID: "0a0b0c0d", Name: " 覆写 ", Enabled: true, Type: model.OverrideYAML, Text: "mode: rule\n"})
		d.CustomRules = append(d.CustomRules, syncfile.Rule{Type: "DOMAIN-SUFFIX", Payload: "a.example", Target: "DIRECT"})
		d.ManualNodes = append(d.ManualNodes, syncfile.ManualNode{ID: "0a0b0c0e", Name: "N1", Type: model.ProxyTypeTrojan, Server: "n.example.com", Port: 443, Password: "pw"})
		d.Subscriptions = append([]syncfile.Subscription{{ID: "0a0b0c0f", Name: "新的", URL: "https://b.example/sub", AutoUpdateHours: 5, Overrides: []string{"0a0b0c0d"}}}, d.Subscriptions...)
	})
	must(t, second(h.s.SyncConfigNow(model.SyncDirPull)))
	if len(h.store.ManualNodes()) != 1 || len(h.store.List()) < 2 {
		t.Fatal("not loaded")
	}
	if h.s.agreedDigest(syncPath(dir)) != h.s.localDigest() || h.s.ConfigSyncStatus().PendingLocal {
		t.Error("just loaded, and taken for changed here")
	}
}

// A link changed here is no more than a reference in a file that is not
// sealed: with nothing to write, both sides have it, and a change of the file's
// is no question.
func TestLinkChangeIsNoQuestion(t *testing.T) {
	h, _, dir := syncHarness(t)
	must(t, h.s.SetConfigSync(model.SyncFolder, dir, ""))
	step(h)
	file := syncBytes(t, dir)
	sub := h.s.Subscriptions()[0]
	sub.URL = "https://example.com/another"
	must(t, h.s.EditSubscription(sub))
	markDirty(h)
	step(h)
	if syncBytes(t, dir) != file {
		t.Fatal("the file has the link")
	}
	writeExternal(t, dir, func(d *syncfile.Doc) { d.Settings.LogLevel = "warning" })
	if err := second(h.s.SyncConfigNow(model.SyncDirBoth)); err != nil || h.s.Settings().LogLevel != "warning" {
		t.Errorf("%v, here %q", err, h.s.Settings().LogLevel)
	}
	if got := subURL(h, sub.ID); got != sub.URL {
		t.Errorf("the link is %q", got)
	}
	// Not when the file is another by then: that one has not been seen.
	sub.URL = "https://example.com/third"
	must(t, h.s.EditSubscription(sub))
	was := h.s.agreedDigest(syncPath(dir))
	writeExternal(t, dir, func(d *syncfile.Doc) { d.Settings.LogLevel = "error" })
	h.s.cs.runMu.Lock()
	h.s.writeSyncFile(dir)
	h.s.cs.runMu.Unlock()
	if h.s.agreedDigest(syncPath(dir)) != was {
		t.Error("recorded beside a file that is another")
	}
}

// Sync turned off while the background reads the folder, as a slow one is: what
// it read is not loaded over this machine's changes, which the user keeps.
func TestTurnedOffWhileRead(t *testing.T) {
	h, dir, _ := asked(t)
	markDirty(h)
	off := false
	syncReadDir = func(d string) ([]os.DirEntry, error) {
		if d == dir && !off {
			off = true
			must(t, h.s.SetConfigSync(model.SyncOff, "", ""))
		}
		return os.ReadDir(d)
	}
	t.Cleanup(func() { syncReadDir = os.ReadDir })
	h.s.syncStep()
	if got := h.s.Settings().LogLevel; !off || got != "debug" {
		t.Errorf("off %v, and this side is %q", off, got)
	}
}

// The folder synced with is picked again: a password that this machine has yet
// to get is no difference to ask about.
func TestPickedAgainWithoutPassword(t *testing.T) {
	h, _, dir := syncHarness(t)
	must(t, h.s.SetConfigSync(model.SyncFolder, dir, ""))
	step(h)
	writeExternal(t, dir, func(d *syncfile.Doc) {
		d.ManualNodes = append(d.ManualNodes, syncfile.ManualNode{ID: "0a0b0c0e", Name: "N1", Type: model.ProxyTypeTrojan, Server: "n.example.com", Port: 443,
			Password: syncfile.ManualNodeSecretRef("0a0b0c0e", "password")})
	})
	must(t, second(h.s.SyncConfigNow(model.SyncDirPull)))
	markDirty(h)
	step(h)
	must(t, h.s.SetConfigSync(model.SyncFolder, dir, ""))
	setLevel(t, h, "debug")
	step(h)
	if got := readSync(t, dir).Settings.LogLevel; got != "debug" || h.s.ConfigSyncStatus().Pending != nil {
		t.Errorf("sync stopped: %q, %+v", got, h.s.ConfigSyncStatus())
	}
}

// Picking the folder again also ends the error of a file that is as it was by
// then.
func TestPickedAgainAfterError(t *testing.T) {
	for name, spoil := range map[string]func(t *testing.T, path string){
		"unreadable": func(t *testing.T, path string) { must(t, os.Chmod(path, 0)) },
		"refused":    func(t *testing.T, path string) { must(t, os.WriteFile(path, []byte("version: [broken\n"), 0o600)) },
	} {
		t.Run(name, func(t *testing.T) {
			if name == "unreadable" && runtime.GOOS == "windows" {
				t.Skip("chmod does not keep one from reading")
			}
			h, _, dir := syncHarness(t)
			must(t, h.s.SetConfigSync(model.SyncFolder, dir, ""))
			step(h)
			good := syncBytes(t, dir)
			spoil(t, syncPath(dir))
			h.s.cs.readAt = h.s.cs.readAt.Add(-2 * syncRecheck)
			step(h)
			if st := h.s.ConfigSyncStatus(); st.State != model.SyncStateError {
				t.Fatalf("spoiled: %s %q", st.State, st.Error)
			}
			must(t, os.Chmod(syncPath(dir), 0o600))
			must(t, os.WriteFile(syncPath(dir), []byte(good), 0o600))
			step(h)
			must(t, h.s.SetConfigSync(model.SyncFolder, dir, ""))
			step(h)
			if st := h.s.ConfigSyncStatus(); st.State != model.SyncStateOK || st.Error != "" {
				t.Fatalf("picked again: %s %q", st.State, st.Error)
			}
		})
	}
}

// Picked again while the sync key cannot be read: that is said, and nothing is
// asked, for the file cannot be compared.
func TestPickedAgainKeyNotRead(t *testing.T) {
	h, _, dir := sealedDevice(t)
	step(h)
	writeExternal(t, dir, func(d *syncfile.Doc) {
		d.ManualNodes = append(d.ManualNodes, syncfile.ManualNode{ID: "0a0b0c0e", Name: "N1", Type: model.ProxyTypeTrojan, Server: "n.example.com", Port: 443,
			Password: syncfile.ManualNodeSecretRef("0a0b0c0e", "password")})
	})
	must(t, second(h.s.SyncConfigNow(model.SyncDirPull)))
	step(h)
	reopenAs(t, h)
	ks := h.s.cs.secrets.(*fakeSecrets)
	h.s.cs.secrets = &flakySecrets{fakeSecrets: ks, gets: map[string]int{syncKeySecret: 1 << 30}, sets: map[string]int{}}
	if err := h.s.SetConfigSync(model.SyncFolder, dir, ""); err == nil || errors.Is(err, ErrConfigSyncChoice) {
		t.Fatalf("picked again: %v", err)
	}
	if h.s.askedAbout(syncPath(dir)) || h.s.ConfigSyncStatus().Pending != nil {
		t.Fatal("asked")
	}
}
