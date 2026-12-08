// The launch-time check for a new version of the app.

package view

import (
	"log"
	"os"
	"strings"
	"time"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
	"lanflow/internal/view/settings"
)

// CheckUpdatesAtLaunch checks for a new version of the app once a day,
// when the build can update itself and the setting allows (docs/design.md
// §9 应用自动更新). A found version is announced with a toast that opens
// the settings; the check itself runs off the UI thread.
func (s *Shell) CheckUpdatesAtLaunch() {
	if s.api.Settings().DisableUpdateCheck {
		return
	}
	page, _ := s.pageIfCreated(env.Settings).(*settings.Page)
	if page == nil {
		// Avoid eagerly constructing the heavy settings.Page at launch when
		// updates are disabled or the daily check is not yet due.
		if !settings.DefaultUpdatesEnabled() || !s.updateCheckDue(time.Now()) {
			return
		}
		page, _ = s.getPage(env.Settings).(*settings.Page)
		if page == nil {
			return
		}
	} else if !page.UpdatesEnabled() || !s.updateCheckDue(time.Now()) {
		return
	}
	page.CheckAppUpdate(true, func(version string) {
		detail := i18n.T("在「设置 › 常规 › 关于」中下载并重启。")
		if s.env.Phone {
			detail = i18n.T("在「设置 › 常规 › 关于」中下载并安装。")
		}
		s.toast(env.Note{Level: env.News, Title: i18n.Tf("澜流有新版本 %s", version), Detail: detail, Action: i18n.T("前往设置"),
			OnAction: func() { s.post(func() { s.navigate(env.Settings, "general") }) }})
	})
}

// SetRelaunch replaces how the settings page restarts the app into an
// installed update (default mygo.App.Relaunch). The window process of the
// split ends the service, its core and decryption process first.
func (s *Shell) SetRelaunch(fn func()) {
	s.relaunchFn = fn
	if page, ok := s.pageIfCreated(env.Settings).(*settings.Page); ok {
		page.SetRelaunch(fn)
	}
}

// SetRelaunchElevated sets the callback used on Windows to relaunch Lanflow
// with administrator privileges.
func (s *Shell) SetRelaunchElevated(fn func()) {
	s.relaunchElevatedFn = fn
	if page, ok := s.pageIfCreated(env.Settings).(*settings.Page); ok {
		page.SetRelaunchElevated(fn)
	}
}

// updateCheckInterval is how often the launch-time update check runs.
const updateCheckInterval = 24 * time.Hour

// updateCheckDue reports whether the daily check is due at now, and
// records now as the last check when it is. Without a stamp file every
// launch checks.
func (s *Shell) updateCheckDue(now time.Time) bool {
	if s.updateStamp == "" {
		return true
	}
	if data, err := os.ReadFile(s.updateStamp); err == nil {
		if last, err := time.Parse(time.RFC3339, strings.TrimSpace(string(data))); err == nil {
			if d := now.Sub(last); d >= 0 && d < updateCheckInterval {
				return false
			}
		}
	}
	if err := os.WriteFile(s.updateStamp, []byte(now.Format(time.RFC3339)+"\n"), 0o600); err != nil {
		log.Printf("lanflow: update check marker: %v", err)
	}
	return true
}
