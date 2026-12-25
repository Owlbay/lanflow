package i18n

// Japanese of the texts added for Linux desktops.
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			"当前 Wi-Fi 名称不可用：没有连接 Wi-Fi，或无法从 NetworkManager 读取": "現在の Wi-Fi 名を取得できません。Wi-Fi に未接続か、NetworkManager から読み取れません",
			"在文件管理器中显示日志文件":                                    "ファイルマネージャーでログを表示",
			"Linux 版暂不支持 TUN 模式，请先使用系统代理":                      "Linux 版は TUN モードに未対応です。システムプロキシを使ってください",
			"Linux 版暂不支持": "Linux 版は未対応",
			"Linux 版暂不支持 TUN 模式，将在后续版本提供；请先使用系统代理": "Linux 版は TUN モードに未対応です。今後のバージョンで対応予定です。当面はシステムプロキシを使ってください",
		}
	})
}
