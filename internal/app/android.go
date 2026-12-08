package app

import (
	"slices"
	"time"

	"lanflow/internal/model"
	"lanflow/internal/platform/tunnel"
)

// InstalledApps lists applications installed on the device for Android
// per-app proxy selection. Returns nil on platforms without AndroidHost.
func (s *Service) InstalledApps() ([]model.InstalledApp, error) {
	if s.d.android == nil {
		return nil, nil
	}
	ctx, cancel := s.svcCtx(15 * time.Second)
	defer cancel()
	return s.d.android.InstalledApps(ctx)
}

const maxAppIconCache = 256

// AppIcon returns cached PNG launcher icon bytes for an Android package name,
// fetching via AndroidHost on cache miss. Returns nil when unavailable.
func (s *Service) AppIcon(pkg string) []byte {
	if pkg == "" || s.d.android == nil {
		return nil
	}
	s.mu.RLock()
	if s.state.appIcons != nil {
		if data, ok := s.state.appIcons[pkg]; ok {
			s.mu.RUnlock()
			return append([]byte(nil), data...)
		}
	}
	s.mu.RUnlock()

	ctx, cancel := s.svcCtx(5 * time.Second)
	data, err := s.d.android.AppIcon(ctx, pkg)
	cancel()
	if err != nil || len(data) == 0 {
		return nil
	}
	cp := append([]byte(nil), data...)
	s.mu.Lock()
	if s.state.appIcons == nil {
		s.state.appIcons = make(map[string][]byte)
	} else if len(s.state.appIcons) >= maxAppIconCache {
		clear(s.state.appIcons)
	}
	s.state.appIcons[pkg] = cp
	s.mu.Unlock()
	return append([]byte(nil), cp...)
}

// AndroidBatteryStatus returns the cached Android battery optimization,
// power-save mode and WakeLock status.
func (s *Service) AndroidBatteryStatus() model.AndroidBatteryStatus {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state.androidBattery
}

// RequestBatteryUnrestricted prompts the user to exempt Lanflow from Android
// battery optimizations, then refreshes the cached battery status.
func (s *Service) RequestBatteryUnrestricted() error {
	if s.d.android == nil {
		return nil
	}
	ctx, cancel := s.svcCtx(10 * time.Second)
	err := s.d.android.RequestIgnoreBatteryOptimizations(ctx)
	cancel()
	s.refreshAndroidBattery()
	return err
}

func (s *Service) refreshAndroidBattery() {
	if s.d.android == nil {
		return
	}
	ctx, cancel := s.svcCtx(5 * time.Second)
	st, err := s.d.android.BatteryStatus(ctx)
	cancel()
	if err != nil {
		return
	}
	s.mu.Lock()
	changed := s.state.androidBattery != st
	s.state.androidBattery = st
	s.mu.Unlock()
	if changed {
		s.em.emit(TopicStatus)
	}
}

func (s *Service) applyAndroidAppProxy(a model.AndroidSettings) {
	if s.d.android == nil {
		return
	}
	s.d.android.SetAppProxy(tunnel.AppProxyOption{
		Mode:             a.AppProxyMode,
		Packages:         append([]string(nil), a.AppProxyPackages...),
		BypassSystemApps: a.BypassSystemApps,
		WakeLock:         a.WakeLock,
	})
}

// androidVPNSettingsChanged reports whether the VPN must be rebuilt for
// next: the app routing it was built with changed. The package list only
// counts outside "all" (where it is not used); the WakeLock is applied to
// the running service without a rebuild (applyAndroidAppProxy).
func androidVPNSettingsChanged(old, next model.AndroidSettings) bool {
	usesPkgs := func(mode string) bool { return mode != "" && mode != model.AndroidAppProxyAll }
	return old.AppProxyMode != next.AppProxyMode ||
		((usesPkgs(old.AppProxyMode) || usesPkgs(next.AppProxyMode)) && !slices.Equal(old.AppProxyPackages, next.AppProxyPackages)) ||
		old.BypassSystemApps != next.BypassSystemApps
}

func (s *Service) androidBatteryMode() string {
	s.mu.RLock()
	mode := s.state.settings.Android.BatteryMode
	s.mu.RUnlock()
	return mode
}

func androidNotificationInterval(batteryMode string) time.Duration {
	switch batteryMode {
	case model.AndroidBatteryPerformance:
		return time.Second
	case model.AndroidBatteryPowerSaver:
		return 4 * time.Second
	default:
		return 1500 * time.Millisecond
	}
}

func (s *Service) pushAndroidNotification(force bool) {
	if s.d.android == nil {
		return
	}
	now := s.d.now()
	s.mu.Lock()
	st := s.state.st
	set := s.state.settings.Android
	px := s.state.proxies
	if st.Core != model.CoreRunning {
		s.mu.Unlock()
		return
	}
	if !force {
		if set.BatteryMode == model.AndroidBatteryPowerSaver && s.background.Load() {
			s.mu.Unlock()
			return
		}
		gap := androidNotificationInterval(set.BatteryMode)
		if !s.lastNotify.IsZero() && now.Sub(s.lastNotify) < gap {
			s.mu.Unlock()
			return
		}
	}
	s.lastNotify = now
	s.mu.Unlock()

	if !s.notifyBusy.CompareAndSwap(false, true) {
		if force {
			s.notifyAgain.Store(true) // sent when the one in flight is done
		}
		return
	}
	group := px.MainGroup
	if st.Mode == model.ModeGlobal {
		group = "GLOBAL"
	}
	node := resolveNodeMap(groupIndex(px), group)
	ns := tunnel.NotificationStats{
		Mode:        st.Mode,
		Node:        node,
		ShowSpeed:   set.NotifySpeed,
		ProxyUp:     st.ProxyUp,
		ProxyDown:   st.ProxyDown,
		DirectUp:    st.DirectUp,
		DirectDown:  st.DirectDown,
		Connections: st.Connections,
	}
	s.goBackground(func() {
		s.d.android.UpdateNotification(ns)
		s.notifyBusy.Store(false)
		if s.notifyAgain.Swap(false) {
			s.pushAndroidNotification(true)
			return
		}
		s.pushAndroidExternalState()
	})
}

func (s *Service) watchAndroidCommands() {
	if s.d.android == nil {
		return
	}
	for cmd, err := range s.d.android.Commands(s.rootCtx) {
		if err != nil {
			return
		}
		s.handleAndroidCommand(cmd)
	}
}

func (s *Service) handleAndroidCommand(cmd string) {
	switch cmd {
	case "toggle":
		st := s.Status().Core
		if st == model.CoreRunning || st == model.CoreStarting {
			_ = s.StopCore()
		} else {
			_ = s.StartCore()
		}
	case "start":
		st := s.Status().Core
		if st != model.CoreRunning && st != model.CoreStarting {
			_ = s.StartCore()
		}
	case "stop":
		st := s.Status().Core
		if st == model.CoreRunning || st == model.CoreStarting {
			_ = s.StopCore()
		}
	case "cycle_mode":
		cur := s.Status().Mode
		var next model.Mode
		switch cur {
		case model.ModeRule:
			next = model.ModeGlobal
		case model.ModeGlobal:
			next = model.ModeDirect
		default:
			next = model.ModeRule
		}
		_ = s.SetMode(next)
	case "refresh_status":
		s.pushAndroidExternalState()
	}
}

func (s *Service) pushAndroidExternalState() {
	if s.d.android == nil {
		return
	}
	s.mu.RLock()
	st := s.state.st
	px := s.state.proxies
	app := s.state.settings.Appearance
	s.mu.RUnlock()

	group := px.MainGroup
	if st.Mode == model.ModeGlobal {
		group = "GLOBAL"
	}
	node := resolveNodeMap(groupIndex(px), group)
	s.d.android.UpdateExternalState(tunnel.ExternalState{
		Core:       st.Core,
		Mode:       st.Mode,
		Node:       node,
		Up:         st.Up,
		Down:       st.Down,
		Appearance: app,
	})
}
