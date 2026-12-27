package i18n

// English of the system's permissions: internal/app/perms.go, permops.go, errors.go
// and internal/platform/perm.
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			"权限组件没有卸载":                     "The helper has not been removed",
			"卸载需要管理员密码。":                   "Removing it needs an administrator password.",
			"新内核还没有启用":                     "The new core is not in use yet",
			"切换需要管理员密码。":                   "Switching needs an administrator password.",
			"TUN 正在运行，切换需要管理员密码。":          "TUN is running; switching needs an administrator password.",
			"系统里还留着对抓包根证书的信任":              "The system still trusts the capture root certificate",
			"移除时系统会要求确认。":                  "The system will ask you to confirm the removal.",
			"已保存的密码还没有合并到一处":               "The saved passwords are not in one place yet",
			"合并时，macOS 可能连续询问几次。":          "While they are merged, macOS may ask several times in a row.",
			"合并时，系统可能连续询问几次。":              "While they are merged, the system may ask several times in a row.",
			"HTTPS 解密不可用。":                 "HTTPS decryption is unavailable.",
			"Lanflow 的更新装不上。":              "Updates of Lanflow cannot be installed.",
			"TUN 模式不可用。":                   "TUN mode is unavailable.",
			"同步已暂停。":                       "Sync is paused.",
			"如果系统问过「本地网络」，请确认允许了 Lanflow。": "If the system asked about “Local Network”, make sure Lanflow is allowed.",
			"开机启动已在系统设置里关闭":                "Opening at login is turned off in the system settings",
			"快捷键没有启用":                      "The shortcut is not enabled",
			"按 Wi-Fi 切换订阅的规则不会生效。":         "Rules that switch subscriptions by Wi-Fi have no effect.",
			"断线和更新失败只在应用内显示。":              "Lost connections and failed updates only show in the app.",
			"无法连接。":                        "Unable to connect.",
			"权限组件没有安装":                     "The helper is not installed",
			"桌面会让你确认这个快捷键。":                "The desktop will ask you to confirm this shortcut.",
			"没有允许 VPN":                     "VPN is not allowed",
			"没有允许安装应用":                     "Installing apps is not allowed",
			"没有权限读取同步文件夹":                  "No permission to read the sync folder",
			"登录后不会自动打开 Lanflow。":           "Lanflow does not open when you log in.",
			"系统尚未信任抓包根证书":                  "The system does not trust the capture root certificate yet",
			"系统设置里没有这一项":                   "This has no page in the system settings",
			"缺少系统授权":                       "A system permission is missing",
			"订阅暂停更新。":                      "Subscription updates are paused.",
			"请先在系统设置里登录 iCloud 并打开云盘。":     "Sign in to iCloud in the system settings and turn on iCloud Drive first.",
			"读不到 Wi-Fi 名称":                 "The Wi-Fi name cannot be read",
			"读不到 iCloud 云盘":                "iCloud Drive cannot be read",
			"连不上局域网里的地址":                   "An address on the local network cannot be reached",
			"通知未允许":                        "Notifications are not allowed",
			"钥匙串没有授权":                      "No access to the keychain",
			"需要用户授权":                       "The user's permission is needed",
			"需要用户授权：%s":                    "The user's permission is needed: %s",

			"本机也改过，加载会替换本机的改动。":  "This device changed too. Loading replaces its changes.",
			"本机和同步文件都改过，还没加载。":   "Both this device and the sync file changed. Nothing was loaded.",
			"没有权限读取同步文件夹，同步已暂停。": "No permission to read the sync folder. Sync is paused.",
			"重新选择…": "Choose Again…",
		}
	})
}
