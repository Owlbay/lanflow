package i18n

// Korean of what every dialog shares (internal/view/env/dialog.go).
func init() {
	register(KO, func() map[string]string {
		return map[string]string{
			"继续编辑": "계속 편집",
		}
	})
}
