package i18n

// English of the window shell (internal/view): the sidebar, dialogs, toasts and the tray menu.
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			// internal/view/importlink.go
			"松开以导入":                  "Drop to Import",
			"支持 .yaml / .yml 文件":     ".yaml / .yml files",
			"只能导入 .yaml / .yml 配置文件": "Only .yaml / .yml config files can be imported",

			// internal/view/kit.go
			"测速中": "Testing latency",

			// internal/view/shell.go
			"全局快捷键保持关闭。":    "The global shortcut stays off.",
			"仍使用原来的快捷键 %s。": "The previous shortcut %s stays in use.",
			"无法注册快捷键 %s：可能已被其他应用占用。%s可以换一个组合键再试。": "Could not register the shortcut %s: another app may hold it. %s Try another combination.",
			"标题栏": "Title bar",

			// internal/view/shell_close.go
			"继续运行":                   "Keep Running",
			"关闭窗口后继续运行？":             "Keep running after the window closes?",
			"Lanflow 会留在菜单栏，代理不中断。":  "Lanflow stays in the menu bar and the proxy keeps working.",
			"Lanflow 会留在通知区域，代理不中断。": "Lanflow stays in the notification area and the proxy keeps working.",

			// internal/view/shell_dialogs.go
			"退出后将关闭系统代理": "Quitting turns off the system proxy",
			"内核也会停止。":    "The core stops too.",
			"退出":         "Quit",
			"查看详情":       "Details",
			"系统代理未恢复":    "System Proxy Not Restored",
			"上次未正常退出，系统代理仍指向 127.0.0.1:%d，部分应用可能无法联网。": "Lanflow did not quit properly last time. The system proxy still points at 127.0.0.1:%d, so some apps may not reach the network.",
			"保持开启并启动内核": "Keep On and Start Core",
			"恢复为关闭":     "Turn Off",
			"「%s」更新后的配置未通过校验，已继续使用上次的配置。": "The updated config of “%s” failed validation; the previous config stays in use.",
			"「%s」的配置未通过校验，已继续使用「%s」。":     "The config of “%s” failed validation; “%s” stays in use.",
			"「%s」的配置未通过校验，当前配置保持不变。":      "The config of “%s” failed validation; the current config is unchanged.",
			"配置未通过校验，当前配置保持不变。":           "The config failed validation; the current config is unchanged.",

			// internal/view/shell_sidebar.go, internal/view/env/connstate.go
			"没有应用走代理": "No apps using proxy",
			"%s模式":    "%s mode",
			"状态：回到概览": "Status: back to Overview",

			// internal/view/shell_update.go
			"Lanflow 有新版本 %s": "Lanflow %s is available",

			// internal/view/shortcuts.go
			"「%s」测速完成":     "\"%s\" delay test done",
			"该动作的快捷键保持关闭。": "The shortcut for this action stays off.",
			"没有可测速的代理组":    "No proxy group to test",

			// internal/view/tray.go
			"● 运行中 · ↓ %s": "● Running · ↓ %s",
			"运行中 · ↓ %s":   "Running · ↓ %s",
			"◌ 启动中…":       "◌ Starting…",
			"● 内核异常":       "● Core error",
			"● 未找到内核":      "● Core not found",
			"○ 未启动":        "○ Not running",
			"无":            "None",
			"订阅：%s":        "Subscription: %s",
			"打开 Lanflow":   "Open Lanflow",
		}
	})
}
