package i18n

// English of what the window says of the system's permissions:
// internal/view/env/permission.go, permission_ui.go and
// internal/view/settings/permissions.go.
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			"授权":         "Permissions",
			"还没有用到系统授权":  "No system permissions used yet",
			"等待系统授权…":    "Waiting for permission…",
			"等待你允许 VPN":  "Waiting for you to allow the VPN",
			"系统不提供状态":    "Not reported",
			"没有启用":       "Not enabled",
			"已允许":        "Allowed",
			"已信任":        "Trusted",
			"此电脑的管理员不允许": "Not allowed by this computer's administrator",
			"此设备的管理员不允许": "Not allowed by this device's administrator",
			"macOS 暂时不再询问。请注销这台 Mac 再登录，然后重试。": "macOS won't ask again for now. Log out of this Mac and back in, then try again.",

			"启动需要读取节点密码": "Needs to read node passwords to start",
			"继续|授权":      "Continue",
			"打开系统设置":     "Open System Settings",
			"打开系统设置|手机":  "Open Settings",
			"安装…":        "Install…",
			"卸载…":        "Uninstall…",
			"切换…":        "Switch…",
			"卸载":         "Uninstall",

			"钥匙串":           "Keychain",
			"抓包根证书":         "Capture Certificate",
			"通知":            "Notifications",
			"定位":            "Location",
			"同步文件夹":         "Sync Folder",
			"本地网络":          "Local Network",
			"安装应用":          "Install Apps",
			"用于 TUN 模式":     "For TUN Mode",
			"用于解密 HTTPS":    "For decrypting HTTPS",
			"用于读取 Wi-Fi 名称": "For reading the Wi-Fi name",
			"用于连接局域网里的节点":   "For nodes on your network",

			"需要访问钥匙串": "Keychain Access Needed",
			"订阅链接和节点密码的密钥存在钥匙串里。Lanflow 更新后，macOS 要重新确认。选「始终允许」，到下次更新前不再询问。": "The key to your subscription links and node passwords is in the keychain. After an update of Lanflow, macOS confirms it again. With Always Allow, it won't ask until the next update.",
			"需要解锁密钥环":           "Unlock the Keyring",
			"订阅链接和节点密码的密钥存在里面。": "The key to your subscription links and node passwords is in it.",
			"它随系统运行，为 TUN 模式创建虚拟网卡。需要管理员密码，Lanflow 更新后可能要再输一次。": "It runs with the system and creates the virtual network card for TUN Mode. It takes an administrator password, maybe once more after an update of Lanflow.",
			"卸载权限组件": "Uninstall Helper",
			"TUN 模式将关闭，下次开启时要重新安装。":                     "TUN Mode turns off. Turning it on again installs the helper again.",
			"安装抓包根证书":                                   "Install Capture Certificate",
			"系统会要求登录密码。":                                "The system asks for your login password.",
			"移除抓包根证书":                                   "Remove Capture Certificate",
			"从系统信任中移除这张根证书。系统会要求确认。":                    "The system stops trusting this root certificate. It asks you to confirm.",
			"信任抓包根证书":                                   "Trust Capture Certificate",
			"安装描述文件后，还要在「证书信任设置」里打开。":                   "After installing the profile, turn it on in Certificate Trust Settings.",
			"合并已保存的密码":                                  "Merge Saved Passwords",
			"把已保存的密码合并到一处，macOS 可能连续询问几次。":              "The saved passwords are put in one place. macOS may ask several times in a row.",
			"把已保存的密码合并到一处，系统可能连续询问几次。":                  "The saved passwords are put in one place. The system may ask several times in a row.",
			"允许安装应用":                                    "Allow Installing Apps",
			"Android 要你先允许 Lanflow 安装应用。打开后返回这里，会继续安装。": "Android needs you to let Lanflow install apps first. Turn it on and come back here; the installation goes on.",
		}
	})
}
