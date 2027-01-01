package app

import (
	"errors"
	"slices"
	"time"

	"lanflow/internal/core"
	"lanflow/internal/i18n"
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

type androidNotifyKey struct {
	mode       model.Mode
	node       string
	showSpeed  bool
	up         int64
	down       int64
	proxyUp    int64
	proxyDown  int64
	directUp   int64
	directDown int64
	hasUp      bool
	hasDown    bool
	hasSplitUp bool
	hasSplitDn bool
	histSeq    uint64
	histPad    int
}

func (prev androidNotifyKey) edgeTo(next androidNotifyKey) bool {
	return prev.hasUp != next.hasUp ||
		prev.hasDown != next.hasDown ||
		(!prev.hasSplitUp && next.hasSplitUp) ||
		(!prev.hasSplitDn && next.hasSplitDn)
}

func androidNotificationInterval(batteryMode string) time.Duration {
	switch batteryMode {
	case model.AndroidBatteryPerformance:
		return 900 * time.Millisecond
	case model.AndroidBatteryPowerSaver:
		return 4 * time.Second
	default:
		// Slightly under 1s so the 1Hz /traffic stream never skips every other tick.
		return 950 * time.Millisecond
	}
}

func (s *Service) pushAndroidNotification(force bool) {
	if s.d.android == nil {
		return
	}
	if !force && s.screenOff.Load() {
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
	group := px.MainGroup
	if st.Mode == model.ModeGlobal {
		group = "GLOBAL"
	}
	node := resolveNodeMap(groupIndex(px), group)
	showSpeed := set.NotifySpeed && !(set.BatteryMode == model.AndroidBatteryPowerSaver && s.background.Load())
	var upHist, downHist []int64
	key := androidNotifyKey{
		mode:      st.Mode,
		node:      node,
		showSpeed: showSpeed,
	}
	totUp, totDown := st.Up, st.Down
	proxyUp, proxyDown := st.ProxyUp, st.ProxyDown
	directUp, directDown := st.DirectUp, st.DirectDown
	if showSpeed {
		// Expire old history samples across pauses / screen-off gaps using
		// historyAt (preserved across temporary stream cancellations) without
		// touching lastTrafficAt (which tracks live stream freshness).
		gap, _ := missedHistorySlots(now, s.state.historyAt, s.state.histCarry)
		upHist, downHist = s.copyExpiredHistoryLocked(now)
		// Expire cached totals and connection-derived split rates independently
		// based on each source's own freshness window.
		sawTraffic := !s.state.lastTrafficAt.IsZero() || !s.state.historyAt.IsZero()
		sawConns := !s.state.lastConnsAt.IsZero()
		trafficFresh := !s.state.lastTrafficAt.IsZero() && elapsedSince(now, s.state.lastTrafficAt) <= trafficStaleAfter
		connsFresh := s.connsFreshLocked(now)
		if sawTraffic || sawConns {
			if !connsFresh {
				proxyUp, proxyDown = 0, 0
				directUp, directDown = 0, 0
			}
			if !trafficFresh {
				if connsFresh {
					totUp = proxyUp + directUp
					totDown = proxyDown + directDown
				} else {
					totUp, totDown = 0, 0
				}
			}
		}
		key.up = totUp
		key.down = totDown
		key.proxyUp = proxyUp
		key.proxyDown = proxyDown
		key.directUp = directUp
		key.directDown = directDown
		key.hasSplitUp = proxyUp > 0 || directUp > 0
		key.hasSplitDn = proxyDown > 0 || directDown > 0
		key.hasUp = totUp > 0 || key.hasSplitUp
		key.hasDown = totDown > 0 || key.hasSplitDn
		if !allZeroInt64(upHist) || !allZeroInt64(downHist) {
			key.histSeq = s.state.histSeq
			key.histPad = min(gap, trafficHistory)
		}
	} else {
		totUp, totDown = 0, 0
		proxyUp, proxyDown = 0, 0
		directUp, directDown = 0, 0
	}
	if !force {
		if !showSpeed && s.hasLastNotify && key == s.lastNotifyKey {
			// Speed display is off (or paused in background Power Saver) and
			// title/mode/node are unchanged: skip the notification JNI call,
			// but still keep home-screen widgets synced.
			s.mu.Unlock()
			s.pushAndroidExternalState()
			return
		}
		if set.BatteryMode == model.AndroidBatteryPowerSaver && s.background.Load() {
			s.mu.Unlock()
			s.pushAndroidExternalState()
			return
		}
		if showSpeed && s.hasLastNotify && key == s.lastNotifyKey {
			// Skip unchanged frames (including duplicate /connections snapshots
			// while history is active) without consuming the throttle window.
			s.mu.Unlock()
			return
		}
		gap := androidNotificationInterval(set.BatteryMode)
		isNewTraffic := showSpeed && s.hasLastNotify && key.histSeq != s.lastNotifyKey.histSeq
		speedEdge := showSpeed && s.hasLastNotify && s.lastNotifyKey.edgeTo(key)
		ref := s.lastNotify
		if isNewTraffic {
			// Fresh 1Hz /traffic ticks are paced independently so a changed
			// /connections split snapshot right before /traffic never starves it.
			ref = s.lastTrafficNotify
		}
		if !speedEdge && !ref.IsZero() && elapsedSince(now, ref) < gap {
			s.mu.Unlock()
			return
		}
	}
	if s.notifyBusy {
		if force || (showSpeed && s.hasLastNotify && (s.lastNotifyKey.edgeTo(key) || key.histSeq != s.lastNotifyKey.histSeq)) {
			s.notifyAgain = true // re-send latest state once the in-flight call returns
		}
		s.mu.Unlock()
		return
	}
	s.notifyBusy = true
	if !s.hasLastNotify || key.histSeq != s.lastNotifyKey.histSeq {
		s.lastTrafficNotify = now
	}
	s.lastNotify = now
	s.lastNotifyKey = key
	s.hasLastNotify = true
	s.mu.Unlock()

	ns := tunnel.NotificationStats{
		Mode:        st.Mode,
		Node:        node,
		ShowSpeed:   showSpeed,
		Up:          totUp,
		Down:        totDown,
		ProxyUp:     proxyUp,
		ProxyDown:   proxyDown,
		DirectUp:    directUp,
		DirectDown:  directDown,
		UpHistory:   upHist,
		DownHistory: downHist,
	}
	s.goBackground(func() {
		s.d.android.UpdateNotification(ns)
		s.mu.Lock()
		again := s.notifyAgain
		s.notifyAgain = false
		s.notifyBusy = false
		s.mu.Unlock()
		if again {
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
			s.startFromOutside()
		}
	case "start":
		st := s.Status().Core
		if st != model.CoreRunning && st != model.CoreStarting {
			s.startFromOutside()
		}
	case "connect": // the VPN has yet to be allowed: that takes as long as the user does
		s.goBackground(s.connectFromOutside)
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
	case "vpn_taken":
		s.goBackground(s.vpnTaken)
	case "refresh_status":
		s.pushAndroidExternalStateAnew()
	case "screen_off":
		s.setScreenOff(true)
	case "screen_on":
		s.setScreenOff(false)
	}
}

// takenWait is how long the core may take to go after its VPN did.
var takenWait = 5 * time.Second

// vpnTaken tells that another app's VPN is up since ours was revoked, which
// ends the core without a word (core.ErrVPNRevoked) and may be doing so still.
// A core that stays has a VPN of its own again, one that failed was told of, and
// one that the user has started or stopped since is no news.
func (s *Service) vpnTaken() {
	look := time.NewTicker(takenWait / 50)
	defer look.Stop()
	for range 50 {
		s.opMu.Lock()
		s.mu.Lock()
		st, revoked := s.state.st.Core, s.state.vpnRevoked
		s.mu.Unlock()
		if revoked {
			s.tellVPNTaken(core.ErrVPNRevoked)
		}
		s.opMu.Unlock()
		if st != model.CoreRunning && st != model.CoreStarting {
			return
		}
		select {
		case <-look.C:
		case <-s.rootCtx.Done():
			return
		}
	}
}

// startFromOutside starts the core for a widget or a tile. They show already
// that it starts: when nothing came of it for lack of the VPN's permission,
// which is no change here, they are told so.
func (s *Service) startFromOutside() {
	err := s.StartCore()
	if _, need := AuthNeeded(err); need {
		s.pushAndroidExternalStateAnew()
	}
	s.failedOutside(err)
}

// pushAndroidExternalStateAnew is pushAndroidExternalState also when nothing
// has changed.
func (s *Service) pushAndroidExternalStateAnew() {
	s.mu.Lock()
	s.hasExtState = false
	s.mu.Unlock()
	s.pushAndroidExternalState()
}

func (s *Service) setScreenOff(off bool) {
	if s.screenOff.Swap(off) == off {
		return
	}
	s.reconcileStreams()
	if !off {
		s.wakeRefresh()
		if s.running() {
			s.pushAndroidNotification(true)
			s.pushAndroidExternalState()
		}
	}
}

// AndroidResumed handles foregrounding of the Android UI without treating an
// activity switch as a sleep wake (which would flush DNS and close active
// connections across all apps).
func (s *Service) AndroidResumed() {
	s.setScreenOff(false)
	s.signalGeoAutoUpdate()
	if s.d.android != nil {
		s.goBackground(s.refreshAndroidBattery)
		s.pushAndroidNotification(true)
		s.pushAndroidExternalState()
	}
	if s.running() && !s.d.mgr.Running() {
		s.goBackground(func() {
			s.handleCrash(errors.New(i18n.T("核心进程已退出")))
		})
		return
	}
	s.goBackground(s.fetchYou) // it gave up in the background
}

func (s *Service) pushAndroidExternalState() {
	if s.d.android == nil {
		return
	}
	s.mu.Lock()
	st := s.state.st
	px := s.state.proxies
	app := s.state.settings.Appearance
	group := px.MainGroup
	if st.Mode == model.ModeGlobal {
		group = "GLOBAL"
	}
	node := resolveNodeMap(groupIndex(px), group)
	ext := tunnel.ExternalState{
		Core:       st.Core,
		Mode:       st.Mode,
		Node:       node,
		Up:         st.Up,
		Down:       st.Down,
		Appearance: app,
	}
	if s.hasExtState {
		if ext == s.lastExtState {
			s.mu.Unlock()
			return
		}
		if s.screenOff.Load() &&
			ext.Core == s.lastExtState.Core &&
			ext.Mode == s.lastExtState.Mode &&
			ext.Node == s.lastExtState.Node &&
			ext.Appearance == s.lastExtState.Appearance {
			s.mu.Unlock()
			return
		}
	}
	s.lastExtState = ext
	s.hasExtState = true
	s.mu.Unlock()

	s.d.android.UpdateExternalState(ext)
}
