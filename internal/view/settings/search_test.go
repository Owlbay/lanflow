package settings

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app/fake"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// TestSearchIndexMatchesTabs keeps the global search's settings index in
// step with the tabs: every section and row it lists is drawn on its tab.
func TestSearchIndexMatchesTabs(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 4000)
	byTab := map[string][]SearchEntry{}
	for _, en := range SearchIndexFor(false) {
		byTab[en.Tab] = append(byTab[en.Tab], en)
	}
	for _, tab := range tabKeys {
		if len(byTab[tab]) == 0 {
			t.Errorf("tab %s has nothing in the search index", tab)
		}
		r.arg = tab
		tt.Frame()
		tt.Frame()
		for _, en := range byTab[tab] {
			// A row drawn only in some states reveals its section, which
			// must be drawn.
			if !tt.HasText(en.Reveal) {
				t.Errorf("%s: %q is in the search index but not drawn", tab, en.Label)
			}
		}
	}
}

func TestOpenEntryRevealsRow(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 800)
	r.arg = "advanced#代理认证"
	tt.Frame()
	if p.Tab() != "advanced" {
		t.Fatalf("tab %s", p.Tab())
	}
	tt.Frame()
	if pend := env.RevealPending(); pend != "" {
		t.Fatalf("row not revealed, %q pending", pend)
	}
}

// TestSearchAcrossTabs: 搜索设置 lists what has the words in every tab, and a
// result opens its tab at the setting; with none it says so, and the field's
// clear button brings the tab back. Android has neither the port nor who may
// use it (platforms).
func TestSearchAcrossTabs(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	for _, dev := range []struct {
		form env.Form
		look mobile.Look
	}{{env.FormDesktop, mobile.Automatic}, {env.FormTablet, mobile.Cupertino}, {env.FormPhone, mobile.Cupertino},
		{env.FormTablet, mobile.Material}, {env.FormPhone, mobile.Material}} {
		mobile.SetLook(dev.look)
		form, android := dev.form, dev.look == mobile.Material
		phone := form == env.FormPhone
		e, _ := testEnv(fake.NewInstant())
		e.Mobile, e.Phone = form != env.FormDesktop, phone
		p := New(e)
		tt := ui.NewTester(envtest.Themed(form, func(c *ui.Context) {
			if phone { // the shell's bar has the page's actions
				p.PhoneActions(c)
			}
			p.View(c)
		}), 1000, 1400)
		find := func(text string) {
			t.Helper()
			if phone && !p.searching {
				if err := tt.Click("搜索设置"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			clickRole(t, tt, ui.RoleTextField, "搜索设置")
			tt.Type(text)
			tt.Frame()
		}

		find("代理")
		if !tt.HasText("测速地址") || tt.HasText("代理端口") == android || tt.HasText("代理认证") == android { // of 代理 and 高级
			t.Fatalf("form %v, Android %v: 代理 finds %q", form, android, tt.Texts())
		}
		clearSearch(t, tt)

		find("外观")
		if !tt.HasText("外观") || tt.HasText("浅色") || tt.HasText("语言") {
			t.Fatalf("form %v: 外观 finds %q", form, tt.Texts())
		}
		p.tab = tabDNS // it was another tab that showed
		if err := tt.Click("外观"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Frame()
		if p.Tab() != "general" || p.finding() || !tt.HasText("浅色") {
			t.Fatalf("form %v: the result opens %s: %q", form, p.Tab(), tt.Texts())
		}
		if pend := env.RevealPending(); pend != "" {
			t.Fatalf("form %v: %q is not brought into view", form, pend)
		}

		find("zzz")
		if !tt.HasText("没有匹配的设置") || tt.HasText("浅色") {
			t.Fatalf("form %v: zzz finds %q", form, tt.Texts())
		}
		clearSearch(t, tt)
		if tt.HasText("没有匹配的设置") || !tt.HasText("浅色") {
			t.Fatalf("form %v: cleared, shows %q", form, tt.Texts())
		}
	}
}

// clearSearch clicks the clear button of the search field.
func clearSearch(t *testing.T, tt *ui.Tester) {
	t.Helper()
	b, ok := tt.Access("Clear")
	if !ok {
		t.Fatalf("no clear button: %q", tt.Texts())
	}
	tt.ClickAt(b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2) // a finger's target lies over it
	tt.Frame()
}

// TestSearchKeptWithUnappliedChanges: a result of another tab asks first when
// the one shown has unapplied changes; staying keeps what was searched for, and
// nothing waits to be brought into view later.
func TestSearchKeptWithUnappliedChanges(t *testing.T) {
	e, r := testEnv(fake.NewInstant())
	p := New(e)
	tt := ui.NewTester(envtest.Themed(env.FormDesktop, p.View), 1000, 1400)
	p.requestTab(tabDNS)
	tt.Frame()
	if err := tt.Click("由 Lanflow 接管"); err != nil {
		t.Fatal(err)
	}
	clickRole(t, tt, ui.RoleTextField, "搜索设置")
	tt.Type("外观")
	tt.Frame()

	r.confirmAccept = false
	for _, leave := range []func() error{
		func() error { return tt.Click("外观") },
		func() error { clickRole(t, tt, ui.RoleTab, "常规"); return nil },
	} {
		r.confirms = nil
		if err := leave(); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if len(r.confirms) != 1 || p.Tab() != "dns" || p.query != "外观" || !p.dnsDirty() {
			t.Fatalf("stayed: asked %q, on %s, searching %q, unapplied %v", r.confirms, p.Tab(), p.query, p.dnsDirty())
		}
	}

	r.confirmAccept = true
	if err := tt.Click("外观"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if p.Tab() != "general" || p.finding() || env.RevealPending() != "" {
		t.Fatalf("left: on %s, searching %q, %q not brought into view", p.Tab(), p.query, env.RevealPending())
	}

	// The same from the global search, which leads here with an arg.
	p.requestTab(tabDNS)
	tt.Frame()
	if err := tt.Click("由 Lanflow 接管"); err != nil {
		t.Fatal(err)
	}
	r.confirmAccept, r.arg = false, "general#外观"
	tt.Frame()
	tt.Frame()
	if p.Tab() != "dns" || env.RevealPending() != "" {
		t.Fatalf("stayed on %s, and %q waits to be brought into view", p.Tab(), env.RevealPending())
	}
}

// TestHapticsSwitch: 触感反馈 is there on a phone and a tablet alone, takes
// effect at once and is remembered (TestHapticsOffFromStart has the restart).
func TestHapticsSwitch(t *testing.T) {
	ticks := 0
	t.Cleanup(env.CatchHaptics(func(env.HapticKind) { ticks++ }))
	t.Cleanup(func() { env.SetHaptics(true) })
	f := fake.NewInstant()
	open := func(form env.Form) (*Page, *ui.Tester) {
		e, _ := testEnv(f)
		e.Mobile, e.Phone = form != env.FormDesktop, form == env.FormPhone
		p := New(e)
		return p, ui.NewTester(envtest.Themed(form, p.View), 800, 1400)
	}
	if _, tt := open(env.FormDesktop); tt.HasText("触感反馈") {
		t.Fatal("a computer has 触感反馈")
	}
	on := func(tt *ui.Tester) bool {
		t.Helper()
		info, ok := tt.AccessByRole(ui.RoleSwitch, "触感反馈")
		if !ok {
			t.Fatalf("no 触感反馈: %q", tt.Texts())
		}
		return info.Checked
	}
	for _, form := range []env.Form{env.FormPhone, env.FormTablet} {
		_, tt := open(form)
		if !on(tt) {
			t.Fatalf("form %v: off at first", form)
		}
		clickRole(t, tt, ui.RoleSwitch, "触感反馈")
		tt.Frame()
		if on(tt) || !f.UIState().HapticsOff {
			t.Fatalf("form %v: still on, stored %v", form, f.UIState().HapticsOff)
		}
		ticks = 0
		env.Haptic(env.HapticSelect)
		if ticks != 0 {
			t.Fatalf("form %v: %d ticks with it off", form, ticks)
		}
		_, tt = open(form)
		if on(tt) {
			t.Fatalf("form %v: on when opened again", form)
		}
		clickRole(t, tt, ui.RoleSwitch, "触感反馈")
		tt.Frame()
		if !on(tt) || f.UIState().HapticsOff {
			t.Fatalf("form %v: does not go on again", form)
		}
	}
}

// TestKernelGroupUntitled: the group with the core's file does not repeat the
// name of its tab, and the search still opens on it.
func TestKernelGroupUntitled(t *testing.T) {
	e, r := testEnv(fake.NewInstant())
	p := New(e)
	tt := ui.NewTester(envtest.Themed(env.FormDesktop, p.View), 1000, 800)
	r.arg = "kernel"
	tt.Frame()
	tt.Frame()
	named := map[string]int{}
	for _, text := range tt.Texts() {
		named[text]++
	}
	if named["内核"] != named["高级"] { // only the tab, as for the other tabs
		t.Errorf("内核 is written %d times: %q", named["内核"], tt.Texts())
	}
	for _, en := range SearchIndexFor(false) {
		if en.Tab != "kernel" || en.Label != "日志级别" {
			continue
		}
		r.arg = en.Arg()
		tt.Frame()
		tt.Frame()
		if pend := env.RevealPending(); pend != "" {
			t.Errorf("the search does not reach it: %q pending", pend)
		}
		return
	}
	t.Error("日志级别 is not in the search")
}

// TestSearchFindsGeoDatabases: a geo database is found by its name, on a
// computer and on a phone, and opens at its row.
func TestSearchFindsGeoDatabases(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormPhone} {
		for query, want := range map[string]string{"asn": "ASN 数据库", "geoip": "GeoIP 数据库", "geosite": "GeoSite 数据库", "mmdb": "MMDB 数据库"} {
			e, _ := testEnv(fake.NewInstant())
			e.Mobile, e.Phone = form != env.FormDesktop, form == env.FormPhone
			p := New(e)
			p.query = query
			tt := ui.NewTester(envtest.Themed(form, p.View), 1000, 1400)
			tt.Frame()
			if err := tt.Click(want); err != nil {
				t.Errorf("form %v: %s finds %q", form, query, tt.Texts())
				continue
			}
			tt.Frame()
			tt.Frame()
			if p.Tab() != "kernel" || p.finding() || !tt.HasText(want) || env.RevealPending() != "" {
				t.Errorf("form %v: %s opens %s, %q pending", form, query, p.Tab(), env.RevealPending())
			}
		}
	}
}
