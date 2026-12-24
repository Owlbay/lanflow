//go:build !android

package view

// nativeNotify is Android's (notify_android.go): elsewhere MyGo shows the
// system's notifications.
func nativeNotify(string, string, func()) bool { return false }
