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
			"首页":     "Home",
			"已连接":    "Connected",
			"未连接":    "Not connected",
			"正在连接…":  "Connecting…",
			"连接出错":   "Connection error",
			"已运行 %s": "Up for %s",
			"筛选连接":   "Filter connections",
			"全部断开…":  "Disconnect All…",
			"直连模式：流量不经过节点，无出口可显示": "Direct mode: traffic takes no node, so there is no exit to show",
			"轻点按钮连接":     "Tap the button to connect",
			"连接 VPN":     "Connect VPN",
			"断开 VPN":     "Disconnect VPN",
			"VPN 已连接":    "VPN connected",
			"VPN 已断开":    "VPN disconnected",
			"当前节点，打开代理页": "Current node, open Proxies",
			"Mihomo 内核意外退出，自动重启也失败了，VPN 已断开。": "The Mihomo core quit unexpectedly and could not be restarted. The VPN is off.",
			"Mihomo 内核意外退出：%s。VPN 已断开。":       "The Mihomo core quit unexpectedly: %s. The VPN is off.",
		}
	})
}
