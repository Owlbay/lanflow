package view

import (
	"lanflow/internal/app"
	"lanflow/internal/i18n"
)

// androidFiling is how Android files the notification n (notify_android.go):
// under 订阅与同步 or else 连接中断, as the switches of the settings have its
// notice, and what a locked screen shows of it. What is told of the connection
// has a title that is always the same; one about subscriptions, Wi-Fi rules
// and sync may name something of the user's.
func androidFiling(n sysNote) (subs bool, locked string) {
	switch app.PlaceOf(n.Key) {
	case app.PlaceSubs, app.PlaceSync:
		return true, i18n.T("订阅与同步需要处理")
	}
	return false, n.Title
}
