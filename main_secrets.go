package main

import (
	"errors"
	"log"
	"sync"

	"github.com/egoist/mygo"

	"lanflow/internal/app"
	"lanflow/internal/platform/keychain"
)

// The WebDAV password goes to the system's credential store through
// MyGo's Secrets module (the login Keychain on macOS, the Credential
// Manager on Windows). Package app only knows the SecretStore interface,
// so tests run without a keychain; where the system has no store the
// service falls back to an obfuscated 0600 file (app/backup.go).
//
// MyGo files the secrets under the app's identifier. Versions up to
// 0.1.9 shipped with the placeholder legacyIdentifier, so what they
// stored is moved to the current identifier the first time it is asked
// for (migratingSecrets).

// legacyIdentifier is the identifier of mygo.json up to version 0.1.9.
const legacyIdentifier = "com.example.lanflow"

// The system asks the user about a secret only in Ask and AskSet, which follow a click
// (internal/platform/keychain). A secret that it would ask about is
// app.ErrSecretLocked everywhere else.

// secretGate is for every store of this process.
var secretGate = keychain.NewGate()

// secretBackend is a store that prompts in Ask and AskSet alone
// (keychain.Store).
type secretBackend interface {
	Get(key string) ([]byte, error)
	Ask(key string) ([]byte, error)
	Set(key string, value []byte) error
	AskSet(key string, value []byte) error
	Writable() error
	Delete(key string) error
}

// migratingSecrets reads and writes cur, and falls back to old (nil: no
// older store) for keys cur does not have, moving them over.
type migratingSecrets struct {
	cur secretBackend
	old func() secretBackend
}

// askingSecrets is migratingSecrets where the system asks the user.
type askingSecrets struct{ migratingSecrets }

// Ask implements app.SecretAsker.
func (m askingSecrets) Ask(key string) ([]byte, error) { return m.read(key, secretBackend.Ask) }

// AskSet implements app.SecretAsker, for a key that is in neither store: an
// older value on its way over could come after it otherwise.
func (m askingSecrets) AskSet(key string, value []byte) error {
	return secretError(key, m.cur.AskSet(key, value))
}

// Writable implements app.SecretAsker.
func (m askingSecrets) Writable() error { return secretError("", m.cur.Writable()) }

// migrateMu keeps a move out of the old store apart from a Set or Delete
// of the same key: without it a Get that has read the old value could
// write it over a value stored meanwhile. It is not held while the user is
// asked.
var migrateMu sync.Mutex

func (m migratingSecrets) legacy() secretBackend {
	if m.old == nil {
		return nil
	}
	return m.old()
}

func (m migratingSecrets) Get(key string) ([]byte, error) { return m.read(key, secretBackend.Get) }

// read is Get, or Ask, by get.
func (m migratingSecrets) read(key string, get func(secretBackend, string) ([]byte, error)) ([]byte, error) {
	v, err := get(m.cur, key)
	if err == nil {
		return v, nil
	}
	if !errors.Is(err, mygo.ErrSecretNotFound) {
		return nil, secretError(key, err)
	}
	old := m.legacy()
	if old == nil {
		return nil, app.ErrSecretNotFound
	}
	v, oerr := get(old, key)
	migrateMu.Lock()
	defer migrateMu.Unlock()
	if v, err := m.cur.Get(key); err == nil { // stored while this waited
		return v, nil
	}
	if errors.Is(oerr, mygo.ErrSecretNotFound) || errors.Is(oerr, errors.ErrUnsupported) {
		return nil, app.ErrSecretNotFound
	}
	if oerr != nil {
		// The secret may well be there (the system does not give it to a
		// build with another signature unless the user allows it): that is
		// a failure to read, which the caller reports and tries again, not
		// a secret that was never stored.
		return nil, secretError(key, oerr)
	}
	if _, err := old.Get(key); errors.Is(err, mygo.ErrSecretNotFound) {
		return nil, app.ErrSecretNotFound // removed while this waited
	}
	// The old copy goes only once the new one is in place, so that a
	// failure here costs nothing: the next Get migrates again.
	if serr := m.cur.Set(key, v); serr != nil {
		log.Printf("lanflow: move %q to the new credential store: %v", key, serr)
		return v, nil
	}
	if derr := old.Delete(key); derr != nil && !errors.Is(derr, mygo.ErrSecretNotFound) {
		log.Printf("lanflow: remove %q from the old credential store: %v", key, derr)
	}
	return v, nil
}

// secretError is err as package app knows it; what the system said goes to
// the log.
func secretError(key string, err error) error {
	if errors.Is(err, keychain.ErrLocked) {
		log.Printf("lanflow: secret %q: %v", key, err)
		return app.ErrSecretLocked
	}
	return err
}

func (m migratingSecrets) Set(key string, value []byte) error {
	migrateMu.Lock()
	defer migrateMu.Unlock()
	if err := m.cur.Set(key, value); err != nil {
		return secretError(key, err)
	}
	// An old copy that cannot be read stays: nobody knows what it is. Get
	// no longer looks at it, and Delete removes it.
	if old := m.legacy(); old != nil {
		if _, err := old.Get(key); err == nil {
			m.dropLegacy(key)
		}
	}
	return nil
}

// Delete removes the key from both stores: a copy left in the old one
// would come back at the next Get.
func (m migratingSecrets) Delete(key string) error {
	migrateMu.Lock()
	defer migrateMu.Unlock()
	err := m.cur.Delete(key)
	m.dropLegacy(key)
	if errors.Is(err, mygo.ErrSecretNotFound) {
		return app.ErrSecretNotFound
	}
	return secretError(key, err)
}

func (m migratingSecrets) dropLegacy(key string) {
	old := m.legacy()
	if old == nil {
		return
	}
	if err := old.Delete(key); err != nil && !errors.Is(err, mygo.ErrSecretNotFound) && !errors.Is(err, errors.ErrUnsupported) {
		log.Printf("lanflow: remove %q from the old credential store: %v", key, err)
	}
}

// legacySecrets is the store of the versions with legacyIdentifier. Only
// a packaged app has one: development builds file their secrets under
// "<identifier>.dev" or the app's name, which no release ever used.
func legacySecrets() secretBackend {
	if !mygo.App.IsPackaged() {
		return nil
	}
	return secretGate.Store(mygo.Secrets.Service(legacyIdentifier))
}

func init() {
	m := migratingSecrets{cur: secretGate.Store(mygo.Secrets), old: legacySecrets}
	app.Secrets = m
	if keychain.Prompts {
		app.Secrets = askingSecrets{m}
	}
}
