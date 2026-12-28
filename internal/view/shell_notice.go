package view

import (
	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
)

// The service's notices (app.Notice) as notifications of the window: how each
// looks and what its buttons do (specs/notifications §2).

// noticeNote is n as a notification.
func (s *Shell) noticeNote(n app.Notice) env.Note {
	note := env.Note{Level: env.LevelOf(n.Level), Title: n.Title, Detail: n.Detail, Raw: n.Raw, Count: n.Count, Key: n.Key, Unasked: true}
	if second, do := n.Actions[0], s.noticeAction(n, n.Actions[0]); n.Actions[1] != app.NoAction && do != nil {
		note.Second, note.OnSecond = n.Label(second), do
	}
	last := n.Actions[1]
	if last == app.NoAction {
		last = n.Actions[0]
	}
	if last == app.ActDetails {
		note.Action = n.Label(last)
	} else if do := s.noticeAction(n, last); do != nil {
		note.Action, note.OnAction = n.Label(last), do
	}
	return note
}

// noticeAction is what the button a of n does; nil for one that shows its
// details, and for one that nothing here can do.
func (s *Shell) noticeAction(n app.Notice, a app.NoticeAction) func() {
	run := func(job func() error) func() {
		// A notice says how it goes on, mostly: else the button's job failed.
		return func() { s.env.Try(s.notDone(n, a), job, nil) }
	}
	api := s.api
	switch a {
	case app.ActDeny:
		return func() { s.answerAsk(n.Subject, "deny") }
	case app.ActOpen:
		if n.Event == app.EvAgentAsks {
			return func() { s.openAsk(n.Subject, false) }
		}
		if !placeOpens(n.Place) {
			return nil
		}
		return func() { s.openPlace(n.Place) }
	case app.ActRetry:
		switch n.Event {
		case app.EvTUNFailed:
			return func() { env.SetTUN(s.env, true, nil) }
		case app.EvProxyBypass:
			return run(func() error { return s.env.SetSystemProxy(true) })
		case app.EvDNSNotSet, app.EvDNSNotRestored, app.EvApplyLayer, app.EvSyncDataFailed:
			return run(func() error { return api.RetryNotice(n.Event, n.Subject) })
		case app.EvSubFailed, app.EvSubStale:
			return run(api.UpdateAllSubscriptions)
		case app.EvWiFiFailed:
			return run(func() error { return api.UseSubscription(n.Subject) })
		case app.EvBackupFailed, app.EvBackupStale:
			return run(api.BackupNow)
		case app.EvTrayFailed:
			return run(s.retryTray)
		case app.EvCoreNotUpdated:
			return func() {
				left := false
				if !s.env.SwitchCore("notice", func() (version string, err error) {
					version, left, err = updateCore(api)
					return version, err
				}, nil, func(err error) {
					switch {
					case err != nil:
						s.env.Failed(i18n.T("内核没有更新"), err)
					case left:
						s.openPlace(app.PlaceCores)
					}
				}) {
					s.openPlace(app.PlaceCores) // which shows what is waited for
				}
			}
		}
	case app.ActViewLogs:
		return func() { s.navigate(env.Logs, "") }
	case app.ActStartCore, app.ActReconnect:
		return run(func() error { return s.env.StartCore(nil) })
	case app.ActProxyOff:
		return run(func() error { return api.SetSystemProxy(false) })
	case app.ActProxyOn:
		return run(func() error { return s.env.SetSystemProxy(true) })
	case app.ActTUNOff:
		return func() { env.SetTUN(s.env, false, nil) }
	case app.ActReinstall:
		return func() { env.SetTUN(s.env, true, nil) } // which asks about the helper
	case app.ActTailscale:
		return func() {
			if b := api.Status().Tailscale.Builtin; b.State == model.TSStateNeedsLogin && b.LoginURL != "" {
				s.openExternal(b.LoginURL)
				return
			}
			s.openPlace(app.PlaceTUN)
		}
	case app.ActDecryptOn:
		return run(func() error { return api.SetCapture(true) })
	case app.ActRemoveCert:
		if !s.env.Mac && !s.env.Windows {
			return func() { s.openPlace(app.PlaceCapture) } // which says how the user does it
		}
		return func() { s.env.RunPermissionOp(perm.RemoveCertificate) }
	case app.ActReveal:
		return func() { env.RevealInFolder(n.Subject) }
	case app.ActRestartServer:
		if s.restartService == nil {
			return nil
		}
		return func() { s.restart(n.Event == app.EvServiceOld) }
	case app.ActNewWindow:
		if s.versions == nil || s.versions.Open == nil {
			return nil
		}
		open := s.versions.Open
		return func() {
			s.versions = nil // told of again, should it not open (ServiceVersion)
			go open()
		}
	}
	return nil
}

// notDone says what did not happen when the job of the button a of n failed.
func (s *Shell) notDone(n app.Notice, a app.NoticeAction) string {
	switch a {
	case app.ActStartCore, app.ActReconnect:
		if s.env.Mobile {
			return i18n.T("没能连接")
		}
		return i18n.T("内核没有启动")
	case app.ActProxyOff:
		return i18n.T("系统代理没有关闭")
	case app.ActProxyOn:
		return i18n.T("系统代理没有开启")
	case app.ActDecryptOn:
		return i18n.T("抓包没有启用")
	}
	switch n.Event {
	case app.EvDNSNotSet:
		return i18n.T("没能修改系统 DNS")
	case app.EvSubFailed, app.EvSubStale:
		return i18n.T("有订阅没有更新")
	}
	return n.Title // which says it already
}

// updateCore installs the newest core and switches to it; version is that
// core's. A core file of the user's own is left in use: switching is up to them.
func updateCore(api app.API) (version string, left bool, err error) {
	info, err := api.CheckCoreUpdate()
	if err != nil {
		return "", false, err
	}
	if info.Available {
		if err := api.InstallCore(info.Channel, info.Latest); err != nil {
			return "", false, err
		}
	} else if !info.Installed {
		return "", false, nil // it is in use
	}
	if set := api.Settings(); set.CorePath != "" && set.CoreVersion == "" {
		return "", true, nil
	}
	return info.Latest, false, api.UseCore(info.Latest)
}

// placeOpens reports whether openPlace has somewhere to go for p.
func placeOpens(p app.NoticePlace) bool { return p != app.NoPlace }

// OpenPlace is openPlace from any goroutine (app.Service.OnOpenPlace).
func (s *Shell) OpenPlace(p app.NoticePlace) { s.post(func() { s.openPlace(p) }) }

// openPlace opens what p names. UI thread.
func (s *Shell) openPlace(p app.NoticePlace) {
	switch p {
	case app.PlaceOverview:
		s.navigate(env.Overview, "")
	case app.PlaceLogs:
		s.navigate(env.Logs, "")
	case app.PlaceProxies:
		s.navigate(env.Proxies, "")
	case app.PlaceSubs:
		s.navigate(env.Subs, "")
	case app.PlaceCapture:
		s.navigate(env.Capture, "")
	case app.PlaceSync:
		s.navigate(env.Settings, "sync")
	case app.PlaceTUN:
		s.navigate(env.Settings, "tun")
	case app.PlaceCores:
		s.navigate(env.Settings, "kernel")
	case app.PlaceAuth:
		s.navigate(env.Settings, env.OpenPermissions)
	case app.PlaceAppUpdate:
		s.showUpdateNotes()
	case app.PlaceFeedback:
		s.reportCrash()
	case app.PlaceRecovery:
		s.recovery = !s.opts.Mobile
	case app.PlaceAgentAsks: // the oldest one, when nothing says which
		if asks := s.agents.asks; len(asks) > 0 {
			s.openAsk(asks[0].ID, true) // a link may have led here
		}
	case app.PlaceDataFolder:
		env.RevealInFolder(s.api.ConfigDir())
	}
}
