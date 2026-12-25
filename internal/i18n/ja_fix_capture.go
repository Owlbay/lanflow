package i18n

// Japanese of the capture fixes (internal/app/capture.go).
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			"HAR 已导出，部分记录缺失": "HAR を書き出しました（一部の記録なし）",
			"有 %d 条记录在导出时已不在抓包缓冲区中（被更新的记录挤出或已清空），未写入文件。": "%d 件の記録は、書き出し中にキャプチャのバッファーから消えた（新しい記録に押し出されたか消去された）ため、ファイルに含まれていません。",
		}
	})
}
