package i18n

// English of the settings on a phone (internal/view/settings/phone.go;
// docs/phone-ui.md).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			"%s 毫秒": "%s ms",
			"切换到":   "Switch to",
		}
	})
}
