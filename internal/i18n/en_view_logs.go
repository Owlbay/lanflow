package i18n

// English of the 日志 page (internal/view/logs).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			// internal/view/logs/page.go
			"自动换行":        "Wrap Lines",
			"暂无日志":        "No Logs Yet",
			"没有匹配“%s”的日志": "No log lines match “%s”",
			"回到底部":        "Back to Bottom",
			"回到底部（有新日志）":  "Back to Bottom (new lines)",
			"搜索日志":        "Search logs",
			"级别":          "Level",
			"清空":          "Clear",
			"在资源管理器中显示日志文件": "Show Log File in Explorer",
			"在访达中显示日志文件":    "Show Log File in Finder",
			"复制全部":          "Copy All",
			"ZIP 压缩包":       "ZIP archive",
			"内核：连接、DNS 和节点；澜流：应用自身的操作和错误": "Core: connections, DNS and nodes. Lanflow: the app's own actions and errors",
			"显示调试日志": "Show Debug Logs",
			"包含日志、运行时配置和网络状态；节点地址、密码和订阅令牌已去除。": "Includes logs, the runtime config and the network state; node addresses, passwords and subscription tokens are removed.",
			"导出诊断信息": "Export Diagnostics",
			"日志来源":   "Log source",
			"澜流":     "Lanflow",
		}
	})
}
