package i18n

// Japanese for Tailscale 兼容: the service and the settings row and sheet.
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			"检测到 Tailscale，已启用兼容模式":                                          "Tailscale を検出し、互換モードを有効にしました",
			"tailnet 地址和 MagicDNS 域名将直接经 Tailscale 访问，不经过 Lanflow 的节点和 TUN。": "tailnet アドレスと MagicDNS 名は Lanflow のノードと TUN を通さず、Tailscale 経由で直接接続します。",
			"Tailscale 正在使用出口节点":                                             "Tailscale が出口ノードを使用中です",
			"出口节点和 Lanflow 的 TUN 都会接管全部流量，同时开启会互相冲突。请在 Tailscale 中关闭出口节点，或关闭 Lanflow 的 TUN 只用系统代理。": "出口ノードと Lanflow の TUN はどちらも全通信を取り込むため、同時に使うと競合します。Tailscale で出口ノードをオフにするか、Lanflow の TUN をオフにしてシステムプロキシだけを使ってください。",
			"Tailscale 兼容设置未能生效": "Tailscale 互換の設定を適用できませんでした",
			"Tailscale 正在使用出口节点，接管了全部流量。请在 Tailscale 中关闭出口节点后再开启 Lanflow 的 TUN；不关闭时可只用系统代理，tailnet 仍可直接访问":                                                          "Tailscale が出口ノードを使い、全通信を取り込んでいます。Tailscale で出口ノードをオフにしてから Lanflow の TUN をオンにしてください。オフにしない場合はシステムプロキシだけを使えば、tailnet には直接接続できます",
			"Tailscale 兼容已关闭：tailnet 地址和 MagicDNS 域名按订阅规则处理，开启 TUN 时通常无法访问。":                                                                                        "Tailscale 互換はオフです。tailnet アドレスと MagicDNS 名はサブスクリプションのルールに従うため、TUN のオン中は通常接続できません。",
			"未检测到 Tailscale。Tailscale 连上后，Lanflow 会在 10 秒内自动应用兼容配置。":                                                                                                "Tailscale を検出できません。Tailscale が接続すると、Lanflow は 10 秒以内に互換構成を自動で適用します。",
			"Tailscale 正在使用出口节点：它和 Lanflow 的 TUN 不能同时开启。可关闭出口节点，或只用 Lanflow 的系统代理。":                                                                                 "Tailscale が出口ノードを使用中です。Lanflow の TUN とは同時に使えません。出口ノードをオフにするか、Lanflow のシステムプロキシだけを使ってください。",
			"未能确定 tailnet 的 MagicDNS 后缀（未找到 tailscale 命令行，也没有读到它的解析器）。经系统代理访问 tailnet 域名时，请把后缀（如 tail1234.ts.net）加入「Tailscale 兼容 › 配置…」的域名（设置项 Tailscale.Domains）。": "tailnet の MagicDNS サフィックスを特定できません（tailscale コマンドが見つからず、そのリゾルバーも読めません）。システムプロキシ経由で tailnet のドメインに接続するには、サフィックス（tail1234.ts.net など）を「Tailscale 互換 › 構成…」のドメインに追加してください（設定項目 Tailscale.Domains）。",
			"Windows 上不读取 Tailscale 的子网路由和拆分 DNS：需要时请在「Tailscale 兼容 › 配置…」中填写（设置项 Tailscale.Routes、Tailscale.Domains）。":                                             "Windows では Tailscale のサブネットルートとスプリット DNS を読み取りません。必要な場合は「Tailscale 互換 › 構成…」に入力してください（設定項目 Tailscale.Routes、Tailscale.Domains）。",
			"Tailscale 兼容":      "Tailscale 互換",
			"Tailscale 兼容配置":    "Tailscale 互換の構成",
			"Tailscale 兼容配置已保存": "Tailscale 互換の構成を保存しました",
			"关闭后 tailnet 地址和 MagicDNS 域名按订阅规则处理，开启 TUN 时通常无法访问":  "オフにすると tailnet アドレスと MagicDNS 名はサブスクリプションのルールに従い、TUN のオン中は通常接続できません",
			"已检测到 Tailscale（%s），正在使用出口节点：不能与 Lanflow 的 TUN 同时开启": "Tailscale を検出（%s）。出口ノードを使用中のため、Lanflow の TUN とは同時に使えません",
			"已检测到 Tailscale（%s）：%d 个网段、%d 个域名直接经 Tailscale 访问":   "Tailscale を検出（%s）：IP 範囲 %d 件、ドメイン %d 件は Tailscale 経由で直接接続します",
			"解析上述域名的 IPv4 DNS；留空则使用 MagicDNS（100.100.100.100）":   "上記ドメインを解決する IPv4 DNS。空欄は MagicDNS（100.100.100.100）",
			"子网路由": "サブネットルート",
			"第 %d 行不是有效的 IPv4 地址：%s": "%d 行目は有効な IPv4 アドレスではありません：%s",
		}
	})
}
