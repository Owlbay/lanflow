package settings

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// notifyForms are the devices, with the switches of 系统通知 each has.
var notifyForms = []struct {
	name   string
	form   env.Form
	mobile bool
	look   mobile.Look
	rows   []string
}{
	{"desktop", env.FormDesktop, false, mobile.Automatic, []string{"连接中断", "订阅与同步", "Agent 请求授权"}},
	{"iphone", env.FormPhone, true, mobile.Cupertino, []string{"连接中断"}},
	{"ipad", env.FormTablet, true, mobile.Cupertino, []string{"连接中断"}},
	{"android", env.FormPhone, true, mobile.Material, []string{"连接中断", "订阅与同步", "通知栏实时速度"}},
	{"android tablet", env.FormTablet, true, mobile.Material, []string{"连接中断", "订阅与同步", "通知栏实时速度"}},
}

// notifyPage is 常规 over a system where the permission stands at st.
type notifyPage struct {
	*envtest.Perms
	env *env.Env
	rec *rec
	tt  *ui.Tester
}

func newNotifyPage(t *testing.T, form env.Form, onPhone bool, look mobile.Look, st perm.State) *notifyPage {
	t.Helper()
	mobile.SetLook(look)
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	api := envtest.NewPerms()
	api.SetPermission(perm.Notifications, st, false)
	e, r := testEnv(api.Fake)
	e.API = api
	e.SetForm(form)
	e.Mobile, e.Phone, e.Mac = onPhone, form == env.FormPhone, !onPhone
	p := New(e)
	r.arg = "general"
	w := 1000
	if form == env.FormPhone {
		w = 390
	}
	n := &notifyPage{api, e, r, envtest.NewSketchTester(t, envtest.Themed(form, p.View), w, 2400)}
	n.frames()
	return n
}

func (n *notifyPage) frames() {
	for range 3 {
		n.tt.Frame()
	}
}

// asked are the calls about the permission since, but the looks at it.
func (n *notifyPage) asked() []string {
	return slices.DeleteFunc(n.Calls(), func(c string) bool { return c == "recheck" })
}

func (n *notifyPage) toggle(t *testing.T, name string) {
	t.Helper()
	clickRole(t, n.tt, ui.RoleSwitch, name)
	n.frames()
}

// on are the switches of 系统通知 that show on.
func (n *notifyPage) on(t *testing.T, rows []string) (on []string) {
	t.Helper()
	for _, name := range rows {
		a, ok := n.tt.AccessByRole(ui.RoleSwitch, name)
		if !ok {
			t.Fatalf("no switch %q: %q", name, n.tt.Texts())
		}
		if a.Checked {
			on = append(on, name)
		}
	}
	return on
}

// TestNotifySwitches: each device has its own, all on where the system lets
// Lanflow notify, and all off, whatever is stored, where it does not.
func TestNotifySwitches(t *testing.T) {
	for _, f := range notifyForms {
		for _, st := range []perm.State{perm.NotNeeded, perm.Allowed, perm.NotAsked, perm.Denied, perm.Blocked, perm.Restricted, perm.Unknown} {
			t.Run(f.name+" "+string(st), func(t *testing.T) {
				n := newNotifyPage(t, f.form, f.mobile, f.look, st)
				var want []string
				if st.Given() {
					want = f.rows
				}
				if got := n.on(t, f.rows); !slices.Equal(got, want) {
					t.Errorf("on: %q, want %q", got, want)
				}
				for _, g := range notifyForms {
					for _, name := range g.rows {
						if n.tt.HasText(name) != slices.Contains(f.rows, name) {
							t.Errorf("%q shows: %v", name, n.tt.HasText(name))
						}
					}
				}
				refused := st == perm.Denied || st == perm.Blocked || st == perm.Restricted
				if n.tt.HasText("通知未允许") != refused {
					t.Errorf("通知未允许 shows: %v", !refused)
				}
				if got := n.asked(); len(got) != 0 {
					t.Errorf("asked for %q before a click", got)
				}
			})
		}
	}
}

// TestCaptureNotUnderNotify: 抓包, a card without a title, comes right after the
// first one, which has none either, and not under the title of 系统通知.
func TestCaptureNotUnderNotify(t *testing.T) {
	for _, f := range notifyForms {
		t.Run(f.name, func(t *testing.T) {
			n := newNotifyPage(t, f.form, f.mobile, f.look, perm.Allowed)
			want := []string{"语言", "抓包（HTTPS 解密）", "系统通知", "菜单栏显示", "全局快捷键", "数据"}
			if f.mobile {
				want = []string{"语言", "抓包（HTTPS 解密）", "系统通知", "数据"}
			}
			if f.look == mobile.Material { // no 抓包 there
				want = []string{"语言", "电池管理", "系统通知", "数据"}
			}
			top := float32(-1)
			for _, text := range want {
				r, ok := n.tt.Find(text)
				if !ok || r.Y <= top {
					t.Fatalf("%q at %+v (%v), want %q from the top: %q", text, r, ok, want, n.tt.Texts())
				}
				top = r.Y
			}
		})
	}
}

// TestNotifySwitchAsks: a click on one asks the system, and turns on that one
// alone once it is allowed. A refusal leaves all of them off, with the way out
// there is; what was clicked is on once that led to it.
func TestNotifySwitchAsks(t *testing.T) {
	for _, f := range notifyForms {
		for _, row := range f.rows {
			t.Run(f.name+" "+row, func(t *testing.T) {
				// 通知栏实时速度 is as it was, unless clicked: its default is on.
				alone := []string{row}
				if row != "通知栏实时速度" && slices.Contains(f.rows, "通知栏实时速度") {
					alone = append(alone, "通知栏实时速度")
				}

				n := newNotifyPage(t, f.form, f.mobile, f.look, perm.NotAsked)
				n.toggle(t, row)
				if got := n.asked(); !slices.Equal(got, []string{"request notifications"}) {
					t.Fatalf("a click asked for %q", got)
				}
				if got := n.on(t, f.rows); !slices.Equal(got, alone) {
					t.Fatalf("allowed: on %q, want %q", got, alone)
				}

				for _, st := range []perm.State{perm.Denied, perm.Blocked} {
					n := newNotifyPage(t, f.form, f.mobile, f.look, perm.NotAsked)
					was := n.Settings()
					n.Answer = func(id app.Permission, _ app.PermissionOp) error {
						n.SetPermission(id, st, false)
						return &app.AuthError{Permission: id, State: st}
					}
					n.toggle(t, row)
					n.asked()
					if got := n.on(t, f.rows); len(got) != 0 {
						t.Errorf("%s: on %q", st, got)
					}
					if now := n.Settings(); now.Notify != was.Notify || now.Android.NotifySpeed != was.Android.NotifySpeed {
						t.Errorf("%s: a refusal changed the settings", st)
					}
					button, does := "重试", "request notifications"
					if st == perm.Blocked {
						button, does = "打开系统设置", "settings notifications"
						if f.mobile {
							button = i18n.T("打开系统设置|手机")
						}
					}
					if !n.tt.HasText("通知未允许") || !n.tt.HasText("断线和更新失败只在应用内显示") || !n.tt.HasText(button) {
						t.Fatalf("%s: does not say so with %q: %q", st, button, n.tt.Texts())
					}
					for _, other := range []string{"重试", "打开系统设置", i18n.T("打开系统设置|手机")} {
						if other != button && n.tt.HasText(other) {
							t.Errorf("%s: %q as well", st, other)
						}
					}
					if len(n.rec.toasts) != 0 {
						t.Errorf("%s: told %q beside the line", st, n.rec.toasts)
					}
					n.Answer = nil
					if err := n.tt.Click(button); err != nil {
						t.Fatal(err)
					}
					n.frames()
					if got := n.asked(); !slices.Equal(got, []string{does}) {
						t.Errorf("%s: %q did %q", st, button, got)
					}
					if st == perm.Denied {
						if got := n.on(t, f.rows); !slices.Equal(got, alone) {
							t.Errorf("allowed upon 重试: on %q, want %q", got, alone)
						}
					}
				}
			})
		}
	}
}

// TestNotifySwitchBlockedReturn: what was clicked while only the system
// settings could allow it is on once the user comes back from there.
func TestNotifySwitchBlockedReturn(t *testing.T) {
	n := newNotifyPage(t, env.FormDesktop, false, mobile.Automatic, perm.Blocked)
	n.toggle(t, "订阅与同步")
	if got := n.asked(); len(got) != 0 {
		t.Fatalf("asked for %q, which the system does not do", got)
	}
	n.SetPermission(perm.Notifications, perm.Allowed, false)
	n.env.ResumePermitted()
	n.frames()
	rows := notifyForms[0].rows
	if got := n.on(t, rows); !slices.Equal(got, []string{"订阅与同步"}) {
		t.Errorf("on %q", got)
	}
}

// holdPrompt has the system's prompt stay up until answer, which has the
// permission stand at st then.
func (n *notifyPage) holdPrompt() (answer func(st perm.State, err error)) {
	up := false
	var told func(error)
	n.Answer = func(app.Permission, app.PermissionOp) error { up = true; return app.ErrAuthCanceled }
	n.env.RunThen = func(job func() error, done func(error)) {
		var err error
		if job != nil {
			err = job()
		}
		if up {
			up, told = false, done
			n.SetWaiting(perm.Notifications, true)
			return
		}
		done(err)
	}
	return func(st perm.State, err error) {
		n.SetWaiting(perm.Notifications, false)
		n.SetPermission(perm.Notifications, st, false)
		told(err)
		n.frames()
	}
}

// waits are the switches of 系统通知 that wait for the system.
func (n *notifyPage) waits(rows []string) (waits []string) {
	for _, name := range rows {
		if a, _ := n.tt.AccessByRole(ui.RoleSwitch, name); a.Busy {
			waits = append(waits, name)
		}
	}
	return waits
}

// TestNotifySwitchesTogether: those clicked while one answer is waited for all
// wait, and are on once it is yes, and no other. A click on one that waits takes
// that back, and with the last the prompt.
func TestNotifySwitchesTogether(t *testing.T) {
	refused := func(st perm.State) error { return &app.AuthError{Permission: perm.Notifications, State: st} }
	for _, f := range []int{0, 3} { // desktop, android
		f := notifyForms[f]
		a, b, last := f.rows[0], f.rows[1], f.rows[2]
		// 通知栏实时速度 is as it was, unless clicked: here it was off.
		page := func(st perm.State) *notifyPage {
			n := newNotifyPage(t, f.form, f.mobile, f.look, st)
			was := n.Settings()
			set := was
			set.Android.NotifySpeed = false
			if err := n.UpdateSettings(was, set); err != nil {
				t.Fatal(err)
			}
			return n
		}
		is := func(t *testing.T, n *notifyPage, when string, waits, on []string) {
			t.Helper()
			if got := n.waits(f.rows); !slices.Equal(got, waits) {
				t.Errorf("%s: %q wait, want %q", when, got, waits)
			}
			if got := n.on(t, f.rows); !slices.Equal(got, on) {
				t.Errorf("%s: on %q, want %q", when, got, on)
			}
		}
		t.Run(f.name+" allowed", func(t *testing.T) {
			n := page(perm.NotAsked)
			answer := n.holdPrompt()
			n.toggle(t, a)
			n.toggle(t, last)
			is(t, n, "clicked", []string{a, last}, nil)
			if got := n.asked(); !slices.Equal(got, []string{"request notifications"}) {
				t.Errorf("asked %q", got)
			}
			answer(perm.Allowed, nil)
			is(t, n, "allowed", nil, []string{a, last})
			// Taken back in the system since: a click is about that one alone.
			n.SetPermission(perm.Notifications, perm.NotAsked, false)
			n.frames()
			n.toggle(t, b)
			answer(perm.Allowed, nil)
			on := []string{b}
			if f.mobile {
				on = append(on, last) // 通知栏实时速度, turned on before
			}
			is(t, n, "the next time", nil, on)
		})
		t.Run(f.name+" one taken back", func(t *testing.T) {
			n := page(perm.NotAsked)
			answer := n.holdPrompt()
			n.toggle(t, a)
			n.toggle(t, b)
			n.asked()
			n.toggle(t, a)
			is(t, n, "taken back", []string{b}, nil)
			if got := n.asked(); len(got) != 0 {
				t.Errorf("one taken back did %q", got)
			}
			answer(perm.Allowed, nil)
			is(t, n, "allowed", nil, []string{b})
		})
		t.Run(f.name+" all taken back", func(t *testing.T) {
			n := page(perm.NotAsked)
			was := n.Settings().Notify
			answer := n.holdPrompt()
			n.toggle(t, a)
			n.toggle(t, b)
			n.asked()
			n.toggle(t, b)
			n.toggle(t, a)
			is(t, n, "taken back", nil, nil)
			if got := n.asked(); !slices.Equal(got, []string{"cancel notifications"}) {
				t.Errorf("all taken back did %q", got)
			}
			answer(perm.NotAsked, app.ErrAuthCanceled)
			if n.Settings().Notify != was {
				t.Error("the settings changed")
			}
			n.toggle(t, last)
			is(t, n, "clicked anew", []string{last}, nil)
			answer(perm.Allowed, nil)
			is(t, n, "allowed", nil, []string{last})
		})
		t.Run(f.name+" called off elsewhere", func(t *testing.T) {
			n := page(perm.NotAsked)
			answer := n.holdPrompt()
			n.toggle(t, a)
			answer(perm.NotAsked, app.ErrAuthCanceled) // in 设置 › 授权
			n.toggle(t, b)
			is(t, n, "clicked", []string{b}, nil)
			answer(perm.Allowed, nil)
			is(t, n, "allowed", nil, []string{b})
		})
		t.Run(f.name+" asked again", func(t *testing.T) {
			n := page(perm.NotAsked)
			answer := n.holdPrompt()
			n.toggle(t, a)
			n.toggle(t, last)
			answer(perm.Denied, refused(perm.Denied))
			is(t, n, "refused", nil, nil)
			if err := n.tt.Click("重试"); err != nil {
				t.Fatal(err)
			}
			n.frames()
			is(t, n, "again", []string{a, last}, nil)
			answer(perm.Allowed, nil)
			is(t, n, "allowed", nil, []string{a, last})
		})
		t.Run(f.name+" allowed in the system settings", func(t *testing.T) {
			n := page(perm.Blocked)
			n.toggle(t, a)
			n.toggle(t, last)
			button := "打开系统设置"
			if f.mobile {
				button = i18n.T("打开系统设置|手机")
			}
			if err := n.tt.Click(button); err != nil {
				t.Fatal(err)
			}
			n.SetPermission(perm.Notifications, perm.Allowed, false)
			n.env.ResumePermitted()
			n.frames()
			is(t, n, "back", nil, []string{a, last})
		})
	}
}

// TestNotifySwitchAfterOffer: 开启 on 概览 is a click on every switch, which 常规
// goes on from.
func TestNotifySwitchAfterOffer(t *testing.T) {
	f := notifyForms[0]
	n := newNotifyPage(t, f.form, f.mobile, f.look, perm.NotAsked)
	answer := n.holdPrompt()
	n.env.AskNotify(n.env.NotifyCategories()...) // overview/notify.go
	n.frames()
	if got := n.waits(f.rows); !slices.Equal(got, f.rows) {
		t.Errorf("%q wait", got)
	}
	n.asked()
	n.toggle(t, f.rows[1])
	if got := n.asked(); len(got) != 0 {
		t.Errorf("one taken back did %q", got)
	}
	answer(perm.Allowed, nil)
	if got, want := n.on(t, f.rows), []string{f.rows[0], f.rows[2]}; !slices.Equal(got, want) {
		t.Errorf("on %q, want %q", got, want)
	}
}

// TestNotifyRetryUnanswered: Android's prompt, closed without an answer after a
// refusal, leaves 重试 about what was clicked.
func TestNotifyRetryUnanswered(t *testing.T) {
	f := notifyForms[3]
	n := newNotifyPage(t, f.form, f.mobile, f.look, perm.NotAsked)
	was := n.Settings()
	set := was
	set.Android.NotifySpeed = false
	if err := n.UpdateSettings(was, set); err != nil {
		t.Fatal(err)
	}
	answer := n.holdPrompt()
	n.toggle(t, f.rows[0])
	answer(perm.Denied, &app.AuthError{Permission: perm.Notifications, State: perm.Denied})
	for i, err := range []error{app.ErrAuthCanceled, nil} {
		if err := n.tt.Click("重试"); err != nil {
			t.Fatal(err)
		}
		n.frames()
		if got := n.waits(f.rows); !slices.Equal(got, f.rows[:1]) {
			t.Errorf("try %d: %q wait", i, got)
		}
		answer([]perm.State{perm.Denied, perm.Allowed}[i], err)
	}
	if got := n.on(t, f.rows); !slices.Equal(got, f.rows[:1]) {
		t.Errorf("on %q", got)
	}
}

// TestNotifySwitchTurns: with the permission a switch is a setting like any
// other, and the system is not asked.
func TestNotifySwitchTurns(t *testing.T) {
	for _, f := range notifyForms {
		n := newNotifyPage(t, f.form, f.mobile, f.look, perm.Allowed)
		for i, row := range f.rows {
			n.toggle(t, row)
			if got := n.on(t, f.rows); !slices.Equal(got, slices.Delete(slices.Clone(f.rows), i, i+1)) {
				t.Errorf("%s: without %s on %q", f.name, row, got)
			}
			n.toggle(t, row)
			if got := n.on(t, f.rows); !slices.Equal(got, f.rows) {
				t.Errorf("%s: with %s again on %q", f.name, row, got)
			}
		}
		if got := n.asked(); len(got) != 0 {
			t.Errorf("%s: asked for %q", f.name, got)
		}
	}
}

// TestNotifyChannelsOff: a switch whose channel is turned off in Android's
// settings is off and says so; a click leads there, and changes nothing here.
func TestNotifyChannelsOff(t *testing.T) {
	const says = "已在系统中关闭"
	for _, f := range notifyForms[3:] {
		for row, off := range map[string]model.AndroidChannels{
			"连接中断":    {ConnOff: true},
			"订阅与同步":   {SubsOff: true},
			"通知栏实时速度": {StatusOff: true},
		} {
			t.Run(f.name+" "+row, func(t *testing.T) {
				n := newNotifyPage(t, f.form, f.mobile, f.look, perm.Allowed)
				if n.tt.HasText(says) {
					t.Fatal("says so of none")
				}
				n.SetAndroidChannels(off)
				n.frames()
				rest := slices.DeleteFunc(slices.Clone(f.rows), func(r string) bool { return r == row })
				if got := n.on(t, f.rows); !slices.Equal(got, rest) || !n.tt.HasText(says) {
					t.Fatalf("on %q, want %q: %q", got, rest, n.tt.Texts())
				}
				for _, a := range n.tt.AccessAll() {
					if a.Role == ui.RoleSwitch && slices.Contains(f.rows, a.Name) && (a.Description == says) != (a.Name == row) {
						t.Errorf("%s: %q", a.Name, a.Description)
					}
				}
				was := n.Settings()
				n.toggle(t, row)
				if got := n.asked(); !slices.Equal(got, []string{"settings notifications"}) {
					t.Errorf("a click did %q", got)
				}
				if now := n.Settings(); now.Notify != was.Notify || now.Android.NotifySpeed != was.Android.NotifySpeed {
					t.Error("a click changed the settings")
				}
				// Without the permission that is what there is to say.
				n.SetPermission(perm.Notifications, perm.Denied, false)
				n.frames()
				if n.tt.HasText(says) {
					t.Error("says so without the permission")
				}
			})
		}
	}
}

// TestCloseWindowSetting: 关闭窗口时 is an answer too: the window does not ask
// any more.
func TestCloseWindowSetting(t *testing.T) {
	n := newNotifyPage(t, env.FormDesktop, false, mobile.Automatic, perm.NotNeeded)
	for _, c := range []struct{ from, label, want string }{
		{"隐藏到菜单栏", "退出 Lanflow", model.CloseQuits}, {"退出 Lanflow", "隐藏到菜单栏", model.CloseHides}} {
		for _, text := range []string{c.from, c.label} { // the menu, and the choice in it
			if err := n.tt.Click(text); err != nil {
				t.Fatalf("%v: %q", err, n.tt.Texts())
			}
			n.frames()
		}
		if s := n.Settings(); s.CloseWindow != c.want || s.CloseToTray != (c.want == model.CloseHides) {
			t.Errorf("%s: %q, %v", c.label, s.CloseWindow, s.CloseToTray)
		}
	}
}
