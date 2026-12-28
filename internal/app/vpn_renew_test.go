package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"lanflow/internal/core"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/profile"
	"lanflow/internal/syncfile"
)

// The configs with marked in them need another TUN, and the core does not
// start on them.
const marked = "marked.example"

func isMarked(config string) bool { return strings.Contains(config, marked) }

// refuse has the core start on no config that is said to be bad; with down, on
// none at all.
func (x *extension) refuse(bad func(config string) bool, down bool) {
	x.other = bad
	x.h.mgr.mu.Lock()
	defer x.h.mgr.mu.Unlock()
	start := x.h.mgr.startFn
	x.h.mgr.startFn = func(spec core.Spec) error {
		if data, _ := os.ReadFile(spec.Config); down || bad(string(data)) {
			return errors.New("no such cipher")
		}
		return start(spec)
	}
}

// failing has the next starts fail, one for each of errs, whatever the config
// is; nil is one that does not.
func (x *extension) failing(errs ...error) {
	x.h.mgr.mu.Lock()
	defer x.h.mgr.mu.Unlock()
	start := x.h.mgr.startFn
	x.h.mgr.startFn = func(spec core.Spec) error {
		if len(errs) > 0 {
			err := errs[0]
			if errs = errs[1:]; err != nil {
				return err
			}
		}
		return start(spec)
	}
}

// works has the core start on any config again.
func (x *extension) works() {
	x.h.mgr.mu.Lock()
	defer x.h.mgr.mu.Unlock()
	x.h.mgr.startFn = func(spec core.Spec) error {
		x.turn("connected")
		return errors.Join(x.hand(spec.Config), x.load(x.kept))
	}
}

var markedSub = []byte(strings.ReplaceAll(adoptSub, "192.0.2.1", marked))

// newNotices is what the notices say that are not withdrawals.
func newNotices(h *harness) (ns []Notice) {
	return slices.DeleteFunc(h.s.TakeNotices(), func(n Notice) bool { return n.Resolved })
}

// stored is what the user has set up, as it is on the disk.
type stored struct {
	Subs     []model.Subscription
	Content  map[string]string
	Specs    map[string]model.AggregateSpec
	Current  string
	Ovs      []model.Override
	Rules    []model.CustomRule
	Nodes    []model.ManualNode
	Chains   []model.ProxyChain
	Settings model.Settings
}

func storedOf(h *harness) stored {
	st := stored{Subs: h.store.List(), Content: map[string]string{}, Specs: map[string]model.AggregateSpec{},
		Ovs: h.store.Overrides(), Rules: h.store.CustomRules(), Nodes: h.store.ManualNodes(), Chains: h.store.ProxyChains(), Settings: h.s.Settings()}
	for i, sub := range st.Subs {
		data, _ := h.store.Content(sub.ID)
		st.Content[sub.ID] = string(data)
		if spec, ok := h.store.AggregateSpec(sub.ID); ok {
			st.Specs[sub.ID] = spec
		}
		st.Subs[i].LastError, st.Subs[i].SourceProblems = "", false // says that the update failed
	}
	cur, _ := h.store.Current()
	st.Current = cur.ID
	return st
}

// fileSub puts a subscription read from a file in use.
func fileSub(t *testing.T, h *harness) (model.Subscription, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sub.yaml")
	must(t, os.WriteFile(path, []byte(adoptSub), 0o600))
	sub, err := h.store.Put(model.Subscription{Name: "file", Source: fileSubscriptionK, FilePath: path, ETag: "1", ContentHash: contentSHA256([]byte(adoptSub))})
	must(t, err)
	must(t, h.store.SetContent(sub.ID, []byte(adoptSub)))
	must(t, h.s.UseSubscription(sub.ID))
	return sub, path
}

type refusedChange struct {
	bad func(config string) bool // isMarked when nil
	// prepare returns the change.
	prepare func(t *testing.T, h *harness) (change func() error)
}

func refusedChanges() map[string]refusedChange {
	node := func(name, server string) model.ManualNode {
		return model.ManualNode{Name: name, Type: "socks5", Server: server, Port: 1080}
	}
	host := func(name string, global bool) model.Override {
		return model.Override{Name: name, Text: "hosts: {" + marked + ": 192.0.2.7}\n", Enabled: true, Global: global}
	}
	unmarked := func(config string) bool { return !isMarked(config) }
	file := func(more func(doc *syncfile.Doc)) refusedChange {
		return refusedChange{nil, func(t *testing.T, h *harness) func() error {
			doc := buildDoc(h.s.snapshotLocal(), linksPlain)
			doc.CustomRules = []syncfile.Rule{{Type: "DOMAIN", Payload: marked, Target: "DIRECT"}}
			more(&doc)
			path := filepath.Join(t.TempDir(), "edited.yaml")
			must(t, os.WriteFile(path, syncfile.Encode(doc), 0o600))
			return func() error { _, err := h.s.ApplyConfigFile(path, false); return err }
		}}
	}
	return map[string]refusedChange{
		"config file":                    file(func(*syncfile.Doc) {}),
		"config file, hot settings":      file(func(doc *syncfile.Doc) { doc.Settings.LogLevel = "error" }),
		"config file, reloaded settings": file(func(doc *syncfile.Doc) { doc.Settings.Advanced.UnifiedDelay = !doc.Settings.Advanced.UnifiedDelay }),
		"use a subscription": {nil, func(t *testing.T, h *harness) func() error {
			sub, err := h.store.Put(model.Subscription{Name: "b", Source: "file"})
			must(t, err)
			must(t, h.store.SetContent(sub.ID, []byte(strings.ReplaceAll(adoptSub, "192.0.2.1", marked))))
			return func() error { return h.s.UseSubscription(sub.ID) }
		}},
		"update a subscription": {nil, func(t *testing.T, h *harness) func() error {
			sub, path := fileSub(t, h)
			must(t, os.WriteFile(path, []byte(strings.ReplaceAll(adoptSub, "192.0.2.1", marked)), 0o600))
			return func() error { return h.s.UpdateSubscription(sub.ID) }
		}},
		"overrides of a subscription": {nil, func(t *testing.T, h *harness) func() error {
			o, err := h.s.SaveOverrideEntry(host("o", false))
			must(t, err)
			sub, _ := h.store.Current()
			sub.Overrides, sub.Name = []string{o.ID}, "renamed"
			return func() error { return h.s.EditSubscription(sub) }
		}},
		"aggregate subscription": {nil, func(t *testing.T, h *harness) func() error {
			source := func(server string) model.AggregateSource {
				return model.AggregateSource{Kind: model.AggSourceYAML, YAML: strings.ReplaceAll(adoptSub, "192.0.2.1", server)}
			}
			sub, err := h.s.SaveAggregate(model.Subscription{Name: "agg"}, model.AggregateSpec{Sources: []model.AggregateSource{source("192.0.2.4")}}, true)
			must(t, err)
			spec, _ := h.store.AggregateSpec(sub.ID)
			spec.Sources = []model.AggregateSource{source(marked)}
			sub.Name = "renamed"
			return func() error { _, err := h.s.SaveAggregate(sub, spec, false); return err }
		}},
		"new override": {nil, func(t *testing.T, h *harness) func() error {
			return func() error { _, err := h.s.SaveOverrideEntry(host("o", true)); return err }
		}},
		"edited override": {nil, func(t *testing.T, h *harness) func() error {
			o := host("o", true)
			o.Text = "hosts: {a.example: 192.0.2.7}\n"
			o, err := h.s.SaveOverrideEntry(o)
			must(t, err)
			o.Text = host("o", true).Text
			return func() error { _, err := h.s.SaveOverrideEntry(o); return err }
		}},
		"deleted override": {unmarked, func(t *testing.T, h *harness) func() error {
			o, err := h.s.SaveOverrideEntry(host("o", false))
			must(t, err)
			_, err = h.s.SaveOverrideEntry(model.Override{Name: "after", Text: "a: 1\n"})
			must(t, err)
			sub, _ := h.store.Current()
			sub.Overrides = []string{o.ID}
			must(t, h.s.EditSubscription(sub))
			return func() error { return h.s.DeleteOverrideEntry(o.ID) }
		}},
		"moved override": {func(config string) bool { return strings.Contains(config, "find-process-mode: always") }, func(t *testing.T, h *harness) func() error {
			o, err := h.s.SaveOverrideEntry(model.Override{Name: "1", Text: "find-process-mode: always\n", Enabled: true, Global: true})
			must(t, err)
			_, err = h.s.SaveOverrideEntry(model.Override{Name: "2", Text: "find-process-mode: strict\n", Enabled: true, Global: true})
			must(t, err)
			return func() error { return h.s.MoveOverrideEntry(o.ID, 1) }
		}},
		"new node": {nil, func(t *testing.T, h *harness) func() error {
			return func() error { _, err := h.s.SaveManualNode(node("n", marked)); return err }
		}},
		"deleted node": {unmarked, func(t *testing.T, h *harness) func() error {
			n, err := h.s.SaveManualNode(node("n", marked))
			must(t, err)
			return func() error { return h.s.DeleteManualNode(n.ID) }
		}},
		"chain": {nil, func(t *testing.T, h *harness) func() error {
			_, err := h.s.SaveManualNode(node("n", "192.0.2.8"))
			must(t, err)
			return func() error {
				_, err := h.s.SetProxyChains([]model.ProxyChain{{Name: marked, Hops: []string{"n", "a"}, Enabled: true}})
				return err
			}
		}},
		"rule": {nil, func(t *testing.T, h *harness) func() error {
			return func() error {
				_, err := h.s.SaveCustomRule(model.CustomRule{Type: "DOMAIN", Payload: marked, Target: "DIRECT"})
				return err
			}
		}},
		"settings": {func(config string) bool { return !strings.Contains(config, "unified-delay: true") }, func(t *testing.T, h *harness) func() error {
			return func() error {
				return EditSettings(h.s, func(s *model.Settings) { s.Advanced.UnifiedDelay, s.MixedPort = false, 17999 })
			}
		}},
	}
}

// Who asks for a change that takes another TUN, with which the core does not
// start, gets an error and has nothing changed, as when the core refuses a
// reload. The next change is a reload again.
func TestOtherTUNDoesNotStart(t *testing.T) {
	for name, c := range refusedChanges() {
		if c.bad == nil {
			c.bad = isMarked
		}
		for _, down := range []bool{false, true} {
			t.Run(name+map[bool]string{true: ", nor does the one before"}[down], func(t *testing.T) {
				h, x := lastRun(t)
				change := c.prepare(t, h)
				must(t, h.s.SetMode(model.ModeGlobal)) // told the core alone
				was, runs := storedOf(h), string(x.kept)
				h.s.TakeNotices()
				x.refuse(c.bad, down)
				starts, reloads := mgrStarts(h), h.ctrl.reloads
				err := change()
				if err == nil || !strings.Contains(err.Error(), "no such cipher") {
					t.Errorf("err = %v", err)
				}
				if n, m := mgrStarts(h)-starts, h.ctrl.reloads-reloads; n != 2 || m != 0 {
					t.Errorf("%d starts, %d reloads", n, m)
				}
				if now, was := fmt.Sprintf("%+v", storedOf(h)), fmt.Sprintf("%+v", was); now != was {
					t.Errorf("stored\n%s\nwas\n%s", now, was)
				}
				if now, _ := os.ReadFile(h.s.runtime); string(now) != runs {
					t.Error("runtime.yaml is not what it was")
				}
				said := err.Error()
				ns := h.s.TakeNotices()
				for _, n := range ns {
					said += n.Title + n.Detail
				}
				if len(ns) > 1 || len(ns) == 1 && ns[0].Event != EvSubInvalid {
					t.Errorf("notices %+v", ns)
				}
				if strings.Contains(said, "仍在使用") == down {
					t.Errorf("said %q", said)
				}
				if down {
					if st := h.s.Status(); st.Core != model.CoreError || st.CoreError == "" {
						t.Errorf("Status %v %q", st.Core, st.CoreError)
					}
					return
				}
				x.matches(t)
				for _, payload := range []string{"a.example", "b.example"} {
					starts, reloads = mgrStarts(h), h.ctrl.reloads
					_, err = h.s.SaveCustomRule(model.CustomRule{Type: "DOMAIN", Payload: payload, Target: "DIRECT"})
					if n, m := mgrStarts(h)-starts, h.ctrl.reloads-reloads; err != nil || n != 0 || m != 1 {
						t.Errorf("a rule after it: %v, %d starts, %d reloads", err, n, m)
					}
				}
				// It may be tried again: this time there is nothing wrong with it.
				x.h.mgr.mu.Lock()
				x.h.mgr.startFn = func(spec core.Spec) error { return x.hand(spec.Config) }
				x.h.mgr.mu.Unlock()
				starts = mgrStarts(h)
				if err := change(); err != nil || mgrStarts(h)-starts != 1 {
					t.Errorf("again: %v, %d starts", err, mgrStarts(h)-starts)
				}
			})
		}
	}
}

// What Lanflow updates by itself comes again and again: the content that the
// VPN did not start with does not break the connection each time.
func TestUpdateRefusedOnce(t *testing.T) {
	h, x := lastRun(t)
	sub, path := fileSub(t, h)
	must(t, os.WriteFile(path, []byte(strings.ReplaceAll(adoptSub, "192.0.2.1", marked)), 0o600))
	x.refuse(isMarked, false)
	for i, c := range []struct {
		by     subAsker
		starts int
	}{{forLanflow, 2}, {forLanflow, 0}, {forUser, 2}} {
		starts := mgrStarts(h)
		if _, err := h.s.updateSubClaimed(sub.ID, c.by); err == nil || mgrStarts(h)-starts != c.starts {
			t.Errorf("update %d: %v, %d starts", i, err, mgrStarts(h)-starts)
		}
	}
	must(t, os.WriteFile(path, []byte(strings.ReplaceAll(adoptSub, "192.0.2.1", "192.0.2.5")), 0o600))
	if _, err := h.s.updateSubClaimed(sub.ID, forLanflow); err != nil {
		t.Error(err)
	}
}

// A config that is stored and does not start stays stored: the VPN is not
// broken over it again as the app opens. What the user changes may put it
// right, and is tried.
func TestFoundVPNOtherTUNDoesNotStart(t *testing.T) {
	h, x := lastRun(t)
	x.disconnect(t)
	_, err := h.s.SaveOverrideEntry(model.Override{Name: "o", Text: "hosts: {" + marked + ": 192.0.2.7}\n", Enabled: true, Global: true})
	must(t, err)
	must(t, h.s.SetMode(model.ModeGlobal))
	x.fromSettings(t)
	x.refuse(isMarked, false)
	rolledBack := func() {
		t.Helper()
		if ns := h.s.TakeNotices(); len(ns) != 1 || ns[0].Event != EvRollback {
			t.Errorf("notices %+v", ns)
		}
		if isMarked(string(x.kept)) || !h.s.running() {
			t.Errorf("running %v", h.s.running())
		}
	}
	if got := x.open(t)(); got.starts != 2 || got.reloads != 0 {
		t.Errorf("%+v", got)
	}
	rolledBack()
	x.matches(t)
	for range 2 {
		starts := mgrStarts(h)
		if _, err := h.s.SaveCustomRule(model.CustomRule{Type: "DOMAIN", Payload: "a.example", Target: "DIRECT"}); err == nil || mgrStarts(h)-starts != 2 {
			t.Errorf("a rule after it: %v, %d starts", err, mgrStarts(h)-starts)
		}
		if ns := h.s.TakeNotices(); len(ns) != 0 {
			t.Errorf("notices %+v", ns)
		}
		x.matches(t)
		if got := x.open(t)(); got.starts != 0 || got.reloads != 0 {
			t.Errorf("opened again: %+v", got)
		}
		rolledBack()
	}
	starts := mgrStarts(h)
	must(t, h.s.StartCore()) // the user asks for it
	if n := mgrStarts(h) - starts; n != 2 {
		t.Errorf("%d starts", n)
	}
	rolledBack()
	h.mgr.mu.Lock()
	h.mgr.startFn = func(spec core.Spec) error { return x.hand(spec.Config) }
	h.mgr.mu.Unlock()
	must(t, h.s.StartCore())
	if _, refused := h.s.refusedBefore(x.kept); refused || !isMarked(string(x.kept)) {
		t.Errorf("still marked: %v", h.s.refusedConfigs())
	}
}

// Whatever is known of a config, the app that opens loads it where that breaks
// no connection.
func TestFoundVPNRefusedSameTUN(t *testing.T) {
	h, x := lastRun(t)
	x.disconnect(t)
	_, err := h.s.SaveCustomRule(model.CustomRule{Type: "DOMAIN", Payload: "a.example", Target: "DIRECT"})
	must(t, err)
	x.failing(errors.New("the system did not answer"))
	must(t, h.s.StartCore())
	if len(h.s.refusedConfigs()) != 1 {
		t.Fatalf("kept %v", h.s.refusedConfigs())
	}
	if got := x.open(t)(); got.starts != 0 || got.reloads != 1 {
		t.Errorf("%+v", got)
	}
	if ns := newNotices(h); len(ns) != 0 || !strings.Contains(string(x.kept), "a.example") || len(h.s.refusedConfigs()) != 0 {
		t.Errorf("notices %+v, kept %v", ns, h.s.refusedConfigs())
	}
}

// Where the core does not take the config on the connection it has, the one that
// did not start before is not started again.
func TestFoundVPNRefusedReload(t *testing.T) {
	for name, fail := range map[string]func(h *harness, x *extension){
		"the core goes away": func(h *harness, x *extension) {
			load := h.ctrl.reloadFn
			h.ctrl.hook(func(f *fakeCtrl) {
				f.reloadFn = func(path string) error {
					if data, _ := os.ReadFile(path); isMarked(string(data)) {
						_ = x.hand(path + ".bak") // the extension is handed that again
						return errors.New("EOF")
					}
					return load(path)
				}
			})
		},
		"it is not handed over": func(_ *harness, x *extension) {
			x.staged = func(config string) error {
				if isMarked(config) {
					return errors.New("not an IPv4 range")
				}
				return nil
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			h, x := lastRun(t)
			x.disconnect(t)
			cur, _ := h.store.Current()
			must(t, h.store.SetContent(cur.ID, markedSub))
			x.refuse(isMarked, false)
			x.other = nil
			fail(h, x)
			must(t, h.s.StartCore())
			for i := range 2 {
				if got := x.open(t)(); got.starts != 0 || !h.s.running() {
					t.Errorf("open %d: %+v, running %v", i, got, h.s.running())
				}
				if ns := newNotices(h); len(ns) != 1 || ns[0].Event != EvRollback || !strings.Contains(ns[0].Raw, "no such cipher") {
					t.Errorf("open %d: notices %+v", i, ns)
				}
			}
		})
	}
}

// The notice about the config before goes once that is the one of now.
func TestFoundVPNRightAgain(t *testing.T) {
	h, x := lastRun(t)
	x.disconnect(t)
	r, err := h.s.SaveCustomRule(model.CustomRule{Type: "DOMAIN", Payload: "a.example", Target: "DIRECT"})
	must(t, err)
	x.failing(errors.New("the system did not answer"))
	must(t, h.s.StartCore())
	before := newNotices(h)
	if len(before) != 1 || before[0].Event != EvRollback {
		t.Fatalf("notices %+v", before)
	}
	x.disconnect(t)
	must(t, h.s.DeleteCustomRule(r.ID))
	x.fromSettings(t)
	if got := x.openWith(t, func() { h.s.resumeNotices(before) })(); got != (opened{}) {
		t.Errorf("%+v", got)
	}
	withdrawn(t, h, EvRollback)
}

// A VPN that cannot be taken over is started again: the user is told when it is
// down after that, and not when they turned to another one, nor while it is up
// still (TestDeafVPN).
func TestFoundVPNNotTakenOver(t *testing.T) {
	for name, c := range map[string]struct {
		start func(x *extension) error
		held  bool // the port, by another program: the VPN is stopped for it all the same
		want  int
	}{
		"down":        {func(x *extension) error { x.turn("disconnected"); return errors.New("no such cipher") }, false, 1},
		"port held":   {nil, true, 1},
		"another VPN": {func(x *extension) error { x.turn("disconnected"); return core.ErrVPNMissing }, false, 0},
	} {
		t.Run(name, func(t *testing.T) {
			h, x := lastRun(t)
			h.mgr.mu.Lock()
			h.mgr.adoptFn = func() error { return errors.New("the core does not answer") }
			if c.start != nil {
				h.mgr.startFn = func(core.Spec) error { return c.start(x) }
			}
			h.mgr.mu.Unlock()
			if c.held {
				h.s.d.portInUse, h.s.d.waitPortFree = func(int, bool) bool { return true }, nil
			}
			x.open(t)
			ns := newNotices(h)
			if h.s.running() || len(ns) != c.want || c.want == 1 && ns[0].Event != EvVPNDown {
				t.Errorf("running %v, notices %+v", h.s.running(), ns)
			}
		})
	}
}

// The app that opens does not tell again what the one before told.
func TestFoundVPNRefusedToldOnce(t *testing.T) {
	for name, log := range map[string]string{"the reason": "", "with the log": "，最近日志：\nlevel=error msg=\"x\""} {
		t.Run(name, func(t *testing.T) {
			h, x := stuck(t)
			h.mgr.mu.Lock()
			h.mgr.startFn = func(spec core.Spec) error {
				if data, _ := os.ReadFile(spec.Config); isMarked(string(data)) {
					return errors.New("Mihomo 内核意外退出（exit status 1）" + log)
				}
				return x.hand(spec.Config)
			}
			h.mgr.mu.Unlock()
			must(t, h.s.StartCore())
			before := newNotices(h)
			if len(before) != 1 || before[0].Event != EvRollback {
				t.Fatalf("notices %+v", before)
			}
			x.openWith(t, func() { h.s.resumeNotices(before) })
			if n, ok := h.s.standing(EvRollback); !ok || n.Case != before[0].Case {
				t.Errorf("stands %v, case %s after %s", ok, n.Case, before[0].Case)
			}
			if ns := newNotices(h); len(ns) != 0 {
				t.Errorf("told again %+v", ns)
			}
		})
	}
}

// stuck is a phone whose VPN runs the config before, for it did not start with
// what is stored, which needs another TUN.
func stuck(t *testing.T) (*harness, *extension) {
	t.Helper()
	h, x := lastRun(t)
	x.open(t) // each run has a port of its own for the probes
	x.disconnect(t)
	x.open(t)
	must(t, EditSettings(h.s, func(s *model.Settings) { s.Advanced.TUNRouteExcludeAddress = []string{"192.0.2.0/24"} }))
	cur, _ := h.store.Current()
	must(t, h.store.SetContent(cur.ID, []byte(strings.ReplaceAll(adoptSub, "192.0.2.1", marked))))
	x.refuse(isMarked, false)
	x.other = nil
	must(t, h.s.StartCore())
	if !h.s.running() || isMarked(string(x.kept)) {
		t.Fatal("it did not fall back")
	}
	h.s.TakeNotices()
	return h, x
}

// What the user turns to is tried, whatever did not start before it, and with
// whatever TUN: a good subscription always gets in.
func TestGoodSubscriptionAfterRefused(t *testing.T) {
	for name, use := range map[string]func(t *testing.T, h *harness) error{
		"use": func(t *testing.T, h *harness) error {
			sub, err := h.store.Put(model.Subscription{Name: "good", Source: "file"})
			must(t, err)
			must(t, h.store.SetContent(sub.ID, []byte(adoptSub)))
			return h.s.UseSubscription(sub.ID)
		},
		"import": func(t *testing.T, h *harness) error {
			path := filepath.Join(t.TempDir(), "good.yaml")
			must(t, os.WriteFile(path, []byte(adoptSub), 0o600))
			_, err := h.s.ImportSubscriptionFile(path, true)
			return err
		},
		"right the content": func(t *testing.T, h *harness) error {
			o := model.Override{Name: "o", Text: "proxies: [{name: a, type: ss, server: 192.0.2.1, port: 1, cipher: aes-128-gcm, password: x}]\n", Enabled: true, Global: true}
			_, err := h.s.SaveOverrideEntry(o)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			h, x := stuck(t)
			starts := mgrStarts(h)
			if err := use(t, h); err != nil || mgrStarts(h)-starts != 1 {
				t.Errorf("%v, %d starts", err, mgrStarts(h)-starts)
			}
			x.matches(t)
			for _, n := range h.s.TakeNotices() { // that of the start before is withdrawn
				if !n.Resolved {
					t.Errorf("notice %+v", n)
				}
			}
		})
	}
	// Nothing was wrong with it: the start failed for once.
	t.Run("the same config", func(t *testing.T) {
		h, x := stuck(t)
		x.h.mgr.mu.Lock()
		x.h.mgr.startFn = func(spec core.Spec) error { return x.hand(spec.Config) }
		x.h.mgr.mu.Unlock()
		path := filepath.Join(t.TempDir(), "same.yaml")
		must(t, os.WriteFile(path, []byte(strings.ReplaceAll(adoptSub, "192.0.2.1", marked)), 0o600))
		if _, err := h.s.ImportSubscriptionFile(path, true); err != nil || h.s.refusedConfigs() != nil {
			t.Errorf("%v, still marked %v", err, h.s.refusedConfigs())
		}
	})
}

// The app that opens next has another port for its probes: it is the same
// config for all that.
func TestFoundVPNRefusedPort(t *testing.T) {
	h, x := stuck(t)
	for i := range 2 {
		if got := x.open(t)(); got.starts != 0 || got.reloads != 0 {
			t.Errorf("open %d: %+v", i, got)
		}
		if ns := h.s.TakeNotices(); len(ns) != 1 || ns[0].Event != EvRollback || !strings.Contains(ns[0].Raw, "no such cipher") {
			t.Errorf("open %d: notices %+v", i, ns)
		}
	}
}

// A lanflow.yaml of another device comes again until it loads: the VPN is
// broken over it once, and again when it says something else. For the user it is
// tried each time.
func TestSyncRefusedOnce(t *testing.T) {
	t.Run("with settings", func(t *testing.T) { testSyncRefusedOnce(t, true) })
	t.Run("rules alone", func(t *testing.T) { testSyncRefusedOnce(t, false) })
}

// syncing has h sync its config with the folder it returns.
func syncing(t *testing.T, h *harness) string {
	t.Helper()
	h.s.cs.paused.Store(true)
	h.s.cs.secrets = newFakeSecrets()
	h.s.cs.debounce = time.Nanosecond
	h.s.cs.home = t.TempDir()
	dir := t.TempDir()
	must(t, h.s.SetConfigSync(model.SyncFolder, dir, ""))
	sealSync(t, h)
	return dir
}

func testSyncRefusedOnce(t *testing.T, settings bool) {
	h, x := lastRun(t)
	dir := syncing(t, h)
	write := func(rules ...string) {
		writeSigned(t, h, dir, func(d *syncfile.Doc) {
			if settings {
				d.Settings.Advanced.TUNRouteExcludeAddress = []string{"192.0.2.0/24"}
			}
			d.CustomRules = nil
			for _, r := range rules {
				d.CustomRules = append(d.CustomRules, syncfile.Rule{Type: "DOMAIN", Payload: r, Target: "DIRECT"})
			}
		})
	}
	x.refuse(isMarked, false)
	if settings {
		x.other = nil
	}
	was := ""
	try := func(what string, want int) {
		t.Helper()
		starts := mgrStarts(h)
		retryNow(h)
		step(h)
		says := strings.TrimPrefix(h.s.ConfigSyncStatus().Error, "settings：") // the mode, below, is one of them
		if n := mgrStarts(h) - starts; n != want || !strings.Contains(says, "no such cipher") || was != "" && says != was {
			t.Errorf("%s: %d starts, says %q", what, n, says)
		}
		was = says
		if len(h.s.CustomRules()) != 0 || len(h.s.Settings().Advanced.TUNRouteExcludeAddress) != 0 {
			t.Errorf("%s: something is left of it", what)
		}
		x.matches(t)
	}
	write(marked)
	try("first", 2)
	try("again", 0)
	must(t, h.s.SetMode(model.ModeGlobal)) // told the core alone
	try("in another mode", 0)
	must(t, h.s.SetMode(model.ModeRule)) // changed here too, another version or the passphrase would have the user asked
	write(marked, "b.example")
	try("changed", 2)
	try("changed, again", 0)
	for what, load := range map[string]func() error{
		"the file":       func() error { _, err := h.s.ApplyConfigFile("", false); return err },
		"the passphrase": func() error { return h.s.UnlockSync(sealPass) },
	} {
		starts := mgrStarts(h)
		if err := load(); err == nil || mgrStarts(h)-starts != 2 {
			t.Errorf("by the user, %s: %v, %d starts", what, err, mgrStarts(h)-starts)
		}
	}
	write("b.example")
	starts := mgrStarts(h)
	step(h)
	if n := mgrStarts(h) - starts; settings != (n == 1) || len(h.s.CustomRules()) != 1 || h.s.ConfigSyncStatus().Error != "" {
		t.Errorf("right at last: %d starts, %q", n, h.s.ConfigSyncStatus().Error)
	}
}

// Only the config that did not start where another one did is kept from what
// Lanflow does by itself.
func TestNotRefused(t *testing.T) {
	broken := errors.New("the system did not answer")
	for name, c := range map[string]struct {
		fail   func(t *testing.T, h *harness, x *extension)
		starts int
	}{
		"nor does the one before": {func(_ *testing.T, _ *harness, x *extension) { x.failing(broken, broken) }, 2},
		"another VPN meanwhile":   {func(_ *testing.T, _ *harness, x *extension) { x.failing(broken, core.ErrVPNMissing) }, 2},
		"none before": {func(t *testing.T, h *harness, x *extension) {
			x.failing(broken)
			h.core.mu.Lock()
			h.core.validateFn = func(context.Context) error {
				_ = os.Remove(h.s.runtime) // no backup is made of it
				_ = os.Remove(h.s.runtime + ".bak")
				return nil
			}
			h.core.mu.Unlock()
		}, 1},
		"the port is held": {func(_ *testing.T, h *harness, _ *extension) {
			h.s.d.portInUse, h.s.d.waitPortFree = func(int, bool) bool { return true }, nil
		}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			h, x := lastRun(t)
			x.other = isMarked
			sub, path := fileSub(t, h)
			must(t, os.WriteFile(path, markedSub, 0o600))
			inUse := h.s.d.portInUse
			c.fail(t, h, x)
			starts := mgrStarts(h)
			if _, err := h.s.updateSubClaimed(sub.ID, forLanflow); err == nil || h.s.running() || mgrStarts(h)-starts != c.starts {
				t.Fatalf("%v, running %v, %d starts", err, h.s.running(), mgrStarts(h)-starts)
			}
			if list := h.s.refusedConfigs(); len(list) != 0 {
				t.Errorf("kept %v", list)
			}
			h.core.mu.Lock()
			h.core.validateFn = nil
			h.core.mu.Unlock()
			h.s.d.portInUse = inUse
			must(t, h.s.StartCore())
			if _, err := h.s.updateSubClaimed(sub.ID, forLanflow); err != nil || !isMarked(string(x.kept)) {
				t.Errorf("the next update: %v", err)
			}
		})
	}
}

// The first try of a start fails for once, and the config before is the same
// one: nothing is refused, and it is not said that another one is in use.
func TestSameConfigStarts(t *testing.T) {
	h, x := lastRun(t)
	x.other = isMarked
	home, _ := h.store.Current()
	must(t, h.store.SetContent(home.ID, markedSub))
	must(t, h.s.StartCore())
	office, err := h.store.Put(model.Subscription{Name: "office", Source: "file"})
	must(t, err)
	must(t, h.store.SetContent(office.ID, []byte(adoptSub)))
	h.s.TakeNotices()
	for what, change := range map[string]func(){
		"nothing":      func() {},
		"another port": func() { must(t, EditSettings(h.s, func(s *model.Settings) { s.MixedPort = 17999 })) },
	} {
		x.disconnect(t)
		change()
		before := errors.New("before") // it runs after all, and nothing says otherwise
		h.s.opMu.Lock()
		h.s.noteRuns(nil, x.kept, before)
		h.s.opMu.Unlock()
		h.s.Raise(rolledBack(before, ""))
		h.s.TakeNotices()
		x.failing(errors.New("the system did not answer"))
		starts := mgrStarts(h)
		must(t, h.s.StartCore())
		if n := mgrStarts(h) - starts; n != 2 {
			t.Errorf("%s: %d starts", what, n)
		}
		if ns := newNotices(h); len(ns) != 0 || len(h.s.refusedConfigs()) != 0 {
			t.Errorf("%s: notices %+v, kept %v", what, ns, h.s.refusedConfigs())
		}
		if _, ok := h.s.standing(EvRollback); ok {
			t.Errorf("%s: it still says that the config before runs", what)
		}
		x.matches(t)
	}
	for _, id := range []string{office.ID, home.ID} { // there and back, by a rule
		if _, err := h.s.useSubscription(id, forRule); err != nil {
			t.Error(err)
		}
	}

	// Another one is said to be in use, and the one that runs is not kept.
	h.s.opMu.Lock()
	h.s.noteRuns(nil, x.kept, errors.New("before"))
	h.s.opMu.Unlock()
	must(t, h.store.SetContent(home.ID, []byte(adoptSub)))
	x.failing(errors.New("the system did not answer"))
	must(t, h.s.StartCore())
	_, runs := h.s.refusedBefore(x.kept)
	if ns := newNotices(h); len(ns) != 1 || ns[0].Event != EvRollback || !isMarked(string(x.kept)) || runs || len(h.s.refusedConfigs()) != 1 {
		t.Errorf("notices %+v, the one that runs is kept %v of %v", ns, runs, h.s.refusedConfigs())
	}
}

// unstoppable is a core that does not say in time that it has stopped.
type unstoppable struct{ *fakeMgr }

func (m unstoppable) Stop(ctx context.Context) error {
	return errors.Join(m.fakeMgr.Stop(ctx), context.DeadlineExceeded)
}

// The VPN that is down after a change nobody asked for is told in the system.
func TestDownByItself(t *testing.T) {
	downs := func(ns []Notice) (n int) {
		for _, one := range ns {
			if one.Event == EvVPNDown && one.System && one.Raw != "" {
				n++
			}
		}
		return n
	}
	for name, update := range map[string]struct {
		do   func(t *testing.T, h *harness, x *extension)
		want int
	}{
		"neither starts": {func(_ *testing.T, _ *harness, x *extension) { x.refuse(isMarked, true) }, 1},
		"the port is held": {func(_ *testing.T, h *harness, _ *extension) {
			h.s.d.portInUse, h.s.d.waitPortFree = func(int, bool) bool { return true }, nil
		}, 1},
		"the one before starts": {func(_ *testing.T, _ *harness, x *extension) { x.refuse(isMarked, false) }, 0},
		"another VPN":           {func(_ *testing.T, _ *harness, x *extension) { x.failing(core.ErrVPNMissing) }, 0},
	} {
		t.Run(name, func(t *testing.T) {
			h, x := lastRun(t)
			x.other = isMarked
			sub, path := fileSub(t, h)
			must(t, os.WriteFile(path, markedSub, 0o600))
			update.do(t, h, x)
			h.s.TakeNotices()
			_, _ = h.s.updateSubClaimed(sub.ID, forLanflow)
			if ns := newNotices(h); downs(ns) != update.want {
				t.Errorf("notices %+v", ns)
			}
		})
	}
	t.Run("stopped by the user", func(t *testing.T) {
		h, x := lastRun(t)
		x.other = isMarked
		sub, path := fileSub(t, h)
		must(t, os.WriteFile(path, markedSub, 0o600))
		h.s.TakeNotices()
		stopped := make(chan error, 1)
		h.mgr.mu.Lock()
		h.mgr.startFn = func(core.Spec) error {
			if h.s.stopping.Load() == 0 {
				go func() { stopped <- h.s.StopCore() }()
				waitFor(func() bool { return h.s.stopping.Load() > 0 })
			}
			return errors.New("cancelled")
		}
		h.mgr.mu.Unlock()
		_, _ = h.s.updateSubClaimed(sub.ID, forLanflow)
		must(t, result(t, stopped))
		if ns := newNotices(h); downs(ns) != 0 {
			t.Errorf("notices %+v", ns)
		}
	})
	for up, want := range map[bool]int{true: 0, false: 1} { // what the system says of it
		t.Run(fmt.Sprintf("not stopped, up %v", up), func(t *testing.T) {
			h, x := lastRun(t)
			x.other = isMarked
			sub, path := fileSub(t, h)
			must(t, os.WriteFile(path, markedSub, 0o600))
			if !up {
				x.turn("disconnected")
			}
			mgr := h.s.d.mgr
			h.s.d.mgr = unstoppable{h.mgr}
			h.s.TakeNotices()
			_, _ = h.s.updateSubClaimed(sub.ID, forLanflow)
			if ns := newNotices(h); downs(ns) != want || !strings.Contains(h.s.Status().CoreError, "停止内核失败") {
				t.Errorf("notices %+v, %q", ns, h.s.Status().CoreError)
			}
			h.s.opMu.Lock()
			h.s.d.mgr = mgr
			h.s.opMu.Unlock()
		})
		t.Run(fmt.Sprintf("not stopped for a rule, up %v", up), func(t *testing.T) {
			h, x := lastRun(t)
			x.other = isMarked
			sub, err := h.store.Put(model.Subscription{Name: "b", Source: "file"})
			must(t, err)
			must(t, h.store.SetContent(sub.ID, markedSub))
			h.s.background.Store(true) // else a start looks at the network by itself, and finds none
			h.s.applyWiFi("home")
			must(t, h.s.updateSettings(func(set *model.Settings) { set.SSIDDefaultSub = sub.ID }))
			if !up {
				x.turn("disconnected")
			}
			mgr := h.s.d.mgr
			h.s.d.mgr = unstoppable{h.mgr}
			h.s.TakeNotices()
			h.s.applyWiFi("office")
			detail := map[bool]string{true: "VPN 没有及时停止。", false: "VPN 已断开"}[up]
			if ns := newNotices(h); len(ns) != 1 || ns[0].Event != EvWiFiFailed || ns[0].Detail != detail {
				t.Errorf("notices %+v", ns)
			}
			h.s.opMu.Lock()
			h.s.d.mgr = mgr
			h.s.opMu.Unlock()
		})
	}
	t.Run("sync", func(t *testing.T) {
		h, x := lastRun(t)
		dir := syncing(t, h)
		x.refuse(isMarked, true)
		writeSigned(t, h, dir, func(d *syncfile.Doc) {
			d.CustomRules = []syncfile.Rule{{Type: "DOMAIN", Payload: marked, Target: "DIRECT"}}
		})
		h.s.TakeNotices()
		step(h)
		ns := newNotices(h)
		if i := slices.IndexFunc(ns, func(n Notice) bool { return n.Event == EvSyncRefused }); downs(ns) != 1 || i < 0 || ns[i].Detail != "VPN 已断开" {
			t.Errorf("notices %+v", ns)
		}
	})
	t.Run("the app opens", func(t *testing.T) {
		h, x := lastRun(t)
		x.disconnect(t)
		must(t, EditSettings(h.s, func(s *model.Settings) { s.Advanced.TUNRouteExcludeAddress = []string{"192.0.2.0/24"} }))
		x.fromSettings(t)
		x.refuse(isMarked, true)
		x.open(t)
		if ns := newNotices(h); downs(ns) != 1 {
			t.Errorf("notices %+v", ns)
		}
	})
}

// A config is kept once, the latest ones are, and none that runs.
func TestRefusedConfigs(t *testing.T) {
	h, x := lastRun(t)
	kept := func() (n int) { return len(h.s.refusedConfigs()) }
	note := func(config []byte, why string) {
		h.s.opMu.Lock()
		defer h.s.opMu.Unlock()
		h.s.noteRuns(nil, config, errors.New(why))
	}
	_, err := h.s.SaveCustomRule(model.CustomRule{Type: "DOMAIN", Payload: "a.example", Target: "DIRECT"})
	must(t, err)
	withRule := x.kept
	must(t, h.s.DeleteCustomRule(h.s.CustomRules()[0].ID))
	note(withRule, "one")
	note(withRule, "two")
	if why, _ := h.s.refusedBefore(withRule); why != "two" || kept() != 1 {
		t.Errorf("%q, %d kept", why, kept())
	}
	_, err = h.s.SaveCustomRule(model.CustomRule{Type: "DOMAIN", Payload: "a.example", Target: "DIRECT"})
	must(t, err)
	if kept() != 0 {
		t.Error("kept although it was loaded")
	}
	note(x.kept, "one")
	if got := x.open(t)(); got.starts != 0 || kept() != 0 {
		t.Errorf("%+v, %d kept although it runs", got, kept())
	}
	// Nor one that ran, though the app that opens loads another.
	x.disconnect(t)
	_, err = h.s.SaveCustomRule(model.CustomRule{Type: "DOMAIN", Payload: "b.example", Target: "DIRECT"})
	must(t, err)
	x.fromSettings(t)
	note(x.kept, "one")
	if got := x.open(t)(); got.reloads != 1 || kept() != 0 {
		t.Errorf("%+v, %d kept although it ran", got, kept())
	}
	for i := range keptRefused + 3 {
		note(fmt.Appendf(nil, "a: %d\n", i), "")
	}
	_, first := h.s.refusedBefore([]byte("a: 0\n"))
	_, last := h.s.refusedBefore(fmt.Appendf(nil, "a: %d\n", keptRefused+2))
	if kept() != keptRefused || first || !last {
		t.Errorf("%d kept, the first %v, the last %v", kept(), first, last)
	}
}

func TestConfigContent(t *testing.T) {
	const config = "mode: rule\nauthentication: [%s, 'u:p']\nlisteners: [{name: lanflow-probe, port: %d}, {name: x, port: 7}]\nrules: [%s]\n"
	is := configContent(fmt.Appendf(nil, config, lockedAuthUser+"1", 41000, "'MATCH,G'"))
	for _, c := range []struct {
		other string
		same  bool
	}{
		{fmt.Sprintf(config, lockedAuthUser+"2", 41001, "'MATCH,G'"), true},
		{fmt.Sprintf(strings.Replace(config, "mode: rule", "mode: global", 1), lockedAuthUser+"1", 41000, "'MATCH,G'"), true},
		{fmt.Sprintf(config, "'a:b'", 41000, "'MATCH,G'"), false},
		{fmt.Sprintf(config, lockedAuthUser+"1", 41000, "'MATCH,DIRECT'"), false},
		{fmt.Sprintf(strings.Replace(config, "port: 7", "port: 8", 1), lockedAuthUser+"1", 41000, "'MATCH,G'"), false},
	} {
		if got := configContent([]byte(c.other)) == is; got != c.same {
			t.Errorf("%s: same %v", c.other, got)
		}
	}
}

// The user who stops the VPN elsewhere while a change is on its way has it
// stopped, whenever that comes.
func TestStoppedDuringOtherTUN(t *testing.T) {
	change := func(h *harness) error { return overrideTUN(h) }
	for _, when := range []string{"composing", "composing, for another VPN", "closing connections"} {
		t.Run(when, func(t *testing.T) {
			h, x := lastRun(t, func() { onAndroid = func() bool { return true } }) // put back by phoneHarness
			stop := func() error {
				setMgrRunning(h, false) // before it reports the exit
				x.turn("disconnected")
				if when == "composing, for another VPN" {
					x.p.Set(perm.VPN, perm.NotAsked)
				}
				return nil
			}
			if when != "closing connections" {
				h.core.mu.Lock()
				h.core.validateFn = func(context.Context) error { return stop() }
				h.core.mu.Unlock()
			} else {
				h.ctrl.hook(func(f *fakeCtrl) { f.closeAllFn = stop })
			}
			starts := mgrStarts(h)
			must(t, change(h))
			h.s.handleCrash(core.ErrUserStop) // which waited for opMu
			if n := mgrStarts(h) - starts; n != 0 || h.s.Status().Core != model.CoreStopped {
				t.Errorf("%d starts, core %v", n, h.s.Status().Core)
			}
		})
	}
	t.Run("between the two", func(t *testing.T) {
		h, _ := lastRun(t)
		stopped := make(chan error, 1)
		n := 0
		h.core.mu.Lock()
		h.core.validateFn = func(context.Context) error {
			if n++; n == 2 { // the VPN is down, and about to start
				go func() { stopped <- h.s.StopCore() }()
				waitFor(func() bool { return h.s.stopping.Load() > 0 })
			}
			return nil
		}
		h.core.mu.Unlock()
		starts := mgrStarts(h)
		must(t, change(h))
		must(t, result(t, stopped))
		if n := mgrStarts(h) - starts; n != 0 || h.s.Status().Core != model.CoreStopped {
			t.Errorf("%d starts, core %v", n, h.s.Status().Core)
		}
	})
}

// What came with a data bundle stays, for the other side has it: it is only not
// tried again.
func TestDataBundleOtherTUNDoesNotStart(t *testing.T) {
	h, x := lastRun(t)
	x.refuse(isMarked, false)
	cur, _ := h.store.Current()
	must(t, h.store.SetContent(cur.ID, []byte(strings.ReplaceAll(adoptSub, "192.0.2.1", marked))))
	a := h.s.newApplier(nil, nil)
	a.ops, a.touch[cur.ID] = []dataLocalOp{{id: cur.ID}}, true
	starts := mgrStarts(h)
	h.s.opMu.Lock()
	a.afterLocal(true)
	h.s.opMu.Unlock()
	if n := mgrStarts(h) - starts; n != 2 || len(a.res.Errors) != 1 {
		t.Errorf("%d starts, %q", n, a.res.Errors)
	}
	// The next one brings the same.
	why := a.res.Errors[0]
	a.res.Errors = nil
	starts = mgrStarts(h)
	h.s.opMu.Lock()
	a.afterLocal(true)
	h.s.opMu.Unlock()
	if n := mgrStarts(h) - starts; n != 0 || !slices.Equal(a.res.Errors, []string{why}) {
		t.Errorf("again: %d starts, %q", n, a.res.Errors)
	}
	must(t, h.store.SetContent(cur.ID, []byte(adoptSub)))
	if _, err := h.s.SaveCustomRule(model.CustomRule{Type: "DOMAIN", Payload: "a.example", Target: "DIRECT"}); err != nil || mgrStarts(h) != starts {
		t.Errorf("once it is right: %v, %d starts", err, mgrStarts(h)-starts)
	}
}

// bundled is two devices that sync their data, of which b is a phone whose VPN
// is up; change is a change on a, for the bundle.
func bundled(t *testing.T) (b *harness, x *extension, change func(edit func(sa *profile.Store) error)) {
	t.Helper()
	asPhone(t)
	a, b, _, sa, sb := syncedPair(t)
	x = extend(b, onPhoneSystem(b, perm.Allowed))
	must(t, sb.SetContent(dataLocalID, []byte(adoptSub)))
	must(t, sb.SetCurrent(dataLocalID))
	must(t, b.s.StartCore())
	b.s.markDataDirty()
	dataStep(b)
	dataRecheck(a)
	dataStep(a)
	b.s.TakeNotices()
	return b, x, func(edit func(sa *profile.Store) error) {
		t.Helper()
		must(t, edit(sa))
		a.s.markDataDirty()
		dataStep(a)
	}
}

// toMarked is a change of the subscription in use.
func toMarked(sa *profile.Store) error { return sa.SetContent(dataLocalID, markedSub) }

// The notice about data that is stored but does not run stands until it does,
// and 重试 tries it.
func TestRetryDataNotLoaded(t *testing.T) {
	refused := errors.New("no such cipher")
	reload := func(h *harness, fn func(string) error) {
		h.ctrl.hook(func(f *fakeCtrl) { f.reloadFn = fn })
	}
	for name, c := range map[string]struct {
		refuse, accept func(h *harness, x *extension)
		tries          func(h *harness) int
		first, again   int // tries of one retry
	}{
		"another TUN": {
			func(_ *harness, x *extension) { x.refuse(isMarked, false) },
			func(_ *harness, x *extension) { x.works() },
			mgrStarts, 2, 1,
		},
		"a reload": {
			func(h *harness, _ *extension) { reload(h, func(string) error { return refused }) },
			func(h *harness, _ *extension) { reload(h, nil) },
			func(h *harness) (n int) { h.ctrl.hook(func(f *fakeCtrl) { n = f.reloads }); return n }, 1, 1,
		},
	} {
		t.Run(name, func(t *testing.T) {
			b, x, change := bundled(t)
			c.refuse(b, x)
			change(toMarked)
			dataStep(b)
			stands(t, b, EvSyncDataFailed)
			tries := c.tries(b)
			dataRecheck(b)
			dataStep(b)
			if _, ok := b.s.standing(EvSyncDataFailed); !ok || c.tries(b) != tries {
				t.Errorf("looked at again: stands %v, %d tries", ok, c.tries(b)-tries)
			}
			if err := b.s.RetryNotice(EvSyncDataFailed, ""); err == nil || !strings.Contains(err.Error(), "no such cipher") || !Told(err) {
				t.Errorf("retry: %v, told %v", err, Told(err))
			}
			stands(t, b, EvSyncDataFailed)
			if n := c.tries(b) - tries; n != c.first {
				t.Errorf("retry: %d tries", n)
			}
			c.accept(b, x)
			tries = c.tries(b)
			must(t, b.s.RetryNotice(EvSyncDataFailed, ""))
			withdrawn(t, b, EvSyncDataFailed)
			if n := c.tries(b) - tries; n != c.again {
				t.Errorf("once it is right: %d tries", n)
			}
			if now, _ := os.ReadFile(b.s.runtime); !isMarked(string(now)) {
				t.Error("it does not run what is stored")
			}
		})
	}
	t.Run("without a core", func(t *testing.T) {
		b, x, change := bundled(t)
		x.refuse(isMarked, false)
		change(toMarked)
		dataStep(b)
		x.disconnect(t)
		if err := b.s.RetryNotice(EvSyncDataFailed, ""); !errors.Is(err, errCoreNotRunning) || Told(err) {
			t.Errorf("%v, told %v", err, Told(err))
		}
		if _, ok := b.s.standing(EvSyncDataFailed); !ok {
			t.Error("withdrawn before it runs")
		}
		x.works()
		must(t, b.s.StartCore())
		dataRecheck(b)
		dataStep(b)
		withdrawn(t, b, EvSyncDataFailed)
	})
}

// Data that failed to sync for a reason of its own and is synced by now has
// nothing to do with a config that the core did not start with.
func TestDataSyncedBesideRefused(t *testing.T) {
	for name, look := range map[string]func(b *harness) error{
		"looked at again": func(b *harness) error { dataRecheck(b); dataStep(b); return nil },
		"retry":           func(b *harness) error { return b.s.RetryNotice(EvSyncDataFailed, "") },
	} {
		t.Run(name, func(t *testing.T) {
			b, x, change := bundled(t)
			x.disconnect(t)
			_, err := b.s.SaveCustomRule(model.CustomRule{Type: "DOMAIN", Payload: marked, Target: "DIRECT"})
			must(t, err)
			x.refuse(isMarked, false)
			must(t, b.s.StartCore())
			b.s.TakeNotices()
			b.s.dbs.failLocal = func(string, string) error { return errors.New("disk full") }
			change(func(sa *profile.Store) error { return sa.SetAggregateSpec(dataAggID, changedSpec()) }) // not in use
			dataStep(b)
			stands(t, b, EvSyncDataFailed)
			b.s.dbs.failLocal = nil
			starts := mgrStarts(b)
			if err := look(b); err != nil || mgrStarts(b) != starts {
				t.Errorf("%v, %d starts", err, mgrStarts(b)-starts)
			}
			withdrawn(t, b, EvSyncDataFailed)
		})
	}
}

// Down after data that came by itself, the user is told; the plan that they
// apply themselves is tried, whatever did not start before.
func TestDataBundleByUser(t *testing.T) {
	t.Run("by itself", func(t *testing.T) {
		b, x, change := bundled(t)
		x.refuse(isMarked, true)
		change(toMarked)
		dataStep(b)
		if ns := newNotices(b); !slices.ContainsFunc(ns, func(n Notice) bool { return n.Event == EvVPNDown }) {
			t.Errorf("notices %+v", ns)
		}
	})
	b, x, change := bundled(t)
	must(t, b.s.SetConfigSyncAuto(false))
	change(toMarked)
	x.refuse(isMarked, false)
	path := filepath.Join(t.TempDir(), "x.yaml")
	must(t, os.WriteFile(path, markedSub, 0o600))
	if _, err := b.s.ImportSubscriptionFile(path, true); err == nil || len(b.s.refusedConfigs()) != 1 {
		t.Fatalf("%v, kept %v", err, b.s.refusedConfigs())
	}
	starts := mgrStarts(b)
	res := mustApply(t, b, mustPlan(t, b), nil)
	if n := mgrStarts(b) - starts; n != 2 || len(res.Errors) != 1 {
		t.Errorf("%d starts, %q", n, res.Errors)
	}
}

// A rule for a Wi-Fi does not claim a subscription is in use when the VPN is
// down.
func TestWiFiRuleOtherTUNDoesNotStart(t *testing.T) {
	for down, want := range map[bool]string{false: "仍在使用「测试机场」。", true: "VPN 已断开"} {
		t.Run(want, func(t *testing.T) {
			h, x := lastRun(t)
			sub, err := h.store.Put(model.Subscription{Name: "b", Source: "file"})
			must(t, err)
			must(t, h.store.SetContent(sub.ID, []byte(strings.ReplaceAll(adoptSub, "192.0.2.1", marked))))
			h.s.background.Store(true) // else a start looks at the network by itself, and finds none
			h.s.applyWiFi("home")
			must(t, h.s.updateSettings(func(set *model.Settings) { set.SSIDDefaultSub = sub.ID }))
			x.refuse(isMarked, down)
			h.s.TakeNotices()
			h.s.applyWiFi("office")
			if ns := h.s.TakeNotices(); len(ns) != 1 || ns[0].Event != EvWiFiFailed || ns[0].Detail != want {
				t.Errorf("notices %+v", ns)
			}
			if down {
				return
			}
			h.s.applyWiFi("home") // there and back: the rule brings the same
			starts := mgrStarts(h)
			h.s.applyWiFi("office")
			if ns := h.s.TakeNotices(); mgrStarts(h) != starts || len(ns) == 0 || ns[len(ns)-1].Event != EvWiFiFailed || !strings.Contains(ns[len(ns)-1].Raw, "no such cipher") {
				t.Errorf("again: %d starts, notices %+v", mgrStarts(h)-starts, ns)
			}
		})
	}
}
