//go:build !(darwin && !ios) && !(linux && !android && (amd64 || arm64))

package keychain

// Prompts reports whether this system asks the user about the store.
const Prompts = false

// system is one whose store never prompts.
type system struct{}

func (system) Quiet(string, bool) (func(), error) { return func() {}, nil }
func (system) Loud(string) error                  { return nil }
