package i18n

// Korean of the update notes dialog and 反馈问题
// (internal/view/shell_update_dialog.go, feedback.go).
func init() {
	register(KO, func() map[string]string {
		return map[string]string{
			"在浏览器中查看全部更新": "브라우저에서 전체 변경 사항 보기",
			"附带诊断信息":      "진단 정보 첨부",
			"脱敏后的设置与配置、内核的警告和错误、网络状态": "민감 정보를 가린 설정과 구성, 코어의 경고와 오류, 네트워크 상태",
		}
	})
}
