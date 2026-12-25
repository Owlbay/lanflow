package i18n

// Korean of the texts in en_view_phone_proxies.go.
func init() {
	register(KO, func() map[string]string {
		return map[string]string{
			"没有代理组": "프록시 그룹이 없습니다",
		}
	})
}
