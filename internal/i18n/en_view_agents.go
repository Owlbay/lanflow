package i18n

// English of agent access: the consent dialog (internal/view/agents.go)
// and 设置 › Agent (internal/view/settings/agents.go).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			// internal/view/agents.go
			"有 agent 请求授权":           "An agent asks for permission",
			"允许「%s」读取敏感内容吗？":         "Allow \"%s\" to read sensitive data?",
			"允许「%s」执行这项操作吗？":         "Allow \"%s\" to perform this action?",
			"允许「%s」修改 Lanflow 的配置吗？": "Allow \"%s\" to change Lanflow's configuration?",
			"它请求读取连接明细、日志原文或订阅内容等敏感信息。允许只对这次连接有效。":                                                   "It asks to read sensitive data such as connection details, raw logs or subscription contents. Allowing applies to this connection only.",
			"这是一项影响较大的操作，只对这一次请求有效。":                                                                 "This action has wide effects; allowing applies to this request only.",
			"它想通过本机接口修改设置、规则、节点或订阅。每次修改都会记入审计日志，可以用 lanflow ctl undo 撤销。选择「始终允许」后，可在 设置 › Agent 撤销。": "It wants to change settings, rules, nodes or subscriptions through the local interface. Every change goes to the audit log and can be reverted with lanflow ctl undo. \"Always allow\" can be revoked in Settings › Agent.",
			"仅本次":  "Just this time",
			"始终允许": "Always allow",
			"允许":   "Allow",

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
