package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"lanflow/internal/core"
	"lanflow/internal/model"
	"lanflow/internal/platform/helper"
	"lanflow/internal/platform/helper/service"
	"lanflow/internal/platform/perm"
)

// installHelper has the user agree to install the helper.
func installHelper(t *testing.T, h *harness) {
	t.Helper()
	must(t, h.s.RequestPermissions([]Permission{perm.Helper}))
}

// lacksHelper reports whether err says that the user has to install the helper.
func lacksHelper(err error) bool {
	e, ok := AuthNeeded(err)
	return ok && e.Permission == perm.Helper && e.Op == "" && e.CanAsk()
}

func (f *fakeCtrl) reloadCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reloads
}

func (h *fakeHelper) set(fn func(h *fakeHelper)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	fn(h)
}

// oldHelper makes h one of another version.
func oldHelper(h *fakeHelper) {
	h.installed = true
	h.checkErr = &helper.VersionError{Kind: helper.ErrVersionMismatch, Installed: "0.9.0", Bundled: "1.0.0"}
}

// gone has the core end by itself; the manager says nothing of it.
func (m *fakeMgr) gone() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.running = false
}

// withTUN has TUN on, through an installed helper.
func withTUN(h *harness) {
	h.helper.set(func(f *fakeHelper) { f.installed = true })
	h.s.refreshHelper()
	if err := h.s.SetTUN(true); err != nil {
		panic(err)
	}
}

// helperCancelCases: installing the helper, for whatever was clicked, and
// removing it.
var helperCancelCases = map[string]cancelCase{
	"install": {
		prepare: func(h *harness) { h.helper.installErr = helper.ErrCanceled },
		do:      func(h *harness) error { return h.s.RequestPermissions([]Permission{perm.Helper}) },
	},
	"turn TUN on": {
		prepare: func(h *harness) { h.helper.installErr = helper.ErrCanceled },
		do: func(h *harness) error { // as env.SetTUN does
			if err := h.s.SetTUN(true); !lacksHelper(err) {
				return fmt.Errorf("SetTUN: %v", err)
			}
			return h.s.RequestPermissions([]Permission{perm.Helper})
		},
	},
	"reinstall": {
		prepare: func(h *harness) {
			withTUN(h)
			h.helper.set(func(f *fakeHelper) { oldHelper(f); f.installErr = helper.ErrCanceled })
			if h.s.running() {
				_ = h.s.StopCore()
				h.s.refreshHelper()
				_ = h.s.StartCore()
			}
			h.s.refreshHelper()
		},
		do: func(h *harness) error { return h.s.RequestPermissions([]Permission{perm.Helper}) },
	},
	"remove": {
		prepare: func(h *harness) {
			withTUN(h)
			h.helper.set(func(f *fakeHelper) { f.removeErr = helper.ErrCanceled })
		},
		do: func(h *harness) error { return h.s.RunPermissionOp(perm.RemoveHelper) },
	},
}

// An installation that fails is not one the user canceled: it says so, and why.
func TestInstallHelperFails(t *testing.T) {
	h := newHarness(t, nil)
	h.helper.installErr = errors.New("boom")
	err := h.s.RequestPermissions([]Permission{perm.Helper})
	if err == nil || errors.Is(err, ErrAuthCanceled) || err.Error() != "安装没有完成：boom" {
		t.Fatalf("err = %v", err)
	}
}

type waitingHelper struct {
	*fakeHelper
	asked chan context.Context
}

func (h *waitingHelper) Install(ctx context.Context, _ helper.InstallOptions) error {
	h.asked <- ctx
	<-ctx.Done()
	return ctx.Err()
}

// The wait for the password counts toward no time limit, and ends with what
// the user clicked.
func TestInstallHelperWaits(t *testing.T) {
	h := newHarness(t, nil)
	asked := make(chan context.Context, 1)
	h.s.d.helper = &waitingHelper{fakeHelper: h.helper, asked: asked}
	done := later(func() error { return h.s.RequestPermissions([]Permission{perm.Helper}) })
	ctx := <-asked
	if at, ok := ctx.Deadline(); ok {
		t.Errorf("the user has until %v", at)
	}
	must(t, h.s.CancelPermission(perm.Helper))
	if err := result(t, done); !errors.Is(err, ErrAuthCanceled) {
		t.Errorf("err = %v", err)
	}
	if !waitFor(h.s.nothingPrompts) { // which goes on behind the answer
		t.Error("the prompt is still there")
	}
}

// A helper that is there and slow to answer is not to be installed again.
func TestSilentHelperIsNotInstalledAgain(t *testing.T) {
	h := newHarness(t, func(h *harness) { h.helper.installed = true })
	h.helper.set(func(f *fakeHelper) { f.slow = 100 })
	if err := h.s.SetTUN(true); err == nil || lacksHelper(err) || !strings.Contains(err.Error(), "暂时无法连接") {
		t.Fatalf("err = %v", err)
	}
	h.helper.set(func(f *fakeHelper) { f.slow = 0 })
	must(t, h.s.SetTUN(true))
}

// An agent gets no prompt. What it called for is left for the user, who is
// told that the helper does not fit rather than that there is none.
func TestAgentNeverInstallsHelper(t *testing.T) {
	h := newHarness(t, func(h *harness) { oldHelper(h.helper) })
	h.s.refreshHelper()
	for name, call := range map[string]func() error{
		"SetTUN":  func() error { return h.s.SetTUN(true) },
		"install": h.s.InstallTUNHelper,
		"settings": func() error {
			set := h.s.Settings()
			set.TUN = true
			return h.s.SaveSettings(set)
		},
	} {
		err := call()
		if !lacksHelper(err) || !strings.Contains(err.Error(), "需要重新安装权限组件") {
			t.Fatalf("%s: %v", name, err)
		}
		e, _ := AuthNeeded(err)
		h.s.SkippedForAgent(e)
	}
	if n := stands(t, h, EvAuthNeeded); n.Title != "需要重新安装权限组件" || n.Subject != string(perm.Helper) {
		t.Errorf("notice %+v", n)
	}
	e, ok := AuthNeeded(h.s.UninstallTUNHelper())
	if !ok || e.Op != perm.RemoveHelper {
		t.Fatalf("uninstall: %v", e)
	}
	if len(h.helper.installs) != 0 || !h.helper.installed || h.s.Settings().TUN {
		t.Fatal("something was done")
	}
}

type reportingHelper struct {
	*fakeHelper
	gone func()
}

func (h *reportingHelper) Uninstall(ctx context.Context) error {
	err := h.fakeHelper.Uninstall(ctx)
	h.gone()
	return err
}

// Removing the helper takes the core it runs along. TUN is off then, and the
// core goes on without the helper, with the system proxy as it was: whether
// the service hears of the core's end before, or not at all.
func TestRemoveHelperKeepsConnection(t *testing.T) {
	for _, tun := range []bool{true, false} {
		for _, reported := range []bool{true, false} {
			t.Run(fmt.Sprintf("TUN=%v/reported=%v", tun, reported), func(t *testing.T) {
				h := tunHandoffHarness(t)
				must(t, h.s.SetSystemProxy(true))
				if !tun { // the helper runs the core on
					must(t, h.s.SetTUN(false))
				}
				if h.mgr.runnerName() != "helper" {
					t.Fatal("the helper does not run the core")
				}
				h.s.TakeNotices()
				h.s.d.helper = &reportingHelper{fakeHelper: h.helper, gone: func() {
					h.mgr.gone()
					if reported { // while Uninstall still waits for the helper to be gone
						h.s.handleCrash(core.ErrStateUnknown)
					}
				}}
				must(t, h.s.RunPermissionOp(perm.RemoveHelper))
				st := h.s.Status()
				if st.Core != model.CoreRunning || st.TUN || !st.SystemProxy || h.mgr.runnerName() != "exec" || h.s.Settings().TUN || h.s.TUNHelperInstalled() || st.TUNChanging != "" {
					t.Errorf("runner %s, TUN set %v, status %+v", h.mgr.runnerName(), h.s.Settings().TUN, st)
				}
				if h.stray.stops != 0 {
					t.Error("the core was looked for with the helper that is gone")
				}
				if ns := h.s.TakeNotices(); len(ns) != 0 {
					t.Errorf("told of %+v", ns)
				}
			})
		}
	}
}

// brokenHelper is gone after whatever is done to it, which fails.
type brokenHelper struct {
	*fakeHelper
	lost func()
}

func (h *brokenHelper) Install(context.Context, helper.InstallOptions) error {
	return h.Uninstall(context.Background())
}

func (h *brokenHelper) Uninstall(context.Context) error {
	h.set(func(f *fakeHelper) { f.installed, f.checkErr = false, nil })
	h.lost()
	return errors.New("boom")
}

// An installation or a removal that fails half way, with the core gone, does
// not leave the user without a connection.
func TestHelperChangeFailsHalfWay(t *testing.T) {
	for name, do := range map[string]func(h *harness) error{
		"remove": func(h *harness) error { return h.s.RunPermissionOp(perm.RemoveHelper) },
		"install": func(h *harness) error {
			h.helper.set(oldHelper)
			return h.s.RequestPermissions([]Permission{perm.Helper})
		},
	} {
		t.Run(name, func(t *testing.T) {
			helperTimes(t, time.Hour)
			h := tunHandoffHarness(t)
			must(t, h.s.SetSystemProxy(true))
			h.s.TakeNotices()
			h.s.d.helper = &brokenHelper{fakeHelper: h.helper, lost: func() {
				h.mgr.gone()
				h.s.handleCrash(core.ErrStateUnknown) // which leaves it to whoever changes the helper
				if h.s.Status().Core != model.CoreRunning {
					t.Error("taken for a crash meanwhile")
				}
			}}
			if err := do(h); err == nil || errors.Is(err, ErrAuthCanceled) || !strings.Contains(err.Error(), "boom") {
				t.Fatalf("err = %v", err)
			}
			if !waitFor(func() bool {
				st := h.s.Status()
				return h.mgr.Running() && st.Core == model.CoreRunning && st.SystemProxy && !st.TUN
			}) {
				t.Fatalf("status %+v", h.s.Status())
			}
			if h.mgr.runnerName() != "exec" {
				t.Errorf("through %s", h.mgr.runnerName())
			}
			if n := stands(t, h, EvTUNFailed); n.Title != "TUN 模式未开启" {
				t.Errorf("notice %+v", n)
			}
			if _, ok := h.s.standing(EvConnRecovered); ok {
				t.Error("told that all is well")
			}
			helperIs(h, true)
			if !waitFor(func() bool { return h.runsWithTUN(true) }) {
				t.Fatalf("once the helper is back: %+v", h.s.Status())
			}
			withdrawn(t, h, EvTUNFailed)
		})
	}
}

type heldHelper struct {
	*fakeHelper
	prompt, answer chan struct{}
}

func (h *heldHelper) Uninstall(context.Context) error {
	close(h.prompt)
	<-h.answer
	return helper.ErrCanceled
}

// A crash while the user looks at the prompt is one, and is recovered from at
// once: the helper is still there.
func TestCrashDuringHelperPrompt(t *testing.T) {
	h := tunHandoffHarness(t)
	prompt, answer := make(chan struct{}), make(chan struct{})
	h.s.d.helper = &heldHelper{fakeHelper: h.helper, prompt: prompt, answer: answer}
	done := later(func() error { return h.s.RunPermissionOp(perm.RemoveHelper) })
	<-prompt
	starts := mgrStarts(h)
	h.mgr.gone()
	h.s.handleCrash(errors.New("boom"))
	if st := h.s.Status(); mgrStarts(h) != starts+1 || st.Core != model.CoreRunning || !st.TUN {
		t.Errorf("not restarted: %+v", st)
	}
	close(answer)
	if err := result(t, done); !errors.Is(err, ErrAuthCanceled) {
		t.Fatalf("err = %v", err)
	}
	if st := h.s.Status(); !st.TUN || st.Core != model.CoreRunning {
		t.Errorf("status %+v", st)
	}
}

// An update of the app takes a running TUN over from the helper of before
// (takeover.go). TUN is on then, and nothing is to be told, until the core has
// to be started again, which that helper no longer does.
func TestTakenOverTUNOfOldHelper(t *testing.T) {
	h := newHarness(t, func(h *harness) { leftOver(true)(h); oldHelper(h.helper) })
	h.s.bootstrap()
	if st := h.s.Status(); !st.TUN || !st.HelperReinstall {
		t.Fatalf("taken over: %+v", st)
	}
	if ns := reinstallNotices(h.s); len(ns) != 0 {
		t.Fatalf("told that TUN is off: %+v", ns)
	}
	must(t, h.s.RestartCore())
	if ns := reinstallNotices(h.s); len(ns) != 1 || h.s.Status().TUN {
		t.Fatalf("TUN %v, notices %+v", h.s.Status().TUN, ns)
	}
	must(t, h.s.RestartCore())
	if ns := reinstallNotices(h.s); len(ns) != 0 {
		t.Fatalf("told again: %+v", ns)
	}
}

// Installing over a helper that still runs the core ends that core, which is
// brought back with TUN.
func TestReinstallUnderRunningTUN(t *testing.T) {
	h := newHarness(t, func(h *harness) { leftOver(true)(h); oldHelper(h.helper) })
	h.s.bootstrap()
	h.s.TakeNotices()
	starts := mgrStarts(h)
	h.stray.mu.Lock()
	h.stray.found = false // the new helper runs nothing
	h.stray.mu.Unlock()
	installHelper(t, h)
	if st := h.s.Status(); !st.TUN || st.Core != model.CoreRunning || mgrStarts(h) != starts+1 || h.mgr.runnerName() != "helper" {
		t.Errorf("%d starts through %s, status %+v", mgrStarts(h)-starts, h.mgr.runnerName(), st)
	}
	if ns := h.s.TakeNotices(); slices.ContainsFunc(ns, func(n Notice) bool { return !n.Resolved }) {
		t.Errorf("told of %+v", ns)
	}
}

// What went wrong after the installation stays with the permission until TUN
// runs, or is no longer wanted.
func TestHelperProblemEnds(t *testing.T) {
	for _, on := range []bool{true, false} {
		h := newHarness(t, nil)
		withTUN(h)
		h.helper.set(func(f *fakeHelper) { f.installed = false })
		h.s.lookAtPermission(perm.Helper)
		must(t, h.s.StartCore()) // without TUN
		h.tunOf = "OtherVPN"
		if err := h.s.RequestPermissions([]Permission{perm.Helper}); err == nil || !strings.Contains(err.Error(), "OtherVPN") {
			t.Fatalf("err = %v", err)
		}
		if p, _ := statusOf(h, perm.Helper); p.Problem == "" {
			t.Fatalf("status %+v", p)
		}
		h.tunOf = ""
		must(t, h.s.SetTUN(on))
		if p, _ := statusOf(h, perm.Helper); p.Problem != "" || p.State != perm.Allowed {
			t.Errorf("TUN %v: status %+v", on, p)
		}
	}
}

// The helper stops answering before its core has ended, which then holds the
// proxy port for up to 2*StopGrace: that is no other program's. The core is
// started again once it is free, with the system proxy as it was.
func TestRemoveHelperWaitsForPort(t *testing.T) {
	if helperCoreEnds < 2*service.StopGrace {
		t.Errorf("waits %v, the helper gives its core %v", helperCoreEnds, 2*service.StopGrace)
	}
	for _, tc := range []struct {
		name  string
		hold  time.Duration // 0: for good, by another program
		fails bool          // the removal, with the helper gone
	}{
		{"300ms", 300 * time.Millisecond, false},
		{"1.5s", 1500 * time.Millisecond, false},
		{"6s", 6 * time.Second, false},
		{"removal fails", 1500 * time.Millisecond, true},
		{"another program", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := tunHandoffHarness(t)
			must(t, h.s.SetSystemProxy(true))
			h.s.TakeNotices()
			// A real listener, looked at the way the service does.
			l, err := net.Listen("tcp4", "127.0.0.1:0")
			must(t, err)
			defer l.Close()
			port := l.Addr().(*net.TCPAddr).Port
			h.s.mu.Lock()
			h.s.state.settings.MixedPort = port
			h.s.mu.Unlock()
			h.s.d.portInUse, h.s.d.waitPortFree, h.s.d.portListening = tcpPortInUse, waitTCPPortFree, tcpPortListening
			if tc.hold == 0 {
				h.s.helperCoreEnds = time.Second
			}
			gone := func() {
				h.mgr.gone()
				if tc.hold > 0 {
					time.AfterFunc(tc.hold, func() { _ = l.Close() })
				}
			}
			h.s.d.helper = &reportingHelper{fakeHelper: h.helper, gone: gone}
			if tc.fails {
				h.s.d.helper = &brokenHelper{fakeHelper: h.helper, lost: gone}
			}
			start := time.Now()
			err = h.s.RunPermissionOp(perm.RemoveHelper)
			if tc.hold == 0 {
				st := h.s.Status()
				if err == nil || !strings.Contains(err.Error(), "已被其他程序") || st.Core != model.CoreError || st.CoreErrorKind != model.CoreErrorPort || st.SystemProxy || h.mgr.Running() {
					t.Errorf("err = %v, status %+v", err, st)
				}
				if d := time.Since(start); d > 8*time.Second {
					t.Errorf("told after %v", d)
				}
				return
			}
			if tc.fails != (err != nil) {
				t.Fatalf("err = %v", err)
			}
			if !waitFor(func() bool {
				st := h.s.Status()
				return h.mgr.Running() && st.Core == model.CoreRunning && st.SystemProxy && !st.TUN
			}) {
				t.Fatalf("status %+v", h.s.Status())
			}
			if d := time.Since(start); d < tc.hold {
				t.Errorf("started after %v on a port held for %v", d, tc.hold)
			}
			for _, n := range h.s.TakeNotices() {
				if !n.Resolved && !tc.fails {
					t.Errorf("told of %+v", n)
				}
			}
		})
	}
}

// The next core may run through a helper again, one just installed anew: the
// port of the one before is waited for all the same.
func TestRestartOffHelperWaitsForPort(t *testing.T) {
	for _, hold := range []time.Duration{300 * time.Millisecond, 0} {
		h := tunHandoffHarness(t)
		var freeAt atomic.Int64
		freeAt.Store(time.Now().Add(hold).UnixNano())
		held := func() bool { return hold == 0 || time.Now().UnixNano() < freeAt.Load() }
		h.s.d.portInUse = func(int, bool) bool { return held() }
		h.s.d.portListening = func(int) bool { return held() }
		h.s.d.waitPortFree = func(ctx context.Context, _ int, _ bool, d time.Duration) error {
			ctx, cancel := context.WithTimeout(ctx, d)
			defer cancel()
			return waitPortRelease(ctx, time.Millisecond, held, held)
		}
		if hold == 0 {
			h.s.helperCoreEnds = 300 * time.Millisecond
		}
		h.mgr.gone()
		h.s.opMu.Lock()
		err := h.s.restartOffHelperLocked()
		h.s.opMu.Unlock()
		st := h.s.Status()
		if hold == 0 {
			if err == nil || !strings.Contains(err.Error(), "已被其他程序") {
				t.Errorf("another program's: %v", err)
			}
		} else if err != nil || st.Core != model.CoreRunning || !st.TUN || h.mgr.runnerName() != "helper" {
			t.Errorf("err = %v, status %+v", err, st)
		}
	}
}

// slowToClose is a prompt that is still on its way out after it was called off
// in the app.
type slowToClose struct {
	*fakeHelper
	shown  chan struct{}
	closed chan struct{}
	first  atomic.Bool
}

func (h *slowToClose) Install(ctx context.Context, o helper.InstallOptions) error {
	h.shown <- struct{}{}
	if h.first.CompareAndSwap(false, true) {
		<-ctx.Done()
		<-h.closed
		return ctx.Err()
	}
	return h.fakeHelper.Install(ctx, o)
}

// A click right after the installation was called off in the app gets a prompt
// of its own: nobody has answered the one before.
func TestInstallAgainWhileCanceling(t *testing.T) {
	h := newHarness(t, nil)
	p := &slowToClose{fakeHelper: h.helper, shown: make(chan struct{}, 2), closed: make(chan struct{})}
	h.s.d.helper = p
	ask := func() error { return h.s.RequestPermissions([]Permission{perm.Helper}) }
	first := later(ask)
	<-p.shown
	must(t, h.s.CancelPermission(perm.Helper))
	if err := result(t, first); !errors.Is(err, ErrAuthCanceled) {
		t.Fatalf("err = %v", err)
	}
	again := later(ask)
	if !waitFor(func() bool { st, _ := statusOf(h, perm.Helper); return st.Waiting }) {
		t.Fatal("not asked for again")
	}
	close(p.closed)
	must(t, result(t, again))
	if len(p.shown) != 1 || !h.s.TUNHelperInstalled() {
		t.Errorf("%d more prompts, installed %v", len(p.shown), h.s.TUNHelperInstalled())
	}
}

// ---- called off when the user had agreed ----

// agreedHelper is a helper whose user has typed the password: what they agreed
// to goes on, whatever becomes of who asked, as a command that runs as root
// does. It was called off without anybody knowing that, or with tells, as on a
// system that does tell.
type agreedHelper struct {
	*fakeHelper
	h        *harness
	port     net.Listener  // the core's
	silent   time.Duration // until the old helper answers no more
	hold     time.Duration // and from then until its core lets go of the port
	fails    bool          // it changes nothing
	tells    bool
	agreed   chan struct{} // one for each prompt
	running  atomic.Int32  // commands
	together atomic.Bool   // two of them
}

func newAgreedHelper(t *testing.T, h *harness) *agreedHelper {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	must(t, err)
	t.Cleanup(func() { _ = l.Close() })
	h.s.mu.Lock()
	h.s.state.settings.MixedPort = l.Addr().(*net.TCPAddr).Port
	h.s.state.st.MixedPort = h.s.state.settings.MixedPort
	h.s.mu.Unlock()
	h.s.d.portInUse, h.s.d.waitPortFree, h.s.d.portListening = tcpPortInUse, waitTCPPortFree, tcpPortListening
	p := &agreedHelper{fakeHelper: h.helper, h: h, port: l, agreed: make(chan struct{}, 9)}
	h.s.d.helper = p
	h.s.d.mgr = &helperBoundMgr{h.mgr, h}
	h.mgr.mu.Lock()
	h.mgr.startFn = func(core.Spec) error {
		if r, ok := h.mgr.runner.(namedRunner); ok && r.name == "helper" && h.helper.Check(context.Background()) != nil {
			return errors.New("无法连接权限组件")
		}
		if h.helper.Check(context.Background()) != nil && tcpPortListening(l.Addr().(*net.TCPAddr).Port) {
			return errors.New("the old core has the port")
		}
		return nil
	}
	h.mgr.mu.Unlock()
	return p
}

// helperBoundMgr is a manager whose core ends with the helper that runs it:
// the first Stop finds nobody to tell.
type helperBoundMgr struct {
	*fakeMgr
	h *harness
}

func (m *helperBoundMgr) Stop(ctx context.Context) error {
	lost := m.Running() && m.runnerName() == "helper" && errors.Is(m.h.helper.Check(ctx), helper.ErrNotRunning)
	_ = m.fakeMgr.Stop(ctx)
	if lost {
		return errors.New("无法连接权限组件")
	}
	return nil
}

func (p *agreedHelper) run(ctx context.Context, install bool) error {
	if p.running.Add(1) > 1 {
		p.together.Store(true)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer p.running.Add(-1)
		time.Sleep(p.silent)
		if p.fails {
			return
		}
		p.set(func(f *fakeHelper) { f.installed, f.checkErr = false, nil })
		time.AfterFunc(p.hold, func() { _ = p.port.Close() })
		time.AfterFunc(2500*time.Millisecond, func() { // three refusals, a second apart
			if p.h.mgr.Running() && p.h.mgr.runnerName() == "helper" && p.h.helper.Check(context.Background()) != nil {
				p.h.mgr.gone()
				p.h.s.handleCrash(fmt.Errorf("权限组件无响应，%w", core.ErrStateUnknown))
			}
		})
		time.Sleep(p.hold)
		if install {
			p.set(func(f *fakeHelper) { f.installed = true })
		}
	}()
	if p.tells {
		perm.Agreed(ctx)
	}
	p.agreed <- struct{}{}
	if p.tells {
		<-done
		return nil
	}
	ended := done
	if p.fails {
		ended = nil
	}
	select {
	case <-ctx.Done():
		return fmt.Errorf("%w: %w", helper.ErrCanceled, ctx.Err())
	case <-ended:
		return nil
	}
}

// Check needs its ctx, as the real one does.
func (p *agreedHelper) Check(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("%w: %w", helper.ErrNotRunning, err)
	}
	return p.fakeHelper.Check(ctx)
}

func (p *agreedHelper) Uninstall(ctx context.Context) error { return p.run(ctx, false) }
func (p *agreedHelper) Install(ctx context.Context, _ helper.InstallOptions) error {
	return p.run(ctx, true)
}

// oldTUN is a service whose TUN runs through a helper that does not fit any
// more, so that it is to be installed again.
func oldTUN(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t, func(h *harness) { leftOver(true)(h); oldHelper(h.helper) })
	h.s.bootstrap()
	h.stray.mu.Lock()
	h.stray.found = false // the new helper runs nothing
	h.stray.mu.Unlock()
	return h
}

// Once the user has agreed, what counts is what becomes of the helper, not that
// it was called off in the app or the window closed: the core is brought back,
// with the system proxy, and TUN stands as the helper does.
func TestCalledOffAfterAgreeing(t *testing.T) {
	for _, install := range []bool{false, true} {
		for _, late := range []bool{false, true} { // the helper answers no more by then
			for _, hold := range []time.Duration{500 * time.Millisecond, 4 * time.Second, 5 * time.Second} {
				for _, window := range []bool{false, true} {
					if window && hold > time.Second {
						continue
					}
					t.Run(fmt.Sprintf("install=%v/late=%v/%v/window=%v", install, late, hold, window), func(t *testing.T) {
						t.Parallel()
						var h *harness
						if install {
							h = oldTUN(t)
						} else {
							h = tunHandoffHarness(t)
						}
						must(t, h.s.SetSystemProxy(true))
						h.s.TakeNotices()
						p := newAgreedHelper(t, h)
						p.hold = hold
						at := 200 * time.Millisecond
						if p.silent = 500 * time.Millisecond; late {
							at, p.silent = 300*time.Millisecond, 50*time.Millisecond
						}
						win, closeWin := context.WithCancel(context.Background())
						defer closeWin()
						done := later(func() error {
							if install {
								return h.s.RequestPermissionsFrom(win, []Permission{perm.Helper})
							}
							return h.s.RunPermissionOpFrom(win, perm.RemoveHelper)
						})
						<-p.agreed
						time.Sleep(at)
						if window {
							closeWin()
						} else {
							must(t, h.s.CancelPermission(perm.Helper))
						}
						off := time.Now()
						if err := result(t, done); !errors.Is(err, ErrAuthCanceled) {
							t.Errorf("err = %v", err)
						}
						if d := time.Since(off); d > time.Second {
							t.Errorf("waited on for %v", d)
						}
						if st, _ := statusOf(h, perm.Helper); st.Waiting {
							t.Error("still shows that it waits")
						}
						stands := func() bool {
							st := h.s.Status()
							return st.Core == model.CoreRunning && st.SystemProxy && h.mgr.Running() && st.TUN == install && h.s.nothingPrompts() && !h.s.helperChanging.Load()
						}
						if !waitFor(stands) {
							t.Fatalf("status %+v", h.s.Status())
						}
						time.Sleep(time.Until(off.Add(3 * time.Second))) // the report of the core's end has come
						if !stands() || h.s.Settings().TUN != install || h.s.TUNHelperInstalled() != install {
							t.Errorf("TUN set %v, status %+v", h.s.Settings().TUN, h.s.Status())
						}
						if want := map[bool]string{false: "exec", true: "helper"}[install]; h.mgr.runnerName() != want {
							t.Errorf("through %s", h.mgr.runnerName())
						}
						for _, n := range h.s.TakeNotices() {
							if !n.Resolved {
								t.Errorf("told of %+v", n)
							}
						}
						must(t, h.s.StartCore())
					})
				}
			}
		}
	}
}

// Nothing comes of it, and the user had agreed to nothing as far as anybody
// can tell: that is that, after a while, and TUN has not been touched.
func TestCalledOffAndNothingChanged(t *testing.T) {
	h := tunHandoffHarness(t)
	must(t, h.s.SetSystemProxy(true))
	p := newAgreedHelper(t, h)
	p.fails = true
	h.s.helperChangeEnds = 400 * time.Millisecond
	starts := mgrStarts(h)
	for _, ask := range []func() error{
		func() error { return h.s.RunPermissionOp(perm.RemoveHelper) },
		func() error { return h.s.RunPermissionOp(perm.RemoveHelper) }, // again
	} {
		done := later(ask)
		<-p.agreed
		must(t, h.s.CancelPermission(perm.Helper))
		if err := result(t, done); !errors.Is(err, ErrAuthCanceled) {
			t.Errorf("err = %v", err)
		}
	}
	must(t, h.s.SetTUN(true)) // waits until that is known
	if !waitFor(h.s.nothingPrompts) || h.s.helperChanging.Load() {
		t.Fatal("not over")
	}
	if st := h.s.Status(); !st.TUN || !st.SystemProxy || st.Core != model.CoreRunning || mgrStarts(h) != starts || !h.s.Settings().TUN {
		t.Errorf("%d starts, status %+v", mgrStarts(h)-starts, st)
	}
	must(t, h.s.SetTUN(true))
}

// What is clicked before the one called off is over comes after it.
func TestClickAgainAfterAgreeing(t *testing.T) {
	for name, tc := range map[string]struct {
		again   func(h *harness) error
		prompts int
		there   bool
	}{
		"install": {func(h *harness) error { return h.s.RequestPermissions([]Permission{perm.Helper}) }, 1, true},
		"remove":  {func(h *harness) error { return h.s.RunPermissionOp(perm.RemoveHelper) }, 0, false},
		"TUN": {func(h *harness) error { // finds the helper missing, once it is
			if err := h.s.SetTUN(true); !lacksHelper(err) {
				return fmt.Errorf("SetTUN: %v", err)
			}
			return nil
		}, 0, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := tunHandoffHarness(t)
			must(t, h.s.SetSystemProxy(true))
			p := newAgreedHelper(t, h)
			p.silent = 500 * time.Millisecond
			first := later(func() error { return h.s.RunPermissionOp(perm.RemoveHelper) })
			<-p.agreed
			must(t, h.s.CancelPermission(perm.Helper))
			if err := result(t, first); !errors.Is(err, ErrAuthCanceled) {
				t.Errorf("err = %v", err)
			}
			must(t, tc.again(h))
			if len(p.agreed) != tc.prompts || p.together.Load() {
				t.Errorf("%d more prompts, two at once: %v", len(p.agreed), p.together.Load())
			}
			if !waitFor(func() bool {
				st := h.s.Status()
				return st.Core == model.CoreRunning && st.SystemProxy && !h.s.helperChanging.Load() && h.s.TUNHelperInstalled() == tc.there
			}) {
				t.Errorf("status %+v", h.s.Status())
			}
		})
	}
}

// lateYes is a prompt that stays when it is called off, as that of Windows,
// and is agreed to then.
type lateYes struct {
	*agreedHelper
	shown, yes chan struct{}
}

func (p *lateYes) Uninstall(ctx context.Context) error {
	close(p.shown)
	<-p.yes
	return p.agreedHelper.Uninstall(ctx)
}

func TestAgreedAfterCallingOff(t *testing.T) {
	h := tunHandoffHarness(t)
	must(t, h.s.SetSystemProxy(true))
	p := &lateYes{newAgreedHelper(t, h), make(chan struct{}), make(chan struct{})}
	p.tells, p.hold = true, 500*time.Millisecond
	h.s.d.helper = p
	done := later(func() error { return h.s.RunPermissionOp(perm.RemoveHelper) })
	<-p.shown
	must(t, h.s.CancelPermission(perm.Helper))
	if err := result(t, done); !errors.Is(err, ErrAuthCanceled) {
		t.Errorf("err = %v", err)
	}
	if err := h.s.SetTUN(true); err != ErrTUNChanging {
		t.Errorf("SetTUN with the prompt there: %v", err)
	}
	close(p.yes)
	if !waitFor(func() bool {
		st := h.s.Status()
		return h.s.nothingPrompts() && !h.s.Settings().TUN && st.Core == model.CoreRunning && st.SystemProxy && h.mgr.runnerName() == "exec"
	}) {
		t.Errorf("TUN set %v, status %+v", h.s.Settings().TUN, h.s.Status())
	}
}

// Where the system tells that the user has agreed, it cannot be called off from
// then on, by a click or with the window.
func TestAgreedIsNotCalledOff(t *testing.T) {
	h := tunHandoffHarness(t)
	must(t, h.s.SetSystemProxy(true))
	p := newAgreedHelper(t, h)
	p.tells, p.silent, p.hold = true, 700*time.Millisecond, 300*time.Millisecond
	win, closeWin := context.WithCancel(context.Background())
	defer closeWin()
	gone := later(func() error { return h.s.RunPermissionOpFrom(win, perm.RemoveHelper) })
	<-p.agreed
	stays := later(func() error { return h.s.RunPermissionOp(perm.RemoveHelper) })
	if !waitFor(func() bool {
		h.s.perms.mu.Lock()
		defer h.s.perms.mu.Unlock()
		return len(h.s.perms.asks[askKey{perm.Helper, perm.RemoveHelper}].waiters) == 2
	}) {
		t.Fatal("not joined")
	}
	must(t, h.s.CancelPermission(perm.Helper))
	closeWin()
	if err := result(t, gone); !errors.Is(err, ErrAuthCanceled) {
		t.Errorf("the closed window: %v", err)
	}
	if st, _ := statusOf(h, perm.Helper); !st.Waiting || !st.Agreed {
		t.Errorf("status %+v", st)
	}
	if err := result(t, stays); err != nil {
		t.Errorf("the other one: %v", err)
	}
	if st, _ := statusOf(h, perm.Helper); st.Waiting || st.Agreed || len(p.agreed) != 0 {
		t.Errorf("status %+v, %d more prompts", st, len(p.agreed))
	}
	if st := h.s.Status(); st.Core != model.CoreRunning || st.TUN || !st.SystemProxy {
		t.Errorf("status %+v", st)
	}

	// Installing, with nobody left who waits: it goes on, and who clicks for it
	// again gets that one.
	p.silent, p.hold = 0, time.Second
	win, closeWin = context.WithCancel(context.Background())
	gone = later(func() error { return h.s.RequestPermissionsFrom(win, []Permission{perm.Helper}) })
	<-p.agreed
	closeWin()
	if err := result(t, gone); !errors.Is(err, ErrAuthCanceled) {
		t.Errorf("the closed window: %v", err)
	}
	if st, _ := statusOf(h, perm.Helper); !st.Waiting || !st.Agreed {
		t.Errorf("status %+v", st)
	}
	stays = later(func() error { return h.s.RequestPermissions([]Permission{perm.Helper}) })
	time.Sleep(100 * time.Millisecond)
	must(t, h.s.CancelPermission(perm.Helper))
	if err := result(t, stays); err != nil || len(p.agreed) != 0 || !h.s.TUNHelperInstalled() {
		t.Errorf("err = %v, %d more prompts, installed %v", err, len(p.agreed), h.s.TUNHelperInstalled())
	}
}

// All that stops or starts the core while the helper is being removed, and
// answers no more, takes the core for one that went with it.
func TestCoreWhileHelperGoes(t *testing.T) {
	for name, tc := range map[string]struct {
		do   func(h *harness) error
		runs bool
	}{
		"stop":  {func(h *harness) error { return h.s.StopCore() }, false},
		"start": {func(h *harness) error { return h.s.StartCore() }, true},
		"start, reported": {func(h *harness) error { // the core's end has been
			h.mgr.gone()
			h.s.handleCrash(core.ErrStateUnknown)
			return h.s.StartCore()
		}, true},
		"stop, start": {func(h *harness) error { return errors.Join(h.s.StopCore(), h.s.StartCore()) }, true},
		"restart":     {func(h *harness) error { return h.s.RestartCore() }, true},
		"TUN off":     {func(h *harness) error { return h.s.SetTUN(false) }, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := tunHandoffHarness(t)
			must(t, h.s.SetSystemProxy(true))
			h.s.TakeNotices()
			p := newAgreedHelper(t, h)
			p.tells, p.hold = true, 1500*time.Millisecond
			done := later(func() error { return h.s.RunPermissionOp(perm.RemoveHelper) })
			if !waitFor(func() bool { return h.helper.Check(context.Background()) != nil }) {
				t.Fatal("it stays")
			}
			if err := tc.do(h); err != nil {
				t.Errorf("err = %v", err)
			}
			check := func(when string) {
				t.Helper()
				if st := h.s.Status(); (st.Core == model.CoreRunning) != tc.runs || !tc.runs && st.Core != model.CoreStopped || st.CoreError != "" || h.mgr.Running() != tc.runs || st.SystemProxy != (tc.runs && name != "stop, start") || st.TUN {
					t.Errorf("%s: status %+v", when, st)
				}
				if tc.runs && h.mgr.runnerName() != "exec" {
					t.Errorf("%s: through %s", when, h.mgr.runnerName())
				}
			}
			check("meanwhile")
			must(t, result(t, done))
			check("after")
			if h.s.Settings().TUN {
				t.Error("TUN is set")
			}
		})
	}
}

// The core was stopped as the helper went, and the removal is over before that
// core has ended: its port is waited for all the same.
func TestStartAfterStopWhileHelperGoes(t *testing.T) {
	h := tunHandoffHarness(t)
	p := newAgreedHelper(t, h)
	silent, end := make(chan struct{}), make(chan struct{})
	h.s.d.helper = &endsLater{p, silent, end}
	done := later(func() error { return h.s.RunPermissionOp(perm.RemoveHelper) })
	<-silent
	must(t, h.s.StopCore())
	close(end)
	must(t, result(t, done))
	time.AfterFunc(time.Second, func() { _ = p.port.Close() })
	must(t, h.s.StartCore())
}

type endsLater struct {
	*agreedHelper
	silent, end chan struct{}
}

func (p *endsLater) Uninstall(context.Context) error {
	p.set(func(f *fakeHelper) { f.installed = false })
	close(p.silent)
	<-p.end
	return nil
}

// The helper is asked before each start through it, rather than remembered:
// one that is gone runs nothing, and one that is slow is waited for.
func TestStartAsksTheHelper(t *testing.T) {
	h := tunHandoffHarness(t)
	must(t, h.s.StopCore())
	h.helper.set(func(f *fakeHelper) { f.slow = 1 })
	must(t, h.s.StartCore())
	if st := h.s.Status(); !st.TUN || h.mgr.runnerName() != "helper" {
		t.Errorf("a slow helper: through %s, status %+v", h.mgr.runnerName(), st)
	}
	must(t, h.s.StopCore())
	h.helper.set(func(f *fakeHelper) { f.installed = false })
	must(t, h.s.StartCore())
	if st := h.s.Status(); st.TUN || st.Core != model.CoreRunning || h.mgr.runnerName() != "exec" || st.TUNAvailable {
		t.Errorf("no helper: through %s, status %+v", h.mgr.runnerName(), st)
	}
	// It goes while the core is on its way up.
	h = tunHandoffHarness(t)
	must(t, h.s.StopCore())
	done := h.s.changingHelper()
	h.mgr.mu.Lock()
	h.mgr.startFn = func(core.Spec) error {
		if h.mgr.runner.(namedRunner).name != "helper" {
			return nil
		}
		h.helper.set(func(f *fakeHelper) { f.installed = false })
		return errors.New("无法连接权限组件")
	}
	h.mgr.mu.Unlock()
	must(t, h.s.StartCore())
	if _, ok := h.s.standing(EvTUNFailed); ok {
		t.Error("told before the change is over")
	}
	done()
	if st := h.s.Status(); st.TUN || st.Core != model.CoreRunning || h.mgr.runnerName() != "exec" {
		t.Errorf("gone meanwhile: through %s, status %+v", h.mgr.runnerName(), st)
	}
	stands(t, h, EvTUNFailed) // the change is over, and nobody else tells
}

// Lanflow does not stay for the helper to be gone. What the next one finds is a
// TUN that is set and has no helper, or one whose helper goes only now, with
// its core and nobody who says why.
func TestQuitWhileHelperGoes(t *testing.T) {
	h := tunHandoffHarness(t)
	p := newAgreedHelper(t, h)
	p.silent = 1500 * time.Millisecond
	done := later(func() error { return h.s.RunPermissionOp(perm.RemoveHelper) })
	<-p.agreed
	must(t, h.s.CancelPermission(perm.Helper))
	_ = result(t, done)
	_ = p.port.Close() // or Shutdown waits for it
	start := time.Now()
	h.s.Shutdown()
	if d := time.Since(start); d > time.Second || p.running.Load() != 1 {
		t.Errorf("took %v, commands %d", d, p.running.Load())
	}
	if !waitFor(h.s.nothingPrompts) || p.running.Load() != 1 || !h.s.Settings().TUN {
		t.Errorf("commands %d, TUN set %v", p.running.Load(), h.s.Settings().TUN)
	}

	set := func(h *harness) {
		_ = os.MkdirAll(h.dir, 0o700)
		_ = os.WriteFile(filepath.Join(h.dir, settingsFile), []byte(`{"TUN":true,"AutoSystemProxy":true,"MixedPort":7890}`), 0o600)
	}
	runs := func(h *harness, tun bool) bool {
		st := h.s.Status()
		return st.Core == model.CoreRunning && st.CoreError == "" && st.TUN == tun && st.SystemProxy && h.mgr.Running()
	}
	next := newHarness(t, set)
	next.s.bootstrap()
	if st, _ := statusOf(next, perm.Helper); !runs(next, false) || next.mgr.runnerName() != "exec" || next.s.lookAtPermission(perm.Helper) != perm.NotAsked {
		t.Errorf("without the helper: %+v, status %+v", st, next.s.Status())
	}

	every, after := helperRecoverEvery, helperGoneAfter
	t.Cleanup(func() { helperRecoverEvery, helperGoneAfter = every, after })
	helperRecoverEvery, helperGoneAfter = 20*time.Millisecond, 200*time.Millisecond
	next = newHarness(t, func(h *harness) { set(h); h.helper.installed = true })
	t.Cleanup(next.s.Shutdown) // before the times are put back
	next.s.bootstrap()
	if !runs(next, true) {
		t.Fatalf("with the helper: %+v", next.s.Status())
	}
	next.stray.mu.Lock()
	next.stray.fail = 1 << 30 // there is nobody to stop it
	next.stray.mu.Unlock()
	next.helper.set(func(f *fakeHelper) { f.installed = false })
	next.mgr.gone()
	next.s.handleCrash(fmt.Errorf("权限组件无响应，%w", core.ErrStateUnknown))
	if !waitFor(func() bool { return runs(next, false) }) || next.mgr.runnerName() != "exec" {
		t.Errorf("once it went: %+v", next.s.Status())
	}
}

// TUN clicked again right after the installation was called off is not lost: it
// finds the helper missing, as the first click did, once the prompt is away.
func TestTUNAgainWhileCanceling(t *testing.T) {
	h := newHarness(t, nil)
	p := &slowToClose{fakeHelper: h.helper, shown: make(chan struct{}, 2), closed: make(chan struct{})}
	h.s.d.helper = p
	first := later(func() error { return h.s.RequestPermissions([]Permission{perm.Helper}) })
	<-p.shown
	if err := h.s.SetTUN(true); err != ErrTUNChanging { // the prompt is there: at once
		t.Errorf("err = %v", err)
	}
	must(t, h.s.CancelPermission(perm.Helper))
	if err := result(t, first); !errors.Is(err, ErrAuthCanceled) {
		t.Fatalf("err = %v", err)
	}
	time.AfterFunc(300*time.Millisecond, func() { close(p.closed) })
	if err := h.s.SetTUN(true); !lacksHelper(err) {
		t.Errorf("err = %v", err)
	}
}
