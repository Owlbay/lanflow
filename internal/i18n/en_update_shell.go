package i18n

// English of the NEW badge, the update notes dialog and the launch toast
// (internal/view/shell_update.go, shell_update_dialog.go,
// specs/update-notes-dialog).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			"澜流有新版本 %s，点击查看更新内容":   "Lanflow %s is available. Click to see what's new",
			"稍后可点侧栏顶部的 NEW 查看":     "You can also click NEW at the top of the sidebar later",
			"稍后可在设置里查看":            "You can also find it in Settings later",
			"新版本 %s":               "Version %s",
			"当前为 %s":               "You have %s",
			"这个版本没有附更新说明，可在发布页查看。": "This version has no release notes here. See its release page.",
			"前往发布页":                "Release Page",
			"稍后":                   "Later",
			"正在下载 %d%%":            "Downloading %d%%",
		}
	})
}
