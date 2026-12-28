package app

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/syncfile"
)

// What is changed here stays, whatever keeps it from the sync file: a write that
// fails, the keychain, a passphrase entered late, a key that is lost. And the
// status says what is so.

// listens has the real listener mark the changes of h, as for a user.
func listens(t *testing.T, h *harness) {
	t.Helper()
	h.s.cs.mu.Lock()
	h.s.cs.dirty = false
	h.s.cs.mu.Unlock()
	h.s.goBackground(h.s.configSyncLoop) // paused: it only listens
	if !waitFor(func() bool { h.s.cs.mu.Lock(); defer h.s.cs.mu.Unlock(); return h.s.cs.dirty }) {
		t.Fatal("the loop did not start")
	}
}

// userLevel changes the log level, which only the listener notices.
func userLevel(t *testing.T, h *harness, level string) {
	t.Helper()
	edits := func() uint64 {
		h.s.cs.mu.Lock()
		defer h.s.cs.mu.Unlock()
		return h.s.cs.edits
	}
	before := edits()
	set := h.s.Settings()
	set.LogLevel = level
	must(t, h.s.SaveSettings(set))
	waitEmitterIdle(t, h.s.em)
	if !waitFor(func() bool { return edits() != before }) {
		t.Fatal("the change was not noticed")
	}
}

// readOnly keeps dir from being written; what is there can be read.
func readOnly(t *testing.T, dir string) (undo func()) {
	t.Helper()
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("no folder that cannot be written")
	}
	must(t, os.Chmod(dir, 0o500))
	undo = func() { _ = os.Chmod(dir, 0o700) }
	t.Cleanup(undo)
	return undo
}

// keepFile keeps the file at path from being written over: by its folder, and on
// Windows, where a folder takes files whatever its mode says, by its own.
func keepFile(t *testing.T, path string) {
	t.Helper()
	dir := filepath.Dir(path)
	t.Cleanup(func() { _, _ = os.Chmod(dir, 0o700), os.Chmod(path, 0o600) })
	must(t, os.Chmod(path, 0o400))
	must(t, os.Chmod(dir, 0o500))
}

// writeNow makes the next try of a failed write due.
func writeNow(h *harness) {
	h.s.cs.mu.Lock()
	h.s.cs.unwritten.retryAt = time.Time{}
	h.s.cs.mu.Unlock()
}

func stepsOf(t *testing.T, h *harness, n int) {
	t.Helper()
	for range n {
		step(h)
		waitEmitterIdle(t, h.s.em)
	}
}

// otherDevice is a second device that syncs with a's folder, unlocked.
func otherDevice(t *testing.T, a *harness, dir string) *harness {
	t.Helper()
	b, _ := secondDevice(t, dir)
	must(t, b.s.UnlockSync(sealPass))
	step(b)
	markDirty(a)
	step(a)
	return b
}

func fileLevel(t *testing.T, dir string) string {
	t.Helper()
	return readSync(t, dir).Settings.LogLevel
}

func addSub(t *testing.T, h *harness, id, link string) {
	t.Helper()
	must(t, second(h.store.Put(model.Subscription{ID: id, Name: id, Source: urlSubscriptionK, URL: link})))
	h.s.refreshStore(TopicSubs)
	waitEmitterIdle(t, h.s.em)
}

// ---- the passphrase entered late ----

// lateDevice is a device that has loaded a's sealed file without the passphrase,
// and lacks its link, its node's password and its WebDAV password.
func lateDevice(t *testing.T) (a, b *harness, dir string) {
	t.Helper()
	a, _, dir = sealedDevice(t)
	must(t, second(a.s.SaveManualNode(model.ManualNode{Name: "N1", Type: model.ProxyTypeTrojan, Server: "n.example.com", Port: 443, Password: "node-pw"})))
	markDirty(a)
	step(a)
	b, _ = secondDevice(t, dir)
	step(b)
	if subURL(b, "cafe0001") != "" || b.s.ManualNodes()[0].Password != "" {
		t.Fatal("it has them already")
	}
	return a, b, dir
}

func hasSecrets(t *testing.T, h *harness) {
	t.Helper()
	if got := subURL(h, "cafe0001"); got != sealLink {
		t.Errorf("link = %q", got)
	}
	if got := h.s.ManualNodes()[0].Password; got != "node-pw" {
		t.Errorf("password of the node = %q", got)
	}
	if got, _ := h.s.loadPassword(); got != sealDAV {
		t.Errorf("WebDAV password = %q", got)
	}
}

// What was changed on a device before the passphrase is entered stays, and the
// links and passwords come.
func TestUnlockKeepsChanges(t *testing.T) {
	for _, c := range []struct {
		name             string
		manual, restart  bool
		stopped, noWrite bool
	}{
		{name: "automatic"},
		{name: "automatic, restarted", restart: true},
		{name: "automatic, not written", noWrite: true},
		{name: "by hand", manual: true},
		{name: "by hand, restarted", manual: true, restart: true},
		{name: "automatic, stopped", stopped: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, b, dir := lateDevice(t)
			if c.manual {
				must(t, b.s.SetConfigSyncAuto(false))
			}
			setLevel(t, b, "debug")
			addSub(t, b, "cafe0002", "https://b.example/new")
			if c.restart {
				reopenAs(t, b)
			}
			if c.stopped {
				b.s.noteStopped(dir)
			}
			file := syncBytes(t, dir)
			undo := func() {}
			if c.noWrite {
				undo = readOnly(t, dir)
			}
			must(t, b.s.UnlockSync(sealPass))
			hasSecrets(t, b)
			if got := b.s.Settings().LogLevel; got != "debug" || subURL(b, "cafe0002") != "https://b.example/new" {
				t.Fatalf("lost what was changed here: %q, %q", got, subURL(b, "cafe0002"))
			}
			if c.manual {
				if syncBytes(t, dir) != file {
					t.Error("written without being asked to")
				}
				if st := b.s.ConfigSyncStatus(); !st.PendingLocal || st.Error != "" || st.Pending != nil || len(st.MissingSecrets) > 0 {
					t.Errorf("status = %+v", st)
				}
				must(t, second(b.s.SyncConfigNow(model.SyncDirPush)))
			}
			step(b)
			undo()
			writeNow(b)
			step(b)
			doc := readSync(t, dir)
			if doc.Settings.LogLevel != "debug" || len(doc.Subscriptions) != 3 {
				t.Errorf("not written: %q, %d subscriptions", doc.Settings.LogLevel, len(doc.Subscriptions))
			}
			key, err := b.s.keyFor(doc)
			must(t, err)
			plain, webdav := unsealDocWithKey(doc, key.key)
			links := map[string]string{}
			for _, sub := range plain.Subscriptions {
				links[sub.ID] = sub.URL
			}
			if links["cafe0001"] != sealLink || links["cafe0002"] != "https://b.example/new" || plain.ManualNodes[0].Password != "node-pw" || webdav != sealDAV {
				t.Errorf("the file lost a link or a password: %+v %+v %q", plain.Subscriptions, plain.ManualNodes, webdav)
			}
		})
	}
}

// Both sides changed: the user is asked, and neither side has moved.
func TestUnlockAsksWhenBothChanged(t *testing.T) {
	for _, manual := range []bool{false, true} {
		for _, restart := range []bool{false, true} {
			a, b, dir := lateDevice(t)
			must(t, b.s.SetConfigSyncAuto(!manual))
			setLevel(t, b, "debug")
			setLevel(t, a, "warning")
			step(a)
			file := syncBytes(t, dir)
			if restart {
				reopenAs(t, b)
			}
			must(t, b.s.UnlockSync(sealPass))
			stepsOf(t, b, 2)
			asksWithout(t, b, dir, "debug", file)
			hasSecrets(t, b)

			// this side chosen, nothing of the file's is lost for the others
			must(t, second(b.s.SyncConfigNow(model.SyncDirPush)))
			markDirty(a)
			stepsOf(t, a, 2)
			if a.s.Settings().LogLevel != "debug" {
				t.Error("not written")
			}
			hasSecrets(t, a)
		}
	}
}

// With nothing changed here the file is loaded, as before.
func TestUnlockLoadsTheFile(t *testing.T) {
	a, b, _ := lateDevice(t)
	must(t, b.s.UnlockSync(sealPass))
	hasSecrets(t, b)
	must(t, b.s.ForgetSyncPassphrase())
	setLevel(t, a, "warning")
	step(a)
	must(t, b.s.UnlockSync(sealPass))
	if st := b.s.ConfigSyncStatus(); b.s.Settings().LogLevel != "warning" || st.Pending != nil {
		t.Errorf("not loaded: %q %+v", b.s.Settings().LogLevel, st)
	}
}

// A link changed while this device had no key is not in the file, which has the
// old one still: that does not come back unasked.
func TestUnlockAsksAboutAnotherLink(t *testing.T) {
	const link = "https://a.example/sub?token=NEW"
	for _, manual := range []bool{false, true} {
		h, _, dir := sealedDevice(t)
		step(h)
		must(t, h.s.SetConfigSyncAuto(!manual))
		must(t, h.s.ForgetSyncPassphrase())
		sub, _ := h.store.Get("cafe0001")
		sub.URL = link
		must(t, second(h.store.Put(sub)))
		h.s.refreshStore(TopicSubs)
		markDirty(h)
		stepsOf(t, h, 2)
		must(t, h.s.UnlockSync(sealPass))
		stepsOf(t, h, 2)
		if got := subURL(h, "cafe0001"); got != link || !h.s.askedAbout(syncPath(dir)) {
			t.Errorf("by hand %v: link %q, asked %v", manual, got, h.s.askedAbout(syncPath(dir)))
		}
	}
}

// ---- this machine's configuration chosen, and not written ----

func TestUseLocalNotWritten(t *testing.T) {
	for _, c := range []struct {
		name                    string
		sealed, manual, restart bool
	}{
		{name: "plain"},
		{name: "plain, restarted", restart: true},
		{name: "sealed", sealed: true},
		{name: "sealed, restarted", sealed: true, restart: true},
		{name: "sealed, by hand", sealed: true, manual: true},
		{name: "sealed, by hand, restarted", sealed: true, manual: true, restart: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			var a *harness
			var dir string
			b, _, _ := syncHarness(t)
			if c.sealed {
				a, _, dir = sealedDevice(t)
				step(a)
				must(t, second(b.s.ImportConfigFile(syncPath(dir), sealPass))) // it has the key now
			} else {
				a, _, dir = syncHarness(t)
				must(t, a.s.SetConfigSync(model.SyncFolder, dir, ""))
			}
			setLevel(t, a, "warning")
			step(a)
			must(t, b.s.SetConfigSyncAuto(!c.manual))
			setLevel(t, b, "debug")
			file := syncBytes(t, dir)
			undo := readOnly(t, dir)
			if err := b.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseLocal); err == nil || !strings.Contains(err.Error(), "写入同步文件失败") {
				t.Fatalf("the user is not told: %v", err)
			}
			if c.restart {
				reopenAs(t, b)
			}
			stepsOf(t, b, 3)
			asksWithout(t, b, dir, "debug", file)
			undo()
			writeNow(b)
			stepsOf(t, b, 3)
			asksWithout(t, b, dir, "debug", file) // still for the user, as any other question
			must(t, second(b.s.SyncConfigNow(model.SyncDirPush)))
			stepsOf(t, b, 1)
			if st := b.s.ConfigSyncStatus(); fileLevel(t, dir) != "debug" || st.State != model.SyncStateOK || st.Error != "" || b.s.askedAbout(syncPath(dir)) {
				t.Errorf("file %q, status %+v", fileLevel(t, dir), st)
			}
		})
	}
}

// Where the settings are not stored, sync may be on all the same for this run:
// the choice counts as long as it is, and no longer.
func TestUseLocalNotTurnedOn(t *testing.T) {
	a, _, dir := syncHarness(t)
	must(t, a.s.SetConfigSync(model.SyncFolder, dir, ""))
	b, _, _ := syncHarness(t)
	setLevel(t, b, "debug")
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("no file that cannot be written")
	}
	must(t, os.MkdirAll(filepath.Join(b.s.opt.DataDir, syncBackupDir), 0o700))
	must(t, os.Chmod(b.s.opt.DataDir, 0o500))
	t.Cleanup(func() { _ = os.Chmod(b.s.opt.DataDir, 0o700) })
	err := b.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseLocal)
	must(t, os.Chmod(b.s.opt.DataDir, 0o700))
	stepsOf(t, b, 3)
	if err == nil || b.s.syncActive() != b.s.askedAbout(syncPath(dir)) || b.s.Settings().LogLevel != "debug" {
		t.Errorf("err %v, on %v, asked %v", err, b.s.syncActive(), b.s.askedAbout(syncPath(dir)))
	}
}

// Without a file there is nothing to choose: the user is told, and the
// background writes it once it can.
func TestFirstFileNotWritten(t *testing.T) {
	h, _, dir := syncHarness(t)
	undo := readOnly(t, dir)
	if err := h.s.SetConfigSync(model.SyncFolder, dir, ""); err == nil {
		t.Fatal("the user is not told")
	}
	h.s.TakeNotices()
	stepsOf(t, h, 3)
	if n := h.s.TakeNotices(); len(n) != 0 {
		t.Errorf("told again: %+v", n)
	}
	undo()
	writeNow(h)
	step(h)
	if st := h.s.ConfigSyncStatus(); fileLevel(t, dir) != h.s.Settings().LogLevel || st.State != model.SyncStateOK || st.Error != "" {
		t.Errorf("status = %+v", st)
	}
}

// ---- both changed while sync waited ----

// While a write fails the file may change too: then neither side goes over the
// other unasked.
func TestBothChangedWhileNotWritten(t *testing.T) {
	for _, restart := range []bool{false, true} {
		a, _, dir := sealedDevice(t)
		b := otherDevice(t, a, dir)
		undo := readOnly(t, dir)
		setLevel(t, b, "debug")
		step(b)
		undo()
		setLevel(t, a, "warning")
		step(a)
		file := syncBytes(t, dir)
		if restart {
			reopenAs(t, b)
		}
		stepsOf(t, b, 3)
		asksWithout(t, b, dir, "debug", file)
	}
}

// waitingDevice syncs with folder and is then opened by a keychain that gives
// nothing: change writes another log level into the file, as another device.
func waitingDevice(t *testing.T, manual bool) (l *lockedData, s *Service, folder string, change func(level string)) {
	t.Helper()
	folder = t.TempDir()
	l = newLockedData(t, nil)
	s, _ = l.openWithSecrets(l.ks)
	s.cs.debounce = 1
	must(t, s.SetConfigSync(model.SyncFolder, folder, ""))
	must(t, s.SetSyncPassphrase(sealPass))
	must(t, s.SetConfigSyncAuto(!manual))
	key, err := s.keyFor(readSync(t, folder))
	must(t, err)
	s.Shutdown()
	change = func(level string) {
		t.Helper()
		doc := readSync(t, folder)
		doc.Settings.LogLevel = level
		must(t, syncfile.StampDoc(&doc, key.key, doc.Encryption.Seq+1))
		must(t, os.WriteFile(syncPath(folder), syncfile.Encode(doc), 0o600))
	}
	return l, s, folder, change
}

// While sync waits for the keychain both sides may change for days: what comes
// of it is as after a folder that could not be read.
func TestBothChangedWhileKeychainWaits(t *testing.T) {
	for _, c := range []struct {
		name            string
		here, there     string
		manual, running bool // running: allowed in the same run
	}{
		{name: "both", here: "debug", there: "warning"},
		{name: "both, running", here: "debug", there: "warning", running: true},
		{name: "both, by hand", here: "debug", there: "warning", manual: true},
		{name: "here", here: "debug"},
		{name: "there", there: "warning"},
	} {
		t.Run(c.name, func(t *testing.T) {
			l, _, folder, change := waitingDevice(t, c.manual)
			var ks SecretStore = &deniedSecrets{}
			if c.running {
				asks := l.allowing()
				asks.free[syncKeySecret] = true
				ks = asks
			}
			s, _ := l.openWithSecrets(ks)
			s.cs.debounce = 1
			s.markSyncDirty()
			s.syncStep()
			if st := s.ConfigSyncStatus(); !c.manual && !st.Paused {
				t.Fatalf("not paused: %+v", st)
			}
			if c.here != "" {
				set := s.Settings()
				set.LogLevel = c.here
				must(t, s.SaveSettings(set))
			}
			if c.there != "" {
				change(c.there)
			}
			if c.running {
				must(t, allowKeychain(s))
			} else {
				s.Shutdown()
				s, _ = l.openWithSecrets(l.ks)
				s.cs.debounce = 1
			}
			s.markSyncDirty()
			if c.manual {
				if err := second(s.SyncConfigNow(model.SyncDirBoth)); !errors.Is(err, ErrConfigSyncChoice) {
					t.Errorf("err = %v", err)
				}
			}
			for range 3 {
				time.Sleep(time.Millisecond)
				s.syncStep()
			}
			st, here, there := s.ConfigSyncStatus(), s.Settings().LogLevel, fileLevel(t, folder)
			if c.here != "" && c.there != "" {
				if here != c.here || there != c.there || st.Pending == nil || st.Pending.Reason != model.SyncPendingBoth {
					t.Errorf("here %q, there %q, not asked: %s %+v", here, there, st.Error, st)
				}
				return
			}
			if want := c.here + c.there; here != want || there != want || st.Pending != nil || st.State != model.SyncStateOK {
				t.Errorf("here %q, there %q, want %q: %+v", here, there, want, st)
			}
		})
	}
}

// The same where only the key of the sync passphrase cannot be read.
func TestBothChangedWhileSyncKeyWaits(t *testing.T) {
	for _, restart := range []bool{false, true} {
		a, _, dir := sealedDevice(t)
		b := otherDevice(t, a, dir)
		ks := b.s.cs.secrets.(*fakeSecrets)
		forgetSeal(b)
		b.s.cs.secrets = &flakySecrets{fakeSecrets: ks, gets: map[string]int{syncKeySecret: 1 << 30}, sets: map[string]int{}}
		step(b)
		setLevel(t, b, "debug")
		setLevel(t, a, "warning")
		step(a)
		file := syncBytes(t, dir)
		step(b)
		b.s.cs.secrets = ks
		if restart {
			reopenAs(t, b)
		}
		b.s.retrySecrets()
		stepsOf(t, b, 2)
		asksWithout(t, b, dir, "debug", file)
	}
}

// ---- changed while it is written ----

// What is changed here while writing the file waits for the keychain is written
// next, not forgotten.
func TestChangedWhileWriting(t *testing.T) {
	for _, c := range []struct {
		name string
		do   func(h *harness) // what waits, called by the user's hand or the loop
		by   bool             // by hand
	}{
		{name: "step", do: step},
		{name: "upload", by: true, do: func(h *harness) { _, _ = h.s.SyncConfigNow(model.SyncDirPush) }},
		{name: "sync now", by: true, do: func(h *harness) { _, _ = h.s.SyncConfigNow(model.SyncDirBoth) }},
	} {
		for _, sealed := range []bool{false, true} {
			for _, restart := range []bool{false, true} {
				name := c.name
				if sealed {
					name += ", sealed"
				}
				if restart {
					name += ", restarted"
				}
				t.Run(name, func(t *testing.T) {
					h, ks, dir := syncHarness(t)
					if sealed {
						h, ks, dir = sealedDevice(t)
					} else {
						must(t, h.s.SetConfigSync(model.SyncFolder, dir, ""))
					}
					must(t, h.s.SetConfigSyncAuto(!c.by))
					step(h)
					if restart { // the first look stores every link again
						reopenAs(t, h)
					}
					listens(t, h)
					if !restart {
						stepsOf(t, h, 2)
					}
					hk := &onSecret{fakeSecrets: ks, key: syncfile.SubscriptionKey("cafe0009"), then: func() { userLevel(t, h, "debug") }}
					h.s.cs.secrets = hk
					addSub(t, h, "cafe0009", "https://b.example/x")
					c.do(h)
					if hk.then != nil {
						t.Fatal("the keychain was not asked")
					}
					waitEmitterIdle(t, h.s.em)
					if c.by {
						if st := h.s.ConfigSyncStatus(); st.PendingLocal != (fileLevel(t, dir) != "debug") {
							t.Errorf("the file has %q, and it says %v", fileLevel(t, dir), st.PendingLocal)
						}
						must(t, h.s.SetConfigSyncAuto(true))
					}
					stepsOf(t, h, 4)
					if got := fileLevel(t, dir); got != "debug" {
						t.Errorf("the file has %q", got)
					}
				})
			}
		}
	}
}

// Where the text of the file stays the same, as for a link that is a reference
// there, too.
func TestChangedWhileNothingIsWritten(t *testing.T) {
	for name, do := range map[string]func(h *harness){
		"step":     step,
		"upload":   func(h *harness) { must(t, second(h.s.SyncConfigNow(model.SyncDirPush))) },
		"sync now": func(h *harness) { must(t, second(h.s.SyncConfigNow(model.SyncDirBoth))) },
	} {
		h, ks, dir := syncHarness(t)
		addSub(t, h, "cafe0009", "https://b.example/x")
		must(t, h.s.SetConfigSync(model.SyncFolder, dir, ""))
		step(h)
		listens(t, h)
		stepsOf(t, h, 2)
		hk := &onSecret{fakeSecrets: ks, key: syncfile.SubscriptionKey("cafe0009"), then: func() { userLevel(t, h, "debug") }}
		h.s.cs.secrets = hk
		addSub(t, h, "cafe0009", "https://b.example/y")
		do(h)
		stepsOf(t, h, 4)
		if got := fileLevel(t, dir); hk.then != nil || got != "debug" {
			t.Errorf("%s: asked %v, the file has %q", name, hk.then == nil, got)
		}
	}
}

// A write that fails leaves the change to be written.
func TestNotWrittenIsStillToWrite(t *testing.T) {
	for _, restart := range []bool{false, true} {
		h, _, dir := syncHarness(t)
		must(t, h.s.SetConfigSync(model.SyncFolder, dir, ""))
		step(h)
		listens(t, h)
		stepsOf(t, h, 2)
		undo := readOnly(t, dir)
		userLevel(t, h, "debug")
		stepsOf(t, h, 2)
		undo()
		if restart {
			reopenAs(t, h)
		} else {
			writeNow(h)
		}
		stepsOf(t, h, 2)
		if got := fileLevel(t, dir); got != "debug" || isStopped(t, h, dir) {
			t.Errorf("restarted %v: the file has %q, stopped %v", restart, got, isStopped(t, h, dir))
		}
	}
}

// ---- what is said ----

// An error goes with what it was about: after a write that worked there is none,
// and an upload says how it went, not how an earlier one did.
func TestUploadSaysHowItWent(t *testing.T) {
	for _, manual := range []bool{false, true} {
		for _, dirn := range []string{model.SyncDirPush, model.SyncDirBoth} {
			h, _, dir := syncHarness(t)
			must(t, h.s.SetConfigSync(model.SyncFolder, dir, ""))
			must(t, h.s.SetConfigSyncAuto(!manual))
			step(h)
			undo := readOnly(t, dir)
			setLevel(t, h, "debug")
			for range 2 {
				if res, err := h.s.SyncConfigNow(dirn); err == nil {
					t.Errorf("not written, and says %+v", res)
				}
			}
			if st := h.s.ConfigSyncStatus(); st.State != model.SyncStateError || !st.WriteFailed || !strings.Contains(st.Error, "写入同步文件失败") {
				t.Errorf("status = %+v", st)
			}
			undo()
			res, err := h.s.SyncConfigNow(dirn) // at once, however long the background waits
			st := h.s.ConfigSyncStatus()
			if err != nil || res.Action != "pushed" || fileLevel(t, dir) != "debug" {
				t.Errorf("%+v, %v, the file has %q", res, err, fileLevel(t, dir))
			}
			if st.State != model.SyncStateOK || st.Error != "" || st.WriteFailed {
				t.Errorf("status = %+v", st)
			}
			if _, stands := h.s.standing(EvSyncRefused); stands {
				t.Error("the notice stands")
			}
		}
	}
}

// An upload over a file that was refused works, and the refusal is over.
func TestUploadOverARefusedFile(t *testing.T) {
	h, _, dir := syncHarness(t)
	must(t, h.s.SetConfigSync(model.SyncFolder, dir, ""))
	step(h)
	must(t, os.WriteFile(syncPath(dir), []byte("format: 1\nsettings:\n  mixedPort: lots\n"), 0o600))
	step(h)
	if st := h.s.ConfigSyncStatus(); st.Error == "" || st.WriteFailed {
		t.Fatalf("not refused: %+v", st)
	}
	undo := readOnly(t, dir)
	if err := second(h.s.SyncConfigNow(model.SyncDirPush)); err == nil {
		t.Error("not written, and says nothing")
	}
	undo()
	res, err := h.s.SyncConfigNow(model.SyncDirPush)
	if st := h.s.ConfigSyncStatus(); err != nil || res.Action != "pushed" || st.State != model.SyncStateOK || st.Error != "" {
		t.Errorf("%+v, %v: %+v", res, err, st)
	}
}

// A folder that can be read and not written is told of once, and tried again
// later and later; another change here is no reason to.
func TestNotWrittenToldOnce(t *testing.T) {
	h, _, dir := syncHarness(t)
	must(t, h.s.SetConfigSync(model.SyncFolder, dir, ""))
	step(h)
	listens(t, h)
	stepsOf(t, h, 2)
	readOnly(t, dir)
	userLevel(t, h, "debug")
	h.s.TakeNotices()
	logged := func() int {
		data, _ := os.ReadFile(filepath.Join(h.s.opt.DataDir, "errors.jsonl"))
		return strings.Count(string(data), "\n")
	}
	before := logged()
	step(h)
	n := h.s.TakeNotices()
	if len(n) != 1 || n[0].Event != EvSyncRefused || n[0].Title != "配置没有同步" {
		t.Fatalf("told: %+v", n)
	}
	if text := h.s.ConfigSyncStatus().Error; strings.Contains(text, ".tmp-") {
		t.Errorf("another text each time: %s", text)
	}
	first := logged()
	if first-before > 1 {
		t.Errorf("%d lines", first-before)
	}
	tries := func() int { h.s.cs.mu.Lock(); defer h.s.cs.mu.Unlock(); return h.s.cs.unwritten.tries }
	userLevel(t, h, "warning")
	stepsOf(t, h, 3)
	if tries() != 1 {
		t.Errorf("tried %d times in a second", tries())
	}
	var waits []time.Duration
	for range 7 {
		h.s.cs.mu.Lock()
		waits = append(waits, time.Until(h.s.cs.unwritten.retryAt).Round(time.Minute))
		h.s.cs.mu.Unlock()
		writeNow(h)
		step(h)
	}
	if want := []time.Duration{1, 2, 4, 8, 16, 32, 60}; !slices.EqualFunc(waits, want, func(a, b time.Duration) bool { return a == b*time.Minute }) {
		t.Errorf("waits = %v", waits)
	}
	if n := h.s.TakeNotices(); len(n) != 0 || logged() != first {
		t.Errorf("told again: %+v, %d lines", n, logged()-first)
	}
}

// ---- what is not uploaded yet ----

// Whether there is something to upload is what the two sides have, not what was
// touched.
func TestPendingLocalIsWhatDiffers(t *testing.T) {
	h, _, dir := sealedDevice(t)
	step(h)
	other := otherDevice(t, h, dir)
	must(t, h.s.SetConfigSyncAuto(false))
	listens(t, h)
	pending := func(when string, want bool) {
		t.Helper()
		waitEmitterIdle(t, h.s.em)
		if got := h.s.ConfigSyncStatus().PendingLocal; got != want {
			t.Errorf("%s: %v", when, got)
		}
	}
	pending("nothing changed", false)
	was := h.s.Settings().LogLevel
	userLevel(t, h, "debug")
	pending("changed", true)
	userLevel(t, h, was)
	pending("changed back", false)
	userLevel(t, h, "debug")
	must(t, second(h.s.SyncConfigNow(model.SyncDirPush)))
	pending("uploaded", false)
	step(other)
	setLevel(t, other, "warning")
	step(other)
	must(t, second(h.s.SyncConfigNow(model.SyncDirPull)))
	pending("downloaded", false)
	must(t, h.s.SetWebDAVPassword("another"))
	pending("another password", true)
	must(t, second(h.s.SyncConfigNow(model.SyncDirPush)))
	pending("password uploaded", false)
	userLevel(t, h, "error")
	reopenAs(t, h)
	pending("changed, after a restart", true)
}

// ---- a new key that waits for the user ----

// newKeyDevice syncs with folder; its local key is lost, and all that is left
// is the user's yes to a new one. The key of the passphrase is there.
func newKeyDevice(t *testing.T, manual bool) (l *lockedData, open func() (*Service, *fakeSecrets), folder string, other *harness) {
	t.Helper()
	l, _, _ = oldBackup(t)
	folder = t.TempDir()
	sync := newFakeSecrets()
	ks := newLockedKeychain(nil)
	first, _ := l.openWithSecrets(l.ks)
	first.cs.secrets, first.cs.debounce = sync, 1
	must(t, first.SetConfigSync(model.SyncFolder, folder, ""))
	must(t, first.SetSyncPassphrase(sealPass))
	must(t, first.SetConfigSyncAuto(!manual))
	other, _, _ = syncHarness(t)
	must(t, other.store.Delete("s1")) // no ID that a real store takes
	other.s.refreshStore(TopicSubs)
	must(t, other.s.SetConfigSync(model.SyncFolder, folder, model.SyncUseFile))
	must(t, other.s.UnlockSync(sealPass))
	step(other)
	must(t, second(first.SyncConfigNow(model.SyncDirBoth)))
	first.Shutdown()
	return l, func() (*Service, *fakeSecrets) {
		t.Helper()
		s, _ := l.openWithSecrets(ks)
		s.cs.secrets, s.cs.debounce = sync, 1
		s.cs.paused.Store(true)
		return s, sync
	}, folder, other
}

// inData reports whether a file of the data directory has text.
func inData(t *testing.T, dir, text string) bool {
	t.Helper()
	found := false
	must(t, filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		found = found || strings.Contains(string(data), text)
		return err
	}))
	return found
}

func stepNow(s *Service) {
	time.Sleep(2 * time.Millisecond)
	s.syncStep()
	time.Sleep(2 * time.Millisecond)
	s.dataSyncStep(!s.syncSettings().Manual)
	time.Sleep(2 * time.Millisecond)
}

// While a new key waits for the user, sync neither stores a link in the clear
// nor writes; it says why, and goes on once there is one.
func TestSyncWaitsForNewKey(t *testing.T) {
	const link = "https://b.example/sub?token=SECRET9"
	for _, c := range []struct {
		name                  string
		here, manual, restart bool
	}{
		{name: "changed there"},
		{name: "changed there, restarted", restart: true},
		{name: "both", here: true},
		{name: "both, restarted", here: true, restart: true},
		{name: "by hand", here: true, manual: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			l, open, folder, other := newKeyDevice(t, c.manual)
			s, _ := open()
			if c.here {
				set := s.Settings()
				set.LogLevel = "debug"
				must(t, s.SaveSettings(set)) // what the user does is stored as ever
				s.markSyncDirty()
			}
			addSub(t, other, "cafe0009", link)
			setLevel(t, other, "warning")
			step(other)
			file := syncBytes(t, folder)
			stepNow(s)
			if c.restart {
				s.Shutdown()
				s, _ = open()
				stepNow(s)
			}
			for range 2 {
				stepNow(s)
			}
			st := s.ConfigSyncStatus()
			if !st.Paused || st.NewKeyBackups != 1 || st.Error != "配置同步已暂停：本机的加密密钥不见了。请先新建密钥。" {
				t.Errorf("status = %+v", st)
			}
			for what, err := range map[string]error{
				"upload":     second(s.SyncConfigNow(model.SyncDirPush)),
				"download":   second(s.SyncConfigNow(model.SyncDirPull)),
				"passphrase": s.SetSyncPassphrase(""),
				"data":       s.retryDataSync(),
			} {
				if _, ok := NewKeyNeeded(err); !ok {
					t.Errorf("%s = %v", what, err)
				}
			}
			if inData(t, l.dir, link) || s.Settings().LogLevel == "warning" || syncBytes(t, folder) != file {
				t.Fatalf("loaded %v (%q) or written %v", inData(t, l.dir, link), s.Settings().LogLevel, syncBytes(t, folder) != file)
			}

			must(t, s.NewLocalKey())
			for range 3 {
				stepNow(s)
			}
			st = s.ConfigSyncStatus()
			if st.Paused || st.NewKeyBackups != 0 {
				t.Errorf("still paused: %+v", st)
			}
			if c.manual {
				if st.Error != "" || syncBytes(t, folder) != file {
					t.Errorf("by hand: %+v", st)
				}
				if err := second(s.SyncConfigNow(model.SyncDirBoth)); !errors.Is(err, ErrConfigSyncChoice) {
					t.Errorf("sync now = %v", err)
				}
				st = s.ConfigSyncStatus()
			}
			if c.here {
				if st.Pending == nil || st.Pending.Reason != model.SyncPendingBoth || s.Settings().LogLevel != "debug" || syncBytes(t, folder) != file {
					t.Errorf("not asked: %+v", st)
				}
				return
			}
			if _, ok := s.d.store.Get("cafe0009"); !ok || s.Settings().LogLevel != "warning" || st.State != model.SyncStateOK {
				t.Errorf("not loaded: %+v", st)
			}
			if inData(t, l.dir, link) {
				t.Error("stored in the clear")
			}
		})
	}
}

// What the user enters goes on being stored first, and sync that waits for a new
// key fails to write nothing of it.
func TestNewKeyThenNotWritten(t *testing.T) {
	_, open, folder, _ := newKeyDevice(t, false)
	s, _ := open()
	set := s.Settings()
	set.LogLevel = "debug"
	must(t, s.SaveSettings(set))
	s.markSyncDirty()
	stepNow(s)
	undo := readOnly(t, folder)
	must(t, s.NewLocalKey())
	stepNow(s) // the folder is seen again
	stepNow(s)
	if st := s.ConfigSyncStatus(); st.Paused || !st.WriteFailed {
		t.Errorf("status = %+v", st)
	}
	undo()
	s.cs.mu.Lock()
	s.cs.unwritten.retryAt = time.Time{}
	s.cs.mu.Unlock()
	stepNow(s)
	if st := s.ConfigSyncStatus(); fileLevel(t, folder) != "debug" || st.State != model.SyncStateOK || st.Error != "" {
		t.Errorf("the file has %q: %+v", fileLevel(t, folder), st)
	}
}

// The automatic sync of the subscriptions' data waits as well: the sources of an
// aggregate subscription have links.
func TestDataSyncWaitsForNewKey(t *testing.T) {
	saved := Secrets
	t.Cleanup(func() { Secrets = saved })
	Secrets = unsupportedSecrets{}
	a, sa, b, sb, _ := migrated(t)
	Secrets = newFakeSecrets()
	mustApply(t, b, mustPlan(t, b), nil)
	for range 3 {
		dataStep(b)
	}
	spec := dataSpec()
	spec.Sources[0].URL += "&k=loaded-secret"
	must(t, sa.SetAggregateSpec(dataAggID, spec))
	mustApply(t, a, mustPlan(t, a), nil)
	b.s.vaultErr = errVaultKeyMissing
	f := filepath.Join(b.s.opt.DataDir, syncBackupDir, "20261201-100000", "local", "aggregate-b2.json")
	must(t, os.MkdirAll(filepath.Dir(f), 0o700))
	must(t, os.WriteFile(f, []byte(profile.SealedPrefix+"AAAA"), 0o600))
	for range 4 {
		dataStep(b)
	}
	if got, _ := sb.AggregateSpec(dataAggID); got.Sources[0].URL == spec.Sources[0].URL {
		t.Error("loaded without a yes")
	}
	if e := b.s.ConfigSyncStatus().Data.Error; e != "" { // the sync itself says that it waits
		t.Errorf("a failure is told: %s", e)
	}
	must(t, os.Remove(f)) // as good as a yes
	for range 4 {
		dataStep(b)
	}
	if got, _ := sb.AggregateSpec(dataAggID); got.Sources[0].URL != spec.Sources[0].URL {
		t.Errorf("not loaded then: %+v", b.s.ConfigSyncStatus().Data)
	}
}
