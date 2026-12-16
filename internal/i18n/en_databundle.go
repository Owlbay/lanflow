package i18n

// English of the data bundle's format: data/manifest.json, the .lfd item
// files and the .lanflow export pack (internal/syncfile/databundle.go,
// lanflowpack.go).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			// internal/syncfile/databundle.go
			"数据包由更新版本的澜流写入，请先升级澜流。":           "The data bundle was written by a newer version of Lanflow. Update Lanflow first.",
			"数据包的密钥与本机的同步口令不符，口令可能已在其他设备上修改。": "The data bundle's key does not match this machine's sync passphrase; the passphrase may have been changed on another device.",
			"数据项已损坏，或不属于这一项。":                 "The data item is damaged, or belongs to another item.",
			"数据包清单无效。":                        "The data bundle's manifest is invalid.",
			"数据包清单无效：%s":                      "The data bundle's manifest is invalid: %s",
			"数据项「%s/%s」的种类或 ID 无效":            "data item \"%s/%s\" has an invalid kind or ID",
			"不是有效的 JSON":                      "not valid JSON",
			"格式「%s」不是 lanflow-data":           "format \"%s\" is not lanflow-data",
			"版本号 %d 无效":                       "version %d is invalid",
			"generation 不能为负数":                "generation cannot be negative",
			"第 %d 项的种类「%s」未知":                 "item %d has an unknown kind \"%s\"",
			"第 %d 项的 ID 无效":                   "item %d has an invalid ID",
			"第 %d 项重复":                        "item %d is repeated",
			"第 %d 项的大小无效":                     "item %d has an invalid size",
			"第 %d 项缺少有效的 fileSha256 或 mac":    "item %d has no valid fileSha256 or mac",
			"清单的 mac 应为 64 位十六进制数":            "the manifest's mac should be 64 hexadecimal digits",
			"数据包清单缺少校验码，可能由旧版本写入，或校验码被删除。": "The data bundle's manifest has no check code: it was written by an older version, or the code was removed.",
			"数据包清单的校验码不符，清单可能被改动过。":        "The data bundle's manifest check code does not match; it may have been changed.",
			// internal/syncfile/lanflowpack.go
			"不是有效的 .lanflow 文件，或文件已损坏。": "This is not a valid .lanflow file, or the file is damaged.",
			"有数据项超过 20 MiB 的单项上限。":      "A data item is over the 20 MiB limit per item.",
			"数据总量超过 200 MiB 的上限。":       "The data is over the 200 MiB limit in all.",
			"数据项「%s/%s」重复":              "data item \"%s/%s\" is repeated",
			// internal/app/databundle.go, lanflowpack.go
			"数据包需要同步口令：请先在本机设置或输入同步口令。":              "The data bundle needs the sync passphrase: set it, or enter it on this machine, first.",
			"计划生成后本机或同步文件夹中的数据有变化，或计划已过期。请重新检查后再确认。": "The data on this machine or in the sync folder changed after the plan was made, or the plan expired. Check again, then confirm.",
			"同步文件夹中的数据包还没有下载完整，请稍后再试。":               "The data bundle in the sync folder is not fully downloaded yet; try again in a moment.",
			"读取数据包清单失败：%v":                    "Reading the data bundle's manifest failed: %v",
			"数据总量超过 200 MiB 的上限，这一项不会写入。":     "The data is over the 200 MiB limit in all; this item will not be written.",
			"数据总量超过 200 MiB 的上限，有 %d 项不会写入。":  "The data is over the 200 MiB limit in all; %d items will not be written.",
			"同步文件夹中的这一项还没有下载完整，或文件已损坏。":       "This item in the sync folder is not fully downloaded yet, or its file is damaged.",
			"这一项超过 20 MiB 的单项上限，不会写入。":        "This item is over the 20 MiB limit per item and will not be written.",
			"计划中没有这一项：%s":                     "The plan has no item %s",
			"数据项 %s 不能选择「%s」":                 "Data item %s cannot take the choice \"%s\"",
			"订阅「%s」不在本机，它的下载内容没有应用。":          "The subscription \"%s\" is not on this machine; its downloaded content was not applied.",
			"本机已有同一 ID 但类型不同的订阅「%s」，这一项没有应用。": "This machine has a subscription of another type with the same ID (\"%s\"); this item was not applied.",
			"备份数据包失败：%v":                      "Backing up the data bundle failed: %v",
			"应用到本机失败，已恢复原状：%w":                "Applying on this machine failed, and everything was put back: %w",
			"写入同步文件夹失败：%v":                    "Writing to the sync folder failed: %v",
			"写入数据包清单失败：%v":                    "Writing the data bundle's manifest failed: %v",
			"数据项 %s 写入后校验失败。":                 "Data item %s failed its check after writing.",
			"保存同步状态失败：%v":                     "Saving the sync state failed: %v",
		}
	})
}
