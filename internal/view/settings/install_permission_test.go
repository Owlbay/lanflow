package settings

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app/fake"
	"lanflow/internal/platform/perm"
	"lanflow/internal/platform/tunnel"
	"lanflow/internal/view/env/envtest"
)

// guardedUpdate is an update Android lets through only once allowed.
type guardedUpdate struct {
	fakeUpdate
	allowed bool
}

func (u *guardedUpdate) Install(ctx context.Context, progress func(done, total int64)) error {
	if err := u.fakeUpdate.Install(ctx, progress); err != nil || u.allowed {
		return err
	}
	return tunnel.ErrInstallPermission
}

type oneUpdate struct{ up Update }

func (oneUpdate) Enabled() bool                           { return true }
func (u oneUpdate) Check(context.Context) (Update, error) { return u.up, nil }

func installPage(t *testing.T, up Update) (*envtest.Perms, *Page, *rec) {
	t.Helper()
	mobile.SetLook(mobile.Material)
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	api := envtest.PermsOver(fake.NewInstant())
	api.SetPermission(perm.InstallApps, perm.Blocked, false)
	e, r := testEnv(api.Fake)
	e.API, e.Mac, e.Mobile, e.Phone = api, false, true, true
	p := New(e)
	p.tab = tabAbout
	p.SetUpdater(oneUpdate{up}, nil)
	p.CheckAppUpdate(true, nil)
	api.Calls()
	return api, p, r
}

// TestInstallPermissionRefused: without the permission the download is not a
// failed update. The row says what to do, the question before leaving can be
// turned down, and once it is given on return the installation goes on, once.
func TestInstallPermissionRefused(t *testing.T) {
	up := &guardedUpdate{fakeUpdate: fakeUpdate{version: "0.3.0"}}
	api, p, r := installPage(t, up)
	r.confirmAccept = false
	p.InstallAppUpdate()
	info := p.UpdateInfo()
	if info.Err != "" || info.Installed || info.Installing || up.installs != 1 {
		t.Fatalf("refused: %+v, %d installs", info, up.installs)
	}
	if !slices.Equal(r.confirms, []string{"允许安装应用"}) || len(r.toasts) != 0 {
		t.Fatalf("confirms %q, toasts %q", r.confirms, r.toasts)
	}
	if got := api.Calls(); !slices.Equal(got, []string{"request install-apps"}) {
		t.Fatalf("取消 did %q", got)
	}

	tt := ui.NewTester(p.View, 390, 1600)
	tt.Frame()
	if !tt.HasText("要先允许安装应用") || !tt.HasText("打开系统设置") || strings.Contains(fmt.Sprint(tt.Texts()), "更新失败") {
		t.Fatalf("the row: %q", tt.Texts())
	}
	if err := tt.Click("打开系统设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := api.Calls(); !slices.Contains(got, "settings install-apps") || len(r.confirms) != 1 {
		t.Fatalf("the button did %q, asked %q", got, r.confirms)
	}

	// Back and forth without giving it: nothing is installed.
	for range 3 {
		p.e.ResumePermitted()
	}
	if up.installs != 1 {
		t.Fatalf("%d installs without the permission", up.installs)
	}

	up.allowed = true
	api.SetPermission(perm.InstallApps, perm.Allowed, false)
	p.e.ResumePermitted()
	p.e.ResumePermitted()
	if info := p.UpdateInfo(); !info.Installed || up.installs != 2 {
		t.Fatalf("given: %+v, %d installs", info, up.installs)
	}
	tt.Frame()
	if tt.HasText("要先允许安装应用") {
		t.Fatalf("still said: %q", tt.Texts())
	}
}

// Yes to the question goes there as well; a newer version found meanwhile is
// not installed in its place without a click.
func TestInstallPermissionConfirmed(t *testing.T) {
	for _, newer := range []bool{false, true} {
		t.Run(fmt.Sprint("newer=", newer), func(t *testing.T) {
			up := &guardedUpdate{fakeUpdate: fakeUpdate{version: "0.3.0"}}
			api, p, _ := installPage(t, up)
			p.InstallAppUpdate()
			if got := api.Calls(); !slices.Equal(got, []string{"request install-apps", "settings install-apps"}) {
				t.Fatalf("calls %q", got)
			}
			up.allowed = true
			api.SetPermission(perm.InstallApps, perm.Allowed, false)
			want := 2
			if newer {
				p.mu.Lock()
				p.update.found = &fakeUpdate{version: "0.4.0"}
				p.mu.Unlock()
				want = 1
			}
			p.e.ResumePermitted()
			if up.installs != want {
				t.Fatalf("%d installs, want %d", up.installs, want)
			}
		})
	}
}

// The package may be gone by the time the user is back: it is downloaded anew
// and installed.
func TestInstallPermissionPackageGone(t *testing.T) {
	apk := []byte("LANFLOW-APK")
	downloads := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "SHA256SUMS.txt") {
			fmt.Fprintf(w, "%s  lanflow-0.3.0-android-arm64.apk\n", sha256Hex(apk))
			return
		}
		downloads++
		_, _ = w.Write(apk)
	}))
	defer srv.Close()
	dir, allowed, installed := t.TempDir(), false, ""
	u := &androidUpdater{enabled: true, releaseBase: srv.URL,
		cacheDir: func() string { return dir }, currentVer: func() string { return "0.1.0" },
		installAPK: func(_ context.Context, path string) error {
			if !allowed {
				return tunnel.ErrInstallPermission
			}
			if _, err := os.Stat(path); err != nil {
				return err
			}
			installed = path
			return nil
		},
		httpDirect: func(time.Duration) *http.Client { return srv.Client() },
	}
	up, err := u.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	api, p, _ := installPage(t, up)
	p.InstallAppUpdate()
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || downloads != 1 {
		t.Fatalf("cached %v after %d downloads", entries, downloads)
	}
	if err := os.Remove(dir + "/" + entries[0].Name()); err != nil {
		t.Fatal(err)
	}
	allowed = true
	api.SetPermission(perm.InstallApps, perm.Allowed, false)
	p.e.ResumePermitted()
	if info := p.UpdateInfo(); !info.Installed || installed == "" || downloads != 2 {
		t.Fatalf("%+v, installed %q, %d downloads", info, installed, downloads)
	}
}

// The ten minutes a permission is waited for start as the user leaves for it,
// not as the download began.
func TestInstallPermissionSlowDownload(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		up := &guardedUpdate{fakeUpdate: fakeUpdate{version: "0.3.0"}}
		up.midway = func() {
			if up.installs == 1 {
				time.Sleep(11 * time.Minute)
			}
		}
		api, p, _ := installPage(t, up)
		p.InstallAppUpdate()
		time.Sleep(15 * time.Second)
		up.allowed = true
		api.SetPermission(perm.InstallApps, perm.Allowed, false)
		p.e.ResumePermitted()
		if up.installs != 2 || !p.UpdateInfo().Installed {
			t.Fatalf("%d installs: %+v", up.installs, p.UpdateInfo())
		}
	})
}
