package settings

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// failing is the fake whose servers answer with err.
type failing struct {
	*fake.Fake
	err error
}

func (f *failing) TestWebDAV() error { return f.err }

func (f *failing) SaveOverrideEntry(o model.Override) (model.Override, error) {
	if f.err != nil {
		return o, f.err
	}
	return f.Fake.SaveOverrideEntry(o)
}

// settle lets a layer of a dialog arrive: it takes no click before.
func settle(tt *ui.Tester) {
	tt.Frame()
	envtest.Pass(tt, time.Second)
}

func button(t *testing.T, tt *ui.Tester, name string) ui.AccessInfo {
	t.Helper()
	b, ok := tt.AccessByRole(ui.RoleButton, name)
	if !ok {
		t.Fatalf("no button %q: %q", name, tt.Texts())
	}
	return b
}

// syncChoicePage is the settings with the question of which side to keep, as
// turning the sync on or a manual one asks it.
func syncChoicePage(t *testing.T, form env.Form, manual bool) (*fake.Fake, *Page, *ui.Tester) {
	t.Helper()
	f := fake.NewInstant()
	f.Sync().NeedChoice = true
	if manual {
		f.Sync().Status = &model.ConfigSyncStatus{Mode: model.SyncFolder, Dir: "/d", Path: "/d/lanflow.yaml", State: model.SyncStateOK}
	}
	e, _ := testEnv(f)
	w := 1000
	if form == env.FormPhone {
		e.Phone, w = true, 390
		e.SetForm(form)
	}
	p := New(e)
	p.tab = tabSync
	tt := envtest.NewSketchTester(t, p.View, w, 1400)
	if manual {
		p.syncNow(model.SyncDirBoth)
	} else {
		p.setSync(model.SyncFolder, "/d", "")
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText("同步文件夹中已有配置") {
		t.Fatalf("not asked: %q", tt.Texts())
	}
	return f, p, tt
}

// TestSyncChoiceNeedsOne: 继续 waits for a side to be chosen, which alone does
// nothing; each goes on as the sync that asked does, and leaving it leaves the
// file and this device as they were.
func TestSyncChoiceNeedsOne(t *testing.T) {
	calls := func(f *fake.Fake) string {
		return strings.Join(slices.Concat(f.Sync().Choices, f.Sync().Calls), "|")
	}
	for _, form := range []struct {
		name  string
		form  env.Form
		leave string
	}{{"desktop", env.FormDesktop, "取消"}, {"phone", env.FormPhone, ""}} {
		for _, c := range []struct {
			name, pick, want string
			manual           bool
		}{
			{"on, the file", "使用文件中的配置", "|file", false},
			{"on, this device", "用本机配置覆盖文件", "|local", false},
			{"manual, the file", "使用文件中的配置", "sync:|sync:pull", true},
			{"manual, this device", "用本机配置覆盖文件", "sync:|sync:push", true},
			{"on, wrong one, left", "用本机配置覆盖文件", "", false},
			{"manual, wrong one, left", "用本机配置覆盖文件", "sync:", true},
		} {
			t.Run(form.name+"/"+c.name, func(t *testing.T) {
				f, p, tt := syncChoicePage(t, form.form, c.manual)
				asked, before := calls(f), f.Settings()
				if !button(t, tt, "继续").Disabled {
					t.Fatal("继续 can be pressed with nothing chosen")
				}
				clickRole(t, tt, ui.RoleButton, "继续")
				tt.Frame()
				if calls(f) != asked || !tt.HasText("使用文件中的配置") {
					t.Fatalf("went on with nothing chosen: %q", calls(f))
				}
				// The other one first: the last chosen counts.
				for _, side := range []string{"使用文件中的配置", "用本机配置覆盖文件", c.pick} {
					clickRole(t, tt, ui.RoleRadio, side)
					tt.Frame()
				}
				if calls(f) != asked || button(t, tt, "继续").Disabled {
					t.Fatalf("chosen: calls %q", calls(f))
				}
				if strings.HasSuffix(c.name, "left") {
					if form.leave != "" {
						clickRole(t, tt, ui.RoleButton, form.leave)
					} else {
						p.PhonePop()
					}
					settle(tt)
					if calls(f) != asked || f.Settings().Sync != before.Sync || tt.HasText("使用文件中的配置") {
						t.Fatalf("left: calls %q, sync %+v, %q", calls(f), f.Settings().Sync, tt.Texts())
					}
					return
				}
				clickRole(t, tt, ui.RoleButton, "继续")
				settle(tt)
				got := calls(f)
				if got != c.want {
					t.Fatalf("calls %q, want %q", got, c.want)
				}
				if tt.HasText("使用文件中的配置") {
					t.Fatal("still asked")
				}
			})
		}
	}
}

// TestSyncChoicePreview: 预览差异 is the dialog's next layer, and going back
// keeps what was chosen.
func TestSyncChoicePreview(t *testing.T) {
	f, _, tt := syncChoicePage(t, env.FormDesktop, false)
	clickRole(t, tt, ui.RoleRadio, "用本机配置覆盖文件")
	tt.Frame()
	clickRole(t, tt, ui.RoleButton, "预览差异")
	waitForFrame(t, tt, "the diff", func() bool { return tt.HasText("没有差异") })
	if !tt.HasText("配置差异") || tt.HasText("继续") {
		t.Fatalf("the layer: %q", tt.Texts())
	}
	settle(tt)
	clickRole(t, tt, ui.RoleButton, "返回")
	settle(tt)
	if r, ok := tt.AccessByRole(ui.RoleRadio, "用本机配置覆盖文件"); !ok || !r.Checked || button(t, tt, "继续").Disabled {
		t.Fatalf("back: %+v (%v)", r, ok)
	}
	if len(f.Sync().Choices) != 1 {
		t.Fatalf("applied: %q", f.Sync().Choices)
	}
}

// TestSyncBannerButtons: a banner has two buttons at most, the main one last,
// and what it had more of is under it.
func TestSyncBannerButtons(t *testing.T) {
	f := fake.NewInstant()
	f.Sync().Status = &model.ConfigSyncStatus{Mode: model.SyncFolder, AutoSync: true, Dir: "/d", Path: "/d/lanflow.yaml",
		State: model.SyncStatePending, Pending: &model.SyncPending{Reason: model.SyncUnverifiedUnsigned, Hash: "h", Detail: "d"}, Conflicts: []string{"lanflow 2.yaml"}}
	e, r := testEnv(f)
	p := New(e)
	p.tab = tabSync
	tt := envtest.NewSketchTester(t, p.View, 1000, 1600)
	settle(tt)
	for _, name := range []string{"查看差异", "加载", "用本机配置覆盖文件", "预览差异", "保留当前文件", "保留此副本"} {
		if b := button(t, tt, name); b.Disabled {
			t.Errorf("%s is off", name)
		}
	}
	for _, c := range [][3]string{{"查看差异", "加载", "用本机配置覆盖文件"}, {"保留当前文件", "保留此副本", "预览差异"}} {
		first, second, more := button(t, tt, c[0]).Bounds, button(t, tt, c[1]).Bounds, button(t, tt, c[2]).Bounds
		if first.X >= second.X || first.Y != second.Y || more.Y < first.Y+first.H {
			t.Errorf("%q: at %+v, %+v and %+v", c, first, second, more)
		}
	}
	clickRole(t, tt, ui.RoleButton, "保留当前文件")
	tt.Frame()
	if len(r.confirms) != 1 || !slices.Equal(f.Sync().Resolved, []string{"lanflow 2.yaml:file"}) {
		t.Fatalf("confirms %q, resolved %q", r.confirms, f.Sync().Resolved)
	}
}

// TestBackupDialogErrors: what is wrong with the address is on its row, what
// the test came to on 测试连接, and × keeps what was typed.
func TestBackupDialogErrors(t *testing.T) {
	f := fake.NewInstant()
	set := f.Settings()
	set.WebDAV = model.WebDAVSettings{URL: "https://dav.example.com/", User: "alice", Dir: "lanflow", Keep: 5}
	if err := f.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	e, r := testEnv(f)
	e.API = &failing{Fake: f, err: errors.New("401 Unauthorized")}
	p := New(e)
	p.tab = tabSync
	tt := envtest.NewSketchTester(t, p.View, 1000, 1600)
	clickRole(t, tt, ui.RoleButton, "配置…")
	settle(tt)
	clickRole(t, tt, ui.RoleButton, "测试连接")
	waitForFrame(t, tt, "the result", func() bool { return strings.Contains(strings.Join(tt.Texts(), "\n"), "401 Unauthorized") })
	if len(r.toasts) != 0 {
		t.Fatalf("toasts %q beside the row", r.toasts)
	}
	clickRole(t, tt, ui.RoleTextField, "用户名")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("bob")
	clickRole(t, tt, ui.RoleButton, "关闭")
	settle(tt)
	if u := f.Settings().WebDAV.User; u != "bob" || p.f2.davOpen {
		t.Fatalf("closed with %q, open %v", u, p.f2.davOpen)
	}
}

// TestPassphraseErrorRows: a passphrase too short is the first row's error,
// two that differ the second's.
func TestPassphraseErrorRows(t *testing.T) {
	_, p, tt := dataTestPage(t)
	clickRole(t, tt, ui.RoleButton, "导出 .lanflow…")
	tt.Frame()
	x := p.sync.data.export
	for _, c := range []struct {
		pass, confirm, err string
		again              bool
	}{
		{"short", "short", "导出口令至少需要 8 个字符", false},
		{"long enough one", "long enough two", "两次输入的口令不一致。", true},
	} {
		x.pass, x.confirm = c.pass, c.confirm
		tt.Frame()
		clickRole(t, tt, ui.RoleButton, "导出…")
		tt.Frame()
		if !tt.HasText(c.err) || x.errAgain != c.again {
			t.Fatalf("%q again %v, want %q %v: %q", x.err, x.errAgain, c.err, c.again, tt.Texts())
		}
	}
}

// TestOverrideLinkRows: the clipboard is read by 粘贴 alone, what is wrong with
// the link is its row's error, and why the download failed the dialog's.
func TestOverrideLinkRows(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	api := &failing{Fake: f}
	e.API = api
	p := New(e)
	p.tab = tabOverride
	tt := envtest.NewSketchTester(t, p.View, 1000, 900)
	tt.SetClipboard("https://example.com/a.yaml")
	p.openOverrideLink()
	settle(tt)
	d := &p.ovl.link
	if d.url != "" {
		t.Fatalf("%q read without a press", d.url)
	}
	if !button(t, tt, "导入").Disabled {
		t.Fatal("导入 with no link")
	}
	clickRole(t, tt, ui.RoleButton, "粘贴")
	tt.Frame()
	if d.url != "https://example.com/a.yaml" {
		t.Fatalf("pasted %q", d.url)
	}
	tt.SetClipboard("hello")
	clickRole(t, tt, ui.RoleButton, "粘贴")
	tt.Frame()
	if d.url != "https://example.com/a.yaml" || !tt.HasText("剪贴板里没有链接") {
		t.Fatalf("%q after no link: %q", d.url, tt.Texts())
	}
	d.url = "ftp://a"
	tt.Frame()
	clickRole(t, tt, ui.RoleButton, "导入")
	tt.Frame()
	if d.urlErr == "" || d.err != "" || !tt.HasText(d.urlErr) || !d.open {
		t.Fatalf("a bad link: row %q, dialog %q, open %v", d.urlErr, d.err, d.open)
	}
	d.url = "https://example.com/a.yaml"
	api.err = errors.New("HTTP 404")
	tt.Frame()
	clickRole(t, tt, ui.RoleButton, "导入")
	waitForFrame(t, tt, "the failure", func() bool { return tt.HasText("HTTP 404") })
	if d.urlErr != "" || d.err != "HTTP 404" || !d.open || d.busy {
		t.Fatalf("a failed download: row %q, dialog %q, open %v, busy %v", d.urlErr, d.err, d.open, d.busy)
	}
	api.err = nil
	clickRole(t, tt, ui.RoleButton, "导入")
	waitForFrame(t, tt, "the import", func() bool { return !d.open })
}

// davServer is the fake with a server that says which address it was asked with,
// and, with hold set, answers only then.
type davServer struct {
	*fake.Fake
	mu     sync.Mutex
	tested []string
	asked  chan struct{}
	hold   chan struct{}
	pass   chan struct{} // a new password is stored only then
}

func (f *davServer) SetWebDAVPassword(pw string) error {
	if f.pass != nil {
		<-f.pass
	}
	return f.Fake.SetWebDAVPassword(pw)
}

func (f *davServer) TestWebDAV() error {
	f.mu.Lock()
	f.tested = append(f.tested, f.Settings().WebDAV.URL)
	f.mu.Unlock()
	if f.hold != nil {
		f.asked <- struct{}{}
		<-f.hold
	}
	return nil
}

const davOld = "https://old.example.com/dav/"

// davDialog is 配置… of WebDAV, for davOld.
func davDialog(t *testing.T, hold bool) (*davServer, *Page, *ui.Tester, *rec) {
	t.Helper()
	f := fake.NewInstant()
	set := f.Settings()
	set.WebDAV = model.WebDAVSettings{URL: davOld, User: "alice", Dir: "lanflow"}
	if err := f.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	if err := f.SetWebDAVPassword("pw"); err != nil {
		t.Fatal(err)
	}
	e, r := testEnv(f)
	api := &davServer{Fake: f}
	e.API = api
	view := func(p *Page) func(*ui.Context) { return p.View }
	if hold {
		api.asked, api.hold = make(chan struct{}, 1), make(chan struct{})
		a := envtest.NewAsync(e)
		view = func(p *Page) func(*ui.Context) { return a.View(p.View) }
	}
	p := New(e)
	p.tab = tabSync
	tt := envtest.NewSketchTester(t, view(p), 1000, 1600)
	p.f2.davOpen = true
	settle(tt)
	return api, p, tt, r
}

// retype has text in place of what the field name holds, its end or all of it
// still composed.
func retype(t *testing.T, tt *ui.Tester, name, text, how string) {
	t.Helper()
	clickRole(t, tt, ui.RoleTextField, name)
	tt.Key(ui.Cmd, ui.KeyA)
	switch cut := len(text) - 3; how {
	case "typed":
		tt.Type(text)
	case "composed at the end":
		tt.Type(text[:cut])
		tt.Compose(text[cut:], 3)
	default:
		tt.Compose(text, len(text))
	}
}

// TestSavingFieldKeepsWhatIsWrong: an address that cannot be saved stays in its
// field, with why, whatever takes the focus from it and whether or not it was all
// composed; 测试连接 then tests nothing. Another wrong one says so again, and a
// good one is saved.
func TestSavingFieldKeepsWhatIsWrong(t *testing.T) {
	const wrong = "WebDAV 地址须是以 http:// 或 https:// 开头的完整地址"
	for _, how := range []string{"typed", "composed at the end", "composed"} {
		for _, next := range []string{"用户名", "测试连接", "enter"} {
			if next == "enter" && how != "typed" {
				continue // the input method has that key
			}
			t.Run(how+"/"+next, func(t *testing.T) {
				api, p, tt, _ := davDialog(t, false)
				leave := func() {
					switch next {
					case "用户名":
						clickRole(t, tt, ui.RoleTextField, next)
					case "enter":
						tt.Key(0, ui.KeyEnter)
					default:
						clickRole(t, tt, ui.RoleButton, next)
					}
					settle(tt)
				}
				for _, text := range []string{"dav.example.com", "ftp.example.org"} {
					retype(t, tt, "服务器地址", text, how)
					leave()
					if p.f2.davURL.text != text || !tt.HasText(wrong) {
						t.Fatalf("the field has %q, wrong %v", p.f2.davURL.text, tt.HasText(wrong))
					}
					if u := api.Settings().WebDAV.URL; u != davOld || len(api.tested) != 0 {
						t.Fatalf("saved %q, tested %q", u, api.tested)
					}
				}
				if how != "typed" { // wrong already, with more of it composed
					clickRole(t, tt, ui.RoleTextField, "服务器地址")
					tt.Key(0, ui.KeyEnd)
					tt.Compose("/dav", 4)
					leave()
					if got := p.f2.davURL.text; got != "ftp.example.org/dav" || !tt.HasText(wrong) || len(api.tested) != 0 {
						t.Fatalf("with more the field has %q, wrong %v, tested %q", got, tt.HasText(wrong), api.tested)
					}
				}
				retype(t, tt, "服务器地址", "https://new.example.com", how)
				leave()
				if u := api.Settings().WebDAV.URL; u != "https://new.example.com" || tt.HasText(wrong) {
					t.Fatalf("saved %q, wrong %v", u, tt.HasText(wrong))
				}
				if next == "测试连接" && !slices.Equal(api.tested, []string{"https://new.example.com"}) {
					t.Fatalf("tested %q", api.tested)
				}
			})
		}
	}
}

// TestSavingFieldsOfTheRest: the fields nothing can be wrong with save however
// they are left, and 上报地址 is as 服务器地址.
func TestSavingFieldsOfTheRest(t *testing.T) {
	for _, how := range []string{"typed", "composed at the end", "composed"} {
		api, _, tt, _ := davDialog(t, false)
		retype(t, tt, "用户名", "bobby", how)
		clickRole(t, tt, ui.RoleTextField, "远程目录")
		settle(tt)
		retype(t, tt, "远程目录", "backups", how)
		clickRole(t, tt, ui.RoleTextField, "用户名")
		settle(tt)
		if w := api.Settings().WebDAV; w.User != "bobby" || w.Dir != "backups" || w.URL != davOld {
			t.Errorf("%s: saved %+v", how, w)
		}

		f := fake.NewInstant()
		e, _ := testEnv(f)
		p := New(e)
		p.tab = tabAbout
		tt = envtest.NewSketchTester(t, p.View, 1000, 1600)
		p.fbk.open = true
		settle(tt)
		for _, text := range []string{"fb.example.com", "fb.example.org"} {
			retype(t, tt, "上报地址", text, how)
			clickRole(t, tt, ui.RoleTextField, "访问令牌")
			settle(tt)
			if got := p.fbk.endpoint.text; got != text || !tt.HasText("上报地址须是以 https:// 开头的完整地址") || f.Settings().Feedback.Endpoint != "" {
				t.Errorf("%s: 上报地址 has %q, saved %q: %q", how, got, f.Settings().Feedback.Endpoint, tt.Texts())
			}
		}
		clickRole(t, tt, ui.RoleButton, "关闭")
		settle(tt)
		p.fbk.open = true
		settle(tt)
		if p.fbk.endpoint.text != "" || tt.HasText("上报地址须是以 https:// 开头的完整地址") {
			t.Errorf("%s: opened again with %q", how, p.fbk.endpoint.text)
		}
		retype(t, tt, "上报地址", "https://fb.example.com", how)
		clickRole(t, tt, ui.RoleTextField, "访问令牌")
		settle(tt)
		if got := f.Settings().Feedback.Endpoint; got != "https://fb.example.com" {
			t.Errorf("%s: 上报地址 saved %q", how, got)
		}
	}
}

// TestBackupTestResultIsOfWhatShows: what came of 测试连接 goes as anything it
// tested changes, saved or not.
func TestBackupTestResultIsOfWhatShows(t *testing.T) {
	const good = "连接成功，远程目录可用"
	for name, change := range map[string]func(tt *ui.Tester){
		"服务器地址, typed": func(tt *ui.Tester) { retype(t, tt, "服务器地址", "https://new.example.com", "typed") },
		"用户名, typed":   func(tt *ui.Tester) { retype(t, tt, "用户名", "bobby", "typed") },
		"远程目录, typed":  func(tt *ui.Tester) { retype(t, tt, "远程目录", "backups", "typed") },
		"密码, saved": func(tt *ui.Tester) {
			retype(t, tt, "密码", "other", "typed")
			tt.Key(0, ui.KeyEnter)
		},
		"密码, cleared": func(tt *ui.Tester) { clickRole(t, tt, ui.RoleButton, "清除密码") },
	} {
		_, _, tt, _ := davDialog(t, false)
		clickRole(t, tt, ui.RoleButton, "测试连接")
		settle(tt)
		if !tt.HasText(good) {
			t.Fatalf("no result: %q", tt.Texts())
		}
		change(tt)
		settle(tt)
		if tt.HasText(good) {
			t.Errorf("%s: the result still shows", name)
		}
	}
}

// TestBackupTestResultComesLate: a test that ends after what it tested changed
// says nothing, in the dialog or in a toast.
func TestBackupTestResultComesLate(t *testing.T) {
	const good = "连接成功，远程目录可用"
	for name, change := range map[string]func(api *davServer, tt *ui.Tester){
		"nothing": func(*davServer, *ui.Tester) {},
		"服务器地址": func(api *davServer, tt *ui.Tester) {
			retype(t, tt, "服务器地址", "https://new.example.com", "typed")
			clickRole(t, tt, ui.RoleTextField, "用户名")
			waitForFrame(t, tt, "the save", func() bool { return api.Settings().WebDAV.URL != davOld })
		},
		"清除密码": func(api *davServer, tt *ui.Tester) {
			clickRole(t, tt, ui.RoleButton, "清除密码")
			waitForFrame(t, tt, "the password's end", func() bool { return !api.WebDAVInfo().HasPassword })
		},
	} {
		for _, closed := range []bool{false, true} {
			api, p, tt, r := davDialog(t, true)
			clickRole(t, tt, ui.RoleButton, "测试连接")
			tt.Frame()
			<-api.asked
			change(api, tt)
			if closed {
				clickRole(t, tt, ui.RoleButton, "关闭")
				settle(tt)
			}
			close(api.hold)
			waitForFrame(t, tt, "the end of the test", func() bool { return p.f2.davBusy == "" })
			settle(tt)
			inRow := tt.HasText(good)
			inToast := strings.Contains(fmt.Sprint(r.toasts), good)
			if want := name == "nothing"; inRow != (want && !closed) || inToast != (want && closed) {
				t.Errorf("%s, closed %v: in the row %v, in a toast %v", name, closed, inRow, inToast)
			}
		}
	}
}

// TestBackupTestBesideNewPassword: a test made while a password is being stored
// may have had the one before.
func TestBackupTestBesideNewPassword(t *testing.T) {
	api, p, tt, r := davDialog(t, true)
	api.pass = make(chan struct{})
	clickRole(t, tt, ui.RoleButton, "清除密码")
	tt.Frame()
	clickRole(t, tt, ui.RoleButton, "测试连接")
	tt.Frame()
	<-api.asked
	close(api.hold)
	waitForFrame(t, tt, "the end of the test", func() bool { return p.f2.davBusy == "" })
	close(api.pass)
	waitForFrame(t, tt, "the password's end", func() bool { return !api.WebDAVInfo().HasPassword })
	settle(tt)
	if tt.HasText("连接成功，远程目录可用") || len(r.toasts) != 0 {
		t.Errorf("the result still shows, or the password is told of: %q", r.toasts)
	}
}

// TestPlanBatchShowsWhatIsChosen: 全部冲突 says what all conflicts have (and so
// ticks it, env.RowChoice); 自定义 for different ones; 请选择 while one has none.
func TestPlanBatchShowsWhatIsChosen(t *testing.T) {
	all := []string{"keepLocal", "useRemote", "keepBoth", "skip"}
	plan := &model.DataPlan{ID: "p", Items: []model.DataPlanItem{
		{Key: "a", Kind: "local", Name: "甲", State: "conflict", Default: "skip", Allowed: all},
		{Key: "b", Kind: "local", Name: "乙", State: "conflict", Default: "skip", Allowed: all},
	}}
	for _, form := range []string{"desktop", "phone"} {
		t.Run(form, func(t *testing.T) {
			var tt *ui.Tester
			if form == "phone" {
				f, p, phone, _ := dbPhone(t, model.SyncFolder)
				f.DataBundle().Plan = plan
				p.dbpSyncPlan()
				tt = phone
			} else {
				f, _, desk := dataTestPage(t)
				f.DataBundle().Plan = plan
				clickRole(t, desk, ui.RoleButton, "迁移数据到同步文件夹…")
				tt = desk
			}
			settle(tt)
			shows := func(want string) {
				t.Helper()
				if a, ok := tt.AccessByRole(ui.RoleMenuButton, "全部冲突"); !ok || a.Value != want {
					t.Errorf("全部冲突 (%v) says %q, want %q", ok, a.Value, want)
				}
			}
			shows("请选择")
			chooseOption(t, tt, "甲", "两份都保留")
			settle(tt)
			shows("请选择")
			chooseOption(t, tt, "乙", "保留本机")
			settle(tt)
			shows("自定义")
			chooseOption(t, tt, "全部冲突", "两份都保留")
			settle(tt)
			shows("两份都保留")
			for _, name := range []string{"甲", "乙"} {
				chooseOption(t, tt, name, "跳过")
				settle(tt)
			}
			shows("跳过")
		})
	}
}

// TestPhoneOverrideName: 新建覆写 on a phone is a row and 创建, as the dialog of a
// computer; going back makes none. An entry's name is such a row too, and saves
// as its page goes.
func TestPhoneOverrideName(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	e.Phone = true
	e.SetForm(env.FormPhone)
	p := New(e)
	p.tab = tabOverride
	tt := envtest.NewSketchTester(t, p.View, 390, 2600)
	names := func() (out []string) {
		for _, o := range f.OverrideList() {
			out = append(out, o.Name)
		}
		return out
	}
	before := names()
	open := func() {
		t.Helper()
		if err := tt.Click("新建…"); err != nil {
			t.Fatal(err, tt.Texts())
		}
		settle(tt)
		if _, ok := tt.AccessByRole(ui.RoleButton, "完成"); ok || !button(t, tt, "创建").Disabled {
			t.Fatalf("完成 %v, or 创建 without a name: %q", ok, tt.Texts())
		}
	}
	open()
	retype(t, tt, "覆写名称", "one", "typed")
	settle(tt)
	p.PhonePop()
	settle(tt)
	if got := names(); !slices.Equal(got, before) {
		t.Fatalf("back made %q", got)
	}
	open()
	retype(t, tt, "覆写名称", "one", "composed")
	clickRole(t, tt, ui.RoleButton, "创建")
	settle(tt)
	if !p.ov.open { // it goes on to what the override says
		t.Fatalf("no editor: %q", tt.Texts())
	}
	p.ov.open = false
	settle(tt)
	open()
	retype(t, tt, "覆写名称", "two", "typed")
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if got := names(); !slices.Equal(got, append(before, "one", "two")) || p.sub != nil {
		t.Fatalf("made %q, page %v", got, p.sub)
	}
	p.ov.open = false
	list := f.OverrideList()
	p.pushOverride(list[len(list)-1])
	settle(tt)
	retype(t, tt, "覆写名称", "three", "typed")
	settle(tt)
	p.PhonePop()
	settle(tt)
	if got := names(); !slices.Equal(got, append(before, "one", "three")) {
		t.Fatalf("renamed %q", got)
	}
}

// TestPhoneEditorsAreRows: the editors a phone has in place of the settings'
// dialogs say 保存 as these do, or 更新 where 应用 comes after.
func TestPhoneEditorsAreRows(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	mobile.SetLook(mobile.Cupertino) // Android has no 代理端口
	for _, tc := range []struct {
		tab       int
		row, done string
	}{
		{tabSync, "服务器地址", "保存"}, {tabSync, "用户名", "保存"}, {tabSync, "远程目录", "保存"},
		{tabAbout, "上报地址", "保存"}, {tabDNS, "自定义 hosts", "更新"}, {tabProxy, "代理端口", "完成"},
	} {
		f := fake.NewInstant()
		set := f.Settings()
		set.DNS.TakeOver = true // else its hosts only show
		if err := f.SaveSettings(set); err != nil {
			t.Fatal(err)
		}
		e, _ := testEnv(f)
		e.Phone, e.Mobile = true, true
		e.SetForm(env.FormPhone)
		p := New(e)
		p.tab = tc.tab
		tt := envtest.NewSketchTester(t, p.View, 390, 3000)
		settle(tt)
		if err := tt.Click(tc.row); err != nil {
			t.Fatal(tc.row, err)
		}
		settle(tt)
		var says []string
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleButton {
				says = append(says, a.Name)
			}
		}
		if p.sub == nil || !slices.Equal(says, []string{tc.done}) {
			t.Errorf("%s: buttons %q", tc.row, says)
		}
	}
}

// TestBypassDialogDefault: 恢复默认 is the row that ends the content of 不走代理的地址,
// above 取消 and 保存, and only fills the text in.
func TestBypassDialogDefault(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet} {
		f := fake.NewInstant()
		e, _ := testEnv(f)
		e.SetForm(form)
		p := New(e)
		p.tab = tabProxy
		tt := envtest.NewSketchTester(t, p.View, 1100, 1600)
		settle(tt)
		was := f.Settings().Bypass
		p.bypass.start("example.com")
		settle(tt)
		row, _ := tt.AccessByRole(ui.RoleButton, "恢复默认")
		text, _ := tt.AccessByRole(ui.RoleTextField, "不走代理的地址")
		save, _ := tt.AccessByRole(ui.RoleButton, "保存")
		if row.Bounds.H == 0 || row.Bounds.Y < text.Bounds.Y+text.Bounds.H || row.Bounds.Y+row.Bounds.H > save.Bounds.Y {
			t.Errorf("form %v: text %+v, 恢复默认 %+v, 保存 %+v", form, text.Bounds, row.Bounds, save.Bounds)
		}
		clickRole(t, tt, ui.RoleButton, "恢复默认")
		settle(tt)
		if p.bypass.text != strings.Join(defaultBypass, "\n") || !p.bypass.open || !slices.Equal(f.Settings().Bypass, was) {
			t.Errorf("form %v: open %v, %q; saved %q", form, p.bypass.open, p.bypass.text, f.Settings().Bypass)
		}
	}
}

// TestHostsDialogButton: 自定义 hosts puts its text into the form, for 应用 to
// save: its button says 更新, as on a phone.
func TestHostsDialogButton(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet} {
		f := fake.NewInstant()
		e, _ := testEnv(f)
		e.SetForm(form)
		p := New(e)
		p.tab = tabDNS
		tt := envtest.NewSketchTester(t, p.View, 1100, 1600)
		settle(tt)
		p.hosts.start("router.lan 192.168.1.1")
		settle(tt)
		clickRole(t, tt, ui.RoleButton, "更新")
		settle(tt)
		if _, open := tt.AccessByRole(ui.RoleDialog, "自定义 hosts"); open || len(p.dns.hosts) != 1 {
			t.Errorf("form %v: open %v, hosts %v", form, open, p.dns.hosts)
		}
	}
}
