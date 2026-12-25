package i18n

// Japanese of the NEW badge, the update notes dialog and the launch toast.
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			"Lanflow 有新版本 %s，点击查看更新内容": "Lanflow の新バージョン %s があります。クリックして更新内容を確認",
			"稍后可点侧栏顶部的 NEW 查看":         "後でサイドバー上部の NEW から確認できます",
			"稍后可在设置里查看":                "後で設定から確認できます",
			"新版本 %s":                   "バージョン %s",
			"当前为 %s":                   "現在 %s",
			"没有更新说明":                   "リリースノートはありません",
			"前往发布页":                    "リリースページ",
			"稍后":                       "後で",
			"正在下载 %d%%":                "ダウンロード中 %d%%",
		}
	})
}
