package overview

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
)

// A sync folder that may not be read is no refused change: 概览 says what it is.
func TestSyncFolderDeniedBanner(t *testing.T) {
	const msg = "没有权限读取同步文件夹，同步已暂停。"
	f := fake.NewInstant()
	f.Sync().Status = &model.ConfigSyncStatus{Mode: model.SyncFolder, State: model.SyncStateError, Denied: true, Error: msg}
	e, _ := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 1200, 800)
	if !tt.HasText(msg) || tt.HasText("同步文件的修改没有加载，配置保持不变："+msg) {
		t.Fatalf("overview: %q", tt.Texts())
	}
}
