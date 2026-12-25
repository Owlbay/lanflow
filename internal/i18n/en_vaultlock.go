package i18n

// English of what is said while the local vault key cannot be read
// (internal/app/vaultlock.go and the pages that show it).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			"本机的加密密钥读不到，暂时不能使用这些加密内容。请完全退出 Lanflow 再重新打开，并允许它读取密钥。":         "This device's encryption key could not be read, so this encrypted data cannot be used for now. Quit Lanflow completely, open it again, and allow it to read the key.",
			"这个聚合订阅的来源暂时读不到。请完全退出 Lanflow 再重新打开，并允许它读取密钥；如果仍然读不到，请删除后重新创建。": "The sources of this aggregate subscription cannot be read for now. Quit Lanflow completely, open it again and allow it to read the key. If they still cannot be read, delete the subscription and create it again.",
			"有加密内容读不到": "Some Encrypted Data Could Not Be Read",
			"读不到本机的加密密钥，这些内容暂时不能用：%s。数据仍在本机。": "This device's encryption key could not be read, so these cannot be used for now: %s. The data is still on this device.",
			"代理认证|项":  "proxy authentication",
			"订阅链接|项":  "subscription links",
			"手动节点|项":  "manual nodes",
			"聚合订阅的来源": "aggregate subscription sources",
			"恢复之前，使用这些代理账号的设备和应用连不上代理。":                         " Until this is restored, devices and apps that use these proxy accounts cannot connect to the proxy.",
			"配置同步、备份和导出已暂停。":                                    " Configuration sync, backups and exports are paused.",
			"请完全退出 Lanflow 再重新打开，系统询问钥匙串时选「始终允许」。":              "Quit Lanflow completely and open it again. When the system asks about the keychain, choose Always Allow.",
			"请解锁系统的密钥存储，然后完全退出 Lanflow 再重新打开。":                  "Unlock the system's keyring, then quit Lanflow completely and open it again.",
			"请完全退出 Lanflow 再重新打开；如果仍然这样，说明原来的密钥已丢失，需要重新填写这些内容。": "Quit Lanflow completely and open it again. If this message comes back, the original key is lost and these have to be entered again.",
			"配置同步已暂停：": "Configuration sync is paused: ",
			"已保存的代理认证读不到，使用这些账号的设备和应用暂时连不上代理。完全退出 Lanflow 再重新打开，并允许它读取密钥，就会恢复；在这里重新填写会替换原来的认证。": "The saved authentication could not be read, so devices and apps that use these accounts cannot connect to the proxy for now. Quit Lanflow completely, open it again and allow it to read the key to restore it. Entering a new one here replaces it.",
			"已保存的代理认证读不到，其他设备暂时不能使用这个代理。完全退出 Lanflow 再重新打开，并允许它读取密钥，就会恢复。":                      "The saved authentication could not be read, so other devices cannot use this proxy for now. Quit Lanflow completely, open it again and allow it to read the key to restore it.",
			"链接暂时读不到": "Link unreadable for now",
		}
	})
}
