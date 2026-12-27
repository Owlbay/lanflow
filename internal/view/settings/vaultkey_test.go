package settings

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// shutAPI is a service whose keychain says no while shut, and which needs it for
// the auth key and for WebDAV.
type shutAPI struct {
	*fake.Fake
	shut bool
	key  string
}

func (a *shutAPI) need() error {
	if a.shut {
		return &app.AuthError{Permission: perm.Keychain, State: perm.Denied}
	}
	return nil
}

func (a *shutAPI) RequestPermissions(ids []app.Permission) error {
	if err := a.need(); err != nil {
		return err
	}
	return a.Fake.RequestPermissions(ids)
}

func (a *shutAPI) SetTailscaleAuthKey(key string) error {
	if err := a.need(); err != nil {
		return err
	}
	a.key = key
	return a.Fake.SetTailscaleAuthKey(key)
}

func (a *shutAPI) UpdateSettings(base, s model.Settings) error {
	if a.shut {
		return &app.NewKeyError{Backups: 2}
	}
	return a.Fake.UpdateSettings(base, s)
}

func (a *shutAPI) NewLocalKey() error { a.shut = false; return a.Fake.NewLocalKey() }

func newShut(shut bool) (*shutAPI, *env.Env, *rec, *Page) {
	api := &shutAPI{Fake: fake.NewInstant(), shut: shut}
	e, r := testEnv(api.Fake)
	e.API = api
	return api, e, r, New(e)
}

// TestAuthKeyKept: an auth key that the keychain kept from being saved is still
// in its field, and the dialog open.
func TestAuthKeyKept(t *testing.T) {
	api, _, r, p := newShut(true)
	tt := ui.NewTester(p.View, 1000, 900)
	if err := tt.Click("TUN"); err != nil {
		t.Fatal(err)
	}
	p.tsBuiltin.open = true
	p.tsBuiltin.form = tsBuiltinFormFrom(api.Settings().TailscaleBuiltin)
	p.tsBuiltin.key = "tskey-auth-x"
	tt.Frame()
	save := func() {
		t.Helper()
		var at ui.Rect
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleButton && a.Name == "保存" {
				at = a.Bounds
			}
		}
		tt.ClickAt(at.X+at.W/2, at.Y+at.H/2)
		tt.Frame()
	}
	save()
	if p.tsBuiltin.key != "tskey-auth-x" || !p.tsBuiltin.open || p.tsBuiltin.keyBusy || !slices.Contains(r.toasts, "钥匙串没有授权") {
		t.Fatalf("after a no: %+v, %q", p.tsBuiltin, r.toasts)
	}
	api.shut = false
	save()
	if api.key != "tskey-auth-x" || p.tsBuiltin.key != "" || p.tsBuiltin.open {
		t.Errorf("after a yes: %q, %+v", api.key, p.tsBuiltin)
	}
}

// TestAdvancedLeavesAuthentication: another change applied from a form that was
// filled in while the authentication could not be read does not clear it.
func TestAdvancedLeavesAuthentication(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 900)
	if err := tt.Click("高级"); err != nil {
		t.Fatal(err)
	}
	p.adv.httpPort = "7899"
	tt.Frame()
	s := f.Settings()
	s.Advanced.Authentication = []string{"u:p"} // it can be read by now
	if err := f.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	p.applyAdvanced()
	tt.Frame()
	if a := f.Settings().Advanced; a.HTTPPort != 7899 || !slices.Equal(a.Authentication, []string{"u:p"}) {
		t.Errorf("stored %+v", a)
	}
	if p.adv.auth != "u:p" || p.advDirty() {
		t.Errorf("the form: %q, dirty %v", p.adv.auth, p.advDirty())
	}
	p.adv.auth = "" // the user's own
	p.applyAdvanced()
	if a := f.Settings().Advanced.Authentication; len(a) != 0 {
		t.Errorf("not cleared: %q", a)
	}
}

// TestSaveAsksForNewKey: a save that needs a new key is made upon a yes. A no
// leaves nothing waiting: the next save goes through.
func TestSaveAsksForNewKey(t *testing.T) {
	api, e, r, p := newShut(true)
	e.Shows = func(env.Page) bool { return false } // the user has left by the end
	tt := ui.NewTester(p.View, 1000, 900)
	tt.Frame()
	r.confirmAccept = false
	port := func(n int) model.Settings { s := p.current(); s.MixedPort = n; return s }
	p.save(port(7801), "好了", nil)
	if len(r.confirms) != 1 || len(r.toasts) != 0 || api.Settings().MixedPort == 7801 || p.saving {
		t.Fatalf("a no: asked %q, told %q, port %d, saving %v", r.confirms, r.toasts, api.Settings().MixedPort, p.saving)
	}
	r.confirmAccept = true
	p.save(port(7802), "好了", nil)
	if api.Settings().MixedPort != 7802 || !slices.Contains(r.toasts, "好了") {
		t.Errorf("a yes: port %d, told %q", api.Settings().MixedPort, r.toasts)
	}
	p.save(port(7803), "", nil)
	if api.Settings().MixedPort != 7803 {
		t.Errorf("the next: port %d", api.Settings().MixedPort)
	}
}

// TestExportWaitsForKeychain: an export of links that cannot be read yet asks
// first; after a no its form is as it was.
func TestExportWaitsForKeychain(t *testing.T) {
	api, _, r, p := newShut(true)
	api.SetPermission(perm.Keychain, perm.Denied, true)
	api.SetUnreadable(model.Unreadable{Reason: model.UnreadableWaiting, Links: []model.UnreadableItem{{ID: "s1"}}}, 0)
	did := false
	p.readingConfig(func() { did = true })
	if did || len(r.confirms) != 1 || !slices.Contains(r.toasts, "钥匙串没有授权") {
		t.Fatalf("a no: did %v, asked %q, told %q", did, r.confirms, r.toasts)
	}
	api.shut = false
	p.readingConfig(func() { did = true })
	if !did {
		t.Error("not done after a yes")
	}
	did = false
	p.readingConfig(func() { did = true })
	if !did || len(r.confirms) != 2 {
		t.Errorf("once all can be read: did %v, asked %q", did, r.confirms)
	}
}

// TestLayerWaitsForKeychain: aTrust and Tailscale, found while the core goes on
// with a configuration from before, are said to wait for the keychain.
func TestLayerWaitsForKeychain(t *testing.T) {
	if d := atrustRowDesc(model.ATrustState{Running: true}, model.ATrustConfig{}, true); !strings.Contains(d, "钥匙串授权后生效") {
		t.Error(d)
	}
	if d := atrustRowDesc(model.ATrustState{Running: true, Applied: true}, model.ATrustConfig{}, true); strings.Contains(d, "钥匙串") {
		t.Error(d)
	}
	if d := tailscaleRowDesc(true, model.TailscaleState{Running: true, Interface: "utun5"}, model.TailscaleConfig{}, true); !strings.Contains(d, "utun5") || !strings.Contains(d, "钥匙串授权后生效") {
		t.Error(d)
	}
}

// TestSyncPausedSaysWhy: while the sync waits for the key its banner has the
// button that asks, or leads to what is to be entered again.
func TestSyncPausedSaysWhy(t *testing.T) {
	_, e, _, p := newShut(false)
	f := e.API.(*shutAPI).Fake
	if acts := p.pausedActs(f.ConfigSyncStatus()); len(acts) != 0 {
		t.Fatalf("%d buttons", len(acts))
	}
	f.SetPermission(perm.Keychain, perm.Denied, true)
	f.SetUnreadable(model.Unreadable{Reason: model.UnreadableWaiting, Auth: true}, 0)
	acts := p.pausedActs(f.ConfigSyncStatus())
	if len(acts) != 1 || acts[0].label != "重试" {
		t.Fatalf("waiting: %+v", acts)
	}
	f.SetPermission(perm.Keychain, perm.NotAsked, false)
	if acts = p.pausedActs(f.ConfigSyncStatus()); len(acts) != 1 || acts[0].label != "继续" {
		t.Fatalf("not asked yet: %+v", acts)
	}
	acts[0].do()
	if u := f.Unreadable(); u.Reason != "" {
		t.Errorf("still %+v", u)
	}
	f.SetUnreadable(model.Unreadable{Reason: model.UnreadableMissing, Auth: true}, 0)
	var page env.Page
	arg := ""
	e.Navigate = func(to env.Page, a string) { page, arg = to, a }
	if acts = p.pausedActs(f.ConfigSyncStatus()); len(acts) != 1 || acts[0].label != "重新填写…" {
		t.Fatalf("missing: %+v", acts)
	}
	if acts[0].do(); page != env.Subs || arg != env.EnterAgain {
		t.Errorf("to %s %q", page, arg)
	}
}

// TestSyncPausedForNewKey: with only the yes to a new key missing, the banner
// asks for that, and is gone with it.
func TestSyncPausedForNewKey(t *testing.T) {
	f := fake.NewInstant()
	if err := f.SetConfigSync(model.SyncFolder, "/d", ""); err != nil {
		t.Fatal(err)
	}
	f.SetUnreadable(model.Unreadable{}, 2)
	e, r := testEnv(f)
	p := New(e)
	p.tab = tabSync
	tt := ui.NewTester(p.View, 1000, 1400)
	const why = "配置同步已暂停：本机的加密密钥不见了。请先新建密钥。"
	if !tt.HasText(why) {
		t.Fatalf("not said: %q", tt.Texts())
	}
	if err := tt.Click("新建密钥…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(r.confirms) != 1 || !strings.Contains(r.confirms[0], "新建加密密钥？") {
		t.Errorf("asked %q", r.confirms)
	}
	if st := f.ConfigSyncStatus(); st.Paused || tt.HasText(why) {
		t.Errorf("still paused: %+v", st)
	}
}

// newLocked is a page of a service that was started without the keychain.
func newLocked() (*envtest.Locked, *env.Env, *rec, *Page) {
	a := envtest.NewLocked()
	e, r := testEnv(a.Fake)
	e.API = a
	return a, e, r, New(e)
}

// TestAuthenticationTypedWhileApplying: what the user types into 代理认证 while
// another change is applied stays.
func TestAuthenticationTypedWhileApplying(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 900)
	if err := tt.Click("高级"); err != nil {
		t.Fatal(err)
	}
	var finish []func()
	e.RunThen = func(job func() error, done func(error)) {
		err := job()
		finish = append(finish, func() { done(err) })
	}
	p.adv.httpPort = "7899"
	p.applyAdvanced()
	p.adv.auth = "me:secret"
	tt.Frame()
	for ; len(finish) > 0; finish = finish[1:] {
		finish[0]()
	}
	if p.adv.auth != "me:secret" || p.applying || !p.advDirty() {
		t.Errorf("%q, applying %v", p.adv.auth, p.applying)
	}
}

// davBroken cannot store the WebDAV password.
type davBroken struct{ app.API }

func (davBroken) SetWebDAVPassword(string) error { return errors.New("disk full") }

// TestDavPasswordKept: the WebDAV password that needs the keychain has the user
// asked. Until it is stored it stays in its field, and on a phone its page does.
func TestDavPasswordKept(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormPhone} {
		a, e, r, p := newLocked()
		e.SetForm(form)
		p.f2.davPass = "s3cret"
		save := func() { p.setDavPassword(p.f2.davPass, nil) }
		if form == env.FormPhone {
			p.pushPage("密码", p.phoneDavPassword)
			save = func() { p.phoneSaveDavPassword(p.f2.davPass) }
		}
		a.Ask = a.Refuse
		save()
		if p.f2.davPass != "s3cret" || a.WebDAVInfo().HasPassword || (p.sub != nil) != (form == env.FormPhone) || !slices.Equal(r.toasts, []string{"钥匙串没有授权"}) {
			t.Fatalf("%v, a no: field %q, page %v, told %q", form, p.f2.davPass, p.sub != nil, r.toasts)
		}
		a.Held, e.API = false, davBroken{a}
		save()
		if p.f2.davPass != "s3cret" || (p.sub != nil) != (form == env.FormPhone) || r.toasts[len(r.toasts)-1] != "密码没有保存" {
			t.Fatalf("%v, not stored: field %q, page %v, told %q", form, p.f2.davPass, p.sub != nil, r.toasts)
		}
		a.Ask, a.Held, e.API = nil, true, a
		save()
		if p.f2.davPass != "" || !a.WebDAVInfo().HasPassword || p.sub != nil || len(r.confirms) != 2 {
			t.Errorf("%v, a yes: field %q, page %v, asked %q", form, p.f2.davPass, p.sub != nil, r.confirms)
		}
	}
}

// tokenBroken cannot store the feedback token.
type tokenBroken struct{ app.API }

func (tokenBroken) SetFeedbackToken(string) error { return errors.New("disk full") }

// TestFeedbackTokenKept: the token of the feedback endpoint is asked about as the
// WebDAV password is, stays where it was typed until it is stored, and another
// typed meanwhile stays too. Clearing it asks as well.
func TestFeedbackTokenKept(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormPhone} {
		a, e, r, p := newLocked()
		e.SetForm(form)
		p.fbk.token = "s3cret"
		page := func() bool { return p.sub != nil }
		save := func() { p.saveFeedbackToken(nil) }
		if form == env.FormPhone {
			p.pushPage("访问令牌", p.phoneFeedbackToken)
			tt := ui.NewTester(envtest.Themed(form, func(c *ui.Context) {
				if p.sub != nil {
					p.phoneFeedbackToken(c)
				}
			}), 390, 844)
			save = func() { tt.Frame(); clickRole(t, tt, ui.RoleButton, "保存") }
		}
		a.Ask = a.Refuse
		save()
		if p.fbk.token != "s3cret" || a.FeedbackInfo().TokenSet || page() != (form == env.FormPhone) || !slices.Equal(r.toasts, []string{"钥匙串没有授权"}) {
			t.Fatalf("%v, a no: field %q, page %v, told %q", form, p.fbk.token, page(), r.toasts)
		}
		a.Held, e.API = false, tokenBroken{a}
		save()
		if p.fbk.token != "s3cret" || page() != (form == env.FormPhone) || r.toasts[len(r.toasts)-1] != "访问令牌没有保存" {
			t.Fatalf("%v, not stored: field %q, page %v, told %q", form, p.fbk.token, page(), r.toasts)
		}
		a.Ask, a.Held, e.API = nil, true, a
		save()
		if p.fbk.token != "" || !a.FeedbackInfo().TokenSet || page() || len(r.confirms) != 2 {
			t.Errorf("%v, a yes: field %q, page %v, asked %q", form, p.fbk.token, page(), r.confirms)
		}
		a.Held = true
		p.clearFeedbackToken()
		if a.FeedbackInfo().TokenSet || len(r.confirms) != 3 {
			t.Errorf("%v, cleared: set %v, asked %q", form, a.FeedbackInfo().TokenSet, r.confirms)
		}
		e.API = tokenBroken{a}
		p.clearFeedbackToken()
		if r.toasts[len(r.toasts)-1] != "访问令牌没有清除" {
			t.Errorf("%v, not cleared: told %q", form, r.toasts)
		}
	}

	_, e, _, p := newLocked()
	var finish func()
	e.API = fake.NewInstant()
	e.RunThen = func(job func() error, done func(error)) { err := job(); finish = func() { done(err) } }
	p.fbk.token = "one"
	p.saveFeedbackToken(nil)
	p.fbk.token = "two"
	finish()
	if p.fbk.token != "two" {
		t.Errorf("typed meanwhile, left %q", p.fbk.token)
	}
}

// TestPreviewAsks: 预览差异 needs the keychain where the settings here cannot be
// read. While the user is asked, and after a no, the dialog, the choice's layer and
// the phone's page say so with 重试, and show the diff once it is given.
func TestPreviewAsks(t *testing.T) {
	const refused, same = "钥匙串没有授权", "没有差异"
	for name, x := range map[string]struct {
		form env.Form
		open func(t *testing.T, p *Page, tt *ui.Tester)
	}{
		"dialog": {env.FormDesktop, func(t *testing.T, _ *Page, tt *ui.Tester) { clickRole(t, tt, ui.RoleButton, "预览差异") }},
		"choice": {env.FormDesktop, func(t *testing.T, p *Page, tt *ui.Tester) {
			p.sync.choice = &syncChoice{mode: model.SyncFolder, dir: "/d", open: true}
			settle(tt)
			clickLast(t, tt, "预览差异")
		}},
		"phone": {env.FormPhone, func(t *testing.T, p *Page, _ *ui.Tester) { p.phoneSyncDiff("lanflow.yaml", "/d/lanflow.yaml") }},
	} {
		t.Run(name, func(t *testing.T) {
			a, e, r, p := newLocked()
			e.SetForm(x.form)
			a.Sync().Status = &model.ConfigSyncStatus{Mode: model.SyncFolder, Dir: "/d", Path: "/d/lanflow.yaml", State: model.SyncStateOK}
			p.tab = tabSync
			w := 1000
			if x.form == env.FormPhone {
				w = 390
			}
			tt := ui.NewTester(p.View, w, 1600)
			settle(tt)
			r.confirmAccept = false // the question is closed, which nobody tells
			x.open(t, p, tt)
			settle(tt)
			if len(r.confirms) != 1 || !tt.HasText(refused) || !tt.HasText("重试") || tt.HasText(same) {
				t.Fatalf("closed: asked %q, %q", r.confirms, tt.Texts())
			}
			r.confirmAccept, a.Ask = true, a.Refuse
			clickRole(t, tt, ui.RoleButton, "重试")
			settle(tt)
			if len(r.confirms) != 2 || !tt.HasText(refused) || !tt.HasText("重试") || len(r.toasts) != 0 {
				t.Fatalf("a no: asked %q, told %q, %q", r.confirms, r.toasts, tt.Texts())
			}
			a.Ask = nil
			clickRole(t, tt, ui.RoleButton, "重试")
			settle(tt)
			if len(r.confirms) != 3 || tt.HasText(refused) || tt.HasText("重试") || !tt.HasText(same) {
				t.Errorf("a yes: asked %q, %q", r.confirms, tt.Texts())
			}
		})
	}
	e, _ := testEnv(fake.NewInstant())
	e.API = noFile{e.API}
	if d := New(e).newSyncDiff("lanflow.yaml", "/x"); d.err != "no such file" || d.again != nil || d.loading {
		t.Errorf("another failure: %+v", d)
	}
}

// noFile has no file to compare with.
type noFile struct{ app.API }

func (noFile) ApplyConfigFile(string, bool) (model.ConfigApplyResult, error) {
	return model.ConfigApplyResult{}, errors.New("no such file")
}

// clickLast clicks the last button of that name: a dialog's is over the page's.
func clickLast(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	var at ui.Rect
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == name {
			at = a.Bounds
		}
	}
	tt.ClickAt(at.X+at.W/2, at.Y+at.H/2)
}

// TestDavTestAsks: so does 测试连接; the dialog's row says a no.
func TestDavTestAsks(t *testing.T) {
	a, _, r, p := newLocked()
	s := a.Settings()
	s.WebDAV = model.WebDAVSettings{URL: "https://dav.example.com/", User: "alice"}
	if err := a.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	p.f2.davOpen = true
	a.Ask = a.Refuse
	p.davTest()
	if p.f2.davBusy != "" || !p.f2.davTested.Failed || p.f2.davTested.Text != "钥匙串没有授权" || len(r.toasts) != 0 {
		t.Fatalf("a no: %+v, told %q", p.f2.davTested, r.toasts)
	}
	a.Ask = nil
	if err := a.Fake.SetWebDAVPassword("pw"); err != nil {
		t.Fatal(err)
	}
	p.davTest()
	if p.f2.davBusy != "" || p.f2.davTested.Failed || p.f2.davTested.Text == "" || len(r.confirms) != 2 {
		t.Errorf("a yes: %+v, asked %q", p.f2.davTested, r.confirms)
	}
}

// TestDataPlanAsks: the plan of the sync folder's data asks, and shows then.
func TestDataPlanAsks(t *testing.T) {
	for name, plan := range map[string]func(p *Page) (made func() bool){
		"dialog": func(p *Page) func() bool {
			p.openDataPlan(model.ConfigSyncStatus{})
			return func() bool { return p.sync.data.plan != nil && !p.sync.data.busy }
		},
		"phone": func(p *Page) func() bool {
			p.dbpSyncPlan()
			return func() bool { return p.dbp.show == "plan" && !p.dbp.busy }
		},
	} {
		a, _, r, p := newLocked()
		a.Ask = a.Refuse
		if made := plan(p); made() || p.sync.data.busy || p.dbp.busy || !slices.Equal(r.toasts, []string{"钥匙串没有授权"}) {
			t.Fatalf("%s, a no: told %q", name, r.toasts)
		}
		a.Ask = nil
		if made := plan(p); !made() || len(r.confirms) != 2 || len(r.toasts) != 1 {
			t.Errorf("%s, a yes: asked %q, told %q", name, r.confirms, r.toasts)
		}
	}
}

// TestExportOfLostKey: an export of what cannot be read any more is not made,
// whether that is known before the question or after it; its form stays, and the
// notification leads to what is to be entered again.
func TestExportOfLostKey(t *testing.T) {
	for _, before := range []bool{true, false} {
		a, e, r, p := newLocked()
		lost := func() error {
			a.SetPermission(perm.Keychain, perm.NotNeeded, false)
			a.SetUnreadable(model.Unreadable{Reason: model.UnreadableMissing, Links: []model.UnreadableItem{{ID: "s1"}}}, 0)
			return nil
		}
		a.SetUnreadable(model.Unreadable{Reason: model.UnreadableWaiting, Links: []model.UnreadableItem{{ID: "s1"}}}, 0)
		a.Ask = lost
		if before {
			_ = lost()
		}
		var notes []env.Note
		e.Notify = func(n env.Note) { notes = append(notes, n) }
		did := false
		p.readingConfig(func() { did = true })
		if did || len(notes) != 1 || notes[0].Title != "本机的加密密钥不见了。" || notes[0].Detail == "" || (len(r.confirms) == 0) != before {
			t.Fatalf("known before %v: did %v, told %+v, asked %q", before, did, notes, r.confirms)
		}
		arg := ""
		e.Navigate = func(_ env.Page, a string) { arg = a }
		if notes[0].OnAction(); arg != env.EnterAgain {
			t.Errorf("leads to %q", arg)
		}
		p.readingAll(func() { did = true })
		if did || len(notes) != 2 {
			t.Errorf("all of it: did %v, told %+v", did, notes)
		}
	}
}

// TestLoadsAsk: loading a sync file that waits to be confirmed, a conflict copy,
// a file and the plan of the data bundle ask, and are done then.
func TestLoadsAsk(t *testing.T) {
	for name, x := range map[string]struct {
		do   func(t *testing.T, p *Page, tt *ui.Tester)
		done func(a *envtest.Locked) bool
	}{
		"confirm": {func(t *testing.T, _ *Page, tt *ui.Tester) { clickRole(t, tt, ui.RoleButton, "加载") },
			func(a *envtest.Locked) bool { return a.ConfigSyncStatus().Pending == nil }},
		"conflict": {func(t *testing.T, _ *Page, tt *ui.Tester) { clickRole(t, tt, ui.RoleButton, "保留此副本") },
			func(a *envtest.Locked) bool { return len(a.Sync().Resolved) > 0 }},
		"file": {func(_ *testing.T, p *Page, _ *ui.Tester) { p.importSyncFile("/x/lanflow.yaml") },
			func(a *envtest.Locked) bool { return len(a.Sync().ImportPaths) > 0 }},
		"plan": {func(_ *testing.T, p *Page, _ *ui.Tester) {
			p.applyDataPlan(newDataPlanDialog(model.DataPlan{ID: "p"}, false))
		}, func(a *envtest.Locked) bool { return len(a.DataBundleChoices()) > 0 }},
	} {
		t.Run(name, func(t *testing.T) {
			a, _, r, p := newLocked()
			a.Sync().Status = &model.ConfigSyncStatus{Mode: model.SyncFolder, Dir: "/d", Path: "/d/lanflow.yaml", State: model.SyncStatePending,
				Pending: &model.SyncPending{Reason: model.SyncUnverifiedUnsigned, Hash: "h", Detail: "d"}, Conflicts: []string{"lanflow 2.yaml"}}
			p.tab = tabSync
			tt := ui.NewTester(p.View, 1000, 1600)
			tt.Frame()
			a.Ask = a.Refuse
			x.do(t, p, tt)
			tt.Frame()
			asked := func() (n int) {
				for _, title := range r.confirms {
					if strings.Contains(title, "钥匙串") {
						n++
					}
				}
				return n
			}
			if x.done(a) || asked() != 1 {
				t.Fatalf("a no: done %v, asked %q", x.done(a), r.confirms)
			}
			a.Ask = nil
			x.do(t, p, tt)
			if !x.done(a) || asked() != 2 {
				t.Errorf("a yes: done %v, asked %q", x.done(a), r.confirms)
			}
		})
	}
}

// A password that is lost can be cleared where it would be entered: one that the
// user has no use for would else keep a new key from being made.
func TestLostPasswordCleared(t *testing.T) {
	all := []string{model.UnreadableFeedback, model.UnreadableTailscale, model.UnreadableWebDAV}
	for name, x := range map[string]struct {
		clear string
		form  env.Form
		open  func(p *Page)
	}{
		model.UnreadableWebDAV:              {"清除密码", env.FormDesktop, func(p *Page) { p.tab, p.f2.davOpen = tabSync, true }},
		model.UnreadableFeedback:            {"清除令牌", env.FormDesktop, func(p *Page) { p.tab, p.fbk.open = tabAbout, true }},
		model.UnreadableTailscale:           {"清除 Auth key", env.FormDesktop, func(p *Page) { p.tab, p.tsBuiltin.open = tabTUN, true }},
		model.UnreadableWebDAV + " phone":   {"清除密码", env.FormPhone, func(p *Page) { p.pushPage("密码", p.phoneDavPassword) }},
		model.UnreadableFeedback + " phone": {"清除令牌", env.FormPhone, func(p *Page) { p.pushPage("访问令牌", p.phoneFeedbackToken) }},
	} {
		f := fake.NewInstant()
		if err := f.SetFeedbackToken(""); err != nil { // another test's
			t.Fatal(err)
		}
		id := strings.TrimSuffix(name, " phone")
		for _, lost := range []bool{false, true} {
			u := model.Unreadable{}
			if lost {
				u = model.Unreadable{Reason: model.UnreadableMissing, Passwords: all}
			}
			f.SetUnreadable(u, 0)
			e, r := testEnv(f)
			e.SetForm(x.form)
			p := New(e)
			x.open(p)
			tt := ui.NewTester(envtest.Themed(x.form, p.View), 1000, 1600)
			tt.Frame()
			tt.Frame()
			if tt.HasText(x.clear) != lost {
				t.Errorf("%s, lost %v: %q", name, lost, tt.Texts())
				continue
			}
			if !lost {
				continue
			}
			if err := tt.Click(x.clear); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if left := f.Unreadable().Passwords; len(left) != 2 || slices.Contains(left, id) || len(r.toasts) != 0 {
				t.Errorf("%s: left %q, said %q", name, left, r.toasts)
			}
		}
	}
}

// A password that is lost keeps no export back: none is in the file.
func TestExportWithoutPassword(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	f.SetUnreadable(model.Unreadable{Reason: model.UnreadableMissing, Passwords: []string{model.UnreadableFeedback}}, 0)
	for name, reading := range map[string]func(func()){"pack": p.readingAll, "config": p.readingConfig} {
		did := false
		if reading(func() { did = true }); !did {
			t.Errorf("%s: not exported", name)
		}
	}
}
