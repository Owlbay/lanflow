package app

import (
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"lanflow/internal/core"
	"lanflow/internal/model"
)

// The new core does what the old one was told without a config: it listens
// where the system proxy points, and not to the LAN that was shut.
func TestCoreSwitchKeepsToldSettings(t *testing.T) {
	for name, text := range styles {
		for _, pending := range []bool{false, true} {
			t.Run(name+map[bool]string{false: ", with the key", true: ", without"}[pending], func(t *testing.T) {
				l := newHeldData(t, nil)
				l.content(t, text)
				var s *Service
				if pending {
					l.runs(t, nil)
					s, _ = l.pending(t)
				} else {
					s, _ = l.open(l.ks)
					s.bootstrap()
				}
				must(t, s.SetSystemProxy(true))
				set := s.Settings()
				set.AllowLAN = false
				set.Mode, set.LogLevel, set.MixedPort = model.ModeGlobal, "error", 7999
				set.Sniffer.Enable = !set.Sniffer.Enable
				set.Advanced.TCPConcurrent = true
				if set.Sniffer.TakeOver {
					t.Fatal("the sniffer is not the subscription's")
				}
				must(t, s.applySettingsHotForTest(set))
				must(t, s.applySystemProxy())
				l.anotherCore(t, s, "v1.19.9")
				must(t, s.UseCore("v1.19.9"))
				ran := l.ran[len(l.ran)-1]
				got := hotOf(t, ran)
				want := map[string]any{"allow-lan": false, "mode": "global", "log-level": "error", "mixed-port": 7999,
					"sniffer": set.Sniffer.Enable, "tcp-concurrent": true, "port": nil, "socks-port": nil, "interface-name": nil}
				if !reflect.DeepEqual(got, want) || !strings.Contains(ran, lockedPass) {
					t.Errorf("runs with %v\nwant %v\n%s", got, want, ran)
				}
				if cur, _ := l.h.sys.Get(); !cur.Enabled || cur.Port != 7999 {
					t.Errorf("system proxy %+v", cur)
				}
				if _, _, ok := s.readRuntimeInputs(); !ok {
					t.Error("what it was made of is not kept with it")
				}
				s.Shutdown()
				l.pending(t) // which runs that once more
			})
		}
	}
}

// Where nothing can be composed any more the settings themselves are asked, and
// the switch goes on.
func TestCoreSwitchWithBrokenOverride(t *testing.T) {
	l := newHeldData(t, nil)
	s, store := l.open(l.ks)
	s.bootstrap()
	set := s.Settings()
	set.AllowLAN = false
	must(t, s.SaveSettings(set))
	must(t, store.SetOverride("global", model.OverrideYAML, "a: [\n"))
	if _, _, err := s.buildInput(composeArgs{}); err != nil {
		t.Fatal(err)
	}
	l.anotherCore(t, s, "v1.19.9")
	must(t, s.UseCore("v1.19.9"))
	if ran := l.ran[len(l.ran)-1]; !strings.Contains(ran, "allow-lan: false\n") || !strings.Contains(ran, lockedPass) {
		t.Errorf("runs with:\n%s", ran)
	}
}

// What the settings leave open is not theirs to take away then.
func TestCoreSwitchWithBrokenOverrideKeeps(t *testing.T) {
	l := newHeldData(t, nil)
	l.content(t, "tcp-concurrent: true\ninterface-name: en7\nport: 7801\nsocks-port: 7802\nproxies: []\nrules: []\n")
	s, store := l.open(l.ks)
	s.bootstrap()
	want := hotOf(t, l.ran[0])
	must(t, store.SetOverride("global", model.OverrideYAML, "a: [\n"))
	must(t, s.SetMode(model.ModeGlobal))
	want["mode"] = "global"
	l.anotherCore(t, s, "v1.19.9")
	must(t, s.UseCore("v1.19.9"))
	if got := hotOf(t, l.ran[len(l.ran)-1]); !reflect.DeepEqual(got, want) || got["interface-name"] != "en7" || got["tcp-concurrent"] != true {
		t.Errorf("runs with %v\nwant %v", got, want)
	}
}

// Without room for the config the core that runs goes on, and nothing changed.
func TestCoreSwitchWithoutRoom(t *testing.T) {
	setup := func(t *testing.T, pending bool) (*heldData, *Service) {
		l := newHeldData(t, nil)
		var s *Service
		if pending {
			l.runs(t, nil)
			s, _ = l.pending(t)
		} else {
			s, _ = l.open(l.ks)
			s.bootstrap()
		}
		must(t, s.SetSystemProxy(true))
		must(t, s.SetMode(model.ModeGlobal))
		return l, s
	}
	noRoom := func(t *testing.T, s *Service) {
		t.Helper()
		must(t, os.Chmod(s.workDir, 0o500))
		t.Cleanup(func() { _ = os.Chmod(s.workDir, 0o700) })
	}
	for name, pending := range map[string]bool{"with the key": false, "without": true} {
		t.Run(name, func(t *testing.T) {
			l, s := setup(t, pending)
			l.anotherCore(t, s, "v1.19.9")
			set, stops := s.Settings(), l.h.mgr.stops
			noRoom(t, s)
			if err := s.UseCore("v1.19.9"); err == nil || !strings.Contains(err.Error(), "写入运行时配置失败") {
				t.Errorf("UseCore = %v", err)
			}
			if cur, _ := l.h.sys.Get(); l.h.mgr.stops != stops || !s.running() || !cur.Enabled || !reflect.DeepEqual(s.Settings(), set) {
				t.Errorf("stops %d, system proxy %+v, %+v", l.h.mgr.stops-stops, cur, s.Status())
			}
		})
		// The one before comes back with what is written already, as it was told.
		t.Run(name+", since", func(t *testing.T) {
			l, s := setup(t, pending)
			bin := l.anotherCore(t, s, "v1.19.9")
			read := l.h.mgr.startFn
			l.h.mgr.startFn = func(spec core.Spec) error {
				if spec.Bin == bin {
					noRoom(t, s)
					return errors.New("does not start")
				}
				return read(spec)
			}
			if err := s.UseCore("v1.19.9"); err == nil {
				t.Error("no error")
			}
			cur, _ := l.h.sys.Get()
			if ran := l.ran[len(l.ran)-1]; !s.running() || !cur.Enabled || hotOf(t, ran)["mode"] != "global" || !strings.Contains(ran, lockedPass) {
				t.Errorf("system proxy %+v, %+v, runs with:\n%s", cur, s.Status(), ran)
			}
		})
	}
}

// A config that cannot say what the core was told is composed anew, also for
// the core before when the other one does not start.
func TestCoreSwitchComposesAnew(t *testing.T) {
	for name, broken := range map[string]bool{"switched": false, "rolled back": true} {
		t.Run(name, func(t *testing.T) {
			l := newHeldData(t, nil)
			s, _ := l.open(l.ks)
			s.bootstrap()
			set := s.Settings()
			set.AllowLAN = false
			must(t, s.SaveSettings(set))
			must(t, os.WriteFile(s.runtime, []byte(l.config(t, s)+"allow-lan: true\n"), 0o600)) // twice
			bin := l.anotherCore(t, s, "v1.19.9")
			read := l.h.mgr.startFn
			l.h.mgr.startFn = func(spec core.Spec) error {
				if broken && spec.Bin == bin {
					return errors.New("does not start")
				}
				return read(spec)
			}
			if err := s.UseCore("v1.19.9"); (err != nil) != broken {
				t.Errorf("UseCore = %v", err)
			}
			if ran := l.ran[len(l.ran)-1]; !s.running() || hotOf(t, ran)["allow-lan"] != false || !strings.Contains(ran, lockedPass) {
				t.Errorf("%+v, runs with:\n%s", s.Status(), ran)
			}
		})
	}
}
