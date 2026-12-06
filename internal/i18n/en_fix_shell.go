package i18n

// English of the texts added with the fixes of the window shell and the
// settings page (internal/view, internal/view/settings).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			// internal/view/settings/page.go
			"在文件管理器中显示": "Show in File Manager",
		}
	})
}
