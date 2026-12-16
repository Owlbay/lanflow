package i18n

// English of the update notes entry in 关于
// (internal/view/settings/update.go, specs/update-notes-dialog).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			"查看更新内容": "View what's new",
		}
	})
}
