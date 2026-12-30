package i18n

// Japanese of the texts added for Linux desktops.
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			"在文件管理器中显示日志文件": "ファイルマネージャーでログを表示",
		}
	})
}
