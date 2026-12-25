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
	tk := env.Tokens(c)
	tip := i18n.Tf("Lanflow 有新版本 %s，点击查看更新内容", version)
	btn := ui.ButtonBase(c.Key("sb:new")).Row().Height(18).Padding(0, 8).Radius(env.RadiusFull).AlignItems(ui.Center).Shrink(0).
		Label(tip).Tooltip(tip).Cursor(ui.CursorPointer).
		Background(tk.Accent).TextColor(tk.OnAccent)
	if btn.Hovered() {
		btn.Background(tk.FillHover.Over(tk.Accent))
	}
	btn.Children(func() {
		env.Text(c, env.TextCode, "NEW").SingleLine()
	})
	if btn.Clicked() {
		s.showUpdateNotes()
	}
}

// openNotesLink opens a link of the notes in the system's browser.
func (s *Shell) openNotesLink(url string) {
	if webLink(url) {
		s.openExternal(url)
	}
}

// webLink reports whether a link of the notes goes to a web or mail
// address, the only ones they open.
func webLink(url string) bool {
	u := strings.ToLower(strings.TrimSpace(url))
	return strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "mailto:")
}

// updateDialog draws the update notes dialog: the version and the running one,
// the notes with the way to the release page under them, and 稍后 and a main
// button that follows the download.
func (s *Shell) updateDialog(c *ui.Context) {
	if !s.updOpen {
		return
	}
	page, info := s.updateState()
	if page == nil || info.Version == "" {
		s.updOpen = false
		return
	}
	tk := env.Tokens(c)
	ok := env.Btn{Label: i18n.T("下载并重启"), OnClick: page.InstallAppUpdate}
	if s.env.Mobile {
		ok.Label = i18n.T("下载并安装")
	}
	var footer func()
	switch {
	case info.Installing:
		// The download goes on without the dialog, which can be closed: how
		// far it is shows beside the buttons, and nothing turns in them.
		v, label := -1.0, i18n.T("正在下载…")
		if info.Total > 0 {
			v = float64(info.Done) / float64(info.Total)
			label = i18n.Tf("正在下载 %d%%", info.Done*100/info.Total)
		}
		ok = env.Btn{Label: label, Disabled: true}
		footer = func() { env.Progress(c, v, i18n.T("下载更新")).Width(120).Grow(1).MaxWidth(240) }
	case info.Installed && s.env.Mobile:
		// Android: hand the downloaded APK to the system installer again, as
		// 关于's 点击安装 does.
		ok = env.Btn{Label: i18n.T("点击安装"), OnClick: page.InstallAppUpdate}
	case info.Installed:
		ok = env.Btn{Label: i18n.T("重新启动"), OnClick: page.RelaunchForUpdate}
	}
	env.Dialog(c, &s.updOpen, env.DialogOptions{
		Title: i18n.Tf("新版本 %s", info.Version),
		Sub:   i18n.Tf("当前为 %s", currentAppVersion()),
		OK:    &ok, Cancel: i18n.T("稍后"), Err: info.Err,
		FocusCancel: true, // not the notes' last row, which opens a browser
	}, func() {
		env.RowGroup(c, func() {
			env.RowOf(c, "notes").Children(func() {
				ui.Column(c).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
					if strings.TrimSpace(info.Notes) == "" {
						env.Text(c, env.TextBody, i18n.T("没有更新说明")).TextColor(tk.Muted)
					} else {
						env.Markdown(c, info.Notes, s.openNotesLink)
					}
				})
			})
			release := settings.ReleasePageURL(info.Version)
			row := env.RowAction(c, env.Btn{Label: i18n.T("在浏览器中查看全部更新"), OnClick: func() { s.openExternal(release) }})
			if env.FormOf(c) == env.FormDesktop {
				row.Tooltip(release)
			}
		})
	}, footer)
}
