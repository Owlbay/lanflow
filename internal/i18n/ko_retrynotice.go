package i18n

// Korean of doing again what a notice says failed
// (internal/app/retrynotice.go).
func init() {
	register(KO, func() map[string]string {
		return map[string]string{
			"自动同步已关闭，请在「设置 › 同步 › 配置同步」中手动同步。": "자동 동기화가 꺼져 있습니다. “설정 › 동기화 › 구성 동기화”에서 직접 동기화하세요.",
		}
	})
}
