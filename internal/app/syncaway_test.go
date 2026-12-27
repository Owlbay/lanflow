package app

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"lanflow/internal/model"
	"lanflow/internal/syncfile"
)

// What is changed here while nothing could be written, whatever kept it, is not
// gone when the file is there again; and a device where nothing was changed is
// asked nothing.

// bothDevices are two that share a sealed file and have what it has.
func bothDevices(t *testing.T) (a, b *harness, dir string) {
	t.Helper()
	a, _, dir = sealedDevice(t)
	b = otherDevice(t, a, dir)
	stepsOf(t, b, 2)
	return a, b, dir
}

// changesHere has the user of h change two things.
func changesHere(t *testing.T, h *harness) {
	t.Helper()
	addSub(t, h, "cafe0009", "https://b.example/x")
	setLevel(t, h, "debug")
	h.s.markSyncDirty()
}

// keptOrLoaded: changed by changesHere, h asks, and has all of it still; else it
// has the file's level and says nothing.
func keptOrLoaded(t *testing.T, h *harness, dir string, changed bool) {
	t.Helper()
	if changed {
		asksWithout(t, h, dir, "debug", "")
		if _, ok := h.store.Get("cafe0009"); !ok {
			t.Error("the subscription is gone")
		}
		return
	}
	if got := h.s.Settings().LogLevel; got != fileLevel(t, dir) || h.s.askedAbout(syncPath(dir)) || h.s.ConfigSyncStatus().Pending != nil {
		t.Errorf("level %q, asked %v: %+v", got, h.s.askedAbout(syncPath(dir)), h.s.ConfigSyncStatus().Pending)
	}
}

// ---- by hand ----

// In manual mode the background does not follow the file, also when the folder
// was picked in it.
func TestFolderPickedByHand(t *testing.T) {
	for _, changed := range []bool{true, false} {
		for _, again := range []bool{true, false} {
			t.Run(fmt.Sprintf("changed %v, the same one %v", changed, again), func(t *testing.T) {
				a, b, dir := bothDevices(t)
				if !again {
					must(t, b.s.SetConfigSync(model.SyncFolder, t.TempDir(), ""))
				}
				must(t, b.s.SetConfigSyncAuto(false))
				choice := model.SyncUseFile
				if again {
					choice = ""
				}
				must(t, b.s.SetConfigSync(model.SyncFolder, dir, choice))
				stepsOf(t, b, 1)
				if changed {
					changesHere(t, b)
				}
				stepsOf(t, b, 2)
				setLevel(t, a, "warning")
				stepsOf(t, a, 1)
				must(t, b.s.SetConfigSyncAuto(true))
				stepsOf(t, b, 2)
				keptOrLoaded(t, b, dir, changed)
			})
		}
	}
}

// ---- the file is not there for a while ----

func TestChangedWhileTheFileIsAway(t *testing.T) {
	for _, why := range []string{"not downloaded", "not readable"} {
		for _, changed := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, changed %v", why, changed), func(t *testing.T) {
				a, b, dir := bothDevices(t)
				b.s.cs.download = func(string) error { return nil }
				setLevel(t, a, "warning")
				stepsOf(t, a, 1)
				file, away := syncPath(dir), filepath.Join(dir, syncfile.PlaceholderName(syncfile.FileName))
				back := func() { must(t, os.Rename(away, file)) }
				if why == "not readable" {
					if runtime.GOOS == "windows" || os.Getuid() == 0 {
						t.Skip("no file that cannot be read")
					}
					must(t, os.Chmod(file, 0))
					back = func() { must(t, os.Chmod(file, 0o600)) }
				} else {
					must(t, os.Rename(file, away))
				}
				stepsOf(t, b, 1)
				state, err := os.Stat(b.s.syncStatePath())
				must(t, err)
				if changed {
					changesHere(t, b)
				}
				stepsOf(t, b, 5)
				if now, err := os.Stat(b.s.syncStatePath()); err != nil || !now.ModTime().Equal(state.ModTime()) {
					t.Errorf("the state is written at every step: %v", err)
				}
				back()
				stepsOf(t, b, 2)
				keptOrLoaded(t, b, dir, changed)
			})
		}
	}
}

// iCloud Drive itself.
func TestChangedWhileICloudIsAway(t *testing.T) {
	for _, changed := range []bool{true, false} {
		t.Run(fmt.Sprintf("changed %v", changed), func(t *testing.T) {
			b, _, _ := syncHarness(t)
			drive := syncfile.ICloudDrive(b.s.cs.home)
			dir := filepath.Join(drive, syncfile.ICloudSubdir)
			must(t, os.MkdirAll(dir, 0o700))
			b.s.LookForICloud()
			must(t, b.s.SetConfigSync(model.SyncICloud, "", ""))
			must(t, b.s.SetSyncPassphrase(sealPass))
			stepsOf(t, b, 1)
			a, _ := secondDevice(t, dir)
			must(t, a.s.UnlockSync(sealPass))
			stepsOf(t, a, 1)
			stepsOf(t, b, 1)

			must(t, os.Rename(drive, drive+"-away"))
			b.s.invalidateICloudCache()
			stepsOf(t, b, 1)
			if st := b.s.ConfigSyncStatus(); st.Dir != "" {
				t.Fatalf("still there: %+v", st)
			}
			if changed {
				changesHere(t, b)
			}
			stepsOf(t, b, 2)
			must(t, os.Rename(drive+"-away", drive))
			setLevel(t, a, "warning")
			stepsOf(t, a, 1)
			b.s.invalidateICloudCache()
			stepsOf(t, b, 2)
			keptOrLoaded(t, b, dir, changed)
		})
	}
}

// ---- the credentials this machine lacks ----

// The state of a version that did not keep which are missing, with sync off:
// this side chosen, they stay in the file.
func TestOlderStateTurnedOnAgain(t *testing.T) {
	for _, sealed := range []bool{false, true} {
		t.Run(fmt.Sprintf("sealed %v", sealed), func(t *testing.T) {
			a, _, dir := syncHarness(t)
			must(t, a.s.SetConfigSync(model.SyncFolder, dir, ""))
			if sealed {
				must(t, a.s.SetSyncPassphrase(sealPass))
			}
			addNode(t, a, "S5", model.ProxyTypeSOCKS5)
			b, _ := secondDevice(t, dir)
			stepsOf(t, b, 1)
			must(t, b.s.SetConfigSync(model.SyncOff, "", ""))
			olderState(t, b)
			was := readSync(t, dir).ManualNodes[0].Password
			must(t, b.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseLocal))
			stepsOf(t, b, 1)
			if got := readSync(t, dir).ManualNodes[0].Password; was == "" || got != was {
				t.Errorf("the file has %q, was %q", got, was)
			}
			lacks(t, b, "this side chosen", "S5")
			takes(t, a, dir)
			if got := passwordOf(a, "S5"); got != "node-pw" {
				t.Errorf("A has %q", got)
			}
		})
	}
}

// waitsForNode is a device whose core runs and for which a node waits that it
// will lack the password of.
func waitsForNode(t *testing.T) (a, b *harness, dir string) {
	t.Helper()
	a, _, dir = syncHarness(t)
	must(t, a.s.SetConfigSync(model.SyncFolder, dir, ""))
	b, _ = secondDevice(t, dir)
	stepsOf(t, b, 1)
	must(t, b.s.StartCore())
	addNode(t, a, "S5", model.ProxyTypeSOCKS5)
	stepsOf(t, b, 1)
	if b.s.ConfigSyncStatus().Pending == nil {
		t.Fatal("nothing waits")
	}
	return a, b, dir
}

func loadsWhatWaits(h *harness) error {
	return second(h.s.ConfirmSyncFile(h.s.ConfigSyncStatus().Pending.Hash))
}

// Lanflow ends in the middle of loading: by then the disk says which of the
// nodes it has stored lack what.
func TestEndedWhileLoading(t *testing.T) {
	a, b, dir := waitsForNode(t)
	var state []byte
	b.ctrl.hook(func(f *fakeCtrl) {
		f.reloadFn = func(string) error {
			if state == nil {
				state, _ = os.ReadFile(b.s.syncStatePath())
			}
			return nil
		}
	})
	must(t, loadsWhatWaits(b))
	b.s.Shutdown()
	if state == nil || len(b.store.ManualNodes()) != 1 {
		t.Fatal("not in the middle of loading")
	}
	must(t, os.WriteFile(b.s.syncStatePath(), state, 0o600))
	reopenAs(t, b)
	stepsOf(t, b, 1)
	must(t, second(b.s.SyncConfigNow(model.SyncDirPush)))
	if got := readSync(t, dir).ManualNodes[0].Password; got == "" {
		t.Error("the file has none")
	}
	takes(t, a, dir)
	if got := passwordOf(a, "S5"); got != "node-pw" {
		t.Errorf("A has %q", got)
	}
}

// Where that cannot be put on the disk nothing is loaded; and what did not load
// leaves none behind.
func TestMissingOfWhatDidNotLoad(t *testing.T) {
	for _, why := range []string{"state not written", "core refuses"} {
		t.Run(why, func(t *testing.T) {
			_, b, _ := waitsForNode(t)
			undo := func() { b.ctrl.hook(func(f *fakeCtrl) { f.reloadFn = nil }) }
			was := b.s.missingNodeRefs()
			if why == "core refuses" {
				b.ctrl.hook(func(f *fakeCtrl) { f.reloadFn = func(string) error { return errors.New("timeout") } })
			} else {
				path := b.s.syncStatePath()
				must(t, os.Rename(path, path+".kept"))
				must(t, os.MkdirAll(filepath.Join(path, "x"), 0o700)) // no file can take its place
				undo = func() {
					must(t, os.RemoveAll(path))
					must(t, os.Rename(path+".kept", path))
				}
			}
			err := loadsWhatWaits(b)
			if n := len(b.store.ManualNodes()); err == nil || n != 0 {
				t.Errorf("%v, and %d nodes", err, n)
			}
			if got := b.s.missingNodeRefs(); !maps.Equal(got, was) {
				t.Errorf("missing %v, was %v", got, was)
			}
			undo()
			must(t, loadsWhatWaits(b))
			lacks(t, b, "loaded", "S5")
			reopenAs(t, b)
			lacks(t, b, "loaded, restarted", "S5")
		})
	}
}

// Emptied by its user while sync was off here: turned on again with a file that
// is the same otherwise, this side does not put the old reference back.
func TestEmptiedWhileSyncWasOff(t *testing.T) {
	for _, sealed := range []bool{false, true} {
		t.Run(fmt.Sprintf("sealed %v", sealed), func(t *testing.T) {
			a, _, dir := syncHarness(t)
			must(t, a.s.SetConfigSync(model.SyncFolder, dir, ""))
			if sealed {
				must(t, a.s.SetSyncPassphrase(sealPass))
			}
			addNode(t, a, "S5", model.ProxyTypeSOCKS5)
			b, _ := secondDevice(t, dir)
			stepsOf(t, b, 1)
			lacks(t, b, "before", "S5")
			must(t, b.s.SetConfigSync(model.SyncOff, "", ""))
			emptyPassword(t, a, "S5")
			markDirty(a)
			stepsOf(t, a, 1)
			must(t, b.s.SetConfigSync(model.SyncFolder, dir, ""))
			stepsOf(t, b, 1)
			lacks(t, b, "turned on again")
			if got := readSync(t, dir).ManualNodes[0].Password; got != "" {
				t.Errorf("the file has %q", got)
			}
		})
	}
}

// ---- this side chosen, and not written ----

// "Sync now" does not load the file over that.
func TestSyncNowAfterNotWritten(t *testing.T) {
	for _, restart := range []bool{false, true} {
		t.Run(fmt.Sprintf("restarted %v", restart), func(t *testing.T) {
			a, b, dir := bothDevices(t)
			was := b.s.Settings().LogLevel
			must(t, b.s.SetConfigSync(model.SyncOff, "", ""))
			setLevel(t, a, "warning")
			stepsOf(t, a, 1)
			undo := readOnly(t, dir)
			if err := b.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseLocal); err == nil {
				t.Fatal("written")
			}
			stepsOf(t, b, 1)
			undo()
			if restart {
				reopenAs(t, b)
				stepsOf(t, b, 1)
			}
			if err := second(b.s.SyncConfigNow(model.SyncDirBoth)); !errors.Is(err, ErrConfigSyncChoice) {
				t.Errorf("sync now = %v", err)
			}
			asksWithout(t, b, dir, was, "")
		})
	}
}

// The reason stays until one side is chosen and done, the user is told once, and
// can choose.
func TestNotWrittenGoesOnSayingWhy(t *testing.T) {
	for _, sealed := range []bool{false, true} {
		for _, load := range []bool{false, true} {
			t.Run(fmt.Sprintf("sealed %v, loads %v", sealed, load), func(t *testing.T) {
				a, _, dir := syncHarness(t)
				must(t, a.s.SetConfigSync(model.SyncFolder, dir, ""))
				if sealed {
					must(t, a.s.SetSyncPassphrase(sealPass))
				}
				b, _, _ := syncHarness(t)
				setLevel(t, b, "debug")
				undo := readOnly(t, dir)
				b.s.TakeNotices()
				if err := b.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseLocal); err == nil {
					t.Fatal("written")
				}
				said := func(when string) {
					t.Helper()
					st := b.s.ConfigSyncStatus()
					if !st.WriteFailed || !strings.Contains(st.Error, "写入同步文件失败") || st.Pending == nil {
						t.Errorf("%s: %+v, pending %+v", when, st, st.Pending)
					}
				}
				stepsOf(t, b, 3)
				said("later")
				n := b.s.TakeNotices() // shown by now
				if err := second(b.s.SyncConfigNow(model.SyncDirPush)); err == nil {
					t.Error("written")
				}
				stepsOf(t, b, 2)
				said("chosen again")
				if n = append(n, b.s.TakeNotices()...); len(n) != 1 || n[0].Event != EvSyncRefused {
					t.Errorf("told %+v", n)
				}
				undo()
				if load {
					must(t, loadsWhatWaits(b))
				} else {
					must(t, second(b.s.SyncConfigNow(model.SyncDirPush)))
				}
				stepsOf(t, b, 1)
				if st := b.s.ConfigSyncStatus(); st.State != model.SyncStateOK || st.Error != "" || st.WriteFailed || st.Pending != nil || b.s.askedAbout(syncPath(dir)) {
					t.Errorf("done: %+v", st)
				}
			})
		}
	}
}

// The same where the file could not be loaded anyway: why is what the question
// says.
func TestNotWrittenOverAFileThatDoesNotLoad(t *testing.T) {
	for name, spoil := range map[string]func(d *syncfile.Doc) []byte{
		"does not decode": func(*syncfile.Doc) []byte { return []byte("format: 1\nsettings:\n  mixedPort: abc\n") },
		"is refused": func(d *syncfile.Doc) []byte {
			d.CustomRules = []syncfile.Rule{{Type: "IP-CIDR", Payload: "not-an-ip", Target: "DIRECT"}}
			return syncfile.Encode(*d)
		},
	} {
		t.Run(name, func(t *testing.T) {
			b, _, dir := syncHarness(t)
			d := buildDoc(b.s.snapshotLocal(), linksKeychain)
			must(t, os.WriteFile(syncPath(dir), spoil(&d), 0o600))
			setLevel(t, b, "debug")
			undo := readOnly(t, dir)
			b.s.TakeNotices()
			if err := b.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseLocal); err == nil {
				t.Fatal("written")
			}
			n := b.s.TakeNotices()
			stepsOf(t, b, 3)
			st := b.s.ConfigSyncStatus()
			if !st.WriteFailed || !strings.Contains(st.Error, "写入同步文件失败") || st.Pending == nil || st.Pending.Detail == "" {
				t.Fatalf("%+v, pending %+v", st, st.Pending)
			}
			if err := loadsWhatWaits(b); err == nil {
				t.Error("loaded")
			}
			if n = append(n, b.s.TakeNotices()...); len(n) != 1 || n[0].Event != EvSyncRefused {
				t.Errorf("told %+v", n)
			}
			undo()
			must(t, second(b.s.SyncConfigNow(model.SyncDirPush)))
			stepsOf(t, b, 1)
			if st := b.s.ConfigSyncStatus(); st.State != model.SyncStateOK || st.Pending != nil || fileLevel(t, dir) != "debug" {
				t.Errorf("done: %+v", st)
			}
		})
	}
}

// ---- the passphrase entered, and the file not loaded ----

// The core refuses once. What the passphrase opens comes by itself later, and
// what was changed here stays.
func TestUnlockIsTriedAgain(t *testing.T) {
	for i := range 8 {
		manual, restart, edit := i&1 != 0, i&2 != 0, i&4 != 0
		t.Run(fmt.Sprintf("by hand %v, restarted %v, changed %v", manual, restart, edit), func(t *testing.T) {
			_, b, dir := lateDevice(t)
			must(t, b.s.SetConfigSyncAuto(!manual))
			must(t, b.s.StartCore())
			if edit {
				setLevel(t, b, "debug")
			}
			tries := 0
			refuse := func(string) error { tries++; return errors.New("timeout") }
			b.ctrl.hook(func(f *fakeCtrl) { f.reloadFn = refuse })
			if err := b.s.UnlockSync(sealPass); err == nil {
				t.Fatal("loaded")
			}
			if st := b.s.ConfigSyncStatus(); st.State != model.SyncStateError || !strings.Contains(st.Error, "稍后会自动重试加载") {
				t.Errorf("status = %+v", st)
			}
			n := tries
			stepsOf(t, b, 3)
			if tries != n {
				t.Errorf("tried %d times within a second", tries-n)
			}
			told := 0
			for range 2 { // still not
				b.s.TakeNotices()
				b.s.retrySecrets()
				stepsOf(t, b, 2)
				told += len(b.s.TakeNotices())
			}
			if tries == n || told != 0 {
				t.Errorf("tried %d times again, told %d", tries-n, told)
			}
			b.ctrl.hook(func(f *fakeCtrl) { f.reloadFn = nil })
			if restart {
				reopenAs(t, b)
			} else {
				b.s.retrySecrets() // it is time
			}
			stepsOf(t, b, 2)
			hasSecrets(t, b)
			st := b.s.ConfigSyncStatus()
			if st.State != model.SyncStateOK || st.Error != "" || st.Pending != nil || b.s.filling(syncPath(dir)) {
				t.Errorf("done: %+v", st)
			}
			if got := b.s.Settings().LogLevel; edit && (got != "debug" || !manual && fileLevel(t, dir) != "debug" || manual && fileLevel(t, dir) == "debug") {
				t.Errorf("here %q, file %q", got, fileLevel(t, dir))
			}
		})
	}
}

// The same where the file is newer than what this machine has: once something is
// changed here too, it only gives what is lacking, and the user is asked.
func TestUnlockOfANewerFileIsTriedAgain(t *testing.T) {
	for i := range 4 {
		manual, edit := i&1 != 0, i&2 != 0
		t.Run(fmt.Sprintf("by hand %v, changed %v", manual, edit), func(t *testing.T) {
			a, b, dir := lateDevice(t)
			must(t, b.s.StartCore())
			setLevel(t, a, "warning")
			stepsOf(t, a, 1)
			stepsOf(t, b, 1) // it waits for the passphrase
			must(t, b.s.SetConfigSyncAuto(!manual))
			b.ctrl.hook(func(f *fakeCtrl) { f.reloadFn = func(string) error { return errors.New("timeout") } })
			if err := b.s.UnlockSync(sealPass); err == nil {
				t.Fatal("loaded")
			}
			if edit {
				setLevel(t, b, "debug")
			}
			stepsOf(t, b, 1)
			b.ctrl.hook(func(f *fakeCtrl) { f.reloadFn = nil })
			b.s.retrySecrets() // it is time
			stepsOf(t, b, 2)
			hasSecrets(t, b)
			switch {
			case edit:
				asksWithout(t, b, dir, "debug", "")
			case manual:
				nothingElse(t, b, dir, "info")
			default:
				keptOrLoaded(t, b, dir, false)
			}
		})
	}
}

// nothingElse: what the passphrase opens is here, and nothing else of the file.
func nothingElse(t *testing.T, h *harness, dir, level string) {
	t.Helper()
	st := h.s.ConfigSyncStatus()
	if got := h.s.Settings().LogLevel; got != level || got == fileLevel(t, dir) {
		t.Errorf("level %q, in the file %q", got, fileLevel(t, dir))
	}
	if st.State != model.SyncStateOK || st.Error != "" || st.Pending != nil || h.s.filling(syncPath(dir)) {
		t.Errorf("done: %+v", st)
	}
}

func refuses(h *harness, on bool) {
	h.ctrl.hook(func(f *fakeCtrl) {
		if f.reloadFn = nil; on {
			f.reloadFn = func(string) error { return errors.New("timeout") }
		}
	})
}

// By hand, whichever version the file is by then gives what is lacking, and only
// that: the rest is the user's to load.
func TestUnlockByHandLoadsNothingElse(t *testing.T) {
	for _, c := range []struct {
		name                           string
		newerBefore, newerAfter, later bool // later: by hand only after the background has tried
		restart, works                 bool
	}{
		{name: "newer, works at once", newerBefore: true, works: true},
		{name: "newer, restarted", newerBefore: true, restart: true},
		{name: "newer meanwhile", newerAfter: true},
		{name: "newer meanwhile, restarted", newerAfter: true, restart: true},
		{name: "tried in automatic mode", newerAfter: true, later: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			a, b, dir := lateDevice(t)
			must(t, b.s.StartCore())
			must(t, b.s.SetConfigSyncAuto(c.later))
			newer := func() {
				setLevel(t, a, "warning")
				stepsOf(t, a, 1)
			}
			if c.newerBefore {
				newer()
			}
			refuses(b, !c.works)
			if err := b.s.UnlockSync(sealPass); (err == nil) != c.works {
				t.Fatalf("unlock: %v", err)
			}
			if c.newerAfter {
				newer()
			}
			if c.later {
				stepsOf(t, b, 1)
				must(t, b.s.SetConfigSyncAuto(false))
			}
			refuses(b, false)
			if c.restart {
				reopenAs(t, b)
			}
			b.s.retrySecrets() // it is time
			stepsOf(t, b, 2)
			hasSecrets(t, b)
			nothingElse(t, b, dir, "info")
			// Only the file has changed: nobody is asked which side wins.
			must(t, second(b.s.SyncConfigNow(model.SyncDirBoth)))
			if got := b.s.Settings().LogLevel; got != "warning" {
				t.Errorf("after sync now: level %q", got)
			}
		})
	}
}

// The same where only a link is lacking and there are nodes.
func TestFilledLinkIsNoChangeHere(t *testing.T) {
	a, b, dir := bothDevices(t)
	must(t, b.s.SetConfigSyncAuto(false))
	addNode(t, a, "n1", model.ProxyTypeSOCKS5)
	stepsOf(t, a, 1)
	must(t, second(b.s.SyncConfigNow(model.SyncDirBoth)))
	must(t, b.s.ForgetSyncPassphrase())
	addSub(t, a, "feed0001", "https://x.example/1")
	a.s.markSyncDirty()
	stepsOf(t, a, 1)
	must(t, second(b.s.SyncConfigNow(model.SyncDirBoth)))
	if subURL(b, "feed0001") != "" {
		t.Fatal("it has the link already")
	}
	setLevel(t, a, "warning")
	a.s.markSyncDirty()
	stepsOf(t, a, 1)
	must(t, b.s.UnlockSync(sealPass))
	if got := subURL(b, "feed0001"); got != "https://x.example/1" {
		t.Errorf("link = %q", got)
	}
	must(t, second(b.s.SyncConfigNow(model.SyncDirBoth)))
	if got := b.s.Settings().LogLevel; got != "warning" || fileLevel(t, dir) != got {
		t.Errorf("level %q, in the file %q", got, fileLevel(t, dir))
	}
}

// By hand, a version that cannot be verified gives nothing: that is what the
// status says, not that it is tried again. The next one may do.
func TestUnlockByHandSaysNotVerified(t *testing.T) {
	a, b, dir := lateDevice(t)
	must(t, b.s.StartCore())
	must(t, b.s.SetConfigSyncAuto(false))
	refuses(b, true)
	if b.s.UnlockSync(sealPass) == nil {
		t.Fatal("loaded")
	}
	refuses(b, false)
	good := syncBytes(t, dir)
	writeExternal(t, dir, func(d *syncfile.Doc) { d.Settings.LogLevel = "error" })
	b.s.retrySecrets()
	stepsOf(t, b, 2)
	st := b.s.ConfigSyncStatus()
	if st.Pending == nil || st.Pending.Reason != model.SyncUnverifiedBadMAC || st.Error != "" || subURL(b, "cafe0001") != "" {
		t.Errorf("status = %+v, pending %+v", st, st.Pending)
	}
	must(t, os.WriteFile(syncPath(dir), []byte(good), 0o600))
	setLevel(t, a, "warning")
	stepsOf(t, a, 1)
	stepsOf(t, b, 2)
	hasSecrets(t, b)
	nothingElse(t, b, dir, "info")
}

// The passphrase is forgotten again before it has opened anything.
func TestForgottenWhileFilling(t *testing.T) {
	for _, manual := range []bool{false, true} {
		_, b, dir := lateDevice(t)
		must(t, b.s.StartCore())
		must(t, b.s.SetConfigSyncAuto(!manual))
		refuses(b, true)
		if b.s.UnlockSync(sealPass) == nil {
			t.Fatal("loaded")
		}
		must(t, b.s.ForgetSyncPassphrase())
		for _, when := range []string{"at once", "later"} {
			st := b.s.ConfigSyncStatus()
			_, held := b.s.syncHeld(syncPath(dir))
			if st.State != model.SyncStateOK || st.Error != "" || !st.Locked || held || b.s.filling(syncPath(dir)) {
				t.Errorf("by hand %v, %s: held %v, %+v", manual, when, held, st)
			}
			stepsOf(t, b, 2)
		}
	}
}

// Changing the passphrase, or turning it off, writes the file anew: not before
// this machine has what only the file has.
func TestPassphraseChangedWhileFilling(t *testing.T) {
	for _, to := range []string{"another passphrase", ""} {
		for _, how := range []string{"at once", "sync now", "restarted"} {
			for _, works := range []bool{false, true} {
				t.Run(fmt.Sprintf("to %q, %s, works %v", to, how, works), func(t *testing.T) {
					t.Parallel()
					_, b, dir := lateDevice(t)
					must(t, b.s.StartCore())
					refuses(b, true)
					if b.s.UnlockSync(sealPass) == nil {
						t.Fatal("loaded")
					}
					switch how {
					case "sync now":
						_ = second(b.s.SyncConfigNow(model.SyncDirBoth))
					case "restarted":
						reopenAs(t, b)
						must(t, b.s.StartCore())
					}
					file := syncBytes(t, dir)
					refuses(b, !works)
					err := b.s.SetSyncPassphrase(to)
					if !works {
						if !errors.Is(err, ErrSyncHeld) || syncBytes(t, dir) != file {
							t.Errorf("%v, written %v", err, syncBytes(t, dir) != file)
						}
						return
					}
					must(t, err)
					hasSecrets(t, b)
					if d := readSync(t, dir); (d.Encryption != nil) != (to != "") || to != "" && !syncfile.IsSealed(d.ManualNodes[0].Password) {
						t.Errorf("the file has %v, %q", d.Encryption, d.ManualNodes[0].Password)
					}
				})
			}
		}
	}
}

// This side was chosen and not written; then the passphrase is entered. It is
// right, so that works, and the status goes on saying what does not.
func TestUnlockAfterNotWritten(t *testing.T) {
	for _, how := range []string{"chosen", "in the background", "by hand"} {
		t.Run(how, func(t *testing.T) {
			chosen := how == "chosen"
			_, _, dir := sealedDevice(t)
			var b *harness
			if chosen {
				b, _, _ = syncHarness(t)
			} else {
				b, _ = secondDevice(t, dir)
				stepsOf(t, b, 1)
			}
			must(t, b.s.SetConfigSyncAuto(how != "by hand"))
			setLevel(t, b, "debug")
			b.s.markSyncDirty()
			undo := readOnly(t, dir)
			var err error
			switch how {
			case "chosen":
				err = b.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseLocal)
			case "by hand":
				err = second(b.s.SyncConfigNow(model.SyncDirPush))
			}
			if err == nil && how != "in the background" {
				t.Fatal("written")
			}
			stepsOf(t, b, 2)
			for range 2 {
				must(t, b.s.UnlockSync(sealPass))
				st := b.s.ConfigSyncStatus()
				if st.Locked || !st.WriteFailed || !strings.Contains(st.Error, "写入同步文件失败") || (st.Pending != nil) != chosen {
					t.Errorf("status = %+v", st)
				}
			}
			if err := b.s.UnlockSync("not the passphrase"); !errors.Is(err, syncfile.ErrWrongPassphrase) {
				t.Errorf("wrong passphrase: %v", err)
			}
			undo()
			must(t, second(b.s.SyncConfigNow(model.SyncDirPush)))
			if st := b.s.ConfigSyncStatus(); st.State != model.SyncStateOK || fileLevel(t, dir) != "debug" {
				t.Errorf("done: %+v", st)
			}
		})
	}
}

// By hand, sync was stopped and this side changed: entering the passphrase
// brings what is lacking and uploads nothing.
func TestUnlockByHandUploadsNothing(t *testing.T) {
	for _, manual := range []bool{true, false} {
		_, b, dir := lateDevice(t)
		must(t, b.s.SetConfigSyncAuto(!manual))
		b.s.noteStopped(dir)
		setLevel(t, b, "debug")
		b.s.markSyncDirty()
		must(t, b.s.UnlockSync(sealPass))
		stepsOf(t, b, 2)
		hasSecrets(t, b)
		if got := fileLevel(t, dir) == "debug"; got == manual {
			t.Errorf("by hand %v: written %v", manual, got)
		}
		if manual {
			if !b.s.ConfigSyncStatus().PendingLocal {
				t.Error("it does not say that there is something to upload")
			}
			must(t, second(b.s.SyncConfigNow(model.SyncDirBoth)))
			if fileLevel(t, dir) != "debug" {
				t.Error("not uploaded")
			}
		}
	}
}

// ---- the file is gone, and comes back ----

// withoutFile has b without the file while do runs: a folder in its place, or the
// file alone. What b wrote there meanwhile goes.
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

// The file is written anew, and the one before comes back, with or without changes
// by the other device. It is treated as any version that comes: "sync now" loads it
// over what was changed here meanwhile, unasked, and the background does when its
// number is no lower. That is how it has always been, and not how it should be
// (specs/permission-on-use/tasks/T16-sync-file-returns.md).
func TestFileGoneAndBack(t *testing.T) {
	for _, sealed := range []bool{true, false} {
		for _, what := range []string{"folder", "file"} {
			for _, how := range []string{"", "sync now", "by hand"} {
				for _, restart := range []bool{false, true} {
					for _, changed := range []bool{false, true} {
						for _, edits := range []int{0, 1, 3} {
							t.Run(fmt.Sprintf("passphrase %v, %s, %s, restarted %v, changed %v, %d there", sealed, what, how, restart, changed, edits), func(t *testing.T) {
								t.Parallel()
								a, b, dir := devices(t, sealed)
								must(t, b.s.SetConfigSyncAuto(how != "by hand"))
								writes := 0 // here, each with a number
								write := func() {
									if how == "by hand" {
										must(t, second(b.s.SyncConfigNow(model.SyncDirBoth)))
									}
									stepsOf(t, b, 2)
									writes++
								}
								withoutFile(t, dir, what, func() {
									if write(); changed {
										changesHere(t, b)
										write()
									}
								})
								for i := range edits {
									changesTo(t, a, dir, []string{"warning", "error", "silent"}[i])
								}
								here, file, there := b.s.Settings().LogLevel, syncBytes(t, dir), fileLevel(t, dir)
								if restart {
									reopenAs(t, b)
								}
								if how != "" {
									must(t, second(b.s.SyncConfigNow(model.SyncDirBoth)))
								}
								stepsOf(t, b, 3)
								reason := ""
								switch {
								case how != "":
								case sealed && edits < writes:
									reason = model.SyncUnverifiedRollback
								case !sealed && (changed || edits > 0):
									reason = model.SyncUnverifiedUnsigned
								}
								got, want := "", there
								if p := b.s.ConfigSyncStatus().Pending; p != nil {
									got = p.Reason
								}
								if reason != "" {
									want = here
								}
								if level := b.s.Settings().LogLevel; got != reason || level != want || syncBytes(t, dir) != file {
									t.Errorf("%q asked, want %q; level %q, want %q; written %v", got, reason, level, want, syncBytes(t, dir) != file)
								}
							})
						}
					}
				}
			}
		}
	}
}

// Deleted by the user it is written anew, and what comes after that is from
// there: nobody is asked.
func TestFileDeletedByTheUser(t *testing.T) {
	a, b, dir := bothDevices(t)
	must(t, os.Remove(syncPath(dir)))
	stepsOf(t, b, 2)
	for i, level := range []string{"debug", "warning", "error", "info"} {
		h, other := b, a
		if i%2 == 1 {
			h, other = a, b
		}
		setLevel(t, h, level)
		h.s.markSyncDirty()
		stepsOf(t, h, 2)
		stepsOf(t, other, 2)
		for _, d := range []*harness{a, b} {
			if st := d.s.ConfigSyncStatus(); st.Pending != nil || st.State != model.SyncStateOK || d.s.Settings().LogLevel != level {
				t.Fatalf("%s: level %q, %+v", level, d.s.Settings().LogLevel, st)
			}
		}
	}
}

// ---- no question about nothing ----

// The state is of a version whose lanflow.yaml had other keys: its digests say
// nothing now.
func TestAgreedOfAnotherEncoding(t *testing.T) {
	for _, manual := range []bool{false, true} {
		t.Run(fmt.Sprintf("by hand %v", manual), func(t *testing.T) {
			a, b, dir := bothDevices(t)
			must(t, b.s.SetConfigSyncAuto(!manual))
			b.s.Shutdown()
			state, err := os.ReadFile(b.s.syncStatePath())
			must(t, err)
			older := strings.ReplaceAll(string(state), `"`+syncfile.EncodingID()+":", `"0123456789ab:`)
			if older == string(state) {
				t.Fatalf("no digest: %s", state)
			}
			must(t, os.WriteFile(b.s.syncStatePath(), []byte(older), 0o600))
			reopenAs(t, b)
			setLevel(t, a, "warning") // the other device was used meanwhile
			stepsOf(t, a, 1)
			stepsOf(t, b, 2)
			if manual {
				if b.s.ConfigSyncStatus().PendingLocal {
					t.Error("says there is something to upload")
				}
				must(t, second(b.s.SyncConfigNow(model.SyncDirPull)))
			}
			keptOrLoaded(t, b, dir, false)
			changesHere(t, b) // from here on it is known
			if manual && !b.s.ConfigSyncStatus().PendingLocal {
				t.Error("says there is nothing to upload")
			}
		})
	}
}

// Both sides were changed, and alike.
func TestSameChangeIsNoQuestion(t *testing.T) {
	for _, what := range []string{"sealed", "sealed, a link", "not sealed", "not sealed, seen before"} {
		t.Run(what, func(t *testing.T) {
			a, _, dir := syncHarness(t)
			must(t, a.s.SetConfigSync(model.SyncFolder, dir, ""))
			if strings.HasPrefix(what, "sealed") {
				must(t, a.s.SetSyncPassphrase(sealPass))
			}
			stepsOf(t, a, 1)
			b, _ := secondDevice(t, dir)
			if strings.HasPrefix(what, "sealed") {
				must(t, b.s.UnlockSync(sealPass))
			}
			stepsOf(t, b, 2)
			if what != "not sealed, seen before" {
				must(t, b.s.SetConfigSyncAuto(false))
			}
			for _, h := range []*harness{a, b} {
				if what == "sealed, a link" {
					addSub(t, h, "cafe0009", "https://b.example/x")
				}
				setLevel(t, h, "warning")
				if h == a {
					stepsOf(t, a, 1)
				}
			}
			file := syncBytes(t, dir)
			must(t, b.s.SetConfigSyncAuto(true))
			stepsOf(t, b, 2)
			if st := b.s.ConfigSyncStatus(); st.Pending != nil || st.State != model.SyncStateOK || b.s.askedAbout(syncPath(dir)) {
				t.Errorf("asked: %+v, %+v", st, st.Pending)
			}
			if syncBytes(t, dir) != file || b.s.agreedDigest(syncPath(dir)) != b.s.localDigest() {
				t.Error("not taken for one")
			}
			setLevel(t, b, "error") // and it goes on from there
			stepsOf(t, b, 1)
			if fileLevel(t, dir) != "error" {
				t.Error("not written")
			}
		})
	}
}

// The passphrase was taken off the file, the configuration in it is the same:
// that is still the user's to see.
func TestSameButNotSealedAnyMore(t *testing.T) {
	for _, restart := range []bool{false, true} {
		a, b, _ := bothDevices(t)
		must(t, a.s.SetSyncPassphrase(""))
		stepsOf(t, a, 1)
		if restart {
			reopenAs(t, b)
		}
		stepsOf(t, b, 2)
		if p := b.s.ConfigSyncStatus().Pending; p == nil || p.Reason != model.SyncUnverifiedUnsigned {
			t.Errorf("restarted %v: pending %+v", restart, p)
		}
	}
}

// ---- what loading would replace ----

// A change that is not verified goes on saying so, and says too when this side
// was changed: before it came, or while it waits.
func TestNotVerifiedSaysThisSideChanged(t *testing.T) {
	const too = "本机也改过，加载会替换本机的改动。"
	for _, when := range []string{"before", "while it waits", "never", "locked"} {
		t.Run(when, func(t *testing.T) {
			a, _, dir := syncHarness(t)
			must(t, a.s.SetConfigSync(model.SyncFolder, dir, ""))
			stepsOf(t, a, 1)
			b, _ := secondDevice(t, dir)
			stepsOf(t, b, 2)
			if when == "locked" {
				must(t, a.s.SetSyncPassphrase(sealPass))
			}
			if when == "before" || when == "locked" {
				changesHere(t, b)
				reopenAs(t, b)
			}
			setLevel(t, a, "warning")
			stepsOf(t, a, 1)
			b.s.TakeNotices()
			stepsOf(t, b, 2)
			notices := b.s.TakeNotices()
			if when == "while it waits" {
				changesHere(t, b)
			}
			p, reason := b.s.ConfigSyncStatus().Pending, model.SyncUnverifiedUnsigned
			if when == "locked" {
				reason = model.SyncUnverifiedLocked // whose button enters the passphrase
			}
			if p == nil || p.Reason != reason || strings.Contains(p.Detail, too) != (when != "never") {
				t.Errorf("pending %+v", p)
			}
			if said := len(notices) == 1 && strings.Contains(notices[0].Detail, too); said != (when == "before" || when == "locked") {
				t.Errorf("told %+v", notices)
			}
		})
	}
}

// ---- two reasons at once ----

// While a new key waits for the user the folder is not read, and the status says
// the key; then the folder.
func TestNewKeyBeforeTheFolder(t *testing.T) {
	for _, manual := range []bool{false, true} {
		t.Run(fmt.Sprintf("by hand %v", manual), func(t *testing.T) {
			_, open, folder, _ := newKeyDevice(t, manual)
			s, _ := open()
			saved, reads := syncReadDir, 0
			t.Cleanup(func() { syncReadDir = saved })
			syncReadDir = func(d string) ([]os.DirEntry, error) {
				if d == folder {
					reads++
					return nil, fs.ErrPermission
				}
				return saved(d)
			}
			for range 3 {
				stepNow(s)
			}
			if st := s.ConfigSyncStatus(); !st.Paused || st.Denied || !strings.Contains(st.Error, "请先新建密钥") || reads != 0 {
				t.Errorf("%d reads, %+v", reads, st)
			}
			s.cs.mu.Lock()
			s.cs.denied = syncPathKey(folder) // it was found so before
			s.cs.mu.Unlock()
			if st := s.ConfigSyncStatus(); !st.Paused || st.Denied || !strings.Contains(st.Error, "请先新建密钥") {
				t.Errorf("both: %+v", st)
			}
			must(t, s.NewLocalKey())
			for range 2 {
				stepNow(s)
			}
			if st := s.ConfigSyncStatus(); st.Paused || !st.Denied || !strings.Contains(st.Error, "没有权限读取同步文件夹") {
				t.Errorf("then: %+v", st)
			}
		})
	}
}
