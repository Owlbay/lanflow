package i18n

// English of 消息 (internal/view/messages.go).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			"消息|页":        "Messages",
			"待处理":         "Needs action",
			"最近":          "Recent",
			"忽略":          "Ignore",
			"未读":          "Unread",
			"没有消息":        "No messages",
			"已清除":         "Cleared",
			"昨天 %s":       "Yesterday %s",
			"1月2日":        "Jan 2", // a layout of time.Format
			"%d 条待处理":     "%d need action",
			"%d 条待处理|one": "%d needs action",
		}
	})
}
