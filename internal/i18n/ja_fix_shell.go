package i18n

// Japanese of the texts added with the fixes of the window shell and the
// settings page (internal/view, internal/view/settings).
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			// internal/view/settings/page.go
			"在文件管理器中显示": "ファイルマネージャーで表示",
		}
	})
}
