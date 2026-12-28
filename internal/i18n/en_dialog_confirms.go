package i18n

// English of the confirmations and the dialogs to look at (specs/dialogs §8.1, §8.3).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			"读取连接明细、日志原文或订阅内容。只对这次连接有效。":                  "Reads connection details, raw logs or subscription contents. Applies to this connection only.",
			"影响较大的操作。只对这一次请求有效。":                          "An action with wide effects. Applies to this request only.",
			"通过本机接口修改设置、规则、节点或订阅。「始终允许」可在 设置 › Agent 撤销。": "Changes settings, rules, nodes or subscriptions through the local interface. \"Always allow\" can be revoked in Settings › Agent.",
			"导入或切换订阅、覆写、内核启停、系统代理、TUN。只对这次连接有效。":          "Importing or switching a subscription, overrides, starting or stopping the core, the system proxy, TUN. Applies to this connection only.",
			"来自经 lanflow ctl 运行的脚本或程序：导入或切换订阅、覆写、内核启停、系统代理、TUN。「仅本次」只对这一次运行有效；「始终允许」后，lanflow ctl 的这类操作都不再询问，可在 设置 › Agent 撤销。": "From a script or program run through lanflow ctl: importing or switching a subscription, overrides, starting or stopping the core, the system proxy, TUN. “Just this time” holds for this one run; after “Always allow”, lanflow ctl actions of this kind are no longer asked about. Revoke it in Settings › Agent.",
			"会生成新的根证书并请求系统信任，旧根证书的信任和私钥随后移除；正在解密的连接会断开。系统会要求登录密码，可能询问两次。":                                                       "A new root is made and submitted for trust, then the old root's trust and key are removed; decrypted connections are closed. The system asks for your login password, possibly twice.",
			"关闭解密，从系统信任中移除根证书，并删除私钥。再次开启需要重新安装。":                                                                                "Turns decryption off, removes the root certificate from the system's trust and deletes its private key. It has to be installed again before you can turn decryption on.",
			"会删除全部流量记录，无法恢复。": "All traffic records will be deleted. This cannot be undone.",
			"导出失败：%w":         "Export failed: %w",
		}
	})
}
