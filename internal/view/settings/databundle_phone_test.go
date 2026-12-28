package settings

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

func dbPhone(t *testing.T, mode string) (*fake.Fake, *Page, *ui.Tester, *rec) {
	t.Helper()
	f := fake.NewInstant()
	f.Sync().Status = &model.ConfigSyncStatus{Mode: mode, Dir: "/d", Path: "/d/lanflow.yaml", ICloudAvailable: mode == model.SyncICloud}
	e, r := testEnv(f)
	e.SetForm(env.FormPhone)
	p := New(e)
	p.tab = tabSync
	return f, p, ui.NewTester(p.View, 390, 2600), r
}

// TestDataBundlePhoneEntries: the entries show on a phone; iCloud is named
// only when the sync location is iCloud.
func TestDataBundlePhoneEntries(t *testing.T) {
	_, _, tt, _ := dbPhone(t, model.SyncICloud)
	for _, want := range []string{"数据包", "迁移数据到 iCloud…", "导出数据包…", "导入数据包…"} {
		if !tt.HasText(want) {
			t.Errorf("%q missing: %q", want, tt.Texts())
		}
	}
	_, _, tt, _ = dbPhone(t, model.SyncFolder)
	if tt.HasText("迁移数据到 iCloud…") || !tt.HasText("同步数据到同步文件夹…") {
		t.Fatalf("folder mode texts: %q", tt.Texts())
	}
}

// TestDataBundlePhonePlan: the plan is grouped, conflicts block 确认
// until chosen (batch on top), and the choices reach the apply.
func TestDataBundlePhonePlan(t *testing.T) {
	f, p, tt, _ := dbPhone(t, model.SyncFolder)
	p.dbpSyncPlan()
	tt.Frame()
	tt.Frame()
	for _, want := range range3("冲突 · 1", "将下载 · 1", "将上传 · 1", "已一致 · 1", "全部冲突", "还有 1 项冲突没有选择") {
		if !tt.HasText(want) {
			t.Fatalf("%q missing: %q", want, tt.Texts())
		}
	}
	if len(f.DataBundleChoices()) != 0 {
		t.Fatal("applied before confirm")
	}
	// 确认 is disabled while the conflict is open.
	_ = tt.Click("确认并应用")
	tt.Frame()
	if len(f.DataBundleChoices()) != 0 {
		t.Fatal("confirmed with an open conflict")
	}
	chooseOption(t, tt, "全部冲突", "两份都保留")
	tt.Frame()
	if tt.HasText("还有 1 项冲突没有选择") {
		t.Fatalf("conflict still open: %q", tt.Texts())
	}
	if err := tt.Click("确认并应用"); err != nil {
		t.Fatal(err)
	}
	// The apply runs off the UI goroutine: wait for it and its result page.
	waitForFrame(t, tt, "the apply and its result page", func() bool {
		return len(f.DataBundleChoices()) > 0 && tt.HasText("备份位置")
	})
	ch := f.DataBundleChoices()
	if len(ch) != 1 || ch[0]["local/a1b2c3d4"] != "keepBoth" || ch[0]["aggregate/b2c3d4e5"] != "useRemote" {
		t.Fatalf("choices %v", ch)
	}
	if !tt.HasText("备份位置") {
		t.Fatalf("result page missing: %q", tt.Texts())
	}
}

// TestDataBundlePhoneNeedsPassphrase: a plan refused shows its error and
// opens nothing.
func TestDataBundlePhoneNeedsPassphrase(t *testing.T) {
	f, p, tt, r := dbPhone(t, model.SyncFolder)
	f.DataBundle().PlanErr = app.ErrDataNeedsPassphrase
	var notes []env.Note
	p.e.Notify = func(n env.Note) { notes = append(notes, n) }
	p.dbpSyncPlan()
	tt.Frame()
	if tt.HasText("全部冲突") || tt.HasText("确认并应用") {
		t.Fatalf("plan page opened: %q", tt.Texts())
	}
	if len(notes) != 1 || notes[0].Title != "没能列出数据差异" || !strings.Contains(notes[0].Detail, "同步口令") {
		t.Fatalf("said %+v, toasts %q", notes, r.toasts)
	}
}

// TestDataBundlePhoneImportPassphrase: an encrypted pack asks for its
// passphrase; a wrong one stays on the page, the right one opens the plan.
func TestDataBundlePhoneImportPassphrase(t *testing.T) {
	f, p, tt, _ := dbPhone(t, model.SyncFolder)
	f.DataBundle().Passphrase = "secret-pass"
	p.dbpImportPlan("/x/a.lanflow", "")
	tt.Frame()
	tt.Frame()
	if !tt.HasText("导出口令") {
		t.Fatalf("passphrase page missing: %q", tt.Texts())
	}
	p.dbpImportPlan("/x/a.lanflow", "wrong-pass")
	tt.Frame()
	tt.Frame()
	if !tt.HasText("备份加密口令不正确。") {
		t.Fatalf("wrong passphrase not shown: %q", tt.Texts())
	}
	p.dbpImportPlan("/x/a.lanflow", "secret-pass")
	tt.Frame()
	tt.Frame()
	if !tt.HasText("使用导入文件") && !tt.HasText("批量处理 1 项冲突") {
		t.Fatalf("import plan missing: %q", tt.Texts())
	}
}

func range3(s ...string) []string { return s }

// TestDataBundlePhoneContentDefault: the phone's page starts with the
// downloaded content included (it has no checkbox, the plan takes it).
func TestDataBundlePhoneContentDefault(t *testing.T) {
	_, p, _, _ := dbPhone(t, model.SyncFolder)
	if !p.sync.data.includeContent {
		t.Fatal("includeContent should default to true on a phone")
	}
}

// TestDataBundlePhoneContentSwitch: the page shows the switch, on by
// default; turned off, the plan asks for no downloaded content.
func TestDataBundlePhoneContentSwitch(t *testing.T) {
	f, p, tt, _ := dbPhone(t, model.SyncFolder)
	if !tt.HasText("包含链接订阅的已下载内容") {
		t.Fatalf("switch missing: %q", tt.Texts())
	}
	p.dbpSyncPlan()
	if got := f.DataBundleIncludes(); len(got) != 1 || !got[0] {
		t.Fatalf("default includes %v, want [true]", got)
	}
	p.sync.data.includeContent = false
	p.dbpSyncPlan()
	if got := f.DataBundleIncludes(); len(got) != 2 || got[1] {
		t.Fatalf("includes %v, want [true false]", got)
	}
}
