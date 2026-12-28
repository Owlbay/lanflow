package i18n

// English of the dialogs of a node and of the proxy chains
// (internal/view/proxies/manual_dialog.go, chains.go).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			"手动填写…": "Enter Manually…",
			"端口|节点": "Port",
		}
	})
}
