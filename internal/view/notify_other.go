//go:build !android && !windows

package view

// The system's notifications are MyGo's but on Android (notify_android.go) and
// Windows (notify_windows.go).

func nativeShow(sysNote) (done bool, err error) { return false, nil }
func nativeRemove(string) (done bool)           { return false }
func nativeOnClick(func(id string))             {}
