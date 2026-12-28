package overview

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
	"lanflow/internal/view/subs"
)

// errBadFile is why a file named fail is not imported.
var errBadFile = errors.New("不是 Clash/Mihomo 格式的配置")

// firstImport is the fake without a subscription. Its import starts the core
// with the first one, as the service's does, unless phone.
type firstImport struct {
	*fake.Fake
	phone   bool
	missing bool          // there is no core
	broken  bool          // the core failed, and fails again when started
	gate    chan struct{} // an import waits for it, listed and not in use yet; nil to go on

	mu      sync.Mutex
	imports int
	starts  int
	listed  bool   // imported and not yet checked
	phase   string // of an import started elsewhere
}

func newFirstImport() *firstImport {
	f := &firstImport{Fake: fake.NewInstant()}
	f.ClearSubscriptions()
	return f
}

func (f *firstImport) Status() model.Status {
	st := f.Fake.Status()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listed {
		st.HasSubscriptions, st.CurrentSubscription, st.ImportPhase = true, "", model.ImportValidating
	}
	if f.phase != "" {
		st.ImportPhase = f.phase
	}
	if f.broken && st.Core != model.CoreStarting {
		st.Core, st.CoreError = model.CoreError, "permission denied"
	}
	if f.missing {
		st.Core, st.CoreError = model.CoreMissing, "没有内核"
	}
	return st
}

func (f *firstImport) add(do func() (model.Subscription, error)) (model.Subscription, error) {
	f.mu.Lock()
	f.imports++
	f.listed = f.gate != nil
	f.mu.Unlock()
	if f.gate != nil {
		<-f.gate
	}
	sub, err := do()
	f.mu.Lock()
	f.listed = false
	f.mu.Unlock()
	if err == nil && !f.phone {
		_ = f.StartCore() // Status has the error
	}
	return sub, err
}

func (f *firstImport) ImportSubscriptionURL(url, name, ua string, viaProxy, use bool) (model.Subscription, error) {
	return f.add(func() (model.Subscription, error) { return f.Fake.ImportSubscriptionURL(url, name, ua, viaProxy, use) })
}

func (f *firstImport) ImportSubscriptionFile(path string, use bool) (model.Subscription, error) {
	return f.add(func() (model.Subscription, error) {
		if strings.Contains(path, "fail") {
			return model.Subscription{}, errBadFile
		}
		return f.Fake.ImportSubscriptionFile(path, use)
	})
}

func (f *firstImport) StartCore() error {
	f.mu.Lock()
	f.starts++
	missing := f.missing
	f.mu.Unlock()
	if missing {
		return i18n.Error("没有内核")
	}
	err := f.Fake.StartCore()
	if f.broken {
		return errors.New("permission denied")
	}
	return err
}

// setPhase has an import started elsewhere be at phase, "" for none.
func (f *firstImport) setPhase(phase string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.phase = phase
}

func (f *firstImport) counts() (imports, starts int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.imports, f.starts
}

// firstRunPage is the page over api in a window of form.
func firstRunPage(api app.API, form env.Form) (*Page, *env.Env, *rec, *ui.Tester) {
	e, r := testEnv(fake.NewInstant())
	e.API = api
	e.SetForm(form)
	if f, ok := api.(*firstImport); ok {
		f.phone = e.Mobile
	}
	p := New(e)
	size := map[env.Form][2]int{env.FormDesktop: {960, 700}, env.FormTablet: {960, 780}, env.FormPhone: {390, 700}}[form]
	return p, e, r, ui.NewTester(envtest.Themed(form, p.View), size[0], size[1])
}

// welcomes reports whether tt shows the first-run screen.
func welcomes(tt *ui.Tester) bool { return tt.HasText("先复制机场提供的订阅链接") }

// TestWelcome: on every form, 从剪贴板导入 imports the link on the clipboard,
// or opens the dialog where there is none; an import that failed says why on
// the same screen; one that came through starts the core once, but on a phone
// or a tablet, where it is the VPN, not at all, and leaves the screen to 概览.
func TestWelcome(t *testing.T) {
	forms := map[string]env.Form{"desktop": env.FormDesktop, "tablet": env.FormTablet, "phone": env.FormPhone}
	for name, form := range forms {
		t.Run(name, func(t *testing.T) {
			once := 1
			if form != env.FormDesktop {
				once = 0
			}
			press := func(t *testing.T, tt *ui.Tester, label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatalf("%v: %q", err, tt.Texts())
				}
				tt.Frame()
			}
			t.Run("buttons", func(t *testing.T) {
				_, _, _, tt := firstRunPage(newFirstImport(), form)
				tt.Frame()
				least := float32(32)
				if form != env.FormDesktop {
					least = env.TouchSize
				}
				for _, label := range []string{"从剪贴板导入", "输入链接…", "选择文件…"} {
					if a, ok := tt.AccessByRole(ui.RoleButton, label); !ok || a.Bounds.H < least {
						t.Errorf("%s: %+v (%v)", label, a.Bounds, ok)
					}
				}
			})
			t.Run("link", func(t *testing.T) {
				api := newFirstImport()
				_, _, r, tt := firstRunPage(api, form)
				tt.SetClipboard(" https://example.com/sub\n")
				if !welcomes(tt) || tt.HasText("出口") {
					t.Fatalf("no first-run screen: %q", tt.Texts())
				}
				press(t, tt, "从剪贴板导入")
				if imports, starts := api.counts(); imports != 1 || starts != once {
					t.Errorf("%d imports, %d starts", imports, starts)
				}
				all := api.Subscriptions()
				if len(all) != 1 || all[0].URL != "https://example.com/sub" || !all[0].Current {
					t.Errorf("subscriptions %+v", all)
				}
				if welcomes(tt) || !tt.HasText(map[bool]string{true: "已连接", false: "未连接"}[once == 1]) {
					t.Errorf("no 概览: %q", tt.Texts())
				}
				if len(r.toasts) != 0 || len(r.nav) != 0 {
					t.Errorf("toasts %q, went to %q", r.toasts, r.nav)
				}
			})
			t.Run("no link", func(t *testing.T) {
				for _, clip := range []string{"", "hello", "ss://YWVz@1.2.3.4:1"} {
					api := newFirstImport()
					_, _, r, tt := firstRunPage(api, form)
					tt.SetClipboard(clip)
					press(t, tt, "从剪贴板导入")
					if imports, _ := api.counts(); imports != 0 {
						t.Errorf("%q: imported", clip)
					}
					if !slices.Equal(r.nav, []string{"subs:" + env.ImportNoLink}) || len(r.toasts) != 0 {
						t.Errorf("%q: went to %q", clip, r.nav)
					}
				}
			})
			t.Run("enter", func(t *testing.T) {
				_, _, r, tt := firstRunPage(newFirstImport(), form)
				tt.SetClipboard("https://example.com/sub")
				press(t, tt, "输入链接…")
				if !slices.Equal(r.nav, []string{"subs:" + env.ImportFirst}) || len(r.toasts) != 0 {
					t.Errorf("went to %q, toasts %q", r.nav, r.toasts)
				}
			})
			t.Run("fails", func(t *testing.T) {
				api := newFirstImport()
				_, _, r, tt := firstRunPage(api, form)
				tt.SetClipboard("https://example.com/fail")
				press(t, tt, "从剪贴板导入")
				why := "下载失败：HTTP 403。链接可能已失效、被服务商拒绝，或需要特定的 User-Agent，请到服务商处重新复制订阅链接"
				if !tt.HasText(why) || !tt.HasText("从剪贴板导入") || len(r.toasts) != 0 {
					t.Fatalf("toasts %q, texts %q", r.toasts, tt.Texts())
				}
				if _, starts := api.counts(); starts != 0 {
					t.Errorf("%d starts", starts)
				}
				tt.SetClipboard("https://example.com/sub")
				press(t, tt, "从剪贴板导入")
				if tt.HasText(why) || tt.HasText("从剪贴板导入") {
					t.Errorf("the second try: %q", tt.Texts())
				}
			})
			t.Run("file", func(t *testing.T) {
				api := newFirstImport()
				p, _, r, tt := firstRunPage(api, form)
				picked := false
				p.welcome.pickFile = func() (string, bool) { return "/tmp/a.yaml", picked }
				press(t, tt, "选择文件…") // and none is chosen
				if imports, _ := api.counts(); imports != 0 || !welcomes(tt) {
					t.Fatalf("%d imports: %q", imports, tt.Texts())
				}
				picked = true
				press(t, tt, "选择文件…")
				if imports, starts := api.counts(); imports != 1 || starts != once || welcomes(tt) || len(r.toasts) != 0 {
					t.Errorf("%d imports, %d starts, toasts %q: %q", imports, starts, r.toasts, tt.Texts())
				}
			})
			t.Run("no core", func(t *testing.T) {
				api := newFirstImport()
				api.missing = true
				_, _, r, tt := firstRunPage(api, form)
				if tt.HasText("下载内核") {
					t.Errorf("before the import: %q", tt.Texts())
				}
				tt.SetClipboard("https://example.com/sub")
				press(t, tt, "从剪贴板导入")
				if len(api.Subscriptions()) != 1 || !tt.HasText("下载内核") || len(r.toasts) != 0 {
					t.Errorf("toasts %q, texts %q", r.toasts, tt.Texts())
				}
			})
		})
	}
}

// TestWelcomeBack: when the user leaves the import dialog, the button that
// opened it has the focus, once: it does not come back to it after they moved
// on.
func TestWelcomeBack(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		for arg, want := range map[string]string{env.ImportFirst: "输入链接…", env.ImportNoLink: "从剪贴板导入", "": ""} {
			_, e, _, tt := firstRunPage(newFirstImport(), form)
			check := func(when, want string) {
				t.Helper()
				tt.Frame()
				for _, label := range []string{"从剪贴板导入", "输入链接…", "选择文件…"} {
					if a, ok := tt.AccessByRole(ui.RoleButton, label); !ok || a.Focused != (label == want) {
						t.Errorf("form %v, %q, %s: %s has the focus: %v (%v)", form, arg, when, label, a.Focused, ok)
					}
				}
			}
			check("before", "")
			next := arg
			e.Arg = func(env.Page) string {
				a := next
				next = ""
				return a
			}
			check("back", want)
			if want == "" {
				continue
			}
			tt.Key(0, ui.KeyTab)
			after := map[string]string{"从剪贴板导入": "输入链接…", "输入链接…": "选择文件…"}[want]
			check("moved on", after)
		}
	}
}

// TestWelcomeWhileImporting: while the import runs the button says how far it
// is, further clicks import nothing, and the screen stays although the service
// lists the subscription already. An import that ends while the user is on
// another page is told there, and the page is right when they are back.
func TestWelcomeWhileImporting(t *testing.T) {
	for _, tc := range []struct {
		name, url string
		away      bool
		toast     string
	}{
		{name: "works", url: "https://example.com/sub"},
		{name: "works away", url: "https://example.com/sub", away: true, toast: "已导入并启动"},
		{name: "fails", url: "https://example.com/fail"},
		{name: "fails away", url: "https://example.com/fail", away: true, toast: "订阅没有导入"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := newFirstImport()
			api.gate = make(chan struct{})
			e, r := testEnv(fake.NewInstant())
			e.API = api
			a := envtest.NewAsync(e)
			p := New(e)
			away := false
			tt := ui.NewTester(a.View(envtest.Themed(env.FormDesktop, func(c *ui.Context) {
				if !away {
					p.View(c)
				}
			})), 960, 700)
			tt.SetClipboard(tc.url)
			if err := tt.Click("从剪贴板导入"); err != nil {
				t.Fatal(err)
			}
			for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
				if imports, _ := api.counts(); imports == 1 {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("nothing is imported")
				}
			}
			tt.Frame()
			if !welcomes(tt) || !tt.HasText("正在校验…") || tt.HasText("从剪贴板导入") {
				t.Fatalf("while it runs: %q", tt.Texts())
			}
			for _, label := range []string{"正在校验…", "输入链接…", "选择文件…"} {
				if a, ok := tt.AccessByRole(ui.RoleButton, label); ok {
					tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
				} else {
					t.Errorf("no button %s", label)
				}
			}
			away = tc.away
			tt.Frame()
			close(api.gate)
			a.Settle(tt.Frame)
			if imports, _ := api.counts(); imports != 1 || len(r.nav) != 0 {
				t.Errorf("%d imports, went to %q", imports, r.nav)
			}
			if got := strings.Join(r.toasts, "|"); got != tc.toast {
				t.Errorf("toasts %q, want %q", got, tc.toast)
			}
			away = false
			tt.Frame()
			failed := strings.HasSuffix(tc.url, "fail")
			if tt.HasText("从剪贴板导入") != failed || tt.HasText("下载失败：HTTP 403。链接可能已失效、被服务商拒绝，或需要特定的 User-Agent，请到服务商处重新复制订阅链接") != failed {
				t.Errorf("after it: %q", tt.Texts())
			}
		})
	}
}

// checkButtons fails unless the first-run screen's buttons, named as they are
// at rest, can be pressed or cannot.
func checkButtons(t *testing.T, tt *ui.Tester, disabled bool) {
	t.Helper()
	for _, label := range []string{"从剪贴板导入", "输入链接…", "选择文件…"} {
		if a, ok := tt.AccessByRole(ui.RoleButton, label); !ok || a.Disabled != disabled {
			t.Errorf("%s: disabled %v (%v), want %v", label, a.Disabled, ok, disabled)
		}
	}
}

// TestWelcomeWhilePicking: while the system's file dialog is open no other
// import starts here. When one started elsewhere is quicker, the file chosen
// is imported all the same. As 概览 shows by then, a notification says that one
// failed; one that is in shows on 订阅.
func TestWelcomeWhilePicking(t *testing.T) {
	for _, tc := range []struct {
		name, path string
		before     bool // the import from elsewhere has ended, else it still runs
		toast      string
		subs       int
	}{
		{name: "works", path: "/tmp/a.yaml", before: true, subs: 2},
		{name: "fails", path: "/tmp/fail.yaml", before: true, toast: "订阅没有导入", subs: 1},
		{name: "works meanwhile", path: "/tmp/a.yaml", subs: 1},
		{name: "fails meanwhile", path: "/tmp/fail.yaml"},
		{name: "none chosen"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := newFirstImport()
			p, e, r, tt := firstRunPage(api, env.FormDesktop)
			var choose func()
			e.Go = func(fn func()) { choose = fn }
			p.welcome.pickFile = func() (string, bool) { return tc.path, tc.path != "" }
			tt.SetClipboard("https://example.com/sub")
			if err := tt.Click("选择文件…"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			checkButtons(t, tt, true)
			_ = tt.Click("从剪贴板导入")
			_ = tt.Click("输入链接…")
			tt.Frame()
			if imports, _ := api.counts(); imports != 0 || len(r.nav) != 0 {
				t.Fatalf("%d imports, went to %q", imports, r.nav)
			}
			switch {
			case tc.before:
				if _, err := subs.ImportLink(e, subs.Link{URL: "https://example.com/other", Use: true}); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if welcomes(tt) {
					t.Fatalf("no 概览: %q", tt.Texts())
				}
			case tc.path != "":
				api.setPhase(model.ImportDownloading)
				tt.Frame()
			}
			choose()
			api.setPhase("")
			tt.Frame()
			if got := strings.Join(r.toasts, "|"); got != tc.toast {
				t.Errorf("toasts %q, want %q", got, tc.toast)
			}
			if got := len(api.Subscriptions()); got != tc.subs {
				t.Errorf("%d subscriptions, want %d", got, tc.subs)
			}
			if tc.subs > 0 {
				return
			}
			if failed := tc.path != ""; tt.HasText(errBadFile.Error()) != failed || welcomes(tt) == failed {
				t.Errorf("after it: %q", tt.Texts())
			}
			checkButtons(t, tt, false)
		})
	}
}

// TestWelcomeImportFromElsewhere: an import started on another page is on none
// of the buttons, which cannot be pressed: the line above them says how far it
// is.
func TestWelcomeImportFromElsewhere(t *testing.T) {
	api := newFirstImport()
	_, _, _, tt := firstRunPage(api, env.FormDesktop)
	for phase, want := range map[string]string{model.ImportDownloading: "正在下载…", model.ImportValidating: "正在校验…"} {
		api.setPhase(phase)
		tt.Frame()
		checkButtons(t, tt, true)
		if !tt.HasText(want) || welcomes(tt) {
			t.Errorf("%s: %q", phase, tt.Texts())
		}
	}
	api.setPhase("")
	tt.Frame()
	checkButtons(t, tt, false)
	if !welcomes(tt) {
		t.Errorf("after it: %q", tt.Texts())
	}
}

// TestFirstImportStartsOnce: the service starts the core with the first
// subscription, so the window does not start it again, which restarted it,
// whichever way the subscription came. After a start that failed there is no
// second, also when the core had failed before the import. On a phone neither
// starts it: that is the VPN, which only connecting starts.
func TestFirstImportStartsOnce(t *testing.T) {
	for _, broken := range []bool{false, true} {
		for _, phone := range []bool{false, true} {
			for _, file := range []bool{false, true} {
				api := newFirstImport()
				api.phone, api.broken = phone, broken
				e, _ := testEnv(fake.NewInstant())
				e.API, e.Mobile = api, phone
				var r subs.Imported
				var err error
				if file {
					r, err = subs.ImportFile(e, "/tmp/a.yaml", true)
				} else {
					r, err = subs.ImportLink(e, subs.Link{URL: "https://example.com/sub"})
				}
				_, starts := api.counts()
				ok := r.Started != broken && (r.StartErr != nil) == broken && starts == 1
				if phone {
					ok = !r.Started && r.StartErr == nil && starts == 0
				}
				if err != nil || !ok {
					t.Errorf("broken %v, phone %v, file %v: %d starts, %+v, %v", broken, phone, file, starts, r, err)
				}
			}
		}
	}
}
