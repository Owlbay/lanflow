package i18n

// English of the data bundle's phone settings page
// (internal/view/settings/databundle_phone.go).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			"两次输入的口令不一致":     "The two passphrases do not match",
			"两边的类型不同":        "Different types on each side",
			"两边都改了":          "Changed on both sides",
			"云端已修改":          "Changed in the cloud",
			"云端已删除":          "Deleted in the cloud",
			"仅在云端":           "Only in the cloud",
			"仅在本机":           "Only on this device",
			"使用导入文件":         "Use the imported file",
			"同步数据到同步文件夹…":    "Sync data to the sync folder…",
			"备份位置":           "Backup location",
			"导入数据包":          "Import data pack",
			"导入数据包…":         "Import data pack…",
			"导出口令至少需要 8 个字符": "The export passphrase needs at least 8 characters",
			"导出数据包":          "Export data pack",
			"导出数据包…":         "Export data pack…",
			"已应用":            "Applied",
			"已跳过":            "Skipped",
			"应用这些更改？":        "Apply these changes?",
			"数据包":            "Data pack",
			"数据已处理":          "Data processed",
			"文件未下载完整":        "File not fully downloaded",
			"本机已修改":          "Changed on this device",
			"本机已删除":          "Deleted on this device",
			"检查数据":           "Check data",
			"没有需要同步的数据。":     "Nothing to sync.",
			"订阅内容":           "Subscription content",
			"请选择":            "Choose",
			"超出大小上限":         "Over the size limit",
			"输入口令":           "Enter passphrase",
			"%d 项":           "%d items",
			"将按所选处理 %d 项；会被覆盖的内容先备份到本机的 sync-backups 目录。": "%d items will be handled as chosen; what gets overwritten is backed up first to the sync-backups folder on this device.",
			"还有 %d 项冲突没有选择": "%d conflicts are still unchosen",
		}
	})
}
