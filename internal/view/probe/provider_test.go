package probe

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/view/env"
)

// provided is a node that only a proxy provider has.
const provided = "日本 11"

// listed is the service with the lists as change leaves them.
type listed struct {
	*calls
	change func(snap *model.ProxySnapshot, provs *[]model.ProxyProvider)
}

func (l listed) read() (model.ProxySnapshot, []model.ProxyProvider) {
	snap, provs := l.calls.Proxies(), l.calls.ProxyProviders()
	l.change(&snap, &provs)
	return snap, provs
}

func (l listed) Proxies() model.ProxySnapshot          { snap, _ := l.read(); return snap }
func (l listed) ProxyProviders() []model.ProxyProvider { _, provs := l.read(); return provs }

// openAt is open on a phone too, with the main group on main.
func openAt(t *testing.T, phone bool, main string) (*calls, *Page, *rec, *ui.Tester) {
	t.Helper()
	api := &calls{Fake: fake.NewInstant()}
	if err := api.SelectProxy(api.Proxies().MainGroup, main); err != nil {
		t.Fatal(err)
	}
	e, r := testEnv(api.Fake)
	e.API, e.Phone, e.Mobile, e.Touch = api, phone, phone, phone
	p := New(e)
	return api, p, r, newTester(p, 1180, 2400)
}

// The nodes of proxy providers are exits as the others are: the main group's
// current one is the page's, it is checked, and it is in the list.
func TestProbeProviderNode(t *testing.T) {
	for _, phone := range []bool{false, true} {
		api, p, _, tt := openAt(t, phone, provided)
		want(t, tt, "出口 IP · "+provided)
		click(t, tt, "开始检测")
		if !slices.Equal(api.made, []string{"all " + provided + " "}) {
			t.Errorf("phone %v: asked for %q", phone, api.made)
		}
		want(t, tt, "出口 IP · "+provided, "重新检测")
		if s := p.read(); !s.hasIP || s.target != provided {
			t.Errorf("phone %v: %+v", phone, s)
		}
	}
	for _, phone := range []bool{false, true} { // 代理's 探测该节点
		api, p, _, tt := openAt(t, phone, node)
		arg := "ip:" + provided
		p.e.Arg = func(env.Page) string { a := arg; arg = ""; return a }
		tt.Frame()
		if !slices.Equal(api.made, []string{"all " + provided + " "}) {
			t.Errorf("phone %v: asked for %q", phone, api.made)
		}
		tt.Frame()
		want(t, tt, "出口 IP · "+provided)
	}
}

// The list has every node once, and neither placeholders nor groups.
func TestProbeProviderNodeListed(t *testing.T) {
	api, p, _, tt := openAt(t, false, node)
	p.e.API = listed{api, func(snap *model.ProxySnapshot, provs *[]model.ProxyProvider) {
		for _, n := range []string{"COMPATIBLE", "PASS", "PASS-RULE", "REJECT-DROP"} {
			snap.Proxies[n] = model.Proxy{Name: n, Type: n}
		}
		*provs = append(*provs, model.ProxyProvider{Name: "default", VehicleType: "Compatible", Proxies: []string{"DIRECT", "节点选择", "LANFLOW-PROBE", node}},
			model.ProxyProvider{Name: "same", VehicleType: "HTTP", Proxies: []string{node, provided}})
	}}
	tt.Frame()
	// The list builds the rows in view alone: a search finds each.
	exits := p.exits()
	for _, n := range []string{"COMPATIBLE", "PASS", "PASS-RULE", "REJECT-DROP", "REJECT", "LANFLOW-PROBE", "节点选择"} {
		if slices.Contains(exits, n) {
			t.Errorf("%s is listed", n)
		}
	}
	for _, n := range []string{"韩国 02", provided} {
		if once := slices.DeleteFunc(slices.Clone(exits), func(s string) bool { return s != n }); len(once) != 1 {
			t.Errorf("%s: %q", n, exits)
		}
	}
	pickExit(t, tt, node, provided)
	want(t, tt, "出口 IP · "+provided)
}

// An exit that is neither among the proxies nor in a provider is said not to
// be found, whether the user chose it or the main group is on it: the page
// does not go on to this machine's connection, and starts nothing.
func TestProbeProviderNodeMissing(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	drop := func(_ *model.ProxySnapshot, provs *[]model.ProxyProvider) { (*provs)[0].Proxies = nil }
	for _, phone := range []bool{false, true} {
		for _, how := range []string{"main", "chosen", "arg"} {
			on := node
			if how == "main" {
				on = provided
			}
			api, p, _, tt := openAt(t, phone, on)
			p.e.API = listed{api, drop}
			switch how {
			case "chosen":
				p.choose(provided)
			case "arg":
				arg := "ip:" + provided
				p.e.Arg = func(env.Page) string { a := arg; arg = ""; return a }
			}
			tt.Frame()
			tt.Frame()
			want(t, tt, "出口 IP · "+provided, "找不到节点「"+provided+"」，它可能已从订阅或代理集合中移除。请选择其他出口。")
			a, ok := tt.Access("开始检测")
			if !ok || !a.Disabled {
				t.Errorf("phone %v, %s: the button: %v %+v", phone, how, ok, a)
			}
			if len(api.made) != 0 {
				t.Errorf("phone %v, %s: asked for %q", phone, how, api.made)
			}
			// The node is back.
			p.e.API = api
			tt.Frame()
			if a, _ := tt.Access("开始检测"); a.Disabled || strings.Contains(strings.Join(tt.Texts(), "\n"), "找不到节点") {
				t.Errorf("phone %v, %s: still missing: %q", phone, how, tt.Texts())
			}
		}
	}
}

// A configuration without groups and providers has none of the latter to show:
// they are read all the same, and a node that is gone is said to be missing.
func TestProbeProviderNodeNoProviders(t *testing.T) {
	for _, phone := range []bool{false, true} {
		api, p, _, tt := openAt(t, phone, node)
		p.choose(provided)
		p.e.API = listed{api, func(_ *model.ProxySnapshot, provs *[]model.ProxyProvider) { *provs = nil }}
		tt.Frame()
		tt.Frame()
		want(t, tt, "出口 IP · "+provided, "找不到节点「"+provided+"」，它可能已从订阅或代理集合中移除。请选择其他出口。")
		if a, ok := tt.Access("开始检测"); !ok || !a.Disabled {
			t.Errorf("phone %v: the button: %v %+v", phone, ok, a)
		}
	}
}

// Before the providers were read, or with the core stopped, a node is not
// said to be missing, and the page stays with it.
func TestProbeProviderNodeUnknown(t *testing.T) {
	for _, stopped := range []bool{false, true} {
		api, p, _, tt := openAt(t, false, node)
		p.choose(provided)
		p.e.API = listed{api, func(snap *model.ProxySnapshot, provs *[]model.ProxyProvider) {
			snap.ProvidersRead, *provs = stopped, nil // each keeps it from being told by itself
		}}
		if stopped {
			if err := api.StopCore(); err != nil {
				t.Fatal(err)
			}
		}
		tt.Frame()
		want(t, tt, "出口 IP · "+provided)
		if strings.Contains(strings.Join(tt.Texts(), "\n"), "找不到节点") {
			t.Errorf("stopped %v: %q", stopped, tt.Texts())
		}
		if a, ok := tt.Access("开始检测"); !ok || a.Disabled != stopped {
			t.Errorf("stopped %v: the button: %v %+v", stopped, ok, a)
		}
	}
}

// Just after the core started the groups are not read yet. In global mode the
// group's own name is not taken for an exit then, nor kept once they are.
func TestProbeProviderNodeBeforeGroups(t *testing.T) {
	api, p, _, tt := openAt(t, false, node)
	if err := api.SetMode(model.ModeGlobal); err != nil {
		t.Fatal(err)
	}
	p.e.API = listed{api, func(snap *model.ProxySnapshot, provs *[]model.ProxyProvider) {
		*snap, *provs = model.ProxySnapshot{}, nil
	}}
	tt.Frame()
	if s := p.read(); s.target != model.ProbeDirect {
		t.Errorf("the exit is %q", s.target)
	}
	p.e.API = api
	tt.Frame()
	if s := p.read(); s.target == "GLOBAL" {
		t.Error("the exit is the group GLOBAL")
	}
}

// A chain is an exit under its own name: neither that of the node made for it
// nor the nodes for its hops before the last show.
func TestProbeChain(t *testing.T) {
	for _, phone := range []bool{false, true} {
		api, p, _, tt := openAt(t, phone, node)
		if _, err := api.SetProxyChains([]model.ProxyChain{{ID: "c1", Name: "家里绕一圈", Enabled: true, Hops: []string{node, provided, "韩国 02"}}}); err != nil {
			t.Fatal(err)
		}
		last, before := profile.ChainCloneName("c1", 3), profile.ChainCloneName("c1", 2)
		p.e.API = listed{api, func(snap *model.ProxySnapshot, _ *[]model.ProxyProvider) {
			snap.Proxies[before] = model.Proxy{Name: before, Type: "Vmess"}
		}}
		tt.Frame()
		if exits := p.exits(); !slices.Contains(exits, last) || slices.Contains(exits, before) {
			t.Errorf("phone %v: %q", phone, exits)
		}
		p.choose(last)
		tt.Frame()
		want(t, tt, "出口 IP · 家里绕一圈")
		click(t, tt, "开始检测")
		if !slices.Equal(api.made, []string{"all " + last + " "}) {
			t.Errorf("phone %v: asked for %q", phone, api.made)
		}
		for _, s := range tt.Texts() {
			if strings.Contains(s, profile.ChainClonePrefix) {
				t.Errorf("phone %v: shows %q", phone, s)
			}
		}
		if s := p.read(); !slices.Contains(s.secrets().nodes, "家里绕一圈") {
			t.Errorf("phone %v: a report for others would tell the chain's name", phone)
		}
	}
}
