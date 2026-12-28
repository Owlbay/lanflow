package app

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"lanflow/internal/core"
	"lanflow/internal/model"
	"lanflow/internal/platform/helper"
	"lanflow/internal/platform/perm"
)

const (
	oldCoreVersion = "v1.19.32"
	newCoreVersion = "v1.19.33"
)

func bothCases(a, b map[string]cancelCase) map[string]cancelCase {
	out := maps.Clone(a)
	maps.Copy(out, b)
	return out
}

// addCore installs a core of version next to the one in use.
func addCore(h *harness, version string) string {
	bin := h.s.coreVersionPath(version)
	if err := errors.Join(os.MkdirAll(filepath.Dir(bin), 0o700), os.WriteFile(bin, []byte("core "+version), 0o700),
		writeCoreMeta(filepath.Dir(bin), coreMeta{Version: version, Channel: model.CoreChannelStable, Source: "test"})); err != nil {
		panic(err)
	}
	h.s.refreshCores()
	return bin
}

// onlyCoreInUse has the helper accept the core in use and no other.
func onlyCoreInUse(h *harness) {
	h.s.mu.Lock()
	bin := h.s.state.coreBin
	h.s.mu.Unlock()
	h.helper.set(func(f *fakeHelper) { f.core = bin })
}

// coreCancelCases: a switch of the core with TUN on, of the core clicked and of
// the one the automatic update left, with a helper that takes another core and
// with one that has to be installed anew for it.
var coreCancelCases = func() map[string]cancelCase {
	prepare := func(h *harness) {
		onlyCoreInUse(h)
		withTUN(h)
		if h.s.Status().Core == model.CoreRunning && !h.s.Status().TUN {
			panic("no TUN")
		}
		addCore(h, newCoreVersion)
		h.helper.set(func(f *fakeHelper) { f.installErr = helper.ErrCanceled })
	}
	anew := func(h *harness) {
		prepare(h)
		h.s.d.helper = &anewHelper{fakeHelper: h.helper}
	}
	click := func(h *harness) error { // as env.SwitchCore does
		if err := h.s.UseCore(newCoreVersion); !lacksCore(err) {
			return fmt.Errorf("UseCore: %v", err)
		}
		return h.s.SwitchCore(newCoreVersion)
	}
	left := func(p func(h *harness)) func(h *harness) {
		return func(h *harness) { p(h); h.s.setWaitingCore(newCoreVersion) }
	}
	fromList := func(h *harness) error { return h.s.RunPermissionOp(perm.RegisterCore) }
	return map[string]cancelCase{
		"switch core":                            {prepare: prepare, do: click},
		"switch core, reinstall":                 {prepare: anew, do: click},
		"new core from the list":                 {prepare: left(prepare), do: fromList},
		"new core from the list, with reinstall": {prepare: left(anew), do: fromList},
	}
}()

// lacksCore reports whether err says that the user is to agree to a core.
func lacksCore(err error) bool {
	e, ok := AuthNeeded(err)
	return ok && e.Permission == perm.Helper && e.Op == perm.RegisterCore
}

// anewHelper cannot take another core: it has to be installed anew, and the
// core it runs ends with it.
type anewHelper struct {
	*fakeHelper
	ended func() // the core did
}

func (p *anewHelper) Register(context.Context, helper.InstallOptions) error {
	return helper.ErrCannotRegister
}

func (p *anewHelper) Install(ctx context.Context, o helper.InstallOptions) error {
	err := p.fakeHelper.Install(ctx, o)
	if err == nil && p.ended != nil {
		p.ended()
	}
	return err
}

// steps is what happened, in order.
type steps struct {
	mu   sync.Mutex
	list []string
}

func (s *steps) add(what string) { s.mu.Lock(); defer s.mu.Unlock(); s.list = append(s.list, what) }
func (s *steps) take() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.list
	s.list = nil
	return l
}

// steppedHelper tells what the helper is asked to do that prompts.
type steppedHelper struct {
	helperAPI
	steps *steps
}

func (p steppedHelper) Register(ctx context.Context, o helper.InstallOptions) error {
	err := p.helperAPI.Register(ctx, o)
	if !errors.Is(err, helper.ErrCannotRegister) {
		p.steps.add(outcome("register", err))
	}
	return err
}

func (p steppedHelper) Install(ctx context.Context, o helper.InstallOptions) error {
	err := p.helperAPI.Install(ctx, o)
	p.steps.add(outcome("install", err))
	return err
}

func outcome(what string, err error) string {
	if err != nil {
		return what + " canceled"
	}
	return what
}

// watchSteps records what h's helper and core do from now on.
func watchSteps(h *harness) *steps {
	st := &steps{}
	h.s.d.helper = steppedHelper{h.s.d.helper, st}
	h.mgr.mu.Lock()
	defer h.mgr.mu.Unlock()
	h.mgr.onStop = func() { st.add("stop") }
	start := h.mgr.startFn
	h.mgr.startFn = func(spec core.Spec) error {
		st.add("start " + filepath.Base(filepath.Dir(spec.Bin)))
		if start != nil {
			return start(spec)
		}
		return nil
	}
	return st
}

func (h *harness) expect(t *testing.T, st *steps, want ...string) {
	t.Helper()
	if got := st.take(); !slices.Equal(got, want) {
		t.Fatalf("steps %q, want %q", got, want)
	}
}

// tunOnOldCore is a service with TUN on, whose helper takes the old core only.
func tunOnOldCore(t *testing.T) (h *harness, old, newer string) {
	t.Helper()
	h = newHarness(t, func(h *harness) { h.core.findFn = realFind })
	old, newer = twoCores(t, h)
	h.helper.set(func(f *fakeHelper) { f.core = old })
	must(t, h.s.StartCore())
	must(t, h.s.SetSystemProxy(true))
	withTUN(h)
	if st := h.s.Status(); !st.TUN || h.mgr.runnerName() != "helper" {
		t.Fatalf("precondition: %+v", st)
	}
	h.s.TakeNotices()
	return h, old, newer
}

func pendingCore(h *harness) (n int) {
	for _, about := range h.s.skippedSubjects() {
		if about == string(perm.RegisterCore) {
			n++
		}
	}
	return n
}

// The automatic update with TUN on only downloads: nothing prompts and nothing
// stops, however often it looks. The user is told once. Canceling the prompt
// changes nothing and is not followed by another; agreeing switches, and the
// old core is stopped only then.
func TestCoreUpdateWaitsForUser(t *testing.T) {
	const latest = "v1.19.34"
	_, _ = apiServer(t, sampleReleases(), http.StatusOK)
	srv, _ := coreServer(t, []byte("new core"), http.StatusOK)
	useCoreServer(t, srv)
	h := newHarness(t, func(h *harness) {
		h.core.findFn = realFind
		h.core.versionFn = func(bin string) (string, error) {
			if strings.Contains(bin, latest) {
				return latest, nil
			}
			return oldCoreVersion, nil
		}
	})
	old := installOldCore(t, h)
	h.helper.set(func(f *fakeHelper) { f.core = old })
	must(t, h.s.StartCore())
	withTUN(h)
	save(t, h, func(s *model.Settings) { s.CoreAutoCheck, s.CoreAutoInstall = true, true })
	h.s.TakeNotices()
	steps := watchSteps(h)
	check := func() {
		h.s.cores.mu.Lock()
		h.s.cores.lastCheck = time.Time{}
		h.s.cores.mu.Unlock()
		h.s.runCoreUpdateCheck()
	}
	unchanged := func(when string) {
		t.Helper()
		if set, st := h.s.Settings(), h.s.Status(); set.CoreVersion != oldCoreVersion || set.CorePath != old || !set.TUN || !st.TUN || st.Core != model.CoreRunning {
			t.Fatalf("%s: settings %+v, status %+v", when, set, st)
		}
		if !slices.ContainsFunc(h.s.InstalledCores(), func(c model.InstalledCore) bool { return c.Version == latest && c.Waiting && !c.Active }) {
			t.Fatalf("%s: %+v does not wait", when, h.s.InstalledCores())
		}
		if n := pendingCore(h); n != 1 {
			t.Fatalf("%s: told %d times", when, n)
		}
	}

	check()
	h.expect(t, steps)
	unchanged("after the update")
	if ns := h.s.TakeNotices(); len(ns) != 1 || ns[0].Event != EvAuthNeeded || ns[0].Title != "新内核还没有启用" {
		t.Fatalf("notices %+v", ns)
	}
	if dl := h.s.CoreDownload(); dl.Active || dl.Error != "" || dl.Done != latest {
		t.Fatalf("download %+v", dl)
	}
	check()
	h.expect(t, steps)
	unchanged("after the next look")

	h.helper.set(func(f *fakeHelper) { f.installErr = helper.ErrCanceled })
	if err := h.s.SwitchCore(latest); !errors.Is(err, ErrAuthCanceled) {
		t.Fatalf("canceled: %v", err)
	}
	h.expect(t, steps, "register canceled") // one prompt
	unchanged("canceled")
	check()
	h.expect(t, steps)
	if ns := h.s.TakeNotices(); len(ns) != 0 {
		t.Fatalf("told again: %+v", ns)
	}

	h.helper.set(func(f *fakeHelper) { f.installErr = nil })
	must(t, h.s.RunPermissionOp(perm.RegisterCore)) // from the list of the permissions
	h.expect(t, steps, "register", "stop", "start "+latest)
	if set, st := h.s.Settings(), h.s.Status(); set.CoreVersion != latest || !st.TUN || st.Core != model.CoreRunning || h.mgr.runnerName() != "helper" {
		t.Fatalf("settings %+v, status %+v", set, st)
	}
	if v := h.s.waitingCore(); v != "" || pendingCore(h) != 0 {
		t.Fatalf("%q still waits", v)
	}
}

// With TUN off nobody is asked, and turning TUN on has the helper take the
// core, in one prompt.
func TestCoreUpdateWithoutTUN(t *testing.T) {
	h, _, newer := tunOnOldCore(t)
	must(t, h.s.SetTUN(false))
	steps := watchSteps(h)
	must(t, h.s.useCore(newCoreVersion, false))
	h.expect(t, steps, "stop", "start "+newCoreVersion)
	if ns := reinstallNotices(h.s); len(ns) != 0 {
		t.Fatalf("notices %+v", ns)
	}
	if err := h.s.SetTUN(true); !lacksHelper(err) {
		t.Fatalf("SetTUN: %v", err)
	}
	installHelper(t, h)
	must(t, h.s.SetTUN(true))
	if got := steps.take(); !slices.Contains(got, "install") || slices.Contains(got, "register") {
		t.Fatalf("steps %q", got)
	}
	if st := h.s.Status(); !st.TUN || h.mgr.specs[len(h.mgr.specs)-1].Bin != newer {
		t.Fatalf("status %+v", st)
	}
}

// Once TUN is off, the core that waited is no more for the user to agree to,
// and the next look switches to it.
func TestWaitingCoreWithTUNTurnedOff(t *testing.T) {
	h, _, _ := tunOnOldCore(t)
	h.s.leaveCoreForUser(model.CoreUpdateInfo{Latest: newCoreVersion})
	if pendingCore(h) != 1 {
		t.Fatal("not told")
	}
	must(t, h.s.SetTUN(false))
	if !waitFor(func() bool { return pendingCore(h) == 0 }) {
		t.Fatal("the notice stays with TUN off")
	}
	if h.s.waitingCore() != newCoreVersion {
		t.Fatal("it does not wait any more")
	}
	steps := watchSteps(h)
	must(t, h.s.useCore(newCoreVersion, false))
	h.expect(t, steps, "stop", "start "+newCoreVersion)
	if h.s.waitingCore() != "" {
		t.Fatal("it still waits")
	}
}

// The user agrees first, and the core in use is stopped after that: with a
// helper that takes another core, and with one that is installed anew.
func TestAgreeBeforeCoreStops(t *testing.T) {
	t.Run("register", func(t *testing.T) {
		h, old, newer := tunOnOldCore(t)
		steps := watchSteps(h)
		if err := h.s.UseCore(newCoreVersion); !lacksCore(err) {
			t.Fatalf("UseCore: %v", err)
		}
		if dl := h.s.CoreDownload(); dl.Active || dl.Error != "" {
			t.Fatalf("download %+v", dl)
		}
		h.expect(t, steps)
		must(t, h.s.SwitchCore(newCoreVersion))
		h.expect(t, steps, "register", "stop", "start "+newCoreVersion)
		if ns := h.s.TakeNotices(); len(ns) != 0 || h.s.Status().HelperReinstall {
			t.Fatalf("notices %+v", ns)
		}
		// Both are accepted now: back without a prompt.
		must(t, h.s.UseCore(oldCoreVersion))
		h.expect(t, steps, "stop", "start "+oldCoreVersion)
		if st := h.s.Status(); !st.TUN || !st.SystemProxy || h.s.Settings().CorePath != old || newer == "" {
			t.Fatalf("status %+v", st)
		}
	})
	t.Run("install", func(t *testing.T) {
		h, _, _ := tunOnOldCore(t)
		anew := &anewHelper{fakeHelper: h.helper, ended: func() {
			h.mgr.gone()
			h.s.handleCrash(core.ErrStateUnknown) // which it is not
		}}
		h.s.d.helper = anew
		steps := watchSteps(h)
		must(t, h.s.SwitchCore(newCoreVersion))
		h.expect(t, steps, "install", "start "+newCoreVersion)
		if st := h.s.Status(); st.Core != model.CoreRunning || !st.TUN || !st.SystemProxy || h.mgr.runnerName() != "helper" || h.s.Settings().CoreVersion != newCoreVersion {
			t.Fatalf("runner %q, status %+v", h.mgr.runnerName(), st)
		}
		if h.s.helperChanging.Load() || h.s.registeredCore() != nil {
			t.Fatal("the helper still counts as being changed")
		}
		if ns := h.s.TakeNotices(); len(ns) != 0 {
			t.Fatalf("notices %+v", ns)
		}
	})
}

// A core that cannot run the configuration is found out before the prompt.
func TestBadCoreDoesNotPrompt(t *testing.T) {
	h, _, _ := tunOnOldCore(t)
	h.core.mu.Lock()
	h.core.validateErr = errors.New("unknown field")
	h.core.mu.Unlock()
	steps := watchSteps(h)
	if err := h.s.SwitchCore(newCoreVersion); err == nil || !strings.Contains(err.Error(), "已保留现有内核") {
		t.Fatalf("err = %v", err)
	}
	h.expect(t, steps)
}

// A new core that does not start gives way to the previous one, with TUN and
// without another prompt.
func TestRollbackDoesNotPrompt(t *testing.T) {
	h, old, newer := tunOnOldCore(t)
	h.mgr.mu.Lock()
	h.mgr.startFn = func(spec core.Spec) error {
		if spec.Bin == newer {
			return errors.New("boom")
		}
		return nil
	}
	h.mgr.mu.Unlock()
	steps := watchSteps(h)
	if err := h.s.SwitchCore(newCoreVersion); err == nil || !strings.Contains(err.Error(), "已恢复并重新启动原内核") {
		t.Fatalf("err = %v", err)
	}
	h.expect(t, steps, "register", "stop", "start "+newCoreVersion, "start "+oldCoreVersion)
	if st := h.s.Status(); !st.TUN || st.Core != model.CoreRunning || h.s.Settings().CorePath != old {
		t.Fatalf("status %+v", st)
	}
	// The permission is fine: 设置 › 内核 says what went wrong.
	if p, ok := statusOf(h, perm.Helper); !ok || p.Problem != "" {
		t.Fatalf("status %+v", p)
	}
	if dl := h.s.CoreDownload(); !strings.Contains(dl.Error, "已恢复并重新启动原内核") {
		t.Fatalf("download %+v", dl)
	}
	h.mgr.mu.Lock()
	h.mgr.startFn = nil
	h.mgr.mu.Unlock()
	must(t, h.s.SwitchCore(newCoreVersion))
	if p, ok := statusOf(h, perm.Helper); !ok || p.Problem != "" {
		t.Fatalf("status %+v", p)
	}
}

// The core is the one of the click: an agent's call neither prompts nor
// changes what the user is asked about.
func TestAgentCannotChooseCore(t *testing.T) {
	h, _, _ := tunOnOldCore(t)
	steps := watchSteps(h)
	if err := h.s.UseCore(newCoreVersion); !lacksCore(err) {
		t.Fatalf("UseCore: %v", err)
	}
	must(t, h.s.RunPermissionOp(perm.RegisterCore)) // nothing to do
	h.expect(t, steps)
	if h.s.Settings().CoreVersion != oldCoreVersion {
		t.Fatal("switched")
	}
}

// What Lanflow does by itself leaves a TUN that is on alone, also where the
// helper would take the core. For the user that is a switch without a prompt.
func TestBackgroundLeavesTUNAlone(t *testing.T) {
	h, _, newer := tunOnOldCore(t)
	h.helper.set(func(f *fakeHelper) { f.also = newer })
	steps := watchSteps(h)
	if err := h.s.useCore(newCoreVersion, false); !lacksCore(err) {
		t.Fatalf("err = %v", err)
	}
	h.expect(t, steps)
	must(t, h.s.UseCore(newCoreVersion))
	h.expect(t, steps, "stop", "start "+newCoreVersion)
}

// The core that waited is deleted: there is nothing to agree to any more.
func TestWaitingCoreRemoved(t *testing.T) {
	h, _, _ := tunOnOldCore(t)
	h.s.leaveCoreForUser(model.CoreUpdateInfo{Latest: newCoreVersion})
	if pendingCore(h) != 1 {
		t.Fatal("not told")
	}
	must(t, h.s.RemoveCore(newCoreVersion))
	if pendingCore(h) != 0 || h.s.waitingCore() != "" {
		t.Fatal("it still waits")
	}
}

// Once the user has agreed the switch is done, whatever else is downloaded, and
// that keeps its progress.
func TestSwitchDuringDownload(t *testing.T) {
	h, _, _ := tunOnOldCore(t)
	other := model.CoreDownload{Active: true, Phase: phaseDownload, Version: "v1.19.40", Bytes: 3, Total: 9}
	h.s.updateCoreDL(func(dl *model.CoreDownload) { *dl = other })
	must(t, h.s.SwitchCore(newCoreVersion))
	if dl := h.s.CoreDownload(); dl != other {
		t.Fatalf("download %+v", dl)
	}
	if h.s.Settings().CoreVersion != newCoreVersion {
		t.Fatal("not switched")
	}
}

// failingHelper fails to register a core once the user has agreed, and gives up
// on it after that, as the real one does.
type failingHelper struct {
	*anewHelper
	failed bool
}

func (p *failingHelper) Register(ctx context.Context, o helper.InstallOptions) error {
	if p.failed {
		return helper.ErrCannotRegister
	}
	p.failed = true
	return errors.New("cannot read its configuration")
}

// A helper that failed to register the core is installed anew upon the next
// click.
func TestInstallAfterFailedRegister(t *testing.T) {
	h, _, _ := tunOnOldCore(t)
	h.s.d.helper = &failingHelper{anewHelper: &anewHelper{fakeHelper: h.helper, ended: func() {
		h.mgr.gone()
		h.s.handleCrash(core.ErrStateUnknown)
	}}}
	steps := watchSteps(h)
	if err := h.s.SwitchCore(newCoreVersion); err == nil || !strings.Contains(err.Error(), "权限组件未能登记新内核") {
		t.Fatalf("err = %v", err)
	}
	h.expect(t, steps, "register canceled")
	must(t, h.s.SwitchCore(newCoreVersion))
	h.expect(t, steps, "install", "start "+newCoreVersion)
	if st := h.s.Status(); !st.TUN || h.s.Settings().CoreVersion != newCoreVersion {
		t.Fatalf("status %+v", st)
	}
}

// removalHelper is one whose removal the user is asked about until told.
type removalHelper struct {
	*fakeHelper
	asked, agree chan struct{}
}

func (p *removalHelper) Uninstall(ctx context.Context) error {
	close(p.asked)
	<-p.agree
	return p.fakeHelper.Uninstall(ctx)
}

func queuedAsk(h *harness, key askKey) bool {
	a := &h.s.perms
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.ContainsFunc(a.queue, func(q *permAsk) bool { return q.key == key })
}

// A switch that waits behind the removal of the helper goes on without a
// password once TUN is off, however long that takes, and the helper stays
// removed.
func TestSwitchBehindHelperRemoval(t *testing.T) {
	for _, waiting := range []bool{false, true} { // clicked: 使用, or 切换… in the list of the permissions
		h, _, _ := tunOnOldCore(t)
		held := &removalHelper{fakeHelper: h.helper, asked: make(chan struct{}), agree: make(chan struct{})}
		h.s.d.helper = held
		steps := watchSteps(h)
		do := func() error { return h.s.SwitchCore(newCoreVersion) }
		if waiting {
			h.s.leaveCoreForUser(model.CoreUpdateInfo{Latest: newCoreVersion})
			do = func() error { return h.s.RunPermissionOp(perm.RegisterCore) }
		}
		removed, switched := make(chan error, 1), make(chan error, 1)
		go func() { removed <- h.s.RunPermissionOp(perm.RemoveHelper) }()
		<-held.asked
		go func() { switched <- do() }()
		if !waitFor(func() bool { return queuedAsk(h, askKey{perm.Helper, perm.RegisterCore}) }) {
			t.Fatal("the switch is not in the queue")
		}
		h.s.opMu.Lock() // something else is under way, which what follows the removal waits for
		close(held.agree)
		time.Sleep(50 * time.Millisecond)
		h.expect(t, steps)
		h.s.opMu.Unlock()
		must(t, <-removed)
		must(t, <-switched)
		if got := steps.take(); slices.Contains(got, "install") || slices.Contains(got, "register") || !slices.Contains(got, "start "+newCoreVersion) {
			t.Fatalf("waiting %v: steps %q", waiting, got)
		}
		if set := h.s.Settings(); set.CoreVersion != newCoreVersion || set.TUN || !h.helper.refuses() {
			t.Fatalf("waiting %v: core %s, TUN %v, helper there %v", waiting, set.CoreVersion, set.TUN, !h.helper.refuses())
		}
	}
}

// lateHelper takes its time to answer, as one does that has just been started.
type lateHelper struct{ *fakeHelper }

func (p lateHelper) Check(ctx context.Context) error {
	time.Sleep(30 * time.Millisecond)
	return p.fakeHelper.Check(ctx)
}

// runAfter ends h's service and starts the next one, which has what the first
// left, with d as the first one's.
func runAfter(t *testing.T, h *harness, edit func(d *deps)) {
	t.Helper()
	var kept []Notice
	h.s.notes.mu.Lock()
	for _, n := range h.s.notes.live {
		kept = append(kept, n)
	}
	h.s.notes.mu.Unlock()
	h.s.Shutdown()
	d := nextDeps(h.s)
	d.perms, d.permOps, d.permGiven = nil, nil, nil // those of the old one
	edit(&d)
	s, err := newServiceWith(h.s.opt, d)
	must(t, err)
	h.s = s
	t.Cleanup(s.Shutdown)
	s.resumeNotices(kept)
	s.run()
}

// What the last run left to the user is still there after a start, though the
// helper answers late.
func TestWaitingCoreAfterRestart(t *testing.T) {
	h, _, _ := tunOnOldCore(t)
	h.s.leaveCoreForUser(model.CoreUpdateInfo{Latest: newCoreVersion})
	if pendingCore(h) != 1 {
		t.Fatal("not told")
	}
	runAfter(t, h, func(d *deps) { d.helper = lateHelper{h.helper} })
	needs := func() bool {
		return slices.ContainsFunc(h.s.InstalledCores(), func(c model.InstalledCore) bool { return c.Version == newCoreVersion && c.Waiting && c.NeedsUser })
	}
	if !waitFor(needs) {
		t.Fatalf("cores %+v", h.s.InstalledCores())
	}
	h.s.recheckSkipped()
	if pendingCore(h) != 1 || !needs() {
		t.Fatalf("pending %d, cores %+v", pendingCore(h), h.s.InstalledCores())
	}
}

// The app was updated meanwhile and brings a newer core than the one that
// waits, which is not offered any more.
func TestWaitingCoreOlderThanBundled(t *testing.T) {
	h, _, _ := tunOnOldCore(t)
	h.s.leaveCoreForUser(model.CoreUpdateInfo{Latest: newCoreVersion})
	must(t, h.s.updateSettings(func(s *model.Settings) { s.CorePath, s.CoreVersion = "", "" }))
	bundled := filepath.Join(h.dir, "bundled-mihomo")
	must(t, os.WriteFile(bundled, []byte("bundled"), 0o700))
	h.core.mu.Lock()
	h.core.findFn = func(custom string) (string, error) {
		if custom == "" {
			return bundled, nil
		}
		return realFind(custom)
	}
	h.core.versionFn = func(bin string) (string, error) {
		if bin == bundled {
			return "v1.19.40", nil
		}
		return filepath.Base(filepath.Dir(bin)), nil
	}
	h.core.mu.Unlock()
	runAfter(t, h, func(*deps) {})
	if !waitFor(func() bool { return h.s.waitingCore() == "" && pendingCore(h) == 0 }) {
		t.Fatalf("%q waits, pending %d", h.s.waitingCore(), pendingCore(h))
	}
}

// The user picks a core file, or another channel: nothing waits any more.
func TestSettingsEndTheWait(t *testing.T) {
	for name, edit := range map[string]func(h *harness, s *model.Settings){
		"file": func(h *harness, s *model.Settings) {
			own := filepath.Join(h.dir, "own-mihomo")
			must(t, os.WriteFile(own, []byte("own"), 0o700))
			h.helper.set(func(f *fakeHelper) { f.also = own })
			s.CorePath, s.CoreVersion = own, ""
		},
		"channel": func(_ *harness, s *model.Settings) { s.CoreChannel = model.CoreChannelAlpha },
	} {
		t.Run(name, func(t *testing.T) {
			h, _, _ := tunOnOldCore(t)
			h.s.leaveCoreForUser(model.CoreUpdateInfo{Latest: newCoreVersion})
			if pendingCore(h) != 1 {
				t.Fatal("not told")
			}
			save(t, h, func(s *model.Settings) { edit(h, s) })
			if !waitFor(func() bool { return h.s.waitingCore() == "" && pendingCore(h) == 0 }) {
				t.Fatalf("%q waits, pending %d", h.s.waitingCore(), pendingCore(h))
			}
		})
	}
}

// updating is a service with TUN off and the automatic update on, whose latest
// release is latest, and check has it look for one now.
func updating(t *testing.T) (h *harness, st *steps, check func()) {
	t.Helper()
	_, _ = apiServer(t, sampleReleases(), http.StatusOK)
	srv, _ := coreServer(t, []byte("new core"), http.StatusOK)
	useCoreServer(t, srv)
	h = newHarness(t, func(h *harness) {
		h.core.findFn = realFind
		h.core.versionFn = func(bin string) (string, error) { return filepath.Base(filepath.Dir(bin)), nil }
	})
	installOldCore(t, h)
	must(t, h.s.StartCore())
	save(t, h, func(s *model.Settings) { s.CoreAutoCheck, s.CoreAutoInstall = true, true })
	h.s.TakeNotices()
	return h, watchSteps(h), func() {
		h.s.cores.mu.Lock()
		h.s.cores.lastCheck = time.Time{}
		h.s.cores.mu.Unlock()
		h.s.runCoreUpdateCheck()
	}
}

const latestCore = "v1.19.34" // of sampleReleases

// The automatic update never goes back to a core that waited while the user
// went on to a newer one, nor puts one in the place of a file they picked.
func TestUpdateKeepsNewerAndOwnCore(t *testing.T) {
	t.Run("newer", func(t *testing.T) {
		h, steps, check := updating(t)
		addCore(h, latestCore)
		addCore(h, "v1.19.40")
		must(t, h.s.UseCore("v1.19.40"))
		h.s.setWaitingCore(latestCore)
		steps.take()
		check()
		h.expect(t, steps)
		if v := h.s.waitingCore(); v != "" || h.s.Settings().CoreVersion != "v1.19.40" {
			t.Fatalf("%q waits, core %s", v, h.s.Settings().CoreVersion)
		}
	})
	t.Run("own file", func(t *testing.T) {
		h, steps, check := updating(t)
		own := filepath.Join(h.dir, "own", "mihomo")
		must(t, os.MkdirAll(filepath.Dir(own), 0o700))
		must(t, os.WriteFile(own, []byte("own"), 0o700))
		save(t, h, func(s *model.Settings) { s.CorePath, s.CoreVersion = own, "" })
		steps.take()
		for range 2 { // the second time it is installed, and waits
			check()
			h.expect(t, steps)
			if v := h.s.waitingCore(); v != latestCore || h.s.Settings().CorePath != own {
				t.Fatalf("%q waits, core %s", v, h.s.Settings().CorePath)
			}
		}
		if n := pendingCore(h); n != 0 {
			t.Fatalf("pending %d without TUN", n)
		}
		must(t, h.s.UseCore(latestCore)) // which is the user's to do
		h.expect(t, steps, "stop", "start "+latestCore)
	})
}

// A core that waited and does not start is not tried again each day, which
// ends the connections each time. The user still may.
func TestFailedUpdateIsNotRepeated(t *testing.T) {
	h, steps, check := updating(t)
	addCore(h, latestCore)
	h.s.setWaitingCore(latestCore)
	setStart := func(fails bool) {
		h.mgr.mu.Lock()
		defer h.mgr.mu.Unlock()
		h.mgr.startFn = func(spec core.Spec) error {
			v := filepath.Base(filepath.Dir(spec.Bin))
			steps.add("start " + v)
			if fails && v == latestCore {
				return errors.New("boom")
			}
			return nil
		}
	}
	setStart(true)
	check()
	h.expect(t, steps, "stop", "start "+latestCore, "start "+oldCoreVersion)
	if _, ok := h.s.standing(EvCoreNotUpdated); !ok || h.s.waitingCore() != "" {
		t.Fatalf("told %v, %q waits", ok, h.s.waitingCore())
	}
	check()
	h.expect(t, steps)
	setStart(false)
	must(t, h.s.UseCore(latestCore))
	h.expect(t, steps, "stop", "start "+latestCore)
}

// Whether the core that waits takes a password: not once the helper has
// accepted it, though the switch failed then, nor with TUN off.
func TestWaitingCoreNeedsUser(t *testing.T) {
	needs := func(h *harness) bool {
		return slices.ContainsFunc(h.s.InstalledCores(), func(c model.InstalledCore) bool { return c.NeedsUser })
	}
	t.Run("accepted", func(t *testing.T) {
		h, _, newer := tunOnOldCore(t)
		h.s.leaveCoreForUser(model.CoreUpdateInfo{Latest: newCoreVersion})
		if !needs(h) {
			t.Fatal("no password with TUN on")
		}
		h.mgr.mu.Lock()
		h.mgr.startFn = func(spec core.Spec) error {
			if spec.Bin == newer {
				return errors.New("boom")
			}
			return nil
		}
		h.mgr.mu.Unlock()
		if err := h.s.SwitchCore(newCoreVersion); err == nil {
			t.Fatal("switched")
		}
		if h.s.waitingCore() != newCoreVersion || needs(h) || pendingCore(h) != 0 {
			t.Fatalf("cores %+v, pending %d", h.s.InstalledCores(), pendingCore(h))
		}
	})
	t.Run("TUN off", func(t *testing.T) {
		h, _, _ := tunOnOldCore(t)
		h.s.leaveCoreForUser(model.CoreUpdateInfo{Latest: newCoreVersion})
		must(t, h.s.SetTUN(false))
		if !waitFor(func() bool { return !needs(h) }) {
			t.Fatal("a password with TUN off")
		}
		must(t, h.s.SetTUN(true))
		if !waitFor(func() bool { return needs(h) }) {
			t.Fatal("no password with TUN on again")
		}
	})
}

// A newer core cannot be downloaded: the one that waits still does.
func TestFailedDownloadKeepsWaiting(t *testing.T) {
	apiServer(t, sampleReleases(), http.StatusOK)
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }))
	t.Cleanup(bad.Close)
	useCoreServer(t, bad)
	h, _, _ := tunOnOldCore(t)
	save(t, h, func(s *model.Settings) { s.CoreAutoCheck, s.CoreAutoInstall = true, true })
	h.s.leaveCoreForUser(model.CoreUpdateInfo{Latest: newCoreVersion})
	h.s.cores.mu.Lock()
	h.s.cores.lastCheck = time.Time{}
	h.s.cores.mu.Unlock()
	h.s.runCoreUpdateCheck()
	if _, told := h.s.standing(EvCoreNotUpdated); !told || h.s.waitingCore() != newCoreVersion || pendingCore(h) != 1 {
		t.Fatalf("told %v, %q waits, %d left to do", told, h.s.waitingCore(), pendingCore(h))
	}
}

// With a core file of the user's own an update is the download, also one that
// the user has tried again.
func TestOwnCoreUpdateIsTheDownload(t *testing.T) {
	h, steps, check := updating(t)
	own := filepath.Join(h.dir, "own", "mihomo")
	must(t, errors.Join(os.MkdirAll(filepath.Dir(own), 0o700), os.WriteFile(own, []byte("own"), 0o700)))
	save(t, h, func(s *model.Settings) { s.CorePath, s.CoreVersion = own, "" })
	good := coreReleaseBase
	coreReleaseBase = "http://127.0.0.1:1/"
	t.Cleanup(func() { coreReleaseBase = good })
	check()
	if _, told := h.s.standing(EvCoreNotUpdated); !told {
		t.Fatal("not told")
	}
	coreReleaseBase = good
	steps.take()
	must(t, h.s.InstallCore(model.CoreChannelStable, latestCore))
	if _, told := h.s.standing(EvCoreNotUpdated); told || h.s.Settings().CorePath != own {
		t.Fatalf("still told %v, core %q", told, h.s.Settings().CorePath)
	}
	h.expect(t, steps)
}
