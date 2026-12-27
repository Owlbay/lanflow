package view

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// captureSnapshots are those of 抓包.
var captureSnapshots = []snapshot{
	{name: "capture", page: env.Capture},
	{name: "capture-detail", page: env.Capture, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, "login.example.com/oauth/token")
		time.Sleep(50 * time.Millisecond)
		tt.Frame()
		if _, ok := tt.AccessByRole(ui.RoleRadio, i18n.T("请求体")); !ok {
			click(t, tt, i18n.T("详情页签")) // a list, where the tabs do not fit
			tt.Frame()
		}
		click(t, tt, i18n.T("请求体"))
	}},
	{name: "capture-editor", page: env.Capture, prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.T("选择范围…"))
	}},
	{name: "capture-intro", page: env.Capture, prep: captureIntro},
	{name: "capture-cert-none", page: env.Capture, prep: certAt(model.CANone)},
	{name: "capture-cert-retired", page: env.Capture, prep: certAt(model.CARetired)},
	{name: "dialog-capture-cert-remove", page: env.Capture, desktop: true, prep: func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		certAt(model.CARetired)(t, api, s, tt)
		click(t, tt, i18n.T("移除…"))
	}},
	{name: "dialog-capture-cert-delete", page: env.Capture, prep: deleteCert},
	{name: "capture-cert-waiting", page: env.Capture, desktop: true, prep: certWaiting},
	{name: "capture-cert-off", page: env.Capture, prep: certWhileOff},
	{name: "capture-cert-left", page: env.Settings, arg: env.OpenPermissions, desktop: true, prep: func(_ *testing.T, api *fake.Fake, _ *Shell, _ *ui.Tester) {
		api.SetCaptureCA(model.CANone, time.Time{}, time.Time{})
		api.SetCaptureLeftoverRoots([]string{"AA"})
		api.SetPermission(perm.Certificate, perm.NotAsked, false)
		api.SetPermissionProblem(perm.Certificate, fmt.Sprintf(i18n.T("系统已不再信任根证书，但证书还留在钥匙串里：%v"), "keychain is locked"))
	}},
	{name: "capture-cert-linux", page: env.Capture, desktop: true, prep: onLinux(model.CANone)},
	{name: "capture-cert-linux-retired", page: env.Capture, desktop: true, prep: onLinux(model.CARetired)},
}

// captureIntro is what 选择范围… shows the first time.
func captureIntro(t *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
	set := api.CaptureStatus().Settings
	set.Acknowledged = false
	if err := api.SaveCaptureSettings(set); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find(i18n.T("选择范围…")); ok {
		click(t, tt, i18n.T("选择范围…"))
		return
	}
	// A bar without room for the button has it in 更多.
	click(t, tt, i18n.T("更多"))
	if err := tt.ChooseMenuItem(i18n.T("选择范围…")); err != nil {
		t.Fatalf("%v: %q", err, tt.Menu())
	}
	tt.CloseMenu()
}

// deleteCert asks before the root goes: where the user has the system trust it,
// as on a phone and a tablet, only its key does.
func deleteCert(t *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
	item := i18n.T("移除根证书并删除私钥…")
	if s.opts.Mobile {
		item = i18n.T("删除根证书私钥…")
	}
	click(t, tt, i18n.T("更多"))
	if err := tt.ChooseMenuItem(item); err != nil {
		t.Fatalf("%v: %q", err, tt.Menu())
	}
	tt.CloseMenu()
}

// certAt has the root stand at st, unused for eight days.
func certAt(st model.CAState) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(_ *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
		api.SetCaptureCA(st, time.Now().Add(80*24*time.Hour), time.Now().Add(-8*24*time.Hour))
		tt.Frame()
		pass(tt, time.Second) // the banner has its height
	}
}

// certWaiting is the system asking whether to take the trust back.
func certWaiting(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
	certAt(model.CARetired)(t, api, s, tt)
	click(t, tt, i18n.T("移除…"))
	pass(tt, time.Second)
	s.env.RunThen = func(func() error, func(error)) {} // nobody answers
	click(t, tt, i18n.T("移除"))
	api.SetPermission(perm.Certificate, perm.NotAsked, false)
	system := envtest.PermsOver(api)
	system.SetWaiting(perm.Certificate, true)
	s.env.API = system
}

func certWhileOff(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
	if err := app.EditSettings(api, func(set *model.Settings) { set.CaptureEnabled = false }); err != nil {
		t.Fatal(err)
	}
	certAt(model.CARetired)(t, api, s, tt)
}

func onLinux(st model.CAState) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		s.env.Mac, s.env.Linux = false, true
		certAt(st)(t, api, s, tt)
	}
}
