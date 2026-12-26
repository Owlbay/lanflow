package i18n

// English of what is said while what is sealed with the local vault key cannot be
// read (internal/app/vaultlock.go, vaultkey.go and the pages that show it).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			"读不到本机的加密密钥。请先重新填写读不到的内容。":                             "This device's encryption key could not be read. Enter what cannot be read again first.",
			"本机的加密密钥不见了。请先重新填写读不到的内容。":                             "This device's encryption key is gone. Enter what cannot be read again first.",
			"本机的加密密钥已损坏。请先重新填写读不到的内容。":                             "This device's encryption key is damaged. Enter what cannot be read again first.",
			"本机的加密密钥已更换。请先重新填写读不到的内容。":                             "This device's encryption key was replaced. Enter what cannot be read again first.",
			"读不到本机的加密密钥。":                                          "This device's encryption key could not be read.",
			"本机的加密密钥不见了。":                                          "This device's encryption key is gone.",
			"本机的加密密钥已损坏。":                                          "This device's encryption key is damaged.",
			"本机的加密密钥已更换。":                                          "This device's encryption key was replaced.",
			"这个聚合订阅的来源读不到。请删除后重新创建。":                               "The sources of this aggregate subscription cannot be read. Delete it and create it again.",
			"需要新建加密密钥":                                             "A new encryption key is needed",
			"需要先在 Lanflow 窗口里确认新建加密密钥：原来的密钥读不出来了，%d 份旧备份用它加密。":     "Agree to a new encryption key in the Lanflow window first: the old key can no longer be read, and %d older backups are encrypted with it.",
			"需要先在 Lanflow 窗口里确认新建加密密钥：原来的密钥读不出来了，%d 份旧备份用它加密。|one": "Agree to a new encryption key in the Lanflow window first: the old key can no longer be read, and %d older backup is encrypted with it.",
			"解锁后的配置没有生效":                                           "The unlocked configuration did not take effect",
			"配置同步已暂停：":                                             "Configuration sync is paused: ",
			"新建加密密钥？":                                              "Create a New Encryption Key?",
			"原来的密钥读不出来了。%d 份旧备份用它加密，新建后仍打不开，文件会保留。":                "The old key can no longer be read. %d older backups are encrypted with it and still cannot be opened with a new one. The files are kept.",
			"原来的密钥读不出来了。%d 份旧备份用它加密，新建后仍打不开，文件会保留。|one":            "The old key can no longer be read. %d older backup is encrypted with it and still cannot be opened with a new one. The file is kept.",
			"%s，订阅暂停更新。":                                           "%s. Subscription updates are paused.",
			"Lanflow 更新后要重新授权钥匙串。订阅暂停更新。":                          "Lanflow was updated and needs access to the keychain again. Subscription updates are paused.",
			"Lanflow 更新后要重新授权钥匙串。订阅暂停更新，代理照常运行。":                   "Lanflow was updated and needs access to the keychain again. Subscription updates are paused; the proxy keeps running.",
			"%d 个订阅链接":           "%d subscription links",
			"%d 个订阅链接|one":       "%d subscription link",
			"%d 个节点密码":           "%d node passwords",
			"%d 个节点密码|one":       "%d node password",
			"%s和 %s":             "%s and %s",
			"%s要重新填写。":           "To be entered again: %s.",
			"%d 个聚合订阅要重新创建。":     "%d aggregate subscriptions have to be created again.",
			"%d 个聚合订阅要重新创建。|one": "%d aggregate subscription has to be created again.",
			"重新填写…":              "Enter Again…",
			"重新填写":               "Enter Again",
			"节点密码":               "Node Passwords",
			"聚合订阅：删除后重新创建":       "Aggregate Subscriptions: Delete and Create Again",
			"链接暂时读不到":            "Link unreadable for now",
			"来源读不到":              "Sources unreadable",
			"密码读不到":              "Password locked",
			"已保存的代理认证读不到。":       "The saved authentication could not be read.",
			"已保存的代理认证读不到，其他设备暂时不能使用这个代理。":      "The saved authentication could not be read, so other devices cannot use this proxy for now.",
			"请重新填写代理认证，在此之前使用这些账号的设备和应用连不上代理。": "Enter the authentication again. Until then, devices and apps that use these accounts cannot connect to the proxy.",
			"已检测到 aTrust，钥匙串授权后生效":             "aTrust detected; takes effect once the keychain is allowed",
			"已检测到 Tailscale（%s），钥匙串授权后生效":      "Tailscale detected (%s); takes effect once the keychain is allowed",
			"%s聚合订阅「%s」的来源读不到。请删除后重新创建。":       "%s The sources of the aggregate subscription “%s” cannot be read. Delete it and create it again.",
			"；原来的代理认证读不到，没有恢复":                 "; the previous proxy authentication cannot be read and was not restored",
			"本机的链接和密码没有加密。":                    "Links and passwords on this device aren't encrypted.",
			"加密…": "Encrypt…",
		}
	})
}
