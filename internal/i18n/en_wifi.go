package i18n

// English of 按 Wi-Fi 切换订阅: internal/view/settings/wifi.go and
// internal/app/wifi.go.
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			"不切换":                 "Don't switch",
			"添加规则…":               "Add Rule…",
			"打开 Lanflow 时才会切换":    "Only switches while Lanflow is open",
			"先连接一次，才能读取 Wi-Fi 名称": "Connect once so the Wi-Fi name can be read",
			"需要读取 Wi-Fi 名称，macOS 把它归在「定位」里。":   "Needs the Wi-Fi name, which macOS files under Location.",
			"需要读取 Wi-Fi 名称，Windows 把它归在「位置」里。": "Needs the Wi-Fi name, which Windows files under Location.",
			"读不到 Wi-Fi 名称。规则可以保存，但不会生效。":       "Can't read the Wi-Fi name. The rule is saved but won't work.",
			"未允许读取 Wi-Fi 名称":                   "Wi-Fi name isn't allowed",
			"允许后规则自动生效":                        "Rules start working once allowed",
			"未生效|Wi-Fi 规则":                     "Inactive",
			"当前网络":                             "Current network",
			"Wi-Fi 名称":                         "Wi-Fi name",
			"例如 Home-5G":                       "e.g. Home-5G",
		}
	})
}
