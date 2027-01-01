package app

import (
	"context"
	"slices"
	"strings"
	"time"

	"lanflow/internal/controller"
	"lanflow/internal/model"
	"lanflow/internal/profile"
)

const (
	trafficHistory  = 60
	logRing         = 1000
	closedRing      = 500
	connInterval    = time.Second
	refreshInterval = 10 * time.Second
	// In the background (the window hidden or minimized, SetBackground)
	// nothing shows the connections, so the core is asked for them less
	// often: the statistics count deltas and lose nothing, the tray's
	// speed comes from the traffic stream; the proxies and rules are
	// re-read every refreshTicksHidden ticks of the refresh loop.
	connIntervalHidden = 3 * time.Second
	refreshTicksHidden = 6
)

// startStreams opens the controller WebSocket streams and the periodic
// refreshers for the running core. Each runs until stopStreams. Streams
// still open from an earlier start are stopped (and waited for) first.
//
// Every goroutine joins streamWG under mu while streamCancel is set, and
// stopStreams clears streamCancel under mu before it waits: no Add can
// race the Wait. The connections and log streams can be replaced on their
// own (startConnStream, restartLogStream); their contexts derive from the
// streams' context, and a replacement starts only after the stream it
// replaces has returned, so two never feed the same state at once.
func (s *Service) startStreams() {
	s.stopStreams()
	ctx, cancel := context.WithCancel(s.rootCtx)
	s.mu.Lock()
	s.streamCtx, s.streamCancel = ctx, cancel
	s.mu.Unlock()

	run := func(fn func(context.Context)) {
		s.mu.Lock()
		if s.streamCancel == nil {
			s.mu.Unlock()
			return
		}
		s.streamWG.Add(1)
		s.mu.Unlock()
		go func() {
			defer s.streamWG.Done()
			fn(ctx)
		}()
	}
	if !onAndroid() {
		// On Android, /connections already updates Memory and /traffic is managed
		// dynamically by reconcileStreams (paused in background / screen-off).
		run(func(ctx context.Context) { _ = s.d.ctrl.StreamMemory(ctx, s.onMemory) })
	}
	run(s.refreshLoop)
	run(s.runTailscaleLogs) // tailscale_builtin.go
	s.reconcileStreams()
}

// connInterval is how often the core reports the connections now.
func (s *Service) connInterval() time.Duration {
	bg := s.background.Load()
	if onAndroid() {
		switch s.androidBatteryMode() {
		case model.AndroidBatteryPerformance:
			if bg {
				return 2 * time.Second
			}
			return connInterval
		case model.AndroidBatteryPowerSaver:
			if bg {
				return 8 * time.Second
			}
			return 2 * time.Second
		}
	}
	if bg {
		return connIntervalHidden
	}
	return connInterval
}

func (s *Service) refreshTicksHidden() int {
	if onAndroid() {
		switch s.androidBatteryMode() {
		case model.AndroidBatteryPerformance:
			return 3
		case model.AndroidBatteryPowerSaver:
			return 12
		}
	}
	return refreshTicksHidden
}

// startConnStream opens the connections stream at the current interval,
// replacing the previous one: the new stream starts once the old one has
// returned. Nothing happens while the streams are stopped.
func (s *Service) startConnStream() {
	s.mu.Lock()
	if s.streamCancel == nil {
		s.mu.Unlock()
		return
	}
	if s.connsCancel != nil {
		s.connsCancel()
	}
	prev := s.connsDone
	ctx, cancel := context.WithCancel(s.streamCtx)
	done := make(chan struct{})
	s.connsGen++
	gen := s.connsGen
	s.connsCancel, s.connsDone = cancel, done
	s.streamWG.Add(1)
	s.mu.Unlock()
	interval := s.connInterval()
	go func() {
		defer s.streamWG.Done()
		defer close(done)
		if prev != nil {
			<-prev
		}
		if ctx.Err() != nil {
			return
		}
		_ = s.d.ctrl.StreamConnections(ctx, interval, func(c controller.Connections) { s.onConnectionsFor(gen, c) })
	}()
}

func (s *Service) stopConnStream() {
	s.mu.Lock()
	cancel := s.connsCancel
	s.connsCancel = nil
	s.connsGen++
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *Service) ensureTrafficStream() {
	s.mu.Lock()
	if s.streamCancel == nil || s.trafficCancel != nil ||
		(onAndroid() && (s.screenOff.Load() || (s.background.Load() && s.state.settings.Android.BatteryMode == model.AndroidBatteryPowerSaver))) {
		s.mu.Unlock()
		return
	}
	prev := s.trafficDone
	ctx, cancel := context.WithCancel(s.streamCtx)
	done := make(chan struct{})
	s.trafficGen++
	gen := s.trafficGen
	s.trafficCancel, s.trafficDone = cancel, done
	s.streamWG.Add(1)
	s.mu.Unlock()
	go func() {
		defer s.streamWG.Done()
		defer close(done)
		if prev != nil {
			<-prev
		}
		if ctx.Err() != nil {
			return
		}
		_ = s.d.ctrl.StreamTraffic(ctx, func(t controller.Traffic) { s.onTrafficFor(gen, t) })
	}()
}

func (s *Service) stopTrafficStream() {
	s.mu.Lock()
	cancel := s.trafficCancel
	s.trafficCancel = nil
	s.trafficGen++
	s.state.lastTrafficAt = time.Time{}
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *Service) restartTrafficStream() {
	s.mu.Lock()
	if s.streamCancel == nil {
		s.mu.Unlock()
		return
	}
	if s.trafficCancel != nil {
		s.trafficCancel()
	}
	s.trafficGen++
	gen := s.trafficGen
	s.state.lastTrafficAt = time.Time{}
	prev := s.trafficDone
	ctx, cancel := context.WithCancel(s.streamCtx)
	done := make(chan struct{})
	s.trafficCancel, s.trafficDone = cancel, done
	s.streamWG.Add(1)
	s.mu.Unlock()
	go func() {
		defer s.streamWG.Done()
		defer close(done)
		if prev != nil {
			<-prev
		}
		if ctx.Err() != nil {
			return
		}
		_ = s.d.ctrl.StreamTraffic(ctx, func(t controller.Traffic) { s.onTrafficFor(gen, t) })
	}()
}

func (s *Service) ensureLogStream(level string) {
	s.mu.Lock()
	if s.streamCancel == nil || s.logsCancel != nil {
		s.mu.Unlock()
		return
	}
	prev := s.logsDone
	ctx, cancel := context.WithCancel(s.streamCtx)
	done := make(chan struct{})
	s.logsCancel, s.logsDone = cancel, done
	s.streamWG.Add(1)
	s.mu.Unlock()
	go func() {
		defer s.streamWG.Done()
		defer close(done)
		if prev != nil {
			<-prev
		}
		if ctx.Err() != nil {
			return
		}
		s.runLogStream(ctx, level)
	}()
}

func (s *Service) stopLogStream() {
	s.mu.Lock()
	cancel := s.logsCancel
	s.logsCancel = nil
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// reconcileStreams adjusts active streams for foreground/background and
// Android screen-off state.
func (s *Service) reconcileStreams() {
	s.reconcileMu.Lock()
	defer s.reconcileMu.Unlock()
	s.mu.Lock()
	active := s.streamCancel != nil
	level := s.state.settings.LogLevel
	batteryMode := s.state.settings.Android.BatteryMode
	s.mu.Unlock()
	if !active {
		return
	}
	if !onAndroid() {
		s.ensureTrafficStream()
		s.ensureLogStream(level)
		s.startConnStream()
		return
	}
	bg := s.background.Load()
	screenOff := s.screenOff.Load()
	// Keep the lightweight 1Hz /traffic stream active while the screen is on
	// (unless backgrounded in Power Saver mode) so the notification speed &
	// trend chart stay live and returning to the app has no cold-start gap.
	if !screenOff && (!bg || batteryMode != model.AndroidBatteryPowerSaver) {
		s.ensureTrafficStream()
	} else {
		s.stopTrafficStream()
		if !screenOff && bg && batteryMode == model.AndroidBatteryPowerSaver {
			// Clear the last live speed/chart once when background Power Saver
			// pauses periodic updates so the notification never freezes stale data.
			s.mu.RLock()
			needClear := s.hasLastNotify && s.lastNotifyKey.showSpeed
			s.mu.RUnlock()
			if needClear {
				s.pushAndroidNotification(true)
			}
		}
	}
	if !bg && !screenOff {
		s.ensureLogStream(level)
	} else {
		s.stopLogStream()
	}
	if bg && screenOff {
		s.stopConnStream()
		s.mu.Lock()
		s.state.st.Up, s.state.st.Down = 0, 0
		s.state.st.ProxyUp, s.state.st.ProxyDown = 0, 0
		s.state.st.DirectUp, s.state.st.DirectDown = 0, 0
		s.state.innerUp, s.state.innerDown = 0, 0
		s.state.lastConnsAt = time.Time{}
		s.clearPendingSplitsLocked()
		s.mu.Unlock()
		s.throttleAndroidCoreLogs(true, level)
	} else {
		s.throttleAndroidCoreLogs(false, level)
		s.startConnStream()
	}
}

func (s *Service) throttleAndroidCoreLogs(throttle bool, userLevel string) {
	if s.d.ctrl == nil {
		return
	}
	if userLevel == "" {
		userLevel = "info"
	}
	if throttle {
		if userLevel != "info" && userLevel != "debug" {
			return
		}
		if !s.androidLogDim.CompareAndSwap(false, true) {
			return
		}
		s.goBackground(func() {
			if !s.running() || !s.androidLogDim.Load() {
				return
			}
			lvl := "warning"
			ctx, cancel := s.svcCtx(ctrlTimeout)
			_ = s.d.ctrl.PatchConfigs(ctx, controller.ConfigPatch{LogLevel: &lvl})
			cancel()
		})
		return
	}
	if !s.androidLogDim.CompareAndSwap(true, false) {
		return
	}
	s.goBackground(func() {
		if !s.running() || s.androidLogDim.Load() {
			return
		}
		lvl := userLevel
		ctx, cancel := s.svcCtx(ctrlTimeout)
		_ = s.d.ctrl.PatchConfigs(ctx, controller.ConfigPatch{LogLevel: &lvl})
		cancel()
	})
}

// SetBackground tells the service whether the window is out of sight
// (hidden to the tray, minimized): in the background the connections
// stream slows to connIntervalHidden and the proxies and rules refresh
// less often. The UI calls it from the window's show, hide, minimize
// and restore events; the fake backend has no such method.
func (s *Service) SetBackground(background bool) {
	if s.background.Swap(background) == background {
		return
	}
	s.reconcileStreams()
	if !background {
		s.wakeRefresh()
		s.wakeWatch()
		s.scheduleAutoDelayCheck("foreground")
		s.RecheckPermissions() // the user may come from the system settings
		if onPhone() {
			if !onAndroid() {
				// Re-open /traffic on iOS resume in case suspension left the
				// unix socket WebSocket stale.
				s.restartTrafficStream()
			}
			s.goBackground(s.wifiCheck) // iOS tells of no change it slept through
			s.goBackground(s.lookAtVPNEnd)
			s.goBackground(s.youWithoutVPN)
			if onAndroid() && s.running() {
				s.mu.RLock()
				needResume := s.hasLastNotify && !s.lastNotifyKey.showSpeed && s.state.settings.Android.NotifySpeed
				s.mu.RUnlock()
				if needResume {
					s.pushAndroidNotification(true)
				}
			}
			s.em.emit(TopicStatus, TopicTraffic, TopicMetrics, TopicConns, TopicStats, TopicLogs)
		}
	}
	// At most one trim runs at a time: FreeOSMemory is a full GC, and a
	// window shown and hidden quickly must not pile them up (each holds an
	// OS thread on Windows).
	if background && s.trimming.CompareAndSwap(false, true) {
		// Release rebuildable caches, idle databases and lists, and unused OS pages
		// when no window is visible so the 24/7 tray service stays tiny.
		s.goBackground(func() {
			defer s.trimming.Store(false)
			if !s.background.Load() {
				return // shown again before the trim started
			}
			s.mu.Lock()
			s.state.runtimeLines = nil
			icons := s.state.icons
			procIcons := s.state.procIcons
			s.mu.Unlock()
			if icons != nil {
				icons.clearMem()
			}
			if procIcons != nil {
				procIcons.clearMem()
			}
			if s.stats != nil {
				s.stats.trimCaches()
			}
			s.releaseIdleData(0)
			trimProcessMemory()
		})
	} else if !background {
		// The routes were not rebuilt per frame while out of sight
		// (onConnections): bring them up to date for the window.
		s.goBackground(s.rebuildRoutes)
	}
}

// restartLogStream reopens the log stream at a new level, once the old
// stream has returned.
func (s *Service) restartLogStream(level string) {
	s.mu.Lock()
	if s.streamCancel == nil {
		s.mu.Unlock()
		return
	}
	if onAndroid() && (s.background.Load() || s.screenOff.Load()) {
		if s.logsCancel != nil {
			s.logsCancel()
			s.logsCancel = nil
		}
		s.mu.Unlock()
		s.androidLogDim.Store(false)
		return
	}
	if s.logsCancel != nil {
		s.logsCancel()
	}
	prev := s.logsDone
	logCtx, logCancel := context.WithCancel(s.streamCtx)
	done := make(chan struct{})
	s.logsCancel, s.logsDone = logCancel, done
	s.streamWG.Add(1)
	s.mu.Unlock()
	go func() {
		defer s.streamWG.Done()
		defer close(done)
		if prev != nil {
			<-prev
		}
		if logCtx.Err() != nil {
			return
		}
		s.runLogStream(logCtx, level)
	}()
}

func (s *Service) runLogStream(ctx context.Context, level string) {
	if level == "silent" {
		<-ctx.Done()
		return
	}
	if level == "" {
		level = "info"
	}
	_ = s.d.ctrl.StreamLogs(ctx, level, s.onLog)
}

// stopStreams cancels the streams and waits for them to return.
func (s *Service) stopStreams() {
	s.mu.Lock()
	cancel := s.streamCancel
	trafficCancel := s.trafficCancel
	logCancel := s.logsCancel
	connCancel := s.connsCancel
	s.streamCancel, s.trafficCancel, s.logsCancel, s.connsCancel = nil, nil, nil, nil
	s.streamCtx, s.trafficDone, s.logsDone, s.connsDone = nil, nil, nil, nil
	s.trafficGen++
	s.connsGen++
	s.state.lastTrafficAt = time.Time{}
	s.state.lastConnsAt = time.Time{}
	s.state.historyAt = time.Time{}
	s.state.histCarry = 0
	s.state.pendingGapZeros = 0
	s.state.histSeq = 0
	s.state.lastHistPad = 0
	s.state.histAt = nil
	s.clearPendingSplitsLocked()
	s.mu.Unlock()
	s.androidLogDim.Store(false)
	if trafficCancel != nil {
		trafficCancel()
	}
	if logCancel != nil {
		logCancel()
	}
	if connCancel != nil {
		connCancel()
	}
	if cancel != nil {
		cancel()
	}
	s.streamWG.Wait()
}

func (s *Service) wakeRefresh() {
	if s.refreshWake == nil {
		return
	}
	select {
	case s.refreshWake <- struct{}{}:
	default:
	}
}

func (s *Service) emitUI(topics ...Topic) {
	if onAndroid() && s.background.Load() {
		return
	}
	s.em.emit(topics...)
}

// refreshLoop refreshes the proxies every 10 s while running, every minute
// in the background, within the streams' context. The rules are fetched
// after config changes and when read (Rules), not here.
func (s *Service) refreshLoop(ctx context.Context) {
	for {
		if onAndroid() && s.background.Load() && s.screenOff.Load() {
			select {
			case <-ctx.Done():
				return
			case <-s.refreshWake:
				continue
			}
		}
		wait := refreshInterval
		if s.background.Load() {
			wait = refreshInterval * time.Duration(s.refreshTicksHidden())
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-s.refreshWake:
			t.Stop()
			if s.background.Load() && s.screenOff.Load() {
				continue
			}
			s.refreshProxiesCtx(ctx)
		case <-t.C:
			if onAndroid() && s.background.Load() && s.screenOff.Load() {
				continue
			}
			s.refreshProxiesCtx(ctx)
		}
	}
}

// ---- frame handlers ----

const trafficStaleAfter = 3 * time.Second

func (s *Service) clearPendingSplitsLocked() {
	s.state.pendingProxyUp, s.state.pendingDirectUp = 0, 0
	s.state.pendingProxyDown, s.state.pendingDirectDown = 0, 0
	s.state.pendingUpAt, s.state.pendingDownAt = time.Time{}, time.Time{}
	s.state.zeroUpAt, s.state.zeroDownAt = time.Time{}, time.Time{}
}

func (s *Service) connStaleWindowLocked() time.Duration {
	bg := s.background.Load()
	if onAndroid() {
		switch s.state.settings.Android.BatteryMode {
		case model.AndroidBatteryPerformance:
			if bg {
				return 4 * time.Second
			}
			return trafficStaleAfter
		case model.AndroidBatteryPowerSaver:
			if bg {
				return 10 * time.Second
			}
			return 4 * time.Second
		}
	}
	if bg {
		return connIntervalHidden + 2*time.Second
	}
	return trafficStaleAfter
}

func (s *Service) connsFreshLocked(now time.Time) bool {
	if s.state.lastConnsAt.IsZero() {
		return false
	}
	if now.IsZero() {
		return true
	}
	return elapsedSince(now, s.state.lastConnsAt) <= s.connStaleWindowLocked()
}

func missedHistorySlots(now, historyAt time.Time, carry time.Duration) (pad int, nextCarry time.Duration) {
	if now.IsZero() || historyAt.IsZero() {
		return 0, 0
	}
	raw := elapsedSince(now, historyAt)
	if raw < 1500*time.Millisecond {
		return 0, carry
	}
	total := raw + carry
	steps := int((total + 500*time.Millisecond) / time.Second)
	if steps < 2 {
		return 0, total - time.Second
	}
	if steps >= trafficHistory {
		return trafficHistory, 0
	}
	return steps - 1, total - time.Duration(steps)*time.Second
}

// maxElapsed returns elapsed time including OS suspend (which Go's monotonic
// clock excludes on Android/Darwin), falling back to monotonic time if the
// wall clock jumped backward.
func maxElapsed(mono, wall time.Duration) time.Duration {
	if wall > mono {
		return wall
	}
	if mono < 0 {
		return 0
	}
	return mono
}

// elapsedSince returns elapsed time between now and prev using maxElapsed.
func elapsedSince(now, prev time.Time) time.Duration {
	if prev.IsZero() {
		return 0
	}
	return maxElapsed(now.Sub(prev), now.Round(0).Sub(prev.Round(0)))
}

const historyWindow = trafficHistory * time.Second

func appendTimeRing(h []time.Time, v time.Time, n int) []time.Time {
	if len(h) == n {
		copy(h, h[1:])
		h[n-1] = v
		return h
	}
	h = append(h, v)
	if len(h) > n {
		copy(h, h[len(h)-n:])
		h = h[:n]
	}
	return h
}

// padTrafficGapLocked inserts zero slots only for genuinely missed seconds
// (raw elapsed >= 1.5s), collapses one synthetic gap zero when a buffered
// catch-up frame arrives shortly after (< 750ms), and carries signed error so
// sample positions stay aligned with elapsed wall time.
func (s *Service) padTrafficGapLocked(now time.Time) {
	if s.state.historyAt.IsZero() {
		s.state.histCarry = 0
		s.state.pendingGapZeros = 0
		return
	}
	raw := elapsedSince(now, s.state.historyAt)
	if raw < 750*time.Millisecond && s.state.pendingGapZeros > 0 && len(s.state.histAt) >= 2 {
		if n := len(s.state.histAt); s.state.histAt[n-2].IsZero() {
			lastUp, lastDown, lastAt := s.state.up[n-1], s.state.down[n-1], s.state.histAt[n-1]
			s.state.up = append(s.state.up[:n-2], lastUp)
			s.state.down = append(s.state.down[:n-2], lastDown)
			s.state.histAt = append(s.state.histAt[:n-2], lastAt)
			s.state.pendingGapZeros--
			s.state.histCarry += raw
			return
		}
	}
	pad, nextCarry := missedHistorySlots(now, s.state.historyAt, s.state.histCarry)
	s.state.histCarry = nextCarry
	if pad < 1 {
		if raw >= 750*time.Millisecond {
			s.state.pendingGapZeros = 0
		}
		return
	}
	if pad >= trafficHistory {
		s.state.pendingGapZeros = 0
	} else {
		s.state.pendingGapZeros = pad
	}
	for range pad {
		s.state.up = appendRing(s.state.up, 0, trafficHistory)
		s.state.down = appendRing(s.state.down, 0, trafficHistory)
		s.state.histAt = appendTimeRing(s.state.histAt, time.Time{}, trafficHistory)
	}
}

// expireHistoryLocked zeroes any ring slot whose sample timestamp is at least
// 60 elapsed seconds old, bumping histSeq and returning true if any non-zero
// value was expired.
func (s *Service) expireHistoryLocked(now time.Time) bool {
	if now.IsZero() {
		return false
	}
	expired := false
	n := min(len(s.state.histAt), len(s.state.up), len(s.state.down))
	for i := range n {
		at := s.state.histAt[i]
		if !at.IsZero() && elapsedSince(now, at) >= historyWindow {
			if s.state.up[i] != 0 || s.state.down[i] != 0 {
				s.state.up[i] = 0
				s.state.down[i] = 0
				expired = true
			}
			s.state.histAt[i] = time.Time{}
		}
	}
	if expired {
		s.state.histSeq++
	}
	return expired
}

func (s *Service) copyExpiredHistoryLocked(now time.Time) (up, down []int64) {
	gap, _ := missedHistorySlots(now, s.state.historyAt, s.state.histCarry)
	up = padHistoryCopy(s.state.up, gap)
	down = padHistoryCopy(s.state.down, gap)
	if !now.IsZero() && len(s.state.histAt) > 0 && gap < trafficHistory {
		histAt := padTimeHistoryCopy(s.state.histAt, gap)
		n := min(len(histAt), len(up), len(down))
		for i := range n {
			if !histAt[i].IsZero() && elapsedSince(now, histAt[i]) >= historyWindow {
				up[i] = 0
				down[i] = 0
			}
		}
	}
	return up, down
}

func padTimeHistoryCopy(src []time.Time, gap int) []time.Time {
	if gap < 1 || len(src) == 0 {
		return slices.Clone(src)
	}
	if gap >= trafficHistory {
		return make([]time.Time, trafficHistory)
	}
	out := slices.Clone(src)
	for range gap {
		out = appendTimeRing(out, time.Time{}, trafficHistory)
	}
	return out
}

func padHistoryCopy(src []int64, gap int) []int64 {
	if gap < 1 || len(src) == 0 {
		return slices.Clone(src)
	}
	if gap >= trafficHistory {
		return make([]int64, trafficHistory)
	}
	out := slices.Clone(src)
	for range gap {
		out = appendRing(out, 0, trafficHistory)
	}
	return out
}

func (s *Service) onTraffic(t controller.Traffic) {
	s.applyTraffic(0, false, t)
}

func (s *Service) onTrafficFor(gen uint64, t controller.Traffic) {
	s.applyTraffic(gen, true, t)
}

func (s *Service) applyTraffic(gen uint64, checkGen bool, t controller.Traffic) {
	var now time.Time
	if s.d.now != nil {
		now = s.d.now()
	}
	s.mu.Lock()
	if checkGen && s.trafficGen != gen {
		s.mu.Unlock()
		return
	}
	splitChanged := false
	if !now.IsZero() && !s.state.lastConnsAt.IsZero() && !s.connsFreshLocked(now) {
		s.state.innerUp, s.state.innerDown = 0, 0
		if s.state.st.ProxyUp != 0 || s.state.st.ProxyDown != 0 || s.state.st.DirectUp != 0 || s.state.st.DirectDown != 0 {
			s.state.st.ProxyUp, s.state.st.ProxyDown = 0, 0
			s.state.st.DirectUp, s.state.st.DirectDown = 0, 0
			splitChanged = true
		}
	}
	if t.Up == 0 {
		s.state.innerUp = 0
	}
	if t.Down == 0 {
		s.state.innerDown = 0
	}
	up, down := max(0, t.Up-s.state.innerUp), max(0, t.Down-s.state.innerDown) // chains count once (onConnections)
	prevUp, prevDown := s.state.st.Up, s.state.st.Down
	// /traffic is the authoritative 1Hz source for total speed: do not guess
	// non-zero proxy/direct attribution, only zero stale split rates when the
	// corresponding total direction actually drops to 0, or apply fresh
	// post-idle /connections split rates once that direction turns positive.
	if up == 0 {
		if s.state.st.ProxyUp != 0 || s.state.st.DirectUp != 0 {
			s.state.st.ProxyUp, s.state.st.DirectUp = 0, 0
			splitChanged = true
		}
		s.state.pendingProxyUp, s.state.pendingDirectUp = 0, 0
		s.state.pendingUpAt = time.Time{}
		if !now.IsZero() && (s.state.zeroUpAt.IsZero() || prevUp > 0) {
			s.state.zeroUpAt = now
		}
	} else if !s.state.pendingUpAt.IsZero() {
		if s.state.st.ProxyUp == 0 && s.state.st.DirectUp == 0 &&
			(now.IsZero() || elapsedSince(now, s.state.pendingUpAt) <= trafficStaleAfter) {
			s.state.st.ProxyUp, s.state.st.DirectUp = s.state.pendingProxyUp, s.state.pendingDirectUp
			splitChanged = s.state.st.ProxyUp != 0 || s.state.st.DirectUp != 0
		}
		s.state.pendingProxyUp, s.state.pendingDirectUp = 0, 0
		s.state.pendingUpAt = time.Time{}
	}
	if down == 0 {
		if s.state.st.ProxyDown != 0 || s.state.st.DirectDown != 0 {
			s.state.st.ProxyDown, s.state.st.DirectDown = 0, 0
			splitChanged = true
		}
		s.state.pendingProxyDown, s.state.pendingDirectDown = 0, 0
		s.state.pendingDownAt = time.Time{}
		if !now.IsZero() && (s.state.zeroDownAt.IsZero() || prevDown > 0) {
			s.state.zeroDownAt = now
		}
	} else if !s.state.pendingDownAt.IsZero() {
		if s.state.st.ProxyDown == 0 && s.state.st.DirectDown == 0 &&
			(now.IsZero() || elapsedSince(now, s.state.pendingDownAt) <= trafficStaleAfter) {
			s.state.st.ProxyDown, s.state.st.DirectDown = s.state.pendingProxyDown, s.state.pendingDirectDown
			splitChanged = splitChanged || s.state.st.ProxyDown != 0 || s.state.st.DirectDown != 0
		}
		s.state.pendingProxyDown, s.state.pendingDirectDown = 0, 0
		s.state.pendingDownAt = time.Time{}
	}
	idle := up == 0 && down == 0 && prevUp == 0 && prevDown == 0 &&
		!splitChanged &&
		s.state.st.ProxyUp == 0 && s.state.st.ProxyDown == 0 &&
		s.state.st.DirectUp == 0 && s.state.st.DirectDown == 0 &&
		len(s.state.up) >= trafficHistory && len(s.state.down) >= trafficHistory &&
		allZeroInt64(s.state.up) && allZeroInt64(s.state.down)
	if !now.IsZero() {
		s.padTrafficGapLocked(now)
		s.state.lastTrafficAt = now
		s.state.historyAt = now
		s.state.lastHistPad = 0
	}
	s.state.up = appendRing(s.state.up, up, trafficHistory)
	s.state.down = appendRing(s.state.down, down, trafficHistory)
	s.state.histAt = appendTimeRing(s.state.histAt, now, trafficHistory)
	if !now.IsZero() {
		s.expireHistoryLocked(now)
	}
	if !idle {
		s.state.histSeq++
	}
	s.state.st.Up, s.state.st.Down = up, down
	s.mu.Unlock()
	if !idle {
		if splitChanged {
			s.emitUI(TopicTraffic, TopicMetrics)
		} else {
			s.emitUI(TopicTraffic)
		}
		s.pushAndroidNotification(false)
	}
}

func allZeroInt64(s []int64) bool {
	for _, v := range s {
		if v != 0 {
			return false
		}
	}
	return true
}

func appendRing(h []int64, v int64, n int) []int64 {
	if len(h) == n {
		copy(h, h[1:])
		h[n-1] = v
		return h
	}
	h = append(h, v)
	if len(h) > n {
		copy(h, h[len(h)-n:])
		h = h[:n]
	}
	return h
}

func (s *Service) onMemory(m controller.Memory) {
	s.mu.Lock()
	changed := s.state.st.Memory != m.InUse
	s.state.st.Memory = m.InUse
	s.mu.Unlock()
	if changed {
		s.emitUI(TopicMetrics)
	}
}

// logLevel returns the lower-case level of a log line without allocating
// for the levels the core sends.
func logLevel(t string) string {
	switch t {
	case "info", "warning", "error", "debug", "silent":
		return t
	case "INFO", "Info":
		return "info"
	case "WARNING", "Warning":
		return "warning"
	case "ERROR", "Error":
		return "error"
	case "DEBUG", "Debug":
		return "debug"
	}
	return strings.ToLower(t)
}

func (s *Service) onLog(l controller.Log) {
	e := model.LogEntry{Time: s.d.now(), Level: logLevel(l.Type), Payload: l.Payload}
	s.mu.Lock()
	s.state.logs.Push(e)
	s.mu.Unlock()
	s.emitUI(TopicLogs)
}

func (s *Service) resetConnTracker() {
	s.connTrackMu.Lock()
	s.state.tracker = connTracker{}
	s.connTrackMu.Unlock()
	s.passive.reset()
}

func (s *Service) onConnections(c controller.Connections) {
	s.applyConnections(0, false, c)
}

func (s *Service) onConnectionsFor(gen uint64, c controller.Connections) {
	s.applyConnections(gen, true, c)
}

func (s *Service) applyConnections(gen uint64, checkGen bool, c controller.Connections) {
	now := s.d.now()
	if checkGen {
		s.mu.RLock()
		stale := s.connsGen != gen
		s.mu.RUnlock()
		if stale {
			return
		}
	}
	s.connTrackMu.Lock()
	if checkGen {
		s.mu.RLock()
		stale := s.connsGen != gen
		s.mu.RUnlock()
		if stale {
			s.connTrackMu.Unlock()
			return
		}
	}
	prevConnAt := s.state.tracker.prevAt
	active, closed, deltas := s.state.tracker.updateWithDeltas(c, now)
	s.connTrackMu.Unlock()
	s.mu.Lock()
	if checkGen && s.connsGen != gen {
		if s.streamCancel == nil {
			s.mu.Unlock()
			// Preserve byte deltas already consumed from connTracker even
			// during full core shutdown, without updating live speeds or UI.
			_ = s.stats.recordDeltas(active, deltas, now)
			return
		}
		// Stream was canceled right after updateWithDeltas consumed deltas:
		// keep active/closed membership and totals/stats accounting consistent
		// without publishing stale live speeds or updating lastConnsAt.
		var inTotUp, inTotDown int64
		activeCount := 0
		for i := range active {
			active[i].UpSpeed, active[i].DownSpeed = 0, 0
			if active[i].IsInner() || active[i].CaptureReturn {
				inTotUp += active[i].Upload
				inTotDown += active[i].Download
			}
			if !active[i].CaptureReturn {
				activeCount++
			}
		}
		s.setConnsLocked(active)
		for i := len(closed) - 1; i >= 0; i-- {
			s.state.closed.Push(closed[i])
		}
		for _, cn := range closed {
			if cn.IsInner() || cn.CaptureReturn {
				s.state.innerClosedUp += cn.Upload
				s.state.innerClosedDown += cn.Download
			}
		}
		s.state.st.Connections = activeCount
		s.state.st.TotalUp = max(0, c.UploadTotal-inTotUp-s.state.innerClosedUp)
		s.state.st.TotalDown = max(0, c.DownloadTotal-inTotDown-s.state.innerClosedDown)
		s.mu.Unlock()
		if changed := s.stats.recordDeltas(active, deltas, now); s.stats.shouldEmit(changed, now) {
			s.emitUI(TopicConns, TopicStats)
		} else {
			s.emitUI(TopicConns)
		}
		return
	}
	hadConns := len(s.state.conns) > 0
	s.setConnsLocked(active)
	for i := len(closed) - 1; i >= 0; i-- { // closed is newest first
		s.state.closed.Push(closed[i])
	}
	// A dialer-proxy hop (INNER, docs/chain-proxy.md §1) or a capture
	// return leg (lanflow-mitm-up, docs/capture.md §9) is a connection of
	// its own whose bytes the core counts once more in its totals and in
	// /traffic: they are taken out, so each flow counts once.
	var inUp, inDown, postInUp, postInDown, inTotUp, inTotDown int64
	var proxyUp, proxyDown, directUp, directDown int64
	var postProxyUp, postProxyDown, postDirectUp, postDirectDown int64
	activeCount := 0
	for i, cn := range active {
		isPostUp := s.state.zeroUpAt.IsZero() ||
			(!prevConnAt.IsZero() && prevConnAt.After(s.state.zeroUpAt)) ||
			(deltas[i].isNew && !cn.Start.IsZero() && cn.Start.After(s.state.zeroUpAt))
		isPostDown := s.state.zeroDownAt.IsZero() ||
			(!prevConnAt.IsZero() && prevConnAt.After(s.state.zeroDownAt)) ||
			(deltas[i].isNew && !cn.Start.IsZero() && cn.Start.After(s.state.zeroDownAt))
		if cn.IsInner() || cn.CaptureReturn {
			if !deltas[i].longGap {
				inUp, inDown = inUp+cn.UpSpeed, inDown+cn.DownSpeed
				if isPostUp {
					postInUp += cn.UpSpeed
				}
				if isPostDown {
					postInDown += cn.DownSpeed
				}
			}
			inTotUp, inTotDown = inTotUp+cn.Upload, inTotDown+cn.Download
		} else if !deltas[i].longGap {
			chains := cn.Chains
			if cn.CaptureLeg && len(cn.CaptureReturnChains) > 0 {
				chains = cn.CaptureReturnChains
			}
			switch {
			case isDirectChain(chains):
				directUp += cn.UpSpeed
				directDown += cn.DownSpeed
				if isPostUp {
					postDirectUp += cn.UpSpeed
				}
				if isPostDown {
					postDirectDown += cn.DownSpeed
				}
			case !isRejectChain(chains):
				proxyUp += cn.UpSpeed
				proxyDown += cn.DownSpeed
				if isPostUp {
					postProxyUp += cn.UpSpeed
				}
				if isPostDown {
					postProxyDown += cn.DownSpeed
				}
			}
		}
		if !cn.CaptureReturn {
			activeCount++
		}
	}
	for _, cn := range closed {
		if cn.IsInner() || cn.CaptureReturn {
			s.state.innerClosedUp += cn.Upload
			s.state.innerClosedDown += cn.Download
		}
	}
	prevConns, prevUp, prevDown, prevMem := s.state.st.Connections, s.state.st.TotalUp, s.state.st.TotalDown, s.state.st.Memory
	prevPUp, prevPDown, prevDUp, prevDDown := s.state.st.ProxyUp, s.state.st.ProxyDown, s.state.st.DirectUp, s.state.st.DirectDown
	prevTotUp, prevTotDown := s.state.st.Up, s.state.st.Down
	s.state.st.Connections = activeCount
	s.state.st.TotalUp = max(0, c.UploadTotal-inTotUp-s.state.innerClosedUp)
	s.state.st.TotalDown = max(0, c.DownloadTotal-inTotDown-s.state.innerClosedDown)
	s.state.lastConnsAt = now
	trafficFresh := s.trafficCancel != nil && !s.state.lastTrafficAt.IsZero() && elapsedSince(now, s.state.lastTrafficAt) <= trafficStaleAfter
	s.state.innerUp, s.state.innerDown = postInUp, postInDown
	if !s.state.zeroUpAt.IsZero() && (s.state.st.Up > 0 || !trafficFresh) && !prevConnAt.IsZero() && prevConnAt.After(s.state.zeroUpAt) {
		s.state.zeroUpAt = time.Time{}
	}
	if !s.state.zeroDownAt.IsZero() && (s.state.st.Down > 0 || !trafficFresh) && !prevConnAt.IsZero() && prevConnAt.After(s.state.zeroDownAt) {
		s.state.zeroDownAt = time.Time{}
	}
	if trafficFresh {
		// Keep authoritative zero /traffic directions cleared even when a
		// lagging /connections snapshot still reports pre-idle bytes, and
		// exclude pre-idle crossing windows even after /traffic resumes.
		if s.state.st.Up == 0 {
			if postProxyUp != 0 || postDirectUp != 0 {
				s.state.pendingProxyUp, s.state.pendingDirectUp = postProxyUp, postDirectUp
				s.state.pendingUpAt = now
			} else {
				s.state.pendingProxyUp, s.state.pendingDirectUp = 0, 0
				s.state.pendingUpAt = time.Time{}
			}
			proxyUp, directUp = 0, 0
		} else {
			s.state.pendingProxyUp, s.state.pendingDirectUp = 0, 0
			s.state.pendingUpAt = time.Time{}
			proxyUp, directUp = postProxyUp, postDirectUp
		}
		if s.state.st.Down == 0 {
			if postProxyDown != 0 || postDirectDown != 0 {
				s.state.pendingProxyDown, s.state.pendingDirectDown = postProxyDown, postDirectDown
				s.state.pendingDownAt = now
			} else {
				s.state.pendingProxyDown, s.state.pendingDirectDown = 0, 0
				s.state.pendingDownAt = time.Time{}
			}
			proxyDown, directDown = 0, 0
		} else {
			s.state.pendingProxyDown, s.state.pendingDirectDown = 0, 0
			s.state.pendingDownAt = time.Time{}
			proxyDown, directDown = postProxyDown, postDirectDown
		}
	} else {
		// Fallback to post-idle filtered connection rates when /traffic is
		// stopped, stalled/reconnecting, or has not yet delivered its first
		// sample, without letting pre-idle crossing windows resurrect old speeds.
		proxyUp, directUp = postProxyUp, postDirectUp
		proxyDown, directDown = postProxyDown, postDirectDown
		s.state.st.Up = proxyUp + directUp
		s.state.st.Down = proxyDown + directDown
		s.state.pendingProxyUp, s.state.pendingDirectUp = 0, 0
		s.state.pendingProxyDown, s.state.pendingDirectDown = 0, 0
		s.state.pendingUpAt, s.state.pendingDownAt = time.Time{}, time.Time{}
	}
	s.state.st.ProxyUp, s.state.st.ProxyDown = proxyUp, proxyDown
	s.state.st.DirectUp, s.state.st.DirectDown = directUp, directDown
	if c.Memory > 0 {
		s.state.st.Memory = c.Memory
	}
	histExpired := s.expireHistoryLocked(now)
	histAdvanced := false
	histPad, _ := missedHistorySlots(now, s.state.historyAt, s.state.histCarry)
	if histExpired {
		s.state.lastHistPad = histPad
	} else if (!allZeroInt64(s.state.up) || !allZeroInt64(s.state.down)) && histPad != s.state.lastHistPad {
		s.state.lastHistPad = histPad
		histAdvanced = true
	}
	liveSpeedChanged := s.state.st.Up != prevTotUp || s.state.st.Down != prevTotDown
	trafficChanged := liveSpeedChanged || histExpired || histAdvanced
	metricsChanged := s.state.st.Connections != prevConns ||
		s.state.st.TotalUp != prevUp || s.state.st.TotalDown != prevDown ||
		s.state.st.ProxyUp != prevPUp || s.state.st.ProxyDown != prevPDown ||
		s.state.st.DirectUp != prevDUp || s.state.st.DirectDown != prevDDown ||
		liveSpeedChanged ||
		s.state.st.Memory != prevMem
	s.mu.Unlock()
	switch {
	case metricsChanged && trafficChanged:
		s.emitUI(TopicConns, TopicMetrics, TopicTraffic)
	case trafficChanged:
		s.emitUI(TopicConns, TopicTraffic)
	case metricsChanged:
		s.emitUI(TopicConns, TopicMetrics)
	default:
		s.emitUI(TopicConns)
	}
	s.pushAndroidNotification(false)
	if changed := s.stats.recordDeltas(active, deltas, now); s.stats.shouldEmit(changed, now) {
		s.emitUI(TopicStats)
	}
	if s.autoDelay.enabled.Load() && len(closed) > 0 && s.running() {
		for _, node := range s.passive.observe(closed, now) {
			n := node
			s.goBackground(func() { s.healStalledNode(n) })
		}
	}
	if (hadConns || len(active) > 0) && !s.background.Load() {
		// Idle (no connections before or now): the routes only change with
		// the proxies, the mode or an exit, whose own paths rebuild them.
		// Out of sight nothing shows the routes (their speeds change with
		// nearly every frame): SetBackground rebuilds them on the way back.
		s.rebuildRoutes()
	}
}

// ClearLogs empties the log ring.
func (s *Service) ClearLogs() {
	s.mu.Lock()
	s.state.logs.Reset()
	s.mu.Unlock()
	s.em.emit(TopicLogs)
}

// ---- connection tracking ----

type connSample struct {
	up, down int64
	at       time.Time
	conn     model.Connection
	seenSeq  uint64
}

// connTracker turns successive connection snapshots into speeds and a list
// of connections that disappeared since the previous snapshot.
type connTracker struct {
	prev          map[string]connSample
	prevAt        time.Time
	seq           uint64
	captureChains map[string][]string // downstream conn ID → paired return chains
}

// connByteDelta carries the per-connection byte growth computed by connTracker
// so statsStore can skip maintaining a duplicate previous-bytes map.
type connByteDelta struct {
	du, dd  int64
	isNew   bool
	longGap bool // average spans >15s (keep on connection for switch protection, exclude from live totals/inner)
}

// update maps the snapshot to model connections (chains outermost first,
// speeds from the byte deltas) and returns the connections that were in
// the previous snapshot but not in this one, newest closed first.
func (t *connTracker) update(c controller.Connections, now time.Time) (active, closed []model.Connection) {
	active, closed, _ = t.updateWithDeltas(c, now)
	return active, closed
}

func (t *connTracker) updateWithDeltas(c controller.Connections, now time.Time) (active, closed []model.Connection, deltas []connByteDelta) {
	if t.prev == nil {
		t.prev = make(map[string]connSample, len(c.Connections))
	}
	t.seq++
	seq := t.seq
	prevAt := t.prevAt
	t.prevAt = now
	slept := !prevAt.IsZero() && elapsedSince(now, prevAt) > 15*time.Second
	active = make([]model.Connection, 0, len(c.Connections))
	deltas = make([]connByteDelta, 0, len(c.Connections))
	for _, rc := range c.Connections {
		m := toConnection(rc)
		d := connByteDelta{isNew: true}
		if p, ok := t.prev[rc.ID]; ok {
			d.isNew = false
			if rc.Upload > p.up {
				d.du = rc.Upload - p.up
			}
			if rc.Download > p.down {
				d.dd = rc.Download - p.down
			}
			// Keep suspend-inclusive average throughput for existing connections
			// so sustained transfers stay protected by ShouldCloseOnSwitch, but
			// mark long-gap averages so they are excluded from live aggregation.
			gap := elapsedSince(now, p.at)
			if gap > 15*time.Second {
				d.longGap = true
			}
			if dt := gap.Seconds(); dt > 0 {
				m.UpSpeed = int64(float64(d.du) / dt)
				m.DownSpeed = int64(float64(d.dd) / dt)
			}
		} else {
			if rc.Upload > 0 {
				d.du = rc.Upload
			}
			if rc.Download > 0 {
				d.dd = rc.Download
			}
			if !slept && (d.du > 0 || d.dd > 0) {
				if !prevAt.IsZero() {
					if win := elapsedSince(now, prevAt); win > 0 {
						// Floor the denominator at 1s so sub-second stream restarts
						// (e.g. foreground/background switches) do not amplify bursts.
						dt := max(win, time.Second)
						if !rc.Start.IsZero() && rc.Start.After(prevAt) && now.After(rc.Start) {
							dt = min(dt, max(elapsedSince(now, rc.Start), time.Second))
						}
						m.UpSpeed = int64(float64(d.du) / dt.Seconds())
						m.DownSpeed = int64(float64(d.dd) / dt.Seconds())
					}
				} else if !rc.Start.IsZero() {
					if age := elapsedSince(now, rc.Start); age > 0 && age <= 2*time.Second {
						dt := max(age, time.Second).Seconds()
						m.UpSpeed = int64(float64(d.du) / dt)
						m.DownSpeed = int64(float64(d.dd) / dt)
					}
				}
			}
		}
		t.prev[rc.ID] = connSample{up: rc.Upload, down: rc.Download, at: now, conn: m, seenSeq: seq}
		active = append(active, m)
		deltas = append(deltas, d)
	}
	for id, p := range t.prev {
		if p.seenSeq == seq {
			continue
		}
		delete(t.prev, id)
		cc := p.conn
		cc.UpSpeed, cc.DownSpeed = 0, 0
		cc.ClosedAt = now
		closed = append(closed, cc)
	}
	t.pairCaptureReturn(active, closed)
	return active, closed, deltas
}

// pairCaptureReturn matches capture return legs (lanflow-mitm-up) 1-to-1
// FIFO with their client-to-agent legs and attaches the real outbound
// chains to the client legs (docs/capture.md §9).
func (t *connTracker) pairCaptureReturn(active, closed []model.Connection) {
	var downs, rets []int
	for i, cn := range active {
		if !cn.CaptureLeg {
			continue
		}
		if cn.CaptureReturn {
			rets = append(rets, i)
		} else {
			downs = append(downs, i)
		}
	}
	if len(downs) == 0 && len(rets) == 0 && len(t.captureChains) == 0 {
		return
	}
	if t.captureChains == nil {
		t.captureChains = map[string][]string{}
	}
	byStart := func(a, b int) int {
		if d := active[a].Start.Compare(active[b].Start); d != 0 {
			return d
		}
		return strings.Compare(active[a].ID, active[b].ID)
	}
	slices.SortFunc(downs, byStart)
	slices.SortFunc(rets, byStart)

	used := make([]bool, len(rets))
	for _, di := range downs {
		d := &active[di]
		matched := false
		for rpos, ri := range rets {
			if used[rpos] {
				continue
			}
			r := active[ri]
			if !captureLegMatch(*d, r) {
				continue
			}
			used[rpos] = true
			matched = true
			d.CaptureReturnChains = slices.Clone(r.Chains)
			if d.DstIP == "" && r.DstIP != "" {
				d.DstIP = r.DstIP
			}
			if d.RemoteDestination == "" && r.RemoteDestination != "" {
				d.RemoteDestination = r.RemoteDestination
			}
			t.captureChains[d.ID] = slices.Clone(r.Chains)
			break
		}
		if !matched {
			if prev, ok := t.captureChains[d.ID]; ok {
				d.CaptureReturnChains = slices.Clone(prev)
			}
		}
	}
	for i := range closed {
		cc := &closed[i]
		if cc.CaptureLeg && !cc.CaptureReturn {
			if prev, ok := t.captureChains[cc.ID]; ok {
				cc.CaptureReturnChains = slices.Clone(prev)
			}
		}
		delete(t.captureChains, cc.ID)
	}
	for id := range t.captureChains {
		if _, ok := t.prev[id]; !ok {
			delete(t.captureChains, id)
		}
	}
}

func captureLegMatch(down, ret model.Connection) bool {
	if !down.Start.IsZero() && !ret.Start.IsZero() {
		if ret.Start.Before(down.Start.Add(-2*time.Second)) || ret.Start.After(down.Start.Add(5*time.Second)) {
			return false
		}
	}
	if strings.EqualFold(down.Host, ret.Host) {
		return true
	}
	dh, dp := splitHostPortStr(down.Host)
	rh, rp := splitHostPortStr(ret.Host)
	if dp != "" && dp != rp {
		return false
	}
	if ret.DstIP != "" && (down.DstIP == ret.DstIP || strings.EqualFold(dh, ret.DstIP)) {
		return true
	}
	return dh != "" && strings.EqualFold(dh, rh)
}

func splitHostPortStr(hp string) (string, string) {
	if strings.HasPrefix(hp, "[") {
		if end := strings.Index(hp, "]"); end >= 0 {
			port := ""
			if rest := hp[end+1:]; strings.HasPrefix(rest, ":") {
				port = rest[1:]
			}
			return hp[1:end], port
		}
	}
	if i := strings.LastIndex(hp, ":"); i > 0 && strings.Count(hp, ":") == 1 {
		return hp[:i], hp[i+1:]
	}
	return hp, ""
}

// toConnection maps a controller connection to the model (chains reversed).
func toConnection(rc controller.Connection) model.Connection {
	md := rc.Metadata
	host := md.Host
	if host == "" {
		host = md.SniffHost
	}
	if host == "" {
		host = md.DestinationIP
	}
	if md.DestinationPort != "" {
		host = joinHostPort(host, md.DestinationPort)
	}
	chains := make([]string, len(rc.Chains))
	ret := md.InboundName == profile.CaptureUpListener
	leg := ret
	for i, c := range rc.Chains {
		chains[len(rc.Chains)-1-i] = c
		leg = leg || strings.HasPrefix(c, profile.CaptureOutboundPrefix)
	}
	return model.Connection{
		ID:                rc.ID,
		Host:              host,
		DstIP:             md.DestinationIP,
		Network:           netLower(md.Network),
		Type:              md.Type,
		Process:           md.Process,
		ProcessPath:       md.ProcessPath,
		Rule:              rc.Rule,
		RulePayload:       rc.RulePayload,
		Chains:            chains,
		SourceIP:          md.SourceIP,
		SourcePort:        md.SourcePort,
		RemoteDestination: md.RemoteDestination,
		Upload:            rc.Upload,
		Download:          rc.Download,
		Start:             rc.Start,
		CaptureLeg:        leg,
		CaptureReturn:     ret,
	}
}

func netLower(s string) string {
	switch s {
	case "tcp", "TCP", "Tcp":
		return "tcp"
	case "udp", "UDP", "Udp":
		return "udp"
	case "":
		return ""
	}
	return strings.ToLower(s)
}

func joinHostPort(host, port string) string {
	if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
		return "[" + host + "]:" + port
	}
	return host + ":" + port
}

func isDirectChain(chains []string) bool {
	if len(chains) == 0 {
		return false
	}
	return chains[0] == "DIRECT" || chains[len(chains)-1] == "DIRECT"
}

func isRejectChain(chains []string) bool {
	if len(chains) == 0 {
		return false
	}
	first, last := chains[0], chains[len(chains)-1]
	return first == "REJECT" || first == "REJECT-DROP" || last == "REJECT" || last == "REJECT-DROP"
}

// CloseConnection closes one connection in the core.
func (s *Service) CloseConnection(id string) error {
	if !s.running() {
		return errCoreNotRunning
	}
	ctx, cancel := s.svcCtx(ctrlTimeout)
	defer cancel()
	if err := s.d.ctrl.CloseConnection(ctx, id); err != nil {
		return err
	}
	return nil
}

// CloseAllConnections closes every connection in the core. Those of a 检测
// run are among them, so it ends the runs: before, or the cut requests would
// count as failures of the sources, and again those that began meanwhile.
func (s *Service) CloseAllConnections() error {
	if !s.running() {
		return errCoreNotRunning
	}
	ctx, cancel := s.svcCtx(ctrlTimeout)
	defer cancel()
	cut := func() { s.endProbeRunsIf(endedByCut, func(*probeRun) bool { return true }) }
	cut()
	err := s.d.ctrl.CloseAllConnections(ctx)
	if err == nil {
		cut()
	}
	return err
}
