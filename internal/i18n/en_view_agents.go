package i18n

// English of agent access: the consent dialog (internal/view/agents.go)
// and 设置 › Agent (internal/view/settings/agents.go).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			// internal/view/agents.go
			"允许「%s」读取敏感内容吗？":         "Allow \"%s\" to read sensitive data?",
			"允许「%s」执行这项操作吗？":         "Allow \"%s\" to perform this action?",
			"允许「%s」修改 Lanflow 的配置吗？": "Allow \"%s\" to change Lanflow's configuration?",
			"仅本次":  "Just this time",
			"始终允许": "Always allow",
			"允许":   "Allow",
			"1 分钟内没有回答会自动拒绝。": "Rejected automatically if not answered within 1 minute.",
			"「%s」的请求已超时拒绝":    "Request from \"%s\" timed out and was rejected",
			"等待系统授权":          "Waiting for system permission",
			"%d 秒后自动拒绝":       "Auto-rejects in %d seconds",
			"没有可以重试的操作":       "There is nothing to retry",
			"%d 秒后自动拒绝|one":   "Auto-rejects in %d second",

			// internal/view/settings/agents.go
			"Agent 接入":      "Agent access",
			"已授权的 agent":    "Authorized agents",
			"始终允许修改配置 · %s": "Always allowed to change the configuration · %s",
			"已拒绝修改配置 · %s":  "Refused changing the configuration · %s",
			"撤销":            "Revoke",
			"MCP 配置":        "MCP configuration",
			"复制命令":          "Copy command",
			"复制 MCP 配置":     "Copy MCP config",
		}
	})
}
