package settings

import (
	"testing"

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
