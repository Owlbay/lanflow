package view

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// manyAPI is the service with subs more subscriptions, 机场 01 on, and nodes
// more nodes, 节点 001 on.
type manyAPI struct {
	app.API
	subs, nodes int
}

func (m *manyAPI) Subscriptions() []model.Subscription {
	all := m.API.Subscriptions()
	for i := range m.subs {
		n := fmt.Sprintf("%02d", i+1)
		all = append(all, model.Subscription{ID: "m" + n, Name: "机场 " + n})
	}
	return all
}

func (m *manyAPI) Proxies() model.ProxySnapshot {
	snap := m.API.Proxies()
	proxies := map[string]model.Proxy{}
	for n, p := range snap.Proxies {
		if m.nodes >= 0 || n == probeNode || n == snap.MainGroup {
			proxies[n] = p
		}
	}
	for i := range m.nodes {
		n := fmt.Sprintf("节点 %03d", i+1)
		proxies[n] = model.Proxy{Name: n, Type: "VLESS"}
	}
	snap.Proxies = proxies
	return snap
}

func (m *manyAPI) ProxyProviders() []model.ProxyProvider {
	if m.nodes < 0 {
		return nil
	}
	return m.API.ProxyProviders()
}

// choicesTest is a phone's pushed list of choices.
type choicesTest struct {
	*ui.Tester
	t *testing.T
	s *Shell
}

func (p *choicesTest) field() (ui.AccessInfo, bool) {
	for _, a := range p.AccessAll() {
		if a.Search {
			return a, true
		}
	}
	return ui.AccessInfo{}, false
}

func (p *choicesTest) rows() (names []string) {
	for _, a := range p.AccessAll() {
		if a.Role == ui.RoleRadio {
			names = append(names, a.Name)
		}
	}
	return names
}

func (p *choicesTest) shows(title string) {
	p.t.Helper()
	settlePhone(p.Tester)
	if got := p.s.phoneTitle(); got != i18n.T(title) {
		p.t.Fatalf("%q shows, not %q: %q", got, title, p.Texts())
	}
}

// search types text with the keyboard up: the field stays under the title bar,
// and what it finds, or that it finds none, is over the keys.
func (p *choicesTest) search(text string, finds ...string) {
	p.t.Helper()
	f, ok := p.field()
	back, _ := p.AccessByRole(ui.RoleButton, i18n.T("返回"))
	if !ok || f.Bounds.Y < back.Bounds.Y+back.Bounds.H {
		p.t.Fatalf("the search: %v %+v, 返回 %+v", ok, f.Bounds, back.Bounds)
	}
	// At its frame's edge, as a finger may.
	tapAt(p.Tester, ui.Rect{X: f.Bounds.X, Y: f.Bounds.Y + f.Bounds.H/2 - 20, W: f.Bounds.W, H: 0})
	const keys = 336
	p.SetInsets(47, 0, keys, 0)
	settlePhone(p.Tester)
	p.Type(text)
	settlePhone(p.Tester)
	// Letters of two fonts may be a fraction of a point apart in height.
	if now, _ := p.field(); max(now.Bounds.Y-f.Bounds.Y, f.Bounds.Y-now.Bounds.Y) > 0.1 || !now.Focused || now.Value != text {
		p.t.Errorf("%q: the search went from %v to %+v", text, f.Bounds.Y, now)
	}
	if got := p.rows(); !slices.Equal(got, finds) {
		p.t.Errorf("%q finds %q, want %q", text, got, finds)
	}
	first := i18n.T("没有找到匹配的结果")
	if len(finds) > 0 {
		first = finds[0]
	}
	if r := shownText(p.Tester, first); r == nil || r.box.Y < f.Bounds.Y+f.Bounds.H || r.box.Y+r.box.H > 844-keys {
		p.t.Errorf("%q: %q is at %v", text, first, r)
	}
}

func (p *choicesTest) keysGo() {
	p.SetInsets(47, 0, 34, 0)
	settlePhone(p.Tester)
}

// TestPhoneChoicesSearch: a long pushed list of choices of 设置, 其他网络 of the
// Wi-Fi rules, has a search over it, which starts empty each time; a short one
// has none.
func TestPhoneChoicesSearch(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	mobile.SetLook(mobile.Cupertino) // Android has no such rules
	api, s, tt := newPhoneSketch(t)
	many := &manyAPI{API: s.env.API}
	s.env.API = many
	p := &choicesTest{tt, t, s}
	push := func() {
		t.Helper()
		s.navigate(env.Settings, "proxy")
		settlePhone(tt)
		if !envtestHasScrolled(tt, i18n.T("其他网络")) {
			t.Fatalf("no 其他网络: %q", tt.Texts())
		}
		phoneClick(t, tt, i18n.T("其他网络"))
		p.shows("其他网络")
	}
	push()
	if _, ok := p.field(); ok || len(p.rows()) > env.MenuMost {
		t.Errorf("%d choices, a search %v", len(p.rows()), ok)
	}
	click(t, tt, i18n.T("返回"))
	p.shows("设置")

	many.subs = 20
	push()
	all := len(p.rows())
	// From its end the first it finds shows.
	untilStill(tt, 20, func() { tt.Scroll(195, 500, 0, 400); settlePhone(tt) })
	p.search("机场 1", "机场 01", "机场 10", "机场 11", "机场 12", "机场 13", "机场 14", "机场 15", "机场 16", "机场 17", "机场 18", "机场 19")
	tt.Type("zz")
	settlePhone(tt)
	if len(p.rows()) != 0 || !tt.HasText(i18n.T("没有找到匹配的结果")) {
		t.Errorf("finds %q: %q", p.rows(), tt.Texts())
	}
	click(t, tt, i18n.T("返回")) // with the keyboard up
	p.keysGo()
	p.shows("设置")
	push()
	if f, _ := p.field(); f.Value != "" || len(p.rows()) != all {
		t.Errorf("open again: %q, %d of %d", f.Value, len(p.rows()), all)
	}
	p.search("17", "机场 17")
	click(t, tt, "机场 17")
	p.keysGo()
	p.shows("设置")
	if got := api.Settings().SSIDDefaultSub; got != "m17" {
		t.Errorf("chose %q", got)
	}
}

// TestPhoneProbeExitSearch: the pushed list of exits is searched, opens at the
// current one and builds the rows in view alone; a few have no search.
func TestPhoneProbeExitSearch(t *testing.T) {
	mobileLooks(t, func(t *testing.T) {
		_, s, tt := newPhoneSketch(t)
		many := &manyAPI{API: s.env.API, nodes: 300}
		s.env.API = many
		p := &choicesTest{tt, t, s}
		s.navigate(env.Probe, "")
		settlePhone(tt)
		push := func() {
			t.Helper()
			click(t, tt, i18n.T("出口"))
			p.shows("出口")
		}
		current := func(name string) {
			t.Helper()
			a, ok := tt.AccessByRole(ui.RoleRadio, name)
			if !ok || !a.Checked || a.Bounds.H == 0 || a.Bounds.Y < 100 {
				t.Errorf("%q: %v %+v, of %q", name, ok, a, p.rows())
			}
			if n := len(p.rows()); n > 40 {
				t.Errorf("%d rows are built", n)
			}
		}
		push()
		current(probeNode)
		p.search("29 1", "节点 129", "节点 291")
		click(t, tt, i18n.T("返回"))
		p.keysGo()
		p.shows("检测")
		push()
		if f, _ := p.field(); f.Value != "" {
			t.Errorf("open again it searches for %q", f.Value)
		}
		p.search("zzqq")
		// They get few while it is searched: it can still be cleared.
		many.nodes = -1
		tt.Frame()
		if f, ok := p.field(); !ok || f.Value != "zzqq" {
			t.Errorf("the search is gone: %v %+v", ok, f)
		}
		many.nodes = 300
		for range 4 {
			tt.Key(0, ui.KeyBackspace)
		}
		tt.Type("227")
		settlePhone(tt)
		click(t, tt, "节点 227")
		p.keysGo()
		p.shows("检测")
		if a, _ := tt.AccessByRole(ui.RoleButton, i18n.T("出口")); a.Value != "节点 227" {
			t.Errorf("the exit is %q", a.Value)
		}
		push()
		current("节点 227")
		click(t, tt, i18n.T("返回"))
		p.shows("检测")
		many.nodes = -1
		push()
		if _, ok := p.field(); ok || len(p.rows()) == 0 || len(p.rows()) > env.MenuMost {
			t.Errorf("of %q a search %v", p.rows(), ok)
		}
	})
}

// TestProbeExitFolded: where the header has no room for the list of exits, as
// with enlarged text on a narrow tablet, it is searched all the same, out of ⋯.
func TestProbeExitFolded(t *testing.T) {
	s := New(fake.NewInstant(), Options{Mobile: true, Sync: true})
	t.Cleanup(s.Close)
	s.env.API = &manyAPI{API: s.env.API, nodes: 300}
	tt := ui.NewTesterWith(s.View, 744, 1000, ui.TesterOptions{Preferences: ui.Preferences{TextScale: 2}})
	s.navigate(env.Probe, "")
	settlePhone(tt)
	open := func(exit string) {
		t.Helper()
		click(t, tt, i18n.T("更多"))
		settlePhone(tt)
		if err := tt.ChooseMenuItem(i18n.T("出口") + i18n.T("：") + exit); err != nil {
			t.Fatalf("%v: %q", err, tt.Menu())
		}
		settlePhone(tt)
	}
	open(probeNode)
	click(t, tt, i18n.T("搜索"))
	tt.Type("227")
	settlePhone(tt)
	click(t, tt, "节点 227")
	settlePhone(tt)
	if !tt.HasText(i18n.T("出口 IP") + " · 节点 227") {
		t.Errorf("the page is not about the choice: %q", tt.Texts())
	}
	open("节点 227")
	if a, ok := tt.AccessByRole(ui.RoleRadio, "节点 227"); !ok || !a.Checked {
		t.Errorf("open again: %v %+v", ok, a)
	}
}

// TestPhoneWiFiRuleManySubs: the page of a rule of Wi-Fi has the subscription in a
// row that opens a list to search, and 删除规则 in view.
func TestPhoneWiFiRuleManySubs(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	mobile.SetLook(mobile.Cupertino)
	api, s, tt := newPhoneSketch(t)
	set := api.Settings()
	set.SSIDRules = []model.SSIDRule{{SSID: "Home-5G", SubscriptionID: "m03"}}
	if err := api.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	s.env.API = &manyAPI{API: s.env.API, subs: 20}
	s.navigate(env.Settings, "proxy")
	settlePhone(tt)
	if !envtestHasScrolled(tt, "Home-5G") {
		t.Fatalf("no rule: %q", tt.Texts())
	}
	phoneClick(t, tt, "Home-5G")
	settlePhone(tt)
	if a, ok := tt.AccessByRole(ui.RoleButton, i18n.T("删除规则")); !ok || a.Bounds.Y > 700 {
		t.Errorf("删除规则: %v %+v", ok, a.Bounds)
	}
	click(t, tt, i18n.T("切换到"))
	settlePhone(tt)
	click(t, tt, i18n.T("搜索"))
	tt.Type("17")
	settlePhone(tt)
	click(t, tt, "机场 17")
	settlePhone(tt)
	if got := api.Settings().SSIDRules; len(got) != 1 || got[0].SubscriptionID != "m17" {
		t.Errorf("the rules are %+v", got)
	}
}

// TestPhoneChoicesSlowTap: a finger that rests on a row at the end of a searched
// list chooses that row, though the keyboard is up.
func TestPhoneChoicesSlowTap(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	mobile.SetLook(mobile.Cupertino)
	for _, page := range []env.Page{env.Settings, env.Probe} {
		api, s, tt := newPhoneSketch(t)
		s.env.API = &manyAPI{API: s.env.API, subs: 20, nodes: 300}
		p := &choicesTest{tt, t, s}
		if page == env.Settings {
			s.navigate(page, "proxy")
			settlePhone(tt)
			envtestHasScrolled(tt, i18n.T("其他网络"))
			phoneClick(t, tt, i18n.T("其他网络"))
		} else {
			s.navigate(page, "")
			settlePhone(tt)
			click(t, tt, i18n.T("出口"))
		}
		settlePhone(tt)
		f, _ := p.field()
		tapAt(tt, ui.Rect{X: f.Bounds.X, Y: f.Bounds.Y + f.Bounds.H/2 - 20, W: f.Bounds.W, H: 0})
		tt.SetInsets(47, 0, 336, 0)
		settlePhone(tt)
		untilStill(tt, 60, func() { tt.Scroll(195, 350, 0, 3000); settlePhone(tt) })
		var row ui.AccessInfo
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleRadio && a.Bounds.H > 30 && a.Bounds.Y > 250 && a.Bounds.Y+a.Bounds.H < 500 {
				row = a
			}
		}
		x, y := row.Bounds.X+100, row.Bounds.Y+row.Bounds.H/2
		tt.FingerDown(x, y)
		pass(tt, 200*time.Millisecond)
		tt.Frame()
		if f, _ := p.field(); !f.Focused { // the keyboard goes
			tt.SetInsets(47, 0, 34, 0)
			tt.Frame()
		}
		tt.FingerUp(x, y)
		p.keysGo()
		got := ""
		if page == env.Settings {
			got = strings.Replace(api.Settings().SSIDDefaultSub, "m", "机场 ", 1)
		} else {
			a, _ := tt.AccessByRole(ui.RoleButton, i18n.T("出口"))
			got = a.Value
		}
		if row.Name == "" || got != row.Name {
			t.Errorf("%s: pressed %q, chose %q", page, row.Name, got)
		}
	}
}
