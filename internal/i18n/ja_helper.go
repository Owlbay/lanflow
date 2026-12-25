package i18n

// Japanese for the "helper of another version" prompts
// (internal/app/service.go refreshHelper, internal/view/env/tun.go,
// overview and settings pages).
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			"需要重新安装权限组件": "特権ヘルパーの再インストールが必要です",
			"已安装的权限组件（%s）与 Lanflow 自带的版本（%s）不一致，TUN 模式暂不可用。": "インストール済みの特権ヘルパー（%s）が Lanflow 同梱のバージョン（%s）と一致しないため、TUN モードは使用できません。",
			"已安装的权限组件与这个版本的 Lanflow 不兼容，TUN 模式暂不可用。":         "インストール済みの特権ヘルパーはこのバージョンの Lanflow と互換性がないため、TUN モードは使用できません。",
			"Mihomo 内核已更新，权限组件登记的还是旧内核，TUN 模式暂不可用。":          "Mihomo コアが更新されましたが、特権ヘルパーに登録されているのは古いコアのままのため、TUN モードは使用できません。",
			"重新安装权限组件": "特権ヘルパーを再インストール",
			"重新安装":     "再インストール",
			"关闭 TUN":   "TUN をオフ",
			"重新安装…":    "再インストール…",
		}
	})
}
