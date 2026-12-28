package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"lanflow/internal/model"
	"lanflow/internal/platform/netinfo"
	"lanflow/internal/platform/perm"
	"lanflow/internal/syncfile"
)

// nextWiFiRun has h begin another run on the same data, as far as its first look at
// the network.
func nextWiFiRun(t *testing.T, h *harness) {
	t.Helper()
	h.s.Shutdown()
	next, err := newServiceWith(h.s.opt, h.s.d)
	must(t, err)
	t.Cleanup(next.Shutdown)
	h.s = next
	must(t, next.RefreshNetwork())
	next.wifiCheck()
}

// seenFile is the file, nil when there is none.
func seenFile(t *testing.T, h *harness) []byte {
	t.Helper()
	data, err := os.ReadFile(h.s.wifiSeenPath())
	// Windows does not open a file while it is replaced or deleted.
	for end := time.Now().Add(5 * time.Second); beingReplaced(err) && time.Now().Before(end); {
		time.Sleep(time.Millisecond)
		data, err = os.ReadFile(h.s.wifiSeenPath())
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return data
}

// beingReplaced: ERROR_ACCESS_DENIED or ERROR_SHARING_VIOLATION on Windows.
func beingReplaced(err error) bool {
	var e syscall.Errno
	return runtime.GOOS == "windows" && errors.As(err, &e) && (e == 5 || e == 32)
}

// TestManualChoiceOutlivesTheRun: another run on the same network is no other
// network; one on another network is.
func TestManualChoiceOutlivesTheRun(t *testing.T) {
	for _, phone := range []bool{false, true} {
		if phone {
			asPhone(t)
		}
		for _, c := range []struct {
			name    string
			next    string // where the next run finds the machine
			offline bool   // but only after a while
			kept    bool
		}{
			{"the same network", "Office", false, true},
			{"the same network, late", "Office", true, true},
			{"another one and back", "Cafe", false, false},
		} {
			h, _ := permHarness(t, perm.Allowed)
			if phone {
				h.s.opt.NoBackupDir = filepath.Join(h.dir, "no-backup")
			}
			w := onWiFi(h, "Home")
			office, home := officeRule(t, h)
			noted(t, h, "Home")
			w.join("Office")
			h.s.recheck()
			if !using(h, office)() {
				t.Fatalf("phone %v, %s: the rule does not apply", phone, c.name)
			}
			must(t, h.s.UseSubscription(home))
			w.set(func() {
				if w.ssid = c.next; c.offline {
					w.ssid, w.err = "", netinfo.ErrNoNetwork
				}
			})
			nextWiFiRun(t, h)
			w.set(func() { w.ssid, w.err = c.next, nil })
			h.s.recheck()
			w.join("Office")
			h.s.recheck()
			if kept := using(h, home)(); kept != c.kept {
				t.Errorf("phone %v, %s: the manual choice stays: %v", phone, c.name, kept)
			}
			nextWiFiRun(t, h) // and once more
			if kept := using(h, home)(); kept != c.kept {
				t.Errorf("phone %v, %s, third run: the manual choice stays: %v", phone, c.name, kept)
			}
			h.s.Shutdown() // before asPhone
		}
	}
}

// TestRunOnAnotherNetworkApplies: the rule of the network the next run finds
// applies when it is another one than before, a cable included.
func TestRunOnAnotherNetworkApplies(t *testing.T) {
	for _, before := range []string{"Home", ""} {
		h, _ := permHarness(t, perm.Allowed)
		w := onWiFi(h, before)
		office, _ := officeRule(t, h)
		noted(t, h, before)
		w.join("Office")
		nextWiFiRun(t, h)
		if !using(h, office)() {
			t.Errorf("from %q: not switched", before)
		}
	}
}

// TestFirstRulesOutliveTheRun: the first rules are for the next network in
// another run as well, whether the network was noted or none could be read yet;
// those that wait for the permission still apply once it is given.
func TestFirstRulesOutliveTheRun(t *testing.T) {
	for _, c := range []struct {
		name     string
		read     error // how the name reads when the rule is made
		state    perm.State
		offline  bool // as the next run starts
		switches bool
	}{
		{"noted", nil, perm.Allowed, false, false},
		{"joining", netinfo.ErrNotYet, perm.Allowed, false, false},
		{"broken", errors.New("broken"), perm.Allowed, false, false},
		{"joining, and none at the start", netinfo.ErrNotYet, perm.Allowed, true, false},
		{"no network, so this is the next", netinfo.ErrNoNetwork, perm.Allowed, false, true},
		{"never asked", nil, perm.NotAsked, false, true},
		{"refused", nil, perm.Blocked, false, true},
	} {
		h, f := permHarness(t, c.state)
		w := onWiFi(h, "Office")
		w.set(func() { w.err = c.read })
		office, home := officeRule(t, h)
		h.s.wifiCheck()
		if c.offline {
			w.set(func() { w.err = netinfo.ErrNoNetwork })
			nextWiFiRun(t, h)
		}
		w.set(func() { w.ssid, w.err = "Office", nil })
		nextWiFiRun(t, h)
		if !c.state.Given() {
			if !using(h, home)() || w.count() > 0 {
				t.Errorf("%s: applied without the permission", c.name)
			}
			f.Set(perm.Location, perm.Allowed)
			h.s.recheckPermissions()
			waitFor(using(h, office))
		}
		if got := using(h, office)(); got != c.switches {
			t.Errorf("%s: switched %v", c.name, got)
		}
		w.join("Home")
		h.s.recheck()
		w.join("Office")
		h.s.recheck()
		if !using(h, office)() {
			t.Errorf("%s: not switched on joining it", c.name)
		}
	}
}

// TestFirstRulesPastUnknown: a system that does not tell for a moment how the
// permission stands took nothing away; the rules stay new.
func TestFirstRulesPastUnknown(t *testing.T) {
	h, f := permHarness(t, perm.Allowed)
	w := onWiFi(h, "Office")
	w.set(func() { w.err = netinfo.ErrNotYet })
	_, home := officeRule(t, h)
	h.s.wifiCheck()
	f.Set(perm.Location, perm.Unknown)
	h.s.wifiCheck()
	f.Set(perm.Location, perm.Allowed)
	w.set(func() { w.err = nil })
	nextWiFiRun(t, h)
	if !using(h, home)() {
		t.Error("switched")
	}
}

// TestWiFiSeenFile: it is there with the rules and the permission only, and
// tells no name.
func TestWiFiSeenFile(t *testing.T) {
	h, f := permHarness(t, perm.Allowed)
	w := onWiFi(h, "SecretNet")
	everyLook(h)
	if seenFile(t, h) != nil {
		t.Fatal("written without a rule")
	}
	office, _ := officeRule(t, h)
	noted(t, h, "SecretNet")
	there := func() bool { return seenFile(t, h) != nil }
	gone := func() bool { return seenFile(t, h) == nil }
	if !waitFor(there) {
		t.Fatal("not written")
	}
	h.s.wifiCheck()
	first := seenFile(t, h)
	if bytes.Contains(first, []byte("SecretNet")) {
		t.Fatalf("the file has %s", first)
	}
	if info, err := os.Stat(h.s.wifiSeenPath()); err != nil || info.Mode().Perm()&0o077 != 0 && runtime.GOOS != "windows" {
		t.Errorf("mode %v, %v", info.Mode(), err)
	}
	h.s.wifiCheck()
	if !bytes.Equal(seenFile(t, h), first) {
		t.Error("written again for the same network")
	}
	nextWiFiRun(t, h) // the salt is another each time, so two of them do not say that it is the same
	if again := seenFile(t, h); again == nil || bytes.Equal(again, first) {
		t.Errorf("after another run: %s", again)
	}

	f.Set(perm.Location, perm.Blocked)
	h.s.recheckPermissions() // no look at the network
	if !waitFor(gone) {      // a look in the background may be the one to delete it
		t.Error("there without the permission")
	}
	w.join("Home")
	h.s.recheck()
	if !gone() {
		t.Error("there again without the permission")
	}
	f.Set(perm.Location, perm.Unknown) // the system does not tell for now: nothing was taken away
	h.s.recheckPermissions()
	f.Set(perm.Location, perm.Allowed)
	h.s.recheckPermissions()
	if !waitFor(there) {
		t.Fatal("not written once allowed again")
	}
	f.Set(perm.Location, perm.Unknown)
	h.s.recheckPermissions()
	if gone() {
		t.Error("deleted though nothing was taken away")
	}
	f.Set(perm.Location, perm.Allowed)
	h.s.recheckPermissions()

	save(t, h, func(s *model.Settings) { s.SSIDRules = nil })
	if !gone() {
		t.Error("there without a rule")
	}
	save(t, h, func(s *model.Settings) { s.SSIDDefaultSub = office })
	if !waitFor(there) {
		t.Fatal("not written for the default")
	}
	h.s.Shutdown()
	path := filepath.Join(h.dir, settingsFile)
	data, err := os.ReadFile(path)
	must(t, err)
	without := bytes.ReplaceAll(data, []byte(`"SSIDDefaultSub": "`+office), []byte(`"SSIDDefaultSub": "`))
	if bytes.Equal(data, without) {
		t.Fatalf("no default in %s", data)
	}
	must(t, os.WriteFile(path, without, 0o600))
	nextWiFiRun(t, h) // the rules went while nobody looked
	if !gone() {
		t.Error("there after a run that finds no rule")
	}
}

// TestWiFiSeenFileDamaged: the rules run for the first network, as without the
// file, which is written anew.
func TestWiFiSeenFileDamaged(t *testing.T) {
	for _, data := range []string{"", "{", "{}", `{"salt":"AAAA","digest":"AAAA"}`, "gone"} {
		h, _ := permHarness(t, perm.Allowed)
		onWiFi(h, "Office")
		office, home := officeRule(t, h)
		noted(t, h, "Office")
		h.s.wifiCheck()
		h.s.Shutdown()
		if data == "gone" {
			must(t, os.Remove(h.s.wifiSeenPath()))
		} else {
			must(t, os.WriteFile(h.s.wifiSeenPath(), []byte(data), 0o600))
		}
		if !using(h, home)() {
			t.Fatal("switched in the first run")
		}
		nextWiFiRun(t, h)
		if !using(h, office)() {
			t.Errorf("%q: not switched", data)
		}
		must(t, h.s.UseSubscription(home))
		nextWiFiRun(t, h)
		if !using(h, home)() {
			t.Errorf("%q: the manual choice is lost in the run after", data)
		}
	}
}

// TestWiFiTakenAwayMeanwhile: a look at the network that was let through just
// before the permission was taken away does not bring the file back.
func TestWiFiTakenAwayMeanwhile(t *testing.T) {
	h, f := permHarness(t, perm.Allowed)
	onWiFi(h, "Office")
	officeRule(t, h)
	noted(t, h, "Office")
	for i := range 150 {
		f.Set(perm.Location, perm.Allowed)
		h.s.lookAtPermission(perm.Location)
		h.s.wifiCheck()
		var wg sync.WaitGroup
		wg.Go(h.s.wifiCheck)
		wg.Go(func() {
			for range i % 40 {
				runtime.Gosched()
			}
			f.Set(perm.Location, perm.Blocked)
			h.s.lookAtPermission(perm.Location)
		})
		wg.Wait()
		if !waitFor(func() bool { return seenFile(t, h) == nil }) { // another look may be the one to delete it
			t.Fatalf("round %d: there without the permission", i)
		}
	}
}

// TestWiFiSeenOutOfBackup: on a phone the system's backup leaves it out.
func TestWiFiSeenOutOfBackup(t *testing.T) {
	h, _ := permHarness(t, perm.Allowed)
	h.s.opt.NoBackupDir = filepath.Join(t.TempDir(), "no-backup")
	onWiFi(h, "Office")
	officeRule(t, h)
	noted(t, h, "Office")
	h.s.wifiCheck()
	if _, err := os.Stat(filepath.Join(h.s.opt.NoBackupDir, wifiSeenFile)); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(filepath.Join(h.dir, wifiSeenFile)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("in the data directory: %v", err)
	}
}

// TestWiFiSeenStaysHere: nothing that leaves this machine carries it.
func TestWiFiSeenStaysHere(t *testing.T) {
	seed := func(t *testing.T, h *harness) wifiSeen {
		t.Helper()
		h.s.d.perms = perm.NewFake(perm.Allowed).Items()
		onWiFi(h, "Office")
		officeRule(t, h)
		noted(t, h, "Office")
		h.s.wifiCheck()
		var w wifiSeen
		must(t, json.Unmarshal(seenFile(t, h), &w))
		if len(w.Digest) == 0 || len(w.Salt) == 0 {
			t.Fatalf("the file has %+v", w)
		}
		return w
	}
	check := func(t *testing.T, what string, w wifiSeen, text string) {
		t.Helper()
		if text == "" {
			t.Fatalf("%s is empty", what)
		}
		for _, no := range []string{wifiSeenFile, base64.StdEncoding.EncodeToString(w.Digest), base64.StdEncoding.EncodeToString(w.Salt)} {
			if strings.Contains(text, no) {
				t.Errorf("%s has %s", what, no)
			}
		}
	}
	tree := func(t *testing.T, dir string) string {
		t.Helper()
		var all strings.Builder
		must(t, filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			data, err := os.ReadFile(path)
			all.WriteString(path + "\n" + string(data) + "\n")
			return err
		}))
		return all.String()
	}
	unzip := func(t *testing.T, path string) string {
		t.Helper()
		zr, err := zip.OpenReader(path)
		must(t, err)
		defer zr.Close()
		var all strings.Builder
		for _, f := range zr.File {
			r, err := f.Open()
			must(t, err)
			data, err := io.ReadAll(r)
			must(t, err)
			r.Close()
			all.WriteString(f.Name + "\n" + string(data) + "\n")
		}
		return all.String()
	}

	t.Run("sync file", func(t *testing.T) {
		h, _, dir := syncHarness(t)
		w := seed(t, h)
		must(t, h.s.SetConfigSync(model.SyncFolder, dir, ""))
		step(h)
		check(t, "the sync folder", w, tree(t, dir))
	})
	t.Run("export", func(t *testing.T) {
		h, _ := packDevice(t, false)
		w := seed(t, h)
		dir := t.TempDir()
		must(t, h.s.ExportSettings(filepath.Join(dir, "lanflow.yaml"), true))
		check(t, "the settings file", w, tree(t, dir))
		pack := filepath.Join(dir, "export.lanflow")
		must(t, h.s.ExportLanflowPack(pack, "", true))
		data, err := os.ReadFile(pack)
		must(t, err)
		yaml, items, err := syncfile.UnpackLanflow(data)
		must(t, err)
		all := string(yaml)
		for _, it := range items {
			all += fmt.Sprintf("\n%s %s\n%s", it.Kind, it.ID, it.Plain)
		}
		check(t, "the data pack", w, all)
	})
	t.Run("WebDAV backup", func(t *testing.T) {
		h, dav := webdavHarness(t)
		w := seed(t, h)
		must(t, h.s.BackupNow())
		names := dav.names()
		dav.mu.Lock()
		defer dav.mu.Unlock()
		if len(names) != 1 {
			t.Fatalf("remote files = %q", names)
		}
		check(t, "the backup", w, names[0]+"\n"+string(dav.files[names[0]]))
	})
	t.Run("diagnostics", func(t *testing.T) {
		h, _ := permHarness(t, perm.Allowed)
		w := seed(t, h)
		path := filepath.Join(t.TempDir(), "diag.zip")
		must(t, h.s.ExportDiagnostics(path))
		check(t, "the diagnostics", w, unzip(t, path))
	})
}

// TestLocationListedOnceUsed: Location Services may be off, or the location
// not allowed, for a user who never had a use for it: 设置 › 授权 has nothing
// about it then (spec §4). Installing apps, which no one has allowed to begin
// with, is listed once wanted too; the other permissions stay as they are.
func TestLocationListedOnceUsed(t *testing.T) {
	missing := []perm.State{perm.Blocked, perm.Denied, perm.Restricted}
	listed := func(h *harness, id Permission) bool {
		for _, p := range h.s.Permissions() {
			if p.ID == id {
				return true
			}
		}
		return false
	}
	for _, st := range missing {
		h, _ := permHarness(t, st)
		onWiFi(h, "Office")
		everyLook(h)
		h.s.recheckPermissions()
		for _, id := range perm.All {
			if got := listed(h, id); got != (id != perm.Location && id != perm.InstallApps) {
				t.Errorf("%s, never used: %s listed: %v", st, id, got)
			}
		}
		officeRule(t, h) // it is needed
		if !waitFor(func() bool { return listed(h, perm.Location) }) {
			t.Errorf("%s: not listed with a rule", st)
		}
		save(t, h, func(s *model.Settings) { s.SSIDRules = nil })
		if !waitFor(func() bool { return !listed(h, perm.Location) }) {
			t.Errorf("%s: listed when the rule is gone", st)
		}
	}

	// A press on 添加规则… is a use of it, also when no prompt comes. The form
	// says what is wrong, and gets that from here.
	for _, st := range []perm.State{perm.Blocked, perm.Restricted} {
		h, f := permHarness(t, st)
		w := onWiFi(h, "Office")
		if _, err := h.s.CurrentWiFi(); err == nil {
			t.Fatal("read")
		}
		if !listed(h, perm.Location) || len(f.Requests()) > 0 || w.count() > 0 {
			t.Errorf("%s, pressed: %+v, asked for %v", st, h.s.Permissions(), f.Requests())
		}
		nextWiFiRun(t, h)
		h.s.recheckPermissions()
		if !listed(h, perm.Location) {
			t.Errorf("%s: not listed in the next run", st)
		}
	}

	// The background is no use of it, nor is a system that does not tell.
	b, _ := permHarness(t, perm.Restricted)
	_ = b.s.Authorize(OnSchedule, perm.Location, Work{})
	if listed(b, perm.Location) {
		t.Error("listed for the background")
	}

	h, f := permHarness(t, perm.NotAsked) // the user turns the prompt down
	onWiFi(h, "Office")
	f.Answer = func(context.Context, Permission) (perm.State, error) { return perm.Denied, nil }
	if _, err := h.s.CurrentWiFi(); err == nil || listed(h, perm.Location) {
		t.Errorf("listed before the prompt: %v", err)
	}
	_ = h.s.RequestPermissions([]Permission{perm.Location})
	if !listed(h, perm.Location) {
		t.Error("not listed after a refusal")
	}

	h, _ = permHarness(t, perm.Allowed) // by the system, as Windows does
	onWiFi(h, "Office")
	h.s.recheckPermissions()
	if listed(h, perm.Location) {
		t.Error("allowed, never used, and listed")
	}
	officeRule(t, h)
	if !waitFor(func() bool { return listed(h, perm.Location) }) {
		t.Error("allowed and used, and not listed")
	}
}

// TestWiFiNeedsPermission: the page says what the permission is for where the
// system wants one, and not where it does without; the service looks by itself,
// without a rule.
func TestWiFiNeedsPermission(t *testing.T) {
	for _, c := range []struct {
		name  string
		state perm.State // "" for a system without the item
		want  bool
	}{
		{"macOS, or Windows 11 24H2", perm.NotAsked, true},
		{"refused", perm.Blocked, true},
		{"allowed", perm.Allowed, false},
		{"24H2 does not tell", perm.NotNeeded, false}, // location_windows.go
		{"Windows 10", "", false},
	} {
		h, f := permHarness(t, c.state)
		if c.state == "" {
			h.s.d.perms = perm.Items{}
		}
		w := onWiFi(h, "Office")
		must(t, h.s.RefreshNetwork())
		if !waitFor(func() bool { return h.s.permissionSeen(perm.Location) }) {
			t.Fatalf("%s: nobody looked", c.name)
		}
		h.s.recheck() // which reads the network information anew
		if got := h.s.NetInfo().WiFiNeedsPermission; got != c.want {
			t.Errorf("%s: needed: %v", c.name, got)
		}
		if len(f.Requests()) > 0 || w.count() > 0 {
			t.Errorf("%s: asked for %v, read %d times", c.name, f.Requests(), w.count())
		}
		if c.state == perm.NotAsked {
			f.Set(perm.Location, perm.Allowed)
			h.s.recheckPermissions()
			if h.s.NetInfo().WiFiNeedsPermission {
				t.Errorf("%s: still needed once allowed", c.name)
			}
		}
	}
}
