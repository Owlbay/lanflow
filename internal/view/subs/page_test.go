package subs

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

func testEnv(api app.API) (*env.Env, *[]string) {
	var toasts []string
	e := &env.Env{API: api, Mac: true, Kit: env.Basic(),
		Navigate: func(env.Page, string) {},
		Arg:      func(env.Page) string { return "" },
		Toast:    func(msg string, _ bool) { toasts = append(toasts, msg) },
		Confirm:  func(_, _, _ string, _ bool, ok func()) { ok() },
		Redraw:   func() {},
	}
	e.Run = func(job func() error, ok string) {
		if err := job(); err != nil {
			toasts = append(toasts, err.Error())
		} else if ok != "" {
			toasts = append(toasts, ok)
		}
	}
	return e, &toasts
}

// press clicks the button named label that is drawn last: a dialog's over the
// page's.
func press(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	for range 2 { // what comes in is in its place
		tt.Advance(time.Second)
		tt.Frame()
	}
	var at *ui.Rect
	for _, a := range tt.AccessAll() {
		if (a.Role == ui.RoleButton || a.Role == ui.RoleMenuButton) && a.Name == label {
			at = &a.Bounds
		}
	}
	if at == nil {
		t.Fatalf("no button %s: %q", label, tt.Texts())
	}
	tt.ClickAt(at.X+at.W/2, at.Y+at.H/2)
	tt.Frame()
}

// TestImportErrors: a link that is no link, or whose download fails, leaves
// the dialog open: the first with the reason in the link's row, the other with
// it over the buttons. Editing the link takes the reason away.
func TestImportErrors(t *testing.T) {
	const notLink = "链接须以 http:// 或 https:// 开头。"
	for _, tc := range []struct {
		url, want string
		link      bool // it is about the link
	}{
		{"abc", notLink, true},
		{"https://example.com/fail", "下载失败：HTTP 403。链接可能已失效、被服务商拒绝，或需要特定的 User-Agent，请到服务商处重新复制订阅链接", false},
	} {
		for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
			t.Run(fmt.Sprintf("%q/%v", tc.url, form), func(t *testing.T) {
				api := fake.NewInstant()
				e, toasts := testEnv(api)
				e.SetForm(form)
				p := New(e)
				p.SetAsync(func(fn func()) { fn() }, nil)
				p.imp = importDialog{open: true, url: tc.url}
				tt := ui.NewTester(envtest.Themed(form, p.View), 800, 800)
				tt.Frame()
				press(t, tt, "导入")
				tt.Frame()
				if !p.imp.open || p.imp.phase != phaseError || len(api.Subscriptions()) != 3 {
					t.Fatalf("open %v, phase %d, %d subscriptions", p.imp.open, p.imp.phase, len(api.Subscriptions()))
				}
				if len(*toasts) != 0 {
					t.Errorf("toasts %q", *toasts)
				}
				in, ok := tt.AccessByRole(ui.RoleTextField, "订阅链接")
				msg, shown := tt.Find(tc.want)
				name, _ := tt.AccessByRole(ui.RoleTextField, "名称")
				button, _ := tt.AccessByRole(ui.RoleButton, "导入")
				over, under := in.Bounds, name.Bounds
				if !tc.link {
					over, under = name.Bounds, button.Bounds
				}
				// (A field's box reaches a little under its text.)
				if !ok || !shown || msg.Y < over.Y+over.H/2 || msg.Y+msg.H > under.Y+1 {
					t.Fatalf("%q at %+v (%v), not between %+v and %+v", tc.want, msg, shown, over, under)
				}
				if in.Invalid != tc.link {
					t.Errorf("the field is marked as wrong: %v", in.Invalid)
				}
				tt.ClickAt(in.Bounds.X+30, in.Bounds.Y+in.Bounds.H/2)
				tt.Type("x")
				tt.Frame()
				if tt.HasText(tc.want) || p.imp.err != "" || p.imp.fail != "" {
					t.Error("the reason stays while the link is edited")
				}
			})
		}
	}
}

func TestImportSucceeds(t *testing.T) {
	api := fake.NewInstant()
	e, toasts := testEnv(api)
	p := New(e)
	p.SetAsync(func(fn func()) { fn() }, nil)
	tt := ui.NewTester(p.View, 800, 600)
	p.imp = importDialog{open: true, use: true, url: "https://example.com/sub", name: "新机场"}
	tt.Frame()
	press(t, tt, "导入")
	if p.imp.open {
		t.Errorf("dialog still open")
	}
	subs := api.Subscriptions()
	if len(subs) != 4 || subs[3].Name != "新机场" || !subs[3].Current {
		t.Errorf("subs %+v", subs)
	}
	// The page shows it; elsewhere a notification says so.
	if len(*toasts) != 0 {
		t.Errorf("toasts on the page %q", *toasts)
	}
	for _, tc := range []struct {
		use  bool
		want string
	}{{true, "已导入并切换到 再来"}, {false, "订阅已导入"}} {
		p.imp = importDialog{open: true, use: tc.use, url: "https://example.com/sub", name: "再来"}
		p.Hidden()
		p.doImport()
		if len(*toasts) == 0 || (*toasts)[len(*toasts)-1] != tc.want {
			t.Errorf("toasts off the page %q, want %q", *toasts, tc.want)
		}
	}
}

// TestImportUseDefault: 导入后立即使用 starts off; the first subscription is
// always used, and not asked about.
func TestImportUseDefault(t *testing.T) {
	for _, tc := range []struct {
		name string
		api  app.API
		want bool
	}{
		{"with subscriptions", fake.NewInstant(), false},
		{"first subscription", &firstRun{API: fake.NewInstant()}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, _ := testEnv(tc.api)
			p := New(e)
			tt := ui.NewTester(func(c *ui.Context) {
				if !p.imp.open {
					p.openImport()
				}
				p.View(c)
			}, 800, 600)
			tt.Frame()
			if tt.HasText("导入后立即使用") == tc.want || p.imp.use != tc.want {
				t.Fatalf("use %v, want %v; texts %q", p.imp.use, tc.want, tt.Texts())
			}
		})
	}
}

// useLog records the subscriptions switched to and deleted; fail makes a
// switch fail.
type useLog struct {
	*fake.Fake
	log  []string
	fail bool
}

func (a *useLog) UseSubscription(id string) error {
	a.log = append(a.log, "use "+id)
	if a.fail {
		return errors.New("bad config")
	}
	return a.Fake.UseSubscription(id)
}

func (a *useLog) DeleteSubscription(id string) error {
	a.log = append(a.log, "delete "+id)
	return a.Fake.DeleteSubscription(id)
}

func currentID(api app.API) string {
	for _, s := range api.Subscriptions() {
		if s.Current {
			return s.ID
		}
	}
	return ""
}

// TestDeleteCurrentSubscription: deleting the one in use switches to the next
// in the list first, or to the one before the last; a switch that fails
// deletes nothing; 撤销 switches back; the only one cannot be deleted.
func TestDeleteCurrentSubscription(t *testing.T) {
	setup := func() (*useLog, *env.Env, *Page, *[]string) {
		api := &useLog{Fake: fake.NewInstant()}
		// (The fake's s2 cannot be used.)
		if err := api.Fake.DeleteSubscription("s2"); err != nil {
			t.Fatal(err)
		}
		e, toasts := testEnv(api)
		return api, e, New(e), toasts
	}
	check := func(what string, api *useLog, current string, log ...string) {
		t.Helper()
		if got := currentID(api); got != current || !slices.Equal(api.log, log) {
			t.Errorf("%s: %s in use, want %s; %q, want %q", what, got, current, api.log, log)
		}
	}

	api, e, p, toasts := setup()
	p.AskDelete("s1")
	check("deleting", api, "s3", "use s3")
	if got := p.listed(); len(got) != 1 || got[0].ID != "s3" {
		t.Errorf("the list still has it: %+v", got)
	}
	e.UndoLast()
	check("taken back", api, "s1", "use s3", "use s1")
	if len(p.listed()) != 2 || len(api.Subscriptions()) != 2 {
		t.Errorf("taken back, but not listed: %+v", p.listed())
	}
	p.AskDelete("s1")
	e.FlushUndo()
	check("over", api, "s3", "use s3", "use s1", "use s3", "delete s1")
	if len(*toasts) != 0 {
		t.Errorf("toasts %q", *toasts)
	}

	// The last one makes place for the one before it, in the order shown.
	api, _, p, _ = setup()
	p.sort = ui.SortOrder{Column: "name", Descending: true}
	if order := p.listed(); len(order) != 2 || order[1].ID != "s1" {
		t.Fatalf("s1 is not the last: %+v", order)
	}
	p.AskDelete("s1")
	check("sorted", api, "s3", "use s3")

	api, e, p, toasts = setup()
	api.fail = true
	p.AskDelete("s1")
	e.FlushUndo()
	check("a switch that fails", api, "s1", "use s3")
	if len(p.listed()) != 2 || len(*toasts) != 1 || (*toasts)[0] != "订阅没有切换" {
		t.Errorf("a switch that fails: %d listed, toasts %q", len(p.listed()), *toasts)
	}

	// The only one: grayed out, with the reason, in every form.
	api, e, p, _ = setup()
	if err := api.Fake.DeleteSubscription("s3"); err != nil {
		t.Fatal(err)
	}
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		e.SetForm(form)
		tt := ui.NewTester(envtest.Themed(form, p.View), 800, 800)
		tt.Frame()
		if err := tt.Click("更多 我的机场"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !tt.HasText("这是唯一的订阅") {
			t.Errorf("form %v: no reason: %q", form, tt.Texts())
		}
		_ = tt.ChooseMenuItem("删除")
		p.AskDelete("s1")
		check("the only one", api, "s1")
		if len(p.listed()) != 1 {
			t.Errorf("form %v: the only one was deleted", form)
		}
	}
}

func TestSortableColumns(t *testing.T) {
	api := fake.NewInstant()
	e, _ := testEnv(api)
	p := New(e)
	tt := ui.NewTester(p.View, 900, 600)
	if err := tt.Click("名称"); err != nil {
		t.Fatal(err)
	}
	if p.sort.Column != "name" || p.sort.Descending {
		t.Fatalf("sort after clicking 名称: %+v", p.sort)
	}
	texts := tt.Texts()
	a, b, c := indexOf(texts, "备用机场"), indexOf(texts, "我的机场"), indexOf(texts, "本地测试")
	if a < 0 || b < 0 || c < 0 || !(a < b && b < c) {
		t.Fatalf("rows not sorted by name: %d %d %d in %q", a, b, c, texts)
	}
	if err := tt.Click("名称"); err != nil {
		t.Fatal(err)
	}
	if !p.sort.Descending {
		t.Fatalf("second click should reverse: %+v", p.sort)
	}
	texts = tt.Texts()
	if a, c := indexOf(texts, "备用机场"), indexOf(texts, "本地测试"); a < c {
		t.Fatalf("descending order wrong: %q", texts)
	}
	// Unknown values sort last whatever the direction.
	subs := api.Subscriptions()
	for _, desc := range []bool{false, true} {
		rows := sortSubs(subs, ui.SortOrder{Column: "expire", Descending: desc})
		if rows[2].ID != "s3" {
			t.Fatalf("desc=%v: file subscription without expiry should be last: %+v", desc, rows)
		}
		want := "s2"
		if desc {
			want = "s1"
		}
		if rows[0].ID != want {
			t.Fatalf("desc=%v: first row %s, want %s", desc, rows[0].ID, want)
		}
	}
	if rows := sortSubs(subs, ui.SortOrder{Column: "usage"}); rows[0].ID != "s1" || rows[2].ID != "s3" {
		t.Fatalf("usage order: %+v", rows)
	}
	if rows := sortSubs(subs, ui.SortOrder{}); rows[0].ID != "s1" || rows[1].ID != "s2" {
		t.Fatalf("no sort should keep the store order: %+v", rows)
	}
}

// invalidAPI makes every update fail the core's validation.
type invalidAPI struct{ *fake.Fake }

func (a *invalidAPI) UpdateSubscription(id string) error {
	return fmt.Errorf("「x」更新后的%w：bad。仍在使用上次的配置。", app.ErrInvalidConfig)
}

func TestUpdateFileSubscriptionAndViewConfig(t *testing.T) {
	api := fake.NewInstant()
	e, toasts := testEnv(api)
	p := New(e)
	tt := ui.NewTester(p.View, 900, 600)
	if err := tt.Click("更多 本地测试"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("更新"); err != nil {
		t.Fatalf("%v (menu %q)", err, tt.Menu())
	}
	// A link subscription updates as before.
	if err := tt.Click("更多 我的机场"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("更新"); err != nil {
		t.Fatal(err)
	}
	// The rows show the new time: nothing more is said.
	if len(*toasts) != 0 {
		t.Fatalf("toasts %v", *toasts)
	}

	// 查看配置 opens the read-only YAML viewer with a copy button.
	if err := tt.Click("更多 我的机场"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("查看配置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !p.raw.open || p.raw.loading || p.raw.state == nil || !tt.HasText("原始内容，未应用覆写") {
		t.Fatalf("raw dialog: %+v texts %q", p.raw, tt.Texts())
	}
	if err := tt.Click("复制"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(tt.Clipboard(), "mixed-port: 7890") {
		t.Fatalf("clipboard %q", tt.Clipboard())
	}
	if err := tt.Click("关闭"); err != nil {
		t.Fatal(err)
	}
	if p.raw.open {
		t.Fatal("raw dialog still open")
	}

	// A validation failure is the service's dialog, not a toast.
	e2, toasts2 := testEnv(&invalidAPI{fake.NewInstant()})
	p2 := New(e2)
	p2.update(model.Subscription{ID: "s1", Name: "我的机场", Source: "url"})
	if len(*toasts2) != 0 {
		t.Fatalf("validation failure must not toast: %v", *toasts2)
	}
}

// TestViewConfigFindKey: ⌘F finds in 查看配置 though the focus is on its ×.
func TestViewConfigFindKey(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet} {
		api := fake.NewInstant()
		e, _ := testEnv(api)
		e.SetForm(form)
		p := New(e)
		tt := ui.NewTester(envtest.Themed(form, p.View), 820, 1000)
		tt.Frame()
		p.openRaw(api.Subscriptions()[0])
		tt.Frame()
		tt.Advance(time.Second)
		if x, ok := tt.AccessByRole(ui.RoleButton, "关闭"); !ok || !x.Focused {
			t.Fatalf("%v: × %+v", form, x)
		}
		tt.Key(ui.Cmd, ui.KeyF)
		tt.Frame()
		tt.Type("mixed-port")
		tt.Frame()
		if n, _ := p.raw.state.FindMatches(); n == 0 {
			t.Errorf("%v: nothing found: %q", form, tt.Texts())
		}
	}
}

// phaseAPI reports the import phase the service would.
type phaseAPI struct {
	*fake.Fake
	phase string
}

func (a *phaseAPI) Status() model.Status {
	st := a.Fake.Status()
	st.ImportPhase = a.phase
	return st
}

func TestImportShowsValidationStep(t *testing.T) {
	api := &phaseAPI{Fake: fake.NewInstant(), phase: model.ImportDownloading}
	e, _ := testEnv(api)
	p := New(e)
	tt := ui.NewTester(p.View, 800, 600)
	p.imp = importDialog{open: true, use: true, url: "https://example.com/sub", phase: phaseLoading}
	tt.Frame()
	if !tt.HasText("正在下载…") {
		t.Fatalf("downloading: %q", tt.Texts())
	}
	api.phase = model.ImportValidating
	tt.Frame()
	if !tt.HasText("正在校验…") {
		t.Fatalf("validating: %q", tt.Texts())
	}
}

func TestDeepLinkPrefillsImportDialog(t *testing.T) {
	api := fake.NewInstant()
	e, _ := testEnv(api)
	arg := env.ImportURLArg("https://example.com/sub?token=x", "机场 X")
	e.Arg = func(env.Page) string { a := arg; arg = ""; return a }
	p := New(e)
	tt := ui.NewTester(p.View, 800, 600)
	if !p.imp.open || p.imp.url != "https://example.com/sub?token=x" || p.imp.name != "机场 X" || p.imp.phase != phaseIdle {
		t.Fatalf("dialog after deep link: %+v", p.imp)
	}
	if len(api.Subscriptions()) != 3 {
		t.Fatal("a deep link must not import by itself")
	}
	if !tt.HasText("从链接导入") {
		t.Fatalf("texts %q", tt.Texts())
	}
}

func TestTableShowsStates(t *testing.T) {
	api := fake.NewInstant()
	e, _ := testEnv(api)
	p := New(e)
	tt := ui.NewTester(p.View, 900, 600)
	for _, want := range []string{"我的机场", "当前", "32.5 / 200 GB", "2027-03-01", "更新失败", "本地文件", "—"} {
		if !tt.HasText(want) {
			if _, ok := tt.Find(want); !ok {
				t.Errorf("missing %q in %q", want, tt.Texts())
			}
		}
	}
}

// listAPI has the subscriptions given.
type listAPI struct {
	app.API
	subs []model.Subscription
}

func (a *listAPI) Subscriptions() []model.Subscription { return a.subs }

func (a *listAPI) Unreadable() model.Unreadable {
	return model.Unreadable{Reason: model.UnreadableWaiting, Links: []model.UnreadableItem{{ID: "e"}}}
}

// TestStatesInEveryForm: the end of a subscription, its being overdue, a
// failed update and a missing link show in the table and on a phone's cards.
func TestStatesInEveryForm(t *testing.T) {
	now := time.Now()
	api := &listAPI{API: fake.NewInstant(), subs: []model.Subscription{
		{ID: "a", Name: "过期的", Source: "url", Expire: now.Add(-time.Hour), UpdatedAt: now.Add(-10 * time.Minute)},
		{ID: "b", Name: "快到期", Source: "url", Expire: now.Add(48 * time.Hour), LastError: "timeout"},
		{ID: "c", Name: "没链接", Source: "url", NeedsURL: true},
		{ID: "e", Name: "读不到的", Source: "url", NeedsURL: true, LinkLocked: true},
		{ID: "d", Name: "更新的", Source: model.SourceAggregate, Updating: true, Current: true},
	}}
	for _, tc := range []struct {
		form         env.Form
		mac          bool
		where, avoid string
	}{
		{env.FormDesktop, true, "本机的安全存储", "凭据管理器"},
		{env.FormDesktop, false, "凭据管理器", "安全存储"},
		{env.FormTablet, false, "本机的安全存储", "凭据管理器"},
		{env.FormPhone, false, "本机的安全存储", "凭据管理器"},
	} {
		e, _ := testEnv(api)
		e.Mac, e.Windows = tc.mac, tc.form == env.FormDesktop && !tc.mac
		e.SetForm(tc.form)
		p := New(e)
		tt := ui.NewTester(envtest.Themed(tc.form, p.View), 800, 900)
		tt.Frame()
		for _, want := range []string{"已过期", env.FmtDate(now.Add(48 * time.Hour)), "更新失败", "需要重新输入链接", "链接暂时读不到", "聚合订阅", "更新中…"} {
			found := slices.ContainsFunc(tt.Texts(), func(s string) bool { return strings.Contains(s, want) })
			if !found {
				t.Errorf("form %v: missing %q in %q", tc.form, want, tt.Texts())
			}
		}
		if tip := p.needsURLTip(); !strings.Contains(tip, tc.where) || strings.Contains(tip, tc.avoid) {
			t.Errorf("form %v, mac %v: %q", tc.form, tc.mac, tip)
		}
	}
}

// TestUseFromTable: a click on a name, a double click on the row and Enter
// use a subscription; a click elsewhere on the row only chooses it.
func TestUseFromTable(t *testing.T) {
	api := &useLog{Fake: fake.NewInstant()}
	e, _ := testEnv(api)
	p := New(e)
	tt := ui.NewTester(envtest.Themed(env.FormDesktop, p.View), 900, 600)
	tt.Frame()
	press(t, tt, "本地测试")
	if got := currentID(api); got != "s3" {
		t.Fatalf("the name clicked: %s in use", got)
	}
	r, ok := tt.Find("32.5 / 200 GB")
	if !ok {
		t.Fatal("no usage")
	}
	tt.ClickAt(r.X+r.W+20, r.Y+r.H/2)
	tt.Frame()
	if got := currentID(api); got != "s3" || p.sel != 0 {
		t.Fatalf("a click on the row: %s in use, row %d chosen", got, p.sel)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := currentID(api); got != "s1" {
		t.Fatalf("Enter: %s in use", got)
	}
	// A right-click on the row has the menu of its ⋯.
	r, _ = tt.Find("本地测试")
	tt.RightClickAt(500, r.Y+r.H/2)
	tt.Frame()
	if menu := strings.Join(tt.Menu(), "|"); !strings.Contains(menu, "使用此订阅") || !strings.Contains(menu, "删除") {
		t.Fatalf("right-click: %q", menu)
	}
}

// TestImportFileToast: a file imported on the page, whose list shows it, is not
// said again; off the page it is, and so is a failure on it.
func TestImportFileToast(t *testing.T) {
	api := &failFile{Fake: fake.NewInstant()}
	e, toasts := testEnv(api)
	p := New(e)
	p.SetAsync(func(fn func()) { fn() }, func() (string, bool) { return "/tmp/x.yaml", true })
	tt := ui.NewTester(p.View, 900, 600)
	tt.Frame()
	p.importFile()
	tt.Frame()
	if !tt.HasText("更多 x.yaml") || len(*toasts) != 0 {
		t.Errorf("on the page: toasts %q, texts %q", *toasts, tt.Texts())
	}
	p.Hidden()
	p.importFile()
	if len(*toasts) != 1 || (*toasts)[0] != "已导入 x.yaml" {
		t.Errorf("off the page: toasts %q", *toasts)
	}
	*toasts = nil
	tt.Frame() // back on the page
	api.err = errors.New("不是 YAML")
	p.importFile()
	if len(*toasts) != 1 || (*toasts)[0] != "文件没有导入" {
		t.Errorf("failed on the page: toasts %q", *toasts)
	}
}

// failFile fails to import files once err is set.
type failFile struct {
	*fake.Fake
	err error
}

func (f *failFile) ImportSubscriptionFile(path string, use bool) (model.Subscription, error) {
	if f.err != nil {
		return model.Subscription{}, f.err
	}
	return f.Fake.ImportSubscriptionFile(path, use)
}

// TestImportMenu: the header's 导入 opens the menu, and closes it.
func TestImportMenu(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	var went []string
	e.Navigate = func(p env.Page, arg string) { went = append(went, string(p)+" "+arg) }
	p := New(e)
	picked := 0
	p.SetAsync(func(fn func()) { fn() }, func() (string, bool) { picked++; return "", false })
	tt := ui.NewTester(envtest.Themed(env.FormDesktop, func(c *ui.Context) { p.View(c) }), 900, 600)
	tt.Frame()
	open := func() string {
		t.Helper()
		press(t, tt, "导入")
		tt.Frame()
		return strings.Join(tt.Menu(), "|")
	}
	if menu := open(); !strings.Contains(menu, "从链接导入…") || !strings.Contains(menu, "从文件导入…") || !strings.Contains(menu, "新建聚合订阅…") {
		t.Fatalf("menu %q", menu)
	}
	if menu := open(); menu != "" {
		t.Fatalf("a second press leaves it open: %q", menu)
	}
	tt.Advance(time.Second)
	for _, item := range []string{"从链接导入…", "从文件导入…", "新建聚合订阅…"} {
		open()
		if err := tt.ChooseMenuItem(item); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if item == "从链接导入…" {
			if !p.imp.open {
				t.Error("no import dialog")
			}
			p.imp.open = false
			tt.Frame()
		}
		tt.Advance(time.Second)
	}
	if picked != 1 || len(went) != 1 {
		t.Errorf("%d files picked, went to %q", picked, went)
	}
}

// countingAPI counts UpdateAllSubscriptions calls.
type countingAPI struct {
	*fake.Fake
	updatedAll int
}

func (a *countingAPI) UpdateAllSubscriptions() error { a.updatedAll++; return nil }

// TestRefreshShortcut checks ⌘R updates every subscription (docs/design.md
// §9 主窗口快捷键), and does nothing when there are none.
func TestRefreshShortcut(t *testing.T) {
	api := &countingAPI{Fake: fake.NewInstant()}
	e, _ := testEnv(api)
	p := New(e)
	tt := ui.NewTester(p.View, 900, 600)
	tt.Key(ui.Cmd, ui.KeyR)
	tt.Frame()
	if api.updatedAll != 1 {
		t.Fatalf("⌘R should update all once, got %d", api.updatedAll)
	}
	for _, s := range api.Subscriptions() {
		if !s.Current {
			if err := api.DeleteSubscription(s.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyR)
	tt.Frame()
	if api.updatedAll != 2 {
		t.Fatalf("⌘R with one subscription should still update, got %d", api.updatedAll)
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

// TestImportFileFirstStartsCore: 「从文件导入」 of the first subscription ever
// starts the core and toasts 「已导入并启动」 (docs/design.md §8.1); with a
// subscription already there it leaves the core alone.
func TestImportFileFirstStartsCore(t *testing.T) {
	inner := fake.NewInstant()
	if err := inner.StopCore(); err != nil {
		t.Fatal(err)
	}
	api := &firstRun{API: inner}
	e, toasts := testEnv(api)
	p := New(e)
	p.SetAsync(func(fn func()) { fn() }, func() (string, bool) { return "/tmp/first.yaml", true })
	p.importFile()
	if st := api.Status(); st.Core != model.CoreRunning {
		t.Fatalf("core %s after the first import, want running", st.Core)
	}
	if len(*toasts) != 1 || (*toasts)[0] != "已导入并启动" {
		t.Fatalf("toasts %v", *toasts)
	}
	if err := inner.StopCore(); err != nil {
		t.Fatal(err)
	}
	p.SetAsync(nil, func() (string, bool) { return "/tmp/second.yaml", true })
	p.importFile()
	if st := api.Status(); st.Core != model.CoreStopped {
		t.Fatalf("core %s after a later import, want stopped", st.Core)
	}
	if (*toasts)[len(*toasts)-1] != "已导入 second.yaml" {
		t.Fatalf("toasts %v", *toasts)
	}
}

// failingStart is the API of a first import whose core start fails.
type failingStart struct {
	firstRun
	starts int
}

func (f *failingStart) Status() model.Status {
	st := f.firstRun.Status()
	st.Core = model.CoreStopped
	if f.starts > 0 {
		st.Core, st.CoreError = model.CoreError, "permission denied"
	}
	return st
}

func (f *failingStart) ImportSubscriptionURL(url, name, ua string, viaProxy, use bool) (model.Subscription, error) {
	f.starts++ // the service starts the core with the first subscription
	f.imported = true
	return f.API.ImportSubscriptionURL(url, name, ua, viaProxy, use)
}

func (f *failingStart) StartCore() error {
	f.starts++
	return errors.New("permission denied")
}

// TestImportFirstCoreDoesNotStart: the dialog closes, since the subscription
// is there, a toast says the core did not start, and it is started once.
func TestImportFirstCoreDoesNotStart(t *testing.T) {
	api := &failingStart{firstRun: firstRun{API: fake.NewInstant()}}
	e, toasts := testEnv(api)
	p := New(e)
	p.SetAsync(func(fn func()) { fn() }, nil)
	p.imp = importDialog{open: true, url: "https://example.com/sub", name: "新机场", use: true}
	tt := ui.NewTester(p.View, 800, 600)
	press(t, tt, "导入")
	if p.imp.phase == phaseError || api.starts != 1 {
		t.Errorf("phase %d (%s), %d starts", p.imp.phase, p.imp.err, api.starts)
	}
	if len(*toasts) != 1 || (*toasts)[0] != "已导入 新机场，但内核没有启动" {
		t.Errorf("toasts %v", *toasts)
	}
}

// The service's error starts by saying what the title does, in each language.
func TestImportedNotStartedSaysItOnce(t *testing.T) {
	defer i18n.SetLang(i18n.Lang())
	for lang, want := range map[string]string{
		"zh": "已导入 A，但内核没有启动 | boom。可在「日志」中查看详情，或重新启动。",
		"en": "Imported A, but the core did not start | boom. See Logs for details, or start it again.",
	} {
		i18n.SetLang(lang)
		err := fmt.Errorf(i18n.T("内核启动失败：%v。可在「日志」中查看详情，或重新启动。"), "boom")
		if got := importedNotStarted("A", err); got.Title+" | "+got.Detail != want {
			t.Errorf("%+v, want %q", got, want)
		}
	}
}

// noCoreAPI has a manual node and no subscription in use; the core fails to
// start with the first one saved.
type noCoreAPI struct {
	app.API
	saved string
}

func (f *noCoreAPI) Status() model.Status {
	st := f.API.Status()
	st.HasSubscriptions, st.CurrentSubscription, st.Core = true, f.saved, model.CoreStopped
	if f.saved != "" {
		st.Core, st.CoreError = model.CoreError, "permission denied"
	}
	return st
}

func (f *noCoreAPI) ImportSubscriptionURL(url, name, ua string, viaProxy, use bool) (model.Subscription, error) {
	s, err := f.API.ImportSubscriptionURL(url, name, ua, viaProxy, use)
	f.saved = s.ID
	return s, err
}

func (f *noCoreAPI) ImportSubscriptionFile(path string, use bool) (model.Subscription, error) {
	s, err := f.API.ImportSubscriptionFile(path, use)
	f.saved = s.ID
	return s, err
}

func (f *noCoreAPI) SaveAggregate(in model.Subscription, spec model.AggregateSpec, use bool) (model.Subscription, error) {
	s, err := f.API.SaveAggregate(in, spec, use)
	f.saved = s.ID
	return s, err
}

// TestSavedButCoreDoesNotStart: every way to the first subscription says that
// the core did not start with it, also when manual nodes were there before.
func TestSavedButCoreDoesNotStart(t *testing.T) {
	const want = "，但内核没有启动"
	setup := func() (*Page, *[]string) {
		e, toasts := testEnv(&noCoreAPI{API: fake.NewInstant()})
		p := New(e)
		p.SetAsync(func(fn func()) { fn() }, func() (string, bool) { return "/tmp/a.yaml", true })
		return p, toasts
	}
	check := func(name string, toasts []string) {
		t.Helper()
		if len(toasts) != 1 || !strings.HasSuffix(toasts[0], want) {
			t.Errorf("%s: toasts %q", name, toasts)
		}
	}
	p, toasts := setup()
	p.imp = importDialog{open: true, url: "https://example.com/sub", name: "新机场"}
	p.doImport()
	ui.NewTester(p.View, 800, 600).Frame()
	check("link", *toasts)

	p, toasts = setup()
	p.importFile()
	check("file", *toasts)

	p, toasts = setup()
	p.openAggregate(nil)
	p.agg.name = "聚合"
	p.agg.sources[0].url = "https://example.com/sub"
	p.saveAggregate()
	if p.agg.open {
		t.Errorf("the editor stays open: %s", p.agg.err)
	}
	check("aggregate", *toasts)
}

// slowFirst is the fake without a subscription, whose service starts the core
// with the first one, as the real one does.
type slowFirst struct {
	*fake.Fake
	mu       sync.Mutex
	imported bool
	starts   int
}

func (f *slowFirst) Status() model.Status {
	st := f.Fake.Status()
	f.mu.Lock()
	defer f.mu.Unlock()
	st.HasSubscriptions = f.imported
	return st
}

func (f *slowFirst) add(sub model.Subscription, err error) (model.Subscription, error) {
	f.mu.Lock()
	f.imported = true
	f.mu.Unlock()
	if err == nil {
		err = f.StartCore()
	}
	return sub, err
}

func (f *slowFirst) StartCore() error {
	f.mu.Lock()
	f.starts++
	f.mu.Unlock()
	return f.Fake.StartCore()
}

// TestImportThenCancelStart: the user cancels the start of the core that the
// first import set off. The core is not started again, nothing says that it
// failed or runs, and the subscription is there.
func TestImportThenCancelStart(t *testing.T) {
	for _, file := range []bool{false, true} {
		t.Run(fmt.Sprintf("file %v", file), func(t *testing.T) {
			api := &slowFirst{Fake: fake.NewInstant()}
			if err := api.StopCore(); err != nil {
				t.Fatal(err)
			}
			n := len(api.Subscriptions())
			api.Delay = time.Minute // of the start: it ends by being cancelled
			defer api.OnChange(func(topic app.Topic) {
				if topic == app.TopicStatus && api.Status().Core == model.CoreStarting {
					_ = api.CancelStart()
				}
			})()
			over, _ := testEnv(instantImport{api})
			var r Imported
			var err error
			if file {
				r, err = ImportFile(over, "/tmp/a.yaml", true)
			} else {
				r, err = ImportLink(over, Link{URL: "https://example.com/sub", Name: "新机场", Use: true})
			}
			if err != nil || r.Started || r.StartErr != nil {
				t.Errorf("%+v, %v", r, err)
			}
			if st := api.Status(); st.Core != model.CoreStopped || api.starts != 1 {
				t.Errorf("core %s after %d starts", st.Core, api.starts)
			}
			if subs := api.Subscriptions(); len(subs) != n+1 || !subs[n].Current || subs[n].ID != r.Sub.ID {
				t.Errorf("subscriptions %+v", subs)
			}

			// What the page says of it: nothing on 订阅.
			e, toasts := testEnv(api)
			p := New(e)
			p.shown = true
			p.imported(0, true, r, nil)
			ToastFile(e, "/tmp/a.yaml", r, nil, true)
			if len(*toasts) != 0 {
				t.Errorf("toasts %q", *toasts)
			}
		})
	}
}

// instantImport adds subscriptions without the fake's delay, which is the
// start's.
type instantImport struct{ *slowFirst }

func (f instantImport) quick(add func() (model.Subscription, error)) (model.Subscription, error) {
	delay := f.Delay
	f.Delay = 0
	sub, err := add()
	f.Delay = delay
	return f.add(sub, err)
}

func (f instantImport) ImportSubscriptionURL(url, name, ua string, viaProxy, use bool) (model.Subscription, error) {
	return f.quick(func() (model.Subscription, error) { return f.Fake.ImportSubscriptionURL(url, name, ua, viaProxy, use) })
}

func (f instantImport) ImportSubscriptionFile(path string, use bool) (model.Subscription, error) {
	return f.quick(func() (model.Subscription, error) { return f.Fake.ImportSubscriptionFile(path, use) })
}

func TestRevealInFolderForURLAndFileSubscriptions(t *testing.T) {
	api := fake.NewInstant()
	e, _ := testEnv(api)
	p := New(e)
	var revealed []string
	p.reveal = func(path string) { revealed = append(revealed, path) }
	tt := ui.NewTester(p.View, 900, 600)

	// URL subscription ("我的机场", ID "s1") reveals <ConfigDir>/profiles/s1.yaml.
	if err := tt.Click("更多 我的机场"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("在访达中显示"); err != nil {
		t.Fatalf("URL subscription reveal menu failed: %v (menu %q)", err, tt.Menu())
	}
	wantURL := filepath.Join(api.ConfigDir(), "profiles", "s1.yaml")
	if len(revealed) != 1 || revealed[0] != wantURL {
		t.Fatalf("revealed = %v, want [%q]", revealed, wantURL)
	}

	// File subscription ("本地测试", ID "s3") still reveals its original FilePath.
	if err := tt.Click("更多 本地测试"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("在访达中显示"); err != nil {
		t.Fatalf("file subscription reveal menu failed: %v", err)
	}
	if len(revealed) != 2 || revealed[1] != "/Users/me/config.yaml" {
		t.Fatalf("revealed = %v, want second /Users/me/config.yaml", revealed)
	}

	// Linux uses 在文件管理器中显示, Windows uses 在资源管理器中显示.
	e.Mac, e.Linux = false, true
	tt.Frame()
	if err := tt.Click("更多 我的机场"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("在文件管理器中显示"); err != nil {
		t.Fatalf("linux reveal label missing: %v (menu %q)", err, tt.Menu())
	}

	// NeedsURL subscriptions have no downloaded file yet.
	if got := subRevealPath(model.Subscription{ID: "s9", Source: "url", NeedsURL: true}, "/cfg"); got != "" {
		t.Fatalf("NeedsURL sub should not have reveal path, got %q", got)
	}
}

// TestRawFollowsLook: the text of a subscription is on the ground of code,
// also when the appearance changes under it.
func TestRawFollowsLook(t *testing.T) {
	for _, dark := range []bool{false, true} {
		var ground, key ui.Color
		api := fake.NewInstant()
		e, _ := testEnv(api)
		p := New(e)
		tt := ui.NewTesterWith(envtest.Themed(env.FormDesktop, func(c *ui.Context) {
			ground, key = env.CodeTheme(c).Background, env.CodeTheme(c).Tokens[editor.TokenProperty].Color
			p.View(c)
		}), 1000, 760, ui.TesterOptions{Dark: !dark, Preferences: ui.Preferences{ReduceMotion: true}})
		tt.Frame()
		p.openRaw(api.Subscriptions()[0])
		tt.Frame()
		tt.SetDark(dark)
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		grounds, keys, img := 0, 0, tt.Image()
		for y := 250; y < 450; y++ { // the middle of the dialog
			for x := 200; x < 800; x++ {
				px := img.RGBAAt(x, y)
				switch (ui.Color{R: px.R, G: px.G, B: px.B, A: px.A}) {
				case ground:
					grounds++
				case key:
					keys++
				}
			}
		}
		if grounds < 60000 || keys == 0 {
			t.Errorf("dark=%v: %d pixels of the ground %v, %d of keys %v", dark, grounds, ground, keys, key)
		}
	}
}

// TestBannerDoesAllRefused: 重试 of the banner does all that one answer of the
// user's, or of a keychain that does not ask, kept from being done; not what an
// earlier answer was for.
func TestBannerDoesAllRefused(t *testing.T) {
	a := envtest.NewLocked()
	a.SetUnreadable(model.Unreadable{Reason: model.UnreadableWaiting, Links: []model.UnreadableItem{{ID: "s1", Name: "我的机场"}}}, 0)
	e, toasts := testEnv(a)
	var yes func()
	e.ConfirmOnce = func(_, _, _, _ string, ok func()) {
		if yes == nil { // the shell drops another while one is up
			yes = ok
		}
	}
	answer := func(ask func() error) {
		t.Helper()
		if yes == nil {
			t.Fatal("not asked")
		}
		a.Ask = ask
		ok := yes
		yes = nil
		ok()
	}
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 800)
	tt.Frame()
	subs := a.Subscriptions()
	at := func(i int) time.Time { return a.Subscriptions()[i].UpdatedAt }

	p.update(subs[1]) // which the server does not answer
	answer(a.Refuse)
	p.update(subs[0])
	p.update(subs[2])
	answer(a.Refuse)
	tt.Frame()
	if !p.refused.Any() || len(*toasts) != 0 {
		t.Fatalf("refused %v, told %q", p.refused.Any(), *toasts)
	}
	press(t, tt, "重试")
	answer(nil)
	if at(0).Equal(subs[0].UpdatedAt) || at(2).Equal(subs[2].UpdatedAt) || a.Subscriptions()[1].LastError != subs[1].LastError || yes != nil || p.refused.Any() {
		t.Errorf("updated %v, %v, tried the other: %q, asked again %v", at(0), at(2), a.Subscriptions()[1].LastError, yes != nil)
	}

	a.SetUnreadable(model.Unreadable{Reason: model.UnreadableWaiting, Links: []model.UnreadableItem{{ID: "s1", Name: "我的机场"}}}, 0)
	var did []string
	for _, name := range []string{"x", "y", "x"} {
		p.refuses(name)(&app.AuthError{Permission: perm.Keychain, State: perm.Blocked}, func() { did = append(did, name) })
	}
	if p.refused.Retry(); !slices.Equal(did, []string{"y", "x"}) {
		t.Errorf("a keychain that does not ask: did %q", did)
	}
}
