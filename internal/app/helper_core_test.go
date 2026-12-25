package app

import (
	"net/http"
	"testing"

	"lanflow/internal/model"
)

// reinstallNotices are those of the notices that ask to reinstall the helper.
func reinstallNotices(s *Service) (ns []Notice) {
	for _, n := range s.TakeNotices() {
		if n.Kind == NoticeHelperReinstall {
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
	if len(ns) != 1 || ns[0].Title != "需要重新安装权限组件" || ns[0].Detail == "" || !ns[0].System {
		t.Fatalf("notices %+v", ns)
	}
	if !h.s.Settings().TUN {
		t.Error("TUN is no longer saved on")
	}

	// env.ReinstallHelper
	if err := h.s.InstallTUNHelper(); err != nil {
		t.Fatal(err)
	}
	if err := h.s.SetTUN(true); err != nil {
		t.Fatal(err)
	}
	if st := h.s.Status(); !st.TUN || st.HelperReinstall || h.mgr.runnerName() != "helper" {
		t.Fatalf("after the reinstall: runner %q, status %+v", h.mgr.runnerName(), st)
	}
	if ns := reinstallNotices(h.s); len(ns) != 0 {
		t.Errorf("asked again: %+v", ns)
	}
}

// With TUN off it is told at the launch, not by a system notification; a core
// the helper runs is not looked at.
func TestUpdatedCoreWithTUNOff(t *testing.T) {
	t.Parallel()
	h := newHarness(t, func(h *harness) { h.helper.installed, h.helper.core = true, "/fake/old-mihomo" })
	h.s.refreshHelper()
	ns := reinstallNotices(h.s)
	if len(ns) != 1 || ns[0].System {
		t.Fatalf("notices %+v", ns)
	}
	if err := h.s.SetTUN(true); err != ErrHelperRequired {
		t.Fatalf("SetTUN: %v", err)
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

// Another core is registered before the settings name it, which is no
// mismatch.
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
	if st := h.s.Status(); st.HelperReinstall || !st.TUNAvailable {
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
