package i18n

// Japanese of what every dialog shares (internal/view/env/dialog.go).
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			"继续编辑": "編集を続ける",
		}
	})
}
