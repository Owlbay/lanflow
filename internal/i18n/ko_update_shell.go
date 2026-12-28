package i18n

// Korean of the texts in en_update_shell.go.
func init() {
	register(KO, func() map[string]string {
		return map[string]string{
			"Lanflow 有新版本 %s，点击查看更新内容": "Lanflow 새 버전 %s이(가) 있습니다. 눌러서 업데이트 내용 보기",
			"新版本 %s":    "새 버전 %s",
			"当前为 %s":    "현재 버전 %s",
			"没有更新说明":    "업데이트 설명이 없습니다",
			"稍后":        "나중에",
			"正在下载 %d%%": "다운로드 중 %d%%",
		}
	})
}
