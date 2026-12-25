package i18n

// Japanese of the texts added with the platform fixes (main.go).
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			// main.go
			"Lanflow 无法启动：%s\n\n请检查数据目录是否可以读写；问题仍然存在时，请带上这段信息反馈。": "Lanflow を起動できません：%s\n\nデータディレクトリを読み書きできるか確認してください。問題が続く場合は、このメッセージを添えてご報告ください。",
		}
	})
}
