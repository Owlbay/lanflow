package i18n

// Japanese of the NEW badge, the update notes dialog and the launch toast.
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			"Lanflow 有新版本 %s，点击查看更新内容": "Lanflow の新バージョン %s があります。クリックして更新内容を確認",
			"新版本 %s":    "バージョン %s",
			"当前为 %s":    "現在 %s",
			"没有更新说明":    "リリースノートはありません",
			"稍后":        "後で",
			"正在下载 %d%%": "ダウンロード中 %d%%",
		}
	})
}
