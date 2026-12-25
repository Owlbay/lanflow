package settings

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env/envtest"
)

// TestSyncChoiceDialog: turning sync on beside a different lanflow.yaml
// asks which side wins and passes the answer on; nothing is decided
// without it.
func TestSyncChoiceDialog(t *testing.T) {
	f := fake.NewInstant()
	f.Sync().NeedChoice = true
	e, r := testEnv(f)
	p := New(e)
	p.tab = tabSync
	tt := ui.NewTester(p.View, 1000, 1400)
	if !tt.HasText("配置同步") || !tt.HasText("同步位置") {
		t.Fatalf("section missing: %q", tt.Texts())
	}
	p.setSync(model.SyncFolder, "/Users/demo/OneDrive/Lanflow", "")
	tt.Frame()
	if !tt.HasText("同步文件夹中已有配置") {
		t.Fatalf("choice dialog not shown: %q (toasts %q)", tt.Texts(), r.toasts)
	}
	if f.Settings().Sync.Mode != model.SyncOff {
		t.Fatal("sync turned on before the choice")
	}
	// 继续 waits for a choice, and choosing alone does nothing.
	if b, ok := tt.AccessByRole(ui.RoleButton, "继续"); !ok || !b.Disabled {
		t.Fatalf("继续 before a choice: %+v (%v)", b, ok)
	}
	clickRole(t, tt, ui.RoleRadio, "使用文件中的配置")
	tt.Frame()
	if n := len(f.Sync().Choices); n != 1 || f.Settings().Sync.Mode != model.SyncOff {
		t.Fatalf("applied before 继续: %d choices", n)
	}
	clickRole(t, tt, ui.RoleButton, "继续")
	tt.Frame()
	ch := f.Sync().Choices
	if len(ch) != 2 || ch[1] != model.SyncUseFile || f.Settings().Sync.Dir != "/Users/demo/OneDrive/Lanflow" {
		t.Fatalf("choices %q, sync %+v", ch, f.Settings().Sync)
	}
	if tt.HasText("同步文件夹中已有配置") {
		t.Fatal("dialog still open")
	}
	tt.Frame()
	if !tt.HasText("同步文件") || !tt.HasText("更改…") {
		t.Fatalf("on state not shown: %q", tt.Texts())
	}
}

// TestSyncBanners: a refused change shows its line; conflict copies
// offer both choices, each confirmed.
func TestSyncBanners(t *testing.T) {
	f := fake.NewInstant()
	f.Sync().Status = &model.ConfigSyncStatus{
		Mode: model.SyncFolder, Dir: "/d", Path: "/d/lanflow.yaml", State: model.SyncStateError,
		Error: "mihomo -t: bad rule", ErrorLine: 42, Conflicts: []string{"lanflow 2.yaml"},
		MissingSecrets: []string{"机场 A"},
	}
	e, r := testEnv(f)
	p := New(e)
	p.tab = tabSync
	tt := ui.NewTester(p.View, 1000, 1600)
	joined := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{"第 42 行", "bad rule", "lanflow 2.yaml", "机场 A"} {
		if !strings.Contains(joined, want) {
			t.Errorf("banner text %q missing: %q", want, tt.Texts())
		}
	}
	if err := tt.Click("保留此副本"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(r.confirms) != 1 || len(f.Sync().Resolved) != 1 || f.Sync().Resolved[0] != "lanflow 2.yaml:copy" {
		t.Fatalf("confirms %q resolved %q", r.confirms, f.Sync().Resolved)
	}
}

// TestSyncPassphraseSet: the switch opens the passphrase dialog; a short
// or mismatched passphrase stays in the dialog, a good one turns sealing
// on and closes it.
func TestSyncPassphraseSet(t *testing.T) {
	f := fake.NewInstant()
	f.Sync().Status = &model.ConfigSyncStatus{Mode: model.SyncFolder, Dir: "/d", Path: "/d/lanflow.yaml", State: model.SyncStateOK}
	e, r := testEnv(f)
	p := New(e)
	p.tab = tabSync
	tt := ui.NewTester(p.View, 1000, 1600)
	if !tt.HasText("用口令加密链接") || !strings.Contains(strings.Join(tt.Texts(), "\n"), "口令丢失后无法恢复") {
		t.Fatalf("row or its warning missing: %q", tt.Texts())
	}
	clickRole(t, tt, ui.RoleSwitch, "用口令加密链接")
	tt.Frame()
	if !tt.HasText("设置同步口令") || !tt.HasText("再次输入口令") {
		t.Fatalf("dialog not open: %q", tt.Texts())
	}
	try := func(pass, confirm string) {
		p.mu.Lock()
		p.sync.pass.pass, p.sync.pass.confirm = pass, confirm
		p.mu.Unlock()
		p.submitPass()
		tt.Frame()
	}
	try("short", "short")
	if !tt.HasText("同步口令至少需要 8 个字符。") || len(f.Sync().Calls) != 0 {
		t.Fatalf("short passphrase: %q calls %q", tt.Texts(), f.Sync().Calls)
	}
	try("long enough one", "long enough two")
	if !tt.HasText("两次输入的口令不一致。") || len(f.Sync().Calls) != 0 {
		t.Fatalf("mismatch: %q", tt.Texts())
	}
	try("long enough one", "long enough one")
	tt.Frame()
	if c := f.Sync().Calls; len(c) != 1 || c[0] != "set" {
		t.Fatalf("calls %q", c)
	}
	if tt.HasText("设置同步口令") {
		t.Fatal("dialog still open after success")
	}
	if !strings.Contains(strings.Join(r.toasts, "\n"), "已用口令加密") {
		t.Fatalf("toasts %q", r.toasts)
	}
	if !tt.HasText("修改口令…") || !tt.HasText("在本机忘记口令") {
		t.Fatalf("change / forget not offered: %q", tt.Texts())
	}
	if err := tt.Click("在本机忘记口令"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if c := f.Sync().Calls; len(c) != 2 || c[1] != "forget" || len(r.confirms) != 1 {
		t.Fatalf("forget: calls %q confirms %q", c, r.confirms)
	}
}

// TestSyncPassphraseUnlock: a locked device shows the 同步口令 row with
// 输入口令… under the encryption switch; a wrong
// passphrase says so in the dialog, the right one unlocks.
func TestSyncPassphraseUnlock(t *testing.T) {
	f := fake.NewInstant()
	f.Sync().Status = &model.ConfigSyncStatus{Mode: model.SyncFolder, Dir: "/d", Path: "/d/lanflow.yaml", State: model.SyncStateOK,
		Encrypted: true, Locked: true, LockedSecrets: 2}
	f.Sync().Passphrase = "the right one"
	e, _ := testEnv(f)
	p := New(e)
	p.tab = tabSync
	tt := ui.NewTester(p.View, 1000, 1600)
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "本机还不能读取") {
		t.Fatalf("locked row missing: %q", tt.Texts())
	}
	if tt.HasText("修改口令…") {
		t.Fatal("change offered while locked")
	}
	if err := tt.Click("输入口令…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("输入同步口令") || tt.HasText("再次输入口令") {
		t.Fatalf("unlock dialog: %q", tt.Texts())
	}
	p.mu.Lock()
	p.sync.pass.pass = "a wrong one"
	p.mu.Unlock()
	p.submitPass()
	tt.Frame()
	if !tt.HasText("同步口令不正确，请重新输入。") || !tt.HasText("输入同步口令") {
		t.Fatalf("wrong passphrase not shown: %q", tt.Texts())
	}
	p.mu.Lock()
	p.sync.pass.pass = "the right one"
	p.mu.Unlock()
	p.submitPass()
	tt.Frame()
	tt.Frame()
	if tt.HasText("输入同步口令") || strings.Contains(strings.Join(tt.Texts(), "\n"), "解锁订阅链接（") {
		t.Fatalf("still locked: %q", tt.Texts())
	}
	if !tt.HasText("修改口令…") {
		t.Fatalf("unlocked state not shown: %q", tt.Texts())
	}
}

// TestSyncAutoToggleAndManualActions: toggling 自动同步 switches between
// automatic mode (立即同步) and manual mode (立即上传 / 立即拉取).
func TestSyncAutoToggleAndManualActions(t *testing.T) {
	f := fake.NewInstant()
	f.Sync().Status = &model.ConfigSyncStatus{
		Mode: model.SyncICloud, Dir: "/icloud/Lanflow", Path: "/icloud/Lanflow/lanflow.yaml",
		State: model.SyncStateOK, AutoSync: true, ICloudAvailable: true,
	}
	e, _ := testEnv(f)
	p := New(e)
	p.tab = tabSync
	tt := ui.NewTester(p.View, 1000, 1600)
	if !tt.HasText("自动同步") || !tt.HasText("立即同步") {
		t.Fatalf("auto sync controls missing: %q", tt.Texts())
	}
	clickRole(t, tt, ui.RoleSwitch, "自动同步")
	tt.Frame()
	if !tt.HasText("立即上传") || !tt.HasText("立即拉取") {
		t.Fatalf("manual sync controls missing after toggling auto off: %q", tt.Texts())
	}
	if err := tt.Click("立即上传"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("立即拉取"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	want := []string{"auto:off", "sync:push", "sync:pull"}
	if got := strings.Join(f.Sync().Calls, ","); got != strings.Join(want, ",") {
		t.Fatalf("calls = %q, want %q", got, strings.Join(want, ","))
	}
}

// TestSyncDirectICloudImportAndPassphrase: when sync is off and iCloud has
// lanflow.yaml, 从 iCloud 导入 triggers direct import and prompts for the
// sync passphrase when sealed.
func TestSyncDirectICloudImportAndPassphrase(t *testing.T) {
	f := fake.NewInstant()
	f.Sync().Status = &model.ConfigSyncStatus{
		State: model.SyncStateOff, ICloudAvailable: true, ICloudDir: "/icloud/Lanflow", ICloudHasFile: true,
	}
	f.Sync().ImportLocked = true
	f.Sync().Passphrase = "open-sesame"
	e, r := testEnv(f)
	p := New(e)
	p.tab = tabSync
	tt := ui.NewTester(p.View, 1000, 1600)
	if !tt.HasText("从 iCloud 导入") {
		t.Fatalf("direct iCloud import button missing: %q", tt.Texts())
	}
	if err := tt.Click("从 iCloud 导入"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("输入同步口令以导入") {
		t.Fatalf("import passphrase dialog did not open: %q", tt.Texts())
	}
	p.mu.Lock()
	p.sync.pass.pass = "wrong-pass"
	p.mu.Unlock()
	p.submitPass()
	tt.Frame()
	if !tt.HasText("同步口令不正确，请重新输入。") {
		t.Fatalf("wrong passphrase error not shown: %q", tt.Texts())
	}
	p.mu.Lock()
	p.sync.pass.pass = "open-sesame"
	p.mu.Unlock()
	p.submitPass()
	tt.Frame()
	if tt.HasText("输入同步口令以导入") {
		t.Fatalf("import passphrase dialog still open: %q", tt.Texts())
	}
	if !strings.Contains(strings.Join(r.toasts, "\n"), "已导入设置和订阅") {
		t.Fatalf("expected import summary toast, got %q", r.toasts)
	}
}

// TestSyncPromptsUnlockOnNewDevice: bringing a sealed sync file onto a
// device without its key (turning sync on with the file's configuration,
// or pulling it) opens the 输入同步口令 dialog by itself; pushing does not.
func TestSyncPromptsUnlockOnNewDevice(t *testing.T) {
	for _, tc := range []struct {
		name   string
		run    func(p *Page)
		prompt bool
	}{
		{"use-file", func(p *Page) { p.setSync(model.SyncFolder, "/d", model.SyncUseFile) }, true},
		{"pull", func(p *Page) { p.syncNow(model.SyncDirPull) }, true},
		{"push", func(p *Page) { p.syncNow(model.SyncDirPush) }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fake.NewInstant()
			f.Sync().Status = &model.ConfigSyncStatus{Mode: model.SyncFolder, Dir: "/d", Path: "/d/lanflow.yaml", State: model.SyncStateOK,
				Encrypted: true, Locked: true, LockedSecrets: 3}
			e, _ := testEnv(f)
			p := New(e)
			p.tab = tabSync
			tt := ui.NewTester(p.View, 1000, 1600)
			open := func() bool {
				p.mu.Lock()
				defer p.mu.Unlock()
				return p.sync.pass != nil && p.sync.pass.open && p.sync.pass.mode == passUnlock
			}
			if open() {
				t.Fatal("dialog open before syncing")
			}
			tc.run(p)
			tt.Frame()
			tt.Frame()
			if got := open(); got != tc.prompt {
				t.Fatalf("unlock dialog open = %v, want %v: %q", got, tc.prompt, tt.Texts())
			}
		})
	}
}

func pendingTestPage(t *testing.T, reason string) (*fake.Fake, *Page, *ui.Tester, *rec) {
	t.Helper()
	f := fake.NewInstant()
	f.Sync().Status = &model.ConfigSyncStatus{Mode: model.SyncFolder, Dir: "/d", Path: "/d/lanflow.yaml", AutoSync: true,
		State: model.SyncStatePending,
		Pending: &model.SyncPending{Hash: "h1", Reason: reason, Detail: "校验码不符的说明。", Summary: "将更改 2 项设置",
			Changed: []string{"设置"}}}
	e, r := testEnv(f)
	p := New(e)
	p.tab = tabSync
	return f, p, ui.NewTester(p.View, 1000, 1600), r
}

// TestSyncPendingBanner: an unverified change shows its reason and what
// it would do; 加载 confirms exactly that version, 用本机配置覆盖文件 asks
// first, and 输入同步口令 is offered only when the reason is locked.
func TestSyncPendingBanner(t *testing.T) {
	f, p, tt, r := pendingTestPage(t, model.SyncUnverifiedBadMAC)
	joined := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{"校验码不符的说明。", "将更改 2 项设置", "查看差异", "加载", "用本机配置覆盖文件"} {
		if !strings.Contains(joined, want) {
			t.Errorf("pending banner text %q missing: %q", want, tt.Texts())
		}
	}
	if tt.HasText("输入同步口令…") {
		t.Fatal("unlock offered for a reason other than locked")
	}
	if err := tt.Click("用本机配置覆盖文件"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(r.confirms) != 1 || !slices.Contains(f.Sync().Calls, "sync:"+model.SyncDirPush) {
		t.Fatalf("confirms %q calls %q", r.confirms, f.Sync().Calls)
	}
	if slices.Contains(f.Sync().Calls, "confirm:h1") {
		t.Fatal("overwrite confirmed the pending file")
	}
	if err := tt.Click("加载"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if !slices.Contains(f.Sync().Calls, "confirm:h1") {
		t.Fatalf("calls %q", f.Sync().Calls)
	}
	_ = p
}

// TestSyncPendingLockedUnlock: a locked pending change offers the
// passphrase dialog right in its banner.
func TestSyncPendingLockedUnlock(t *testing.T) {
	_, p, tt, _ := pendingTestPage(t, model.SyncUnverifiedLocked)
	if err := tt.Click("输入同步口令…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	p.mu.Lock()
	open := p.sync.pass != nil && p.sync.pass.mode == passUnlock
	p.mu.Unlock()
	if !open {
		t.Fatalf("unlock dialog not open: %q", tt.Texts())
	}
}

// TestSyncPendingDiff: 查看差异 opens the dry-run diff of the sync file.
func TestSyncPendingDiff(t *testing.T) {
	_, p, tt, _ := pendingTestPage(t, model.SyncUnverifiedUnsigned)
	if err := tt.Click("查看差异"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	p.mu.Lock()
	d := p.sync.diff
	p.mu.Unlock()
	if d == nil || !d.open {
		t.Fatalf("diff dialog not open: %q", tt.Texts())
	}
}

// TestSyncDataUnverified: an unverified manifest shows its sentence and
// the way to the plan.
func TestSyncDataUnverified(t *testing.T) {
	f := fake.NewInstant()
	f.Sync().Status = &model.ConfigSyncStatus{Mode: model.SyncFolder, Dir: "/d", Path: "/d/lanflow.yaml", AutoSync: true,
		Data: model.DataSyncStatus{Unverified: "数据包清单的校验码不符。"}}
	e, _ := testEnv(f)
	p := New(e)
	p.tab = tabSync
	tt := ui.NewTester(p.View, 1000, 1600)
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "数据包清单的校验码不符。查看计划并确认。") || !tt.HasText("查看计划…") {
		t.Fatalf("unverified row missing: %q", tt.Texts())
	}
}

// A sync folder that may not be read is said on the sync tab and in 授权,
// with the way to pick it again.
func TestSyncFolderDeniedView(t *testing.T) {
	const msg = "没有权限读取同步文件夹，同步已暂停。"
	api := envtest.PermsOver(fake.NewInstant())
	api.Sync().Status = &model.ConfigSyncStatus{Mode: model.SyncFolder, Dir: "/tmp/sync", Path: "/tmp/sync/lanflow.yaml",
		State: model.SyncStateError, Denied: true, Error: msg}
	api.SetPermission(perm.SyncFolder, perm.Blocked, true)
	e, _ := testEnv(api.Fake)
	e.API = api
	p := New(e)
	picked := 0
	p.pickFolder = func() { picked++ }
	p.tab = tabSync
	tt := ui.NewTester(p.View, 1000, 1400)
	if !tt.HasText(msg) || tt.HasText("同步文件的修改没有加载，配置保持不变："+msg) {
		t.Fatalf("sync tab: %q", tt.Texts())
	}
	if err := tt.Click("重新选择…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if picked != 1 {
		t.Fatalf("picked %d times", picked)
	}

	p.tab = tabPermissions
	tt.Frame()
	if tt.HasText("打开系统设置") {
		t.Fatalf("授权 leads to the settings: %q", tt.Texts())
	}
	if err := tt.Click("重新选择…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if picked != 2 || p.tab != tabSync {
		t.Fatalf("picked %d times, tab %v", picked, p.tab)
	}
}
