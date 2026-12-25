package view

import (
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/subs"
)

func newTest(t *testing.T) (*fake.Fake, *Shell, *ui.Tester) {
	t.Helper()
	return newShell(t, ui.NewTester)
}

func newShell(t *testing.T, open newTester) (*fake.Fake, *Shell, *ui.Tester) {
	t.Helper()
	api := fake.NewInstant()
	s := New(api, Options{Mac: true, Sync: true})
	t.Cleanup(s.Close)
	s.getPage(env.Subs).(*subs.Page).SetAsync(func(fn func()) { fn() }, func() (string, bool) { return "/tmp/test-config.yaml", true })
	tt := open(s.View, DefaultWidth, DefaultHeight)
	return api, s, tt
}

func click(t *testing.T, tt *ui.Tester, text string) {
	t.Helper()
	if err := tt.Click(text); err != nil {
		t.Fatalf("click %q: %v\ntexts: %q", text, err, tt.Texts())
	}
}

// answer clicks a button of a confirmation, which takes no answer but 取消 as it
// comes up.
func answer(t *testing.T, tt *ui.Tester, text string) {
	t.Helper()
	pass(tt, 500*time.Millisecond)
	tt.Frame()
	click(t, tt, text)
}

func TestSidebarNavigation(t *testing.T) {
	api, s, tt := newTest(t)
	if s.Page() != env.Overview || !tt.HasText("出口地图") {
		t.Fatalf("starts on %s: %q", s.Page(), tt.Texts())
	}
	click(t, tt, "代理")
	if s.Page() != env.Proxies || !tt.HasText("节点选择") {
		t.Fatalf("after clicking 代理: page %s, texts %q", s.Page(), tt.Texts())
	}

	// Capture on (fake.NewInstant starts with CaptureEnabled=true):
	// ⌘1–⌘9 match the visible sidebar order including 抓包 at ⌘6.
	wantOn := []env.Page{
		env.Overview, env.Proxies, env.Subs, env.Aggregate,
		env.Conns, env.Capture, env.Logs, env.Rules, env.Net,
	}
	for i, want := range wantOn {
		tt.Key(ui.Cmd, ui.Key1+ui.Key(i))
		if s.Page() != want {
			t.Fatalf("capture on: after ⌘%d: page %s, want %s", i+1, s.Page(), want)
		}
	}
	tt.Key(ui.Cmd, ui.Key3)
	if s.Page() != env.Subs || !tt.HasText("我的机场") {
		t.Fatalf("after ⌘3: page %s", s.Page())
	}

	// Capture off: 抓包 disappears from the sidebar, shifting ⌘6–⌘9.
	set := api.Settings()
	set.CaptureEnabled = false
	if err := api.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	wantOff := []env.Page{
		env.Overview, env.Proxies, env.Subs, env.Aggregate,
		env.Conns, env.Logs, env.Rules, env.Net, env.Stats,
	}
	for i, want := range wantOff {
		tt.Key(ui.Cmd, ui.Key1+ui.Key(i))
		if s.Page() != want {
			t.Fatalf("capture off: after ⌘%d: page %s, want %s", i+1, s.Page(), want)
		}
	}

	tt.Key(ui.Cmd, ui.KeyComma)
	if s.Page() != env.Settings {
		t.Fatalf("after ⌘,: page %s", s.Page())
	}
	click(t, tt, "设置")
	if s.Page() != env.Settings {
		t.Fatalf("after clicking 设置: page %s", s.Page())
	}
	// The status bar goes back to the overview.
	click(t, tt, "规则模式")
	if s.Page() != env.Overview {
		t.Fatalf("status bar click: page %s", s.Page())
	}
	// The connection badge shows the count.
	if n := s.api.Status().Connections; n > 0 && !tt.HasText(strconv.Itoa(n)) {
		t.Errorf("no badge for %d connections", n)
	}
}

func TestOverviewSwitches(t *testing.T) {
	api, _, tt := newSketch(t)
	if api.Status().Core != model.CoreRunning {
		t.Fatal("fake should start running")
	}
	click(t, tt, "内核开关")
	if st := api.Status(); st.Core != model.CoreStopped || st.SystemProxy {
		t.Fatalf("after turning the core off: %+v", st)
	}
	if !tt.HasText("未连接") || tt.HasText("内核已停止") {
		t.Errorf("stopped state not shown: %q", tt.Texts())
	}
	// Turning the system proxy on starts the core first.
	click(t, tt, "系统代理开关")
	if st := api.Status(); st.Core != model.CoreRunning || !st.SystemProxy {
		t.Fatalf("after turning the system proxy on: %+v", st)
	}
	if !tt.HasText("已连接") || tt.HasText("系统代理已开启") {
		t.Errorf("connected state not shown, or a toast: %q", tt.Texts())
	}
	// The overview switch area has 内核 / 系统代理 / TUN / 模式
	// (docs/design.md §5.1).
	if !tt.HasText("TUN 模式开关") {
		t.Errorf("TUN switch missing on the overview: %q", tt.Texts())
	}
}

func TestModeChange(t *testing.T) {
	api, s, tt := newSketch(t)
	s.navigate(env.Overview, "")
	tt.Frame()
	click(t, tt, "全局")
	if api.Status().Mode != model.ModeGlobal {
		t.Fatalf("mode %s after clicking 全局", api.Status().Mode)
	}
	if tt.HasText("已切换到全局模式") {
		t.Errorf("a toast for what the control shows: %q", tt.Texts())
	}
	click(t, tt, "直连")
	if api.Status().Mode != model.ModeDirect {
		t.Fatalf("mode %s after clicking 直连", api.Status().Mode)
	}
	if !tt.HasText("流量不经过节点") {
		t.Errorf("direct-mode note missing on the map list: %q", tt.Texts())
	}
	click(t, tt, "代理")
	if !tt.HasText("直连模式下节点选择不生效。") {
		t.Errorf("direct-mode banner missing on proxies: %q", tt.Texts())
	}
}

func TestProxySelection(t *testing.T) {
	api := fake.NewInstant()
	s := New(api, Options{Mac: true, Sync: true})
	t.Cleanup(s.Close)
	tt := ui.NewTester(s.View, DefaultWidth, DefaultHeight)
	s.navigate(env.Proxies, "")
	tt.Frame()
	click(t, tt, "香港 02")
	if now := api.Proxies().Groups[0].Now; now != "香港 02" {
		t.Fatalf("节点选择 now %q after clicking 香港 02", now)
	}
	if tt.HasText("已切换到 香港 02") { // the page shows it
		t.Errorf("a pick on the page notifies: %q", tt.Texts())
	}
	// A group is a tab beside the nodes, and one of the main group's members.
	if _, ok := tt.AccessByRole(ui.RoleTab, "自动选择"); !ok {
		t.Errorf("no tab for the group 自动选择: %q", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "自动选择"); !ok {
		t.Errorf("自动选择 cannot be picked: %q", tt.Texts())
	}
	// Search hides groups without matches.
	click(t, tt, "搜索节点")
	tt.Type("英国")
	if tt.HasText("故障转移") {
		t.Errorf("group without matches still shown: %q", tt.Texts())
	}
	if !tt.HasText("英国 01") {
		t.Errorf("match not shown: %q", tt.Texts())
	}
}

func TestSubscriptionImportDialog(t *testing.T) {
	api, s, tt := newSketch(t)
	s.navigate(env.Subs, "import-url")
	tt.Frame()
	if !tt.HasText("从链接导入") {
		t.Fatalf("dialog not open: %q", tt.Texts())
	}
	click(t, tt, "订阅链接")
	tt.Type("ftp://nope")
	pressDialog(t, tt, "导入")
	if !tt.HasText("链接须以 http:// 或 https:// 开头。") {
		t.Fatalf("validation error missing: %q", tt.Texts())
	}
	if len(api.Subscriptions()) != 3 {
		t.Fatalf("subscription added despite the error")
	}
	// A failing download keeps the dialog open with the error.
	click(t, tt, "订阅链接")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("https://example.com/fail")
	pressDialog(t, tt, "导入")
	if !tt.HasText("下载订阅失败：HTTP 403") {
		t.Fatalf("download error missing: %q", tt.Texts())
	}
	// A good link imports and closes the dialog; 导入后立即使用 is off by
	// default, so the subscription in use stays.
	click(t, tt, "订阅链接")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("https://example.com/sub")
	click(t, tt, "订阅名称")
	tt.Type("测试机场")
	pressDialog(t, tt, "导入")
	pass(tt, time.Second)
	subs := api.Subscriptions()
	if len(subs) != 4 || subs[3].Name != "测试机场" || subs[3].Current {
		t.Fatalf("import result: %+v", subs)
	}
	if tt.HasText("从链接导入") {
		t.Errorf("dialog still open after a successful import")
	}
	// The page shows it: no notification says so.
	if tt.HasText("订阅已导入") || !tt.HasText("更多 测试机场") {
		t.Errorf("after the import: %q", tt.Texts())
	}
}

// TestSubscriptionDeleteCurrent: a current subscription that cannot make place
// for the next one stays; another one goes, with 撤销.
func TestSubscriptionDeleteCurrent(t *testing.T) {
	api, s, tt := newSketch(t)
	s.navigate(env.Subs, "")
	tt.Frame()
	// The next one is 备用机场, whose config fails the fake's check.
	click(t, tt, "更多 我的机场")
	if err := tt.ChooseMenuItem("删除"); err != nil {
		t.Fatal(err)
	}
	pass(tt, 10*time.Second)
	if len(api.Subscriptions()) != 3 || !api.Subscriptions()[0].Current || !tt.HasText("更多 我的机场") {
		t.Fatalf("deleted without another to use: %+v", api.Subscriptions())
	}
	s.getPage(env.Subs).(*subs.Page).AskDelete("s3")
	settleToast(tt)
	if !tt.HasText("已删除「本地测试」") || tt.HasText("更多 本地测试") {
		t.Fatalf("not deleted: %q", tt.Texts())
	}
	pass(tt, 10*time.Second)
	if len(api.Subscriptions()) != 2 {
		t.Fatalf("subscription not deleted")
	}
}

// A failure a notice told is not shown again by the action that failed, and a
// notice that is over before a frame is not shown at all.
func TestToldAndWithdrawnShowNothing(t *testing.T) {
	api, s, tt := newTest(t)
	s.run(func() error { return app.AsTold(errors.New("告诉过了")) }, "成功")
	s.run(func() error { return errors.New("没告诉过") }, "")
	settleToast(tt)
	if tt.HasText("告诉过了") || tt.HasText("成功") || !tt.HasText("没告诉过") {
		t.Fatalf("toasts: %q", tt.Texts())
	}
	down := app.NewNotice(app.EvConnDown, "连接已中断", "")
	over := app.NewNotice(app.EvConnDown, "", "")
	over.Resolved = true
	api.PushNotice(down)
	api.PushNotice(over)
	settleToast(tt)
	if tt.HasText("连接已中断") {
		t.Fatalf("shown after it was over: %q", tt.Texts())
	}
}

func TestInvalidConfigNotice(t *testing.T) {
	api, s, tt := newTest(t)
	s.navigate(env.Subs, "")
	tt.Frame()
	click(t, tt, "更多 备用机场")
	if err := tt.ChooseMenuItem("使用此订阅"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("「备用机场」的新内容无法使用") || !tt.HasText("line 42: proxy-groups[1]: proxy 'xx' not found") {
		t.Fatalf("invalid-config dialog missing: %q", tt.Texts())
	}
	if api.Status().CurrentSubscription != "s1" {
		t.Errorf("current subscription changed")
	}
	click(t, tt, "关闭") // the ×
	if tt.HasText("line 42") {
		t.Errorf("dialog still open")
	}
}

func TestFileDropImports(t *testing.T) {
	api, s, tt := newTest(t)
	s.importFiles([]string{"/tmp/x.txt", "/tmp/my.yaml"})
	tt.Frame()
	subs := api.Subscriptions()
	if len(subs) != 4 || subs[3].Name != "my.yaml" {
		t.Fatalf("dropped file not imported: %+v", subs)
	}
	if s.Page() != env.Subs {
		t.Errorf("page %s after a drop", s.Page())
	}
}

// TestDragRegionsTakeNoClick checks that a press on the page header's
// background (a window drag handle) reaches no control: the tester has
// no window to move, so it must simply change nothing.
func TestDragRegionsTakeNoClick(t *testing.T) {
	_, s, tt := newTest(t)
	// Between the title and the tools of the 概览 header.
	tt.ClickAt(600, 36)
	tt.Frame()
	if s.Page() != env.Overview || s.confirm != nil {
		t.Fatalf("a press on the header changed state: page %s", s.Page())
	}
	if _, ok := tt.Access("标题栏"); ok {
		t.Fatalf("the sidebar drag strip only exists under a hidden title bar")
	}
}

// Error toasts show a short line with 「查看详情」 that opens the full text
// (docs/design.md §6.5).
func TestErrorToastDetail(t *testing.T) {
	_, s, tt := newSketch(t)
	long := "下载订阅失败：Get \"https://example.com/sub\": dial tcp: lookup example.com: no such host。请检查链接是否正确，或稍后再试。"
	s.run(func() error { return errors.New(long) }, "")
	tt.Frame()
	if tt.HasText(long) {
		t.Fatalf("the full error is on the toast: %q", tt.Texts())
	}
	if !tt.HasText("查看详情") {
		t.Fatalf("no 查看详情 action: %q", tt.Texts())
	}
	click(t, tt, "查看详情")
	tt.Frame()
	// Its title says what happened, and it has no button but 复制 and ×.
	if s.detail == nil || !s.detailOpen || !tt.HasText(long) {
		t.Fatalf("detail dialog missing: %q", tt.Texts())
	}
	click(t, tt, "关闭")
	if s.detailOpen || tt.HasText(long) {
		t.Error("detail dialog still open")
	}
}

func TestSplitError(t *testing.T) {
	short, full := splitError("第一行。\n第二行细节")
	if short != "第一行。" || full != "第一行。\n第二行细节" {
		t.Fatalf("split = %q / %q", short, full)
	}
	long := "内核启动失败：无法绑定端口 7890，可能被其他程序占用，也可能是上一个内核进程还没有退出。可在「日志」中查看详情，或在设置中更换端口后重新启动内核。"
	short, _ = splitError(long)
	if len([]rune(short)) > 66 || !strings.HasSuffix(short, "…") || !strings.HasPrefix(short, "内核启动失败") {
		t.Fatalf("long split = %q", short)
	}
	short, _ = splitError("短消息")
	if short != "短消息" {
		t.Fatalf("short split = %q", short)
	}
}

// The tray notice shows once ever: a marker file remembers it across launches.
func TestHiddenToTrayOnceEver(t *testing.T) {
	_, s, _ := newTest(t)
	dir := t.TempDir()
	s.hiddenFlag = filepath.Join(dir, "tray-notice-shown")
	shown := 0
	s.notify = func(title, body string, onClick func()) { shown++ }
	s.HiddenToTray()
	s.HiddenToTray()
	if shown != 1 {
		t.Fatalf("shown %d times in one run", shown)
	}
	if _, err := os.Stat(s.hiddenFlag); err != nil {
		t.Fatalf("marker not written: %v", err)
	}
	// A new launch with the marker present says nothing.
	_, s2, _ := newTest(t)
	s2.hiddenFlag = s.hiddenFlag
	s2.notify = func(string, string, func()) { shown++ }
	s2.HiddenToTray()
	if shown != 1 {
		t.Fatalf("shown again in a later run: %d", shown)
	}
}

// Notices flagged System become system notifications while still toasting.
func TestSystemNoticeNotifies(t *testing.T) {
	api, s, tt := newTest(t)
	var titles []string
	s.notify = func(title, body string, onClick func()) { titles = append(titles, title) }
	api.PushNotice(app.NewNotice(app.EvConnDown, "连接已中断", "内核意外退出，重新启动失败。"))
	tt.Frame()
	if !tt.HasText("连接已中断") {
		t.Fatalf("no toast: %q", tt.Texts())
	}
	api.PushNotice(app.NewNotice(app.EvConnRecovered, "连接中断过，已自动恢复", ""))
	tt.Frame()
	if len(titles) != 1 || titles[0] != "连接已中断" {
		t.Fatalf("notifications = %q", titles)
	}
	if tt.HasText("连接已中断") || !tt.HasText("连接中断过，已自动恢复") { // which has its place
		t.Fatalf("toasts: %q", tt.Texts())
	}
}

// A recovery is shown each time it comes; a failure in the background that
// repeats is not.
func TestRepeatedNoticesShown(t *testing.T) {
	api, _, tt := newTest(t)
	api.PushNotice(app.NewNotice(app.EvConnRestarting, "正在重新连接", ""))
	settleToast(tt)
	again := app.NewNotice(app.EvConnRecovered, "连接中断过，已自动恢复", "")
	again.Count = 2
	api.PushNotice(again)
	failed := app.NewNotice(app.EvSubFailed, "「备用机场」更新失败", "")
	failed.Count = 2
	api.PushNotice(failed)
	settleToast(tt)
	if !tt.HasText("连接中断过，已自动恢复") || tt.HasText("「备用机场」更新失败") {
		t.Fatalf("toasts: %q", tt.Texts())
	}
}

// Slow system notifications come in their order and hold nobody else up.
func TestSystemNoticesInOrder(t *testing.T) {
	api, s, _ := newTest(t)
	first, hold := make(chan struct{}), make(chan struct{})
	var titles []string
	s.notify = func(title, _ string, _ func()) {
		if len(titles) == 0 {
			close(first)
			<-hold
		}
		titles = append(titles, title)
	}
	done := make(chan struct{})
	go func() {
		api.PushNotice(app.NewNotice(app.EvConnDown, "1", ""))
		close(done)
	}()
	<-first
	api.PushNotice(app.NewNotice(app.EvBackupStale, "2", "")) // returns
	api.PushNotice(app.NewNotice(app.EvProxyLost, "3", ""))
	close(hold)
	<-done
	if !slices.Equal(titles, []string{"1", "2", "3"}) {
		t.Fatalf("notifications = %q", titles)
	}
}

func TestParseImportLink(t *testing.T) {
	u, name, ok := ParseImportLink("clash://install-config?url=https%3A%2F%2Fexample.com%2Fsub%3Ftoken%3Dabc&name=%E6%9C%BA%E5%9C%BA")
	if !ok || u != "https://example.com/sub?token=abc" || name != "机场" {
		t.Fatalf("clash link: %q %q %v", u, name, ok)
	}
	u, _, ok = ParseImportLink("lanflow://import?url=http://example.com/a.yaml")
	if !ok || u != "http://example.com/a.yaml" {
		t.Fatalf("lanflow link: %q %v", u, ok)
	}
	for _, bad := range []string{"lanflow://other?url=https://x.com", "clash://install-config?url=ftp://x.com", "https://example.com/sub", "clash://install-config"} {
		if _, _, ok := ParseImportLink(bad); ok {
			t.Errorf("%q accepted", bad)
		}
	}
}

// A deep link opens the subscriptions page with the import arg set and
// imports nothing by itself.
func TestOpenImportLinkNavigates(t *testing.T) {
	api, s, tt := newTest(t)
	before := len(api.Subscriptions())
	s.OpenImportLink("lanflow://import?url=https://example.com/sub&name=X")
	tt.Frame()
	if s.Page() != env.Subs {
		t.Fatalf("page %s", s.Page())
	}
	if len(api.Subscriptions()) != before {
		t.Fatal("deep link imported by itself")
	}
}

// TestUpdateCheckDue checks the launch-time update check runs once a day,
// remembered in the data directory.
func TestUpdateCheckDue(t *testing.T) {
	_, s, _ := newTest(t)
	s.updateStamp = filepath.Join(t.TempDir(), "update-check")
	now := time.Date(2026, 11, 9, 9, 0, 0, 0, time.UTC)
	if !s.updateCheckDue(now) {
		t.Fatal("first launch must check")
	}
	if s.updateCheckDue(now.Add(time.Hour)) {
		t.Fatal("an hour later must not check again")
	}
	if !s.updateCheckDue(now.Add(25 * time.Hour)) {
		t.Fatal("a day later must check")
	}
	if s.updateCheckDue(now.Add(26 * time.Hour)) {
		t.Fatal("the stamp must move with the last check")
	}
	s.updateStamp = ""
	for range 2 {
		if !s.updateCheckDue(now) {
			t.Fatal("without a stamp file every launch checks")
		}
	}
}

// TestGlobalShortcutWithoutWindow checks the shell remembers the shortcut
// before the app runs, and that the settings page reaches it through Env.
func TestGlobalShortcutWithoutWindow(t *testing.T) {
	api, s, tt := newTest(t)
	if s.Env().SetGlobalShortcut == nil {
		t.Fatal("Env.SetGlobalShortcut not wired")
	}
	if err := s.Env().SetGlobalShortcut("CmdOrCtrl+Alt+P"); err != nil {
		t.Fatal(err)
	}
	if got := s.keys.get(model.ShortcutSystemProxy); got != "CmdOrCtrl+Alt+P" {
		t.Fatalf("hotkey = %q", got)
	}
	click(t, tt, "设置")
	if !tt.HasText("⇧⌘S") {
		t.Fatalf("settings should show the default shortcut: %q", tt.Texts())
	}
	set := api.Settings()
	set.GlobalShortcut = ""
	if err := api.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("未设置") {
		t.Fatalf("cleared shortcut: %q", tt.Texts())
	}
}

// firstRun is the fake API before any subscription exists: Status says
// so until a file is imported.
type firstRun struct {
	app.API
	imported bool
}

func (f *firstRun) Status() model.Status {
	st := f.API.Status()
	st.HasSubscriptions = f.imported
	return st
}

func (f *firstRun) ImportSubscriptionFile(path string, use bool) (model.Subscription, error) {
	s, err := f.API.ImportSubscriptionFile(path, use)
	if err == nil {
		f.imported = true
	}
	return s, err
}

// TestFileDropFirstImportStarts: the first subscription ever, dropped as a
// file, is used, starts the core and toasts 「已导入并启动」 (docs/design.md
// §8.1); later ones only show in the list on 订阅.
func TestFileDropFirstImportStarts(t *testing.T) {
	inner := fake.NewInstant()
	if err := inner.StopCore(); err != nil {
		t.Fatal(err)
	}
	api := &firstRun{API: inner}
	s := New(api, Options{Mac: true, Sync: true})
	t.Cleanup(s.Close)
	tt := ui.NewTester(s.View, DefaultWidth, DefaultHeight)
	s.importFiles([]string{"/tmp/first.yaml"})
	tt.Frame()
	if st := api.Status(); st.Core != model.CoreRunning {
		t.Fatalf("core %s after the first import, want running", st.Core)
	}
	if !tt.HasText("已导入并启动") {
		t.Fatalf("toast missing: %q", tt.Texts())
	}
	s.importFiles([]string{"/tmp/second.yaml"})
	tt.Frame()
	if tt.HasText("已导入 second.yaml") || !tt.HasText("更多 second.yaml") {
		t.Fatalf("after the second drop: %q", tt.Texts())
	}
	subs := api.Subscriptions()
	if len(subs) != 5 || subs[3].Name != "first.yaml" || subs[4].Name != "second.yaml" {
		t.Fatalf("subscriptions: %+v", subs)
	}
}

// The recovery prompt goes when the question is gone (answered through
// ctl, or a new service process took the core over), and a reconnection
// to a new service process drops what the old one had asked.
func TestRecoveryPromptFollowsStatus(t *testing.T) {
	api, s, tt := newSketch(t)
	api.SetPendingRecovery(true)
	api.PushNotice(app.NewNotice(app.EvRecovery, "上次的系统代理没有关闭", ""))
	tt.Frame()
	if !tt.HasText("恢复为关闭") {
		t.Fatalf("recovery prompt not shown: %q", tt.Texts())
	}
	api.SetPendingRecovery(false)
	tt.Frame()
	tt.Frame()
	if tt.HasText("恢复为关闭") {
		t.Fatal("prompt still shown after the recovery was resolved elsewhere")
	}

	api.SetPendingRecovery(true)
	api.PushNotice(app.NewNotice(app.EvRecovery, "上次的系统代理没有关闭", ""))
	tt.Frame()
	s.ServiceConnection(true)
	api.SetPendingRecovery(false)
	tt.Frame()
	tt.Frame()
	if tt.HasText("恢复为关闭") || s.recovery {
		t.Fatal("prompt of the old service kept after reconnecting")
	}
}

type countSidebarAPI struct {
	*fake.Fake
	proxies, subs, rules, overrides, settings, captureStatus atomic.Int32
}

func (a *countSidebarAPI) Proxies() model.ProxySnapshot {
	a.proxies.Add(1)
	return a.Fake.Proxies()
}
func (a *countSidebarAPI) Subscriptions() []model.Subscription {
	a.subs.Add(1)
	return a.Fake.Subscriptions()
}
func (a *countSidebarAPI) Rules() []model.Rule {
	a.rules.Add(1)
	return a.Fake.Rules()
}
func (a *countSidebarAPI) OverrideList() []model.Override {
	a.overrides.Add(1)
	return a.Fake.OverrideList()
}
func (a *countSidebarAPI) Settings() model.Settings {
	a.settings.Add(1)
	return a.Fake.Settings()
}
func (a *countSidebarAPI) CaptureStatus() model.CaptureStatus {
	a.captureStatus.Add(1)
	return a.Fake.CaptureStatus()
}

func TestSidebarAvoidsHeavyReadsPerFrame(t *testing.T) {
	inner := fake.NewInstant()
	api := &countSidebarAPI{Fake: inner}
	s := New(api, Options{Mac: true, Sync: true})
	t.Cleanup(s.Close)
	s.navigate(env.Logs, "")
	tt := ui.NewTester(s.View, DefaultWidth, DefaultHeight)
	for range 5 {
		tt.Frame()
	}
	if api.proxies.Load() != 0 || api.rules.Load() != 0 || api.overrides.Load() != 0 {
		t.Fatalf("heavy reads called on steady frames: proxies=%d rules=%d overrides=%d",
			api.proxies.Load(), api.rules.Load(), api.overrides.Load())
	}
	if api.subs.Load() != 0 || api.settings.Load() != 1 || api.captureStatus.Load() != 1 {
		t.Fatalf("cached sidebar reads called too often: subs=%d settings=%d captureStatus=%d",
			api.subs.Load(), api.settings.Load(), api.captureStatus.Load())
	}

	// TopicCapture and TopicSettings invalidate only their cached reads.
	s.onChange(app.TopicSubs)
	tt.Frame()
	if api.subs.Load() != 0 || api.captureStatus.Load() != 1 || api.settings.Load() != 1 {
		t.Fatalf("after TopicSubs: subs=%d capture=%d settings=%d",
			api.subs.Load(), api.captureStatus.Load(), api.settings.Load())
	}
	s.onChange(app.TopicCapture)
	tt.Frame()
	if api.captureStatus.Load() != 2 || api.settings.Load() != 1 {
		t.Fatalf("after TopicCapture: capture=%d settings=%d", api.captureStatus.Load(), api.settings.Load())
	}
}

// navLinks are the navigation's items by the name shown, in full: the test fails for
// one that is missing, cut, or outside a window h high.
func navLinks(t *testing.T, tt *ui.Tester, h float32, names ...string) []ui.Rect {
	t.Helper()
	var out []ui.Rect
	for _, name := range names {
		it, ok := tt.AccessByRole(ui.RoleLink, name)
		if !ok {
			t.Errorf("no %s: %q", name, tt.Texts())
			continue
		}
		r := it.Bounds
		if r.H < 30 || r.Y < 0 || r.Y+r.H > h {
			t.Errorf("%s is not in the window: %+v of %v", name, r, h)
		}
		if n := len(out); n > 0 && r.Y < out[n-1].Y+out[n-1].H {
			t.Errorf("%s at %+v is over the item before it %+v", name, r, out[n-1])
		}
		out = append(out, r)
	}
	return out
}

// navNames are the names of all the pages the navigation has, in its order.
func navNames() []string {
	var names []string
	for _, group := range append(slices.Clone(sidebarGroups), []env.Page{env.Settings}) {
		for _, p := range group {
			names = append(names, env.Title(p))
		}
	}
	return names
}

// TestShellSidebarFits: the smallest windows show every item and the status,
// also with 解密中 and NEW, in Chinese and English.
func TestShellSidebarFits(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		for _, win := range []struct {
			name string
			h    int
			bar  float32
		}{{"mac", MinHeight, 52}, {"windows", 600, 0}, {"windows with a title bar", 600, 32}} {
			for _, full := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s %s full=%v", lang, win.name, full), func(t *testing.T) {
					i18n.SetLang(i18n.ZH)
					api, s, tt := newSketch(t)
					set := api.Settings()
					set.Language = lang
					if err := api.SaveSettings(set); err != nil {
						t.Fatal(err)
					}
					i18n.SetLang(lang)
					if win.bar > 0 {
						tt.SetTitleBar(ui.TitleBar{Height: win.bar})
					}
					tt.SetSize(MinWidth, win.h)
					if full {
						decrypting(t, api, s, tt)
						withUpdate(s, &fakeAppUpdate{version: "9.9.9"}, nil).CheckAppUpdate(true, nil)
					}
					tt.Frame()
					if full && !hasExact(tt, "NEW") {
						t.Errorf("no NEW: %q", tt.Texts())
					}
					items := navLinks(t, tt, float32(win.h), navNames()...)
					status, ok := tt.AccessByRole(ui.RoleButton, i18n.T("状态：回到概览"))
					if !ok {
						t.Fatalf("no status: %q", tt.Texts())
					}
					last := items[len(items)-1]
					if r := status.Bounds; r.H < 24 || r.Y < last.Y+last.H || r.Y+r.H > float32(win.h) {
						t.Errorf("the status is at %+v, 设置 at %+v, in a window %d high", r, last, win.h)
					}
				})
			}
		}
	}
}

// TestShellSidebarStatus: the line under the pages says how the connection
// is, in words as well as by the dot's color, and, while the core runs, the mode.
func TestShellSidebarStatus(t *testing.T) {
	api, s, tt := newTest(t)
	sa := &statusAPI{Fake: api}
	s.api = sa
	s.navigate(env.Logs, "")
	check := func(state string, mode bool) {
		t.Helper()
		settlePhone(tt)
		if !hasExact(tt, state) || hasExact(tt, "规则模式") != mode {
			t.Errorf("want %q (mode %v): %q", state, mode, tt.Texts())
		}
	}
	check("已连接", true)
	if err := api.SetSystemProxy(false); err != nil {
		t.Fatal(err)
	}
	check("没有应用走代理", true)
	for _, c := range []struct {
		core       model.CoreState
		err, shown string
		mode       bool
	}{
		{model.CoreStarting, "", "正在连接…", false},
		{model.CoreStopped, "", "未连接", false},
		{model.CoreError, "端口 7890 被占用\nlisten tcp", "端口 7890 被占用", false},
	} {
		sa.core, sa.err = &c.core, c.err
		s.onChange(app.TopicStatus)
		check(c.shown, c.mode)
	}
}

// TestShellSelectedCount: the number of connections is easy to read on the
// selected item too.
func TestShellSelectedCount(t *testing.T) {
	for _, dark := range []bool{false, true} {
		api, s, tt := newTest(t)
		tt.SetDark(dark)
		api.Tick()
		s.navigate(env.Conns, "")
		tt.Frame()
		it, ok := tt.AccessByRole(ui.RoleLink, "连接")
		if !ok || api.Status().Connections == 0 {
			t.Fatalf("no 连接, or no connections: %q", tt.Texts())
		}
		// The number is at the item's end.
		img, r := tt.Image(), it.Bounds
		lum := func(x, y int) float64 {
			cr, cg, cb, _ := img.At(x, y).RGBA()
			f := func(v uint32) float64 {
				c := float64(v) / 0xffff
				if c <= 0.04045 {
					return c / 12.92
				}
				return math.Pow((c+0.055)/1.055, 2.4)
			}
			return 0.2126*f(cr) + 0.7152*f(cg) + 0.0722*f(cb)
		}
		ground := lum(int(r.X+r.W/2), int(r.Y+4))
		best := 1.0
		for y := int(r.Y) + 6; y < int(r.Y+r.H)-6; y++ {
			for x := int(r.X+r.W) - 34; x < int(r.X+r.W)-8; x++ {
				l := lum(x, y)
				best = max(best, (max(l, ground)+0.05)/(min(l, ground)+0.05))
			}
		}
		if best < 4.5 {
			t.Errorf("dark %v: the count's contrast is %.2f", dark, best)
		}
	}
}

// inkAtEdge returns the column on the left or the right edge of r that is not
// of one color, the corners aside, whose curve goes on faintly; -1 for none.
func inkAtEdge(img *image.RGBA, r ui.Rect) int {
	for _, x := range []int{int(math.Ceil(float64(r.X))), int(r.X+r.W) - 1} {
		top := int(r.Y) + 12
		ground := img.RGBAAt(x, top)
		for y := top; y < int(r.Y+r.H)-12; y++ {
			if at := img.RGBAAt(x, y); max(at.G, ground.G)-min(at.G, ground.G) > 20 {
				return x
			}
		}
	}
	return -1
}

// sameInk reports whether a and b show the same in r.
func sameInk(a, b *image.RGBA, r ui.Rect) bool {
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		for x := int(r.X); x < int(r.X+r.W); x++ {
			if a.RGBAAt(x, y) != b.RGBAAt(x, y) {
				return false
			}
		}
	}
	return true
}

// TestSidebarStatusWhole: the longest state, that no app uses the proxy, is
// whole beside or over each mode.
func TestSidebarStatusWhole(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, lang := range i18n.Languages {
		i18n.SetLang(lang)
		api, _, tt := newSketch(t)
		speak(t, api, lang)
		if err := api.SetSystemProxy(false); err != nil {
			t.Fatal(err)
		}
		for _, mode := range []model.Mode{model.ModeRule, model.ModeGlobal, model.ModeDirect} {
			if err := api.SetMode(mode); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			for _, text := range []string{i18n.T("没有应用走代理"), i18n.Tf("%s模式", env.ModeName(mode))} {
				if !tt.HasText(text) {
					t.Errorf("%s: no %q: %q", lang, text, tt.Texts())
				}
			}
			wordsWhole(t, tt)
		}
	}
}

// TestShellNamesWhole: no name of a page, no number of connections and no state
// of the status is cut, on the sidebars and on the rail, also with the text
// enlarged by the system.
func TestShellNamesWhole(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, nav := range []struct {
		name   string
		w, h   int
		status float32 // the usual size of env.TextCaption, on the rail TextMini
	}{{"desktop", MinWidth, 600, 12}, {"tablet", 1180, 820, 13}, {"rail", 744, 1133, 11}} {
		for _, lang := range []string{i18n.ZH, i18n.EN} {
			for _, scale := range []float32{1, 1.25, 1.5, 2} {
				t.Run(fmt.Sprintf("%s %s ×%v", nav.name, lang, scale), func(t *testing.T) {
					i18n.SetLang(i18n.ZH)
					rail, mobile := nav.name == "rail", nav.name != "desktop"
					open := newSketch
					if mobile {
						open = func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester) { return newTabletSketch(t, nav.w, nav.h) }
					}
					api, s, tt := open(t)
					drawn := func() (img *image.RGBA) {
						drawnFull(tt, func() { img = tt.Image() })
						return img
					}
					tt.SetSize(nav.w, nav.h)
					tt.SetPreferences(ui.Preferences{TextScale: scale})
					set := api.Settings()
					set.Language = lang
					if err := api.SaveSettings(set); err != nil {
						t.Fatal(err)
					}
					i18n.SetLang(lang)
					// whole checks that text is inside of box and uncut at size.
					whole := func(text string, size float32, weight int, box ui.Rect) {
						t.Helper()
						r, ok := tt.Find(text)
						if !ok {
							t.Errorf("no %q: %q", text, tt.Texts())
							return
						}
						if r.X < box.X-0.5 || r.X+r.W > box.X+box.W+0.5 {
							t.Errorf("%q at %+v runs out of %+v", text, r, box)
						}
						if need := linesHeight(t, text, size, r.W); r.H < need-0.5 {
							t.Errorf("%q is cut: %+v, needs %v high", text, r, need)
						}
						for _, word := range strings.Fields(text) {
							if lang == i18n.ZH { // breaks anywhere
								break
							}
							if need := lineWidth(t, word, size, weight); r.W < need-0.5 {
								t.Errorf("%q is cut: %+v, needs %v wide", text, r, need)
							}
						}
					}

					s.api = &manyConns{Fake: api, n: 1234}
					// One that runs out of its item has ink on the edge; the chosen
					// one is bold.
					for _, page := range []env.Page{env.Logs, env.Overview, env.Conns} {
						s.navigate(page, "")
						settlePhone(tt)
						img := drawn()
						for _, n := range navNames() {
							it, ok := tt.AccessByRole(ui.RoleLink, n)
							if r := it.Bounds; !ok || r.H < 30 {
								continue // scrolled out: TestTabletRailScrolls
							} else if x := inkAtEdge(img, r); x >= 0 {
								t.Errorf("%q is cut at x %d of %+v", n, x, r)
							}
						}
					}
					if it, _ := tt.AccessByRole(ui.RoleLink, i18n.T("连接")); !rail {
						whole("1234", nav.status, 400, it.Bounds)
						// The chosen one's name is drawn as beside a short number.
						long, n := drawn(), it.Bounds
						number, _ := tt.Find("1234")
						s.api = &manyConns{Fake: api, n: 1}
						s.onChange(app.TopicStatus)
						settlePhone(tt)
						it, _ = tt.AccessByRole(ui.RoleLink, i18n.T("连接"))
						if beside := number.Y < n.Y+n.H/2; beside && !sameInk(long, drawn(), ui.Rect{X: n.X + 4, Y: n.Y, W: number.X - n.X - 5, H: n.H}) {
							t.Errorf("连接 is cut beside 1234 in %+v", n)
						}
					}
					// The rail's texts are of one size: the one asked for, in
					// English as much smaller as the longest name needs.
					status := nav.status * scale
					if rail && lang == i18n.EN {
						r, _ := tt.Find("Rule mode")
						if low, high := linesHeight(t, "Rule mode", nav.status, 1000), linesHeight(t, "Rule mode", status, 1000); r.H < low-0.01 || r.H > high+0.01 {
							t.Errorf("the rail's texts are %v high, usually %v, ×%v %v", r.H, low, scale, high)
						} else {
							status = leastSize(t, "Rule mode", r.H, nav.status, status, 1000)
						}
					}

					sa := &statusAPI{Fake: api}
					s.api = sa
					for _, proxy := range []bool{true, false} {
						if err := api.SetSystemProxy(proxy); err != nil {
							t.Fatal(err)
						}
						for _, core := range []model.CoreState{model.CoreRunning, model.CoreStarting, model.CoreStopped, model.CoreError, model.CoreMissing} {
							sa.core = &core
							s.onChange(app.TopicStatus)
							settlePhone(tt)
							conn := env.ConnStateOf(sa.Status(), mobile)
							text := conn.Label()
							if conn == env.ConnError && !rail {
								text = env.ConnReason(sa.Status())
							}
							bar, _ := tt.AccessByRole(ui.RoleButton, i18n.T("状态：回到概览"))
							mode := ""
							if core == model.CoreRunning && conn != env.ConnError {
								mode = i18n.Tf("%s模式", env.ModeName(sa.Status().Mode))
							}
							// A state is as much smaller too as its longest word needs.
							size := status
							if r, _ := tt.Find(text); !rail && lang == i18n.EN && conn != env.ConnError {
								for _, word := range strings.Fields(text + " " + mode) {
									for size > nav.status && lineWidth(t, word, size, 400) > r.W {
										size = max(nav.status, size-0.25)
									}
								}
							}
							whole(text, size, 400, bar.Bounds)
							if mode != "" {
								whole(mode, size, 400, bar.Bounds)
							}
						}
					}
				})
			}
		}
	}
}
