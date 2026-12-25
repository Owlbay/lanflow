package i18n

// Japanese of the phone's 更多 and 概览.
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			"搜索页面":    "ページを検索",
			"没有匹配的页面": "一致するページはありません",
			"%d 个错误":  "エラー %d 件",
			"有新版本":    "新バージョン",
			"电池":      "バッテリー",
			"受限":      "制限あり",
			"已连接":     "接続済み",
			"未连接":     "未接続",
			"正在连接…":   "接続中…",
			"连接出错":    "接続エラー",
			"筛选连接":    "接続を絞り込み",
			"全部断开…":   "すべて切断…",
			"连接 VPN":  "VPN に接続",
			"断开 VPN":  "VPN を切断",
		}
	})
}
