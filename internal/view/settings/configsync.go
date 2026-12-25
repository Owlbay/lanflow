package settings

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// 配置同步 (docs/config-sync.md), in 设置 › 常规: where lanflow.yaml
// lives (关闭 / iCloud 云盘 / 自定义文件夹), the file and its state, and
// banners for a refused change (with the line), conflict copies (the
// user picks one, nothing is deleted) and links this machine's keychain
// lacks. Turning sync on beside a different file asks which side wins
// (the 合并 dialog); it is never decided silently.

// syncUI is the section's state; the fields set by jobs are under p.mu.
type syncUI struct {
	busy   bool
	choice *syncChoice  // the 合并 dialog, nil when closed
	pass   *passDialog  // the 同步口令 dialog, nil when closed
	diff   *syncDiff    // the 差异预览 dialog, nil when closed
	data   dataBundleUI // the 数据包 rows and dialogs (databundle.go)
}

// syncChoice is a pending SetConfigSync or manual SyncConfigNow that needs
// the user's choice.
type syncChoice struct {
	mode, dir string
	manual    bool // true: triggered by SyncConfigNow(SyncDirBoth)
	open      bool
}

// syncDiff holds the dry-run diff preview for a conflict copy or sync file.
type syncDiff struct {
	open    bool
	title   string
	loading bool
	err     string
	res     model.ConfigApplyResult
	paged   bool // opened as a phone's page (phoneSyncDiff)
}

// syncModes are the choices of 同步位置 and the one in effect.
func syncModes(st model.ConfigSyncStatus) (cur string, opts []string, pick func(*Page, string)) {
	off, icloud, folder := i18n.T("关闭|开关"), i18n.T("iCloud 云盘"), i18n.T("自定义文件夹…")
	opts = []string{off}
	if st.ICloudAvailable || st.Mode == model.SyncICloud {
		opts = append(opts, icloud)
	}
	opts = append(opts, folder)
	cur = off
	switch st.Mode {
	case model.SyncICloud:
		cur = icloud
	case model.SyncFolder:
		cur = folder
	}
	return cur, opts, func(p *Page, v string) {
		switch v {
		case off:
			p.setSync(model.SyncOff, "", "")
		case icloud:
			p.setSync(model.SyncICloud, "", "")
		case folder:
			go p.pickSyncFolder()
		}
	}
}

// syncModeDesc is what 同步位置 has to say: where to go without iCloud, and
// where the links stay while they are not sealed into the file.
func syncModeDesc(e *env.Env, st model.ConfigSyncStatus) string {
	var parts []string
	if off := st.Path == ""; off && !st.ICloudAvailable {
		switch {
		case e.Mac:
			parts = append(parts, i18n.T("没有找到 iCloud 云盘；可以选择 OneDrive、坚果云等同步盘里的文件夹"))
		case e.Windows:
			parts = append(parts, i18n.T("安装 iCloud for Windows 后可选 iCloud 云盘，也可选择 OneDrive 等文件夹"))
		}
	}
	if !st.Encrypted {
		switch {
		case e.Mobile:
			parts = append(parts, i18n.T("订阅链接留在本机的安全存储中"))
		case e.Mac:
			parts = append(parts, i18n.T("订阅链接留在钥匙串中"))
		default:
			parts = append(parts, i18n.T("订阅链接留在凭据管理器中"))
		}
	}
	return strings.Join(parts, "\n")
}

// syncImportDesc is the 直接导入 row's description.
func syncImportDesc(st model.ConfigSyncStatus) string {
	if st.ICloudAvailable && st.ICloudHasFile {
		return i18n.T("iCloud 云盘中已有 lanflow.yaml")
	}
	return i18n.T("只导入一次 lanflow.yaml，不开启同步")
}

// autoSyncDesc is the 自动同步 row's description.
func autoSyncDesc(auto bool) string {
	if !auto {
		return ""
	}
	return i18n.T("其他设备的修改也会自动载入")
}

// cardButton is a button on a card's row.
func cardButton(c *ui.Context, label string, disabled bool, fn func()) ui.Element {
	return env.Button(c.Key("card:"+label), env.Btn{Kind: env.Secondary, OnCard: true, Label: label, Disabled: disabled, OnClick: fn})
}

// wrapRowLabel is the least width a label keeps beside its row's controls.
const wrapRowLabel = 200

// wrapRow is Kit.Row for a row of buttons or a wide field: where they would
// leave the label less than wrapRowLabel, as beside a tablet's side list,
// they go under it and wrap, rather than being cut off at the card's edge.
// The controls in it start at the left, as they do under the label.
func wrapRow(c *ui.Context, label, desc string, control func()) {
	k, z := env.Tokens(c), env.Sizes(c)
	row := ui.Row(c).MinHeight(z.SettingRow).Padding(8, 16, 8, 20).Gap(12).GapY(8).Wrap().
		AlignItems(ui.Center).AlignContent(ui.Center)
	if env.Reveal(row, label) { // a jump from the search
		row.Background(k.AccentSoft)
	}
	row.Children(func() {
		ui.Column(c).Gap(2).Grow(1).Shrink(1).Basis(wrapRowLabel).MinWidth(0).Children(func() {
			env.Text(c, env.TextBodyStrong, label)
			if desc != "" {
				env.Text(c, env.TextCaption, desc).TextColor(k.Muted)
			}
		})
		ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Shrink(0).MaxWidthPercent(100).Children(control)
	})
}

// syncBanner is sectionBanner with buttons that go under the message where
// they would squeeze it, as wrapRow's do.
func (p *Page) syncBanner(c *ui.Context, kind, msg string, actions func()) {
	if actions == nil {
		p.sectionBanner(c, true, kind, msg, nil)
		return
	}
	tone, icon := env.ToneOf(c, "accent"), "info"
	switch kind {
	case "warn":
		tone, icon = env.ToneOf(c, "orange"), "warn"
	case "error":
		tone, icon = env.ToneOf(c, "red"), "warn"
	}
	z := env.Sizes(c)
	ui.Box(c).Padding(10, 12).Children(func() {
		ui.Row(c).Gap(10).GapY(8).Wrap().Padding(8, 14).MinHeight(z.Control).Radius(z.MenuRadius).Background(tone.Soft).
			AlignItems(ui.Center).AlignContent(ui.Center).Role(ui.RoleStatus).Children(func() {
			ui.Box(c).TextColor(tone.Text).Shrink(0).Children(func() { p.e.Kit.Icon(c, icon, z.Icon) })
			env.Text(c, env.TextBody, msg).Grow(1).Shrink(1).Basis(wrapRowLabel).MinWidth(0)
			ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Shrink(0).MaxWidthPercent(100).Children(actions)
		})
	})
}

func (p *Page) configSyncSection(c *ui.Context, _ *ui.Theme) {
	e := p.e
	st := e.API.ConfigSyncStatus()
	p.mu.Lock()
	busy := p.sync.busy
	p.mu.Unlock()
	e.Kit.Section(c, i18n.T("配置同步"), i18n.T("同步设置、规则和订阅"), func() {
		cur, opts, pick := syncModes(st)
		e.Kit.Row(c, i18n.T("同步位置"), syncModeDesc(e, st), func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if busy {
					env.Spinner(c, 14, i18n.T("正在处理"))
				}
				v := cur
				if env.Select(c.Key("sync-mode"), i18n.T("同步位置"), &v, opts).Disabled(busy).Changed() {
					pick(p, v)
				}
			})
		})
		if st.Path == "" {
			wrapRow(c, i18n.T("直接导入"), syncImportDesc(st), func() {
				ui.Row(c).Gap(8).Wrap().Children(func() {
					if st.ICloudAvailable && st.ICloudHasFile {
						cardButton(c, i18n.T("预览差异"), busy, func() {
							p.openSyncDiff("lanflow.yaml", filepath.Join(st.ICloudDir, "lanflow.yaml"))
						})
						cardButton(c, i18n.T("从 iCloud 导入"), busy, func() { p.importSyncFile("") })
					}
					cardButton(c, i18n.T("从同步文件导入…"), busy, func() { go p.pickSyncImportFile() })
				})
			})
			p.dataBundleRows(c, st, busy)
			return
		}
		e.Kit.Row(c, i18n.T("自动同步"), autoSyncDesc(st.AutoSync), func() {
			auto := st.AutoSync
			if flip(c, "sync-auto", i18n.T("自动同步"), &auto, busy) {
				p.setSyncAuto(auto)
			}
		})
		wrapRow(c, i18n.T("同步文件"), syncStateText(st, e.Mac), func() {
			ui.Row(c).Gap(8).Wrap().Children(func() {
				if !st.AutoSync {
					cardButton(c, i18n.T("立即上传"), busy, func() { p.syncNow(model.SyncDirPush) })
					cardButton(c, i18n.T("立即拉取"), busy, func() { p.syncNow(model.SyncDirPull) })
					cardButton(c, i18n.T("预览差异"), busy, func() { p.openSyncDiff("lanflow.yaml", st.Path) })
				} else {
					cardButton(c, i18n.T("立即同步"), busy, func() { p.syncNow(model.SyncDirBoth) })
				}
				if st.Mode == model.SyncFolder {
					cardButton(c, i18n.T("更改…"), busy, func() { go p.pickSyncFolder() })
				}
				if !e.Mobile { // no file manager to show it in
					cardButton(c, revealLabel(e), false, func() { env.RevealInFolder(st.Path) })
				}
			})
		})
		p.syncPassphraseRows(c, st, busy)
		p.syncBanners(c, st, busy)
		p.dataBundleRows(c, st, busy)
	})
	p.syncChoiceDialog(c, st)
}

// phoneConfigSync is 配置同步 on a phone: where the file lives as a
// value with its choices behind, the file and its state, the passphrase
// and what needs the user as rows; the 合并 choice is a page.
func (p *Page) phoneConfigSync(c *ui.Context) {
	e := p.e
	st := e.API.ConfigSyncStatus()
	p.mu.Lock()
	busy := p.sync.busy
	p.mu.Unlock()
	cur, opts, pick := syncModes(st)
	foot := i18n.T("同步设置、覆写、自定义规则和订阅。")
	if !st.Encrypted {
		foot = i18n.T("同步设置、覆写、自定义规则和订阅。订阅链接留在本机的安全存储中")
	}
	phoneBlock(c, i18n.T("配置同步"), foot, func() {
		value := cur
		if busy {
			value = i18n.T("正在处理")
		}
		if p.navRow(c, i18n.T("同步位置"), "", value) && !busy {
			p.pushChoice(i18n.T("同步位置"), cur, opts, func(v string) { pick(p, v) })
		}
		if st.Path == "" {
			importLabel := i18n.T("从 iCloud / 文件导入…")
			if env.Material() {
				importLabel = i18n.T("从文件导入…")
			}
			if st.ICloudAvailable && st.ICloudHasFile {
				if actionRow(c, i18n.T("从 iCloud 导入"), false, busy).Clicked() {
					p.importSyncFile("")
				}
			}
			if actionRow(c, importLabel, false, busy).Clicked() {
				go p.pickSyncImportFile()
			}
			return
		}
		p.switchRow(c, i18n.T("自动同步"), autoSyncDesc(st.AutoSync), st.AutoSync, func(on bool) {
			if !busy {
				p.setSyncAuto(on)
			}
		})
		infoRow(c, i18n.T("同步文件"), syncStateText(st, false), "")
		if !st.AutoSync {
			if actionRow(c, i18n.T("立即上传"), false, busy).Clicked() {
				p.syncNow(model.SyncDirPush)
			}
			if actionRow(c, i18n.T("立即拉取"), false, busy).Clicked() {
				p.syncNow(model.SyncDirPull)
			}
		} else {
			if actionRow(c, i18n.T("立即同步"), false, busy).Clicked() {
				p.syncNow(model.SyncDirBoth)
			}
		}
		if st.Mode == model.SyncFolder && actionRow(c, i18n.T("更改文件夹…"), false, busy).Clicked() {
			go p.pickSyncFolder()
		}
		p.syncPassphraseRows(c, st, busy)
		p.syncBanners(c, st, busy)
	})
	p.phoneSyncChoice()
}

// phoneSyncChoice pushes the 合并 choice as a page when a job asks for it.
func (p *Page) phoneSyncChoice() {
	p.mu.Lock()
	ch := p.sync.choice
	if ch != nil && !ch.open {
		p.sync.choice, ch = nil, nil
	}
	p.mu.Unlock()
	if ch == nil || p.sub != nil {
		return
	}
	p.pushPage(i18n.T("同步文件夹中已有配置"), func(c *ui.Context) {
		for _, note := range choiceNotes() {
			phoneFoot(c, note)
		}
		phoneSpacer(c)
		phoneGroup(c, func() {
			if actionRow(c, i18n.T("使用文件中的配置"), false, false).Clicked() {
				ch.open, p.sub = false, nil
				if ch.manual {
					p.syncNow(model.SyncDirPull)
				} else {
					p.setSync(ch.mode, ch.dir, model.SyncUseFile)
				}
			}
			if actionRow(c, i18n.T("用本机配置覆盖文件"), false, false).Clicked() {
				ch.open, p.sub = false, nil
				if ch.manual {
					p.syncNow(model.SyncDirPush)
				} else {
					p.setSync(ch.mode, ch.dir, model.SyncUseLocal)
				}
			}
		})
	})
	p.sub.back = func() { ch.open = false }
}

// phoneBanner is one of syncBanners on a phone: the message, its actions
// as rows under it (actions nil: none).
func (p *Page) phoneBanner(c *ui.Context, key, kind, msg string, actions func()) {
	ui.Column(c.Key("banner:"+key)).FillWidth().Dividers(1, env.Tokens(c).Hair).Children(func() {
		ui.Box(c).Padding(8, 10).Children(func() { p.e.Kit.Banner(c, kind, msg, nil) })
		if actions != nil {
			actions()
		}
	})
}

// syncStateText is the 同步文件 row's description.
func syncStateText(st model.ConfigSyncStatus, mac bool) string {
	parts := []string{st.Path}
	switch {
	case st.State == model.SyncStateWaiting:
		if mac || st.Mode == model.SyncICloud {
			parts = append(parts, i18n.T("正在等待 iCloud 下载文件…"))
		} else {
			parts = append(parts, i18n.T("正在等待云盘下载文件…"))
		}
	case st.PendingLocal:
		parts = append(parts, i18n.T("有尚未上传的本机改动"))
	case !st.LastAppliedAt.IsZero() && st.LastAppliedAt.After(st.LastWrittenAt):
		parts = append(parts, i18n.Tf("上次加载：%s", env.FmtDateTime(st.LastAppliedAt.Local())))
	case !st.LastWrittenAt.IsZero():
		parts = append(parts, i18n.Tf("上次写入：%s", env.FmtDateTime(st.LastWrittenAt.Local())))
	}
	return strings.Join(parts, "\n")
}

// syncBanners shows what needs the user: a refused change, conflict
// copies, missing links.
func (p *Page) syncBanners(c *ui.Context, st model.ConfigSyncStatus, busy bool) {
	e := p.e
	// banner is a banner and its actions: buttons in it on the desktop,
	// rows under it on a phone (phone nil: none there).
	banner := func(key, kind, msg string, desk, phone func()) {
		if env.PhoneUI && e.Phone {
			p.phoneBanner(c, key, kind, msg, phone)
			return
		}
		p.syncBanner(c, kind, msg, desk)
	}
	// secrets picks the wording of where secrets live: the keychain on
	// macOS, the credential manager elsewhere, the device's secure
	// storage on iOS and Android.
	secrets := func(mac, other, mobile string) string {
		switch {
		case e.Mobile:
			return mobile
		case e.Mac:
			return mac
		}
		return other
	}
	if st.Error != "" {
		msg := i18n.Tf("同步文件的修改没有加载，配置保持不变：%s", st.Error)
		if st.ErrorLine > 0 && !strings.Contains(st.Error, i18n.Tf("第 %d 行", st.ErrorLine)) {
			msg = i18n.Tf("同步文件第 %d 行的修改没有加载，配置保持不变：%s", st.ErrorLine, st.Error)
		}
		var show func()
		if !e.Mobile { // no file manager to show it in
			show = func() { cardButton(c, revealLabel(e), false, func() { env.RevealInFolder(st.Path) }) }
		}
		banner("error", "error", msg, show, nil)
	}
	if pd := st.Pending; pd != nil {
		msg := pd.Detail
		if pd.Summary != "" {
			msg += "\n" + pd.Summary
		}
		hash, locked := pd.Hash, pd.Reason == model.SyncUnverifiedLocked
		diff := func() {
			if env.PhoneUI && e.Phone {
				p.phoneSyncDiff("lanflow.yaml", "")
			} else {
				p.openSyncDiff("lanflow.yaml", "")
			}
		}
		load := func() {
			p.syncJob(func() error {
				res, err := e.API.ConfirmSyncFile(hash)
				if err == nil && res.Summary != "" {
					e.Toast(res.Summary, false)
				}
				return err
			}, "")
		}
		overwrite := func() {
			e.Confirm(i18n.T("用本机配置覆盖同步文件？"), i18n.T("同步文件中待确认的改动不会被加载；原文件备份到数据目录的 sync-backups 文件夹。"), i18n.T("覆盖文件"), true, func() {
				p.syncNow(model.SyncDirPush)
			})
		}
		unlock := func() { p.openPassDialog(passUnlock) }
		banner("pending", "warn", msg, func() {
			cardButton(c, i18n.T("查看差异"), busy, diff)
			if locked {
				cardButton(c, i18n.T("输入同步口令…"), busy, unlock)
			}
			cardButton(c, i18n.T("用本机配置覆盖文件"), busy, overwrite)
			cardButton(c, i18n.T("加载"), busy, load)
		}, func() {
			if actionRow(c, i18n.T("查看差异"), false, busy).Clicked() {
				diff()
			}
			if locked && actionRow(c, i18n.T("输入同步口令…"), false, busy).Clicked() {
				unlock()
			}
			if actionRow(c, i18n.T("加载"), false, busy).Clicked() {
				load()
			}
			if actionRow(c, i18n.T("用本机配置覆盖文件"), false, busy).Clicked() {
				overwrite()
			}
		})
	}
	for _, name := range st.Conflicts {
		name := name
		keep := func() {
			e.Confirm(i18n.T("保留当前的 lanflow.yaml？"), i18n.Tf("冲突副本「%s」会移到数据目录的 sync-backups 文件夹，不会被删除。", name), i18n.T("保留当前文件"), false, func() {
				p.syncJob(func() error { return e.API.ResolveConfigConflict(name, false) }, i18n.T("已保留当前文件"))
			})
		}
		use := func() {
			e.Confirm(i18n.Tf("改用冲突副本「%s」？", name), i18n.T("副本中的配置校验通过后会加载到本机并成为 lanflow.yaml；当前文件会移到数据目录的 sync-backups 文件夹。"), i18n.T("使用副本"), false, func() {
				p.syncJob(func() error { return e.API.ResolveConfigConflict(name, true) }, i18n.T("已改用冲突副本"))
			})
		}
		banner("conflict:"+name, "warn", i18n.Tf("冲突副本「%s」：两台设备同时修改了配置。未保留的会移到备份文件夹。", name), func() {
			conflictPath := filepath.Join(filepath.Dir(st.Path), name)
			cardButton(c, i18n.T("预览差异"), busy, func() { p.openSyncDiff(name, conflictPath) })
			cardButton(c, i18n.T("保留当前文件"), busy, keep)
			cardButton(c, i18n.T("保留此副本"), busy, use)
		}, func() {
			if actionRow(c, i18n.T("保留当前文件"), false, busy).Clicked() {
				keep()
			}
			if actionRow(c, i18n.T("保留此副本"), false, busy).Clicked() {
				use()
			}
		})
	}
	if n := len(st.MissingSecrets); n > 0 {
		names := strings.Join(st.MissingSecrets, i18n.T("、"))
		msg := secrets(i18n.Tf("%d 个订阅的链接不在本机钥匙串中（%s），请在「订阅」页编辑并重新输入链接。", n, names),
			i18n.Tf("%d 个订阅的链接不在本机凭据管理器中（%s），请在「订阅」页编辑并重新输入链接。", n, names),
			i18n.Tf("%d 个订阅的链接不在本机的安全存储中（%s），请在「订阅」页编辑并重新输入链接。", n, names))
		goSubs := func() { e.Navigate(env.Subs, "") }
		banner("subs", "info", msg, func() {
			cardButton(c, i18n.T("前往订阅"), false, goSubs)
		}, func() {
			if actionRow(c, i18n.T("前往订阅"), false, false).Clicked() {
				goSubs()
			}
		})
	}
	if n := len(st.MissingNodeSecrets); n > 0 && !st.Locked {
		names := strings.Join(st.MissingNodeSecrets, i18n.T("、"))
		msg := secrets(i18n.Tf("%d 个手动节点的凭据不在本机钥匙串中（%s），请在「代理」页编辑并重新填写凭据。", n, names),
			i18n.Tf("%d 个手动节点的凭据不在本机凭据管理器中（%s），请在「代理」页编辑并重新填写凭据。", n, names),
			i18n.Tf("%d 个手动节点的凭据不在本机的安全存储中（%s），请在「代理」页编辑并重新填写凭据。", n, names))
		goProxies := func() { e.Navigate(env.Proxies, "") }
		banner("nodes", "info", msg, func() {
			cardButton(c, i18n.T("前往代理"), false, goProxies)
		}, func() {
			if actionRow(c, i18n.T("前往代理"), false, false).Clicked() {
				goProxies()
			}
		})
	}
	// Locked: the 同步口令 row under 用口令加密链接 asks for it (syncLockedRow).
	if st.WebDAVPasswordMissing && !st.Locked {
		msg := secrets(i18n.T("同步文件中设置了 WebDAV 密码，但本机钥匙串里没有；需要备份到 WebDAV 时请重新输入密码。"),
			i18n.T("同步文件中设置了 WebDAV 密码，但本机凭据管理器里没有；需要备份到 WebDAV 时请重新输入密码。"),
			i18n.T("同步文件中设置了 WebDAV 密码，但本机的安全存储里没有；需要备份到 WebDAV 时请重新输入密码。"))
		banner("webdav", "info", msg, nil, nil)
	}
}

// setSync calls SetConfigSync off the UI thread; a folder with a
// different lanflow.yaml opens the 合并 dialog.
func (p *Page) setSync(mode, dir, choice string) {
	e := p.e
	p.syncJob(func() error {
		err := e.API.SetConfigSync(mode, dir, choice)
		if errors.Is(err, app.ErrConfigSyncChoice) {
			p.mu.Lock()
			p.sync.choice = &syncChoice{mode: mode, dir: dir, open: true}
			p.mu.Unlock()
			return nil
		}
		if err == nil && mode != model.SyncOff {
			p.promptUnlockIfLocked()
		}
		return err
	}, syncOK(mode, choice))
}

func syncOK(mode, choice string) string {
	switch {
	case mode == model.SyncOff:
		return i18n.T("配置同步已关闭；同步文件保留在原处")
	case choice == model.SyncUseFile:
		return i18n.T("已开启配置同步并加载了文件中的配置")
	}
	return ""
}

// syncJob runs job with the section marked busy.
func (p *Page) syncJob(job func() error, ok string) {
	p.mu.Lock()
	p.sync.busy = true
	p.mu.Unlock()
	p.e.Run(func() error {
		err := job()
		p.mu.Lock()
		p.sync.busy = false
		p.mu.Unlock()
		return err
	}, ok)
}

// setSyncAuto toggles background automatic sync off the UI thread.
func (p *Page) setSyncAuto(auto bool) {
	p.syncJob(func() error { return p.e.API.SetConfigSyncAuto(auto) }, "")
}

// syncNow runs one manual sync (push, pull, or auto-direction) off the UI thread.
func (p *Page) syncNow(direction string) {
	e := p.e
	p.syncJob(func() error {
		res, err := e.API.SyncConfigNow(direction)
		if errors.Is(err, app.ErrConfigSyncChoice) {
			st := e.API.ConfigSyncStatus()
			p.mu.Lock()
			p.sync.choice = &syncChoice{mode: st.Mode, dir: st.Dir, manual: true, open: true}
			p.mu.Unlock()
			return nil
		}
		if err != nil {
			return err
		}
		if res.Summary != "" {
			e.Toast(res.Summary, false)
		}
		if direction != model.SyncDirPush {
			p.promptUnlockIfLocked()
		}
		return nil
	}, "")
}

// importSyncFile imports a lanflow.yaml directly ("" = iCloud Drive). If the
// file's secrets are sealed and locked on this device, it opens the passphrase
// prompt so the user can decrypt and import in one flow.
func (p *Page) importSyncFile(path string) {
	e := p.e
	p.syncJob(func() error {
		res, err := e.API.ImportConfigFile(path, "")
		if errors.Is(err, app.ErrSyncPassphraseRequired) {
			e.OnUI(func() { p.openImportPassDialog(path) }) // which reads the file again
			return nil
		}
		e.DropTemp(path)
		if err != nil {
			return err
		}
		msg := res.Summary
		if msg == "" {
			msg = i18n.T("配置已导入")
		}
		e.Toast(msg, false)
		return nil
	}, "")
}

// pickSyncImportFile asks the user to pick a lanflow.yaml (on iOS/macOS the
// system picker opens iCloud Drive natively) and imports it directly.
func (p *Page) pickSyncImportFile() {
	paths, err := p.e.Open(mygo.OpenDialogOptions{
		Title:   i18n.T("选择同步配置文件"),
		Message: i18n.T("选择 iCloud 云盘或其他同步盘中的 lanflow.yaml 文件。"),
		Filters: []mygo.FileFilter{{Name: i18n.T("YAML 配置"), Extensions: []string{"yaml", "yml"}}},
	})
	if err != nil || len(paths) == 0 {
		return
	}
	p.importSyncFile(filepath.Clean(paths[0]))
}

// pickSyncFolder asks for a folder (the system dialog blocks: own
// goroutine) and turns folder sync on there.
func (p *Page) pickSyncFolder() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title:             i18n.T("选择同步文件夹"),
		Message:           i18n.T("选择 OneDrive、坚果云等同步盘里的文件夹，lanflow.yaml 会保存在其中。"),
		Directory:         true,
		CreateDirectories: true,
	})
	if err != nil || len(paths) == 0 {
		return
	}
	p.setSync(model.SyncFolder, filepath.Clean(paths[0]), "")
}

// choiceNotes say what each side of the 合并 choice does.
func choiceNotes() []string {
	return []string{
		i18n.T("lanflow.yaml 与本机配置不同，请选择保留哪一份："),
		i18n.T("· 使用文件中的配置：替换本机的设置、覆写、自定义规则和订阅，TUN、内核路径等本机项不变。"),
		i18n.T("· 用本机配置覆盖文件：原文件备份到数据目录的 sync-backups 文件夹。"),
	}
}

// syncChoiceDialog asks which configuration wins when sync is turned on
// beside a different lanflow.yaml, or when both sides changed in manual sync.
func (p *Page) syncChoiceDialog(c *ui.Context, st model.ConfigSyncStatus) {
	p.mu.Lock()
	ch := p.sync.choice
	p.mu.Unlock()
	if ch == nil {
		return
	}
	if !ch.open {
		p.mu.Lock()
		p.sync.choice = nil
		p.mu.Unlock()
		return
	}
	choiceDir := ch.dir
	if ch.mode == model.SyncICloud {
		choiceDir = st.ICloudDir
	}
	env.Dialog(c.Key("sync-choice"), &ch.open, env.DialogOptions{Title: i18n.T("同步文件夹中已有配置"), Width: 520},
		func() {
			for _, note := range choiceNotes() {
				env.Text(c, env.TextBody, note)
			}
		},
		func() {
			// Four buttons are wider than the dialog in some languages.
			ui.Row(c).Gap(8).Grow(1).Shrink(1).MinWidth(0).Wrap().AlignItems(ui.Center).Justify(ui.End).Children(func() {
				if choiceDir != "" {
					cardButton(c, i18n.T("预览差异"), false, func() {
						p.openSyncDiff("lanflow.yaml", filepath.Join(choiceDir, "lanflow.yaml"))
					})
				}
				ui.Spacer(c)
				cardButton(c, i18n.T("取消"), false, func() { ch.open = false })
				cardButton(c, i18n.T("用本机配置覆盖文件"), false, func() {
					ch.open = false
					if ch.manual {
						p.syncNow(model.SyncDirPush)
					} else {
						p.setSync(ch.mode, ch.dir, model.SyncUseLocal)
					}
				})
				env.Button(c, env.Btn{Kind: env.Primary, Label: i18n.T("使用文件中的配置"), OnClick: func() {
					ch.open = false
					if ch.manual {
						p.syncNow(model.SyncDirPull)
					} else {
						p.setSync(ch.mode, ch.dir, model.SyncUseFile)
					}
				}})
			})
		})
}

// openSyncDiff computes the dry-run diff between this machine's configuration
// and path off the UI thread and displays it in syncDiffDialog.
func (p *Page) openSyncDiff(title, path string) *syncDiff {
	d := &syncDiff{open: true, title: title, loading: true}
	p.mu.Lock()
	p.sync.diff = d
	p.mu.Unlock()
	go func() {
		res, err := p.e.API.ApplyConfigFile(path, true)
		p.mu.Lock()
		d.loading = false
		if err != nil {
			d.err = err.Error()
		} else {
			d.res = res
		}
		p.mu.Unlock()
		p.e.Redraw()
	}()
	return d
}

// phoneSyncDiff is openSyncDiff on a phone: the diff is a pushed page.
func (p *Page) phoneSyncDiff(title, path string) {
	d := p.openSyncDiff(title, path)
	d.paged = true
	p.pushPage(i18n.Tf("配置差异 · %s", title), func(c *ui.Context) {
		p.mu.Lock()
		loading, errText, res := d.loading, d.err, d.res
		p.mu.Unlock()
		syncDiffBody(c, loading, errText, res)
	})
	p.sub.back = func() { d.open = false }
}

func (p *Page) syncDiffDialog(c *ui.Context, _ *ui.Theme) {
	p.mu.Lock()
	d := p.sync.diff
	if d != nil && !d.open {
		p.sync.diff = nil
		d = nil
	}
	var title, errText string
	var loading bool
	var res model.ConfigApplyResult
	if d != nil {
		title, loading, errText, res = d.title, d.loading, d.err, d.res
	}
	p.mu.Unlock()
	if d == nil || p.e.Phone && d.paged { // phoneSyncDiff's page shows it
		return
	}
	env.Dialog(c.Key("sync-diff"), &d.open, env.DialogOptions{Title: i18n.Tf("配置差异 · %s", title), Width: 640},
		func() { syncDiffBody(c, loading, errText, res) },
		func() { cardButton(c, i18n.T("关闭"), false, func() { d.open = false }) })
}

// syncDiffBody is the diff preview's content, shared by the desktop
// dialog and the phone page.
func syncDiffBody(c *ui.Context, loading bool, errText string, res model.ConfigApplyResult) {
	k := env.Tokens(c)
	switch {
	case loading:
		ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(16, 0).Children(func() {
			env.Spinner(c, 14, i18n.T("生成差异…"))
			env.Text(c, env.TextCaption, i18n.T("生成差异…")).TextColor(k.Muted)
		})
	case errText != "":
		errorText(c, errText)
	case len(res.Diff) == 0:
		env.Text(c, env.TextCaption, i18n.T("没有差异")).TextColor(k.Muted)
	default:
		if res.Summary != "" {
			env.Text(c, env.TextCaption, res.Summary).TextColor(k.Muted)
		}
		size, _ := env.TextStyle(c, env.TextCaption)
		code := env.CodeTheme(c)
		env.Frame(c, ui.Scroll(c.Key("sync-diff-scroll"))).MaxHeight(env.DialogMaxHeight(c, 200)).MinHeight(0).Shrink(1).
			Background(code.Background).Padding(8, 12).Children(func() {
			ui.Column(c).Gap(1).Shrink(0).Selectable().Children(func() {
				const maxLines = 400
				for _, ln := range res.Diff[:min(len(res.Diff), maxLines)] {
					prefix, col := "  ", k.Muted
					switch ln.Op {
					case '+':
						prefix, col = "+ ", code.Added
					case '-':
						prefix, col = "- ", code.Deleted
					}
					ui.Text(c, prefix+ln.Text).Font("monospace").FontSize(size).TextColor(col)
				}
				if len(res.Diff) > maxLines {
					env.Text(c, env.TextCaption, i18n.Tf("… 其余 %d 行已省略", len(res.Diff)-maxLines)).TextColor(k.Muted).Padding(4, 0, 0, 0)
				}
			})
		})
	}
}
