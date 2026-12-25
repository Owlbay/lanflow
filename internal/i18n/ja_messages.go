package i18n

// Japanese of the messages (internal/app/messages.go).
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			"没能保存消息：%v": "メッセージを保存できませんでした：%v",
		}
	})
}
