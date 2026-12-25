package i18n

// Japanese of the list to choose from (internal/view/env/pick.go).
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			"已选中": "選択済み",
		}
	})
}
