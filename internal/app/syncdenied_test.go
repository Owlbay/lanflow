package app

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/syncfile"
)

// A sync folder the system does not let be read is read once: sync stops,
// says so where it is about, and goes on once the user picks a folder again.
func TestSyncFolderDenied(t *testing.T) {
	h, _, dir := syncHarness(t)
	if err := h.s.SetConfigSync(model.SyncFolder, dir, ""); err != nil {
		t.Fatal(err)
	}
	step(h)
	reads := 0
	denied := dir
	syncReadDir = func(d string) ([]os.DirEntry, error) {
		reads++
		if d == denied {
			return nil, &fs.PathError{Op: "open", Path: d, Err: fs.ErrPermission}
		}
		return os.ReadDir(d)
	}
	t.Cleanup(func() { syncReadDir = os.ReadDir })
	before := readSync(t, dir)

	step(h)
	h.s.dataSyncStep(true)
	step(h)
	if reads != 1 {
		t.Fatalf("read %d times", reads)
	}
	st := h.s.ConfigSyncStatus()
	if !st.Denied || st.State != model.SyncStateError || st.Error != "没有权限读取同步文件夹，同步已暂停。" {
		t.Fatalf("status %+v", st)
	}
	if !slices.Contains(h.s.skippedSubjects(), string(perm.SyncFolder)) {
		t.Fatalf("no notice: %q", h.s.skippedSubjects())
	}
	if i := slices.IndexFunc(h.s.Permissions(), func(p PermissionStatus) bool { return p.ID == perm.SyncFolder }); i < 0 || h.s.Permissions()[i].State != perm.Blocked {
		t.Fatalf("授权: %+v", h.s.Permissions())
	}

	// A change made here waits.
	set := h.s.Settings()
	set.LogLevel = "debug"
	if err := h.s.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	h.s.markSyncDirty()
	step(h)
	if got := readSync(t, dir); got.Settings.LogLevel != before.Settings.LogLevel {
		t.Fatal("written to a folder that is denied")
	}

	// Another click of the user's has it read again.
	if _, err := h.s.SyncConfigNow(model.SyncDirBoth); err == nil || reads != 2 {
		t.Fatalf("sync now: %v, read %d times", err, reads)
	}

	// Picking a folder that may not be read changes nothing.
	other := t.TempDir()
	denied = other
	if err := h.s.SetConfigSync(model.SyncFolder, other, ""); err == nil || h.s.Settings().Sync.Dir != dir {
		t.Fatalf("picked a denied folder: %v, %q", err, h.s.Settings().Sync.Dir)
	}
	denied = ""
	if err := h.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseLocal); err != nil {
		t.Fatal(err)
	}
	if st := h.s.ConfigSyncStatus(); st.Denied || st.Error != "" {
		t.Fatalf("after picking again: %+v", st)
	}
	if slices.Contains(h.s.skippedSubjects(), string(perm.SyncFolder)) {
		t.Fatal("the notice stays")
	}
}

// deniedSync is a folder sync stopped because the folder may not be read;
// reads counts the reading of it since, and allow lets it be read again.
func deniedSync(t *testing.T) (h *harness, dir string, reads *int, allow func()) {
	t.Helper()
	h, _, dir = syncHarness(t)
	if err := h.s.SetConfigSync(model.SyncFolder, dir, ""); err != nil {
		t.Fatal(err)
	}
	step(h)
	denied, n := true, 0
	syncReadDir = func(d string) ([]os.DirEntry, error) {
		n++
		if denied {
			return nil, &fs.PathError{Op: "open", Path: d, Err: fs.ErrPermission}
		}
		return os.ReadDir(d)
	}
	t.Cleanup(func() { syncReadDir = os.ReadDir })
	step(h)
	if !h.s.ConfigSyncStatus().Denied {
		t.Fatal("not denied")
	}
	return h, dir, &n, func() { denied = false }
}

// With the user there (the window comes to the front, 授权 opens) a denied
// folder is read once more; readable, sync goes on. By itself it is not.
func TestSyncFolderAllowedAgain(t *testing.T) {
	h, dir, reads, allow := deniedSync(t)
	*reads = 0
	step(h)
	h.s.dataSyncStep(true)
	if *reads != 0 {
		t.Fatalf("read in the background %d times", *reads)
	}
	h.s.recheckPermissions()
	if *reads != 1 || !h.s.ConfigSyncStatus().Denied {
		t.Fatalf("still denied: read %d times", *reads)
	}
	set := h.s.Settings()
	set.LogLevel = "debug"
	if err := h.s.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	h.s.markSyncDirty()
	allow()
	h.s.recheckPermissions()
	if st := h.s.ConfigSyncStatus(); st.Denied || st.Error != "" {
		t.Fatalf("after allowing: %+v", st)
	}
	// Not denied, the folder is not read for this: macOS may ask then.
	n := *reads
	h.s.recheckPermissions()
	if *reads != n {
		t.Fatal("read though not denied")
	}
	if slices.Contains(h.s.skippedSubjects(), string(perm.SyncFolder)) {
		t.Fatal("the notice stays")
	}
	step(h)
	if got := readSync(t, dir).Settings.LogLevel; got != "debug" {
		t.Fatalf("not synced: %q %+v", got, h.s.ConfigSyncStatus())
	}
}

// deniedDevice is a folder sync that was denied: allow lets it be read again,
// and change writes another log level there as another device would.
func deniedDevice(t *testing.T, sealed, restarted bool) (h *harness, dir string, allow func(), change func(string)) {
	t.Helper()
	var other *harness
	if sealed {
		h, _, dir = sealedDevice(t)
		other, _ = secondDevice(t, dir)
		if err := other.s.UnlockSync(sealPass); err != nil {
			t.Fatal(err)
		}
		step(other)
		markDirty(h)
		step(h)
	} else {
		h, _, dir = syncHarness(t)
		if err := h.s.SetConfigSync(model.SyncFolder, dir, ""); err != nil {
			t.Fatal(err)
		}
		step(h)
	}
	if restarted {
		reopenAs(t, h) // what is in memory is gone, and the first reading is refused
	}
	// The real listener: it marks a change at every change of the settings.
	h.s.cs.mu.Lock()
	h.s.cs.dirty = false
	h.s.cs.mu.Unlock()
	h.s.goBackground(h.s.configSyncLoop) // paused: it only listens
	if !waitFor(func() bool { h.s.cs.mu.Lock(); defer h.s.cs.mu.Unlock(); return h.s.cs.dirty }) {
		t.Fatal("the loop did not start")
	}
	denied := true
	syncReadDir = func(d string) ([]os.DirEntry, error) {
		if denied {
			return nil, &fs.PathError{Op: "open", Path: d, Err: fs.ErrPermission}
		}
		return os.ReadDir(d)
	}
	t.Cleanup(func() { syncReadDir = os.ReadDir })
	step(h)
	waitEmitterIdle(t, h.s.em)
	if !h.s.ConfigSyncStatus().Denied {
		t.Fatal("not denied")
	}
	change = func(level string) {
		t.Helper()
		if other == nil {
			writeExternal(t, dir, func(d *syncfile.Doc) { d.Settings.LogLevel = level })
			return
		}
		was := denied
		denied = false
		setLevel(t, other, level)
		step(other)
		denied = was
	}
	return h, dir, func() { denied = false }, change
}

func setLevel(t *testing.T, h *harness, level string) {
	t.Helper()
	set := h.s.Settings()
	set.LogLevel = level
	if err := h.s.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	waitEmitterIdle(t, h.s.em)
	markDirty(h)
}

// Picking a denied folder again takes sync up where it stopped: this side's
// changes are written, the file's alone are treated as in the background, and
// with both changed the user is asked and nothing moves until then. What is
// only in memory does not count.
func TestSyncFolderPickedAgain(t *testing.T) {
	for _, sealed := range []bool{false, true} {
		for _, restarted := range []bool{false, true} {
			for _, c := range []struct{ name, here, there string }{
				{"nothing changed", "", ""},
				{"changed here", "debug", ""},
				{"changed there", "", "warning"},
				{"both", "debug", "warning"},
			} {
				name := c.name + map[bool]string{true: ", sealed"}[sealed] + map[bool]string{true: ", restarted"}[restarted]
				t.Run(name, func(t *testing.T) {
					h, dir, allow, change := deniedDevice(t, sealed, restarted)
					before := h.s.Settings().LogLevel
					if c.here != "" {
						setLevel(t, h, c.here)
					}
					if c.there != "" {
						change(c.there)
					}
					file := syncBytes(t, dir)
					allow()
					err := h.s.SetConfigSync(model.SyncFolder, dir, "")
					waitEmitterIdle(t, h.s.em)
					st := h.s.ConfigSyncStatus()
					if st.Denied {
						t.Fatal("still denied")
					}
					both := c.here != "" && c.there != ""
					if both != errors.Is(err, ErrConfigSyncChoice) || !both && err != nil {
						t.Fatalf("err = %v", err)
					}
					here, there := h.s.Settings().LogLevel, readSync(t, dir).Settings.LogLevel
					switch {
					case both:
						// Unanswered (or called off): nothing moves, also
						// after a restart, and the page says so.
						for range 2 {
							markDirty(h)
							step(h)
							if st := h.s.ConfigSyncStatus(); st.Pending == nil {
								t.Fatalf("nothing said: %+v", st)
							}
							if got := h.s.Settings().LogLevel; got != c.here || syncBytes(t, dir) != file {
								t.Fatalf("moved without a choice: here %q", got)
							}
							reopenAs(t, h)
						}
						if _, err := h.s.SyncConfigNow(model.SyncDirPush); err != nil {
							t.Fatal(err)
						}
						if got := readSync(t, dir).Settings.LogLevel; got != c.here || h.s.askedAbout(filepath.Join(dir, syncfile.FileName)) {
							t.Fatalf("after choosing: %q", got)
						}
					case c.there != "" && !sealed: // not verified: it waits
						if here != before || syncBytes(t, dir) != file || st.Pending == nil || st.Pending.Reason != model.SyncUnverifiedUnsigned {
							t.Fatalf("here %q, pending %+v", here, st.Pending)
						}
					default:
						want := before
						if c.here+c.there != "" {
							want = c.here + c.there
						}
						if here != want || there != want || st.Pending != nil {
							t.Fatalf("here %q, there %q, want %q, pending %+v", here, there, want, st.Pending)
						}
					}
				})
			}
		}
	}
}

// The window coming to the front goes by the same rules as picking again.
func TestSyncFolderAllowedAgainBothChanged(t *testing.T) {
	h, dir, allow, change := deniedDevice(t, true, true)
	setLevel(t, h, "debug")
	change("warning")
	file := syncBytes(t, dir)
	allow()
	h.s.recheckPermissions()
	step(h)
	st := h.s.ConfigSyncStatus()
	if st.Denied || st.Pending == nil || st.Pending.Reason != model.SyncPendingBoth {
		t.Fatalf("status %+v", st)
	}
	if got := h.s.Settings().LogLevel; got != "debug" || syncBytes(t, dir) != file {
		t.Fatalf("moved without a choice: here %q", got)
	}
	// Loading it is the user's answer.
	if _, err := h.s.ConfirmSyncFile(st.Pending.Hash); err != nil {
		t.Fatal(err)
	}
	if got := h.s.Settings().LogLevel; got != "warning" || h.s.askedAbout(filepath.Join(dir, syncfile.FileName)) {
		t.Fatalf("after loading: %q", got)
	}
}

// iCloud Drive found not readable is not looked into again by itself.
func TestDeniedICloudIsNotReadAgain(t *testing.T) {
	h, _, _ := syncHarness(t)
	if err := os.MkdirAll(syncfile.ICloudDrive(h.s.cs.home), 0o700); err != nil {
		t.Fatal(err)
	}
	h.s.LookForICloud()
	if err := h.s.SetConfigSync(model.SyncICloud, "", ""); err != nil {
		t.Fatal(err)
	}
	step(h)
	syncReadDir = func(d string) ([]os.DirEntry, error) {
		return nil, &fs.PathError{Op: "open", Path: d, Err: fs.ErrPermission}
	}
	t.Cleanup(func() { syncReadDir = os.ReadDir })
	step(h)
	if !h.s.ConfigSyncStatus().Denied {
		t.Fatal("not denied")
	}
	read := func() time.Time {
		h.s.cs.mu.Lock()
		defer h.s.cs.mu.Unlock()
		return h.s.cs.icloudAt
	}
	h.s.invalidateICloudCache() // as if the 5 seconds were over
	step(h)
	h.s.dataSyncStep(true)
	h.s.ConfigSyncStatus()
	if !read().IsZero() {
		t.Fatal("read in the background")
	}
	h.s.recheckPermissions()
	if read().IsZero() {
		t.Fatal("not read with the user there")
	}
}

// The digest is of passwords too, so without secret.key it tells nothing.
func TestAgreedDigestIsKeyed(t *testing.T) {
	h, _, dir := syncHarness(t)
	if err := h.s.SetConfigSync(model.SyncFolder, dir, ""); err != nil {
		t.Fatal(err)
	}
	step(h)
	agreed := h.s.agreedDigest(filepath.Join(dir, syncfile.FileName))
	if agreed == "" || agreed != h.s.localDigest() {
		t.Fatalf("agreed %q, now %q", agreed, h.s.localDigest())
	}
	key := filepath.Join(h.s.opt.DataDir, installKeyFile)
	if err := os.WriteFile(key, make([]byte, installKeySize), 0o600); err != nil {
		t.Fatal(err)
	}
	if h.s.localDigest() == agreed {
		t.Fatal("the same with another key")
	}
	if err := os.WriteFile(key, []byte("short"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := h.s.localDigest(); got != "" {
		t.Fatalf("without a key: %q", got)
	}
}

// 重试 of the data once the folder may not be read says that, not what an
// earlier try failed for.
func TestDataRetryDenied(t *testing.T) {
	_, b, dir, _, sb := syncedPair(t)
	items := filepath.Join(dir, dataDirName, dataItemsDir)
	must(t, os.Chmod(items, 0o500))
	t.Cleanup(func() { _ = os.Chmod(items, 0o700) })
	must(t, sb.SetContent(dataLocalID, []byte("proxies: [from-b]\n")))
	b.s.markDataDirty()
	dataStep(b)
	stands(t, b, EvSyncDataFailed)
	syncReadDir = func(p string) ([]os.DirEntry, error) {
		return nil, &fs.PathError{Op: "open", Path: p, Err: fs.ErrPermission}
	}
	t.Cleanup(func() { syncReadDir = os.ReadDir })
	step(b)
	if err := b.s.RetryNotice(EvSyncDataFailed, ""); err == nil || err.Error() != errSyncDenied().Error() {
		t.Errorf("%v", err)
	}
}
