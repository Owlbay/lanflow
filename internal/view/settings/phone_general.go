// 常规 and 内核 on a phone (docs/phone-ui.md): list rows — a value and ›
// that push an editor or a list of choices, switches kept, buttons at the
// rows' ends. The shared pieces here are a block of rows with a header and
// a footnote, and a row that only shows a value.

package settings

import (
	"errors"
	"path"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// phoneBlock is a group of rows on a phone: its header (none when ""),
// the rows, and a footnote under them (none when "").
func phoneBlock(c *ui.Context, title, foot string, rows func()) {
	k := env.Tokens(c)
	sec := ui.Column(c).Gap(8).Shrink(0).FillWidth()
	lit := title != "" && env.Reveal(sec, title) // a jump from the search
	sec.Children(func() {
		if title != "" {
			tx := env.OneLine(c, env.Text(c, env.TextSection, title)).PaddingX(4)
			if lit {
				tx.TextColor(k.AccentText)
			}
		}
		phoneGroup(c, rows)
		if foot != "" {
			phoneFoot(c, foot)
		}
	})
}

// phoneFoot is a footnote of a group, or a note on a pushed page.
func phoneFoot(c *ui.Context, text string) {
	env.Text(c, env.TextCaption, text).TextColor(env.Tokens(c).Muted).PaddingX(4)
}

// phoneDangerNote says on a pushed page what went wrong.
func phoneDangerNote(c *ui.Context, text string) { errorText(c, text).PaddingX(4) }

// infoRow is a row that only shows: the label (and a smaller second
// line), the value muted at the end; no chevron, no tap.
func infoRow(c *ui.Context, label, desc, value string) {
	k, z := env.Tokens(c), env.Sizes(c)
	row := ui.Row(c.Key("info:"+label)).FillWidth().MinWidth(0).MinHeight(z.SettingRow).Padding(8, 16, 8, 20).Gap(12).AlignItems(ui.Center)
	if env.Reveal(row, label) {
		row.Background(k.AccentSoft)
	}
	// A long value leaves the label its width, up to what leaves both room.
	size, weight := env.TextStyle(c, env.TextBodyStrong)
	least, _ := c.MeasureText(0, ui.Span{Text: label, Size: size, Weight: weight})
	row.Children(func() {
		ui.Column(c).Gap(2).Grow(1).Shrink(1).Basis(0).MinWidth(min(least+1, 160)).Children(func() {
			env.Text(c, env.TextBodyStrong, label)
			if desc != "" {
				env.Text(c, env.TextCaption, desc).TextColor(k.Muted)
			}
		})
		if value != "" {
			valueText(c, value)
		}
	})
}

// phoneSpacer sets two groups of a pushed page further apart.
func phoneSpacer(c *ui.Context) { ui.Box(c).Height(4) }

// phoneField is a full-width field among a card's rows; password hides
// what is typed.
func phoneField(c *ui.Context, key, label, placeholder string, text *string, password, disabled bool) ui.Element {
	var in ui.Element
	ui.Box(c).Padding(12).Children(func() {
		in = textField(c, key, label, text, placeholder, "").Disabled(disabled)
		if password {
			in.Password()
		}
	})
	return in
}

// httpURL reports whether v is an http:// or https:// address.
func httpURL(v string) bool {
	return strings.HasPrefix(v, "http://") || strings.HasPrefix(v, "https://")
}

// ---- 常规 ----

// phoneGeneral is 常规 on a phone: no login item, window, tray, system
// proxy, shortcuts, folder or self-update; the look, 抓包, the data and 关于.
func (p *Page) phoneGeneral(c *ui.Context, t *ui.Theme, s model.Settings) {
	p.e.Kit.Section(c, "", "", func() { p.lookRows(c, s) })
	if env.Material() {
		p.phoneAndroidNotifyBattery(c, s)
	} else {
		p.captureSection(c, s)
	}
	p.dataSection(c)
	p.phoneAbout(c, t, s) // 关于 (feedback.go)
}

// phoneSync is 同步 on a phone: 配置同步 (iCloud / folder sync & direct import)
// and 备份与同步 (WebDAV backup).
func (p *Page) phoneSync(c *ui.Context, s model.Settings) {
	p.phoneConfigSync(c) // 配置同步 (configsync.go)
	p.phoneDataBundle(c) // 数据包 (databundle_phone.go)
	p.phoneBackup(c, s)  // 备份与同步 (backup.go)
}

// phoneAbout is 关于 on a phone: the version, the links as rows, 反馈.
func (p *Page) phoneAbout(c *ui.Context, t *ui.Theme, s model.Settings) {
	open := func(u string) { _ = mygo.Shell.OpenExternal(u) }
	phoneBlock(c, i18n.T("关于"), i18n.T("基于 Mihomo（GPL-3.0）"), func() {
		infoRow(c, i18n.T("澜流 Lanflow"), "", AppVersion())
		if env.Material() && p.upd.Enabled() {
			p.phoneUpdateRows(c, t, s)
		}
		if p.navRow(c, i18n.T("Mihomo 源代码"), "", "") {
			open("https://github.com/MetaCubeX/mihomo/tree/" + app.PinnedCoreVersion)
		}
		if p.navRow(c, i18n.T("许可证"), "", "GPL-3.0") {
			open("https://github.com/MetaCubeX/mihomo/blob/" + app.PinnedCoreVersion + "/LICENSE")
		}
		if p.navRow(c, i18n.T("在 GitHub 上点 Star"), "", "") {
			open(repoURL)
		}
	})
	p.phoneFeedback(c, t, s)
}

// ---- 内核 ----

// phoneKernel is 内核 on a phone: the core comes with the app, in its
// VPN; its version, the log level, 重启内核, the geo databases and the
// download mirror.
func (p *Page) phoneKernel(c *ui.Context, t *ui.Theme, s model.Settings, st model.Status) {
	e := p.e
	phoneBlock(c, "", "", func() {
		infoRow(c, i18n.T("内核版本"), "", env.Dash(st.CoreVersion))
		lvlOpts := []string{i18n.T("调试"), i18n.T("信息"), i18n.T("警告"), i18n.T("错误"), i18n.T("静默")}
		lvlVals := []string{"debug", "info", "warning", "error", "silent"}
		p.selectRow(c, i18n.T("日志级别"), "", mapName(s.LogLevel, lvlVals, lvlOpts), lvlOpts, func(v string) {
			s := p.current()
			s.LogLevel = mapValue(v, lvlOpts, lvlVals)
			p.save(s, "", nil)
		})
		// Android starts and stops the core with the VPN switch only.
		if !env.Material() && actionRow(c, i18n.T("重启内核"), false, st.Core == model.CoreMissing || st.Core == model.CoreStarting).Clicked() {
			e.Run(e.API.RestartCore, i18n.T("内核已重启"))
		}
	})
	p.phoneGeo(c, s, st.Core == model.CoreRunning)
	p.phoneMirror(c, s) // 下载镜像 (mirror.go)
}

// phoneGeo is 外部资源 on a phone: a row per database (the file's name,
// its link behind), the mode, the automatic update and 更新地理数据库.
func (p *Page) phoneGeo(c *ui.Context, s model.Settings, running bool) {
	e := p.e
	g := s.Geo
	urls := []struct {
		label, desc string
		get         func(*model.GeoSettings) *string
	}{
		{i18n.T("GeoIP 数据库"), i18n.T("IP → 国家，DAT 格式"), func(g *model.GeoSettings) *string { return &g.GeoIP }},
		{i18n.T("GeoSite 数据库"), i18n.T("域名分类，如 cn、google、youtube，供 GEOSITE 规则使用"), func(g *model.GeoSettings) *string { return &g.GeoSite }},
		{i18n.T("MMDB 数据库"), i18n.T("IP → 国家，MaxMind 格式"), func(g *model.GeoSettings) *string { return &g.MMDB }},
		{i18n.T("ASN 数据库"), i18n.T("IP → 运营商，供 IP-ASN 规则和「网络」页使用"), func(g *model.GeoSettings) *string { return &g.ASN }},
	}
	phoneBlock(c, i18n.T("外部资源"), "", func() {
		for _, u := range urls {
			u := u
			cur := *u.get(&g)
			name := i18n.T("未设置")
			if strings.TrimSpace(cur) != "" {
				name = path.Base(cur)
			}
			if p.navRow(c, u.label, "", name) {
				p.pushEdit(u.label, u.desc, cur, func(v string) error {
					v = strings.TrimSpace(v)
					s := p.current()
					if v == *u.get(&s.Geo) {
						return nil
					}
					if !httpURL(v) {
						return errors.New(i18n.T("地址须以 http:// 或 https:// 开头"))
					}
					*u.get(&s.Geo) = v
					p.save(s, "", nil)
					return nil
				}, address, placeholderOpt("https://"))
			}
		}
		modeOpts := []string{"MMDB", "DAT"}
		p.selectRow(c, i18n.T("GEOIP 规则使用"), i18n.T("一般保持 MMDB；订阅规则用到 DAT 特有的分类时再改"),
			mapName(g.Mode, []string{"db", "dat"}, modeOpts), modeOpts, func(v string) {
				s := p.current()
				s.Geo.Mode = mapValue(v, modeOpts, []string{"db", "dat"})
				p.save(s, "", nil)
			})
	})
	foot := ""
	if !running {
		foot = i18n.T("连接后才能更新地理数据库")
	}
	phoneBlock(c, "", foot, func() {
		p.switchRow(c, i18n.T("自动更新"), "", g.AutoUpdate, func(on bool) {
			s.Geo.AutoUpdate = on
			if s.Geo.IntervalHours == 0 {
				s.Geo.IntervalHours = 24
			}
			p.save(s, "", nil)
		})
		if g.AutoUpdate {
			opts := []string{i18n.T("每 12 小时"), i18n.T("每 24 小时"), i18n.T("每 3 天"), i18n.T("每周")}
			vals := []int{12, 24, 72, 168}
			cur := opts[1]
			for i, v := range vals {
				if v == g.IntervalHours {
					cur = opts[i]
				}
			}
			p.selectRow(c, i18n.T("更新间隔"), "", cur, opts, func(v string) {
				s := p.current()
				for i, o := range opts {
					if o == v {
						s.Geo.IntervalHours = vals[i]
					}
				}
				p.save(s, "", nil)
			})
		}
		infoRow(c, i18n.T("上次更新"), "", geoUpdatedText(e.API.GeoDataInfo(), g.UpdatedAt))
		if actionRow(c, i18n.T("更新地理数据库"), false, !running).Clicked() {
			e.Run(e.API.UpdateGeoData, i18n.T("地理数据库已更新"))
		}
	})
}
