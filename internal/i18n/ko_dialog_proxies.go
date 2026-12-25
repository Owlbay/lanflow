package i18n

// Korean of the dialogs of a node and of the proxy chains
// (internal/view/proxies/manual_dialog.go, chains.go).
func init() {
	register(KO, func() map[string]string {
		return map[string]string{
			"手动填写…": "직접 입력…",
			"端口|节点": "포트",
		}
	})
}
