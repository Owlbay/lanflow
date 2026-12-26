package view

import (
	"sync"

	"lanflow/internal/platform/tunnel/android"
)

// Android's notifications are Lanflow's own (LanflowNotices.kt): MyGo's take
// the app's icon, which the status bar fills into a solid block, know one
// channel, and ask for the permission when it is missing. So none is left to
// MyGo, whatever comes of it here.

var noticeHost = sync.OnceValues(android.NewVPN)

// nativeShow gives n to the system. n.Click is not for Android: only the
// desktop shows notifications without a Key.
func nativeShow(n sysNote) (done bool, err error) {
	host, err := noticeHost()
	if err != nil {
		return true, err
	}
	channel := android.ChannelConn
	subs, locked := androidFiling(n)
	if subs {
		channel = android.ChannelSubs
	}
	return true, host.Notify(android.Notice{Key: n.Key, Channel: channel, Title: n.Title, Body: n.Body, Locked: locked, Silent: n.Silent})
}

// nativeRemove takes away the notification key, one of an earlier run too.
func nativeRemove(key string) (done bool) {
	if host, err := noticeHost(); err == nil {
		_ = host.RemoveNotice(key)
	}
	return true
}

// nativeOnClick has nothing to do: MyGo's Activity hands the key that a tapped
// notification opens it with to mygo.App.OnNotificationClick, also when the tap
// starts the app (TestTapReachesMyGo).
func nativeOnClick(func(id string)) {}
