package i18n

// English of the texts added for Linux desktops.
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			// internal/view/logs/page.go
			"在文件管理器中显示日志文件": "Show Log File in File Manager",
		}
	})
}
