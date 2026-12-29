package settings

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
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
		e, _ := testEnv(api.Fake)
		e.API, e.Mac, e.Mobile, e.Phone = api, false, true, phone
		var said []env.Note
		e.Notify = func(n env.Note) { said = append(said, n) }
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
		if got := e.API.Settings().Sync.Mode; got != model.SyncOff || len(said) != 1 || said[0].Title != "配置同步没有开启" || said[0].Detail != reason {
			t.Fatalf("phone=%v: mode %q, said %+v", phone, got, said)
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

// Android cannot sync with a folder yet, so 同步位置 does not offer one; a
// phone of Apple's does. A folder already in effect stays on the list.
func TestAndroidOffersNoSyncFolder(t *testing.T) {
	const folder = "自定义文件夹…"
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	for _, tc := range []struct {
		look mobile.Look
		mode string
		want bool
	}{
		{mobile.Material, model.SyncOff, false},
		{mobile.Material, model.SyncFolder, true},
		{mobile.Cupertino, model.SyncOff, true},
	} {
		mobile.SetLook(tc.look)
		e, _ := testEnv(fake.NewInstant())
		e.Mac, e.Mobile = false, true
		cur, opts, _ := syncModes(e, model.ConfigSyncStatus{Mode: tc.mode})
		if got := slices.Contains(opts, folder); got != tc.want {
			t.Errorf("look %v, mode %q: folder offered %v, want %v: %q", tc.look, tc.mode, got, tc.want, opts)
		}
		if !slices.Contains(opts, cur) {
			t.Errorf("look %v, mode %q: %q in effect is not on the list %q", tc.look, tc.mode, cur, opts)
		}
	}
}

// The sync tab is where iCloud Drive is looked for; until it was, nothing
// says it is missing.
func TestSyncTabLooksForICloud(t *testing.T) {
	f := &icloudLooks{Fake: fake.NewInstant()}
	e, _ := testEnv(f.Fake)
	e.API = f
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 800)
	if f.looks != 0 {
		t.Fatal("常规 looked for iCloud")
	}
	p.tab = tabSync
	tt.Frame()
	tt.Frame()
	if f.looks != 1 {
		t.Fatalf("looked %d times", f.looks)
	}
}

type icloudLooks struct {
	*fake.Fake
	looks int
	set   []string
	// signedIn: the next look finds iCloud Drive.
	signedIn bool
}

func (f *icloudLooks) LookForICloud() {
	f.looks++
	if f.signedIn {
		f.Sync().Status.ICloudAvailable = true
	}
}

func (f *icloudLooks) SetConfigSync(mode, _, _ string) error {
	f.set = append(f.set, mode)
	return nil
}

// With the sync tab open the user may turn iCloud Drive on in the system
// settings: it is looked for again as Lanflow comes back, and as iCloud is
// chosen.
func TestICloudLooksAgain(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	mobile.SetLook(mobile.Cupertino)
	f := &icloudLooks{Fake: fake.NewInstant()}
	f.Sync().Status = &model.ConfigSyncStatus{State: model.SyncStateOff}
	e, r := testEnv(f.Fake)
	e.API, e.Mac, e.Mobile, e.Phone = f, false, true, true
	p := New(e)
	p.tab = tabSync
	tt := ui.NewTester(p.View, 390, 1600)
	tt.Frame()
	if f.looks != 1 {
		t.Fatalf("looked %d times", f.looks)
	}
	e.CameToFront()
	tt.Frame()
	tt.Frame()
	if f.looks != 2 {
		t.Fatalf("back: looked %d times", f.looks)
	}
	// Signed in without the page hearing of it: choosing it looks first.
	f.signedIn = true
	_, _, pick := syncModes(e, f.ConfigSyncStatus())
	pick(p, "iCloud 云盘")
	if f.looks != 3 || !slices.Equal(f.set, []string{model.SyncICloud}) || len(r.toasts) != 0 {
		t.Fatalf("looks %d, set %q, toasts %q", f.looks, f.set, r.toasts)
	}
}
