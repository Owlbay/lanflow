package i18n

// Japanese of doing again what a notice says failed
// (internal/app/retrynotice.go).
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			"自动同步已关闭，请在「设置 › 同步 › 配置同步」中手动同步。": "自動同期はオフです。「設定 › 同期 › 構成の同期」から手動で同期してください。",
		}
	})
}
