package i18n

// Japanese of the update notes entry in 关于.
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			"查看更新内容": "更新内容を見る",
		}
	})
}
