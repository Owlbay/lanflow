package i18n

// Japanese of the phone layout of the 订阅, 聚合订阅 and 规则 pages.
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			"把多个订阅和节点合成一个，自己决定节点、代理组和分流规则。": "複数のサブスクリプションとノードを 1 つにまとめ、ノード、プロキシグループ、ルーティングルールを自由に決められます。",
		}
	})
}
