package i18n

// Japanese of the 代理 page on a phone.
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			"没有代理组": "プロキシグループなし",
		}
	})
}
