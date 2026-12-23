package i18n

// English of the phone layout of the 订阅, 聚合订阅 and 规则 pages
// (internal/view/subs/phone.go, internal/view/rules/phone.go).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			// internal/view/subs/phone.go
			"把多个订阅和节点合成一个，自己决定节点、代理组和分流规则。": "Combine several subscriptions and nodes into one, with the nodes, proxy groups and routing rules you choose.",
		}
	})
}
