package settings

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// Saving or clearing a credential says nothing: its field and row show it.
func TestCredentialSavedSilently(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	p := New(e)
	p.fbk.token = "test-token"
	p.saveFeedbackToken(nil)
	if !f.FeedbackInfo().TokenSet || len(r.toasts) != 0 {
		t.Fatalf("saved %v, toasts %q", f.FeedbackInfo().TokenSet, r.toasts)
	}
	p.clearFeedbackToken()
	if f.FeedbackInfo().TokenSet || len(r.toasts) != 0 {
		t.Errorf("cleared: set %v, toasts %q", f.FeedbackInfo().TokenSet, r.toasts)
	}
}

// What is copied is told by the control itself.
func TestCopyingSaysNothing(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	p := New(e)
	p.tab = tabAgent
	tt := ui.NewTester(p.View, 1000, 900)
	tt.Frame()
	if err := tt.Click("复制命令"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Frame()
	if tt.Clipboard() != MCPCommand(executable()) || len(r.toasts) != 0 {
		t.Errorf("clipboard %q, toasts %q", tt.Clipboard(), r.toasts)
	}

	phone := ui.NewTester(envtest.Themed(env.FormPhone, func(c *ui.Context) { p.phoneOverride(c, "o2") }), 390, 900)
	phone.Frame()
	if err := phone.Click("复制链接"); err != nil {
		t.Fatalf("%v: %q", err, phone.Texts())
	}
	phone.Frame()
	if phone.Clipboard() != "https://example.com/overrides/adblock.yaml" || len(r.toasts) != 0 {
		t.Errorf("clipboard %q, toasts %q", phone.Clipboard(), r.toasts)
	}
}

// On the settings, what an action did shows: no capsule says it again.
func TestDoneUnsaidOnItsPage(t *testing.T) {
	api, r, p, tt := corePage(t, env.FormDesktop, false)
	p.e.Shows = func(page env.Page) bool { return page == env.Settings }
	clickRole(t, tt, ui.RoleButton, "切换…")
	tt.Frame()
	if api.Settings().CoreVersion != waitingCore || len(r.toasts) != 0 {
		t.Errorf("core %q, told %q", api.Settings().CoreVersion, r.toasts)
	}

	f := fake.NewInstant()
	e, told := testEnv(f)
	e.Shows = p.e.Shows
	cache := ui.NewTester(New(e).View, 1000, 1200)
	cache.Frame()
	clickRole(t, cache, ui.RoleButton, "清理缓存")
	cache.Frame()
	if !cache.HasText("内核缓存 128.0 KB · 共 128.0 KB") || len(told.toasts) != 0 {
		t.Errorf("toasts %q, %q", told.toasts, cache.Texts())
	}
}

// What was done is said once the user has gone to another section, which does
// not show it.
func TestDoneSaidInAnotherSection(t *testing.T) {
	for _, moved := range []bool{false, true} {
		e, r := testEnv(fake.NewInstant())
		e.Shows = func(p env.Page) bool { return p == env.Settings }
		var jobs []func()
		e.RunThen = func(job func() error, done func(error)) {
			jobs = append(jobs, func() {
				var err error
				if job != nil {
					err = job()
				}
				if done != nil {
					done(err)
				}
			})
		}
		p := New(e)
		p.tab = tabKernel
		tt := ui.NewTester(p.View, 1000, 2600)
		tt.Frame()
		jobs = nil
		if err := tt.Click("立即更新"); err != nil {
			t.Fatal(err)
		}
		if moved {
			p.tab = tabTheme
			tt.Frame()
		}
		for i := 0; i < len(jobs); i++ {
			jobs[i]()
		}
		if told := len(r.toasts) == 1; told != moved {
			t.Errorf("moved %v: %q", moved, r.toasts)
		}
	}
}

// On a phone a page pushed over the section hides what was done; back from one it
// shows.
func TestDoneSaidUnderPushedPage(t *testing.T) {
	e, r := testEnv(fake.NewInstant())
	e.Shows = func(p env.Page) bool { return p == env.Settings }
	p := New(e)
	say := p.sayAway("done")
	p.pushPage("x", func(*ui.Context) {})
	say()
	if len(r.toasts) != 1 {
		t.Errorf("under a page: %q", r.toasts)
	}
	r.toasts = nil
	here := p.sayAway("done")
	here()
	back := p.sayAway("done")
	p.sub = nil
	back()
	if len(r.toasts) != 0 {
		t.Errorf("on it, or back from it: %q", r.toasts)
	}
}

// nothingToClean has no cache it can clean, as while the core runs.
type nothingToClean struct{ *fake.Fake }

func (nothingToClean) CleanCaches() (int64, error) { return 0, nil }

// 清理缓存 that freed nothing says so: the row stays as it was.
func TestNothingToClean(t *testing.T) {
	e, r := testEnv(fake.NewInstant())
	e.API = nothingToClean{fake.NewInstant()}
	e.Shows = func(p env.Page) bool { return p == env.Settings }
	tt := ui.NewTester(New(e).View, 1000, 1200)
	tt.Frame()
	clickRole(t, tt, ui.RoleButton, "清理缓存")
	tt.Frame()
	if len(r.toasts) != 1 || r.toasts[0] != "没有可清理的缓存" {
		t.Errorf("%q", r.toasts)
	}
}
