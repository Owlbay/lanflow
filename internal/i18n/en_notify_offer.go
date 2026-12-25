package i18n

// English of the line that offers notifications (internal/view/overview/notify.go).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			"断线时通知你":            "Get notified if the connection drops",
			"不开启时，只在应用内显示":      "Otherwise it only shows in the app",
			"也会在通知栏显示连接状态和停止按钮": "Also shows the connection status and a Stop button",
			"开启|通知":             "Turn On",
			"开启通知":              "Turn On Notifications",
			"不再显示":              "Don't show again",
		}
	})
}
