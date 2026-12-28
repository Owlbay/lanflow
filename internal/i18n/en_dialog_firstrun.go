package i18n

// English of the update notes dialog and 反馈问题
// (internal/view/shell_update_dialog.go, feedback.go).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			"在浏览器中查看全部更新": "View All Changes in Browser",
			"附带诊断信息":      "Include diagnostics",
			"脱敏后的设置与配置、内核的警告和错误、网络状态": "Redacted settings and configs, core warnings and errors, network state",
		}
	})
}
