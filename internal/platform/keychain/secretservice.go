package keychain

import (
	"errors"
	"fmt"
)

// errNoService is a bus without a Secret Service: nothing prompts, and MyGo
// says that there is no store.
var errNoService = errors.New("secret service: none on the session bus")

// busError is the GError of a D-Bus call. The codes are those of
// gio/gioenums.h, which do not change.
func busError(domain string, code int32, message string) error {
	type gerror struct {
		domain string
		code   int32
	}
	const dbus, io = "g-dbus-error-quark", "g-io-error-quark"
	switch (gerror{domain, code}) {
	case gerror{dbus, 2}, gerror{dbus, 3}, gerror{dbus, 11}: // SERVICE_UNKNOWN, NAME_HAS_NO_OWNER, NO_SERVER
		return errNoService
	case gerror{io, 24}, // TIMED_OUT: the limit of the call (callLimit)
		gerror{dbus, 4}, gerror{dbus, 12}, gerror{dbus, 20}: // NO_REPLY, TIMEOUT, TIMED_OUT
		return fmt.Errorf("%w: secret service: %s", ErrNoAnswer, message)
	}
	return fmt.Errorf("secret service: %s", message)
}

// secretService is the Secret Service of Linux as far as looking at it goes:
// nothing here makes an implementation prompt, Search under the conditions of
// hidden. Collections are keyrings, by their D-Bus paths.
type secretService interface {
	Collections() ([]string, error)
	// Default is the collection new entries go into, "" when there is none.
	Default() (string, error)
	Locked(collection string) (bool, error)
	// Search reports whether there are entries of key that can be read, and
	// whether there are ones that are locked.
	Search(key string) (open, locked bool, err error)
	// OnlyOpen reports whether Search leaves out what is in a locked
	// collection, against the specification: KeePassXC.
	OnlyOpen() bool
}

// hidden reports whether an access to key would prompt, or could not tell a
// locked entry from one that is not there; and the locked collections that are
// to be unlocked for it. key is "" for storing any entry.
//
// KeePassXC prompts in Search itself while every database is locked
// (FdoSecrets/UnlockBeforeSearch, on by default), and finds nothing in a
// locked one. So the locks come first, which are plain properties.
func hidden(s secretService, key string, write bool) (bool, []string, error) {
	def, err := s.Default()
	if err != nil {
		return false, nil, err
	}
	defLocked := false
	if def != "" {
		if defLocked, err = s.Locked(def); err != nil {
			return false, nil, err
		}
	}
	unlock := func() []string {
		if defLocked {
			return []string{def}
		}
		return nil
	}
	if write && (def == "" || defLocked) {
		return true, unlock(), nil // storing would prompt to create or unlock it
	}
	if key == "" {
		return false, nil, nil
	}
	all, err := s.Collections()
	if err != nil {
		return false, nil, err
	}
	var closed []string
	for _, c := range all {
		locked, err := s.Locked(c)
		if err != nil {
			return false, nil, err
		}
		if locked {
			closed = append(closed, c)
		}
	}
	if len(all) == 0 {
		return s.OnlyOpen(), nil, nil // of KeePassXC: its databases are not open
	}
	if len(closed) == len(all) {
		if defLocked {
			return true, unlock(), nil
		}
		return true, closed, nil
	}
	open, locked, err := s.Search(key)
	switch {
	case err != nil:
		return false, nil, err
	case locked:
		return true, nil, nil // MyGo's read unlocks these
	case open:
		return false, nil, nil
	case defLocked:
		return true, unlock(), nil // where Lanflow puts its entries
	case len(closed) > 0 && s.OnlyOpen():
		return true, closed, nil
	}
	return false, nil, nil
}

// unhide has the user unlock, with unlock, what hides key. ErrLocked is a
// refusal: nothing may ask them again now.
func unhide(s secretService, key string, unlock func(collections []string) error) error {
	_, collections, err := hidden(s, key, false)
	if err != nil || len(collections) == 0 {
		return nil // what MyGo does next prompts, or has the error
	}
	if err := unlock(collections); err != nil {
		return err
	}
	if _, still, err := hidden(s, key, false); err == nil && len(still) > 0 {
		return ErrLocked
	}
	return nil
}
