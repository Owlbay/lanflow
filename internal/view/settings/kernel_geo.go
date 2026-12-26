package settings

import (
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// ---- 内核 ----

func (p *Page) kernel(c *ui.Context, t *ui.Theme, s model.Settings, st model.Status) {
	e := p.e
	running := st.Core == model.CoreRunning
	if env.PhoneUI && e.Phone { // a phone's core comes with the app, in its VPN (phone_general.go)
		p.phoneKernel(c, t, s, st)
		return
	}
	if !e.Mobile { // the core comes with the app, in the system VPN
		p.coreVersionSection(c, s, st) // 内核版本 + installed list (cores.go)
		p.coreUpdateSection(c, s)      // 自动检查 / 更新通道 / 自动安装 (cores.go)
	}
	e.Kit.Section(c, "", "", func() { // the tab has its name
		k := env.Tokens(c)
		file, fileDesc := i18n.T("内置"), ""
		if s.CorePath != "" {
			file, fileDesc = s.CorePath, i18n.T("自定义内核文件")
			if s.CoreVersion != "" {
				file, fileDesc = s.CoreVersion, ""
			}
		}
		if st.Core == model.CoreMissing {
			fileDesc = i18n.T("未找到内核文件")
		}
		dl := e.API.CoreDownload()
		if e.Mobile {
			e.Kit.Row(c, i18n.T("内核版本"), "", func() {
				env.Num(c, env.TextBody, env.Dash(st.CoreVersion)).TextColor(k.Muted).SingleLine()
			})
		} else {
			e.Kit.Row(c, i18n.T("内核文件"), fileDesc, func() {
				ui.Row(c).Gap(10).Wrap().AlignItems(ui.Center).Children(func() {
					color := k.Muted
					if st.Core == model.CoreMissing {
						color = k.BadText
					}
					env.OneLine(c, env.Text(c, env.TextBody, file)).TextColor(color).MaxWidth(260).Tooltip(file)
					if st.Core == model.CoreMissing && !dl.Active {
						env.Button(c, env.Btn{Kind: env.Primary, Label: i18n.T("下载内核"), Disabled: p.coresHeld(), OnClick: func() { p.updateCore("") }})
					}
					if s.CorePath != "" && s.CoreVersion == "" {
						env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("恢复内置"), Disabled: p.coresHeld(), OnClick: func() { p.useCore("") }})
					}
					env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("更改…"), Disabled: p.coresHeld(), OnClick: func() { go p.chooseCore() }})
				})
			})
		}
		lvlOpts := []string{i18n.T("调试"), i18n.T("信息"), i18n.T("警告"), i18n.T("错误"), i18n.T("静默")}
		lvlVals := []string{"debug", "info", "warning", "error", "silent"}
		p.selectRow(c, i18n.T("日志级别"), "", mapName(s.LogLevel, lvlVals, lvlOpts), lvlOpts, func(v string) {
			s.LogLevel = mapValue(v, lvlOpts, lvlVals)
			p.save(s, "", nil)
		})
		if e.Mobile && env.Material() {
			return // Android starts and stops the core with the VPN switch only
		}
		e.Kit.Row(c, "", "", func() {
			env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("重启内核"),
				Disabled: st.Core == model.CoreMissing || st.Core == model.CoreStarting || e.Mobile && !running,
				OnClick: func() {
					e.Try(i18n.T("内核没有重启"), e.RestartCore, func() { e.Toast(i18n.T("内核已重启"), false) })
				}})
		})
	})
	p.geoSection(c, s, running)
	p.mirrorSection(c, s) // 下载镜像 (mirror.go)
	p.installDialog(c)    // 安装其他版本… (cores.go)
}

// checkUpdate asks the service for a newer core in the chosen channel and
// remembers it for the 更新到 button.
func (p *Page) checkUpdate(current string) {
	e := p.e
	p.checking = true
	var info model.CoreUpdateInfo
	e.Then(func() (err error) {
		info, err = e.API.CheckCoreUpdate()
		return err
	}, func(err error) {
		p.checking = false
		if err != nil {
			e.Failed(i18n.T("没能检查内核更新"), err)
			return
		}
		latest, msg := "", i18n.T("已是最新版本")
		switch {
		case info.Available:
			latest, msg = info.Latest, "" // the row offers it
		case info.Installed && info.Latest != current:
			msg = i18n.Tf("最新版本 %s 已安装，可在列表中点「使用」切换", info.Latest)
		}
		p.mu.Lock()
		p.latest = latest
		p.mu.Unlock()
		if msg != "" {
			e.Toast(msg, false)
		}
	})
}

// pickCoreFile is the system's file dialog for a Mihomo binary (a
// variable so that tests can answer it).
var pickCoreFile = func() ([]string, error) {
	opts := mygo.OpenDialogOptions{
		Title: i18n.T("选择 Mihomo 内核文件"),
	}
	if runtime.GOOS == "windows" {
		opts.Filters = []mygo.FileFilter{{Name: "Mihomo", Extensions: []string{"exe"}}}
	}
	return mygo.Dialog.Open(opts)
}

// chooseCore opens the system's file dialog for a Mihomo binary. On
// the live UI button click it runs off the UI thread so MyGo's blocking
// Dialog.Open never stalls or deadlocks the loop; tests also invoke
// chooseCore() directly.
func (p *Page) chooseCore() {
	paths, err := pickCoreFile()
	if err != nil || len(paths) == 0 {
		return
	}
	chosen := paths[0]
	apply := func() {
		// The snapshot is taken on the UI thread after the dialog
		// closes: settings saved behind it are preserved.
		s := p.current()
		s.CorePath = chosen
		s.CoreVersion = "" // a hand-picked file is not one of the installed versions
		p.save(s, i18n.T("已更换内核文件，重启内核后生效"), nil)
	}
	if p.e.RunThen != nil {
		p.e.OnUI(apply)
	} else {
		apply()
	}
}

func (p *Page) geoSection(c *ui.Context, s model.Settings, running bool) {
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
	e.Kit.Section(c, i18n.T("外部资源"), "", func() {
		for i, u := range urls {
			stackedRow(c, nil, u.label, u.desc, func() {
				f := &p.geoURLs[i]
				f.show(*u.get(&g))
				in := env.AddressKeys(env.Input(c.Key("geo-"+strconv.Itoa(i)), &f.text, "")).Font("monospace").Label(u.label)
				if f.commit(in) {
					v := strings.TrimSpace(f.text)
					if v != *u.get(&g) && httpURL(v) {
						*u.get(&s.Geo) = v
						p.save(s, "", nil)
					}
				}
			})
		}
		e.Kit.Row(c, i18n.T("GEOIP 规则使用"), i18n.T("一般保持 MMDB；订阅规则用到 DAT 特有的分类时再改"), func() {
			mode := 0
			if g.Mode == "dat" {
				mode = 1
			}
			env.Segment(c.Key("geomode"), []string{"MMDB", "DAT"}, mode, func(i int) {
				s.Geo.Mode = []string{"db", "dat"}[i]
				p.save(s, "", nil)
			}).Label(i18n.T("GEOIP 规则使用"))
		})
		e.Kit.Row(c, i18n.T("自动更新"), "", func() {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				if g.AutoUpdate {
					opts := []string{i18n.T("每 12 小时"), i18n.T("每 24 小时"), i18n.T("每 3 天"), i18n.T("每周")}
					vals := []int{12, 24, 72, 168}
					cur := opts[1]
					for i, v := range vals {
						if v == g.IntervalHours {
							cur = opts[i]
						}
					}
					selectOf(c, "geoint", i18n.T("更新间隔"), cur, opts, func(v string) {
						for i, o := range opts {
							if o == v {
								s.Geo.IntervalHours = vals[i]
							}
						}
						p.save(s, "", nil)
					})
				}
				on := g.AutoUpdate
				if flip(c, "geoauto", i18n.T("自动更新"), &on, false) {
					s.Geo.AutoUpdate = on
					if s.Geo.IntervalHours == 0 {
						s.Geo.IntervalHours = 24
					}
					p.save(s, "", nil)
				}
			})
		})
		e.Kit.Row(c, i18n.T("上次更新"), "", func() {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				env.Num(c, env.TextBody, geoUpdatedText(e.API.GeoDataInfo(), g.UpdatedAt)).TextColor(env.Tokens(c).Muted)
				env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("立即更新"), Disabled: !running,
					OnClick: func() {
						e.Try(i18n.T("地理数据库没有更新"), e.API.UpdateGeoData, p.sayAway(i18n.T("地理数据库已更新")))
					}}).Tooltip(i18n.T("需要内核运行"))
			})
		})
	})
}

// geoUpdatedText is the 外部资源 · 上次更新 value (docs/design.md:526): read
// from the database files themselves, so the core's own scheduled update
// counts too; the shipped copies say so instead of showing a date. The
// time of the last manual 立即更新 counts when it is later than the files or
// no file is found: on iOS the core updates its own copy, out of sight here.
func geoUpdatedText(info model.GeoDataInfo, manual time.Time) string {
	switch {
	case info.Files > 0 && manual.After(info.UpdatedAt):
		return env.FmtDateTime(manual.Local())
	case info.Files > 0 && info.Bundled:
		return i18n.T("随应用附带")
	case !info.UpdatedAt.IsZero():
		return env.FmtDateTime(info.UpdatedAt.Local())
	case !manual.IsZero():
		return env.FmtDate(manual)
	}
	return "—"
}
