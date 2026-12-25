package main

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"lanflow/internal/app"
	"lanflow/internal/capture/ca"
	"lanflow/internal/platform/keychain"
)

// askedSecrets is a credential store in memory whose system asks the user
// about the keys in locked. Nothing here gets to the keychain of this computer.
type askedSecrets struct {
	memSecrets
	locked  map[string]bool
	always  bool // the user's answer lasts
	allow   bool
	loud    bool
	shut    bool // the keychain is locked: storing a new entry has the user asked
	prompts []string
	sets    []string
	deletes []string
	during  func() // while the prompt is on the screen
	then    func() // when it was answered and the value is read
}

func newAskedSecrets(locked bool, kv ...string) *askedSecrets {
	s := &askedSecrets{memSecrets: *newMemSecrets(kv...), locked: map[string]bool{}}
	for i := 0; locked && i < len(kv); i += 2 {
		s.locked[kv[i]] = true
	}
	return s
}

func (s *askedSecrets) Quiet(_ string, write bool) (func(), error) {
	if s.shut && write {
		return nil, keychain.ErrLocked
	}
	s.loud = false
	return func() {}, nil
}
func (s *askedSecrets) Loud(string) error { s.loud = true; return nil }

func (s *askedSecrets) Get(key string) ([]byte, error) {
	if s.locked[key] {
		if !s.loud {
			return nil, errors.New("keychain: read: denied (OSStatus -25293)")
		}
		s.prompts = append(s.prompts, key)
		if s.during != nil {
			s.during()
		}
		if !s.allow {
			return nil, errors.New("keychain: read: canceled (OSStatus -128)")
		}
		s.locked[key] = !s.always
		if s.then != nil {
			defer s.then()
		}
	}
	return s.memSecrets.Get(key)
}

func (s *askedSecrets) Set(key string, value []byte) error {
	if s.shut {
		if !s.loud || !s.allow {
			return errors.New("canceled")
		}
		s.shut = false
	}
	s.sets = append(s.sets, key)
	return s.memSecrets.Set(key, value)
}

func (s *askedSecrets) Delete(key string) error {
	s.deletes = append(s.deletes, key)
	return s.memSecrets.Delete(key)
}

func (s *askedSecrets) store() secretBackend { return keychain.NewGateFor(s, 5*time.Second).Store(s) }

func asking(cur, old *askedSecrets) askingSecrets {
	return askingSecrets{migratingSecrets{cur: cur.store(), old: old.store}}
}

// Without a click an entry of the new or the old store that the system asks
// about is app.ErrSecretLocked: not read, not missing, not written over.
func TestSecretsLockedAreLeftAlone(t *testing.T) {
	for name, m := range map[string]struct{ cur, old *askedSecrets }{
		"current": {newAskedSecrets(true, "k", "v"), newAskedSecrets(false)},
		"legacy":  {newAskedSecrets(false), newAskedSecrets(true, "k", "v")},
	} {
		st := asking(m.cur, m.old)
		if _, err := st.Get("k"); !errors.Is(err, app.ErrSecretLocked) || errors.Is(err, app.ErrSecretNotFound) {
			t.Errorf("%s: Get = %v", name, err)
		}
		if n := len(m.cur.prompts) + len(m.old.prompts); n != 0 {
			t.Errorf("%s: %d prompts", name, n)
		}
		if n := len(m.cur.sets) + len(m.old.sets) + len(m.cur.deletes) + len(m.old.deletes); n != 0 {
			t.Errorf("%s: something was written", name)
		}
	}
	cur, old := newAskedSecrets(true, "k", "v"), newAskedSecrets(false)
	if err := asking(cur, old).Set("k", []byte("new")); !errors.Is(err, app.ErrSecretLocked) || len(cur.sets) != 0 {
		t.Errorf("Set = %v, writes %v", err, cur.sets)
	}
	// A new value goes beside an old copy that nobody can read.
	cur, old = newAskedSecrets(false), newAskedSecrets(true, "k", "v")
	if err := asking(cur, old).Set("k", []byte("new")); err != nil || string(old.m["k"]) != "v" || len(old.deletes) != 0 {
		t.Errorf("Set = %v, the old copy is %q", err, old.m["k"])
	}
	if v, err := asking(cur, old).Get("k"); err != nil || string(v) != "new" {
		t.Errorf("Get = %q, %v", v, err)
	}
}

// Ask prompts once, also when the entry is still in the old store, and moves
// it from there.
func TestSecretsAsk(t *testing.T) {
	for _, always := range []bool{true, false} {
		cur, old := newAskedSecrets(false), newAskedSecrets(true, "k", "v")
		old.allow, old.always = true, always
		st := asking(cur, old)
		if v, err := st.Ask("k"); err != nil || string(v) != "v" {
			t.Fatalf("Ask = %q, %v", v, err)
		}
		if !slices.Equal(old.prompts, []string{"k"}) || len(cur.prompts) != 0 {
			t.Errorf("prompts = %v, %v", cur.prompts, old.prompts)
		}
		if v, err := st.Get("k"); err != nil || string(v) != "v" { // its own from now on
			t.Errorf("Get afterwards = %q, %v", v, err)
		}
	}
	cur, old := newAskedSecrets(false), newAskedSecrets(true, "k", "v")
	if _, err := asking(cur, old).Ask("k"); !errors.Is(err, app.ErrSecretLocked) {
		t.Errorf("refused: %v", err)
	}
	if len(cur.sets) != 0 || len(old.deletes) != 0 {
		t.Errorf("a refusal changed something: %v, %v", cur.sets, old.deletes)
	}
	if _, err := asking(cur, old).Ask("none"); !errors.Is(err, app.ErrSecretNotFound) {
		t.Errorf("missing: %v", err)
	}
}

// AskSet stores the first entry where that takes a prompt. Set and Writable
// say so, and do not prompt.
func TestSecretsAskSet(t *testing.T) {
	cur, old := newAskedSecrets(false), newAskedSecrets(false)
	cur.shut = true
	st := asking(cur, old)
	if err := st.Set("k", []byte("v")); !errors.Is(err, app.ErrSecretLocked) {
		t.Errorf("Set = %v", err)
	}
	if err := st.Writable(); !errors.Is(err, app.ErrSecretLocked) {
		t.Errorf("Writable = %v", err)
	}
	if err := st.AskSet("k", []byte("v")); !errors.Is(err, app.ErrSecretLocked) || len(cur.m) != 0 {
		t.Errorf("refused: %v, stored %v", err, cur.m)
	}
	cur.allow = true
	if err := st.AskSet("k", []byte("v")); err != nil || string(cur.m["k"]) != "v" {
		t.Errorf("allowed: %v, stored %v", err, cur.m)
	}
	if err := st.Writable(); err != nil {
		t.Errorf("Writable afterwards = %v", err)
	}
	if _, ok := any(st).(app.SecretAsker); !ok {
		t.Error("no app.SecretAsker")
	}
}

// What is stored or removed while the prompt is there wins over the old value.
// (The two stores have a gate each here; with one, as in Lanflow, Set is
// refused during the prompt, and can come between it and the move.)
func TestSecretsChangedDuringPrompt(t *testing.T) {
	cur, old := newAskedSecrets(false), newAskedSecrets(true, "k", "v")
	old.allow, old.always = true, true
	st := asking(cur, old)
	old.during = func() {
		done := make(chan error)
		go func() { done <- st.Set("k", []byte("new")) }() // not held up by the prompt
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(10 * time.Second):
			t.Error("Set waits for the prompt")
		}
	}
	if v, err := st.Ask("k"); err != nil || string(v) != "new" {
		t.Errorf("Ask = %q, %v", v, err)
	}
	if v := cur.m["k"]; string(v) != "new" {
		t.Errorf("stored %q", v)
	}

	cur, old = newAskedSecrets(false), newAskedSecrets(true, "k", "v")
	old.allow, old.always = true, true
	old.then = func() { delete(old.m, "k") }
	st = asking(cur, old)
	if _, err := st.Ask("k"); !errors.Is(err, app.ErrSecretNotFound) || len(cur.sets) != 0 {
		t.Errorf("removed meanwhile: %v, writes %v", err, cur.sets)
	}
}

// The key of the capture root: read without a prompt when that works, never
// taken for missing, and never written over while it cannot be read.
func TestCaptureSecretsLocked(t *testing.T) {
	st := newAskedSecrets(true, "k", "v")
	c := captureSecrets{st.store()}
	if _, err := c.Get("k"); err == nil || errors.Is(err, ca.ErrNoKey) || len(st.prompts) != 1 {
		t.Errorf("refused: %v, %d prompts", err, len(st.prompts))
	}
	if err := c.Set("k", []byte("new")); err == nil || len(st.sets) != 0 {
		t.Errorf("Set = %v, writes %v", err, st.sets)
	}
	st.allow, st.always = true, true
	for range 2 {
		if v, err := c.Get("k"); err != nil || string(v) != "v" {
			t.Errorf("allowed: %q, %v", v, err)
		}
	}
	if len(st.prompts) != 3 {
		t.Errorf("%d prompts, want 3: the second read needs none", len(st.prompts))
	}
	if _, err := c.Get("none"); !errors.Is(err, ca.ErrNoKey) {
		t.Errorf("missing: %v", err)
	}
	// A keychain that is locked, with no key yet: storing it has them asked.
	st = newAskedSecrets(false)
	st.shut = true
	c = captureSecrets{st.store()}
	if err := c.Set("k", []byte("v")); err == nil || len(st.m) != 0 {
		t.Errorf("refused: %v, stored %v", err, st.m)
	}
	st.allow = true
	if err := c.Set("k", []byte("v")); err != nil || string(st.m["k"]) != "v" {
		t.Errorf("allowed: %v, stored %v", err, st.m)
	}
	if err := c.Delete("none"); err != nil && !errors.Is(err, mygo.ErrSecretNotFound) {
		t.Error(err)
	}
}
