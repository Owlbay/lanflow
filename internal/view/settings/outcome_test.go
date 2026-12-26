package settings

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// Saving or clearing a credential says nothing: its field and row show it.
func TestCredentialSavedSilently(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	p := New(e)
	p.fbk.token = "test-token"
	p.saveFeedbackToken(nil)
	if !f.FeedbackInfo().TokenSet || len(r.toasts) != 0 {
		t.Fatalf("saved %v, toasts %q", f.FeedbackInfo().TokenSet, r.toasts)
	}
	p.clearFeedbackToken()
	if f.FeedbackInfo().TokenSet || len(r.toasts) != 0 {
		t.Errorf("cleared: set %v, toasts %q", f.FeedbackInfo().TokenSet, r.toasts)
	}
	for _, pw := range []string{"s3cret", ""} {
		p.setDavPassword(pw, nil)
		if f.WebDAVInfo().HasPassword != (pw != "") || len(r.toasts) != 0 {
			t.Errorf("WebDAV password %q: %+v, toasts %q", pw, f.WebDAVInfo(), r.toasts)
		}
	}
}

// What is copied is told by the control itself.
func TestCopyingSaysNothing(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	p := New(e)
	p.tab = tabAgent
	tt := ui.NewTester(p.View, 1000, 900)
	tt.Frame()
	if err := tt.Click("复制命令"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Frame()
	if tt.Clipboard() != MCPCommand(executable()) || len(r.toasts) != 0 {
		t.Errorf("clipboard %q, toasts %q", tt.Clipboard(), r.toasts)
	}

	phone := ui.NewTester(envtest.Themed(env.FormPhone, func(c *ui.Context) { p.phoneOverride(c, "o2") }), 390, 900)
	phone.Frame()
	if err := phone.Click("复制链接"); err != nil {
		t.Fatalf("%v: %q", err, phone.Texts())
	}
	phone.Frame()
	if phone.Clipboard() != "https://example.com/overrides/adblock.yaml" || len(r.toasts) != 0 {
		t.Errorf("clipboard %q, toasts %q", phone.Clipboard(), r.toasts)
	}
}

// On the settings, what an action did shows: no capsule says it again.
func TestDoneUnsaidOnItsPage(t *testing.T) {
	api, r, p, tt := corePage(t, env.FormDesktop, false)
	p.e.Shows = func(page env.Page) bool { return page == env.Settings }
	clickRole(t, tt, ui.RoleButton, "切换…")
	tt.Frame()
	if api.Settings().CoreVersion != waitingCore || len(r.toasts) != 0 {
		t.Errorf("core %q, told %q", api.Settings().CoreVersion, r.toasts)
	}

	f := fake.NewInstant()
	e, told := testEnv(f)
	e.Shows = p.e.Shows
	cache := ui.NewTester(New(e).View, 1000, 1200)
	cache.Frame()
	clickRole(t, cache, ui.RoleButton, "清理缓存")
	cache.Frame()
	if !cache.HasText("内核缓存 128.0 KB · 共 128.0 KB") || len(told.toasts) != 0 {
		t.Errorf("toasts %q, %q", told.toasts, cache.Texts())
	}
}

// What was done is said once the user has gone to another section, which does
// not show it.
func TestDoneSaidInAnotherSection(t *testing.T) {
	for _, moved := range []bool{false, true} {
		e, r := testEnv(fake.NewInstant())
		e.Shows = func(p env.Page) bool { return p == env.Settings }
		var jobs []func()
		e.RunThen = func(job func() error, done func(error)) {
			jobs = append(jobs, func() {
				var err error
				if job != nil {
					err = job()
				}
				if done != nil {
					done(err)
				}
			})
		}
		p := New(e)
		p.tab = tabKernel
		tt := ui.NewTester(p.View, 1000, 2600)
		tt.Frame()
		jobs = nil
		if err := tt.Click("立即更新"); err != nil {
			t.Fatal(err)
		}
		if moved {
			p.tab = tabTheme
			tt.Frame()
		}
		for i := 0; i < len(jobs); i++ {
			jobs[i]()
		}
		if told := len(r.toasts) == 1; told != moved {
			t.Errorf("moved %v: %q", moved, r.toasts)
		}
	}
}

// On a phone a page pushed over the section hides what was done; back from one it
// shows.
func TestDoneSaidUnderPushedPage(t *testing.T) {
	e, r := testEnv(fake.NewInstant())
	e.Shows = func(p env.Page) bool { return p == env.Settings }
	p := New(e)
	say := p.sayAway("done")
	p.pushPage("x", func(*ui.Context) {})
	say()
	if len(r.toasts) != 1 {
		t.Errorf("under a page: %q", r.toasts)
	}
	r.toasts = nil
	here := p.sayAway("done")
	here()
	back := p.sayAway("done")
	p.sub = nil
	back()
	if len(r.toasts) != 0 {
		t.Errorf("on it, or back from it: %q", r.toasts)
	}
}

// nothingToClean has no cache it can clean, as while the core runs.
type nothingToClean struct{ *fake.Fake }

func (nothingToClean) CleanCaches() (int64, error) { return 0, nil }

// 清理缓存 that freed nothing says so: the row stays as it was.
func TestNothingToClean(t *testing.T) {
	e, r := testEnv(fake.NewInstant())
	e.API = nothingToClean{fake.NewInstant()}
	e.Shows = func(p env.Page) bool { return p == env.Settings }
	tt := ui.NewTester(New(e).View, 1000, 1200)
	tt.Frame()
	clickRole(t, tt, ui.RoleButton, "清理缓存")
	tt.Frame()
	if len(r.toasts) != 1 || r.toasts[0] != "没有可清理的缓存" {
		t.Errorf("%q", r.toasts)
	}
}

// nothingWorks fails whatever the settings ask of the service.
type nothingWorks struct{ *fake.Fake }

var errNothing = errors.New("exit status 1")

func (nothingWorks) UpdateSettings(_, _ model.Settings) error  { return errNothing }
func (nothingWorks) ApplyDNS(model.DNSSettings) error          { return errNothing }
func (nothingWorks) ApplySniffer(model.SnifferSettings) error  { return errNothing }
func (nothingWorks) DownloadCore(string) error                 { return errNothing }
func (nothingWorks) SetWebDAVPassword(string) error            { return errNothing }
func (nothingWorks) TestWebDAV() error                         { return errNothing }
func (nothingWorks) BackupNow() error                          { return errNothing }
func (nothingWorks) DeleteBackup(string) error                 { return errNothing }
func (nothingWorks) MoveOverrideEntry(string, int) error       { return errNothing }
func (nothingWorks) UpdateOverrideEntry(string) error          { return errNothing }
func (nothingWorks) EditSubscription(model.Subscription) error { return errNothing }
func (nothingWorks) SetSyncPassphrase(string) error            { return errNothing }
func (nothingWorks) UnlockSync(string) error                   { return errNothing }
func (nothingWorks) SaveOverrideEntry(o model.Override) (model.Override, error) {
	return o, errNothing
}

// A card says which of them failed, and has the error's text behind 查看详情.
func TestFailureTitles(t *testing.T) {
	first := func(p *Page) model.Override { return p.e.API.Overrides().List[0] }
	name := first(New(func() *env.Env { e, _ := testEnv(fake.NewInstant()); return e }())).Name
	pass := func(mode passMode) func(p *Page) {
		return func(p *Page) { // the dialog closed meanwhile
			p.openPassDialog(mode)
			d := p.sync.pass
			d.pass, d.confirm = "long enough one", "long enough one"
			p.e.RunThen = func(job func() error, done func(error)) {
				if job == nil {
					done(nil)
					return
				}
				err := job()
				d.open = false
				done(err)
			}
			p.submitPass()
		}
	}
	for title, do := range map[string]func(p *Page){
		"设置的更改没有完成":             func(p *Page) { p.save(p.current(), "", nil) },
		"高级设置的更改没有完成":           func(p *Page) { p.adv = advFormFrom(p.current().Advanced); p.applyAdvanced() },
		"DNS 设置没有生效":            (*Page).applyDNS,
		"嗅探设置没有生效":              (*Page).applySniffer,
		"内核安装没有完成":              func(p *Page) { p.updateCore("") },
		"内核没有更新":                func(p *Page) { p.updateCore("v1.19.34") },
		"密码没有保存":                func(p *Page) { p.setDavPassword("s3cret", nil) },
		"密码没有清除":                func(p *Page) { p.setDavPassword("", nil) },
		"WebDAV 连接失败":           (*Page).davTest,
		"覆写顺序没有生效":              func(p *Page) { p.moveOverride(first(p).ID, 1) },
		"「" + name + "」的更新没有生效": func(p *Page) { p.updateOverride(first(p)) },
		"「" + name + "」的修改没有生效": func(p *Page) { p.saveEntry(first(p)) },
		"「新的」没有生效":              func(p *Page) { p.saveEntry(model.Override{Name: "新的"}) },
		"覆写选择没有生效":              func(p *Page) { p.saveSelection("s1", []string{first(p).ID}) },
		"口令加密没有完成":              pass(passSet),
		"同步口令的修改没有完成":           pass(passChange),
		"解锁没有完成":                pass(passUnlock),
	} {
		f := fake.NewInstant()
		e, _ := testEnv(f)
		e.API = nothingWorks{f}
		var said []env.Note
		e.Notify = func(n env.Note) { said = append(said, n) }
		p := New(e)
		tt := ui.NewTester(p.View, 1000, 900)
		tt.Frame()
		do(p)
		if len(said) != 1 || said[0].Title != title || said[0].Detail != "" || said[0].Raw != errNothing.Error() {
			t.Errorf("%s: %+v", title, said)
		}
	}
}

// A file that could not be read is not said to have been imported to no effect.
func TestOverrideFileUnread(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	var said []env.Note
	e.Notify = func(n env.Note) { said = append(said, n) }
	n := len(e.API.OverrideList())
	New(e).addOverrideFile(filepath.Join(t.TempDir(), "gone.yaml"))
	if len(said) != 1 || said[0].Title != "文件没有导入" || len(e.API.OverrideList()) != n {
		t.Errorf("%+v", said)
	}
}

// noList has backups it cannot list.
type noList struct{ *fake.Fake }

func (noList) BackupNow() error                           { return nil }
func (noList) ListBackups() ([]model.WebDAVBackup, error) { return nil, errNothing }

// A backup that was made, or deleted, is not said to have failed for the list
// that could not be read after it.
func TestBackupOrItsList(t *testing.T) {
	for _, x := range []struct {
		kind, failed, want string
		api                func(f *fake.Fake) app.API
	}{
		{"backup", "备份没有完成", "备份没有完成", func(f *fake.Fake) app.API { return nothingWorks{f} }},
		{"backup", "备份没有完成", "没能读取服务器上的备份", func(f *fake.Fake) app.API { return noList{f} }},
		{"list", "", "没能读取服务器上的备份", func(f *fake.Fake) app.API { return noList{f} }},
	} {
		f := fake.NewInstant()
		e, _ := testEnv(f)
		e.API = x.api(f)
		var said []env.Note
		e.Notify = func(n env.Note) { said = append(said, n) }
		p := New(e)
		var first func() error
		if x.failed != "" {
			first = e.API.BackupNow
		}
		p.davListJob(x.kind, x.failed, first, "已备份到 WebDAV")
		if len(said) != 1 || said[0].Title != x.want || p.f2.davErr != errNothing.Error() {
			t.Errorf("%s: %+v, on the page %q", x.want, said, p.f2.davErr)
		}
	}
}

// failedBefore has an automatic backup that failed.
type failedBefore struct{ *fake.Fake }

func (f failedBefore) WebDAVInfo() model.WebDAVInfo {
	info := f.Fake.WebDAVInfo()
	info.LastError = "exit status 1"
	return info
}

// A backup is said to be made where the page goes on about the automatic one
// that failed before it.
func TestBackupAfterFailedOne(t *testing.T) {
	f := fake.NewInstant()
	old := f.Settings()
	set := old
	set.WebDAV.URL = "https://dav.example.com"
	if err := f.UpdateSettings(old, set); err != nil {
		t.Fatal(err)
	}
	for ok, api := range map[string]app.API{"": f, "已备份到 WebDAV": failedBefore{f}} {
		e, r := testEnv(f)
		e.API = api
		p := New(e)
		p.davListJob("backup", "备份没有完成", api.BackupNow, "已备份到 WebDAV")
		if got := strings.Join(r.toasts, "|"); got != ok {
			t.Errorf("said %q, want %q", got, ok)
		}
	}
}

// someFail applies the data bundle but for two items.
type someFail struct{ *fake.Fake }

func (someFail) DataBundleApply(string, map[string]string) (model.DataApplyResult, error) {
	return model.DataApplyResult{Applied: 3, Errors: []string{"A: exit status 1", "B: exit status 1"}}, nil
}

// What of the data was not applied is one card, which counts what was; a plan
// that is out of date has applied nothing.
func TestDataNotApplied(t *testing.T) {
	apply := func(a app.API) env.Note {
		t.Helper()
		e, _ := testEnv(fake.NewInstant())
		e.API = a
		var said []env.Note
		e.Notify = func(n env.Note) { said = append(said, n) }
		New(e).applyDataPlan(newDataPlanDialog(model.DataPlan{}, false))
		if len(said) != 1 {
			t.Fatalf("%+v", said)
		}
		return said[0]
	}
	if n := apply(someFail{fake.NewInstant()}); n.Title != "有数据没有应用" || !strings.Contains(n.Detail, "3") || n.Raw != "A: exit status 1\nB: exit status 1" {
		t.Errorf("%+v", n)
	}
	f := fake.NewInstant()
	f.DataBundle().ApplyErr = app.ErrDataPlanStale
	if n := apply(f); n.Title != "更改没有应用" || n.Detail != app.ErrDataPlanStale.Error() || n.Raw != "" {
		t.Errorf("%+v", n)
	}
}

// 同步 that had nothing to do always says so, for its row does not; what was
// written or loaded shows there.
func TestNothingToSyncSaid(t *testing.T) {
	for dir, want := range map[string][]string{model.SyncDirBoth: {"本地配置与同步文件已一致"}, model.SyncDirPush: nil, model.SyncDirPull: nil} {
		e, r := testEnv(fake.NewInstant())
		e.Shows = func(p env.Page) bool { return p == env.Settings }
		New(e).syncNow(dir)
		if !slices.Equal(r.toasts, want) {
			t.Errorf("%s: %q", dir, r.toasts)
		}
	}
}
