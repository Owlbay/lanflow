package app

import (
	"errors"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"lanflow/internal/core"
	"lanflow/internal/model"
)

// reinstallNotices are those of the notices that ask to reinstall the helper.
func reinstallNotices(s *Service) (ns []Notice) {
	for _, n := range s.TakeNotices() {
		if n.Event == EvHelperReinstall && !n.Resolved {
			ns = append(ns, n)
		}
	}
	return ns
}

func (m *fakeMgr) runnerName() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, _ := m.runner.(namedRunner)
	return r.name
}

// An update of the app replaced the core the helper was installed with, and
// TUN is saved on. The core used to fail to start at all, with an error only;
// it now starts without TUN, and the user is asked to reinstall the helper,
// which brings TUN back.
func TestUpdatedCoreAsksForHelperReinstall(t *testing.T) {
	t.Parallel()
	h := newHarness(t, func(h *harness) { h.helper.installed = true })
	h.s.refreshHelper()
	if err := h.s.SetTUN(true); err != nil {
		t.Fatal(err)
	}
	h.helper.mu.Lock()
	h.helper.core = "/fake/old-mihomo" // from here on, the app's core is another
	h.helper.mu.Unlock()
	if !h.s.TUNHelperInstalled() {
		t.Fatal("the helper is known to be stale before the start")
	}

	if err := h.s.StartCore(); err != nil {
		t.Fatalf("the core did not start: %v", err)
	}
	st := h.s.Status()
	if st.Core != model.CoreRunning || st.TUN || !st.HelperReinstall || st.TUNAvailable {
		t.Fatalf("status %+v", st)
	}
	if got := h.mgr.runnerName(); got != "exec" {
		t.Errorf("the core runs through %q", got)
	}
	ns := reinstallNotices(h.s)
	if len(ns) != 1 || ns[0].Title != "TUN 模式未开启" || ns[0].Detail == "" || !ns[0].System {
		t.Fatalf("notices %+v", ns)
	}
	if !h.s.Settings().TUN {
		t.Error("TUN is no longer saved on")
	}

	// 重新安装 brings TUN back by itself, and what env.SetTUN does after it
	// has nothing to do any more.
	if err := h.s.InstallTUNHelper(); !errors.Is(err, ErrAuthNeeded) || !strings.Contains(err.Error(), "需要重新安装权限组件") {
		t.Fatalf("a call without the user: %v", err)
	}
	installHelper(t, h)
	starts, reloads := mgrStarts(h), h.ctrl.reloadCount()
	if err := h.s.SetTUN(true); err != nil {
		t.Fatal(err)
	}
	if mgrStarts(h) != starts || h.ctrl.reloadCount() != reloads {
		t.Error("the core was touched twice")
	}
	if st := h.s.Status(); !st.TUN || st.HelperReinstall || h.mgr.runnerName() != "helper" {
		t.Fatalf("after the reinstall: runner %q, status %+v", h.mgr.runnerName(), st)
	}
	if ns := reinstallNotices(h.s); len(ns) != 0 {
		t.Errorf("asked again: %+v", ns)
	}
}

// With TUN off nothing is told: the helper is installed anew along with
// turning it on. A core the helper runs is not looked at.
func TestUpdatedCoreWithTUNOff(t *testing.T) {
	t.Parallel()
	h := newHarness(t, func(h *harness) { h.helper.installed, h.helper.core = true, "/fake/old-mihomo" })
	h.s.refreshHelper()
	must(t, h.s.StartCore())
	if ns := h.s.TakeNotices(); slices.ContainsFunc(ns, func(n Notice) bool { return n.Event == EvHelperReinstall || n.Event == EvAuthNeeded }) {
		t.Fatalf("notices %+v", ns)
	}
	if err := h.s.SetTUN(true); !lacksHelper(err) || h.s.Settings().TUN {
		t.Fatalf("SetTUN: %v", err)
	}
	installHelper(t, h)
	if err := h.s.SetTUN(true); err != nil || !h.s.Status().TUN {
		t.Fatalf("SetTUN with the helper installed anew: %v", err)
	}

	run := newHarness(t, func(h *harness) { h.helper.installed, h.helper.core = true, "/fake/mihomo" })
	run.s.refreshHelper()
	if err := run.s.SetTUN(true); err != nil {
		t.Fatal(err)
	}
	if err := run.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	run.helper.mu.Lock()
	run.helper.core = "/fake/old-mihomo"
	run.helper.mu.Unlock()
	if !run.s.refreshHelper() || !run.s.Status().TUN {
		t.Error("the TUN that runs counts as unavailable")
	}
}

// runtimeTUN reports whether the config on disk has TUN on.
func runtimeTUN(t *testing.T, h *harness) bool {
	t.Helper()
	b, err := os.ReadFile(h.s.runtime)
	if err != nil {
		t.Fatal(err)
	}
	_, tun, found := strings.Cut(string(b), "\ntun:")
	return found && strings.Contains(tun[:min(len(tun), 200)], "enable: true")
}

// A core the helper still runs is taken over after a crash of the service
// although its file is another by now: TUN stays, also over a reload.
func TestTakeOverOfReplacedCoreKeepsTUN(t *testing.T) {
	h := newHarness(t, func(h *harness) { leftOver(true)(h); h.helper.core = "/fake/old-mihomo" })
	h.s.bootstrap()
	if st := h.s.Status(); !st.TUN || st.HelperReinstall {
		t.Fatalf("taken over: %+v", st)
	}
	h.s.opMu.Lock()
	err := h.s.reloadLocked()
	h.s.opMu.Unlock()
	if err != nil || !h.s.Status().TUN {
		t.Errorf("reload: %v, TUN %v", err, h.s.Status().TUN)
	}
}

// Switching back to the core the helper has brings TUN back.
func TestSwitchToTheHelpersCoreRestoresTUN(t *testing.T) {
	h := newHarness(t, func(h *harness) { h.core.findFn = realFind; h.helper.installed = true })
	old, newer := twoCores(t, h)
	setCore := func(bin string) { h.helper.mu.Lock(); h.helper.core = bin; h.helper.mu.Unlock() }
	setCore(old)
	h.s.refreshHelper()
	if err := h.s.SetTUN(true); err != nil {
		t.Fatal(err)
	}
	setCore(newer)
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	if h.s.Status().TUN || runtimeTUN(t, h) {
		t.Fatal("TUN on with a core the helper refuses")
	}
	if err := h.s.UseCore("v1.19.33"); err != nil {
		t.Fatal(err)
	}
	if st := h.s.Status(); !st.TUN || st.HelperReinstall || h.mgr.runnerName() != "helper" || !runtimeTUN(t, h) {
		t.Errorf("runner %q, config with TUN %v, status %+v", h.mgr.runnerName(), runtimeTUN(t, h), st)
	}
}

// A switch rolled back, with a helper that was installed anew for the new core
// and does not accept the old one any more: that runs without the helper, so its
// config must be without TUN. Nothing prompts for it.
func TestRollbackWithoutHelperDropsTUN(t *testing.T) {
	h := newHarness(t, func(h *harness) { h.core.findFn = realFind; h.helper.installed = true })
	old, newer := twoCores(t, h)
	h.helper.mu.Lock()
	h.helper.core = old
	h.helper.mu.Unlock()
	h.s.refreshHelper()
	if err := h.s.SetTUN(true); err != nil {
		t.Fatal(err)
	}
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	h.mgr.mu.Lock()
	h.mgr.startFn = func(spec core.Spec) error {
		if spec.Bin != newer {
			return nil
		}
		return errors.New("boom")
	}
	h.mgr.mu.Unlock()
	h.s.d.helper = &anewHelper{fakeHelper: h.helper, ended: h.mgr.gone}
	if err := h.s.SwitchCore("v1.19.33"); err == nil {
		t.Fatal("the switch did not fail")
	}
	if n := len(h.helper.installs); n != 1 {
		t.Errorf("%d prompts", n)
	}
	st := h.s.Status()
	if st.Core != model.CoreRunning || st.TUN || !st.HelperReinstall || h.mgr.runnerName() != "exec" || runtimeTUN(t, h) {
		t.Errorf("runner %q, config with TUN %v, status %+v", h.mgr.runnerName(), runtimeTUN(t, h), st)
	}
}

// With TUN off the helper keeps the core of before, as after an update of the
// app: it takes the new one when TUN is turned on, and until then nobody is told.
func TestSwitchingCoreAsksForNoReinstall(t *testing.T) {
	srv, _ := coreServer(t, []byte("new core"), http.StatusOK)
	useCoreServer(t, srv)
	h := newHarness(t, func(h *harness) {
		h.core.findFn = realFind
		h.core.versionFn = reportsPinned
		h.helper.installed = true
	})
	h.s.mu.Lock()
	bin := h.s.state.coreBin
	h.s.mu.Unlock()
	h.helper.mu.Lock()
	h.helper.core = firstNonEmptyPath(bin, "/fake/mihomo")
	h.helper.mu.Unlock()
	h.s.refreshHelper()
	if err := h.s.DownloadCore(""); err != nil {
		t.Fatal(err)
	}
	if st := h.s.Status(); !st.HelperReinstall || st.TUNAvailable {
		t.Errorf("status %+v", st)
	}
	if ns := reinstallNotices(h.s); len(ns) != 0 {
		t.Errorf("notices %+v", ns)
	}
}

func firstNonEmptyPath(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
