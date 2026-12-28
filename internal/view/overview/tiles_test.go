package overview

import (
	"os"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/platform/procmem"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// TestMemoryCard: the memory is Lanflow's and the core's together, and each of
// theirs; with the core stopped what Lanflow takes is all of it.
func TestMemoryCard(t *testing.T) {
	api, _, _, _, tt := newConn(t, env.FormDesktop)
	for _, s := range []string{"内存", "115", "应用", "67 MB", "内核", "48 MB"} {
		if !tt.HasText(s) {
			t.Errorf("running: no %q: %q", s, tt.Texts())
		}
	}
	api.status = func(st *model.Status) { st.Core, st.Memory = model.CoreStopped, 0 }
	tt.Frame()
	// The traffic of the day may have a 115 in it.
	if !tt.HasText("67.0") || slices.Contains(tt.Texts(), "115") || tt.HasText("应用") {
		t.Errorf("stopped: %q", tt.Texts())
	}
	// iOS and Android tell of the core only.
	api.status = func(st *model.Status) { st.AppMemory = 0 }
	tt.Frame()
	if !tt.HasText("48.0") || tt.HasText("应用") {
		t.Errorf("the core alone: %q", tt.Texts())
	}
}

// TestWindowMemory: the window's own memory comes on top where the service is
// another process, and only there.
func TestWindowMemory(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	p := New(e)
	if got := p.ownMemory(model.Status{}); got != 0 {
		t.Errorf("no process named: %d", got)
	}
	if got := p.ownMemory(model.Status{AppPID: os.Getpid()}); got != 0 {
		t.Errorf("counted twice: %d", got)
	}
	if got := p.ownMemory(model.Status{AppPID: os.Getpid() + 1}); (got > 0) != (procmem.Self() > 0) {
		t.Errorf("the window left out: %d", got)
	}
}

// TestCountNodes: a node in several groups counts once; groups and what is
// built into the core do not.
func TestCountNodes(t *testing.T) {
	px := model.ProxySnapshot{
		Groups: []model.ProxyGroup{
			{Name: "选择", All: []string{"自动", "a", "b", "c", "DIRECT", "PASS"}},
			{Name: "自动", All: []string{"a", "b"}},
			{Name: "GLOBAL", All: []string{"DIRECT", "REJECT", "a", "b", "c", "选择"}},
		},
		Proxies: map[string]model.Proxy{
			"a": {Type: "Trojan", Delay: 90}, "b": {Type: "Trojan", Delay: -1}, "c": {Type: "Trojan"},
			"自动": {Type: "URLTest", Delay: 90}, "DIRECT": {Type: "Direct", Delay: 5}, "PASS": {Type: "Pass"}, "REJECT": {Type: "Reject"},
		},
	}
	ok, timeout, untested := countNodes(px)
	if got := []int{ok, timeout, untested}; !slices.Equal(got, []int{1, 1, 1}) {
		t.Errorf("answered, timed out, untested: %v", got)
	}
}

// TestNodesCard: the card opens 代理.
func TestNodesCard(t *testing.T) {
	_, _, r, _, tt := newConn(t, env.FormDesktop)
	card, ok := tt.AccessByRole(ui.RoleButton, "12 个节点，打开代理页")
	if !ok {
		t.Fatalf("no card: %q", tt.Texts())
	}
	tt.ClickAt(card.Bounds.X+card.Bounds.W/2, card.Bounds.Y+card.Bounds.H/2)
	tt.Frame()
	if !slices.Equal(r.nav, []string{"proxies:"}) {
		t.Errorf("opened %q", r.nav)
	}
}

// TestNodesUnknown: before the core has told of any node the card says so,
// not that there are none.
func TestNodesUnknown(t *testing.T) {
	api := noNodes{fake.NewInstant()}
	e, _ := testEnv(api.Fake)
	e.API = api
	tt := ui.NewTester(envtest.Themed(env.FormDesktop, New(e).View), 966, 780)
	tt.Frame()
	texts := tt.Texts()
	if i := slices.Index(texts, "节点，打开代理页"); i < 0 || !slices.Equal(texts[i+1:i+3], []string{"节点", "—"}) {
		t.Errorf("the card: %q", texts)
	}
}

// noNodes is the fake before its core ran.
type noNodes struct{ *fake.Fake }

func (noNodes) Proxies() model.ProxySnapshot { return model.ProxySnapshot{} }
