package i18n

// English of 设置 › 关于 (internal/view/settings/about.go).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			"管理订阅、切换节点、按规则分流的代理客户端。": "A proxy client that manages subscriptions, switches nodes and routes by rule.",
			"主要功能":  "Features",
			"订阅与聚合": "Subscriptions & aggregation",
			"从链接或文件导入，自动更新；多个订阅可以合并成一个": "Import from a link or a file, updated automatically; several subscriptions can be merged into one",
			"规则分流": "Rule-based routing",
			"从连接直接添加规则，查看命中统计，测试地址会走哪条规则": "Add rules straight from connections, see how often they match, and test which rule an address takes",
			"统计与检测": "Statistics & checks",
			"查看流量去了哪里，检查泄漏、出口 IP 和服务解锁": "See where traffic goes; check for leaks, the exit IP and service availability",
			"多设备同步": "Sync across devices",
			"配置存为一个 lanflow.yaml，放进同步盘即可共用": "The configuration is one lanflow.yaml: put it in a synced folder to share it",
			"关窗不断网": "Stays connected with the window closed",
			"代理由后台服务负责，关闭窗口后连接不受影响": "A background service runs the proxy, so closing the window leaves connections alone",
			"接入 AI agent": "Works with AI agents",
			"自带 MCP 服务和命令行，权限分级，可随时撤销": "An MCP server and a command line are built in, with graded permissions you can revoke at any time",
			"使用文档":       "Documentation",
			"更新日志":       "Release notes",
			"第三方组件与许可证":  "Third-party components & licenses",
			"Mihomo 许可证": "Mihomo license",
		}
	})
}
