package i18n

// English of the data bundle's continuous sync (internal/app/configsync.go,
// dataSyncStep).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			"同步文件夹里有数据包的冲突副本（%s），其他设备的改动可能没有写进数据包。在把冲突副本移出同步文件夹之前，订阅数据不会自动同步；请在「设置 › 常规 › 配置同步」中查看计划并确认。澜流不会自动删除任何副本。": "The sync folder has conflict copies of the data bundle (%s); another device's changes may be missing from the bundle. Subscription data is not synced automatically until the copies are moved out of the sync folder; review and confirm the plan in Settings › General › Configuration sync. Lanflow never deletes a copy by itself.",
			"数据包有冲突副本":                  "The data bundle has conflict copies",
			"数据包文件 %s 过大（%d 字节），已拒绝读取。": "The data bundle file %s is too large (%d bytes) and was not read.",
			"订阅数据未能同步":                  "Subscription data was not synced",
			"部分订阅数据未能同步":                "Some subscription data was not synced",
			"已同步其他设备的订阅数据":              "Subscription data from another device synced",
			"订阅数据有冲突":                   "Subscription data conflicts",
			"有 %d 项订阅数据在本机和其他设备上都改过，不会自动同步。请在「设置 › 常规 › 配置同步」中查看计划，逐项选择保留哪一份。":     "%d items of subscription data were changed both here and on another device and are not synced automatically. Review the plan in Settings › General › Configuration sync and choose which copy to keep for each.",
			"有 %d 项订阅数据在本机和其他设备上都改过，不会自动同步。请在「设置 › 常规 › 配置同步」中查看计划，逐项选择保留哪一份。|one": "%d item of subscription data was changed both here and on another device and is not synced automatically. Review the plan in Settings › General › Configuration sync and choose which copy to keep.",
		}
	})
}
