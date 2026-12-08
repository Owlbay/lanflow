//go:build ios || android || !mygo_noinspector

package env

// PhoneUI enables mobile/phone UI branches. It is true on iOS, Android, and in
// dev/test builds, and false in production desktop builds (mygo_noinspector)
// so the Go compiler and linker dead-code-eliminate phone-only views.
const PhoneUI = true
