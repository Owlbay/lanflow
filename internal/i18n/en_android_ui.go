package i18n

// English for the Android Material 3 UI, per-app proxy configuration,
// notification split-speed stats, and battery management strategy.
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			// internal/app/android.go
			"核心进程已退出": "Core process exited",

			// internal/platform/tunnel/tunnel_android.go
			"澜流 · %s":                "Lanflow · %s",
			"VPN 运行中":                "VPN Running",
			"代理 ↑%s ↓%s\n直连 ↑%s ↓%s": "Proxy ↑%s ↓%s\nDirect ↑%s ↓%s",
			"%d 个连接":                 "%d connections",
			"%d 个连接|one":             "%d connection",
			"停止":                     "Stop",
			"模式：%s":                  "Mode: %s",
			"未选择节点":                  "No node selected",
			"点击按钮开启代理":               "Tap power to connect",

			// internal/view/overview/phone.go (appearance quick switch)
			"切换外观": "Switch appearance",

			// internal/view/settings/phone_android_ui.go (draft of the app list)
			"应用更改":        "Apply Changes",
			"应用更改（已选 %d）": "Apply Changes (%d selected)",
			"还没有选择已安装的应用：在选择之前，所有应用都会走代理。": "No installed app is selected yet: until one is, every app goes through the proxy.",

			// internal/view/overview/phone.go
			"活动连接":              "Active Connections",
			"活动连接，打开连接页":        "Active connections, open Connections",
			"未运行":               "Not running",
			"内存 %s":             "Memory %s",
			"本次流量，打开统计页":        "Session traffic, open Stats",
			"本次流量":              "Session Traffic",
			"分应用代理设置":           "Per-app proxy settings",
			"分应用代理":             "Per-App Proxy",
			"电池策略设置":            "Battery policy settings",
			"电池策略":              "Battery Strategy",
			"正在启动内核并建立 VPN 隧道…": "Starting core and establishing VPN tunnel…",
			"轻点开启代理（同步启动内核）":    "Tap to enable proxy (starts core together)",
			"开启 VPN 后显示分流速率":    "Enable VPN to show live split speeds",
			"分流统计":              "Split Stats",
			"全部应用":              "All Apps",
			"性能优先":              "Performance",

			// internal/view/settings/phone_android_ui.go
			"仅 %d 个应用":      "Only %d apps",
			"仅 %d 个应用|one":  "Only %d app",
			"绕过 %d 个应用":     "Bypass %d apps",
			"绕过 %d 个应用|one": "Bypass %d app",
			"省电":            "Power Saver",
			"均衡":            "Balanced",
			"高频刷新实时统计与通知栏速度，响应最快但耗电略高":              "High-frequency traffic and notification updates for fastest response at higher battery cost",
			"降低后台轮询与通知栏刷新频率，减少唤醒以延长续航":              "Lower background polling and notification refresh rates to reduce wakeups and extend battery life",
			"自动平衡实时统计响应速度与后台电量消耗":                   "Balances live stats responsiveness against background battery consumption",
			"控制哪些 Android 应用通过 VPN 隧道访问网络，支持一键自动选取": "Control which Android apps route through VPN with one-tap smart presets",
			"分应用代理规则": "Per-App Proxy Rules",
			"支持自动选取国内外应用、白名单与黑名单": "Supports one-tap domestic/overseas presets, allowlist, and blocklist",
			"智能推荐": "Smart Presets",
			"无需逐个翻找，自动识别并勾选常见国内/海外应用":  "Automatically match and select common domestic or overseas apps",
			"自动绕过国内应用（推荐）":             "Auto-Bypass Domestic Apps (Recommended)",
			"自动仅代理海外应用":                "Auto-Proxy Overseas Apps Only",
			"自动选取":                     "Auto-Select",
			"未匹配到常见预设应用，请手动勾选":         "No preset apps matched; please select manually",
			"已自动选中 %d 个国内应用绕过代理":       "Auto-selected %d domestic apps to bypass proxy",
			"已自动选中 %d 个海外应用走代理":        "Auto-selected %d overseas apps to route via proxy",
			"通知栏统计":                    "Notification Stats",
			"通知栏实时速度":                  "Notification Live Speed",
			"在常驻 VPN 通知中显示代理与直连分流实时速度": "Show live proxy and direct split speeds in the persistent VPN notification",
			"电池管理":                     "Battery Management",
			"保持后台唤醒锁":                  "Keep Partial WakeLock",
			"启用部分唤醒锁防止息屏断流，可能增加电量消耗":   "Hold a partial WakeLock to prevent screen-off drops; may increase battery usage",
			"受限（可能被系统休眠）":              "Restricted (may be slept by system)",
			"已忽略电池优化":                  "Battery optimization ignored",
			"系统电池优化":                   "System Battery Optimization",
			"请求忽略电池优化…":                "Request Ignore Battery Optimization…",
			"仅代理已选应用":                  "Proxy Selected Apps Only",
			"绕过已选应用":                   "Bypass Selected Apps",
			"分流模式":                     "App Routing Mode",
			"切换模式或已选应用后，若 VPN 正在运行将自动重建隧道使其生效": "Changing mode or selected apps automatically restarts the VPN tunnel if running",
			"系统应用":   "System Apps",
			"绕过系统应用": "Bypass System Apps",
			"允许未显式加入规则的系统应用直接连接网络": "Allow system apps not explicitly listed to connect directly",
			"显示系统应用": "Show System Apps",
			"在下方列表中同时显示系统预装应用": "Also show preinstalled system apps in the list below",
			"搜索应用名称或包名":        "Search app name or package",
			"搜索应用":             "Search apps",
			"清空已选":             "Clear selected apps",
			"正在读取已安装应用…":       "Loading installed apps…",
			"重试加载应用列表":         "Retry loading apps",
			"没有匹配的应用":          "No matching apps",
			"已安装应用（已选 %d）":     "Installed Apps (%d selected)",

			// Android in-app APK update
			"尚未授予「安装未知应用」权限，请在系统设置中允许后再次点击安装":    "Permission to install unknown apps is not granted; enable it in system settings and tap install again",
			"安装包签名与当前版本不一致，无法直接覆盖更新；请先备份设置后卸载重装": "Installer signature does not match the installed app; back up your settings, uninstall, and reinstall",
			"安装包与当前版本包名不一致（如调试版与正式版），无法直接覆盖更新":   "Installer package ID does not match the current build (e.g. debug vs. release); cannot update in place",
			"安装包版本号低于当前版本，无法降级安装":                "Installer version is older than the current version; downgrade is not allowed",
			"安装包文件无效或已损坏，请重新下载":                  "Installer package is invalid or corrupted; please download again",
			"当前构建不支持应用内安装 APK":                   "This build does not support in-app APK installation",
			"安装包 SHA-256 校验不匹配":                  "APK SHA-256 checksum mismatch",
			"安装包体积异常过大":                          "APK file size is unexpectedly large",
			"下载的安装包为空":                           "Downloaded APK file is empty",
			"有新版本 %s，点击「下载并安装」更新":                "Version %s is available; tap Download & Install to update",
			"新版本 %s 已下载，请在系统弹窗中点击「更新」":           "Version %s downloaded; tap Update in the system prompt",
			"点击安装":     "Install Update",
			"下载并安装":    "Download & Install",
			"前往发布页下载…": "Download on Release Page…",
		}
	})
}
