package app

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"lanflow/internal/core"
	"lanflow/internal/model"
	"lanflow/internal/platform/keychain"
	"lanflow/internal/platform/perm"
	"lanflow/internal/profile"
)

// heldData is a lockedData whose core has run with everything readable, and
// what it runs from then on.
type heldData struct {
	*lockedData
	ran []string // the configurations the core was started with
}

func (l *heldData) open(st SecretStore) (*Service, *profile.Store) {
	s, store := l.openWithSecrets(st)
	s.d.prof = composeProf{l.h.prof}
	return s, store
}

func newHeldData(t *testing.T, edit func(*model.Settings)) *heldData {
	t.Helper()
	l := &heldData{lockedData: newLockedData(t, func(set *model.Settings) {
		set.AllowLAN = true
		if edit != nil {
			edit(set)
		}
	})}
	l.h.mgr.startFn = func(spec core.Spec) error {
		data, err := os.ReadFile(spec.Config)
		l.ran = append(l.ran, string(data))
		return err
	}
	return l
}

// runs starts the core with the key, and ends that run after then.
func (l *heldData) runs(t *testing.T, then func(*Service, *profile.Store)) (config string) {
	t.Helper()
	s, store := l.open(l.ks)
	s.bootstrap()
	if len(l.ran) == 0 || !s.running() || !strings.Contains(l.ran[len(l.ran)-1], lockedPass) || !strings.Contains(l.ran[len(l.ran)-1], lockedCred) {
		t.Fatalf("with the key: %+v\n%v", s.Status(), l.ran)
	}
	config, l.ran = l.ran[len(l.ran)-1], nil
	if then != nil {
		then(s, store)
	}
	s.Shutdown()
	return config
}

// held checks that s waits for the keychain, having started nothing.
func (l *heldData) held(t *testing.T, s *Service) {
	t.Helper()
	if len(l.ran) != 0 {
		t.Fatalf("the core was started with:\n%s", l.ran[0])
	}
	if st := s.Status(); st.Core != model.CoreStopped || st.CoreError != "" || !st.NeedsKeychain {
		t.Fatalf("core %v, %q, NeedsKeychain %v", st.Core, st.CoreError, st.NeedsKeychain)
	}
	var need *AuthError
	if err := s.StartCore(); !errors.As(err, &need) || need.Permission != perm.Keychain || !need.CanAsk() {
		t.Fatalf("StartCore = %v", err)
	}
	if len(l.ran) != 0 || s.Status().Core != model.CoreStopped {
		t.Fatalf("a click started it all the same: %v", l.ran)
	}
}

// TestKeychainDeniedStart: what the core does when Lanflow starts and the
// keychain is not allowed (specs/permission-on-use §3.1).
func TestKeychainDeniedStart(t *testing.T) {
	saved := func(edit func(*model.Settings)) func(*testing.T, *Service, *profile.Store) {
		return func(t *testing.T, s *Service, _ *profile.Store) {
			must(t, s.updateSettings(edit))
		}
	}
	for name, c := range map[string]struct {
		change func(t *testing.T, s *Service, store *profile.Store) // with the key, after the core ran
		held   bool
	}{
		"nothing changed": {},
		"not of the core": {change: saved(func(set *model.Settings) { set.CloseToTray = !set.CloseToTray; set.MainGroup = "G" })},
		"saved again": {change: func(t *testing.T, s *Service, st *profile.Store) {
			must(t, s.persistSettings())
			must(t, second(st.SetManualNodes(st.ManualNodes())))
		}},
		"the subscription's link": {change: func(t *testing.T, s *Service, _ *profile.Store) {
			must(t, second(s.mergeSub(s.Status().CurrentSubscription, func(cur *model.Subscription) { cur.URL += "x" })))
		}},
		"setting":        {held: true, change: saved(func(set *model.Settings) { set.Advanced.DisableKeepAlive = true })},
		"port":           {held: true, change: saved(func(set *model.Settings) { set.MixedPort++ })},
		"LAN access":     {held: true, change: saved(func(set *model.Settings) { set.AllowLAN = false })},
		"DNS":            {held: true, change: saved(func(set *model.Settings) { set.DNS.TakeOver = !set.DNS.TakeOver })},
		"TUN":            {held: true, change: saved(func(set *model.Settings) { set.TUN = true })},
		"authentication": {held: true, change: saved(func(set *model.Settings) { set.Advanced.Authentication = []string{"other:pw"} })},
		"one more account": {held: true, change: saved(func(set *model.Settings) {
			set.Advanced.Authentication = append(set.Advanced.Authentication, "other:pw")
		})},
		"subscription content": {held: true, change: func(t *testing.T, s *Service, store *profile.Store) {
			must(t, store.SetContent(s.Status().CurrentSubscription, []byte("proxies: []\nrules: []\n")))
		}},
		"password of a node": {held: true, change: func(t *testing.T, _ *Service, store *profile.Store) {
			nodes := store.ManualNodes()
			nodes[0].Password = "another"
			must(t, second(store.SetManualNodes(nodes)))
		}},
		"port of a node": {held: true, change: func(t *testing.T, _ *Service, store *profile.Store) {
			nodes := store.ManualNodes()
			nodes[0].Port++
			must(t, second(store.SetManualNodes(nodes)))
		}},
		"rule": {held: true, change: func(t *testing.T, _ *Service, store *profile.Store) {
			must(t, second(store.SetCustomRules([]model.CustomRule{{Type: "DOMAIN", Payload: "a.com", Target: "N1"}})))
		}},
		"override": {held: true, change: func(t *testing.T, _ *Service, store *profile.Store) {
			must(t, store.SetOverride("global", model.OverrideYAML, "tcp-concurrent: true\n"))
		}},
		"runtime.yaml": {held: true, change: func(t *testing.T, s *Service, _ *profile.Store) {
			must(t, os.WriteFile(s.runtime, []byte(openRuntimeYAML), 0o600))
		}},
		"another runtime.yaml": {held: true, change: func(t *testing.T, s *Service, _ *profile.Store) {
			must(t, os.WriteFile(s.runtime, []byte(openRuntimeYAML+"authentication:\n  - old:pw\n"), 0o600))
		}},
	} {
		t.Run(name, func(t *testing.T) {
			l := newHeldData(t, nil)
			config := l.runs(t, func(s *Service, store *profile.Store) {
				must(t, s.StopCore())
				if c.change != nil {
					c.change(t, s, store)
				}
			})
			want := l.sealed(t)
			ks := newLockedKeychain(l.ks.m)
			s, _ := l.open(ks)
			s.bootstrap()
			if c.held {
				l.held(t, s)
			} else if len(l.ran) != 1 || l.ran[0] != config || !s.running() || s.Status().NeedsKeychain {
				t.Fatalf("%+v, started with:\n%v\nwant:\n%s", s.Status(), l.ran, config)
			}
			if got := l.sealed(t); !maps.EqualFunc(got, want, slices.Equal) {
				t.Errorf("sealed values changed:\n got %v\nwant %v", got, want)
			}
			if ks.asked() != 0 || len(ks.writes) != 0 {
				t.Errorf("%d prompts, writes %v", ks.asked(), ks.writes)
			}
		})
	}
}

// Without a sealed value in the configuration the core starts as ever: a link
// that cannot be read is for updates alone.
func TestKeychainDeniedStartWithoutPasswords(t *testing.T) {
	l := newHeldData(t, nil)
	s, store := l.open(l.ks)
	must(t, second(store.SetManualNodes(nil)))
	must(t, s.updateSettings(func(set *model.Settings) { set.Advanced.Authentication = nil }))
	s.Shutdown()
	s, _ = l.open(newLockedKeychain(l.ks.m))
	if !s.locked.Load() {
		t.Fatal("nothing is locked")
	}
	s.bootstrap()
	if len(l.ran) != 1 || !s.running() || s.Status().NeedsKeychain {
		t.Fatalf("%+v, started with %v", s.Status(), l.ran)
	}
}

// TestKeychainDeniedStartInTime: the window gives the service 20 seconds
// (internal/split). A keychain that never answers takes less.
func TestKeychainDeniedStartInTime(t *testing.T) {
	l := newHeldData(t, nil)
	stuck := &hangingBackend{ch: make(chan struct{})}
	t.Cleanup(func() { close(stuck.ch) })
	gate := keychain.NewGateFor(quietSystem{}, 3*time.Second) // as NewGate
	at := time.Now()
	s, _ := l.open(gateSecrets{secretsBehindGate{gate.Store(stuck)}})
	opened := time.Since(at)
	s.bootstrap()
	if all := time.Since(at); opened > 10*time.Second || all > 20*time.Second {
		t.Fatalf("open after %s, started after %s", opened, all)
	}
	t.Logf("open after %s, started after %s", opened, time.Since(at))
	if len(l.ran) != 0 || !s.Status().NeedsKeychain {
		t.Fatalf("%+v, started with %v", s.Status(), l.ran)
	}
}

type hangingBackend struct{ ch chan struct{} }

func (h *hangingBackend) Get(string) ([]byte, error) { <-h.ch; return nil, errors.New("late") }
func (h *hangingBackend) Set(string, []byte) error   { <-h.ch; return errors.New("late") }
func (h *hangingBackend) Delete(string) error        { <-h.ch; return errors.New("late") }

// gateSecrets asks, too, as the one of macOS does.
type gateSecrets struct{ secretsBehindGate }

func (g gateSecrets) Ask(key string) ([]byte, error)    { return g.st.Ask(key) }
func (g gateSecrets) AskSet(key string, v []byte) error { return g.st.AskSet(key, v) }
func (g gateSecrets) Writable() error                   { return g.st.Writable() }

// TestKeychainDeniedRunning: a core that runs on what it had last time goes on
// through everything that would need the passwords, and comes back when it
// ends by itself.
func TestKeychainDeniedRunning(t *testing.T) {
	l := newHeldData(t, nil)
	config := l.runs(t, nil)
	s, store := l.open(newLockedKeychain(l.ks.m))
	s.bootstrap()
	if !s.running() {
		t.Fatalf("%+v", s.Status())
	}
	before, reloads, stops := s.Settings(), l.h.ctrl.reloads, l.h.mgr.stops
	on := before
	on.Advanced.DisableKeepAlive = true
	if err := s.SaveSettings(on); !errors.As(err, new(*AuthError)) {
		t.Errorf("SaveSettings = %v", err)
	}
	if !reflect.DeepEqual(s.Settings(), before) {
		t.Error("a setting that is not in use was kept")
	}
	other, err := store.Put(model.Subscription{Name: "Other", Source: urlSubscriptionK, URL: "https://o.example.com"})
	must(t, err)
	must(t, store.SetContent(other.ID, []byte("proxies: []\nrules: []\n")))
	s.TakeNotices()
	if err := s.UseSubscription(other.ID); !errors.As(err, new(*AuthError)) {
		t.Errorf("UseSubscription = %v", err)
	}
	if n := s.TakeNotices(); len(n) != 0 {
		t.Errorf("the new subscription is blamed: %+v", n)
	}
	s.opMu.Lock()
	s.reapplyLayers("x") // aTrust came up, say
	s.opMu.Unlock()
	if n := s.TakeNotices(); len(n) != 0 {
		t.Errorf("notices %+v", n)
	}
	if l.h.ctrl.reloads != reloads || l.h.mgr.stops != stops || !s.running() {
		t.Fatalf("reloads %v, stops %d, %+v", l.h.ctrl.reloads, l.h.mgr.stops, s.Status())
	}
	if data, _ := os.ReadFile(s.runtime); string(data) != config {
		t.Errorf("runtime.yaml changed:\n%s", data)
	}
	must(t, s.RestartCore())
	l.h.mgr.crash(errors.New("exit status 2"))
	s.handleCrash(errors.New("exit status 2"))
	if len(l.ran) != 3 || !s.running() {
		t.Fatalf("%d starts, %+v", len(l.ran), s.Status())
	}
	for i, y := range l.ran {
		if y != config {
			t.Errorf("start %d with another config:\n%s", i+1, y)
		}
	}
}

// A core that ends by itself and may not come back waits like one that did not
// start: that is no failure, and the system proxy is let go.
func TestKeychainDeniedCrash(t *testing.T) {
	l := newHeldData(t, nil)
	l.runs(t, nil)
	s, _ := l.open(newLockedKeychain(l.ks.m))
	s.bootstrap()
	must(t, s.SetSystemProxy(true))
	must(t, os.Remove(s.runtimeInputsPath()))
	l.ran = nil
	s.TakeNotices()
	l.h.mgr.crash(errors.New("exit status 2"))
	s.handleCrash(errors.New("exit status 2"))
	l.held(t, s)
	if st := s.Status(); st.SystemProxy {
		t.Error("the system proxy points at no core")
	}
	if n := s.TakeNotices(); len(n) != 0 {
		t.Errorf("notices %+v", n)
	}
}

// A restart that could not start it again leaves the core that runs alone.
func TestKeychainDeniedRestart(t *testing.T) {
	l := newHeldData(t, nil)
	l.runs(t, nil)
	s, _ := l.open(newLockedKeychain(l.ks.m))
	s.bootstrap()
	must(t, os.Remove(s.runtimeInputsPath()))
	starts, stops := len(l.ran), l.h.mgr.stops
	if err := s.RestartCore(); !errors.As(err, new(*AuthError)) {
		t.Errorf("RestartCore = %v", err)
	}
	if len(l.ran) != starts || l.h.mgr.stops != stops || !s.running() {
		t.Errorf("starts %d, stops %d, %+v", len(l.ran)-starts, l.h.mgr.stops-stops, s.Status())
	}
}

// What the core is told while it runs is in no runtime.yaml, and still is what
// it ran with: the next run goes on with it.
func TestKeychainDeniedToldSettings(t *testing.T) {
	l := newHeldData(t, nil)
	config := l.runs(t, func(s *Service, _ *profile.Store) {
		must(t, s.SetMode(model.ModeGlobal))
		set := s.Settings()
		set.AllowLAN, set.MixedPort = false, 7999
		must(t, s.SaveSettings(set))
	})
	want := strings.NewReplacer("mode: rule\n", "mode: global\n", "allow-lan: true\n", "allow-lan: false\n", "mixed-port: 7890\n", "mixed-port: 7999\n").Replace(config)
	if want == config {
		t.Fatal(config)
	}
	for range 2 { // and the one after
		l.ran = nil
		s, _ := l.open(newLockedKeychain(l.ks.m))
		s.bootstrap()
		if len(l.ran) != 1 || l.ran[0] != want {
			t.Fatalf("%+v, started with:\n%v\nwant:\n%s", s.Status(), l.ran, want)
		}
		s.Shutdown()
	}

	// Told to nobody: nothing ran with it.
	s, _ := l.open(l.ks)
	must(t, s.SetMode(model.ModeDirect))
	s.Shutdown()
	l.ran = nil
	s, _ = l.open(newLockedKeychain(l.ks.m))
	s.bootstrap()
	l.held(t, s)
}

// Nothing starts the core with a configuration from before the authentication,
// or with one that refuses everybody.
func TestKeychainDeniedNoOtherWay(t *testing.T) {
	open := func(t *testing.T) (*heldData, *Service) {
		l := newHeldData(t, nil)
		s, _ := l.open(newLockedKeychain(l.ks.m))
		must(t, os.MkdirAll(s.workDir, 0o700))
		must(t, os.WriteFile(s.runtime, []byte(openRuntimeYAML), 0o600))
		must(t, os.WriteFile(s.runtime+".bak", []byte(openRuntimeYAML), 0o600))
		return l, s
	}
	for name, do := range map[string]func(l *heldData, s *Service){
		"restart":       func(_ *heldData, s *Service) { _ = s.RestartCore() },
		"system proxy":  func(_ *heldData, s *Service) { _ = s.SetSystemProxy(true) },
		"ensureStarted": func(_ *heldData, s *Service) { _ = s.ensureStarted() },
		"another core": func(_ *heldData, s *Service) {
			s.opMu.Lock()
			defer s.opMu.Unlock()
			_ = s.relaunchLocked()
		},
		"a core left running": func(l *heldData, s *Service) {
			l.h.stray.found = true
			s.state.stray = &strayRun{}
			if !s.takeOver() || l.h.mgr.adopts != 0 || l.h.stray.stops != 1 {
				panic("taken over")
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			l, s := open(t)
			do(l, s)
			l.held(t, s)
			if l.h.sys.sets != 0 {
				t.Error("the system proxy was set")
			}
		})
	}
	t.Run("commit", func(t *testing.T) {
		_, s := open(t)
		p, err := s.prepare(composeArgs{})
		must(t, err)
		s.opMu.Lock()
		err = s.commit(p)
		s.opMu.Unlock()
		if data, _ := os.ReadFile(s.runtime); !errors.As(err, new(*AuthError)) || string(data) != openRuntimeYAML {
			t.Fatalf("commit = %v\n%s", err, data)
		}
	})
}

// The last configuration that fails is not replaced by an older one.
func TestKeychainDeniedLastFails(t *testing.T) {
	l := newHeldData(t, nil)
	config := l.runs(t, nil)
	s, _ := l.open(newLockedKeychain(l.ks.m))
	must(t, os.WriteFile(s.runtime+".bak", []byte(openRuntimeYAML), 0o600))
	read := l.h.mgr.startFn
	l.h.mgr.startFn = func(spec core.Spec) error { _ = read(spec); return errors.New("refused") }
	if err := s.StartCore(); err == nil {
		t.Fatal("started")
	}
	for i, y := range l.ran {
		if y != config {
			t.Errorf("start %d with:\n%s", i+1, y)
		}
	}
	if st := s.Status(); st.Core != model.CoreError || st.NeedsKeychain {
		t.Errorf("%+v", st)
	}
}

// Entering the values again ends the wait.
func TestKeychainDeniedEnteredAgain(t *testing.T) {
	l := newHeldData(t, nil)
	s, _ := l.open(newLockedKeychain(l.ks.m))
	s.bootstrap()
	l.held(t, s)
	set := s.Settings()
	set.Advanced.Authentication = []string{"new:pw"}
	must(t, s.SaveSettings(set))
	l.held(t, s) // the node
	nodes := s.ManualNodes()
	nodes[0].Password = "new"
	must(t, second(s.SaveManualNode(nodes[0])))
	if s.Status().NeedsKeychain {
		t.Error("still waits")
	}
	if err := s.StartCore(); err != nil || len(l.ran) != 1 || !strings.Contains(l.ran[0], "new:pw") {
		t.Fatalf("%v, started with %v", err, l.ran)
	}
}

// Another version of Lanflow knows other settings: one that is new, and at its
// default, is no change.
func TestSameInputsAcrossVersions(t *testing.T) {
	set := defaultSettings()
	now := inputsOf(settingsInput(set), set)
	for path, h := range now {
		kept := maps.Clone(now)
		delete(kept, path) // it was not there yet
		if !sameInputs(kept, now) {
			t.Errorf("%s: a new setting at its default is a change", path)
		}
		kept[path] = "x"
		if sameInputs(kept, now) {
			t.Errorf("%s: a change is none", path)
		}
		kept = maps.Clone(now)
		kept["Settings.Gone"] = h
		if !sameInputs(kept, now) {
			t.Error("a setting that is no more is a change")
		}
	}
	set.Advanced.DisableKeepAlive = true
	kept := maps.Clone(now)
	delete(kept, "Advanced.DisableKeepAlive")
	if sameInputs(kept, inputsOf(settingsInput(set), set)) {
		t.Error("a new setting that the user has turned on is no change")
	}
}

// Every input of a configuration is either in inputsOf or left out for a
// reason: a new one has to be added there.
func TestInputsOfKnowsAll(t *testing.T) {
	known := []string{
		"Subscription", "SubName", "SubOverride", "GlobalOverride", "Overrides", "CustomRules", "ManualNodes", "ProxyChains",
		"DNS", "Sniffer", "Geo", "Managed", "Advanced", "Capture",
		"ScriptLog", "SkipLines", // say nothing about the configuration
		"LockedNodes",          // what cannot be read
		"Coexist", "Tailscale", // startSettings, and what runs beside Lanflow
	}
	typ := reflect.TypeFor[profile.Input]()
	for i := range typ.NumField() {
		if name := typ.Field(i).Name; !slices.Contains(known, name) {
			t.Errorf("profile.Input.%s is not in inputsOf", name)
		}
	}
}

// No password, link or account is written beside runtime.yaml.
func TestRuntimeInputsHoldNoSecret(t *testing.T) {
	l := newHeldData(t, nil)
	l.runs(t, func(s *Service, _ *profile.Store) {
		data, err := os.ReadFile(s.runtimeInputsPath())
		must(t, err)
		if info, _ := os.Stat(s.runtimeInputsPath()); goosUnix() && info.Mode().Perm() != 0o600 {
			t.Errorf("mode %v", info.Mode())
		}
		var kept runtimeInputs
		must(t, json.Unmarshal(data, &kept))
		if len(kept.Inputs) < 50 {
			t.Errorf("%d inputs", len(kept.Inputs))
		}
		for _, secret := range []string{lockedPass, lockedCred, lockedURL, "n.example.com"} {
			if strings.Contains(string(data), secret) {
				t.Errorf("%s is in %s", secret, data)
			}
		}
	})
}

func goosUnix() bool { return os.PathSeparator == '/' }
