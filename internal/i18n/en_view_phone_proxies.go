package i18n

// English of the 代理 page on a phone (internal/view/proxies/phone.go).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			"%d 个节点|one": "%d node",
			"没有代理组":      "No Proxy Groups",
		}
	})
}
