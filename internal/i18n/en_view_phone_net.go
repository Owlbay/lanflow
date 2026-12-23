package i18n

// English of the phone layouts of the 网络, 统计 and 检测 pages
// (internal/view/netpage, stats and probe with env.Env.Phone).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			// internal/view/netpage/page.go
			"「%s」的操作": "Actions for “%s”",

			// internal/view/stats/phone.go
			"另有 %d 项未列出，搜索可以找到":     "%d more not listed; search to find them",
			"另有 %d 项未列出，搜索可以找到|one": "%d more not listed; search to find it",
		}
	})
}
