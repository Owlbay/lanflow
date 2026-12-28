package settings

import (
	"errors"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
)

// The title of a failure says what stayed as it was: with sync on, it goes on in
// its place.
func TestSyncFailed(t *testing.T) {
	folder := model.ConfigSyncStatus{Mode: model.SyncFolder, Dir: "/a"}
	cloud := model.ConfigSyncStatus{Mode: model.SyncICloud, Dir: "/cloud"}
	for _, x := range []struct {
		st        model.ConfigSyncStatus
		mode, dir string
		want      string
	}{
		{model.ConfigSyncStatus{}, model.SyncFolder, "/b", "配置同步没有开启"},
		{model.ConfigSyncStatus{Mode: model.SyncOff}, model.SyncICloud, "", "配置同步没有开启"},
		{folder, model.SyncFolder, "/b", "同步位置没有更改"},
		{folder, model.SyncICloud, "", "同步位置没有更改"},
		{cloud, model.SyncFolder, "/b", "同步位置没有更改"},
		{folder, model.SyncFolder, "/a", "配置没有同步"},
		{cloud, model.SyncICloud, "", "配置没有同步"},
		{folder, model.SyncOff, "", "配置同步没有关闭"},
	} {
		if got := syncFailed(x.st, x.mode, x.dir); got != x.want {
			t.Errorf("%+v to %s %s: %s, want %s", x.st, x.mode, x.dir, got, x.want)
		}
	}
}

// unwritten turns sync on and then cannot write the file.
type unwritten struct{ *fake.Fake }

func (u unwritten) SetConfigSync(mode, dir, choice string) error {
	if err := u.Fake.SetConfigSync(mode, dir, choice); err != nil {
		return err
	}
	return errors.New("写入同步文件失败：disk full")
}

// Sync that is on, with the file not written, is not said to be off, nor in its
// old place.
func TestSetSyncNotWritten(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	e.API = unwritten{f}
	p := New(e)
	for _, dir := range []string{"/a", "/b"} {
		r.toasts = nil
		p.setSync(model.SyncFolder, dir, model.SyncUseLocal)
		if all := strings.Join(r.toasts, "\n"); !strings.Contains(all, "配置没有同步") || strings.Contains(all, "没有开启") || strings.Contains(all, "没有更改") {
			t.Errorf("%s: %q", dir, r.toasts)
		}
	}
}

// The same for iCloud 云盘, picked under 同步位置.
func TestPickICloudNotWritten(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	e.API = unwritten{f}
	p := New(e)
	_, _, pick := syncModes(e, model.ConfigSyncStatus{ICloudAvailable: true})
	pick(p, "iCloud 云盘")
	if all := strings.Join(r.toasts, "\n"); !strings.Contains(all, "配置没有同步") || strings.Contains(all, "没有开启") {
		t.Errorf("sync is on (%s): %q", f.ConfigSyncStatus().Mode, r.toasts)
	}
}

// This side was chosen and not written: the banners say why, and offer both sides
// still. A passphrase to enter stays the first thing to do.
func TestSyncBannerChooseAgain(t *testing.T) {
	const why, detail = "写入同步文件失败：disk full", "本机也改过，加载会替换本机的改动。"
	for _, reason := range []string{model.SyncPendingBoth, model.SyncUnverifiedLocked} {
		f := fake.NewInstant()
		f.Sync().Status = &model.ConfigSyncStatus{Mode: model.SyncFolder, Dir: "/d", Path: "/d/lanflow.yaml", State: model.SyncStateError, Error: why, WriteFailed: true,
			Pending: &model.SyncPending{Hash: "h", Reason: reason, Detail: detail}}
		e, _ := testEnv(f)
		p := New(e)
		p.tab = tabSync
		tt := ui.NewTester(p.View, 1000, 1600)
		all := strings.Join(tt.Texts(), "\n")
		if !strings.Contains(all, why) || !strings.Contains(all, detail) || strings.Contains(all, "输入同步口令…") != (reason == model.SyncUnverifiedLocked) {
			t.Errorf("%s: %q", reason, tt.Texts())
		}
		if reason == model.SyncPendingBoth && (!tt.HasText("加载") || !tt.HasText("用本机配置覆盖文件")) {
			t.Errorf("nothing to choose: %q", tt.Texts())
		}
	}
}

// What could not be written is not a change that was not loaded.
func TestSyncBannerNotWritten(t *testing.T) {
	const why = "写入同步文件失败：disk full"
	for _, write := range []bool{true, false} {
		f := fake.NewInstant()
		f.Sync().Status = &model.ConfigSyncStatus{Mode: model.SyncFolder, Dir: "/d", Path: "/d/lanflow.yaml", State: model.SyncStateError, Error: why, WriteFailed: write}
		e, _ := testEnv(f)
		p := New(e)
		p.tab = tabSync
		tt := ui.NewTester(p.View, 1000, 1600)
		all := strings.Join(tt.Texts(), "\n")
		if !strings.Contains(all, why) || strings.Contains(all, "没有加载") == write {
			t.Errorf("write %v: %q", write, tt.Texts())
		}
	}
}
