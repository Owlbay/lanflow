package i18n

// Korean of en_fix_shell.go.
func init() {
	register(KO, func() map[string]string {
		return map[string]string{
			"在文件管理器中显示": "파일 관리자에서 보기",
		}
	})
}
