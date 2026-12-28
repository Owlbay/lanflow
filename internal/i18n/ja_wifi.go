package i18n

// Japanese of 按 Wi-Fi 切换订阅: internal/view/settings/wifi.go and
// internal/app/wifi.go.
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			"不切换":                 "切り替えない",
			"添加规则…":               "ルールを追加…",
			"打开 Lanflow 时才会切换":    "Lanflow を開いているときだけ切り替わります",
			"先连接一次，才能读取 Wi-Fi 名称": "一度接続すると Wi-Fi 名を読み取れます",
			"需要读取 Wi-Fi 名称，macOS 把它归在「定位」里。":   "Wi-Fi 名の読み取りが必要です。macOS では「位置情報」に含まれます。",
			"需要读取 Wi-Fi 名称，Windows 把它归在「位置」里。": "Wi-Fi 名の読み取りが必要です。Windows では「位置情報」に含まれます。",
			"读不到 Wi-Fi 名称。规则可以保存，但不会生效。":       "Wi-Fi 名を読み取れません。ルールは保存できますが、機能しません。",
			"未允许读取 Wi-Fi 名称":                   "Wi-Fi 名の読み取りが許可されていません",
			"允许后规则自动生效":                        "許可するとルールが有効になります",
			"未生效|Wi-Fi 规则":                     "未適用",
			"当前网络":                             "現在のネットワーク",
			"Wi-Fi 名称":                         "Wi-Fi 名",
			"例如 Home-5G":                       "例：Home-5G",
		}
	})
}
