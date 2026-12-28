package i18n

// English of what every dialog shares (internal/view/env/dialog.go).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			"继续编辑": "Keep Editing",
		}
	})
}
