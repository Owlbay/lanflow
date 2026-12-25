package i18n

// Korean of the texts in en_tailscale_builtin.go.
func init() {
	register(KO, func() map[string]string {
		return map[string]string{
			"内置 Tailscale": "내장 Tailscale",
			"auth key 格式不正确（不能含空白，通常以 tskey- 开头）。": "auth key 형식이 올바르지 않습니다(공백 불가, 보통 tskey-로 시작).",
			"内置 Tailscale 需要登录":                    "내장 Tailscale 로그인이 필요합니다",
			"内置 Tailscale 已连上 tailnet":             "내장 Tailscale이 tailnet에 연결되었습니다",
			"检测到 Tailscale App 正在运行，内置 Tailscale 已暂停（二者只能用一个）。退出 Tailscale App 后，内置节点会自动启用；或关闭内置 Tailscale，改用「Tailscale 兼容」。": "Tailscale 앱이 실행 중이라 내장 Tailscale을 일시 중지했습니다(둘 중 하나만 사용 가능). Tailscale 앱을 종료하면 내장 노드가 자동으로 켜집니다. 또는 내장 Tailscale을 끄고 “Tailscale 호환”을 사용하세요.",
			"内置 Tailscale 需要登录：在浏览器打开 %s 把这台设备加入 tailnet，或设置 auth key（只能由用户在设置页填写）。":                                          "내장 Tailscale 로그인이 필요합니다. 브라우저에서 %s을(를) 열어 이 기기를 tailnet에 추가하거나 auth key를 설정하세요(사용자가 설정 페이지에서만 입력할 수 있습니다).",
			"内置 Tailscale 需要登录，登录链接稍后出现在设置页。":                                                                                 "내장 Tailscale 로그인이 필요합니다. 로그인 링크는 잠시 후 설정 페이지에 표시됩니다.",
			"内置 Tailscale 已登录，等待 tailnet 管理员批准这台设备。":                                                                          "내장 Tailscale에 로그인했으며 tailnet 관리자의 기기 승인을 기다리는 중입니다.",
			"内核未运行：内置 Tailscale 随内核启动。":                                                                                       "코어가 실행 중이 아닙니다. 내장 Tailscale은 코어와 함께 시작됩니다.",
			"内置 Tailscale 报告了错误：%s": "내장 Tailscale 오류: %s",
			"出口节点只用于自定义规则中指向 LANFLOW-TAILSCALE 的流量；其他流量仍按订阅规则走。":                                                                                                                    "출구 노드는 사용자 규칙에서 LANFLOW-TAILSCALE로 보내는 트래픽에만 사용합니다. 나머지 트래픽은 구독 규칙을 따릅니다.",
			"已接受子网路由，但没有填写网段：请在「Tailscale 兼容 › 配置…」的子网路由中填写要经 tailnet 访问的网段（设置项 Tailscale.Routes），规则才会把它们交给内置节点。":                                                                   "서브넷 경로를 수락했지만 입력한 대역이 없습니다. “Tailscale 호환 › 구성…”의 서브넷 경로에 tailnet으로 접속할 대역을 입력해야(설정 항목 Tailscale.Routes) 규칙이 내장 노드로 보냅니다.",
			"内置模式的局限：只有经过 Lanflow 的流量（TUN、系统代理、设置了代理的应用）能访问 tailnet；本机不会以自己的身份成为 tailnet 节点，别的设备无法经 tailnet 访问本机的服务（SSH、文件共享），Taildrop 和 Tailscale SSH 不可用；退出 Lanflow 即断开 tailnet。": "내장 모드의 제한: Lanflow를 거치는 트래픽(TUN, 시스템 프록시, 프록시를 설정한 앱)만 tailnet에 접근할 수 있습니다. 이 기기는 독립된 tailnet 노드가 되지 않아 다른 기기가 tailnet으로 이 기기의 서비스(SSH, 파일 공유)에 접근할 수 없고, Taildrop과 Tailscale SSH를 사용할 수 없습니다. Lanflow를 종료하면 tailnet 연결이 끊깁니다.",
			"检测到 Tailscale App，内置 Tailscale 已暂停":      "Tailscale 앱 감지됨, 내장 Tailscale 일시 중지",
			"Tailscale App 已退出，内置 Tailscale 已启用":      "Tailscale 앱이 종료되어 내장 Tailscale을 켰습니다",
			"设备名只能含字母、数字和连字符":                         "기기 이름에는 영문자, 숫자, 하이픈만 사용할 수 있습니다",
			"请填写 http(s):// 开头的完整地址":                  "http(s)://로 시작하는 전체 주소를 입력하세요",
			"请填写出口节点的 tailnet IP、设备名，或 auto:any":      "출구 노드의 tailnet IP, 기기 이름 또는 auto:any를 입력하세요",
			"检测到 Tailscale App 正在运行，内置节点已暂停（二者只能用一个）": "Tailscale 앱이 실행 중이라 내장 노드를 일시 중지했습니다(둘 중 하나만 사용 가능)",
			"已登录，等待 tailnet 管理员批准这台设备":                "로그인함. tailnet 관리자의 기기 승인을 기다리는 중",
			"已连上 tailnet":   "tailnet에 연결됨",
			"已停止":           "중지됨",
			"正在连接 tailnet…": "tailnet에 연결 중…",
			"登录…":           "로그인…",
			"在浏览器中登录":       "브라우저에서 로그인",
			"设备名":           "기기 이름",
			"在 tailnet 中显示的名字；留空为「本机名-lanflow」":                             "tailnet에 표시할 이름. 비우면 “컴퓨터 이름-lanflow”",
			"可选：tailnet IP、设备名或 auto:any；只用于自定义规则中指向 LANFLOW-TAILSCALE 的流量": "선택 사항: tailnet IP, 기기 이름 또는 auto:any. 사용자 규칙에서 LANFLOW-TAILSCALE로 보내는 트래픽에만 사용",
			"控制服务器": "제어 서버",
			"可选：Headscale 等自建控制服务器的地址；留空使用 Tailscale 官方": "선택 사항: Headscale 등 자체 제어 서버 주소. 비우면 Tailscale 공식 서버",
			"接受子网路由":              "서브넷 경로 수락",
			"出口节点":                "출구 노드",
			"Auth key 已保存":        "Auth key를 저장했습니다",
			"Auth key 已清除":        "Auth key를 지웠습니다",
			"退出登录…":               "로그아웃…",
			"退出内置 Tailscale 的登录？": "내장 Tailscale에서 로그아웃할까요?",
			"退出登录":                "로그아웃",
			"已退出内置 Tailscale 的登录": "내장 Tailscale에서 로그아웃했습니다",
			"内置 Tailscale 配置已保存":  "내장 Tailscale 구성을 저장했습니다",
		}
	})
}
