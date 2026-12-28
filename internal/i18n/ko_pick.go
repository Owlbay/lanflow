package i18n

// Korean of the list to choose from (internal/view/env/pick.go).
func init() {
	register(KO, func() map[string]string {
		return map[string]string{
			"已选中": "선택됨",
		}
	})
}
