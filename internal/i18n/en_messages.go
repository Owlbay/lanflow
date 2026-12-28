package i18n

// English of the messages (internal/app/messages.go).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			"没能保存消息：%v": "Failed to save the messages: %v",
		}
	})
}
