package i18n

// Korean of the texts in en_view_agents.go.
func init() {
	register(KO, func() map[string]string {
		return map[string]string{
			"有 agent 请求授权":           "agent가 권한을 요청합니다",
			"允许「%s」读取敏感内容吗？":         "“%s”에게 민감한 내용 읽기를 허용할까요?",
			"允许「%s」执行这项操作吗？":         "“%s”에게 이 작업을 허용할까요?",
			"允许「%s」修改 Lanflow 的配置吗？": "“%s”에게 Lanflow 구성 변경을 허용할까요?",
			"仅本次":           "이번만",
			"始终允许":          "항상 허용",
			"允许":            "허용",
			"Agent 接入":      "Agent 연결",
			"已授权的 agent":    "허용한 agent",
			"始终允许修改配置 · %s": "구성 변경 항상 허용 · %s",
			"已拒绝修改配置 · %s":  "구성 변경 거부됨 · %s",
			"撤销":            "해제",
			"MCP 配置":        "MCP 구성",
			"复制命令":          "명령 복사",
			"复制 MCP 配置":     "MCP 구성 복사",
		}
	})
}
