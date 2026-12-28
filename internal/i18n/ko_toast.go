package i18n

// Korean of the notifications (internal/view/shell_toast.go,
// internal/view/env/notify_parts.go).
func init() {
	register(KO, func() map[string]string {
		return map[string]string{
			"，":        ", ",
			"消息":       "알림",
			"需要处理":     "확인 필요",
			"另有 %d 条":  "%d개 더 있음",
			"已删除 %d 项": "%d개 항목을 삭제했습니다",
		}
	})
}
