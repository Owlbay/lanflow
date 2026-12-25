package i18n

// Korean of the texts in en_view_phone_settings.go.
func init() {
	register(KO, func() map[string]string {
		return map[string]string{
			"%s 毫秒":          "%s ms",
			"使用当前 Wi-Fi「%s」": "현재 Wi-Fi “%s” 사용",
			"切换到":            "전환 대상",
		}
	})
}
