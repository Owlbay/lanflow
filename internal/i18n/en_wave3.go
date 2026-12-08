package i18n

// English translations for texts added in Wave 3 optimizations (Issue #98).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			// WebDAV E2E backup & redirects (Wave 3A)
			"WebDAV 服务器尝试从 HTTPS 降级到 HTTP，已拒绝。": "WebDAV server attempted an HTTPS to HTTP downgrade, rejected.",
			"WebDAV 服务器重定向到了不同的来源，已拒绝。":         "WebDAV server redirected to a different origin, rejected.",
			"WebDAV 服务器重定向次数过多":                 "WebDAV server redirected too many times",
			"加密备份失败：%v":                         "Failed to encrypt backup: %v",
			"加密备份文件已损坏或格式不受支持。":                 "Encrypted backup file is corrupted or unsupported.",
			"备份加密口令不正确。":                        "Backup encryption passphrase is incorrect.",
			"备份加密口令至少需要 8 个字符。":                 "Backup encryption passphrase must be at least 8 characters.",
			"该备份已加密，请输入备份加密口令。":                 "This backup is encrypted; enter the backup encryption passphrase.",

			// SSRF / URL safety checks (Wave 3A)
			"下载覆写失败：目标地址被安全策略拦截（%v）":                "Failed to download override: target blocked by security policy (%v)",
			"覆写链接被安全策略拦截：%v":                       "Override URL blocked by security policy: %v",
			"订阅更新失败：目标地址被安全策略拦截（%v）。仍在使用上次的配置。": "Subscription update failed: target blocked by security policy (%v). Keeping previous configuration.",
			"订阅链接无效":                               "Invalid subscription URL",
			"订阅链接无效。":                              "Invalid subscription URL.",
			"订阅链接被安全策略拦截：%v":                       "Subscription URL blocked by security policy: %v",

			// Lifecycle, Subscriptions, Providers & Stats (Wave 3C)
			"已回滚至上次可用配置":                                           "Rolled back to last working configuration",
			"新配置启动内核失败，已自动回滚到上一次正常运行的配置并启动。":                     "New configuration failed to start the core; rolled back to the last working configuration and started.",
			"%s。%s将在 %s 后自动重试启动（第 %d/%d 次）。":                       "%s. %sWill retry starting automatically in %s (attempt %d/%d).",
			"%s。%s短时间内连续崩溃次数过多，已暂停自动重启，请在「日志」中查看原因后手动启动。": "%s. %sToo many crashes in a short time; automatic restart paused. Check Logs and start manually.",
			"以下代理集合更新失败：%s":                                        "These proxy providers failed to update: %s",
			"以下规则集更新失败：%s":                                         "These rule providers failed to update: %s",
			"不支持的导出格式：%q":                                          "Unsupported export format: %q",

			// Shell & Command Palette (Wave 3D)
			"切换主题":     "Switch Theme",
			"已切换主题为%s": "Theme switched to %s",
			"开启抓包":     "Turn On Capture",
			"已开启抓包":    "Capture turned on",
			"关闭抓包":     "Turn Off Capture",
			"已关闭抓包":    "Capture turned off",
			"导出诊断包":    "Export Diagnostics Bundle",
			"重置流量统计":   "Reset Traffic Statistics",
			"规则测试":     "Test Rule",
			"批量更新代理集合": "Update All Proxy Providers",
			"代理集合已更新":  "Proxy providers updated",
			"批量更新规则集":  "Update All Rule Sets",
			"规则集已更新":   "Rule sets updated",

			// Proxies Page (Wave 3D)
			"全部展开":     "Expand All",
			"全部折叠":     "Collapse All",
			"已置顶":      "Pinned",
			"收藏置顶":     "Pin Node",
			"取消置顶":     "Unpin Node",
			"复制节点名":    "Copy Node Name",
			"探测该节点":    "Probe This Node",
			"更新全部代理集合": "Update All Providers",
			"已更新全部代理集合": "All proxy providers updated",

			// Rules Page (Wave 3D)
			"已命中":          "Matched",
			"恢复全部已停用":      "Restore All Disabled",
			"已恢复 %d 条停用规则": "Restored %d disabled rules",
			"没有符合筛选条件的规则":  "No rules match the current filters",
			"更新全部规则集":      "Update All Rule Sets",
			"全部规则集已更新":     "All rule sets updated",
			"定位到该规则":       "Jump to this rule",
			"添加自定义规则":      "Add Custom Rule",

			// Logs Page (Wave 3D)
			"复制筛选结果":        "Copy Filtered",
			"已复制 %d 条日志":    "Copied %d log lines",
			"已复制 %d 条日志|one": "Copied %d log line",
			"导出筛选结果（.log）":  "Export Filtered (.log)",
			"导出筛选结果":        "Export Filtered Logs",
			"日志文件":          "Log File",
			"仅查看警告及以上":      "Show warnings and above",
			"仅查看错误":         "Show errors only",
			"已暂停":           "Paused",
			"+%d 条新日志":      "+%d new log lines",
			"+%d 条新日志|one":  "+%d new log line",
			"日志输出已暂停":       "Log stream paused",
			"恢复接收":          "Resume",

			// Stats Page (Wave 3D)
			"导出 JSON…":                 "Export JSON…",
			"导出流量统计":                   "Export Traffic Statistics",
			"CSV 文件":                   "CSV File",
			"JSON 文件":                  "JSON File",
			"按流量":                      "Traffic",
			"按请求数":                     "Requests",
			"统计指标":                     "Metric",
			"%s · %d 次请求 · ↓ %s ↑ %s":     "%s · %d requests · ↓ %s ↑ %s",
			"%s · %d 次请求 · ↓ %s ↑ %s|one": "%s · %d request · ↓ %s ↑ %s",
			"%d 次请求":                   "%d requests",
			"%d 次请求|one":               "%d request",
			"按小时查看今天":                  "View today hourly",
			"清除选择":                     "Clear selection",
			"在连接页查看":                   "View in Connections",
			"在规则页查看":                   "View in Rules",

			// Overview, Probe & Subs Progress (Wave 3D)
			"%d 秒前":          "%d s ago",
			"打开订阅页":          "Open Subscriptions",
			"更新「%s」":         "Update “%s”",
			"更新当前订阅":         "Update Current Subscription",
			"更新订阅":           "Update Subscription",
			"IP 纯净度报告 · %s":  "IP Purity Report · %s",
			"地区探查报告 · %s":    "Region Probe Report · %s",
			"复制当前检测报告到剪贴板":   "Copy the current check report to clipboard",
			"复制报告":           "Copy Report",
			"导出报告":           "Export Report",
			"导出检测报告":         "Export Check Report",
			"将当前检测报告保存为文件":   "Save the current check report to a file",
			"探查时间":           "Probed at",
			"文本文件":           "Text File",
			"检查时间":           "Checked at",
			"泄漏检查报告":         "Leak Check Report",
			"解锁检测报告 · %s":    "Unlock Check Report · %s",
			"更新中 (%d/%d)…":   "Updating (%d/%d)…",
		}
	})
}
