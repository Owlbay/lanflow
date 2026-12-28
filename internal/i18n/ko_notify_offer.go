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

			// internal/view/settings/notify.go
			"系统通知": "시스템 알림",
			"连接中断": "연결 끊김",
			"内核、系统代理或 TUN 停了，需要你处理时": "코어, 시스템 프록시 또는 TUN이 멈춰 확인이 필요할 때",
			"VPN 断开，需要你处理时":          "VPN 연결이 끊겨 확인이 필요할 때",
			"订阅与同步":                  "구독 및 동기화",
			"连续 24 小时更新不了，或需要你确认时":   "24시간 동안 업데이트하지 못했거나 확인이 필요할 때",
			"Agent 请求授权":             "Agent 권한 요청",
			"1 分钟内没有回答会自动拒绝":         "1분 안에 응답하지 않으면 자동으로 거부",
			"已在系统中关闭":                "시스템 설정에서 꺼져 있음",
		}
	})
}
