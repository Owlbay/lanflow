package i18n

// Japanese of the texts added while integrating the review fixes.
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			// internal/view/agents.go
			"这是一项影响较大的操作（导入或切换订阅、覆写、内核启停、系统代理、TUN）。允许只对这次连接有效，不受「始终允许」影响。":                                                                           "これは影響の大きい操作（サブスクリプションの読み込み・切り替え、オーバーライド、コアの起動と停止、システムプロキシ、TUN）です。許可はこの接続にのみ有効で、「常に許可」の対象外です。",
			"一个脚本或其他程序通过 lanflow ctl 请求执行影响较大的操作（导入或切换订阅、覆写、内核启停、系统代理、TUN）。「仅本次」只对这一次运行有效；选择「始终允许」后，之后通过 lanflow ctl 运行的这类操作都不再询问，可在 设置 › Agent 撤销。": "スクリプトなどのプログラムが lanflow ctl で影響の大きい操作（サブスクリプションの読み込み・切り替え、オーバーライド、コアの起動と停止、システムプロキシ、TUN）の実行を求めています。「今回のみ」はこの 1 回だけに有効です。「常に許可」を選ぶと、以後 lanflow ctl で実行するこの種の操作は確認されません。「設定 › Agent」で取り消せます。",
		}
	})
}
