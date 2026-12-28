package view

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
	"lanflow/internal/view/settings"
)

// fakeAppUpdater is the app updater of the shell's tests: it finds up (nil:
// up to date), or fails with err.
type fakeAppUpdater struct {
	up  *fakeAppUpdate
	err error
}

func (u *fakeAppUpdater) Enabled() bool { return true }
func (u *fakeAppUpdater) Check(context.Context) (settings.Update, error) {
	if u.err != nil {
		return nil, u.err
	}
	if u.up == nil {
		return nil, nil
	}
	return u.up, nil
}

// fakeAppUpdate is a found version; Install reports half of the download,
// waits for hold to close when it is set, then reports the rest.
type fakeAppUpdate struct {
	version, notes string
	hold           chan struct{}

	mu       sync.Mutex
	installs int
}

func (u *fakeAppUpdate) Version() string { return u.version }
func (u *fakeAppUpdate) Notes() string   { return u.notes }
func (u *fakeAppUpdate) Install(_ context.Context, progress func(done, total int64)) error {
	u.mu.Lock()
	u.installs++
	u.mu.Unlock()
	progress(50, 100)
	if u.hold != nil {
		<-u.hold
	}
	progress(100, 100)
	return nil
}

func (u *fakeAppUpdate) installCount() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.installs
}

// withUpdate gives s's settings page an updater that finds up, and
// relaunch counting the restarts; it returns the page.
func withUpdate(s *Shell, up *fakeAppUpdate, relaunch func()) *settings.Page {
	page := s.getPage(env.Settings).(*settings.Page)
	page.SetUpdater(&fakeAppUpdater{up: up}, relaunch)
	return page
}

// TestUpdateBadgeAndDialog: once the settings page found a newer version
// the sidebar shows a NEW badge that takes clicks inside the title bar's
// drag strip; it opens the notes dialog, whose 稍后 keeps the badge and
// whose 下载并重启 downloads, showing the progress, then 重新启动.
func TestUpdateBadgeAndDialog(t *testing.T) {
	_, s, tt := newSketch(t)
	bar := ui.TitleBar{Height: 28, Left: 78, Bottom: 22}
	tt.SetTitleBar(bar)
	var opened []string
	s.openURL = func(u string) { opened = append(opened, u) }
	tt.Frame()
	if tt.HasText("NEW") {
		t.Fatal("NEW before any check")
	}

	up := &fakeAppUpdate{version: "0.2.0", notes: "### 新增功能\n\n- 侧栏顶部显示新版本标记\n\n![截图](https://example.com/a.png)\n\n[发布页](https://example.com/notes)"}
	var relaunched atomic.Int32
	page := withUpdate(s, up, func() { relaunched.Add(1) })
	tt.Frame()
	if tt.HasText("NEW") {
		t.Fatal("NEW before a version was found")
	}
	page.CheckAppUpdate(true, nil)
	tt.Frame()
	tip := i18n.Tf("Lanflow 有新版本 %s，点击查看更新内容", "0.2.0")
	if _, ok := tt.AccessByRole(ui.RoleButton, tip); !ok {
		t.Fatalf("no NEW button labeled %q: %q", tip, tt.Texts())
	}
	// It sits in the drag strip at the top of the sidebar, level with the
	// window controls, and still takes the click.
	r, ok := tt.Find("NEW")
	if !ok || r.Y+r.H > bar.Height || r.X+r.W > SidebarWidth || r.X < bar.Left {
		t.Fatalf("NEW at %+v, want in the strip's top %v pt right of the controls", r, bar.Height)
	}
	click(t, tt, "NEW")
	tt.Frame()
	for _, want := range []string{"新版本 0.2.0", "侧栏顶部显示新版本标记", "在浏览器中查看全部更新", "稍后", "下载并重启"} {
		if !tt.HasText(want) || !hasExact(tt, "新版本 0.2.0") {
			t.Fatalf("dialog lacks %q: %q", want, tt.Texts())
		}
	}
	if !tt.HasText(i18n.Tf("当前为 %s", currentAppVersion())) {
		t.Fatalf("dialog lacks the running version: %q", tt.Texts())
	}

	// Images are not loaded: their descriptions show. Links open in the
	// system's browser.
	if !tt.HasText("截图") {
		t.Fatalf("no image description: %q", tt.Texts())
	}
	link, ok := tt.AccessByRole(ui.RoleLink, "发布页")
	if !ok {
		t.Fatalf("no link in the notes: %q", tt.Texts())
	}
	tt.ClickAt(link.Bounds.X+link.Bounds.W/2, link.Bounds.Y+link.Bounds.H/2)
	tt.Frame()
	if len(opened) != 1 || opened[0] != "https://example.com/notes" {
		t.Fatalf("link opened %q", opened)
	}
	opened = nil
	click(t, tt, "在浏览器中查看全部更新")
	tt.Frame()
	if len(opened) != 1 || opened[0] != "https://github.com/Owlbay/lanflow/releases/tag/v0.2.0" {
		t.Fatalf("release page opened %q", opened)
	}
	if !hasExact(tt, "新版本 0.2.0") {
		t.Fatal("在浏览器中查看全部更新 closed the dialog")
	}

	click(t, tt, "稍后")
	tt.Frame()
	if hasExact(tt, "新版本 0.2.0") || s.updOpen {
		t.Fatalf("稍后 left the dialog open: open %v %q", s.updOpen, tt.Texts())
	}
	if !tt.HasText("NEW") {
		t.Fatal("稍后 took the badge away")
	}

	// 下载并重启 downloads in the dialog: the progress shows while it
	// runs (asynchronously here, as in the app), then 重新启动.
	s.opts.Sync = false
	up.hold = make(chan struct{})
	click(t, tt, "NEW")
	tt.Frame()
	click(t, tt, "下载并重启")
	waitUpdate(t, page, func(i settings.UpdateInfo) bool { return i.Installing && i.Done == 50 })
	tt.Frame()
	if up.installCount() != 1 {
		t.Fatalf("Install called %d times", up.installCount())
	}
	if !tt.HasText(i18n.Tf("正在下载 %d%%", 50)) || tt.HasText("下载并重启") || !s.updOpen {
		t.Fatalf("no progress in the dialog: %q", tt.Texts())
	}
	close(up.hold)
	waitUpdate(t, page, func(i settings.UpdateInfo) bool { return i.Installed })
	// The download restarts the app by itself once done (the relaunch of
	// this test does not end it): 重新启动 is left to do it again.
	for deadline := time.Now().Add(5 * time.Second); relaunched.Load() != 1; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("relaunched %d times after the download", relaunched.Load())
		}
	}
	tt.Frame()
	click(t, tt, "重新启动")
	if n := relaunched.Load(); n != 2 {
		t.Fatalf("重新启动: relaunched %d times", n)
	}
}

// TestUpdateBadgeNoTitleBar: without a drawn title bar the strip is a
// 10 pt gap; NEW takes a line of its own above the search field.
func TestUpdateBadgeNoTitleBar(t *testing.T) {
	_, s, tt := newSketch(t)
	page := withUpdate(s, &fakeAppUpdate{version: "0.2.0"}, nil)
	page.CheckAppUpdate(true, nil)
	tt.Frame()
	r, ok := tt.Find("NEW")
	search, ok2 := tt.Find("搜索")
	if !ok || !ok2 || r.Y+r.H > search.Y {
		t.Fatalf("NEW at %+v, search at %+v", r, search)
	}
	click(t, tt, "NEW")
	tt.Frame()
	// without release notes the dialog says there are none
	if !tt.HasText("没有更新说明") {
		t.Fatalf("no empty-notes text: %q", tt.Texts())
	}
}

// hasExact reports whether the last frame shows exactly s: the dialog's
// title, apart from the NEW badge's label that contains it.
func hasExact(tt *ui.Tester, s string) bool {
	return slices.Contains(tt.Texts(), s)
}

// waitUpdate waits until the page's update state satisfies ok.
func waitUpdate(t *testing.T, page *settings.Page, ok func(settings.UpdateInfo) bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok(page.UpdateInfo()) {
		if time.Now().After(deadline) {
			t.Fatalf("update state %+v", page.UpdateInfo())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestUpdateBadgePhone: 更多's tab reads NEW once a newer version was
// found, and has a dot while HTTPS decryption runs, a safety notice first.
func TestUpdateBadgePhone(t *testing.T) {
	api, s, tt := newPhoneTest(t)
	if err := api.SetCapture(false); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	badge := func() string { return s.phoneButtons()[len(phoneTabs)-1].Badge }
	if b := badge(); b != "" {
		t.Fatalf("badge %q before a check", b)
	}
	page := withUpdate(s, &fakeAppUpdate{version: "0.2.0", notes: "- 修复"}, nil)
	page.CheckAppUpdate(true, nil)
	tt.Frame()
	if b := badge(); b != "NEW" || !tt.HasText("NEW") {
		t.Fatalf("badge %q: %q", b, tt.Texts())
	}
	if err := api.SetCapture(true); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if more := s.phoneButtons()[len(phoneTabs)-1]; more.Badge != "" || more.Dot != dotDecrypting || tt.HasText("NEW") {
		t.Fatalf("%+v while decrypting: %q", more, tt.Texts())
	}
	// 设置 › 关于's 查看更新内容 opens the dialog; on a phone its main
	// button is 下载并安装.
	s.showUpdateNotes()
	tt.Frame()
	if !hasExact(tt, "新版本 0.2.0") || !tt.HasText("下载并安装") {
		t.Fatalf("phone dialog: %q", tt.Texts())
	}
}

// TestUpdateCheckDueFound: a newer version found by an earlier check makes
// every launch check until it is installed; an older stamp file of one
// line reads as before. A check that finds no newer version, at launch or
// manual, drops the found line; a failed one keeps it.
func TestUpdateCheckDueFound(t *testing.T) {
	_, s, _ := newTest(t)
	cur := "0.1.37"
	old := currentAppVersion
	currentAppVersion = func() string { return cur }
	t.Cleanup(func() { currentAppVersion = old })
	s.updateStamp = filepath.Join(t.TempDir(), "update-check")
	now := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	read := func() string {
		data, err := os.ReadFile(s.updateStamp)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	// The old format: the time alone.
	if err := os.WriteFile(s.updateStamp, []byte(now.Format(time.RFC3339)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if s.updateCheckDue(now.Add(time.Hour)) {
		t.Fatal("a one-line stamp an hour old must not check")
	}
	if !s.updateCheckDue(now.Add(25 * time.Hour)) {
		t.Fatal("a one-line stamp a day old must check")
	}

	// A check found 0.1.38: within the day, the next launch checks again,
	// and the found line is kept with the new time.
	s.recordUpdateFound("0.1.38")
	if got := read(); got != now.Add(25*time.Hour).Format(time.RFC3339)+"\nfound 0.1.38\n" {
		t.Fatalf("stamp after found: %q", got)
	}
	if !s.updateCheckDue(now.Add(26 * time.Hour)) {
		t.Fatal("a found version newer than the running one must check within the day")
	}
	if got := read(); got != now.Add(26*time.Hour).Format(time.RFC3339)+"\nfound 0.1.38\n" {
		t.Fatalf("stamp after the check: %q", got)
	}
	// Installed: the found version is no longer newer.
	cur = "0.1.38"
	if s.updateCheckDue(now.Add(27 * time.Hour)) {
		t.Fatal("the found version is installed: no check within the day")
	}
	cur = "v0.1.39-rc.1"
	if s.updateCheckDue(now.Add(27 * time.Hour)) {
		t.Fatal("an older found version must not check")
	}

	// The launch check with 0.1.38 recorded and 0.1.37 running: offline,
	// the record stays; up to date (the release was withdrawn), it goes.
	cur = "0.1.37"
	stamp := now.Format(time.RFC3339) + "\nfound 0.1.38\n"
	if err := os.WriteFile(s.updateStamp, []byte(stamp), 0o600); err != nil {
		t.Fatal(err)
	}
	fu := &fakeAppUpdater{err: errors.New("offline")}
	page := s.getPage(env.Settings).(*settings.Page)
	page.SetUpdater(fu, nil)
	s.CheckUpdatesAtLaunch()
	if got := read(); !strings.HasSuffix(got, "\nfound 0.1.38\n") {
		t.Fatalf("a failed check must keep the found line: %q", got)
	}
	fu.err = nil
	s.CheckUpdatesAtLaunch()
	if got := read(); strings.Contains(got, "found") || !strings.HasSuffix(got, "\n") || strings.Count(got, "\n") != 1 {
		t.Fatalf("an up-to-date check must drop the found line: %q", got)
	} else if _, err := time.Parse(time.RFC3339, strings.TrimSpace(got)); err != nil {
		t.Fatalf("the time line is lost: %q", got)
	}

	// A manual check (检查更新 in 关于) counts the same way.
	if err := os.WriteFile(s.updateStamp, []byte(stamp), 0o600); err != nil {
		t.Fatal(err)
	}
	fu.err = errors.New("offline")
	page.CheckAppUpdate(false, nil)
	if got := read(); got != stamp {
		t.Fatalf("a failed manual check must keep the stamp: %q", got)
	}
	fu.err = nil
	page.CheckAppUpdate(false, nil)
	if got := read(); got != now.Format(time.RFC3339)+"\n" {
		t.Fatalf("an up-to-date manual check must keep only the time: %q", got)
	}
}

// TestUpdateUpToDateManual: a settings page created by getPage (the user
// opened 设置, no launch check ran) drops the found line when its manual
// 检查更新 finds no newer version, and keeps it when the check fails.
func TestUpdateUpToDateManual(t *testing.T) {
	_, s, _ := newTest(t)
	s.updateStamp = filepath.Join(t.TempDir(), "update-check")
	now := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	stamp := now.Format(time.RFC3339) + "\nfound 0.1.38\n"
	if err := os.WriteFile(s.updateStamp, []byte(stamp), 0o600); err != nil {
		t.Fatal(err)
	}
	fu := &fakeAppUpdater{err: errors.New("offline")}
	page := s.getPage(env.Settings).(*settings.Page)
	page.SetUpdater(fu, nil)
	page.CheckAppUpdate(false, nil)
	if data, _ := os.ReadFile(s.updateStamp); string(data) != stamp {
		t.Fatalf("a failed manual check must keep the stamp: %q", data)
	}
	fu.err = nil
	page.CheckAppUpdate(false, nil)
	if data, _ := os.ReadFile(s.updateStamp); string(data) != now.Format(time.RFC3339)+"\n" {
		t.Fatalf("已是最新 must drop the found line: %q", data)
	}
}

// TestUpdateStampConcurrent: the launch check's updateCheckDue on the UI
// thread and the check's callbacks on its goroutine do not interleave
// their read-modify-writes of the stamp file (run with -race).
func TestUpdateStampConcurrent(t *testing.T) {
	_, s, _ := newTest(t)
	old := currentAppVersion
	currentAppVersion = func() string { return "0.1.37" }
	t.Cleanup(func() { currentAppVersion = old })
	s.updateStamp = filepath.Join(t.TempDir(), "update-check")
	now := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	s.writeUpdateStamp(now, "")
	var wg sync.WaitGroup
	for i := range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range 50 {
				switch i {
				case 0:
					s.updateCheckDue(now.Add(time.Duration(j) * time.Minute))
				case 1:
					s.recordUpdateFound("0.1.38")
				default:
					s.forgetUpdateFound()
				}
			}
		}()
	}
	wg.Wait()
	updateStampMu.Lock()
	last, _ := s.readUpdateStamp()
	updateStampMu.Unlock()
	if last.IsZero() {
		data, _ := os.ReadFile(s.updateStamp)
		t.Fatalf("the time line was lost: %q", data)
	}
}

func TestVersionNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"0.1.38", "0.1.37", true},
		{"v0.1.38", "0.1.37", true},
		{"0.1.37", "0.1.37", false},
		{"0.1.37", "0.1.38", false},
		{"0.2.0", "0.1.99", true},
		{"0.1.10", "0.1.9", true},
		{"0.2.0", "0.2.0-rc.1", true},
		{"0.2.0-rc.1", "0.2.0", false},
		{"", "0.1.0", false},
	} {
		if got := versionNewer(c.a, c.b); got != c.want {
			t.Errorf("versionNewer(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

// TestUpdateToastOpensDialog: the launch check's toast offers
// 查看更新内容, which opens the dialog, and the stamp records the version.
func TestUpdateToastOpensDialog(t *testing.T) {
	api, s, tt := newSketch(t)
	s.updateStamp = filepath.Join(t.TempDir(), "update-check")
	withUpdate(s, &fakeAppUpdate{version: "0.2.0", notes: "- 新增"}, nil)
	s.CheckUpdatesAtLaunch()
	tt.Frame()
	if !tt.HasText("Lanflow 有新版本 0.2.0") {
		t.Fatalf("toast: %q", tt.Texts())
	}
	if tt.HasText("前往设置") {
		t.Fatal("the toast still offers 前往设置")
	}
	if m := api.Messages().Recent; len(m) != 1 || m[0].Title != "Lanflow 有新版本 0.2.0" {
		t.Fatalf("not in 消息: %+v", m)
	}
	click(t, tt, "查看更新内容")
	tt.Frame()
	if !hasExact(tt, "新版本 0.2.0") || !s.updOpen {
		t.Fatalf("dialog not opened from the toast: %q", tt.Texts())
	}
	if s.Page() == env.Settings {
		t.Fatal("the toast went to the settings")
	}
	data, err := os.ReadFile(s.updateStamp)
	if err != nil || !strings.HasSuffix(string(data), "\nfound 0.2.0\n") {
		t.Fatalf("stamp %q (%v)", data, err)
	}
}
