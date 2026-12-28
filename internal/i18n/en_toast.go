package i18n

// English of the notifications (internal/view/shell_toast.go,
// internal/view/env/notify_parts.go).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			"，":            ", ",
			"消息":           "Message",
			"需要处理":         "Needs attention",
			"另有 %d 条":      "%d more",
			"已删除 %d 项":     "%d items deleted",
			"已删除 %d 项|one": "%d item deleted",
		}
	})
}
