package proxies

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

func TestChainCandidates(t *testing.T) {
	px := model.ProxySnapshot{
		Groups: []model.ProxyGroup{
			{Name: "节点选择", Type: model.GroupSelect, All: []string{"香港", "A", "B"}},
			{Name: "香港", Type: model.GroupSelect, All: []string{"HK 1"}},
			{Name: "外层", Type: model.GroupSelect, All: []string{"节点选择"}},
			{Name: "中转", Type: model.GroupSelect, All: []string{profile.ChainCloneName("x", 2)}},
			{Name: "绕回", Type: model.GroupURLTest, All: []string{"中转", "A"}},
			{Name: "GLOBAL", Type: model.GroupSelect, All: []string{"DIRECT", "REJECT", "A", "B", "节点选择", "香港", "外层", "中转", "绕回"}},
		},
		Proxies: map[string]model.Proxy{
			"A": {Name: "A", Type: "Socks5", UDP: true}, "B": {Name: "B", Type: "Hysteria2"},
			"HK 1": {Name: "HK 1", Provider: "sub"}, profile.ChainCloneName("x", 2): {Name: profile.ChainCloneName("x", 2)},
			"DIRECT": {Name: "DIRECT"}, "REJECT": {Name: "REJECT"},
		},
	}
	chains := []model.ProxyChain{{ID: "x", Name: "中转", Hops: []string{"A", "B"}, Enabled: true}}
	entries, nodes := chainCandidates(px, chains)
	if !slices.Equal(nodes, []string{"A", "B"}) {
		t.Errorf("nodes = %v (provider nodes, clones and builtins left out)", nodes)
	}
	// 节点选择 gets the chain group, 外层 reaches it, 绕回 has a chain
	if !slices.Equal(entries, []string{"A", "B", "香港"}) {
		t.Errorf("entries = %v", entries)
	}
	groups := groupNames(px)
	hints := chainHints([]string{"香港", "B"}, px, groups)
	if len(hints) != 1 || !strings.Contains(hints[0], "取决于") {
		t.Errorf("UDP through a group: %v", hints)
	}
	if hints := chainHints([]string{"A", "B"}, px, groups); len(hints) != 0 {
		t.Errorf("UDP-capable entry: %v", hints)
	}
	px.Proxies["A"] = model.Proxy{Name: "A"}
	if hints := chainHints([]string{"A", "B"}, px, groups); len(hints) != 1 || !strings.Contains(hints[0], "不支持 UDP") {
		t.Errorf("entry without UDP: %v", hints)
	}
}

// provided is a service whose snapshot says which provider a node is of. The
// core's does not list those nodes.
type provided struct{ *fake.Fake }

func (p provided) Proxies() model.ProxySnapshot {
	return p.Fake.Proxies().WithProviderNodes(p.ProxyProviders())
}

func TestChainGroupAndDialog(t *testing.T) {
	api := fake.NewInstant()
	if _, err := api.SaveManualNode(model.ManualNode{Name: "东京 VPS", Type: model.ProxyTypeSOCKS5, Server: "1.2.3.4", Port: 1080}); err != nil {
		t.Fatal(err)
	}
	if _, err := api.SetProxyChains([]model.ProxyChain{{Name: "中转", Hops: []string{"香港 01", "东京 03"}, Enabled: true}}); err != nil {
		t.Fatal(err)
	}
	_ = api.SaveUIState(model.UIState{OpenGroups: map[string]bool{"中转": true, "节点选择": true, profile.ManualGroupName: true}})
	e, toasts := testEnv(api)
	e.API = provided{api}
	p := New(e)
	tt := ui.NewTester(p.View, 900, 700)
	if !tt.HasText("中转") || !tt.HasText(profile.ChainGroupName) || !tt.HasText("香港 01 → 东京 03") {
		t.Fatalf("chain group: %q", tt.Texts())
	}
	for _, s := range tt.Texts() {
		if strings.Contains(s, profile.ChainClonePrefix) {
			t.Fatalf("clone name shown: %q", s)
		}
	}

	// a provider's node enters through its group
	tt.SetSize(900, 1600)
	if err := tt.RightClick("自建 01"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("以所在代理组为入口新建链路…"); err != nil {
		t.Fatalf("%v: %q", err, tt.Menu())
	}
	if p.chains.draft.hops[0] != "节点选择" {
		t.Fatalf("entry: %+v", p.chains.draft)
	}
	p.chains.open = false
	tt.Frame()

	// a node of the configuration can be the exit
	if err := tt.RightClick("重新测速 东京 VPS"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("以此为落地新建链路…"); err != nil {
		t.Fatalf("%v: %q", err, tt.Menu())
	}
	if !p.chains.open || !p.chains.editing || p.chains.draft.hops[1] != "东京 VPS" {
		t.Fatalf("editor: %+v", p.chains)
	}
	p.chains.draft.name = "第二条"
	p.chains.draft.hops[0] = "香港 01"
	tt.Frame()
	if !tt.HasText("你 → 香港 01 → 东京 VPS → 目标网站") {
		t.Fatalf("path: %q", tt.Texts())
	}
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	cs := api.ProxyChains()
	if len(cs) != 2 || cs[1].Name != "第二条" || !slices.Equal(cs[1].Hops, []string{"香港 01", "东京 VPS"}) || p.chains.editing {
		t.Fatalf("saved: %+v %v", cs, *toasts)
	}

	// an incomplete draft is refused in the dialog
	p.newChain("", "")
	p.chains.draft.name = "x"
	tt.Frame()
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.chains.err, "第 1 跳") || len(api.ProxyChains()) != 2 {
		t.Fatalf("incomplete draft: %q", p.chains.err)
	}
}

// TestChainDelete: a deleted chain leaves the list at once and the service
// once the undo is over; another change in between does not bring it back.
func TestChainDelete(t *testing.T) {
	api := fake.NewInstant()
	if _, err := api.SetProxyChains([]model.ProxyChain{
		{Name: "中转", Hops: []string{"香港 01", "东京 03"}, Enabled: true},
		{Name: "备用", Hops: []string{"东京 03", "香港 01"}},
	}); err != nil {
		t.Fatal(err)
	}
	e, toasts := testEnv(api)
	e.Confirm = func(title, _, _ string, _ bool, _ func()) { t.Errorf("asked %q", title) }
	p := New(e)
	tt := ui.NewTester(envtest.Themed(env.FormDesktop, p.View), 900, 700)
	p.openChains()
	tt.Frame()
	tt.Advance(time.Second)
	del := func() {
		t.Helper()
		// 备用 is off, so that the page behind has no group of its name
		if err := tt.Click("更多 备用"); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem("删除"); err != nil {
			t.Fatalf("%v: %q", err, tt.Menu())
		}
		tt.Frame()
		if _, ok := tt.AccessByRole(ui.RoleSwitch, "启用 备用"); ok || len(api.ProxyChains()) != 2 {
			t.Fatalf("after 删除: %v", api.ProxyChains())
		}
	}
	del()
	e.UndoLast()
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleSwitch, "启用 备用"); !ok {
		t.Fatal("not back after undo")
	}
	del()
	if err := tt.Click("启用 中转"); err != nil {
		t.Fatal(err)
	}
	cs := api.ProxyChains()
	if len(cs) != 1 || cs[0].Name != "中转" || cs[0].Enabled || len(*toasts) != 0 {
		t.Fatalf("after the switch: %+v %v", cs, *toasts)
	}
	// closing paints what leaves for a few frames more
	if err := tt.Click("完成"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if p.chains.open {
		t.Fatal("the dialog stays")
	}
}

// TestChainNameError: a name that cannot be used is said under the name, which
// is in sight and has the focus, and goes with the next thing typed there.
func TestChainNameError(t *testing.T) {
	const w, h, keyboard = 390, 844, 336
	for _, form := range []env.Form{env.FormDesktop, env.FormPhone} {
		api := fake.NewInstant()
		if _, err := api.SetProxyChains([]model.ProxyChain{
			{Name: "中转", Hops: []string{"香港 01", "东京 03"}, Enabled: true},
			{Name: "备用", Hops: []string{"东京 03", "香港 01"}},
		}); err != nil {
			t.Fatal(err)
		}
		e, _ := testEnv(api)
		e.SetForm(form)
		p := New(e)
		tt := ui.NewTester(envtest.Themed(form, p.View), w, h)
		if form == env.FormPhone {
			tt.SetInsets(47, 0, keyboard, 0)
		}
		p.newChain("东京 03", "香港 01")
		tt.Frame()
		tt.Advance(time.Second)
		for _, x := range []struct{ name, msg string }{
			{"", "请填写链路名称。"},
			{"LANFLOW-x", "链路名称不能以 LANFLOW- 开头。"},
			{"中转", "已有名为「中转」的链路，请换一个名称。"},
			{" 备用 ", "已有名为「备用」的链路，请换一个名称。"},
			{profile.ChainGroupName, "「" + profile.ChainGroupName + "」是链路总组的名字，请换一个名称。"},
			{profile.ChainGroupAltName, "「" + profile.ChainGroupAltName + "」是链路总组的名字，请换一个名称。"},
			{"香港 01", "「香港 01」与当前配置中的节点或代理组重名，请换一个名称。"},
			{"节点选择", "「节点选择」与当前配置中的节点或代理组重名，请换一个名称。"},
		} {
			p.chains.draft.name = x.name
			tt.Frame()
			// from the form's end, where the name is out of sight on a phone
			tt.Scroll(w/2, 350, 0, 2000)
			tt.Advance(time.Second)
			if err := tt.Click("保存"); err != nil {
				t.Fatal(err)
			}
			tt.Advance(time.Second)
			a, ok := tt.AccessByRole(ui.RoleTextField, "链路名称")
			if !ok || !a.Invalid || !a.Focused || p.chains.err != "" {
				t.Fatalf("form %d, %q: %+v (%v), form error %q", form, x.name, a, ok, p.chains.err)
			}
			r, ok := tt.Find(x.msg)
			if under := r.Y - a.Bounds.Y - a.Bounds.H; !ok || a.Bounds.H == 0 || under < 0 || under > 20 {
				t.Errorf("form %d, %q: the message is at %+v (%v), the field at %+v", form, x.name, r, ok, a.Bounds)
			}
			if form == env.FormPhone && r.Y+r.H > h-keyboard {
				t.Errorf("%q: the message is under the keyboard: %+v", x.name, r)
			}
			tt.Type("y")
			tt.Frame()
			if a, _ := tt.AccessByRole(ui.RoleTextField, "链路名称"); a.Invalid || tt.HasText(x.msg) {
				t.Errorf("form %d, %q: the error stays after typing", form, x.name)
			}
		}
		if n := len(api.ProxyChains()); n != 2 {
			t.Fatalf("form %d: %d chains", form, n)
		}
	}
}

// TestChainNameKept: a chain keeps its own name, and takes that of one whose
// deletion waits.
func TestChainNameKept(t *testing.T) {
	api := fake.NewInstant()
	cs, err := api.SetProxyChains([]model.ProxyChain{
		{Name: "中转", Hops: []string{"香港 01", "东京 03"}, Enabled: true},
		{Name: "备用", Hops: []string{"东京 03", "香港 01"}, Enabled: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	e, _ := testEnv(api)
	p := New(e)
	p.editChain(cs[0])
	p.chains.draft.enabled = false
	p.saveChain()
	if got := api.ProxyChains(); p.chains.editing || got[0].Name != "中转" || got[0].Enabled {
		t.Fatalf("own name: %+v, %+v", p.chains.bad, got)
	}
	p.deleteChain(cs[1])
	p.editChain(api.ProxyChains()[0])
	p.chains.draft.name = "备用"
	p.saveChain()
	if got := api.ProxyChains(); p.chains.editing || len(got) != 1 || got[0].Name != "备用" {
		t.Fatalf("a deleted chain's name: %+v, %q, %+v", p.chains.bad, p.chains.err, got)
	}
}

// TestChainHopPlaceholder: a hop not chosen yet says what to do, until one is.
func TestChainHopPlaceholder(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	p := New(e)
	tt := ui.NewTester(envtest.Themed(env.FormDesktop, p.View), 900, 700)
	p.newChain("", "")
	tt.Frame()
	tt.Advance(time.Second)
	if a, ok := access(tt, "入口"); !ok || a.Value != "选择节点…" {
		t.Errorf("entry: %+v (%v)", a, ok)
	}
	a, _ := access(tt, "入口")
	tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
	tt.Frame()
	if err := tt.ChooseMenuItem("香港 01"); err != nil {
		t.Fatalf("%v: %q", err, tt.Menu())
	}
	tt.Frame()
	if p.chains.draft.hops[0] != "香港 01" || p.chains.draft.hops[1] != "" {
		t.Errorf("hops: %q", p.chains.draft.hops)
	}
}

// TestChainSwitchLook: the chain's switch slides, and has an edge under the
// system's increased contrast (spec §3.1, §3.4).
func TestChainSwitchLook(t *testing.T) {
	api := fake.NewInstant()
	if _, err := api.SetProxyChains([]model.ProxyChain{{Name: "备用", Hops: []string{"东京 03", "香港 01"}}}); err != nil {
		t.Fatal(err)
	}
	e, _ := testEnv(api)
	p := New(e)
	tt := ui.NewTester(envtest.Themed(env.FormDesktop, p.View), 900, 700)
	p.openChains()
	tt.Frame()
	tt.Advance(time.Second)
	bounds := func() ui.Rect {
		a, ok := tt.AccessByRole(ui.RoleSwitch, "启用 备用")
		if !ok {
			t.Fatal("no switch")
		}
		return a.Bounds
	}
	// knob is the white knob's left end, from the switch's
	knob := func() int {
		b, im := bounds(), tt.Image()
		y := int(b.Y + b.H/2)
		for x := int(b.X); x < int(b.X+b.W); x++ {
			if c := im.RGBAAt(x, y); c.R > 250 && c.G > 250 && c.B > 250 {
				return x - int(b.X)
			}
		}
		t.Fatal("no knob")
		return 0
	}
	// edge is the track's brightness just inside its right end
	edge := func() int {
		b := bounds()
		c := tt.Image().RGBAAt(int(b.X+b.W)-1, int(b.Y+b.H/2))
		return int(c.R) + int(c.G) + int(c.B)
	}
	off, plain := knob(), edge()
	tt.SetPreferences(ui.Preferences{HighContrast: true, TextScale: 1})
	tt.Frame()
	tt.Advance(time.Second)
	if got := edge(); got > plain-100 {
		t.Errorf("no edge under increased contrast: %d, plain %d", got, plain)
	}
	tt.SetPreferences(ui.Preferences{TextScale: 1})
	tt.Frame()
	if err := tt.Click("启用 备用"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(60 * time.Millisecond)
	mid := knob()
	tt.Advance(time.Second)
	if on := knob(); mid <= off || mid >= on {
		t.Errorf("the knob does not slide: %d, then %d, at rest %d", off, mid, on)
	}
}

// TestDeletedChainStaysOut: while a deletion can be taken back the chain does
// not open to be saved again.
func TestDeletedChainStaysOut(t *testing.T) {
	api := fake.NewInstant()
	cs, err := api.SetProxyChains([]model.ProxyChain{{Name: "中转", Hops: []string{"香港 01", "东京 03"}}})
	if err != nil {
		t.Fatal(err)
	}
	e, _ := testEnv(api)
	p := New(e)
	p.deleteChain(cs[0])
	p.editChain(cs[0])
	if p.chains.open {
		t.Fatal("the deleted chain opens")
	}
	e.UndoLast()
	p.editChain(cs[0])
	if !p.chains.open {
		t.Fatal("not after the undo")
	}
}

// access is the pop-up button named name.
func access(tt *ui.Tester, name string) (ui.AccessInfo, bool) {
	for _, a := range tt.AccessAll() {
		if a.Name == name && a.Focusable {
			return a, true
		}
	}
	return ui.AccessInfo{}, false
}
