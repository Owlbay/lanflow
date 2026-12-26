package app

import (
	"time"

	"lanflow/internal/model"
	"lanflow/internal/syncfile"
)

// 设置 › 常规 › 系统通知 (specs/notifications/spec.md §9): which notices the
// system tells. They are about nothing else: the window and 消息 have every one.

// notifySwitch is the switch of c in s, true for off; nil for a category that
// has none.
func notifySwitch(s *model.Settings, c NoticeCategory) *bool {
	switch c {
	case CategoryConn:
		return &s.Notify.ConnOff
	case CategorySubs:
		return &s.Notify.SubsOff
	case CategoryAsks:
		return &s.Notify.AgentOff
	}
	return nil
}

// NotifyOn reports whether s lets the system tell the notices of c. That it
// may tell any is NotificationPermission's to say.
func NotifyOn(s model.Settings, c NoticeCategory) bool {
	off := notifySwitch(&s, c)
	return off == nil || !*off
}

// SetNotify turns the notices of c on or off in s.
func SetNotify(s *model.Settings, c NoticeCategory, on bool) {
	if off := notifySwitch(s, c); off != nil {
		*off = !on
	}
}

// FileSettings is what a machine with the settings local ends up with when it
// loads file, the settings of a file: its machine-local items stay
// (syncfile.KeepLocal), and invalid values are replaced (NormalizeSettings).
//
// A file without closeWindow, of an older version or written by hand, says only
// with closeToTray what closing the window does. This machine's own word stays
// where that does not contradict it, be it that the user has not chosen yet.
func FileSettings(file, local model.Settings) model.Settings {
	in := syncfile.KeepLocal(model.CloneSettings(file), local)
	switch {
	case in.CloseWindow == model.CloseHides, in.CloseWindow == model.CloseQuits:
	case !in.CloseToTray:
		in.CloseWindow = model.CloseQuits
	case local.CloseWindow == model.CloseQuits:
		in.CloseWindow = model.CloseHides
	default:
		in.CloseWindow = local.CloseWindow
	}
	return normalizeSettings(in)
}

// tellVPNNotices has the VPN's own process, which notifies while the app is
// suspended (iOS), follow 连接中断.
func (s *Service) tellVPNNotices() {
	if s.d.vpnNotices != nil {
		s.d.vpnNotices(NotifyOn(s.Settings(), CategoryConn))
	}
}

// AndroidChannelsOff implements API.AndroidChannelsOff.
func (s *Service) AndroidChannelsOff() model.AndroidChannels {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state.androidChannels
}

// lookAtChannels asks Android which kinds of Lanflow's notifications the user
// has turned off in the system settings; nothing tells of a change.
func (s *Service) lookAtChannels() {
	if s.d.android == nil {
		return
	}
	ctx, cancel := s.svcCtx(5 * time.Second)
	defer cancel()
	s.keepChannels(s.d.android.ChannelsOff(ctx))
}

func (s *Service) keepChannels(off model.AndroidChannels, err error) {
	if err != nil {
		return // as last seen
	}
	s.mu.Lock()
	changed := s.state.androidChannels != off
	s.state.androidChannels = off
	s.mu.Unlock()
	if changed {
		s.em.emit(TopicPerms)
	}
}
