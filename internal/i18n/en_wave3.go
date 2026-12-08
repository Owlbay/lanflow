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
		}
	})
}
