package i18n

// English of 设置 › 主题配置 (internal/view/settings/theme.go).
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			"主题配置": "Theme",
			"主题色":  "Accent color",
			"蓝色":   "Blue",
			"天蓝":   "Sky",
			"青色":   "Teal",
			"靛蓝":   "Indigo",
			"紫色":   "Purple",
			"梅紫":   "Plum",
			"红色":   "Red",
			"橙色":   "Orange",
			"文字":   "Text",
			"文字大小": "Text size",
			"应用内的文字将以这个大小显示": "Text in the app will be this size",
			"字体":        "Font",
			"系统默认":      "System default",
			"衬线":        "Serif",
			"等宽":        "Monospaced",
			"搜索字体":      "Search fonts",
			"正在读取字体…":   "Loading fonts…",
			"没有匹配的字体":   "No matching fonts",
			"字体 Aa 123": "Font Aa 123",
			"应用图标":      "App icon",
			"窗口打开时用于 Dock 和应用切换器": "In the Dock and the app switcher while the window is open",
			"窗口打开时用于任务栏和窗口标题":     "In the taskbar and the title bar while the window is open",
		}
	})
}
