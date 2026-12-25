package i18n

// Japanese of the dialogs of a node and of the proxy chains
// (internal/view/proxies/manual_dialog.go, chains.go).
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			"手动填写…": "手動で入力…",
			"端口|节点": "ポート",
		}
	})
}
