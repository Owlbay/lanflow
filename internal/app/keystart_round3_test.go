package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"lanflow/internal/core"
	"lanflow/internal/model"
	"lanflow/internal/platform/atrust"
	"lanflow/internal/platform/helper"
	"lanflow/internal/platform/tailscale"
	"lanflow/internal/profile"
)

// content has l's subscription say text.
func (l *heldData) content(t *testing.T, text string) {
	t.Helper()
	s, store := l.open(l.ks)
	must(t, store.SetContent(l.subID, []byte(text)))
	s.Shutdown()
}

// hotOf is what config, read as the core does, says of hotInputs.
func hotOf(t *testing.T, config string) map[string]any {
	t.Helper()
	var doc, out = map[string]any{}, map[string]any{}
	must(t, yaml.Unmarshal([]byte(config), &doc))
	for key, h := range hotInputs {
		v := doc[key]
		if in, ok := v.(map[string]any); ok && h.field != "" {
			v = in[h.field]
		}
		out[key] = v
	}
	return out
}

// styles are ways to write a subscription; Compose keeps what it can of each.
var styles = map[string]string{
	"JSON":         `{"allow-lan": true, "mode": "rule", "mixed-port": 1, "log-level": "debug", "sniffer": {"enable": true}, "tcp-concurrent": false, "proxies": [], "rules": []}`,
	"quoted keys":  "\"allow-lan\": true\n'mode': rule\n\"mixed-port\": 1\n\"proxies\": []\n\"sniffer\":\n  \"enable\": true\n",
	"flow sniffer": "proxies: []\nsniffer: {enable: true, sniff: {TLS: {ports: [443]}}}\n",
	"comments":     "# a\nallow-lan: true # b\nmode: rule\nproxies: []\nsniffer: # c\n    enable: true # d\n",
	"plain":        "allow-lan: true\nmode: rule\nproxies: []\n",
}

// What the user changed without a config is what the last one says when it runs
// again, however the subscription writes it: a LAN that was shut stays shut.
func TestKeychainDeniedStyles(t *testing.T) {
	for name, text := range styles {
		change := func(t *testing.T, s *Service) map[string]any {
			t.Helper()
			set := s.Settings()
			set.AllowLAN = false
			set.Mode, set.LogLevel, set.MixedPort = model.ModeGlobal, "error", 7999
			set.Sniffer.Enable = !set.Sniffer.Enable
			set.Advanced.HTTPPort, set.Advanced.SocksPort = 7801, 7802
			set.Advanced.TCPConcurrent, set.Advanced.InterfaceName = true, "en7"
			must(t, s.applySettingsHotForTest(set))
			return map[string]any{"allow-lan": false, "mode": "global", "log-level": "error", "mixed-port": 7999,
				"sniffer": set.Sniffer.Enable, "port": 7801, "socks-port": 7802, "tcp-concurrent": true, "interface-name": "en7"}
		}
		t.Run(name+", with the key", func(t *testing.T) {
			l := newHeldData(t, nil)
			l.content(t, text)
			var want map[string]any
			l.runs(t, func(s *Service, _ *profile.Store) { want = change(t, s) })
			s, _ := l.pending(t)
			if got := hotOf(t, l.config(t, s)); !reflect.DeepEqual(got, want) {
				t.Errorf("runs with %v\nwant %v", got, want)
			}
		})
		t.Run(name+", without", func(t *testing.T) {
			l := newHeldData(t, nil)
			l.content(t, text)
			l.runs(t, nil)
			s, _ := l.pending(t)
			want := change(t, s)
			must(t, s.RestartCore())
			if got := hotOf(t, l.config(t, s)); !reflect.DeepEqual(got, want) {
				t.Errorf("runs with %v\nwant %v", got, want)
			}
			if !strings.Contains(l.config(t, s), lockedPass) {
				t.Error("without the password")
			}
		})
	}
}

// applySettingsHotForTest stores in and tells the running core of it, whatever
// else would have it reload (subscriptionListens).
func (s *Service) applySettingsHotForTest(in model.Settings) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	old := s.Settings()
	if err := s.storeSettings(old, in, true); err != nil {
		return err
	}
	return s.applySettingsHot(old, in)
}

// A last config that cannot say what is set now does not run, and is no reason
// to stop the core that does.
func TestKeychainDeniedCannotSay(t *testing.T) {
	broken := func(t *testing.T, s *Service) { // two of a key: which one counts is anybody's guess
		t.Helper()
		kept, config, ok := s.readRuntimeInputs()
		if !ok {
			t.Fatal("nothing kept")
		}
		config = append(config, "allow-lan: true\n"...)
		must(t, os.WriteFile(s.runtime, config, 0o600))
		kept.Config = configKey(config)
		s.writeRuntimeInputs(kept)
	}
	t.Run("start", func(t *testing.T) {
		l := newHeldData(t, nil)
		l.runs(t, func(s *Service, _ *profile.Store) {
			set := s.Settings()
			set.AllowLAN = false
			must(t, s.SaveSettings(set))
			broken(t, s)
		})
		s, _ := l.open(newLockedKeychain(l.ks.m))
		s.bootstrap()
		l.held(t, s)
	})
	t.Run("restart", func(t *testing.T) {
		l := newHeldData(t, nil)
		l.runs(t, nil)
		s, _ := l.pending(t)
		broken(t, s)
		stops := l.h.mgr.stops
		wantsKeychain(t, "RestartCore", s.RestartCore())
		if l.h.mgr.stops != stops || !s.running() {
			t.Errorf("stops %d, %+v", l.h.mgr.stops-stops, s.Status())
		}
	})
}

// What is taken with no other config is what the core is taken to run.
func TestKeychainDeniedNewIDs(t *testing.T) {
	node := func(name string) model.ManualNode {
		return model.ManualNode{Name: name, Type: model.ProxyTypeTrojan, Server: "m.example.com", Port: 443, Password: "pw2"}
	}
	for name, do := range map[string]func(t *testing.T, s *Service){
		"new node":     func(t *testing.T, s *Service) { must(t, second(s.SaveManualNode(node("N2")))) },
		"import nodes": func(t *testing.T, s *Service) { must(t, second(s.mergeManualNodes([]model.ManualNode{node("N3")}))) },
		"new chain": func(t *testing.T, s *Service) {
			must(t, second(s.SaveManualNode(node("N2"))))
			must(t, s.RestartCore())
			must(t, second(s.SetProxyChains([]model.ProxyChain{{Name: "C", Hops: []string{"N1", "N2"}, Enabled: true}})))
		},
		"new rule": func(t *testing.T, s *Service) {
			must(t, second(s.SaveCustomRule(model.CustomRule{Type: "DOMAIN", Payload: "a.com", Target: "N1"})))
		},
		"new override": func(t *testing.T, s *Service) {
			must(t, second(s.SaveOverrideEntry(model.Override{Name: "o", Enabled: true, Global: true, Text: "tcp-concurrent: true\n"})))
		},
	} {
		t.Run(name, func(t *testing.T) {
			l := newHeldData(t, nil)
			l.runs(t, func(s *Service, _ *profile.Store) { do(t, s) })
			l.pending(t)
		})
	}
}

// A setting that the core is told nothing of, neither with a config nor
// without, is no change to what it runs. That goes for every one.
func TestSilentSettingsAreNoInput(t *testing.T) {
	base := normalizeSettings(defaultSettings())
	hot := map[string]bool{}
	for _, h := range hotInputs {
		hot[h.path] = true
	}
	root := copySettings(base)
	seen := 0
	try := func(path string) {
		t.Helper()
		in := normalizeSettings(copySettings(root))
		if reflect.DeepEqual(in, base) {
			return
		}
		seen++
		if needsReload(base, in) || advancedNeedsReload(base.Advanced, in.Advanced) || in.TUN != base.TUN {
			return
		}
		made := func(set model.Settings) map[string]string {
			part := settingsInput(set)
			part.Geo = mirroredGeo(set) // as buildInput
			return inputsOf(part, set)
		}
		was, is := made(base), made(in)
		for key := range is {
			// A layer is one when it differs (runtimeFits).
			if was[key] != is[key] && !hot[key] && layerOfInput(key) == "" {
				t.Errorf("%s changes %s", path, key)
			}
		}
	}
	var visit func(path string, v reflect.Value)
	visit = func(path string, v reflect.Value) {
		was := reflect.New(v.Type()).Elem()
		was.Set(v)
		defer func() { v.Set(was) }()
		switch v.Kind() {
		case reflect.Struct:
			for i := range v.NumField() {
				if f := v.Type().Field(i); f.IsExported() {
					visit(path+"."+f.Name, v.Field(i))
				}
			}
		case reflect.String:
			for _, x := range []string{"https://x.example/", "dat", "mips", "gvisor", "dark", "en", ""} {
				v.SetString(x)
				try(path + "=" + x)
			}
		case reflect.Bool:
			v.SetBool(!v.Bool())
			try(path)
		case reflect.Int, reflect.Int64:
			v.SetInt(v.Int() + 12)
			try(path)
		case reflect.Slice:
			if v.Type().Elem().Kind() == reflect.String {
				v.Set(reflect.ValueOf([]string{"10.1.2.0/24"}).Convert(v.Type()))
				try(path)
			}
		}
	}
	visit("", reflect.ValueOf(&root).Elem())
	if seen < 50 {
		t.Errorf("only %d settings were changed", seen)
	}
}

// Nor is the name of the subscription, unless a script is told it.
func TestKeychainDeniedRename(t *testing.T) {
	rename := func(t *testing.T, l *heldData, s *Service) {
		t.Helper()
		sub, _ := s.d.store.Get(l.subID)
		sub.Name, sub.URL = "Renamed", lockedURL
		must(t, s.EditSubscription(sub))
	}
	mirror := func(t *testing.T, _ *heldData, s *Service) {
		t.Helper()
		set := s.Settings()
		set.DownloadMirror = "https://mirror.example.com/"
		must(t, s.SaveSettings(set))
	}
	for name, change := range map[string]func(*testing.T, *heldData, *Service){"rename": rename, "mirror": mirror} {
		t.Run(name, func(t *testing.T) {
			l := newHeldData(t, nil)
			l.runs(t, func(s *Service, _ *profile.Store) { change(t, l, s) })
			l.pending(t)
		})
		t.Run(name+", then a crash", func(t *testing.T) {
			l := newHeldData(t, nil)
			l.runs(t, nil)
			s, _ := l.pending(t)
			change(t, l, s)
			l.crash(s, errors.New("exit status 2"))
			if !s.running() {
				t.Errorf("does not come back: %+v", s.Status())
			}
		})
	}
	in := profile.Input{SubName: "a", Overrides: []profile.Layer{{Name: "o", Type: model.OverrideJS, Text: "function main(c, name) { return c }"}}}
	was := inputsOf(in, defaultSettings())
	if in.SubName = "b"; sameInputs(was, inputsOf(in, defaultSettings())) {
		t.Error("a script is told the name")
	}
}

// diffProf tells the lines that differ, too, as the app does.
type diffProf struct{ composeProf }

func (diffProf) Diff(a, b []byte) []model.DiffLine { return profile.Diff(a, b) }

// 设置 › 运行时配置 shows what runs, and a preview nothing but the override.
func TestKeychainDeniedRuntimeView(t *testing.T) {
	l := newHeldData(t, nil)
	l.runs(t, nil)
	s, _ := l.pending(t)
	shown := func() string {
		t.Helper()
		lines, err := s.RuntimeConfig()
		must(t, err)
		var b strings.Builder
		for _, x := range lines {
			b.WriteString(x.Text + "\n")
		}
		return b.String()
	}
	if got, ran := shown(), l.config(t, s); got != ran || !strings.Contains(ran, lockedPass) {
		t.Errorf("shown:\n%s\nruns:\n%s", got, ran)
	}
	s.d.prof = diffProf{composeProf{l.h.prof}}
	changed := func(text string) (out []string) {
		t.Helper()
		d, err := s.PreviewOverride("global", model.OverrideYAML, text)
		must(t, err)
		for _, x := range d {
			if x.Op != 0 && x.Op != ' ' {
				out = append(out, x.Text)
			}
		}
		return out
	}
	if d := changed(""); len(d) != 0 {
		t.Errorf("no override changes %q", d)
	}
	if d := changed("x-own: 1\n"); !slices.Equal(d, []string{"x-own: 1"}) {
		t.Errorf("the override changes %q", d)
	}
}

// The core runs with the layer of a VPN that has gone since: a change of what
// is set for it is one the core would have to take.
func TestKeychainDeniedLayerGone(t *testing.T) {
	for name, c := range map[string]struct {
		edit   func(*model.Settings)
		come   func(l *heldData)
		leave  func(l *heldData)
		change func(*model.Settings)
	}{
		"aTrust off": {
			func(set *model.Settings) { set.ATrustCompat = true },
			func(l *heldData) { l.h.vpn.set(testATrust) }, func(l *heldData) { l.h.vpn.set(atrust.Info{}) },
			func(set *model.Settings) { set.ATrustCompat = false },
		},
		"aTrust's list": {
			func(set *model.Settings) {
				set.ATrustCompat = true
				set.ATrust.CorpDomains = []string{"old.example"}
			},
			func(l *heldData) { l.h.vpn.set(testATrust) }, func(l *heldData) { l.h.vpn.set(atrust.Info{}) },
			func(set *model.Settings) { set.ATrust.CorpDomains = []string{"new.example"} },
		},
		"Tailscale off": {
			func(set *model.Settings) { set.TailscaleCompat = true },
			func(l *heldData) { l.h.ts.set(sampleTS) }, func(l *heldData) { l.h.ts.set(tailscale.Info{}) },
			func(set *model.Settings) { set.TailscaleCompat = false },
		},
		"Tailscale's list": {
			func(set *model.Settings) { set.TailscaleCompat = true },
			func(l *heldData) { l.h.ts.set(sampleTS) }, func(l *heldData) { l.h.ts.set(tailscale.Info{}) },
			func(set *model.Settings) { set.Tailscale.Routes = []string{"10.77.0.0/16"} },
		},
	} {
		t.Run(name, func(t *testing.T) {
			l := newHeldData(t, c.edit)
			c.come(l)
			l.runs(t, nil)
			c.leave(l)
			s, _ := l.pending(t)
			before, config := s.Settings(), l.config(t, s)
			set := s.Settings()
			c.change(&set)
			wantsKeychain(t, "SaveSettings", s.SaveSettings(set))
			if !reflect.DeepEqual(s.Settings(), before) {
				t.Error("kept, and the core does not do it")
			}
			must(t, s.RestartCore())
			if got := l.config(t, s); got != config {
				t.Errorf("runs with:\n%s\nwant:\n%s", got, config)
			}
			c.come(l) // which it has the layer for
			l.crash(s, errors.New("exit status 2"))
			if !s.running() {
				t.Errorf("does not come back: %+v", s.Status())
			}
		})
	}
	// Told without a reload, by something else that is changed: nothing of the
	// layer is taken to be in.
	t.Run("told of something else", func(t *testing.T) {
		l := newHeldData(t, func(set *model.Settings) { set.ATrustCompat = true })
		l.h.vpn.set(testATrust)
		l.runs(t, nil)
		l.h.vpn.set(atrust.Info{})
		s, _ := l.pending(t)
		must(t, s.updateSettings(func(set *model.Settings) { set.ATrust.CorpDomains = []string{"new.example"} }))
		must(t, s.SetMode(model.ModeGlobal))
		wantsKeychain(t, "RestartCore", s.RestartCore())
	})
}

// Settings that are taken back leave alone what the node's log told meanwhile.
func TestSettingsUndoKeepsTailscaleState(t *testing.T) {
	const url = "https://login.tailscale.com/a/abc"
	for name, c := range map[string]struct {
		change func(*model.Settings)
		log    []string
		check  func(was, is model.TailscaleBuiltinState) bool
	}{
		"connected": {
			func(set *model.Settings) { set.Advanced.DisableKeepAlive = true },
			[]string{"Switching ipn state Starting -> Running (WantRunning=true, nm=true)", "peerapi: serving on http://100.64.0.7:1234"},
			func(_, is model.TailscaleBuiltinState) bool {
				return is.State == model.TSStateRunning && slices.Equal(is.Addresses, []string{"100.64.0.7"})
			},
		},
		"a login": {
			func(set *model.Settings) { set.Advanced.DisableKeepAlive = true },
			[]string{"To start this tsnet server, restart with TS_AUTHKEY set, or go to: " + url},
			func(_, is model.TailscaleBuiltinState) bool { return is.LoginURL == url },
		},
		"the node turned off": {
			func(set *model.Settings) { set.TailscaleBuiltin.Enabled = false }, nil,
			func(was, is model.TailscaleBuiltinState) bool { return builtinStateEqual(was, is) },
		},
		"the node renamed": {
			func(set *model.Settings) { set.TailscaleBuiltin.Hostname = "other" }, nil,
			func(was, is model.TailscaleBuiltinState) bool { return builtinStateEqual(was, is) },
		},
	} {
		t.Run(name, func(t *testing.T) {
			l := newHeldData(t, func(set *model.Settings) { set.TailscaleBuiltin.Enabled = true })
			s, _ := l.open(l.ks)
			s.bootstrap()
			was := s.Status().Tailscale.Builtin
			if was.State == "" || was.Hostname == "" {
				t.Fatalf("no node: %+v", was)
			}
			l.h.ctrl.hook(func(f *fakeCtrl) {
				f.reloadFn = func(string) error {
					for _, line := range c.log {
						s.onTailscaleLog("info", tsLinePrefix+line)
					}
					return errors.New("refused")
				}
			})
			set := s.Settings()
			c.change(&set)
			if s.SaveSettings(set) == nil {
				t.Fatal("taken")
			}
			if is := s.Status().Tailscale.Builtin; !c.check(was, is) {
				t.Errorf("was %+v\nis %+v", was, is)
			}
		})
	}
}

// anotherCore installs a core of version for s, which runs the bundled one.
func (l *heldData) anotherCore(t *testing.T, s *Service, version string) (bin string) {
	t.Helper()
	bin = s.coreVersionPath(version)
	must(t, os.MkdirAll(filepath.Dir(bin), 0o700))
	must(t, os.WriteFile(bin, []byte("core "+version), 0o700))
	must(t, writeCoreMeta(filepath.Dir(bin), coreMeta{Version: version, Channel: model.CoreChannelStable, Source: "test"}))
	s.refreshCores()
	l.h.core.mu.Lock()
	l.h.core.findFn = func(custom string) (string, error) {
		if custom != "" {
			return realFind(custom)
		}
		return "/fake/mihomo", nil
	}
	l.h.core.mu.Unlock()
	return bin
}

// A core that is changed for one that does not start, and does not come back
// either, leaves nothing pointing at it: whatever keeps it down.
func TestCoreSwitchLeavesNothing(t *testing.T) {
	for name, pending := range map[string]bool{"waits for the keychain": true, "broken": false} {
		for _, how := range []string{"rolled back", "swap failed"} {
			t.Run(name+", "+how, func(t *testing.T) {
				l, s := pendingTUN(t)
				must(t, s.SetSystemProxy(true))
				bin := l.anotherCore(t, s, "v1.19.9")
				l.h.helper.set(func(h *fakeHelper) { h.core = "/fake/mihomo" })
				ah := &anewHelper{fakeHelper: l.h.helper}
				ah.ended = func() { l.h.mgr.mu.Lock(); l.h.mgr.running = false; l.h.mgr.mu.Unlock() }
				s.d.helper = ah
				read := l.h.mgr.startFn
				l.h.mgr.startFn = func(spec core.Spec) error {
					if spec.Bin == bin || !pending {
						return errors.New("does not start")
					}
					return read(spec)
				}
				must(t, ah.Install(context.Background(), helper.InstallOptions{CoreBin: bin})) // which ends the core
				if !pending {                                                                  // the old one is one the helper has
					ah.fakeHelper.set(func(h *fakeHelper) { h.also = "/fake/mihomo" })
				}
				s.opMu.Lock()
				var err error
				if how == "rolled back" {
					err = s.switchCoreLocked(coreTarget{bin: bin, path: bin, version: "v1.19.9"}, true)
				} else {
					s.helperWent()
					s.refreshHelper()
					err = s.afterSwapFailure(true, s.relaunchLocked, errors.New("swap"))
				}
				s.opMu.Unlock()
				if err == nil || s.running() {
					t.Fatalf("%v, %+v", err, s.Status())
				}
				st := s.Status()
				if cur, _ := l.h.sys.Get(); cur.Enabled || st.SystemProxy || st.TUN {
					t.Errorf("system proxy %+v, %+v", cur, st)
				}
				if want := map[bool]model.CoreState{true: model.CoreStopped, false: model.CoreError}[pending]; st.Core != want || st.NeedsKeychain != pending {
					t.Errorf("core %v, NeedsKeychain %v", st.Core, st.NeedsKeychain)
				}
			})
		}
	}
}

// A helper that ends along with its core is waited for, for the TUN that is
// set: what the core ran last has it.
func TestKeychainDeniedHelperBack(t *testing.T) {
	for name, cause := range lostCauses {
		t.Run(name, func(t *testing.T) {
			helperTimes(t, time.Hour)
			l, s := pendingTUN(t)
			must(t, s.SetSystemProxy(true))
			l.h.helper.set(func(h *fakeHelper) { h.installed = false })
			l.crash(s, cause)
			time.Sleep(100 * time.Millisecond)
			if st := s.Status(); st.Core != model.CoreError || st.SystemProxy || st.TUN || len(l.ran) != 1 {
				t.Fatalf("while it is away: %d starts, %+v", len(l.ran), st)
			}
			l.h.helper.set(func(h *fakeHelper) { h.installed = true })
			if !waitFor(func() bool { st := s.Status(); return st.Core == model.CoreRunning && st.TUN && st.SystemProxy }) {
				t.Fatalf("once it is back: %+v", s.Status())
			}
		})
	}
}

// Whether the core that is switched to could start is known before the one that
// runs is stopped.
func TestKeychainDeniedSwitchToHelpersCore(t *testing.T) {
	setup := func(t *testing.T, pending bool) (*heldData, *Service) {
		l := newHeldData(t, nil)
		l.h.helper.installed = true
		s, _ := l.open(l.ks)
		bin := l.anotherCore(t, s, "v1.19.9")
		l.h.helper.set(func(h *fakeHelper) { h.core = bin })
		must(t, s.updateSettings(func(set *model.Settings) { set.TUN = true }))
		s.Shutdown()
		l.runs(t, nil) // without TUN: the helper does not know the core
		if pending {
			s, _ = l.pending(t)
		} else {
			s, _ = l.open(l.ks)
			s.bootstrap()
		}
		l.anotherCore(t, s, "v1.19.9")
		must(t, s.SetSystemProxy(true))
		return l, s
	}
	t.Run("without the key", func(t *testing.T) {
		l, s := setup(t, true)
		stops, set, before := l.h.mgr.stops, s.Settings(), s.Status()
		wantsKeychain(t, "UseCore", s.UseCore("v1.19.9"))
		if st := s.Status(); l.h.mgr.stops != stops || !s.running() || !st.SystemProxy || st.TUNAvailable != before.TUNAvailable || !reflect.DeepEqual(s.Settings(), set) {
			t.Errorf("stops %d, %+v", l.h.mgr.stops-stops, st)
		}
		if n := s.TakeNotices(); len(n) != 0 {
			t.Errorf("told %+v", n)
		}
	})
	t.Run("with the key", func(t *testing.T) {
		_, s := setup(t, false)
		must(t, s.UseCore("v1.19.9"))
		if st := s.Status(); !s.running() || !st.TUN || !st.SystemProxy {
			t.Errorf("%+v", st)
		}
	})
	t.Run("another that can", func(t *testing.T) { // what it ran last does without TUN
		l := newHeldData(t, nil)
		l.runs(t, nil)
		s, _ := l.pending(t)
		l.anotherCore(t, s, "v1.19.9")
		must(t, s.UseCore("v1.19.9"))
		if !s.running() {
			t.Errorf("%+v", s.Status())
		}
	})
}
