//go:build darwin && !ios

package keychain

import (
	"fmt"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// Prompts reports whether this system asks the user about the store.
const Prompts = true

// system is macOS. kSecUseAuthenticationUIFail does not keep the login
// Keychain from prompting; this switch of the process does. It is deprecated,
// and there is no other.
type system struct{}

type securityAPI struct{ setInteraction, getStatus uintptr }

var security = sync.OnceValues(func() (s securityAPI, err error) {
	lib, err := purego.Dlopen("/System/Library/Frameworks/Security.framework/Security", purego.RTLD_GLOBAL|purego.RTLD_NOW)
	if err != nil {
		return s, err
	}
	if s.setInteraction, err = purego.Dlsym(lib, "SecKeychainSetUserInteractionAllowed"); err != nil {
		return s, err
	}
	s.getStatus, err = purego.Dlsym(lib, "SecKeychainGetStatus")
	return s, err
})

func allowInteraction(allowed bool) error {
	s, err := security()
	if err != nil {
		return fmt.Errorf("keychain: %w", err)
	}
	var arg uintptr
	if allowed {
		arg = 1
	}
	if r, _, _ := purego.SyscallN(s.setInteraction, arg); int32(uint32(r)) != 0 {
		return fmt.Errorf("keychain: allow interaction %v: status %d", allowed, int32(uint32(r)))
	}
	return nil
}

// defaultLocked reports whether the default keychain, which new entries go
// into, is locked. When the system does not tell, storing one will.
func defaultLocked() bool {
	s, err := security()
	if err != nil {
		return false
	}
	var status uint32
	r, _, _ := purego.SyscallN(s.getStatus, 0, uintptr(unsafe.Pointer(&status)))
	return int32(uint32(r)) == 0 && status&1 == 0 // kSecUnlockStateStatus
}

func (system) Quiet(_ string, write bool) (func(), error) {
	if err := allowInteraction(false); err != nil {
		return nil, err // it might prompt: not read at all
	}
	// Should this fail, the next Loud tries again, and says so.
	end := func() { _ = allowInteraction(true) }
	if write && defaultLocked() {
		end()
		return nil, ErrLocked
	}
	return end, nil
}

func (system) Loud(string) error { return allowInteraction(true) }
