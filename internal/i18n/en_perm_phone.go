package i18n

// English of the phones' permissions and of the local network (specs/permission-on-use T12).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			"要先允许安装应用": "Allow installing apps first",
			"连不上 %s。如果系统问过「本地网络」，请确认允许了 Lanflow。": "Can't reach %s. If your system asked about “Local Network”, make sure you allowed Lanflow.",
			"连不上 %s":   "Can't reach %s",
			"锁屏后不容易断线": "Less likely to disconnect after the screen locks",
		}
	})
}
