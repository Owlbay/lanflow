package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"lanflow/internal/core"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/platform/sysdns"
	"lanflow/internal/platform/sysproxy"
	"lanflow/internal/profile"
	"lanflow/internal/syncfile"
)

// Every notice with an end, raised and withdrawn the way it happens.

// testClock is a clock that moves only when told to.
type testClock struct {
	mu sync.Mutex
	at time.Time
}

func fakeClock(h *harness) *testClock {
	c := &testClock{at: time.Now()}
	h.s.d.now = c.now
	return c
}

func (c *testClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *testClock) pass(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
}

// stands waits until the notice of ev stands and returns it as it was taken.
func stands(t *testing.T, h *harness, ev EventID) Notice {
	t.Helper()
	if !waitFor(func() bool { _, ok := h.s.standing(ev); return ok }) {
		t.Fatalf("%s was not raised; status %+v", ev, h.s.Status())
	}
	n, _ := h.s.standing(ev)
	for _, m := range h.s.TakeNotices() {
		if m.Same(n) && !m.Resolved {
			return n
		}
	}
	t.Fatalf("%s stands but was not handed out", ev)
	return n
}

// withdrawn waits until the notice of ev is withdrawn, and everyone told.
func withdrawn(t *testing.T, h *harness, ev EventID) {
	t.Helper()
	if !waitFor(func() bool { _, ok := h.s.standing(ev); return !ok }) {
		t.Fatalf("%s still stands; status %+v", ev, h.s.Status())
	}
	for _, m := range h.s.TakeNotices() {
		if m.Event == ev && m.Resolved {
			return
		}
	}
	t.Fatalf("%s was dropped without a withdrawal", ev)
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func save(t *testing.T, h *harness, edit func(*model.Settings)) {
	t.Helper()
	set := h.s.Settings()
	edit(&set)
	must(t, h.s.SaveSettings(set))
}

// asPhone makes the process one on a phone for the test.
func asPhone(t *testing.T) {
	t.Helper()
	phone, android := onPhone, onAndroid
	onPhone, onAndroid = func() bool { return true }, func() bool { return false }
	t.Cleanup(func() { onPhone, onAndroid = phone, android })
}

// crash makes the running core exit, the next start failing when stay is set.
func crash(h *harness, stay bool, cause error) {
	if stay {
		setStartErr(h, errors.New("no such file"))
	}
	setMgrRunning(h, false)
	h.s.handleCrash(cause)
	setStartErr(h, nil)
}

// refusingSys is a system proxy that cannot be set while no is.
type refusingSys struct {
	sysProxy
	no atomic.Bool
}

func (f *refusingSys) Set(host string, port int, bypass []string) error {
	if f.no.Load() {
		return errors.New("permission denied")
	}
	return f.sysProxy.Set(host, port, bypass)
}

// refusingDNS is a system DNS that cannot be set, or not be restored.
type refusingDNS struct {
	sysDNS
	set, restore atomic.Bool
}

func (f *refusingDNS) Set(saved sysdns.Saved, servers []string) error {
	if f.set.Load() {
		return errors.New("permission denied")
	}
	return f.sysDNS.Set(saved, servers)
}

func (f *refusingDNS) Restore(s sysdns.Saved, ours []string) error {
	if f.restore.Load() {
		return errors.New("permission denied")
	}
	return f.sysDNS.Restore(s, ours)
}

var errExit = errors.New("exit status 2")

const tsLog = "[Tailscale](LANFLOW-TAILSCALE) "

// settledCases has a case for every row of the table that ends and that
// something raises (TestNoticesSettle).
var settledCases = map[EventID]func(t *testing.T){
	EvAuthNeeded: func(t *testing.T) {
		h, f := permHarness(t, perm.NotAsked)
		if err := h.s.Authorize(OnSchedule, perm.Keychain, Work{}); !errors.Is(err, ErrAuthNeeded) {
			t.Fatalf("err = %v", err)
		}
		if n := stands(t, h, EvAuthNeeded); n.System {
			t.Fatalf("a system notification: %+v", n)
		}
		h.s.recheckPermissions()
		if _, ok := h.s.standing(EvAuthNeeded); !ok {
			t.Fatal("withdrawn before it was given")
		}
		f.Set(perm.Keychain, perm.Allowed)
		h.s.SetBackground(true) // to the system settings
		h.s.SetBackground(false)
		withdrawn(t, h, EvAuthNeeded)
	},
	EvConnRestarting: func(t *testing.T) {
		h := newHarness(t, nil)
		h.s.crashDelayFirst, h.s.crashBase = true, 50*time.Millisecond
		must(t, h.s.StartCore())
		crash(h, false, errExit)
		stands(t, h, EvConnRestarting)
		withdrawn(t, h, EvConnRestarting)
		if st := h.s.Status().Core; st != model.CoreRunning {
			t.Fatalf("withdrawn while the core is %s", st)
		}
		// Withdrawn as well when the restart fails.
		h.s.crashDelayFirst = false
		must(t, h.s.StopCore())
		must(t, h.s.StartCore())
		h.s.TakeNotices()
		crash(h, true, errExit)
		stands(t, h, EvConnDown)
		if n, ok := h.s.standing(EvConnRestarting); ok {
			t.Fatalf("still said to be reconnecting: %+v", n)
		}
	},
	EvConnUnstable: func(t *testing.T) {
		h := newHarness(t, nil)
		clock := fakeClock(h)
		h.s.crashBase, h.s.crashMax = time.Millisecond, time.Millisecond
		must(t, h.s.StartCore())
		for i := range unstableAfter {
			if _, ok := h.s.standing(EvConnUnstable); ok {
				t.Fatalf("told after %d interruptions", i)
			}
			clock.pass(time.Minute)
			crash(h, false, errExit)
			if !waitFor(func() bool { return mgrStarts(h) == i+2 && h.s.running() }) {
				t.Fatalf("crash %d: not restarted", i+1)
			}
		}
		if n := stands(t, h, EvConnUnstable); !n.System || !strings.Contains(n.Detail, "3") {
			t.Fatalf("notice %+v", n)
		}
		clock.pass(unstableWithin - time.Minute)
		h.s.settleCalm()
		if _, ok := h.s.standing(EvConnUnstable); !ok {
			t.Fatal("withdrawn within the hour")
		}
		clock.pass(2 * time.Minute)
		h.s.settleCalm()
		withdrawn(t, h, EvConnUnstable)
	},
	EvConnDown: func(t *testing.T) {
		h := newHarness(t, nil)
		must(t, h.s.SetSystemProxy(true))
		crash(h, true, errors.New("exit status 2，最近日志：\nlevel=fatal msg=secret"))
		n := stands(t, h, EvConnDown)
		if n.Title != "连接已中断" || !strings.Contains(n.Detail, "系统代理已关闭，网络恢复直连。") {
			t.Fatalf("notice %+v", n)
		}
		if strings.Contains(n.Detail+n.Raw, "level=") || n.Raw == "" {
			t.Fatalf("the core's log is in the notice: %+v", n)
		}
		must(t, h.s.StartCore())
		withdrawn(t, h, EvConnDown)
	},
	EvConnStuck: func(t *testing.T) {
		h := newHarness(t, nil)
		sys := &stuckSys{sysProxy: h.s.d.sys}
		h.s.d.sys = sys
		must(t, h.s.SetSystemProxy(true))
		sys.stuck.Store(true)
		crash(h, true, errExit)
		if n := stands(t, h, EvConnStuck); !strings.Contains(n.Raw, errStuck.Error()) || !strings.Contains(n.Raw, errExit.Error()) {
			t.Fatalf("why it could not be turned off, and why the core went: %+v", n)
		}
		sys.stuck.Store(false)
		must(t, h.s.SetSystemProxy(false)) // 重试关闭
		withdrawn(t, h, EvConnStuck)
	},
	EvVPNDown: func(t *testing.T) {
		asPhone(t)
		h := newHarness(t, nil)
		must(t, h.s.StartCore())
		crash(h, true, errExit)
		if n := stands(t, h, EvVPNDown); strings.Contains(n.Title+n.Detail, "系统代理") {
			t.Fatalf("a phone has no system proxy: %+v", n)
		}
		must(t, h.s.StartCore())
		withdrawn(t, h, EvVPNDown)
	},
	EvVPNTaken: func(t *testing.T) {
		asPhone(t)
		h := newHarness(t, nil)
		must(t, h.s.StartCore())
		starts := mgrStarts(h)
		crash(h, false, fmt.Errorf("stopped: %w", core.ErrVPNTaken))
		stands(t, h, EvVPNTaken)
		if mgrStarts(h) != starts {
			t.Fatal("the VPN was taken back from the other app")
		}
		must(t, h.s.StartCore())
		withdrawn(t, h, EvVPNTaken)
	},
	EvHelperSilent: func(t *testing.T) {
		old := helperRecoverEvery
		helperRecoverEvery = 20 * time.Millisecond
		t.Cleanup(func() { helperRecoverEvery = old })
		h := newHarness(t, nil)
		must(t, h.s.SetSystemProxy(true))
		h.stray.mu.Lock()
		h.stray.fail = 3
		h.stray.mu.Unlock()
		crash(h, false, fmt.Errorf("权限组件无响应，%w: i/o timeout", core.ErrStateUnknown))
		if n := stands(t, h, EvHelperSilent); !strings.Contains(n.Detail, "系统代理已关闭。") {
			t.Fatalf("notice %+v", n)
		}
		withdrawn(t, h, EvHelperSilent)
	},
	EvHelperReinstall: func(t *testing.T) {
		for _, off := range []bool{false, true} {
			h := newHarness(t, func(h *harness) { h.helper.installed = true })
			h.s.refreshHelper()
			must(t, h.s.SetTUN(true))
			h.helper.mu.Lock()
			h.helper.core = "/fake/old-mihomo"
			h.helper.mu.Unlock()
			must(t, h.s.StartCore())
			stands(t, h, EvHelperReinstall)
			if off {
				must(t, h.s.SetTUN(false))
			} else {
				installHelper(t, h)
			}
			withdrawn(t, h, EvHelperReinstall)
		}
	},
	EvTUNFailed: func(t *testing.T) {
		for _, off := range []bool{false, true} {
			h := newHarness(t, func(h *harness) { h.helper.installed = true })
			h.s.refreshHelper()
			must(t, h.s.SetTUN(true))
			must(t, h.s.StopCore())
			h.tunOf = "utun9"
			must(t, h.s.StartCore())
			if n := stands(t, h, EvTUNFailed); n.Detail != "其他代理软件的 TUN 正在接管网络。" || !strings.Contains(n.Raw, "utun9") {
				t.Fatalf("notice %+v", n)
			}
			h.tunOf = ""
			must(t, h.s.SetTUN(!off))
			withdrawn(t, h, EvTUNFailed)
		}
	},
	EvProxyLost: func(t *testing.T) {
		for _, on := range []bool{true, false} {
			h := newHarness(t, nil)
			must(t, h.s.SetSystemProxy(true))
			h.sys.mu.Lock()
			h.sys.state = sysproxy.State{Enabled: true, Host: "127.0.0.1", Port: 7897}
			h.sys.mu.Unlock()
			h.s.recheckWith(model.NetInfo{}, nil, false, true, nil)
			stands(t, h, EvProxyLost)
			must(t, h.s.SetSystemProxy(on))
			withdrawn(t, h, EvProxyLost)
		}
	},
	EvProxyBypass: func(t *testing.T) {
		h := newHarness(t, nil)
		sys := &refusingSys{sysProxy: h.s.d.sys}
		h.s.d.sys = sys
		enableATrust(t, h)
		must(t, h.s.SetSystemProxy(true))
		sys.no.Store(true)
		h.vpn.set(sampleATrust)
		h.s.recheckCoexist()
		if n := stands(t, h, EvProxyBypass); !strings.Contains(n.Raw, "permission denied") {
			t.Fatalf("notice %+v", n)
		}
		sys.no.Store(false)
		must(t, h.s.SetSystemProxy(true)) // 重试
		withdrawn(t, h, EvProxyBypass)
	},
	EvDNSNotSet: func(t *testing.T) {
		for _, off := range []bool{false, true} {
			h := tunHarness(t, []string{"192.168.1.1"})
			dns := &refusingDNS{sysDNS: h.s.d.dns}
			h.s.d.dns = dns
			dns.set.Store(true)
			must(t, h.s.SetTUN(true))
			stands(t, h, EvDNSNotSet)
			dns.set.Store(false)
			if off {
				must(t, h.s.SetTUN(false))
			} else {
				h.s.syncDNS()
			}
			withdrawn(t, h, EvDNSNotSet)
		}
	},
	EvDNSNotRestored: func(t *testing.T) {
		h := tunHarness(t, []string{"192.168.1.1"})
		dns := &refusingDNS{sysDNS: h.s.d.dns}
		h.s.d.dns = dns
		must(t, h.s.SetTUN(true))
		dns.restore.Store(true)
		must(t, h.s.SetTUN(false))
		stands(t, h, EvDNSNotRestored)
		dns.restore.Store(false)
		h.s.releaseDNS()
		withdrawn(t, h, EvDNSNotRestored)
	},
	EvPortWait: func(t *testing.T) {
		h := tunHandoffHarness(t)
		port := h.s.Settings().MixedPort
		must(t, h.s.StopCore())
		must(t, h.s.SetTUN(false))
		h.s.TakeNotices()
		h.taken[port] = true
		h.s.d.waitPortFree = func(context.Context, int, bool, time.Duration) error {
			stands(t, h, EvPortWait)
			h.taken[port] = false
			return nil
		}
		must(t, h.s.StartCore())
		withdrawn(t, h, EvPortWait)
	},
	EvRollback: func(t *testing.T) {
		h := newHarness(t, nil)
		must(t, h.s.StartCore())
		must(t, h.s.StopCore())
		must(t, h.store.SetContent(h.s.Status().CurrentSubscription, []byte("proxies: [new]\n")))
		var starts atomic.Int32
		h.mgr.mu.Lock()
		h.mgr.startFn = func(core.Spec) error {
			if starts.Add(1) == 1 {
				return errors.New("bad config")
			}
			return nil
		}
		h.mgr.mu.Unlock()
		must(t, h.s.StartCore())
		if n := stands(t, h, EvRollback); !strings.Contains(n.Raw, "bad config") {
			t.Fatalf("notice %+v", n)
		}
		must(t, h.s.RestartCore())
		withdrawn(t, h, EvRollback)
	},
	EvApplyPartial: func(t *testing.T) {
		h := newHarness(t, nil)
		sys := &refusingSys{sysProxy: h.s.d.sys}
		h.s.d.sys = sys
		must(t, h.s.SetSystemProxy(true))
		doc, _ := h.s.localSyncDoc()
		doc.Settings.MixedPort = 7899
		sys.no.Store(true)
		if _, err := h.s.applyDoc(doc, false); err != nil {
			t.Fatal(err)
		}
		if n := stands(t, h, EvApplyPartial); !strings.Contains(n.Raw, "permission denied") {
			t.Fatalf("notice %+v", n)
		}
		sys.no.Store(false)
		must(t, h.s.RestartCore())
		withdrawn(t, h, EvApplyPartial)
	},
	EvApplyLayer: func(t *testing.T) {
		h := newHarness(t, nil)
		enableATrust(t, h)
		must(t, h.s.StartCore())
		h.ctrl.mu.Lock()
		h.ctrl.reloadFn = func(string) error { return errors.New("boom") }
		h.ctrl.mu.Unlock()
		h.vpn.set(sampleATrust)
		h.s.recheckCoexist()
		if n := stands(t, h, EvApplyLayer); n.Detail == "" || !strings.Contains(n.Raw, "boom") {
			t.Fatalf("notice %+v", n)
		}
		h.ctrl.mu.Lock()
		h.ctrl.reloadFn = nil
		h.ctrl.mu.Unlock()
		must(t, h.s.RestartCore())
		withdrawn(t, h, EvApplyLayer)
	},
	EvRecovery: func(t *testing.T) {
		for _, answered := range []bool{true, false} {
			h := newHarness(t, func(h *harness) {
				h.sys.state.Enabled, h.sys.state.Host, h.sys.state.Port = true, "127.0.0.1", 7890
				_ = os.WriteFile(filepath.Join(h.dir, markerFile), []byte("127.0.0.1:7890\n"), 0o600)
			})
			stands(t, h, EvRecovery)
			if answered {
				must(t, h.s.ResolveRecovery(true))
			} else { // the user turned it off in the system
				must(t, h.sys.Clear())
				h.s.recheckWith(model.NetInfo{}, nil, false, true, nil)
				if h.s.Status().PendingRecovery {
					t.Fatal("still asks about a proxy that is gone")
				}
			}
			withdrawn(t, h, EvRecovery)
		}
	},
	EvExitNode: func(t *testing.T) {
		for _, tunOff := range []bool{false, true} {
			h := tunHarness(t, nil)
			h.ts.set(sampleTS)
			h.s.recheckTailscale()
			must(t, h.s.SetTUN(true))
			exit := sampleTS
			exit.ExitNode = true
			h.ts.set(exit)
			h.s.recheckTailscale()
			stands(t, h, EvExitNode)
			if tunOff {
				must(t, h.s.SetTUN(false))
			} else {
				h.ts.set(sampleTS)
				h.s.recheckTailscale()
			}
			withdrawn(t, h, EvExitNode)
		}
	},
	EvTailscaleLogin: func(t *testing.T) {
		for _, off := range []bool{false, true} {
			h := tunHarness(t, nil)
			builtinSettings(t, h, nil)
			h.s.onTailscaleLog("info", tsLog+"LocalBackend state is NeedsLogin; running StartLoginInteractive...")
			h.s.onTailscaleLog("info", tsLog+"To start this tsnet server, restart with TS_AUTHKEY set, or go to: https://login.tailscale.com/a/1a2b3c")
			stands(t, h, EvTailscaleLogin)
			if off {
				save(t, h, func(s *model.Settings) { s.TailscaleBuiltin.Enabled = false })
			} else {
				h.s.onTailscaleLog("info", tsLog+"AuthLoop: state is Running; done")
			}
			withdrawn(t, h, EvTailscaleLogin)
		}
	},
	EvTailscaleWait: func(t *testing.T) {
		h := tunHarness(t, nil)
		builtinSettings(t, h, nil)
		h.s.onTailscaleLog("info", tsLog+"AuthLoop: state is NeedsMachineAuth; done")
		stands(t, h, EvTailscaleWait)
		h.s.onTailscaleLog("info", tsLog+"AuthLoop: state is Running; done")
		withdrawn(t, h, EvTailscaleWait)
	},

	EvSubFailed: func(t *testing.T) {
		h, clock := failingSub(t)
		h.s.runAutoUpdates()
		if n := stands(t, h, EvSubFailed); n.System || n.Record != RecordRecent || n.Title != "「测试机场」更新失败" || n.Detail != "服务器拒绝了连接。" {
			t.Fatalf("notice %+v", n)
		}
		updatesAgain(h)
		clock.pass(7 * time.Hour)
		h.s.runAutoUpdates()
		withdrawn(t, h, EvSubFailed)
	},
	EvSubStale: func(t *testing.T) {
		h, clock := failingSub(t)
		h.s.runAutoUpdates()
		clock.pass(staleAfter - time.Hour)
		h.s.runAutoUpdates()
		if _, told := h.s.standing(EvSubStale); told {
			t.Fatal("told within a day")
		}
		clock.pass(time.Hour)
		h.s.runAutoUpdates()
		if n := stands(t, h, EvSubStale); !n.System || n.Record != RecordPending {
			t.Fatalf("notice %+v", n)
		}
		updatesAgain(h)
		must(t, h.s.UpdateSubscription(h.s.Status().CurrentSubscription)) // 重试
		withdrawn(t, h, EvSubStale)
	},
	EvSubInvalid: func(t *testing.T) {
		h := newHarness(t, nil)
		must(t, h.s.StartCore())
		id := h.s.Status().CurrentSubscription
		h.prof.fetched = profile.Fetched{Data: []byte("proxies: [bad]\n")}
		h.core.validateErr = errors.New("proxy 'xx' not found")
		if err := h.s.UpdateSubscription(id); err == nil {
			t.Fatal("no error")
		}
		if n := stands(t, h, EvSubInvalid); n.Key != "sub-config:"+id || n.Form != FormDialog {
			t.Fatalf("notice %+v", n)
		}
		h.core.validateErr = nil
		must(t, h.s.UpdateSubscription(id))
		withdrawn(t, h, EvSubInvalid)
	},
	EvWiFiFailed: func(t *testing.T) {
		for _, away := range []bool{true, false} {
			h := newHarness(t, nil)
			w := onWiFi(h, "")
			must(t, h.s.StartCore())
			office, _ := h.store.Put(model.Subscription{Name: "办公", Source: "url", URL: "https://example.com/office"})
			must(t, h.store.SetContent(office.ID, []byte("proxies: []\n")))
			save(t, h, func(s *model.Settings) {
				s.SSIDRules = []model.SSIDRule{{SSID: "Office", SubscriptionID: office.ID}}
			})
			noted(t, h, "")
			join := func(ssid string) {
				w.join(ssid)
				h.s.wifiCheck()
			}
			h.core.mu.Lock()
			h.core.validateErr = errors.New("bad")
			h.core.mu.Unlock()
			join("Office")
			if n := stands(t, h, EvWiFiFailed); n.Title != "没能切换到「办公」" || n.Detail != "仍在使用「测试机场」。" {
				t.Fatalf("notice %+v", n)
			}
			h.core.mu.Lock()
			h.core.validateErr = nil
			h.core.mu.Unlock()
			if away {
				join("Home")
			} else {
				must(t, h.s.UseSubscription(office.ID)) // 重试
			}
			withdrawn(t, h, EvWiFiFailed)
		}
	},
	EvChainBroken: func(t *testing.T) {
		h := newHarness(t, nil)
		h.s.noteChainWarnings([]profile.ChainNote{{Code: "disabled-because", Args: []any{"X", errors.New("hop gone")}}})
		if n := stands(t, h, EvChainBroken); n.Detail == "" {
			t.Fatalf("notice %+v", n)
		}
		h.s.noteChainWarnings(nil)
		withdrawn(t, h, EvChainBroken)

		// A hint about a chain that works is no broken chain.
		hint := profile.ChainNote{Code: "own-dialer", Args: []any{"流媒体", 2, "东京", "香港"}}
		guard := profile.ChainNote{Code: "wireguard", Args: []any{"流媒体", 2, "东京"}}
		h.s.noteChainWarnings([]profile.ChainNote{hint, guard})
		if n, ok := h.s.standing(EvChainBroken); ok {
			t.Fatalf("a chain that works is said not to: %+v", n)
		}
		h.s.noteChainWarnings([]profile.ChainNote{hint, {Code: "disabled-because", Args: []any{"X", errors.New("hop gone")}}})
		if n := stands(t, h, EvChainBroken); !strings.Contains(n.Detail, "hop gone") || strings.Contains(n.Raw, "东京") {
			t.Fatalf("notice %+v", n)
		}
		if why := h.s.Status().ChainsBroken; !strings.Contains(why, "hop gone") || strings.Contains(why, "东京") {
			t.Fatalf("代理 says %q", why)
		}
		h.s.noteChainWarnings([]profile.ChainNote{hint})
		withdrawn(t, h, EvChainBroken)
		if why := h.s.Status().ChainsBroken; why != "" {
			t.Fatalf("代理 still says %q", why)
		}
	},
	EvBackupFailed: func(t *testing.T) {
		h, _ := backupFails(t)
		if n := stands(t, h, EvBackupFailed); n.System || n.Record != RecordRecent {
			t.Fatalf("notice %+v", n)
		}
		must(t, h.s.SetWebDAVPassword("s3cret"))
		must(t, h.s.BackupNow()) // 重试
		withdrawn(t, h, EvBackupFailed)
	},
	EvBackupStale: func(t *testing.T) {
		h, clock := backupFails(t)
		stands(t, h, EvBackupFailed)
		clock.pass(staleAfter)
		h.s.webdavTick()
		if n := stands(t, h, EvBackupStale); !n.System {
			t.Fatalf("notice %+v", n)
		}
		must(t, h.s.SetWebDAVPassword("s3cret"))
		must(t, h.s.BackupNow())
		withdrawn(t, h, EvBackupStale)
	},
	EvBackupPaused: func(t *testing.T) {
		h, _ := webdavHarness(t)
		save(t, h, func(s *model.Settings) { s.WebDAV.AutoBackup = model.WebDAVDaily })
		remote := h.s.Settings()
		remote.WebDAV.URL = "http://127.0.0.1:1/dav"
		must(t, h.s.saveLoadedSettings(remote))
		h.s.webdavTick()
		stands(t, h, EvBackupPaused)
		h.s.confirmWebDAVOrigin()
		withdrawn(t, h, EvBackupPaused)
	},
	EvSyncPending: func(t *testing.T) {
		h, _, dir := syncHarness(t)
		must(t, h.s.StartCore())
		must(t, h.s.SetConfigSync(model.SyncFolder, dir, ""))
		writeExternal(t, dir, func(d *syncfile.Doc) { d.Settings.LogLevel = "warning" })
		step(h)
		stands(t, h, EvSyncPending)
		mustConfirm(t, h, model.SyncUnverifiedUnsigned)
		withdrawn(t, h, EvSyncPending)
	},
	EvSyncCopies: func(t *testing.T) {
		h, _, dir := syncHarness(t)
		must(t, h.s.SetConfigSync(model.SyncFolder, dir, ""))
		cp := filepath.Join(dir, "lanflow 2.yaml")
		must(t, os.WriteFile(cp, syncfile.Encode(readSync(t, dir)), 0o600))
		step(h)
		if n := stands(t, h, EvSyncCopies); n.Raw != "lanflow 2.yaml" {
			t.Fatalf("notice %+v", n)
		}
		must(t, h.s.ResolveConfigConflict("lanflow 2.yaml", false))
		step(h)
		withdrawn(t, h, EvSyncCopies)
	},
	EvSyncRefused: func(t *testing.T) {
		for _, off := range []bool{false, true} {
			h, _, dir := syncHarness(t)
			must(t, h.s.SetConfigSync(model.SyncFolder, dir, ""))
			good := syncFileBytes(t, dir)
			writeSyncBytes(t, dir, []byte(strings.Replace(string(good), "mixedPort: 7890", "mixedPort: lots", 1)))
			step(h)
			stands(t, h, EvSyncRefused)
			if off {
				must(t, h.s.SetConfigSync(model.SyncOff, "", ""))
			} else {
				writeSyncBytes(t, dir, good)
				step(h)
			}
			withdrawn(t, h, EvSyncRefused)
		}
	},
	EvSyncDataConfirm: func(t *testing.T) {
		a, b, _, sa, sb := syncedPair(t)
		must(t, sa.SetContent(dataLocalID, []byte("proxies: [from-a]\n")))
		a.s.markDataDirty()
		dataStep(a)
		must(t, sb.SetContent(dataLocalID, []byte("proxies: [from-b]\n")))
		b.s.markDataDirty()
		dataStep(b)
		if n := stands(t, b, EvSyncDataConfirm); n.Detail != "1 项在两台设备上都改过。" {
			t.Fatalf("notice %+v", n)
		}
		mustApply(t, b, mustPlan(t, b), map[string]string{"local/" + dataLocalID: "keepLocal"})
		dataStep(b)
		withdrawn(t, b, EvSyncDataConfirm)
	},
	EvSyncDataFailed: func(t *testing.T) {
		if runtime.GOOS == "windows" || os.Getuid() == 0 {
			t.Skip("needs a folder that cannot be written")
		}
		_, b, dir, _, sb := syncedPair(t)
		items := filepath.Join(dir, dataDirName, dataItemsDir)
		must(t, os.Chmod(items, 0o500))
		t.Cleanup(func() { _ = os.Chmod(items, 0o700) })
		must(t, sb.SetContent(dataLocalID, []byte("proxies: [from-b]\n")))
		b.s.markDataDirty()
		dataStep(b)
		stands(t, b, EvSyncDataFailed)
		must(t, os.Chmod(items, 0o700))
		dataRecheck(b)
		dataStep(b)
		withdrawn(t, b, EvSyncDataFailed)
	},

	EvCertExpired: func(t *testing.T) {
		_, _, h := rootHarness(t)
		unused(h)
		h.s.captureExpire()
		stands(t, h, EvCertExpired)
		must(t, h.s.RunPermissionOp(perm.RemoveCertificate))
		withdrawn(t, h, EvCertExpired)
	},
	EvDecryptCrashed: func(t *testing.T) {
		testAgent(t)
		ft := &fakeTrust{installed: map[string]bool{}}
		defer ft.hooks()()
		h := newHarness(t, nil)
		enableCapture(t, h)
		must(t, h.s.StartCore())
		must(t, h.s.SaveCaptureSettings(model.CaptureSettings{Domains: []string{"api.example.com"}, Acknowledged: true, AutoOffMin: -1}))
		h.s.capLoad()
		must(t, installRootNow(h.s))
		must(t, h.s.SetCapture(true))
		c := &h.s.capst
		c.mu.Lock()
		now := time.Now()
		c.restarts = []time.Time{now, now, now}
		r := c.run
		c.mu.Unlock()
		must(t, r.cmd.Process.Kill())
		stands(t, h, EvDecryptCrashed)
		must(t, h.s.SetCapture(true)) // 重新开启
		withdrawn(t, h, EvDecryptCrashed)
	},
	EvCoreNotUpdated: func(t *testing.T) {
		_, _ = apiServer(t, sampleReleases(), http.StatusOK)
		srv, _ := coreServer(t, []byte("new core"), http.StatusOK)
		h := newHarness(t, func(h *harness) {
			h.core.findFn = realFind
			h.core.versionFn = func(bin string) (string, error) {
				if strings.Contains(bin, "v1.19.34") {
					return "v1.19.34", nil
				}
				return "v1.19.32", nil
			}
		})
		installOldCore(t, h)
		save(t, h, func(s *model.Settings) { s.CoreAutoCheck, s.CoreAutoInstall = true, true })
		h.s.TakeNotices()
		h.s.runCoreUpdateCheck() // the download is refused: nothing serves it
		if n := stands(t, h, EvCoreNotUpdated); n.Detail != "仍在使用 1.19.32。" || n.System {
			t.Fatalf("notice %+v", n)
		}
		useCoreServer(t, srv)
		must(t, h.s.InstallCore(model.CoreChannelStable, "v1.19.34")) // 重试
		must(t, h.s.UseCore("v1.19.34"))
		withdrawn(t, h, EvCoreNotUpdated)
	},
	EvCrashReport: func(t *testing.T) {
		h := newHarness(t, nil)
		func() {
			defer func() { _ = recover() }()
			defer h.s.elog.CatchPanic("background")
			panic("loop broke")
		}()
		s2, err := newServiceWith(h.s.opt, h.s.d)
		must(t, err)
		defer s2.Shutdown()
		h2 := &harness{s: s2}
		stands(t, h2, EvCrashReport)
		s2.DismissLastCrash()
		withdrawn(t, h2, EvCrashReport)
	},
	EvAgentAsks: func(t *testing.T) { // raised and answered where the user is asked (view.askBook)
		h := newHarness(t, nil)
		h.s.Raise(NewNotice(EvAgentAsks, "允许吗？", "").About("a1"))
		stands(t, h, EvAgentAsks)
		h.s.SettleAbout(UntilAnswered, "another")
		if n := len(h.s.Messages().Pending); n != 1 {
			t.Fatalf("the answer to another request leaves %d", n)
		}
		h.s.SettleAbout(UntilAnswered, "a1")
		withdrawn(t, h, EvAgentAsks)
	},
}

// failingSub is a service whose one subscription updates by itself and fails.
func failingSub(t *testing.T) (*harness, *testClock) {
	t.Helper()
	h := newHarness(t, nil)
	clock := fakeClock(h)
	cur, _ := h.store.Current()
	cur.AutoUpdateHours = 6
	_, _ = h.store.Put(cur)
	h.prof.mu.Lock()
	h.prof.fetchErr = errors.New("dial tcp 203.0.113.1:443: connect: connection refused")
	h.prof.mu.Unlock()
	return h, clock
}

func updatesAgain(h *harness) {
	h.prof.mu.Lock()
	defer h.prof.mu.Unlock()
	h.prof.fetchErr = nil
	h.prof.fetched = profile.Fetched{Data: []byte("proxies: []\n")}
}

// backupFails is a service whose automatic backup was refused.
func backupFails(t *testing.T) (*harness, *testClock) {
	t.Helper()
	h, _ := webdavHarness(t)
	clock := fakeClock(h)
	save(t, h, func(s *model.Settings) { s.WebDAV.AutoBackup = model.WebDAVDaily })
	must(t, h.s.SetWebDAVPassword("wrong"))
	h.s.webdavTick()
	return h, clock
}

// windowTells are the events the window tells by itself, and takes back by
// itself: internal/view tests that.
var windowTells = []EventID{EvAppUpdate, EvServiceAway, EvServiceSilent, EvServiceOld, EvWindowOld}

// TestNoticesSettle: whatever stands until something happens is withdrawn
// when it does, for every row of the table. One without a case fails.
func TestNoticesSettle(t *testing.T) {
	for i := range eventRows {
		r := &eventRows[i]
		run := settledCases[r.id]
		if r.until == UntilNever || r.waits != "" || slices.Contains(windowTells, r.id) {
			if run != nil {
				t.Errorf("%s has a case but nothing to withdraw", r.id)
			}
			continue
		}
		if run == nil {
			t.Errorf("%s ends with %q, and no case shows it", r.id, r.until)
			continue
		}
		t.Run(string(r.id), func(t *testing.T) { run(t) })
	}
}

// The user turns the stuck proxy off in the system: it is over, whether an
// event of the system or the watch finds out, and no other program is blamed.
func TestStuckProxyTurnedOffInSystem(t *testing.T) {
	for name, look := range map[string]func(h *harness){
		"network change": func(h *harness) { h.s.recheckWith(model.NetInfo{}, nil, false, true, nil) },
		"watch":          func(h *harness) { h.s.recheckStuckProxy() },
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, nil)
			sys := &stuckSys{sysProxy: h.s.d.sys}
			h.s.d.sys = sys
			must(t, h.s.SetSystemProxy(true))
			sys.stuck.Store(true)
			crash(h, true, errExit)
			stands(t, h, EvConnStuck)
			look(h)
			if _, ok := h.s.standing(EvConnStuck); !ok {
				t.Fatal("withdrawn while the proxy still points at the core")
			}
			h.sys.mu.Lock()
			h.sys.state = sysproxy.State{}
			h.sys.mu.Unlock()
			look(h)
			withdrawn(t, h, EvConnStuck)
			if n, ok := h.s.standing(EvProxyLost); ok || h.s.Status().SystemProxy {
				t.Fatalf("notice %+v, status %+v", n, h.s.Status())
			}
		})
	}
}

// Told by the previous run, over before the marker was looked at again.
func TestStuckProxyOfPreviousRun(t *testing.T) {
	h := newHarness(t, func(h *harness) {
		h.sys.state.Enabled, h.sys.state.Host, h.sys.state.Port = true, "127.0.0.1", 7890
		_ = os.WriteFile(filepath.Join(h.dir, markerFile), []byte("127.0.0.1:7890\n"), 0o600)
	})
	h.s.resumeNotices([]Notice{NewNotice(EvConnStuck, "连接已中断，现在上不了网", "")})
	stands := func() bool { _, ok := h.s.standing(EvConnStuck); return ok }
	h.s.recheckStuckProxy()
	if !stands() {
		t.Fatal("withdrawn while the proxy still points at the core")
	}
	must(t, h.sys.Clear())
	h.s.recheckStuckProxy()
	if stands() || h.s.Status().PendingRecovery {
		t.Fatal("still told of a proxy that is off")
	}
}

// flakySys is a system proxy that cannot be read while fail is.
type flakySys struct {
	sysProxy
	fail atomic.Bool
}

func (f *flakySys) Get() (sysproxy.State, error) {
	if f.fail.Load() {
		return sysproxy.State{}, errors.New("timeout")
	}
	return f.sysProxy.Get()
}

// What cannot be read is not gone: the question, the marker and the proxy
// stay as they are until it can.
func TestLeftoverProxyUnreadable(t *testing.T) {
	left := func(h *harness) {
		h.sys.state.Enabled, h.sys.state.Host, h.sys.state.Port = true, "127.0.0.1", 7890
		_ = os.WriteFile(filepath.Join(h.dir, markerFile), []byte("127.0.0.1:7890\n"), 0o600)
	}
	flaky := func(h *harness) *flakySys {
		f := &flakySys{sysProxy: h.s.d.sys}
		h.s.d.sys = f
		f.fail.Store(true)
		return f
	}
	untouched := func(t *testing.T, h *harness) {
		t.Helper()
		if st, _ := h.sys.Get(); !st.Enabled || !h.s.markerExists() {
			t.Fatalf("proxy %+v, marker %v", st, h.s.markerExists())
		}
	}
	t.Run("while asked", func(t *testing.T) {
		for name, look := range map[string]func(h *harness){
			"network change": func(h *harness) { h.s.recheckWith(model.NetInfo{}, nil, false, true, nil) },
			"watch":          func(h *harness) { h.s.recheckStuckProxy() },
		} {
			t.Run(name, func(t *testing.T) {
				h := newHarness(t, left)
				f := flaky(h)
				h.s.resumeNotices([]Notice{NewNotice(EvConnStuck, "x", "")})
				look(h)
				untouched(t, h)
				if _, asks := h.s.standing(EvRecovery); !asks || !h.s.Status().PendingRecovery {
					t.Fatal("no longer asked")
				}
				f.fail.Store(false)
				h.s.recheckStuckProxy()
				untouched(t, h)
				must(t, h.sys.Clear())
				h.s.recheckStuckProxy()
				withdrawn(t, h, EvConnStuck)
				if _, asks := h.s.standing(EvRecovery); asks || h.s.markerExists() {
					t.Fatal("still asked about a proxy that is off")
				}
			})
		}
	})
	// start is a service that could not read it when it was made.
	start := func(t *testing.T) (*harness, *flakySys) {
		h := newHarness(t, nil)
		left(h)
		f := flaky(h)
		if h.s.detectRecovery() {
			t.Fatal("asked about what is not known")
		}
		untouched(t, h)
		return h, f
	}
	t.Run("at the start", func(t *testing.T) {
		h, f := start(t)
		h.s.recheckStuckProxy()
		untouched(t, h)
		f.fail.Store(false)
		h.s.recheckStuckProxy()
		untouched(t, h)
		stands(t, h, EvRecovery)
		must(t, h.s.ResolveRecovery(true))
		if st, _ := h.sys.Get(); st.Enabled || h.s.markerExists() {
			t.Fatalf("proxy %+v", st)
		}
	})
	t.Run("until the end", func(t *testing.T) {
		h, _ := start(t)
		h.s.Shutdown()
		untouched(t, h) // the next run asks
	})
	t.Run("readable at the end", func(t *testing.T) {
		h, f := start(t)
		f.fail.Store(false)
		h.s.Shutdown()
		if st, _ := h.sys.Get(); st.Enabled || h.s.markerExists() {
			t.Fatalf("left on: %+v", st)
		}
	})
	t.Run("with the core taken over", func(t *testing.T) {
		h := newHarness(t, leftOver(true))
		f := flaky(h)
		h.s.bootstrap()
		untouched(t, h)
		h.s.recheckStuckProxy()
		untouched(t, h)
		f.fail.Store(false)
		h.s.recheckStuckProxy()
		untouched(t, h)
		if st := h.s.Status(); !st.SystemProxy || st.PendingRecovery {
			t.Fatalf("status %+v", st)
		}
		h.s.Shutdown()
		if st, _ := h.sys.Get(); st.Enabled {
			t.Fatalf("left on: %+v", st)
		}
	})
}

// Meanwhile the user started the core. What the previous run left is taken
// over only when it is known to be that, and pointed at where the core
// listens now.
func TestLeftoverProxyReadLate(t *testing.T) {
	start := func(t *testing.T) (*harness, *refusingSys, *flakySys) {
		h := newHarness(t, nil)
		h.sys.state = sysproxy.State{Enabled: true, Host: "127.0.0.1", Port: 7890}
		must(t, os.WriteFile(filepath.Join(h.dir, markerFile), []byte(`{"port":7890}`), 0o600))
		no := &refusingSys{sysProxy: h.s.d.sys}
		f := &flakySys{sysProxy: no}
		h.s.d.sys = f
		f.fail.Store(true)
		h.s.detectRecovery()
		must(t, h.s.StartCore())
		return h, no, f
	}
	t.Run("another port", func(t *testing.T) {
		h, no, f := start(t)
		save(t, h, func(s *model.Settings) { s.MixedPort = 7891 })
		f.fail.Store(false)
		no.no.Store(true)
		h.s.recheckStuckProxy()
		if st, _ := h.sys.Get(); st.Port != 7890 || h.s.Status().SystemProxy || !h.s.markerExists() {
			t.Fatalf("taken over though it points elsewhere: %+v", st)
		}
		no.no.Store(false)
		h.s.recheckStuckProxy()
		if st, _ := h.sys.Get(); !st.Enabled || st.Port != 7891 || !h.s.Status().SystemProxy {
			t.Fatalf("proxy %+v, status %+v", st, h.s.Status())
		}
		h.s.recheck()
		if n, ok := h.s.standing(EvProxyLost); ok || !h.s.Status().SystemProxy {
			t.Fatalf("notice %+v", n)
		}
		h.s.Shutdown()
		if st, _ := h.sys.Get(); st.Enabled {
			t.Fatalf("left on: %+v", st)
		}
	})
	for _, running := range []bool{true, false} {
		t.Run(fmt.Sprint("another app's PAC, core running ", running), func(t *testing.T) {
			h, _, f := start(t)
			must(t, h.s.SetSystemProxy(true))
			must(t, h.s.SetSystemProxy(false))
			if !running {
				must(t, h.s.StopCore())
			}
			theirs := sysproxy.State{PACURL: "http://127.0.0.1:1089/proxy.pac"}
			h.sys.mu.Lock()
			h.sys.state = theirs
			h.sys.mu.Unlock()
			f.fail.Store(false)
			h.s.recheckStuckProxy()
			if _, asks := h.s.standing(EvRecovery); asks || h.s.Status().SystemProxy {
				t.Fatalf("taken for ours: asks %v, status %+v", asks, h.s.Status())
			}
			h.s.Shutdown()
			if st, _ := h.sys.Get(); st.PACURL != theirs.PACURL {
				t.Fatalf("changed: %+v", st)
			}
		})
	}
}

// Whoever starts or stops the core may take long: after a wake the stale
// connections are closed without waiting for them.
func TestWakeHealsBeforeProxy(t *testing.T) {
	h := newHarness(t, nil)
	must(t, h.s.SetSystemProxy(true))
	closed := make(chan struct{})
	var once sync.Once
	h.ctrl.hook(func(f *fakeCtrl) { f.closeAllFn = func() error { once.Do(func() { close(closed) }); return nil } })
	h.s.opMu.Lock()
	done := make(chan struct{})
	go func() { h.s.recheckWith(model.NetInfo{}, nil, true, true, nil); close(done) }()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Error("still open")
	}
	h.s.opMu.Unlock()
	<-done
}

// slowSys holds up the answer to one look, taken before it.
type slowSys struct {
	sysProxy
	arm     atomic.Bool
	in, out chan struct{}
}

func (f *slowSys) Get() (sysproxy.State, error) {
	st, err := f.sysProxy.Get()
	if f.arm.CompareAndSwap(true, false) {
		close(f.in)
		<-f.out
	}
	return st, err
}

// The user turned the stuck proxy off in the system and turns it on again in
// Lanflow while a check looks at it: it is on, and goes off with Lanflow.
func TestProxyTurnedOnDuringCheck(t *testing.T) {
	for name, look := range map[string]func(h *harness){
		"network change": func(h *harness) { h.s.recheckWith(model.NetInfo{}, nil, false, true, nil) },
		"watch":          func(h *harness) { h.s.recheckStuckProxy() },
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, nil)
			stuck := &stuckSys{sysProxy: h.s.d.sys}
			sys := &slowSys{sysProxy: stuck, in: make(chan struct{}), out: make(chan struct{})}
			h.s.d.sys = sys
			must(t, h.s.SetSystemProxy(true))
			stuck.stuck.Store(true)
			crash(h, true, errExit)
			stands(t, h, EvConnStuck)
			stuck.stuck.Store(false)
			must(t, h.sys.Clear())
			h.s.opMu.Lock() // the watch leaves it to the next tick
			h.s.recheckStuckProxy()
			h.s.opMu.Unlock()
			if _, ok := h.s.standing(EvConnStuck); !ok || !h.s.markerExists() {
				t.Fatal("changed while the proxy was being turned on or off")
			}
			sys.arm.Store(true)
			var wg sync.WaitGroup
			wg.Go(func() { look(h) })
			<-sys.in
			on := make(chan error, 1)
			go func() { on <- h.s.SetSystemProxy(true) }()
			var err error
			select { // it waits for a check that holds the lock
			case err = <-on:
				close(sys.out)
			case <-time.After(100 * time.Millisecond):
				close(sys.out)
				err = <-on
			}
			must(t, err)
			wg.Wait()
			if st, _ := h.sys.Get(); !st.Enabled || !h.s.Status().SystemProxy || !h.s.markerExists() {
				t.Fatalf("proxy %+v, status says %v, marker %v", st, h.s.Status().SystemProxy, h.s.markerExists())
			}
			h.s.Shutdown()
			if st, _ := h.sys.Get(); st.Enabled {
				t.Fatalf("left on: %+v", st)
			}
		})
	}
}

// What a service raises while it is made comes before anyone can listen, and
// is not announced afterwards: whoever listens takes it once by itself, as
// main_split.go does.
func TestNoticesBeforeListening(t *testing.T) {
	h := newHarness(t, func(h *harness) {
		h.sys.state.Enabled, h.sys.state.Host, h.sys.state.Port = true, "127.0.0.1", 7890
		_ = os.WriteFile(filepath.Join(h.dir, markerFile), []byte("127.0.0.1:7890\n"), 0o600)
	})
	h.s.resumeNotices([]Notice{NewNotice(EvPortWait, "x", "")})
	var asks, over bool
	for _, n := range h.s.TakeNotices() {
		asks = asks || n.Event == EvRecovery && n.System && !n.Resolved
		over = over || n.Event == EvPortWait && n.Resolved
	}
	if !asks || !over {
		t.Fatalf("asks %v, over %v", asks, over)
	}
}

// silentHelper is a service that waits for a helper that does not answer.
func silentHelper(t *testing.T) *harness {
	t.Helper()
	every, window := helperRecoverEvery, helperRecoverWindow
	t.Cleanup(func() { helperRecoverEvery, helperRecoverWindow = every, window })
	helperRecoverEvery = 20 * time.Millisecond
	h := newHarness(t, func(h *harness) { h.helper.installed = true })
	t.Cleanup(h.s.Shutdown) // before the times are put back
	must(t, h.s.StartCore())
	h.stray.mu.Lock()
	h.stray.fail = 1 << 30
	h.stray.mu.Unlock()
	return h
}

func TestHelperSilentEnds(t *testing.T) {
	silent := fmt.Errorf("权限组件无响应，%w: i/o timeout", core.ErrStateUnknown)
	t.Run("stopped by the user", func(t *testing.T) {
		h := silentHelper(t)
		crash(h, false, silent)
		stands(t, h, EvHelperSilent)
		must(t, h.s.StopCore())
		withdrawn(t, h, EvHelperSilent)
	})
	t.Run("the helper answers", func(t *testing.T) {
		h := silentHelper(t)
		helperRecoverEvery = time.Hour
		crash(h, false, silent)
		stands(t, h, EvHelperSilent)
		h.s.refreshHelper()
		withdrawn(t, h, EvHelperSilent)
	})
	t.Run("given up", func(t *testing.T) {
		h := silentHelper(t)
		helperRecoverWindow = 100 * time.Millisecond
		crash(h, false, silent)
		stands(t, h, EvHelperSilent)
		if n := stands(t, h, EvConnDown); !strings.Contains(n.Detail, "重新启动失败") {
			t.Fatalf("notice %+v", n)
		}
		if _, ok := h.s.standing(EvHelperSilent); ok {
			t.Fatal("still says that it reconnects by itself")
		}
	})
	t.Run("the proxy turned off meanwhile", func(t *testing.T) {
		h := silentHelper(t)
		sys := &stuckSys{sysProxy: h.s.d.sys}
		h.s.d.sys = sys
		must(t, h.s.SetSystemProxy(true))
		sys.stuck.Store(true)
		crash(h, false, silent)
		stands(t, h, EvConnStuck)
		sys.stuck.Store(false)
		must(t, h.s.SetSystemProxy(false))
		withdrawn(t, h, EvConnStuck)
		setStartErr(h, errors.New("no such file"))
		h.stray.mu.Lock()
		h.stray.fail = 0
		h.stray.mu.Unlock()
		stands(t, h, EvConnDown)
		if n, ok := h.s.standing(EvConnStuck); ok {
			t.Fatalf("told of a proxy that is off: %+v", n)
		}
	})
}

// What is withdrawn and holds again is told again, though it is the same.
func TestToldAgainAfterWithdrawal(t *testing.T) {
	t.Run("conflict copies", func(t *testing.T) {
		h, _, dir := syncHarness(t)
		must(t, h.s.SetConfigSync(model.SyncFolder, dir, ""))
		must(t, os.WriteFile(filepath.Join(dir, "lanflow 2.yaml"), syncfile.Encode(readSync(t, dir)), 0o600))
		step(h)
		stands(t, h, EvSyncCopies)
		step(h)
		if ns := h.s.TakeNotices(); len(ns) != 0 {
			t.Fatalf("the same copies again: %+v", ns)
		}
		must(t, h.s.SetConfigSync(model.SyncOff, "", ""))
		withdrawn(t, h, EvSyncCopies)
		must(t, h.s.SetConfigSync(model.SyncFolder, dir, ""))
		step(h)
		stands(t, h, EvSyncCopies)
	})
	t.Run("data by hand for a while", func(t *testing.T) {
		a, b, _, sa, sb := syncedPair(t)
		must(t, sa.SetContent(dataLocalID, []byte("proxies: [from-a]\n")))
		a.s.markDataDirty()
		dataStep(a)
		must(t, sb.SetContent(dataLocalID, []byte("proxies: [from-b]\n")))
		b.s.markDataDirty()
		dataStep(b)
		stands(t, b, EvSyncDataConfirm)
		must(t, b.s.SetConfigSyncAuto(false))
		dataRecheck(b)
		dataStep(b)
		withdrawn(t, b, EvSyncDataConfirm)
		must(t, b.s.SetConfigSyncAuto(true))
		dataRecheck(b)
		dataStep(b)
		stands(t, b, EvSyncDataConfirm)
	})
	t.Run("backups off for a while", func(t *testing.T) {
		h, _ := webdavHarness(t)
		save(t, h, func(s *model.Settings) { s.WebDAV.AutoBackup = model.WebDAVDaily })
		remote := h.s.Settings()
		remote.WebDAV.URL = "http://127.0.0.1:1/dav"
		must(t, h.s.saveLoadedSettings(remote))
		h.s.webdavTick()
		stands(t, h, EvBackupPaused)
		h.s.webdavTick()
		if ns := h.s.TakeNotices(); len(ns) != 0 {
			t.Fatalf("told twice: %+v", ns)
		}
		remote.WebDAV.AutoBackup = ""
		must(t, h.s.saveLoadedSettings(remote))
		withdrawn(t, h, EvBackupPaused)
		remote.WebDAV.AutoBackup = model.WebDAVDaily
		must(t, h.s.saveLoadedSettings(remote))
		h.s.webdavTick()
		stands(t, h, EvBackupPaused)
	})
	t.Run("an unverified change", func(t *testing.T) {
		h, _, dir := syncHarness(t)
		must(t, h.s.StartCore())
		must(t, h.s.SetConfigSync(model.SyncFolder, dir, ""))
		writeExternal(t, dir, func(d *syncfile.Doc) { d.Settings.LogLevel = "warning" })
		step(h)
		stands(t, h, EvSyncPending)
		h.s.Settle(UntilSyncConfirmed)
		withdrawn(t, h, EvSyncPending)
		h.s.cs.mu.Lock()
		hash := h.s.cs.pendingNoted
		h.s.cs.mu.Unlock()
		raw := syncFileBytes(t, dir)
		doc := readSync(t, dir)
		h.s.pendExternal(filepath.Join(dir, syncfile.FileName), raw, hash, doc, model.SyncUnverifiedUnsigned)
		stands(t, h, EvSyncPending)
	})
}

// datedBundle takes the time content was saved, as a bundleStore.
type datedBundle struct{ bundleStore }

func (datedBundle) SetSubscriptionUpdatedAt(string, time.Time) error { return nil }

// The new content of a subscription that does not work stays told until
// there is content that does, or no subscription.
func TestSubInvalidEnds(t *testing.T) {
	broken := func(t *testing.T) (*harness, model.Subscription) {
		h := newHarness(t, nil)
		must(t, h.s.StartCore())
		other, _ := h.store.Put(model.Subscription{Name: "备用", Source: "url", URL: "https://example.com/b"})
		must(t, h.store.SetContent(other.ID, []byte("proxies: []\n")))
		h.prof.fetched = profile.Fetched{Data: []byte("proxies: [bad]\n")}
		h.core.validateErr = errors.New("proxy 'xx' not found")
		return h, other
	}
	still := func(t *testing.T, h *harness) {
		t.Helper()
		if _, ok := h.s.standing(EvSubInvalid); !ok {
			t.Fatal("withdrawn, though the new content does not work still")
		}
	}
	t.Run("the current one chosen again", func(t *testing.T) {
		h, _ := broken(t)
		id := h.s.Status().CurrentSubscription
		_ = h.s.UpdateSubscription(id)
		stands(t, h, EvSubInvalid)
		must(t, h.s.UseSubscription(id))
		still(t, h)
	})
	t.Run("switched to with the content before", func(t *testing.T) {
		h, other := broken(t)
		_ = h.s.UpdateSubscription(other.ID)
		stands(t, h, EvSubInvalid)
		h.core.validateErr = nil
		must(t, h.s.UseSubscription(other.ID))
		still(t, h)
	})
	t.Run("switched to after all", func(t *testing.T) {
		h, other := broken(t)
		_ = h.s.UseSubscription(other.ID)
		stands(t, h, EvSubInvalid)
		h.core.validateErr = nil
		must(t, h.s.UseSubscription(other.ID))
		withdrawn(t, h, EvSubInvalid)
	})
	t.Run("deleted by a loaded configuration", func(t *testing.T) {
		h, other := broken(t)
		_ = h.s.UpdateSubscription(other.ID)
		stands(t, h, EvSubInvalid)
		h.s.Raise(NewNotice(EvWiFiFailed, "没能切换到「备用」", "").About(other.ID))
		h.core.validateErr = nil
		doc, _ := h.s.localSyncDoc()
		doc.Subscriptions = slices.DeleteFunc(doc.Subscriptions, func(s syncfile.Subscription) bool { return s.ID == other.ID })
		_, err := h.s.applyDoc(doc, false)
		must(t, err)
		if _, ok := h.s.standing(EvWiFiFailed); ok {
			t.Error("still says it could not switch to a deleted subscription")
		}
		withdrawn(t, h, EvSubInvalid)
	})
	t.Run("content from another device", func(t *testing.T) {
		h, other := broken(t)
		_ = h.s.UpdateSubscription(other.ID)
		stands(t, h, EvSubInvalid)
		a := &dataApplier{s: h.s, bs: datedBundle{}, contentAt: map[string]time.Time{other.ID: time.Now()}}
		a.stampContent()
		withdrawn(t, h, EvSubInvalid)
	})
}

// A core taken over while Lanflow starts ends what the previous run told.
func TestResumedBeforeTakeover(t *testing.T) {
	h := newHarness(t, leftOver(true))
	h.s.resumeNotices([]Notice{NewNotice(EvConnDown, "连接已中断", "")})
	if _, ok := h.s.standing(EvConnDown); !ok {
		t.Fatal("withdrawn before the core runs")
	}
	h.s.bootstrap()
	if h.mgr.adopts != 1 {
		t.Fatalf("adopts=%d", h.mgr.adopts)
	}
	withdrawn(t, h, EvConnDown)
}
