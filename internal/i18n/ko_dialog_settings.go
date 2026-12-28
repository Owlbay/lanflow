package i18n

// Korean of the dialogs of the settings (internal/view/settings).
func init() {
	register(KO, func() map[string]string {
		return map[string]string{
			"lanflow.yaml 与本机配置不同，选择保留哪一份。":       "lanflow.yaml이 이 기기의 구성과 다릅니다. 어느 쪽을 유지할지 선택하세요.",
			"替换本机的设置、覆写、自定义规则和订阅。内核路径和 TUN 开关不变。": "이 기기의 설정, 오버라이드, 사용자 규칙, 구독을 대체합니다. 코어 경로와 TUN 스위치는 그대로입니다.",
			"原文件备份到数据目录的 sync-backups 文件夹。":       "원본 파일은 데이터 폴더의 sync-backups 폴더에 백업합니다.",
			"配置差异": "구성 차이",
			"会替换本机的设置、覆写、自定义规则和订阅。内核路径和 TUN 开关不变。": "이 기기의 설정, 오버라이드, 사용자 규칙, 구독을 대체합니다. 코어 경로와 TUN 스위치는 그대로입니다.",
			"全部冲突":        "모든 충돌",
			"至少 8 个字符":    "8자 이상",
			"剪贴板里没有链接":    "클립보드에 링크가 없습니다",
			"留空则用文件名":     "비우면 파일 이름 사용",
			"选择覆写":        "오버라이드 선택",
			"清除 Auth key": "Auth key 지우기",
		}
	})
}
