//go:build !android

package view

// The system's notifications are MyGo's but on Android (notify_android.go).

func nativeShow(sysNote) (done bool, err error) { return false, nil }
func nativeRemove(string) (done bool)           { return false }
func nativeOnClick(func(id string))             {}
