package i18n

// English of the 统计 page (internal/view/stats).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			// internal/view/stats/page.go
			"今天":     "Today",
			"本周":     "This Week",
			"本月":     "This Month",
			"设备":     "Device",
			"代理|统计":  "Proxy",
			"入站":     "Inbound",
			"上传":     "Upload",
			"自 %s 起": "Since %s",
			"时间范围":   "Time range",
			"重置统计":   "Reset Statistics",
			"重置统计？":  "Reset the statistics?",
			"将删除所有已记录的流量统计，且无法恢复。": "Every recorded traffic statistic will be deleted. This cannot be undone.",
			"重置":                          "Reset",
			"统计已重置":                       "Statistics reset",
			"暂无统计数据":                      "No statistics yet",
			"最近 30 天":                     "Last 30 Days",
			"%s · ↓ %s ↑ %s · %d 次请求":     "%s · ↓ %s ↑ %s · %d requests",
			"%s · ↓ %s ↑ %s · %d 次请求|one": "%s · ↓ %s ↑ %s · %d request",
			"统计维度":                        "Dimension",
			"完整主机名":                       "Full host names",
			"搜索统计":                        "Search statistics",
			"没有匹配“%s”的项目":                 "Nothing matches \"%s\"",
			"此范围内暂无数据":                    "No data in this range",
			"复制名称":                        "Copy Name",
			"本机":                          "This Device",
			"其他节点":                        "Other nodes",
			"总占比 %.1f%%（%s）":              "Total share %.1f%% (%s)",
			"%s · %d 次请求（%.1f%%）":         "%s · %d requests (%.1f%%)",
			"%s · %d 次请求（%.1f%%）|one":     "%s · %d request (%.1f%%)",
			"本周|短":                        "Week",
			"本月|短":                        "Month",
			"设备|数量":                       "Devices",
			"%s 次":                        "%s requests",
			"%s 次|one":                    "%s request",
			"按名称排序":                       "Sort by Name",
			"按上传排序":                       "Sort by Upload",
			"按下载排序":                       "Sort by Download",
			"按最近活动排序":                     "Sort by Last Seen",
		}
	})
}
