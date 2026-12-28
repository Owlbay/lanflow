package view

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// The states of 设置 › 同步, and of 内核, that fill their rows and banners
// with controls.
var settingsLayouts = []struct {
	name   string
	status model.ConfigSyncStatus
	choose bool   // turn iCloud on beside another file: the 合并 dialog
	mirror string // of the downloads: 内核 is shown
}{
	{"off, a file in iCloud", model.ConfigSyncStatus{
		State: model.SyncStateOff, ICloudAvailable: true, ICloudDir: "/icloud/Lanflow", ICloudHasFile: true,
	}, false, ""},
	{"manual, conflict", model.ConfigSyncStatus{
		Mode: model.SyncFolder, Dir: "/Users/demo/OneDrive/Lanflow", Path: "/Users/demo/OneDrive/Lanflow/lanflow.yaml",
		State: model.SyncStateOK, Encrypted: true, Conflicts: []string{"lanflow 2.yaml"},
		Error: "mihomo -t: bad rule", ErrorLine: 42, MissingSecrets: []string{"机场 A"},
		Data: model.DataSyncStatus{Conflicts: 2, Unverified: "数据包清单的校验码不符。"},
	}, false, ""},
	{"waiting for confirmation", model.ConfigSyncStatus{
		Mode: model.SyncFolder, Dir: "/d", Path: "/d/lanflow.yaml", State: model.SyncStatePending, AutoSync: true,
		Pending: &model.SyncPending{Reason: model.SyncUnverifiedLocked, Hash: "h", Detail: "同步文件无法验证。"},
	}, false, ""},
	{"choice dialog", model.ConfigSyncStatus{
		State: model.SyncStateOff, ICloudAvailable: true, ICloudDir: "/icloud/Lanflow",
	}, true, ""},
	{"core, a mirror of one's own", model.ConfigSyncStatus{}, false, "https://my.mirror.example.com/"},
}

// On a tablet held upright, where the section is narrow, no control of
// 同步 and 内核 is cut off or lies over another, and no text beside them is
// squeezed into a column.
func TestTabletSettingsFit(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		for _, st := range settingsLayouts {
			shown := func(w int) []ui.AccessInfo {
				api, s, tt := newTabletSketch(t, 1180, 820)
				status := st.status
				api.Sync().Status, api.Sync().NeedChoice = &status, st.choose
				set := api.Settings()
				set.Language = lang // the shell follows the settings' language
				set.DownloadMirror, set.Geo.AutoUpdate = st.mirror, true
				if err := api.SaveSettings(set); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				section := "sync"
				if st.mirror != "" {
					section = "kernel"
				}
				s.navigate(env.Settings, section)
				resize(tt, w, 3000)
				if st.mirror != "" {
					click(t, tt, i18n.T("测速"))
					settlePhone(tt)
					if f, ok := tt.AccessByRole(ui.RoleTextField, i18n.T("镜像地址")); !ok || f.Value != st.mirror {
						t.Fatalf("the mirror's field has %q: %q", f.Value, tt.Texts())
					}
				}
				if st.choose {
					a, ok := tt.Access(i18n.T("同步位置"))
					for _, x := range tt.AccessAll() {
						if x.Name == i18n.T("同步位置") && x.Role != ui.RoleText {
							a, ok = x, true
						}
					}
					if !ok {
						t.Fatalf("no 同步位置: %q", tt.Texts())
					}
					tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
					if err := tt.ChooseMenuItem(i18n.T("iCloud 云盘")); err != nil {
						t.Fatal(err)
					}
					settlePhone(tt)
					if _, ok := tt.AccessByRole(ui.RoleRadio, i18n.T("使用文件中的配置")); !ok {
						t.Fatalf("no dialog: %q", tt.Texts())
					}
				}
				return tt.AccessAll()
			}
			width := map[string]float32{}
			for _, a := range shown(1600) {
				if isControl(a) {
					width[controlKey(a)] = a.Bounds.W
				}
			}
			for _, w := range []int{744, 820} {
				var controls []ui.AccessInfo
				all := shown(w)
				if st.choose {
					insideDialog(t, all, lang)
				}
				for _, a := range all {
					switch {
					case isControl(a) && a.Name != i18n.T("全局搜索") && a.Name != i18n.T("状态：回到概览") && a.Name != i18n.T("搜索设置"):
						want, wide := width[controlKey(a)]
						if !wide {
							t.Errorf("%s, %s, %d wide: %q is not there with room", lang, st.name, w, a.Name)
						}
						if a.Role == ui.RoleTextField {
							want = min(want, 200) // some fill their row
						}
						if a.Bounds.W < want-1 || a.Role != ui.RoleSwitch && a.Bounds.H < 43 {
							t.Errorf("%s, %s, %d wide: %q is cut to %v, %v wide with room", lang, st.name, w, a.Name, a.Bounds, want)
						}
						for _, b := range controls {
							if overlap(a.Bounds, b.Bounds) {
								t.Errorf("%s, %s, %d wide: %q %v lies over %q %v", lang, st.name, w, a.Name, a.Bounds, b.Name, b.Bounds)
							}
						}
						controls = append(controls, a)
					case a.Role == ui.RoleText && utf8.RuneCountInString(a.Name) > 12:
						if a.Bounds.W > 0 && a.Bounds.W < 100 && a.Bounds.H > 40 {
							t.Errorf("%s, %s, %d wide: %q is squeezed to %v", lang, st.name, w, a.Name, a.Bounds)
						}
					}
				}
			}
		}
	}
}

// isControl reports whether a is one of what a settings row ends in.
func isControl(a ui.AccessInfo) bool {
	switch a.Role {
	case ui.RoleButton, ui.RoleMenuButton, ui.RoleTextField, ui.RoleSwitch:
		return true
	}
	return false
}

// controlKey tells a select or switch from another control of its name.
func controlKey(a ui.AccessInfo) string { return strconv.Itoa(int(a.Role)) + a.Name }

// Buttons that went under their row's text start at its left, those of a
// second line too.
func TestTabletWrappedButtonsLineUp(t *testing.T) {
	api, s, tt := newTabletTest(t, 744, 3000)
	api.Sync().Status = &model.ConfigSyncStatus{Mode: model.SyncFolder, Dir: "/d", Path: "/d/lanflow.yaml", State: model.SyncStateOK}
	s.navigate(env.Settings, "sync")
	settlePhone(tt)
	at := func(name string) ui.Rect {
		a, ok := tt.AccessByRole(ui.RoleButton, name)
		if !ok {
			t.Fatalf("no %s: %q", name, tt.Texts())
		}
		return a.Bounds
	}
	first, second, other := at("立即上传"), at("更改…"), at("导出 .lanflow…")
	if second.Y <= first.Y {
		t.Fatalf("更改… %v is on the line of 立即上传 %v", second, first)
	}
	if first.X != other.X || second.X != other.X {
		t.Errorf("立即上传 starts at %v and 更改… at %v, not at %v as 导出 .lanflow…", first.X, second.X, other.X)
	}
}

// failedMirrors is the fake with mirrors that fail with a long reason.
type failedMirrors struct{ *fake.Fake }

func (a failedMirrors) TestMirrors() []model.MirrorTest {
	res := a.Fake.TestMirrors()
	for i := range res {
		res[i].Ms, res[i].Error = -1, "Head "+strconv.Quote(res[i].URL+"https://github.com/")+": dial tcp: connection refused"
	}
	return res
}

// The reason a mirror failed leaves the row's label its room.
func TestTabletMirrorErrorLeavesRoom(t *testing.T) {
	s := New(failedMirrors{fake.NewInstant()}, Options{Mobile: true})
	t.Cleanup(s.Close)
	tt := ui.NewTester(s.View, 744, 3000)
	s.navigate(env.Settings, "kernel")
	settlePhone(tt)
	click(t, tt, "测速")
	// The test runs on a goroutine of its own, which a busy machine keeps waiting.
	failed := func() bool {
		return slices.ContainsFunc(tt.Texts(), func(x string) bool { return strings.Contains(x, "connection refused") })
	}
	for end := time.Now().Add(10 * time.Second); !failed(); settlePhone(tt) {
		if time.Now().After(end) {
			t.Fatalf("no reason: %q", tt.Texts())
		}
		time.Sleep(time.Millisecond)
	}
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleText && a.Name == "会直连访问每个镜像站" && a.Bounds.W < 100 {
			t.Errorf("%q is squeezed to %v", a.Name, a.Bounds)
		}
	}
}

// In the narrowest window of a desktop, 检查更新 stays at the card's right
// where 更新到 leaves it no room on its line.
func TestCoreUpdateButtonsAtTheRight(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	api, s, tt := newTest(t)
	set := api.Settings()
	set.Language = i18n.EN
	if err := api.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	s.navigate(env.Settings, "kernel")
	resize(tt, MinWidth, 2000)
	click(t, tt, i18n.T("检查更新"))
	settlePhone(tt)
	right := func(name string) float32 {
		a, ok := tt.AccessByRole(ui.RoleButton, i18n.T(name))
		if !ok {
			t.Fatalf("no %s: %q", name, tt.Texts())
		}
		return a.Bounds.X + a.Bounds.W
	}
	if !slices.ContainsFunc(tt.AccessAll(), func(a ui.AccessInfo) bool {
		return a.Role == ui.RoleButton && strings.HasPrefix(a.Name, "Update to")
	}) {
		t.Fatalf("no newer core: %q", tt.Texts())
	}
	if got, want := right("检查更新"), right("安装其他版本…"); got < want-1 || got > want+1 {
		t.Errorf("检查更新 ends at %v, 安装其他版本… at %v", got, want)
	}
}

// insideDialog checks that the 合并 dialog's buttons stay in its panel: it
// does not clip what overflows it.
func insideDialog(t *testing.T, all []ui.AccessInfo, lang string) {
	t.Helper()
	i := slices.IndexFunc(all, func(a ui.AccessInfo) bool { return a.Role == ui.RoleDialog })
	if i < 0 {
		t.Fatal("no dialog")
	}
	d := all[i].Bounds
	for _, name := range []string{"预览差异", "取消", "继续|授权", "用本机配置覆盖文件", "使用文件中的配置"} {
		j := slices.IndexFunc(all, func(a ui.AccessInfo) bool {
			return (a.Role == ui.RoleButton || a.Role == ui.RoleRadio) && a.Name == i18n.T(name)
		})
		if j < 0 {
			t.Errorf("%s: the dialog has no %s", lang, name)
		} else if b := all[j].Bounds; b.X < d.X || b.X+b.W > d.X+d.W {
			t.Errorf("%s: %q %v is out of the dialog %v", lang, all[j].Name, b, d)
		}
	}
}

// overlap reports whether a and b share more than an edge.
func overlap(a, b ui.Rect) bool {
	return min(a.X+a.W, b.X+b.W)-max(a.X, b.X) > 0.5 && min(a.Y+a.H, b.Y+b.H)-max(a.Y, b.Y) > 0.5
}
