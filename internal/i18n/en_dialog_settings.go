package i18n

// English of the dialogs of the settings (internal/view/settings).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			"lanflow.yaml 与本机配置不同，选择保留哪一份。":       "lanflow.yaml differs from this device's configuration. Choose which to keep.",
			"替换本机的设置、覆写、自定义规则和订阅。内核路径和 TUN 开关不变。": "Replaces this device's settings, overrides, custom rules and subscriptions. The core path and the TUN switch stay.",
			"原文件备份到数据目录的 sync-backups 文件夹。":       "The original is backed up to the sync-backups folder in the data directory.",
			"配置差异": "Configuration Diff",
			"会替换本机的设置、覆写、自定义规则和订阅。内核路径和 TUN 开关不变。": "Replaces this device's settings, overrides, custom rules and subscriptions. The core path and the TUN switch stay.",
			"更新内核？":       "Update the core?",
			"切换内核？":       "Switch the core?",
			"全部冲突":        "All conflicts",
			"至少 8 个字符":    "At least 8 characters",
			"剪贴板里没有链接":    "No link on the clipboard",
			"留空则用文件名":     "File name when empty",
			"选择覆写":        "Choose Overrides",
			"清除 Auth key": "Clear Auth Key",
		}
	})
}
