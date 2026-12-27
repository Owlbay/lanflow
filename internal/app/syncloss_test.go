package app

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"lanflow/internal/core"
	"lanflow/internal/model"
	"lanflow/internal/syncfile"
)

// ---- lists that are empty, and lists the file does not have ----

// The last node or chain deleted is deleted everywhere.
func TestLastOneDeleted(t *testing.T) {
	for _, sealed := range []bool{true, false} {
		a, _, dir := syncHarness(t)
		must(t, a.s.SetConfigSync(model.SyncFolder, dir, ""))
		if sealed {
			must(t, a.s.SetSyncPassphrase(sealPass))
		}
		n := addNode(t, a, "N", model.ProxyTypeTrojan)
		must(t, second(a.store.SetProxyChains([]model.ProxyChain{{ID: "5e6f7a8b", Name: "C", Hops: []string{"N", "N2"}, Enabled: true}})))
		a.s.refreshStore(TopicProxies, TopicRules)
		waitEmitterIdle(t, a.s.em)
		markDirty(a)
		step(a)
		b, _ := secondDevice(t, dir)
		if sealed {
			must(t, b.s.UnlockSync(sealPass))
		}
		stepsOf(t, b, 1)
		if len(b.s.ManualNodes()) != 1 || len(b.s.ProxyChains()) != 1 {
			t.Fatal("not loaded")
		}
		must(t, a.s.DeleteManualNode(n.ID))
		must(t, second(a.s.SetProxyChains(nil)))
		waitEmitterIdle(t, a.s.em)
		markDirty(a)
		for range 2 {
			stepsOf(t, a, 1)
			stepsOf(t, b, 1)
			if p := b.s.ConfigSyncStatus().Pending; p != nil && p.Reason == model.SyncUnverifiedUnsigned {
				must(t, second(b.s.ConfirmSyncFile(p.Hash)))
			}
		}
		if x, y, z := len(a.s.ManualNodes()), len(b.s.ManualNodes()), len(readSync(t, dir).ManualNodes); x+y+z != 0 {
			t.Errorf("sealed %v: nodes: A %d, B %d, file %d", sealed, x, y, z)
		}
		if x, y, z := len(a.s.ProxyChains()), len(b.s.ProxyChains()), len(readSync(t, dir).ProxyChains); x+y+z != 0 {
			t.Errorf("sealed %v: chains: A %d, B %d, file %d", sealed, x, y, z)
		}
	}
}

// What stays here although the loaded file does not have it is still to be
// written, and not dropped unasked for the next version.
func TestKeptIsStillToWrite(t *testing.T) {
	const own = "cafe0077"
	for _, what := range []string{"the subscription in use", "manualNodes", "proxyChains"} {
		for _, mode := range []string{"by hand", "automatic", "not written, restarted"} {
			t.Run(what+", "+mode, func(t *testing.T) {
				t.Parallel()
				a, _, dir := syncHarness(t)
				must(t, a.s.SetConfigSync(model.SyncFolder, dir, ""))
				step(a)
				b, _ := secondDevice(t, dir)
				stepsOf(t, b, 1)
				must(t, b.s.SetConfigSyncAuto(mode != "by hand"))
				listens(t, b)
				has := func() bool { return true }
				switch what {
				case "manualNodes":
					addNode(t, b, "mine", model.ProxyTypeTrojan)
					has = func() bool { return passwordOf(b, "mine") == "node-pw" }
				case "proxyChains":
					must(t, second(b.store.SetProxyChains([]model.ProxyChain{{ID: "5e6f7a8b", Name: "mine", Hops: []string{"N1", "N2"}}})))
					b.s.refreshStore(TopicProxies, TopicRules)
					has = func() bool { return len(b.s.ProxyChains()) == 1 }
				default:
					must(t, second(b.store.Put(model.Subscription{ID: own, Name: "mine", Source: urlSubscriptionK, URL: "https://b.example/mine"})))
					must(t, b.store.SetCurrent(own))
					b.s.refreshStore(TopicSubs)
					has = func() bool { _, ok := b.store.Get(own); return ok }
				}
				waitEmitterIdle(t, b.s.em)
				// version is another one of a device that has none of it, says says
				// whether it says so
				version := func(level string, says bool) {
					doc := readSync(t, dir)
					doc.Settings.LogLevel = level
					doc.ManualNodes, doc.ProxyChains = []syncfile.ManualNode{}, []syncfile.Chain{}
					doc.Subscriptions = doc.Subscriptions[:0:0]
					text := syncfile.Encode(doc)
					if !says && what != "the subscription in use" {
						line := []byte(what + ": []\n")
						if !bytes.Contains(text, line) {
							t.Fatalf("no line %q:\n%s", line, text)
						}
						text = bytes.Replace(text, line, nil, 1)
					}
					must(t, os.WriteFile(syncPath(dir), text, 0o600))
				}
				version("warning", false)
				undo := func() {}
				if mode == "not written, restarted" {
					undo = readOnly(t, dir)
				}
				must(t, second(b.s.SyncConfigNow(model.SyncDirPull)))
				waitEmitterIdle(t, b.s.em)
				if !has() || b.s.Settings().LogLevel != "warning" {
					t.Fatal("not loaded as it should")
				}
				if mode == "automatic" {
					stepsOf(t, b, 1)
					doc := readSync(t, dir)
					n := map[string]int{"manualNodes": len(doc.ManualNodes), "proxyChains": len(doc.ProxyChains)}
					if n["the subscription in use"] = len(doc.Subscriptions); n[what] != 1 {
						t.Errorf("the file has %v", n)
					}
					return
				}
				if mode == "by hand" && !b.s.ConfigSyncStatus().PendingLocal {
					t.Error("nothing is said to be left to upload")
				}
				if what == "the subscription in use" {
					must(t, b.store.SetCurrent("s1")) // not what keeps it now
				}
				if mode != "by hand" {
					stepsOf(t, b, 1)
					undo()
					version("error", true)
					reopenAs(t, b)
					stepsOf(t, b, 2)
				} else {
					version("error", true)
					if err := second(b.s.SyncConfigNow(model.SyncDirBoth)); !errors.Is(err, ErrConfigSyncChoice) {
						t.Errorf("sync now = %v", err)
					}
				}
				if !has() || !b.s.askedAbout(syncPath(dir)) {
					t.Errorf("still here %v, asked %v", has(), b.s.askedAbout(syncPath(dir)))
				}
			})
		}
	}
}

// ---- changed here while a version of the file was not loaded ----

// A version waits, for the user or for its retry, or cannot be read. What is
// changed here meanwhile is not replaced unasked by the next one; with nothing
// changed, that one is loaded as ever.
func TestChangedWhileAVersionWaits(t *testing.T) {
	for _, why := range []string{"not signed", "invalid", "newer format", "port in use"} {
		for _, changed := range []bool{true, false} {
			for _, restart := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s, changed %v, restarted %v", why, changed, restart), func(t *testing.T) {
					t.Parallel()
					a, _, dir := sealedDevice(t)
					b := otherDevice(t, a, dir)
					stepsOf(t, b, 1)
					good := syncBytes(t, dir)
					switch why {
					case "not signed": // written by a device without the passphrase
						must(t, a.s.ForgetSyncPassphrase())
						setLevel(t, a, "warning")
						stepsOf(t, a, 1)
					case "invalid":
						must(t, os.WriteFile(syncPath(dir), []byte("format: 1\nsettings:\n  mixedPort: lots\n"), 0o600))
					case "newer format":
						must(t, os.WriteFile(syncPath(dir), bytes.Replace([]byte(good), []byte("format: 1\n"), []byte("format: 99\n"), 1), 0o600))
					case "port in use":
						setSyncPort(t, b, true)
						setLevel(t, a, "warning")
						stepsOf(t, a, 1)
					}
					stepsOf(t, b, 2)
					if _, held := b.s.syncHeld(syncPath(dir)); !held {
						t.Fatalf("not held: %+v", b.s.ConfigSyncStatus())
					}
					was := b.s.Settings().LogLevel
					if changed {
						addSub(t, b, "cafe0009", "https://b.example/x")
						setLevel(t, b, "debug")
						was = "debug"
						stepsOf(t, b, 1)
					}
					setSyncPort(t, b, false)
					if restart {
						reopenAs(t, b)
					}
					switch why {
					case "not signed":
						must(t, a.s.UnlockSync(sealPass))
					case "invalid", "newer format":
						must(t, os.WriteFile(syncPath(dir), []byte(good), 0o600))
						reopenAs(t, a)
					}
					setLevel(t, a, "error")
					stepsOf(t, a, 2)
					if fileLevel(t, dir) != "error" {
						t.Fatalf("A has not written: %+v", a.s.ConfigSyncStatus())
					}
					stepsOf(t, b, 2)
					if !changed {
						if got := b.s.Settings().LogLevel; got != "error" || b.s.askedAbout(syncPath(dir)) {
							t.Errorf("level %q (was %q), asked %v", got, was, b.s.askedAbout(syncPath(dir)))
						}
						return
					}
					asksWithout(t, b, dir, "debug", syncBytes(t, dir))
					if _, ok := b.store.Get("cafe0009"); !ok {
						t.Error("the subscription is gone")
					}
				})
			}
		}
	}
}

// The same where the background was not there: nothing was written before a
// restart, or in manual mode.
func TestChangedWhileNobodyWrote(t *testing.T) {
	for _, why := range []string{"restarted", "by hand", "by hand, asked before"} {
		t.Run(why, func(t *testing.T) {
			t.Parallel()
			a, _, dir := sealedDevice(t)
			b := otherDevice(t, a, dir)
			stepsOf(t, b, 1)
			manual := why != "restarted"
			if manual {
				must(t, b.s.SetConfigSyncAuto(false))
			}
			if why == "by hand, asked before" { // the background looks at the file for that
				setLevel(t, a, "error")
				stepsOf(t, a, 1)
				setLevel(t, b, "warning")
				if err := second(b.s.SyncConfigNow(model.SyncDirBoth)); !errors.Is(err, ErrConfigSyncChoice) {
					t.Fatalf("sync now = %v", err)
				}
				stepsOf(t, b, 1)
				must(t, second(b.s.SyncConfigNow(model.SyncDirPush)))
				stepsOf(t, a, 1)
			}
			setLevel(t, b, "debug")
			if !manual {
				reopenAs(t, b)
			}
			setLevel(t, a, "error")
			stepsOf(t, a, 1)
			if manual {
				must(t, b.s.SetConfigSyncAuto(true))
			}
			stepsOf(t, b, 2)
			asksWithout(t, b, dir, "debug", syncBytes(t, dir))
		})
	}
}

// Two devices that change in turn are never asked anything, restarted or not;
// and in the second that a change of the file's needs to settle, the file wins.
func TestTurnsAreNoQuestion(t *testing.T) {
	a, _, dir := sealedDevice(t)
	b := otherDevice(t, a, dir)
	levels := []string{"debug", "warning", "error", "info"}
	for i := range 8 {
		x, y := a, b
		if i%2 == 1 {
			x, y = b, a
		}
		if i%3 == 2 {
			reopenAs(t, y)
		}
		addSub(t, x, fmt.Sprintf("cafe%04d", 100+i), "https://x.example/sub")
		setLevel(t, x, levels[i%4])
		stepsOf(t, x, 1)
		if i%4 == 3 {
			reopenAs(t, x)
		}
		stepsOf(t, y, 1)
		if x.s.askedAbout(syncPath(dir)) || y.s.askedAbout(syncPath(dir)) || y.s.Settings().LogLevel != levels[i%4] {
			t.Fatalf("round %d: asked %v %v, level %q", i, x.s.askedAbout(syncPath(dir)), y.s.askedAbout(syncPath(dir)), y.s.Settings().LogLevel)
		}
	}
	stepsOf(t, b, 1)
	setLevel(t, a, "debug")
	stepsOf(t, a, 1)
	setLevel(t, b, "warning")
	stepsOf(t, b, 2)
	if got := b.s.Settings().LogLevel; got != "debug" || b.s.askedAbout(syncPath(dir)) {
		t.Errorf("at the same moment: %q, asked %v", got, b.s.askedAbout(syncPath(dir)))
	}
}

// The other device writes while this one waits for the keychain to write.
func TestFileChangesWhileWriting(t *testing.T) {
	for _, manual := range []bool{false, true} {
		a, _, dir := sealedDevice(t)
		b := otherDevice(t, a, dir)
		must(t, b.s.SetConfigSyncAuto(!manual))
		hk := &onSecret{fakeSecrets: b.s.cs.secrets.(*fakeSecrets), key: syncfile.SubscriptionKey("cafe0009"), then: func() { setLevel(t, a, "warning"); step(a) }}
		b.s.cs.secrets = hk
		addSub(t, b, "cafe0009", "https://b.example/x")
		setLevel(t, b, "debug")
		if manual {
			if err := second(b.s.SyncConfigNow(model.SyncDirBoth)); !errors.Is(err, ErrConfigSyncChoice) {
				t.Errorf("sync now = %v", err)
			}
		}
		stepsOf(t, b, 2)
		if hk.then != nil {
			t.Fatal("no new version came")
		}
		asksWithout(t, b, dir, "debug", syncBytes(t, dir))
		if _, ok := b.store.Get("cafe0009"); !ok {
			t.Error("the subscription is gone")
		}
	}
}

// ---- a change of the nodes that is taken back ----

// The core refuses the nodes after they went into the file: what was taken back
// here leaves the file too, and by hand nothing is left to upload.
func TestNodesTakenBack(t *testing.T) {
	node := func(name, server string) model.ManualNode {
		return model.ManualNode{Name: name, Type: model.ProxyTypeTrojan, Server: server, Port: 443, Password: "pw"}
	}
	seen := func(t *testing.T, h *harness, dir string, manual bool, nodes int) bool {
		t.Helper()
		waitEmitterIdle(t, h.s.em)
		stepsOf(t, h, 1)
		if manual {
			return h.s.ConfigSyncStatus().PendingLocal
		}
		return len(readSync(t, dir).ManualNodes) != nodes
	}
	check := func(t *testing.T, h *harness, dir string, during bool, err error) {
		t.Helper()
		if len(h.s.ManualNodes()) != 1 || !during || err == nil {
			t.Fatalf("%d nodes here, seen meanwhile %v, %v", len(h.s.ManualNodes()), during, err)
		}
		h.s.cs.mu.Lock()
		dirty := h.s.cs.dirty
		h.s.cs.mu.Unlock()
		if !dirty {
			t.Error("no change is marked")
		}
		waitEmitterIdle(t, h.s.em)
		stepsOf(t, h, 2)
		if n := len(readSync(t, dir).ManualNodes); n != 1 || h.s.ConfigSyncStatus().PendingLocal {
			t.Errorf("the file has %d nodes, to upload %v", n, h.s.ConfigSyncStatus().PendingLocal)
		}
	}
	for _, manual := range []bool{false, true} {
		for name, do := range map[string]func(h *harness) error{
			"save": func(h *harness) error { return second(h.s.SaveManualNode(node("N1", "n.example.com"))) },
			"import": func(h *harness) error {
				return second(h.s.mergeManualNodes([]model.ManualNode{node("N1", "n.example.com")}))
			},
		} {
			t.Run(fmt.Sprintf("%s, by hand %v", name, manual), func(t *testing.T) {
				h, _, dir := syncHarness(t)
				must(t, h.s.SetConfigSync(model.SyncFolder, dir, ""))
				addNode(t, h, "N0", model.ProxyTypeTrojan)
				stepsOf(t, h, 1)
				must(t, h.s.SetConfigSyncAuto(!manual))
				must(t, h.s.StartCore())
				listens(t, h)
				during := false
				h.ctrl.hook(func(f *fakeCtrl) {
					f.reloadFn = func(string) error {
						during = seen(t, h, dir, manual, 1)
						return errors.New("refused")
					}
				})
				err := do(h)
				h.ctrl.hook(func(f *fakeCtrl) { f.reloadFn = nil })
				check(t, h, dir, during, err)
			})
		}
		// A deletion is taken back where the VPN has to start again for it.
		t.Run(fmt.Sprintf("delete, by hand %v", manual), func(t *testing.T) {
			h, x := lastRun(t)
			dir := syncing(t, h)
			must(t, second(h.s.SaveManualNode(node("N0", marked))))
			stepsOf(t, h, 1)
			must(t, h.s.SetConfigSyncAuto(!manual))
			listens(t, h)
			x.other = isMarked
			during, tried := false, false
			x.h.mgr.mu.Lock()
			start := x.h.mgr.startFn
			x.h.mgr.startFn = func(spec core.Spec) error {
				if !tried {
					tried = true
					during = seen(t, h, dir, manual, 1)
					return errors.New("refused")
				}
				return start(spec)
			}
			x.h.mgr.mu.Unlock()
			err := h.s.DeleteManualNode(h.s.ManualNodes()[0].ID)
			check(t, h, dir, during, err)
		})
	}
}

// ---- what the status and the notices say ----

// An error of a write that raised a notice says so; one that did not, not.
func TestNotWrittenIsMarkedTold(t *testing.T) {
	h, _, dir := syncHarness(t)
	must(t, h.s.SetConfigSync(model.SyncFolder, dir, ""))
	must(t, h.s.SetConfigSyncAuto(false))
	step(h)
	undo := readOnly(t, dir)
	setLevel(t, h, "debug")
	h.s.TakeNotices()
	for i, want := range []bool{true, false} {
		err := second(h.s.SyncConfigNow(model.SyncDirPush))
		if n := len(h.s.TakeNotices()); err == nil || Told(err) != want || (n > 0) != want {
			t.Errorf("upload %d: %v, told %v, %d notices", i, err, Told(err), n)
		}
	}
	undo()
	must(t, second(h.s.SyncConfigNow(model.SyncDirPush)))

	other, _, dir2 := syncHarness(t)
	readOnly(t, dir2)
	other.s.TakeNotices()
	if err := other.s.SetConfigSync(model.SyncFolder, dir2, ""); err == nil || !Told(err) || len(other.s.TakeNotices()) != 1 {
		t.Errorf("turned on: %v, told %v", err, Told(err))
	}
}

// With the new key made, whatever the user does first ends the pause: it is not
// left with an empty reason.
func TestPauseEndsWithWhatIsDone(t *testing.T) {
	for name, do := range map[string]func(s *Service) error{
		"download": func(s *Service) error { return second(s.SyncConfigNow(model.SyncDirPull)) },
		"upload":   func(s *Service) error { return second(s.SyncConfigNow(model.SyncDirPush)) },
		"sync":     func(s *Service) error { return second(s.SyncConfigNow(model.SyncDirBoth)) },
		"load":     func(s *Service) error { return second(s.ApplyConfigFile("", false)) },
	} {
		t.Run(name, func(t *testing.T) {
			_, open, _, other := newKeyDevice(t, true)
			s, _ := open()
			stepNow(s)
			if !s.ConfigSyncStatus().Paused {
				t.Fatal("not paused")
			}
			setLevel(t, other, "warning")
			step(other)
			must(t, s.NewLocalKey())
			must(t, do(s))
			for i := range 2 {
				if st := s.ConfigSyncStatus(); st.Paused || st.NewKeyBackups != 0 || st.Error != "" || st.State != model.SyncStateOK {
					t.Errorf("%d: %+v", i, st)
				}
				stepNow(s)
			}
		})
	}
	// An error of what was done is not taken for the pause, nor ended with it.
	_, open, folder, _ := newKeyDevice(t, true)
	s, _ := open()
	stepNow(s)
	must(t, s.NewLocalKey())
	set := s.Settings()
	set.LogLevel = "debug"
	must(t, s.SaveSettings(set))
	undo := readOnly(t, folder)
	if err := second(s.SyncConfigNow(model.SyncDirPush)); err == nil {
		t.Fatal("written")
	}
	for i := range 2 {
		if st := s.ConfigSyncStatus(); st.Paused || !st.WriteFailed || st.Error == "" {
			t.Errorf("not written, %d: %+v", i, st)
		}
		stepNow(s)
	}
	undo()
}

// Loading the sync file ends a failed write as any other load does.
func TestApplyAfterNotWritten(t *testing.T) {
	h, _, dir := syncHarness(t)
	must(t, h.s.SetConfigSync(model.SyncFolder, dir, ""))
	step(h)
	undo := readOnly(t, dir)
	setLevel(t, h, "debug")
	step(h)
	if !h.s.ConfigSyncStatus().WriteFailed {
		t.Fatal("written")
	}
	undo()
	must(t, second(h.s.ApplyConfigFile("", false)))
	if st := h.s.ConfigSyncStatus(); st.Error != "" || st.WriteFailed || st.State != model.SyncStateOK || h.s.Settings().LogLevel == "debug" {
		t.Errorf("status %+v", st)
	}
	setLevel(t, h, "error")
	step(h)
	if got := fileLevel(t, dir); got != "error" {
		t.Errorf("still waiting: the file has %q", got)
	}
}

// A file that was refused before sync had to wait for the key is so after, and
// the status says why again.
func TestRefusedThenPaused(t *testing.T) {
	h, _, dir := syncHarness(t)
	must(t, h.s.SetConfigSync(model.SyncFolder, dir, ""))
	step(h)
	must(t, os.WriteFile(syncPath(dir), []byte("format: 1\nsettings:\n  mixedPort: abc\n"), 0o600))
	old := time.Now().Add(-time.Hour) // not read again for being new
	must(t, os.Chtimes(syncPath(dir), old, old))
	stepsOf(t, h, 2)
	want := h.s.ConfigSyncStatus()
	if want.Error == "" {
		t.Fatal("not refused")
	}
	h.s.TakeNotices()
	h.s.cs.runMu.Lock()
	h.s.pauseSync(dir, &NewKeyError{Backups: 1})
	h.s.cs.runMu.Unlock()
	stepsOf(t, h, 2)
	if st := h.s.ConfigSyncStatus(); st.Error != want.Error || st.ErrorLine != want.ErrorLine || st.Paused || st.State != model.SyncStateError {
		t.Errorf("status = %+v", st)
	}
	for _, n := range h.s.TakeNotices() {
		if !n.Resolved {
			t.Errorf("told again: %+v", n)
		}
	}
}

// Whoever changes the nodes, the window reads again what is to be uploaded; not
// for a test of the delays.
func TestNodesChangeTheStatus(t *testing.T) {
	h, _, dir := syncHarness(t)
	must(t, h.s.SetConfigSync(model.SyncFolder, dir, ""))
	step(h)
	must(t, h.s.SetConfigSyncAuto(false))
	var id string
	for _, c := range []struct {
		name string
		do   func() error
		want bool
	}{
		{"add", func() error {
			n, err := h.s.SaveManualNode(model.ManualNode{Name: "N1", Type: model.ProxyTypeTrojan, Server: "n.example.com", Port: 443, Password: "pw"})
			id = n.ID
			return err
		}, true},
		{"delete", func() error { return h.s.DeleteManualNode(id) }, false},
	} {
		waitEmitterIdle(t, h.s.em)
		log := logTopics(t, h.s)
		must(t, c.do())
		waitEmitterIdle(t, h.s.em)
		if got := h.s.ConfigSyncStatus().PendingLocal; got != c.want || log.count(TopicSettings) == 0 {
			t.Errorf("%s: to upload %v, %d events", c.name, got, log.count(TopicSettings))
		}
	}
	log := logTopics(t, h.s)
	h.s.refreshProxies()
	waitEmitterIdle(t, h.s.em)
	if n := log.count(TopicSettings); n != 0 {
		t.Errorf("%d events for the nodes' delays", n)
	}
}
