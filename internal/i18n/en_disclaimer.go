package i18n

// English of the disclaimer (internal/view/disclaimer,
// internal/view/shell_disclaimer.go).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			"免责声明": "Disclaimer",
			"使用 Lanflow 前请先阅读。如果不同意，请不要使用。": "Please read this before using Lanflow. If you do not agree, do not use it.",
			"我已阅读并理解以上内容":                   "I have read and understood the above",
			"向下滚动查看其余内容":                    "Scroll down for the rest",
			"不同意并退出":                        "Disagree and Quit",
			"同意并继续":                         "Agree and Continue",

			"软件用途": "What Lanflow is",
			"Lanflow 是开源的网络代理客户端，在你的设备上管理配置、转发流量。它不提供、不销售节点、订阅或网络接入服务，与这些服务的提供者没有合作关系。": "Lanflow is an open-source network proxy client that manages configurations and forwards traffic on your device. It does not provide or sell nodes, subscriptions or network access, and is not affiliated with anyone who does.",
			"遵守法律": "Following the law",
			"使用前请确认你所在地区的法律允许使用这类软件。你用 Lanflow 做的事及其后果，由你自己负责。": "Before using it, make sure that the law where you are allows this kind of software. You are responsible for what you do with Lanflow and for the consequences.",
			"第三方内容": "Third-party content",
			"你导入的订阅、节点、规则和脚本来自第三方。开发者不审查它们，也不保证它们合法、安全或可用。节点的提供者可能看到你访问了哪些地址，请只用你信任的来源。": "The subscriptions, nodes, rules and scripts you import come from third parties. The developers do not review them or guarantee that they are lawful, safe or available. Whoever runs a node may see which addresses you visit, so only use sources you trust.",
			"网络设置与抓包": "Network settings and capture",
			"Lanflow 会按你的操作修改系统的网络设置，可能造成断网，或与其他网络软件冲突。HTTPS 解密只能用于你自己的流量，或已得到授权的流量。": "Lanflow changes the system's network settings as you direct, which may interrupt your connection or conflict with other network software. Only decrypt HTTPS traffic that is your own or that you are authorized to inspect.",
			"数据与隐私": "Data and privacy",
			"订阅、节点、连接记录和日志保存在你的设备上，开发者不收集。只有你使用同步、备份或反馈上报时，相关内容才会发到你选择的位置。更新、定位出口和检测等功能会连接 GitHub、Cloudflare 等第三方服务，它们会看到你或节点的 IP 地址。": "Subscriptions, nodes, connection records and logs stay on your device; the developers do not collect them. Only when you use sync, backup or feedback reports is the content involved sent to the place you choose. Features such as updates, exit location and checks contact third-party services such as GitHub and Cloudflare, which see your IP address or the node's.",
			"不作担保": "No warranty",
			"Lanflow 按现状免费提供，不保证没有错误、不会中断或适合你的用途。在法律允许的范围内，开发者和贡献者不对使用或无法使用它造成的损失负责，包括断网、数据丢失、账号受限和财产损失。": "Lanflow is provided free of charge and as is, with no guarantee that it is free of errors, runs without interruption or suits your purpose. To the extent the law allows, the developers and contributors are not liable for losses from using it or being unable to use it, including lost connectivity, lost data, restricted accounts and financial loss.",
			"开源许可证": "Open-source licenses",
			"Lanflow 以 MIT 许可证发布，Mihomo 内核以 GPL-3.0 发布。本声明不限制这些许可证给你的权利。": "Lanflow is released under the MIT License and the Mihomo core under GPL-3.0. This disclaimer does not limit the rights those licenses give you.",
		}
	})
}
