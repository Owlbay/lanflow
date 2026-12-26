package subs

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// clipPage is a page whose clipboard holds clip, and how often it was read.
func clipPage(t *testing.T, form env.Form, clip string) (p *Page, tt *ui.Tester, reads *int) {
	t.Helper()
	e, _ := testEnv(fake.NewInstant())
	e.SetForm(form)
	p = New(e)
	reads = new(int)
	read := p.readClip
	p.readClip = func(c *ui.Context) string { *reads++; return read(c) }
	w, h := 1000, 900
	if form == env.FormPhone {
		w, h = 390, 844
	}
	tt = ui.NewTester(envtest.Themed(form, p.View), w, h)
	tt.SetClipboard(clip)
	tt.Frame()
	return p, tt, reads
}

// TestClipboardReadByPasteOnly: however 从链接导入 opens, and whatever is done in
// it, the clipboard is read once 粘贴 is pressed and not before (iOS and Android
// tell the user of each time).
func TestClipboardReadByPasteOnly(t *testing.T) {
	const clip = " https://example.com/from-clipboard\n"
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		for name, open := range map[string]func(t *testing.T, p *Page, tt *ui.Tester){
			"menu": func(t *testing.T, p *Page, tt *ui.Tester) {
				if p.e.Phone { // its button is in the shell
					p.openImport()
					return
				}
				press(t, tt, "导入")
				if err := tt.ChooseMenuItem("从链接导入…"); err != nil {
					t.Fatal(err)
				}
			},
			"link":    func(_ *testing.T, p *Page, _ *ui.Tester) { arg(p, "import-url") },
			"first":   func(_ *testing.T, p *Page, _ *ui.Tester) { arg(p, env.ImportFirst) },
			"no link": func(_ *testing.T, p *Page, _ *ui.Tester) { arg(p, env.ImportNoLink) },
		} {
			t.Run(fmt.Sprintf("%v/%s", form, name), func(t *testing.T) {
				p, tt, reads := clipPage(t, form, clip)
				open(t, p, tt)
				settle(tt)
				if !p.imp.open || p.imp.url != "" {
					t.Fatalf("opened: %+v", p.imp)
				}
				press(t, tt, "高级")
				settle(tt)
				if *reads != 0 {
					t.Fatalf("the clipboard was read %d times before 粘贴", *reads)
				}
				press(t, tt, "粘贴")
				settle(tt)
				if *reads != 1 || p.imp.url != strings.TrimSpace(clip) || p.imp.err != "" {
					t.Errorf("after 粘贴: read %d times, %+v", *reads, p.imp)
				}
			})
		}
	}
}

func arg(p *Page, a string) {
	p.e.Arg = func(env.Page) string { was := a; a = ""; return was }
}

func settle(tt *ui.Tester) {
	for range 3 {
		tt.Frame()
		tt.Advance(500 * time.Millisecond)
	}
	tt.Frame()
}

// TestClipboardReadInOnePlace: nothing in this package but Page.readClip reads
// the clipboard.
func TestClipboardReadInOnePlace(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var in []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for range strings.Count(string(src), "ReadClipboard(") {
			in = append(in, f)
		}
	}
	if !slices.Equal(in, []string{"page.go"}) {
		t.Errorf("the clipboard is read in %q", in)
	}
}

// TestPasteWithoutLink: a clipboard without a link leaves what was typed, and
// the link's row says so until it is edited.
func TestPasteWithoutLink(t *testing.T) {
	const says = "剪贴板里没有订阅链接"
	for _, clip := range []string{"", "hello", "ftp://example.com/sub"} {
		p, tt, _ := clipPage(t, env.FormDesktop, clip)
		p.openImport()
		p.imp.url = "https://typed.example"
		press(t, tt, "粘贴")
		in, _ := tt.AccessByRole(ui.RoleTextField, "订阅链接")
		if p.imp.url != "https://typed.example" || !tt.HasText(says) || !in.Invalid {
			t.Fatalf("%q: link %q, marked %v, %q", clip, p.imp.url, in.Invalid, tt.Texts())
		}
		press(t, tt, "粘贴") // and says so again
		if !tt.HasText(says) {
			t.Errorf("%q: not said again", clip)
		}
		tt.SetClipboard("https://example.com/sub")
		press(t, tt, "粘贴")
		if p.imp.url != "https://example.com/sub" || tt.HasText(says) {
			t.Errorf("%q, then a link: %q, %q", clip, p.imp.url, tt.Texts())
		}
	}
}

// TestImportNeedsLink: 导入 does nothing without a link.
func TestImportNeedsLink(t *testing.T) {
	p, tt, _ := clipPage(t, env.FormDesktop, "")
	p.openImport()
	for _, url := range []string{"", "  "} {
		p.imp.url = url
		settle(tt)
		if b, ok := tt.AccessByRole(ui.RoleButton, "取消"); !ok || b.Disabled {
			t.Errorf("%q: 取消 %+v", url, b)
		}
		if !disabled(tt, "导入") {
			t.Errorf("%q: 导入 can be pressed", url)
		}
	}
	p.imp.url = "a"
	settle(tt)
	if disabled(tt, "导入") {
		t.Error("导入 cannot be pressed with a link")
	}
}

// disabled reports whether the last button called label is.
func disabled(tt *ui.Tester, label string) (off bool) {
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == label {
			off = a.Disabled
		}
	}
	return off
}

// TestImportAdvanced: 高级 holds User-Agent and 通过代理下载, and shows them once
// pressed; what is in it goes with the import.
func TestImportAdvanced(t *testing.T) {
	p, tt, _ := clipPage(t, env.FormDesktop, "")
	p.openImport()
	settle(tt)
	fold := func() ui.AccessInfo { a, _ := tt.AccessByRole(ui.RoleButton, "高级"); return a }
	if tt.HasText("User-Agent") || tt.HasText("通过代理下载") || fold().Expanded {
		t.Fatalf("closed: %+v, %q", fold(), tt.Texts())
	}
	press(t, tt, "高级")
	settle(tt)
	if !tt.HasText("User-Agent") || !tt.HasText("通过代理下载") || !fold().Expanded {
		t.Fatalf("open: %+v, %q", fold(), tt.Texts())
	}
	click := func(role ui.Role, name string) {
		t.Helper()
		clickAccess(t, tt, role, name, 0)
		settle(tt)
	}
	click(ui.RoleTextField, "User-Agent")
	tt.Type("curl")
	click(ui.RoleSwitch, "通过代理下载")
	press(t, tt, "高级")
	settle(tt)
	if tt.HasText("User-Agent") || p.imp.ua != "curl" || !p.imp.viaProxy {
		t.Errorf("closed again: %+v", p.imp)
	}
}

// TestEditDialogRows: 编辑订阅 has every setting of a link's subscription, a
// file's only its name; what is wrong shows in the row it is about, both at once,
// and nothing is saved.
func TestEditDialogRows(t *testing.T) {
	const badLink, badTime = "链接须以 http:// 或 https:// 开头。", "下载超时须为 1–600 之间的秒数，或留空。"
	p, tt, _ := clipPage(t, env.FormDesktop, "")
	api := p.e.API
	p.openEdit(api.Subscriptions()[0])
	settle(tt)
	all := []string{"链接", "自动更新", "通过代理更新", "User-Agent", "下载超时（秒）"}
	for _, label := range all {
		if !tt.HasText(label) {
			t.Errorf("no %s", label)
		}
	}
	was := api.Subscriptions()[0]
	p.edit.url, p.edit.timeout = "abc", "601"
	settle(tt)
	press(t, tt, "保存")
	settle(tt)
	link, _ := tt.AccessByRole(ui.RoleTextField, "链接")
	timeout, _ := tt.AccessByRole(ui.RoleTextField, "下载超时（秒）")
	if !p.edit.open || !tt.HasText(badLink) || !tt.HasText(badTime) || !link.Invalid || !timeout.Invalid || !reflect.DeepEqual(api.Subscriptions()[0], was) {
		t.Fatalf("two wrong: %+v %+v %q", link, timeout, tt.Texts())
	}
	if err := func() error {
		clickAccess(t, tt, ui.RoleMenuButton, "自动更新", 0)
		return tt.ChooseMenuItem("每 6 小时")
	}(); err != nil {
		t.Fatal(err)
	}
	p.edit.url, p.edit.timeout = "https://example.com/new", "45"
	settle(tt)
	press(t, tt, "保存")
	if now := api.Subscriptions()[0]; p.edit.open || now.URL != "https://example.com/new" || now.TimeoutSec != 45 || now.AutoUpdateHours != 6 {
		t.Errorf("saved: %+v", now)
	}
	for _, s := range api.Subscriptions() {
		if s.Source != "file" {
			continue
		}
		p.openEdit(s)
		settle(tt)
		for _, label := range all {
			if _, ok := tt.AccessByRole(ui.RoleTextField, label); ok || tt.HasText("通过代理更新") {
				t.Errorf("a file has %s", label)
			}
		}
		p.edit.name = " "
		settle(tt)
		if !disabled(tt, "保存") {
			t.Error("a name is needed")
		}
	}
}

// editAPI saves an edited subscription, or fails with err.
type editAPI struct {
	app.API
	err error
}

func (a *editAPI) EditSubscription(s model.Subscription) error {
	if a.err != nil {
		return a.err
	}
	return a.API.EditSubscription(s)
}

// TestEditDialogSaving: 编辑订阅 stays, and takes nothing more, until it is saved.
// When that fails it says why over its buttons with what was typed still in it,
// until that is edited or saved again.
func TestEditDialogSaving(t *testing.T) {
	const why = "保存订阅失败：磁盘已满"
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		t.Run(fmt.Sprint(form), func(t *testing.T) {
			api := &editAPI{API: fake.NewInstant(), err: errors.New(why)}
			e, toasts := testEnv(api)
			e.SetForm(form)
			var jobs []func()
			e.RunThen = func(job func() error, done func(error)) { jobs = append(jobs, func() { done(job()) }) }
			p := New(e)
			w, h := 1000, 900
			if form == env.FormPhone {
				w, h = 390, 844
			}
			tt := ui.NewTester(envtest.Themed(form, p.View), w, h)
			settle(tt)
			finish := func() {
				t.Helper()
				if len(jobs) != 1 {
					t.Fatalf("%d saves", len(jobs))
				}
				jobs[0]()
				jobs = nil
				settle(tt)
			}
			was := api.Subscriptions()[0]
			p.openEdit(was)
			settle(tt)
			p.edit.name, p.edit.url, p.edit.timeout = "新名称", "https://example.com/new", "45"
			settle(tt)
			typed := p.edit.form()
			press(t, tt, "保存")
			settle(tt)
			tt.Key(0, ui.KeyEnter)
			tt.Key(0, ui.KeyEscape)
			settle(tt)
			if no, _ := tt.AccessByRole(ui.RoleButton, "取消"); !p.edit.open || !tt.HasText("正在保存") || !no.Disabled {
				t.Fatalf("while it saves: open %v, 取消 %+v, %q", p.edit.open, no, tt.Texts())
			}
			finish()
			said, ok := tt.Find(why)
			if ok := ok && said.Y+said.H <= access(t, tt, ui.RoleButton, "保存", 0).Bounds.Y; !ok || !p.edit.open || p.edit.form() != typed || len(*toasts) != 0 {
				t.Fatalf("failed: said at %+v (%v), %+v, notes %q", said, ok, p.edit, *toasts)
			}
			p.edit.name = "新名"
			settle(tt)
			if tt.HasText(why) {
				t.Error("still says why the one before failed")
			}
			press(t, tt, "保存")
			finish()
			if !tt.HasText(why) {
				t.Errorf("failed again: %q", tt.Texts())
			}
			api.err = nil
			press(t, tt, "保存")
			settle(tt)
			if tt.HasText(why) {
				t.Error("says why it failed while it saves again")
			}
			finish()
			if now := api.Subscriptions()[0]; p.edit.open || len(*toasts) != 0 || now.Name != "新名" || now.URL != typed.url || now.TimeoutSec != 45 {
				t.Errorf("saved: open %v, %+v, notes %q", p.edit.open, now, *toasts)
			}

			// It fails once another one is edited, or the page is gone.
			api.err = errors.New(why)
			for _, away := range []bool{false, true} {
				*toasts = nil
				p.openEdit(was)
				settle(tt)
				press(t, tt, "保存")
				if away {
					p.Hidden()
				} else {
					p.openEdit(api.Subscriptions()[1])
				}
				jobs[0]()
				jobs = nil
				if !slices.Equal(*toasts, []string{"「" + was.Name + "」没有保存"}) || !p.edit.open || p.edit.saving || (p.edit.fail != "") != away {
					t.Errorf("away %v: notes %q, %+v", away, *toasts, p.edit)
				}
				settle(tt)
			}
		})
	}
}

// TestRowMenuOrder: the ⋯ of a subscription holds what is done with it, what it
// is made of, and 删除 last; 打开官网 only where there is a site.
func TestRowMenuOrder(t *testing.T) {
	p, tt, _ := clipPage(t, env.FormDesktop, "")
	for _, s := range p.e.API.Subscriptions() {
		clickAccess(t, tt, ui.RoleMenuButton, "更多 "+s.Name, 0)
		want := []string{"使用此订阅"}
		if p.e.CanUpdate(s) {
			want = append(want, "更新")
		}
		want = append(want, "编辑…", "编辑覆写…", "查看配置", "复制链接")
		if s.HomePage != "" {
			want = append(want, "打开官网")
		}
		want = append(want, "在访达中显示", "删除")
		got := slices.DeleteFunc(slices.Clone(tt.Menu()), func(s string) bool { return strings.Trim(s, "-—") == "" })
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", s.Name, got, want)
		}
		tt.CloseMenu()
		settle(tt)
	}
}

// aggregateDialogs is an aggregate editor to open the dialogs of.
func aggregateDialogs(t *testing.T) (*aggEditor, *ui.Tester) {
	t.Helper()
	p, tt, _ := clipPage(t, env.FormDesktop, "")
	p.openAggregate(nil)
	settle(tt)
	return &p.agg, tt
}

// TestAutoDialogErrors: each pattern that does not compile is marked, whatever
// else in the editor is not filled in yet, and nothing is taken over.
func TestAutoDialogErrors(t *testing.T) {
	d, tt := aggregateDialogs(t)
	d.dlg.openAuto(d.spec)
	d.dlg.autoInc, d.dlg.autoExc = "(", "["
	settle(tt)
	was := d.spec.Exclude
	press(t, tt, "保存")
	settle(tt)
	for _, name := range []string{"保留正则", "排除正则"} {
		if in, _ := tt.AccessByRole(ui.RoleTextField, name); !in.Invalid {
			t.Errorf("%s is not marked", name)
		}
	}
	if !d.dlg.auto || d.spec.Include != "" || d.spec.Exclude != was {
		t.Fatalf("taken over: %q %q", d.spec.Include, d.spec.Exclude)
	}
	d.dlg.autoInc = "香港"
	press(t, tt, "恢复默认排除")
	press(t, tt, "保存")
	if d.dlg.auto || d.spec.Include != "香港" || d.spec.Exclude != profile.DefaultAggregateExclude {
		t.Errorf("saved: open %v, %q %q", d.dlg.auto, d.spec.Include, d.spec.Exclude)
	}
}

// TestBatchDialogErrors: a replacement without a pattern, or with one that does
// not compile, is marked in its row; one left empty is dropped, and 删除 takes
// away its own.
func TestBatchDialogErrors(t *testing.T) {
	d, tt := aggregateDialogs(t)
	d.dlg.openBatch(d.spec)
	d.dlg.renames = []model.RenameRule{{Pattern: "a", Replace: "b"}, {Replace: "x"}, {Pattern: "("}, {}}
	settle(tt)
	press(t, tt, "应用")
	settle(tt)
	for i, bad := range []bool{false, true, true, false} {
		if in := access(t, tt, ui.RoleTextField, "查找", i); in.Invalid != bad {
			t.Errorf("row %d is marked: %v", i, in.Invalid)
		}
	}
	if !d.dlg.batch || len(d.spec.Renames) != 0 {
		t.Fatalf("applied: %+v", d.spec.Renames)
	}
	clickAccess(t, tt, ui.RoleButton, "删除", 1)
	settle(tt)
	for i, bad := range []bool{false, true, false} { // what is wrong stays with its row
		if in := access(t, tt, ui.RoleTextField, "查找", i); in.Invalid != bad {
			t.Errorf("one gone, row %d is marked: %v", i, in.Invalid)
		}
	}
	clickAccess(t, tt, ui.RoleButton, "删除", 1)
	settle(tt)
	press(t, tt, "应用")
	if want := []model.RenameRule{{Pattern: "a", Replace: "b"}}; d.dlg.batch || !slices.Equal(d.spec.Renames, want) {
		t.Errorf("applied: open %v, %+v", d.dlg.batch, d.spec.Renames)
	}
}

// TestBatchDialogRemove: with one of the replacements gone, the caret and what ⌘Z
// takes back stay with the one that was typed in, or go with it.
func TestBatchDialogRemove(t *testing.T) {
	rules := func(s ...string) (r []model.RenameRule) {
		for _, p := range s {
			r = append(r, model.RenameRule{Pattern: p, Replace: "to " + strings.Trim(p, "?!")})
		}
		return r
	}
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		for gone, want := range []struct{ typed, undone []model.RenameRule }{
			{rules("two?!", "three"), rules("two", "three")},
			{rules("one", "three"), rules("one", "three")},
			{rules("one", "two?!"), rules("one", "two")},
		} {
			t.Run(fmt.Sprintf("%v/%d", form, gone), func(t *testing.T) {
				p, tt, _ := clipPage(t, form, "")
				p.openAggregate(nil)
				settle(tt)
				d := &p.agg
				d.spec.Renames = rules("one", "two", "three")
				d.dlg.openBatch(d.spec)
				settle(tt)
				clickAccess(t, tt, ui.RoleTextField, "查找", 1)
				tt.Key(0, ui.KeyEnd)
				tt.Type("?")
				settle(tt)
				clickAccess(t, tt, ui.RoleButton, "删除", gone)
				settle(tt)
				tt.Type("!")
				settle(tt)
				if !slices.Equal(d.dlg.renames, want.typed) {
					t.Fatalf("typed: %+v, want %+v", d.dlg.renames, want.typed)
				}
				for range 4 {
					tt.Key(ui.Cmd, ui.KeyZ)
					settle(tt)
				}
				if !slices.Equal(d.dlg.renames, want.undone) {
					t.Errorf("undone: %+v, want %+v", d.dlg.renames, want.undone)
				}
			})
		}
	}
}

// TestGroupDialogRuleSets: a rule set typed is added by 添加 and by Return, once,
// and its × takes it away; the group is saved with what is left. A built-in
// group has neither filter nor rule sets.
func TestGroupDialogRuleSets(t *testing.T) {
	d, tt := aggregateDialogs(t)
	d.dlg.openGroup(d.spec, -1)
	settle(tt)
	if !disabled(tt, "保存") {
		t.Error("saves without a name")
	}
	clickAccess(t, tt, ui.RoleTextField, "名称", 0)
	tt.Type("工作")
	clickAccess(t, tt, ui.RoleTextField, "添加规则集", 0)
	tt.Type("Netflix")
	press(t, tt, "添加")
	for _, ref := range []string{"geoip:us", "netflix"} {
		clickAccess(t, tt, ui.RoleTextField, "添加规则集", 0)
		tt.Type(ref)
		tt.Key(0, ui.KeyEnter)
		settle(tt)
	}
	if want := []string{"geosite:netflix", "geoip:us"}; !d.dlg.group || !slices.Equal(d.dlg.gRules, want) {
		t.Fatalf("rule sets %q, want %q", d.dlg.gRules, want)
	}
	clickAccess(t, tt, ui.RoleButton, "移除 geosite:netflix", 0)
	settle(tt)
	press(t, tt, "保存")
	if g := d.spec.Groups[len(d.spec.Groups)-1]; d.dlg.group || g.Name != "工作" || !slices.Equal(g.Rules, []string{"geoip:us"}) {
		t.Fatalf("saved: %+v", g)
	}
	d.dlg.openGroup(d.spec, d.groupIndex("ads"))
	settle(tt)
	if tt.HasText("添加规则集") || tt.HasText("节点筛选（正则，可选）") {
		t.Errorf("a built-in group: %q", tt.Texts())
	}
}

// TestLibraryAdds: a rule set pressed in 规则库 is a rule of the group in its
// first row at once, says 已添加 and is not added again; × closes.
func TestLibraryAdds(t *testing.T) {
	d, tt := aggregateDialogs(t)
	d.dlg.openLib()
	d.dlg.libQ = "netflix"
	settle(tt)
	clickAccess(t, tt, ui.RolePopUpButton, "目标代理组", 0)
	settle(tt)
	_, ids := d.targetChoices()
	labels, _ := d.targetChoices()
	n := len(labels) - 1
	tt.Type(labels[n])
	settle(tt)
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if d.dlg.libTarget != labels[n] {
		t.Fatalf("target %q, want %q", d.dlg.libTarget, labels[n])
	}
	for range 2 {
		clickAccess(t, tt, ui.RoleButton, "geosite:netflix", 0)
		settle(tt)
	}
	if len(d.spec.Rules) != 1 || d.spec.Rules[0].Target != ids[n] || !tt.HasText("已添加") {
		t.Fatalf("rules %+v, %q", d.spec.Rules, tt.Texts())
	}
	clickAccess(t, tt, ui.RoleButton, "关闭", 0)
	settle(tt)
	if d.dlg.lib {
		t.Error("still open")
	}
}
