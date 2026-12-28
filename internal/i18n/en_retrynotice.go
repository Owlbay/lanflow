package i18n

// English of doing again what a notice says failed
// (internal/app/retrynotice.go).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			"自动同步已关闭，请在「设置 › 同步 › 配置同步」中手动同步。": "Auto sync is off. Sync by hand in Settings › Sync › Configuration Sync.",
		}
	})
}
