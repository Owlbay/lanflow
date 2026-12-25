package i18n

// English of the dialogs of subscriptions (internal/view/subs).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			"粘贴":         "Paste",
			"原始内容，未应用覆写": "Original content, overrides not applied",
			"留空保留全部":     "Empty keeps all",
			"按顺序用正则替换节点名称，可用 $1 引用分组。": "Renames nodes with these regexes in order; $1 refers to a group.",
			"请填写要查找的内容。":               "Enter what to find.",
			"移除 %s":                    "Remove %s",
		}
	})
}
