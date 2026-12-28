package i18n

// Korean of the messages (internal/app/messages.go).
func init() {
	register(KO, func() map[string]string {
		return map[string]string{
			"没能保存消息：%v": "메시지를 저장하지 못했습니다: %v",
		}
	})
}
