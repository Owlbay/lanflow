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
		}
	})
}
