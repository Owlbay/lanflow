package keychain

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
)

// fakeStore is a credential store and the system around it. These tests never
// call system{}, which is the keychain of this computer.
type fakeStore struct {
	mu     sync.Mutex
	m      map[string]string
	locked map[string]bool // the system asks the user about these
	loud   bool            // whether it can
	shut   bool            // the keychain is locked, and nothing is in it
	calls  []string        // what the store was asked for
	inside int
	most   int // calls at the same time

	getErr error                              // of every Get
	quiet  func(key string, write bool) error // refusals of System.Quiet
	user   func(key string) (allow bool)      // in front of the prompt
	hang   chan struct{}                      // Get does not return before it is closed
}

func newFakeStore(kv ...string) *fakeStore {
	f := &fakeStore{m: map[string]string{}, locked: map[string]bool{}, loud: true}
	for i := 0; i < len(kv); i += 2 {
		f.m[kv[i]] = kv[i+1]
	}
	return f
}

func (f *fakeStore) Quiet(key string, write bool) (func(), error) {
	if f.quiet != nil {
		if err := f.quiet(key, write); err != nil {
			return nil, err
		}
	}
	f.mu.Lock()
	shut := f.shut
	f.mu.Unlock()
	if shut && write {
		return nil, ErrLocked
	}
	f.setLoud(false)
	return func() { f.setLoud(true) }, nil
}

func (f *fakeStore) Loud(string) error { f.setLoud(true); return nil }

func (f *fakeStore) setLoud(loud bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.loud = loud
}

// call notes op and is the refusal of the system, if any.
func (f *fakeStore) call(op, key string) (leave func(), err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, op+" "+key)
	f.inside++
	f.most = max(f.most, f.inside)
	leave = func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.inside--
	}
	if f.locked[key] {
		if !f.loud || f.user == nil {
			return leave, errors.New("keychain: " + op + ": denied (OSStatus -25293)")
		}
		f.calls = append(f.calls, "prompt "+key)
		f.mu.Unlock()
		allow := f.user(key)
		f.mu.Lock()
		if !allow {
			return leave, errors.New("keychain: " + op + ": canceled (OSStatus -128)")
		}
	}
	return leave, nil
}

func (f *fakeStore) Get(key string) ([]byte, error) {
	leave, err := f.call("get", key)
	defer leave()
	if f.hang != nil {
		<-f.hang
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.getErr != nil {
		return nil, f.getErr
	}
	if err != nil {
		return nil, err
	}
	v, ok := f.m[key]
	if !ok {
		return nil, mygo.ErrSecretNotFound
	}
	return []byte(v), nil
}

func (f *fakeStore) Set(key string, value []byte) error {
	leave, _ := f.call("set", key) // an update would prompt, or lose the entry
	defer leave()
	f.mu.Lock()
	shut, loud := f.shut, f.loud
	f.mu.Unlock()
	if shut {
		if !loud || f.user == nil || !f.user("the keychain") {
			return errors.New("libsecret: cancelled")
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.shut = false
	f.m[key] = string(value)
	return nil
}

func (f *fakeStore) Delete(key string) error {
	leave, err := f.call("delete", key)
	defer leave()
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.m, key)
	return nil
}

func (f *fakeStore) seen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

func (f *fakeStore) store() *Store { return NewGateFor(f, 5*time.Second).Store(f) }

// TestKeychainNeverUpdatesUnreadable: the store is not asked to update an
// entry that cannot be read, whatever the reason.
func TestKeychainNeverUpdatesUnreadable(t *testing.T) {
	for name, c := range map[string]struct {
		prepare func(*fakeStore)
		want    error
	}{
		"not allowed": {func(f *fakeStore) { f.locked["k"] = true }, ErrLocked},
		"keychain locked": {func(f *fakeStore) {
			f.getErr = errors.New("keychain: read: x (OSStatus -25308)")
		}, ErrLocked},
		"some failure": {func(f *fakeStore) { f.getErr = errors.New("keychain: read: no data") }, nil},
		"keyring locked": {func(f *fakeStore) {
			f.quiet = func(string, bool) error { return ErrLocked }
		}, ErrLocked},
		"cannot be kept quiet": {func(f *fakeStore) {
			f.quiet = func(string, bool) error { return errors.New("no switch") }
		}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeStore("k", "old")
			c.prepare(f)
			err := f.store().Set("k", []byte("new"))
			if err == nil || errors.Is(err, mygo.ErrSecretNotFound) || c.want != nil && !errors.Is(err, c.want) {
				t.Errorf("Set = %v, want %v", err, c.want)
			}
			if f.m["k"] != "old" || slices.Contains(f.seen(), "set k") {
				t.Errorf("the entry was updated: %q, calls %v", f.m["k"], f.seen())
			}
		})
	}
	f := newFakeStore("k", "old")
	st := f.store()
	for _, k := range []string{"k", "fresh"} {
		if err := st.Set(k, []byte("new")); err != nil || f.m[k] != "new" {
			t.Errorf("Set %s = %v, stored %q", k, err, f.m[k])
		}
	}
}

// TestLockedIsNotMissing: an entry that is there and one that is not are told
// apart, and an error nobody knows is neither.
func TestLockedIsNotMissing(t *testing.T) {
	f := newFakeStore("k", "v")
	f.locked["k"] = true
	st := f.store()
	if _, err := st.Get("k"); !errors.Is(err, ErrLocked) || errors.Is(err, mygo.ErrSecretNotFound) {
		t.Errorf("locked: %v", err)
	}
	if _, err := st.Get("none"); !errors.Is(err, mygo.ErrSecretNotFound) || errors.Is(err, ErrLocked) {
		t.Errorf("missing: %v", err)
	}
	for status, locked := range map[int]bool{-25293: true, -25308: true, -25315: true, -128: true, -25300: false, -50: false, -25291: false} {
		raw := fmt.Errorf("keychain: read: text (OSStatus %d)", status)
		if err := classify(raw); errors.Is(err, ErrLocked) != locked || err.Error() != raw.Error() || errors.Is(err, mygo.ErrSecretNotFound) {
			t.Errorf("status %d = %v, locked %v", status, err, !locked)
		}
	}
}

// TestQuietNeverPrompts: Get, Set and Delete run with prompting off, which is
// on again afterwards; and not at all when it cannot be switched off.
func TestQuietNeverPrompts(t *testing.T) {
	f := newFakeStore("k", "v")
	f.locked["k"] = true
	f.user = func(string) bool { return true }
	st := f.store()
	access := func() {
		_, _ = st.Get("k")
		_ = st.Set("k", nil)
		_ = st.Delete("k")
	}
	access()
	if got := f.seen(); !slices.Equal(got, []string{"get k", "get k", "delete k"}) {
		t.Errorf("calls = %v", got)
	}
	_ = st.g.enter(true, nil) // the last one is over
	if !f.loud {
		t.Error("prompting stays off")
	}
	st.g.leave()
	f.quiet = func(string, bool) error { return errors.New("no switch") }
	n := len(f.seen())
	access()
	if got := f.seen(); len(got) != n {
		t.Errorf("the store was used while it could prompt: %v", got[n:])
	}
}

// TestAskPrompts: only Ask does, and a refusal is ErrLocked.
func TestAskPrompts(t *testing.T) {
	f := newFakeStore("k", "v")
	f.locked["k"] = true
	allow := false
	f.user = func(string) bool { return allow }
	st := f.store()
	if _, err := st.Ask("k"); !errors.Is(err, ErrLocked) {
		t.Errorf("refused: %v", err)
	}
	allow = true
	if v, err := st.Ask("k"); err != nil || string(v) != "v" {
		t.Errorf("allowed: %q, %v", v, err)
	}
	if n := strings.Count(strings.Join(f.seen(), ","), "prompt"); n != 2 {
		t.Errorf("%d prompts, want 2", n)
	}
	if _, err := st.Ask("none"); !errors.Is(err, mygo.ErrSecretNotFound) {
		t.Errorf("missing: %v", err)
	}
	// Linux: the user closed the prompt, and libsecret says there is nothing.
	f = newFakeStore()
	f.quiet = func(string, bool) error { return ErrLocked }
	if _, err := f.store().Ask("k"); !errors.Is(err, ErrLocked) || errors.Is(err, mygo.ErrSecretNotFound) {
		t.Errorf("keyring still locked: %v", err)
	}
}

// TestBackgroundDoesNotWaitForPrompt: while the user has the prompt in front
// of them, every other access is ErrLocked at once, of another store too, and
// the store is not touched.
func TestBackgroundDoesNotWaitForPrompt(t *testing.T) {
	f := newFakeStore("k", "v", "other", "v")
	f.locked["k"] = true
	shown, answer := make(chan struct{}), make(chan bool)
	f.user = func(string) bool { close(shown); return <-answer }
	g := NewGateFor(f, time.Minute)
	st, second := g.Store(f), g.Store(f)
	asked := make(chan error, 1)
	go func() { _, err := st.Ask("k"); asked <- err }()
	<-shown
	before := f.seen()
	done := make(chan error, 4)
	go func() {
		_, err := st.Get("other")
		done <- err
		_, err = second.Get("other")
		done <- err
		done <- second.Set("other", []byte("x"))
		done <- st.Delete("other")
	}()
	for range 4 {
		select {
		case err := <-done:
			if !errors.Is(err, ErrLocked) {
				t.Errorf("during the prompt: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("waits for the prompt")
		}
	}
	if got := f.seen(); !slices.Equal(got, before) {
		t.Errorf("the store was used during the prompt: %v", got[len(before):])
	}
	answer <- true
	if err := <-asked; err != nil {
		t.Errorf("Ask = %v", err)
	}
	if v, err := st.Get("other"); err != nil || string(v) != "v" {
		t.Errorf("after the prompt: %q, %v", v, err)
	}
}

// TestSilentSystemIsNotWaitedFor: an access the system does not answer ends
// in time, is not taken for a missing entry, and writes nothing later on.
func TestSilentSystemIsNotWaitedFor(t *testing.T) {
	f := newFakeStore("k", "old")
	f.hang = make(chan struct{})
	g := NewGateFor(f, 20*time.Millisecond)
	st := g.Store(f)
	if err := st.Set("k", []byte("new")); !errors.Is(err, ErrNoAnswer) {
		t.Fatalf("Set = %v", err)
	}
	if _, err := st.Get("k"); !errors.Is(err, ErrNoAnswer) { // its turn does not come
		t.Fatalf("Get = %v", err)
	}
	close(f.hang)
	g.limit = 10 * time.Second
	if v, err := st.Get("k"); err != nil || string(v) != "old" {
		t.Fatalf("afterwards: %q, %v", v, err)
	}
	if slices.Contains(f.seen(), "set k") {
		t.Error("written after Set had returned")
	}
}

// TestOneAccessAtATime: the switch is the process's, so accesses do not
// overlap, and none finds it the way another one needs it.
func TestOneAccessAtATime(t *testing.T) {
	f := newFakeStore("k", "v", "free", "v")
	f.locked["k"] = true
	f.user = func(string) bool { time.Sleep(time.Millisecond); return true }
	g := NewGateFor(f, time.Minute)
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Go(func() {
			switch st := g.Store(f); i % 4 {
			case 0:
				if _, err := st.Ask("k"); err != nil {
					t.Errorf("Ask = %v", err)
				}
			case 1:
				if _, err := st.Get("k"); !errors.Is(err, ErrLocked) {
					t.Errorf("Get = %v", err)
				}
			default:
				_, _ = st.Get("free")
				_ = st.Set("free", []byte("v"))
			}
		})
	}
	wg.Wait()
	if f.most != 1 {
		t.Errorf("%d accesses at the same time", f.most)
	}
	if n := strings.Count(strings.Join(f.seen(), ","), "prompt"); n != 10 {
		t.Errorf("%d prompts, want 10", n)
	}
}

// TestAskSet: a new entry that takes a prompt to be stored is ErrLocked
// everywhere but in AskSet, which writes over nothing the user keeps back.
func TestAskSet(t *testing.T) {
	f := newFakeStore()
	f.shut = true
	st := f.store()
	if _, err := st.Get("k"); !errors.Is(err, mygo.ErrSecretNotFound) {
		t.Errorf("Get = %v", err)
	}
	if err := st.Set("k", []byte("v")); !errors.Is(err, ErrLocked) {
		t.Errorf("Set = %v", err)
	}
	if err := st.Writable(); !errors.Is(err, ErrLocked) {
		t.Errorf("Writable = %v", err)
	}
	f.user = func(string) bool { return false }
	if err := st.AskSet("k", []byte("v")); !errors.Is(err, ErrLocked) || len(f.m) != 0 {
		t.Errorf("refused: %v, stored %v", err, f.m)
	}
	f.user = func(string) bool { return true }
	if err := st.AskSet("k", []byte("v")); err != nil || f.m["k"] != "v" {
		t.Errorf("allowed: %v, stored %v", err, f.m)
	}
	if err := st.Writable(); err != nil {
		t.Errorf("Writable afterwards = %v", err)
	}

	f = newFakeStore("k", "old")
	f.locked["k"] = true
	f.user = func(string) bool { return false }
	if err := f.store().AskSet("k", []byte("new")); !errors.Is(err, ErrLocked) || f.m["k"] != "old" || slices.Contains(f.seen(), "set k") {
		t.Errorf("an entry kept back: %v, stored %q, calls %v", err, f.m["k"], f.seen())
	}
}

// TestGateIsFreeAfterAnswer: whoever has the answer finds the gate free; the
// next access is not taken for one during the prompt.
func TestGateIsFreeAfterAnswer(t *testing.T) {
	f := newFakeStore("k", "v")
	st := f.store()
	free := func(after string) {
		st.g.mu.Lock()
		defer st.g.mu.Unlock()
		if st.g.held {
			t.Fatalf("held after %s", after)
		}
	}
	for range 20000 {
		if _, err := st.Ask("k"); err != nil {
			t.Fatal(err)
		}
		free("Ask")
		if _, err := st.Get("k"); err != nil {
			t.Fatal(err)
		}
		free("Get")
	}
}
