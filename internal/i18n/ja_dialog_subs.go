package i18n

// Japanese of the dialogs of subscriptions (internal/view/subs).
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			"粘贴":         "貼り付け",
			"原始内容，未应用覆写": "オーバーライド適用前の元の内容",
			"留空保留全部":     "空欄ですべて保持",
			"按顺序用正则替换节点名称，可用 $1 引用分组。": "正規表現でノード名を順に置換します。$1 でグループを参照できます。",
			"请填写要查找的内容。":               "検索する内容を入力してください。",
			"移除 %s":                    "%s を削除",
		}
	})
}
