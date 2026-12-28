package ruleform

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

func testEnv(f *fake.Fake) *env.Env {
	return &env.Env{API: f, Kit: env.Basic(), Mac: true,
		Navigate: func(env.Page, string) {},
		Arg:      func(env.Page) string { return "" },
		Toast:    func(string, bool) {},
		Run:      func(job func() error, _ string) { _ = job() },
		Confirm:  func(_, _, _ string, _ bool, onOK func()) { onOK() },
		Redraw:   func() {},
	}
}

// The dialog refuses what the service refuses, in the same words, before it
// asks the service.
func TestValidateIsTheServiceCheck(t *testing.T) {
	for _, r := range []model.CustomRule{
		{Type: "DOMAIN-SUFFIX", Payload: "*.Google.com", Target: "DIRECT"},
		{Type: "DOMAIN-SUFFIX", Payload: "例子.中国", Target: "DIRECT"},
		{Type: "DOMAIN-SUFFIX", Payload: "a.*.com", Target: "DIRECT"},
		{Type: "DOMAIN", Payload: "*.google.com", Target: "DIRECT"},
		{Type: "DOMAIN-KEYWORD", Payload: "谷歌", Target: "DIRECT"},
		{Type: "IP-CIDR", Payload: "1.2.3.0/08", Target: "DIRECT"},
		{Type: "IP-CIDR", Payload: "::ffff:1.2.3.4", Target: "DIRECT"},
		{Type: "PROCESS-NAME", Payload: "Google Chrome", Target: "DIRECT"},
		{Type: "GEOSITE", Payload: "cn", Target: "DIRECT"},
		{Type: "DOMAIN", Payload: "a.com"},
	} {
		want := ""
		if _, err := app.NormalizeCustomRule(r); err != nil {
			want = err.Error()
		}
		if got := Validate(r); got != want {
			t.Errorf("Validate(%+v) = %q, want %q", r, got, want)
		}
	}
}

func TestSaveNormalizesAndExplains(t *testing.T) {
	f := fake.NewInstant()
	e := testEnv(f)
	var form Form
	form.Open(model.CustomRule{Type: "DOMAIN-SUFFIX", Payload: " *.例子.中国 ", Target: "DIRECT"})
	tt := ui.NewTester(func(c *ui.Context) { form.View(c, e) }, 800, 600)
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	if form.IsOpen() {
		t.Fatalf("not saved: %s", form.Error())
	}
	saved := f.CustomRules()[0]
	if saved.Payload != "xn--fsqu00a.xn--fiqs8s" {
		t.Fatalf("saved %+v", saved)
	}

	form.Open(model.CustomRule{ID: saved.ID, Type: "DOMAIN", Payload: "*.google.com", Target: "REJECT"})
	tt.Frame()
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	if !form.IsOpen() || !strings.Contains(form.Error(), "请把类型改为「域名后缀」，内容写 google.com") || !tt.HasText(form.Error()) {
		t.Fatalf("open %v, error %q, shown %q", form.IsOpen(), form.Error(), tt.Texts())
	}
	if f.CustomRules()[0] != saved {
		t.Fatalf("the refused rule was saved: %+v", f.CustomRules()[0])
	}
}

// manyGroups has more groups than a menu is for.
type manyGroups struct{ *fake.Fake }

func (a manyGroups) Proxies() model.ProxySnapshot {
	px := a.Fake.Proxies()
	for i := range 10 {
		g := px.Groups[0]
		g.Name = fmt.Sprintf("分组 %02d", i+1)
		px.Groups = append(px.Groups, g)
	}
	return px
}

// The target chosen from a list, which on a phone takes the form's place for
// that while, is the one the form shows and saves.
func TestTargetFromList(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		for _, typed := range []bool{false, true} {
			f := fake.NewInstant()
			e := testEnv(f)
			e.API = manyGroups{f}
			var rule Form
			rule.Open(model.CustomRule{Type: "DOMAIN", Payload: "a.com", Target: "DIRECT"})
			w, h := 900, 800
			if form == env.FormPhone {
				w, h = 390, 844
			}
			tt := ui.NewTester(envtest.Themed(form, func(c *ui.Context) { rule.View(c, e) }), w, h)
			settle := func() {
				for range 14 {
					tt.Advance(50 * time.Millisecond)
				}
				tt.Frame()
			}
			click := func(role ui.Role, name string) {
				t.Helper()
				a, ok := tt.AccessByRole(role, name)
				if !ok {
					t.Fatalf("form %v: no %q: %q", form, name, tt.Texts())
				}
				tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
				settle()
			}
			settle()
			click(ui.RolePopUpButton, "走向")
			if typed {
				click(ui.RoleTextField, "搜索")
				tt.Type("07")
				settle()
			}
			click(ui.RoleRadio, "分组 07")
			if a, _ := tt.AccessByRole(ui.RolePopUpButton, "走向"); a.Value != "分组 07" {
				t.Errorf("form %v, typed %v: the form shows %q", form, typed, a.Value)
			}
			click(ui.RoleButton, "保存")
			if got := f.CustomRules(); rule.IsOpen() || len(got) == 0 || got[0].Target != "分组 07" {
				t.Errorf("form %v, typed %v: saved %+v, open %v, %s", form, typed, got, rule.IsOpen(), rule.Error())
			}
		}
	}
}

// liveGroups has the groups that names has at the time.
type liveGroups struct {
	*fake.Fake
	names *[]string
}

func (a liveGroups) Proxies() model.ProxySnapshot {
	px := a.Fake.Proxies()
	g := px.Groups[0]
	px.Groups = nil
	for _, name := range *a.names {
		g.Name = name
		px.Groups = append(px.Groups, g)
	}
	return px
}

// Groups may go while the list of targets is open: one that is gone is not
// taken, and of few left the choice is, once.
func TestTargetGone(t *testing.T) {
	groups := func(n int) (names []string) {
		for i := range n {
			names = append(names, fmt.Sprintf("分组 %02d", i+1))
		}
		return names
	}
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		for _, left := range []int{14, 3, 0} {
			for _, choice := range []string{"分组 15", "拒绝"} {
				t.Run(fmt.Sprintf("form %v/%d left/%s", form, left, choice), func(t *testing.T) {
					f, live := fake.NewInstant(), groups(15)
					e := testEnv(f)
					e.API = liveGroups{f, &live}
					var rule Form
					rule.Open(model.CustomRule{Type: "DOMAIN", Payload: "a.com", Target: "DIRECT"})
					w, h := 900, 800
					if form == env.FormPhone {
						w, h = 390, 844
					}
					tt := ui.NewTester(envtest.Themed(form, func(c *ui.Context) { ui.Box(c).Fill(); rule.View(c, e) }), w, h)
					settle := func() {
						tt.Frame()
						for range 14 {
							tt.Advance(50 * time.Millisecond)
						}
						tt.Frame()
					}
					click := func(role ui.Role, name string) {
						t.Helper()
						a, ok := tt.AccessByRole(role, name)
						if !ok {
							t.Fatalf("no %q: %q", name, tt.Texts())
						}
						tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
						settle()
					}
					shows := func(when, want string) {
						t.Helper()
						a, ok := tt.AccessByRole(ui.RolePopUpButton, "走向")
						if !ok {
							a, _ = tt.AccessByRole(ui.RoleMenuButton, "走向")
						}
						if a.Value != want {
							t.Errorf("%s the form shows %q, want %q", when, a.Value, want)
						}
					}
					settle()
					click(ui.RolePopUpButton, "走向")
					live = groups(left)
					settle()
					want, target := "拒绝", "REJECT"
					if choice != "拒绝" {
						want, target = "直连", "DIRECT"
					}
					if _, ok := tt.AccessByRole(ui.RoleRadio, choice); ok {
						click(ui.RoleRadio, choice)
					} else if choice == "拒绝" || form == env.FormPhone {
						t.Fatalf("no %q in the list: %q", choice, tt.Texts())
					} else {
						tt.Key(0, ui.KeyEscape)
						settle()
					}
					shows("chosen,", want)
					live = groups(15)
					settle()
					shows("with all groups back,", want)
					click(ui.RoleButton, "保存")
					if got := f.CustomRules(); rule.IsOpen() || len(got) == 0 || got[0].Target != target {
						t.Errorf("saved %+v, open %v, %s", got, rule.IsOpen(), rule.Error())
					}
				})
			}
		}
	}
}

// 走向 is a list to search however few there are, and 删除 is last, in a block
// of its own.
func TestTargetSearch(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		f := fake.NewInstant()
		e := testEnv(f)
		var deleted []model.CustomRule
		rule := Form{OnDelete: func(r model.CustomRule) { deleted = append(deleted, r) }}
		saved := f.CustomRules()[0]
		saved.Target = "DIRECT"
		rule.Open(saved)
		w, h := 900, 800
		if form == env.FormPhone {
			w, h = 390, 844
		}
		tt := ui.NewTester(envtest.Themed(form, func(c *ui.Context) { rule.View(c, e) }), w, h)
		settle := func() {
			for range 14 {
				tt.Advance(50 * time.Millisecond)
			}
			tt.Frame()
		}
		click := func(role ui.Role, name string) {
			t.Helper()
			a, ok := tt.AccessByRole(role, name)
			if !ok {
				t.Fatalf("form %v: no %q: %q", form, name, tt.Texts())
			}
			tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
			settle()
		}
		settle()
		del, ok := tt.AccessByRole(ui.RoleButton, "删除")
		target, _ := tt.AccessByRole(ui.RolePopUpButton, "走向")
		if !ok || del.Bounds.Y < target.Bounds.Y+target.Bounds.H+12 {
			t.Errorf("form %v: 删除 at %v, 走向 at %v", form, del.Bounds, target.Bounds)
		}
		click(ui.RolePopUpButton, "走向")
		click(ui.RoleTextField, "搜索")
		tt.Type("拒")
		settle()
		if _, ok := tt.AccessByRole(ui.RoleRadio, "直连"); ok {
			t.Errorf("form %v: the search leaves 直连", form)
		}
		click(ui.RoleRadio, "拒绝")
		if got := rule.Rule().Target; got != "REJECT" {
			t.Errorf("form %v: target %q", form, got)
		}
		click(ui.RoleButton, "删除")
		if rule.IsOpen() || len(deleted) != 1 || deleted[0] != saved {
			t.Errorf("form %v: open %v, deleted %+v", form, rule.IsOpen(), deleted)
		}
	}
}

// TestSaveAsks: a rule that needs the keychain to be stored has the user asked,
// and is stored then. A no is said in the dialog, which stays as it is.
func TestSaveAsks(t *testing.T) {
	a := envtest.NewLocked()
	e := testEnv(a.Fake)
	e.API = a
	asked := 0
	e.Confirm = func(_, _, _ string, _ bool, ok func()) { asked++; ok() }
	var f Form
	f.Open(model.CustomRule{Type: "DOMAIN", Payload: "asks.example.com", Target: "DIRECT"})
	tt := ui.NewTester(func(c *ui.Context) { f.View(c, e) }, 800, 600)
	had := len(a.CustomRules())
	a.Ask = a.Refuse
	f.save(e)
	tt.Frame()
	if asked != 1 || !f.open || f.saving || f.rule.Payload != "asks.example.com" || f.err != "钥匙串没有授权" || len(a.CustomRules()) != had {
		t.Fatalf("a no: asked %d times, %+v", asked, f)
	}
	a.Ask = nil
	f.save(e)
	if asked != 2 || f.open || len(a.CustomRules()) != had+1 {
		t.Errorf("a yes: asked %d times, %+v", asked, f)
	}
}
