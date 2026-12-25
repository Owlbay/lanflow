package i18n

// Korean of the texts in en_tailscale.go.
func init() {
	register(KO, func() map[string]string {
		return map[string]string{
			"检测到 Tailscale，已启用兼容模式":                                          "Tailscale을 감지해 호환 모드를 켰습니다",
			"tailnet 地址和 MagicDNS 域名将直接经 Tailscale 访问，不经过 Lanflow 的节点和 TUN。": "이제 tailnet 주소와 MagicDNS 도메인은 Lanflow의 노드와 TUN을 거치지 않고 Tailscale로 직접 접속합니다.",
			"Tailscale 正在使用出口节点":                                             "Tailscale이 출구 노드를 사용 중입니다",
			"出口节点和 Lanflow 的 TUN 都会接管全部流量，同时开启会互相冲突。请在 Tailscale 中关闭出口节点，或关闭 Lanflow 的 TUN 只用系统代理。": "출구 노드와 Lanflow의 TUN은 모두 전체 트래픽을 처리하므로 함께 켜면 충돌합니다. Tailscale에서 출구 노드를 끄거나, Lanflow의 TUN을 끄고 시스템 프록시만 사용하세요.",
			"Tailscale 兼容设置未能生效": "Tailscale 호환 설정을 적용하지 못했습니다",
			"Tailscale 正在使用出口节点，接管了全部流量。请在 Tailscale 中关闭出口节点后再开启 Lanflow 的 TUN；不关闭时可只用系统代理，tailnet 仍可直接访问":                                                          "Tailscale이 출구 노드를 사용해 전체 트래픽을 처리하고 있습니다. Tailscale에서 출구 노드를 끈 뒤 Lanflow의 TUN을 켜세요. 끄지 않으려면 시스템 프록시만 사용하면 되며 tailnet에는 계속 직접 접속할 수 있습니다",
			"Tailscale 兼容已关闭：tailnet 地址和 MagicDNS 域名按订阅规则处理，开启 TUN 时通常无法访问。":                                                                                        "Tailscale 호환이 꺼져 있습니다. tailnet 주소와 MagicDNS 도메인은 구독 규칙을 따르며 TUN을 켜면 대개 접속할 수 없습니다.",
			"未检测到 Tailscale。Tailscale 连上后，Lanflow 会在 10 秒内自动应用兼容配置。":                                                                                                "Tailscale이 감지되지 않았습니다. Tailscale이 연결되면 Lanflow가 10초 안에 호환 구성을 자동 적용합니다.",
			"Tailscale 正在使用出口节点：它和 Lanflow 的 TUN 不能同时开启。可关闭出口节点，或只用 Lanflow 的系统代理。":                                                                                 "Tailscale이 출구 노드를 사용 중이라 Lanflow의 TUN과 함께 켤 수 없습니다. 출구 노드를 끄거나 Lanflow의 시스템 프록시만 사용하세요.",
			"未能确定 tailnet 的 MagicDNS 后缀（未找到 tailscale 命令行，也没有读到它的解析器）。经系统代理访问 tailnet 域名时，请把后缀（如 tail1234.ts.net）加入「Tailscale 兼容 › 配置…」的域名（设置项 Tailscale.Domains）。": "tailnet의 MagicDNS 접미사를 확인하지 못했습니다(tailscale 명령줄을 찾지 못했고 해당 리졸버도 읽지 못함). 시스템 프록시로 tailnet 도메인에 접속하려면 “Tailscale 호환 › 구성…”의 도메인에 접미사(예: tail1234.ts.net)를 추가하세요(설정 항목 Tailscale.Domains).",
			"Windows 上不读取 Tailscale 的子网路由和拆分 DNS：需要时请在「Tailscale 兼容 › 配置…」中填写（设置项 Tailscale.Routes、Tailscale.Domains）。":                                             "Windows에서는 Tailscale의 서브넷 경로와 분할 DNS를 읽지 않습니다. 필요하면 “Tailscale 호환 › 구성…”에 입력하세요(설정 항목 Tailscale.Routes, Tailscale.Domains).",
			"Tailscale 兼容":      "Tailscale 호환",
			"Tailscale 兼容配置":    "Tailscale 호환 구성",
			"Tailscale 兼容配置已保存": "Tailscale 호환 구성을 저장했습니다",
			"关闭后 tailnet 地址和 MagicDNS 域名按订阅规则处理，开启 TUN 时通常无法访问":  "끄면 tailnet 주소와 MagicDNS 도메인은 구독 규칙을 따르며 TUN을 켜면 대개 접속할 수 없습니다",
			"已检测到 Tailscale（%s），正在使用出口节点：不能与 Lanflow 的 TUN 同时开启": "Tailscale 감지됨(%s), 출구 노드 사용 중: Lanflow의 TUN과 함께 켤 수 없습니다",
			"已检测到 Tailscale（%s）：%d 个网段、%d 个域名直接经 Tailscale 访问":   "Tailscale 감지됨(%s): 대역 %d개, 도메인 %d개를 Tailscale로 직접 접속",
			"解析上述域名的 IPv4 DNS；留空则使用 MagicDNS（100.100.100.100）":   "위 도메인을 해석할 IPv4 DNS. 비우면 MagicDNS(100.100.100.100) 사용",
			"子网路由": "서브넷 경로",
			"第 %d 行不是有效的 IPv4 地址：%s": "%d번째 줄이 유효한 IPv4 주소가 아닙니다: %s",
		}
	})
}
