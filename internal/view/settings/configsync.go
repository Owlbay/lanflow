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
	"lanflow/internal/platform/perm"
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
	keep      string    // which side wins, as chosen so far: model.SyncUseFile, SyncUseLocal, or "" for none
	diff      *syncDiff // 预览差异 in the dialog, its next layer
}

// syncDiff holds the dry-run diff preview for a conflict copy or sync file.
type syncDiff struct {
	open    bool
	title   string
	loading bool
	err     string
	again   func() // does it once more after a refusal, else nil
	res     model.ConfigApplyResult
	paged   bool // opened as a phone's page (phoneSyncDiff)
}

// onIOS reports whether e is a phone or tablet of Apple's.
func onIOS(e *env.Env) bool { return e.Mobile && !env.Material() }

// iCloudReason is why iCloud Drive cannot be chosen there.
func iCloudReason() string {
	_, detail := app.PermissionText(perm.ICloud)
	return strings.TrimSuffix(detail, i18n.T("。")) // a line of a row has no stop
}

// iCloudRow says so under 同步位置, with the way to the system settings. iOS
// keeps the choice on the list either way (specs/permission-on-use §2.1).
func iCloudRow(c *ui.Context, e *env.Env, st model.ConfigSyncStatus) {
	if !onIOS(e) || st.ICloudAvailable || st.ICloudUnknown {
		return
	}
	name, _ := env.PermissionName(perm.ICloud)
	e.PermissionRow(c, name, env.PermissionNote{Text: iCloudReason(), Tone: env.PermissionWarn, Missing: true,
		Button: e.OpenSettingsLabel(), OnTap: func() { e.OpenPermissionSettings(perm.ICloud) }}, nil)
}

// syncModes are the choices of 同步位置 and the one in effect.
func syncModes(e *env.Env, st model.ConfigSyncStatus) (cur string, opts []string, pick func(*Page, string)) {
	off, icloud, folder := i18n.T("关闭|开关"), i18n.T("iCloud 云盘"), i18n.T("自定义文件夹…")
	opts = []string{off}
	if st.ICloudAvailable || st.Mode == model.SyncICloud || onIOS(e) {
		opts = append(opts, icloud)
	}
	// Android's folder picker gives no path to sync with yet (docs/limitations.md).
	if !e.Mobile || !env.Material() || st.Mode == model.SyncFolder {
		opts = append(opts, folder)
	}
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
			p.syncJobAs(func() string { return syncFailed(p.e.API.ConfigSyncStatus(), model.SyncICloud, "") }, func() error {
				// As it is now, not as it was when the choices were listed.
				p.e.API.LookForICloud()
				if now := p.e.API.ConfigSyncStatus(); onIOS(p.e) && !now.ICloudAvailable {
					if now.Mode != model.SyncICloud {
						return env.Explained(iCloudReason()) // and stays as it is
					}
					return nil
				}
				return p.turnSync(model.SyncICloud, "", "")
			}, nil)
		case folder:
			go p.pickSyncFolder()
		}
	}
}

// syncModeDesc is what 同步位置 has to say: where to go without iCloud, and
// where the links stay while they are not sealed into the file.
func syncModeDesc(e *env.Env, st model.ConfigSyncStatus) string {
	var parts []string
	if off := st.Path == ""; off && !st.ICloudAvailable && !st.ICloudUnknown {
		switch {
		case e.Mac:
			parts = append(parts, i18n.T("没有找到 iCloud 云盘；可以选择 OneDrive、坚果云等同步盘里的文件夹"))
		case e.Windows:
			parts = append(parts, i18n.T("安装 iCloud for Windows 后可选 iCloud 云盘，也可选择 OneDrive 等文件夹"))
		}
	}
	if !st.Encrypted {
		switch {
		case !e.Windows:
			parts = append(parts, i18n.T("订阅链接留在本机的安全存储中"))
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

// bannerAct is something a banner of 配置同步 has the user do.
type bannerAct struct {
	label    string
	disabled bool
	do       func()
}

// syncBanner is one of syncBanners: the message with acts, the main one last,
// as its buttons, two at most, and what else can be done (more) under it: as
// buttons, on a phone as rows.
func (p *Page) syncBanner(c *ui.Context, key, kind, msg string, acts []bannerAct, more ...bannerAct) {
	var buttons func()
	if len(acts) > 0 {
		buttons = func() {
			for _, a := range acts {
				env.NoteButton(c.Key(a.label), env.Btn{Kind: env.Secondary, Label: a.label, Disabled: a.disabled, OnClick: a.do})
			}
		}
	}
	ui.Column(c.Key("banner:" + key)).FillWidth().Children(func() {
		ui.Box(c).Padding(10, 12).Children(func() { env.Banner(c, kind, msg, buttons) })
		if len(more) == 0 {
			return
		}
		if env.PhoneUI && p.e.Phone {
			for _, a := range more {
				ui.Box(c.Key("more:"+a.label)).FillWidth().BorderWidth(1, 0, 0, 0).BorderColor(env.CardHair(c)).Children(func() {
					if actionRow(c, a.label, false, a.disabled).Clicked() {
						a.do()
					}
				})
			}
			return
		}
		ui.Row(c).Gap(8).Wrap().Justify(ui.End).Padding(0, 16, 12, 16).Children(func() {
			for _, a := range more {
				cardButton(c, a.label, a.disabled, a.do)
			}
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
		cur, opts, pick := syncModes(e, st)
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
		iCloudRow(c, e, st)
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
	p.syncChoiceDialog(c)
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
	cur, opts, pick := syncModes(e, st)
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
		iCloudRow(c, e, st)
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
// Leaving it changes nothing.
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
		p.syncChoiceRows(c, ch, func(path string) { p.phoneSyncDiff("lanflow.yaml", path) }) // and back here
		wideButton(c, env.Btn{Kind: env.Primary, Label: i18n.T("继续|授权"), Disabled: ch.keep == "", OnClick: func() {
			p.sub = nil
			p.applySyncChoice(ch)
		}})
	})
	p.sub.back = func() { ch.open = false }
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

// pausedActs is the button of the banner while the sync waits for the key: the
// list of what is to be entered again is on 订阅.
func (p *Page) pausedActs(st model.ConfigSyncStatus) []bannerAct {
	u := p.e.API.Unreadable()
	switch {
	case st.NewKeyBackups > 0:
		return []bannerAct{{label: i18n.T("新建密钥…"), do: func() {
			p.e.AskAgain(&app.NewKeyError{Backups: st.NewKeyBackups}, func() error { return nil }, "")
		}}}
	case u.ToEnter():
		return []bannerAct{{label: i18n.T("重新填写…"), do: func() { p.e.Navigate(env.Subs, env.EnterAgain) }}}
	case u.Reason != "":
		return []bannerAct{{label: p.e.UnlockLabel(), do: p.e.UnlockKeychain}}
	}
	return nil
}

// syncBanners shows what needs the user: a refused change, conflict
// copies, missing links.
func (p *Page) syncBanners(c *ui.Context, st model.ConfigSyncStatus, busy bool) {
	e := p.e
	// secrets picks the wording of where secrets live: the Credential Manager on
	// Windows. Elsewhere it has no name that the user would find them under: a
	// phone's store, or a file sealed with a key in the keychain.
	secrets := func(windows, other string) string {
		if e.Windows {
			return windows
		}
		return other
	}
	if st.Paused { // for the key, with its reason
		p.syncBanner(c, "paused", "warn", st.Error, p.pausedActs(st))
	} else if st.Denied {
		p.syncBanner(c, "denied", "warn", st.Error, []bannerAct{{label: i18n.T("重新选择…"), do: p.pickAgain}})
	} else if st.Error != "" {
		msg := i18n.Tf("同步文件的修改没有加载，配置保持不变：%s", st.Error)
		if st.WriteFailed {
			msg = st.Error
		} else if st.ErrorLine > 0 && !strings.Contains(st.Error, i18n.Tf("第 %d 行", st.ErrorLine)) {
			msg = i18n.Tf("同步文件第 %d 行的修改没有加载，配置保持不变：%s", st.ErrorLine, st.Error)
		}
		var show []bannerAct
		if !e.Mobile { // no file manager to show it in
			show = []bannerAct{{label: revealLabel(e), do: func() { env.RevealInFolder(st.Path) }}}
		}
		p.syncBanner(c, "error", "error", msg, show)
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
			p.syncJob(i18n.T("同步文件没有加载"), func() error {
				_, err := e.API.ConfirmSyncFile(hash)
				return err
			}, p.sayAway(pd.Summary))
		}
		overwrite := func() {
			e.Confirm(i18n.T("用本机配置覆盖同步文件？"), i18n.T("同步文件中待确认的改动不会被加载；原文件备份到数据目录的 sync-backups 文件夹。"), i18n.T("覆盖文件"), true, func() {
				p.syncNow(model.SyncDirPush)
			})
		}
		see := bannerAct{i18n.T("查看差异"), busy, diff}
		take := bannerAct{i18n.T("加载"), busy, load}
		cover := bannerAct{i18n.T("用本机配置覆盖文件"), busy, overwrite}
		if locked { // entered, the passphrase tells whether the file can be trusted
			unlock := bannerAct{i18n.T("输入同步口令…"), busy, func() { p.openPassDialog(passUnlock) }}
			p.syncBanner(c, "pending", "warn", msg, []bannerAct{see, unlock}, take, cover)
		} else {
			p.syncBanner(c, "pending", "warn", msg, []bannerAct{see, take}, cover)
		}
	}
	for _, name := range st.Conflicts {
		name := name
		keep := func() {
			e.Confirm(i18n.T("保留当前的 lanflow.yaml？"), i18n.Tf("冲突副本「%s」会移到数据目录的 sync-backups 文件夹，不会被删除。", name), i18n.T("保留当前文件"), false, func() {
				p.syncJob(i18n.T("冲突没有解决"), func() error { return e.API.ResolveConfigConflict(name, false) }, p.sayAway(i18n.T("已保留当前文件")))
			})
		}
		use := func() {
			e.Confirm(i18n.Tf("改用冲突副本「%s」？", name), i18n.T("副本中的配置校验通过后会加载到本机并成为 lanflow.yaml；当前文件会移到数据目录的 sync-backups 文件夹。"), i18n.T("使用副本"), false, func() {
				p.syncJob(i18n.T("冲突没有解决"), func() error { return e.API.ResolveConfigConflict(name, true) }, p.sayAway(i18n.T("已改用冲突副本")))
			})
		}
		var see []bannerAct
		if !(env.PhoneUI && e.Phone) {
			path := filepath.Join(filepath.Dir(st.Path), name)
			see = []bannerAct{{i18n.T("预览差异"), busy, func() { p.openSyncDiff(name, path) }}}
		}
		p.syncBanner(c, "conflict:"+name, "warn", i18n.Tf("冲突副本「%s」：两台设备同时修改了配置。未保留的会移到备份文件夹。", name),
			[]bannerAct{{i18n.T("保留当前文件"), busy, keep}, {i18n.T("保留此副本"), busy, use}}, see...)
	}
	if n := len(st.MissingSecrets); n > 0 {
		names := strings.Join(st.MissingSecrets, i18n.T("、"))
		msg := secrets(i18n.Tf("%d 个订阅的链接不在本机凭据管理器中（%s），请在「订阅」页编辑并重新输入链接。", n, names),
			i18n.Tf("%d 个订阅的链接不在本机的安全存储中（%s），请在「订阅」页编辑并重新输入链接。", n, names))
		p.syncBanner(c, "subs", "info", msg, []bannerAct{{label: i18n.T("前往订阅"), do: func() { e.Navigate(env.Subs, "") }}})
	}
	if n := len(st.MissingNodeSecrets); n > 0 && !st.Locked {
		names := strings.Join(st.MissingNodeSecrets, i18n.T("、"))
		msg := secrets(i18n.Tf("%d 个手动节点的凭据不在本机凭据管理器中（%s），请在「代理」页编辑并重新填写凭据。", n, names),
			i18n.Tf("%d 个手动节点的凭据不在本机的安全存储中（%s），请在「代理」页编辑并重新填写凭据。", n, names))
		p.syncBanner(c, "nodes", "info", msg, []bannerAct{{label: i18n.T("前往代理"), do: func() { e.Navigate(env.Proxies, "") }}})
	}
	// Locked: the 同步口令 row under 用口令加密链接 asks for it (syncLockedRow).
	if st.WebDAVPasswordMissing && !st.Locked {
		msg := secrets(i18n.T("同步文件中设置了 WebDAV 密码，但本机凭据管理器里没有；需要备份到 WebDAV 时请重新输入密码。"),
			i18n.T("同步文件中设置了 WebDAV 密码，但本机的安全存储里没有；需要备份到 WebDAV 时请重新输入密码。"))
		p.syncBanner(c, "webdav", "info", msg, nil)
	}
}

// setSync calls SetConfigSync off the UI thread; a folder with a
// different lanflow.yaml opens the 合并 dialog.
func (p *Page) setSync(mode, dir, choice string) {
	p.syncJobAs(func() string { return syncFailed(p.e.API.ConfigSyncStatus(), mode, dir) }, func() error { return p.turnSync(mode, dir, choice) }, p.sayAway(syncOK(mode, choice)))
}

// turnSync is setSync's job, off the UI thread.
func (p *Page) turnSync(mode, dir, choice string) error {
	err := p.e.API.SetConfigSync(mode, dir, choice)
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
}

// syncFailed is the title when sync, which stands as st, was not set to mode and
// dir: it goes on where it was.
func syncFailed(st model.ConfigSyncStatus, mode, dir string) string {
	switch {
	case mode == model.SyncOff:
		return i18n.T("配置同步没有关闭")
	case st.Mode == "" || st.Mode == model.SyncOff:
		return i18n.T("配置同步没有开启")
	case st.Mode != mode || mode == model.SyncFolder && st.Dir != dir:
		return i18n.T("同步位置没有更改")
	}
	return i18n.T("配置没有同步")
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

// syncJob runs job with the section marked busy; failed and done are Env.Try's.
func (p *Page) syncJob(failed string, job func() error, done func()) {
	p.syncJobAs(func() string { return failed }, job, done)
}

// syncJobAs is syncJob with a title that depends on what the job got to before
// it failed.
func (p *Page) syncJobAs(failed func() string, job func() error, done func()) {
	ended := func(err error) {
		title := ""
		if err != nil {
			title = failed()
		}
		p.e.Ended(title, done)(err)
	}
	p.e.WithKey(env.KeyWork{Do: job, Done: ended, Busy: func(on bool) {
		p.mu.Lock()
		p.sync.busy = on
		p.mu.Unlock()
	}, Refused: func(err error, again func()) {
		p.e.NoteRefused("config-sync", err, again) // of an upload and a download only the last
	}})
}

// setSyncAuto toggles background automatic sync off the UI thread.
func (p *Page) setSyncAuto(auto bool) {
	p.syncJob(i18n.T("开关没有切换"), func() error { return p.e.API.SetConfigSyncAuto(auto) }, nil)
}

// syncNow runs one manual sync (push, pull, or auto-direction) off the UI thread.
func (p *Page) syncNow(direction string) {
	e, away := p.e, p.away()
	var res model.ConfigSyncResult
	p.syncJob(i18n.T("配置没有同步"), func() (err error) {
		res, err = e.API.SyncConfigNow(direction)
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
		if direction != model.SyncDirPush {
			p.promptUnlockIfLocked()
		}
		return nil
	}, func() { // the row says when a file was last written or loaded, not that none had to be
		if res.Summary != "" && (res.Action == "unchanged" || away()) {
			e.Toast(res.Summary, false)
		}
	})
}

// importSyncFile imports a lanflow.yaml directly ("" = iCloud Drive). If the
// file's secrets are sealed and locked on this device, it opens the passphrase
// prompt so the user can decrypt and import in one flow.
func (p *Page) importSyncFile(path string) {
	e := p.e
	msg := ""
	p.syncJob(i18n.T("文件没有导入"), func() error {
		res, err := e.API.ImportConfigFile(path, "")
		if errors.Is(err, app.ErrSyncPassphraseRequired) {
			e.OnUI(func() { p.openImportPassDialog(path) }) // which reads the file again
			return nil
		}
		if env.AsksFirst(err) {
			return err // and read again
		}
		e.DropTemp(path)
		if err != nil {
			return err
		}
		if msg = res.Summary; msg == "" {
			msg = i18n.T("配置已导入")
		}
		return nil
	}, func() {
		if msg != "" {
			e.Toast(msg, false)
		}
	})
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
	p.e.OnUI(func() { p.importSyncFile(filepath.Clean(paths[0])) })
}

// pickAgain is 重新选择… of a sync folder that may not be read.
func (p *Page) pickAgain() {
	if p.pickFolder != nil {
		p.pickFolder() // a test's
		return
	}
	go p.pickSyncFolder()
}

// pickSyncFolder asks for a folder (the system dialog blocks: own
// goroutine) and turns folder sync on there.
func (p *Page) pickSyncFolder() {
	paths, err := p.e.Open(mygo.OpenDialogOptions{
		Title:             i18n.T("选择同步文件夹"),
		Message:           i18n.T("选择 OneDrive、坚果云等同步盘里的文件夹，lanflow.yaml 会保存在其中。"),
		Directory:         true,
		CreateDirectories: true,
	})
	if err != nil || len(paths) == 0 {
		return
	}
	p.e.OnUI(func() { p.setSync(model.SyncFolder, filepath.Clean(paths[0]), "") })
}

// syncChoiceRows are what the 合并 choice shows: 预览差异, where the file is
// known, and the two sides, neither chosen for the user.
func (p *Page) syncChoiceRows(c *ui.Context, ch *syncChoice, preview func(path string)) {
	if env.PhoneUI && p.e.Phone {
		phoneFoot(c, i18n.T("lanflow.yaml 与本机配置不同，选择保留哪一份。"))
	} else {
		dialogNote(c, i18n.T("lanflow.yaml 与本机配置不同，选择保留哪一份。"))
	}
	dir := ch.dir
	if ch.mode == model.SyncICloud {
		dir = p.e.API.ConfigSyncStatus().ICloudDir
	}
	if dir != "" {
		env.RowGroup(c.Key("preview"), func() {
			env.RowAction(c, env.Btn{Label: i18n.T("预览差异"), OnClick: func() { preview(filepath.Join(dir, "lanflow.yaml")) }})
		})
	}
	radioRows(c.Key("keep"), i18n.T("同步文件夹中已有配置"), &ch.keep, []radioOption{
		{model.SyncUseFile, i18n.T("使用文件中的配置"), i18n.T("替换本机的设置、覆写、自定义规则和订阅。内核路径和 TUN 开关不变。")},
		{model.SyncUseLocal, i18n.T("用本机配置覆盖文件"), i18n.T("原文件备份到数据目录的 sync-backups 文件夹。")},
	})
}

// applySyncChoice goes on with the side chosen; without one nothing happens.
func (p *Page) applySyncChoice(ch *syncChoice) {
	if ch.keep == "" {
		return
	}
	ch.open = false
	switch {
	case !ch.manual:
		p.setSync(ch.mode, ch.dir, ch.keep)
	case ch.keep == model.SyncUseFile:
		p.syncNow(model.SyncDirPull)
	default:
		p.syncNow(model.SyncDirPush)
	}
}

// syncChoiceDialog asks which configuration wins when sync is turned on
// beside a different lanflow.yaml, or when both sides changed in manual sync.
// 预览差异 is its next layer.
func (p *Page) syncChoiceDialog(c *ui.Context) {
	p.mu.Lock()
	ch := p.sync.choice
	if ch != nil && !ch.open {
		p.sync.choice, ch = nil, nil
	}
	p.mu.Unlock()
	if ch == nil {
		return
	}
	o := env.DialogOptions{Title: i18n.T("同步文件夹中已有配置"),
		OK: &env.Btn{Label: i18n.T("继续|授权"), Disabled: ch.keep == "", OnClick: func() { p.applySyncChoice(ch) }}}
	body := func() {
		p.syncChoiceRows(c, ch, func(path string) { ch.diff = p.newSyncDiff("lanflow.yaml", path) })
	}
	if d := ch.diff; d != nil {
		o, body = p.syncDiffLayer(c, d)
		o.Layer, o.Back = 1, func() { ch.diff = nil }
	}
	env.Dialog(c.Key("sync-choice"), &ch.open, o, body, nil)
}

// openSyncDiff shows the diff between this machine's configuration and path in
// syncDiffDialog.
func (p *Page) openSyncDiff(title, path string) *syncDiff {
	d := p.newSyncDiff(title, path)
	p.mu.Lock()
	p.sync.diff = d
	p.mu.Unlock()
	return d
}

// newSyncDiff computes the dry-run diff between this machine's configuration
// and path off the UI thread.
func (p *Page) newSyncDiff(title, path string) *syncDiff {
	d := &syncDiff{open: true, title: title, loading: true}
	p.loadSyncDiff(d, path)
	return d
}

// loadSyncDiff has d show the diff, which may take the keychain. While our
// question about that is up, which nobody tells the end of, and after a no, d
// says so and can be tried again.
func (p *Page) loadSyncDiff(d *syncDiff, path string) {
	var asks error // what Do ended with, when the user is asked upon that
	refused := func(err error) { d.err, d.again = p.e.RefusedText(err), func() { p.loadSyncDiff(d, path) } }
	p.e.WithKey(env.KeyWork{Do: func() error {
		res, err := p.e.API.ApplyConfigFile(path, true)
		asks = nil
		if env.NeedsKeychain(err) {
			asks = err
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		d.res = res
		return err
	}, Busy: func(on bool) {
		p.mu.Lock()
		defer p.mu.Unlock()
		d.loading, d.err, d.again = on, "", nil
		if !on && asks != nil {
			refused(asks)
		}
	}, Refused: func(err error, _ func()) {
		p.mu.Lock()
		defer p.mu.Unlock()
		refused(err)
	}, Done: func(err error) {
		if err != nil {
			p.mu.Lock()
			d.err = err.Error()
			p.mu.Unlock()
		}
	}})
}

// phoneSyncDiff is openSyncDiff on a phone: the diff is a pushed page.
func (p *Page) phoneSyncDiff(title, path string) {
	d := p.openSyncDiff(title, path)
	d.paged = true
	p.pushPage(i18n.T("配置差异"), func(c *ui.Context) {
		p.mu.Lock()
		now := *d
		p.mu.Unlock()
		phoneFoot(c, title)
		syncDiffBody(c, now)
	})
	p.sub.back = func() { d.open = false }
}

func (p *Page) syncDiffDialog(c *ui.Context, _ *ui.Theme) {
	p.mu.Lock()
	d := p.sync.diff
	if d != nil && !d.open {
		p.sync.diff, d = nil, nil
	}
	p.mu.Unlock()
	if d == nil || p.e.Phone && d.paged { // phoneSyncDiff's page shows it
		return
	}
	o, body := p.syncDiffLayer(c, d)
	env.Dialog(c.Key("sync-diff"), &d.open, o, body, nil)
}

// syncDiffLayer is d as a dialog, or a layer of one.
func (p *Page) syncDiffLayer(c *ui.Context, d *syncDiff) (env.DialogOptions, func()) {
	p.mu.Lock()
	now := *d
	p.mu.Unlock()
	res := now.res
	o := env.DialogOptions{Title: i18n.T("配置差异"), Sub: d.title, Width: env.DialogWideWidth, Expanded: &p.dlgFull}
	if len(res.Diff) > 0 {
		o.Copy = func() string { return diffText(res.Diff) }
	}
	return o, func() { syncDiffBody(c, now) }
}

// diffText is lines as a unified diff has them.
func diffText(lines []model.DiffLine) string {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(diffPrefix(l.Op) + l.Text + "\n")
	}
	return b.String()
}

func diffPrefix(op byte) string {
	if op == '+' || op == '-' {
		return string(rune(op)) + " "
	}
	return "  "
}

// syncDiffBody is the diff preview's content, shared by the desktop
// dialog and the phone page.
func syncDiffBody(c *ui.Context, d syncDiff) {
	k, res := env.Tokens(c), d.res
	switch {
	case d.loading:
		dialogStatus(c, i18n.T("生成差异…"))
	case d.err != "":
		errorText(c, d.err)
		if d.again != nil {
			env.Button(c, env.Btn{Kind: env.Secondary, OnCard: env.FormOf(c) != env.FormPhone, Label: i18n.T("重试"), OnClick: d.again}).AlignSelf(ui.Start)
		}
	case len(res.Diff) == 0:
		env.Text(c, env.TextCaption, i18n.T("没有差异")).TextColor(k.Muted)
	default:
		if res.Summary != "" {
			env.Text(c, env.TextCaption, res.Summary).TextColor(k.Muted)
		}
		size, _ := env.TextStyle(c, env.TextCaption)
		code := env.CodeTheme(c)
		env.Frame(c, ui.Scroll(c.Key("sync-diff-scroll"))).MinHeight(0).Grow(1).Shrink(1).
			Background(code.Background).Padding(8, 12).Children(func() {
			ui.Column(c).Gap(1).Shrink(0).Selectable().Children(func() {
				const maxLines = 400
				for _, ln := range res.Diff[:min(len(res.Diff), maxLines)] {
					col := k.Muted
					switch ln.Op {
					case '+':
						col = code.Added
					case '-':
						col = code.Deleted
					}
					ui.Text(c, diffPrefix(ln.Op)+ln.Text).Font("monospace").FontSize(size).TextColor(col)
				}
				if len(res.Diff) > maxLines {
					env.Text(c, env.TextCaption, i18n.Tf("… 其余 %d 行已省略", len(res.Diff)-maxLines)).TextColor(k.Muted).Padding(4, 0, 0, 0)
				}
			})
		})
	}
}
