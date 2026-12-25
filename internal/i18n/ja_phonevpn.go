package i18n

// Japanese for Android's system VPN (internal/platform/tunnel/tunnel_android.go).
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			"未获得建立 VPN 的许可":            "VPN の作成が許可されていません",
			"VPN 已被关闭（系统设置或其他 VPN 接管）": "VPN がオフになりました（システム設定または別の VPN が引き継ぎました）",
			"系统结束了 VPN 服务":             "システムが VPN サービスを終了しました",
			"Mihomo 内核已在运行，请先停止":       "Mihomo コアはすでに実行中です。先に停止してください",
			"无法启动 Mihomo 内核 %s：%v":     "Mihomo コア %s を起動できません：%v",
			"Mihomo 内核意外退出（%s）":        "Mihomo コアが予期せず終了しました（%s）",
			"，最近日志：\n":                 "。最近のログ：\n",
		}
	})
}
