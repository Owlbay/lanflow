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

			// internal/view/settings/notify.go
			"系统通知": "System Notifications",
			"连接中断": "Connection Lost",
			"内核、系统代理或 TUN 停了，需要你处理时": "When the core, system proxy or TUN stops and needs you",
			"VPN 断开，需要你处理时":          "When the VPN disconnects and needs you",
			"订阅与同步":                  "Subscriptions and Sync",
			"连续 24 小时更新不了，或需要你确认时":   "When updates fail for 24 hours, or something needs your confirmation",
			"Agent 请求授权":             "Agent Requests",
			"1 分钟内没有回答会自动拒绝":         "Rejected automatically if not answered within 1 minute",
			"已在系统中关闭":                "Turned off in system settings",
		}
	})
}
