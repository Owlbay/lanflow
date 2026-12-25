package settings

import (
	_ "embed"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// 设置 › 关于: what Lanflow is and which version this is, its updates
// (update.go), what it does, where to read more, and the feedback
// (feedback.go).

const (
	docsURL     = repoURL + "/blob/main/docs/features.md"
	releasesURL = repoURL + "/releases"
	noticesURL  = repoURL + "/blob/main/THIRD-PARTY-NOTICES.md"

	mihomoURL        = "https://github.com/MetaCubeX/mihomo/tree/" + app.PinnedCoreVersion
	mihomoLicenseURL = "https://github.com/MetaCubeX/mihomo/blob/" + app.PinnedCoreVersion + "/LICENSE"
)

// aboutHero is the text that stands for the top of 关于 in the search.
const aboutHero = "Lanflow"

// aboutLogo is the side of the app's icon at the top of 关于.
const aboutLogo = 64

// The app's icon, light and dark, drawn by scripts/icon.
var (
	//go:embed logo-light.png
	logoLight []byte
	//go:embed logo-dark.png
	logoDark []byte
)

var logos = sync.OnceValue(func() (l struct{ light, dark ui.ImageSource }) {
	l.light, _ = ui.DecodeImage(logoLight)
	l.dark, _ = ui.DecodeImage(logoDark)
	return l
})

// aboutTab is 关于.
func (p *Page) aboutTab(c *ui.Context, t *ui.Theme, s model.Settings) {
	e := p.e
	phone := env.PhoneUI && e.Phone
	p.aboutHeroCard(c, phone)
	switch {
	case !e.Mobile:
		e.Kit.Section(c, "", "", func() { p.updateRows(c, t, s) })
	case env.PhoneUI && env.Material() && p.upd.Enabled(): // iOS: the store updates the app
		e.Kit.Section(c, "", "", func() { p.phoneUpdateRows(c, t, s) })
	}
	e.Kit.Section(c, i18n.T("主要功能"), "", func() {
		for _, f := range aboutFeatures(e.Mobile) {
			if phone { // Kit.Row keeps room for a control
				infoRow(c, f.name, f.desc, "")
				continue
			}
			e.Kit.Row(c, f.name, f.desc, nil)
		}
	})
	e.Kit.Section(c, "", "", func() {
		p.webRow(c, i18n.T("使用文档"), i18n.T("打开"), docsURL)
		p.webRow(c, i18n.T("更新日志"), i18n.T("打开"), releasesURL)
		p.webRow(c, i18n.T("在 GitHub 上点 Star"), i18n.T("打开 GitHub"), repoURL)
		p.webRow(c, i18n.T("第三方组件与许可证"), i18n.T("打开"), noticesURL)
		if phone { // elsewhere they are links in the card at the top
			p.webRow(c, i18n.T("Mihomo 源代码"), "", mihomoURL)
			p.webRow(c, i18n.T("Mihomo 许可证"), "", mihomoLicenseURL)
		}
	})
	if phone {
		p.phoneFeedback(c, t, s)
		return
	}
	e.Kit.Section(c, "", "", func() { p.feedbackRows(c, t, s) })
}

// aboutHeroCard is the card at the top: the icon, the name and the version,
// what Lanflow is, and the licenses.
func (p *Page) aboutHeroCard(c *ui.Context, phone bool) {
	k, z := env.Tokens(c), env.Sizes(c)
	card := env.Card(c).Row().Gap(16).Padding(z.CardPad).AlignItems(ui.Center)
	if env.Reveal(card, aboutHero) { // a jump from the search
		card.Background(k.AccentSoft)
	}
	card.Children(func() {
		logo := logos().light
		if c.Theme().Dark {
			logo = logos().dark
		}
		if logo != nil {
			ui.Image(c, logo).Size(aboutLogo, aboutLogo).Shrink(0)
		}
		ui.Column(c).Gap(4).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
			ui.Row(c).Gap(8).Wrap().AlignItems(ui.Baseline).Children(func() {
				env.Text(c, env.TextHero, aboutHero)
				env.Num(c, env.TextBody, AppVersion()).TextColor(k.Muted).Selectable()
			})
			env.Text(c, env.TextBody, i18n.T("管理订阅、切换节点、按规则分流的代理客户端。"))
			if phone {
				env.Text(c, env.TextCaption, i18n.T("基于 Mihomo（GPL-3.0）")).TextColor(k.Muted)
				return
			}
			p.licenseLine(c)
		})
	})
}

// licenseLine says what Lanflow is based on, with links to the core's source
// and license.
func (p *Page) licenseLine(c *ui.Context) {
	k := env.Tokens(c)
	size, _ := env.TextStyle(c, env.TextCaption)
	line := func(link func(text, url string)) {
		ui.Text(c, i18n.T("基于 Mihomo（GPL-3.0）· "))
		link(i18n.T("Mihomo 源代码"), mihomoURL)
		ui.Text(c, " · ")
		link(i18n.T("许可证"), mihomoLicenseURL)
	}
	if env.FormOf(c) == env.FormDesktop {
		ui.RichText(c).FontSize(size).TextColor(k.Muted).Children(func() {
			line(func(text, url string) { env.Link(c, text, url) })
		})
		return
	}
	// A finger's targets, which links inside a text cannot be.
	ui.Row(c).FontSize(size).TextColor(k.Muted).Gap(4).AlignItems(ui.Center).Wrap().Margin(-14, 0).Children(func() {
		line(func(text, url string) {
			env.Link(c, text, url).Padding(14, 0).MinHeight(env.TouchSize).MinWidth(env.TouchSize)
		})
	})
}

type aboutFeature struct{ name, desc string }

// aboutFeatures are what Lanflow does, on this device.
func aboutFeatures(mobile bool) []aboutFeature {
	fs := []aboutFeature{
		{i18n.T("订阅与聚合"), i18n.T("从链接或文件导入，自动更新；多个订阅可以合并成一个")},
		{i18n.T("规则分流"), i18n.T("从连接直接添加规则，查看命中统计，测试地址会走哪条规则")},
		{i18n.T("统计与检测"), i18n.T("查看流量去了哪里，检查泄漏、出口 IP 和服务解锁")},
		{i18n.T("多设备同步"), i18n.T("配置存为一个 lanflow.yaml，放进同步盘即可共用")},
	}
	if !mobile { // neither a background service nor a local API there
		fs = append(fs,
			aboutFeature{i18n.T("关窗不断网"), i18n.T("代理由后台服务负责，关闭窗口后连接不受影响")},
			aboutFeature{i18n.T("接入 AI agent"), i18n.T("自带 MCP 服务和命令行，权限分级，可随时撤销")})
	}
	return fs
}

// webRow is a row that opens url in the browser: on a phone the row itself,
// elsewhere its button.
func (p *Page) webRow(c *ui.Context, label, button, url string) {
	open := func() { _ = mygo.Shell.OpenExternal(url) }
	if env.PhoneUI && p.e.Phone {
		if p.navRow(c, label, "", "") {
			open()
		}
		return
	}
	p.e.Kit.Row(c, label, "", func() {
		cardButton(c, button, false, open).Tooltip(url).Description(label)
	})
}
