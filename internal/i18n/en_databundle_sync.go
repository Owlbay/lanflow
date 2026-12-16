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
			"数据包清单未通过验证":                "The data bundle's manifest is not verified",
			"同步文件夹里的数据包清单没有校验码，可能由旧版本写入，或校验码被删除。在确认之前，订阅数据不会自动同步；请在「设置 › 常规 › 配置同步」中查看计划并确认。": "The data bundle's manifest in the sync folder has no checksum: an older version may have written it, or the checksum was removed. Subscription data is not synced automatically until you confirm it; review and confirm the plan in Settings › General › Configuration sync.",
			"同步文件夹里的数据包清单比本机已同步过的版本旧，可能是旧的清单被放回。在确认之前，订阅数据不会自动同步；请在「设置 › 常规 › 配置同步」中查看计划并确认。": "The data bundle's manifest in the sync folder is older than the one this device has synced: an old manifest may have been put back. Subscription data is not synced automatically until you confirm it; review and confirm the plan in Settings › General › Configuration sync.",
			"同步文件夹里的数据包清单校验码不符，清单可能被改动过。在确认之前，订阅数据不会自动同步；请在「设置 › 常规 › 配置同步」中查看计划并确认。":         "The checksum of the data bundle's manifest in the sync folder does not match: the manifest may have been changed. Subscription data is not synced automatically until you confirm it; review and confirm the plan in Settings › General › Configuration sync.",
			"订阅数据有冲突": "Subscription data conflicts",
			"有 %d 项订阅数据在本机和其他设备上都改过，不会自动同步。请在「设置 › 常规 › 配置同步」中查看计划，逐项选择保留哪一份。":     "%d items of subscription data were changed both here and on another device and are not synced automatically. Review the plan in Settings › General › Configuration sync and choose which copy to keep for each.",
			"有 %d 项订阅数据在本机和其他设备上都改过，不会自动同步。请在「设置 › 常规 › 配置同步」中查看计划，逐项选择保留哪一份。|one": "%d item of subscription data was changed both here and on another device and is not synced automatically. Review the plan in Settings › General › Configuration sync and choose which copy to keep.",
		}
	})
}
