package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"lanflow/internal/controller"
	"lanflow/internal/core"
	"lanflow/internal/model"
	"lanflow/internal/platform/atrust"
	"lanflow/internal/platform/helper"
	"lanflow/internal/platform/perm"
	"lanflow/internal/platform/tailscale"
	"lanflow/internal/profile"
)

// What the user does while the core runs on its last config, for want of the
// keychain, and what changes by itself (keystart.go).

// wantsKeychain fails unless err is what the window asks the user upon.
func wantsKeychain(t *testing.T, what string, err error) {
	t.Helper()
	if need, ok := AuthNeeded(err); !ok || need.Permission != perm.Keychain {
		t.Errorf("%s = %v (%T), want an AuthError for the keychain", what, err, err)
	}
}

// pending is l opened with the keychain shut, and the core running on its last
// config.
func (l *heldData) pending(t *testing.T) (*Service, *profile.Store) {
	t.Helper()
	l.ran = nil
	s, store := l.open(newLockedKeychain(l.ks.m))
	s.bootstrap()
	if len(l.ran) != 1 || !s.running() || s.Status().NeedsKeychain {
		t.Fatalf("%d starts, %+v", len(l.ran), s.Status())
	}
	s.TakeNotices()
	return s, store
}

func (l *heldData) crash(s *Service, cause error) {
	l.h.mgr.crash(cause)
	s.handleCrash(cause)
}

func (l *heldData) config(t *testing.T, s *Service) string {
	t.Helper()
	data, err := os.ReadFile(s.runtime)
	must(t, err)
	return string(data)
}

// pendingTUN is pending with a core that the helper runs, TUN on.
func pendingTUN(t *testing.T) (*heldData, *Service) {
	t.Helper()
	l := newHeldData(t, nil)
	l.h.helper.installed = true
	l.h.ctrl.hook(func(f *fakeCtrl) { f.configs = controller.Configs{} })
	s, _ := l.open(l.ks)
	s.refreshHelper()
	must(t, s.updateSettings(func(set *model.Settings) { set.TUN = true }))
	s.Shutdown()
	l.runs(t, nil)
	s, _ = l.pending(t)
	if !s.Status().TUN {
		t.Fatalf("no TUN: %+v", s.Status())
	}
	return l, s
}

func TestKeychainDeniedTUNSwitch(t *testing.T) {
	check := func(t *testing.T, l *heldData, s *Service, on bool, do func() error) {
		t.Helper()
		starts, stops, reloads, config := len(l.ran), l.h.mgr.stops, l.h.ctrl.reloads, l.config(t, s)
		wantsKeychain(t, "the switch", do())
		if len(l.ran) != starts || l.h.mgr.stops != stops || l.h.ctrl.reloads != reloads || l.config(t, s) != config {
			t.Error("the core that runs was touched")
		}
		if st := s.Status(); !s.running() || st.TUN != on || st.TUNChanging != "" || st.NeedsKeychain {
			t.Errorf("%+v", st)
		}
	}
	t.Run("off", func(t *testing.T) {
		l, s := pendingTUN(t)
		check(t, l, s, true, func() error { return s.SetTUN(false) })
		if !s.Settings().TUN {
			t.Error("stored as off")
		}
	})
	t.Run("on", func(t *testing.T) {
		l := newHeldData(t, nil)
		l.h.helper.installed = true
		l.runs(t, nil)
		s, _ := l.pending(t)
		check(t, l, s, false, func() error { return s.SetTUN(true) })
		if s.Settings().TUN {
			t.Error("stored as on")
		}
	})
	t.Run("the helper comes", func(t *testing.T) {
		l := newHeldData(t, func(set *model.Settings) {})
		s, _ := l.open(l.ks)
		must(t, s.updateSettings(func(set *model.Settings) { set.TUN = true }))
		s.Shutdown()
		l.runs(t, nil)
		s, _ = l.pending(t)
		l.h.helper.set(func(h *fakeHelper) { h.installed = true })
		s.refreshHelper()
		check(t, l, s, false, func() error { return s.helperGiven(context.Background()) })
	})
}

// Whether the core could start again is asked of the helper before the one that
// runs is stopped, and a crash after which it cannot is no failed restart.
func TestKeychainDeniedHelperStale(t *testing.T) {
	stale := func(h *fakeHelper) {
		h.checkErr = &helper.VersionError{Kind: helper.ErrVersionMismatch, Installed: "0.9.0", Bundled: "1.0.0"}
	}
	t.Run("start", func(t *testing.T) {
		l, s := pendingTUN(t)
		s.Shutdown()
		l.h.helper.set(stale)
		l.ran = nil
		s, _ = l.open(newLockedKeychain(l.ks.m))
		s.bootstrap()
		l.held(t, s)
	})
	for name, look := range map[string]bool{"restart": true, "restart, not known yet": false} {
		t.Run(name, func(t *testing.T) {
			l, s := pendingTUN(t)
			l.h.helper.set(stale)
			if look {
				s.refreshHelper()
			}
			stops := l.h.mgr.stops
			wantsKeychain(t, "RestartCore", s.RestartCore())
			if l.h.mgr.stops != stops || !s.running() || !s.Status().TUN {
				t.Errorf("stops %d, %+v", l.h.mgr.stops-stops, s.Status())
			}
		})
	}
	t.Run("slow at the last look", func(t *testing.T) {
		l, s := pendingTUN(t)
		l.h.helper.set(func(h *fakeHelper) { h.slow = 1 })
		s.refreshHelper()
		if s.TUNHelperInstalled() {
			t.Fatal("it was not slow")
		}
		must(t, s.RestartCore())
		l.h.helper.set(func(h *fakeHelper) { h.slow = 1 })
		s.refreshHelper()
		l.crash(s, errors.New("exit status 2"))
		if !s.running() || !s.Status().TUN || len(l.ran) != 3 {
			t.Errorf("%d starts, %+v", len(l.ran), s.Status())
		}
	})
	waits := func(t *testing.T, l *heldData, s *Service) {
		t.Helper()
		if st := s.Status(); st.Core != model.CoreStopped || st.CoreError != "" || !st.NeedsKeychain || st.TUN {
			t.Errorf("core %v, %q, NeedsKeychain %v", st.Core, st.CoreError, st.NeedsKeychain)
		}
		for _, n := range s.TakeNotices() {
			if n.Event == EvConnDown || n.System && n.Event != EvHelperReinstall { // which is true
				t.Errorf("told as a failure: %+v", n)
			}
		}
	}
	t.Run("crash, stale", func(t *testing.T) {
		l, s := pendingTUN(t)
		l.h.helper.set(stale)
		l.crash(s, errors.New("exit status 2"))
		waits(t, l, s)
	})
	t.Run("crash, gone", func(t *testing.T) { // for good, which takes a while to know
		helperTimes(t, 100*time.Millisecond)
		l, s := pendingTUN(t)
		l.h.helper.set(func(h *fakeHelper) { h.installed = false })
		l.crash(s, errors.New("exit status 2"))
		if !waitFor(func() bool { return s.Status().NeedsKeychain }) {
			t.Fatalf("still waits for the helper: %+v", s.Status())
		}
		if _, silent := s.standing(EvHelperSilent); silent {
			t.Error("the helper is said to be waited for")
		}
		for _, n := range s.TakeNotices() {
			if n.Event != EvHelperSilent {
				t.Errorf("told of %+v", n)
			}
		}
		waits(t, l, s)
	})
	t.Run("crash, then stale", func(t *testing.T) { // between the look and the start
		l, s := pendingTUN(t)
		s.crashBackoffHook = func(int, time.Duration) { l.h.helper.set(stale) }
		l.crash(s, errors.New("exit status 2"))
		waits(t, l, s)
	})
	t.Run("a core that may run on", func(t *testing.T) {
		l, s := pendingTUN(t)
		l.h.helper.set(stale)
		l.crash(s, core.ErrStateUnknown)
		if l.h.stray.stops != 1 {
			t.Errorf("it was stopped %d times", l.h.stray.stops)
		}
		waits(t, l, s)
	})
	t.Run("a core that hangs", func(t *testing.T) {
		l, s := pendingTUN(t)
		l.h.helper.set(stale)
		must(t, s.restartCore(false))
		waits(t, l, s)
	})
}

// A credential that is entered is not the one the core runs with.
func TestKeychainDeniedNodePassword(t *testing.T) {
	l := newHeldData(t, nil)
	l.runs(t, nil)
	s, store := l.pending(t)
	config, want, nodes := l.config(t, s), l.sealed(t), store.ManualNodes()
	n := s.ManualNodes()[0]
	n.Password = "brandnew"
	wantsKeychain(t, "SaveManualNode", second(s.SaveManualNode(n)))
	if l.config(t, s) != config || !reflect.DeepEqual(l.sealed(t), want) || !reflect.DeepEqual(store.ManualNodes(), nodes) {
		t.Errorf("stored: %+v", store.ManualNodes())
	}
	must(t, s.RestartCore())

	// With the core stopped it is for the next start.
	must(t, s.StopCore())
	must(t, second(s.SaveManualNode(n)))
	if store.ManualNodes()[0].Password != "brandnew" {
		t.Error("not stored")
	}
}

// What the core cannot take is not stored, whichever way it is changed: the
// core goes on, and would come back.
func TestKeychainDeniedChangesTakenBack(t *testing.T) {
	const text = "disable-keep-alive: true\n"
	other := func(id string) model.Override {
		return model.Override{ID: id, Name: "o", Enabled: true, Global: id == "global", Source: model.OverrideLocal, Type: model.OverrideYAML, Text: text}
	}
	override := func(o model.Override) func(*testing.T, *heldData, *Service, *profile.Store) {
		return func(t *testing.T, _ *heldData, s *Service, _ *profile.Store) { must(t, second(s.SaveOverrideEntry(o))) }
	}
	for name, c := range map[string]struct {
		before func(*testing.T, *heldData, *Service, *profile.Store) // with the key
		do     func(l *heldData, s *Service) error
	}{
		"new override": {do: func(_ *heldData, s *Service) error {
			return second(s.SaveOverrideEntry(model.Override{Name: "n", Enabled: true, Global: true, Type: model.OverrideYAML, Text: text}))
		}},
		"global override": {do: func(_ *heldData, s *Service) error { return s.SaveOverride("global", model.OverrideYAML, text) }},
		"changed override": {before: override(other("global")), do: func(_ *heldData, s *Service) error {
			o := other("global")
			o.Text = "etag-support: false\n"
			return second(s.SaveOverrideEntry(o))
		}},
		"override off": {before: override(other("global")), do: func(_ *heldData, s *Service) error {
			o := other("global")
			o.Enabled = false
			return second(s.SaveOverrideEntry(o))
		}},
		"no override": {before: override(other("global")), do: func(_ *heldData, s *Service) error { return s.DeleteOverrideEntry("global") }},
		"node":        {do: func(l *heldData, s *Service) error { return s.DeleteManualNode(l.nodeID) }},
		"nodes imported": {do: func(_ *heldData, s *Service) error {
			_, err := s.mergeManualNodes([]model.ManualNode{{Name: "N2", Type: model.ProxyTypeTrojan, Server: "n2.example.com", Port: 443, Password: "x"}})
			return err
		}},
		"selection": {before: func(t *testing.T, _ *heldData, s *Service, _ *profile.Store) {
			o := other("")
			must(t, second(s.SaveOverrideEntry(o)))
		}, do: func(l *heldData, s *Service) error {
			sub, _ := s.d.store.Get(l.subID)
			sub.URL = "https://new.example.com/sub"
			sub.Overrides = []string{s.OverrideList()[0].ID}
			return s.EditSubscription(sub)
		}},
		"rule": {do: func(_ *heldData, s *Service) error {
			return second(s.SaveCustomRule(model.CustomRule{Type: "DOMAIN", Payload: "a.com", Target: "N1"}))
		}},
	} {
		t.Run(name, func(t *testing.T) {
			l := newHeldData(t, nil)
			l.runs(t, func(s *Service, st *profile.Store) {
				if c.before != nil {
					c.before(t, l, s, st)
				}
			})
			s, store := l.pending(t)
			state := func() []any {
				sub, _ := store.Get(l.subID)
				content, _ := store.Content(l.subID)
				return []any{store.Overrides(), store.ManualNodes(), store.CustomRules(), sub, string(content), l.config(t, s), l.sealed(t)}
			}
			before := state()
			wantsKeychain(t, name, c.do(l, s))
			if after := state(); !reflect.DeepEqual(after, before) {
				t.Errorf("stored:\n%+v\nwas:\n%+v", after, before)
			}
			l.crash(s, errors.New("exit status 2"))
			if !s.running() {
				t.Errorf("does not come back: %+v", s.Status())
			}
		})
	}
}

// The new content of the subscription in use waits; what the server says
// besides does not. By itself it is tried again after its interval, and nobody
// is told.
func TestKeychainDeniedSubscriptionUpdate(t *testing.T) {
	l := newHeldData(t, nil)
	s, _ := l.open(l.ks)
	must(t, second(s.mergeSub(l.subID, func(cur *model.Subscription) {
		cur.AutoUpdateHours, cur.UpdatedAt = 12, time.Now().Add(-24*time.Hour)
	})))
	s.Shutdown()
	l.runs(t, nil)
	l.h.prof.fetched = profile.Fetched{Data: []byte("proxies: []\nrules: []\n"), ETag: "new", Total: 9 << 30}
	// The link can be read: it was sealed with a key of its own, say.
	ks := newLockedKeychain(l.ks.m)
	s, store := l.open(ks)
	must(t, second(s.mergeSub(l.subID, func(cur *model.Subscription) { cur.URL = lockedURL })))
	s.bootstrap()
	s.TakeNotices()
	if !s.running() {
		t.Fatal(s.Status())
	}
	was, _ := store.Get(l.subID)
	told := 0
	check := func(what string) {
		t.Helper()
		sub, _ := store.Get(l.subID)
		if data, _ := store.Content(l.subID); string(data) != "proxies: []\n" {
			t.Errorf("%s: stored\n%s", what, data)
		}
		if sub.LastError != "" || sub.ETag != was.ETag || sub.ContentHash != was.ContentHash || !sub.UpdatedAt.Equal(was.UpdatedAt) || sub.Total != 9<<30 {
			t.Errorf("%s: %+v", what, sub)
		}
		told += len(s.TakeNotices())
		if told > 1 || told == 1 && !slices.Equal(s.skippedSubjects(), []string{string(perm.Keychain)}) {
			t.Errorf("%s: told more than that the keychain is to be allowed", what)
		}
		if !s.running() {
			t.Errorf("%s: %+v", what, s.Status())
		}
	}
	s.runAutoUpdates()
	check("by itself")
	if len(s.state.autoFail) != 0 {
		t.Errorf("a failure: %+v", s.state.autoFail)
	}
	l.h.prof.fetchErr = errors.New("downloaded again")
	s.runAutoUpdates()
	check("by itself again")
	l.h.prof.fetchErr = nil
	wantsKeychain(t, "UpdateSubscription", s.UpdateSubscription(l.subID))
	check("by the user")
}

func TestKeychainDeniedAggregate(t *testing.T) {
	l := newHeldData(t, nil)
	s, store := l.open(l.ks)
	from, err := store.Put(model.Subscription{Name: "From", Source: urlSubscriptionK, URL: "https://o.example.com"})
	must(t, err)
	must(t, store.SetContent(from.ID, []byte(aggTestYAML)))
	spec := aggTestSpec()
	spec.Sources = []model.AggregateSource{{Kind: model.AggSourceSub, SubID: from.ID, Prefix: "A "}} // nothing sealed in it
	agg, err := s.SaveAggregate(model.Subscription{Name: "聚合"}, spec, true)
	must(t, err)
	s.Shutdown()
	l.runs(t, nil)
	s, store = l.pending(t)
	content, _ := store.Content(agg.ID)
	next := spec.Clone()
	next.Sources[0].Prefix = "New "
	in, _ := store.Get(agg.ID)
	in.Name = "另一个"
	wantsKeychain(t, "SaveAggregate", second(s.SaveAggregate(in, next, false)))
	if now, _ := store.Content(agg.ID); string(now) != string(content) {
		t.Errorf("stored:\n%s", now)
	}
	if kept, _ := store.AggregateSpec(agg.ID); kept.Sources[0].Prefix != spec.Sources[0].Prefix {
		t.Errorf("stored: %+v", kept)
	}
	if sub, _ := store.Get(agg.ID); sub.Name != "聚合" {
		t.Errorf("stored: %+v", sub)
	}
}

// hotChanges are what the running core takes without a config, and what is said
// of each in the next one.
var hotChanges = map[string]struct {
	edit func(*model.Settings)
	line string
}{
	"mode":           {func(set *model.Settings) { set.Mode = model.ModeGlobal }, "mode: global\n"},
	"port":           {func(set *model.Settings) { set.MixedPort = 7999 }, "mixed-port: 7999\n"},
	"LAN":            {func(set *model.Settings) { set.AllowLAN = false }, "allow-lan: false\n"},
	"log level":      {func(set *model.Settings) { set.LogLevel = "debug" }, "log-level: debug\n"},
	"sniffer":        {func(set *model.Settings) { set.Sniffer.Enable = !set.Sniffer.Enable }, "sniffer:\n  enable: "},
	"HTTP port":      {func(set *model.Settings) { set.Advanced.HTTPPort = 7998 }, "\nport: 7998\n"},
	"SOCKS port":     {func(set *model.Settings) { set.Advanced.SocksPort = 7997 }, "socks-port: 7997\n"},
	"TCP concurrent": {func(set *model.Settings) { set.Advanced.TCPConcurrent = true }, "tcp-concurrent: true\n"},
	"interface":      {func(set *model.Settings) { set.Advanced.InterfaceName = "en7" }, "interface-name: en7\n"},
}

// Everything settingsPatch has is in hotInputs.
func TestHotInputsAreThePatch(t *testing.T) {
	if len(hotChanges) != len(hotInputs) {
		t.Errorf("%d changes, %d inputs", len(hotChanges), len(hotInputs))
	}
	covered := controller.ConfigPatch{}
	for name, c := range hotChanges {
		old := defaultSettings()
		old.AllowLAN = true
		old.Advanced.TCPConcurrent = false
		in := copySettings(old)
		c.edit(&in)
		patch, ok := settingsPatch(old, in)
		if !ok {
			t.Errorf("%s: not in the patch", name)
		}
		from, to := reflect.ValueOf(patch), reflect.ValueOf(&covered).Elem()
		for i := range from.NumField() {
			if !from.Field(i).IsZero() {
				to.Field(i).Set(from.Field(i))
			}
		}
		was, is := inputsOf(settingsInput(old), old), inputsOf(settingsInput(in), in)
		for path := range is {
			if was[path] == is[path] {
				continue
			}
			known := false
			for _, h := range hotInputs {
				known = known || h.path == path
			}
			if !known {
				t.Errorf("%s: %s is not in hotInputs", name, path)
			}
		}
	}
	for i, v := 0, reflect.ValueOf(covered); i < v.NumField(); i++ {
		if name := v.Type().Field(i).Name; v.Field(i).IsZero() && name != "BindAddress" && name != "IPv6" && name != "Tun" {
			t.Errorf("ConfigPatch.%s is in no case", name)
		}
	}
}

// What the running core has been told is what it ran with, before the keychain
// was shut and since.
func TestKeychainDeniedToldAll(t *testing.T) {
	for name, c := range hotChanges {
		save := func(t *testing.T, l *heldData, s *Service) {
			t.Helper()
			set := s.Settings()
			c.edit(&set)
			reloads := l.h.ctrl.reloads
			must(t, s.SaveSettings(set))
			if l.h.ctrl.reloads != reloads {
				t.Fatal("it is not told without a config")
			}
		}
		// as is what composing it anew says of it.
		as := func(t *testing.T, s *Service) {
			t.Helper()
			in, _, err := s.buildInput(composeArgs{})
			must(t, err)
			now, err := profile.Compose(in)
			must(t, err)
			last, err := os.ReadFile(s.runtime)
			must(t, err)
			told, err := withHot(last, now.YAML)
			must(t, err)
			if string(told) != string(last) || !strings.Contains(string(last), c.line) {
				t.Errorf("runs with:\n%s\nwant as in:\n%s", last, now.YAML)
			}
		}
		t.Run(name+", with the key", func(t *testing.T) {
			l := newHeldData(t, nil)
			l.runs(t, func(s *Service, _ *profile.Store) { save(t, l, s) })
			s, _ := l.pending(t)
			as(t, s)
		})
		t.Run(name+", without", func(t *testing.T) {
			l := newHeldData(t, nil)
			before := l.runs(t, nil)
			s, _ := l.pending(t)
			set := s.Settings()
			save(t, l, s)
			l.crash(s, errors.New("exit status 2"))
			if !s.running() || s.Status().NeedsKeychain {
				t.Fatalf("does not come back: %+v", s.Status())
			}
			as(t, s)
			must(t, s.SaveSettings(set)) // and back
			must(t, s.RestartCore())
			if now := l.config(t, s); now != before {
				t.Errorf("runs with:\n%s\nwant:\n%s", now, before)
			}
		})
	}
}

// Nothing the user would call a change.
func TestKeychainDeniedNoChange(t *testing.T) {
	aTrustList := func(t *testing.T, _ *heldData, s *Service) {
		set := s.Settings()
		set.ATrust.CorpDomains = []string{"corp.example"}
		must(t, s.SaveSettings(set))
	}
	for name, c := range map[string]struct {
		edit   func(*model.Settings)
		change func(*testing.T, *heldData, *Service)
	}{
		"geo files":              {change: func(t *testing.T, _ *heldData, s *Service) { must(t, s.UpdateGeoData()) }},
		"aTrust's list":          {change: aTrustList},
		"aTrust's list, on":      {edit: func(set *model.Settings) { set.ATrustCompat = true }, change: aTrustList},
		"aTrust's list, stopped": {change: func(t *testing.T, l *heldData, s *Service) { must(t, s.StopCore()); aTrustList(t, l, s) }},
		"authentication, refused": {change: func(t *testing.T, l *heldData, s *Service) {
			l.h.ctrl.hook(func(f *fakeCtrl) { f.reloadFn = func(string) error { return errors.New("refused") } })
			set := s.Settings()
			set.Advanced.Authentication = []string{"other:pw"}
			if s.SaveSettings(set) == nil {
				t.Fatal("taken")
			}
			l.h.ctrl.hook(func(f *fakeCtrl) { f.reloadFn = nil })
		}},
		"authentication, and back": {change: func(t *testing.T, _ *heldData, s *Service) {
			must(t, s.StopCore())
			for _, auth := range []string{"other:pw", "third:pw", lockedCred} {
				must(t, s.updateSettings(func(set *model.Settings) { set.Advanced.Authentication = []string{auth} }))
			}
		}},
		"password of a node, refused": {change: func(t *testing.T, l *heldData, s *Service) {
			l.h.ctrl.hook(func(f *fakeCtrl) { f.reloadFn = func(string) error { return errors.New("refused") } })
			n := s.ManualNodes()[0]
			n.Password = "other"
			if second(s.SaveManualNode(n)) == nil {
				t.Fatal("taken")
			}
			l.h.ctrl.hook(func(f *fakeCtrl) { f.reloadFn = nil })
		}},
	} {
		t.Run(name, func(t *testing.T) {
			l := newHeldData(t, c.edit)
			want := l.sealed(t)
			config := l.runs(t, func(s *Service, _ *profile.Store) { c.change(t, l, s) })
			if got := l.sealed(t); !reflect.DeepEqual(got, want) {
				t.Errorf("sealed anew:\n got %v\nwant %v", got, want)
			}
			s, _ := l.pending(t)
			if got := l.config(t, s); got != config {
				t.Errorf("runs with:\n%s\nwant:\n%s", got, config)
			}
		})
	}
	t.Run("geo files, without the key", func(t *testing.T) {
		l := newHeldData(t, nil)
		l.runs(t, nil)
		s, _ := l.pending(t)
		must(t, s.UpdateGeoData())
		l.crash(s, errors.New("exit status 2"))
		if !s.running() {
			t.Errorf("does not come back: %+v", s.Status())
		}
	})
}

// A setting of a layer that the core would have to take is a change.
func TestKeychainDeniedLayerSetting(t *testing.T) {
	l := newHeldData(t, func(set *model.Settings) { set.ATrustCompat = true; set.ATrust.CorpDomains = []string{"corp.example"} })
	l.runs(t, func(s *Service, _ *profile.Store) {
		must(t, s.StopCore())
		must(t, s.updateSettings(func(set *model.Settings) { set.ATrust.Always = true }))
	})
	s, _ := l.open(newLockedKeychain(l.ks.m))
	s.bootstrap()
	l.held(t, s)
}

var testATrust = atrust.Info{Ifaces: []string{"utun9"}, CIDRs: []string{"10.9.0.0/16"}, Processes: []string{"aTrustAgent", "aTrustTray"}}

// A VPN that comes while the core cannot take the layer for it starts nothing
// and stops nothing, and nothing says that it is there.
func TestKeychainDeniedLayers(t *testing.T) {
	for name, c := range map[string]struct {
		edit    func(*model.Settings)
		come    func(l *heldData)
		again   func(l *heldData) // the same, found in another way
		leave   func(l *heldData)
		recheck func(s *Service)
		applied func(st model.Status) bool
		in      string // of the layer, in the config
	}{
		"aTrust": {
			edit: func(set *model.Settings) { set.ATrustCompat = true },
			come: func(l *heldData) { l.h.vpn.set(testATrust) },
			again: func(l *heldData) {
				i := testATrust
				i.Processes = []string{"aTrustTray", "aTrustAgent"}
				l.h.vpn.set(i)
			},
			leave:   func(l *heldData) { l.h.vpn.set(atrust.Info{}) },
			recheck: func(s *Service) { s.recheckCoexist() },
			applied: func(st model.Status) bool { return st.ATrust.Applied },
			in:      "10.9.0.0/16",
		},
		"Tailscale": {
			edit:  func(set *model.Settings) { set.TailscaleCompat = true },
			come:  func(l *heldData) { l.h.ts.set(sampleTS) },
			again: func(l *heldData) { l.h.ts.set(sampleTS) },
			leave: func(l *heldData) { l.h.ts.set(tailscale.Info{}) },
			recheck: func(s *Service) {
				for range tailscaleGrace {
					s.recheckTailscale()
				}
			},
			applied: func(st model.Status) bool { return st.Tailscale.Applied },
			in:      profile.TailscaleOutbound,
		},
	} {
		told := func(s *Service) (out []string) {
			for _, n := range s.TakeNotices() {
				out = append(out, n.Title)
			}
			return out
		}
		t.Run(name+" comes", func(t *testing.T) {
			l := newHeldData(t, c.edit)
			l.runs(t, nil)
			s, _ := l.pending(t)
			config := l.config(t, s)
			c.come(l)
			c.recheck(s)
			check := func(when string) {
				t.Helper()
				if n := told(s); len(n) != 0 {
					t.Errorf("%s: told %q", when, n)
				}
				if st := s.Status(); c.applied(st) || !s.running() || l.config(t, s) != config {
					t.Errorf("%s: %+v", when, st)
				}
			}
			check("found")
			must(t, s.RestartCore())
			check("started again")
			c.leave(l)
			c.recheck(s)
			check("gone")
			c.come(l)
			c.recheck(s)
			s.Shutdown()
			s, _ = l.pending(t) // there from the start
			check("the next run")
			s.Shutdown()

			l.ran = nil
			s, _ = l.open(l.ks) // allowed at last
			s.bootstrap()
			if !c.applied(s.Status()) || !strings.Contains(l.config(t, s), c.in) {
				t.Errorf("with the key: %+v", s.Status())
			}
		})
		t.Run(name+" is there", func(t *testing.T) {
			l := newHeldData(t, c.edit)
			c.come(l)
			l.runs(t, nil)
			c.again(l)
			s, _ := l.pending(t)
			if !c.applied(s.Status()) || !strings.Contains(l.config(t, s), c.in) {
				t.Errorf("the layer it runs with: %+v", s.Status())
			}
			c.leave(l)
			c.recheck(s)
			if n := told(s); c.applied(s.Status()) || len(n) != 0 {
				t.Errorf("told %q, %+v", n, s.Status())
			}
		})
	}
	t.Run("turned on", func(t *testing.T) {
		l := newHeldData(t, nil)
		l.runs(t, nil)
		l.h.vpn.set(testATrust)
		s, _ := l.pending(t)
		set := s.Settings()
		set.ATrustCompat = true
		wantsKeychain(t, "SaveSettings", s.SaveSettings(set))
		if n := s.TakeNotices(); len(n) != 0 || s.Status().ATrust.Running || s.Settings().ATrustCompat {
			t.Errorf("told %+v, %+v", n, s.Status().ATrust)
		}
	})
	t.Run("the node is not paused", func(t *testing.T) {
		l := newHeldData(t, func(set *model.Settings) { set.TailscaleBuiltin.Enabled = true })
		l.runs(t, nil)
		s, _ := l.pending(t)
		was := s.Status().Tailscale.Builtin.State
		if was == "" || !s.Status().Tailscale.Applied {
			t.Fatalf("%+v", s.Status().Tailscale)
		}
		l.h.ts.set(sampleTS)
		s.recheckTailscale()
		if n := s.TakeNotices(); len(n) != 0 || s.Status().Tailscale.Builtin.State != was || s.Status().Tailscale.Applied {
			t.Errorf("told %+v, %+v", n, s.Status().Tailscale)
		}
	})
}

// A runtime.yaml with an auth key that has been replaced does not run again.
func TestKeychainDeniedTailscaleKey(t *testing.T) {
	on := func(set *model.Settings) { set.TailscaleBuiltin.Enabled = true }
	for name, c := range map[string]struct {
		edit func(*model.Settings)
		key  string
		held bool
	}{
		"another":             {on, "tskey-new", true},
		"removed":             {on, "", true},
		"the same":            {on, "tskey-old", false},
		"another, not in use": {nil, "tskey-new", false},
	} {
		t.Run(name, func(t *testing.T) {
			l := newHeldData(t, c.edit)
			s, _ := l.open(l.ks)
			must(t, s.SetTailscaleAuthKey("tskey-old"))
			s.bootstrap()
			if strings.Contains(l.ran[0], "tskey-old") != (c.edit != nil) {
				t.Fatal(l.ran[0])
			}
			must(t, s.StopCore())
			must(t, s.SetTailscaleAuthKey(c.key))
			s.Shutdown()
			l.ran = nil
			s, _ = l.open(newLockedKeychain(l.ks.m))
			s.bootstrap()
			if c.held {
				l.held(t, s)
			} else if len(l.ran) != 1 {
				t.Errorf("%+v", s.Status())
			}
			files, _ := filepath.Glob(filepath.Join(s.workDir, "*.json"))
			for _, f := range files {
				data, _ := os.ReadFile(f)
				for _, key := range []string{"tskey-old", "tskey-new", contentSHA256([]byte("tskey-old"))} {
					if strings.Contains(string(data), key) {
						t.Errorf("%s has the key", f)
					}
				}
			}
		})
	}
	t.Run("while it runs", func(t *testing.T) {
		l := newHeldData(t, on)
		s, _ := l.open(l.ks)
		must(t, s.SetTailscaleAuthKey("tskey-old"))
		s.Shutdown()
		l.runs(t, nil)
		ks := newLockedKeychain(l.ks.m)
		ks.free[tsAuthKeyKey] = true
		l.ran = nil
		s, _ = l.open(ks)
		s.bootstrap()
		wantsKeychain(t, "SetTailscaleAuthKey", s.SetTailscaleAuthKey("tskey-new"))
		if got := ks.get(tsAuthKeyKey); !strings.Contains(got, "tskey-old") {
			t.Errorf("stored %q", got)
		}
		must(t, s.RestartCore())
	})
}

// A new core that waits for the keychain is not a broken one.
func TestKeychainDeniedCoreSwitch(t *testing.T) {
	install := func(t *testing.T, l *heldData, s *Service, version string) string {
		t.Helper()
		bin := s.coreVersionPath(version)
		must(t, os.MkdirAll(filepath.Dir(bin), 0o700))
		must(t, os.WriteFile(bin, []byte("core "+version), 0o700))
		must(t, writeCoreMeta(filepath.Dir(bin), coreMeta{Version: version, Channel: model.CoreChannelStable, Source: "test"}))
		s.refreshCores()
		return bin
	}
	find := func(l *heldData, fn func(string) (string, error)) {
		l.h.core.mu.Lock()
		l.h.core.findFn = fn
		l.h.core.mu.Unlock()
	}
	switched := func(t *testing.T, l *heldData, s *Service, version, bin string) {
		t.Helper()
		if err := s.UseCore(version); err != nil {
			t.Errorf("UseCore = %v", err)
		}
		if st := s.Status(); s.Settings().CorePath != bin || st.CoreVersion != "v1.19.33" || st.Core != model.CoreStopped || st.CoreError != "" || !st.NeedsKeychain {
			t.Errorf("CorePath %q, %+v", s.Settings().CorePath, st)
		}
	}
	t.Run("the core was missing", func(t *testing.T) {
		l := newHeldData(t, nil)
		l.runs(t, nil)
		s, store := l.open(newLockedKeychain(l.ks.m))
		find(l, realFind)
		s.mu.Lock()
		s.resolveBinaryLocked()
		s.mu.Unlock()
		must(t, second(store.SetCustomRules([]model.CustomRule{{Type: "DOMAIN", Payload: "a.com", Target: "N1"}})))
		s.bootstrap()
		switched(t, l, s, "v1.19.33", install(t, l, s, "v1.19.33"))
		if len(l.ran) != 0 {
			t.Error("started")
		}
	})
	t.Run("the core ran", func(t *testing.T) { // and its config is gone meanwhile
		l := newHeldData(t, nil)
		l.runs(t, nil)
		s, _ := l.pending(t)
		bin := install(t, l, s, "v1.19.9")
		find(l, func(custom string) (string, error) {
			if custom != "" {
				return realFind(custom)
			}
			return "/fake/mihomo", nil
		})
		must(t, os.Remove(s.runtime))
		switched(t, l, s, "v1.19.9", bin)
	})
}

// "Keep it on and start the core" while the core cannot start: the question
// stands, for the proxy points at nothing.
func TestKeychainDeniedRecovery(t *testing.T) {
	l := newHeldData(t, nil)
	l.h.sys.state.Enabled, l.h.sys.state.Host, l.h.sys.state.Port = true, "127.0.0.1", 7890
	must(t, os.WriteFile(filepath.Join(l.dir, markerFile), []byte("127.0.0.1:7890\n"), 0o600))
	s, _ := l.open(newLockedKeychain(l.ks.m))
	s.bootstrap()
	if !s.Status().PendingRecovery {
		t.Fatal("no question")
	}
	for range 2 {
		wantsKeychain(t, "ResolveRecovery", s.ResolveRecovery(false))
		if _, stands := s.standing(EvRecovery); !stands || !s.Status().PendingRecovery || !s.Status().NeedsKeychain {
			t.Fatalf("notice %v, %+v", stands, s.Status())
		}
	}
	must(t, s.ResolveRecovery(true))
	if cur, _ := l.h.sys.Get(); cur.Enabled || s.Status().PendingRecovery {
		t.Errorf("%+v, %+v", cur, s.Status())
	}
}

// NeedsKeychain says how things are.
func TestKeychainDeniedStatus(t *testing.T) {
	for name, do := range map[string]func(l *heldData, s *Service) error{
		"TUN": func(_ *heldData, s *Service) error { return s.SetTUN(true) },
		"setting": func(_ *heldData, s *Service) error {
			set := s.Settings()
			set.Advanced.DisableKeepAlive = true
			return s.SaveSettings(set)
		},
		"by itself": func(_ *heldData, s *Service) error {
			kept, err := os.ReadFile(s.runtimeInputsPath())
			_ = os.Remove(s.runtimeInputsPath())
			defer os.WriteFile(s.runtimeInputsPath(), kept, 0o600)
			if s.mayStartItself(startAgain) {
				return errors.Join(err, errors.New("it may start"))
			}
			return errors.Join(err, s.keyWanted())
		},
		"restart": func(_ *heldData, s *Service) error {
			kept, err := os.ReadFile(s.runtimeInputsPath())
			_ = os.Remove(s.runtimeInputsPath())
			defer os.WriteFile(s.runtimeInputsPath(), kept, 0o600)
			return errors.Join(err, s.RestartCore())
		},
	} {
		t.Run("refused while running, "+name, func(t *testing.T) {
			l := newHeldData(t, nil)
			l.h.helper.installed = true
			l.runs(t, nil)
			s, _ := l.pending(t)
			wantsKeychain(t, name, do(l, s))
			must(t, s.StopCore())
			if s.Status().NeedsKeychain {
				t.Error("the card waits for nothing")
			}
			must(t, s.StartCore())
		})
	}
	node := model.ManualNode{Name: "N2", Type: model.ProxyTypeTrojan, Server: "n2.example.com", Port: 443, Password: "x"}
	for name, c := range map[string]struct{ change, back func(s *Service) error }{
		"setting": {
			func(s *Service) error { return s.updateSettings(func(set *model.Settings) { set.AllowLAN = false }) },
			func(s *Service) error { set := s.Settings(); set.AllowLAN = true; return s.SaveSettings(set) },
		},
		"mode": {
			func(s *Service) error {
				return s.updateSettings(func(set *model.Settings) { set.Mode = model.ModeGlobal })
			},
			func(s *Service) error { return s.SetMode(model.ModeRule) },
		},
		"node": {
			func(s *Service) error { return second(s.SaveManualNode(node)) },
			func(s *Service) error { return s.DeleteManualNode(s.ManualNodes()[1].ID) },
		},
		"override": {
			func(s *Service) error { return s.SaveOverride("global", model.OverrideYAML, "etag-support: false\n") },
			func(s *Service) error { return s.DeleteOverrideEntry("global") },
		},
	} {
		t.Run("changed back, "+name, func(t *testing.T) {
			l := newHeldData(t, nil)
			l.runs(t, nil)
			s, _ := l.open(newLockedKeychain(l.ks.m))
			must(t, c.change(s))
			s.bootstrap()
			l.held(t, s)
			must(t, c.back(s))
			if s.Status().NeedsKeychain {
				t.Error("still waits")
			}
			must(t, s.StartCore())
		})
	}
	t.Run("the helper is there again", func(t *testing.T) {
		l, s := pendingTUN(t)
		s.Shutdown()
		l.h.helper.set(func(h *fakeHelper) { h.installed = false })
		l.ran = nil
		s, _ = l.open(newLockedKeychain(l.ks.m))
		s.bootstrap()
		l.held(t, s)
		l.h.helper.set(func(h *fakeHelper) { h.installed = true })
		s.refreshHelper()
		if s.Status().NeedsKeychain {
			t.Error("still waits")
		}
	})
}
