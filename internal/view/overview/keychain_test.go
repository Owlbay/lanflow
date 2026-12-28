package overview

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env/envtest"
)

const needsKeychain = "启动需要读取节点密码"

// keychainPage is 概览 on a Mac whose core waits for the keychain, which stands
// at state. asked are our own questions; a yes to them is up to yes.
type keychainPage struct {
	*vpnPage
	asked []string
	yes   bool
}

func newKeychainPage(t *testing.T, state perm.State) *keychainPage {
	t.Helper()
	k := &keychainPage{vpnPage: &vpnPage{t: t, api: &vpnAPI{Perms: envtest.NewPerms()}}, yes: true}
	k.api.NeedKeychain(app.PermissionStatus{State: state})
	k.e, k.r = testEnv(fake.NewInstant())
	k.e.API = k.api
	k.e.Confirm = func(title, _, ok string, _ bool, onOK func()) {
		k.asked = append(k.asked, title+"/"+ok)
		if k.yes {
			onOK()
		}
	}
	k.p = New(k.e)
	k.tt = ui.NewTester(k.p.View, 960, 640)
	k.tt.Frame()
	return k
}

// tap is a click on what is called label, and all that comes of it.
func (k *keychainPage) tap(label string) {
	k.t.Helper()
	if err := k.tt.Click(label); err != nil {
		k.t.Fatal(err)
	}
	k.tt.Frame()
	k.tt.Frame()
}

// TestKeychainCard: the card says what the core waits for, as no failure.
func TestKeychainCard(t *testing.T) {
	for state, want := range map[perm.State]struct{ has, not []string }{
		perm.Denied:  {[]string{"未连接", needsKeychain, "继续"}, []string{"连接失败", "重试", "切换节点", "查看日志"}},
		perm.Unknown: {[]string{"未连接", needsKeychain, "继续"}, []string{"连接失败", "重试"}},
		perm.Blocked: {[]string{"未连接", "macOS 暂时不再询问。请注销这台 Mac 再登录，然后重试。", "重试"}, []string{"连接失败", "继续"}},
	} {
		k := newKeychainPage(t, state)
		k.shows(want.has...)
		k.hides(want.not...)
		if len(k.asked) != 0 || len(k.api.Calls()) != 0 {
			t.Errorf("%s: asked without a click: %q", state, k.asked)
		}
	}
}

// TestKeychainAsksAndStarts: our question, the system's, and the core starts,
// from the button as from the switch, 系统代理 and any other place.
func TestKeychainAsksAndStarts(t *testing.T) {
	for name, do := range map[string]func(k *keychainPage){
		"button": func(k *keychainPage) { k.tap("继续") },
		"switch": func(k *keychainPage) { k.tap("内核开关") },
		"system proxy": func(k *keychainPage) {
			k.tap("系统代理开关")
			if !k.api.Status().SystemProxy {
				k.t.Error("the system proxy is off")
			}
		},
		"elsewhere": func(k *keychainPage) {
			if err := k.e.StartCore(nil); err != nil {
				k.t.Error(err)
			}
			k.tt.Frame()
		},
	} {
		t.Run(name, func(t *testing.T) {
			k := newKeychainPage(t, perm.Denied)
			do(k)
			if !slices.Equal(k.asked, []string{"需要访问钥匙串/继续"}) || !slices.Equal(k.api.Calls(), []string{"request keychain"}) {
				t.Errorf("asked %q", k.asked)
			}
			if st := k.api.Status(); st.Core != model.CoreRunning || len(k.r.toasts) != 0 {
				t.Errorf("core %v, toasts %q", st.Core, k.r.toasts)
			}
			k.hides(needsKeychain)
		})
	}
}

// TestKeychainRefused: a no to either question changes nothing, and is no
// error; the button is there to try again.
func TestKeychainRefused(t *testing.T) {
	for name, set := range map[string]func(k *keychainPage){
		"our question": func(k *keychainPage) { k.yes = false },
		"the system's": func(k *keychainPage) {
			k.api.Answer = func(id app.Permission, _ app.PermissionOp) error {
				return &app.AuthError{Permission: id, State: perm.Denied}
			}
		},
		"closed": func(k *keychainPage) {
			k.api.Answer = func(app.Permission, app.PermissionOp) error { return app.ErrAuthCanceled }
		},
	} {
		t.Run(name, func(t *testing.T) {
			k := newKeychainPage(t, perm.Denied)
			set(k)
			for range 2 {
				k.tap("继续")
				if st := k.api.Status(); st.Core != model.CoreStopped || len(k.r.toasts) != 0 {
					t.Fatalf("core %v, toasts %q", st.Core, k.r.toasts)
				}
				k.shows("未连接", needsKeychain, "继续")
			}
			if len(k.asked) != 2 {
				t.Errorf("asked %q", k.asked)
			}
		})
	}
}

// Config sync that waits for the yes to a new key says so, with the way there:
// nothing else on the page does. Of any other wait for the key 订阅 tells.
func TestSyncWaitsForNewKey(t *testing.T) {
	const why = "配置同步已暂停：本机的加密密钥不见了。请先新建密钥。"
	for _, backups := range []int{0, 1} {
		f := fake.NewInstant()
		f.Sync().Status = &model.ConfigSyncStatus{Mode: model.SyncFolder, Dir: "/d", Path: "/d/lanflow.yaml", State: model.SyncStateError, Paused: true, NewKeyBackups: backups, Error: why}
		e, r := testEnv(f)
		tt := ui.NewTester(New(e).View, 1000, 1600)
		if said := tt.HasText(why); said != (backups > 0) {
			t.Errorf("%d backups: said %v", backups, said)
		}
		if backups == 0 {
			continue
		}
		if err := tt.Click("查看"); err != nil || !slices.Contains(r.nav, "settings:sync") {
			t.Errorf("%v, went to %q", err, r.nav)
		}
	}
}
