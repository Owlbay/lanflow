package app

import (
	"context"
	"errors"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"lanflow/internal/core"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
)

// events are those of ns.
func events(ns []Notice) (evs []EventID) {
	for _, n := range ns {
		evs = append(evs, n.Event)
	}
	return evs
}

// slowStop has the manager give up on a VPN that is on its way down.
func slowStop(t *testing.T, h *harness, x *extension) {
	t.Helper()
	h.s.vpnWaitEvery = 5 * time.Millisecond
	mgr := h.s.d.mgr
	h.s.d.mgr = unstoppable{h.mgr}
	x.turn("disconnecting")
	h.s.TakeNotices()
	t.Cleanup(func() {
		h.s.opMu.Lock()
		h.s.d.mgr = mgr
		h.s.opMu.Unlock()
	})
}

// toldIn waits until want has been told besides ns.
func toldIn(t *testing.T, h *harness, ns []Notice, want EventID) []Notice {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !slices.Contains(events(ns), want); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%s was not told: %v", want, events(ns))
		}
		ns = append(ns, newNotices(h)...)
	}
	return ns
}

// TestSlowStopTold: a VPN that takes longer to stop than anyone waits for is
// told of once it is down, not before, and not when the user was at it.
func TestSlowStopTold(t *testing.T) {
	change := func(t *testing.T) (*harness, *extension) {
		h, x := lastRun(t)
		x.other = isMarked
		sub, path := fileSub(t, h)
		must(t, os.WriteFile(path, markedSub, 0o600))
		slowStop(t, h, x)
		if _, err := h.s.updateSubClaimed(sub.ID, forLanflow); err == nil {
			t.Fatal("the VPN did not stop, and no error")
		}
		time.Sleep(50 * time.Millisecond)
		if evs := events(newNotices(h)); slices.Contains(evs, EvVPNDown) {
			t.Fatalf("told while it may be up: %v", evs)
		}
		return h, x
	}
	t.Run("down later", func(t *testing.T) {
		h, x := change(t)
		x.turn("disconnected")
		toldIn(t, h, nil, EvVPNDown)
	})
	t.Run("the user stops it", func(t *testing.T) {
		h, x := change(t)
		h.s.opMu.Lock()
		h.s.d.mgr = h.mgr
		h.s.opMu.Unlock()
		must(t, h.s.StopCore())
		x.turn("disconnected")
		time.Sleep(50 * time.Millisecond)
		if evs := events(newNotices(h)); slices.Contains(evs, EvVPNDown) {
			t.Errorf("told of what the user did: %v", evs)
		}
	})
}

// TestSlowStopWiFi: the notice of the rule does not say that all is as before.
func TestSlowStopWiFi(t *testing.T) {
	h, x := lastRun(t)
	x.other = isMarked
	sub, err := h.store.Put(model.Subscription{Name: "b", Source: "file"})
	must(t, err)
	must(t, h.store.SetContent(sub.ID, markedSub))
	h.s.background.Store(true)
	h.s.applyWiFi("home")
	must(t, h.s.updateSettings(func(set *model.Settings) { set.SSIDDefaultSub = sub.ID }))
	slowStop(t, h, x)
	h.s.applyWiFi("office")
	ns := newNotices(h)
	if len(ns) != 1 || ns[0].Event != EvWiFiFailed || ns[0].Detail != "VPN 没有及时停止。" {
		t.Fatalf("%+v", ns)
	}
	x.turn("disconnected")
	toldIn(t, h, ns, EvVPNDown)
}

// silent is a noAnswer that calls first the first time that it does not answer.
type silent struct {
	noAnswer
	once  sync.Once
	first func()
}

func (c *silent) Version(ctx context.Context) (string, error) {
	if c.hangs.Load() {
		c.once.Do(c.first)
	}
	return c.noAnswer.Version(ctx)
}

// TestStoppedWhileAsked: the user turns the VPN off while the core is asked for
// a sign of life after a wake. It stays off.
func TestStoppedWhileAsked(t *testing.T) {
	h, p := phoneHarness(t, perm.Allowed)
	x := extend(h, p)
	c := &silent{noAnswer: noAnswer{ctrlClient: h.s.d.ctrl}, first: func() {
		must(t, h.s.StopCore())
		x.turn("disconnected")
	}}
	h.s.d.ctrl = c
	must(t, h.s.StartCore())
	starts := mgrStarts(h)
	h.s.TakeNotices()
	c.hangs.Store(true)
	h.s.recheckWith(model.NetInfo{}, nil, false, true, nil)
	if got := mgrStarts(h) - starts; got != 0 || h.s.running() {
		t.Errorf("%d starts, running %v", got, h.s.running())
	}
	if evs := events(newNotices(h)); len(evs) != 0 {
		t.Errorf("told %v", evs)
	}
}

// deafVPN is iosvpn.VPN as far as the manager sees it, with a core that holds
// the port and does not answer until it was started again.
type deafVPN struct {
	*extension
	active, answers atomic.Bool
	stops           atomic.Int32
	stuck           atomic.Bool // it does not go down
}

func (v *deafVPN) isUp() bool {
	up, _ := v.h.s.d.vpnUp(context.Background())
	return up
}

func (v *deafVPN) Running() bool        { return v.active.Load() }
func (v *deafVPN) Release()             { v.active.Store(false) }
func (v *deafVPN) Exited() <-chan error { return make(chan error) }
func (v *deafVPN) Adopt(context.Context, core.Spec) error {
	v.active.Store(true)
	return nil
}

func (v *deafVPN) Stop(ctx context.Context) error {
	v.stops.Add(1)
	v.active.Store(false)
	if v.stuck.Load() {
		return context.DeadlineExceeded
	}
	return v.extension.Stop(ctx)
}

func (v *deafVPN) Start(context.Context, core.Spec) error {
	v.turn("connected")
	v.active.Store(true)
	v.answers.Store(true)
	return nil
}

type deafCore struct {
	coreTools
	v *deafVPN
}

func (c deafCore) ExecRunner() core.Runner   { return c.v }
func (c deafCore) HelperRunner() core.Runner { return c.v }

// TestDeafVPN: the VPN found up does not answer, and its core holds the port.
// That is no other program: it is started again, and the user can turn it off.
func TestDeafVPN(t *testing.T) {
	open := func(t *testing.T, stuck, first bool) (*harness, *deafVPN) {
		h, x := lastRun(t)
		v := &deafVPN{extension: x}
		v.stuck.Store(stuck)
		x.openWith(t, func() {
			s := h.s
			s.d.core = deafCore{s.d.core, v}
			s.d.mgr = core.NewManager(core.Options{Runner: v, ReadyTimeout: time.Second, Ready: func(context.Context) error {
				if !v.answers.Load() {
					return errors.New("no answer")
				}
				return nil
			}})
			s.d.portInUse, s.d.waitPortFree = func(int, bool) bool { return !v.answers.Load() && v.isUp() }, nil
			if first {
				if err := s.StartCore(); err != nil {
					t.Errorf("the user connects: %v", err)
				}
			}
		})
		return h, v
	}
	for name, first := range map[string]bool{"by itself": false, "the user connects": true} {
		t.Run(name, func(t *testing.T) {
			h, v := open(t, false, first)
			if st := h.s.Status(); st.Core != model.CoreRunning || v.stops.Load() == 0 {
				t.Errorf("%v %q, %d stops", st.Core, st.CoreError, v.stops.Load())
			}
		})
	}
	t.Run("the user turns it off", func(t *testing.T) {
		h, v := open(t, true, false)
		if st := h.s.Status(); st.Core != model.CoreError || st.CoreErrorKind == model.CoreErrorPort {
			t.Errorf("it does not go down: %v %q", st.Core, st.CoreError)
		}
		if evs := events(newNotices(h)); slices.Contains(evs, EvVPNDown) {
			t.Errorf("told that it is down, and it is up: %v", evs)
		}
		if err := h.s.StopCore(); err == nil || h.s.Status().Core != model.CoreError {
			t.Errorf("turned off, and it does not go down: %v, %v", err, h.s.Status().Core)
		}
		v.stuck.Store(false)
		if err := h.s.StopCore(); err != nil || h.s.Status().Core != model.CoreStopped || v.isUp() {
			t.Errorf("turned off: %v, %v, up %v", err, h.s.Status().Core, v.isUp())
		}
	})
}

// TestRetryDataManual: what a data bundle brought and the core did not load is
// loaded by 重试 also when nothing syncs by itself any more.
func TestRetryDataManual(t *testing.T) {
	b, x, change := bundled(t)
	x.refuse(isMarked, false)
	change(toMarked)
	dataStep(b)
	stands(t, b, EvSyncDataFailed)
	must(t, b.s.SetConfigSyncAuto(false))
	if err := b.s.RetryNotice(EvSyncDataFailed, ""); err == nil {
		t.Error("it still does not load, and no error")
	}
	if _, ok := b.s.standing(EvSyncDataFailed); !ok {
		t.Error("it still does not load, and the notice is gone")
	}
	x.works()
	must(t, b.s.RetryNotice(EvSyncDataFailed, ""))
	if _, ok := b.s.standing(EvSyncDataFailed); ok || b.s.dbs.unloaded.Load() {
		t.Error("loaded, and the notice stands")
	}
}

// The user stops the core that a wake found hung while its restart waits for
// something else: it does not restart, and nobody is told that it did.
func TestStoppedBeforeWakeRestart(t *testing.T) {
	try := func(t *testing.T, h *harness) {
		c := &noAnswer{ctrlClient: h.s.d.ctrl}
		h.s.d.ctrl = c
		must(t, h.s.StartCore())
		h.s.TakeNotices()
		starts := mgrStarts(h)
		c.hangs.Store(true)
		h.s.opMu.Lock() // e.g. rules that the hung core is to load
		done, stopped := make(chan recheckResult, 1), make(chan error, 1)
		go func() { done <- h.s.recheckWith(model.NetInfo{}, nil, false, true, nil) }()
		waitFor(func() bool { _, ok := h.s.standing(EvConnRestarting); return ok })
		go func() { stopped <- h.s.StopCore() }()
		waitFor(func() bool { return h.s.stopping.Load() > 0 })
		h.s.opMu.Unlock()
		res := <-done
		must(t, <-stopped)
		if got := events(newNotices(h)); mgrStarts(h) != starts || slices.Contains(got, EvConnRecovered) || len(res.actions) > 0 {
			t.Errorf("%d starts, did %v, told %v", mgrStarts(h)-starts, res.actions, got)
		}
		if _, ok := h.s.standing(EvConnRestarting); ok {
			t.Error("still said to be reconnecting")
		}
	}
	t.Run("phone", func(t *testing.T) {
		h, p := phoneHarness(t, perm.Allowed)
		extend(h, p)
		try(t, h)
	})
	t.Run("desktop", func(t *testing.T) { try(t, newHarness(t, nil)) })
}

// A VPN that hung in the sleep and does not stop in time is told of once it is down.
func TestWakeSlowStop(t *testing.T) {
	h, p := phoneHarness(t, perm.Allowed)
	x := extend(h, p)
	c := &noAnswer{ctrlClient: h.s.d.ctrl}
	h.s.d.ctrl = c
	must(t, h.s.StartCore())
	slowStop(t, h, x)
	c.hangs.Store(true)
	h.s.recheckWith(model.NetInfo{}, nil, false, true, nil)
	ns := newNotices(h)
	if slices.Contains(events(ns), EvVPNDown) {
		t.Fatalf("told while the VPN is up: %v", events(ns))
	}
	if _, ok := h.s.standing(EvConnRestarting); ok {
		t.Error("still said to be reconnecting")
	}
	x.turn("disconnected")
	toldIn(t, h, ns, EvVPNDown)
}
