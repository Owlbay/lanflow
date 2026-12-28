// Package disclaimer holds the text of the disclaimer a user agrees to before
// using Lanflow (model.DisclaimerVersion). The shell asks for it on the first
// run; any page may show it again.
package disclaimer

import (
	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// Section is one titled part of the disclaimer.
type Section struct{ Title, Text string }

// Sections returns the disclaimer in the current language. When a change of
// it needs the user's consent again, raise model.DisclaimerVersion.
func Sections() []Section {
	return []Section{
		{i18n.T("软件用途"), i18n.T("Lanflow 是开源的网络代理客户端，在你的设备上管理配置、转发流量。它不提供、不销售节点、订阅或网络接入服务，与这些服务的提供者没有合作关系。")},
		{i18n.T("遵守法律"), i18n.T("使用前请确认你所在地区的法律允许使用这类软件。你用 Lanflow 做的事及其后果，由你自己负责。")},
		{i18n.T("第三方内容"), i18n.T("你导入的订阅、节点、规则和脚本来自第三方。开发者不审查它们，也不保证它们合法、安全或可用。节点的提供者可能看到你访问了哪些地址，请只用你信任的来源。")},
		{i18n.T("网络设置与抓包"), i18n.T("Lanflow 会按你的操作修改系统的网络设置，可能造成断网，或与其他网络软件冲突。HTTPS 解密只能用于你自己的流量，或已得到授权的流量。")},
		{i18n.T("数据与隐私"), i18n.T("订阅、节点、连接记录和日志保存在你的设备上，开发者不收集。只有你使用同步、备份或反馈上报时，相关内容才会发到你选择的位置。更新、定位出口和检测等功能会连接 GitHub、Cloudflare 等第三方服务，它们会看到你或节点的 IP 地址。")},
		{i18n.T("不作担保"), i18n.T("Lanflow 按现状免费提供，不保证没有错误、不会中断或适合你的用途。在法律允许的范围内，开发者和贡献者不对使用或无法使用它造成的损失负责，包括断网、数据丢失、账号受限和财产损失。")},
		{i18n.T("开源许可证"), i18n.T("Lanflow 以 MIT 许可证发布，Mihomo 内核以 GPL-3.0 发布。本声明不限制这些许可证给你的权利。")},
	}
}

// LineHeight is that of the disclaimer's text: more on a phone, whose lines
// are short.
func LineHeight(c *ui.Context) float32 {
	if env.FormOf(c) == env.FormPhone {
		return 1.6
	}
	return 1.55
}

// Text draws the sections one under the other.
func Text(c *ui.Context) ui.Element {
	k := env.Tokens(c)
	between, under := float32(18), float32(4)
	if env.FormOf(c) == env.FormDesktop {
		between, under = 12, 2 // the default window has it all, also with a font of high lines
	}
	// Further from the introduction above than the column it is in has its parts.
	return ui.Column(c).Gap(between).Shrink(0).Margin(between-12, 0, 0, 0).Children(func() {
		for _, s := range Sections() {
			ui.Column(c).Gap(under).Shrink(0).Children(func() {
				env.Text(c, env.TextSection, s.Title).Role(ui.RoleHeading).Level(2)
				env.Text(c, env.TextBody, s.Text).LineHeight(LineHeight(c)).TextColor(k.Nav)
			})
		}
	})
}
