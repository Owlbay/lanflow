package i18n

// Korean of the texts in en_update_settings.go.
func init() {
	register(KO, func() map[string]string {
		return map[string]string{
			"查看更新内容": "업데이트 내용 보기",
		}
	})
}
