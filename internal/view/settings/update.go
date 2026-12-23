package settings

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// Updater is what the 关于 section needs from mygo.Updater (docs/design.md
// §9 应用自动更新, MyGo 签名更新); tests replace it with SetUpdater.
type Updater interface {
	// Enabled reports whether this build can update itself: it was built
	// with an update source (publicKey + github/url in mygo.json) and can
	// write where it is installed.
	Enabled() bool
	// Check returns the newer version, or nil when the app is up to date.
	Check(ctx context.Context) (Update, error)
}

// Update is a newer version of the app, ready to download.
type Update interface {
	Version() string
	// Notes is this version's release notes in Markdown, "" when there
	// are none.
	Notes() string
	// Install downloads the update, checks its signature and replaces the
	// app; progress gets the bytes downloaded so far and the total.
	Install(ctx context.Context, progress func(downloaded, total int64)) error
}

// mygoUpdater is the Updater over mygo.Updater.
type mygoUpdater struct{}

func (mygoUpdater) Enabled() bool { return mygo.Updater.Enabled() }

func (mygoUpdater) Check(ctx context.Context) (Update, error) {
	u, err := mygo.Updater.Check(ctx)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return nil, nil
	}
	return mygoUpdate{u}, nil
}

type mygoUpdate struct{ u *mygo.Update }

func (m mygoUpdate) Version() string { return m.u.Version }

// Notes is the notes field of the signed update manifest (the version's
// section of CHANGELOG.md), fetched with the check itself.
func (m mygoUpdate) Notes() string { return m.u.Notes }
func (m mygoUpdate) Install(ctx context.Context, progress func(downloaded, total int64)) error {
	return m.u.Install(ctx, progress)
}

// updateState is the 关于 section's update flow, written by jobs under p.mu.
type updateState struct {
	checking   bool
	found      Update // newer version known, nil = none
	installing bool
	done       int64
	total      int64
	installed  bool   // downloaded and in place; takes effect at the next launch
	err        string // last failure, shown under the row
}

// UpdateInfo is a copy of the update state for views outside the page: the
// sidebar's NEW badge and the update notes dialog read it, so they agree
// with the 关于 rows (specs/update-notes-dialog §2).
type UpdateInfo struct {
	Version     string // "" = no newer version found
	Notes       string
	Installing  bool
	Done, Total int64 // download progress, Total 0 = unknown
	Installed   bool  // downloaded and in place, waiting for the relaunch (Android: for the system installer)
	Err         string
}

// UpdateInfo returns a copy of the update state.
func (p *Page) UpdateInfo() UpdateInfo {
	p.mu.Lock()
	defer p.mu.Unlock()
	u := p.update
	info := UpdateInfo{
		Installing: u.installing,
		Done:       u.done,
		Total:      u.total,
		Installed:  u.installed,
		Err:        u.err,
	}
	if u.found != nil {
		info.Version, info.Notes = u.found.Version(), u.found.Notes()
	}
	return info
}

// SetShowUpdateNotes sets what 查看更新内容 in 关于 does: the shell opens
// its update notes dialog. Without it the button is not shown.
func (p *Page) SetShowUpdateNotes(fn func()) { p.showNotes = fn }

// SetOnUpToDate sets what runs when a check, automatic or manual, succeeds
// and finds no newer version: the shell forgets the version its stamp file
// recorded as found (specs/update-notes-dialog §6). It runs on the check's
// background goroutine, without the page's lock; a failed check does not
// call it.
func (p *Page) SetOnUpToDate(fn func()) {
	p.mu.Lock()
	p.onUpToDate = fn
	p.mu.Unlock()
}

// ReleasePageURL is the GitHub release page of a version, with or without
// its leading v.
func ReleasePageURL(version string) string {
	return repoURL + "/releases/tag/v" + strings.TrimPrefix(strings.TrimSpace(version), "v")
}

// RelaunchForUpdate starts the installed version, as 重新启动 does. It does
// nothing where there is no relaunch (Android, whose system installer
// restarts the app).
func (p *Page) RelaunchForUpdate() {
	if p.relaunch != nil {
		p.relaunch()
	}
}

// SetRelaunch replaces how 重新启动 starts the installed version: the
// window process of the split ends the service and what it runs first
// (split.RestartForUpdate).
func (p *Page) SetRelaunch(relaunch func()) { p.relaunch = relaunch }

// SetUpdater replaces the app updater and the relaunch call (tests).
func (p *Page) SetUpdater(u Updater, relaunch func()) {
	p.upd, p.relaunch = u, relaunch
}

// DefaultUpdatesEnabled reports whether the default updater for this platform
// is enabled without constructing a full settings.Page.
func DefaultUpdatesEnabled() bool {
	if runtime.GOOS == "android" {
		return true
	}
	return mygo.Updater.Enabled()
}

// UpdatesEnabled reports whether the build can update itself.
func (p *Page) UpdatesEnabled() bool { return p.upd.Enabled() }

// AppVersion is the version shown in 关于: the packaged app's, else the
// one compiled in.
func AppVersion() string {
	if v := mygo.App.Version(); v != "" {
		return v
	}
	return appVersion
}

// CheckAppUpdate looks for a newer version off the UI thread. A manual
// check (quiet false) toasts the outcome; a background one only calls
// found with the version when there is one. Errors of a quiet check are
// kept out of the way: the user did not ask. Either kind of check that
// succeeds without a newer version calls the SetOnUpToDate callback.
func (p *Page) CheckAppUpdate(quiet bool, found func(version string)) {
	e := p.e
	p.mu.Lock()
	if p.update.checking || p.update.installing {
		p.mu.Unlock()
		return
	}
	p.update.checking, p.update.err = true, ""
	p.mu.Unlock()
	e.Run(func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		up, err := p.upd.Check(ctx)
		// upToDate runs after the lock is released (defers run last in,
		// first out): the shell's callback does file work.
		var upToDate func()
		defer func() {
			if upToDate != nil {
				upToDate()
			}
		}()
		p.mu.Lock()
		defer p.mu.Unlock()
		p.update.checking = false
		if err != nil {
			if quiet {
				return nil
			}
			if err == mygo.ErrUpdatesDisabled {
				p.update.err = i18n.T("此版本未配置更新源")
				return nil
			}
			return fmt.Errorf(i18n.T("检查更新失败：%v。当前版本不受影响，可稍后再试。"), err)
		}
		if up == nil {
			p.update.found = nil
			upToDate = p.onUpToDate
			if !quiet {
				p.toast = i18n.T("已是最新版本")
			}
			return nil
		}
		p.update.found = up
		if quiet {
			if found != nil {
				found(up.Version())
			}
		} else if e.Mobile {
			p.toast = i18n.Tf("有新版本 %s，点击「下载并安装」更新", up.Version())
		} else {
			p.toast = i18n.Tf("有新版本 %s，点击「下载并重启」安装", up.Version())
		}
		return nil
	}, "")
}

// InstallAppUpdate downloads the found version and restarts the app; on
// Android it hands the APK to the system installer (again, once it is
// downloaded).
func (p *Page) InstallAppUpdate() {
	e := p.e
	p.mu.Lock()
	up := p.update.found
	if up == nil || p.update.installing {
		p.mu.Unlock()
		return
	}
	p.update.installing, p.update.installed, p.update.done, p.update.total, p.update.err = true, false, 0, 0, ""
	p.mu.Unlock()
	e.Run(func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		err := up.Install(ctx, func(done, total int64) {
			p.mu.Lock()
			p.update.done, p.update.total = done, total
			p.mu.Unlock()
			// The download reports every read (hundreds a second):
			// frames for it are rate limited like the service's data.
			e.Progress()
		})
		p.mu.Lock()
		p.update.installing = false
		if err != nil {
			p.update.err = i18n.Tf("更新失败：%s。当前版本不受影响。", err.Error())
			p.mu.Unlock()
			return nil
		}
		p.update.installed = true
		p.mu.Unlock()
		if p.relaunch != nil {
			p.relaunch()
		}
		return nil
	}, "")
}

// updateRows draws the 应用更新 rows of 关于.
func (p *Page) updateRows(c *ui.Context, t *ui.Theme, s model.Settings) {
	e := p.e
	p.mu.Lock()
	u := p.update
	p.mu.Unlock()
	if !p.upd.Enabled() {
		e.Kit.Row(c, i18n.T("应用更新"), i18n.T("此版本未配置更新源"), func() {
			ui.Button(c, i18n.T("检查更新")).Disabled(true).Tooltip(i18n.T("这个构建没有更新源，无法自动更新"))
		})
		return
	}
	desc := i18n.T("每天启动时自动检查一次")
	if s.DisableUpdateCheck {
		desc = i18n.T("不会自动检查，可随时手动检查")
	}
	switch {
	case u.installed:
		desc = i18n.T("新版本已下载，重新打开澜流后生效")
	case u.installing:
		if u.total > 0 {
			desc = i18n.Tf("正在下载 %s，%d%%", u.found.Version(), u.done*100/u.total)
		} else {
			desc = i18n.Tf("正在下载 %s…", u.found.Version())
		}
	case u.found != nil:
		desc = i18n.Tf("有新版本 %s，当前为 %s", u.found.Version(), AppVersion())
	case u.checking:
		desc = i18n.T("正在检查更新…")
	}
	e.Kit.Row(c, i18n.T("应用更新"), desc, func() {
		ui.Column(c).Gap(4).AlignItems(ui.End).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if u.found != nil && p.showNotes != nil {
					ui.Button(c, i18n.T("查看更新内容")).OnClick(p.showNotes)
				}
				switch {
				case u.installed:
					ui.PrimaryButton(c, i18n.T("重新启动")).OnClick(p.RelaunchForUpdate)
				case u.installing:
					v := -1.0
					if u.total > 0 {
						v = float64(u.done) / float64(u.total)
					}
					ui.Progress(c, v).Width(160).Label(i18n.T("下载更新"))
				case u.found != nil:
					ui.PrimaryButton(c, i18n.T("下载并重启")).OnClick(p.InstallAppUpdate)
				default:
					if u.checking {
						ui.Spinner(c).Size(14, 14).Label(i18n.T("正在检查更新"))
					}
					ui.Button(c, i18n.T("检查更新")).Disabled(u.checking).OnClick(func() { p.CheckAppUpdate(false, nil) })
				}
			})
			if u.err != "" {
				ui.Text(c, u.err).FontSize(11).TextColor(t.Danger).MaxWidth(320).TextAlign(ui.End)
			}
		})
	})
	p.switchRow(c, i18n.T("自动检查更新"), i18n.T("每天启动时检查一次，有新版本时提示"), !s.DisableUpdateCheck, func(on bool) {
		s.DisableUpdateCheck = !on
		p.save(s, "", nil)
	})
}

// phoneUpdateRows draws the Android 应用更新 rows inside 关于: check, download
// with progress, and tap-to-install via Android's system package installer.
func (p *Page) phoneUpdateRows(c *ui.Context, t *ui.Theme, s model.Settings) {
	p.mu.Lock()
	u := p.update
	p.mu.Unlock()
	if !p.upd.Enabled() {
		return
	}
	desc := i18n.T("每天启动时自动检查一次")
	if s.DisableUpdateCheck {
		desc = i18n.T("不会自动检查，可随时手动检查")
	}
	switch {
	case u.installing:
		if u.total > 0 {
			desc = i18n.Tf("正在下载 %s，%d%%", u.found.Version(), u.done*100/u.total)
		} else {
			desc = i18n.Tf("正在下载 %s…", u.found.Version())
		}
		ui.Column(c.Key("phone-update-progress")).FillWidth().Padding(10, 12).Gap(8).Children(func() {
			ui.Text(c, i18n.T("应用更新")).FontSize(15)
			ui.Text(c, desc).FontSize(12).TextColor(t.TextMuted)
			v := -1.0
			if u.total > 0 {
				v = float64(u.done) / float64(u.total)
			}
			ui.Progress(c, v).FillWidth().Label(i18n.T("下载更新"))
		})
	case u.installed && u.found != nil:
		infoRow(c, i18n.T("应用更新"), i18n.Tf("新版本 %s 已下载，请在系统弹窗中点击「更新」", u.found.Version()), u.found.Version())
		if env.ActionRow(c, i18n.T("点击安装"), false, false).Clicked() {
			p.InstallAppUpdate()
		}
	case u.found != nil:
		infoRow(c, i18n.T("应用更新"), i18n.Tf("有新版本 %s，当前为 %s", u.found.Version(), AppVersion()), u.found.Version())
		if env.ActionRow(c, i18n.T("下载并安装"), false, false).Clicked() {
			p.InstallAppUpdate()
		}
	default:
		if u.checking {
			desc = i18n.T("正在检查更新…")
		}
		infoRow(c, i18n.T("应用更新"), desc, "")
		btnLabel := i18n.T("检查更新")
		if u.checking {
			btnLabel = i18n.T("正在检查更新…")
		}
		if env.ActionRow(c, btnLabel, false, u.checking).Clicked() {
			p.CheckAppUpdate(false, nil)
		}
	}
	if u.found != nil && p.showNotes != nil {
		if env.ActionRow(c, i18n.T("查看更新内容"), false, false).Clicked() {
			p.showNotes()
		}
	}
	if u.err != "" {
		ui.Box(c).FillWidth().Padding(8, 12).Children(func() {
			ui.Text(c, u.err).FontSize(12).TextColor(t.Danger)
		})
		if env.ActionRow(c, i18n.T("前往发布页下载…"), false, false).Clicked() {
			_ = mygo.Shell.OpenExternal(repoURL + "/releases/latest")
		}
	}
	p.switchRow(c, i18n.T("自动检查更新"), i18n.T("每天启动时检查一次，有新版本时提示"), !s.DisableUpdateCheck, func(on bool) {
		s.DisableUpdateCheck = !on
		p.save(s, "", nil)
	})
}
