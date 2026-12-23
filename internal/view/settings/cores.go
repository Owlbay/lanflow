package settings

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// Mihomo core versions in 设置 › 内核: the 「内核版本」 card (active
// version, channel, 检查更新), the list of installed versions with 使用 /
// 删除, 「安装其他版本…」 (a dialog listing the releases of a channel) and
// the update settings (自动检查 / 更新通道 / 自动安装). The work is
// API.InstallCore / UseCore / RemoveCore; progress comes from
// API.CoreDownload.

// coresUI is the page state of the version management.
type coresUI struct {
	installOpen bool
	channel     int // segmented index into channelKeys
	releases    map[string][]model.CoreRelease
	loading     bool
	loadErr     string
	busy        string // version a 使用 / 删除 job runs for ("" = none)

	// installed is API.InstalledCores (which looks at the files), read
	// again only when TopicCores or TopicCoreDownload says it changed.
	installed []model.InstalledCore
	stale     *env.Stale
}

// installedStale is the flag that has installedCores read the list again.
func (p *Page) installedStale() *env.Stale {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cores.stale == nil {
		p.cores.stale = env.Watch(p.e.API, app.TopicCores, app.TopicCoreDownload)
	}
	return p.cores.stale
}

// installedCores returns the installed versions, read again only after a
// change.
func (p *Page) installedCores() []model.InstalledCore {
	cu := &p.cores
	if p.installedStale().Take() {
		cu.installed = p.e.API.InstalledCores()
	}
	return cu.installed
}

var (
	channelNames = []string{"正式版", "预发布"}
	channelKeys  = []string{model.CoreChannelStable, model.CoreChannelAlpha}
)

// channelLabel names a channel for display.
func channelLabel(channel string) string {
	for i, k := range channelKeys {
		if k == channel {
			return i18n.T(channelNames[i])
		}
	}
	return i18n.T(channelNames[0])
}

// activeInstalled returns the entry of the core in use.
func activeInstalled(list []model.InstalledCore) (model.InstalledCore, bool) {
	for _, c := range list {
		if c.Active {
			return c, true
		}
	}
	return model.InstalledCore{}, false
}

// coreVersionSection is the 「内核版本」 card: the version in use, its
// channel, 检查更新 / 更新到, then every installed version.
func (p *Page) coreVersionSection(c *ui.Context, s model.Settings, st model.Status) {
	e := p.e
	dl := e.API.CoreDownload()
	installed := p.installedCores()
	active, hasActive := activeInstalled(installed)
	p.mu.Lock()
	latest := p.latest
	p.mu.Unlock()
	if latest != "" && (latest == st.CoreVersion || latest == s.CoreVersion || dl.Done == latest) {
		latest = "" // the update landed
	}
	versionDesc := ""
	switch {
	case dl.Active:
		versionDesc = env.CoreDownloadText(dl)
	case dl.Error != "":
		versionDesc = dl.Error
	case latest != "":
		versionDesc = i18n.Tf("有新版本 %s", latest)
	case hasActive && active.Bundled:
	case hasActive:
		versionDesc = channelLabel(active.Channel) + " · " + i18n.Tf("安装于 %s", env.FmtDate(active.InstalledAt))
	case s.CorePath != "":
		versionDesc = i18n.T("自定义内核文件")
	}
	e.Kit.Section(c, i18n.T("内核版本"), "", func() {
		e.Kit.Row(c, i18n.T("Mihomo 版本"), versionDesc, func() {
			ui.Row(c).Gap(10).Wrap().AlignItems(ui.Center).Justify(ui.End).Children(func() {
				v := st.CoreVersion
				if v == "" && hasActive {
					v = active.Version
				}
				env.Num(c, env.TextBody, env.Dash(v)).TextColor(env.Tokens(c).Muted)
				if hasActive {
					if active.Bundled {
						e.Kit.Tag(c, i18n.T("内置"), "gray")
					} else {
						e.Kit.Tag(c, channelLabel(active.Channel), channelKind(active.Channel))
					}
				}
				if dl.Active {
					env.Spinner(c, 14, i18n.T("正在更新内核"))
					return
				}
				if latest != "" {
					env.Button(c, env.Btn{Kind: env.Primary, Label: i18n.Tf("更新到 %s", latest), OnClick: func() { p.updateCore(latest) }})
				}
				label := i18n.T("检查更新")
				if p.checking {
					label = i18n.T("检查中…")
				}
				env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: label, Disabled: p.checking, OnClick: func() { p.checkUpdate(st.CoreVersion) }})
			})
		})
		for _, ic := range installed {
			p.installedRow(c, ic, dl.Active, len(installed) >= 2)
		}
		e.Kit.Row(c, "", "", func() {
			env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("安装其他版本…"), Disabled: dl.Active, OnClick: func() {
				p.cores.installOpen = true
				p.cores.channel = channelIndex(s.CoreChannel)
				p.loadReleases(channelKeys[p.cores.channel], false)
			}})
		})
	})
}

func channelKind(channel string) string {
	if channel == model.CoreChannelAlpha {
		return "orange"
	}
	return "accent"
}

func channelIndex(channel string) int {
	for i, k := range channelKeys {
		if k == channel {
			return i
		}
	}
	return 0
}

// installedRow is one installed version: name, channel, date and size,
// with 使用 / 删除. The one in use is marked where there are several.
func (p *Page) installedRow(c *ui.Context, ic model.InstalledCore, downloading, several bool) {
	e := p.e
	name := ic.Version
	if ic.Bundled {
		name = i18n.T("内置")
		if ic.Version != "" {
			name += " · " + ic.Version
		}
	}
	var parts []string
	if !ic.Bundled {
		parts = append(parts, channelLabel(ic.Channel), env.FmtDate(ic.InstalledAt))
	}
	if ic.Size > 0 {
		parts = append(parts, env.FmtBytes(ic.Size))
	}
	busy := p.cores.busy != "" || downloading
	e.Kit.Row(c.Key("core-"+ic.Version+boolKey(ic.Bundled)), name, strings.Join(parts, " · "), func() {
		if ic.Active {
			if several {
				e.Kit.Tag(c, i18n.T("使用中"), "green")
			}
			return
		}
		version := ic.Version
		if ic.Bundled {
			version = ""
		}
		ui.Row(c).Gap(8).Children(func() {
			env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("使用"), Disabled: busy, OnClick: func() { p.useCore(version) }})
			if !ic.Bundled {
				env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("删除"), Disabled: busy, OnClick: func() {
					e.Confirm(i18n.Tf("删除内核 %s？", ic.Version), i18n.T("需要时可以重新安装。"), i18n.T("删除"), true, func() {
						p.coreJob(ic.Version, func() error { return e.API.RemoveCore(ic.Version) }, i18n.Tf("已删除内核 %s", ic.Version))
					})
				}})
			}
		})
	})
}

func boolKey(b bool) string {
	if b {
		return "-bundled"
	}
	return ""
}

// useCore switches to version ("" = bundled). With the TUN helper
// installed the new binary has to be registered with it, which asks for
// administrator rights, so the user is told first.
func (p *Page) useCore(version string) {
	e := p.e
	label := version
	if label == "" {
		label = i18n.T("内置")
	}
	ok := i18n.Tf("已切换到内核 %s", label)
	if version == "" {
		ok = i18n.T("已恢复内置内核")
	}
	run := func() {
		p.coreJob(label, func() error { return e.API.UseCore(version) }, ok)
	}
	if !e.API.TUNHelperInstalled() {
		run()
		return
	}
	e.Confirm(i18n.T("切换内核"), i18n.T("会请求一次管理员权限，然后重新启动内核；系统代理保持不变。"), i18n.T("切换"), false, run)
}

// coreJob runs one 使用 / 删除 job, marking the list busy meanwhile.
func (p *Page) coreJob(version string, job func() error, ok string) {
	p.cores.busy = version
	p.e.Then(job, func(err error) {
		p.cores.busy = ""
		p.installedStale().Mark() // the list changed, announced or not
		if err != nil {
			p.e.Toast(err.Error(), true)
		} else if ok != "" {
			p.e.Toast(ok, false)
		}
	})
}

// coreUpdateSection holds the update settings.
func (p *Page) coreUpdateSection(c *ui.Context, s model.Settings) {
	p.e.Kit.Section(c, i18n.T("内核更新"), "", func() {
		check := i18n.T("每天一次")
		if s.DisableUpdateCheck {
			check = i18n.T("应用的自动检查更新已关闭，内核也不会检查")
		}
		p.switchRow(c, i18n.T("自动检查更新"), check, s.CoreAutoCheck, func(v bool) {
			s.CoreAutoCheck = v
			p.save(s, "", nil)
		})
		opts := i18n.Options(channelNames...)
		p.selectRow(c, i18n.T("更新通道"), i18n.T("预发布随最新提交构建，可能不稳定"), opts[channelIndex(s.CoreChannel)], opts, func(v string) {
			s.CoreChannel = channelKeys[0]
			for i, name := range channelNames {
				if name == i18n.KeyOf(v, channelNames) {
					s.CoreChannel = channelKeys[i]
				}
			}
			p.mu.Lock()
			p.latest = ""
			p.mu.Unlock()
			p.save(s, "", nil)
		})
		p.switchRow(c, i18n.T("自动安装更新"), i18n.T("装好后自动切换，保留旧版本"), s.CoreAutoInstall, func(v bool) {
			s.CoreAutoInstall = v
			p.save(s, "", nil)
		})
	})
}

// loadReleases fetches the release list of channel in the background.
func (p *Page) loadReleases(channel string, refresh bool) {
	e := p.e
	if p.cores.releases == nil {
		p.cores.releases = map[string][]model.CoreRelease{}
	}
	if _, ok := p.cores.releases[channel]; ok && !refresh {
		return
	}
	p.cores.loading = true
	p.cores.loadErr = ""
	var list []model.CoreRelease
	e.Then(func() (err error) {
		list, err = e.API.CoreReleases(channel, refresh)
		return err
	}, func(err error) {
		p.cores.loading = false
		if err != nil {
			p.cores.loadErr = err.Error() // shown in the dialog, not as a toast
			return
		}
		p.cores.releases[channel] = list
	})
}

// installDialog is 「安装其他版本…」: a channel segmented control and the
// releases of that channel with dates and notes, each with 安装.
func (p *Page) installDialog(c *ui.Context) {
	e := p.e
	cu := &p.cores
	if !cu.installOpen {
		return
	}
	dl := e.API.CoreDownload()
	channel := channelKeys[cu.channel]
	loading, loadErr := cu.loading, cu.loadErr
	env.Dialog(c.Key("install-core"), &cu.installOpen, env.DialogOptions{Title: i18n.T("安装其他版本"), Width: 560},
		func() {
			k, z := env.Tokens(c), env.Sizes(c)
			env.Segment(c.Key("core-channel"), i18n.Options(channelNames...), cu.channel, func(i int) {
				cu.channel = i
				p.loadReleases(channelKeys[i], false)
			}).Label(i18n.T("更新通道")).AlignSelf(ui.Start)
			list := cu.releases[channel]
			if channel == model.CoreChannelAlpha {
				dialogNote(c, i18n.T("预发布随最新提交构建，可能不稳定；版本号是提交哈希。"))
			}
			if dl.Active {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					env.Spinner(c, 14, i18n.T("正在更新内核"))
					dialogNote(c, env.CoreDownloadText(dl))
				})
				if dl.Total > 0 {
					ui.Progress(c, min(1, float64(dl.Bytes)/float64(dl.Total))).Label(i18n.T("下载进度"))
				}
			} else if dl.Error != "" {
				errorText(c, dl.Error)
			}
			switch {
			case loadErr != "":
				errorText(c, loadErr)
			case loading && len(list) == 0:
				dialogNote(c, i18n.T("正在读取版本列表…"))
			case len(list) == 0:
				dialogNote(c, i18n.T("没有可用的版本"))
			default:
				ui.Scroll(c.Key("core-releases")).MaxHeight(env.DialogMaxHeight(c, 200)).MinHeight(0).Shrink(1).
					Radius(z.FieldRadius).Border(1, k.Hair).Children(func() {
					ui.Column(c).Shrink(0).Dividers(1, k.Hair).Children(func() {
						for _, r := range list {
							p.releaseRow(c, r, dl.Active)
						}
					})
				})
			}
		},
		func() {
			label := i18n.T("刷新")
			if loading {
				label = i18n.T("读取中…")
			}
			env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: label, Disabled: loading || dl.Active,
				OnClick: func() { p.loadReleases(channel, true) }})
			ui.Spacer(c)
			env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("关闭"), OnClick: func() { cu.installOpen = false }})
		})
}

// releaseRow is one release: version, date, notes excerpt and 安装.
func (p *Page) releaseRow(c *ui.Context, r model.CoreRelease, downloading bool) {
	e, k := p.e, env.Tokens(c)
	ui.Row(c.Key("rel-"+r.Version)).Gap(12).Padding(10, 12).AlignItems(ui.Start).Children(func() {
		ui.Column(c).Gap(4).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
				env.Num(c, env.TextBodyStrong, r.Version)
				if !r.PublishedAt.IsZero() {
					env.Num(c, env.TextCaption, env.FmtDate(r.PublishedAt.Local())).TextColor(k.Muted)
				}
				if r.Size > 0 {
					env.Num(c, env.TextCaption, env.FmtBytes(r.Size)).TextColor(k.Muted)
				}
			})
			if r.Notes != "" {
				env.Text(c, env.TextCaption, r.Notes).TextColor(k.Muted).MaxLines(3)
			}
		})
		if r.Installed {
			e.Kit.Tag(c, i18n.T("已安装"), "green")
			return
		}
		env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("安装"), Disabled: downloading, OnClick: func() {
			var list []model.CoreRelease
			listed := false
			e.Then(func() error {
				if err := e.API.InstallCore(r.Channel, r.Version); err != nil {
					return err
				}
				// re-read the list so the row shows 已安装 (the service
				// answers from its cache; no network)
				if l, err := e.API.CoreReleases(r.Channel, false); err == nil {
					list, listed = l, true
				}
				return nil
			}, func(err error) {
				p.installedStale().Mark()
				if err != nil {
					e.Toast(err.Error(), true)
					return
				}
				if listed {
					p.cores.releases[r.Channel] = list
				}
				e.Toast(i18n.Tf("内核 %s 已安装，可在列表中点「使用」切换", r.Version), false)
			})
		}})
	})
}
