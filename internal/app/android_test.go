package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"iter"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"lanflow/internal/controller"
	"lanflow/internal/core"
	"lanflow/internal/model"
	"lanflow/internal/platform/atrust"
	"lanflow/internal/platform/tailscale"
	"lanflow/internal/platform/tunnel"
)

type fakeAndroidHost struct {
	mu          sync.Mutex
	appProxy    []tunnel.AppProxyOption
	notifs      []tunnel.NotificationStats
	extStates   []tunnel.ExternalState
	cmdCh       chan string
	apps        []model.InstalledApp
	icons       map[string][]byte
	iconCalls   int
	battery     model.AndroidBatteryStatus
	reqBatteryN int
	onRequest   func(*fakeAndroidHost)
	channels    model.AndroidChannels
}

func (f *fakeAndroidHost) ChannelsOff(context.Context) (model.AndroidChannels, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.channels, nil
}

func (f *fakeAndroidHost) SetAppProxy(opt tunnel.AppProxyOption) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.appProxy = append(f.appProxy, opt)
}

func (f *fakeAndroidHost) UpdateNotification(st tunnel.NotificationStats) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.notifs = append(f.notifs, st)
}

func (f *fakeAndroidHost) InstalledApps(context.Context) ([]model.InstalledApp, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]model.InstalledApp(nil), f.apps...), nil
}

func (f *fakeAndroidHost) AppIcon(_ context.Context, pkg string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.iconCalls++
	if f.icons == nil {
		return nil, nil
	}
	return append([]byte(nil), f.icons[pkg]...), nil
}

func (f *fakeAndroidHost) BatteryStatus(context.Context) (model.AndroidBatteryStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.battery, nil
}

func (f *fakeAndroidHost) RequestIgnoreBatteryOptimizations(context.Context) error {
	f.mu.Lock()
	f.reqBatteryN++
	fn := f.onRequest
	f.mu.Unlock()
	if fn != nil {
		fn(f)
	}
	return nil
}

func (f *fakeAndroidHost) Commands(ctx context.Context) iter.Seq2[string, error] {
	return func(yield func(string, error) bool) {
		f.mu.Lock()
		ch := f.cmdCh
		f.mu.Unlock()
		if ch == nil {
			<-ctx.Done()
			return
		}
		for {
			select {
			case <-ctx.Done():
				return
			case cmd, ok := <-ch:
				if !ok || !yield(cmd, nil) {
					return
				}
			}
		}
	}
}

func (f *fakeAndroidHost) UpdateExternalState(st tunnel.ExternalState) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.extStates = append(f.extStates, st)
}

func TestAndroidSettingsNormalization(t *testing.T) {
	s := defaultSettings()
	s.Android.AppProxyMode = "invalid-mode"
	s.Android.BatteryMode = "invalid-battery"
	s.Android.AppProxyPackages = []string{" com.example.b ", "", "com.example.a", "com.example.b", "   "}

	norm := normalizeSettings(s)
	if norm.Android.AppProxyMode != model.AndroidAppProxyAll {
		t.Fatalf("AppProxyMode = %q, want %q", norm.Android.AppProxyMode, model.AndroidAppProxyAll)
	}
	if norm.Android.BatteryMode != model.AndroidBatteryBalanced {
		t.Fatalf("BatteryMode = %q, want %q", norm.Android.BatteryMode, model.AndroidBatteryBalanced)
	}
	wantPkgs := []string{"com.example.b", "com.example.a"}
	if !slices.Equal(norm.Android.AppProxyPackages, wantPkgs) {
		t.Fatalf("AppProxyPackages = %v, want %v", norm.Android.AppProxyPackages, wantPkgs)
	}
}

func TestAndroidSplitSpeedAccounting(t *testing.T) {
	h := newHarness(t, nil)
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	h.s.d.now = func() time.Time { return now }

	// Seed baseline snapshot at t=0.
	h.s.onConnections(controller.Connections{
		UploadTotal:   100,
		DownloadTotal: 200,
		Connections: []controller.Connection{
			{ID: "p1", Upload: 100, Download: 100, Chains: []string{"JP-01", "Proxy"}},
			{ID: "d1", Upload: 50, Download: 100, Chains: []string{"DIRECT"}},
		},
	})

	// Advance clock by 2 seconds with +2000 up / +4000 down on proxy, +600 up / +1000 down on direct.
	now = now.Add(2 * time.Second)
	h.s.onConnections(controller.Connections{
		UploadTotal:   2700,
		DownloadTotal: 5200,
		Connections: []controller.Connection{
			{ID: "p1", Upload: 2100, Download: 4100, Chains: []string{"JP-01", "Proxy"}},
			{ID: "d1", Upload: 650, Download: 1100, Chains: []string{"DIRECT"}},
		},
	})

	st := h.s.Status()
	if st.ProxyUp != 1000 || st.ProxyDown != 2000 {
		t.Fatalf("proxy speeds = up:%d down:%d, want up:1000 down:2000", st.ProxyUp, st.ProxyDown)
	}
	if st.DirectUp != 300 || st.DirectDown != 500 {
		t.Fatalf("direct speeds = up:%d down:%d, want up:300 down:500", st.DirectUp, st.DirectDown)
	}
}

func TestAndroidHostAndVPNRestart(t *testing.T) {
	saved, savedAndroid := onPhone, onAndroid
	onPhone = func() bool { return true }
	onAndroid = func() bool { return true }
	t.Cleanup(func() { onPhone, onAndroid = saved, savedAndroid })

	h := newHarness(t, nil)
	ah := &fakeAndroidHost{
		apps: []model.InstalledApp{
			{Package: "com.android.chrome", Label: "Chrome"},
			{Package: "com.android.settings", Label: "Settings", System: true},
		},
		battery: model.AndroidBatteryStatus{Supported: true, IgnoringOptimizations: false},
		onRequest: func(f *fakeAndroidHost) {
			f.mu.Lock()
			f.battery.IgnoringOptimizations = true
			f.mu.Unlock()
		},
	}
	h.s.d.android = ah

	apps, err := h.s.InstalledApps()
	if err != nil || len(apps) != 2 {
		t.Fatalf("InstalledApps = %v, %v", apps, err)
	}

	var mu sync.Mutex
	sawStatus := false
	off := h.s.OnChange(func(tp Topic) {
		if tp == TopicStatus {
			mu.Lock()
			sawStatus = true
			mu.Unlock()
		}
	})
	defer off()

	if err := h.s.RequestBatteryUnrestricted(); err != nil {
		t.Fatal(err)
	}
	if !h.s.AndroidBatteryStatus().IgnoringOptimizations {
		t.Fatal("expected IgnoringOptimizations true after request")
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		ok := sawStatus
		mu.Unlock()
		if ok {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	if !sawStatus {
		mu.Unlock()
		t.Fatal("expected TopicStatus after battery status refresh")
	}
	mu.Unlock()

	// Start running core on simulated phone.
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.s.Shutdown)
	mgrStarts := func() int {
		h.mgr.mu.Lock()
		defer h.mgr.mu.Unlock()
		return h.mgr.starts
	}
	startsBefore := mgrStarts()

	// Updating notification/battery preferences only must NOT restart the VPN.
	cur := h.s.Settings()
	cur.Android.NotifySpeed = false
	cur.Android.BatteryMode = model.AndroidBatteryPowerSaver
	if err := h.s.UpdateSettings(h.s.Settings(), cur); err != nil {
		t.Fatal(err)
	}
	if got := mgrStarts(); got != startsBefore {
		t.Fatalf("core restarted on NotifySpeed/BatteryMode change: %d -> %d", startsBefore, got)
	}

	// Changing per-app proxy mode/packages/bypass/wakelock MUST update AndroidHost and restart the running VPN.
	next := h.s.Settings()
	next.Android.AppProxyMode = model.AndroidAppProxyAllowlist
	next.Android.AppProxyPackages = []string{"com.android.chrome"}
	next.Android.BypassSystemApps = true
	next.Android.WakeLock = true
	if err := h.s.UpdateSettings(h.s.Settings(), next); err != nil {
		t.Fatal(err)
	}
	if got := mgrStarts(); got <= startsBefore {
		t.Fatalf("expected VPN restart on per-app proxy change; starts stayed at %d", got)
	}
	ah.mu.Lock()
	lastOpt := ah.appProxy[len(ah.appProxy)-1]
	ah.mu.Unlock()
	if lastOpt.Mode != model.AndroidAppProxyAllowlist || !slices.Equal(lastOpt.Packages, []string{"com.android.chrome"}) ||
		!lastOpt.BypassSystemApps || !lastOpt.WakeLock {
		t.Fatalf("unexpected AppProxyOption: %+v", lastOpt)
	}

	// The WakeLock alone is applied to the running VPN, without a rebuild.
	startsBefore = mgrStarts()
	wl := h.s.Settings()
	wl.Android.WakeLock = false
	if err := h.s.UpdateSettings(h.s.Settings(), wl); err != nil {
		t.Fatal(err)
	}
	if got := mgrStarts(); got != startsBefore {
		t.Fatalf("core restarted on a WakeLock change: %d -> %d", startsBefore, got)
	}
	ah.mu.Lock()
	lastOpt = ah.appProxy[len(ah.appProxy)-1]
	ah.mu.Unlock()
	if lastOpt.WakeLock {
		t.Fatalf("WakeLock off not handed to the host: %+v", lastOpt)
	}
}

// The package list only matters to the VPN outside "all".
func TestAndroidVPNSettingsChanged(t *testing.T) {
	all := model.AndroidSettings{AppProxyMode: model.AndroidAppProxyAll}
	allPkgs := all
	allPkgs.AppProxyPackages = []string{"a"}
	block := model.AndroidSettings{AppProxyMode: model.AndroidAppProxyBlocklist}
	blockPkgs := block
	blockPkgs.AppProxyPackages = []string{"a"}
	wake := all
	wake.WakeLock = true
	for _, tc := range []struct {
		name      string
		old, next model.AndroidSettings
		want      bool
	}{
		{"packages under all", all, allPkgs, false},
		{"wake lock", all, wake, false},
		{"packages under blocklist", block, blockPkgs, true},
		{"mode", all, block, true},
		{"mode with packages", allPkgs, blockPkgs, true},
	} {
		if got := androidVPNSettingsChanged(tc.old, tc.next); got != tc.want {
			t.Errorf("%s: changed = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// NotifySpeed defaults to on, so off must survive a save and a load.
func TestAndroidNotifySpeedOffPersists(t *testing.T) {
	dir := t.TempDir()
	set := defaultSettings()
	if !set.Android.NotifySpeed {
		t.Fatal("NotifySpeed must default to on")
	}
	set.Android.NotifySpeed = false
	if err := saveSettings(dir, set); err != nil {
		t.Fatal(err)
	}
	got, err := loadSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.Android.NotifySpeed {
		t.Fatal("NotifySpeed off came back on after a reload")
	}
}

func TestAndroidNotificationThrottleAndBatteryIntervals(t *testing.T) {
	saved, savedAndroid := onPhone, onAndroid
	onPhone = func() bool { return true }
	onAndroid = func() bool { return true }
	t.Cleanup(func() { onPhone, onAndroid = saved, savedAndroid })

	h := newHarness(t, nil)
	// The service's goroutines read the clock while the test moves it.
	var now atomic.Value
	now.Store(time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC))
	h.s.d.now = func() time.Time { return now.Load().(time.Time) }
	advance := func(d time.Duration) { now.Store(now.Load().(time.Time).Add(d)) }

	ah := &fakeAndroidHost{}
	h.s.d.android = ah

	h.s.mu.Lock()
	h.s.state.st.Core = model.CoreRunning
	h.s.state.st.Mode = model.ModeRule
	h.s.state.st.ProxyUp = 1024
	h.s.state.st.ProxyDown = 4096
	h.s.state.st.DirectUp = 512
	h.s.state.st.DirectDown = 2048
	h.s.state.st.Connections = 3
	h.s.state.settings.Android.BatteryMode = model.AndroidBatteryPerformance
	h.s.mu.Unlock()

	if got := h.s.connInterval(); got != time.Second {
		t.Fatalf("performance fg interval = %v, want 1s", got)
	}
	h.s.SetBackground(true)
	if got := h.s.connInterval(); got != 2*time.Second {
		t.Fatalf("performance bg interval = %v, want 2s", got)
	}
	h.s.mu.Lock()
	h.s.state.settings.Android.BatteryMode = model.AndroidBatteryPowerSaver
	h.s.mu.Unlock()
	if got := h.s.connInterval(); got != 8*time.Second {
		t.Fatalf("powersaver bg interval = %v, want 8s", got)
	}
	h.s.SetBackground(false)
	if got := h.s.connInterval(); got != 2*time.Second {
		t.Fatalf("powersaver fg interval = %v, want 2s", got)
	}

	waitNotifCount := func(want int) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			ah.mu.Lock()
			n := len(ah.notifs)
			ah.mu.Unlock()
			if n >= want {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		ah.mu.Lock()
		n := len(ah.notifs)
		ah.mu.Unlock()
		t.Fatalf("got %d notifications, want >= %d", n, want)
	}

	// Forced push always sends immediately.
	h.s.pushAndroidNotification(true)
	waitNotifCount(1)

	// Unforced push within interval is throttled.
	advance(500 * time.Millisecond)
	h.s.pushAndroidNotification(false)
	time.Sleep(30 * time.Millisecond)
	ah.mu.Lock()
	if len(ah.notifs) != 1 {
		t.Fatalf("throttled notification count = %d, want 1", len(ah.notifs))
	}
	ah.mu.Unlock()

	// Advance past balanced/powersaver interval (4s) with a changed speed. In foreground, sends #2.
	advance(5 * time.Second)
	h.s.mu.Lock()
	h.s.state.st.ProxyDown = 8192
	h.s.mu.Unlock()
	h.s.pushAndroidNotification(false)
	waitNotifCount(2)

	// Unforced updates are suppressed in background when BatteryMode == powersaver.
	h.s.SetBackground(true)
	advance(10 * time.Second)
	h.s.pushAndroidNotification(false)
	time.Sleep(30 * time.Millisecond)
	ah.mu.Lock()
	if len(ah.notifs) != 2 {
		t.Fatalf("powersaver background unforced update sent (%d), want 2", len(ah.notifs))
	}
	last := ah.notifs[len(ah.notifs)-1]
	ah.mu.Unlock()
	if last.ProxyUp != 1024 || last.ProxyDown != 8192 || last.DirectUp != 512 || last.DirectDown != 2048 {
		t.Fatalf("unexpected notification payload: %+v", last)
	}
}

func TestAndroidAppPackagesRedactedInFeedback(t *testing.T) {
	s := defaultSettings()
	s.Android.AppProxyMode = model.AndroidAppProxyAllowlist
	s.Android.AppProxyPackages = []string{"com.secret.messenger", "org.example.bank"}
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	redacted := string(dropPrivateJSON(raw))
	if strings.Contains(redacted, "com.secret.messenger") || strings.Contains(redacted, "org.example.bank") {
		t.Fatalf("appProxyPackages leaked into redacted settings: %s", redacted)
	}
}

func TestAndroidAppIconCaching(t *testing.T) {
	h := newHarness(t, nil)
	pngHeader := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 1, 2, 3}
	ah := &fakeAndroidHost{
		icons: map[string][]byte{"com.android.chrome": pngHeader},
	}
	h.s.d.android = ah

	got1 := h.s.AppIcon("com.android.chrome")
	got2 := h.s.AppIcon("com.android.chrome")
	if !bytes.Equal(got1, pngHeader) || !bytes.Equal(got2, pngHeader) {
		t.Fatalf("AppIcon returned unexpected bytes: %v / %v", got1, got2)
	}
	ah.mu.Lock()
	calls := ah.iconCalls
	ah.mu.Unlock()
	if calls != 1 {
		t.Fatalf("expected 1 native AppIcon fetch after cache hit, got %d", calls)
	}
}

func TestPhoneDoesNotAutoStartCoreOnBootstrapOrFirstSub(t *testing.T) {
	saved, savedAndroid := onPhone, onAndroid
	onPhone = func() bool { return true }
	onAndroid = func() bool { return true }
	t.Cleanup(func() { onPhone, onAndroid = saved, savedAndroid })

	h := newHarness(t, nil)
	t.Cleanup(h.s.Shutdown)
	h.s.bootstrap()
	h.mgr.mu.Lock()
	starts := h.mgr.starts
	h.mgr.mu.Unlock()
	if starts != 0 || h.s.Status().Core != model.CoreStopped {
		t.Fatalf("bootstrap auto-started core on phone: starts=%d status=%v", starts, h.s.Status().Core)
	}

	cur, _ := h.store.Current()
	_ = h.store.SetCurrent("")
	if err := h.s.UseSubscription(cur.ID); err != nil {
		t.Fatal(err)
	}
	h.mgr.mu.Lock()
	startsAfterSub := h.mgr.starts
	h.mgr.mu.Unlock()
	if startsAfterSub != 0 || h.s.Status().Core != model.CoreStopped {
		t.Fatalf("UseSubscription auto-started core on phone: starts=%d status=%v", startsAfterSub, h.s.Status().Core)
	}
}

func TestAndroidNotificationStopDoesNotCrashOrRestart(t *testing.T) {
	savedPhone, savedAndroid := onPhone, onAndroid
	onPhone = func() bool { return true }
	onAndroid = func() bool { return true }
	t.Cleanup(func() { onPhone, onAndroid = savedPhone, savedAndroid })

	for _, tc := range []struct {
		name  string
		cause error
	}{
		{name: "user-stop", cause: core.ErrUserStop},
		{name: "vpn-revoked", cause: errors.Join(core.ErrVPNRevoked, errors.New("revoked by system"))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, nil)
			t.Cleanup(h.s.Shutdown)
			ah := &fakeAndroidHost{}
			h.s.d.android = ah

			if err := h.s.StartCore(); err != nil {
				t.Fatal(err)
			}
			h.s.mu.Lock()
			h.s.state.st.ProxyUp = 128
			h.s.state.st.ProxyDown = 256
			h.s.state.st.DirectUp = 64
			h.s.state.st.DirectDown = 512
			h.s.mu.Unlock()

			h.mgr.mu.Lock()
			startsBefore := h.mgr.starts
			h.mgr.mu.Unlock()

			// Simulate the VPN runner exiting with tc.cause.
			h.mgr.crash(tc.cause)
			h.s.handleCrash(tc.cause)

			st := h.s.Status()
			if st.Core != model.CoreStopped {
				t.Fatalf("Core = %v, want %v (CoreError=%q)", st.Core, model.CoreStopped, st.CoreError)
			}
			if st.CoreError != "" {
				t.Fatalf("CoreError = %q, want empty", st.CoreError)
			}
			if st.ProxyUp != 0 || st.ProxyDown != 0 || st.DirectUp != 0 || st.DirectDown != 0 {
				t.Fatalf("split speeds not cleared: %+v", st)
			}
			h.mgr.mu.Lock()
			startsAfter := h.mgr.starts
			h.mgr.mu.Unlock()
			if startsAfter != startsBefore {
				t.Fatalf("external stop triggered auto-restart: startsBefore=%d startsAfter=%d", startsBefore, startsAfter)
			}
			for _, n := range h.s.TakeNotices() {
				if n.Key == "conn" {
					t.Fatalf("unexpected crash notice after %s: %+v", tc.name, n)
				}
			}
			ah.mu.Lock()
			nExt := len(ah.extStates)
			var lastExt tunnel.ExternalState
			if nExt > 0 {
				lastExt = ah.extStates[nExt-1]
			}
			ah.mu.Unlock()
			if nExt == 0 || lastExt.Core != model.CoreStopped {
				t.Fatalf("expected external state CoreStopped, got n=%d last=%+v", nExt, lastExt)
			}
		})
	}

	// On iOS, too, the user who turns the VPN off is no crash.
	t.Run("ios", func(t *testing.T) {
		savedPhone, savedAndroid := onPhone, onAndroid
		onPhone = func() bool { return true }
		onAndroid = func() bool { return false }
		t.Cleanup(func() { onPhone, onAndroid = savedPhone, savedAndroid })

		h := newHarness(t, nil)
		t.Cleanup(h.s.Shutdown)
		h.s.d.android = nil
		if err := h.s.StartCore(); err != nil {
			t.Fatal(err)
		}
		h.mgr.crash(core.ErrUserStop)
		h.s.handleCrash(core.ErrUserStop)
		h.mgr.mu.Lock()
		starts := h.mgr.starts
		h.mgr.mu.Unlock()
		if starts != 1 {
			t.Fatalf("started again after the user's stop on iOS, starts=%d", starts)
		}
	})

	// Genuine core crash still triggers crash handling (auto-restart or CoreError).
	t.Run("real-crash-still-handled", func(t *testing.T) {
		h := newHarness(t, nil)
		t.Cleanup(h.s.Shutdown)
		if err := h.s.StartCore(); err != nil {
			t.Fatal(err)
		}
		h.mgr.crash(errors.New("Mihomo 内核意外退出（exit status 2）"))
		h.s.handleCrash(errors.New("Mihomo 内核意外退出（exit status 2）"))
		h.mgr.mu.Lock()
		starts := h.mgr.starts
		h.mgr.mu.Unlock()
		if starts < 2 {
			t.Fatalf("expected auto-restart on real crash, starts=%d", starts)
		}
	})
}

func TestAndroidExternalCommandsAndWidgetState(t *testing.T) {
	savedPhone, savedAndroid := onPhone, onAndroid
	onPhone = func() bool { return true }
	onAndroid = func() bool { return true }
	t.Cleanup(func() { onPhone, onAndroid = savedPhone, savedAndroid })

	h := newHarness(t, nil)
	t.Cleanup(h.s.Shutdown)
	ah := &fakeAndroidHost{}
	h.s.d.android = ah

	h.s.handleAndroidCommand("start")
	if st := h.s.Status(); st.Core != model.CoreRunning {
		t.Fatalf("after start command Core = %v, want Running", st.Core)
	}
	if got := h.s.Status().Mode; got != model.ModeRule {
		t.Fatalf("initial Mode = %v, want rule", got)
	}

	h.s.handleAndroidCommand("cycle_mode")
	if got := h.s.Status().Mode; got != model.ModeGlobal {
		t.Fatalf("after 1st cycle_mode Mode = %v, want global", got)
	}
	h.s.handleAndroidCommand("cycle_mode")
	if got := h.s.Status().Mode; got != model.ModeDirect {
		t.Fatalf("after 2nd cycle_mode Mode = %v, want direct", got)
	}
	h.s.handleAndroidCommand("cycle_mode")
	if got := h.s.Status().Mode; got != model.ModeRule {
		t.Fatalf("after 3rd cycle_mode Mode = %v, want rule", got)
	}

	set := h.s.Settings()
	set.Appearance = "dark"
	if err := h.s.SaveSettings(set); err != nil {
		t.Fatal(err)
	}

	h.s.handleAndroidCommand("stop")
	if st := h.s.Status(); st.Core != model.CoreStopped {
		t.Fatalf("after stop command Core = %v, want Stopped", st.Core)
	}

	h.s.handleAndroidCommand("toggle")
	if st := h.s.Status(); st.Core != model.CoreRunning {
		t.Fatalf("after toggle from stopped Core = %v, want Running", st.Core)
	}
	h.s.handleAndroidCommand("toggle")
	if st := h.s.Status(); st.Core != model.CoreStopped {
		t.Fatalf("after toggle from running Core = %v, want Stopped", st.Core)
	}

	set = h.s.Settings()
	set.Appearance = "light"
	if err := h.s.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	h.s.handleAndroidCommand("refresh_status")

	ah.mu.Lock()
	n := len(ah.extStates)
	var last tunnel.ExternalState
	if n > 0 {
		last = ah.extStates[n-1]
	}
	ah.mu.Unlock()
	if n == 0 || last.Core != model.CoreStopped || last.Appearance != "light" {
		t.Fatalf("last ExternalState = %+v (count=%d), want Stopped + light", last, n)
	}
}

type androidPowerCtrl struct {
	*fakeCtrl
	mu         sync.Mutex
	memActive  int
	memStarts  int
	trfActive  int
	logsActive int
	closeAllN  int
	flushDNSN  int
}

// conns reads the fake controller's open /connections streams, under its
// own lock (fakeCtrl.mu), not androidPowerCtrl.mu.
func (c *androidPowerCtrl) conns() int {
	c.fakeCtrl.mu.Lock()
	defer c.fakeCtrl.mu.Unlock()
	return c.fakeCtrl.connActive
}

func (c *androidPowerCtrl) CloseAllConnections(ctx context.Context) error {
	c.mu.Lock()
	c.closeAllN++
	c.mu.Unlock()
	return c.fakeCtrl.CloseAllConnections(ctx)
}

func (c *androidPowerCtrl) FlushDNSCache(ctx context.Context) error {
	c.mu.Lock()
	c.flushDNSN++
	c.mu.Unlock()
	return c.fakeCtrl.FlushDNSCache(ctx)
}

func (c *androidPowerCtrl) StreamMemory(ctx context.Context, fn func(controller.Memory)) error {
	c.mu.Lock()
	c.memActive++
	c.memStarts++
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.memActive--
		c.mu.Unlock()
	}()
	return c.fakeCtrl.StreamMemory(ctx, fn)
}

func (c *androidPowerCtrl) StreamTraffic(ctx context.Context, fn func(controller.Traffic)) error {
	c.mu.Lock()
	c.trfActive++
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.trfActive--
		c.mu.Unlock()
	}()
	return c.fakeCtrl.StreamTraffic(ctx, fn)
}

func (c *androidPowerCtrl) StreamLogs(ctx context.Context, level string, fn func(controller.Log)) error {
	c.mu.Lock()
	c.logsActive++
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.logsActive--
		c.mu.Unlock()
	}()
	return c.fakeCtrl.StreamLogs(ctx, level, fn)
}

func TestAndroidScreenOffPausesStreamsAndNotifications(t *testing.T) {
	savedPhone, savedAndroid := onPhone, onAndroid
	onPhone = func() bool { return true }
	onAndroid = func() bool { return true }
	t.Cleanup(func() { onPhone, onAndroid = savedPhone, savedAndroid })

	h := newHarness(t, nil)
	ctrl := &androidPowerCtrl{fakeCtrl: h.ctrl}
	h.s.d.ctrl = ctrl
	ah := &fakeAndroidHost{}
	h.s.d.android = ah

	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}

	waitCond := func(desc string, fn func() bool) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if fn() {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", desc)
	}

	waitCond("foreground streams active", func() bool {
		ctrl.mu.Lock()
		defer ctrl.mu.Unlock()
		return ctrl.trfActive == 1 && ctrl.logsActive == 1 && ctrl.conns() == 1
	})

	// Background + screen_off pauses /traffic, /logs, and /connections.
	h.s.SetBackground(true)
	h.s.handleAndroidCommand("screen_off")
	waitCond("streams paused on bg+screen_off", func() bool {
		ctrl.mu.Lock()
		defer ctrl.mu.Unlock()
		return ctrl.trfActive == 0 && ctrl.logsActive == 0 && ctrl.conns() == 0
	})

	ah.mu.Lock()
	notifsBefore := len(ah.notifs)
	extBefore := len(ah.extStates)
	ah.mu.Unlock()

	// Unforced notification and speed-only external state are suppressed while screen is off.
	h.s.mu.Lock()
	h.s.state.st.Up = 999
	h.s.state.st.Down = 888
	h.s.mu.Unlock()
	h.s.pushAndroidNotification(false)
	h.s.pushAndroidExternalState()
	time.Sleep(30 * time.Millisecond)
	ah.mu.Lock()
	if len(ah.notifs) != notifsBefore {
		t.Fatalf("unforced notification sent while screen off: got %d, want %d", len(ah.notifs), notifsBefore)
	}
	if len(ah.extStates) != extBefore {
		t.Fatalf("speed-only external state pushed while screen off: got %d, want %d", len(ah.extStates), extBefore)
	}
	ah.mu.Unlock()

	// screen_on in background resumes /connections and /traffic (unless Power Saver).
	h.s.handleAndroidCommand("screen_on")
	waitCond("connections and traffic resumed on screen_on", func() bool {
		ctrl.mu.Lock()
		defer ctrl.mu.Unlock()
		return ctrl.conns() == 1 && ctrl.trfActive == 1 && ctrl.logsActive == 0
	})
	waitCond("notification pushed on screen_on", func() bool {
		ah.mu.Lock()
		defer ah.mu.Unlock()
		return len(ah.notifs) > notifsBefore && len(ah.extStates) > extBefore
	})

	// Power Saver mode pauses /traffic while backgrounded even when screen is on,
	// clearing the live speed/chart notification once to title-only mode.
	h.s.mu.Lock()
	h.s.state.settings.Android.BatteryMode = model.AndroidBatteryPowerSaver
	h.s.mu.Unlock()
	h.s.reconcileStreams()
	waitCond("traffic paused in background powersaver", func() bool {
		ctrl.mu.Lock()
		defer ctrl.mu.Unlock()
		return ctrl.conns() == 1 && ctrl.trfActive == 0 && ctrl.logsActive == 0
	})
	waitCond("notification cleared to title-only in background powersaver", func() bool {
		ah.mu.Lock()
		defer ah.mu.Unlock()
		return len(ah.notifs) > 0 && !ah.notifs[len(ah.notifs)-1].ShowSpeed
	})

	// Verify screen_off clears stale inner-hop rates so resumed /traffic does
	// not subtract pre-sleep chained throughput.
	h.s.mu.Lock()
	h.s.state.innerUp, h.s.state.innerDown = 50000, 100000
	h.s.mu.Unlock()
	h.s.handleAndroidCommand("screen_off")
	h.s.mu.RLock()
	inUp, inDown := h.s.state.innerUp, h.s.state.innerDown
	h.s.mu.RUnlock()
	if inUp != 0 || inDown != 0 {
		t.Fatalf("screen_off left stale inner-hop rates: up=%d down=%d", inUp, inDown)
	}
	h.s.handleAndroidCommand("screen_on")

	// Foreground resumes /traffic and /logs too.
	h.s.SetBackground(false)
	waitCond("traffic and logs resumed on foreground", func() bool {
		ctrl.mu.Lock()
		defer ctrl.mu.Unlock()
		return ctrl.trfActive == 1 && ctrl.logsActive == 1
	})
}

func TestAndroidResumedDoesNotCloseConnectionsOrFlushDNS(t *testing.T) {
	savedPhone, savedAndroid := onPhone, onAndroid
	onPhone = func() bool { return true }
	onAndroid = func() bool { return true }
	t.Cleanup(func() { onPhone, onAndroid = savedPhone, savedAndroid })

	ctrl := &androidPowerCtrl{fakeCtrl: newFakeCtrl()}
	h := newHarness(t, nil)
	h.s.d.ctrl = ctrl
	ah := &fakeAndroidHost{}
	h.s.d.android = ah

	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	h.s.AndroidResumed()
	time.Sleep(50 * time.Millisecond)

	ctrl.mu.Lock()
	closedN, flushedN := ctrl.closeAllN, ctrl.flushDNSN
	ctrl.mu.Unlock()
	if closedN != 0 || flushedN != 0 {
		t.Fatalf("AndroidResumed closed/flushed: CloseAll=%d FlushDNS=%d", closedN, flushedN)
	}
}

func TestAndroidExternalStateDeduplication(t *testing.T) {
	h := newHarness(t, nil)
	ah := &fakeAndroidHost{}
	h.s.d.android = ah

	h.s.pushAndroidExternalState()
	h.s.pushAndroidExternalState()
	h.s.pushAndroidExternalState()

	ah.mu.Lock()
	n1 := len(ah.extStates)
	ah.mu.Unlock()
	if n1 != 1 {
		t.Fatalf("expected 1 UpdateExternalState for identical state, got %d", n1)
	}

	h.s.handleAndroidCommand("refresh_status")
	ah.mu.Lock()
	n2 := len(ah.extStates)
	ah.mu.Unlock()
	if n2 != 2 {
		t.Fatalf("expected refresh_status to force UpdateExternalState, got %d", n2)
	}
}

func TestAndroidSkipsMemoryStreamAndDesktopLoops(t *testing.T) {
	savedPhone, savedAndroid := onPhone, onAndroid
	onPhone = func() bool { return true }
	onAndroid = func() bool { return true }
	t.Cleanup(func() { onPhone, onAndroid = savedPhone, savedAndroid })

	ctrl := &androidPowerCtrl{fakeCtrl: newFakeCtrl()}
	h := newHarness(t, nil)
	h.s.d.ctrl = ctrl
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	ctrl.mu.Lock()
	memStarts := ctrl.memStarts
	ctrl.mu.Unlock()
	if memStarts != 0 {
		t.Fatalf("StreamMemory started %d times on Android, want 0", memStarts)
	}

	// Verify run() skips coexist & tailscale detectors on Android/phone.
	var vpnCalls, tsCalls atomic.Int32
	d := phoneDeps(deps{
		ctrl: ctrl, mgr: newFakeMgr(), core: &fakeCore{bin: "/fake/mihomo"},
		sys: &fakeSys{}, dns: &fakeDNS{}, helper: &fakeHelper{}, loc: &fakeLoc{}, store: newFakeStore(), prof: &fakeProf{},
		netinfo:    func(context.Context) (model.NetInfo, error) { return model.NetInfo{}, nil },
		httpDirect: func(time.Duration) *http.Client { return &http.Client{} },
		httpVia:    func(int, time.Duration) *http.Client { return &http.Client{} },
		freePort:   func() (int, error) { return 40001, nil },
		portInUse:  func(int, bool) bool { return false },
		vpnDetect:  func(context.Context, func(string) bool) atrust.Info { vpnCalls.Add(1); return atrust.Info{} },
		tsDetect:   func(context.Context, func(string) bool) tailscale.Info { tsCalls.Add(1); return tailscale.Info{} },
		now:        time.Now,
	}, nil)
	if d.vpnDetect != nil || d.tsDetect != nil {
		t.Fatal("phoneDeps did not clear desktop vpnDetect/tsDetect")
	}
	dir := t.TempDir()
	s, err := newServiceWith(Options{DataDir: dir, LogDir: dir, CacheDir: dir, ResourceDir: dir}, d)
	if err != nil {
		t.Fatal(err)
	}
	s.run()
	time.Sleep(20 * time.Millisecond)
	s.Shutdown()
	if vpnCalls.Load() != 0 || tsCalls.Load() != 0 {
		t.Fatalf("desktop detectors called on phone: vpn=%d ts=%d", vpnCalls.Load(), tsCalls.Load())
	}
}

func TestAndroidNotificationHistoryAndIdleNonBlocking(t *testing.T) {
	savedPhone, savedAndroid := onPhone, onAndroid
	onPhone = func() bool { return true }
	onAndroid = func() bool { return true }
	t.Cleanup(func() { onPhone, onAndroid = savedPhone, savedAndroid })

	h := newHarness(t, nil)
	var now atomic.Value
	base := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	now.Store(base)
	h.s.d.now = func() time.Time { return now.Load().(time.Time) }
	ah := &fakeAndroidHost{}
	h.s.d.android = ah

	h.s.mu.Lock()
	h.s.state.st.Core = model.CoreRunning
	h.s.state.st.Mode = model.ModeRule
	h.s.state.settings.Android.BatteryMode = model.AndroidBatteryBalanced
	h.s.state.settings.Android.NotifySpeed = true
	h.s.mu.Unlock()

	waitNotif := func(want int) tunnel.NotificationStats {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			ah.mu.Lock()
			n := len(ah.notifs)
			var last tunnel.NotificationStats
			if n > 0 {
				last = ah.notifs[n-1]
			}
			ah.mu.Unlock()
			if n >= want {
				return last
			}
			time.Sleep(5 * time.Millisecond)
		}
		ah.mu.Lock()
		n := len(ah.notifs)
		ah.mu.Unlock()
		t.Fatalf("got %d notifications, want >= %d", n, want)
		return tunnel.NotificationStats{}
	}

	// First forced push establishes baseline at 0 B/s.
	h.s.pushAndroidNotification(true)
	waitNotif(1)

	// Unchanged idle 0 B/s frame must be skipped without advancing lastNotify.
	now.Store(base.Add(200 * time.Millisecond))
	h.s.pushAndroidNotification(false)
	time.Sleep(25 * time.Millisecond)
	ah.mu.Lock()
	if len(ah.notifs) != 1 {
		ah.mu.Unlock()
		t.Fatalf("unchanged idle push should be skipped, got %d", len(ah.notifs))
	}
	ah.mu.Unlock()

	// Immediately after (>=150ms since initial baseline), non-zero /traffic wakes
	// notification without waiting for the 950ms throttle window.
	now.Store(base.Add(250 * time.Millisecond))
	h.s.onTraffic(controller.Traffic{Up: 512, Down: 4096})
	got := waitNotif(2)
	if got.Up != 512 || got.Down != 4096 {
		t.Fatalf("unexpected notification speeds: %+v", got)
	}
	if len(got.UpHistory) != 1 || got.UpHistory[0] != 512 || len(got.DownHistory) != 1 || got.DownHistory[0] != 4096 {
		t.Fatalf("unexpected notification history: up=%v down=%v", got.UpHistory, got.DownHistory)
	}

	// Balanced interval (950ms) accepts steady 1Hz /traffic ticks without skipping every other second.
	now.Store(base.Add(1250 * time.Millisecond))
	h.s.onTraffic(controller.Traffic{Up: 1024, Down: 8192})
	got2 := waitNotif(3)
	if got2.Down != 8192 || len(got2.DownHistory) != 2 || got2.DownHistory[1] != 8192 {
		t.Fatalf("1Hz tick dropped or missing history: %+v", got2)
	}

	// Duplicate /connections update at 970ms while history is active must not
	// consume the throttle window and drop a fresh 1000ms /traffic tick.
	now.Store(base.Add(2220 * time.Millisecond))
	h.s.pushAndroidNotification(false)
	time.Sleep(25 * time.Millisecond)
	now.Store(base.Add(2250 * time.Millisecond))
	h.s.onTraffic(controller.Traffic{Up: 2048, Down: 16384})
	gotFresh := waitNotif(4)
	if gotFresh.Down != 16384 {
		t.Fatalf("fresh /traffic tick dropped after duplicate snapshot: %+v", gotFresh)
	}

	// Authoritative zero /traffic rate must stay 0 in the notification even when
	// lagging split rates are still non-zero.
	h.s.mu.Lock()
	h.s.state.st.Up = 0
	h.s.state.st.Down = 0
	h.s.state.st.ProxyUp = 128
	h.s.state.st.ProxyDown = 1000
	h.s.mu.Unlock()
	now.Store(base.Add(3250 * time.Millisecond))
	h.s.pushAndroidNotification(true)
	gotZero := waitNotif(5)
	if gotZero.Up != 0 || gotZero.Down != 0 {
		t.Fatalf("authoritative zero replaced by split fallback: %+v", gotZero)
	}

	// When NotifySpeed is disabled, speed-only updates skip UpdateNotification
	// JNI calls while still keeping external widget state in sync.
	h.s.mu.Lock()
	h.s.state.settings.Android.NotifySpeed = false
	h.s.mu.Unlock()
	now.Store(base.Add(4300 * time.Millisecond))
	h.s.pushAndroidNotification(true)
	waitNotif(6)
	ah.mu.Lock()
	extBefore := len(ah.extStates)
	ah.mu.Unlock()

	now.Store(base.Add(5400 * time.Millisecond))
	h.s.onTraffic(controller.Traffic{Up: 2048, Down: 16384})
	time.Sleep(30 * time.Millisecond)
	ah.mu.Lock()
	notifAfter := len(ah.notifs)
	extAfter := len(ah.extStates)
	ah.mu.Unlock()
	if notifAfter != 6 {
		t.Fatalf("NotifySpeed=false sent extra UpdateNotification: got %d, want 6", notifAfter)
	}
	if extAfter <= extBefore {
		t.Fatalf("NotifySpeed=false skipped widget sync: before=%d after=%d", extBefore, extAfter)
	}

	// Temporary stopTrafficStream clears lastTrafficAt for freshness fallback
	// while preserving historyAt so pre-pause bursts expire after 60s.
	h.s.mu.Lock()
	h.s.state.settings.Android.NotifySpeed = true
	savedHistoryAt := h.s.state.historyAt
	h.s.mu.Unlock()
	h.s.stopTrafficStream()
	h.s.mu.Lock()
	if !h.s.state.lastTrafficAt.IsZero() {
		h.s.mu.Unlock()
		t.Fatalf("stopTrafficStream did not clear lastTrafficAt")
	}
	if !h.s.state.historyAt.Equal(savedHistoryAt) {
		h.s.mu.Unlock()
		t.Fatalf("stopTrafficStream cleared historyAt: %v -> %v", savedHistoryAt, h.s.state.historyAt)
	}
	h.s.mu.Unlock()
	now.Store(savedHistoryAt.Add(85 * time.Second))
	_, downUI := h.s.TrafficHistory()
	for _, v := range downUI {
		if v != 0 {
			t.Fatalf("stale burst remained in expired TrafficHistory: %v", downUI)
		}
	}
	h.s.pushAndroidNotification(true)
	gotExp := waitNotif(7)
	if gotExp.Up != 0 || gotExp.Down != 0 || gotExp.ProxyUp != 0 || gotExp.ProxyDown != 0 || gotExp.DirectUp != 0 || gotExp.DirectDown != 0 {
		t.Fatalf("stale speeds remained in expired notification: %+v", gotExp)
	}
	for _, v := range gotExp.DownHistory {
		if v != 0 {
			t.Fatalf("stale burst remained in expired notification chart: %v", gotExp.DownHistory)
		}
	}

	// Active -> 0 transition also fast-paths within <4s (>=150ms) even in
	// Power Saver mode while foregrounded.
	h.s.mu.Lock()
	h.s.state.settings.Android.BatteryMode = model.AndroidBatteryPowerSaver
	h.s.mu.Unlock()
	activeAt := savedHistoryAt.Add(90 * time.Second)
	now.Store(activeAt)
	h.s.onTraffic(controller.Traffic{Up: 256, Down: 2048})
	gotActive := waitNotif(8)
	if gotActive.Down != 2048 {
		t.Fatalf("expected active notification before zero-edge check: %+v", gotActive)
	}
	now.Store(activeAt.Add(300 * time.Millisecond))
	h.s.onTraffic(controller.Traffic{Up: 0, Down: 0})
	gotIdle := waitNotif(9)
	if gotIdle.Up != 0 || gotIdle.Down != 0 {
		t.Fatalf("active -> 0 transition was throttled instead of fast-pathing: %+v", gotIdle)
	}

	// After 60s of all-zero idle frames, neither onTraffic(0) nor an intervening
	// /connections callback should bump histSeq or consume the throttle window.
	h.s.mu.Lock()
	h.s.state.settings.Android.BatteryMode = model.AndroidBatteryBalanced
	h.s.mu.Unlock()
	idleAt := activeAt.Add(65 * time.Second)
	now.Store(idleAt)
	h.s.onTraffic(controller.Traffic{Up: 0, Down: 0})
	waitNotif(10)
	now.Store(idleAt.Add(50 * time.Millisecond))
	h.s.onConnections(controller.Connections{})
	time.Sleep(25 * time.Millisecond)
	now.Store(idleAt.Add(150 * time.Millisecond))
	h.s.onTraffic(controller.Traffic{Up: 0, Down: 0})
	time.Sleep(25 * time.Millisecond)
	now.Store(idleAt.Add(250 * time.Millisecond))
	h.s.onTraffic(controller.Traffic{Up: 128, Down: 4096})
	gotWake := waitNotif(11)
	if gotWake.Down != 4096 {
		t.Fatalf("nonzero /traffic dropped after unchanged idle frames: %+v", gotWake)
	}
}

func TestAndroidNotificationSplitEdgeAndIndependentExpiry(t *testing.T) {
	savedPhone, savedAndroid := onPhone, onAndroid
	onPhone = func() bool { return true }
	onAndroid = func() bool { return true }
	t.Cleanup(func() { onPhone, onAndroid = savedPhone, savedAndroid })

	h := newHarness(t, nil)
	var now atomic.Value
	base := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	now.Store(base)
	h.s.d.now = func() time.Time { return now.Load().(time.Time) }
	ah := &fakeAndroidHost{}
	h.s.d.android = ah

	h.s.mu.Lock()
	h.s.state.st.Core = model.CoreRunning
	h.s.state.st.Mode = model.ModeRule
	h.s.state.settings.Android.BatteryMode = model.AndroidBatteryBalanced
	h.s.state.settings.Android.NotifySpeed = true
	h.s.trafficCancel = func() {}
	h.s.mu.Unlock()

	waitNotif := func(want int) tunnel.NotificationStats {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			ah.mu.Lock()
			n := len(ah.notifs)
			var last tunnel.NotificationStats
			if n > 0 {
				last = ah.notifs[n-1]
			}
			ah.mu.Unlock()
			if n >= want {
				return last
			}
			time.Sleep(5 * time.Millisecond)
		}
		ah.mu.Lock()
		n := len(ah.notifs)
		ah.mu.Unlock()
		t.Fatalf("got %d notifications, want >= %d", n, want)
		return tunnel.NotificationStats{}
	}

	// /traffic reports burst first with zero splits.
	h.s.onTraffic(controller.Traffic{Down: 300000})
	first := waitNotif(1)
	if first.Down != 300000 || first.DirectDown != 0 {
		t.Fatalf("unexpected initial notification: %+v", first)
	}

	// 30ms later (tight phase offset < 150ms), /connections supplies direct attribution -> splitEdge lets it through.
	now.Store(base.Add(30 * time.Millisecond))
	h.s.onConnections(controller.Connections{
		Connections: []controller.Connection{
			{ID: "d1", Download: 93750, Start: base, Chains: []string{"DIRECT"}},
		},
	})
	second := waitNotif(2)
	if second.Down != 300000 || second.DirectDown != 93750 {
		t.Fatalf("newly measured split rate dropped by throttle: %+v", second)
	}

	// 30s later, /traffic is fresh (1000 B/s) while /connections stalled ->
	// split rates expire independently without discarding the fresh total.
	now.Store(base.Add(30 * time.Second))
	h.s.onTraffic(controller.Traffic{Down: 1000})
	third := waitNotif(3)
	if third.Down != 1000 || third.DirectDown != 0 || third.ProxyDown != 0 {
		t.Fatalf("stale split rates kept alongside fresh /traffic total: %+v", third)
	}

	// Sustained download split active while a 1s upload starts: upload split
	// attribution arriving 30ms after /traffic must bypass throttle independently.
	tUp := base.Add(35 * time.Second)
	now.Store(tUp.Add(-time.Second))
	h.s.onConnections(controller.Connections{
		Connections: []controller.Connection{
			{ID: "d1", Download: 998000, Start: base, Chains: []string{"DIRECT"}},
		},
	})
	now.Store(tUp)
	h.s.onConnections(controller.Connections{
		Connections: []controller.Connection{
			{ID: "d1", Download: 1000000, Start: base, Chains: []string{"DIRECT"}},
		},
	})
	h.s.onTraffic(controller.Traffic{Up: 2048, Down: 50000})
	notifyIdle := func() bool {
		h.s.mu.RLock()
		defer h.s.mu.RUnlock()
		return !h.s.notifyBusy && !h.s.notifyAgain
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		ah.mu.Lock()
		n := len(ah.notifs)
		ok := n > 0 && ah.notifs[n-1].Up == 2048 && ah.notifs[n-1].DirectDown > 0 && notifyIdle()
		ah.mu.Unlock()
		if ok {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	ah.mu.Lock()
	if n := len(ah.notifs); n == 0 || ah.notifs[n-1].Up != 2048 || ah.notifs[n-1].DirectDown <= 0 {
		ah.mu.Unlock()
		t.Fatalf("did not reach baseline with Up=2048 and DirectDown>0 before upload split check")
	}
	beforeUpSplit := len(ah.notifs)
	ah.mu.Unlock()

	now.Store(tUp.Add(30 * time.Millisecond))
	h.s.onConnections(controller.Connections{
		Connections: []controller.Connection{
			{ID: "d1", Download: 1001500, Start: base, Chains: []string{"DIRECT"}},
			{ID: "u1", Upload: 2048, Start: tUp, Chains: []string{"DIRECT"}},
		},
	})
	gotUpSplit := waitNotif(beforeUpSplit + 1)
	if gotUpSplit.DirectUp != 2048 {
		t.Fatalf("upload split edge suppressed while download split active: %+v", gotUpSplit)
	}

	// When /traffic is stale (>3s) but /connections is fresh and empty,
	// notification replaces expired /traffic total with 0 instead of stale bytes.
	tStale := base.Add(45 * time.Second)
	now.Store(tStale)
	h.s.onTraffic(controller.Traffic{Down: 100000})
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		ah.mu.Lock()
		n := len(ah.notifs)
		ok := n > 0 && ah.notifs[n-1].Down == 100000 && notifyIdle()
		ah.mu.Unlock()
		if ok {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	now.Store(tStale.Add(2 * time.Second))
	h.s.onConnections(controller.Connections{})
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if notifyIdle() {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	now.Store(tStale.Add(4 * time.Second))
	h.s.pushAndroidNotification(true)
	deadline = time.Now().Add(2 * time.Second)
	var gotReplaced tunnel.NotificationStats
	matched := false
	for time.Now().Before(deadline) {
		ah.mu.Lock()
		if n := len(ah.notifs); n > 0 {
			gotReplaced = ah.notifs[n-1]
			if gotReplaced.Down == 0 && gotReplaced.Up == 0 {
				matched = true
			}
		}
		ah.mu.Unlock()
		if matched {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !matched {
		t.Fatalf("expired /traffic total not replaced by fresh empty /connections: %+v", gotReplaced)
	}

	// Split-only update arriving shortly before the next 1Hz /traffic tick must
	// not starve the fresh /traffic tick via the shared throttle timestamp.
	tCad := base.Add(55 * time.Second)
	now.Store(tCad)
	h.s.onTraffic(controller.Traffic{Down: 2000})
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		ah.mu.Lock()
		n := len(ah.notifs)
		ok := n > 0 && ah.notifs[n-1].Down == 2000 && notifyIdle()
		ah.mu.Unlock()
		if ok {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	// Changed split arrives at 970ms (after 950ms throttle).
	now.Store(tCad.Add(970 * time.Millisecond))
	h.s.mu.Lock()
	h.s.state.st.ProxyDown = 500
	h.s.state.st.DirectDown = 1500
	h.s.mu.Unlock()
	h.s.pushAndroidNotification(false)
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		ah.mu.Lock()
		n := len(ah.notifs)
		ok := n > 0 && ah.notifs[n-1].DirectDown == 1500 && notifyIdle()
		ah.mu.Unlock()
		if ok {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	// Fresh 1Hz /traffic tick arrives 30ms later (1000ms after lastTrafficNotify).
	now.Store(tCad.Add(time.Second))
	h.s.onTraffic(controller.Traffic{Down: 3333})
	deadline = time.Now().Add(2 * time.Second)
	gotCad := tunnel.NotificationStats{}
	matched = false
	for time.Now().Before(deadline) {
		ah.mu.Lock()
		if n := len(ah.notifs); n > 0 {
			gotCad = ah.notifs[n-1]
			if gotCad.Down == 3333 {
				matched = true
			}
		}
		ah.mu.Unlock()
		if matched {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !matched {
		t.Fatalf("split-only update starved next 1Hz /traffic tick: %+v", gotCad)
	}
}
