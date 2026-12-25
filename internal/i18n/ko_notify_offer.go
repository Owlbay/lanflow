package i18n

// Korean of the line that offers notifications (internal/view/overview/notify.go).
func init() {
	register(KO, func() map[string]string {
		return map[string]string{
			"断线时通知你":            "연결이 끊기면 알림",
			"不开启时，只在应用内显示":      "켜지 않으면 앱 안에만 표시",
			"也会在通知栏显示连接状态和停止按钮": "알림 창에 연결 상태와 중지 버튼도 표시",
			"开启|通知":             "켜기",
			"开启通知":              "알림 켜기",
			"不再显示":              "다시 표시 안 함",
		}
	})
}
