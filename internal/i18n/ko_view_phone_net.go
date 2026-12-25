package i18n

// Korean of the texts in en_view_phone_net.go.
func init() {
	register(KO, func() map[string]string {
		return map[string]string{
			"「%s」的操作": "“%s” 작업",
		}
	})
}
