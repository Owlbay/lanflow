package i18n

// Korean of en_fix_platform.go.
func init() {
	register(KO, func() map[string]string {
		return map[string]string{
			"Lanflow 无法启动：%s\n\n请检查数据目录是否可以读写；问题仍然存在时，请带上这段信息反馈。": "Lanflow를 시작할 수 없습니다: %s\n\n데이터 디렉터리를 읽고 쓸 수 있는지 확인하세요. 문제가 계속되면 이 정보와 함께 피드백을 보내 주세요.",
		}
	})
}
