package app

import (
	"context"
	"errors"
	"maps"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"lanflow/internal/controller"
	"lanflow/internal/core"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/platform/tunnel/iosvpn"
)

// extension is the packet tunnel of iOS: it outlives the app, keeps the
// config it was handed last, and is started on that from the system settings
// as well.
type extension struct {
	h *harness
	p *phoneSystem

	mu     sync.Mutex
	status string // as NEVPNStatus names them
	kept   []byte
	lost   error // KeptConfig's
	stops  int
	runs   int                       // of the app, after the first
	other  func(config string) bool  // when set, those take another TUN as well
	staged func(config string) error // when set, StageConfig's
}

func (x *extension) Start(context.Context, core.Spec) error { return nil } // the fakeMgr starts
func (x *extension) Running() bool                          { return false }
func (x *extension) Exited() <-chan error                   { return nil }
func (x *extension) Stop(context.Context) error {
	x.mu.Lock()
	x.stops++
	x.mu.Unlock()
	x.turn("disconnected")
	return nil
}

func (x *extension) KeptConfig(core.Spec) ([]byte, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.kept, x.lost
}

func (x *extension) KeepsTUN(runs, next []byte) bool {
	if x.other != nil && x.other(string(runs)) != x.other(string(next)) {
		return false
	}
	return iosvpn.KeepsTUN(runs, next)
}

func (x *extension) StageConfig(_ context.Context, spec core.Spec) (string, error) {
	if x.staged != nil {
		if data, _ := os.ReadFile(spec.Config); x.staged(string(data)) != nil {
			return "", x.staged(string(data))
		}
	}
	return spec.Config, x.hand(spec.Config)
}

func (x *extension) hand(path string) error {
	data, err := os.ReadFile(path)
	x.mu.Lock()
	defer x.mu.Unlock()
	x.kept, x.lost = data, nil
	return err
}

func (x *extension) turn(status string) {
	x.mu.Lock()
	x.status = status
	x.mu.Unlock()
	x.p.mu.Lock()
	x.p.up = status != "disconnected"
	x.p.mu.Unlock()
}

// load has the core do what config says, as at its start and on a reload.
func (x *extension) load(config []byte) error {
	var c struct {
		Mode string
		Port int    `yaml:"mixed-port"`
		LAN  bool   `yaml:"allow-lan"`
		Log  string `yaml:"log-level"`
	}
	if err := yaml.Unmarshal(config, &c); err != nil {
		return err
	}
	x.h.ctrl.hook(func(f *fakeCtrl) {
		f.configs = controller.Configs{Mode: c.Mode, MixedPort: c.Port, AllowLan: c.LAN, LogLevel: c.Log}
	})
	return nil
}

type extensionCore struct {
	coreTools
	x *extension
}

func (c extensionCore) ExecRunner() core.Runner   { return c.x }
func (c extensionCore) HelperRunner() core.Runner { return c.x }

const adoptSub = `proxies: [{name: a, type: ss, server: 192.0.2.1, port: 1, cipher: aes-128-gcm, password: x}]
proxy-groups: [{name: G, type: select, icon: "https://example.com/i.png", proxies: [a]}]
rules: ["MATCH,G"]
`

// lastRun is a phone whose app connected once. The app that opens next knows
// nothing but what is on the disk. first runs before anything else does.
func lastRun(t *testing.T, first ...func()) (*harness, *extension) {
	t.Helper()
	h, p := phoneHarness(t, perm.Allowed)
	for _, f := range first {
		f()
	}
	cur, _ := h.store.Current()
	must(t, h.store.SetContent(cur.ID, []byte(adoptSub)))
	x := extend(h, p)
	must(t, h.s.StartCore())
	return h, x
}

// extend gives h, on the phone p, the packet tunnel of iOS.
func extend(h *harness, p *phoneSystem) *extension {
	h.s.d.prof = realProfile{}
	h.s.vpnWaitEvery = 5 * time.Millisecond
	x := &extension{h: h, p: p, status: "disconnected"}
	h.s.d.core = extensionCore{h.s.d.core, x}
	allowed := h.mgr.startFn
	h.mgr.mu.Lock()
	h.mgr.startFn = func(spec core.Spec) error {
		if err := allowed(spec); err != nil {
			return err
		}
		if err := x.hand(spec.Config); err != nil {
			return err
		}
		x.turn("connected")
		return x.load(x.kept)
	}
	h.mgr.adoptFn = func() error {
		x.mu.Lock()
		defer x.mu.Unlock()
		if x.status != "connected" {
			return core.ErrNothingToAdopt
		}
		return nil
	}
	h.mgr.mu.Unlock()
	h.ctrl.hook(func(f *fakeCtrl) {
		f.reloadFn = func(path string) error {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			return x.load(data)
		}
		f.patchFn = func() error { // the last one
			f.mu.Lock()
			defer f.mu.Unlock()
			p := f.patches[len(f.patches)-1]
			if p.Mode != nil {
				f.configs.Mode = *p.Mode
			}
			if p.MixedPort != nil {
				f.configs.MixedPort = *p.MixedPort
			}
			return nil
		}
	})
	return x
}

// disconnect ends the connection of lastRun.
func (x *extension) disconnect(t *testing.T) {
	t.Helper()
	must(t, x.h.s.StopCore())
	x.turn("disconnected")
}

// fromSettings turns the VPN on in the system settings.
func (x *extension) fromSettings(t *testing.T) {
	t.Helper()
	must(t, x.load(x.kept))
	x.turn("connected")
}

// opened is what the app that opens did to the VPN.
type opened struct{ starts, reloads, patches, enabled, requests int }

// open ends the app, leaving the VPN as it is, and opens it: h.s is a new
// Service then, which knows nothing of the one before but what is on the disk.
func (x *extension) open(t *testing.T) (did func() opened) {
	t.Helper()
	return x.openWith(t, func() {})
}

// openWith is open with something done before the app looks at the VPN.
func (x *extension) openWith(t *testing.T, first func()) (did func() opened) {
	t.Helper()
	h := x.h
	old := h.s
	old.stopStreams()
	old.rootCancel()
	setMgrRunning(h, false)
	x.runs++
	d := nextDeps(old)
	d.freePort = func() (int, error) { return 41000 + x.runs, nil } // freeTCPPort finds another one
	d.permOps, d.permGiven = nil, nil                               // those of the old one
	d.perms = maps.Clone(d.perms)                                   // which may still look at its own
	// The clock of Windows may not have moved since the old one told something.
	for last := time.Now(); !time.Now().After(last); {
		time.Sleep(time.Millisecond)
	}
	s, err := newServiceWith(old.opt, d)
	must(t, err)
	t.Cleanup(s.Shutdown)
	s.vpnWaitEvery, s.vpnWaitFor = old.vpnWaitEvery, old.vpnWaitFor
	h.s = s
	h.s.TakeNotices()
	starts := mgrStarts(h)
	h.ctrl.hook(func(f *fakeCtrl) { f.reloads, f.patches = 0, nil })
	first()
	h.s.bootstrap()
	return func() opened {
		o := opened{starts: mgrStarts(h) - starts, enabled: x.p.enabled, requests: len(x.p.Requests())}
		h.ctrl.hook(func(f *fakeCtrl) { o.reloads, o.patches = f.reloads, len(f.patches) })
		return o
	}
}

// matches fails unless the core does what Status and the settings say, on the
// config that runtime.yaml holds.
func (x *extension) matches(t *testing.T) {
	t.Helper()
	st, set := x.h.s.Status(), x.h.s.Settings()
	var c controller.Configs
	x.h.ctrl.hook(func(f *fakeCtrl) { c = f.configs })
	if st.Core != model.CoreRunning || string(st.Mode) != c.Mode || st.MixedPort != c.MixedPort || st.AllowLAN != c.AllowLan {
		t.Errorf("Status has %v %s %d %v, the core %+v", st.Core, st.Mode, st.MixedPort, st.AllowLAN, c)
	}
	if st.Mode != set.Mode || st.MixedPort != set.MixedPort || st.AllowLAN != set.AllowLAN {
		t.Errorf("Status has %s %d %v, the settings %s %d %v", st.Mode, st.MixedPort, st.AllowLAN, set.Mode, set.MixedPort, set.AllowLAN)
	}
	if now, _ := os.ReadFile(x.h.s.runtime); string(now) != string(x.kept) {
		t.Error("runtime.yaml is not what the VPN has")
	}
	if x.h.s.state.groupIcons["G"] == "" && strings.Contains(string(x.kept), "i.png") {
		t.Error("the icons of the groups are not known")
	}
}

// The VPN that is up as the app opens runs what it was handed at the last
// start or reload. Where the settings of now make another config it loads
// that, on the connection it has.
func TestFoundVPNLoadsConfigOfNow(t *testing.T) {
	stopped := func(do func(t *testing.T, h *harness)) func(*testing.T, *harness, *extension) {
		return func(t *testing.T, h *harness, x *extension) {
			x.disconnect(t)
			do(t, h)
			x.fromSettings(t)
		}
	}
	set := func(fn func(*model.Settings)) func(*testing.T, *harness, *extension) {
		return stopped(func(t *testing.T, h *harness) { must(t, EditSettings(h.s, fn)) })
	}
	for name, since := range map[string]func(*testing.T, *harness, *extension){
		"mode":      stopped(func(t *testing.T, h *harness) { must(t, h.s.SetMode(model.ModeGlobal)) }),
		"port":      set(func(s *model.Settings) { s.MixedPort = 17999 }),
		"allow LAN": set(func(s *model.Settings) { s.AllowLAN = !s.AllowLAN }),
		"log level": set(func(s *model.Settings) { s.LogLevel = "error" }),
		"another subscription": stopped(func(t *testing.T, h *harness) {
			sub, err := h.store.Put(model.Subscription{Name: "b", Source: "file"})
			must(t, err)
			must(t, h.store.SetContent(sub.ID, []byte(strings.ReplaceAll(adoptSub, "192.0.2.1", "192.0.2.2"))))
			must(t, h.s.UseSubscription(sub.ID))
		}),
		// The core was told alone (PATCH), and what it was handed is older.
		"mode while connected, then off and on": func(t *testing.T, h *harness, x *extension) {
			must(t, h.s.SetMode(model.ModeGlobal))
			x.fromSettings(t)
		},
		// A start called off had handed its config over already.
		"handed a config that was taken back": func(t *testing.T, h *harness, x *extension) {
			x.disconnect(t)
			x.kept = []byte(strings.ReplaceAll(string(x.kept), "192.0.2.1", "192.0.2.3"))
			x.fromSettings(t)
		},
	} {
		t.Run(name, func(t *testing.T) {
			h, x := lastRun(t)
			since(t, h, x)
			did := x.open(t)
			if got := did(); got != (opened{reloads: 1}) {
				t.Errorf("%+v", got)
			}
			x.matches(t)
			if ns := h.s.TakeNotices(); len(ns) != 0 {
				t.Errorf("notices %+v", ns)
			}
		})
	}
}

// otherTUN are changes that the TUN of the VPN does not serve (core.TUNKeeper).
var otherTUN = map[string]func(t *testing.T, h *harness){
	"addresses": func(t *testing.T, h *harness) {
		must(t, EditSettings(h.s, func(s *model.Settings) { s.DNS.TakeOver = false }))
		useNew(t, h, "dns: {enable: true, enhanced-mode: fake-ip, fake-ip-range: 10.7.0.1/16, nameserver: [192.0.2.53]}\n")
	},
	"tun section": func(t *testing.T, h *harness) {
		useNew(t, h, "tun: {enable: true, endpoint-independent-nat: true, route-exclude-address: [192.0.2.0/24]}\n")
	},
	"override": func(t *testing.T, h *harness) { must(t, overrideTUN(h)) },
}

func overrideTUN(h *harness) error {
	_, err := h.s.SaveOverrideEntry(model.Override{Name: "o", Text: "tun: {udp-timeout: 60}\n", Enabled: true, Global: true})
	return err
}

// useNew chooses a new subscription: adoptSub and more.
func useNew(t *testing.T, h *harness, more string) {
	t.Helper()
	sub, err := h.store.Put(model.Subscription{Name: "b", Source: "file"})
	must(t, err)
	must(t, h.store.SetContent(sub.ID, []byte(adoptSub+more)))
	must(t, h.s.UseSubscription(sub.ID))
}

// Another TUN takes a start, which asks nobody.
func TestFoundVPNOtherTUN(t *testing.T) {
	try := func(t *testing.T, h *harness, x *extension) {
		t.Helper()
		if got := x.open(t)(); got != (opened{starts: 1}) {
			t.Errorf("%+v", got)
		}
		x.matches(t)
		if got := x.open(t)(); got != (opened{}) {
			t.Errorf("opened again: %+v", got)
		}
	}
	for name, change := range otherTUN {
		t.Run(name, func(t *testing.T) {
			h, x := lastRun(t)
			x.disconnect(t)
			change(t, h)
			x.fromSettings(t)
			try(t, h, x)
		})
	}
	// Which TUN it has is not known then either.
	t.Run("not known", func(t *testing.T) {
		h, x := lastRun(t)
		x.lost = errors.New("no file")
		try(t, h, x)
	})
}

// While connected as well: the config is not loaded, which would leave the VPN
// up and nothing going through, but the VPN starts on it.
func TestReloadForOtherTUN(t *testing.T) {
	// since counts what is done to the VPN from here on.
	since := func(h *harness, x *extension) func() opened {
		starts := mgrStarts(h)
		h.ctrl.hook(func(f *fakeCtrl) { f.reloads = 0 })
		return func() opened {
			o := opened{starts: mgrStarts(h) - starts, requests: len(x.p.Requests())}
			h.ctrl.hook(func(f *fakeCtrl) { o.reloads = f.reloads })
			return o
		}
	}
	for name, change := range otherTUN {
		t.Run(name, func(t *testing.T) {
			h, x := lastRun(t)
			if name == "addresses" {
				must(t, EditSettings(h.s, func(s *model.Settings) { s.DNS.TakeOver = false })) // a reload of its own
			}
			did := since(h, x)
			change(t, h)
			if got := did(); got != (opened{starts: 1}) {
				t.Errorf("%+v", got)
			}
			x.matches(t)
			if got := x.open(t)(); got != (opened{}) {
				t.Errorf("opened: %+v", got)
			}
		})
	}
	// What the VPN's own TUN is not made from is loaded as ever.
	for name, change := range map[string]func(t *testing.T, h *harness){
		"another subscription": func(t *testing.T, h *harness) { useNew(t, h, "") },
		"keys the VPN sets":    func(t *testing.T, h *harness) { useNew(t, h, "tun: {mtu: 1400, strict-route: true}\n") },
		"IPv6": func(t *testing.T, h *harness) {
			must(t, EditSettings(h.s, func(s *model.Settings) { s.Advanced.IPv6 = !s.Advanced.IPv6 }))
		},
	} {
		t.Run(name, func(t *testing.T) {
			h, x := lastRun(t)
			did := since(h, x)
			change(t, h)
			if got := did(); got != (opened{reloads: 1}) {
				t.Errorf("%+v", got)
			}
		})
	}
	t.Run("the user is disconnecting", func(t *testing.T) {
		h, x := lastRun(t)
		did := since(h, x)
		stopped := make(chan error, 1)
		h.core.mu.Lock()
		h.core.validateFn = func(context.Context) error {
			go func() { stopped <- h.s.StopCore() }()
			waitFor(func() bool { return h.s.stopping.Load() > 0 })
			return nil
		}
		h.core.mu.Unlock()
		must(t, overrideTUN(h))
		must(t, result(t, stopped))
		if got := did(); got != (opened{}) || h.s.running() {
			t.Errorf("%+v, running %v", got, h.s.running())
		}
	})
	t.Run("not allowed any more", func(t *testing.T) {
		h, x := lastRun(t)
		did := since(h, x)
		x.p.Set(perm.VPN, perm.NotAsked)
		stops := h.mgr.stops
		if err := overrideTUN(h); err == nil || !strings.Contains(err.Error(), "没有允许 VPN") {
			t.Errorf("err = %v", err)
		}
		if got := did(); got != (opened{}) || !h.s.running() || h.mgr.stops != stops {
			t.Errorf("%+v, running %v", got, h.s.running())
		}
	})
	t.Run("does not start", func(t *testing.T) {
		h, _ := lastRun(t)
		h.mgr.mu.Lock()
		h.mgr.startFn = func(core.Spec) error { return errors.New("no tunnel") }
		h.mgr.mu.Unlock()
		err := overrideTUN(h)
		if st := h.s.Status(); err == nil || st.Core != model.CoreError || !strings.Contains(st.CoreError, "no tunnel") {
			t.Errorf("err = %v, Status %v %q", err, st.Core, st.CoreError)
		}
	})
	t.Run("on a desktop", func(t *testing.T) {
		var phone atomic.Bool // what the start left in the background may still ask
		phone.Store(true)
		h, x := lastRun(t, func() { onPhone = phone.Load }) // put back by phoneHarness
		phone.Store(false)
		did := since(h, x)
		must(t, overrideTUN(h))
		if got := did(); got.starts != 0 || got.reloads != 1 {
			t.Errorf("%+v", got)
		}
	})
}

// Each run of Lanflow picks a port for its probes, but the core listens on
// that of the config it has: whatever becomes of the config of now.
func TestFoundVPNProbePort(t *testing.T) {
	for name, since := range map[string]func(h *harness){
		"as it was":        func(*harness) {},
		"does not compose": func(h *harness) { cur, _ := h.store.Current(); _ = h.store.SetContent(cur.ID, []byte("][")) },
		"refused": func(h *harness) {
			must(t, EditSettings(h.s, func(s *model.Settings) { s.LogLevel = "error"; s.Advanced.UnifiedDelay = !s.Advanced.UnifiedDelay }))
			h.ctrl.hook(func(f *fakeCtrl) {
				f.reloadFn = func(string) error { return &controller.Error{Status: 400, Message: "bad rule"} }
			})
		},
	} {
		t.Run(name, func(t *testing.T) {
			h, x := lastRun(t)
			was := h.s.state.probePort
			if name == "refused" {
				x.disconnect(t)
			}
			since(h)
			if name == "refused" {
				x.fromSettings(t)
			}
			for range 2 {
				x.open(t)
				if got := h.s.state.probePort; got != was || !h.s.running() {
					t.Errorf("probes go to %d, want %d; running %v", got, was, h.s.running())
				}
			}
		})
	}
	for config, want := range map[string]int{
		"": 0, "][": 0, "listeners: 1": 0,
		"listeners: [{name: x, port: 1}]":                                   0,
		"listeners: [{name: lanflow-probe, port: 70000}]":                   0,
		"listeners: [{name: x, port: 1-9}, {name: lanflow-probe, port: 9}]": 9,
	} {
		if got := probePortOf([]byte(config)); got != want {
			t.Errorf("%q: %d, want %d", config, got, want)
		}
	}
}

// Whatever held opMu does not count as time the VPN took to answer.
func TestFoundVPNAfterLongWait(t *testing.T) {
	h, x := lastRun(t)
	h.mgr.mu.Lock()
	h.mgr.adoptCtx = func(ctx context.Context) {
		if at, ok := ctx.Deadline(); !ok || time.Until(at) < vpnUpTimeout-time.Second/2 {
			t.Errorf("%v left for the VPN to answer", time.Until(at))
		}
	}
	h.mgr.mu.Unlock()
	did := x.openWith(t, func() {
		h.s.opMu.Lock()
		time.AfterFunc(time.Second, h.s.opMu.Unlock)
	})
	if got := did(); got != (opened{}) || !h.s.running() {
		t.Errorf("%+v, running %v", got, h.s.running())
	}
}

// With nothing changed the VPN is left alone.
func TestFoundVPNLeftAlone(t *testing.T) {
	for name, since := range map[string]func(*testing.T, *harness, *extension){
		"as it was": func(*testing.T, *harness, *extension) {},
		"off and on": func(t *testing.T, _ *harness, x *extension) {
			x.disconnect(t)
			x.fromSettings(t)
		},
		"runtime.yaml is another": func(t *testing.T, h *harness, _ *extension) {
			must(t, os.WriteFile(h.s.runtime, []byte("mode: direct\n"), 0o600))
		},
		"the core cannot be asked": func(_ *testing.T, h *harness, _ *extension) {
			h.ctrl.hook(func(f *fakeCtrl) { f.configsErr = errors.New("no answer") })
		},
		"the port was not free": func(_ *testing.T, h *harness, _ *extension) {
			h.ctrl.hook(func(f *fakeCtrl) { f.configs.MixedPort = 0 })
		},
	} {
		t.Run(name, func(t *testing.T) {
			h, x := lastRun(t)
			since(t, h, x)
			if got := x.open(t)(); got != (opened{}) || !h.s.running() {
				t.Errorf("%+v, running %v", got, h.s.running())
			}
			if now, _ := os.ReadFile(h.s.runtime); string(now) != string(x.kept) {
				t.Error("runtime.yaml is not what the VPN has")
			}
			if h.s.state.groupIcons["G"] == "" {
				t.Error("the icons of the groups are not known")
			}
		})
	}
	// What it was told since it was handed its config is no difference.
	t.Run("mode while connected", func(t *testing.T) {
		h, x := lastRun(t)
		must(t, h.s.SetMode(model.ModeGlobal))
		if got := x.open(t)(); got != (opened{}) || h.s.Status().Mode != model.ModeGlobal {
			t.Errorf("%+v, mode %s", got, h.s.Status().Mode)
		}
	})
}

// Without a config of now that works the VPN goes on with the one it has, and
// Status tells of that one; when the core does not take it for another reason
// the VPN starts again, unless that needs the user.
func TestFoundVPNConfigDoesNotLoad(t *testing.T) {
	for name, c := range map[string]struct {
		since   func(h *harness, x *extension)
		want    opened
		running bool
		notice  bool
	}{
		"does not compose": {func(h *harness, _ *extension) {
			cur, _ := h.store.Current()
			_ = h.store.SetContent(cur.ID, []byte("]["))
		}, opened{}, true, true},
		"nothing to run": {func(h *harness, _ *extension) { _ = h.store.SetCurrent("") }, opened{}, true, true},
		"refused": {func(h *harness, _ *extension) {
			h.ctrl.hook(func(f *fakeCtrl) {
				f.reloadFn = func(string) error { return &controller.Error{Status: 400, Message: "bad rule"} }
			})
		}, opened{reloads: 1}, true, true},
		"no answer": {func(h *harness, _ *extension) {
			h.ctrl.hook(func(f *fakeCtrl) { f.reloadFn = func(string) error { return errors.New("no answer") } })
		}, opened{reloads: 1, starts: 1}, true, false},
		"no answer, and not allowed any more": {func(h *harness, x *extension) {
			h.ctrl.hook(func(f *fakeCtrl) {
				f.reloadFn = func(string) error { x.p.Set(perm.VPN, perm.NotAsked); return errors.New("no answer") }
			})
		}, opened{reloads: 1}, true, true},
	} {
		t.Run(name, func(t *testing.T) {
			h, x := lastRun(t)
			x.disconnect(t)
			must(t, h.s.SetMode(model.ModeGlobal))
			x.fromSettings(t)
			c.since(h, x)
			stops := h.mgr.stops
			got := x.open(t)()
			if got != c.want || h.s.running() != c.running || h.mgr.stops-stops != c.want.starts {
				t.Errorf("%+v, running %v, %d stops", got, h.s.running(), h.mgr.stops-stops)
			}
			mode := model.ModeRule
			if c.want.starts > 0 {
				mode = model.ModeGlobal
			}
			if st := h.s.Status(); st.Mode != mode || st.CoreError != "" {
				t.Errorf("Status %+v", st)
			}
			if ns := h.s.TakeNotices(); (len(ns) == 1 && ns[0].Event == EvRollback) != c.notice || len(ns) > 1 {
				t.Errorf("notices %+v", ns)
			}
		})
	}
}

// A VPN on its way as the app opens is waited for, with nothing held up; what
// the user does meanwhile goes.
func TestFoundVPNOnItsWay(t *testing.T) {
	begin := func(t *testing.T, status string) (*harness, *extension, func() opened) {
		h, x := lastRun(t)
		x.disconnect(t)
		must(t, h.s.SetMode(model.ModeGlobal))
		must(t, x.load(x.kept))
		x.turn(status)
		did := x.open(t)
		time.Sleep(20 * time.Millisecond)
		if h.s.running() || did() != (opened{}) {
			t.Fatalf("running %v, %+v", h.s.running(), did())
		}
		return h, x, did
	}
	// over waits for the last look: none comes after it.
	over := func(t *testing.T, h *harness) {
		t.Helper()
		looks := func() int { h.mgr.mu.Lock(); defer h.mgr.mu.Unlock(); return h.mgr.adopts }
		n := looks()
		time.Sleep(50 * time.Millisecond)
		if m := looks(); m > n+1 {
			t.Errorf("still looking: %d times", m-n)
		}
	}
	t.Run("up", func(t *testing.T) {
		h, x, did := begin(t, "connecting")
		x.turn("connected")
		if !waitFor(func() bool { return h.s.running() && did().reloads == 1 }) {
			t.Fatalf("running %v, %+v", h.s.running(), did())
		}
		operationDone(h) // it has ended
		x.matches(t)
		over(t, h)
	})
	for _, from := range []string{"connecting", "disconnecting"} {
		t.Run(from+", then down", func(t *testing.T) {
			h, x, did := begin(t, from)
			x.turn("disconnected")
			over(t, h)
			if h.s.running() || did() != (opened{}) || x.stops != 0 {
				t.Errorf("running %v, %+v", h.s.running(), did())
			}
		})
	}
	t.Run("neither for too long", func(t *testing.T) {
		h, x := lastRun(t)
		x.disconnect(t)
		h.s.vpnWaitFor = 30 * time.Millisecond
		x.turn("connecting")
		did := x.open(t)
		time.Sleep(60 * time.Millisecond)
		over(t, h)
		if h.s.running() || did() != (opened{}) {
			t.Errorf("running %v, %+v", h.s.running(), did())
		}
	})
	t.Run("nothing is held up", func(t *testing.T) {
		h, x, _ := begin(t, "connecting")
		for range 20 {
			begun := time.Now()
			operationDone(h) // how long it takes
			if d := time.Since(begun); d > time.Second {
				t.Fatalf("waited for %v", d)
			}
			time.Sleep(time.Millisecond)
		}
		x.turn("disconnected")
	})
	t.Run("the user connects", func(t *testing.T) {
		h, x, did := begin(t, "connecting")
		must(t, h.s.StartCore())
		over(t, h)
		if got := did(); got != (opened{starts: 1}) {
			t.Errorf("%+v", got)
		}
		x.matches(t)
	})
	// A click that waits while it comes up is a start, not a second one.
	t.Run("the user connects as it comes up", func(t *testing.T) {
		h, x, did := begin(t, "connecting")
		h.s.opMu.Lock()
		x.turn("connected")
		time.Sleep(20 * time.Millisecond) // the next look waits for opMu
		done := make(chan error, 1)
		go func() { done <- h.s.StartCore() }()
		seen := waitFor(func() bool { return h.s.wish.Load() == wishOn })
		h.s.opMu.Unlock()
		must(t, result(t, done))
		over(t, h)
		if got := did(); !seen || got != (opened{starts: 1}) {
			t.Errorf("%+v", got)
		}
		x.matches(t)
	})
	t.Run("the user connects and calls it off", func(t *testing.T) {
		h, x, did := begin(t, "connecting")
		h.core.mu.Lock()
		h.core.validateFn = func(context.Context) error { return h.s.CancelStart() }
		h.core.mu.Unlock()
		must(t, h.s.StartCore())
		x.turn("connected") // it comes up all the same
		if !waitFor(func() bool { x.mu.Lock(); defer x.mu.Unlock(); return x.stops == 1 }) {
			t.Fatal("the VPN stays up")
		}
		over(t, h)
		if h.s.running() || did() != (opened{}) || h.s.Status().Core != model.CoreStopped {
			t.Errorf("%v, %+v", h.s.Status().Core, did())
		}
	})
	t.Run("the user disconnects", func(t *testing.T) {
		h, x, did := begin(t, "connecting")
		must(t, h.s.StopCore())
		// Twice where a look that had found it up waited for the click's stop.
		if !waitFor(func() bool { x.mu.Lock(); defer x.mu.Unlock(); return x.stops > 0 && x.status == "disconnected" }) {
			t.Fatal("the VPN stays up")
		}
		over(t, h)
		if h.s.running() || did() != (opened{}) {
			t.Errorf("running %v, %+v", h.s.running(), did())
		}
	})
	// A click that comes as it is taken over is not kept waiting by a reload
	// that it makes pointless.
	t.Run("the user disconnects as it is taken over", func(t *testing.T) {
		h, x, did := begin(t, "connecting")
		h.core.mu.Lock()
		h.core.validateFn = func(context.Context) error { h.s.wish.Store(wishOff); return nil } // StopCore, waiting for opMu
		h.core.mu.Unlock()
		x.turn("connected")
		if !waitFor(h.s.running) {
			t.Fatal("not taken over")
		}
		must(t, h.s.StopCore())
		if got := did(); got != (opened{}) || h.s.running() {
			t.Errorf("%+v, running %v", got, h.s.running())
		}
	})
}
