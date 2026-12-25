package i18n

// Japanese of the dialogs and pickers of the rules, capture and probe pages.
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			"内置跳过列表": "内蔵の除外リスト",
		}
	})
}
