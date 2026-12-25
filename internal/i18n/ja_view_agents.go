package i18n

// Japanese of agent access: the consent dialog and 设置 › Agent.
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			"有 agent 请求授权":           "agent が許可を求めています",
			"允许「%s」读取敏感内容吗？":         "「%s」に機密情報の読み取りを許可しますか？",
			"允许「%s」执行这项操作吗？":         "「%s」にこの操作を許可しますか？",
			"允许「%s」修改 Lanflow 的配置吗？": "「%s」に Lanflow の構成変更を許可しますか？",
			"仅本次":           "今回のみ",
			"始终允许":          "常に許可",
			"允许":            "許可",
			"Agent 接入":      "Agent 接続",
			"已授权的 agent":    "許可済みの agent",
			"始终允许修改配置 · %s": "構成変更を常に許可 · %s",
			"已拒绝修改配置 · %s":  "構成変更を拒否 · %s",
			"撤销":            "取り消し",
			"MCP 配置":        "MCP 構成",
			"复制命令":          "コマンドをコピー",
			"复制 MCP 配置":     "MCP 構成をコピー",
		}
	})
}
