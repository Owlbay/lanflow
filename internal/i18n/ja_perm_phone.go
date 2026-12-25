package i18n

// Japanese of the phones' permissions and of the local network
// (specs/permission-on-use T12).
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			"要先允许安装应用": "先にアプリのインストールを許可してください",
			"连不上 %s。如果系统问过「本地网络」，请确认允许了 Lanflow。": "%s に接続できません。「ローカルネットワーク」について確認が表示された場合は、Lanflow を許可したか確認してください。",
			"连不上 %s":   "%s に接続できません",
			"锁屏后不容易断线": "画面ロック後も接続が切れにくくなります",
		}
	})
}
