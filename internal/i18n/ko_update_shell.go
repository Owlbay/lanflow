package i18n

// Korean of the texts in en_update_shell.go.
func init() {
	register(KO, func() map[string]string {
		return map[string]string{
			"Lanflow 有新版本 %s，点击查看更新内容": "Lanflow 새 버전 %s이(가) 있습니다. 눌러서 업데이트 내용 보기",
			"稍后可点侧栏顶部的 NEW 查看":         "나중에 사이드바 상단의 NEW를 눌러 볼 수 있습니다",
			"稍后可在设置里查看":                "나중에 설정에서 볼 수 있습니다",
			"新版本 %s":                   "새 버전 %s",
			"当前为 %s":                   "현재 버전 %s",
			"没有更新说明":                   "업데이트 설명이 없습니다",
			"前往发布页":                    "릴리스 페이지",
			"稍后":                       "나중에",
			"正在下载 %d%%":                "다운로드 중 %d%%",
		}
	})
}
