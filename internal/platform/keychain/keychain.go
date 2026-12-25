// Package keychain keeps the system from asking the user about the
// credential store (the login Keychain on macOS, the Secret Service on Linux)
// unless the user has just clicked for it
// (specs/permission-on-use/spec.md §3.1).
//
// Get, Set, Delete and Writable never prompt: what the system would ask about
// is ErrLocked. Only Ask and AskSet prompt. An entry that is there and cannot
// be read is ErrLocked, never "not found", and is not written over.
package keychain

import (
	"errors"
	"regexp"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
)

var (
	// ErrLocked is that the entry may be there, but the user has not let
	// Lanflow read it, or not now: a prompt could change that (Ask).
	ErrLocked = errors.New("keychain: not readable without asking the user")
	// ErrNoAnswer is that the system did not answer in time. Whether the
	// entry is there is not known.
	ErrNoAnswer = errors.New("keychain: no answer from the system")
)

// Backend is a credential store as MyGo has it: Get of an entry that is not
// there is mygo.ErrSecretNotFound. It may prompt.
type Backend interface {
	Get(key string) ([]byte, error)
	Set(key string, value []byte) error
	Delete(key string) error
}

// System is what keeps the store of this system from prompting. The Gate
// calls it for one access at a time.
type System interface {
	// Quiet keeps the store from prompting about key until end. It fails
	// when it cannot, with ErrLocked when the store would prompt, or would
	// not say that key is there. With write that is also about storing an
	// entry; key is then "" when it is about any.
	Quiet(key string, write bool) (end func(), err error)
	// Loud lets it prompt, and unlocks, which prompts, what hides key.
	Loud(key string) error
}

// quietLimit is how long an access that does not prompt waits for its turn
// and for the system together. The first one is part of the start of Lanflow.
const quietLimit = 3 * time.Second

// Gate lets one access at a time through to the store. On macOS prompting is
// switched off for the whole process, so all Stores of a process share one.
// While the user has a prompt of Ask in front of them, the others do not
// wait: they get ErrLocked.
type Gate struct {
	sys   System
	limit time.Duration

	mu           sync.Mutex
	held, asking bool
	changed      chan struct{} // closed when held ends, nil while nobody waits
}

// NewGate returns the gate of this process, for the system it runs on.
func NewGate() *Gate { return NewGateFor(system{}, quietLimit) }

// NewGateFor is NewGate for another system, for tests: with fake Backends
// nothing gets to the credential store of this one.
func NewGateFor(sys System, limit time.Duration) *Gate { return &Gate{sys: sys, limit: limit} }

// enter waits for the turn of an access, until the time is up.
func (g *Gate) enter(asking bool, until <-chan time.Time) error {
	g.mu.Lock()
	for {
		if !g.held {
			g.held, g.asking = true, asking
			g.mu.Unlock()
			return nil
		}
		if g.asking && !asking {
			g.mu.Unlock()
			return ErrLocked
		}
		if g.changed == nil {
			g.changed = make(chan struct{})
		}
		changed := g.changed
		g.mu.Unlock()
		select {
		case <-changed:
		case <-until:
			return ErrNoAnswer
		}
		g.mu.Lock()
	}
}

func (g *Gate) leave() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.held, g.asking = false, false
	if g.changed != nil {
		close(g.changed)
		g.changed = nil
	}
}

// Store is a Backend behind a Gate.
type Store struct {
	b Backend
	g *Gate
}

func (g *Gate) Store(b Backend) *Store { return &Store{b, g} }

type answer struct {
	value []byte
	err   error
}

// quiet runs fn while the store cannot prompt about key. When the system does
// not answer in time the caller goes on without it; fn has the gate until it
// ends, and learns from late that nobody waits for it any more.
func (s *Store) quiet(key string, write bool, fn func(late *atomic.Bool) ([]byte, error)) ([]byte, error) {
	g := s.g
	limit := time.NewTimer(g.limit)
	defer limit.Stop()
	if err := g.enter(false, limit.C); err != nil {
		return nil, err
	}
	var late atomic.Bool
	ch := g.run(func() ([]byte, error) {
		end, err := g.sys.Quiet(key, write)
		if err != nil {
			return nil, err
		}
		defer end()
		return fn(&late)
	})
	select {
	case a := <-ch:
		return a.value, a.err
	case <-limit.C:
		late.Store(true)
		return nil, ErrNoAnswer
	}
}

// loud runs fn while the store can prompt about key.
func (s *Store) loud(key string, fn func() ([]byte, error)) ([]byte, error) {
	g := s.g
	if err := g.enter(true, nil); err != nil {
		return nil, err
	}
	a := <-g.run(func() ([]byte, error) {
		if err := g.sys.Loud(key); err != nil {
			return nil, err
		}
		return fn()
	})
	return a.value, a.err
}

// run does fn, whose turn it is, on its own goroutine: called on the main
// thread MyGo would run the event loop meanwhile. The answer comes when the
// gate is free again, so that the caller's next access finds it so.
func (g *Gate) run(fn func() ([]byte, error)) <-chan answer {
	ch := make(chan answer, 1)
	go func() {
		v, err := fn()
		g.leave()
		ch <- answer{v, classify(err)}
	}()
	return ch
}

// Get reads key without a prompt.
func (s *Store) Get(key string) ([]byte, error) {
	return s.quiet(key, false, func(*atomic.Bool) ([]byte, error) { return s.b.Get(key) })
}

// Set writes key without a prompt. An entry that cannot be read stays as it
// is, and the error says why: nobody knows what would be lost.
func (s *Store) Set(key string, value []byte) error {
	_, err := s.quiet(key, true, func(late *atomic.Bool) ([]byte, error) {
		if _, err := s.b.Get(key); err != nil && !errors.Is(err, mygo.ErrSecretNotFound) {
			return nil, err
		}
		if late.Load() {
			return nil, ErrNoAnswer
		}
		return nil, s.b.Set(key, value)
	})
	return err
}

// Delete removes key without a prompt.
func (s *Store) Delete(key string) error {
	_, err := s.quiet(key, false, func(*atomic.Bool) ([]byte, error) { return nil, s.b.Delete(key) })
	return err
}

// Writable is ErrLocked while storing any new entry would prompt: the
// keychain is locked, or there is none yet. It stores nothing.
func (s *Store) Writable() error {
	_, err := s.quiet("", true, func(*atomic.Bool) ([]byte, error) { return nil, nil })
	return err
}

// Ask reads key and lets the system prompt for it: only upon a click of the
// user. It takes as long as they do. ErrLocked is a refusal.
func (s *Store) Ask(key string) ([]byte, error) {
	return s.loud(key, func() ([]byte, error) { return s.askGet(key) })
}

// AskSet is Set as Ask is Get. An entry the user does not let Lanflow read
// stays as it is.
func (s *Store) AskSet(key string, value []byte) error {
	_, err := s.loud(key, func() ([]byte, error) {
		if _, err := s.askGet(key); err != nil && !errors.Is(err, mygo.ErrSecretNotFound) {
			return nil, err
		}
		if err := s.g.sys.Loud(key); err != nil { // askGet may have looked quietly
			return nil, err
		}
		err := s.b.Set(key, value)
		if err != nil && errors.Is(s.look(key, true), ErrLocked) {
			err = lockedError{err} // libsecret has no code for a refusal
		}
		return nil, err
	})
	return err
}

// askGet is Get of the Backend, which may prompt.
func (s *Store) askGet(key string) ([]byte, error) {
	v, err := s.b.Get(key)
	if errors.Is(err, mygo.ErrSecretNotFound) {
		// libsecret says so too when the user closed the prompt.
		if lerr := s.look(key, false); lerr != nil {
			err = lerr
		}
	}
	return v, err
}

// look is why the store could not be used without a prompt now.
func (s *Store) look(key string, write bool) error {
	end, err := s.g.sys.Quiet(key, write)
	if err == nil {
		end()
	}
	return err
}

var osStatus = regexp.MustCompile(`\(OSStatus (-?\d+)\)$`)

// classify makes ErrLocked of the refusals of macOS, which MyGo gives as
// text. An error it does not know stays an error, and never "not found".
func classify(err error) error {
	if err == nil {
		return nil
	}
	m := osStatus.FindStringSubmatch(err.Error())
	if m == nil {
		return err
	}
	switch n, _ := strconv.Atoi(m[1]); n {
	case -25293, // errSecAuthFailed: there, and not for this program
		-25308, // errSecInteractionNotAllowed: the keychain is locked
		-25315, // errSecInteractionRequired
		-128:   // errSecUserCanceled
		return lockedError{err}
	}
	return err
}

// lockedError is ErrLocked with what the system said.
type lockedError struct{ err error }

func (e lockedError) Error() string   { return e.err.Error() }
func (e lockedError) Unwrap() []error { return []error{ErrLocked, e.err} }
