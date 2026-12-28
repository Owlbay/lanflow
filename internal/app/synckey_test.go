package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"lanflow/internal/model"
	"lanflow/internal/platform/keychain"
	"lanflow/internal/syncfile"
)

// flakySecrets fails the next reads and writes of a key.
type flakySecrets struct {
	*fakeSecrets
	mu        sync.Mutex
	gets      map[string]int
	sets      map[string]int
	gotErrors int
}

var errNoSecret = errors.New("no answer")

func (f *flakySecrets) fails(m map[string]int, key string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if m[key] == 0 {
		return false
	}
	m[key]--
	f.gotErrors++
	return true
}

func (f *flakySecrets) Get(key string) ([]byte, error) {
	if f.fails(f.gets, key) {
		return nil, errNoSecret
	}
	return f.fakeSecrets.Get(key)
}

func (f *flakySecrets) Set(key string, value []byte) error {
	if f.fails(f.sets, key) {
		return errNoSecret
	}
	return f.fakeSecrets.Set(key, value)
}

// secretsBehindGate is a SecretStore as main has it: a Gate, and a system
// that does not answer the first read in time.
type secretsBehindGate struct{ st *keychain.Store }

type slowOnce struct {
	*fakeSecrets
	once sync.Once
	wait time.Duration
}

func (b *slowOnce) Get(key string) ([]byte, error) {
	b.once.Do(func() { time.Sleep(b.wait) })
	v, err := b.fakeSecrets.Get(key)
	if errors.Is(err, ErrSecretNotFound) {
		err = mygo.ErrSecretNotFound
	}
	return v, err
}

type quietSystem struct{}

func (quietSystem) Quiet(string, bool) (func(), error) { return func() {}, nil }
func (quietSystem) Loud(string) error                  { return nil }

func (g secretsBehindGate) Get(key string) ([]byte, error) {
	v, err := g.st.Get(key)
	if errors.Is(err, mygo.ErrSecretNotFound) {
		err = ErrSecretNotFound
	}
	return v, err
}
func (g secretsBehindGate) Set(key string, value []byte) error { return g.st.Set(key, value) }
func (g secretsBehindGate) Delete(key string) error            { return g.st.Delete(key) }

// syncedValues are what goes through the sync file sealed.
type syncedValues struct{ link, node, webdav string }

var newValues = syncedValues{"https://a.example/sub?token=NEW999", "node-new", "dav-new"}

func valuesOf(h *harness) syncedValues {
	v := syncedValues{link: subURL(h, "cafe0001")}
	for _, n := range h.store.ManualNodes() {
		v.node = n.Password
	}
	v.webdav, _ = h.s.loadPassword()
	return v
}

func setValues(t *testing.T, h *harness, v syncedValues) {
	t.Helper()
	sub, _ := h.store.Get("cafe0001")
	sub.URL = v.link
	if err := h.s.EditSubscription(sub); err != nil {
		t.Fatal(err)
	}
	nodes := h.store.ManualNodes()
	nodes[0].Password = v.node
	if _, err := h.store.SetManualNodes(nodes); err != nil {
		t.Fatal(err)
	}
	if err := h.s.SetWebDAVPassword(v.webdav); err != nil {
		t.Fatal(err)
	}
	h.s.refreshStore(TopicSubs)
}

// forgetSeal has h know of the sync file what it knows after a start.
func forgetSeal(h *harness) {
	h.s.resetSeal()
	ss := &h.s.cs.seal
	ss.mu.Lock()
	ss.keyRead, ss.stored, ss.webdavDue = false, nil, ""
	ss.mu.Unlock()
}

// changedByOther is device B, just started, and A, which has written
// newValues into their folder meanwhile. B's keychain is ks.
func changedByOther(t *testing.T) (a, b *harness, ks *flakySecrets, old syncedValues, dir string) {
	t.Helper()
	a, _, dir = sealedDevice(t)
	if _, err := a.store.SetManualNodes([]model.ManualNode{{Name: "N1", Type: model.ProxyTypeTrojan, Server: "n.example.com", Port: 443, Password: "node-old"}}); err != nil {
		t.Fatal(err)
	}
	a.s.refreshStore(TopicSubs)
	markDirty(a)
	step(a)
	b, bks := secondDevice(t, dir)
	if err := b.s.UnlockSync(sealPass); err != nil {
		t.Fatal(err)
	}
	step(b)
	step(a)
	old = syncedValues{sealLink, "node-old", sealDAV}
	if got := valuesOf(b); got != old {
		t.Fatalf("B has %+v", got)
	}
	setValues(t, a, newValues)
	markDirty(a)
	step(a)
	ks = &flakySecrets{fakeSecrets: bks, gets: map[string]int{}, sets: map[string]int{}}
	b.s.cs.secrets = ks
	forgetSeal(b)
	return a, b, ks, old, dir
}

// TestSyncKeyReadFails: while sync-key cannot be read, whichever of the reads
// it is, a change of another device is neither loaded nor written over, and
// not noted as seen; the status says why, and later it loads.
func TestSyncKeyReadFails(t *testing.T) {
	t.Parallel()
	for name, prepare := range map[string]func(*harness, *flakySecrets){
		"the first read": func(_ *harness, ks *flakySecrets) { ks.gets[syncKeySecret] = 1 },
		"two reads":      func(_ *harness, ks *flakySecrets) { ks.gets[syncKeySecret] = 2 },
		"every read":     func(_ *harness, ks *flakySecrets) { ks.gets[syncKeySecret] = 1 << 30 },
		"a system that is slow once": func(b *harness, ks *flakySecrets) {
			slow := &slowOnce{fakeSecrets: ks.fakeSecrets, wait: 700 * time.Millisecond}
			b.s.cs.secrets = secretsBehindGate{keychain.NewGateFor(quietSystem{}, 500*time.Millisecond).Store(slow)}
		},
	} {
		t.Run(name, func(t *testing.T) {
			a, b, ks, old, dir := changedByOther(t)
			prepare(b, ks)
			file, path := syncBytes(t, dir), filepath.Join(dir, syncfile.FileName)
			seq := b.s.acceptedSeq(dir)
			for range 3 {
				markDirty(b)
				step(b)
			}
			if got := valuesOf(b); got != old {
				t.Errorf("loaded without the key: %+v", got)
			}
			if syncBytes(t, dir) != file {
				t.Error("the sync file was written")
			}
			if b.s.knownHash(path) == syncfile.Hash([]byte(file)) || b.s.acceptedSeq(dir) != seq || b.s.sealPrimed() {
				t.Error("the change counts as seen")
			}
			if st := b.s.ConfigSyncStatus(); st.State != model.SyncStateError || !strings.Contains(st.Error, "读取钥匙串失败") || st.Pending != nil {
				t.Errorf("status = %+v", st)
			}

			ks.mu.Lock()
			clear(ks.gets)
			ks.mu.Unlock()
			b.s.cs.mu.Lock()
			if b.s.cs.held.retryAt.IsZero() {
				t.Error("it is not tried again")
			}
			b.s.cs.held.retryAt = b.s.d.now()
			b.s.cs.mu.Unlock()
			for range 2 {
				step(b)
				step(a)
			}
			if got := valuesOf(b); got != newValues {
				t.Errorf("B has %+v afterwards", got)
			}
			if got := valuesOf(a); got != newValues {
				t.Errorf("A lost its change: %+v", got)
			}
			if st := b.s.ConfigSyncStatus(); st.State != model.SyncStateOK || st.Error != "" {
				t.Errorf("status afterwards = %+v", st)
			}
		})
	}
}

// TestSyncKeyReadFailsOwnFile: nor is this machine's own file written before
// it is known how it is sealed.
func TestSyncKeyReadFailsOwnFile(t *testing.T) {
	t.Parallel()
	h, ks, dir := sealedDevice(t)
	flaky := &flakySecrets{fakeSecrets: ks, gets: map[string]int{syncKeySecret: 1 << 30}, sets: map[string]int{}}
	h.s.cs.secrets = flaky
	forgetSeal(h)
	sub, _ := h.store.Get("cafe0001")
	sub.URL = newValues.link
	if err := h.s.EditSubscription(sub); err != nil {
		t.Fatal(err)
	}
	h.s.refreshStore(TopicSubs)
	file := syncBytes(t, dir)
	for range 3 {
		markDirty(h)
		step(h)
	}
	if err := h.s.ResolveConfigConflict("none 2.yaml", false); err == nil {
		t.Error("a copy that is not there")
	}
	h.s.writeSyncFile(dir)
	if syncBytes(t, dir) != file {
		t.Fatal("the sync file was written")
	}
	if st := h.s.ConfigSyncStatus(); st.State != model.SyncStateError || !strings.Contains(st.Error, "读取钥匙串失败") {
		t.Errorf("status = %+v", st)
	}
	if flaky.gotErrors > 4 { // not with every look at the folder
		t.Errorf("%d reads", flaky.gotErrors)
	}
	flaky.mu.Lock()
	clear(flaky.gets)
	flaky.mu.Unlock()
	h.s.retrySecrets()
	step(h)
	doc := readSync(t, dir)
	key, err := h.s.keyFor(doc)
	if err != nil {
		t.Fatal(err)
	}
	plain, _ := unsealDocWithKey(doc, key.key)
	if got := plain.Subscriptions[len(plain.Subscriptions)-1].URL; got != newValues.link {
		t.Errorf("written afterwards: %q", got)
	}
	if st := h.s.ConfigSyncStatus(); st.State != model.SyncStateOK || st.Error != "" {
		t.Errorf("status afterwards = %+v", st)
	}
}

// TestSyncKeyReadFailsAtRequest: the same for everything the user starts. It
// says what failed, changes nothing, and works when done again.
func TestSyncKeyReadFailsAtRequest(t *testing.T) {
	t.Parallel()
	const conflictCopy = "lanflow 2.yaml"
	for name, c := range map[string]struct {
		prepare func(t *testing.T, b *harness, dir string)
		do      func(b *harness, dir string) error
		keeps   bool // does not load newValues
		writes  bool // writes the file, the second time
		again   error
	}{
		"pull": {do: func(b *harness, _ string) error { return second(b.s.SyncConfigNow(model.SyncDirPull)) }},
		"push": {do: func(b *harness, _ string) error { return second(b.s.SyncConfigNow(model.SyncDirPush)) }, keeps: true, writes: true},
		"both": {do: func(b *harness, _ string) error { return second(b.s.SyncConfigNow(model.SyncDirBoth)) }}, // B changed nothing: nothing to ask
		"apply": {do: func(b *harness, _ string) error {
			return second(b.s.ApplyConfigFile("", false))
		}},
		"apply, dry run": {do: func(b *harness, _ string) error {
			return second(b.s.ApplyConfigFile("", true))
		}, keeps: true},
		"use the file": {do: func(b *harness, dir string) error {
			return b.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseFile)
		}},
		"use the local one": {do: func(b *harness, dir string) error {
			return b.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseLocal)
		}, keeps: true, writes: true},
		"import": {do: func(b *harness, dir string) error {
			return second(b.s.ImportConfigFile(filepath.Join(dir, syncfile.FileName), ""))
		}},
		"import settings": {do: func(b *harness, dir string) error {
			data, err := os.ReadFile(filepath.Join(dir, syncfile.FileName))
			if err != nil {
				return err
			}
			_, _, err = b.s.parseImport(data)
			return err
		}, keeps: true},
		"change the passphrase": {do: func(b *harness, _ string) error { return b.s.SetSyncPassphrase(sealPass2) }, keeps: true, again: ErrSyncHeld}, // that version is not loaded
		"data bundle":           {do: func(b *harness, dir string) error { return second(b.s.dataKeyFor(dir)) }, keeps: true},
		"confirm": {
			prepare: func(t *testing.T, b *harness, dir string) {
				unsigned := regexp.MustCompile(`(?m)^ *mac:.*\n`).ReplaceAllString(syncBytes(t, dir), "")
				if err := os.WriteFile(filepath.Join(dir, syncfile.FileName), []byte(unsigned), 0o600); err != nil {
					t.Fatal(err)
				}
				step(b)
				if b.s.ConfigSyncStatus().Pending == nil {
					t.Fatalf("not pending: %+v", b.s.ConfigSyncStatus())
				}
				forgetSeal(b)
			},
			do: func(b *harness, _ string) error {
				p := b.s.ConfigSyncStatus().Pending
				if p == nil {
					return errors.New("nothing is pending")
				}
				return second(b.s.ConfirmSyncFile(p.Hash))
			},
		},
		"keep the conflict copy": {
			prepare: func(t *testing.T, _ *harness, dir string) {
				if err := os.WriteFile(filepath.Join(dir, conflictCopy), []byte(syncBytes(t, dir)), 0o600); err != nil {
					t.Fatal(err)
				}
			},
			do: func(b *harness, _ string) error { return b.s.ResolveConfigConflict(conflictCopy, true) },
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, b, ks, old, dir := changedByOther(t)
			if c.prepare != nil {
				c.prepare(t, b, dir)
			}
			file, path := syncBytes(t, dir), filepath.Join(dir, syncfile.FileName)
			known, seq := b.s.knownHash(path), b.s.acceptedSeq(dir)
			ks.gets[syncKeySecret] = 1
			if err := c.do(b, dir); err == nil || !strings.Contains(err.Error(), "读取钥匙串失败") {
				t.Errorf("error = %v", err)
			}
			if got := valuesOf(b); got != old {
				t.Errorf("loaded: %+v", got)
			}
			if syncBytes(t, dir) != file {
				t.Error("the sync file was written")
			}
			if b.s.knownHash(path) != known || b.s.acceptedSeq(dir) != seq {
				t.Error("the file counts as seen")
			}
			if _, err := os.Stat(filepath.Join(dir, conflictCopy)); name == "keep the conflict copy" && err != nil {
				t.Error("the copy is gone")
			}
			if err := c.do(b, dir); !errors.Is(err, c.again) {
				t.Fatalf("again: %v", err)
			}
			want := newValues
			if c.keeps {
				want = old
			}
			if got := valuesOf(b); got != want {
				t.Errorf("again: %+v, want %+v", got, want)
			}
			if !c.writes && name != "keep the conflict copy" && syncBytes(t, dir) != file {
				t.Error("again: the sync file was written")
			}
		})
	}
}

// TestTurningSyncOnAsksAboutSealedValues: a file that differs in the sealed
// values alone is not taken for this machine's configuration.
func TestTurningSyncOnAsksAboutSealedValues(t *testing.T) {
	t.Parallel()
	a, b, _, old, dir := changedByOther(t)
	file := syncBytes(t, dir)
	if err := b.s.SetConfigSync(model.SyncFolder, dir, ""); !errors.Is(err, ErrConfigSyncChoice) {
		t.Errorf("SetConfigSync = %v", err)
	}
	if valuesOf(b) != old || syncBytes(t, dir) != file {
		t.Error("something changed without a choice")
	}
	if err := b.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseFile); err != nil || valuesOf(b) != newValues {
		t.Errorf("use the file: %+v, %v", valuesOf(b), err)
	}
	if err := b.s.SetConfigSync(model.SyncFolder, dir, ""); err != nil { // nothing differs now
		t.Error(err)
	}
	// each of them alone
	step(b)
	step(a)
	v := newValues
	for _, change := range []func(){
		func() { v.link += "1" }, func() { v.node += "1" }, func() { v.webdav += "1" },
	} {
		change()
		setValues(t, a, v)
		markDirty(a)
		step(a)
		if err := b.s.SetConfigSync(model.SyncFolder, dir, ""); !errors.Is(err, ErrConfigSyncChoice) {
			t.Errorf("%+v: SetConfigSync = %v", v, err)
		}
		if err := b.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseFile); err != nil || valuesOf(b) != v {
			t.Errorf("use the file: %+v, %v", valuesOf(b), err)
		}
		step(a)
	}
}

// TestImportWithPassphraseKeepsUnreadKey: the passphrase opens the file also
// when sync-key cannot be read, but its key does not take that one's place.
func TestImportWithPassphraseKeepsUnreadKey(t *testing.T) {
	t.Parallel()
	_, b, ks, _, dir := changedByOther(t)
	ks.gets[syncKeySecret] = 1
	sets := ks.fakeSecrets.get(syncKeySecret)
	if _, err := b.s.ImportConfigFile(filepath.Join(dir, syncfile.FileName), sealPass); err != nil {
		t.Fatal(err)
	}
	if got := valuesOf(b); got != newValues {
		t.Errorf("imported %+v", got)
	}
	if ks.fakeSecrets.get(syncKeySecret) != sets || b.s.cs.seal.keyRead {
		t.Error("sync-key was written")
	}
}

// TestWebDAVPasswordFromFileNotStored: when the password of the file cannot be
// stored here, this machine's older one does not go into the file for it.
func TestWebDAVPasswordFromFileNotStored(t *testing.T) {
	t.Parallel()
	a, b, ks, old, dir := changedByOther(t)
	ks.sets[webdavSecretKey] = 1 << 30
	for range 2 {
		markDirty(b)
		step(b)
	}
	want := newValues
	want.webdav = old.webdav
	if got := valuesOf(b); got != want {
		t.Fatalf("B has %+v", got)
	}
	doc := readSync(t, dir)
	key, err := a.s.keyFor(doc)
	if err != nil {
		t.Fatal(err)
	}
	if _, pw := unsealDocWithKey(doc, key.key); pw != newValues.webdav {
		t.Errorf("the file has %q", pw)
	}
	ks.mu.Lock()
	clear(ks.sets)
	ks.mu.Unlock()
	markDirty(b)
	step(b)
	step(a)
	if got := valuesOf(b); got != newValues {
		t.Errorf("B has %+v afterwards", got)
	}
	if got := valuesOf(a); got != newValues {
		t.Errorf("A has %+v", got)
	}
	// One the user enters here is newer than the file's, also while that one
	// waits to be stored.
	v := newValues
	v.webdav = "dav-other"
	setValues(t, a, v)
	markDirty(a)
	step(a)
	ks.sets[webdavSecretKey] = 1 << 30
	step(b)
	ks.mu.Lock()
	clear(ks.sets)
	ks.mu.Unlock()
	if err := b.s.SetWebDAVPassword("dav-newer"); err != nil {
		t.Fatal(err)
	}
	markDirty(b)
	step(b)
	step(a)
	if pw, _ := a.s.loadPassword(); pw != "dav-newer" {
		t.Errorf("A has %q", pw)
	}
}

// reopenAs is h after a restart: what it has on the disk and in the keychain.
func reopenAs(t *testing.T, h *harness) {
	t.Helper()
	old := h.s
	old.Shutdown()
	s, err := newServiceWith(old.opt, old.d)
	if err != nil {
		t.Fatal(err)
	}
	s.cs.secrets, s.cs.home, s.cs.download, s.cs.debounce = old.cs.secrets, old.cs.home, old.cs.download, old.cs.debounce
	s.cs.paused.Store(true)
	h.s = s
	t.Cleanup(s.Shutdown)
	markDirty(h) // configSyncLoop does at the start
}

// filePassword is the WebDAV password in the sync file, by h's key.
func filePassword(t *testing.T, h *harness, dir string) string {
	t.Helper()
	doc := readSync(t, dir)
	key, err := h.s.keyFor(doc)
	if err != nil {
		t.Fatal(err)
	}
	_, pw := unsealDocWithKey(doc, key.key)
	return pw
}

// TestWebDAVPasswordStaysDue: that the password of the file is still to be
// stored here outlives what happens meanwhile. This machine's older one does
// not go into the file, and the file's is stored as soon as that works.
func TestWebDAVPasswordStaysDue(t *testing.T) {
	t.Parallel()
	for name, meanwhile := range map[string]func(t *testing.T, b *harness, dir string){
		"restart": func(t *testing.T, b *harness, _ string) { reopenAs(t, b) },
		"import of a file without one": func(t *testing.T, b *harness, dir string) {
			other := readSync(t, dir)
			other.Encryption, other.WebDAVPassword = nil, ""
			for i := range other.Subscriptions {
				other.Subscriptions[i].URL = newValues.link
			}
			for i := range other.ManualNodes {
				other.ManualNodes[i].Password = newValues.node
			}
			path := filepath.Join(t.TempDir(), "other.yaml")
			if err := os.WriteFile(path, syncfile.Encode(other), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := b.s.ImportConfigFile(path, ""); err != nil {
				t.Fatal(err)
			}
		},
		"another passphrase": func(t *testing.T, b *harness, _ string) {
			reopenAs(t, b)
			if err := b.s.SetSyncPassphrase(sealPass + "2"); err != nil {
				t.Fatal(err)
			}
		},
		"turned off": func(t *testing.T, b *harness, _ string) {
			reopenAs(t, b)
			if err := b.s.SetSyncPassphrase(""); !errors.Is(err, ErrSyncHeld) {
				t.Fatalf("the file would not have it any more: %v", err)
			}
		},
		"no password here": func(t *testing.T, b *harness, _ string) {
			b.s.cs.secrets.(*flakySecrets).fakeSecrets.Delete(webdavSecretKey)
			reopenAs(t, b)
		},
	} {
		t.Run(name, func(t *testing.T) {
			a, b, ks, old, dir := changedByOther(t)
			ks.sets[webdavSecretKey] = 1 << 30
			step(b)
			state, err := os.ReadFile(b.s.syncStatePath())
			if err != nil || !strings.Contains(string(state), `"webdavDue":`) || strings.Contains(string(state), newValues.webdav) {
				t.Fatalf("state = %s, %v", state, err)
			}
			meanwhile(t, b, dir)
			for range 2 {
				markDirty(b)
				step(b)
				if pw := filePassword(t, b, dir); pw != newValues.webdav {
					t.Fatalf("the file has %q (B has %q)", pw, old.webdav)
				}
			}
			ks.mu.Lock()
			clear(ks.sets)
			ks.mu.Unlock()
			b.s.retrySecrets() // what a grant does
			step(b)
			if pw, err := b.s.loadPassword(); pw != newValues.webdav {
				t.Errorf("B has %q, %v", pw, err)
			}
			if pw := filePassword(t, b, dir); pw != newValues.webdav {
				t.Errorf("the file has %q", pw)
			}
			if state, _ := os.ReadFile(b.s.syncStatePath()); strings.Contains(string(state), "webdavDue") {
				t.Errorf("still due: %s", state)
			}
			if name != "another passphrase" { // which A does not have
				step(a)
			}
			if pw, _ := a.s.loadPassword(); pw != newValues.webdav {
				t.Errorf("A has %q", pw)
			}
		})
	}
}

// duringSet calls set before each write of the WebDAV password.
type duringSet struct {
	SecretStore
	set func()
}

func (d duringSet) Set(key string, value []byte) error {
	if key == webdavSecretKey {
		d.set()
	}
	return d.SecretStore.Set(key, value)
}

// TestWebDAVPasswordBeforeHash: Lanflow may end while the password of the
// file is being stored. Then the next start loads the file again.
func TestWebDAVPasswordBeforeHash(t *testing.T) {
	t.Parallel()
	for name, load := range map[string]func(b *harness, path string) error{
		"by itself": func(b *harness, _ string) error { step(b); return nil },
		"pull":      func(b *harness, _ string) error { return second(b.s.SyncConfigNow(model.SyncDirPull)) },
		"apply":     func(b *harness, path string) error { return second(b.s.ApplyConfigFile(path, false)) },
	} {
		t.Run(name, func(t *testing.T) {
			_, b, ks, _, dir := changedByOther(t)
			path, n := filepath.Join(dir, syncfile.FileName), 0
			hash := syncfile.Hash([]byte(syncBytes(t, dir)))
			b.s.cs.secrets = duringSet{ks, func() {
				n++
				if b.s.knownHash(path) == hash {
					t.Error("noted as loaded before the password is stored")
				}
			}}
			if err := load(b, path); err != nil {
				t.Fatal(err)
			}
			if n != 1 || valuesOf(b) != newValues {
				t.Errorf("stored %d times, B has %+v", n, valuesOf(b))
			}
		})
	}
}

// TestWebDAVPasswordNoLongerDue: the user has decided on this machine's.
func TestWebDAVPasswordNoLongerDue(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		decide func(b *harness, dir string) error
		want   string
	}{
		"entered here": {func(b *harness, _ string) error { return b.s.SetWebDAVPassword("dav-entered") }, "dav-entered"},
		"this machine's configuration wins": {func(b *harness, dir string) error {
			return b.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseLocal)
		}, sealDAV},
	} {
		t.Run(name, func(t *testing.T) {
			_, b, ks, _, dir := changedByOther(t)
			ks.sets[webdavSecretKey] = 1 << 30
			step(b)
			reopenAs(t, b)
			ks.mu.Lock()
			clear(ks.sets)
			ks.mu.Unlock()
			if err := c.decide(b, dir); err != nil {
				t.Fatal(err)
			}
			reopenAs(t, b)
			if pw, _ := b.s.loadPassword(); pw != c.want { // step does not wait for it to be read
				t.Errorf("B has %q", pw)
			}
			for range 2 {
				step(b)
				markDirty(b)
			}
			if pw := filePassword(t, b, dir); pw != c.want {
				t.Errorf("the file has %q", pw)
			}
		})
	}
}

// TestWebDAVPasswordChangedWhileOff: the password that is due is the one the
// file has when sync is turned on again, not the one it had before.
func TestWebDAVPasswordChangedWhileOff(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		none    bool // B has no password of its own
		restart bool
		stores  bool // B's keychain works again when sync is turned on
		choice  string
		last    string // what A changes it to meanwhile
	}{
		"none here":                    {none: true, last: "dav-2"},
		"none here, stored":            {none: true, stores: true, last: "dav-2"},
		"none here, restart":           {none: true, restart: true, last: "dav-2"},
		"back to the one here":         {last: sealDAV},
		"back to the one here, stored": {stores: true, last: sealDAV},
		"use the file":                 {none: true, choice: model.SyncUseFile, last: "dav-2"},
		"use the file, stored":         {none: true, stores: true, choice: model.SyncUseFile, last: "dav-2"},
	} {
		t.Run(name, func(t *testing.T) {
			a, b, ks, _, dir := changedByOther(t)
			if c.none {
				if err := ks.fakeSecrets.Delete(webdavSecretKey); err != nil {
					t.Fatal(err)
				}
				reopenAs(t, b)
			}
			ks.sets[webdavSecretKey] = 1 << 30
			step(b)
			if due, pw := b.s.webdavDue(); !due || pw != newValues.webdav {
				t.Fatalf("due %v %q", due, pw)
			}
			if err := b.s.SetConfigSync(model.SyncOff, "", ""); err != nil {
				t.Fatal(err)
			}
			v := newValues
			v.webdav = c.last
			setValues(t, a, v)
			markDirty(a)
			step(a)
			if c.restart {
				reopenAs(t, b)
			}
			allow := func() {
				ks.mu.Lock()
				clear(ks.sets)
				ks.mu.Unlock()
				b.s.retrySecrets()
			}
			if c.stores {
				allow()
			}
			if err := b.s.SetConfigSync(model.SyncFolder, dir, c.choice); err != nil {
				t.Fatal(err)
			}
			if pw := filePassword(t, a, dir); pw != c.last {
				t.Errorf("the file has %q", pw)
			}
			allow()
			for range 2 {
				markDirty(b)
				step(b)
			}
			step(a)
			for name, h := range map[string]*harness{"A": a, "B": b} {
				if pw, err := h.s.loadPassword(); pw != c.last {
					t.Errorf("%s has %q, %v", name, pw, err)
				}
			}
			if due, _ := b.s.webdavDue(); due || filePassword(t, a, dir) != c.last {
				t.Errorf("due %v, the file has %q", due, filePassword(t, a, dir))
			}
		})
	}
}

// TestWebDAVPasswordOtherFolder: what is due is the password of one sync file.
// In another folder it is neither written nor does it hold this machine's back.
func TestWebDAVPasswordOtherFolder(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		file bool // the other folder has a file, with this machine's password
		none bool // and none in it
	}{"with the one here": {file: true}, "without one": {file: true, none: true}, "no file": {}} {
		t.Run(name, func(t *testing.T) {
			a, b, ks, old, dir := changedByOther(t)
			ks.sets[webdavSecretKey] = 1 << 30
			step(b)
			v := newValues
			v.webdav = old.webdav
			setValues(t, a, v)
			markDirty(a)
			step(a)
			other := t.TempDir()
			if c.file {
				doc := readSync(t, dir)
				if c.none {
					doc.WebDAVPassword = ""
				}
				if err := os.WriteFile(filepath.Join(other, syncfile.FileName), syncfile.Encode(doc), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := b.s.SetConfigSync(model.SyncFolder, other, ""); err != nil {
				t.Fatal(err)
			}
			if !c.file {
				if err := b.s.SetSyncPassphrase(sealPass); err != nil {
					t.Fatal(err)
				}
			}
			for range 2 {
				markDirty(b)
				step(b)
			}
			if pw := filePassword(t, b, other); pw != old.webdav {
				t.Errorf("the other file has %q", pw)
			}
			if pw, _ := b.s.loadPassword(); pw != old.webdav {
				t.Errorf("B has %q", pw)
			}
		})
	}
}

// TestDuePasswordFollowsTheFile: whichever way a content of the sync file
// comes in. One that does not open, or is not there, says nothing about it.
func TestDuePasswordFollowsTheFile(t *testing.T) {
	t.Parallel()
	a, b, ks, _, dir := changedByOther(t)
	ks.sets[webdavSecretKey] = 1 << 30
	step(b)
	v := newValues
	v.webdav = "dav-2"
	setValues(t, a, v)
	markDirty(a)
	step(a)
	doc := readSync(t, dir)
	key, err := b.s.keyFor(doc)
	if err != nil {
		t.Fatal(err)
	}
	want := func(when, pw string) {
		t.Helper()
		if due, got := b.s.webdavDue(); !due || got != pw {
			t.Errorf("%s: due %v %q, want %q", when, due, got, pw)
		}
	}
	b.s.primeSeal("", doc, docKey{stale: true}, true)
	want("not opened", newValues.webdav)
	none := doc
	none.WebDAVPassword = syncfile.WebDAVPasswordRef
	b.s.primeSeal("", none, key, true)
	want("none in the file", newValues.webdav)
	b.s.primeSeal("", doc, key, true)
	want("opened", "dav-2")
	// one entered here is no longer due, whatever the file has
	ks.mu.Lock()
	clear(ks.sets)
	ks.mu.Unlock()
	if err := b.s.SetWebDAVPassword("dav-entered"); err != nil {
		t.Fatal(err)
	}
	b.s.primeSeal("", doc, key, true)
	if pw := b.s.passwordToSeal(true); pw != "dav-entered" {
		t.Errorf("to be written: %q", pw)
	}
	if pw, _ := b.s.loadPassword(); pw != "dav-entered" {
		t.Errorf("B has %q", pw)
	}
}

// TestImportedPasswordNotStored: the password of a file that is not the sync
// file is not due when it cannot be stored, and what is due stays so.
func TestImportedPasswordNotStored(t *testing.T) {
	t.Parallel()
	for _, restart := range []bool{false, true} {
		_, b, ks, old, dir := changedByOther(t)
		file := filepath.Join(t.TempDir(), "other.yaml")
		if err := os.WriteFile(file, []byte(syncBytes(t, dir)), 0o600); err != nil {
			t.Fatal(err)
		}
		other := t.TempDir()
		if err := b.s.SetConfigSync(model.SyncFolder, other, ""); err != nil {
			t.Fatal(err)
		}
		step(b)
		ks.sets[webdavSecretKey] = 1
		if _, err := b.s.ImportConfigFile(file, sealPass); err != nil {
			t.Fatal(err)
		}
		if ks.sets[webdavSecretKey] != 0 {
			t.Fatal("it was not to be stored")
		}
		if due, _ := b.s.webdavDue(); due {
			t.Error("due, and the sync file does not have it")
		}
		if restart {
			reopenAs(t, b)
			step(b)
		}
		if err := b.s.SetSyncPassphrase("another passphrase 1"); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			markDirty(b)
			step(b)
		}
		if pw := filePassword(t, b, other); pw != old.webdav {
			t.Errorf("restart %v: the file has %q", restart, pw)
		}
	}

	a, b, ks, _, dir := changedByOther(t)
	ks.sets[webdavSecretKey] = 1 << 30
	path := filepath.Join(dir, syncfile.FileName)
	if _, err := b.s.ImportConfigFile(path, ""); err != nil { // the sync file itself
		t.Fatal(err)
	}
	want := func(when string) {
		t.Helper()
		if due, pw := b.s.webdavDue(); !due || pw != newValues.webdav {
			t.Errorf("%s: due %v %q", when, due, pw)
		}
	}
	want("the sync file")
	step(b)
	file := filepath.Join(t.TempDir(), "other.yaml")
	setValues(t, a, syncedValues{newValues.link, newValues.node, "dav-imported"})
	before := syncBytes(t, dir)
	markDirty(a)
	step(a)
	if err := os.WriteFile(file, []byte(syncBytes(t, dir)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := b.s.ImportConfigFile(file, ""); err != nil {
		t.Fatal(err)
	}
	want("another file")
}

// TestConflictCopyPasswordNotStored: a conflict copy that the user keeps
// becomes the sync file, so its password is due as well.
func TestConflictCopyPasswordNotStored(t *testing.T) {
	t.Parallel()
	_, b, ks, _, dir := changedByOther(t)
	const name = "lanflow 2.yaml"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(syncBytes(t, dir)), 0o600); err != nil {
		t.Fatal(err)
	}
	ks.sets[webdavSecretKey] = 1 << 30
	if err := b.s.ResolveConfigConflict(name, true); err != nil {
		t.Fatal(err)
	}
	if due, pw := b.s.webdavDue(); !due || pw != newValues.webdav {
		t.Errorf("due %v %q", due, pw)
	}
	if pw := filePassword(t, b, dir); pw != newValues.webdav {
		t.Errorf("the file has %q", pw)
	}
}

// TestOldSyncState: a sync-state.json of a version before webdavDue.
func TestOldSyncState(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nil)
	folder := t.TempDir()
	path := filepath.Join(folder, syncfile.FileName)
	data, err := json.Marshal(map[string]any{"hashes": map[string]string{path: "h1"}, "seqs": map[string]int{folder: 7}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(h.s.syncStatePath(), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if due, _ := h.s.webdavDue(); due || h.s.knownHash(path) != "h1" || h.s.acceptedSeq(folder) != 7 {
		t.Errorf("due %v, hash %q, seq %d", due, h.s.knownHash(path), h.s.acceptedSeq(folder))
	}
	h.s.setWebDAVDue(folder, "pw")
	reopenAs(t, h)
	if due, pw := h.s.webdavDue(); !due || pw != "" || h.s.knownHash(path) != "h1" || h.s.acceptedSeq(folder) != 7 {
		t.Errorf("read back: due %v %q, hash %q, seq %d", due, pw, h.s.knownHash(path), h.s.acceptedSeq(folder))
	}
}

// TestTurningSyncOnUnreadPassword: whether the WebDAV passwords differ is not
// known while this machine's cannot be read, so nothing changes.
func TestTurningSyncOnUnreadPassword(t *testing.T) {
	t.Parallel()
	a, b, ks, _, dir := changedByOther(t)
	if err := b.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseFile); err != nil {
		t.Fatal(err)
	}
	step(b)
	step(a)
	if err := b.s.SetConfigSync(model.SyncOff, "", ""); err != nil {
		t.Fatal(err)
	}
	v := newValues
	v.webdav = "dav-3" // nothing else
	setValues(t, a, v)
	markDirty(a)
	step(a)
	reopenAs(t, b)
	ks.gets[webdavSecretKey] = 1
	file, set := syncBytes(t, dir), b.s.Settings()
	if err := b.s.SetConfigSync(model.SyncFolder, dir, ""); !errors.Is(err, errNoSecret) {
		t.Errorf("SetConfigSync = %v", err)
	}
	if syncBytes(t, dir) != file || !reflect.DeepEqual(b.s.Settings(), set) {
		t.Error("something changed")
	}
	// The failure just now does not stand in for a new look.
	if err := b.s.SetConfigSync(model.SyncFolder, dir, ""); !errors.Is(err, ErrConfigSyncChoice) {
		t.Errorf("SetConfigSync again = %v", err)
	}
	ks.mu.Lock()
	ks.gets[webdavSecretKey] = 0
	ks.mu.Unlock()
	reopenAs(t, b)
	b.s.cs.secrets = lockedPassword{ks}
	if err := b.s.SetConfigSync(model.SyncFolder, dir, ""); !errors.Is(err, ErrSecretLocked) {
		t.Errorf("not allowed: %v", err)
	}
}

// lockedPassword does not give the WebDAV password without asking.
type lockedPassword struct{ SecretStore }

func (l lockedPassword) Get(key string) ([]byte, error) {
	if key == webdavSecretKey {
		return nil, ErrSecretLocked
	}
	return l.SecretStore.Get(key)
}

const otherDAV = "dav-other"

// onlyPasswordChanged is A, which has changed the WebDAV password and nothing
// else, and B, just started, which has not looked at the folder yet. B has
// newValues.webdav, or none.
func onlyPasswordChanged(t *testing.T, none bool) (a, b *harness, ks *flakySecrets, dir string) {
	t.Helper()
	a, b, ks, _, dir = changedByOther(t)
	step(b)
	step(a)
	if got := valuesOf(b); got != newValues {
		t.Fatalf("B has %+v", got)
	}
	if err := a.s.SetWebDAVPassword(otherDAV); err != nil {
		t.Fatal(err)
	}
	markDirty(a)
	step(a)
	if none {
		if err := ks.fakeSecrets.Delete(webdavSecretKey); err != nil {
			t.Fatal(err)
		}
	}
	reopenAs(t, b)
	return a, b, ks, dir
}

func (f *flakySecrets) refuse(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gets[webdavSecretKey], f.sets[webdavSecretKey] = n, n
}

// everywhere checks that both devices and the file have the password pw.
func everywhere(t *testing.T, a, b *harness, dir, pw string) {
	t.Helper()
	for range 3 {
		markDirty(b)
		step(b)
	}
	step(a)
	if f := filePassword(t, a, dir); f != pw {
		t.Errorf("the file has %q, want %q", f, pw)
	}
	for name, h := range map[string]*harness{"A": a, "B": b} {
		if got, err := h.s.loadPassword(); got != pw {
			t.Errorf("%s has %q, %v, want %q", name, got, err, pw)
		}
	}
	if due, _ := b.s.webdavDue(); due {
		t.Error("still due")
	}
}

// TestUnreadPasswordIsNotTheSame: a file that differs from this machine's
// configuration in the WebDAV password alone looks the same while this
// machine's is not read. It must not go over the file's afterwards.
func TestUnreadPasswordIsNotTheSame(t *testing.T) {
	t.Parallel()
	both := func(b *harness, _ string) error { return second(b.s.SyncConfigNow(model.SyncDirBoth)) }
	conflict := func(b *harness, dir string) error {
		const name = "lanflow 2.yaml"
		data, err := os.ReadFile(filepath.Join(dir, syncfile.FileName))
		if err == nil {
			err = os.WriteFile(filepath.Join(dir, name), data, 0o600)
		}
		if err != nil {
			return err
		}
		return b.s.ResolveConfigConflict(name, false)
	}
	for name, do := range map[string]func(*harness, string) error{"both": both, "conflict": conflict} {
		slow := 300 * time.Millisecond // how long "being read" goes on
		for state, prepare := range map[string]func(b *harness, ks *flakySecrets){
			"not read": func(*harness, *flakySecrets) {},
			"refused":  func(_ *harness, ks *flakySecrets) { ks.refuse(1 << 30) },
			"being read": func(b *harness, ks *flakySecrets) {
				b.s.cs.secrets = &slowPassword{SecretStore: ks, takes: slow}
				b.s.WebDAVInfo()
			},
			"just allowed": func(b *harness, ks *flakySecrets) {
				ks.refuse(1)
				_, _ = b.s.loadPassword()
				ks.refuse(0)
				b.s.retrySecrets()
			},
			"none": nil,
		} {
			t.Run(name+", "+state, func(t *testing.T) {
				a, b, ks, dir := onlyPasswordChanged(t, prepare == nil)
				for {
					if prepare != nil {
						prepare(b, ks)
					}
					if err := do(b, dir); err != nil {
						t.Fatal(err)
					}
					if b.s.knownHash(filepath.Join(dir, syncfile.FileName)) == syncfile.Hash([]byte(syncBytes(t, dir))) {
						break
					}
					if state != "being read" || slow > 10*time.Second {
						t.Fatal("not taken for the same: nothing is tested")
					}
					slow *= 6 // on a busy machine it was over before the two were compared
					a, b, ks, dir = onlyPasswordChanged(t, false)
				}
				due, _ := b.s.webdavDue()
				if refused := state == "refused"; due != refused {
					t.Errorf("due: %v", due)
				} else if pw, _ := b.s.loadPassword(); !refused && pw != otherDAV {
					t.Errorf("B has %q", pw)
				}
				if filePassword(t, a, dir) != otherDAV {
					t.Error("the file was written")
				}
				ks.refuse(0)
				b.s.retrySecrets()
				everywhere(t, a, b, dir, otherDAV)
			})
		}
	}
}

// slowPassword takes its time with the first read of the WebDAV password.
type slowPassword struct {
	SecretStore
	takes time.Duration
	once  sync.Once
}

func (s *slowPassword) Get(key string) ([]byte, error) {
	if key == webdavSecretKey {
		s.once.Do(func() { time.Sleep(s.takes) })
	}
	return s.SecretStore.Get(key)
}

// TestThisMachineWinsWithItsPassword: the user has this machine's
// configuration replace a file it has not loaded. While its password cannot be
// read nothing is written, instead of the rest now and the password later.
func TestThisMachineWinsWithItsPassword(t *testing.T) {
	t.Parallel()
	push := func(b *harness, _ string) error { return second(b.s.SyncConfigNow(model.SyncDirPush)) }
	local := func(b *harness, dir string) error {
		return b.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseLocal)
	}
	for name, do := range map[string]func(*harness, string) error{"push": push, "use the local one": local} {
		for state, want := range map[string]string{"not read": newValues.webdav, "refused": newValues.webdav, "none": otherDAV} {
			for _, more := range []bool{false, true} { // something else differs too
				t.Run(name+", "+state+map[bool]string{true: ", more"}[more], func(t *testing.T) {
					a, b, ks, dir := onlyPasswordChanged(t, state == "none")
					if more || name != "push" { // else it is the same, and nobody is asked
						sub, _ := b.store.Get("cafe0001")
						sub.Name = "changed on B"
						if err := b.s.EditSubscription(sub); err != nil {
							t.Fatal(err)
						}
						b.s.refreshStore(TopicSubs)
					}
					if state == "refused" {
						ks.refuse(1 << 30)
						file, known := syncBytes(t, dir), b.s.knownHash(filepath.Join(dir, syncfile.FileName))
						if err := do(b, dir); !errors.Is(err, errNoSecret) {
							t.Errorf("refused: %v", err)
						}
						if syncBytes(t, dir) != file || b.s.knownHash(filepath.Join(dir, syncfile.FileName)) != known {
							t.Error("something changed")
						}
						ks.refuse(0)
					}
					if err := do(b, dir); err != nil {
						t.Fatal(err)
					}
					if pw := filePassword(t, a, dir); pw != want {
						t.Errorf("the file has %q at once, want %q", pw, want)
					}
					everywhere(t, a, b, dir, want)
				})
			}
		}
	}
}

// TestPushWhileDue: this machine waits for the password of the file, so a
// newer one there is the one it waits for.
func TestPushWhileDue(t *testing.T) {
	t.Parallel()
	a, b, ks, _, dir := changedByOther(t)
	ks.sets[webdavSecretKey] = 1 << 30
	step(b)
	if due, _ := b.s.webdavDue(); !due {
		t.Fatal("not due")
	}
	v := newValues
	v.webdav = otherDAV
	setValues(t, a, v)
	markDirty(a)
	step(a)
	if _, err := b.s.SyncConfigNow(model.SyncDirPush); err != nil {
		t.Fatal(err)
	}
	if pw := filePassword(t, a, dir); pw != otherDAV {
		t.Errorf("the file has %q", pw)
	}
	ks.refuse(0)
	everywhere(t, a, b, dir, otherDAV)
}

// firstSet has set answer the first write of the WebDAV password.
type firstSet struct {
	SecretStore
	n   atomic.Int32
	set func() error
}

func (f *firstSet) Set(key string, value []byte) error {
	if key == webdavSecretKey && f.n.Add(1) == 1 {
		if err := f.set(); err != nil {
			return err
		}
	}
	return f.SecretStore.Set(key, value)
}

// underWay returns once what was started on h (done gets its result) has looked at
// the sync file, and waits for the password that is being saved. It holds runMu by
// then, or was over without waiting: on a busy machine it may take long to start at
// all, and would come after the save.
func underWay(t *testing.T, h *harness, done <-chan error) {
	t.Helper()
	for end := time.Now().Add(time.Minute); len(done) == 0 && h.s.cs.runMu.TryLock(); time.Sleep(time.Millisecond) {
		h.s.cs.runMu.Unlock()
		if time.Now().After(end) {
			t.Error("not started")
			return
		}
	}
	time.Sleep(500 * time.Millisecond)
}

// TestEnteredPasswordStays: the user enters a password while the one of the
// file is being stored, or just after the poll has seen that it is due.
func TestEnteredPasswordStays(t *testing.T) {
	t.Parallel()
	const entered = "dav-entered"
	for name, c := range map[string]struct{ due, fails bool }{
		"loaded, stored": {}, "loaded, refused": {fails: true}, "due, stored": {due: true}, "due, refused": {due: true, fails: true},
	} {
		t.Run(name, func(t *testing.T) {
			a, b, ks, _, dir := changedByOther(t)
			if c.due {
				ks.sets[webdavSecretKey] = 1
				step(b)
				if due, _ := b.s.webdavDue(); !due {
					t.Fatal("not due")
				}
			}
			done := make(chan error, 1)
			b.s.cs.secrets = &firstSet{SecretStore: ks, set: func() error {
				go func() { done <- b.s.SetWebDAVPassword(entered) }()
				time.Sleep(200 * time.Millisecond) // it waits
				if len(done) != 0 {
					t.Error("both at once")
				}
				if c.fails {
					return errNoSecret
				}
				return nil
			}}
			markDirty(b)
			step(b)
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if pw := ks.fakeSecrets.get(webdavSecretKey); pw != entered {
				t.Errorf("the keychain has %q", pw)
			}
			everywhere(t, a, b, dir, entered)
		})
	}

	// seen as due, and no longer when its turn comes
	_, b, ks, _, _ := changedByOther(t)
	ks.sets[webdavSecretKey] = 1
	step(b)
	b.s.cs.davMu.Lock()
	got := make(chan string)
	go func() { got <- b.s.passwordToSeal(true) }()
	time.Sleep(50 * time.Millisecond)
	shown := make(chan struct{})
	go func() { b.s.WebDAVInfo(); b.s.ConfigSyncStatus(); b.s.webdavDue(); close(shown) }()
	select {
	case <-shown:
	case <-time.After(5 * time.Second):
		t.Error("the UI waits for the keychain")
	}
	if err := b.s.writeSecret(b.s.webdavSlot(), entered); err != nil {
		t.Fatal(err)
	}
	b.s.setWebDAVDue("", "")
	b.s.cs.davMu.Unlock()
	if pw := <-got; pw != entered {
		t.Errorf("to be written: %q", pw)
	}
	if pw := ks.fakeSecrets.get(webdavSecretKey); pw != entered {
		t.Errorf("the keychain has %q", pw)
	}
}

// TestEnteredPasswordKept: the file is this machine's, and the user has entered
// another password here since, which is not read yet after a restart. What the
// file has does not replace it.
func TestEnteredPasswordKept(t *testing.T) {
	t.Parallel()
	for name, direction := range map[string]string{"both": model.SyncDirBoth, "push": model.SyncDirPush, "by itself": ""} {
		t.Run(name, func(t *testing.T) {
			a, b, ks, _, dir := changedByOther(t)
			step(b)
			step(a)
			if err := b.s.SetWebDAVPassword("dav-entered"); err != nil {
				t.Fatal(err)
			}
			reopenAs(t, b)
			ks.refuse(1 << 30)
			if direction == "" {
				step(b)
			} else if _, err := b.s.SyncConfigNow(direction); err != nil {
				t.Fatal(err)
			}
			ks.refuse(0)
			b.s.retrySecrets()
			if pw, err := b.s.loadPassword(); pw != "dav-entered" {
				t.Errorf("B has %q, %v", pw, err)
			}
			b.s.WebDAVInfo()
			everywhere(t, a, b, dir, "dav-entered")
		})
	}
}

// refusedOnce refuses the first read of the WebDAV password, once end is closed.
type refusedOnce struct {
	SecretStore
	begun, end chan struct{}
	reads      atomic.Int32
}

func (r *refusedOnce) Get(key string) ([]byte, error) {
	if key == webdavSecretKey && r.reads.Add(1) == 1 {
		close(r.begun)
		<-r.end
		return nil, errNoSecret
	}
	return r.SecretStore.Get(key)
}

// TestAllowedDuringRead: the keychain is allowed while a read is under way that
// was refused before. That does not count as a new failure: it is read again.
func TestAllowedDuringRead(t *testing.T) {
	t.Parallel()
	h, ks, _ := syncHarness(t)
	if err := ks.Set(webdavSecretKey, []byte("dav")); err != nil {
		t.Fatal(err)
	}
	r := &refusedOnce{SecretStore: ks, begun: make(chan struct{}), end: make(chan struct{})}
	h.s.cs.secrets = r
	h.s.WebDAVInfo() // reads it in the background
	<-r.begun
	h.s.retrySecrets()
	close(r.end)
	if pw, err := h.s.loadPassword(); pw != "dav" {
		t.Errorf("%q, %v", pw, err)
	}
	if n := r.reads.Load(); n != 2 {
		t.Errorf("read %d times", n)
	}
}

// TestTurningSyncOnAgainAfterFailure: the file was loaded, but that sync is on
// could not be saved. The second time nothing differs but the password.
func TestTurningSyncOnAgainAfterFailure(t *testing.T) {
	t.Parallel()
	for _, refused := range []bool{false, true} {
		a, b, ks, dir := onlyPasswordChanged(t, true)
		if err := b.s.SetConfigSync(model.SyncOff, "", ""); err != nil {
			t.Fatal(err)
		}
		set := filepath.Join(b.s.opt.DataDir, settingsFile)
		keep, err := os.ReadFile(set)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(set); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(set, "x"), 0o700); err != nil { // cannot be replaced
			t.Fatal(err)
		}
		if err := b.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseFile); err == nil {
			t.Fatal("saved")
		}
		if err := os.RemoveAll(set); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(set, keep, 0o600); err != nil {
			t.Fatal(err)
		}
		if refused {
			ks.mu.Lock()
			ks.sets[webdavSecretKey] = 1 << 30
			ks.mu.Unlock()
		}
		if err := b.s.SetConfigSync(model.SyncFolder, dir, ""); err != nil {
			t.Fatal(err)
		}
		if due, _ := b.s.webdavDue(); due != refused {
			t.Errorf("refused %v: due %v", refused, due)
		}
		ks.refuse(0)
		everywhere(t, a, b, dir, otherDAV)
	}
}

// TestPasswordNotOpenedIsDue: a file confirmed without the passphrase is this
// machine's from then on, but not its password: that is due until a key opens
// it, however this machine comes by one.
func TestPasswordNotOpenedIsDue(t *testing.T) {
	t.Parallel()
	a, b, _, dir := onlyPasswordChanged(t, false)
	doc := readSync(t, dir)
	key, err := b.s.keyFor(doc)
	if err != nil || key.key == nil {
		t.Fatalf("no key: %v", err)
	}
	if err := b.s.ForgetSyncPassphrase(); err != nil {
		t.Fatal(err)
	}
	step(b)
	p := b.s.ConfigSyncStatus().Pending
	if p == nil {
		t.Fatalf("not pending: %+v", b.s.ConfigSyncStatus())
	}
	if _, err := b.s.ConfirmSyncFile(p.Hash); err != nil {
		t.Fatal(err)
	}
	if due, pw := b.s.webdavDue(); !due || pw != "" {
		t.Errorf("due %v %q", due, pw)
	}
	b.s.setWebDAVDue(dir, "dav-before")
	if _, err := b.s.takePassword(passwordOffer{path: filepath.Join(dir, syncfile.FileName), doc: doc}); err != nil {
		t.Fatal(err)
	}
	if due, pw := b.s.webdavDue(); !due || pw != "dav-before" { // what is known is kept
		t.Errorf("due %v %q", due, pw)
	}
	b.s.setWebDAVDue(dir, "")
	if err := b.s.saveStoredKey(doc.Encryption.Salt, key.key); err != nil {
		t.Fatal(err)
	}
	reopenAs(t, b)
	everywhere(t, a, b, dir, otherDAV)

	// The file has none any more: there is nothing to wait for.
	b.s.setWebDAVDue(dir, "")
	b.s.cs.seal.mu.Lock()
	delete(b.s.cs.seal.values, syncfile.WebDAVPasswordPath)
	b.s.cs.seal.mu.Unlock()
	if pw := b.s.passwordToSeal(true); pw != otherDAV {
		t.Errorf("to be written: %q", pw)
	}
	if due, _ := b.s.webdavDue(); due {
		t.Error("still due")
	}
}

// putBack writes the older content of the sync file over it: as it was, or
// with the number of the current one and no MAC, or a wrong one.
func putBack(t *testing.T, h *harness, dir, older, how string) {
	t.Helper()
	mac := regexp.MustCompile(`(?m)^(\s+mac:\s*)(\S)(.*)\n`)
	number := func(data string) string { return regexp.MustCompile(`(?m)^\s+seq: \d+\n`).FindString(data) }
	data := older
	if how != model.SyncUnverifiedRollback {
		now := number(syncBytes(t, dir))
		if now == "" || now == number(older) {
			t.Fatalf("the numbers are %q and %q", now, number(older))
		}
		data = strings.Replace(older, number(older), now, 1)
	}
	switch how {
	case model.SyncUnverifiedNoMAC:
		data = mac.ReplaceAllString(data, "")
	case model.SyncUnverifiedBadMAC:
		first := "0" // hexadecimal
		if mac.FindStringSubmatch(older)[2] == first {
			first = "1"
		}
		data = mac.ReplaceAllString(data, "${1}"+first+"${3}\n")
	}
	if err := os.WriteFile(filepath.Join(dir, syncfile.FileName), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	doc := readSync(t, dir)
	key, err := h.s.keyFor(doc)
	if err != nil {
		t.Fatal(err)
	}
	if got := h.s.verifySyncDoc(dir, doc, key.key); got != how {
		t.Fatalf("%q, want %q", got, how)
	}
}

// overOldFile is A and B, which has seen the password otherDAV in the file and
// then has it as state says; older is the file with newValues.webdav.
func overOldFile(t *testing.T, state string) (a, b *harness, ks *flakySecrets, dir, older string) {
	t.Helper()
	a, b, ks, _, dir = changedByOther(t)
	step(b)
	step(a)
	older = syncBytes(t, dir)
	enter := func(h *harness, pw string) {
		if err := h.s.SetWebDAVPassword(pw); err != nil {
			t.Fatal(err)
		}
	}
	due := strings.HasPrefix(state, "due")
	if state == "due, none" {
		enter(b, "")
		markDirty(b) // else both have changed when that of A arrives, and nothing is due
		step(b)
	}
	if due {
		ks.sets[webdavSecretKey] = 1 << 30
	}
	enter(a, otherDAV)
	markDirty(a)
	step(a)
	step(b)
	if state == "none" {
		enter(b, "")
		markDirty(b)
		step(b)
	}
	if got, _ := b.s.webdavDue(); got != due || filePassword(t, a, dir) != otherDAV {
		t.Fatalf("due %v, the file has %q", got, filePassword(t, a, dir))
	}
	return a, b, ks, dir, older
}

// TestOldFileReplaced: an older version of the sync file is put back, or a
// changed one, and the user has this machine's configuration replace it. Its
// password must not come back with that.
func TestOldFileReplaced(t *testing.T) {
	t.Parallel()
	for name, do := range map[string]func(*harness, string) error{
		"push": func(b *harness, _ string) error { return second(b.s.SyncConfigNow(model.SyncDirPush)) },
		"use the local one": func(b *harness, dir string) error {
			return b.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseLocal)
		},
	} {
		for _, state := range []string{"stored", "none", "due, older", "due, none"} {
			for _, how := range []string{model.SyncUnverifiedRollback, model.SyncUnverifiedNoMAC, model.SyncUnverifiedBadMAC} {
				for _, again := range []bool{false, true} {
					t.Run(name+", "+state+", "+how+map[bool]string{true: ", restarted"}[again], func(t *testing.T) {
						t.Parallel()
						a, b, ks, dir, older := overOldFile(t, state)
						if again {
							reopenAs(t, b)
						}
						putBack(t, b, dir, older, how)
						if name != "push" { // else nothing differs, and nobody is asked
							sub, _ := b.store.Get("cafe0001")
							sub.Name = "changed on B"
							if err := b.s.EditSubscription(sub); err != nil {
								t.Fatal(err)
							}
							b.s.refreshStore(TopicSubs)
						}
						step(b)
						if b.s.ConfigSyncStatus().Pending == nil {
							t.Fatal("not pending")
						}
						had := ks.fakeSecrets.get(webdavSecretKey)
						if err := do(b, dir); err != nil {
							t.Fatal(err)
						}
						ks.refuse(0)
						want := otherDAV
						switch {
						case name != "push" && state == "due, older":
							want = newValues.webdav // the user's choice: this machine's own
						case again && state != "stored":
							// Only the file could still tell the newer one. What it
							// has is not stored here as if it were that.
							for range 3 {
								markDirty(b)
								step(b)
							}
							if pw := ks.fakeSecrets.get(webdavSecretKey); pw != had {
								t.Errorf("the keychain has %q, had %q", pw, had)
							}
							return
						}
						if pw := filePassword(t, a, dir); pw != want {
							t.Errorf("the file has %q at once, want %q", pw, want)
						}
						if state == "none" { // the user has cleared it here; the file keeps it for the others
							step(a)
							if pw, _ := a.s.loadPassword(); pw != want || ks.fakeSecrets.get(webdavSecretKey) != "" {
								t.Errorf("A has %q, B %q", pw, ks.fakeSecrets.get(webdavSecretKey))
							}
							return
						}
						everywhere(t, a, b, dir, want)
					})
				}
			}
		}
	}
}

// TestOldFileIsNotTheSame: the file put back differs in the password alone, and
// this machine's cannot be compared yet. It is not taken for the same: the
// user is asked, and both devices keep the newer one.
func TestOldFileIsNotTheSame(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"both", "conflict"} {
		for _, refused := range []bool{false, true} {
			t.Run(name+map[bool]string{true: ", refused", false: ", not read"}[refused], func(t *testing.T) {
				a, b, ks, dir, older := overOldFile(t, "stored")
				reopenAs(t, b)
				if refused {
					ks.refuse(1 << 30)
				}
				putBack(t, b, dir, older, model.SyncUnverifiedRollback)
				if name == "both" {
					if _, err := b.s.SyncConfigNow(model.SyncDirBoth); !errors.Is(err, ErrConfigSyncChoice) {
						t.Errorf("both: %v", err)
					}
				} else {
					const other = "lanflow 2.yaml"
					if err := os.WriteFile(filepath.Join(dir, other), []byte(older), 0o600); err != nil {
						t.Fatal(err)
					}
					if err := b.s.ResolveConfigConflict(other, false); err != nil {
						t.Fatal(err)
					}
				}
				ks.refuse(0)
				b.s.retrySecrets()
				for range 3 {
					markDirty(b)
					step(b)
					markDirty(a)
					step(a)
				}
				for n, h := range map[string]*harness{"A": a, "B": b} {
					if pw, err := h.s.loadPassword(); pw != otherDAV {
						t.Errorf("%s has %q, %v", n, pw, err)
					}
				}
				if p := b.s.ConfigSyncStatus().Pending; p == nil || p.Reason != model.SyncUnverifiedRollback || syncBytes(t, dir) != older {
					t.Errorf("the user is not asked: %+v", p)
				}
				if _, err := b.s.SyncConfigNow(model.SyncDirPush); err != nil {
					t.Fatal(err)
				}
				everywhere(t, a, b, dir, otherDAV)
			})
		}
	}
}

// TestLockedFindsTheSame: without the key nothing tells whether the file is
// newer. One that looks the same is left as it is, with its MAC, and its
// password is due; one with a number below the accepted is an older one.
func TestLockedFindsTheSame(t *testing.T) {
	t.Parallel()
	for _, direction := range []string{model.SyncDirBoth, model.SyncDirPush} {
		a, b, _, dir := onlyPasswordChanged(t, false)
		older := syncBytes(t, dir)
		if err := b.s.ForgetSyncPassphrase(); err != nil {
			t.Fatal(err)
		}
		reopenAs(t, b)
		if _, err := b.s.SyncConfigNow(direction); err != nil {
			t.Fatal(err)
		}
		if due, pw := b.s.webdavDue(); !due || pw != "" || syncBytes(t, dir) != older {
			t.Errorf("%s: due %v %q, written %v", direction, due, pw, syncBytes(t, dir) != older)
		}
		if direction != model.SyncDirBoth {
			continue
		}
		b.s.cs.davMu.Lock()
		b.s.setWebDAVDue("", "")
		b.s.cs.davMu.Unlock()
		for _, pw := range []string{"dav-1", "dav-2"} {
			if err := a.s.SetWebDAVPassword(pw); err != nil {
				t.Fatal(err)
			}
			markDirty(a)
			step(a)
		}
		b.s.rememberSeq(dir, readSync(t, dir).Encryption.Seq) // it had the key then
		b.s.rememberHash(filepath.Join(dir, syncfile.FileName), syncfile.Hash([]byte(syncBytes(t, dir))))
		if err := os.WriteFile(filepath.Join(dir, syncfile.FileName), []byte(older), 0o600); err != nil {
			t.Fatal(err)
		}
		reopenAs(t, b)
		if _, err := b.s.SyncConfigNow(direction); !errors.Is(err, ErrConfigSyncChoice) {
			t.Errorf("an older one: %v", err)
		}
		if due, _ := b.s.webdavDue(); due {
			t.Error("the older one's is due")
		}
	}
}

// TestPasswordEnteredMeanwhile: the keychain is still storing the password the
// user has entered when the user asks for a sync. What the file has is not
// newer than that.
func TestPasswordEnteredMeanwhile(t *testing.T) {
	t.Parallel()
	const entered = "dav-entered"
	sync := func(direction string) func(*harness, string) error {
		return func(b *harness, _ string) error { return second(b.s.SyncConfigNow(direction)) }
	}
	for name, do := range map[string]func(*harness, string) error{
		"push": sync(model.SyncDirPush), "pull": sync(model.SyncDirPull), "both": sync(model.SyncDirBoth),
		"use the local one": func(b *harness, dir string) error {
			return b.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseLocal)
		},
		"use the file": func(b *harness, dir string) error {
			return b.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseFile)
		},
		"apply": func(b *harness, _ string) error { return second(b.s.ApplyConfigFile("", false)) },
		"import": func(b *harness, dir string) error {
			return second(b.s.ImportConfigFile(filepath.Join(dir, syncfile.FileName), ""))
		},
	} {
		for _, state := range []string{"stored", "none", "due"} {
			t.Run(name+", "+state, func(t *testing.T) {
				t.Parallel()
				a, b, ks, _, dir := changedByOther(t)
				if state == "due" {
					ks.sets[webdavSecretKey] = 1 << 30
				}
				step(b)
				step(a)
				if state == "none" {
					if err := b.s.SetWebDAVPassword(""); err != nil {
						t.Fatal(err)
					}
				}
				if err := a.s.SetWebDAVPassword(otherDAV); err != nil {
					t.Fatal(err)
				}
				markDirty(a)
				step(a)
				if name == "use the local one" {
					sub, _ := b.store.Get("cafe0001")
					sub.Name = "changed on B"
					if err := b.s.EditSubscription(sub); err != nil {
						t.Fatal(err)
					}
					b.s.refreshStore(TopicSubs)
				}
				ks.refuse(0)
				done := make(chan error, 1)
				b.s.cs.secrets = &firstSet{SecretStore: ks, set: func() error {
					go func() { done <- do(b, dir) }()
					if name == "import" { // it does not take runMu
						time.Sleep(500 * time.Millisecond)
					} else {
						underWay(t, b, done)
					}
					return nil
				}}
				if err := b.s.SetWebDAVPassword(entered); err != nil {
					t.Fatal(err)
				}
				err := <-done
				if errors.Is(err, ErrConfigSyncChoice) { // the user is asked, and decides on this machine's
					err = second(b.s.SyncConfigNow(model.SyncDirPush))
				}
				if err != nil {
					t.Fatal(err)
				}
				if pw := ks.fakeSecrets.get(webdavSecretKey); pw != entered {
					t.Fatalf("the keychain has %q", pw)
				}
				if name == "import" {
					return // what the file has next is the poll's to decide
				}
				if pw, _ := b.s.loadPassword(); pw != entered {
					t.Errorf("B has %q", pw)
				}
				everywhere(t, a, b, dir, entered)
			})
		}
	}
}

// firstGet has seen called when the WebDAV password is read the first time,
// before that answers.
type firstGet struct {
	SecretStore
	once sync.Once
	seen func()
}

func (f *firstGet) Get(key string) ([]byte, error) {
	v, err := f.SecretStore.Get(key)
	if key == webdavSecretKey {
		f.once.Do(f.seen)
	}
	return v, err
}

// TestPasswordEnteredAfterCompared: this machine has no password when it is
// compared with the file, so they look the same; the user enters one before
// that of the file is dealt with. It stays, and is written. Synced by hand, the
// passwords are looked at before anything is compared. Where it is there by then, both
// sides have changed, and the user is asked.
func TestPasswordEnteredAfterCompared(t *testing.T) {
	t.Parallel()
	const entered = "dav-entered"
	for _, name := range []string{"both", "by itself"} {
		t.Run(name, func(t *testing.T) {
			a, b, ks, dir := onlyPasswordChanged(t, true)
			done := make(chan error, 1)
			b.s.cs.secrets = &firstGet{SecretStore: ks, seen: func() {
				go func() { done <- b.s.SetWebDAVPassword(entered) }()
				time.Sleep(200 * time.Millisecond) // it is under way
			}}
			if name == "both" {
				file := syncBytes(t, dir)
				res, err := b.s.SyncConfigNow(model.SyncDirBoth)
				asked := errors.Is(err, ErrConfigSyncChoice) // else it was entered just after they were compared
				if !asked && (err != nil || res.Action != "unchanged") || syncBytes(t, dir) != file {
					t.Fatalf("written %v, %+v, %v", syncBytes(t, dir) != file, res, err)
				}
				if asked {
					if pw := ks.fakeSecrets.get(webdavSecretKey); pw != entered {
						t.Errorf("the keychain has %q", pw)
					}
					must(t, second(b.s.SyncConfigNow(model.SyncDirPush)))
				}
			} else {
				b.s.cs.runMu.Lock()
				b.s.writeSyncFile(dir)
				b.s.cs.runMu.Unlock()
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if b.s.knownHash(filepath.Join(dir, syncfile.FileName)) != syncfile.Hash([]byte(syncBytes(t, dir))) {
				t.Fatal("not taken for the same: nothing is tested")
			}
			if pw := ks.fakeSecrets.get(webdavSecretKey); pw != entered {
				t.Errorf("the keychain has %q", pw)
			}
			step(b) // without any other change
			everywhere(t, a, b, dir, entered)
		})
	}
}

// TestPasswordByCase is the whole table: how the sync file and this machine (B)
// meet, B's password, and the file; and what B's keychain, the password it waits
// for, and the file have right after that. "older" is what B had first, "seen"
// what it saw in the file last, "newer" what A has written since, "entered" what
// the user is saving meanwhile, "-" none.
func TestPasswordByCase(t *testing.T) {
	t.Parallel()
	const (
		newer, entered = "dav-newer", "dav-entered"
		asked          = "asked" // ErrConfigSyncChoice
	)
	names := map[string]string{"": "-", newValues.webdav: "older", otherDAV: "seen", newer: "newer", entered: "entered"}
	sync := func(direction string) func(*harness, string) error {
		return func(b *harness, _ string) error { return second(b.s.SyncConfigNow(direction)) }
	}
	turnOn := func(choice string) func(*harness, string) error {
		return func(b *harness, dir string) error { return b.s.SetConfigSync(model.SyncFolder, dir, choice) }
	}
	loaded := map[string][3]string{ // a file the user or its MAC lets in counts
		"stored":      {"newer - newer", "seen - seen", "older - older"},
		"none":        {"newer - newer", "seen - seen", "older - older"},
		"due":         {"older newer newer", "older seen seen", "older - older"},
		"being saved": {"entered - newer", "entered - seen", "entered - older"}, // the next step writes it
	}
	but := func(of map[string][3]string, state string, cells [3]string) map[string][3]string {
		m := map[string][3]string{state: cells}
		for k, v := range of {
			if k != state {
				m[k] = v
			}
		}
		return m
	}
	written := [3]string{"entered - entered", "entered - entered", "entered - entered"}
	for way, c := range map[string]struct {
		do   func(*harness, string) error
		want map[string][3]string // by B's password; for a newer file, the same, and an older one put back
	}{
		"poll": {func(b *harness, _ string) error { step(b); return nil }, map[string][3]string{
			"stored":      {"newer - newer", "seen - seen", "seen - older"}, // the older one waits for the user
			"none":        {"newer - newer", "- - seen", "- - older"},
			"due":         {"older newer newer", "older seen seen", "older seen older"},
			"being saved": loaded["being saved"],
		}},
		"pull":         {sync(model.SyncDirPull), loaded},
		"both":         {sync(model.SyncDirBoth), but(loaded, "none", [3]string{"newer - newer", "- - seen", "older - older"})},
		"use the file": {turnOn(model.SyncUseFile), but(loaded, "being saved", written)},
		"push": {sync(model.SyncDirPush), map[string][3]string{
			"stored":      {"seen - seen", "seen - seen", "seen - seen"},
			"none":        {"newer - newer", "- - seen", "- - seen"},
			"due":         {"older newer newer", "older seen seen", "older seen seen"},
			"being saved": written,
		}},
		"use the local one": {turnOn(model.SyncUseLocal), map[string][3]string{
			"stored":      {"seen - seen", "seen - seen", "seen - seen"},
			"none":        {"newer - newer", "seen - seen", "- - seen"},
			"due":         {"older - older", "older - older", "older - older"}, // the user's choice: B's own
			"being saved": written,
		}},
		"turn on": {func(b *harness, dir string) error { // it was off before this
			if err := b.s.SetConfigSync(model.SyncOff, "", ""); err != nil {
				return err
			}
			return b.s.SetConfigSync(model.SyncFolder, dir, "")
		}, map[string][3]string{
			"stored": {"seen - newer " + asked, "seen - seen", "seen - older " + asked},
			"none":   {"newer - newer", "seen - seen", "- - older " + asked},
			"due":    {"older seen newer " + asked, "older seen seen " + asked, "older seen older " + asked},
		}},
	} {
		for state, cells := range c.want {
			for file, want := range map[string]string{
				"newer": cells[0], "same": cells[1],
				model.SyncUnverifiedRollback: cells[2], model.SyncUnverifiedNoMAC: cells[2], model.SyncUnverifiedBadMAC: cells[2],
			} {
				t.Run(way+", "+state+", "+file, func(t *testing.T) {
					t.Parallel()
					a, b, ks, dir, older := overOldFile(t, map[string]string{"due": "due, older", "none": "none"}[state])
					switch file {
					case "same":
					case "newer":
						step(a)
						if err := a.s.SetWebDAVPassword(newer); err != nil {
							t.Fatal(err)
						}
						markDirty(a)
						step(a)
					default:
						putBack(t, b, dir, older, file)
					}
					var err error
					if state == "being saved" {
						done := make(chan error, 1)
						b.s.cs.secrets = &firstSet{SecretStore: ks, set: func() error {
							go func() { done <- c.do(b, dir) }()
							underWay(t, b, done)
							return nil
						}}
						if err := b.s.SetWebDAVPassword(entered); err != nil {
							t.Fatal(err)
						}
						err = <-done
					} else {
						err = c.do(b, dir)
					}
					_, due := b.s.webdavDue()
					got := names[ks.fakeSecrets.get(webdavSecretKey)] + " " + names[due] + " " + names[filePassword(t, a, dir)]
					switch {
					case errors.Is(err, ErrConfigSyncChoice):
						got += " " + asked
					case err != nil:
						t.Fatal(err)
					}
					if state == "being saved" && (way == "poll" && want != cells[2] || way == "both") && b.s.askedAbout(syncPath(dir)) {
						// The password was entered before the two were compared, which a busy
						// machine decides: both sides have changed then. It stays all the same.
						got = strings.TrimSuffix(got, " "+asked)
						must(t, second(b.s.SyncConfigNow(model.SyncDirPush)))
					}
					if got != want {
						t.Errorf("%s, want %s", got, want)
					}
					if state == "being saved" && (way != "poll" || want != cells[2]) { // else it still waits
						if way == "poll" {
							markDirty(b) // as the save does (configSyncLoop); the others do it themselves
						}
						step(b)
						if pw := filePassword(t, a, dir); pw != entered {
							t.Errorf("then the file has %q", pw)
						}
					}
				})
			}
		}
	}
}

// Given its permission, the keychain has the password of the file at once: with
// automatic sync off nothing else comes to it, and the backups use this
// machine's.
func TestPasswordStoredOnceGiven(t *testing.T) {
	t.Parallel()
	_, b, ks, _, _ := changedByOther(t)
	if err := b.s.SetConfigSyncAuto(false); err != nil {
		t.Fatal(err)
	}
	ks.sets[webdavSecretKey] = 1 << 30
	if err := second(b.s.SyncConfigNow(model.SyncDirPull)); err != nil {
		t.Fatal(err)
	}
	if due, pw := b.s.webdavDue(); !due || pw != newValues.webdav {
		t.Fatalf("due %v, %q", due, pw)
	}
	ks.refuse(0)
	if err := b.s.keychainGiven(context.Background()); err != nil {
		t.Fatal(err)
	}
	if pw, err := b.s.loadPassword(); pw != newValues.webdav {
		t.Errorf("this machine has %q, %v", pw, err)
	}
	if due, _ := b.s.webdavDue(); due {
		t.Error("still due")
	}
}

// keySaved calls then after each write of the key of the sync file.
type keySaved struct {
	SecretStore
	then func()
}

func (k keySaved) Set(key string, value []byte) error {
	err := k.SecretStore.Set(key, value)
	if key == syncKeySecret {
		k.then()
	}
	return err
}

// TestPasswordEnteredWhileUnlocking: the file was read before its key was made
// and stored, so what the user saves meanwhile is newer.
func TestPasswordEnteredWhileUnlocking(t *testing.T) {
	t.Parallel()
	const entered = "dav-entered"
	_, b, ks, _, _ := changedByOther(t)
	step(b)
	if err := b.s.ForgetSyncPassphrase(); err != nil {
		t.Fatal(err)
	}
	var once sync.Once
	b.s.cs.secrets = keySaved{ks, func() {
		once.Do(func() {
			if err := b.s.SetWebDAVPassword(entered); err != nil {
				t.Error(err)
			}
		})
	}}
	if err := b.s.UnlockSync(sealPass); err != nil {
		t.Fatal(err)
	}
	if pw, _ := b.s.loadPassword(); pw != entered {
		t.Errorf("B has %q", pw)
	}
}
