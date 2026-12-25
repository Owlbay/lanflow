package i18n

// Korean of the dialogs and pickers of the rules, capture and probe pages.
func init() {
	register(KO, func() map[string]string {
		return map[string]string{
			"内置跳过列表": "내장 건너뛰기 목록",
		}
	})
}
