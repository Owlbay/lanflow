package app

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"lanflow/internal/core"
	"lanflow/internal/model"
	"lanflow/internal/platform/helper"
)

func shownConfig(t *testing.T, s *Service) string {
	t.Helper()
	lines, err := s.RuntimeConfig()
	must(t, err)
	var b strings.Builder
	for _, x := range lines {
		b.WriteString(x.Text + "\n")
	}
	return b.String()
}

// 设置 › 运行时配置 shows what the core does now, or, stopped, would do.
func TestRuntimeViewAfterChanges(t *testing.T) {
	told := func(t *testing.T, s *Service) map[string]any {
		t.Helper()
		set := s.Settings()
		set.AllowLAN, set.MixedPort = false, 7999
		must(t, s.applySettingsHotForTest(set))
		must(t, s.SetMode(model.ModeGlobal))
		return map[string]any{"allow-lan": false, "mixed-port": 7999, "mode": "global"}
	}
	check := func(t *testing.T, s *Service, want map[string]any) {
		t.Helper()
		got := hotOf(t, shownConfig(t, s))
		for key, v := range want {
			if got[key] != v {
				t.Errorf("shows %s: %v, want %v", key, got[key], v)
			}
		}
	}
	t.Run("told, seen before", func(t *testing.T) {
		l := newHeldData(t, nil)
		s, _ := l.open(l.ks)
		s.bootstrap()
		check(t, s, map[string]any{"mode": "rule"})
		must(t, s.SetMode(model.ModeGlobal))
		check(t, s, map[string]any{"mode": "global"})
		check(t, s, told(t, s))
	})
	t.Run("told, without the key", func(t *testing.T) {
		l := newHeldData(t, nil)
		l.runs(t, nil)
		s, _ := l.pending(t)
		check(t, s, told(t, s))
		if got := shownConfig(t, s); !strings.Contains(got, lockedPass) || !strings.Contains(got, lockedCred) {
			t.Errorf("not what runs:\n%s", got)
		}
	})
	t.Run("stopped", func(t *testing.T) {
		l := newHeldData(t, nil)
		l.runs(t, nil)
		s, _ := l.pending(t)
		want := told(t, s)
		must(t, s.StopCore())
		check(t, s, want) // which is what the next start runs
		got := shownConfig(t, s)
		must(t, s.StartCore())
		if ran := l.ran[len(l.ran)-1]; got != ran {
			t.Errorf("shown:\n%s\nran then:\n%s", got, ran)
		}
		must(t, s.StopCore())
		set := s.Settings()
		set.MixedPort, set.DNS.TakeOver = 7998, !set.DNS.TakeOver
		must(t, s.SaveSettings(set))
		check(t, s, map[string]any{"mixed-port": 7998})
		wantsKeychain(t, "StartCore", s.StartCore())
	})
}

// slowAfter is a helper that does not answer in time once it has answered n
// more looks.
type slowAfter struct {
	*fakeHelper
	n atomic.Int32
}

func (h *slowAfter) Check(ctx context.Context) error {
	if h.n.Add(-1) < 0 {
		return fmt.Errorf("%w: %w", helper.ErrNotRunning, timeoutErr{})
	}
	return h.fakeHelper.Check(ctx)
}

// A helper that is slow while the core is switched counts as before.
func TestCoreSwitchSlowHelper(t *testing.T) {
	for n := int32(2); n <= 5; n++ {
		t.Run(fmt.Sprintf("after %d", n), func(t *testing.T) {
			l, s := pendingTUN(t)
			must(t, s.SetSystemProxy(true))
			bin := l.anotherCore(t, s, "v1.19.9")
			h := &slowAfter{fakeHelper: l.h.helper}
			h.n.Store(n)
			s.d.helper = h
			must(t, s.UseCore("v1.19.9"))
			if st := s.Status(); !s.running() || !st.TUN || !st.SystemProxy || s.Settings().CorePath != bin {
				t.Errorf("%+v", st)
			}
		})
	}
}

// goneFor is a helper that is not there while away says so.
type goneFor struct {
	*fakeHelper
	away func() bool
}

func (h goneFor) Check(ctx context.Context) error {
	if h.away() {
		return helper.ErrNotRunning
	}
	return h.fakeHelper.Check(ctx)
}

// A core that was stopped for one that then waits for the keychain comes back:
// that is no switch.
func TestCoreSwitchHeldSince(t *testing.T) {
	for name, back := range map[string]bool{"comes back": true, "stays away": false} {
		t.Run(name, func(t *testing.T) {
			l, s := pendingTUN(t)
			must(t, s.SetSystemProxy(true))
			bin := l.anotherCore(t, s, "v1.19.9")
			set, stops := s.Settings(), l.h.mgr.stops
			s.d.helper = goneFor{l.h.helper, func() bool {
				l.h.mgr.mu.Lock()
				stopped := l.h.mgr.stops > stops
				l.h.mgr.mu.Unlock()
				return stopped && (!back || s.Settings().CorePath == bin)
			}}
			err := s.UseCore("v1.19.9")
			st := s.Status()
			cur, _ := l.h.sys.Get()
			if !reflect.DeepEqual(s.Settings(), set) {
				t.Errorf("CorePath %q", s.Settings().CorePath)
			}
			if back {
				wantsKeychain(t, "UseCore", err)
				if !s.running() || !st.TUN || !cur.Enabled || st.NeedsKeychain {
					t.Errorf("%+v", st)
				}
				return
			}
			if err == nil || st.Core != model.CoreStopped || !st.NeedsKeychain || cur.Enabled || st.TUN {
				t.Errorf("%v, system proxy %+v, %+v", err, cur, st)
			}
		})
	}
}

// A start that the keychain holds back does not end the wait for the helper,
// with which none is needed.
func TestKeychainDeniedWhileHelperAway(t *testing.T) {
	for cname, cause := range lostCauses {
		for name, do := range map[string]func(s *Service) error{
			"start":        (*Service).StartCore,
			"restart":      (*Service).RestartCore,
			"system proxy": func(s *Service) error { return s.SetSystemProxy(true) },
		} {
			t.Run(cname+", "+name, func(t *testing.T) {
				helperTimes(t, time.Hour)
				l, s := pendingTUN(t)
				must(t, s.SetSystemProxy(true))
				l.h.helper.set(func(h *fakeHelper) { h.installed = false })
				l.crash(s, cause)
				before := s.Status()
				if before.Core != model.CoreError || !s.awaitsHelper() {
					t.Fatalf("does not wait: %+v", before)
				}
				for range 2 {
					wantsKeychain(t, name, do(s))
				}
				st := s.Status()
				_, stands := s.standing(EvHelperSilent)
				if st.Core != before.Core || st.CoreError != before.CoreError || st.NeedsKeychain || !stands || !s.awaitsHelper() || len(l.ran) != 1 {
					t.Errorf("notice %v, %+v\nwant %+v", stands, st, before)
				}
				l.h.helper.set(func(h *fakeHelper) { h.installed = true })
				if !waitFor(func() bool { st := s.Status(); return st.Core == model.CoreRunning && st.TUN && st.SystemProxy }) {
					t.Fatalf("once it is back: %+v", s.Status())
				}
				if s.awaitsHelper() {
					t.Error("still waits")
				}
			})
		}
	}
	t.Run("stopped", func(t *testing.T) { // that ends it
		helperTimes(t, time.Hour)
		l, s := pendingTUN(t)
		l.h.helper.set(func(h *fakeHelper) { h.installed = false })
		l.crash(s, lostCauses["core exit"])
		must(t, s.StopCore())
		wantsKeychain(t, "StartCore", s.StartCore())
		if st := s.Status(); st.Core != model.CoreStopped || !st.NeedsKeychain {
			t.Errorf("%+v", st)
		}
	})
}

// Once nobody waits for the helper any more, a start that is held back has
// Status say so.
func TestKeychainDeniedAfterHelperWait(t *testing.T) {
	for name, over := range map[string]func(l *heldData){
		"given up": func(*heldData) { helperRecoverWindow = 0 },
		"back, but the core does not start": func(l *heldData) {
			l.h.mgr.startFn = func(core.Spec) error { return errors.New("does not start") }
			l.h.helper.set(func(h *fakeHelper) { h.installed = true })
		},
	} {
		t.Run(name, func(t *testing.T) {
			window := helperRecoverWindow
			t.Cleanup(func() { helperRecoverWindow = window })
			helperTimes(t, time.Hour)
			l, s := pendingTUN(t)
			t.Cleanup(s.Shutdown) // before the times are put back
			l.h.helper.set(func(h *fakeHelper) { h.installed = false })
			if name == "given up" {
				over(l)
			}
			l.crash(s, lostCauses["core exit"])
			if name != "given up" {
				over(l)
			}
			if !waitFor(func() bool { _, down := s.standing(EvConnDown); return down }) {
				t.Fatalf("%+v", s.Status())
			}
			l.h.helper.set(func(h *fakeHelper) { h.installed = false })
			wantsKeychain(t, "StartCore", s.StartCore())
			if st := s.Status(); st.Core != model.CoreStopped || !st.NeedsKeychain {
				t.Errorf("%+v", st)
			}
		})
	}
}

// TestKeychainDeniedSwitchWhileAway: a core switched to while the helper is
// waited for is started once that is back, also after the keychain has held back
// a start.
func TestKeychainDeniedSwitchWhileAway(t *testing.T) {
	helperTimes(t, time.Hour)
	l, s := pendingTUN(t)
	t.Cleanup(s.Shutdown)
	must(t, s.SetSystemProxy(true))
	l.anotherCore(t, s, "v1.19.9")
	l.h.helper.set(func(h *fakeHelper) { h.installed = false })
	l.crash(s, lostCauses["core exit"])
	wantsKeychain(t, "StartCore", s.StartCore())
	must(t, s.UseCore("v1.19.9"))
	if !s.awaitsHelper() {
		t.Fatalf("no longer waited for: %+v", s.Status())
	}
	l.h.helper.set(func(h *fakeHelper) { h.installed = true })
	if !waitFor(func() bool { st := s.Status(); return st.Core == model.CoreRunning && st.TUN && st.SystemProxy }) {
		t.Errorf("%+v", s.Status())
	}
}

// TestHelperWaitIsOver: a wait that the user ended is not taken for one when the
// core later goes down with the same words.
func TestHelperWaitIsOver(t *testing.T) {
	helperTimes(t, time.Hour)
	l, s := pendingTUN(t)
	t.Cleanup(s.Shutdown)
	l.h.helper.set(func(h *fakeHelper) { h.installed = false })
	l.crash(s, lostCauses["core exit"])
	if !s.awaitsHelper() {
		t.Fatal("no wait")
	}
	must(t, s.StopCore())
	time.Sleep(100 * time.Millisecond) // what waits sees that
	l.h.helper.set(func(h *fakeHelper) { h.installed = true })
	must(t, s.StartCore())
	starts := l.h.mgr.startFn
	l.h.mgr.startFn = func(core.Spec) error { return errors.New("does not start") }
	l.crash(s, lostCauses["core exit"])
	l.h.mgr.startFn = starts
	if st := s.Status(); st.Core != model.CoreError || s.awaitsHelper() {
		t.Errorf("waited for: %v, %+v", s.awaitsHelper(), st)
	}
}
