package i18n

// Japanese for the phone builds: the system VPN (internal/platform/tunnel)
// and the service's phone dependencies (internal/app/deps_phone.go).
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			"此版本没有可用的系统 VPN":       "このビルドにはシステム VPN がありません",
			"手机上没有系统代理，请使用 VPN 模式": "スマートフォンにはシステムプロキシがありません。VPN モードを使ってください",
			"隧道运行时无法检测直连出口":        "トンネルの実行中は直接接続の出口をチェックできません",

			// iOS: the packet tunnel extension (internal/platform/tunnel/iosvpn).
			"系统 VPN 已断开":               "システム VPN が切断されました",
			"系统 VPN 已断开（%s）":           "システム VPN が切断されました（%s）",
			"系统 VPN 已断开，最近日志：\n%s":     "システム VPN が切断されました。最近のログ：\n%s",
			"系统 VPN 已断开（%s），最近日志：\n%s": "システム VPN が切断されました（%s）。最近のログ：\n%s",
			"系统 VPN 未能停止：%w":           "システム VPN を停止できませんでした：%w",
			"无法把配置交给系统 VPN：%w":         "構成をシステム VPN に渡せません：%w",
			"无法启动系统 VPN：%w":            "システム VPN を起動できません：%w",
			"系统没有响应":                   "システムが応答しません",
			"无法停止系统 VPN：%w":            "システム VPN を停止できません：%w",
			"系统 VPN 未能接收配置：%w":         "システム VPN が構成を受け取れませんでした：%w",
			"系统 VPN 的回复无法解析：%w":        "システム VPN の応答を解析できません：%w",
			"配置不是有效的 YAML：%w":          "構成が有効な YAML ではありません：%w",
			"控制接口的套接字路径有 %d 字节，超过 unix 套接字的 %d 字节上限：%s":                "制御インターフェースのソケットのパスが %d バイトあり、unix ソケットの上限 %d バイトを超えています：%s",
			"无法创建系统 VPN 的内核目录：%w":                                      "システム VPN のコアディレクトリを作成できません：%w",
			"无法把 %s 复制给系统 VPN：%w":                                      "%s をシステム VPN にコピーできません：%w",
			"App Group 容器不可用：App 须带有 Info.plist 中 %s 所指 App Group 的签名": "App Group コンテナを使用できません：アプリには Info.plist の %s が指定する App Group の署名が必要です",
			"配置为空": "構成が空です",
		}
	})
}
