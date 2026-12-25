package i18n

// Japanese of the DNS, 嗅探, 覆写 and 高级 tabs on a phone.
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			"两个字母的国家代码，例如 CN": "2 文字の国コード（例：CN）",
			"删除此项":   "削除",
			"删除覆写":   "オーバーライドを削除",
			"启用":     "有効化",
			"已启用":    "有効",
			"添加服务器…": "サーバーを追加…",
			"端口用逗号分隔，可写范围，例如 80, 8080-8880": "ポートはカンマ区切り、範囲も可。例：80, 8080-8880",
			"编辑 YAML…": "YAML を編集…",
			"编辑脚本…":    "スクリプトを編集…",
		}
	})
}
