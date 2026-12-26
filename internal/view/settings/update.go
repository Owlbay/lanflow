package settings

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/platform/tunnel"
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
	blocked    bool   // Android did not let Lanflow install what was downloaded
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
	p.update.checking, p.update.err, p.update.blocked = true, "", false
	p.mu.Unlock()
	e.Then(func() error {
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
			return err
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
	}, func(err error) {
		if err == nil {
			return
		}
		n := env.Failure(i18n.T("没能检查更新"), err)
		if n.Detail == "" {
			n.Detail = i18n.T("当前版本不受影响，可稍后再试。")
		}
		e.Note(n)
	})
}

// InstallAppUpdate downloads the found version and restarts the app; on
// Android it hands the APK to the system installer (again, once it is
// downloaded), saying first where to allow that when Android does not.
func (p *Page) InstallAppUpdate() {
	p.mu.Lock()
	up, installing := p.update.found, p.update.installing
	p.mu.Unlock()
	if up == nil || installing {
		return
	}
	p.e.WithPermission(p.installWork(up))
}

// installWork is the installation of up, for the permission it may lack. It is
// not done after all when another version was found meanwhile.
func (p *Page) installWork(up Update) env.PermissionWork {
	return env.PermissionWork{
		Name: "app-update",
		Do:   func() error { return p.install(up) },
		Conflict: func() bool {
			p.mu.Lock()
			defer p.mu.Unlock()
			return p.update.found != up
		},
	}
}

// install downloads and installs up, off the UI thread. The error is only that
// Android does not allow installing: every other one is the page's to show.
func (p *Page) install(up Update) error {
	e := p.e
	p.mu.Lock()
	p.update.installing, p.update.installed, p.update.done, p.update.total, p.update.err, p.update.blocked = true, false, 0, 0, "", false
	p.mu.Unlock()
	e.Progress()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	run := func() error {
		return up.Install(ctx, func(done, total int64) {
			p.mu.Lock()
			p.update.done, p.update.total = done, total
			p.mu.Unlock()
			// The download reports every read (hundreds a second):
			// frames for it are rate limited like the service's data.
			e.Progress()
		})
	}
	err := run()
	if errors.Is(err, tunnel.ErrInstallPermission) {
		// Has the service look, and list the permission from now on.
		if perr := e.API.RequestPermissions([]app.Permission{perm.InstallApps}); perr != nil {
			err = perr
		} else {
			err = run() // allowed meanwhile
		}
	}
	_, refused := app.AuthNeeded(err)
	p.mu.Lock()
	p.update.installing = false
	switch {
	case refused:
		p.update.blocked = true
	case err != nil:
		p.update.err = i18n.Tf("更新失败：%s。当前版本不受影响。", err.Error())
	default:
		p.update.installed = true
	}
	p.mu.Unlock()
	if refused {
		return err
	}
	if err == nil && p.relaunch != nil {
		p.relaunch()
	}
	return nil
}

// installBlocked is the line of a download Android would not let be installed,
// with the way there and on; false while there is nothing to say of that.
func (p *Page) installBlocked(u updateState) (env.PermissionNote, bool) {
	if !u.blocked || u.installing || u.found == nil {
		return env.PermissionNote{}, false
	}
	n := p.e.PermissionNote(env.PermissionUse{ID: perm.InstallApps, Impact: i18n.T("要先允许安装应用")})
	if !n.Missing {
		return n, false
	}
	up := u.found
	n.OnTap = func() { p.e.LeaveForPermission(p.installWork(up), perm.InstallApps) }
	return n, true
}

// updateRows draws the 应用更新 rows of 关于.
func (p *Page) updateRows(c *ui.Context, _ *ui.Theme, s model.Settings) {
	e := p.e
	p.mu.Lock()
	u := p.update
	p.mu.Unlock()
	if !p.upd.Enabled() {
		e.Kit.Row(c, i18n.T("应用更新"), i18n.T("此版本未配置更新源"), func() {
			cardButton(c, i18n.T("检查更新"), true, nil)
		})
		return
	}
	desc := ""
	switch {
	case u.installed:
		desc = i18n.T("新版本已下载，重新打开 Lanflow 后生效")
	case u.installing:
		desc = downloadingText(u)
	case u.found != nil:
		desc = i18n.Tf("有新版本 %s，当前为 %s", u.found.Version(), AppVersion())
	case u.checking:
		desc = i18n.T("正在检查更新…")
	}
	if n, ok := p.installBlocked(u); ok {
		e.PermissionRow(c, i18n.T("应用更新"), n, nil)
		p.autoCheckRow(c, s)
		return
	}
	e.Kit.Row(c, i18n.T("应用更新"), desc, func() {
		ui.Column(c).Gap(4).AlignItems(ui.End).Children(func() {
			ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Justify(ui.End).Children(func() {
				if u.found != nil && p.showNotes != nil {
					cardButton(c, i18n.T("查看更新内容"), false, p.showNotes)
				}
				switch {
				case u.installed:
					env.Button(c, env.Btn{Kind: env.Primary, Label: i18n.T("重新启动"), OnClick: p.RelaunchForUpdate})
				case u.installing:
					env.Progress(c, downloaded(u), i18n.T("下载更新")).Width(160)
				case u.found != nil:
					env.Button(c, env.Btn{Kind: env.Primary, Label: i18n.T("下载并重启"), OnClick: p.InstallAppUpdate})
				default:
					if u.checking {
						env.Spinner(c, 14, i18n.T("正在检查更新"))
					}
					cardButton(c, i18n.T("检查更新"), u.checking, func() { p.CheckAppUpdate(false, nil) })
				}
			})
			if u.err != "" {
				errorText(c, u.err).MaxWidth(320).TextAlign(ui.End)
			}
		})
	})
	p.autoCheckRow(c, s)
}

// downloadingText says which version is on its way, and how far.
func downloadingText(u updateState) string {
	if u.total > 0 {
		return i18n.Tf("正在下载 %s，%d%%", u.found.Version(), u.done*100/u.total)
	}
	return i18n.Tf("正在下载 %s…", u.found.Version())
}

// downloaded is the progress bar's value, -1 while the size is unknown.
func downloaded(u updateState) float64 {
	if u.total > 0 {
		return float64(u.done) / float64(u.total)
	}
	return -1
}

func (p *Page) autoCheckRow(c *ui.Context, s model.Settings) {
	p.switchRow(c, i18n.T("自动检查更新"), i18n.T("每天启动时检查一次"), !s.DisableUpdateCheck, func(on bool) {
		s.DisableUpdateCheck = !on
		p.save(s, "", nil)
	})
}

// phoneUpdateRows draws the Android 应用更新 rows inside 关于: check, download
// with progress, and tap-to-install via Android's system package installer.
func (p *Page) phoneUpdateRows(c *ui.Context, _ *ui.Theme, s model.Settings) {
	p.mu.Lock()
	u := p.update
	p.mu.Unlock()
	if !p.upd.Enabled() {
		return
	}
	blocked, isBlocked := p.installBlocked(u)
	switch {
	case isBlocked:
		p.e.PermissionRow(c, i18n.T("应用更新"), blocked, nil)
	case u.installing:
		ui.Column(c.Key("phone-update-progress")).FillWidth().Padding(10, 20).Gap(8).Children(func() {
			env.Text(c, env.TextBodyStrong, i18n.T("应用更新"))
			env.Text(c, env.TextCaption, downloadingText(u)).TextColor(env.Tokens(c).Muted)
			env.Progress(c, downloaded(u), i18n.T("下载更新")).FillWidth()
		})
	case u.installed && u.found != nil:
		infoRow(c, i18n.T("应用更新"), i18n.Tf("新版本 %s 已下载，请在系统弹窗中点击「更新」", u.found.Version()), u.found.Version())
		if actionRow(c, i18n.T("点击安装"), false, false).Clicked() {
			p.InstallAppUpdate()
		}
	case u.found != nil:
		infoRow(c, i18n.T("应用更新"), i18n.Tf("有新版本 %s，当前为 %s", u.found.Version(), AppVersion()), u.found.Version())
		if actionRow(c, i18n.T("下载并安装"), false, false).Clicked() {
			p.InstallAppUpdate()
		}
	default:
		infoRow(c, i18n.T("应用更新"), "", "")
		label := i18n.T("检查更新")
		if u.checking {
			label = i18n.T("正在检查更新…")
		}
		if actionRow(c, label, false, u.checking).Clicked() {
			p.CheckAppUpdate(false, nil)
		}
	}
	if u.found != nil && p.showNotes != nil {
		if actionRow(c, i18n.T("查看更新内容"), false, false).Clicked() {
			p.showNotes()
		}
	}
	if u.err != "" {
		ui.Box(c).FillWidth().Padding(8, 20).Children(func() { errorText(c, u.err) })
		if actionRow(c, i18n.T("前往发布页下载…"), false, false).Clicked() {
			_ = mygo.Shell.OpenExternal(repoURL + "/releases/latest")
		}
	}
	p.autoCheckRow(c, s)
}
