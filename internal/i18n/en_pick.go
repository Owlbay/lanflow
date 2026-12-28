package i18n

// English of the list to choose from (internal/view/env/pick.go).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			"已选中": "Selected",
		}
	})
}
