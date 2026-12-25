package i18n

// English of 反馈问题: the service's messages (internal/app/feedback.go,
// errlog.go) and the dialog and settings (internal/view/feedback.go).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			// internal/app/errlog.go, feedback.go
			"上次异常退出，是否反馈？":                "Lanflow quit unexpectedly last time. Report it?",
			"生成反馈报告失败：%v":                 "Failed to build the feedback report: %v",
			"反馈报告太大（%s），请取消勾选日志或诊断信息后重试。": "The feedback report is too large (%s). Leave out the log or the diagnostics and try again.",
			"找不到这份反馈报告，请重新生成。":            "This feedback report is no longer available; build it again.",
			"还没有设置上报地址：请在 设置 › 关于 › 反馈上报 中填写，或把报告保存到文件后手动发送。": "No report endpoint is set: enter one in Settings › About › Feedback reporting, or save the report to a file and send it yourself.",
			"上报地址无效：%s":          "Invalid report endpoint: %s",
			"上报地址必须使用 https。":    "The report endpoint must use https.",
			"连接上报服务器失败：%v":       "Could not reach the report server: %v",
			"上报服务器繁忙，请在 %s 后重试。": "The report server is busy; try again in %s.",
			"上报服务器繁忙（429）。":      "The report server is busy (429).",
			"上报服务器出错（%d）：%s":     "The report server failed (%d): %s",
			"上报服务器拒绝了报告（%d）：%s":  "The report server refused the report (%d): %s",
			// internal/view/feedback.go
			"反馈问题":             "Report a problem",
			"反馈问题|标题":          "Report a Problem",
			"反馈问题|短":           "Feedback",
			"反馈问题…":            "Report a Problem…",
			"在 GitHub 上点 Star": "Star on GitHub",
			"打开 GitHub":        "Open GitHub",
			"不用了":              "No thanks",
			"反馈…":              "Report…",
			"反馈会附上崩溃记录，发送前可以查看全部内容。":     "A report includes the crash record, and you can review everything before it is sent.",
			"上次 Lanflow 意外退出（%s）。":       "Lanflow quit unexpectedly last time (%s).",
			"问题描述":                       "Description",
			"例如：开启 TUN 后部分网站打不开，重启内核后恢复": "For example: some sites stop loading with TUN on, restarting the core fixes it",
			"联系方式": "Contact",
			"邮箱或其他联系方式（可选）":           "Email or other contact (optional)",
			"附带最近的 Lanflow 运行日志（已脱敏）": "Include Lanflow's recent run log (redacted)",
			"最近的错误记录（至多 %d 条）会一并附上":   "The recent error records (up to %d) are included",
			"节点地址、密码、订阅链接和令牌会被去除，公网 IP 会被遮盖；不包含连接明细和访问过的域名。": "Node addresses, passwords, subscription links and tokens are removed and public IP addresses masked; connection details and visited domains are not included.",
			"预览将要发送的内容":                        "Preview What Will Be Sent",
			"未设置上报地址，只能保存到文件":                  "no endpoint set, can only be saved to a file",
			"将发送到 %s":                          "will be sent to %s",
			"报告 %s · 共 %s · %s":                "Report %s · %s · %s",
			"附件：诊断包 diagnostics.tar.gz，%d 个文件": "Attachment: diagnostics bundle diagnostics.tar.gz, %d files",
			"正在发送":                             "Sending",
			"正在保存":                             "Saving",
			"保存到文件…":                           "Save to File…",
			"发送":                               "Send",
			"反馈已发送":                            "Report sent",
			"这份反馈之前已发送过":                       "This report had been sent already",
			"报告 ID：%s":                         "Report ID: %s",
			"保存反馈报告":                           "Save Feedback Report",
			"报告与预览中的内容相同，可以自行发送给开发者。": "The report holds exactly what the preview showed; you can send it to the developer yourself.",
			"已保存到 %s": "Saved to %s",

			// internal/view/settings/feedback.go
			"未设置上报地址：反馈只能保存到文件": "No endpoint set: reports can only be saved to a file",
			"发送到 %s":         "Sent to %s",
			" · 出错时自动上报错误摘要": " · error summaries are reported automatically",
			"反馈上报":           "Feedback reporting",
			"上报地址":           "Endpoint",
			"上报地址须是以 https:// 开头的完整地址": "The endpoint must be a full address starting with https://",
			"访问令牌":    "Access token",
			"输入令牌":    "Enter the token",
			"令牌已保存":   "Token saved",
			"令牌已清除":   "Token cleared",
			"出错时自动上报": "Report errors automatically",
		}
	})
}
