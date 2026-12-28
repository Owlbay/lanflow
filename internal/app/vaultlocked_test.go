package app

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"lanflow/internal/core"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/syncfile"
)

// deniedSecrets is a keychain whose user refuses to let Lanflow read it;
// what is written goes to m.
type deniedSecrets struct {
	mu sync.Mutex
	m  map[string]string
}

func (d *deniedSecrets) Get(string) ([]byte, error) {
	return nil, errors.New("user interaction is not allowed")
}
func (d *deniedSecrets) Set(key string, value []byte) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.m == nil {
		d.m = map[string]string{}
	}
	d.m[key] = string(value)
	return nil
}
func (d *deniedSecrets) Delete(string) error { return nil }
func (d *deniedSecrets) written() map[string]string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return maps.Clone(d.m)
}

const (
	lockedCred = "proxyuser:proxy-auth-secret"
	lockedURL  = "https://provider.example.com/sub?token=sub-secret"
	lockedPass = "node-secret"
	lockedAgg  = "https://agg.example.com/list?key=agg-secret"
)

// lockedData is a data directory whose secrets were sealed by an earlier
// run with the key in ks.
type lockedData struct {
	dir             string
	ks              *fakeSecrets
	subID, aggID    string
	nodeID          string
	h               *harness // its fakes are those of the services
	openWithSecrets func(SecretStore) (*Service, *profile.Store)
}

// sealedFiles are the files that hold sealed values.
func (l *lockedData) sealedFiles() []string {
	return []string{settingsFile, "profiles.json", "manual-nodes.json", filepath.Join("profiles", l.aggID+".aggregate.json")}
}

// sealed returns the sealed values of every file, in order.
func (l *lockedData) sealed(t *testing.T) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	for _, f := range l.sealedFiles() {
		data, err := os.ReadFile(filepath.Join(l.dir, f))
		if err != nil {
			t.Fatal(err)
		}
		var v any
		if err := json.Unmarshal(data, &v); err != nil {
			t.Fatal(err)
		}
		var walk func(v any)
		walk = func(v any) {
			switch v := v.(type) {
			case map[string]any:
				for _, k := range slices.Sorted(maps.Keys(v)) {
					walk(v[k])
				}
			case []any:
				for _, e := range v {
					walk(e)
				}
			case string:
				if profile.IsSealed(v) {
					out[f] = append(out[f], v)
				}
			}
		}
		walk(v)
	}
	return out
}

func newLockedData(t *testing.T, edit func(*model.Settings)) *lockedData {
	t.Helper()
	saved := Secrets
	t.Cleanup(func() { Secrets = saved })
	l := &lockedData{dir: t.TempDir(), ks: newFakeSecrets()}
	h := newHarness(t, nil)
	l.h = h
	opt := Options{DataDir: l.dir, LogDir: t.TempDir(), CacheDir: t.TempDir(), ResourceDir: t.TempDir()}
	l.openWithSecrets = func(st SecretStore) (*Service, *profile.Store) {
		t.Helper()
		Secrets = st
		store, err := profile.Open(l.dir)
		if err != nil {
			t.Fatal(err)
		}
		d := nextDeps(h.s)
		d.store = store
		s, err := newServiceWith(opt, d)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Shutdown)
		return s, store
	}
	s, store := l.openWithSecrets(l.ks)
	sub, err := store.Put(model.Subscription{Name: "Main", Source: urlSubscriptionK, URL: lockedURL})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetContent(sub.ID, []byte("proxies: []\n")); err != nil {
		t.Fatal(err)
	}
	if err := store.SetCurrent(sub.ID); err != nil {
		t.Fatal(err)
	}
	nodes, err := store.SetManualNodes([]model.ManualNode{{Name: "N1", Type: model.ProxyTypeTrojan, Server: "n.example.com", Port: 443, Password: lockedPass}})
	if err != nil {
		t.Fatal(err)
	}
	agg, err := store.Put(model.Subscription{Name: "Agg", Source: model.SourceAggregate})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetAggregateSpec(agg.ID, model.AggregateSpec{
		Version: model.AggregateSpecVersion,
		Sources: []model.AggregateSource{{ID: "s1", Kind: model.AggSourceURL, URL: lockedAgg}},
	}); err != nil {
		t.Fatal(err)
	}
	l.subID, l.aggID, l.nodeID = sub.ID, agg.ID, nodes[0].ID
	set := s.Settings()
	set.Advanced.Authentication = []string{lockedCred}
	if edit != nil {
		edit(&set)
	}
	if err := s.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	for f, v := range l.sealed(t) {
		if len(v) != 1 {
			t.Fatalf("%s holds %d sealed values, want 1", f, len(v))
		}
	}
	if len(l.sealed(t)) != len(l.sealedFiles()) {
		t.Fatalf("sealed files = %v", l.sealed(t))
	}
	s.Shutdown() // else what it does at the start may write over the next one's files
	return l
}

// lockedStores are the ways the key does not open what is on the disk.
func lockedStores() map[string]func() SecretStore {
	return map[string]func() SecretStore{
		"refused":     func() SecretStore { return &deniedSecrets{} },
		"unsupported": func() SecretStore { return unsupportedSecrets{} },
		"key gone":    func() SecretStore { return newFakeSecrets() },
		"other key": func() SecretStore {
			ks := newFakeSecrets()
			if _, err := loadOrCreateLocalVault(ks, false); err != nil {
				panic(err)
			}
			return ks
		},
	}
}

// composed is the configuration the core would get.
func composed(t *testing.T, s *Service) string {
	t.Helper()
	in, _, err := s.buildInput(composeArgs{})
	if err != nil {
		t.Fatal(err)
	}
	out, err := profile.Compose(in)
	if err != nil {
		t.Fatal(err)
	}
	return string(out.YAML)
}

// TestLockedSecretsStayOnDisk: whatever is saved while the key is not
// there, the sealed values stay as they are and open again with the key.
func TestLockedSecretsStayOnDisk(t *testing.T) {
	for name, st := range lockedStores() {
		t.Run(name, func(t *testing.T) {
			l := newLockedData(t, nil)
			want := l.sealed(t)
			s, store := l.openWithSecrets(st())

			if err := s.persistSettings(); err != nil {
				t.Fatal(err)
			}
			if err := s.updateSettings(func(set *model.Settings) { set.MainGroup = "G" }); err != nil {
				t.Fatal(err)
			}
			set := s.Settings()
			set.CloseToTray = !set.CloseToTray
			if err := s.SaveSettings(set); err != nil {
				t.Fatal(err)
			}
			if _, err := s.mergeSub(l.subID, func(cur *model.Subscription) { cur.LastError = "x" }); err != nil {
				t.Fatal(err)
			}
			if _, err := store.SetManualNodes(store.ManualNodes()); err != nil {
				t.Fatal(err)
			}
			// an aggregate built again over the sources that cannot be read
			if err := store.SetAggregateSpec(l.aggID, model.AggregateSpec{Version: model.AggregateSpecVersion}); err == nil {
				t.Error("sources that cannot be read were replaced")
			}
			if got := l.sealed(t); !maps.EqualFunc(got, want, slices.Equal) {
				t.Fatalf("sealed values changed:\n got %v\nwant %v", got, want)
			}

			s2, store2 := l.openWithSecrets(l.ks)
			if got := s2.Settings().Advanced.Authentication; !slices.Equal(got, []string{lockedCred}) {
				t.Errorf("authentication = %v", got)
			}
			if sub, _ := store2.Get(l.subID); sub.URL != lockedURL || sub.LastError != "x" {
				t.Errorf("subscription = %+v", sub)
			}
			if n := store2.ManualNodes(); len(n) != 1 || n[0].Password != lockedPass {
				t.Errorf("manual nodes = %+v", n)
			}
			if spec, ok := store2.AggregateSpec(l.aggID); !ok || spec.Sources[0].URL != lockedAgg {
				t.Errorf("aggregate = %+v, %v", spec, ok)
			}
		})
	}
}

// TestLockedAuthKeepsLANClosed: with the proxy authentication unreadable
// the core still asks for one, so 允许局域网 never opens the proxy to all.
func TestLockedAuthKeepsLANClosed(t *testing.T) {
	for name, st := range lockedStores() {
		for _, lan := range []bool{true, false} { // off: PATCH /configs may turn it on without a new config
			t.Run(name, func(t *testing.T) {
				l := newLockedData(t, func(set *model.Settings) { set.AllowLAN = lan })
				s, _ := l.openWithSecrets(st())
				y := composed(t, s)
				if !strings.Contains(y, "\nauthentication:\n") {
					t.Fatalf("no authentication in the configuration:\n%s", y)
				}
				if strings.Contains(y, profile.SealedPrefix) {
					t.Fatalf("sealed value in the configuration:\n%s", y)
				}
				if !s.Status().AuthLocked {
					t.Error("Status.AuthLocked = false")
				}
				if got := s.Settings(); got.AllowLAN != lan || len(got.Advanced.Authentication) != 0 {
					t.Errorf("settings: LAN %v, authentication %v", got.AllowLAN, got.Advanced.Authentication)
				}
			})
		}
	}
}

// TestLockedAuthReplaced: the user enters another authentication, which
// is used and saved in place of the one that cannot be read; clearing it
// again does not open the proxy.
func TestLockedAuthReplaced(t *testing.T) {
	l := newLockedData(t, func(set *model.Settings) { set.AllowLAN = true })
	s, _ := l.openWithSecrets(&deniedSecrets{})
	set := s.Settings()
	set.Advanced.Authentication = []string{"new:pw"}
	if err := s.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	if y := composed(t, s); !strings.Contains(y, "new:pw") || strings.Contains(y, "lanflow-locked") {
		t.Fatalf("configuration:\n%s", y)
	}
	if s.Status().AuthLocked {
		t.Error("still locked after a new authentication")
	}
	if got, err := loadSettings(l.dir); err != nil || !slices.Equal(got.Advanced.Authentication, []string{"new:pw"}) {
		t.Fatalf("saved = %v, %v", got.Advanced.Authentication, err)
	}
	set = s.Settings()
	set.Advanced.Authentication = nil
	if err := s.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	if y := composed(t, s); !strings.Contains(y, "\nauthentication:\n") {
		t.Fatalf("cleared: the proxy is open:\n%s", y)
	}
}

// TestLockedSecretsAreNotUsed: a sealed value is not taken for the link
// or credential itself.
func TestLockedSecretsAreNotUsed(t *testing.T) {
	for name, st := range lockedStores() {
		t.Run(name, func(t *testing.T) {
			l := newLockedData(t, nil)
			secrets := st()
			s, store := l.openWithSecrets(secrets)
			if sub, _ := store.Get(l.subID); sub.URL != "" {
				t.Errorf("link = %q", sub.URL)
			}
			if n := store.ManualNodes(); n[0].Password != "" {
				t.Errorf("password = %q", n[0].Password)
			}
			if spec, ok := store.AggregateSpec(l.aggID); ok {
				t.Errorf("aggregate = %+v", spec)
			}
			if y := composed(t, s); strings.Contains(y, profile.SealedPrefix) || strings.Contains(y, "n.example.com") {
				t.Errorf("configuration:\n%s", y)
			}

			// updating says why, and asks no server
			for id, want := range map[string]error{l.subID: errVaultLocked, l.aggID: errAggregateLocked} {
				err := s.UpdateSubscription(id)
				if !errors.Is(err, want) {
					t.Errorf("update %s = %v", id, err)
				}
			}
			if _, err := s.AggregateSpec(l.aggID); !errors.Is(err, errAggregateLocked) {
				t.Errorf("AggregateSpec = %v", err)
			}
			for _, sub := range s.Subscriptions() {
				if sub.ID == l.subID && !sub.LinkLocked {
					t.Errorf("LinkLocked not set: %+v", sub)
				}
			}

			// what the keychain is asked to keep
			if err := s.storeLinkSecrets(store.List()); err != nil {
				t.Error(err)
			}
			if err := s.storeManualNodeSecrets(store.ManualNodes()); err != nil {
				t.Error(err)
			}
			var kept map[string]string
			switch k := secrets.(type) {
			case *deniedSecrets:
				kept = k.written()
			case *fakeSecrets:
				kept = k.m
			}
			for k, v := range kept {
				if profile.IsSealed(v) {
					t.Errorf("keychain %s = %q", k, v)
				}
			}
		})
	}
}

// TestLockedSecretsPauseSync: a configuration without its secrets is
// neither written to the sync folder (it would take the authentication
// off every device) nor mixed with the file; nor is it backed up.
func TestLockedSecretsPauseSync(t *testing.T) {
	folder := t.TempDir()
	l := newLockedData(t, nil)
	s, _ := l.openWithSecrets(l.ks)
	if err := s.SetConfigSync(model.SyncFolder, folder, ""); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(folder, "lanflow.yaml")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s.Shutdown()

	s, _ = l.openWithSecrets(&deniedSecrets{})
	s.markSyncDirty()
	s.syncStep()
	if st := s.ConfigSyncStatus(); st.State != model.SyncStateError || !st.Paused || !strings.HasSuffix(st.Error, errVaultLocked.Error()) {
		t.Errorf("status = %+v", st)
	}
	for name, err := range map[string]error{
		"push":       second(s.SyncConfigNow(model.SyncDirPush)),
		"pull":       second(s.SyncConfigNow(model.SyncDirPull)),
		"both":       second(s.SyncConfigNow(model.SyncDirBoth)),
		"set":        s.SetConfigSync(model.SyncFolder, folder, model.SyncUseLocal),
		"passphrase": s.SetSyncPassphrase("a long passphrase"),
		"apply":      second(s.ApplyConfigFile(path, false)),
		"backup":     second(s.backupDocument()),
		"export":     s.ExportSettings(filepath.Join(t.TempDir(), "x.yaml"), true),
		"pack":       s.ExportLanflowPack(filepath.Join(t.TempDir(), "x.lanflow"), "", true),
	} {
		if !errors.Is(err, errVaultLocked) {
			t.Errorf("%s = %v, want errVaultLocked", name, err)
		}
	}
	s.writeSyncFile(folder)
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Fatalf("sync file changed:\n%s", after)
	}
	s.Shutdown()

	// with the key back, sync goes on
	s, _ = l.openWithSecrets(l.ks)
	if err := second(s.SyncConfigNow(model.SyncDirPush)); err != nil {
		t.Fatal(err)
	}
}

func second[T any](_ T, err error) error { return err }

// TestSyncResumesWhenSecretsAreReplaced: entering what cannot be read
// again ends the pause in the same run.
func TestSyncResumesWhenSecretsAreReplaced(t *testing.T) {
	folder := t.TempDir()
	l := newLockedData(t, func(set *model.Settings) {
		set.Sync = model.ConfigSyncSettings{Mode: model.SyncFolder, Dir: folder}
	})
	s, store := l.openWithSecrets(&deniedSecrets{})
	s.cs.debounce = 1
	s.syncStep()
	if st := s.ConfigSyncStatus(); st.State != model.SyncStateError {
		t.Fatalf("status = %+v", st)
	}
	if err := store.Delete(l.subID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetManualNodes(nil); err != nil {
		t.Fatal(err)
	}
	set := s.Settings()
	set.Advanced.Authentication = []string{"new:pw"}
	if err := s.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	s.syncStep()
	s.syncStep()
	if st := s.ConfigSyncStatus(); st.State != model.SyncStateOK || st.Error != "" {
		t.Fatalf("status = %+v", st)
	}

	// Nothing of the old key is left once the aggregate is gone too: the
	// next start makes a new key, and has nothing to complain about.
	if err := store.Delete(l.aggID); err != nil {
		t.Fatal(err)
	}
	s.Shutdown()
	s, _ = l.openWithSecrets(newFakeSecrets())
	if s.localVault() == nil || len(s.TakeNotices()) != 0 {
		t.Error("no new key after the old data was replaced")
	}
	if got := s.Settings().Advanced.Authentication; !slices.Equal(got, []string{"new:pw"}) {
		t.Errorf("authentication = %v", got)
	}
}

// TestMissingVaultKeyIsNotReplaced: no new key is made while the disk
// holds values of the old one; without any, one is.
func TestMissingVaultKeyIsNotReplaced(t *testing.T) {
	l := newLockedData(t, nil)
	for _, only := range l.sealedFiles() { // any one of the files is enough
		t.Run(filepath.Base(only), func(t *testing.T) {
			dir := t.TempDir()
			if err := os.CopyFS(dir, os.DirFS(l.dir)); err != nil {
				t.Fatal(err)
			}
			for _, f := range l.sealedFiles() {
				if f == only {
					continue
				}
				p := filepath.Join(dir, f)
				data, err := os.ReadFile(p)
				if err != nil {
					t.Fatal(err)
				}
				for _, v := range l.sealed(t)[f] {
					data = []byte(strings.ReplaceAll(string(data), v, "u:plain"))
				}
				if err := os.WriteFile(p, data, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			ks := newFakeSecrets()
			keep := l.dir
			l.dir = dir
			defer func() { l.dir = keep }()
			store, err := profile.Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			Secrets = ks
			h := newHarness(t, nil)
			ks.m = map[string]string{}
			ks.sets = 0
			d := nextDeps(h.s)
			d.store = store
			s, err := newServiceWith(Options{DataDir: dir, LogDir: t.TempDir(), CacheDir: t.TempDir(), ResourceDir: t.TempDir()}, d)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(s.Shutdown)
			if ks.sets != 0 || s.localVault() != nil {
				t.Fatalf("a new key was made (%d writes)", ks.sets)
			}
		})
	}
}

// TestLockedSecretsNamed: the service says what cannot be read and why, for the
// pages to show it, and no notice asks for a restart.
func TestLockedSecretsNamed(t *testing.T) {
	want := map[string]string{"refused": model.UnreadableNoStore, "unsupported": model.UnreadableNoStore,
		"key gone": model.UnreadableMissing, "other key": model.UnreadableChanged}
	for name, st := range lockedStores() {
		t.Run(name, func(t *testing.T) {
			l := newLockedData(t, nil)
			s, _ := l.openWithSecrets(st())
			u := s.Unreadable()
			if u.Reason != want[name] || !u.Auth || u.Count() != 4 ||
				!reflect.DeepEqual(u.Links, []model.UnreadableItem{{ID: l.subID, Name: "Main"}}) ||
				!reflect.DeepEqual(u.Nodes, []model.UnreadableItem{{ID: l.nodeID, Name: "N1"}}) ||
				!reflect.DeepEqual(u.Aggregates, []model.UnreadableItem{{ID: l.aggID, Name: "Agg"}}) {
				t.Errorf("Unreadable = %+v", u)
			}
			if n := s.TakeNotices(); len(n) != 0 {
				t.Errorf("notices = %+v", n)
			}
		})
	}
	l := newLockedData(t, nil)
	if s, _ := l.openWithSecrets(l.ks); !reflect.DeepEqual(s.Unreadable(), model.Unreadable{}) {
		t.Errorf("with the key: %+v", s.Unreadable())
	}
}

// composeProf composes as the app does.
type composeProf struct{ *fakeProf }

func (composeProf) Compose(in profile.Input) (profile.Output, error) { return profile.Compose(in) }

// openRuntimeYAML is a runtime configuration from before the user set an
// authentication, or from a version that lost it.
const openRuntimeYAML = "mixed-port: 7890\nallow-lan: true\nproxies: []\n"

// lockedWithOpenRuntime is a service with the authentication unreadable and
// such a configuration on the disk. ran are the configurations the core was
// started with.
func lockedWithOpenRuntime(t *testing.T) (l *lockedData, s *Service, ran *[]string) {
	t.Helper()
	l = newLockedData(t, func(set *model.Settings) { set.AllowLAN = true })
	s, _ = l.openWithSecrets(&deniedSecrets{})
	s.d.prof = composeProf{l.h.prof}
	if err := os.MkdirAll(filepath.Dir(s.runtime), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.runtime, []byte(openRuntimeYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	ran = &[]string{}
	l.h.mgr.startFn = func(spec core.Spec) error {
		data, err := os.ReadFile(spec.Config)
		*ran = append(*ran, string(data))
		return err
	}
	return l, s, ran
}

// TestLockedAuthNoOpenRollback: a start that fails does not go back to a
// configuration without an authentication.
func TestLockedAuthNoOpenRollback(t *testing.T) {
	l, s, ran := lockedWithOpenRuntime(t)
	read := l.h.mgr.startFn
	l.h.mgr.startFn = func(spec core.Spec) error {
		_ = read(spec)
		if len(*ran) == 1 {
			return errors.New("the port is taken")
		}
		return nil
	}
	if err := s.StartCore(); err == nil {
		t.Error("StartCore succeeded")
	}
	for i, y := range *ran {
		if !strings.Contains(y, "\nauthentication:\n") {
			t.Errorf("start %d without authentication:\n%s", i+1, y)
		}
	}
	// and the next start has the right one again
	if err := s.StartCore(); err != nil || !strings.Contains((*ran)[len(*ran)-1], "\nauthentication:\n") {
		t.Errorf("second start: %v", err)
	}
}

// TestLockedAuthNoOpenTakeOver: a core left running without an
// authentication is started again rather than taken over.
func TestLockedAuthNoOpenTakeOver(t *testing.T) {
	l, s, ran := lockedWithOpenRuntime(t)
	l.h.stray.found = true
	s.state.stray = &strayRun{}
	if !s.takeOver() {
		t.Fatal("no core taken over")
	}
	if l.h.mgr.adopts != 0 || l.h.stray.stops != 1 || len(*ran) != 1 || !strings.Contains((*ran)[0], "\nauthentication:\n") {
		t.Fatalf("adopts %d, stops %d, started with %q", l.h.mgr.adopts, l.h.stray.stops, *ran)
	}
}

// TestLockedAuthNoOpenRelaunch: nor does a switch of the core use it.
func TestLockedAuthNoOpenRelaunch(t *testing.T) {
	_, s, ran := lockedWithOpenRuntime(t)
	s.opMu.Lock()
	err := s.relaunchLocked()
	s.opMu.Unlock()
	if err != nil || len(*ran) != 1 || !strings.Contains((*ran)[0], "\nauthentication:\n") {
		t.Fatalf("%v, started with %q", err, *ran)
	}
}

// TestLockedNodeRejects: a rule or a chain to a node whose password cannot
// be read does not keep the core from starting, and its traffic is refused
// rather than sent another way.
func TestLockedNodeRejects(t *testing.T) {
	l := newLockedData(t, nil)
	s, store := l.openWithSecrets(l.ks)
	if _, err := store.SetCustomRules([]model.CustomRule{{Type: "DOMAIN", Payload: "a.com", Target: "N1"}}); err != nil {
		t.Fatal(err)
	}
	if y := composed(t, s); !strings.Contains(y, "n.example.com") {
		t.Fatalf("with the key:\n%s", y)
	}
	s.Shutdown()
	s, _ = l.openWithSecrets(&deniedSecrets{})
	y := composed(t, s)
	if !strings.Contains(y, "DOMAIN,a.com,N1") || !strings.Contains(y, "type: reject") || strings.Contains(y, "n.example.com") {
		t.Fatalf("configuration:\n%s", y)
	}
}

// TestLockedNodeEnteredAgain: with the credentials its protocol uses now, a
// node works again, also when it has another protocol or fewer options.
func TestLockedNodeEnteredAgain(t *testing.T) {
	for name, tc := range map[string]struct{ before, after func(*model.ManualNode) }{
		"password": {func(*model.ManualNode) {}, func(n *model.ManualNode) { n.Password = "p" }},
		"other protocol": {func(*model.ManualNode) {}, func(n *model.ManualNode) {
			n.Type, n.UUID = model.ProxyTypeVLESS, "b831381d-6324-4d53-ad4f-8cda48b30811"
		}},
		"without obfs": {func(n *model.ManualNode) {
			n.Type, n.Obfs, n.ObfsPassword = model.ProxyTypeHysteria2, "salamander", "secret"
		}, func(n *model.ManualNode) { n.Password, n.Obfs = "p", "" }},
	} {
		t.Run(name, func(t *testing.T) {
			l := newLockedData(t, nil)
			s, store := l.openWithSecrets(l.ks)
			n := store.ManualNodes()[0]
			tc.before(&n)
			if _, err := s.SaveManualNode(n); err != nil {
				t.Fatal(err)
			}
			s.Shutdown()
			s, store = l.openWithSecrets(newFakeSecrets())
			if !store.Locked().Nodes {
				t.Fatal("not locked")
			}
			n = store.ManualNodes()[0]
			tc.after(&n)
			if _, err := s.SaveManualNode(n); err != nil {
				t.Fatal(err)
			}
			if y := composed(t, s); !strings.Contains(y, "n.example.com") || store.Locked().Nodes {
				t.Errorf("still locked:\n%s", y)
			}
		})
	}
}

// TestSealedValuesInKeychainIgnored: earlier versions stored values they
// could not open in the keychain, from where they do not come back, over
// the good ones or at all.
func TestSealedValuesInKeychainIgnored(t *testing.T) {
	folder := t.TempDir()
	l := newLockedData(t, nil)
	s, store := l.openWithSecrets(l.ks)
	if err := s.SetConfigSync(model.SyncFolder, folder, ""); err != nil {
		t.Fatal(err)
	}
	sealed := l.sealed(t)
	link, pass := sealed["profiles.json"][0], sealed["manual-nodes.json"][0]
	l.ks.mu.Lock()
	l.ks.m[syncfile.SubscriptionKey(l.subID)] = link
	l.ks.m[syncfile.ManualNodeSecretKey(l.nodeID, "password")] = pass
	l.ks.mu.Unlock()
	if _, err := s.ApplyConfigFile(filepath.Join(folder, "lanflow.yaml"), false); err != nil {
		t.Fatal(err)
	}
	if sub, _ := store.Get(l.subID); sub.URL != lockedURL {
		t.Errorf("link = %q", sub.URL)
	}
	if n := store.ManualNodes(); n[0].Password != lockedPass {
		t.Errorf("password = %q", n[0].Password)
	}
	// written out by such a version, in the open or with the passphrase
	if got := s.resolveLink(link, ""); got != "" {
		t.Errorf("resolveLink = %q", got)
	}
	if got, missing := s.resolveManualSecret(pass, ""); got != "" || !missing {
		t.Errorf("resolveManualSecret = %q, %v", got, missing)
	}
	key := make([]byte, 32)
	v, err := syncfile.Seal(key, syncfile.SubscriptionPath(l.subID), link)
	if err != nil {
		t.Fatal(err)
	}
	doc, _ := unsealDocWithKey(syncfile.Doc{Subscriptions: []syncfile.Subscription{{ID: l.subID, URL: v}}}, key)
	if doc.Subscriptions[0].URL != "" {
		t.Errorf("unsealed = %q", doc.Subscriptions[0].URL)
	}
}
