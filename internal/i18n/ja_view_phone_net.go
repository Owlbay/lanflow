package i18n

// Japanese of the phone layouts of the 网络, 统计 and 检测 pages.
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			"「%s」的操作": "「%s」の操作",
		}
	})
}
