package i18n

// Japanese of the line that offers notifications (internal/view/overview/notify.go).
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			"断线时通知你":            "切断時に通知",
			"不开启时，只在应用内显示":      "オンにしない場合はアプリ内のみに表示",
			"也会在通知栏显示连接状态和停止按钮": "通知欄に接続状態と停止ボタンも表示",
			"开启|通知":             "オンにする",
			"开启通知":              "通知をオンにする",
			"不再显示":              "今後表示しない",
		}
	})
}
