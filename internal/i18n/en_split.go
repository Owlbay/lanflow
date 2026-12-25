package i18n

// English of the two-process app (docs/service-split.md S2/S3): the
// window's connection to the service (main_split.go,
// internal/app/remote) and the service's tray consent items
// (internal/view/background.go).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			"与 Lanflow 后台服务的连接已断开，正在重新连接": "Lost the connection to Lanflow's background service; reconnecting",
			"已重新连接 Lanflow 后台服务":          "Reconnected to Lanflow's background service",
			"待授权：%s…":                     "Waiting for permission: %s…",
			"需要重启 Lanflow 后台服务":           "Lanflow's background service needs a restart",
			"后台服务的版本（%s）与界面（%s）不一致，通常是更新后旧的后台服务还在运行。重启后台服务时内核会短暂停止。": "The background service (%s) and the window (%s) are different versions, usually because the old service kept running after an update. Restarting the service stops the core briefly.",
			"重启后台服务":                     "Restart service",
			"无法启动 Lanflow 后台服务: %w":      "Could not start Lanflow's background service: %w",
			"Lanflow 以单进程方式运行，已显示它自己的窗口": "Lanflow runs as a single process and showed its own window",
			"Lanflow 后台服务正在运行，但无法连接（%s）。请在活动监视器或任务管理器中结束 Lanflow 后再打开。": "Lanflow's background service is running but does not answer (%s). End Lanflow in Activity Monitor or Task Manager, then open it again.",
			"无法结束旧的 Lanflow 后台服务: %w":                "Could not end the old background service of Lanflow: %w",
			"旧的 Lanflow 后台服务没有退出":                    "The old background service of Lanflow did not quit",
			"另一个旧版本的 Lanflow 正在运行：请先退出它，再打开 Lanflow": "An older version of Lanflow is running: quit it first, then open Lanflow again.",
			"另一份 Lanflow 正在运行（%s）。开发版不会结束它：请先退出它再运行开发版，或设置 LANFLOW_FAKE=1 改用模拟数据。": "Another copy of Lanflow is running (%s). A development build does not end it: quit it before you run this one, or set LANFLOW_FAKE=1 to use sample data.",
			"已取消管理员授权":   "Administrator authorization canceled",
			"无法以管理员身份启动": "Could not launch as administrator",
		}
	})
}
