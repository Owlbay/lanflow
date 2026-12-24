package settings

import (
	"errors"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
	"lanflow/internal/view/hotkey"
)

// chooseOption opens the select named label and picks option.
func chooseOption(t *testing.T, tt *ui.Tester, label, option string) {
	t.Helper()
	clickRole(t, tt, ui.RoleMenuButton, label)
	if err := tt.ChooseMenuItem(option); err != nil {
		t.Fatalf("option %q: %v (%q)", option, err, tt.Menu())
	}
	tt.Frame()
}

// typeInto focuses the text field named label, replaces its text and submits.
func typeInto(t *testing.T, tt *ui.Tester, label, text string) {
	t.Helper()
	clickRole(t, tt, ui.RoleTextField, label)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(text)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
}

// The shortcut list shows only bound actions, adds one through the select,
// refuses a combination another action uses, registers through the shell
// and keeps the old keys when the system refuses.
func TestShortcutActionsListAndConflict(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	var registered []string
	refuse := false
	hotkey.SetRegistrar(func(action, acc string) error {
		if refuse {
			return errors.New("无法注册快捷键 ⌥⌘Q：可能已被其他应用占用。仍使用原来的快捷键 ⌥⌘T。")
		}
		registered = append(registered, action+"="+acc)
		return nil
	})
	t.Cleanup(func() { hotkey.SetRegistrar(nil) })
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 900)
	if tt.HasText("开关 TUN 模式") || !tt.HasText("开关系统代理") || !tt.HasText("添加快捷键") {
		t.Fatalf("initial rows: %q", tt.Texts())
	}
	chooseOption(t, tt, "添加快捷键", "开关 TUN 模式")
	if !tt.HasText("开关 TUN 模式") {
		t.Fatalf("TUN row not added: %q", tt.Texts())
	}
	// ⇧⌘S is the system proxy's.
	clickRole(t, tt, ui.RoleButton, "开关 TUN 模式")
	tt.Key(ui.Super|ui.Shift, ui.KeyS)
	tt.Frame()
	if !tt.HasText("⇧⌘S 已用于「开关系统代理」，请换一个组合键。") || f.Settings().ShortcutOf(model.ShortcutTUN) != "" {
		t.Fatalf("conflict not refused: %q %q", f.Settings().ShortcutOf(model.ShortcutTUN), tt.Texts())
	}
	// ⌥⌘T is free: registered, saved, shown; the proxy keeps its keys.
	tt.Key(ui.Super|ui.Alt, ui.KeyT)
	tt.Frame()
	set := f.Settings()
	if set.ShortcutOf(model.ShortcutTUN) != "CmdOrCtrl+Alt+T" || set.GlobalShortcut != hotkey.Default {
		t.Fatalf("saved: tun=%q proxy=%q", set.ShortcutOf(model.ShortcutTUN), set.GlobalShortcut)
	}
	if len(registered) != 1 || registered[0] != "tun=CmdOrCtrl+Alt+T" {
		t.Fatalf("registered = %q", registered)
	}
	if len(r.toasts) != 0 { // the row shows it
		t.Fatalf("toasts = %q", r.toasts)
	}
	if tt.HasText("⇧⌘S 已用于") {
		t.Fatal("the conflict message stayed")
	}
	// The system refuses the next keys: the error shows, nothing is saved.
	refuse = true
	tt.Key(ui.Super|ui.Alt, ui.KeyQ)
	tt.Frame()
	if f.Settings().ShortcutOf(model.ShortcutTUN) != "CmdOrCtrl+Alt+T" || !tt.HasText("仍使用原来的快捷键 ⌥⌘T。") {
		t.Fatalf("refused keys: %q %q", f.Settings().ShortcutOf(model.ShortcutTUN), tt.Texts())
	}
	refuse = false
	// Clearing unregisters and keeps the row visible.
	tt.SetFocused(false)
	tt.SetFocused(true)
	tt.Frame()
	clickRole(t, tt, ui.RoleButton, "开关 TUN 模式")
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if f.Settings().ShortcutOf(model.ShortcutTUN) != "" || registered[len(registered)-1] != "tun=" || !tt.HasText("开关 TUN 模式") {
		t.Fatalf("after clearing: %q %q", f.Settings().ShortcutOf(model.ShortcutTUN), registered)
	}
}

func TestShortcutConflictAndWithShortcut(t *testing.T) {
	set := model.Settings{GlobalShortcut: "CmdOrCtrl+Shift+S"}
	set = set.WithShortcut(model.ShortcutTUN, "Ctrl+Alt+T")
	if hotkey.Conflict(set, model.ShortcutWindow, "shift+cmdorctrl+s") != model.ShortcutSystemProxy {
		t.Fatal("conflict with the proxy not found")
	}
	if hotkey.Conflict(set, model.ShortcutWindow, "Alt+Ctrl+T") != model.ShortcutTUN {
		t.Fatal("conflict with TUN not found")
	}
	if hotkey.Conflict(set, model.ShortcutTUN, "Ctrl+Alt+T") != "" || hotkey.Conflict(set, model.ShortcutWindow, "CmdOrCtrl+W") != "" {
		t.Fatal("false conflict")
	}
	set2 := set.WithShortcut(model.ShortcutTUN, "")
	if set2.ShortcutOf(model.ShortcutTUN) != "" || set.ShortcutOf(model.ShortcutTUN) != "Ctrl+Alt+T" {
		t.Fatal("WithShortcut shared its slice")
	}
	if set.WithShortcut(model.ShortcutSystemProxy, "").GlobalShortcut != "" {
		t.Fatal("the proxy action lives in GlobalShortcut")
	}
	for _, a := range model.ShortcutActions {
		if hotkey.ActionName(a) == a {
			t.Errorf("no name for %s", a)
		}
	}
}

// Wi-Fi rules: 使用当前 Wi-Fi fills the SSID, 添加 saves the rule with the
// chosen subscription, duplicates are refused, 删除 removes the rule and
// 其他网络 sets the default.
func TestWiFiRulesSection(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 900)
	if err := tt.Click("代理"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("按 Wi-Fi 切换订阅") || !tt.HasText("当前 Wi-Fi：Home-5G") {
		t.Fatalf("section missing: %q", tt.Texts())
	}
	if err := tt.Click("使用当前 Wi-Fi"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if p.f2.wifiSSID != "Home-5G" {
		t.Fatalf("SSID not filled: %q", p.f2.wifiSSID)
	}
	chooseOption(t, tt, "订阅", "备用机场")
	if err := tt.Click("添加"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	set := f.Settings()
	if len(set.SSIDRules) != 1 || set.SSIDRules[0].SSID != "Home-5G" || set.SSIDRules[0].SubscriptionID != "s2" {
		t.Fatalf("rule = %+v", set.SSIDRules)
	}
	if len(r.toasts) != 0 { // the list shows it
		t.Fatalf("toasts = %q", r.toasts)
	}
	// The same network again is refused.
	typeInto(t, tt, "Wi-Fi 名称（SSID）", "home-5g")
	if !tt.HasText("Wi-Fi「Home-5G」已有规则。") || len(f.Settings().SSIDRules) != 1 {
		t.Fatalf("duplicate accepted: %q", tt.Texts())
	}
	// Default for other networks.
	chooseOption(t, tt, "其他网络", "我的机场")
	if f.Settings().SSIDDefaultSub != "s1" {
		t.Fatalf("default = %q", f.Settings().SSIDDefaultSub)
	}
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	e.FlushUndo()
	e.WaitUndo(0)
	if len(f.Settings().SSIDRules) != 0 {
		t.Fatalf("rule not deleted: %+v", f.Settings().SSIDRules)
	}
}

// Without an SSID the section explains why and hides 使用当前 Wi-Fi.
func TestWiFiSectionWithoutSSID(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	e.API = noSSID{f}
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 900)
	if err := tt.Click("代理"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("使用当前 Wi-Fi") || !tt.HasText("读取当前 Wi-Fi 名称需要定位权限（系统设置 › 隐私与安全性 › 定位服务）") {
		t.Fatalf("empty SSID: %q", tt.Texts())
	}
}

type noSSID struct{ app.API }

func (noSSID) NetInfo() model.NetInfo {
	return model.NetInfo{Interface: "Ethernet (en5)", LANIP: "10.0.0.2"}
}

// Download mirror: a preset saves at once, 测速 lists every preset with
// its round trip, 使用 picks one, 直连 clears it.
func TestMirrorSection(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 1500)
	if err := tt.Click("内核"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("下载镜像") || !tt.HasText("直连 GitHub") {
		t.Fatalf("section missing: %q", tt.Texts())
	}
	chooseOption(t, tt, "GitHub 镜像", "ghfast.top")
	if f.Settings().DownloadMirror != "https://ghfast.top/" {
		t.Fatalf("mirror = %q", f.Settings().DownloadMirror)
	}
	if len(r.toasts) != 0 { // the row shows the new mirror
		t.Fatalf("toasts = %q", r.toasts)
	}
	if err := tt.Click("测速"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("gh-proxy.com") || !tt.HasText("310 ms") || !tt.HasText("超时") {
		t.Fatalf("results: %q", tt.Texts())
	}
	if err := tt.Click("使用"); err != nil { // only gh-proxy.com offers 使用: ghfast is current, the last failed
		t.Fatal(err)
	}
	tt.Frame()
	if f.Settings().DownloadMirror != "https://gh-proxy.com/" {
		t.Fatalf("mirror = %q", f.Settings().DownloadMirror)
	}
	chooseOption(t, tt, "GitHub 镜像", "直连 GitHub")
	if f.Settings().DownloadMirror != "" {
		t.Fatalf("mirror = %q", f.Settings().DownloadMirror)
	}
	// Custom: a bad URL is refused, a good one saved.
	chooseOption(t, tt, "GitHub 镜像", "自定义…")
	typeInto(t, tt, "镜像地址", "mirror.example")
	if !tt.HasText("镜像地址须是以 http:// 或 https:// 开头的完整地址") || f.Settings().DownloadMirror != "" {
		t.Fatalf("bad mirror: %q", tt.Texts())
	}
	typeInto(t, tt, "镜像地址", "https://mirror.example/gh")
	if f.Settings().DownloadMirror != "https://mirror.example/gh/" {
		t.Fatalf("custom mirror = %q", f.Settings().DownloadMirror)
	}
}

// Backup: 配置… edits the server, the password goes through
// SetWebDAVPassword, 立即备份 and 管理备份… list, restore (confirmed) and
// delete (confirmed).
func TestBackupSection(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	p := New(e)
	p.tab = tabSync
	tt := ui.NewTester(p.View, 1000, 1300)
	if !tt.HasText("备份与同步") || !tt.HasText("未配置") || !tt.HasText("还没有备份过") {
		t.Fatalf("section missing: %q", tt.Texts())
	}
	// Without a server there is nothing to back up to or to list: both
	// buttons are off.
	for _, name := range []string{"立即备份", "管理备份…"} {
		if b, ok := tt.AccessByRole(ui.RoleButton, name); !ok || !b.Disabled {
			t.Fatalf("%s without a server: %+v (%v)", name, b, ok)
		}
	}
	if err := tt.Click("配置…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("未设置；保存在系统钥匙串中") {
		t.Fatalf("dialog: %q", tt.Texts())
	}
	typeInto(t, tt, "服务器地址", "dav.example.com")
	if !tt.HasText("WebDAV 地址须是以 http:// 或 https:// 开头的完整地址") || f.Settings().WebDAV.URL != "" {
		t.Fatalf("bad URL accepted: %q", tt.Texts())
	}
	typeInto(t, tt, "服务器地址", "https://dav.example.com/dav/")
	typeInto(t, tt, "用户名", "alice")
	typeInto(t, tt, "密码", "s3cret")
	typeInto(t, tt, "远程目录", "/backups/")
	chooseOption(t, tt, "保留份数", "5")
	chooseOption(t, tt, "自动备份", "每周")
	w := f.Settings().WebDAV
	if w.URL != "https://dav.example.com/dav/" || w.User != "alice" || w.Dir != "backups" || w.Keep != 5 || w.AutoBackup != model.WebDAVWeekly {
		t.Fatalf("saved = %+v", w)
	}
	if !f.WebDAVInfo().HasPassword || !tt.HasText("保存在系统钥匙串中") || tt.HasText("未设置；") {
		t.Fatalf("password: %+v %q", f.WebDAVInfo(), tt.Texts())
	}
	if err := tt.Click("测试连接"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if r.toasts[len(r.toasts)-1] != "连接成功，远程目录可用" {
		t.Fatalf("toasts = %q", r.toasts)
	}
	if err := tt.Click("完成"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("alice @ https://dav.example.com/dav/") {
		t.Fatalf("summary: %q", tt.Texts())
	}
	if err := tt.Click("立即备份"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if r.toasts[len(r.toasts)-1] != "已备份到 WebDAV" || !tt.HasText("上次备份：") {
		t.Fatalf("backup: %q %q", r.toasts, tt.Texts())
	}
	if err := tt.Click("管理备份…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("lanflow-backup-20261108-213000.json") {
		t.Fatalf("list: %q", tt.Texts())
	}
	backups := func() (n int) {
		for _, s := range tt.Texts() {
			if s == "恢复" {
				n++
			}
		}
		return n
	}
	// Restore the newest (the first 恢复), confirmed.
	info, ok := tt.AccessByRole(ui.RoleButton, "恢复")
	if !ok {
		t.Fatalf("no 恢复 button: %q", tt.Texts())
	}
	tt.ClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
	tt.Frame()
	if len(r.confirms) == 0 || !strings.HasPrefix(r.confirms[len(r.confirms)-1], "恢复 ") {
		t.Fatalf("confirms = %q", r.confirms)
	}
	if !strings.HasPrefix(r.toasts[len(r.toasts)-1], "已从 lanflow-backup-") {
		t.Fatalf("restore toast: %q", r.toasts)
	}
	// Delete the newest, confirmed: the list shrinks.
	info, ok = tt.AccessByRole(ui.RoleButton, "删除")
	if !ok {
		t.Fatal("no 删除 button")
	}
	tt.ClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
	tt.Frame()
	if !strings.HasPrefix(r.confirms[len(r.confirms)-1], "删除 ") || backups() != 2 {
		t.Fatalf("delete: %q %q", r.confirms, tt.Texts())
	}
	// A declined confirmation changes nothing.
	r.confirmAccept = false
	tt.ClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
	tt.Frame()
	if backups() != 2 {
		t.Fatalf("deleted without confirmation: %q", tt.Texts())
	}
}

// A deleted rule is gone from the list at once, and from the settings only
// when 撤销 can no longer bring it back; a change to the others meanwhile
// makes it final.
func TestWiFiRuleDeleteUndo(t *testing.T) {
	f := fake.NewInstant()
	set := f.Settings()
	set.SSIDRules = []model.SSIDRule{{SSID: "Cafe", SubscriptionID: "s1"}, {SSID: "Office", SubscriptionID: "s2"}}
	if err := f.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	e, _ := testEnv(f)
	var notes []env.Note
	e.Notify = func(n env.Note) { notes = append(notes, n) }
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 900)
	if err := tt.Click("代理"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	del := func() {
		t.Helper()
		if err := tt.Click("删除"); err != nil { // the first rule's
			t.Fatal(err)
		}
		tt.Frame()
		if tt.HasText("Cafe") || !tt.HasText("Office") || len(f.Settings().SSIDRules) != 2 {
			t.Fatalf("deleted: %+v, %q", f.Settings().SSIDRules, tt.Texts())
		}
	}
	del()
	if len(notes) != 1 || notes[0].Title != "已删除「Cafe」" || notes[0].OnAction == nil {
		t.Fatalf("notes = %+v", notes)
	}
	notes[0].OnAction()
	tt.Frame()
	if !tt.HasText("Cafe") || len(f.Settings().SSIDRules) != 2 {
		t.Fatalf("撤销 left %+v, %q", f.Settings().SSIDRules, tt.Texts())
	}

	del()
	p.setWiFiRule(f.Settings(), "Office", "s1")
	e.WaitUndo(0)
	if got := f.Settings().SSIDRules; len(got) != 1 || got[0] != (model.SSIDRule{SSID: "Office", SubscriptionID: "s1"}) {
		t.Fatalf("another rule changed after a deletion: %+v", got)
	}
}

// slowMirrorAPI has every mirror fail for reasons of a line or more.
type slowMirrorAPI struct{ *fake.Fake }

const mirrorWhy = `Head "https://gh-proxy.com/https://github.com/MetaCubeX/mihomo/releases": dial tcp 104.21.32.1:443: connect: connection refused`

func (a slowMirrorAPI) TestMirrors() []model.MirrorTest {
	out := a.Fake.TestMirrors()
	for i := range out {
		out[i].Ms, out[i].Error = -1, mirrorWhy
	}
	return out
}

// TestMirrorReasonWhole: where nothing hovers, why a mirror failed is there in
// full, on lines of its own under its name.
func TestMirrorReasonWhole(t *testing.T) {
	for _, x := range []struct {
		form env.Form
		w    int
	}{{env.FormTablet, 656}, {env.FormTablet, 966}, {env.FormPhone, 360}} {
		f := fake.NewInstant()
		e, _ := testEnv(f)
		e.API = slowMirrorAPI{f}
		e.SetForm(x.form)
		p := New(e)
		p.tab = tabKernel
		tt := ui.NewTester(envtest.Themed(x.form, p.View), x.w, 4000)
		p.testMirrors()
		tt.Frame()
		tt.Frame()
		var one ui.Rect // a line of it
		ui.NewTester(envtest.Themed(x.form, func(c *ui.Context) {
			size, _ := env.TextStyle(c, env.TextCaption)
			one.W, one.H = c.MeasureText(0, ui.Span{Text: mirrorWhy, Size: size})
		}), 100, 100).Frame()
		under, ok := tt.Find(mirrorLabel(p.f2.mirrorResults[0].URL))
		why, ok2 := tt.Find(mirrorWhy)
		if !ok || !ok2 {
			t.Fatalf("form %v, %d wide: %q", x.form, x.w, tt.Texts())
		}
		if why.W*why.H < one.W*one.H || why.X < 0 || why.X+why.W > float32(x.w) {
			t.Errorf("form %v, %d wide: %+v holds not the whole reason, %v x %v on a line", x.form, x.w, why, one.W, one.H)
		}
		if x.form == env.FormPhone {
			// What a screen reader says of the row, which cannot be chosen.
			row, ok := tt.AccessByRole(ui.RoleRadio, mirrorLabel(p.f2.mirrorResults[0].URL))
			if !ok || row.Description != mirrorWhy || !row.Disabled {
				t.Errorf("the failed row: %+v, %v", row, ok)
			}
			// The reason is in the color of an error, and as strong.
			var bad, card ui.Color
			ui.NewTester(envtest.Themed(x.form, func(c *ui.Context) { bad, card = env.Tokens(c).BadText, env.Tokens(c).Card }), 100, 100)
			if got := darkest(tt, why); !near(got, bad, 24) {
				t.Errorf("the reason is %v on %v, want %v", got, card, bad)
			}
		}
		if why.Y < under.Y+one.H { // on a phone the name's is the row it labels
			t.Errorf("form %v, %d wide: the reason %+v is not under the name %+v", x.form, x.w, why, under)
		}
	}
}

// darkest is the darkest pixel in r.
func darkest(tt *ui.Tester, r ui.Rect) (out ui.Color) {
	img, least := tt.Image(), 3*256
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		for x := int(r.X); x < int(r.X+r.W); x++ {
			if p := img.RGBAAt(x, y); int(p.R)+int(p.G)+int(p.B) < least {
				least, out = int(p.R)+int(p.G)+int(p.B), ui.Color{R: p.R, G: p.G, B: p.B, A: 255}
			}
		}
	}
	return out
}

func near(a, b ui.Color, by int) bool {
	off := func(x, y uint8) bool { return max(int(x)-int(y), int(y)-int(x)) > by }
	return !off(a.R, b.R) && !off(a.G, b.G) && !off(a.B, b.B)
}

// TestAppProxyDialogStays: 分应用代理's dialog on a tablet is drawn with the
// section's others (sectionDialogs), not by the row that opens it, which goes
// from the page as something is looked for.
func TestAppProxyDialogStays(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	mobile.SetLook(mobile.Material)
	f := fake.NewInstant()
	set := f.Settings()
	set.Android.AppProxyMode = model.AndroidAppProxyAllowlist // the applications are chosen
	if err := f.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	e, _ := testEnv(f)
	e.SetForm(env.FormTablet)
	p := New(e)
	p.tab = tabProxy
	tt := ui.NewTester(envtest.Themed(env.FormTablet, p.View), 966, 820)
	p.openAndroidAppProxy()
	for _, query := range []string{"", "端口"} {
		p.query = query
		tt.Frame()
		tt.Frame()
		if !tt.HasText("关闭") {
			t.Errorf("looking for %q: no dialog: %q", query, tt.Texts())
		}
	}
	// Its search field is sunk, as an input in any dialog is.
	tt.SetSize(966, 2400)
	tt.Frame()
	tt.Frame()
	var ground ui.Color
	ui.NewTester(envtest.Themed(env.FormTablet, func(c *ui.Context) { ground = env.Tokens(c).Track }), 100, 100)
	field, ok := tt.Access("搜索应用")
	if !ok {
		t.Fatalf("no search field: %q", tt.Texts())
	}
	if p := tt.Image().RGBAAt(int(field.Bounds.X+field.Bounds.W/2), int(field.Bounds.Y+4)); !near(ui.Color{R: p.R, G: p.G, B: p.B}, ground, 1) {
		t.Errorf("the search field is on %v, want %v", p, ground)
	}
}
