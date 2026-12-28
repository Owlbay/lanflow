package overview

import (
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// readFirst reads the files the fake does not look at.
type readFirst struct{ *firstImport }

func (a readFirst) ImportSubscriptionFile(path string, use bool) (model.Subscription, error) {
	if err := envtest.Read(path); err != nil {
		return model.Subscription{}, err
	}
	return a.firstImport.ImportSubscriptionFile(path, use)
}

// TestWelcomeFileDropsCopy: as TestImportFileDropsCopy of 订阅, on the
// first-run screen.
func TestWelcomeFileDropsCopy(t *testing.T) {
	api := readFirst{newFirstImport()}
	p, e, _, _ := firstRunPage(api, env.FormPhone)
	p.welcome.pickFile = func() (string, bool) {
		paths, err := e.Open(mygo.OpenDialogOptions{})
		return paths[0], err == nil
	}
	envtest.CheckImports(t, e, "sub.yaml", func(pick envtest.Pick) {
		api.ClearSubscriptions()
		p.importFile()
		if failed := p.welcome.err == envtest.ErrBad.Error(); failed != pick.Bad {
			t.Errorf("%s: failed with %q", pick.Where, p.welcome.err)
		}
	})
}

// TestUpdateFromFileOnComputers: as in 订阅, 更新订阅 is not there on phones
// and tablets while the subscription in use came from a file.
func TestUpdateFromFileOnComputers(t *testing.T) {
	for form, computer := range map[env.Form]bool{env.FormPhone: false, env.FormTablet: false, env.FormDesktop: true} {
		f := fake.NewInstant()
		e, _ := testEnv(f)
		e.SetForm(form)
		p := New(e)
		tt := ui.NewTester(envtest.Themed(form, func(c *ui.Context) {
			if form == env.FormPhone {
				p.PhoneActions(c)
			} else {
				p.View(c)
			}
		}), 1100, 760)
		tt.SetScale(0.1) // as in TestHeaderActions
		for id, want := range map[string]bool{"s3": computer, "s1": true} {
			if err := f.UseSubscription(id); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if _, ok := tt.AccessByRole(ui.RoleButton, "全部测速"); !ok {
				t.Fatalf("form %v: no buttons: %q", form, tt.Texts())
			}
			if _, got := tt.AccessByRole(ui.RoleButton, "更新订阅"); got != want {
				t.Errorf("form %v, %s in use: 更新订阅 %v", form, id, got)
			}
		}
	}
}

// TestWelcomeFileAsks: as TestImportFileAsks of 订阅.
func TestWelcomeFileAsks(t *testing.T) {
	a := envtest.NewLocked()
	a.ClearSubscriptions()
	e, _ := testEnv(a.Fake)
	e.API = a
	p := New(e)
	p.welcome.pickFile = func() (string, bool) {
		paths, err := e.Open(mygo.OpenDialogOptions{})
		return paths[0], err == nil
	}
	envtest.CheckImportAsks(t, e, a, "sub.yaml", p.importFile)
	if n := len(a.Subscriptions()); n != 1 || p.welcome.err != "" {
		t.Errorf("%d subscriptions, %q", n, p.welcome.err)
	}
}
