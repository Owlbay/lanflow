package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"lanflow/internal/core"
	"lanflow/internal/model"
	"lanflow/internal/platform/helper"
	"lanflow/internal/platform/perm"
)

// helperTimes shortens how long is waited for a helper. Before the harness is
// made, which has to end first.
func helperTimes(t *testing.T, gone time.Duration) {
	t.Helper()
	every, back, after := helperRecoverEvery, helperBackEvery, helperGoneAfter
	t.Cleanup(func() { helperRecoverEvery, helperBackEvery, helperGoneAfter = every, back, after })
	helperRecoverEvery, helperBackEvery, helperGoneAfter = time.Hour, 20*time.Millisecond, gone
}

func helperIs(h *harness, there bool) {
	h.helper.set(func(f *fakeHelper) { f.installed = there })
}

func (h *harness) runsWithTUN(tun bool) bool {
	st := h.s.Status()
	runner := map[bool]string{true: "helper", false: "exec"}[tun]
	return st.Core == model.CoreRunning && h.mgr.Running() && st.TUN == tun && st.TUNChanging == "" && h.mgr.runnerName() == runner
}

// told are the notices handed out since, without those taken back.
func told(h *harness) map[EventID]bool {
	out := map[EventID]bool{}
	for _, n := range h.s.TakeNotices() {
		if !n.Resolved {
			out[n.Event] = true
		}
	}
	return out
}

// lostCauses are what the manager says when the helper crashed and took the
// core along: it answers no more, or the core said that it ends first.
var lostCauses = map[string]error{
	"no answer": fmt.Errorf("权限组件无响应，%w", core.ErrStateUnknown),
	"core exit": errors.New("Mihomo 已退出"),
}

// The system starts a helper that crashed again some seconds later. Until then
// the core is not started without TUN; the network is a direct one meanwhile.
func TestHelperCrashWaitsForItsReturn(t *testing.T) {
	for name, cause := range lostCauses {
		t.Run(name, func(t *testing.T) {
			helperTimes(t, time.Hour)
			h := tunHandoffHarness(t)
			must(t, h.s.SetSystemProxy(true))
			h.s.TakeNotices()
			starts := mgrStarts(h)
			helperIs(h, false)
			h.mgr.gone()
			h.s.handleCrash(cause)
			stands(t, h, EvHelperSilent)
			time.Sleep(200 * time.Millisecond)
			if st := h.s.Status(); st.Core != model.CoreError || st.SystemProxy || st.TUN || mgrStarts(h) != starts {
				t.Fatalf("while it is away: starts %d, status %+v", mgrStarts(h)-starts, st)
			}
			helperIs(h, true)
			if !waitFor(func() bool { return h.runsWithTUN(true) && h.s.Status().SystemProxy }) || mgrStarts(h) != starts+1 {
				t.Fatalf("once it is back: starts %d, status %+v", mgrStarts(h)-starts, h.s.Status())
			}
			withdrawn(t, h, EvHelperSilent)
			if _, ok := h.s.standing(EvTUNFailed); ok {
				t.Error("TUN is said to be off")
			}
		})
	}
}

// One that does not come back in time leaves the user connected without TUN,
// and told so, not that all is well; TUN is switched on when it does come back.
func TestHelperGoneThenBack(t *testing.T) {
	for name, cause := range lostCauses {
		t.Run(name, func(t *testing.T) {
			helperTimes(t, 200*time.Millisecond)
			h := tunHandoffHarness(t)
			must(t, h.s.SetSystemProxy(true))
			h.s.TakeNotices()
			helperIs(h, false)
			h.mgr.gone()
			h.s.handleCrash(cause)
			if !waitFor(func() bool { return h.runsWithTUN(false) && h.s.Status().SystemProxy }) {
				t.Fatalf("without it: %+v", h.s.Status())
			}
			if ns := told(h); !ns[EvTUNFailed] || ns[EvConnRecovered] {
				t.Errorf("told of %v", ns)
			}
			helperIs(h, true)
			if !waitFor(func() bool { return h.runsWithTUN(true) && h.s.Status().SystemProxy }) {
				t.Fatalf("once it is back: %+v", h.s.Status())
			}
			withdrawn(t, h, EvTUNFailed)
		})
	}
}

// Who turns TUN off meanwhile waits for no helper, and does not get TUN back.
func TestTUNOffWhileHelperIsAway(t *testing.T) {
	t.Run("before the core is back", func(t *testing.T) {
		helperTimes(t, time.Hour)
		h := tunHandoffHarness(t)
		h.s.TakeNotices()
		helperIs(h, false)
		h.mgr.gone()
		h.s.handleCrash(core.ErrStateUnknown)
		must(t, h.s.SetTUN(false))
		if !waitFor(func() bool { return h.runsWithTUN(false) }) {
			t.Fatalf("status %+v", h.s.Status())
		}
		if ns := told(h); ns[EvTUNFailed] || ns[EvConnRecovered] {
			t.Errorf("told of %v", ns)
		}
	})
	t.Run("after", func(t *testing.T) {
		helperTimes(t, time.Hour)
		h := tunHandoffHarness(t)
		helperIs(h, false)
		h.mgr.gone()
		must(t, h.s.RestartCore())
		stands(t, h, EvTUNFailed)
		must(t, h.s.SetTUN(false))
		withdrawn(t, h, EvTUNFailed)
		starts := mgrStarts(h)
		helperIs(h, true)
		h.s.RecheckPermissions()
		time.Sleep(200 * time.Millisecond)
		if !h.runsWithTUN(false) || mgrStarts(h) != starts {
			t.Errorf("starts %d, status %+v", mgrStarts(h)-starts, h.s.Status())
		}
	})
	t.Run("long before", func(t *testing.T) { // the helper runs the core on
		helperTimes(t, time.Hour)
		h := tunHandoffHarness(t)
		must(t, h.s.SetTUN(false))
		h.s.TakeNotices()
		helperIs(h, false)
		h.mgr.gone()
		h.s.handleCrash(core.ErrStateUnknown)
		if ns := told(h); !h.runsWithTUN(false) || !ns[EvConnRecovered] || ns[EvHelperSilent] {
			t.Errorf("told of %v, status %+v", ns, h.s.Status())
		}
	})
	t.Run("before anyone noticed", func(t *testing.T) {
		h := tunHandoffHarness(t)
		helperIs(h, false)
		must(t, h.s.SetTUN(false))
		if !h.runsWithTUN(false) || h.s.Settings().TUN {
			t.Errorf("status %+v", h.s.Status())
		}
	})
}

// A start the user asks for, or the one of the app, does not wait: it goes on
// without TUN, says so, and TUN follows the helper.
func TestStartWhileHelperIsAway(t *testing.T) {
	for name, start := range map[string]func(t *testing.T, h *harness){
		"restart":                    func(t *testing.T, h *harness) { must(t, h.s.RestartCore()) },
		"restart, the core has gone": func(t *testing.T, h *harness) { h.mgr.gone(); must(t, h.s.RestartCore()) },
		"start while it runs":        func(t *testing.T, h *harness) { must(t, h.s.StartCore()) },
		"start":                      func(t *testing.T, h *harness) { must(t, h.s.StopCore()); must(t, h.s.StartCore()) },
		"goes during the start": func(t *testing.T, h *harness) {
			must(t, h.s.StopCore())
			helperIs(h, true)
			h.mgr.mu.Lock()
			h.mgr.startFn = func(core.Spec) error {
				if h.mgr.runner.(namedRunner).name != "helper" {
					return nil
				}
				helperIs(h, false)
				return errors.New("无法连接权限组件")
			}
			h.mgr.mu.Unlock()
			must(t, h.s.StartCore())
			h.mgr.mu.Lock()
			h.mgr.startFn = nil
			h.mgr.mu.Unlock()
		},
		"at launch": func(t *testing.T, h *harness) { must(t, h.s.StopCore()); h.s.bootstrap() },
	} {
		t.Run(name, func(t *testing.T) {
			helperTimes(t, time.Hour)
			h := tunHandoffHarness(t)
			h.s.TakeNotices()
			helperIs(h, false)
			start(t, h)
			if !waitFor(func() bool { return h.runsWithTUN(false) }) || !h.s.Settings().TUN {
				t.Fatalf("without it: %+v", h.s.Status())
			}
			stands(t, h, EvTUNFailed)
			helperIs(h, true)
			if !waitFor(func() bool { return h.runsWithTUN(true) }) {
				t.Fatalf("once it is back: %+v", h.s.Status())
			}
			withdrawn(t, h, EvTUNFailed)
		})
	}
}

type unstoppableMgr struct{ *fakeMgr }

func (m unstoppableMgr) Stop(ctx context.Context) error {
	_ = m.fakeMgr.Stop(ctx)
	return errors.New("无法连接权限组件")
}

// The core outlives its helper a little (the next one ends it), and nobody can
// be asked to stop it: the start waits for the port it holds.
func TestRestartWaitsForTheCoreOfLostHelper(t *testing.T) {
	for name, start := range map[string]func(s *Service) error{"restart": (*Service).RestartCore, "start": (*Service).StartCore} {
		t.Run(name, func(t *testing.T) {
			helperTimes(t, time.Hour)
			h := tunHandoffHarness(t)
			var held atomic.Bool
			held.Store(true)
			h.s.d.portInUse = func(int, bool) bool { return held.Load() }
			h.s.d.waitPortFree = func(context.Context, int, bool, time.Duration) error {
				if held.Load() {
					return errPortListening
				}
				return nil
			}
			h.s.d.mgr = unstoppableMgr{h.mgr}
			h.mgr.mu.Lock()
			h.mgr.startFn = func(core.Spec) error {
				if held.Load() {
					return errors.New("address already in use")
				}
				return nil
			}
			h.mgr.mu.Unlock()
			helperIs(h, false)
			time.AfterFunc(300*time.Millisecond, func() { held.Store(false) })
			must(t, start(h.s))
			if !h.runsWithTUN(false) {
				t.Errorf("status %+v", h.s.Status())
			}
		})
	}
}

// Nobody asked for the restart that brings TUN back: when it leaves the core
// down, the user hears of it.
func TestTUNBackFailsIsTold(t *testing.T) {
	helperTimes(t, time.Hour)
	h := tunHandoffHarness(t)
	must(t, h.s.SetSystemProxy(true))
	helperIs(h, false)
	must(t, h.s.RestartCore())
	stands(t, h, EvTUNFailed)
	setStartErr(h, errors.New("boom"))
	helperIs(h, true)
	stands(t, h, EvConnDown)
	if st := h.s.Status(); st.Core != model.CoreError || st.SystemProxy {
		t.Errorf("status %+v", st)
	}
}

// The helper is back, and something else is in the way: that is the reason then.
func TestTUNStaysOffForAnotherReason(t *testing.T) {
	helperTimes(t, time.Hour)
	h := tunHandoffHarness(t)
	var other atomic.Bool
	h.s.d.otherTUN = func(context.Context) (string, bool) { return "utun9", other.Load() }
	helperIs(h, false)
	must(t, h.s.RestartCore())
	before := stands(t, h, EvTUNFailed)
	other.Store(true)
	helperIs(h, true)
	if !waitFor(func() bool { n, ok := h.s.standing(EvTUNFailed); return ok && n.Raw != before.Raw }) {
		t.Errorf("still for lack of the helper: %+v", before)
	}
	if !h.runsWithTUN(false) {
		t.Errorf("status %+v", h.s.Status())
	}
}

type quickHelper struct {
	*fakeHelper
	up func()
}

func (q *quickHelper) Install(ctx context.Context, o helper.InstallOptions) error {
	err := q.fakeHelper.Install(ctx, o)
	q.up()
	return err
}

// The new helper may answer the poll about the core of the old one before the
// installation is over: that core went with its helper all the same.
func TestNewHelperReportsTheOldCore(t *testing.T) {
	h := oldTUN(t)
	must(t, h.s.SetSystemProxy(true))
	h.s.TakeNotices()
	starts := mgrStarts(h)
	h.s.d.helper = &quickHelper{fakeHelper: h.helper, up: func() {
		h.mgr.gone()
		h.s.handleCrash(errors.New("Mihomo 已退出"))
		if mgrStarts(h) != starts {
			t.Error("taken for a crash")
		}
	}}
	must(t, h.s.RequestPermissions([]Permission{perm.Helper}))
	if !waitFor(func() bool { return h.runsWithTUN(true) && h.s.Status().SystemProxy }) || mgrStarts(h) != starts+1 {
		t.Errorf("starts %d, status %+v", mgrStarts(h)-starts, h.s.Status())
	}
	if ns := told(h); len(ns) != 0 {
		t.Errorf("told of %v", ns)
	}
	// From then on it is a crash again.
	h.mgr.gone()
	h.s.handleCrash(errors.New("exit status 2"))
	if ns := told(h); !h.runsWithTUN(true) || !ns[EvConnRecovered] {
		t.Errorf("a later crash: told of %v, status %+v", ns, h.s.Status())
	}
}

// The TUN in use does not go by how the helper answered the last look: a reload
// for something else keeps it, whether the helper was slow, or is the one of
// before an update of the app.
func TestReloadKeepsTUNInUse(t *testing.T) {
	for name, prepare := range map[string]func(t *testing.T) *harness{
		"slow": func(t *testing.T) *harness {
			h := tunHandoffHarness(t)
			h.helper.set(func(f *fakeHelper) { f.slow = 1 })
			h.s.lookAtPermission(perm.Helper)
			return h
		},
		"of before an update": oldTUN,
	} {
		t.Run(name, func(t *testing.T) {
			h := prepare(t)
			if st := h.s.Status(); !st.TUN || st.TUNAvailable {
				t.Fatalf("before: %+v", st)
			}
			h.s.TakeNotices()
			starts := mgrStarts(h)
			save(t, h, func(set *model.Settings) { set.Advanced.IPv6 = !set.Advanced.IPv6 })
			in, _, err := h.s.buildInput(composeArgs{})
			must(t, err)
			if st := h.s.Status(); !st.TUN || !in.Managed.TUN || mgrStarts(h) != starts {
				t.Errorf("composed with TUN %v, status %+v", in.Managed.TUN, st)
			}
			h.s.refreshHelper()
			if ns := told(h); len(ns) != 0 {
				t.Errorf("told of %v", ns)
			}
		})
	}
}

type refusingStager struct{ core.Runner }

func (refusingStager) StageConfig(context.Context, core.Spec) (string, error) {
	return "", helper.ErrNotRunning
}

type refusingStagerCore struct{ *fakeCore }

func (c refusingStagerCore) HelperRunner() core.Runner {
	return refusingStager{c.fakeCore.HelperRunner()}
}

// A config that cannot be handed to the helper is a reload that failed: the core
// goes on with the one it has, TUN included.
func TestReloadWithoutHelperFails(t *testing.T) {
	h := tunHandoffHarness(t)
	h.s.d.core = refusingStagerCore{h.core}
	helperIs(h, false)
	h.s.lookAtPermission(perm.Helper)
	before, err := os.ReadFile(h.s.runtime)
	must(t, err)
	set := h.s.Settings()
	set.Advanced.IPv6 = !set.Advanced.IPv6
	if err := h.s.SaveSettings(set); err == nil {
		t.Error("no error")
	}
	after, _ := os.ReadFile(h.s.runtime)
	if st := h.s.Status(); !st.TUN || st.Core != model.CoreRunning || !bytes.Equal(before, after) {
		t.Errorf("status %+v, config changed %v", st, !bytes.Equal(before, after))
	}
}

// What is told goes by whether TUN is on, not by who runs the core.
func TestOldHelperToldOnceTUNIsOff(t *testing.T) {
	h := oldTUN(t)
	h.s.TakeNotices()
	h.s.mu.Lock()
	h.s.state.runningTUN = false // as after a switch that failed half way
	h.s.mu.Unlock()
	h.s.refreshHelper()
	stands(t, h, EvHelperReinstall)
}

// A helper that crashes again and again is not waited for without end, however
// long it takes to be back. Then it is up to the user.
func TestHelperCrashLoopEnds(t *testing.T) {
	for name, tc := range map[string]struct {
		gone time.Duration
		late bool
	}{
		"back at once":                 {gone: time.Hour},
		"back after the core is again": {gone: 40 * time.Millisecond, late: true},
	} {
		t.Run(name, func(t *testing.T) {
			helperTimes(t, tc.gone)
			h := tunHandoffHarness(t)
			crashed := func() {
				helperIs(h, false)
				h.mgr.gone()
				h.s.handleCrash(core.ErrStateUnknown)
			}
			crashes, ended := 0, false
			for ; crashes < 3*crashMaxAttempts && !ended; crashes++ {
				crashed()
				if _, ok := h.s.standing(EvConnDown); ok {
					ended = true
					break
				}
				if tc.late {
					if !waitFor(func() bool { return h.runsWithTUN(false) }) {
						t.Fatalf("without it: %+v", h.s.Status())
					}
					h.s.mu.Lock() // long, which says nothing of the helper
					h.s.state.st.StartedAt = time.Now().Add(-time.Hour)
					h.s.mu.Unlock()
				}
				helperIs(h, true)
				if !waitFor(func() bool {
					h.s.mu.Lock()
					spent := h.s.state.crashAttempts >= crashMaxAttempts
					h.s.mu.Unlock()
					ended = tc.late && spent && h.runsWithTUN(false)
					return ended || h.runsWithTUN(true)
				}) {
					t.Fatalf("back: %+v", h.s.Status())
				}
			}
			if !ended {
				t.Fatalf("no end after %d crashes", crashes)
			}
			starts := mgrStarts(h)
			helperIs(h, true)
			h.s.RecheckPermissions()
			time.Sleep(200 * time.Millisecond)
			if mgrStarts(h) != starts || h.s.Status().TUN {
				t.Errorf("it goes on: starts %d, status %+v", mgrStarts(h)-starts, h.s.Status())
			}
			if tc.late {
				if _, ok := h.s.standing(EvTUNFailed); !ok || crashes*2 > crashMaxAttempts+1 {
					t.Errorf("crashes %d, told %v", crashes, ok)
				}
			} else if n, _ := h.s.standing(EvConnDown); crashes != crashMaxAttempts || !strings.Contains(n.Detail, "已停止自动重启") {
				t.Errorf("crashes %d, notice %+v", crashes, n)
			}
			// The user has it tried again.
			must(t, h.s.RestartCore())
			if !h.runsWithTUN(true) {
				t.Errorf("by the user: %+v", h.s.Status())
			}
			crashed()
			helperIs(h, true)
			if !waitFor(func() bool { return h.runsWithTUN(true) }) {
				t.Errorf("a crash after that: %+v", h.s.Status())
			}
		})
	}
}

// spentHelper is a core without TUN whose helper is back, but was away too often
// to be used again unasked.
func spentHelper(t *testing.T, h *harness) {
	t.Helper()
	helperIs(h, false)
	must(t, h.s.RestartCore())
	h.s.lookAtPermission(perm.Helper)
	h.s.mu.Lock()
	h.s.state.crashAttempts, h.s.state.crashWindowStart, h.s.state.lastAutoStart = crashMaxAttempts, time.Now(), time.Now()
	h.s.mu.Unlock()
	helperIs(h, true)
	h.s.RecheckPermissions()
	time.Sleep(200 * time.Millisecond)
	if !h.runsWithTUN(false) || !h.s.TUNHelperInstalled() {
		t.Fatalf("not spent: %+v", h.s.Status())
	}
	stands(t, h, EvTUNFailed)
}

// Another core in place of one that ran without TUN for lack of the helper has
// the TUN that the status says.
func TestSwitchCoreAfterHelperWasSpent(t *testing.T) {
	helperTimes(t, time.Hour)
	h := newHarness(t, func(h *harness) { h.core.findFn = realFind })
	twoCores(t, h)
	installHelper(t, h)
	must(t, h.s.SetTUN(true))
	must(t, h.s.StartCore())
	spentHelper(t, h)
	if hasTUN(h.s.runtime) {
		t.Fatal("the config has TUN already")
	}
	must(t, h.s.UseCore("v1.19.33"))
	if !h.runsWithTUN(true) || !hasTUN(h.s.runtime) {
		t.Errorf("TUN in the config %v, status %+v", hasTUN(h.s.runtime), h.s.Status())
	}
	if _, ok := h.s.standing(EvTUNFailed); ok {
		t.Error("still told that TUN is off")
	}
}

// The user has TUN used again: what crashed before counts no more.
func TestCrashAfterTUNByTheUser(t *testing.T) {
	for name, again := range map[string]func(t *testing.T, h *harness){
		"try again": func(t *testing.T, h *harness) { must(t, h.s.SetTUN(true)) },
		"install": func(t *testing.T, h *harness) {
			helperIs(h, false)
			h.s.lookAtPermission(perm.Helper)
			installHelper(t, h)
		},
	} {
		t.Run(name, func(t *testing.T) {
			helperTimes(t, time.Hour)
			h := tunHandoffHarness(t)
			spentHelper(t, h)
			again(t, h)
			if !waitFor(func() bool { return h.runsWithTUN(true) }) {
				t.Fatalf("status %+v", h.s.Status())
			}
			h.mgr.gone()
			h.s.handleCrash(errors.New("exit status 2"))
			if n, ok := h.s.standing(EvConnDown); ok {
				t.Errorf("one crash ended it: %+v", n)
			}
			if !waitFor(func() bool { return h.runsWithTUN(true) }) {
				t.Errorf("not started again: %+v", h.s.Status())
			}
		})
	}
}

// What the user installs is used, however often the last one crashed.
func TestInstalledHelperIsUsedAfterCrashes(t *testing.T) {
	helperTimes(t, time.Hour)
	h := tunHandoffHarness(t)
	helperIs(h, false)
	must(t, h.s.RestartCore())
	h.s.lookAtPermission(perm.Helper)
	h.s.mu.Lock()
	h.s.state.crashAttempts, h.s.state.crashWindowStart, h.s.state.lastAutoStart = crashMaxAttempts, time.Now(), time.Now()
	h.s.mu.Unlock()
	installHelper(t, h)
	if !waitFor(func() bool { return h.runsWithTUN(true) }) {
		t.Errorf("status %+v", h.s.Status())
	}
}
