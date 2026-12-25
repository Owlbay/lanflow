package i18n

// English strings for the tray popover panel (internal/view/tray_panel.go)
// and tray menu additions (internal/view/tray.go).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			"主":                  "Main",
			"全部代理组":              "All Proxy Groups",
			"打开快捷面板…":            "Open Quick Panel…",
			"返回节点列表":             "Back to Node List",
			"切换订阅":               "Switch Subscription",
			"当前：%s · %d 个节点":     "Active: %s · %d nodes",
			"当前：%s · %d 个节点|one": "Active: %s · %d node",
			"当前为直连模式，节点选择不生效": "Direct mode is active; node selection does not apply",
			"打开":            "Open",
			"搜索代理组":         "Search proxy groups",
			"搜索代理组…":        "Search proxy groups…",
			"接管系统全部流量":      "Route all system traffic through TUN",
			"暂无可用代理组":       "No proxy groups available",
			"没有匹配“%s”的代理组":  "No proxy groups matching “%s”",
			"测试 %s 延迟":      "Test latency of %s",
			"测试该节点延迟":       "Test node latency",
			"该代理组暂无节点":      "No nodes in this group",
			"当前节点，%s":       "Current node, %s",
			"打开抓包":          "Open Capture",
			"还有 %d 个请求":     "%d more requests",
			"还有 %d 个请求|one": "%d more request",
			"需重装组件":         "Reinstall helper",
			"还没有订阅|面板":      "No Subscriptions Yet",
			"系统代理|面板":       "System Proxy",
			"（已固定）":         " (fixed)",
			"（固定 %s 不可用）":   " (fixed %s unavailable)",
		}
	})
}
