package i18n

// Korean of the texts in en_view_phone.go.
func init() {
	register(KO, func() map[string]string {
		return map[string]string{
			"搜索页面":    "페이지 검색",
			"没有匹配的页面": "일치하는 페이지가 없습니다",
			"%d 个错误":  "오류 %d개",
			"有新版本":    "새 버전",
			"电池":      "배터리",
			"受限":      "제한됨",
			"已连接":     "연결됨",
			"未连接":     "연결 안 됨",
			"正在连接…":   "연결 중…",
			"连接出错":    "연결 오류",
			"筛选连接":    "연결 필터",
			"全部断开…":   "모두 끊기…",
			"连接 VPN":  "VPN 연결",
			"断开 VPN":  "VPN 끊기",
		}
	})
}
