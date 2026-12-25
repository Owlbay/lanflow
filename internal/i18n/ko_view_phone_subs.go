package i18n

// Korean of the texts in en_view_phone_subs.go.
func init() {
	register(KO, func() map[string]string {
		return map[string]string{
			"把多个订阅和节点合成一个，自己决定节点、代理组和分流规则。": "여러 구독과 노드를 하나로 합치고 노드, 프록시 그룹, 라우팅 규칙을 직접 정합니다.",
		}
	})
}
