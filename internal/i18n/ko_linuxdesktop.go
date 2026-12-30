package i18n

// Korean of the texts in en_linuxdesktop.go.
func init() {
	register(KO, func() map[string]string {
		return map[string]string{
			"在文件管理器中显示日志文件": "파일 관리자에서 로그 파일 보기",
		}
	})
}
