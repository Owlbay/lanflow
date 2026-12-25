package i18n

// English of what the first use can run into: a download that timed out, a node
// that does not answer.
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			"%w。代理还没有启动，不能通过代理下载。请换个网络重试，或在能打开链接的设备上下载配置文件，再从文件导入": "%w. The proxy is not running yet, so nothing can be downloaded through it. Try another network, or download the config file on a device that can open the link and import the file",
			"%w。请换一个节点后重试": "%w. Switch to another node and try again",
			"%w。请检查网络，若订阅需要代理才能访问，请打开「通过代理下载」后重试": "%w. Check your network; if the subscription is only reachable through a proxy, turn on “Download via proxy” and try again",
			"下载超时：服务器长时间没有响应":                     "Download timed out: the server did not respond",
			"已连接，但节点没有响应":                         "Connected, but the node does not respond",
			"已连接，正在检查节点…":                         "Connected, checking the node…",
			"当前节点没有响应，请换一个":                       "The current node does not respond. Choose another",
		}
	})
}
