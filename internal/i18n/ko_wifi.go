package i18n

// Korean of 按 Wi-Fi 切换订阅: internal/view/settings/wifi.go and
// internal/app/wifi.go.
func init() {
	register(KO, func() map[string]string {
		return map[string]string{
			"不切换":                 "전환 안 함",
			"添加规则…":               "규칙 추가…",
			"打开 Lanflow 时才会切换":    "Lanflow가 열려 있을 때만 전환됩니다",
			"先连接一次，才能读取 Wi-Fi 名称": "한 번 연결해야 Wi-Fi 이름을 읽을 수 있습니다",
			"需要读取 Wi-Fi 名称，macOS 把它归在「定位」里。":   "Wi-Fi 이름을 읽어야 합니다. macOS에서는 “위치”에 속합니다.",
			"需要读取 Wi-Fi 名称，Windows 把它归在「位置」里。": "Wi-Fi 이름을 읽어야 합니다. Windows에서는 “위치”에 속합니다.",
			"读不到 Wi-Fi 名称。规则可以保存，但不会生效。":       "Wi-Fi 이름을 읽을 수 없습니다. 규칙은 저장되지만 작동하지 않습니다.",
			"未允许读取 Wi-Fi 名称":                   "Wi-Fi 이름 읽기가 허용되지 않음",
			"允许后规则自动生效":                        "허용하면 규칙이 적용됩니다",
			"未生效|Wi-Fi 规则":                     "미적용",
			"当前网络":                             "현재 네트워크",
			"Wi-Fi 名称":                         "Wi-Fi 이름",
			"例如 Home-5G":                       "예: Home-5G",
		}
	})
}
