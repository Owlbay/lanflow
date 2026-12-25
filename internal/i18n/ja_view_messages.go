package i18n

// Japanese of 消息 (internal/view/messages.go).
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			"消息|页":    "メッセージ",
			"待处理":     "要対応",
			"最近":      "最近",
			"忽略":      "無視",
			"未读":      "未読",
			"没有消息":    "メッセージはありません",
			"已清除":     "消去しました",
			"昨天 %s":   "昨日 %s",
			"1月2日":    "1月2日",
			"%d 条待处理": "要対応 %d 件",
		}
	})
}
