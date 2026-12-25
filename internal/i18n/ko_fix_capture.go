package i18n

// Korean of en_fix_capture.go.
func init() {
	register(KO, func() map[string]string {
		return map[string]string{
			"HAR 已导出，部分记录缺失": "HAR 내보냄, 일부 기록 누락",
			"有 %d 条记录在导出时已不在抓包缓冲区中（被更新的记录挤出或已清空），未写入文件。": "내보내는 시점에 %d개 기록이 캡처 버퍼에 더 이상 없어(새 기록에 밀려났거나 비워짐) 파일에 쓰지 않았습니다.",
		}
	})
}
