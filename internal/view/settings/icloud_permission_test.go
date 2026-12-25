package settings

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env/envtest"
)

// TestICloudListedOnIOS: iCloud Drive stays among the choices on iOS when it is
// not there, with why and the way to the system settings; choosing it changes
// nothing. Once it is there the line goes and it can be chosen.
func TestICloudListedOnIOS(t *testing.T) {
	const reason = "请先在系统设置里登录 iCloud 并打开云盘"
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	for _, phone := range []bool{true, false} {
		mobile.SetLook(mobile.Cupertino)
		api := envtest.PermsOver(fake.NewInstant())
		status := model.ConfigSyncStatus{State: model.SyncStateOff}
		api.Sync().Status = &status
		e, r := testEnv(api.Fake)
		e.API, e.Mac, e.Mobile, e.Phone = api, false, true, phone
		p := New(e)
		view := func(c *ui.Context) {
			if phone {
				ui.Column(c).Fill().Children(func() { p.phoneConfigSync(c) })
			} else {
				p.configSyncSection(c, c.Theme())
			}
		}
		tt := ui.NewTester(view, 390, 1400)
		tt.Frame()
		if !tt.HasText(reason) || !tt.HasText("打开系统设置") {
			t.Fatalf("phone=%v unavailable: %q", phone, tt.Texts())
		}
		if err := tt.Click("打开系统设置"); err != nil {
			t.Fatal(err)
		}
		if got := api.Calls(); !slices.Contains(got, "settings icloud") {
			t.Fatalf("phone=%v: %q", phone, got)
		}
		_, opts, pick := syncModes(e, e.API.ConfigSyncStatus())
		if !slices.Contains(opts, "iCloud 云盘") {
			t.Fatalf("phone=%v: choices %q", phone, opts)
		}
		pick(p, "iCloud 云盘")
		if got := e.API.Settings().Sync.Mode; got != model.SyncOff || !slices.Equal(r.toasts, []string{reason}) {
			t.Fatalf("phone=%v: mode %q, toasts %q", phone, got, r.toasts)
		}

		// The user signs in: a choice listed before works now.
		status.ICloudAvailable = true
		tt.Frame()
		if tt.HasText(reason) {
			t.Fatalf("phone=%v available: %q", phone, tt.Texts())
		}
		pick(p, "iCloud 云盘")
		if got := e.API.Settings().Sync.Mode; got != model.SyncICloud {
			t.Fatalf("phone=%v: mode %q", phone, got)
		}
	}

	// Android has no iCloud at all.
	mobile.SetLook(mobile.Material)
	e, _ := testEnv(fake.NewInstant())
	e.Mac, e.Mobile = false, true
	if _, opts, _ := syncModes(e, model.ConfigSyncStatus{}); slices.Contains(opts, "iCloud 云盘") {
		t.Fatalf("Android: %q", opts)
	}
}
