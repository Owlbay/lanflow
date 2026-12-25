package view

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// settingsDialogs are the dialogs of 设置 as a computer has them; a tablet has
// those that are not of a computer alone (TestSettingsDialogsOnTablet).
var settingsDialogs = []struct {
	checkedDialog
	tablet bool
}{
	{tablet: true, checkedDialog: settingsDialog("dialog-fonts", "字体", "theme", clickThere("系统默认"))},
	{tablet: true, checkedDialog: settingsDialog("dialog-export", "导出设置", "general", clickThere("导出…"))},
	{checkedDialog: settingsDialog("dialog-core-install", "安装其他版本", "kernel", clickThere("安装其他版本…"))},
	{tablet: true, checkedDialog: settingsDialog("dialog-override-editor", "编辑全局覆写", "override:global", nil)},
	{tablet: true, checkedDialog: settingsDialog("dialog-override-diff", "预览差异", "override:global", clickThere("预览差异"))},
	{tablet: true, checkedDialog: settingsDialog("dialog-override-new", "新建覆写", "override", clickThere("新建…"))},
	{tablet: true, checkedDialog: settingsDialog("dialog-override-link", "从链接导入覆写", "override", clickThere("从链接导入…"))},
	{tablet: true, checkedDialog: settingsDialog("dialog-override-select", "选择覆写", "override", clickThere("选择…"))},
	{tablet: true, checkedDialog: settingsDialog("dialog-runtime-config", "运行时配置", "override", clickThere("查看…"))},
	{checkedDialog: settingsDialog("dialog-atrust", "aTrust 兼容配置", "tun", settingsButton("配置…", "aTrust 兼容"))},
	{checkedDialog: settingsDialog("dialog-tailscale", "Tailscale 兼容配置", "tun", settingsButton("配置…", "Tailscale 兼容"))},
	{checkedDialog: settingsDialog("dialog-tailscale-builtin", "内置 Tailscale", "tun", settingsButton("配置…", "内置 Tailscale"))},
	{tablet: true, checkedDialog: settingsDialog("dialog-webdav", "WebDAV 网盘", "sync", clickThere("配置…"))},
	{tablet: true, checkedDialog: settingsDialog("dialog-webdav-list", "服务器上的备份", "sync", backups(""))},
	{tablet: true, checkedDialog: settingsDialog("dialog-webdav-restore", "的备份？", "sync", backups("恢复"))},
	{tablet: true, checkedDialog: settingsDialog("dialog-sync-choice", "同步文件夹中已有配置", "sync", askSyncChoice)},
	{tablet: true, checkedDialog: settingsDialog("dialog-sync-choice-diff", "配置差异", "sync", func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		askSyncChoice(t, api, s, tt)
		click(t, tt, i18n.T("预览差异"))
	})},
	{tablet: true, checkedDialog: settingsDialog("dialog-sync-diff", "配置差异", "sync", func(t *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
		syncedFolder(t, api, tt, false)
		clickScrolled(t, tt, i18n.T("预览差异"))
	})},
	{tablet: true, checkedDialog: settingsDialog("dialog-sync-pass", "设置同步口令", "sync", func(t *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
		syncedFolder(t, api, tt, true)
		clickSwitch(t, tt, i18n.T("用口令加密链接"))
	})},
	{tablet: true, checkedDialog: settingsDialog("dialog-data-plan", "", "sync", func(t *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
		syncedFolder(t, api, tt, true)
		api.DataBundle().Plan = dataPlan()
		clickScrolled(t, tt, i18n.T("迁移数据到同步文件夹…"))
	})},
	{tablet: true, checkedDialog: settingsDialog("dialog-data-export", "导出 .lanflow", "sync", clickThere("导出 .lanflow…"))},
	{tablet: true, checkedDialog: settingsDialog("dialog-feedback-config", "反馈上报", "about", clickThere("配置…"))},
}

func settingsDialog(name, title, arg string, prep func(*testing.T, *fake.Fake, *Shell, *ui.Tester)) checkedDialog {
	return checkedDialog{title: title, snapshot: snapshot{name: name, page: env.Settings, arg: arg, prep: prep, desktop: true}}
}

func init() {
	for _, d := range settingsDialogs {
		checkedDialogs = append(checkedDialogs, d.checkedDialog)
		if !slices.ContainsFunc(snapshots, func(sh snapshot) bool { return sh.name == d.name }) && d.name != "dialog-feedback-config" {
			sh := d.snapshot
			sh.desktop = !d.tablet
			snapshots = append(snapshots, sh)
		}
	}
}

// clickThere clicks the text key, scrolled to first.
func clickThere(key string) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		t.Helper()
		clickScrolled(t, tt, i18n.T(key))
	}
}

// settingsButton presses the button name of the row described so.
func settingsButton(name, row string) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		t.Helper()
		for range 40 {
			for _, a := range tt.AccessAll() {
				if a.Role == ui.RoleButton && a.Name == i18n.T(name) && a.Description == i18n.T(row) && a.Bounds.Y > 60 && a.Bounds.Y+a.Bounds.H < MinHeight-60 {
					tapAt(tt, a.Bounds)
					tt.Frame()
					return
				}
			}
			tt.Scroll(600, MinHeight/2, 0, 120)
			tt.Frame()
		}
		t.Fatalf("no button %q of %q: %q", name, row, tt.Texts())
	}
}

// dataPlan is a plan with two conflicts, a problem, and names of data alone.
func dataPlan() *model.DataPlan {
	all := []string{"keepLocal", "useRemote", "keepBoth", "skip"}
	return &model.DataPlan{ID: "p", Items: []model.DataPlanItem{
		{Key: "local/a", Kind: "local", ID: "a", Name: "Home", State: "conflict", Default: "skip", Allowed: all},
		{Key: "local/b", Kind: "local", ID: "b", Name: "A rather long name of a subscription that takes more than its row", State: "conflict", Default: "skip", Allowed: all},
		{Key: "aggregate/c", Kind: "aggregate", ID: "c", Name: "Work", State: "remoteOnly", Default: "useRemote", Allowed: []string{"useRemote", "skip"}},
		{Key: "template/d", Kind: "template", ID: "d", Name: "Basic", State: "localOnly", Default: "keepLocal", Allowed: []string{"keepLocal", "skip"}, Problems: []string{"line 3: unknown field"}},
		{Key: "local/e", Kind: "local", ID: "e", Name: "Travel", State: "same", Default: "skip"},
	}}
}

// syncedFolder has the sync on, in a folder.
func syncedFolder(t *testing.T, api *fake.Fake, tt *ui.Tester, auto bool) {
	t.Helper()
	api.Sync().Status = &model.ConfigSyncStatus{Mode: model.SyncFolder, Dir: "/Users/demo/OneDrive/Lanflow",
		Path: "/Users/demo/OneDrive/Lanflow/lanflow.yaml", State: model.SyncStateOK, AutoSync: auto}
	tt.Frame()
}

// askSyncChoice turns the sync on beside another file, which asks which to keep.
func askSyncChoice(t *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
	t.Helper()
	api.Sync().NeedChoice = true
	api.Sync().Status = &model.ConfigSyncStatus{State: model.SyncStateOff, ICloudAvailable: true, ICloudDir: "/icloud/Lanflow"}
	tt.Frame()
	clickScrolled(t, tt, i18n.T("关闭|开关"))
	if err := tt.ChooseMenuItem(i18n.T("iCloud 云盘")); err != nil {
		t.Fatalf("%v: %q", err, tt.Menu())
	}
	tt.CloseMenu()
	settlePhone(tt)
}

// backups opens 管理备份…, and chooses item in the ⋯ of the newest.
func backups(item string) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
		t.Helper()
		set := api.Settings()
		set.WebDAV.URL, set.WebDAV.User = "https://dav.example.com/lanflow", "me"
		if err := api.SaveSettings(set); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		clickScrolled(t, tt, i18n.T("管理备份…"))
		settlePhone(tt)
		if item == "" {
			return
		}
		click(t, tt, i18n.T("更多"))
		if err := tt.ChooseMenuItem(i18n.T(item)); err != nil {
			t.Fatalf("%v: %q", err, tt.Menu())
		}
		tt.CloseMenu()
	}
}

// TestSettingsDialogsOnTablet: on a tablet too no dialog of 设置 has a third
// button, or one that says 关闭, 好 or 完成.
func TestSettingsDialogsOnTablet(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	mobile.SetLook(mobile.Cupertino)
	for _, d := range settingsDialogs {
		if !d.tablet {
			continue
		}
		t.Run(d.name, func(t *testing.T) {
			api, s, tt := newTabletSketch(t, 1180, 820)
			s.navigate(d.page, d.arg)
			tt.Frame()
			if d.prep != nil {
				d.prep(t, api, s, tt)
			}
			tt.Frame()
			pass(tt, time.Second)
			tt.Frame()
			all, foot := dialogButtons(t, tt, d.title)
			if len(foot) > 2 {
				t.Errorf("%d buttons: %q", len(foot), foot)
			}
			for _, word := range []string{"关闭", "好", "完成"} {
				if slices.Contains(all, word) {
					t.Errorf("a button says %q: %q", word, all)
				}
			}
			staysInside(t, tt)
		})
	}
}

// TestAppProxyDialogMenu: 自动选取 and 清空 of a tablet's 分应用代理 are in its
// ⋯, beside a ×.
func TestAppProxyDialogMenu(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	mobile.SetLook(mobile.Material)
	api, s, tt := newTabletSketch(t, 1180, 820)
	set := api.Settings()
	set.Android.AppProxyMode = model.AndroidAppProxyAllowlist
	set.Android.AppProxyPackages = []string{"com.example.one"}
	if err := api.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	s.navigate(env.Settings, "proxy:app-proxy")
	settlePhone(tt)
	all, foot := dialogButtons(t, tt, "分应用代理")
	if len(foot) > 0 || slices.Contains(all, "自动选取") || slices.Contains(all, "清空") || slices.Contains(all, "关闭") {
		t.Fatalf("buttons %q, outside what scrolls %q", all, foot)
	}
	click(t, tt, "更多")
	menu := strings.Join(tt.Menu(), "|")
	if !strings.Contains(menu, "自动选取") || !strings.Contains(menu, "清空") {
		t.Fatalf("menu %q", menu)
	}
	if err := tt.ChooseMenuItem("清空"); err != nil {
		t.Fatal(err)
	}
	tt.CloseMenu()
	settlePhone(tt)
	if got := api.Settings().Android.AppProxyPackages; len(got) != 0 {
		t.Fatalf("still %q", got)
	}
}

// TestDialogsOpenPastTitleButtons: no dialog opens with the focus on 放大窗口,
// 复制 or ⋯ beside its title: a tip would show, Escape close only that, and Enter
// enlarge it.
func TestDialogsOpenPastTitleButtons(t *testing.T) {
	eachDialog(t, func(t *testing.T, _ checkedDialog, tt *ui.Tester) {
		for _, a := range tt.AccessAll() {
			if a.Focused && slices.Contains([]string{"放大窗口", "复制", "更多"}, a.Name) {
				t.Errorf("the focus is on %q", a.Name)
			}
		}
	})
}

// TestDataPlanByKeyboard: 迁移数据到同步文件夹 opened by Enter has the focus on
// 全部冲突, and one Escape closes it.
func TestDataPlanByKeyboard(t *testing.T) {
	api, s, tt := newTest(t)
	tt.SetSize(1180, 780)
	s.navigate(env.Settings, "sync")
	tt.Frame()
	syncedFolder(t, api, tt, true)
	api.DataBundle().Plan = dataPlan()
	tt.Frame()
	for range 80 {
		if tt.Focused("迁移数据到同步文件夹…") {
			break
		}
		tt.Key(0, ui.KeyTab)
		tt.Frame()
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	pass(tt, time.Second)
	tt.Frame()
	if a, ok := tt.AccessByRole(ui.RoleMenuButton, "全部冲突"); !ok || !a.Focused {
		t.Fatalf("全部冲突 (%v) has no focus: %q", ok, tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	pass(tt, time.Second)
	tt.Frame()
	if tt.HasText("全部冲突") {
		t.Fatal("open after Escape")
	}
}
