package i18n

// Korean of the texts in en_view_phone_dns.go.
func init() {
	register(KO, func() map[string]string {
		return map[string]string{
			"两个字母的国家代码，例如 CN": "두 글자 국가 코드. 예: CN",
			"删除此项":   "삭제",
			"删除覆写":   "오버라이드 삭제",
			"启用":     "사용",
			"已启用":    "사용 중",
			"添加服务器…": "서버 추가…",
			"端口用逗号分隔，可写范围，例如 80, 8080-8880": "쉼표로 포트 구분, 범위 가능. 예: 80, 8080-8880",
			"编辑 YAML…": "YAML 편집…",
			"编辑脚本…":    "스크립트 편집…",
		}
	})
}
