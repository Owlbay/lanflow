package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"lanflow/internal/core"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/platform/tunnel/iosvpn"
)

// toldAlready is cause of a VPN that has notified the user itself.
func toldAlready(cause error) error { return &core.ToldError{Err: cause} }

type vpnEndCase struct {
	name   string
	cause  error
	event  EventID // "" for nothing
	detail string
	system bool // Lanflow itself shows the notification, when it does not start again
	again  bool // it is a failure, which a new start may get over
}

// vpnEndCases are what the packet tunnel says of its end (iosvpn: endCases has
// the reasons of iOS), and what becomes of that.
var vpnEndCases = []vpnEndCase{
	{"the user", fmt.Errorf("%w (userInitiated)", core.ErrUserStop), "", "", false, false},
	{"may be the user", fmt.Errorf("%w (providerDisabled)", core.ErrUserStop), "", "", false, false},
	{"another VPN", core.ErrVPNTaken, EvVPNTaken, "被其他 VPN 应用接管。", true, false},
	{"another VPN, told", toldAlready(core.ErrVPNTaken), EvVPNTaken, "被其他 VPN 应用接管。", false, false},
	{"nothing to do about", core.ErrVPNEnded, EvVPNEnded, "系统断开了 VPN。", false, false},
	{"failed", errExit, EvVPNDown, "意外停止，网络恢复直连。", true, true},
	{"failed, told", toldAlready(errExit), EvVPNDown, "意外停止，网络恢复直连。", false, true},
}

// operationDone waits for the operation under way, if any.
func operationDone(h *harness) {
	h.s.opMu.Lock()
	defer h.s.opMu.Unlock()
}

// checkVPNEnd checks the one notice there is to be of the connection.
func checkVPNEnd(t *testing.T, h *harness, event EventID, detail string, system bool) {
	t.Helper()
	var ns []Notice
	for _, n := range h.s.TakeNotices() {
		if n.Key == iosvpn.NoticeKey && !n.Resolved {
			ns = append(ns, n)
		}
	}
	if event == "" {
		if len(ns) != 0 {
			t.Errorf("told %+v", ns)
		}
		return
	}
	if len(ns) != 1 {
		t.Fatalf("%d notices: %+v", len(ns), ns)
	}
	if n := ns[0]; n.Event != event || n.Title != "VPN 已断开" || n.Detail != detail || n.System != system {
		t.Errorf("notice %+v", n)
	}
	m := h.s.Messages()
	if pending := event != EvVPNEnded; (len(m.Pending) == 1) != pending || (len(m.Recent) == 1) == pending {
		t.Errorf("messages %+v", m)
	}
}

// The VPN ends while Lanflow runs, or sleeps.
func TestVPNEnds(t *testing.T) {
	for _, c := range vpnEndCases {
		t.Run(c.name, func(t *testing.T) {
			h, _ := phoneHarness(t, perm.Allowed)
			must(t, h.s.StartCore())
			h.s.TakeNotices()
			starts := mgrStarts(h)
			crash(h, c.again, c.cause)
			// Once a new start has failed, that is said whatever the VPN has
			// told of the end before.
			checkVPNEnd(t, h, c.event, c.detail, c.system || c.again)
			if again := mgrStarts(h) != starts; again != c.again {
				t.Errorf("started again: %v", again)
			}
			if st := h.s.Status(); !c.again && (st.Core != model.CoreStopped || st.CoreError != "") {
				t.Errorf("status %s %q", st.Core, st.CoreError)
			}
			must(t, h.s.StartCore())
			if n := h.s.Messages().Pending; len(n) != 0 {
				t.Errorf("connected, and still waiting: %+v", n)
			}
		})
	}
}

// It ended before Lanflow was opened: that is told, and nothing starts.
func TestVPNEndedBefore(t *testing.T) {
	cases := append(vpnEndCases[:len(vpnEndCases):len(vpnEndCases)], vpnEndCase{"killed", core.ErrVPNKilled, EvVPNEnded, "VPN 进程意外结束。", false, false})
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h, _ := phoneHarness(t, perm.Allowed)
			asked := 0
			h.s.d.vpnEnd = func() error { asked++; return c.cause }
			h.s.adoptVPN()
			checkVPNEnd(t, h, c.event, c.detail, c.system)
			if mgrStarts(h) != 0 || h.s.Status().Core != model.CoreStopped || asked != 1 {
				t.Errorf("%d starts, status %s, asked %d times", mgrStarts(h), h.s.Status().Core, asked)
			}
			must(t, h.s.StartCore())
			if n := h.s.Messages().Pending; len(n) != 0 {
				t.Errorf("connected, and still waiting: %+v", n)
			}
		})
	}
	t.Run("nothing to tell", func(t *testing.T) {
		h, _ := phoneHarness(t, perm.Allowed)
		h.s.d.vpnEnd = func() error { return nil }
		h.s.adoptVPN()
		checkVPNEnd(t, h, "", "", false)
	})
	t.Run("the user was faster", func(t *testing.T) {
		h, _ := phoneHarness(t, perm.Allowed)
		h.s.d.vpnEnd = func() error { return core.ErrVPNTaken }
		h.s.wish.Store(wishOn)
		h.s.adoptVPN()
		checkVPNEnd(t, h, "", "", false)
	})
	t.Run("it is up", func(t *testing.T) {
		h, _ := phoneHarness(t, perm.Allowed)
		h.s.d.vpnUp = func(context.Context) (bool, error) { return true, nil }
		h.s.d.vpnEnd = func() error { t.Error("asked how it ended"); return nil }
		h.s.wish.Store(wishOn)
		h.s.lookAtVPN()
	})
}

// One that the user turns off while it starts is no failure.
func TestVPNTurnedOffStarting(t *testing.T) {
	h, _ := phoneHarness(t, perm.Allowed)
	setStartErr(h, fmt.Errorf("%w (userInitiated)", core.ErrUserStop))
	must(t, h.s.StartCore())
	if st := h.s.Status(); st.Core != model.CoreStopped || st.CoreError != "" {
		t.Errorf("status %s %q", st.Core, st.CoreError)
	}
	checkVPNEnd(t, h, "", "", false)
}

// What the VPN told of its end counts no more once Lanflow has tried to start it
// again: later, by itself, or so often that it gives up.
func TestVPNToldAndLost(t *testing.T) {
	cause := toldAlready(errExit)
	lost := func(t *testing.T, h *harness) {
		t.Helper()
		if !waitFor(func() bool { _, ok := h.s.standing(EvVPNDown); return ok }) {
			t.Fatal("not told")
		}
		if ns := newNotices(h); len(ns) != 1 || ns[0].Event != EvVPNDown || !ns[0].System {
			t.Errorf("notices %+v", ns)
		}
	}
	t.Run("the new start comes later", func(t *testing.T) {
		h, _ := phoneHarness(t, perm.Allowed)
		must(t, h.s.StartCore())
		h.s.TakeNotices()
		h.s.crashDelayFirst, h.s.crashBase = true, 20*time.Millisecond
		setStartErr(h, errors.New("no network"))
		setMgrRunning(h, false)
		h.s.handleCrash(cause)
		lost(t, h)
	})
	t.Run("too often", func(t *testing.T) {
		h, _ := phoneHarness(t, perm.Allowed)
		must(t, h.s.StartCore())
		h.s.crashMaxTries = 1
		crash(h, false, cause)
		h.s.TakeNotices()
		starts := mgrStarts(h)
		crash(h, false, cause)
		lost(t, h)
		if mgrStarts(h) != starts {
			t.Error("started again")
		}
	})
}

// Another VPN app, or the system, takes the VPN while it starts: it is left to
// them, and the config is not to blame.
func TestVPNLeftStarting(t *testing.T) {
	for _, c := range []struct {
		name string
		vpnEndCase
	}{
		{"another VPN", vpnEndCases[2]},
		{"another VPN, told", vpnEndCases[3]},
		{"the system", vpnEndCases[4]},
	} {
		// meets has the next start end as c says, and any after it work.
		meets := func(h *harness, p *phoneSystem) {
			first, allowed := true, h.mgr.startFn
			h.mgr.mu.Lock()
			defer h.mgr.mu.Unlock()
			h.mgr.startFn = func(spec core.Spec) error {
				if !first {
					return allowed(spec)
				}
				first = false
				if errors.Is(c.cause, core.ErrVPNTaken) {
					p.setOff()
				}
				return fmt.Errorf("the VPN is down: %w", c.cause)
			}
		}
		check := func(t *testing.T, h *harness, p *phoneSystem, starts int) {
			t.Helper()
			if n := mgrStarts(h); n != starts+1 || p.enabled != 0 {
				t.Errorf("%d starts, the VPN was taken back %d times", n-starts, p.enabled)
			}
			if st := h.s.Status(); st.Core != model.CoreStopped || st.CoreError != "" {
				t.Errorf("status %s %q", st.Core, st.CoreError)
			}
			if _, ok := h.s.standing(EvRollback); ok {
				t.Error("the config is blamed")
			}
			if list := h.s.refusedConfigs(); len(list) != 0 {
				t.Errorf("the config is kept as one that does not start: %+v", list)
			}
			checkVPNEnd(t, h, c.event, c.detail, c.system)
		}
		t.Run(c.name+", as the user connects", func(t *testing.T) {
			h, p := phoneHarness(t, perm.Allowed)
			must(t, h.s.StartCore())
			must(t, h.s.StopCore())
			h.s.TakeNotices()
			worked, err := os.ReadFile(h.s.runtime)
			must(t, err)
			cur, _ := h.store.Current()
			must(t, h.store.SetContent(cur.ID, []byte("proxies: [] # new\n")))
			starts := mgrStarts(h)
			meets(h, p)
			must(t, h.s.StartCore())
			check(t, h, p, starts)
			// The next start falls back to one that has run.
			if now, _ := os.ReadFile(h.s.runtime); string(now) != string(worked) {
				t.Errorf("runtime.yaml is one that never ran:\n%s", now)
			}
			must(t, h.s.StartCore())
			if n := h.s.Messages().Pending; len(n) != 0 || !h.s.running() {
				t.Errorf("connected %v, and still waiting: %+v", h.s.running(), n)
			}
		})
		t.Run(c.name+", as it starts again", func(t *testing.T) {
			h, p := phoneHarness(t, perm.Allowed)
			must(t, h.s.StartCore())
			h.s.TakeNotices()
			starts := mgrStarts(h)
			meets(h, p)
			setMgrRunning(h, false)
			h.s.handleCrash(errExit)
			check(t, h, p, starts)
		})
		t.Run(c.name+", as the config before is tried", func(t *testing.T) {
			h, p := phoneHarness(t, perm.Allowed)
			must(t, h.s.StartCore())
			must(t, h.s.StopCore())
			h.s.TakeNotices()
			starts := mgrStarts(h)
			meets(h, p)
			next, broken := h.mgr.startFn, true
			h.mgr.mu.Lock()
			h.mgr.startFn = func(spec core.Spec) error {
				if broken {
					broken = false
					return errExit
				}
				return next(spec)
			}
			h.mgr.mu.Unlock()
			must(t, h.s.StartCore())
			check(t, h, p, starts+1)
		})
	}
}

// Lanflow, in the background with no VPN, comes back to the front: one that the
// user turned on in the system settings has ended meanwhile.
func TestVPNEndedAway(t *testing.T) {
	comeBack := func(h *harness) {
		h.s.SetBackground(true)
		h.s.SetBackground(false)
	}
	// away is Lanflow with a VPN that ended for cause, which is known once.
	away := func(t *testing.T, cause error) (*harness, *phoneSystem, func() int) {
		h, p := phoneHarness(t, perm.Allowed)
		var asked atomic.Int32
		h.s.d.vpnEnd = func() error {
			if asked.Add(1) > 1 {
				return nil
			}
			return cause
		}
		return h, p, func() int { return int(asked.Load()) }
	}
	for _, c := range vpnEndCases {
		// What they asked of Lanflow before that is over.
		for name, before := range map[string]func(*testing.T, *harness){
			"": func(*testing.T, *harness) {},
			", after 断开": func(t *testing.T, h *harness) {
				must(t, h.s.StartCore())
				must(t, h.s.StopCore())
			},
			", after 连接": func(t *testing.T, h *harness) {
				must(t, h.s.StartCore())
				crash(h, false, core.ErrUserStop)
			},
		} {
			t.Run(c.name+name, func(t *testing.T) {
				h, _, asked := away(t, c.cause)
				before(t, h)
				h.s.TakeNotices()
				starts := mgrStarts(h)
				comeBack(h)
				if !waitFor(func() bool { return asked() > 0 }) {
					t.Fatal("nobody asked how it ended")
				}
				operationDone(h)
				checkVPNEnd(t, h, c.event, c.detail, c.system)
				if mgrStarts(h) != starts || h.s.Status().Core != model.CoreStopped {
					t.Errorf("%d starts, status %s", mgrStarts(h)-starts, h.s.Status().Core)
				}
				// It is told once.
				comeBack(h)
				waitFor(func() bool { return asked() > 1 })
				if ns := newNotices(h); len(ns) != 0 {
					t.Errorf("told again: %+v", ns)
				}
			})
		}
	}
	// hanging answers that the VPN is down, the first time only as told to.
	hanging := func(asks, goOn chan struct{}) func(context.Context) (bool, error) {
		var asked atomic.Bool
		return func(context.Context) (bool, error) {
			if asked.CompareAndSwap(false, true) {
				close(asks)
				<-goOn
			}
			return false, nil
		}
	}
	quiet := func(t *testing.T, h *harness, asked func() int) {
		t.Helper()
		time.Sleep(50 * time.Millisecond)
		if n := asked(); n != 0 {
			t.Errorf("asked %d times how it ended", n)
		}
		if ns := newNotices(h); len(ns) != 0 {
			t.Errorf("told %+v", ns)
		}
	}
	t.Run("the VPN is up", func(t *testing.T) {
		h, p, asked := away(t, core.ErrVPNTaken)
		p.mu.Lock()
		p.up = true
		p.mu.Unlock()
		comeBack(h)
		quiet(t, h, asked)
	})
	t.Run("the system does not say", func(t *testing.T) {
		h, _, asked := away(t, core.ErrVPNTaken)
		h.s.d.vpnUp = func(context.Context) (bool, error) { return false, errors.New("on its way") }
		comeBack(h)
		quiet(t, h, asked)
	})
	t.Run("Lanflow runs it", func(t *testing.T) { // handleCrash has the reason
		h, _, asked := away(t, core.ErrVPNTaken)
		must(t, h.s.StartCore())
		h.s.TakeNotices()
		comeBack(h)
		quiet(t, h, asked)
	})
	t.Run("the user is faster", func(t *testing.T) {
		h, _, asked := away(t, core.ErrVPNTaken)
		asks, goOn := make(chan struct{}), make(chan struct{})
		h.s.d.vpnUp = hanging(asks, goOn)
		comeBack(h)
		<-asks // and holds up neither the UI thread nor the start
		must(t, h.s.StartCore())
		h.s.TakeNotices()
		close(goOn)
		quiet(t, h, asked)
	})
	t.Run("the user has disconnected", func(t *testing.T) {
		h, _, asked := away(t, core.ErrVPNTaken)
		asks, goOn := make(chan struct{}), make(chan struct{})
		h.s.d.vpnUp = hanging(asks, goOn)
		comeBack(h)
		<-asks
		h.s.wish.Store(wishOff)
		close(goOn)
		waitFor(func() bool { return asked() > 0 })
		operationDone(h)
		checkVPNEnd(t, h, "", "", false)
	})
}

// The extension's notification is that of the app's notice: a click on it, and
// what withdraws it, go by the key.
func TestVPNNoticeKey(t *testing.T) {
	asPhone(t)
	for _, ev := range []EventID{EvVPNDown, EvVPNTaken} {
		if n := NewNotice(ev, "", ""); n.Key != iosvpn.NoticeKey || !n.System {
			t.Errorf("%s: %+v", ev, n)
		}
	}
	if PlaceOf(iosvpn.NoticeKey) != PlaceOverview {
		t.Error("a click leads elsewhere")
	}
	if !errors.Is(toldAlready(core.ErrVPNTaken), core.ErrVPNTaken) || toldAlready(errExit).Error() != errExit.Error() {
		t.Error("the cause is lost")
	}
}

// The VPN goes while it starts with a new config, which says nothing about the
// config: the next start that fails still has the one that worked.
func TestVPNEndsStartingKeepsBackup(t *testing.T) {
	for name, cause := range map[string]error{
		"user stop": fmt.Errorf("%w (userInitiated)", core.ErrUserStop),
		"revoked":   core.ErrVPNRevoked,
		"taken":     core.ErrVPNTaken,
	} {
		t.Run(name, func(t *testing.T) {
			h, _ := phoneHarness(t, perm.Allowed)
			must(t, h.s.StartCore())
			must(t, h.s.StopCore())
			worked, err := os.ReadFile(h.s.runtime)
			must(t, err)
			cur, _ := h.store.Current()
			must(t, h.store.SetContent(cur.ID, []byte("proxies: [] # new\n")))
			setStartErr(h, cause)
			must(t, h.s.StartCore())
			if st := h.s.Status().Core; st != model.CoreStopped {
				t.Fatalf("core %s", st)
			}
			h.mgr.mu.Lock()
			h.mgr.startFn = func(spec core.Spec) error {
				if b, _ := os.ReadFile(spec.Config); string(b) == string(worked) {
					return nil
				}
				return errors.New("bad config")
			}
			h.mgr.mu.Unlock()
			must(t, h.s.StartCore())
			if !h.s.running() {
				t.Fatal("not back to the config that worked")
			}
		})
	}
}

// The user turns the VPN off while the config that worked is tried again: it is
// off, and nothing is said of a config in use.
func TestUserStopsFallback(t *testing.T) {
	h, _ := phoneHarness(t, perm.Allowed)
	must(t, h.s.StartCore())
	must(t, h.s.StopCore())
	cur, _ := h.store.Current()
	must(t, h.store.SetContent(cur.ID, []byte("proxies: [] # new\n")))
	h.s.TakeNotices()
	starts := 0
	h.mgr.mu.Lock()
	h.mgr.startFn = func(core.Spec) error {
		if starts++; starts == 1 {
			return errors.New("bad config")
		}
		return core.ErrUserStop
	}
	h.mgr.mu.Unlock()
	must(t, h.s.StartCore())
	if ns := newNotices(h); starts != 2 || h.s.Status().Core != model.CoreStopped || len(ns) != 0 {
		t.Fatalf("%d starts, core %s, notices %+v", starts, h.s.Status().Core, ns)
	}
}

// Each end that Lanflow finds was of a VPN that was up since the one before,
// whose message is over: also one the user ignored.
func TestVPNEndsTwiceAway(t *testing.T) {
	h, _ := phoneHarness(t, perm.Allowed)
	h.s.TakeNotices()
	var cause error
	h.s.d.vpnEnd = func() error { c := cause; cause = nil; return c }
	end := func(c error) []Notice {
		cause = c
		h.s.lookAtVPNEnd()
		return newNotices(h)
	}
	end(errors.New("exit"))
	end(core.ErrVPNTaken)
	list := h.s.Messages().Pending
	if len(list) != 1 || list[0].Event != EvVPNTaken {
		t.Fatalf("pending %+v", list)
	}
	must(t, h.s.IgnoreMessage(list[0].ID))
	h.s.TakeNotices()
	if ns := end(core.ErrVPNTaken); len(ns) != 1 || len(h.s.Messages().Pending) != 1 {
		t.Fatalf("after an ignored one: notices %+v, pending %+v", ns, h.s.Messages().Pending)
	}
	end(core.ErrUserStop)
	if list := h.s.Messages().Pending; len(list) != 0 {
		t.Fatalf("the user turned it on and off: pending %+v", list)
	}
}

// The notification that the VPN has shown of its end stays, whatever Lanflow
// said of an end before: it has the same key.
func TestVPNEndsTwiceTold(t *testing.T) {
	for name, first := range map[string]error{"same": core.ErrVPNTaken, "other": errors.New("exit")} {
		t.Run(name, func(t *testing.T) {
			h, _ := phoneHarness(t, perm.Allowed)
			h.s.TakeNotices()
			end := func(c error) []Notice {
				h.s.d.vpnEnd = func() error { return c }
				h.s.lookAtVPNEnd()
				return h.s.TakeNotices()
			}
			end(toldAlready(first))
			over, said := 0, 0
			for _, n := range end(toldAlready(core.ErrVPNTaken)) {
				if n.System {
					t.Errorf("for the system: %+v", n)
				}
				if n.Resolved {
					over++
				} else {
					said++
				}
			}
			if over != 1 || said != 1 {
				t.Errorf("%d over, %d said", over, said)
			}
			// Turned on and off since: what the system shows is over too.
			ns := end(core.ErrUserStop)
			if len(ns) != 1 || !ns[0].Resolved || !ns[0].System {
				t.Errorf("turned off: %+v", ns)
			}
		})
	}
}
