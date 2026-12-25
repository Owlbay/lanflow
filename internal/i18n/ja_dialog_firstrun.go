package i18n

// Japanese of the update notes dialog and 反馈问题
// (internal/view/shell_update_dialog.go, feedback.go).
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			"在浏览器中查看全部更新": "ブラウザーですべての変更を見る",
			"附带诊断信息":      "診断情報を添付",
			"脱敏后的设置与配置、内核的警告和错误、网络状态": "秘匿処理済みの設定と構成、コアの警告とエラー、ネットワーク状態",
		}
	})
}
