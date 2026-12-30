package i18n

// English of the 概览 page and its exit globe (internal/view/overview).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			// internal/view/overview/exitmap.go
			"出口地图": "Exit Map",
			"实测出口": "Measure Exits",
			"经各出口访问 Cloudflare trace，测出真实出口位置": "Reach Cloudflare trace through each exit to find its real location",
			"实测中…":       "Measuring…",
			"查看经 %s 的连接": "Show connections via %s",
			"%s（推测）":     "%s (guessed)",
			"。拖动可旋转地球，滚轮缩放，双击复位":   ". Drag to turn the globe, scroll to zoom, double-click to reset.",
			"。左右滑动可旋转地球，双指缩放，双击复位": ". Swipe left or right to turn the globe, pinch to zoom, double-tap to reset.",
			"放大":   "Zoom in",
			"缩小":   "Zoom out",
			"复位视角": "Reset view",
			"地球全景": "Whole globe",

			// internal/view/overview/exitmap_list.go
			"流量不经过节点":         "Traffic bypasses the nodes",
			"暂无路由":            "No Routes",
			"%s：%s，在代理页查看":    "%s: %s, see Proxies",
			"位置未知":            "Unknown location",
			"%s · %d 个连接":     "%s · %d connections",
			"%s · %d 个连接|one": "%s · %d connection",
			"经中转 · %s":        "Via relay · %s",

			// internal/view/overview/exitmap_routes.go
			"：从你所在的%s": ": from your location in %s",
			"到%s":      " to %s",

			// internal/view/overview/page.go
			"正在下载内核":           "Downloading Core",
			"未找到 Mihomo 内核：%s": "Mihomo core not found: %s",
			"选择内核文件":           "Choose Core File",
			"已选择内核文件":          "Core file chosen",
			"到期 %s":            "Expires %s",
			"实时速度":             "Live Speed",
			"地图上的「你」按系统时区推测":   "“You” on the map is a guess from the system time zone",
			"你的位置：未知":          "Your location: unknown",

			"内核开关":        "Core switch",
			"系统代理开关":      "System proxy switch",
			"当前订阅，打开订阅页":  "Current subscription, opens Subscriptions",
			"尚未选择订阅":      "No subscription selected",
			"现在":          "now",
			"TUN 模式开关":    "TUN mode switch",
			"首次开启需安装权限组件": "Installs a helper on first use",

			"同步文件有待确认的改动，输入同步口令后可验证": "The sync file has a change to confirm. Enter the sync passphrase to verify it",
			"拖动调整宽度，双击复位":            "Drag to resize, double-click to reset",
			"接管所有应用的流量":              "Captures the traffic of every app",

			// internal/view/overview/herotags.go
			"IP 质量":                   "IP quality",
			"IP 质量 · %s 风险分 %d / 100": "IP quality · %s risk score %d / 100",
			"优|IP 质量":                 "Good",
			"一般|IP 质量":                "Fair",
			"差|IP 质量":                 "Poor",

			// internal/view/overview/hero.go
			"再点一次可取消":          "Tap again to cancel",
			"切换节点":             "Switch Node",
			"打开系统代理":           "Turn On System Proxy",
			"已运行":              "Uptime",
			"内存":               "Memory",
			"组织":               "Org",
			"端口 %d":            "Port %d",
			"应用|内存":            "App",
			"节点|概览":            "Nodes",
			"个|节点":             "in total",
			"可用 %d":            "Available %d",
			"超时 %d":            "Timeout %d",
			"未测 %d":            "Untested %d",
			"节点，打开代理页":         "Nodes, open Proxies",
			"%d 个节点，打开代理页":     "%d nodes, open Proxies",
			"%d 个节点，打开代理页|one": "%d node, open Proxies",
			"可改用 %d，或退出占用它的程序": "Use %d instead, or quit the program that holds it",
			"换端口": "Change Port",
			"重试":  "Retry",
			"Mihomo 内核文件不存在或无法执行": "The Mihomo core file does not exist or cannot run",

			// internal/view/overview/tiles.go
			"本次 %s":            "Session %s",
			"%s，最近 60 秒":       "%s, last 60 seconds",
			"接管全部流量":           "Takes all traffic",
			"读出域名":             "Reads domains",
			"解密 HTTPS":         "Decrypts HTTPS",
			"%d 个连接，打开连接页":     "%d connections, opens Connections",
			"%d 个连接，打开连接页|one": "%d connection, opens Connections",
			"个|连接":             "open",
			"走代理 %d":           "Proxied %d",
			"直连 %d":            "Direct %d",

			// internal/view/overview/traffic.go
			"今天的流量":       "Traffic Today",
			"今天的流量，打开统计页": "Traffic today, opens Stats",
			"下载 %s，上传 %s": "%s down, %s up",

			// internal/view/overview/drag.go
			"恢复默认排列":  "Reset Layout",
			"拖动排序：%s": "Drag to reorder: %s",
			"拖动调整顺序":  "Drag to reorder",
			"连接状态":    "Connection Status",
			"分流速率":    "Traffic Split",

			// internal/view/overview/welcome.go
			"先复制机场提供的订阅链接": "Copy the subscription link from your provider first",
			"从剪贴板导入":       "Import from Clipboard",
			"输入链接…":        "Enter Link…",
			"选择文件…":        "Choose File…",
			"剪贴板里没有订阅链接":   "No subscription link on the clipboard",

			// internal/view/overview/guide.go
			"下一步":   "Next",
			"跳过|引导": "Skip",
			"打开后，浏览器等应用才会走代理":    "Browsers and other apps use the proxy only while it is on",
			"系统询问时点「允许」":         "Tap Allow when the system asks",
			"系统询问时点「确定」":         "Tap OK when the system asks",
			"选择节点":               "Choose a Node",
			"在「代理」里点一下就换，延迟越低越快": "Tap one in Proxies to switch; lower latency is faster",
			"第 %d 步，共 %d 步":      "Step %d of %d",
			"确定":                 "OK",
			"不允许":                "Don’t Allow",

			// the VPN of a phone (hero.go, guide.go)
			"等待你允许 VPN|按钮":                "Waiting for permission",
			"没有允许 VPN，无法连接":               "VPN not allowed, so Lanflow can’t connect",
			"首次连接，系统会询问是否允许 VPN。流量在本机处理。": "The first time, the system asks to allow a VPN. Traffic is handled on this device.",
			"设备管理策略不允许添加 VPN":             "Device management doesn’t allow adding a VPN",
		}
	})
}
