package main

import (
	"errors"
	"os"

	"github.com/egoist/mygo"

	"lanflow/internal/capture/agent"
	"lanflow/internal/capture/ca"
	"lanflow/internal/platform/keychain"
)

// `lanflow capture-agent`: the HTTPS decryption process the window starts
// (docs/capture.md §5.1). The root's private key exists only here: in the
// login Keychain (MyGo Secrets) on macOS, as a non-exportable CNG key on
// Windows (internal/capture/ca).

// captureSecretService keeps the capture root's key apart from the app's
// other secrets and independent of how the binary was started.
const captureSecretService = "Lanflow Capture CA"

// captureSecrets is the store of the key.
type captureSecrets struct{ st secretBackend }

// Get has the system ask the user when there is no other way to the key: the
// process is started for that. A refusal is keychain.ErrLocked, not ErrNoKey,
// which would have the root made anew.
func (c captureSecrets) Get(key string) ([]byte, error) {
	v, err := c.st.Get(key)
	if errors.Is(err, keychain.ErrLocked) {
		v, err = c.st.Ask(key)
	}
	if errors.Is(err, mygo.ErrSecretNotFound) {
		return nil, ca.ErrNoKey
	}
	return v, err
}

// Set has the user asked, too, where storing takes that: a locked keychain.
func (c captureSecrets) Set(key string, value []byte) error {
	err := c.st.Set(key, value)
	if errors.Is(err, keychain.ErrLocked) {
		err = c.st.AskSet(key, value)
	}
	return err
}

func (c captureSecrets) Delete(key string) error {
	err := c.st.Delete(key)
	if errors.Is(err, mygo.ErrSecretNotFound) {
		return nil
	}
	return err
}

func captureAgentMain() int {
	st := secretGate.Store(mygo.Secrets.Service(captureSecretService))
	return agent.Main(os.Stdin, os.Stdout, ca.SystemKeys(captureSecrets{st}))
}
