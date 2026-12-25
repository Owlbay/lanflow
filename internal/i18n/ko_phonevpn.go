package i18n

// Korean of en_phonevpn.go.
func init() {
	register(KO, func() map[string]string {
		return map[string]string{
			"未获得建立 VPN 的许可":            "VPN 설정 권한을 받지 못했습니다",
			"VPN 已被关闭（系统设置或其他 VPN 接管）": "VPN이 꺼졌습니다(시스템 설정에서 껐거나 다른 VPN이 인계함)",
			"系统结束了 VPN 服务":             "시스템이 VPN 서비스를 종료했습니다",
			"Mihomo 内核已在运行，请先停止":       "Mihomo 코어가 이미 실행 중입니다. 먼저 중지하세요",
			"无法启动 Mihomo 内核 %s：%v":     "Mihomo 코어 %s을(를) 시작할 수 없습니다: %v",
			"Mihomo 内核意外退出（%s）":        "Mihomo 코어가 예기치 않게 종료되었습니다(%s)",
			"，最近日志：\n":                 ", 최근 로그:\n",
		}
	})
}
