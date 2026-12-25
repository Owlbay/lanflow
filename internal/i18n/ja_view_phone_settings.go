package i18n

// Japanese of the settings on a phone.
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			"%s 毫秒":          "%s ミリ秒",
			"使用当前 Wi-Fi「%s」": "現在の Wi-Fi「%s」を使う",
			"切换到":            "切替先",
		}
	})
}
