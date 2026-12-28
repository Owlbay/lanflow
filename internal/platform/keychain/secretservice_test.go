package keychain

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// fakeService is a Secret Service. searches counts the prompts a Search of
// KeePassXC would make: with every database locked it asks the user.
type fakeService struct {
	collections []string
	def         string
	locked      map[string]bool
	entry       string // the collection key is in, "" for none
	keepass     bool
	err         error
	searches    int
	prompts     int
}

func (f *fakeService) Collections() ([]string, error) { return f.collections, f.err }
func (f *fakeService) Default() (string, error)       { return f.def, f.err }
func (f *fakeService) Locked(c string) (bool, error)  { return f.locked[c], nil }
func (f *fakeService) OnlyOpen() bool                 { return f.keepass }
func (f *fakeService) Search(string) (bool, bool, error) {
	f.searches++
	if f.keepass && !slices.ContainsFunc(f.collections, func(c string) bool { return !f.locked[c] }) {
		f.prompts++
	}
	switch {
	case f.entry == "":
		return false, false, nil
	case f.locked[f.entry]:
		return false, !f.keepass, nil
	}
	return true, false, nil
}

// TestHidden: what a quiet access may do on Linux. Looking makes no prompt,
// and an entry that may be in a locked keyring is not one that is missing.
func TestHidden(t *testing.T) {
	const login, session, other = "/login", "/session", "/other"
	lock := func(c ...string) map[string]bool {
		m := map[string]bool{}
		for _, c := range c {
			m[c] = true
		}
		return m
	}
	for name, c := range map[string]struct {
		s      fakeService
		read   bool // an access that reads would prompt
		write  bool
		unlock []string // for reading
	}{
		"open, entry": {s: fakeService{collections: []string{login, session}, def: login, entry: login}},
		"open, none":  {s: fakeService{collections: []string{login, session}, def: login}},
		"entry locked": {s: fakeService{collections: []string{login, session}, def: login, entry: login, locked: lock(login)},
			read: true, write: true},
		"default locked, nothing found": {s: fakeService{collections: []string{login, session}, def: login, locked: lock(login)},
			read: true, write: true, unlock: []string{login}},
		"no default":        {s: fakeService{collections: []string{session}}, write: true},
		"nothing at all":    {s: fakeService{}, write: true},
		"another is locked": {s: fakeService{collections: []string{login, other}, def: login, locked: lock(other)}},
		"KeePassXC, locked": {s: fakeService{keepass: true, collections: []string{login}, def: login, entry: login, locked: lock(login)},
			read: true, write: true, unlock: []string{login}},
		"KeePassXC, locked, no default": {s: fakeService{keepass: true, collections: []string{login, other}, entry: login, locked: lock(login, other)},
			read: true, write: true, unlock: []string{login, other}},
		"KeePassXC, no database": {s: fakeService{keepass: true}, read: true, write: true},
		"KeePassXC, in the locked one": {s: fakeService{keepass: true, collections: []string{login, other}, def: login, entry: other, locked: lock(other)},
			read: true, write: true, unlock: []string{other}},
		"KeePassXC, open": {s: fakeService{keepass: true, collections: []string{login}, def: login, entry: login}},
	} {
		t.Run(name, func(t *testing.T) {
			s := &c.s
			for _, write := range []bool{false, true} {
				want := c.read
				if write {
					want = c.write
				}
				if got, _, err := hidden(s, "k", write); err != nil || got != want {
					t.Errorf("write %v: hidden = %v, %v, want %v", write, got, err, want)
				}
			}
			wantStore := s.def == "" || s.locked[s.def]
			if got, _, err := hidden(s, "", true); err != nil || got != wantStore {
				t.Errorf("storing: hidden = %v, %v, want %v", got, err, wantStore)
			}
			if s.prompts != 0 {
				t.Errorf("%d prompts", s.prompts)
			}

			// upon a click
			var asked []string
			refused := unhide(s, "k", func(c []string) error { asked = c; return nil })
			if !slices.Equal(asked, c.unlock) || errors.Is(refused, ErrLocked) != (len(c.unlock) > 0) {
				t.Errorf("refused: %v, asked for %v, want %v", refused, asked, c.unlock)
			}
			if err := unhide(s, "k", func(c []string) error {
				for _, c := range c {
					delete(s.locked, c)
				}
				return nil
			}); err != nil {
				t.Errorf("allowed: %v", err)
			}
			if s.prompts != 0 {
				t.Errorf("%d prompts besides", s.prompts)
			}
		})
	}
	boom := errors.New("bus")
	if _, _, err := hidden(&fakeService{err: boom}, "k", false); !errors.Is(err, boom) {
		t.Errorf("error = %v", err)
	}
}

// TestBusError: a D-Bus call that ran out of time is no answer, whoever gave
// up, and a bus without the service has nothing that could prompt.
func TestBusError(t *testing.T) {
	const dbus, io = "g-dbus-error-quark", "g-io-error-quark"
	for _, c := range []struct {
		domain string
		code   int32
		want   error // nil: an error like any other
	}{
		{io, 24, ErrNoAnswer}, {dbus, 4, ErrNoAnswer}, {dbus, 12, ErrNoAnswer}, {dbus, 20, ErrNoAnswer},
		{dbus, 2, errNoService}, {dbus, 3, errNoService}, {dbus, 11, errNoService},
		{dbus, 24, nil}, {io, 4, nil}, {io, 2, nil}, {dbus, 9, nil}, {"", 24, nil},
	} {
		err := busError(c.domain, c.code, "what it said")
		for _, is := range []error{ErrNoAnswer, errNoService} {
			if errors.Is(err, is) != (c.want == is) {
				t.Errorf("%s %d = %v", c.domain, c.code, err)
			}
		}
		if c.want != errNoService && !strings.Contains(err.Error(), "what it said") {
			t.Errorf("%s %d = %v", c.domain, c.code, err)
		}
	}
}
