// The new version's NEW badge and its update notes dialog
// (specs/update-notes-dialog §4, §5). Both read the settings page's update
// state (settings.Page.UpdateInfo): the badge, the dialog and the 关于 rows
// always agree.

package view

import (
	"log"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
	"lanflow/internal/view/settings"
)

// updateState returns the settings page, once created, and its update
// state; a shell whose settings page was never created has found nothing.
func (s *Shell) updateState() (*settings.Page, settings.UpdateInfo) {
	page, _ := s.pageIfCreated(env.Settings).(*settings.Page)
	if page == nil {
		return nil, settings.UpdateInfo{}
	}
	return page, page.UpdateInfo()
}

// newVersion is the newer version found, "" when there is none: the NEW
// badge shows while it is set, until the new version is installed and the
// app restarted (a new process has no update state).
func (s *Shell) newVersion() string {
	_, info := s.updateState()
	return info.Version
}

// showUpdateNotes opens the update notes dialog; safe from any goroutine
// (the launch toast's action, 关于's 查看更新内容, the NEW badge).
func (s *Shell) showUpdateNotes() {
	s.post(func() { s.updOpen = true })
}

// openExternal opens url in the system's browser (tests replace it).
func (s *Shell) openExternal(url string) {
	if s.openURL != nil {
		s.openURL(url)
		return
	}
	if err := mygo.Shell.OpenExternal(url); err != nil {
		log.Printf("lanflow: open %s: %v", url, err)
	}
}

// updateBadge is the NEW capsule: accent colored, it opens the update
// notes dialog. Inside the sidebar's drag strip it still takes the click:
// MyGo gives a press to the innermost interactive element, and only a
// press on the strip itself moves the window.
func (s *Shell) updateBadge(c *ui.Context, version string) {
	t := c.Theme()
	tip := i18n.Tf("澜流有新版本 %s，点击查看更新内容", version)
	btn := ui.ButtonBase(c.Key("sb:new")).Row().Height(18).Padding(0, 8).Radius(999).AlignItems(ui.Center).Shrink(0).
		Label(tip).Tooltip(tip).Cursor(ui.CursorPointer).
		Background(t.Accent).TextColor(t.AccentText)
	if btn.Hovered() {
		btn.Background(t.AccentHover)
	}
	btn.Children(func() {
		ui.Text(c, "NEW").FontSize(10).FontWeight(600).SingleLine()
	})
	if btn.Clicked() {
		s.showUpdateNotes()
	}
}

// updateNotesOptions are the Markdown view's options of the notes: links
// open in the system's browser, images are not loaded (their descriptions
// show), so opening the dialog asks no third party for anything.
func (s *Shell) updateNotesOptions() *markdown.Options {
	if s.updMD == nil {
		s.updMD = &markdown.Options{
			OnLink: func(url string) {
				if webLink(url) {
					s.openExternal(url)
				}
			},
		}
	}
	return s.updMD
}

// webLink reports whether a link of the notes goes to a web or mail
// address, the only ones they open.
func webLink(url string) bool {
	u := strings.ToLower(strings.TrimSpace(url))
	return strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "mailto:")
}

// updateDialog draws the update notes dialog: the version, its notes, and
// 前往发布页, 稍后 and a main button that follows the download.
func (s *Shell) updateDialog(c *ui.Context) {
	if !s.updOpen {
		return
	}
	page, info := s.updateState()
	if page == nil || info.Version == "" {
		s.updOpen = false
		return
	}
	t := c.Theme()
	env.Dialog(c, &s.updOpen, env.DialogOptions{Title: i18n.Tf("新版本 %s", info.Version), Width: 520}, func() {
		ui.Text(c, i18n.Tf("当前为 %s", currentAppVersion())).FontSize(12).TextColor(t.TextMuted).Shrink(0)
		if strings.TrimSpace(info.Notes) == "" {
			ui.Text(c, i18n.T("这个版本没有附更新说明，可在发布页查看。")).FontSize(13).TextColor(t.TextMuted).Shrink(0)
		} else {
			// Taller notes scroll; the buttons stay in view.
			ui.Scroll(c.Key("upd:notes")).Grow(1).MinHeight(0).Shrink(1).Children(func() {
				markdown.View(c, info.Notes, s.updateNotesOptions())
			})
		}
		if info.Err != "" {
			ui.Text(c, info.Err).FontSize(12).TextColor(t.Danger).Shrink(0)
		}
	}, func() {
		s.dialogFooter(c, func() {
			release := settings.ReleasePageURL(info.Version)
			if env.DialogButton(ui.Button(c, i18n.T("前往发布页")), s.opts.Phone).Tooltip(release).Clicked() {
				s.openExternal(release)
			}
			ui.Spacer(c)
			if env.DialogButton(ui.Button(c, i18n.T("稍后")), s.opts.Phone).Clicked() {
				s.updOpen = false
			}
			switch {
			case info.Installing:
				v, label := -1.0, i18n.T("正在下载…")
				if info.Total > 0 {
					v = float64(info.Done) / float64(info.Total)
					label = i18n.Tf("正在下载 %d%%", info.Done*100/info.Total)
				}
				ui.Progress(c, v).Width(120).Label(i18n.T("下载更新"))
				ui.Text(c, label).FontSize(12).FontFeatures("tnum").SingleLine()
			case info.Installed && s.env.Phone:
				// Android: hand the downloaded APK to the system installer
				// again, as 关于's 点击安装 does.
				if env.DialogButton(ui.PrimaryButton(c, i18n.T("点击安装")), s.opts.Phone).Clicked() {
					page.InstallAppUpdate()
				}
			case info.Installed:
				if env.DialogButton(ui.PrimaryButton(c, i18n.T("重新启动")), s.opts.Phone).Clicked() {
					page.RelaunchForUpdate()
				}
			default:
				label := i18n.T("下载并重启")
				if s.env.Phone {
					label = i18n.T("下载并安装")
				}
				if env.DialogButton(ui.PrimaryButton(c, label), s.opts.Phone).Clicked() {
					page.InstallAppUpdate()
				}
			}
		})
	})
}
