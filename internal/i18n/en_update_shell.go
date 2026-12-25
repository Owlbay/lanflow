package i18n

// English of the NEW badge, the update notes dialog and the launch toast
// (internal/view/shell_update.go, shell_update_dialog.go,
// specs/update-notes-dialog).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			"Lanflow 有新版本 %s，点击查看更新内容": "Lanflow %s is available. Click to see what's new",
			"新版本 %s":    "Version %s",
			"当前为 %s":    "You have %s",
			"没有更新说明":    "No release notes",
			"稍后":        "Later",
			"正在下载 %d%%": "Downloading %d%%",
		}
	})
}
