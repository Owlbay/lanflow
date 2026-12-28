package settings

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// permPage is 授权 of a page in form, over a system that prompts for nothing
// by itself.
func permPage(t *testing.T, form env.Form) (*envtest.Perms, *rec, *Page, *ui.Tester) {
	t.Helper()
	api := envtest.NewPerms()
	e, r := testEnv(api.Fake)
	e.API = api
	e.SetForm(form)
	e.Mac = form == env.FormDesktop
	p := New(e)
	r.arg = env.OpenPermissions
	w := 1000
	if form == env.FormPhone {
		w = 390
	}
	tt := ui.NewTester(envtest.Themed(form, p.View), w, 900)
	tt.Frame()
	if p.Tab() != env.OpenPermissions {
		t.Fatalf("section %s", p.Tab())
	}
	return api, r, p, tt
}

var forms = []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone}

// 授权 lists what was used and nothing else, and says so when nothing was.
func TestPermissionsListOnlyUsed(t *testing.T) {
	const none = "还没有用到系统授权"
	for _, form := range forms {
		api, _, _, tt := permPage(t, form)
		if !tt.HasText(none) {
			t.Fatalf("form %d, empty: %q", form, tt.Texts())
		}
		api.SetPermission(perm.Location, perm.NotAsked, false)
		api.SetPermission(perm.LoginItem, perm.NotNeeded, false)
		api.SetPermission(perm.Shortcuts, perm.Unsupported, false)
		tt.Frame()
		if !tt.HasText(none) || tt.HasText("定位") {
			t.Fatalf("form %d, nothing used: %q", form, tt.Texts())
		}
		api.SetPermission(perm.Helper, perm.Allowed, false)
		api.SetPermission(perm.Notifications, perm.Blocked, false)
		tt.Frame()
		for text, want := range map[string]bool{none: false, "权限组件": true, "用于 TUN 模式": true, "已安装": true,
			"通知": true, "断线和更新失败只在应用内显示": true, "打开系统设置": true,
			"定位": false, "开机时启动": false, "全局快捷键": false, "VPN": false, "钥匙串": false} {
			if tt.HasText(text) != want {
				t.Errorf("form %d: %q shows: %v, want %v (%q)", form, text, !want, want, tt.Texts())
			}
		}
		// What needs the user is above the rest, though it is listed later.
		todo, _ := tt.Find("通知")
		rest, _ := tt.Find("权限组件")
		if todo.Y >= rest.Y {
			t.Errorf("form %d: 通知 at %v is under 权限组件 at %v", form, todo.Y, rest.Y)
		}
	}
}

func TestPermissionLists(t *testing.T) {
	all := []app.PermissionStatus{
		{ID: "used", State: perm.Allowed},
		{ID: "failed", State: perm.Allowed, Problem: "解锁失败"},
		{ID: "refused", State: perm.Denied},
		{ID: "blocked", State: perm.Blocked},
		{ID: "restricted", State: perm.Restricted, Pending: true},
		{ID: "not told", State: perm.Unknown},
		{ID: "not told, left out", State: perm.Unknown, Pending: true},
		{ID: "never asked", State: perm.NotAsked},
		{ID: "closed", State: perm.Dismissed},
		{ID: "left out", State: perm.NotAsked, Pending: true},
		{ID: "prompting", State: perm.NotAsked, Waiting: true},
		{ID: "not needed", State: perm.NotNeeded, Pending: true},
		{ID: "unsupported", State: perm.Unsupported},
		{ID: perm.Keychain, State: perm.NotAsked, Needed: true}, // at the start: refused by the system, without asking
		{ID: perm.Location, State: perm.NotAsked, Needed: true}, // the rule that needs it says so
	}
	todo, rest := permissionLists(all)
	ids := func(l []app.PermissionStatus) (ids []string) {
		for _, st := range l {
			ids = append(ids, string(st.ID))
		}
		return ids
	}
	if got := ids(todo); !slices.Equal(got, []string{"failed", "refused", "blocked", "not told, left out", "left out", "prompting", string(perm.Keychain)}) {
		t.Errorf("to do: %q", got)
	}
	if got := ids(rest); !slices.Equal(got, []string{"used", "restricted", "not told"}) {
		t.Errorf("the rest: %q", got)
	}
}

// Each time the section comes up the system is asked how things stand, and
// not with every frame.
func TestPermissionsRecheckedWhenShown(t *testing.T) {
	api, r, _, tt := permPage(t, env.FormDesktop)
	count := func(when string, want int) {
		t.Helper()
		tt.Frame()
		tt.Frame()
		if got := api.Calls(); len(got) != want {
			t.Errorf("%s: %q, want %d", when, got, want)
		}
	}
	count("shown", 1)
	count("still shown", 0)
	r.arg = "sync"
	count("another section", 0)
	r.arg = env.OpenPermissions
	count("shown again", 1)
}

// What Lanflow installed is removed from ⋯, after a yes; the rest has its
// page in the system settings, behind ⋯ or the whole row.
func TestPermissionsTakenBack(t *testing.T) {
	api, r, _, tt := permPage(t, env.FormDesktop)
	api.SetPermission(perm.Keychain, perm.Allowed, false)
	api.SetPermission(perm.Helper, perm.Allowed, false)
	api.SetPermission(perm.Certificate, perm.Allowed, false)
	api.SetPermission(perm.LocalNetwork, perm.Unknown, false)
	tt.Frame()
	api.Calls()
	choose := func(name, item string, want ...string) {
		t.Helper()
		found := false
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleMenuButton && a.Name == "更多" && a.Description != "" {
				if row, _ := tt.Find(name); a.Bounds.Y < row.Y+row.H+20 && a.Bounds.Y+a.Bounds.H > row.Y {
					tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
					found = true
					break
				}
			}
		}
		if found != (item != "") {
			t.Fatalf("%s has ⋯: %v", name, found)
		}
		if item == "" {
			return
		}
		tt.Frame()
		if err := tt.ChooseMenuItem(item); err != nil {
			t.Fatalf("%s: %v (%q)", name, err, tt.Menu())
		}
		tt.Frame()
		tt.Frame()
		if got := api.Calls(); !slices.Equal(got, want) {
			t.Errorf("%s › %s: %q, want %q", name, item, got, want)
		}
	}
	choose("钥匙串", "")
	r.confirmAccept = false
	choose("权限组件", "卸载…")
	r.confirmAccept = true
	choose("本地网络", "打开系统设置", "settings local-network")
	choose("抓包根证书", "移除…", "op remove-certificate")
	choose("权限组件", "卸载…", "op remove-helper")
	if !slices.Equal(r.confirms, []string{"卸载权限组件", "移除抓包根证书", "卸载权限组件"}) {
		t.Errorf("asked %q", r.confirms)
	}
	if tt.HasText("权限组件") || tt.HasText("抓包根证书") {
		t.Errorf("removed, they still show: %q", tt.Texts())
	}

	api, _, _, tt = permPage(t, env.FormPhone)
	api.SetPermission(perm.LocalNetwork, perm.Unknown, false)
	tt.Frame()
	api.Calls()
	if !tt.HasText("系统不提供状态") {
		t.Errorf("%q", tt.Texts())
	}
	clickRole(t, tt, ui.RoleButton, "本地网络")
	tt.Frame()
	if got := api.Calls(); !slices.Equal(got, []string{"settings local-network"}) {
		t.Errorf("a tap on the row: %q", got)
	}
}

// A helper that does not fit: while TUN is missed for it, it is something to
// do; else it is installed as far as anybody is concerned. It can be removed
// either way.
func TestPermissionsStaleHelper(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet} { // a phone has no helper
		for _, tun := range []bool{true, false} {
			api, r, _, tt := permPage(t, form)
			set := api.Settings()
			set.TUN = tun
			if err := api.SaveSettings(set); err != nil {
				t.Fatal(err)
			}
			api.SetHelperStale()
			tt.Frame()
			api.Calls()
			if !tt.HasText("权限组件") || tt.HasText("已安装") == tun {
				t.Fatalf("form %d, TUN %v: %q", form, tun, tt.Texts())
			}
			_, again := tt.AccessByRole(ui.RoleButton, "重新安装…")
			if again != tun {
				t.Errorf("form %d, TUN %v: 重新安装…: %v", form, tun, again)
			}
			if tun {
				clickRole(t, tt, ui.RoleButton, "重新安装…")
				tt.Frame()
				if got := api.Calls(); !slices.Equal(got, []string{"request helper"}) || !slices.Equal(r.confirms, []string{"重新安装权限组件"}) || !api.Status().TUN {
					t.Errorf("form %d: %q after %q", form, got, r.confirms)
				}
				api.SetHelperStale()
				tt.Frame()
			}
			clickRole(t, tt, ui.RoleMenuButton, "更多")
			tt.Frame()
			if err := tt.ChooseMenuItem("卸载…"); err != nil {
				t.Fatalf("form %d, TUN %v: %v", form, tun, err)
			}
			tt.Frame()
			tt.Frame()
			if got := api.Calls(); !slices.Equal(got, []string{"op remove-helper"}) || tt.HasText("权限组件") {
				t.Errorf("form %d, TUN %v: %q, then %q", form, tun, got, tt.Texts())
			}
		}
	}
}

// The keychain's row says that the updates are paused where a subscription waits
// for it, and not where only something else does, or nothing.
func TestKeychainSaysWhatWaits(t *testing.T) {
	const paused = "订阅暂停更新"
	item := []model.UnreadableItem{{ID: "s1", Name: "机场"}}
	for _, form := range forms {
		for _, x := range []struct {
			name string
			u    model.Unreadable
			want bool
		}{
			{"nothing", model.Unreadable{}, false},
			{"a node", model.Unreadable{Reason: model.UnreadableWaiting, Nodes: item}, false},
			{"a password", model.Unreadable{Reason: model.UnreadableWaiting, Passwords: []string{model.UnreadableWebDAV}}, false},
			{"a link", model.Unreadable{Reason: model.UnreadableWaiting, Links: item}, true},
			{"an aggregate", model.Unreadable{Reason: model.UnreadableWaiting, Aggregates: item}, true},
		} {
			api, _, _, tt := permPage(t, form)
			api.SetUnreadable(x.u, 0)
			api.SetPermission(perm.Keychain, perm.Denied, false)
			tt.Frame()
			if _, ok := tt.AccessByRole(ui.RoleButton, "重试"); !ok || !tt.HasText("钥匙串") || tt.HasText(paused) != x.want {
				t.Errorf("form %d, %s: 重试 %v, says %q: %v, want %v: %q", form, x.name, ok, paused, tt.HasText(paused), x.want, tt.Texts())
			}
		}
	}
}

// What was left out in the background has a button that does it, whatever
// came of what follows it is said, and while the prompt is up a click calls it
// off.
func TestPermissionsToDo(t *testing.T) {
	for _, form := range forms {
		api, r, _, tt := permPage(t, form)
		api.SetPermission(perm.Helper, perm.Allowed, false, perm.RegisterCore)
		api.SetPermissionProblem(perm.Keychain, "没有读到密钥")
		tt.Frame()
		api.Calls()
		if !tt.HasText("没有读到密钥") || !tt.HasText("新内核还没有启用") {
			t.Fatalf("form %d: %q", form, tt.Texts())
		}
		clickRole(t, tt, ui.RoleButton, "切换…")
		tt.Frame()
		if got := api.Calls(); !slices.Equal(got, []string{"op register-core"}) || !slices.Equal(r.confirms, []string{"切换内核？"}) {
			t.Errorf("form %d: 切换… does %q after %q", form, got, r.confirms)
		}
		if tt.HasText("新内核还没有启用") {
			t.Errorf("form %d: done, it still shows", form)
		}
		api.SetPermission(perm.Notifications, perm.NotAsked, true)
		api.SetWaiting(perm.Notifications, true)
		tt.Frame()
		if !tt.HasText("等待系统授权…") {
			t.Errorf("form %d: %q", form, tt.Texts())
		}
		clickRole(t, tt, ui.RoleButton, "继续")
		if got := api.Calls(); !slices.Equal(got, []string{"cancel notifications"}) {
			t.Errorf("form %d: a click while it waits: %q", form, got)
		}
	}
}

// A removal of the root certificate that went halfway has the rest done from
// the row that says so.
func TestCertificateLeft(t *testing.T) {
	const why = "系统已不再信任根证书，但证书还留在钥匙串里：locked"
	for _, x := range []struct {
		ca    model.CAState
		roots []string
		label string // "" for no button
		asks  string
		call  string
	}{
		{model.CAUntrusted, nil, "移除…", "移除抓包根证书", "op remove-certificate"},
		{model.CAUntrusted, []string{"AA"}, "移除…", "移除抓包根证书", "op remove-certificate"},
		{model.CANone, []string{"AA"}, "清理旧证书", "清理旧版根证书？", "op clean-certificates"},
		{model.CANone, nil, "", "", ""},
	} {
		api, r, _, tt := permPage(t, env.FormDesktop)
		api.SetCaptureCA(x.ca, time.Time{}, time.Time{})
		api.SetCaptureLeftoverRoots(x.roots)
		api.SetPermission(perm.Certificate, perm.NotAsked, false)
		api.SetPermissionProblem(perm.Certificate, why)
		tt.Frame()
		api.Calls()
		for _, label := range []string{"移除…", "清理旧证书"} {
			if _, ok := tt.AccessByRole(ui.RoleButton, label); ok != (label == x.label) || !tt.HasText(why) {
				t.Fatalf("%s %v: %s is there: %v, %q", x.ca, x.roots, label, ok, tt.Texts())
			}
		}
		if x.label == "" {
			continue
		}
		clickRole(t, tt, ui.RoleButton, x.label)
		tt.Frame()
		if got := api.Calls(); !slices.Equal(got, []string{x.call}) || !slices.Equal(r.confirms, []string{x.asks}) || tt.HasText(why) {
			t.Errorf("%s: %q after %q, %q", x.label, got, r.confirms, tt.Texts())
		}
	}
}

// While an operation of the window waits for the user, the line of that one
// says so, not the permission's own.
func TestPermissionOpWaits(t *testing.T) {
	api, _, p, _ := permPage(t, env.FormDesktop)
	a := envtest.NewAsync(p.e)
	tt := ui.NewTester(envtest.Themed(env.FormDesktop, a.View(p.View)), 1000, 900)
	api.SetPermission(perm.Helper, perm.Allowed, false, perm.RegisterCore)
	answer := make(chan error)
	api.Answer = func(app.Permission, app.PermissionOp) error { return <-answer }
	tt.Frame()
	clickRole(t, tt, ui.RoleButton, "切换…")
	api.SetWaiting(perm.Helper, true)
	tt.Frame()
	tt.Frame()
	b, _ := tt.AccessByRole(ui.RoleButton, "切换…")
	if !b.Busy || b.Description != "等待系统授权…" || !tt.HasText("已安装") {
		t.Errorf("waiting: the button is %+v, %q", b, tt.Texts())
	}
	api.SetWaiting(perm.Helper, false)
	answer <- app.ErrAuthCanceled
	a.Settle(tt.Frame)
	if b, _ := tt.AccessByRole(ui.RoleButton, "切换…"); b.Busy || b.Description != "切换需要管理员密码" {
		t.Errorf("called off: the button is %+v", b)
	}
}

// The search finds the section by the names of the permissions this device
// may ask for and what they are for, used or not, in Chinese and in the
// language shown, and not by those of others.
func TestSearchFindsPermissions(t *testing.T) {
	was := i18n.Lang()
	t.Cleanup(func() { i18n.SetLang(was); mobile.SetLook(mobile.Automatic) })
	for _, dev := range []struct {
		name string
		look mobile.Look
		has  []app.Permission
	}{
		{"computer", mobile.Automatic, []app.Permission{perm.Keychain, perm.Helper, perm.Certificate, perm.Notifications, perm.Location, perm.SyncFolder, perm.ICloud, perm.LocalNetwork, perm.Shortcuts, perm.LoginItem}},
		{"iOS", mobile.Cupertino, []app.Permission{perm.Certificate, perm.VPN, perm.Notifications, perm.ICloud, perm.LocalNetwork}},
		{"Android", mobile.Material, []app.Permission{perm.VPN, perm.Notifications, perm.InstallApps}},
	} {
		mobile.SetLook(dev.look)
		for _, lang := range i18n.Languages {
			i18n.SetLang(lang)
			index := SearchIndexFor(dev.name != "computer")
			at := slices.IndexFunc(index, func(e SearchEntry) bool { return e.Tab == env.OpenPermissions })
			if at < 0 {
				t.Fatalf("%s, %s: 授权 is not in the index", dev.name, lang)
			}
			for _, id := range perm.All {
				for _, l := range []string{i18n.ZH, lang} {
					i18n.SetLang(l)
					name, purpose := env.PermissionName(id)
					i18n.SetLang(lang)
					for _, word := range []string{name, purpose} {
						if word != "" && strings.Contains(index[at].Match, strings.ToLower(word)) != slices.Contains(dev.has, id) {
							t.Errorf("%s, %s: %q finds 授权: %v", dev.name, lang, word, !slices.Contains(dev.has, id))
						}
					}
				}
			}
		}
	}
	i18n.SetLang(i18n.ZH)
	for _, look := range []mobile.Look{mobile.Cupertino, mobile.Material} {
		mobile.SetLook(look)
		for _, e := range SearchIndexFor(true) {
			if e.Tab == env.OpenPermissions && (strings.Contains(e.Match, "tun") || strings.Contains(e.Match, "开机")) {
				t.Errorf("look %v: 授权 has %q", look, e.Match)
			}
		}
	}
}
