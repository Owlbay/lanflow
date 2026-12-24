package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"lanflow/internal/controller"
	"lanflow/internal/core"
	"lanflow/internal/model"
	"lanflow/internal/profile"
)

// realComposer composes with the real composer, with rules in front of the
// custom ones (as an aTrust running beside Lanflow puts there).
type realComposer struct {
	*fakeProf
	front []string // processes, one rule each
}

func (p *realComposer) Compose(in profile.Input) (profile.Output, error) {
	in.Coexist.Processes = append(in.Coexist.Processes, p.front...)
	in.Managed.IPv6 = true // else a rule for ::/0 comes with it
	return profile.Compose(in)
}

// ruleCore plays the core's side of GET /rules: the rules of the config it
// was last given, in its own spelling, counted from zero after every load.
type ruleCore struct {
	ctrlClient
	mu       sync.Mutex
	rules    []controller.Rule
	reject   func(config string) error // when set, decides each load
	onReload func()                    // called while a reload runs, before it is loaded
	answer   func() error              // when set, what a reload returns once it is loaded
	reloads  []string                  // the config of each reload
	patience []time.Duration           // how long each reload was given
	rulesErr error                     // when set, what Rules returns
	hold     chan struct{}             // when set, Rules answers only once it is closed ...
	held     chan struct{}             // ... after sending here that it has its answer
	calls    atomic.Int32
}

var ruleSpelling = map[string]string{"DOMAIN-SUFFIX": "DomainSuffix", "DOMAIN": "Domain", "IP-CIDR": "IPCIDR",
	"PROCESS-NAME": "ProcessName", "MATCH": "Match"}

func (c *ruleCore) load(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var cfg struct {
		Rules []string `yaml:"rules"`
	}
	if err := yaml.Unmarshal(b, &cfg); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.reject != nil {
		if err := c.reject(string(b)); err != nil {
			return err
		}
	}
	c.rules = nil
	for i, l := range cfg.Rules {
		f := strings.Split(l, ",")
		r := controller.Rule{Index: i, Type: ruleSpelling[f[0]], Proxy: f[len(f)-1], Size: -1}
		if len(f) > 2 {
			r.Payload = f[1]
			if strings.HasPrefix(f[0], "DOMAIN") {
				r.Payload = strings.ToLower(f[1])
			}
		}
		c.rules = append(c.rules, r)
	}
	return nil
}

func (c *ruleCore) ReloadConfig(ctx context.Context, path string) error {
	c.mu.Lock()
	during := c.onReload
	y, _ := os.ReadFile(path)
	c.reloads = append(c.reloads, string(y))
	end, _ := ctx.Deadline()
	c.patience = append(c.patience, time.Until(end))
	c.mu.Unlock()
	if during != nil {
		during()
	}
	if err := c.load(path); err != nil {
		return err
	}
	c.mu.Lock()
	answer := c.answer
	c.mu.Unlock()
	if answer != nil {
		return answer()
	}
	return nil
}

func (c *ruleCore) DisableRules(_ context.Context, rules map[int]bool) error {
	c.set(func() {
		c.rules = slices.Clone(c.rules)
		for i, off := range rules {
			n := int64(0)
			if x := c.rules[i].Extra; x != nil {
				n = int64(x.HitCount)
			}
			c.rules[i] = withExtra(c.rules[i], n, off)
		}
	})
	return nil
}

// The two ways a reload fails: the core says no, or does not say.
var (
	errRefused    = &controller.Error{Op: "reload", Status: http.StatusBadRequest, Message: "refused"}
	errUnanswered = &controller.Error{Op: "reload", Message: "timeout"}
)

func (c *ruleCore) Rules(ctx context.Context) ([]controller.Rule, error) {
	c.calls.Add(1)
	c.mu.Lock()
	out, hold, held, err := slices.Clone(c.rules), c.hold, c.held, c.rulesErr
	c.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if hold != nil {
		held <- struct{}{}
		select {
		case <-hold:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return out, nil
}

// script sets how the next reloads end, nil for well, and all after them do:
// what is refused is not loaded, what fails otherwise is. It forgets the
// reloads so far.
func (c *ruleCore) script(errs ...error) {
	next := func() (err error) {
		if len(errs) > 0 {
			err, errs = errs[0], errs[1:]
		}
		return err
	}
	c.set(func() {
		c.reloads, c.patience = nil, nil
		c.reject = func(string) error {
			if len(errs) > 0 && errs[0] == errRefused {
				return next()
			}
			return nil
		}
		c.answer = next
	})
}

func (c *ruleCore) set(fn func()) { c.mu.Lock(); fn(); c.mu.Unlock() }

// hit counts n more hits of the rule at idx.
func (c *ruleCore) hit(idx int, n int64) {
	c.set(func() {
		r := c.rules[idx]
		if r.Extra != nil {
			n += int64(r.Extra.HitCount)
		}
		c.rules[idx] = withExtra(r, n, false)
	})
}

// withExtra is r with new counts (never written in place: Rules shares them).
func withExtra(r controller.Rule, hits int64, disabled bool) controller.Rule {
	r.Extra = nil
	b, _ := json.Marshal(map[string]any{"extra": map[string]any{"hitCount": hits, "hitAt": time.Now(), "disabled": disabled}})
	if err := json.Unmarshal(b, &r); err != nil {
		panic(err)
	}
	return r
}

// block makes Rules take its answer and keep it; release lets it go.
func (c *ruleCore) block() (held chan struct{}, release func()) {
	held, hold := make(chan struct{}, 16), make(chan struct{})
	c.set(func() { c.hold, c.held = hold, held })
	return held, func() { c.set(func() { c.hold = nil }); close(hold) }
}

const ruleHitsSub = "proxies: []\nrules:\n  - DOMAIN-SUFFIX,example.org,DIRECT\n  - MATCH,DIRECT\n"

func newRuleHarness(t *testing.T, front ...string) (*harness, *ruleCore) {
	t.Helper()
	h := newHarness(t, nil)
	sub, _ := h.store.Current()
	_ = h.store.SetContent(sub.ID, []byte(ruleHitsSub))
	rc := &ruleCore{ctrlClient: h.ctrl}
	h.s.d.ctrl = rc
	h.s.d.prof = &realComposer{fakeProf: h.prof, front: front}
	h.mgr.startFn = func(spec core.Spec) error { return rc.load(spec.Config) }
	return h, rc
}

func addRule(t *testing.T, h *harness, typ, payload, target string) model.CustomRule {
	t.Helper()
	r, err := h.s.SaveCustomRule(model.CustomRule{Type: typ, Payload: payload, Target: target})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// listed is the runtime list without starting a refresh, one string a rule:
// "Type,Payload,Proxy" and the custom rule it is marked as.
func listed(s *Service) []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []string
	for _, r := range s.state.rules {
		l := r.Type + "," + r.Payload + "," + r.Proxy
		if r.Custom != (r.CustomID != "") {
			l += " BAD MARK"
		}
		if r.CustomID != "" {
			l += " =" + r.CustomID
		}
		out = append(out, l)
	}
	return out
}

func wantListed(t *testing.T, s *Service, want ...string) {
	t.Helper()
	if got := listed(s); !slices.Equal(got, want) {
		t.Fatalf("rules:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

const (
	lineOrg   = "DomainSuffix,example.org,DIRECT"
	lineMatch = "Match,,DIRECT"
	lineVPN   = "ProcessName,vpn,DIRECT"
)

// The rules other parts of Lanflow put in front are not the custom ones, and
// the custom ones behind them are, each under its own ID.
func TestCustomRulesBehindOthers(t *testing.T) {
	t.Parallel()
	h, _ := newRuleHarness(t, "vpn")
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	a := addRule(t, h, "DOMAIN-SUFFIX", "A.com", "DIRECT")
	b := addRule(t, h, "PROCESS-NAME", "Steam", "REJECT")
	la, lb := "DomainSuffix,a.com,DIRECT ="+a.ID, "ProcessName,Steam,REJECT ="+b.ID
	wantListed(t, h.s, lineVPN, lb, la, lineOrg, lineMatch)
	if err := h.s.MoveCustomRule(a.ID, -1); err != nil {
		t.Fatal(err)
	}
	wantListed(t, h.s, lineVPN, la, lb, lineOrg, lineMatch)
	if err := h.s.DeleteCustomRule(a.ID); err != nil {
		t.Fatal(err)
	}
	wantListed(t, h.s, lineVPN, lb, lineOrg, lineMatch)
	// A start (not a reload) marks them as well.
	if err := h.s.RestartCore(); err != nil {
		t.Fatal(err)
	}
	wantListed(t, h.s, lineVPN, lb, lineOrg, lineMatch)
}

// A rule the core refuses: the list and its marks stay those of the config
// that still runs, in memory and in the file kept for the next run.
func TestRuleMarksAfterFailedReload(t *testing.T) {
	t.Parallel()
	h, rc := newRuleHarness(t, "vpn")
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	a := addRule(t, h, "DOMAIN-SUFFIX", "a.com", "DIRECT")
	want := []string{lineVPN, "DomainSuffix,a.com,DIRECT =" + a.ID, lineOrg, lineMatch}
	rc.set(func() {
		rc.reject = func(y string) error {
			if strings.Contains(y, "bad.com") {
				return errRefused
			}
			return nil
		}
	})
	if _, err := h.s.SaveCustomRule(model.CustomRule{Type: "DOMAIN", Payload: "bad.com", Target: "DIRECT"}); err == nil {
		t.Fatal("the core refused the rule")
	}
	kept := func() ruleIDs {
		h.s.opMu.Lock()
		defer h.s.opMu.Unlock()
		h.s.ruleMaps = nil // as the next run
		return h.s.runtimeRuleIDsLocked()
	}
	h.s.refreshRules()
	wantListed(t, h.s, want...)
	if ids := kept(); len(ids) != 1 || ids[1] != a.ID {
		t.Fatalf("positions kept for the config in force = %v", ids)
	}
	// The same text under another ID is the same config to the file.
	rc.set(func() { rc.reject = func(string) error { return errRefused } })
	h.s.opMu.Lock()
	twin := a
	twin.ID = "twin"
	if _, err := h.store.SetCustomRules([]model.CustomRule{twin}); err != nil {
		t.Fatal(err)
	}
	p, err := h.s.prepare(composeArgs{})
	if err == nil {
		err = h.s.reloadPreparedChecked(p, nil)
	}
	h.s.opMu.Unlock()
	if err == nil {
		t.Fatal("the core refused the config")
	}
	h.s.refreshRules()
	wantListed(t, h.s, want...)
	if ids := kept(); len(ids) != 1 || ids[1] != a.ID {
		t.Fatalf("positions kept for the config in force = %v", ids)
	}
}

// A reload the core took but whose check failed: while the old config is
// put back the marks follow what the core runs.
func TestRuleMarksFollowRestoredConfig(t *testing.T) {
	t.Parallel()
	for _, restoreFails := range []bool{false, true} {
		t.Run(fmt.Sprintf("restoreFails=%v", restoreFails), func(t *testing.T) {
			h, rc := newRuleHarness(t, "vpn")
			if err := h.s.StartCore(); err != nil {
				t.Fatal(err)
			}
			a := addRule(t, h, "DOMAIN-SUFFIX", "a.com", "DIRECT")
			b := model.CustomRule{ID: "b", Type: "DOMAIN", Payload: "b.com", Target: "REJECT"}
			la, lb := "DomainSuffix,a.com,DIRECT ="+a.ID, "Domain,b.com,REJECT =b"

			h.s.opMu.Lock()
			defer h.s.opMu.Unlock()
			if _, err := h.store.SetCustomRules([]model.CustomRule{b, a}); err != nil {
				t.Fatal(err)
			}
			p, err := h.s.prepare(composeArgs{})
			if err != nil {
				t.Fatal(err)
			}
			err = h.s.reloadPreparedChecked(p, func(_ context.Context, restoring bool) error {
				if restoring {
					return nil
				}
				h.s.refreshRules()
				wantListed(t, h.s, lineVPN, lb, la, lineOrg, lineMatch) // it runs the new config now
				if restoreFails {
					rc.set(func() { rc.reject = func(string) error { return errRefused } })
				}
				return errors.New("check failed")
			})
			if err == nil {
				t.Fatal("the check failed")
			}
			h.s.refreshRules()
			if restoreFails {
				wantListed(t, h.s, lineVPN, lb, la, lineOrg, lineMatch)
			} else {
				wantListed(t, h.s, lineVPN, la, lineOrg, lineMatch)
			}
		})
	}
}

// A reload the core did not answer may have been taken: the change is taken
// back without another load, and no rule is marked until the core has taken
// a config again. A refusal does not tell which one it runs.
func TestRuleMarksAfterUnansweredReload(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		answer error
		taken  bool
	}{
		{"taken", errUnanswered, true},
		{"taken, a bare timeout", context.DeadlineExceeded, true},
		{"not taken", errUnanswered, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h, rc := newRuleHarness(t, "vpn")
			if err := h.s.StartCore(); err != nil {
				t.Fatal(err)
			}
			a := addRule(t, h, "DOMAIN-SUFFIX", "a.com", "DIRECT")
			const la = "DomainSuffix,a.com,DIRECT"
			before, err := os.ReadFile(h.s.runtime)
			if err != nil {
				t.Fatal(err)
			}
			save := func() error {
				_, err := h.s.SaveCustomRule(model.CustomRule{Type: "DOMAIN", Payload: "b.com", Target: "REJECT"})
				return err
			}
			takenBack := func() {
				t.Helper()
				if b, _ := os.ReadFile(h.s.runtime); string(b) != string(before) || len(h.s.CustomRules()) != 1 {
					t.Fatal("the change was not taken back")
				}
				if len(rc.reloads) != 1 {
					t.Fatalf("the core was given %d configs", len(rc.reloads))
				}
			}

			rc.script(c.answer)
			if !c.taken {
				rc.set(func() { rc.reject = func(string) error { return c.answer } })
			}
			if err := save(); err == nil {
				t.Fatal("an unanswered reload succeeded")
			}
			takenBack()
			h.s.refreshRules()
			want := []string{lineVPN, la, lineOrg, lineMatch}
			if c.taken {
				want = slices.Insert(want, 1, "Domain,b.com,REJECT")
			}
			wantListed(t, h.s, want...)

			rc.script(errRefused)
			if err := save(); err == nil {
				t.Fatal("a refused reload succeeded")
			}
			takenBack()
			h.s.refreshRules()
			wantListed(t, h.s, want...)

			rc.script()
			if err := save(); err != nil {
				t.Fatal(err)
			}
			wantListed(t, h.s, lineVPN, "Domain,b.com,REJECT ="+h.s.CustomRules()[0].ID, la+" ="+a.ID, lineOrg, lineMatch)
		})
	}
}

// The mode and the port are patched into the core and are not in
// runtime.yaml until the next reload: one that is not answered must not make
// the core load that file again.
func TestUnansweredReloadKeepsHotSettings(t *testing.T) {
	t.Parallel()
	h, rc := newRuleHarness(t)
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	type hot struct {
		Port int    `yaml:"mixed-port"`
		Mode string `yaml:"mode"`
	}
	read := func(y string) (c hot) {
		if err := yaml.Unmarshal([]byte(y), &c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	if err := h.s.SetMode(model.ModeGlobal); err != nil {
		t.Fatal(err)
	}
	set := h.s.Settings()
	oldPort := set.MixedPort
	set.MixedPort = 7899
	if err := h.s.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	y, err := os.ReadFile(h.s.runtime)
	if err != nil {
		t.Fatal(err)
	}
	if c := read(string(y)); c != (hot{oldPort, "rule"}) || len(rc.reloads) != 0 {
		t.Fatalf("not patched: runtime.yaml has %+v, %d reloads", c, len(rc.reloads))
	}
	rc.script(errUnanswered)
	if _, err := h.s.SaveCustomRule(model.CustomRule{Type: "DOMAIN", Payload: "b.com", Target: "DIRECT"}); err == nil {
		t.Fatal("an unanswered reload succeeded")
	}
	if len(rc.reloads) == 0 {
		t.Fatal("no reload")
	}
	for i, y := range rc.reloads {
		if c := read(y); c != (hot{7899, "global"}) {
			t.Errorf("reload %d gave the core %+v", i+1, c)
		}
	}
	if st := h.s.Status(); st.MixedPort != 7899 || st.Mode != model.ModeGlobal {
		t.Errorf("status = %+v", st)
	}
}

// With a check the old config is loaded again: the marks are known when the
// core took it, or when it never left the config they belong to.
func TestRuleMarksAfterUnansweredCheckedReload(t *testing.T) {
	t.Parallel()
	const (
		marked = iota // the old rules, marked
		plain         // the old rules, not marked
		other         // the new rules, not marked
	)
	for _, c := range []struct {
		name            string
		known           bool // the marks, before
		reload, restore error
		want            int
	}{
		{"unanswered, restored", true, errUnanswered, nil, marked},
		{"unanswered, restore unanswered", true, errUnanswered, errUnanswered, plain},
		{"unanswered, restore refused", true, errUnanswered, errRefused, other},
		{"refused, restore unanswered", true, errRefused, errUnanswered, marked},
		{"unknown, unanswered, restored", false, errUnanswered, nil, marked},
		{"unknown, refused, restored", false, errRefused, nil, marked},
		{"unknown, refused, restore refused", false, errRefused, errRefused, plain},
		{"unknown, refused, restore unanswered", false, errRefused, errUnanswered, plain},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h, rc := newRuleHarness(t, "vpn")
			if err := h.s.StartCore(); err != nil {
				t.Fatal(err)
			}
			a := addRule(t, h, "DOMAIN-SUFFIX", "a.com", "DIRECT")
			if !c.known {
				h.s.setRunningRules(nil)
			}
			h.s.opMu.Lock()
			defer h.s.opMu.Unlock()
			if _, err := h.store.SetCustomRules([]model.CustomRule{{ID: "b", Type: "DOMAIN", Payload: "b.com", Target: "REJECT"}, a}); err != nil {
				t.Fatal(err)
			}
			p, err := h.s.prepare(composeArgs{})
			if err != nil {
				t.Fatal(err)
			}
			rc.script(c.reload, c.restore)
			if err := h.s.reloadPreparedChecked(p, func(context.Context, bool) error { return nil }); err == nil {
				t.Fatal("the reload failed")
			}
			if len(rc.reloads) != 2 || rc.patience[1] > ctrlTimeout {
				t.Fatalf("%d reloads, given %v", len(rc.reloads), rc.patience)
			}
			h.s.refreshRules()
			const la = "DomainSuffix,a.com,DIRECT"
			switch c.want {
			case marked:
				wantListed(t, h.s, lineVPN, la+" ="+a.ID, lineOrg, lineMatch)
			case plain:
				wantListed(t, h.s, lineVPN, la, lineOrg, lineMatch)
			case other:
				wantListed(t, h.s, lineVPN, "Domain,b.com,REJECT", la, lineOrg, lineMatch)
			}
		})
	}
}

// Disabling a rule while the core loads does not let the new rules in under
// the old positions.
func TestDisableRuleDuringReload(t *testing.T) {
	t.Parallel()
	h, rc := newRuleHarness(t, "vpn")
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	a := addRule(t, h, "DOMAIN-SUFFIX", "a.com", "DIRECT")
	old := listed(h.s)
	rc.set(func() {
		rc.answer = func() error { // the rules are switched, providers still load
			for _, off := range []bool{true, false} {
				if err := h.s.SetRuleDisabled(4, off); err != nil {
					t.Error(err)
				}
				if got := listed(h.s); !slices.Equal(got, old) {
					t.Errorf("disabled=%v: list changed while the core loads: %v", off, got)
				}
			}
			return nil
		}
	})
	b := addRule(t, h, "DOMAIN", "b.com", "REJECT")
	wantListed(t, h.s, lineVPN, "Domain,b.com,REJECT ="+b.ID, "DomainSuffix,a.com,DIRECT ="+a.ID, lineOrg, lineMatch)
}

// A disabled rule is listed as such when the call returns, and an answer
// asked for before it does not come through, not even when the core did not
// give a newer one.
func TestDisabledRuleListedAtOnce(t *testing.T) {
	t.Parallel()
	for _, fails := range []bool{false, true} {
		t.Run(fmt.Sprintf("refreshFails=%v", fails), func(t *testing.T) {
			t.Parallel()
			h, rc := newRuleHarness(t)
			if err := h.s.StartCore(); err != nil {
				t.Fatal(err)
			}
			rc.hit(0, 7)
			held, release := rc.block()
			late := make(chan struct{})
			go func() { defer close(late); h.s.refreshRules() }()
			<-held // it has the rule enabled, with 7 hits
			rc.set(func() {
				rc.hold = nil
				if fails {
					rc.rulesErr = errUnanswered
				}
			})
			if err := h.s.SetRuleDisabled(0, true); err != nil {
				t.Fatal(err)
			}
			first := func() model.Rule {
				h.s.mu.RLock()
				defer h.s.mu.RUnlock()
				return h.s.state.rules[0]
			}
			if r := h.s.Rules()[0]; r.Disabled == fails {
				t.Fatalf("after SetRuleDisabled: %+v", r)
			}
			want := first()
			release()
			<-late
			if r := first(); r != want {
				t.Fatalf("the late answer was taken: %+v, want %+v", r, want)
			}
		})
	}
}

// An answer asked for before a reload and arriving after it is dropped, and
// so is one asked for while the core loads.
func TestLateRulesAnswerDropped(t *testing.T) {
	t.Parallel()
	h, rc := newRuleHarness(t, "vpn")
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	a := addRule(t, h, "DOMAIN-SUFFIX", "a.com", "DIRECT")
	old := listed(h.s)

	held, release := rc.block()
	late := make(chan struct{})
	go func() { defer close(late); h.s.refreshRules() }()
	<-held // it has the old rules
	rc.set(func() {
		rc.hold = nil // the requests after it answer at once
		rc.onReload = func() {
			h.s.refreshRules()
			if got := listed(h.s); !slices.Equal(got, old) {
				t.Errorf("list changed while the core loads: %v", got)
			}
			h.s.mu.RLock()
			defer h.s.mu.RUnlock()
			if h.s.state.rulesFloor != ^uint64(0) {
				t.Error("answers are taken while the core loads")
			}
		}
	})
	b := addRule(t, h, "DOMAIN", "b.com", "REJECT")
	want := []string{lineVPN, "Domain,b.com,REJECT =" + b.ID, "DomainSuffix,a.com,DIRECT =" + a.ID, lineOrg, lineMatch}
	wantListed(t, h.s, want...)
	release()
	<-late
	wantListed(t, h.s, want...)
}

// A start that falls back to runtime.yaml.bak marks the backup's rules.
func TestRuleMarksAfterStartFallback(t *testing.T) {
	t.Parallel()
	h, rc := newRuleHarness(t, "vpn")
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	a := addRule(t, h, "DOMAIN-SUFFIX", "a.com", "DIRECT")
	if err := h.s.StopCore(); err != nil {
		t.Fatal(err)
	}
	h.s.opMu.Lock()
	h.s.ruleMaps = nil // the next run reads the file
	h.s.opMu.Unlock()
	if _, err := h.store.SetCustomRules([]model.CustomRule{{ID: "bad", Type: "DOMAIN", Payload: "bad.com", Target: "DIRECT"}, a}); err != nil {
		t.Fatal(err)
	}
	rc.set(func() {
		rc.reject = func(y string) error {
			if strings.Contains(y, "bad.com") {
				return errors.New("refused")
			}
			return nil
		}
	})
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	wantListed(t, h.s, lineVPN, "DomainSuffix,a.com,DIRECT ="+a.ID, lineOrg, lineMatch)
}

// A core of the previous run that is taken over runs a config this run did
// not compose: the positions come from the file, for that very config only.
func TestRuleMarksOfTakenOverCore(t *testing.T) {
	t.Parallel()
	for _, known := range []bool{true, false} {
		t.Run(fmt.Sprintf("known=%v", known), func(t *testing.T) {
			h1, _ := newRuleHarness(t, "vpn")
			if err := h1.s.StartCore(); err != nil {
				t.Fatal(err)
			}
			a := addRule(t, h1, "DOMAIN-SUFFIX", "a.com", "DIRECT")

			h, rc := newRuleHarness(t, "vpn")
			for _, f := range []string{filepath.Base(h.s.runtime), ruleMapFile} {
				b, err := os.ReadFile(filepath.Join(h1.s.workDir, f))
				if err != nil {
					t.Fatal(err)
				}
				if !known && f != ruleMapFile {
					b = append([]byte("# changed since\n"), b...)
				}
				if err := os.MkdirAll(h.s.workDir, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(h.s.workDir, f), b, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := rc.load(h.s.runtime); err != nil {
				t.Fatal(err)
			}
			h.s.mu.Lock()
			h.s.state.stray = &strayRun{}
			h.s.mu.Unlock()
			if !h.s.takeOver() || h.mgr.adopts != 1 {
				t.Fatalf("not taken over: adopts=%d", h.mgr.adopts)
			}
			line := "DomainSuffix,a.com,DIRECT"
			if known {
				line += " =" + a.ID
			}
			wantListed(t, h.s, lineVPN, line, lineOrg, lineMatch)
		})
	}
}

// A damaged or unwritable positions file only loses the marks.
func TestRuleMapFileFailures(t *testing.T) {
	t.Parallel()
	h, _ := newRuleHarness(t)
	if err := os.MkdirAll(h.s.ruleMapPath(), 0o700); err != nil { // neither readable nor replaceable
		t.Fatal(err)
	}
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	a := addRule(t, h, "DOMAIN-SUFFIX", "a.com", "DIRECT")
	wantListed(t, h.s, "DomainSuffix,a.com,DIRECT ="+a.ID, lineOrg, lineMatch)
}

// topicLog records the topics a service emits.
type topicLog struct {
	mu sync.Mutex
	n  map[Topic]int
}

func logTopics(t *testing.T, s *Service) *topicLog {
	l := &topicLog{n: map[Topic]int{}}
	t.Cleanup(s.em.add(func(tp Topic) { l.mu.Lock(); l.n[tp]++; l.mu.Unlock() }))
	return l
}
func (l *topicLog) count(tp Topic) int { l.mu.Lock(); defer l.mu.Unlock(); return l.n[tp] }

// Hits alone are TopicRuleHits: not TopicRules, and no local change for the
// config sync; another state of a rule is TopicRules.
func TestRuleHitsTopic(t *testing.T) {
	t.Parallel()
	h, rc := newRuleHarness(t)
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	flags := func() (dirty, local bool) {
		h.s.cs.mu.Lock()
		defer h.s.cs.mu.Unlock()
		return h.s.cs.dirty, h.s.cs.localChanged
	}
	h.s.cs.mu.Lock()
	h.s.cs.dirty = false
	h.s.cs.mu.Unlock()
	h.s.goBackground(h.s.configSyncLoop)
	if !waitFor(func() bool { d, _ := flags(); return d }) { // it listens now
		t.Fatal("the config sync did not start")
	}
	h.s.refreshRules()
	waitEmitterIdle(t, h.s.em)
	h.s.cs.mu.Lock()
	h.s.cs.canon = []byte("x")
	h.s.cs.dirty, h.s.cs.localChanged = false, false
	h.s.cs.mu.Unlock()
	log := logTopics(t, h.s)

	h.s.refreshRules()
	waitEmitterIdle(t, h.s.em)
	if log.count(TopicRules)+log.count(TopicRuleHits) != 0 {
		t.Fatalf("events without a change: %v", log.n)
	}
	rc.hit(0, 3)
	h.s.refreshRules()
	waitEmitterIdle(t, h.s.em)
	if log.count(TopicRuleHits) != 1 || log.count(TopicRules) != 0 || log.count(TopicStatus) != 0 {
		t.Fatalf("after hits: %v", log.n)
	}
	if dirty, local := flags(); dirty || local {
		t.Fatalf("hits count as a config change: dirty=%v localChanged=%v", dirty, local)
	}
	if r := h.s.Rules(); r[0].HitCount != 3 || r[0].HitAt.IsZero() {
		t.Fatalf("hits = %+v", r[0])
	}
	rc.set(func() { rc.rules[0] = withExtra(rc.rules[0], 4, true) })
	h.s.refreshRules()
	waitEmitterIdle(t, h.s.em)
	if log.count(TopicRuleHits) != 1 || log.count(TopicRules) != 1 {
		t.Fatalf("after a disabled rule: %v", log.n)
	}
	if _, local := flags(); !local {
		t.Fatal("TopicRules is watched by the config sync") // else the check above proves nothing
	}
}

// Two custom rules of the same content that changed places: only the marks
// tell the list from the one before, and it is another list.
func TestCustomIDChangeIsRulesTopic(t *testing.T) {
	t.Parallel()
	h, _ := newRuleHarness(t)
	twins := []model.CustomRule{{ID: "x", Type: "DOMAIN", Payload: "a.com", Target: "DIRECT"}, {ID: "y", Type: "DOMAIN", Payload: "a.com", Target: "DIRECT"}}
	if _, err := h.store.SetCustomRules(twins); err != nil {
		t.Fatal(err)
	}
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	const twin = "Domain,a.com,DIRECT ="
	wantListed(t, h.s, twin+"x", twin+"y", lineOrg, lineMatch)
	waitEmitterIdle(t, h.s.em)
	log := logTopics(t, h.s)
	h.s.setRunningRules(ruleIDs{0: "y", 1: "x"}) // as the reload after moving y up does
	h.s.refreshRules()
	waitEmitterIdle(t, h.s.em)
	wantListed(t, h.s, twin+"y", twin+"x", lineOrg, lineMatch)
	if log.count(TopicRules) != 1 || log.count(TopicRuleHits) != 0 || log.count(TopicStatus) != 0 {
		t.Fatalf("events: %v", log.n)
	}
}

// RefreshRules returns at once, asks the core once at a time however often it
// is called, whatever the age of the list, and does nothing without a core.
func TestRefreshRulesOnceAtATime(t *testing.T) {
	t.Parallel()
	h, rc := newRuleHarness(t)
	h.s.RefreshRules()
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	waitEmitterIdle(t, h.s.em)
	log := logTopics(t, h.s)
	rc.hit(1, 1)
	rc.calls.Store(0)
	held, release := rc.block()
	for range 5 {
		h.s.RefreshRules()
	}
	<-held
	h.s.RefreshRules()
	release()
	if !waitFor(func() bool { return log.count(TopicRuleHits) == 1 }) || rc.calls.Load() != 1 {
		t.Fatalf("hits events = %d, GET /rules = %d", log.count(TopicRuleHits), rc.calls.Load())
	}
	idle := func() bool { h.s.mu.RLock(); defer h.s.mu.RUnlock(); return h.s.state.rulesBusy == nil }
	if !waitFor(idle) {
		t.Fatal("still busy")
	}
	rc.hit(1, 1)
	h.s.RefreshRules()
	if !waitFor(func() bool { return h.s.Rules()[1].HitCount == 2 }) {
		t.Fatal("the next call did not fetch")
	}
	if err := h.s.StopCore(); err != nil {
		t.Fatal(err)
	}
	waitFor(idle)
	rc.calls.Store(0)
	h.s.RefreshRules()
	if !idle() || rc.calls.Load() != 0 {
		t.Fatal("asked a stopped core")
	}
}

// FreshRules answers with the current hits when the list is old, with the
// list at hand when it is not, or when the core does not answer.
func TestFreshRules(t *testing.T) {
	t.Parallel()
	h, rc := newRuleHarness(t)
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	age := func() {
		h.s.mu.Lock()
		h.s.state.rulesAt = time.Now().Add(-time.Minute)
		h.s.mu.Unlock()
	}
	rc.hit(0, 5)
	if r := h.s.FreshRules(); r[0].HitCount != 0 {
		t.Fatalf("a recent list was fetched again: %+v", r[0])
	}
	age()
	if r := h.s.FreshRules(); r[0].HitCount != 5 {
		t.Fatalf("old hits: %+v", r[0])
	}
	rc.hit(0, 1)
	age()
	_, release := rc.block()
	defer release()
	start := time.Now()
	r := h.s.FreshRules()
	const tick = 20 * time.Millisecond // of Windows' clock
	if d := time.Since(start); len(r) != 2 || r[0].HitCount != 5 || d < rulesSyncWait-tick || d > 2*rulesSyncWait {
		t.Fatalf("with a silent core: %+v after %v", r, d)
	}
}

func TestMatchFromPicksRule(t *testing.T) {
	t.Parallel()
	rule := func(i int, proxy, id string, disabled bool) model.Rule {
		return model.Rule{Index: i, Type: "DomainSuffix", Payload: "a.com", Proxy: proxy, Custom: id != "", CustomID: id, Disabled: disabled}
	}
	other := model.Rule{Index: 0, Type: "ProcessName", Payload: "a.com", Proxy: "P"}
	cases := []struct {
		name   string
		rules  []model.Rule
		policy string
		index  int
		id     string
	}{
		{"by policy", []model.Rule{other, rule(1, "A", "c1", false), rule(2, "P", "", false), rule(3, "P", "c3", false)}, "P", 2, ""},
		{"disabled skipped", []model.Rule{other, rule(1, "P", "c1", true), rule(2, "P", "c2", false)}, "P", 2, "c2"},
		{"enabled before policy of a disabled one", []model.Rule{rule(1, "P", "c1", true), rule(2, "A", "c2", false), rule(3, "B", "", false)}, "P", 2, "c2"},
		{"policy unknown", []model.Rule{rule(1, "A", "c1", false), rule(2, "B", "", false)}, "P", 1, "c1"},
		{"all disabled", []model.Rule{rule(1, "A", "c1", true), rule(2, "P", "", true)}, "P", 1, "c1"},
		{"none", []model.Rule{other}, "P", -1, ""},
	}
	for _, c := range cases {
		m := matchFrom("DomainSuffix", "a.com", []string{c.policy, "node"}, "x.a.com", c.rules)
		if m.RuleIndex != c.index || m.CustomID != c.id || m.Custom != (c.id != "") || m.Rule != "DomainSuffix,a.com" {
			t.Errorf("%s: %+v, want rule %d %q", c.name, m, c.index, c.id)
		}
	}
}

type failTransport struct{}

func (failTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("no network in tests")
}

// A test counts as a hit of the rule: the list is fetched again after it.
func TestRuleTestRefreshesHits(t *testing.T) {
	t.Parallel()
	h, rc := newRuleHarness(t, "vpn")
	h.s.d.httpVia = func(int, time.Duration) *http.Client { return &http.Client{Transport: failTransport{}} }
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	a := addRule(t, h, "DOMAIN-SUFFIX", "A.com", "DIRECT")
	rc.hit(1, 1)
	h.s.mu.Lock()
	h.s.state.conns = []model.Connection{{ID: "1", Host: "x.a.com:443", Rule: "DomainSuffix", RulePayload: "a.com", Chains: []string{"DIRECT"}, Start: time.Now()}}
	h.s.mu.Unlock()
	m, err := h.s.TestRule("x.a.com")
	if err != nil || m.RuleIndex != 1 || m.CustomID != a.ID || !m.Custom {
		t.Fatalf("TestRule = %+v, %v", m, err)
	}
	if !waitFor(func() bool { h.s.mu.RLock(); defer h.s.mu.RUnlock(); return h.s.state.rules[1].HitCount == 1 }) {
		t.Fatal("the hit of the test is not shown")
	}
}
