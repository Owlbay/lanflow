package i18n

// Korean of 消息 (internal/view/messages.go).
func init() {
	register(KO, func() map[string]string {
		return map[string]string{
			"消息|页":    "메시지",
			"待处理":     "처리 필요",
			"最近":      "최근",
			"忽略":      "무시",
			"未读":      "읽지 않음",
			"没有消息":    "메시지 없음",
			"已清除":     "지웠습니다",
			"昨天 %s":   "어제 %s",
			"1月2日":    "1월 2일",
			"%d 条待处理": "처리 필요 %d건",
		}
	})
}
