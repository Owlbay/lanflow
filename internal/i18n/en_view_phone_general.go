package i18n

// English of 设置 › 常规 and 内核 on a phone (internal/view/settings/
// phone_general.go and the phone rows of caches.go, configsync.go,
// syncpass.go, backup.go, feedback.go, kernel.go and mirror.go;
// docs/phone-ui.md).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			"%d 个手动节点的凭据不在本机的安全存储中（%s），请在「代理」页编辑并重新填写凭据。": "Credentials of %d manual nodes are not in this device's secure storage (%s). Edit them on the Proxies page and enter the credentials again.",
			"%d 个订阅的链接不在本机的安全存储中（%s），请在「订阅」页编辑并重新输入链接。":   "Links of %d subscriptions are not in this device's secure storage (%s). Edit them on the Subscriptions page and enter the links again.",
			"保存在本机的安全存储中": "Kept in this device's secure storage",
			"同步文件中设置了 WebDAV 密码，但本机的安全存储里没有；需要备份到 WebDAV 时请重新输入密码。": "The sync file sets a WebDAV password, but it is not in this device's secure storage; enter the password again before backing up to WebDAV.",
			"地址须以 http:// 或 https:// 开头": "The address must start with http:// or https://",
			"基于 Mihomo（GPL-3.0）":         "Based on Mihomo (GPL-3.0)",
			"已设置":                        "Set",
			"更改文件夹…":                     "Change Folder…",
			"同步设置、覆写、自定义规则和订阅。订阅链接留在本机的安全存储中":   "Syncs settings, overrides, custom rules and subscriptions. Subscription links stay in this device's secure storage",
			"订阅链接留在本机的安全存储中":                    "Subscription links stay in this device's secure storage",
			"本机没有可用的安全存储：密码经混淆后保存在应用的数据目录，并非加密": "No secure storage on this device: the password is obfuscated, not encrypted, in the app's data folder",
			"清除令牌":         "Clear Token",
			"清除密码":         "Clear Password",
			"连接后才能更新地理数据库": "Connect to update the geo databases",
		}
	})
}
