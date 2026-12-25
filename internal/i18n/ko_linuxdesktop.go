package i18n

// Korean of the texts in en_linuxdesktop.go.
func init() {
	register(KO, func() map[string]string {
		return map[string]string{
			"在文件管理器中显示日志文件":                        "파일 관리자에서 로그 파일 보기",
			"Linux 版暂不支持 TUN 模式，请先使用系统代理":          "Linux 버전은 아직 TUN 모드를 지원하지 않습니다. 시스템 프록시를 사용하세요",
			"Linux 版暂不支持":                          "Linux에서는 아직 지원 안 함",
			"Linux 版暂不支持 TUN 模式，将在后续版本提供；请先使用系统代理": "Linux 버전은 아직 TUN 모드를 지원하지 않으며 이후 버전에서 제공합니다. 우선 시스템 프록시를 사용하세요",
		}
	})
}
