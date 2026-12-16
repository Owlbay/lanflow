package settings

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/model"
)

func dataTestPage(t *testing.T) (*fake.Fake, *Page, *ui.Tester) {
	t.Helper()
	f := fake.NewInstant()
	f.Sync().Status = &model.ConfigSyncStatus{Mode: model.SyncFolder, Dir: "/d", Path: "/d/lanflow.yaml", AutoSync: true}
	e, _ := testEnv(f)
	p := New(e)
	p.tab = tabSync
	return f, p, ui.NewTester(p.View, 1000, 1400)
}

// TestDataBundleGroups: the plan's items fall into the groups, in order.
func TestDataBundleGroups(t *testing.T) {
	items := []model.DataPlanItem{
		{Key: "a", State: "same"}, {Key: "b", State: "remoteChanged"}, {Key: "c", State: "conflict"},
		{Key: "d", State: "kindMismatch"}, {Key: "e", State: "tooLarge"}, {Key: "f", State: "localDeleted"},
		{Key: "g", State: "localOnly"}, {Key: "h", State: "incomplete"},
	}
	var got []string
	for _, g := range groupDataPlan(items) {
		got = append(got, g.id)
	}
	want := []string{dgConflict, dgUpload, dgDownload, dgDelete, dgProblem, dgSame}
	if !slices.Equal(got, want) {
		t.Fatalf("groups %v, want %v", got, want)
	}
	if n := len(groupDataPlan(items)[0].items); n != 2 {
		t.Fatalf("conflict group holds %d items, want 2 (conflict, kindMismatch)", n)
	}
}

// TestDataBundlePlanDialog: the plan is shown by group, 确认 is disabled
// until every conflict has a choice, and the apply gets the choices.
func TestDataBundlePlanDialog(t *testing.T) {
	f, p, tt := dataTestPage(t)
	if !tt.HasText("迁移数据到同步文件夹…") || !tt.HasText("导出 .lanflow…") || !tt.HasText("导入 .lanflow…") {
		t.Fatalf("entries missing: %q", tt.Texts())
	}
	if tt.HasText("迁移数据到 iCloud…") {
		t.Fatal("iCloud entry shown for a folder sync")
	}
	if err := tt.Click("迁移数据到同步文件夹…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, s := range []string{"冲突 · 1", "将上传 · 1", "将下载 · 1", "已一致 · 1", "本地订阅", "聚合订阅", "还有 1 个冲突项未选择"} {
		if !tt.HasText(s) {
			t.Fatalf("%q missing: %q", s, tt.Texts())
		}
	}
	pd := p.sync.data.plan
	if pd == nil || pd.unresolved() != 1 {
		t.Fatalf("plan dialog %+v", pd)
	}
	// 确认 does nothing while the conflict is unresolved.
	_ = tt.Click("确认并应用")
	tt.Frame()
	if slices.Contains(f.DataBundleCalls(), "apply") {
		t.Fatal("applied with an unresolved conflict")
	}
	if err := tt.Click("全部：保留本机"); err != nil {
		// the batch buttons are labelled by the choice alone
		clickRole(t, tt, ui.RoleButton, "保留本机")
	}
	tt.Frame()
	if pd.unresolved() != 0 {
		t.Fatalf("conflict still unresolved: %v", pd.choices)
	}
	if err := tt.Click("确认并应用"); err != nil {
		t.Fatal(err)
	}
	// The apply runs off the UI goroutine: wait until the fake has it.
	waitForFrame(t, tt, "the apply", func() bool { return len(f.DataBundleChoices()) > 0 })
	if !slices.Contains(f.DataBundleCalls(), "apply") {
		t.Fatalf("not applied: %v", f.DataBundleCalls())
	}
	ch := f.DataBundleChoices()[0]
	if ch["local/a1b2c3d4"] != "keepLocal" || ch["aggregate/b2c3d4e5"] != "useRemote" || ch["template/c3d4e5f6"] != "keepLocal" {
		t.Fatalf("choices %v", ch)
	}
	if _, ok := ch["local/d4e5f6a7"]; ok {
		t.Fatalf("an item that is the same on both sides got a choice: %v", ch)
	}
	if p.sync.data.plan != nil && p.sync.data.plan.open {
		t.Fatal("dialog still open")
	}
}

// TestDataBundleChoices: per-item choices and the batch choice respect
// what each item allows.
func TestDataBundleChoices(t *testing.T) {
	pd := newDataPlanDialog(model.DataPlan{Items: []model.DataPlanItem{
		{Key: "local/a", State: "conflict", Default: "skip", Allowed: []string{"keepLocal", "useRemote", "keepBoth", "skip"}},
		{Key: "local/b", State: "kindMismatch", Default: "skip", Allowed: []string{"keepBoth", "skip"}},
	}}, true)
	if pd.unresolved() != 2 {
		t.Fatal("conflicts must start unresolved")
	}
	pd.setAll("keepLocal")
	if pd.unresolved() != 1 || pd.choices["local/b"] != "" {
		t.Fatalf("keepLocal applied to a kindMismatch: %v", pd.choices)
	}
	pd.setAll("keepBoth")
	if pd.unresolved() != 0 || pd.choiceOf(pd.plan.Items[1]) != "keepBoth" {
		t.Fatalf("choices %v", pd.choices)
	}
}

// TestDataBundleNeedsPassphrase: a plan refused for lack of the sync
// passphrase opens the passphrase dialog instead of a plan.
func TestDataBundleNeedsPassphrase(t *testing.T) {
	f, p, tt := dataTestPage(t)
	f.DataBundle().PlanErr = appErrNeedsPassphrase()
	if err := tt.Click("迁移数据到同步文件夹…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if p.sync.data.plan != nil || p.sync.pass == nil || !p.sync.pass.open {
		t.Fatalf("plan %v, pass dialog %v", p.sync.data.plan, p.sync.pass)
	}
}

// TestDataBundleExportDialog: an encrypted export wants a passphrase; a
// plaintext one skips it.
func TestDataBundleExportDialog(t *testing.T) {
	_, p, tt := dataTestPage(t)
	if err := tt.Click("导出 .lanflow…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	x := p.sync.data.export
	if x == nil || !x.open || !tt.HasText("导出口令") {
		t.Fatalf("export dialog: %+v, %q", x, tt.Texts())
	}
	x.plain = true
	tt.Frame()
	if tt.HasText("再次输入口令") || !tt.HasText("不加密时，文件里的订阅内容和节点凭据都是明文。") {
		t.Fatalf("plain export still asks a passphrase: %q", tt.Texts())
	}
}

func appErrNeedsPassphrase() error { return app.ErrDataNeedsPassphrase }

// TestDataBundleContentDefault: 包含链接订阅的已下载内容 starts ticked.
func TestDataBundleContentDefault(t *testing.T) {
	_, p, tt := dataTestPage(t)
	tt.Frame()
	if !p.sync.data.includeContent {
		t.Fatal("includeContent should default to true")
	}
	if !tt.HasText("包含链接订阅的已下载内容") {
		t.Fatalf("checkbox missing: %q", tt.Texts())
	}
}
