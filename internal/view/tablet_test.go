package view

import (
	"errors"
	"image/color"
	"slices"
	"strconv"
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
	"lanflow/internal/view/settings"
	"lanflow/internal/view/subs"
)

// newTabletTest is newTest for a mobile window of w × h.
func newTabletTest(t *testing.T, w, h int) (*fake.Fake, *Shell, *ui.Tester) {
	t.Helper()
	return newTabletShell(t, ui.NewTester, w, h)
}

func newTabletShell(t *testing.T, open newTester, w, h int) (*fake.Fake, *Shell, *ui.Tester) {
	t.Helper()
	api := fake.NewInstant()
	if err := api.SetSystemProxy(false); err != nil { // iOS and Android have none
		t.Fatal(err)
	}
	s := New(api, Options{Mobile: true, Sync: true})
	t.Cleanup(s.Close)
	s.getPage(env.Subs).(*subs.Page).SetAsync(func(fn func()) { fn() }, func() (string, bool) { return "/tmp/test-config.yaml", true })
	tt := open(s.View, w, h)
	tt.SetInsets(24, 0, 20, 0)
	return api, s, tt
}

// mobileLooks runs fn in the look of iOS and of Android, whose bars and rows
// are of other heights, whatever the system the tests run on.
func mobileLooks(t *testing.T, fn func(t *testing.T)) {
	t.Helper()
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	mobile.SetLook(mobile.Cupertino)
	t.Run("ios", fn)
	mobile.SetLook(mobile.Material)
	t.Run("android", fn)
}

// resize turns or narrows the window, and lets the new layout settle.
func resize(tt *ui.Tester, w, h int) {
	tt.SetSize(w, h)
	settlePhone(tt)
}

// typeIn types text in the field named label.
func typeIn(t *testing.T, tt *ui.Tester, label, text string) {
	t.Helper()
	f, ok := tt.AccessByRole(ui.RoleTextField, i18n.T(label))
	if !ok {
		t.Fatalf("no field %s: %q", label, tt.Texts())
	}
	tt.ClickAt(f.Bounds.X+f.Bounds.W/2, f.Bounds.Y+f.Bounds.H/2)
	tt.Type(text)
	tt.Frame()
}

// noDesktopStore: iOS and Android have neither a keychain nor a credential
// manager the user knows of: it is 「安全存储」 there.
func noDesktopStore(t *testing.T, tt *ui.Tester, where string) {
	t.Helper()
	for _, txt := range tt.Texts() {
		if strings.Contains(txt, "凭据管理器") || strings.Contains(txt, "钥匙串") {
			t.Errorf("%s names a desktop's store: %q", where, txt)
		}
	}
}

// The four sizes of specs/ui-redesign/spec.md: a tablet on its side and
// upright, an iPad mini, a split view narrower than that.
var formSteps = []struct {
	w, h int
	form env.Form
	nav  env.Nav
}{
	{1180, 820, env.FormTablet, env.NavSidebar},
	{820, 1180, env.FormTablet, env.NavRail},
	{744, 1133, env.FormTablet, env.NavRail},
	{590, 820, env.FormPhone, env.NavTabs},
}

// TestTabletForms: the window's size picks the layout at every frame, and
// the page, what was searched for, the scroll position and an open dialog
// stay across it, both ways.
func TestTabletForms(t *testing.T) {
	mobileLooks(t, func(t *testing.T) {
		steps := slices.Clone(formSteps)
		for i := len(formSteps) - 2; i >= 0; i-- { // and back
			steps = append(steps, formSteps[i])
		}
		// each resizes the window through steps and runs check at each.
		each := func(tt *ui.Tester, s *Shell, check func(where string)) {
			t.Helper()
			for _, st := range steps {
				resize(tt, st.w, st.h)
				where := map[env.Nav]string{env.NavSidebar: "sidebar", env.NavRail: "rail", env.NavTabs: "tabs"}[st.nav]
				if s.form != st.form || s.nav != st.nav {
					t.Errorf("%d×%d: form %d, nav %d", st.w, st.h, s.form, s.nav)
				}
				phone := st.form == env.FormPhone
				if e := s.env; e.Phone != phone || !e.Mobile || !e.Touch {
					t.Errorf("%s: Phone %v, Mobile %v, Touch %v", where, e.Phone, e.Mobile, e.Touch)
				}
				// The status is the sidebar's and the rail's, not the bar's.
				if tt.HasText(i18n.T("状态：回到概览")) == phone {
					t.Errorf("%s: wrong navigation: %q", where, tt.Texts())
				}
				check(where)
			}
		}

		t.Run("search", func(t *testing.T) {
			for _, p := range []struct {
				page  env.Page
				field string
			}{{env.Proxies, "搜索节点"}, {env.Conns, "搜索连接"}, {env.Logs, "搜索日志"}, {env.Rules, "搜索规则"}, {env.Stats, "搜索统计"}} {
				t.Run(string(p.page), func(t *testing.T) {
					_, s, tt := newTabletSketch(t, 1180, 820)
					s.navigate(p.page, "")
					settlePhone(tt)
					typeIn(t, tt, p.field, "东京")
					tt.Frame()
					each(tt, s, func(where string) {
						if s.Page() != p.page {
							t.Fatalf("%s: page %s", where, s.Page())
						}
						fields := slices.DeleteFunc(tt.AccessAll(), func(a ui.AccessInfo) bool { return !a.Search || a.Name != i18n.T(p.field) })
						if len(fields) != 1 || fields[0].Value != "东京" {
							t.Fatalf("%s: search %+v", where, fields)
						}
					})
				})
			}
		})

		// 代理's field is behind its ⋯ on a phone: a search from a tablet
		// shows it, and 取消 ends both.
		t.Run("search cancel", func(t *testing.T) {
			_, s, tt := newTabletSketch(t, 1180, 820)
			s.navigate(env.Proxies, "")
			tt.Frame()
			click(t, tt, i18n.T("搜索节点"))
			tt.Type("东京")
			resize(tt, 590, 820)
			click(t, tt, i18n.T("取消"))
			settlePhone(tt)
			if f, ok := tt.Access(i18n.T("搜索节点")); ok || slices.ContainsFunc(tt.Texts(), func(s string) bool { return strings.Contains(s, "个匹配") }) {
				t.Fatalf("still searching for %q: %q", f.Value, tt.Texts())
			}
			resize(tt, 1180, 820)
			if f, ok := tt.Access(i18n.T("搜索节点")); !ok || f.Value != "" {
				t.Fatalf("the search is back: %q, %v", f.Value, ok)
			}
		})

		t.Run("dialog", func(t *testing.T) {
			_, s, tt := newTabletSketch(t, 1180, 820)
			s.navigate(env.Rules, "test")
			tt.Frame()
			click(t, tt, i18n.T("域名或 IP"))
			tt.Type("example.com")
			tt.Frame()
			each(tt, s, func(where string) {
				f, ok := tt.AccessByRole(ui.RoleTextField, i18n.T("域名或 IP"))
				if !ok || f.Value != "example.com" {
					t.Fatalf("%s: the dialog's field: %q, %v", where, f.Value, ok)
				}
			})
		})

		// What a phone pushes as a page is a dialog here, and stays one.
		for _, d := range []struct {
			name string
			page env.Page
			arg  string
			open func(t *testing.T, api *fake.Fake, tt *ui.Tester)
			mark string // what only the dialog says, if anything
			edit string // a field of it to type in, if any
		}{
			{"sync passphrase", env.Settings, "sync", func(t *testing.T, _ *fake.Fake, tt *ui.Tester) {
				sw, ok := tt.AccessByRole(ui.RoleSwitch, i18n.T("用口令加密链接"))
				if !ok {
					t.Fatalf("no switch: %q", tt.Texts())
				}
				tapAt(tt, sw.Bounds)
			}, "再次输入口令", "同步口令"},
			{"sync diff", env.Settings, "sync", func(t *testing.T, _ *fake.Fake, tt *ui.Tester) { click(t, tt, i18n.T("预览差异")) }, "配置差异", ""},
			{"data export", env.Settings, "sync", func(t *testing.T, _ *fake.Fake, tt *ui.Tester) { click(t, tt, i18n.T("导出 .lanflow…")) }, "不加密（任何拿到文件的人都能读取）", ""},
			{"WebDAV", env.Settings, "sync", func(t *testing.T, _ *fake.Fake, tt *ui.Tester) { click(t, tt, i18n.T("配置…")) }, "服务器地址", "用户名"},
			{"backups", env.Settings, "sync", func(t *testing.T, _ *fake.Fake, tt *ui.Tester) { click(t, tt, i18n.T("管理备份…")) }, "", ""},
			{"export", env.Settings, "general", func(t *testing.T, _ *fake.Fake, tt *ui.Tester) { click(t, tt, i18n.T("导出…")) }, "导出设置", ""},
			{"feedback", env.Settings, "about", func(t *testing.T, _ *fake.Fake, tt *ui.Tester) { click(t, tt, i18n.T("配置…")) }, "访问令牌", ""},
			{"probe settings", env.Probe, "", func(t *testing.T, _ *fake.Fake, tt *ui.Tester) { click(t, tt, i18n.T("检测设置")) }, "在线来源", ""},
		} {
			t.Run("dialog "+d.name, func(t *testing.T) {
				api, s, tt := newTabletSketch(t, 1180, 820)
				set := api.Settings()
				set.WebDAV.URL = "https://dav.example.com/"
				if err := api.SaveSettings(set); err != nil {
					t.Fatal(err)
				}
				if err := api.SetConfigSync(model.SyncFolder, "/d", ""); err != nil {
					t.Fatal(err)
				}
				if err := api.SetConfigSyncAuto(false); err != nil { // 预览差异 shows then
					t.Fatal(err)
				}
				s.navigate(d.page, d.arg)
				resize(tt, 1180, 4000) // all of the page, to click in
				open := func() bool {
					for _, a := range tt.AccessAll() {
						if a.Role == ui.RoleDialog {
							return d.mark == "" || tt.HasText(i18n.T(d.mark))
						}
					}
					return false
				}
				if d.mark != "" && tt.HasText(i18n.T(d.mark)) {
					t.Fatalf("%q is on the page: %q", d.mark, tt.Texts())
				}
				d.open(t, api, tt)
				settlePhone(tt)
				if !open() {
					t.Fatalf("not open: %q", tt.Texts())
				}
				if d.edit != "" {
					typeIn(t, tt, d.edit, "typed here")
				}
				each(tt, s, func(where string) {
					if !open() {
						t.Fatalf("%s: the dialog is gone: %q", where, tt.Texts())
					}
					noDesktopStore(t, tt, where)
					if d.edit == "" {
						return
					}
					if d.edit == "同步口令" { // hidden: its button waits for one
						if b, ok := tt.AccessByRole(ui.RoleButton, i18n.T("加密")); !ok || b.Disabled {
							t.Fatalf("%s: the passphrase typed is gone: %+v, %v", where, b, ok)
						}
					} else if f, ok := tt.AccessByRole(ui.RoleTextField, i18n.T(d.edit)); !ok || f.Value != "typed here" {
						t.Fatalf("%s: %s: %q, %v", where, d.edit, f.Value, ok)
					}
				})
			})
		}

		// Their × leaves the focus in the field, so what
		// was typed last is saved by it, narrowed since or not.
		for _, d := range []struct {
			tab, field, text string
			saved            func(model.Settings) string
		}{
			{"sync", "用户名", "me", func(s model.Settings) string { return s.WebDAV.User }},
			{"sync", "服务器地址", "https://dav.example.com/", func(s model.Settings) string { return s.WebDAV.URL }},
			{"about", "上报地址", "https://feedback.example.com", func(s model.Settings) string { return s.Feedback.Endpoint }},
		} {
			for _, w := range []int{1180, 590} {
				api, s, tt := newTabletSketch(t, 1180, 820)
				s.navigate(env.Settings, d.tab)
				resize(tt, 1180, 4000)
				click(t, tt, i18n.T("配置…"))
				settlePhone(tt)
				typeIn(t, tt, d.field, d.text)
				resize(tt, w, 820)
				click(t, tt, i18n.T("关闭"))
				settlePhone(tt)
				if got := d.saved(api.Settings()); got != d.text {
					t.Errorf("%s, %d wide: saved %q, want %q", d.field, w, got, d.text)
				}
			}
		}

		// A choice in such a dialog opens over it, not as a page behind it.
		t.Run("dialog choice", func(t *testing.T) {
			api, s, tt := newTabletSketch(t, 1180, 820)
			s.navigate(env.Settings, "sync")
			resize(tt, 1180, 4000)
			click(t, tt, i18n.T("配置…"))
			resize(tt, 590, 820)
			click(t, tt, i18n.T("全部保留"))
			settlePhone(tt)
			if _, pushed := s.phoneSub(); pushed {
				t.Fatal("the choices are a page behind the dialog")
			}
			click(t, tt, "10")
			settlePhone(tt)
			if got := api.Settings().WebDAV.Keep; got != 10 {
				t.Fatalf("keeps %d", got)
			}
		})

		// The other way: a phone's page for the passphrase, a tablet's
		// dialog, the page again, and one step back closes it for good.
		t.Run("passphrase page", func(t *testing.T) {
			api, s, tt := newTabletSketch(t, 590, 820)
			if err := api.SetConfigSync(model.SyncFolder, "/d", ""); err != nil {
				t.Fatal(err)
			}
			s.navigate(env.Settings, "sync")
			resize(tt, 590, 4000)
			sw, ok := tt.AccessByRole(ui.RoleSwitch, i18n.T("用口令加密链接"))
			if !ok {
				t.Fatalf("no switch: %q", tt.Texts())
			}
			tapAt(tt, sw.Bounds)
			again := i18n.T("再次输入口令")
			for _, w := range []int{590, 1180, 590} {
				resize(tt, w, 820)
				if !tt.HasText(again) {
					t.Fatalf("%d wide: %q", w, tt.Texts())
				}
				if _, page := s.phoneSub(); !page {
					t.Fatalf("%d wide: the page is gone", w)
				}
			}
			tt.Key(0, ui.KeyBack)
			settlePhone(tt)
			if tt.HasText(again) {
				t.Fatalf("back leaves it open: %q", tt.Texts())
			}
		})

		t.Run("confirm", func(t *testing.T) {
			_, s, tt := newTabletSketch(t, 1180, 820)
			s.ask("放弃修改？", "一", "放弃", true, nil)
			tt.Frame()
			each(tt, s, func(where string) {
				if b, ok := tt.AccessByRole(ui.RoleButton, "放弃"); !ok || b.Bounds.H < env.TouchSize {
					t.Fatalf("%s: the confirmation's button: %+v, %v", where, b.Bounds, ok)
				}
			})
		})

		t.Run("scroll", func(t *testing.T) {
			_, s, tt := newTabletSketch(t, 1180, 820)
			s.navigate(env.Settings, "advanced")
			settlePhone(tt)
			first := i18n.T("留空即使用内核默认值。")
			if r, ok := tt.Find(first); !ok || r.H == 0 {
				t.Fatalf("does not start at the top: %+v, %v", r, ok)
			}
			tt.Scroll(700, 500, 0, 300)
			settlePhone(tt)
			each(tt, s, func(where string) {
				if s.Page() != env.Settings || s.getPage(env.Settings).(*settings.Page).Tab() != "advanced" {
					t.Fatalf("%s: page %s", where, s.Page())
				}
				if r, ok := tt.Find(first); ok && r.H > 0 { // 0 high: scrolled out
					t.Fatalf("%s: back at the top: %+v", where, r)
				}
			})
		})
	})
}

// slowSaves is the fake with settings saves that wait for the test and may
// be refused, and a WebDAV test that notes the settings it finds stored.
type slowSaves struct {
	*fake.Fake
	saving chan struct{} // a save has begun
	answer chan error    // and ends with this; nil stores it
	tested chan model.WebDAVSettings
}

func (a *slowSaves) UpdateSettings(base, next model.Settings) error {
	a.saving <- struct{}{}
	if err := <-a.answer; err != nil {
		return err
	}
	return a.Fake.UpdateSettings(base, next)
}

func (a *slowSaves) TestWebDAV() error {
	a.tested <- a.Settings().WebDAV
	return a.Fake.TestWebDAV()
}

// TestTabletWebDAVTestsWhatWasTyped: 测试连接 leaves the focus in the field
// (env.DialogButton), so it saves what was typed itself, and it tests only
// once that is stored. The saves run on goroutines here, as in the app.
func TestTabletWebDAVTestsWhatWasTyped(t *testing.T) {
	const old = "https://old.example.com/"
	open := func(t *testing.T) (*slowSaves, *ui.Tester) {
		t.Helper()
		api := &slowSaves{Fake: fake.NewInstant(), saving: make(chan struct{}, 9), answer: make(chan error, 9), tested: make(chan model.WebDAVSettings, 9)}
		set := api.Settings()
		set.WebDAV.URL = old
		if err := api.SaveSettings(set); err != nil {
			t.Fatal(err)
		}
		s := New(api, Options{Mobile: true})
		t.Cleanup(s.Close)
		tt := newSketchTester(t, s.View, 1180, 820)
		s.navigate(env.Settings, "sync")
		resize(tt, 1180, 4000)
		click(t, tt, i18n.T("配置…"))
		settlePhone(tt)
		return api, tt
	}
	// replace types text in place of what the field has.
	replace := func(t *testing.T, tt *ui.Tester, field, text string) {
		t.Helper()
		typeIn(t, tt, field, "")
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(text)
		tt.Frame()
		if f, ok := tt.AccessByRole(ui.RoleTextField, i18n.T(field)); !ok || f.Value != text {
			t.Fatalf("%s is %q, want %q", field, f.Value, text)
		}
	}
	// until draws until done; the jobs' outcomes arrive with the frames.
	until := func(t *testing.T, tt *ui.Tester, what string, done func() bool) {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); !done(); time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("no %s: %q", what, tt.Texts())
			}
			tt.Frame()
		}
	}
	saveBegins := func(t *testing.T, tt *ui.Tester, api *slowSaves) {
		t.Helper()
		until(t, tt, "save", func() bool {
			select {
			case <-api.saving:
				return true
			default:
				return false
			}
		})
	}
	noTest := func(t *testing.T, tt *ui.Tester, api *slowSaves, when string) {
		t.Helper()
		for range 10 {
			tt.Frame()
			time.Sleep(3 * time.Millisecond)
		}
		select {
		case w := <-api.tested:
			t.Fatalf("tested %+v %s", w, when)
		default:
		}
	}
	idle := func(t *testing.T, tt *ui.Tester) {
		t.Helper()
		until(t, tt, "button to test again", func() bool {
			b, ok := tt.AccessByRole(ui.RoleButton, i18n.T("测试连接"))
			return ok && !b.Busy && !b.Disabled
		})
		settleToast(tt) // what it says
	}
	tests := func(t *testing.T, tt *ui.Tester, api *slowSaves) (got model.WebDAVSettings) {
		t.Helper()
		until(t, tt, "test", func() bool {
			select {
			case got = <-api.tested:
				return true
			default:
				return false
			}
		})
		return got
	}

	for _, d := range []struct {
		field, text string
		of          func(model.WebDAVSettings) string
	}{
		{"服务器地址", "https://new.example.com/", func(w model.WebDAVSettings) string { return w.URL }},
		{"用户名", "me", func(w model.WebDAVSettings) string { return w.User }},
		{"远程目录", "backups", func(w model.WebDAVSettings) string { return w.Dir }},
	} {
		t.Run(d.field, func(t *testing.T) {
			api, tt := open(t)
			replace(t, tt, d.field, d.text)
			click(t, tt, i18n.T("测试连接"))
			saveBegins(t, tt, api)
			noTest(t, tt, api, "before the save is done")
			if b, ok := tt.AccessByRole(ui.RoleButton, i18n.T("测试连接")); !ok || !b.Busy {
				t.Errorf("can be tested again meanwhile: %+v, %v", b, ok)
			}
			click(t, tt, i18n.T("测试连接")) // does nothing: one save, one test
			api.answer <- nil
			if got := d.of(tests(t, tt, api)); got != d.text {
				t.Fatalf("tested %q, want %q", got, d.text)
			}
			idle(t, tt)
			if !tt.HasText(i18n.T("连接成功，远程目录可用")) {
				t.Errorf("does not say so: %q", tt.Texts())
			}
			noTest(t, tt, api, "twice")
		})
	}

	// Saved by leaving the field, still on its way when the button is hit.
	t.Run("already saving", func(t *testing.T) {
		api, tt := open(t)
		replace(t, tt, "服务器地址", "https://new.example.com/")
		typeIn(t, tt, "用户名", "")
		saveBegins(t, tt, api)
		click(t, tt, i18n.T("测试连接"))
		noTest(t, tt, api, "before the save is done")
		api.answer <- nil
		if got := tests(t, tt, api); got.URL != "https://new.example.com/" {
			t.Fatalf("tested %q", got.URL)
		}
	})

	t.Run("save fails", func(t *testing.T) {
		api, tt := open(t)
		replace(t, tt, "服务器地址", "https://new.example.com/")
		click(t, tt, i18n.T("测试连接"))
		saveBegins(t, tt, api)
		api.answer <- errors.New("disk full")
		until(t, tt, "error", func() bool { return tt.HasText("设置的更改没有完成") && tt.HasText("查看详情") })
		noTest(t, tt, api, "after the save failed")
		idle(t, tt)
	})

	// An address that is none is not saved, so there is nothing to test:
	// the old one would answer. A test that failed can be repeated.
	t.Run("bad address", func(t *testing.T) {
		api, tt := open(t)
		wrong := i18n.T("WebDAV 地址须是以 http:// 或 https:// 开头的完整地址")
		replace(t, tt, "服务器地址", "new.example.com")
		for range 2 { // the second finds the edit taken
			click(t, tt, i18n.T("测试连接"))
			noTest(t, tt, api, "with a bad address in the field")
			if !tt.HasText(wrong) {
				t.Fatalf("does not say what is wrong: %q", tt.Texts())
			}
		}
		replace(t, tt, "服务器地址", "https://bad.example.com/") // the fake refuses it
		api.answer <- nil
		for range 2 {
			click(t, tt, i18n.T("测试连接"))
			if got := tests(t, tt, api); got.URL != "https://bad.example.com/" {
				t.Fatalf("tested %q", got.URL)
			}
			idle(t, tt)
			if !tt.HasText(i18n.T("WebDAV 登录被拒绝，请检查用户名和密码")) || tt.HasText(wrong) {
				t.Fatalf("wrong error: %q", tt.Texts())
			}
		}
	})
}

// TestFormFor: the limits, and what they do not apply to.
func TestFormFor(t *testing.T) {
	for _, c := range []struct {
		mobile bool
		w, h   float32
		form   env.Form
		nav    env.Nav
	}{
		{false, 1180, 820, env.FormDesktop, env.NavSidebar},
		{false, 400, 300, env.FormDesktop, env.NavSidebar},
		{true, 1000, 600, env.FormTablet, env.NavSidebar},
		{true, 999, 600, env.FormTablet, env.NavRail},
		{true, 744, 600, env.FormTablet, env.NavRail},
		{true, 743, 1133, env.FormPhone, env.NavTabs},
		{true, 932, 430, env.FormPhone, env.NavTabs}, // a phone on its side
		{true, 1366, 599, env.FormPhone, env.NavTabs},
		{true, 0, 0, env.FormPhone, env.NavTabs},
	} {
		if form, nav := env.FormFor(c.mobile, c.w, c.h); form != c.form || nav != c.nav {
			t.Errorf("mobile %v, %v×%v: form %d nav %d, want %d %d", c.mobile, c.w, c.h, form, nav, c.form, c.nav)
		}
	}
}

// TestTabletKeyboardInset: the on-screen keyboard takes half the height; a
// tablet stays a tablet.
func TestTabletKeyboardInset(t *testing.T) {
	_, s, tt := newTabletSketch(t, 1180, 820)
	tt.SetInsets(24, 0, 420, 0)
	tt.Frame()
	if s.form != env.FormTablet {
		t.Errorf("form %d with the keyboard up", s.form)
	}
}

// TestTabletKeepsDesktopAbilities: a tablet's keyboard has the desktop's
// shortcuts and its files can be dropped on the window, which has no title
// bar to drag it by.
func TestTabletKeepsDesktopAbilities(t *testing.T) {
	api, s, tt := newTabletSketch(t, 1180, 820)
	tt.SetTitleBar(ui.TitleBar{Height: 28, Left: 70})
	tt.Frame()
	if a, ok := tt.Access(i18n.T("标题栏")); ok {
		t.Errorf("a strip to drag the window by: %+v", a)
	}
	if r, ok := tt.Find(i18n.T("概览")); !ok || r.Y < 24 { // MyGo pads the window
		t.Errorf("under the status bar: %+v", r)
	}
	tt.Key(ui.Cmd, ui.Key2)
	tt.Frame()
	if s.Page() != env.Proxies {
		t.Errorf("⌘2 shows %s", s.Page())
	}
	tt.Key(ui.Cmd, ui.KeyComma)
	tt.Frame()
	if s.Page() != env.Settings {
		t.Errorf("⌘, shows %s", s.Page())
	}
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	if !s.pal.open {
		t.Error("⌘K does not open the search")
	}
	tt.Key(0, ui.KeyEscape)
	settlePhone(tt)

	before := len(api.Subscriptions())
	if !tt.DragFiles(600, 400) || !tt.DropFiles(600, 400, "/tmp/my.yaml") {
		t.Error("the window takes no files")
	}
	tt.Frame()
	if s.Page() != env.Subs || len(api.Subscriptions()) != before+1 {
		t.Errorf("dropped a config: page %s, %d subscriptions, had %d", s.Page(), len(api.Subscriptions()), before)
	}
}

// TestTabletBack: Android's back goes from what a page opened to the page,
// from a page to 概览, and on 概览 out of the app.
func TestTabletBack(t *testing.T) {
	mobileLooks(t, func(t *testing.T) {
		for _, size := range [][2]int{{1180, 820}, {820, 1180}} {
			_, s, _ := newTabletSketch(t, size[0], size[1])
			left := 0 // the presses the shell does not take: the system's
			tt := newSketchTester(t, func(c *ui.Context) {
				s.View(c)
				if c.Shortcut(0, ui.KeyBack) {
					left++
				}
			}, size[0], size[1])
			back := func() {
				tt.Key(0, ui.KeyBack)
				settlePhone(tt)
			}
			for _, p := range []env.Page{env.Proxies, env.Subs, env.Aggregate, env.Conns, env.Logs, env.Rules, env.Net, env.Stats, env.Probe, env.Settings} {
				s.navigate(p, "")
				settlePhone(tt)
				if back(); s.Page() != env.Overview {
					t.Fatalf("back on %s shows %s", p, s.Page())
				}
			}
			// 概览 leaves it to the system.
			if left != 0 {
				t.Errorf("%d presses not taken before 概览", left)
			}
			if back(); left != 1 {
				t.Error("back is taken on 概览")
			}

			// A connection's detail closes first.
			s.navigate(env.Conns, "")
			settlePhone(tt)
			// The rows come in no fixed order, and not all fit: the first one.
			for _, txt := range tt.Texts() {
				if strings.HasSuffix(txt, ":443") {
					click(t, tt, txt)
					break
				}
			}
			settlePhone(tt)
			closeDetail := i18n.T("关闭详情")
			if _, ok := tt.Access(closeDetail); !ok {
				t.Fatalf("no detail: %q", tt.Texts())
			}
			back()
			if _, ok := tt.Access(closeDetail); ok || s.Page() != env.Conns {
				t.Fatalf("back from a detail: page %s, detail open %v", s.Page(), ok)
			}

			// The editor closes before 聚合订阅 does.
			s.navigate(env.Aggregate, "new")
			settlePhone(tt)
			if !tt.HasText(i18n.T("取消")) {
				t.Fatalf("no editor: %q", tt.Texts())
			}
			back()
			if s.Page() != env.Aggregate || tt.HasText(i18n.T("取消")) {
				t.Fatalf("back from the editor: page %s, %q", s.Page(), tt.Texts())
			}

			// What is open over the page takes it, and the page stays: the
			// system sends Escape first, and the key only when that is not
			// taken (MyGo's internal/mobile). The next one leaves the page.
			tt.Key(ui.Cmd, ui.KeyK)
			settlePhone(tt)
			if !s.pal.open {
				t.Fatal("⌘K does not open the search")
			}
			tt.Key(0, ui.KeyEscape)
			settlePhone(tt)
			if s.pal.open || s.Page() != env.Aggregate {
				t.Fatalf("back from the search: open %v, page %s", s.pal.open, s.Page())
			}
			if back(); s.Page() != env.Overview {
				t.Fatalf("back after the search shows %s", s.Page())
			}

			// A page pushed on a phone does not show here: back does not
			// stop at it.
			resize(tt, 390, 844)
			s.navigate(env.Settings, "kernel")
			settlePhone(tt)
			click(t, tt, i18n.T("日志级别"))
			settlePhone(tt)
			if _, ok := s.phoneSub(); !ok {
				t.Fatalf("no page of the choices: %q", tt.Texts())
			}
			resize(tt, size[0], size[1])
			if back(); s.Page() != env.Overview {
				t.Errorf("back stops at what does not show: page %s", s.Page())
			}
		}
	})
}

// TestTabletTopics: neither a tablet's sidebar nor a phone reads the traffic
// history in the shell chrome, so TopicTraffic does not redraw settings pages.
func TestTabletTopics(t *testing.T) {
	_, s, tt := newTabletSketch(t, 390, 844)
	s.navigate(env.Settings, "general")
	tt.Frame()
	if s.wants(app.TopicTraffic) {
		t.Error("the traffic redraws a phone's settings")
	}
	resize(tt, 1180, 820)
	if s.wants(app.TopicTraffic) {
		t.Error("the traffic redraws a tablet's settings sidebar")
	}
	resize(tt, 390, 844)
	if s.wants(app.TopicTraffic) {
		t.Error("the traffic still redraws a phone's settings")
	}
}

// TestTabletHidesDesktopOnly scans every page and section of the settings
// of a tablet, core running and stopped, for what iOS and Android have not
// (docs/phone-ui.md「手机上隐藏的项」): the system proxy, TUN and its helper,
// the login item, global shortcuts, core versions.
func TestTabletHidesDesktopOnly(t *testing.T) {
	banned := []string{
		// 概览, 网络
		"系统代理", "系统代理开关", "TUN 模式", "TUN 模式开关", "内核开关", "打开以让系统流量走代理", "终端代理", "复制终端代理命令", "控制接口", "恢复为关闭",
		// 设置
		"TUN", "Agent", "TUN 模式（增强模式）", "TUN 设置", "前往高级设置",
		"开机时启动", "启动后自动开启系统代理", "启动时不显示窗口", "关闭窗口时", "菜单栏显示", "全局快捷键", "配置文件夹",
		"允许局域网连接", "不走代理的地址", "允许的局域网地址", "禁止的局域网地址", "PAC 模式", "严格路由", "MTU",
		"内核更新", "安装其他版本…", "内核文件", "更改…", "下载内核",
	}
	androidBanned := []string{"抓包", "抓包（HTTPS 解密）", "代理端口", "重启内核", "SOCKS 端口", "代理认证", "进程匹配", "出站网卡", "本机 DNS 监听"}
	mobileLooks(t, func(t *testing.T) {
		banned := banned
		if env.Material() {
			banned = append(slices.Clone(banned), androidBanned...)
		} else {
			banned = append(slices.Clone(banned), "应用更新")
		}
		api, s, tt := newTabletSketch(t, 1180, 820)
		api.SetPendingRecovery(true) // no system proxy to recover: no prompt
		// Both on, as a config synced from a desktop may leave them.
		if err := api.SetSystemProxy(true); err != nil {
			t.Fatal(err)
		}
		if err := api.InstallTUNHelper(); err != nil { // the fake's flag for it
			t.Fatal(err)
		}
		if err := api.SetTUN(true); err != nil {
			t.Fatal(err)
		}
		if st := api.Status(); !st.SystemProxy || !st.TUN {
			t.Fatalf("system proxy %v, TUN %v, want both on", st.SystemProxy, st.TUN)
		}
		check := func(where string) {
			t.Helper()
			for _, h := range []int{820, 4000} { // the second shows what the first scrolls
				resize(tt, 1180, h)
				for _, txt := range tt.Texts() {
					if s.Page() == env.Overview && strings.Contains(txt, "127.0.0.1:") {
						t.Errorf("%s: a local proxy address on 概览: %q", where, txt)
					}
					if s.Page() != env.Logs && (strings.Contains(txt, "系统代理") || strings.Contains(strings.ReplaceAll(txt, "STUN", ""), "TUN")) {
						t.Errorf("%s speaks of the system proxy or TUN on a tablet: %q", where, txt)
					}
					if slices.ContainsFunc(banned, func(b string) bool { return txt == i18n.T(b) }) {
						t.Errorf("%s shows %q on a tablet", where, txt)
					}
				}
			}
		}
		pages := []env.Page{env.Overview, env.Proxies, env.Subs, env.Conns, env.Logs, env.Rules, env.Net, env.Stats, env.Probe, env.Capture, env.Aggregate}
		shown := map[string]string{"general": "语言", "theme": "外观", "proxy": "实测节点出口位置", "dns": "DNS 设置来源", "sniffer": "启用嗅探", "override": "覆写列表", "kernel": "日志级别", "advanced": "IPv6", "sync": "同步位置", "about": "主要功能"}
		if env.Material() { // Android has no 抓包: nothing leads there
			pages = slices.DeleteFunc(slices.Clone(pages), func(p env.Page) bool { return p == env.Capture })
		}
		for _, running := range []bool{true, false} {
			if !running {
				if err := api.StopCore(); err != nil {
					t.Fatal(err)
				}
			}
			for _, p := range pages {
				s.navigate(p, "")
				check(string(p))
			}
			for _, tab := range phoneSettingsTabs {
				s.navigate(env.Settings, tab)
				check("设置 " + tab)
				noDesktopStore(t, tt, "设置 "+tab)
				if got := s.getPage(env.Settings).(*settings.Page).Tab(); got != tab {
					t.Fatalf("设置 shows %q, want %q", got, tab)
				}
				if !tt.HasText(i18n.T(shown[tab])) {
					t.Errorf("设置 %s does not show %q: %q", tab, shown[tab], tt.Texts())
				}
			}
			// Nor does the global search have them, whatever is typed.
			for _, query := range []string{"", "tun", "proxy", "hotkey", "core", "capture", "port", "update", "mcp"} {
				s.OpenSearch()
				tt.Frame()
				tt.Type(query)
				check("全局搜索 " + query)
				for _, it := range s.pal.items {
					if slices.ContainsFunc(banned, func(b string) bool { return it.title == i18n.T(b) }) || strings.Contains(it.sub, "TUN") {
						t.Errorf("全局搜索 has %q %q", it.title, it.sub)
					}
				}
				s.pal.open = false
				tt.Frame()
			}
			// The sections it has not are not opened either.
			for _, tab := range []string{"tun", "agent", "tun#" + i18n.T("TUN 协议栈")} {
				s.navigate(env.Settings, tab)
				check("设置 " + tab)
			}
		}
	})
}

// TestTabletVPNSwitch: 概览's switch is the VPN's, and starts and stops the
// core that runs in it.
func TestTabletVPNSwitch(t *testing.T) {
	api, _, tt := newTabletSketch(t, 1180, 820)
	for _, step := range []struct {
		label string
		want  model.CoreState
	}{{"断开 VPN", model.CoreStopped}, {"连接 VPN", model.CoreRunning}} {
		sw, ok := tt.AccessByRole(ui.RoleSwitch, i18n.T(step.label))
		if !ok {
			t.Fatalf("no %s: %q", step.label, tt.Texts())
		}
		tapAt(tt, sw.Bounds)
		settlePhone(tt)
		if st := api.Status(); st.Core != step.want {
			t.Fatalf("%s: core %v", step.label, st.Core)
		}
	}
}

// TestTabletLeakHasNoTUNLink: leaks found on a tablet do not point to a
// 设置 › TUN it has not; the desktop's page does.
func TestTabletLeakHasNoTUNLink(t *testing.T) {
	leaks := func(api *fake.Fake, s *Shell, tt *ui.Tester) []string {
		t.Helper()
		if err := api.SetTUN(false); err != nil {
			t.Fatal(err)
		}
		s.navigate(env.Probe, "")
		if err := api.RunLeakCheck(); err != nil {
			t.Fatal(err)
		}
		for range 3 {
			pass(tt, time.Second)
			tt.Frame()
		}
		texts := tt.Texts()
		if !slices.Contains(texts, i18n.T("仅遵守系统代理的应用由 Lanflow 解析域名")) {
			t.Fatalf("no leak found: %q", texts)
		}
		return texts
	}
	api, s, tt := newSketch(t)
	tt.SetSize(1180, 3000)
	if texts := leaks(api, s, tt); !slices.Contains(texts, i18n.T("TUN 设置")) {
		t.Fatalf("no link on the desktop: %q", texts)
	}
	mobileLooks(t, func(t *testing.T) {
		api, s, tt := newTabletSketch(t, 1180, 3000)
		if texts := leaks(api, s, tt); slices.ContainsFunc(texts, func(s string) bool { return strings.Contains(s, "TUN 设置") || strings.Contains(s, "› TUN") }) {
			t.Errorf("a link to TUN: %q", texts)
		}
	})
}

// TestTabletSearchLeadsToSettings: each setting the global search has on a
// tablet is on its tab, also those that show only in some states.
func TestTabletSearchLeadsToSettings(t *testing.T) {
	mobileLooks(t, func(t *testing.T) {
		api, s, tt := newTabletSketch(t, 1180, 4000) // all of a tab
		withUpdate(s, &fakeAppUpdate{version: "9.9.9"}, nil)
		index := settings.SearchIndexFor(true)
		seen := map[settings.SearchEntry]bool{}
		look := func() {
			settlePhone(tt)
			for _, e := range index {
				if e.Tab == s.getPage(env.Settings).(*settings.Page).Tab() && tt.HasText(e.Label) {
					seen[e] = true
				}
			}
		}
		tabs := map[string]bool{}
		for _, e := range index {
			if !tabs[e.Tab] {
				tabs[e.Tab] = true
				s.navigate(env.Settings, e.Tab)
				look()
			}
			if !tt.HasText(e.Reveal) {
				t.Errorf("%s has no %q (%s)", e.TabName, e.Reveal, e.Label)
			}
		}
		if len(tabs) != len(phoneSettingsTabs) {
			t.Errorf("tabs %v", tabs)
		}

		// Everything set up, and the dialogs that have some of the rows.
		set := api.Settings()
		set.WebDAV.URL, set.Feedback.Endpoint = "https://dav.example.com/", "https://feedback.example.com"
		set.DisconnectOnSwitch = true
		if err := api.SaveSettings(set); err != nil {
			t.Fatal(err)
		}
		api.Sync().Status = &model.ConfigSyncStatus{Mode: model.SyncFolder, Path: "/d/lanflow.yaml", AutoSync: true, Encrypted: true}
		s.onChange(app.TopicSettings)
		s.navigate(env.Settings, "proxy")
		look()
		for _, tab := range []string{"about", "sync"} {
			s.navigate(env.Settings, tab)
			look()
			click(t, tt, i18n.T("配置…"))
			look()
			click(t, tt, i18n.T("关闭"))
			settlePhone(tt)
		}
		for _, e := range index {
			if !seen[e] {
				t.Errorf("%s never shows %q", e.TabName, e.Label)
			}
		}
	})
}

// TestTabletSourceFits: whose DNS and sniffing settings are used is chosen
// within the card's padding, in English and on the narrowest tablet too.
func TestTabletSourceFits(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		_, s, tt := newTabletSketch(t, 744, 1133)
		i18n.SetLang(lang)
		for tab, label := range map[string]string{"dns": "DNS 设置来源", "sniffer": "嗅探设置来源"} {
			s.navigate(env.Settings, tab)
			for _, w := range []int{744, 768, 800, 801, 820, 999, 1000, 1180} {
				resize(tt, w, 1133)
				seg, ok := tt.AccessByRole(ui.RoleRadioGroup, i18n.T(label))
				edge := float32(w) - 24 - 16 // the page's and the card's padding
				if !ok || seg.Bounds.W < 100 || seg.Bounds.X+seg.Bounds.W > edge+0.5 {
					t.Errorf("%v, %s, %d wide: the choice is at %+v (%v), past %v", lang, tab, w, seg.Bounds, ok, edge)
				}
			}
		}
	}
}

// TestTabletRail: held upright a tablet has the rail: every page and 设置
// under their names, the search, the status and NEW, all a finger's size.
func TestTabletRail(t *testing.T) {
	mobileLooks(t, func(t *testing.T) {
		names := navNames()
		if env.Material() {
			names = slices.DeleteFunc(names, func(n string) bool { return n == "抓包" })
		}
		for _, sz := range [][2]int{{820, 1180}, {744, 1133}} {
			api, s, tt := newTabletSketch(t, sz[0], sz[1])
			api.Tick()
			withUpdate(s, &fakeAppUpdate{version: "9.9.9"}, nil).CheckAppUpdate(true, nil)
			tt.Frame()
			if s.nav != env.NavRail {
				t.Fatalf("%v: nav %v", sz, s.nav)
			}
			for i, r := range navLinks(t, tt, float32(sz[1]), names...) {
				if r.X < 0 || r.X+r.W > env.RailWidth || r.W < env.TouchSize || r.H < env.TouchSize {
					t.Errorf("%v: %s is at %+v", sz, names[i], r)
				}
			}
			for _, label := range []string{"全局搜索", "状态：回到概览"} {
				b, ok := tt.AccessByRole(ui.RoleButton, label)
				if r := b.Bounds; !ok || r.W < env.TouchSize || r.H < env.TouchSize || r.X+r.W > env.RailWidth {
					t.Errorf("%v: %s (%v) is at %+v", sz, label, ok, r)
				}
			}
			for _, txt := range []string{"NEW", "已连接", "规则模式", strconv.Itoa(api.Status().Connections)} {
				if !hasExact(tt, txt) {
					t.Errorf("%v: no %q: %q", sz, txt, tt.Texts())
				}
			}
			for _, name := range names {
				it, _ := tt.AccessByRole(ui.RoleLink, name)
				tt.ClickAt(it.Bounds.X+it.Bounds.W/2, it.Bounds.Y+it.Bounds.H/2)
				tt.Frame()
				if got := env.Title(s.Page()); got != name {
					t.Errorf("%v: %s opens %s", sz, name, got)
				}
			}
			click(t, tt, "已连接")
			if s.Page() != env.Overview {
				t.Errorf("%v: the status opens %s", sz, s.Page())
			}
		}
	})
}

// manyConns is the fake with n connections.
type manyConns struct {
	*fake.Fake
	n int
}

func (a *manyConns) Status() model.Status {
	st := a.Fake.Status()
	st.Connections = a.n
	return st
}

// TestTabletRailCount: however many connections there are, their number is
// whole beside the icon and inside the item, and said in full.
func TestTabletRailCount(t *testing.T) {
	for _, scale := range []float32{1, 1.25, 2} {
		for _, tc := range []struct {
			n     int
			shown string
		}{{7, "7"}, {99, "99"}, {128, "99+"}, {1234, "99+"}} {
			api, s, tt := newTabletSketch(t, 820, 1180)
			s.api = &manyConns{Fake: api, n: tc.n}
			tt.SetPreferences(ui.Preferences{TextScale: scale})
			settlePhone(tt)
			it, ok := tt.AccessByRole(ui.RoleLink, "连接")
			if !ok || it.Description != strconv.Itoa(tc.n) {
				t.Errorf("%d connections: the item says %q", tc.n, it.Description)
			}
			// At least of the usual size (env.TextMini).
			r, ok := tt.Find(tc.shown)
			if need := lineWidth(t, tc.shown, 11, 500); !ok || r.W < need-0.5 || r.X+r.W > it.Bounds.X+it.Bounds.W {
				t.Errorf("%d connections, text ×%v: %q is at %+v (%v), needs %v within %+v", tc.n, scale, tc.shown, r, ok, need, it.Bounds)
			}
		}
	}
}

// TestTabletRailScrolls: where the rail is too low for all pages they
// scroll, and 设置 and the status stay.
func TestTabletRailScrolls(t *testing.T) {
	_, s, tt := newTabletSketch(t, 744, 600)
	tt.Frame()
	navLinks(t, tt, 600, "概览", "设置")
	if !hasExact(tt, "已连接") {
		t.Errorf("no status: %q", tt.Texts())
	}
	for range 5 {
		tt.Scroll(44, 300, 0, 200)
		settlePhone(tt)
	}
	navLinks(t, tt, 600, "检测", "设置")
	it, _ := tt.AccessByRole(ui.RoleLink, "检测")
	tt.ClickAt(it.Bounds.X+it.Bounds.W/2, it.Bounds.Y+it.Bounds.H/2)
	if s.Page() != env.Probe {
		t.Errorf("检测 opens %s", s.Page())
	}
}

// TestTabletNavWidths: the page starts where the sidebar or the rail ends.
func TestTabletNavWidths(t *testing.T) {
	for _, c := range []struct {
		w, h int
		want float32
	}{{1180, 820, env.SidebarWidthTablet}, {820, 1180, env.RailWidth}, {744, 1133, env.RailWidth}} {
		_, s, tt := newTabletSketch(t, c.w, c.h)
		tt.Frame()
		it, ok := tt.AccessByRole(ui.RoleNavigation, "页面")
		if !ok {
			t.Fatalf("%v: no navigation", c)
		}
		end := float32(sidebarEnd)
		if s.nav == env.NavRail {
			end = railEnd
		}
		if got := it.Bounds.X + it.Bounds.W + end; got != c.want {
			t.Errorf("%d×%d: the navigation is %v wide, want %v", c.w, c.h, got, c.want)
		}
	}
}

// TestTabletAndroidAppProxy: an Android tablet has 分应用代理 in 设置 › 代理,
// in a dialog where the phone has a page.
func TestTabletAndroidAppProxy(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	mobile.SetLook(mobile.Material)
	_, s, tt := newTabletSketch(t, 1180, 820)
	s.navigate(env.Settings, "proxy")
	resize(tt, 1180, 4000)
	click(t, tt, i18n.T("分应用代理"))
	settlePhone(tt)
	if !tt.HasText(i18n.T("分流模式")) {
		t.Fatalf("not open: %q", tt.Texts())
	}
	click(t, tt, i18n.T("关闭"))
	settlePhone(tt)
	if tt.HasText(i18n.T("分流模式")) {
		t.Fatalf("still open: %q", tt.Texts())
	}
	s.navigate(env.Settings, "proxy:app-proxy")
	settlePhone(tt)
	if !tt.HasText(i18n.T("分流模式")) {
		t.Fatalf("概览's way does not open it: %q", tt.Texts())
	}
}

// In the dialog, which is as white as a card, the buttons of 分应用代理 have
// the grey ground of a card's buttons.
func TestTabletAndroidAppProxyButtons(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	mobile.SetLook(mobile.Material)
	api, s, tt := newTabletSketch(t, 1180, 820)
	set := api.Settings()
	set.Android.AppProxyMode = model.AndroidAppProxyBlocklist
	set.Android.AppProxyPackages = []string{"com.example.app"}
	if err := api.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	s.navigate(env.Settings, "proxy:app-proxy")
	settlePhone(tt)
	settlePhone(tt) // the dialog fades in
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleCheckBox { // an app: a change to give up
			tapAt(tt, a.Bounds)
			break
		}
	}
	settlePhone(tt)
	img := drawn(tt)
	scale := float32(img.Bounds().Dx()) / 1180
	at := func(x, y float32) color.RGBA { return img.RGBAAt(int(x*scale), int(y*scale)) }
	for _, name := range []string{"放弃"} {
		b, ok := tt.AccessByRole(ui.RoleButton, i18n.T(name))
		if !ok {
			t.Fatalf("no %s: %q", name, tt.Texts())
		}
		y := b.Bounds.Y + b.Bounds.H/2
		if face, ground := at(b.Bounds.X+8, y), at(b.Bounds.X-4, y); face == ground {
			t.Errorf("%s has no ground of its own: %v", name, face)
		}
	}
}

// TestTabletBackAfterDialogClose verifies that Android back stays armed on a
// tablet immediately after closing a modal dialog and returns to 概览, while
// remaining disabled on root 概览.
func TestTabletBackAfterDialogClose(t *testing.T) {
	mobileLooks(t, func(t *testing.T) {
		_, s, tt := newTabletSketch(t, 1180, 820)
		s.navigate(env.Rules, "")
		tt.Frame()
		s.ask(i18n.T("测试确认"), i18n.T("确认内容"), i18n.T("确定"), false, nil)
		tt.Frame()
		if !s.confirmOpen {
			t.Fatal("confirm dialog did not open")
		}
		click(t, tt, i18n.T("取消"))
		tt.Frame()
		if s.confirmOpen || s.Page() != env.Rules {
			t.Fatalf("after close: confirmOpen=%v page=%s", s.confirmOpen, s.Page())
		}
		if !s.tabletCanBack() {
			t.Fatal("tabletCanBack should be true on 规则")
		}
		tt.Key(0, ui.KeyBack)
		tt.Frame()
		if s.Page() != env.Overview {
			t.Fatalf("after back: page=%s, want overview", s.Page())
		}
		if s.tabletCanBack() {
			t.Fatal("tabletCanBack should be false on root 概览")
		}
	})
}
