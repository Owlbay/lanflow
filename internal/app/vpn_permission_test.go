package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"lanflow/internal/core"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/platform/tunnel"
	"lanflow/internal/profile"
)

// phoneSystem is a phone whose VPN the user has to allow: the prompts are the
// perm.Fake's, and the core only starts while the VPN is ready, as with the
// real tunnels.
type phoneSystem struct {
	*perm.Fake
	mu      sync.Mutex
	off     bool // another VPN has our place
	enabled int
	up      bool // the VPN runs, whoever started it

	enabling func() error // when set, how EnableVPN ends
}

func (p *phoneSystem) VPNState(context.Context) (tunnel.VPNState, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch st := p.Items().Query(context.Background(), perm.VPN); {
	case st == perm.Restricted:
		return tunnel.VPNForbidden, nil
	case !st.Given():
		return tunnel.VPNMissing, nil
	case p.off:
		return tunnel.VPNOff, nil
	}
	return tunnel.VPNReady, nil
}

func (p *phoneSystem) AskVPN(context.Context) (bool, error) { panic("asked past perm.Items") }

func (p *phoneSystem) EnableVPN(context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.enabling != nil {
		if err := p.enabling(); err != nil {
			return err
		}
	}
	if p.off {
		p.off = false
		p.enabled++
	}
	return nil
}

func (p *phoneSystem) OpenVPNSettings(context.Context) error { return nil }

func (p *phoneSystem) setOff() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.off = true
}

// phoneHarness is a service on a phone where the VPN stands at st.
func phoneHarness(t *testing.T, st perm.State) (*harness, *phoneSystem) {
	t.Helper()
	asPhone(t)
	h := newHarness(t, nil)
	return h, onPhoneSystem(h, st)
}

func onPhoneSystem(h *harness, st perm.State) *phoneSystem {
	p := &phoneSystem{Fake: perm.NewFake(st)}
	h.s.d.perms = perm.Items{perm.VPN: p.Items()[perm.VPN]}
	h.s.d.vpn = p
	h.s.d.vpnUp = func(context.Context) (bool, error) {
		p.mu.Lock()
		defer p.mu.Unlock()
		return p.up, nil
	}
	h.mgr.mu.Lock()
	defer h.mgr.mu.Unlock()
	h.mgr.startFn = func(core.Spec) error {
		if st, _ := p.VPNState(context.Background()); st != tunnel.VPNReady {
			return core.ErrVPNMissing
		}
		return h.mgr.startErr
	}
	return p
}

// noAnswer is the controller of a core that hangs.
type noAnswer struct {
	ctrlClient
	hangs atomic.Bool
}

func (c *noAnswer) Version(ctx context.Context) (string, error) {
	if c.hangs.Load() {
		return "", errors.New("no answer")
	}
	return c.ctrlClient.Version(ctx)
}

// connect is what a click on the big switch does (env.Env.StartCore).
func connect(s *Service) error {
	err := s.StartCore()
	if _, need := AuthNeeded(err); !need {
		return err
	}
	if err := s.RequestPermissions([]Permission{perm.VPN}); err != nil {
		return err
	}
	return s.StartCore()
}

// quiet fails when the user was asked, the core started, or a notice told of
// anything.
func quiet(t *testing.T, h *harness, p *phoneSystem) {
	t.Helper()
	time.Sleep(20 * time.Millisecond)
	if r := p.Requests(); len(r) != 0 {
		t.Errorf("asked for %v", r)
	}
	if st := h.s.Status(); st.Core != model.CoreStopped || st.CoreError != "" {
		t.Errorf("core %v, %q", st.Core, st.CoreError)
	}
	for _, n := range h.s.TakeNotices() {
		if !n.Resolved {
			t.Errorf("notice %+v", n)
		}
	}
}

// Only connecting has the system ask for the VPN: specs/permission-on-use §3.2.
// What the window does upon an import is in internal/view/subs and overview.
func TestVPNOnlyOnConnect(t *testing.T) {
	fresh := func(t *testing.T, st perm.State) (*harness, *phoneSystem) {
		h, p := phoneHarness(t, st)
		cur, _ := h.store.Current()
		must(t, h.store.Delete(cur.ID))
		_ = h.store.SetCurrent("")
		h.prof.fetched = profile.Fetched{Data: []byte("proxies: []\n")}
		return h, p
	}
	file := func(t *testing.T) string {
		path := filepath.Join(t.TempDir(), "a.yaml")
		must(t, os.WriteFile(path, []byte("proxies: []\n"), 0o600))
		return path
	}
	node := model.ManualNode{Name: "n", Type: "ss", Server: "192.0.2.1", Port: 443, Cipher: "aes-128-gcm", Password: "x"}
	for name, do := range map[string]func(t *testing.T, h *harness) error{
		"open the app": func(_ *testing.T, h *harness) error { h.s.bootstrap(); return nil },
		"import a file": func(t *testing.T, h *harness) error {
			_, err := h.s.ImportSubscriptionFile(file(t), true)
			return err
		},
		"import a link": func(_ *testing.T, h *harness) error {
			_, err := h.s.ImportSubscriptionURL("https://example.com/sub", "a", "", false, true)
			return err
		},
		"sync or a data bundle": func(_ *testing.T, h *harness) error {
			sub, err := h.store.Put(model.Subscription{Name: "a", Source: "file"})
			if err != nil {
				return err
			}
			if err := h.store.SetContent(sub.ID, []byte("proxies: []\n")); err != nil {
				return err
			}
			_, err = h.s.useSubscription(sub.ID, forLanflow)
			return err
		},
		"a node of the user's own": func(_ *testing.T, h *harness) error { _, err := h.s.SaveManualNode(node); return err },
	} {
		// Also once it is allowed Lanflow does not connect by itself.
		for _, st := range []perm.State{perm.NotAsked, perm.Allowed} {
			t.Run(name+"/"+string(st), func(t *testing.T) {
				h, p := fresh(t, st)
				must(t, do(t, h))
				quiet(t, h, p)
				if n := mgrStarts(h); n != 0 {
					t.Errorf("started %d times", n)
				}
			})
		}
	}

	t.Run("connect", func(t *testing.T) {
		h, p := phoneHarness(t, perm.NotAsked)
		must(t, connect(h.s))
		if r := p.Requests(); len(r) != 1 || !h.s.running() || mgrStarts(h) != 1 {
			t.Fatalf("asked %v, running %v, %d starts", r, h.s.running(), mgrStarts(h))
		}
		must(t, h.s.StopCore())
		must(t, connect(h.s))
		if r := p.Requests(); len(r) != 1 {
			t.Fatalf("asked again: %v", r)
		}
	})

	t.Run("refused", func(t *testing.T) {
		h, p := phoneHarness(t, perm.Allowed)
		must(t, h.s.StartCore()) // leaves a config to roll back to
		must(t, h.s.StopCore())
		p.Set(perm.VPN, perm.NotAsked)
		p.Answer = func(context.Context, Permission) (perm.State, error) { return perm.Denied, nil }
		h.s.TakeNotices()
		starts := mgrStarts(h)
		err := connect(h.s)
		if need, ok := AuthNeeded(err); !ok || need.State != perm.Denied || !need.CanAsk() {
			t.Fatalf("err = %v", err)
		}
		if r := p.Requests(); len(r) != 1 {
			t.Fatalf("asked %d times", len(r))
		}
		if mgrStarts(h) != starts || h.s.Status().Core != model.CoreStopped || h.s.Status().CoreError != "" {
			t.Fatalf("%d starts, %+v", mgrStarts(h)-starts, h.s.Status())
		}
		if ns := h.s.TakeNotices(); len(ns) != 0 {
			t.Fatalf("notices %+v", ns)
		}
	})

	// The user removes the VPN in the system settings, or turns to another
	// one, and the core goes away with it.
	for name, gone := range map[string]func(p *phoneSystem){
		"removed":     func(p *phoneSystem) { p.Set(perm.VPN, perm.NotAsked) },
		"another VPN": func(p *phoneSystem) { p.setOff() },
	} {
		for how, restart := range map[string]func(h *harness){
			"crash": func(h *harness) { setMgrRunning(h, false); h.s.handleCrash(errors.New("exited")) },
			"hangs after a wake": func(h *harness) {
				h.s.d.ctrl.(*noAnswer).hangs.Store(true)
				h.s.recheckWith(model.NetInfo{}, nil, false, true, nil)
			},
		} {
			t.Run("restart/"+name+"/"+how, func(t *testing.T) {
				h, p := phoneHarness(t, perm.Allowed)
				h.s.d.ctrl = &noAnswer{ctrlClient: h.s.d.ctrl}
				must(t, h.s.StartCore())
				h.s.TakeNotices()
				starts := mgrStarts(h)
				gone(p)
				restart(h)
				quiet(t, h, p)
				if n := mgrStarts(h) - starts; n != 0 || p.enabled != 0 {
					t.Errorf("%d starts, enabled %d times", n, p.enabled)
				}
			})
		}
	}

	// While the VPN stands, a crash is restarted as ever.
	t.Run("restart/allowed", func(t *testing.T) {
		h, p := phoneHarness(t, perm.Allowed)
		must(t, h.s.StartCore())
		setMgrRunning(h, false)
		h.s.handleCrash(errors.New("exited"))
		if !h.s.running() || len(p.Requests()) != 0 {
			t.Fatalf("status %+v, asked %v", h.s.Status(), p.Requests())
		}
	})
}

// The VPN is gone though it was there a moment before: no rollback, no error.
func TestVPNMissingAtStart(t *testing.T) {
	h, p := phoneHarness(t, perm.Allowed)
	must(t, h.s.StartCore())
	must(t, h.s.StopCore())
	runtime, err := os.ReadFile(h.s.runtime)
	must(t, err)
	starts := mgrStarts(h)
	h.s.TakeNotices()
	h.mgr.mu.Lock()
	h.mgr.startFn = func(core.Spec) error { p.Set(perm.VPN, perm.NotAsked); return core.ErrVPNMissing }
	h.mgr.mu.Unlock()
	if _, need := AuthNeeded(h.s.StartCore()); !need {
		t.Fatal("the window does not get to know that it has to ask")
	}
	if n := mgrStarts(h) - starts; n != 1 {
		t.Fatalf("started %d times", n)
	}
	quiet(t, h, p)
	if now, _ := os.ReadFile(h.s.runtime); string(now) != string(runtime) {
		t.Fatal("the config was not put back")
	}
}

// The user turned to another VPN and connects again: ours takes its place.
func TestConnectTakesVPNBack(t *testing.T) {
	h, p := phoneHarness(t, perm.Allowed)
	p.setOff()
	must(t, h.s.StartCore())
	if !h.s.running() || p.enabled != 1 || len(p.Requests()) != 0 {
		t.Fatalf("running %v, enabled %d, asked %v", h.s.running(), p.enabled, p.Requests())
	}
}

// Until ours really starts, the other VPN keeps its place: a start that fails
// before that, or is called off, has changed nothing.
func TestConnectLeavesVPNUntilStart(t *testing.T) {
	for name, c := range map[string]struct {
		prepare func(h *harness)
		fails   bool
	}{
		"nothing to run":   {func(h *harness) { _ = h.store.SetCurrent("") }, true},
		"a config refused": {func(h *harness) { h.core.validateErr = errors.New("bad") }, true},
		"called off while it waits for the geodata": {func(h *harness) {
			h.s.geoReady = make(chan struct{})
			h.s.goBackground(func() { time.Sleep(30 * time.Millisecond); _ = h.s.CancelStart() })
		}, false},
		"called off as the config is checked": {func(h *harness) {
			h.core.mu.Lock()
			h.core.validateFn = func(context.Context) error { return h.s.CancelStart() }
			h.core.mu.Unlock()
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			h, p := phoneHarness(t, perm.Allowed)
			p.setOff()
			c.prepare(h)
			if err := h.s.StartCore(); (err != nil) != c.fails {
				t.Fatalf("err = %v", err)
			}
			if st, _ := p.VPNState(context.Background()); st != tunnel.VPNOff || mgrStarts(h) != 0 {
				t.Fatalf("the VPN is %v, enabled %d times, %d starts", st, p.enabled, mgrStarts(h))
			}
		})
	}
}

// A start that nobody asked for takes no other VPN's place, also when that one
// came just now.
func TestRestartLeavesOtherVPN(t *testing.T) {
	h, p := phoneHarness(t, perm.Allowed)
	p.setOff()
	h.s.opMu.Lock()
	must(t, h.s.startLocked())
	h.s.opMu.Unlock()
	if p.enabled != 0 || h.s.running() || mgrStarts(h) != 1 {
		t.Fatalf("enabled %d times, running %v, %d starts", p.enabled, h.s.running(), mgrStarts(h))
	}
}

// Another VPN that does not give way is why it does not connect: said once,
// on the connection card, and the config is not blamed for it.
func TestConnectVPNNotTaken(t *testing.T) {
	for how, start := range map[string]func(s *Service) error{"connect": connect, "restart": (*Service).RestartCore} {
		for name, c := range map[string]struct {
			err  error
			says string
		}{
			"refused":   {errors.New("configuration is stale"), "configuration is stale"},
			"no answer": {fmt.Errorf("enable: %w", context.DeadlineExceeded), "系统没有响应"},
		} {
			t.Run(how+"/"+name, func(t *testing.T) {
				h, p := phoneHarness(t, perm.Allowed)
				must(t, h.s.StartCore()) // leaves a config to roll back to
				must(t, h.s.StopCore())
				runtime, err := os.ReadFile(h.s.runtime)
				must(t, err)
				h.s.TakeNotices()
				p.setOff()
				starts, tries := mgrStarts(h), 0
				p.enabling = func() error { tries++; return c.err }
				err = start(h.s)
				st := h.s.Status()
				if err == nil || st.Core != model.CoreError || st.CoreError != err.Error() || !strings.Contains(st.CoreError, "无法启动系统 VPN："+c.says) {
					t.Fatalf("err = %v, %v %q", err, st.Core, st.CoreError)
				}
				if mgrStarts(h) != starts || tries != 1 {
					t.Errorf("%d starts, enabled %d times", mgrStarts(h)-starts, tries)
				}
				if ns := h.s.TakeNotices(); len(ns) != 0 {
					t.Errorf("notices %+v", ns)
				}
				if now, _ := os.ReadFile(h.s.runtime); string(now) != string(runtime) {
					t.Error("the config was not put back")
				}
				p.enabling = nil
				must(t, start(h.s))
				if st := h.s.Status(); st.Core != model.CoreRunning || st.CoreError != "" {
					t.Errorf("again: %v %q", st.Core, st.CoreError)
				}
			})
		}
	}
	t.Run("called off", func(t *testing.T) {
		h, p := phoneHarness(t, perm.Allowed)
		p.setOff()
		p.enabling = func() error { _ = h.s.CancelStart(); return context.Canceled }
		must(t, h.s.StartCore())
		if st := h.s.Status(); st.Core != model.CoreStopped || st.CoreError != "" || mgrStarts(h) != 0 {
			t.Fatalf("%v %q, %d starts", st.Core, st.CoreError, mgrStarts(h))
		}
	})
}

// How long the user takes is not of the start's time, and nothing runs
// meanwhile. A yes after calling it off is kept, but starts nothing.
func TestVPNAnswerTakesItsTime(t *testing.T) {
	h, p := phoneHarness(t, perm.NotAsked)
	prompts := holdPrompts(p.Fake)
	prompts.stuck = true // neither system takes it back
	first := make(chan error, 1)
	go func() { first <- connect(h.s) }()
	prompts.wait(t, perm.VPN)
	if st := h.s.Status(); st.Core != model.CoreStopped || mgrStarts(h) != 0 {
		t.Fatalf("while asked: %v, %d starts", st.Core, mgrStarts(h))
	}
	if !h.s.opMu.TryLock() {
		t.Fatal("waiting for the user holds up everything else")
	}
	h.s.opMu.Unlock()
	must(t, h.s.CancelPermission(perm.VPN))
	must(t, h.s.CancelStart())
	if err := result(t, first); !errors.Is(err, ErrAuthCanceled) {
		t.Fatalf("called off: %v", err)
	}

	// Connecting again waits for the same prompt.
	second := make(chan error, 1)
	go func() { second <- connect(h.s) }()
	if !waitFor(func() bool { st, _ := statusOf(h, perm.VPN); return st.Waiting }) {
		t.Fatal("not waiting")
	}
	must(t, h.s.CancelPermission(perm.VPN))
	if err := result(t, second); !errors.Is(err, ErrAuthCanceled) {
		t.Fatalf("called off again: %v", err)
	}
	prompts.answer <- perm.Allowed
	if !waitFor(func() bool { st, _ := statusOf(h, perm.VPN); return st.State.Given() }) {
		t.Fatal("the late answer is not kept")
	}
	time.Sleep(50 * time.Millisecond)
	if h.s.running() || mgrStarts(h) != 0 || len(p.Requests()) != 1 {
		t.Fatalf("running %v, %d starts, asked %v", h.s.running(), mgrStarts(h), p.Requests())
	}
	must(t, connect(h.s))
	if !h.s.running() || len(p.Requests()) != 1 {
		t.Fatalf("running %v, asked %v", h.s.running(), p.Requests())
	}
}

// Several clicks at once share one prompt and come to one connection.
func TestConnectTogether(t *testing.T) {
	h, p := phoneHarness(t, perm.NotAsked)
	prompts := holdPrompts(p.Fake)
	out := make(chan error, 8)
	for range cap(out) {
		go func() { out <- connect(h.s) }()
	}
	prompts.wait(t, perm.VPN)
	prompts.answer <- perm.Allowed
	for range cap(out) {
		must(t, result(t, out))
	}
	if !h.s.running() || len(p.Requests()) != 1 {
		t.Fatalf("running %v, asked %v", h.s.running(), p.Requests())
	}
}

// Without anything to connect with, nobody is asked for the VPN first.
func TestConnectWithoutConfig(t *testing.T) {
	h, p := phoneHarness(t, perm.NotAsked)
	_ = h.store.SetCurrent("")
	err := connect(h.s)
	if _, need := AuthNeeded(err); err == nil || need || len(p.Requests()) != 0 {
		t.Fatalf("err = %v, asked %v", err, p.Requests())
	}
}

// As the app opens the window gets to know that the system will ask.
func TestVPNKnownOnOpen(t *testing.T) {
	h, _ := phoneHarness(t, perm.NotAsked)
	h.s.bootstrap()
	if !waitFor(func() bool { st, ok := statusOf(h, perm.VPN); return ok && st.State == perm.NotAsked }) {
		t.Fatalf("permissions %+v", h.s.Permissions())
	}
}

// iOS ends the app and leaves the VPN: opening the app takes it over, and
// does not start it a second time (vpn_adopt_test.go has what it runs).
func TestVPNRunsOnWithoutTheApp(t *testing.T) {
	for _, c := range []struct {
		name             string
		adopt            error
		state            perm.State
		running          bool
		starts, requests int
	}{
		{"taken over", nil, perm.Allowed, true, 0, 0},
		{"does not answer", errors.New("no answer"), perm.Allowed, true, 1, 0},
		{"just went down", core.ErrNothingToAdopt, perm.Allowed, false, 0, 0},
		{"not allowed any more", errors.New("no answer"), perm.NotAsked, false, 0, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, p := phoneHarness(t, perm.Allowed)
			must(t, h.s.StartCore()) // the last run's
			must(t, h.s.StopCore())
			starts := mgrStarts(h)
			p.up = true
			p.Set(perm.VPN, c.state)
			h.mgr.mu.Lock()
			h.mgr.adoptErr = c.adopt
			h.mgr.mu.Unlock()
			h.s.bootstrap()
			if h.s.running() != c.running || mgrStarts(h)-starts != c.starts || len(p.Requests()) != c.requests {
				t.Fatalf("running %v, %d starts, asked %v", h.s.running(), mgrStarts(h)-starts, p.Requests())
			}
		})
	}
}

// A widget or a tile that lacks the permission opens the app, which asks then
// and connects; the commands go on meanwhile.
func TestConnectFromWidget(t *testing.T) {
	setup := func(t *testing.T) (*harness, *phoneSystem, *fakeAndroidHost) {
		h, p := phoneHarness(t, perm.NotAsked)
		onAndroid = func() bool { return true }
		ah := &fakeAndroidHost{}
		h.s.d.android = ah
		return h, p, ah
	}
	t.Run("allowed", func(t *testing.T) {
		h, p, _ := setup(t)
		prompts := holdPrompts(p.Fake)
		h.s.handleAndroidCommand("connect") // returns while the user is asked
		prompts.wait(t, perm.VPN)
		h.s.handleAndroidCommand("connect") // a second click
		prompts.answer <- perm.Allowed
		if !waitFor(h.s.running) || len(p.Requests()) != 1 {
			t.Fatalf("status %+v, asked %v", h.s.Status(), p.Requests())
		}
	})
	t.Run("refused", func(t *testing.T) {
		h, p, _ := setup(t)
		p.Answer = func(context.Context, Permission) (perm.State, error) { return perm.Denied, nil }
		h.s.handleAndroidCommand("connect")
		if !waitFor(func() bool { st, _ := statusOf(h, perm.VPN); return st.State == perm.Denied }) {
			t.Fatal("the connection card has nothing to say")
		}
		time.Sleep(20 * time.Millisecond)
		p.Set(perm.VPN, perm.Allowed) // later nothing connects by itself
		h.s.RecheckPermissions()
		time.Sleep(50 * time.Millisecond)
		if mgrStarts(h) != 0 || len(p.Requests()) != 1 {
			t.Fatalf("%d starts, asked %v", mgrStarts(h), p.Requests())
		}
	})
	t.Run("already running", func(t *testing.T) {
		h, p, _ := setup(t)
		p.Set(perm.VPN, perm.Allowed)
		must(t, h.s.StartCore())
		h.s.handleAndroidCommand("connect")
		time.Sleep(50 * time.Millisecond)
		if mgrStarts(h) != 1 {
			t.Fatalf("%d starts", mgrStarts(h))
		}
	})
	// The window opens where it was left: the reason is on the overview.
	overview := []NoticePlace{PlaceOverview}
	for name, c := range map[string]struct {
		state, answer perm.State
		asking        error // instead of an answer
		starting      error
		none          bool // no subscription
		want          []NoticePlace
		says          string // Status.CoreError has it
	}{
		"managed":                {state: perm.Restricted, want: overview},
		"managed since":          {state: perm.NotAsked, answer: perm.Restricted, want: overview},
		"refused":                {state: perm.NotAsked, answer: perm.Denied, want: overview},
		"called off":             {state: perm.NotAsked, answer: perm.Dismissed},
		"allowed":                {state: perm.Allowed},
		"cannot be asked":        {state: perm.NotAsked, asking: errors.New("no activity"), want: overview, says: "无法启动系统 VPN：no activity"},
		"allowed, but no start":  {state: perm.NotAsked, answer: perm.Allowed, starting: errors.New("no tunnel"), want: overview, says: "no tunnel"},
		"without a subscription": {state: perm.NotAsked, none: true, want: overview, says: "还没有订阅"},
	} {
		t.Run("where the window goes: "+name, func(t *testing.T) {
			h, p, _ := setup(t)
			p.Set(perm.VPN, c.state)
			p.Answer = func(context.Context, Permission) (perm.State, error) {
				if c.asking != nil {
					return perm.NotAsked, c.asking
				}
				return c.answer, nil
			}
			if c.starting != nil {
				h.mgr.mu.Lock()
				h.mgr.startFn = func(core.Spec) error { return c.starting }
				h.mgr.mu.Unlock()
			}
			if c.none {
				must(t, h.store.SetCurrent(""))
			}
			var places []NoticePlace
			h.s.OnOpenPlace(func(p NoticePlace) { places = append(places, p) })
			h.s.TakeNotices()
			h.s.connectFromOutside()
			if !slices.Equal(places, c.want) {
				t.Errorf("opened %q, want %q", places, c.want)
			}
			st := h.s.Status()
			if !strings.Contains(st.CoreError, c.says) || c.says == "" && st.CoreError != "" || c.asking != nil && st.Core != model.CoreError {
				t.Errorf("Status %v %q", st.Core, st.CoreError)
			}
			if ns := h.s.TakeNotices(); len(ns) != 0 {
				t.Errorf("notices %+v", ns)
			}
		})
	}
	t.Run("a tile that starts it at once", func(t *testing.T) {
		h, p, _ := setup(t)
		p.Set(perm.VPN, perm.Allowed)
		h.mgr.mu.Lock()
		h.mgr.startFn = func(core.Spec) error { return errors.New("no tunnel") }
		h.mgr.mu.Unlock()
		var places []NoticePlace
		h.s.OnOpenPlace(func(p NoticePlace) { places = append(places, p) })
		h.s.handleAndroidCommand("start")
		if !slices.Equal(places, overview) {
			t.Errorf("opened %q", places)
		}
	})
	t.Run("before the window", func(t *testing.T) {
		h, p, _ := setup(t)
		p.Set(perm.VPN, perm.Restricted)
		h.s.connectFromOutside()
	})
	// The widget shows that it starts: it has to be told that it does not.
	t.Run("start without the permission", func(t *testing.T) {
		for _, cmd := range []string{"start", "toggle"} {
			h, p, ah := setup(t)
			h.s.pushAndroidExternalState()
			ah.mu.Lock()
			before := len(ah.extStates)
			ah.mu.Unlock()
			h.s.handleAndroidCommand(cmd)
			ah.mu.Lock()
			told := len(ah.extStates) - before
			ah.mu.Unlock()
			if told != 1 || len(p.Requests()) != 0 || mgrStarts(h) != 0 {
				t.Errorf("%s: told %d times, asked %v, %d starts", cmd, told, p.Requests(), mgrStarts(h))
			}
		}
	})
}

// vpnCancelCases are TestCancelChangesNothing's.
var vpnCancelCases = map[string]cancelCase{
	"connect": {
		setup: asPhone,
		prepare: func(h *harness) {
			p := onPhoneSystem(h, perm.NotAsked)
			p.Answer = func(context.Context, Permission) (perm.State, error) { return perm.Dismissed, nil }
		},
		do: func(h *harness) error { return connect(h.s) },
	},
	"connect, called off": {
		setup: asPhone,
		prepare: func(h *harness) {
			p := onPhoneSystem(h, perm.NotAsked)
			p.Answer = func(context.Context, Permission) (perm.State, error) {
				_ = h.s.CancelPermission(perm.VPN)
				<-h.s.rootCtx.Done() // the prompt cannot be taken back
				return "", ErrAuthCanceled
			}
		},
		do: func(h *harness) error { return connect(h.s) },
	},
}

// TestVPNConfigUnread: iOS that does not read or save the VPN's configuration
// as it is to ask is said to the user who connects, in words of theirs.
func TestVPNConfigUnread(t *testing.T) {
	h, p := phoneHarness(t, perm.NotAsked)
	p.Answer = func(context.Context, perm.ID) (perm.State, error) {
		return perm.Unknown, &core.VPNConfigError{Err: errors.New("Config: IPC failed")}
	}
	err := connect(h.s)
	if got, want := Reason(err), "系统没能读取或保存 VPN 配置，请稍后重试。"; got != want || err.Error() != "Config: IPC failed" {
		t.Errorf("connect = %v, whose reason is %q, want %q", err, got, want)
	}
}
