package subs

import (
	"slices"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// readFile reads the subscription files the fake does not look at.
type readFile struct{ *fake.Fake }

func (a readFile) ImportSubscriptionFile(path string, use bool) (model.Subscription, error) {
	if err := envtest.Read(path); err != nil {
		return model.Subscription{}, err
	}
	return a.Fake.ImportSubscriptionFile(path, use)
}

// TestImportFileDropsCopy: the copy of a subscription file that a phone or a
// tablet gives the app goes once it is imported, or cannot be.
func TestImportFileDropsCopy(t *testing.T) {
	api := readFile{fake.NewInstant()}
	e, toasts := testEnv(api)
	p := New(e)
	p.SetAsync(func(fn func()) { fn() }, func() (string, bool) {
		paths, err := e.Open(mygo.OpenDialogOptions{})
		return paths[0], err == nil
	})
	envtest.CheckImports(t, e, "sub.yaml", func(pick envtest.Pick) {
		*toasts = nil
		had := len(api.Subscriptions())
		p.importFile()
		if added := len(api.Subscriptions()) - had; (added == 1) == pick.Bad || (len(*toasts) == 1 && (*toasts)[0] == envtest.ErrBad.Error()) != pick.Bad {
			t.Errorf("%s: added %d, said %q", pick.Where, added, *toasts)
		}
	})
}

// TestUpdateFromFileOnComputers: the copy gone, there is no 更新 for a
// subscription from a file on phones and tablets; it could only fail.
func TestUpdateFromFileOnComputers(t *testing.T) {
	for form, computer := range map[env.Form]bool{env.FormPhone: false, env.FormTablet: false, env.FormDesktop: true} {
		for name, want := range map[string]bool{"本地测试": computer, "我的机场": true} {
			e, _ := testEnv(fake.NewInstant())
			e.SetForm(form)
			tt := ui.NewTester(envtest.Themed(form, New(e).View), 1000, 900)
			if form == env.FormPhone {
				tt.SetSize(390, 900)
			}
			press(t, tt, "更多 "+name)
			menu := tt.Menu()
			if !slices.Contains(menu, "查看配置") {
				t.Fatalf("form %v, %s: menu %q", form, name, menu)
			}
			if got := slices.Contains(menu, "更新"); got != want {
				t.Errorf("form %v, %s: 更新 %v in %q", form, name, got, menu)
			}
		}
	}
}

// TestImportFileAsks: an import that needs the keychain asks, and reads the file
// then.
func TestImportFileAsks(t *testing.T) {
	a := envtest.NewLocked()
	e, _ := testEnv(a)
	p := New(e)
	p.SetAsync(func(fn func()) { fn() }, func() (string, bool) {
		paths, err := e.Open(mygo.OpenDialogOptions{})
		return paths[0], err == nil
	})
	envtest.CheckImportAsks(t, e, a, "sub.yaml", p.importFile)
	if n := len(a.Subscriptions()); n != 4 {
		t.Errorf("%d subscriptions", n)
	}
}
