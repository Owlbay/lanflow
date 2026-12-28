package i18n

// Japanese of the notifications (internal/view/shell_toast.go,
// internal/view/env/notify_parts.go).
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			"，":        "、",
			"消息":       "お知らせ",
			"需要处理":     "対応が必要",
			"另有 %d 条":  "ほか %d 件",
			"已删除 %d 项": "%d 件を削除しました",
		}
	})
}
