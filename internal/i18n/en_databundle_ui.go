package i18n

// English of the data bundle's settings dialogs (internal/view/settings/databundle.go).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			// internal/app/databundle.go: overrides that items bring
			"附带 JavaScript 脚本覆写：应用后会由脚本改写这个订阅生成的配置。": "Brings a JavaScript override: once applied, the script rewrites the configuration made from this subscription.",
			"附带 YAML 覆写：应用后会改写这个订阅生成的配置。":            "Brings a YAML override: once applied, it rewrites the configuration made from this subscription.",
			"「%s」附带的覆写未通过校验，已停用：%v":                  "The override that came with “%s” failed its check and was turned off: %v",
			"不加密导出":  "Export unencrypted",
			"不加密导出？": "Export unencrypted?",
			"不加密（任何拿到文件的人都能读取）": "No encryption (anyone with the file can read it)",
			"两份都保留":            "Keep both",
			"使用云端":             "Use cloud",
			"使用导入包":            "Use imported",
			"保留本机":             "Keep local",
			"冲突":               "Conflicts",
			"包含订阅链接和凭据":        "Include subscription links and credentials",
			"包含链接订阅的已下载内容":     "Include the downloaded content of link subscriptions",
			"导入 .lanflow":      "Import .lanflow",
			"导入 .lanflow…":     "Import .lanflow…",
			"导出 .lanflow":      "Export .lanflow",
			"导出 .lanflow…":     "Export .lanflow…",
			"导出与导入":            "Export and import",
			"导出口令":             "Export passphrase",
			"将上传":              "To upload",
			"将下载":              "To download",
			"将删除":              "To delete",
			"已一致":              "In sync",
			"已下载内容":            "Downloaded content",
			"已应用 %d 项，跳过 %d 项": "Applied %d, skipped %d",
			"文件不加密，任何拿到它的人都能读到订阅内容。":           "The file is not encrypted; anyone who gets it can read the subscription content.",
			"文件不加密，并且包含订阅链接和凭据，任何拿到它的人都能直接使用。": "The file is not encrypted and contains subscription links and credentials; anyone who gets it can use them directly.",
			"有待同步的数据":        "Data waiting to sync",
			"有问题":            "Problems",
			"本地订阅":           "Local subscription",
			"查看计划…":          "View plan…",
			"没有可同步的数据。":      "There is no data to sync.",
			"Lanflow 数据包":    "Lanflow data pack",
			"确认并应用":          "Confirm and apply",
			"聚合模板":           "Aggregate template",
			"订阅数据":           "Subscription data",
			"请输入导出口令。":       "Enter the export passphrase.",
			"输入导出口令":         "Enter the export passphrase",
			"迁移数据到 iCloud":   "Migrate data to iCloud",
			"迁移数据到 iCloud…":  "Migrate data to iCloud…",
			"迁移数据到同步文件夹":     "Migrate data to the sync folder",
			"迁移数据到同步文件夹…":    "Migrate data to the sync folder…",
			"选择 .lanflow 文件": "Choose a .lanflow file",
			"；被替换的内容已备份到 %s": "; what was replaced is backed up to %s",
		}
	})
}
