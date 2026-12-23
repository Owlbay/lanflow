package i18n

// English of the phone's 更多 and 概览 (internal/view/phone_more.go,
// internal/view/overview/phone.go; docs/phone-ui.md).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			// internal/view/phone_more.go
			"搜索页面":       "Search pages",
			"没有匹配的页面":    "No matching pages",
			"%d 个错误":     "%d errors",
			"%d 个错误|one": "%d error",
			"有新版本":       "New version",
			"电池":         "Battery",
			"受限":         "Restricted",
			// internal/view/overview/phone.go, page.go
			"已连接":    "Connected",
			"未连接":    "Not connected",
			"正在连接…":  "Connecting…",
			"连接出错":   "Connection error",
			"筛选连接":   "Filter connections",
			"全部断开…":  "Disconnect All…",
			"连接 VPN": "Connect VPN",
			"断开 VPN": "Disconnect VPN",
		}
	})
}
