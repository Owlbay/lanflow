package i18n

// English for the "helper needs a reinstall" prompts
// (internal/app/service.go refreshHelper, internal/view/env/tun.go,
// overview and settings pages).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			"需要重新安装权限组件": "Helper needs reinstalling",
			"已安装的权限组件（%s）与 Lanflow 自带的版本（%s）不一致，TUN 模式暂不可用。": "The installed helper (%s) does not match the one that comes with Lanflow (%s), so TUN Mode is unavailable.",
			"已安装的权限组件与这个版本的 Lanflow 不兼容，TUN 模式暂不可用。":         "The installed helper does not work with this version of Lanflow, so TUN Mode is unavailable.",
			"Mihomo 内核已更新，权限组件登记的还是旧内核，TUN 模式暂不可用。":          "The Mihomo core was updated, but the helper still has the old one, so TUN Mode is unavailable.",
			"重新安装权限组件": "Reinstall Helper",
			"Lanflow 或内核已更新，重新安装权限组件后才能使用 TUN 模式。安装时会请求管理员权限。": "Lanflow or its core was updated. Reinstall the helper to use TUN Mode. Installing asks for administrator rights.",
			"重新安装":      "Reinstall",
			"权限组件已重新安装": "Helper reinstalled",
			"Lanflow 或内核已更新，重新安装权限组件后才能使用 TUN 模式。": "Lanflow or its core was updated. Reinstall the helper to use TUN Mode.",
			"关闭 TUN": "Turn Off TUN",
			"重新安装…":  "Reinstall…",
		}
	})
}
