package subs

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// TestDialogsAboveKeyboard: on a phone the import and edit dialogs stay
// between the status bar and the keyboard, their buttons in full, however
// much the dialog holds.
func TestDialogsAboveKeyboard(t *testing.T) {
	if !env.PhoneUI {
		t.Skip("no phone interface in this build")
	}
	long := strings.Repeat("内核启动失败：无法启动系统 VPN。", 12)
	for _, sc := range []struct {
		name            string
		w, h            int
		top, keys, home float32
	}{
		{"iPhone", 402, 874, 62, 336, 34},
		{"iPhone SE", 375, 667, 20, 260, 0},
		{"Android", 360, 780, 24, 330, 24},
	} {
		for _, d := range []struct {
			name, submit string
			open         func(p *Page)
		}{
			{"import", "导入", func(p *Page) { p.imp = importDialog{open: true} }},
			{"import advanced", "导入", func(p *Page) { p.imp = importDialog{open: true, advanced: true} }},
			{"import failed", "导入", func(p *Page) {
				p.imp = importDialog{open: true, advanced: true, url: "https://a", phase: phaseError, err: long, fail: long}
			}},
			{"aggregate patterns", "保存", func(p *Page) { p.openAggregate(nil); p.agg.dlg.auto = true }},
			{"aggregate renames", "应用", func(p *Page) {
				p.openAggregate(nil)
				p.agg.dlg.batch, p.agg.dlg.renames = true, make([]model.RenameRule, 8)
			}},
			{"aggregate group", "保存", func(p *Page) { p.openAggregate(nil); p.agg.dlg.openGroup(p.agg.spec, -1) }},
			{"edit", "保存", func(p *Page) {
				p.edit = editDialog{open: true, isURL: true, name: "A", url: "https://a", urlErr: long, timeoutErr: long}
			}},
		} {
			t.Run(fmt.Sprintf("%s/%s", sc.name, d.name), func(t *testing.T) {
				e, _ := testEnv(fake.NewInstant())
				e.SetForm(env.FormPhone)
				p := New(e)
				d.open(p)
				tt := envtest.NewSketchTester(t, envtest.Themed(env.FormPhone, p.View), sc.w, sc.h)
				check := func(bottom float32) {
					t.Helper()
					tt.SetInsets(sc.top, 0, bottom, 0)
					for range 3 {
						tt.Frame()
						envtest.Pass(tt, time.Second)
					}
					inside := func(what string, b ui.Rect) {
						t.Helper()
						if b.Y < sc.top || b.Y+b.H > float32(sc.h)-bottom {
							t.Errorf("%s: %+v, outside %v–%v", what, b, sc.top, float32(sc.h)-bottom)
						}
					}
					for _, a := range tt.AccessAll() {
						// (The sheet's ground goes on under the home indicator
						// and the keyboard.)
						if a.Role == ui.RoleDialog && a.Bounds.Y < sc.top {
							t.Errorf("dialog: %+v, over the status bar", a.Bounds)
						}
					}
					for _, name := range []string{"取消", d.submit} {
						b, ok := tt.AccessByRole(ui.RoleButton, name)
						if !ok {
							t.Fatalf("no button %s", name)
						}
						inside(name, b.Bounds)
						if b.Bounds.H < env.TouchSize-0.5 {
							t.Errorf("%s is %v high", name, b.Bounds.H)
						}
					}
				}
				check(sc.home)
				check(sc.keys)
			})
		}
	}
}

// TestDialogErrorShows: an error under the fields scrolls into sight when it
// comes up, on a screen too low for the whole dialog.
func TestDialogErrorShows(t *testing.T) {
	if !env.PhoneUI {
		t.Skip("no phone interface in this build")
	}
	e, _ := testEnv(fake.NewInstant())
	e.SetForm(env.FormPhone)
	p := New(e)
	p.imp = importDialog{open: true, advanced: true, url: "example.com"}
	tt := envtest.NewSketchTester(t, envtest.Themed(env.FormPhone, p.View), 375, 667)
	tt.SetInsets(20, 0, 260, 0)
	tt.Frame()
	envtest.Pass(tt, time.Second)
	tt.Frame()
	if err := tt.Click("导入"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
		envtest.Pass(tt, time.Second)
	}
	msg, ok := tt.Find(p.imp.err)
	ok2 := false
	var button ui.Rect
	if a, found := tt.AccessByRole(ui.RoleButton, "导入"); found {
		button, ok2 = a.Bounds, true
	}
	if p.imp.err == "" || !ok || !ok2 || msg.H == 0 || msg.Y < 20 || msg.Y+msg.H > button.Y || button.Y+button.H > 667-260 {
		t.Fatalf("error %q at %+v (%v), over the buttons at %+v and those over the keyboard", p.imp.err, msg, ok, button)
	}
}

// TestDialogTapKeepsKeyboard: a tap on a dialog's button counts while the
// keyboard is up. Were the button to take the focus from the field, the
// keyboard would go as the finger comes down, and the dialog move the button
// from under it.
func TestDialogTapKeepsKeyboard(t *testing.T) {
	if !env.PhoneUI {
		t.Skip("no phone interface in this build")
	}
	const w, h, top, keys, home = 402, 874, 62, 336, 34
	for _, d := range []struct {
		name, field string
		open        func(p *Page) *bool
	}{
		{"import", "订阅链接", func(p *Page) *bool { p.imp = importDialog{open: true}; return &p.imp.open }},
		{"edit", "名称", func(p *Page) *bool {
			p.edit = editDialog{open: true, isURL: true, name: "A", url: "https://a"}
			return &p.edit.open
		}},
	} {
		t.Run(d.name, func(t *testing.T) {
			e, _ := testEnv(fake.NewInstant())
			e.SetForm(env.FormPhone)
			p := New(e)
			open := d.open(p)
			tt := envtest.NewSketchTester(t, envtest.Themed(env.FormPhone, p.View), w, h)
			// The keyboard is up while a field takes text.
			follow := func() bool {
				up, _ := tt.TextInputActive()
				if up {
					tt.SetInsets(top, 0, keys, 0)
				} else {
					tt.SetInsets(top, 0, home, 0)
				}
				tt.Frame()
				envtest.Pass(tt, time.Second)
				return up
			}
			field := d.field
			tt.Frame()
			envtest.Pass(tt, time.Second)
			if follow() {
				t.Fatal("the dialog brings the keyboard by itself")
			}
			if in, ok := tt.AccessByRole(ui.RoleTextField, field); !ok {
				t.Fatalf("no field: %q", tt.Texts())
			} else {
				tt.ClickAt(in.Bounds.X+in.Bounds.W/2, in.Bounds.Y+in.Bounds.H/2)
			}
			if !follow() {
				t.Fatal("no field takes text")
			}
			tap := func(role ui.Role, name string) {
				t.Helper()
				b, ok := tt.AccessByRole(role, name)
				if !ok {
					t.Fatalf("no %s", name)
				}
				x, y := b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2
				tt.FingerDown(x, y)
				follow()
				// (A button shrinks a little while it is pressed.)
				if now, _ := tt.AccessByRole(role, name); math.Abs(float64(now.Bounds.Y-b.Bounds.Y)) > 1 {
					t.Errorf("%s went from %v to %v under the finger", name, b.Bounds.Y, now.Bounds.Y)
				}
				tt.FingerUp(x, y)
				tt.Frame()
			}
			if d.name == "import" {
				tap(ui.RoleSwitch, "导入后立即使用")
				if !p.imp.use {
					t.Error("the tap on the switch was lost")
				}
			}
			tap(ui.RoleButton, "取消")
			if *open {
				t.Fatal("the tap on 取消 was lost")
			}
			if follow() {
				t.Error("the keyboard stays without the dialog")
			}
		})
	}
}

// TestAggregateTapWithKeyboard: with the keyboard up the first tap on a button
// at the end of the aggregate editor counts, though the keyboard then goes and
// the button moves down, and it has what is still composed.
func TestAggregateTapWithKeyboard(t *testing.T) {
	if !env.PhoneUI {
		t.Skip("no phone interface in this build")
	}
	for _, x := range []struct {
		form env.Form
		w, h int
		keys float32
	}{{env.FormPhone, 402, 874, 336}, {env.FormTablet, 1180, 820, 400}} {
		for _, button := range []string{"生成配置", "导入 Lanflow", "保存为模板"} {
			if x.form == env.FormPhone && button == "保存为模板" {
				continue // in the ⋯, which the keyboard does not move
			}
			for _, composed := range []string{"", "机场"} {
				t.Run(fmt.Sprintf("%v/%s/%q", x.form, button, composed), func(t *testing.T) {
					api := fake.NewInstant()
					e, _ := testEnv(api)
					e.SetForm(x.form)
					p := NewAggregates(e)
					p.openAggregate(nil)
					d := &p.agg
					const url = "https://air.example.com/"
					d.sources[0].url = url
					d.name = "我的"
					tt := envtest.NewSketchTester(t, envtest.Themed(x.form, p.View), x.w, x.h)
					// The keyboard is up while a field takes text.
					follow := func() bool {
						up := false
						for range 3 {
							if up, _ = tt.TextInputActive(); up {
								tt.SetInsets(24, 0, x.keys, 0)
							} else {
								tt.SetInsets(24, 0, 20, 0)
							}
							tt.Frame()
							envtest.Pass(tt, time.Second)
						}
						return up
					}
					follow()
					f, ok := tt.AccessByRole(ui.RoleTextField, "订阅链接")
					if !ok {
						t.Fatalf("no field: %q", tt.Texts())
					}
					tt.ClickAt(f.Bounds.X+f.Bounds.W/2, f.Bounds.Y+f.Bounds.H/2)
					if !follow() {
						t.Fatal("no keyboard")
					}
					tt.Key(0, ui.KeyEnd)
					tt.Type("A")
					tt.Compose(composed, 2)
					follow()
					b, ok := tt.AccessByRole(ui.RoleButton, button)
					if !ok || b.Bounds.Y+b.Bounds.H > float32(x.h)-x.keys {
						t.Fatalf("button %+v", b)
					}
					bx, by := b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2
					tt.FingerDown(bx, by)
					follow()
					tt.FingerUp(bx, by)
					up := follow()
					want := url + "A" + composed
					switch button {
					case "生成配置":
						if d.preview == nil || d.previewOf.Sources[0].URL != want {
							t.Errorf("built %+v of %+v, error %q", d.preview, d.previewOf.Sources, d.err)
						}
					case "导入 Lanflow":
						if d.open || d.err != "" {
							t.Fatalf("not saved: %q", d.err)
						}
						for _, s := range api.Subscriptions() {
							if s.Source == model.SourceAggregate {
								p.openAggregate(&s)
							}
						}
						if got := p.agg.sources[0].url; got != want {
							t.Errorf("saved with the link %q, want %q", got, want)
						}
					case "保存为模板":
						if !d.dlg.saveTpl || !up || d.sources[0].url != want {
							t.Fatalf("dialog %v, keyboard %v, link %q", d.dlg.saveTpl, up, d.sources[0].url)
						}
						tt.Type("模板") // into the dialog
						tt.Frame()
						if d.sources[0].url != want || d.dlg.tplName == d.dlg.tplFilled {
							t.Errorf("typed into %q, the dialog has %q", d.sources[0].url, d.dlg.tplName)
						}
					}
				})
			}
		}
	}
}

// TestAggregateSearchLeftComposing: the editor's searches that are plain
// fields drop the narrow spaces of Pinyin left as it was composed, as
// env.SearchBox does.
func TestAggregateSearchLeftComposing(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	p := NewAggregates(e)
	p.openAggregate(nil)
	d := &p.agg
	g := &model.AggregateGroupView{Name: "组"}
	for i := range aggMemberSearch + 1 {
		g.List = append(g.List, model.AggregateMember{Name: fmt.Sprint("节点", i), Ref: fmt.Sprint(i)})
	}
	for _, x := range []struct {
		label string
		draw  func(c *ui.Context)
		query func() string
	}{
		{"搜索节点", func(c *ui.Context) { p.phoneSearch(c, "q", &d.nodeQ, "", "搜索节点") }, func() string { return d.nodeQ }},
		{"搜索成员", func(c *ui.Context) { p.aggGroupMembers(c, g) }, func() string { return d.memberQ["组"] }},
	} {
		tt := envtest.NewSketchTester(t, envtest.Themed(env.FormTablet, func(c *ui.Context) {
			ui.Column(c).Children(func() {
				env.Input(c.Key("other"), new(string), "").Label("名称")
				x.draw(c)
			})
		}), 600, 1200)
		tt.Frame()
		for _, label := range []string{x.label, "名称"} {
			f, ok := tt.AccessByRole(ui.RoleTextField, label)
			if !ok {
				t.Fatalf("no field %s: %q", label, tt.Texts())
			}
			tt.ClickAt(f.Bounds.X+f.Bounds.W/2, f.Bounds.Y+f.Bounds.H/2)
			if label == x.label {
				tt.Compose("go\u2006o", 4)
			}
			tt.Frame()
		}
		if got := x.query(); got != "goo" {
			t.Errorf("%s: left with %q", x.label, got)
		}
	}
}

// TestLinkLeftComposing: a link whose end was left as Pinyin was composed is
// saved without the input method's narrow spaces, whether a button, the focus
// leaving or Enter ends it.
func TestLinkLeftComposing(t *testing.T) {
	if !env.PhoneUI {
		t.Skip("no phone interface in this build")
	}
	const typed, composed, want = "https://a.test/s", "u\u2006b", "https://a.test/sub"
	for _, x := range []struct {
		form env.Form
		w, h int
		keys float32
	}{{env.FormPhone, 402, 874, 336}, {env.FormTablet, 1180, 820, 400}} {
		for _, dialog := range []bool{true, false} { // 导入订阅, or the aggregate editor
			for _, end := range []string{"button", "elsewhere", "enter"} {
				t.Run(fmt.Sprintf("%v/import %v/%s", x.form, dialog, end), func(t *testing.T) {
					api := fake.NewInstant()
					e, _ := testEnv(api)
					e.SetForm(x.form)
					p, button, other := New(e), "导入", "名称"
					p.imp = importDialog{open: true, url: typed}
					link := &p.imp.url
					if !dialog {
						p, button, other = NewAggregates(e), "导入 Lanflow", "名称"
						if x.form == env.FormTablet { // 名称 is folded away
							other = "节点链接"
						}
						p.openAggregate(nil)
						p.agg.sources[0].url, p.agg.name = typed, "我的"
						link = &p.agg.sources[0].url
					}
					p.SetAsync(func(fn func()) { fn() }, nil)
					tt := envtest.NewSketchTester(t, envtest.Themed(x.form, p.View), x.w, x.h)
					step := func() {
						for range 3 {
							bottom := float32(20)
							if up, _ := tt.TextInputActive(); up {
								bottom = x.keys
							}
							tt.SetInsets(24, 0, bottom, 0)
							tt.Frame()
							envtest.Pass(tt, time.Second)
						}
					}
					tap := func(role ui.Role, name string) {
						t.Helper()
						a, ok := tt.AccessByRole(role, name)
						if !ok {
							t.Fatalf("no %s: %q", name, tt.Texts())
						}
						x, y := a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2
						tt.FingerDown(x, y)
						tt.FingerUp(x, y)
						step()
					}
					step()
					tap(ui.RoleTextField, "订阅链接")
					tt.Key(0, ui.KeyEnd)
					tt.Compose(composed, 3)
					step()
					if *link != typed {
						t.Fatalf("composing, the field holds %q", *link)
					}
					switch end {
					case "button":
						tap(ui.RoleButton, button)
					case "elsewhere":
						tap(ui.RoleTextField, other)
						if *link != want {
							t.Fatalf("left with %q", *link)
						}
						tap(ui.RoleButton, button)
					case "enter":
						tt.Type(composed) // the input method commits
						tt.Key(0, ui.KeyEnter)
						step()
						if !dialog { // Enter does not submit there
							if *link != want {
								t.Fatalf("left with %q", *link)
							}
							tap(ui.RoleButton, button)
						}
					}
					for _, s := range api.Subscriptions() {
						if dialog && s.URL == want {
							return
						}
						if !dialog && s.Source == model.SourceAggregate {
							p.openAggregate(&s)
							if p.agg.sources[0].url == want {
								return
							}
						}
					}
					t.Errorf("not saved with the link %q: it holds %q, error %q %q", want, *link, p.imp.err, p.agg.err)
				})
			}
		}
	}
}
