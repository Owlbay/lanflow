//go:build !ios && !android && mygo_noinspector

package env

// PhoneUI is false in production desktop builds so phone-only UI code and
// mygo/ui/mobile are dead-code-eliminated by the compiler and linker.
const PhoneUI = false
