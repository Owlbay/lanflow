package i18n

// Korean of the phones' permissions and of the local network
// (specs/permission-on-use T12).
func init() {
	register(KO, func() map[string]string {
		return map[string]string{
			"要先允许安装应用": "먼저 앱 설치를 허용해야 합니다",
			"连不上 %s。如果系统问过「本地网络」，请确认允许了 Lanflow。": "%s에 연결할 수 없습니다. “로컬 네트워크”에 대해 묻는 창이 떴다면 Lanflow를 허용했는지 확인하세요.",
			"连不上 %s":   "%s에 연결할 수 없습니다",
			"锁屏后不容易断线": "화면이 잠긴 뒤에도 연결이 덜 끊깁니다",
		}
	})
}
