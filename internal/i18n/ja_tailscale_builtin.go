package i18n

// Japanese for 内置 Tailscale: the service and the settings row and sheet.
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			"内置 Tailscale": "内蔵 Tailscale",
			"auth key 格式不正确（不能含空白，通常以 tskey- 开头）。": "auth key の形式が正しくありません（空白は使えません。通常は tskey- で始まります）。",
			"内置 Tailscale 需要登录":                    "内蔵 Tailscale はログインが必要です",
			"内置 Tailscale 已连上 tailnet":             "内蔵 Tailscale が tailnet に接続しました",
			"检测到 Tailscale App 正在运行，内置 Tailscale 已暂停（二者只能用一个）。退出 Tailscale App 后，内置节点会自动启用；或关闭内置 Tailscale，改用「Tailscale 兼容」。": "Tailscale アプリの実行を検出したため、内蔵 Tailscale を一時停止しました（使えるのは一方だけです）。Tailscale アプリを終了すると内蔵ノードが自動で有効になります。または内蔵 Tailscale をオフにして「Tailscale 互換」を使ってください。",
			"内置 Tailscale 需要登录：在浏览器打开 %s 把这台设备加入 tailnet，或设置 auth key（只能由用户在设置页填写）。":                                          "内蔵 Tailscale はログインが必要です。ブラウザーで %s を開いてこの端末を tailnet に追加するか、auth key を設定してください（入力できるのは設定ページのユーザーのみです）。",
			"内置 Tailscale 需要登录，登录链接稍后出现在设置页。":                                                                                 "内蔵 Tailscale はログインが必要です。ログインリンクはまもなく設定ページに表示されます。",
			"内置 Tailscale 已登录，等待 tailnet 管理员批准这台设备。":                                                                          "内蔵 Tailscale はログイン済みで、tailnet 管理者によるこの端末の承認を待っています。",
			"内核未运行：内置 Tailscale 随内核启动。":                                                                                       "コアが実行されていません。内蔵 Tailscale はコアとともに起動します。",
			"内置 Tailscale 报告了错误：%s": "内蔵 Tailscale がエラーを報告しました：%s",
			"出口节点只用于自定义规则中指向 LANFLOW-TAILSCALE 的流量；其他流量仍按订阅规则走。":                                                                                                                    "出口ノードは、カスタムルールで LANFLOW-TAILSCALE に向けた通信にのみ使います。他の通信はサブスクリプションのルールに従います。",
			"已接受子网路由，但没有填写网段：请在「Tailscale 兼容 › 配置…」的子网路由中填写要经 tailnet 访问的网段（设置项 Tailscale.Routes），规则才会把它们交给内置节点。":                                                                   "サブネットルートを受け入れていますが、IP 範囲が未入力です。「Tailscale 互換 › 構成…」のサブネットルートに、tailnet 経由で接続する IP 範囲を入力してください（設定項目 Tailscale.Routes）。入力するとルールが内蔵ノードに振り分けます。",
			"内置模式的局限：只有经过 Lanflow 的流量（TUN、系统代理、设置了代理的应用）能访问 tailnet；本机不会以自己的身份成为 tailnet 节点，别的设备无法经 tailnet 访问本机的服务（SSH、文件共享），Taildrop 和 Tailscale SSH 不可用；退出 Lanflow 即断开 tailnet。": "内蔵モードの制限：tailnet に接続できるのは Lanflow を通る通信（TUN、システムプロキシ、プロキシを設定したアプリ）だけです。この端末は独自の tailnet ノードにはならないため、他の端末は tailnet 経由でこの端末のサービス（SSH、ファイル共有）に接続できず、Taildrop と Tailscale SSH は使えません。Lanflow を終了すると tailnet から切断します。",
			"检测到 Tailscale App，内置 Tailscale 已暂停":      "Tailscale アプリを検出し、内蔵 Tailscale を一時停止しました",
			"Tailscale App 已退出，内置 Tailscale 已启用":      "Tailscale アプリが終了し、内蔵 Tailscale を有効にしました",
			"设备名只能含字母、数字和连字符":                         "端末名には英字、数字、ハイフンのみ使えます",
			"请填写 http(s):// 开头的完整地址":                  "http(s):// で始まる完全なアドレスを入力してください",
			"请填写出口节点的 tailnet IP、设备名，或 auto:any":      "出口ノードの tailnet IP、端末名、または auto:any を入力してください",
			"检测到 Tailscale App 正在运行，内置节点已暂停（二者只能用一个）": "Tailscale アプリの実行中は内蔵ノードを一時停止します（使えるのは一方だけです）",
			"已登录，等待 tailnet 管理员批准这台设备":                "ログイン済み。tailnet 管理者の承認待ちです",
			"已连上 tailnet":   "tailnet に接続済み",
			"已停止":           "停止中",
			"正在连接 tailnet…": "tailnet に接続中…",
			"登录…":           "ログイン…",
			"在浏览器中登录":       "ブラウザーでログイン",
			"设备名":           "端末名",
			"在 tailnet 中显示的名字；留空为「本机名-lanflow」":                             "tailnet に表示する名前。空欄は「コンピューター名-lanflow」",
			"可选：tailnet IP、设备名或 auto:any；只用于自定义规则中指向 LANFLOW-TAILSCALE 的流量": "任意：tailnet IP、端末名、auto:any。カスタムルールで LANFLOW-TAILSCALE に向けた通信にのみ使います",
			"控制服务器": "コントロールサーバー",
			"可选：Headscale 等自建控制服务器的地址；留空使用 Tailscale 官方": "任意：Headscale など自前のコントロールサーバーのアドレス。空欄は Tailscale 公式",
			"接受子网路由":              "サブネットルートを受け入れる",
			"出口节点":                "出口ノード",
			"Auth key 已保存":        "Auth key を保存しました",
			"Auth key 已清除":        "Auth key を消去しました",
			"退出登录…":               "ログアウト…",
			"退出内置 Tailscale 的登录？": "内蔵 Tailscale からログアウトしますか？",
			"退出登录":                "ログアウト",
			"已退出内置 Tailscale 的登录": "内蔵 Tailscale からログアウトしました",
			"内置 Tailscale 配置已保存":  "内蔵 Tailscale の構成を保存しました",
		}
	})
}
