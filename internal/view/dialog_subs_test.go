package view

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/view/env"
)

// subsDialogs are the dialogs of 订阅 and of the aggregate editor, on every
// form, with the title of each.
var subsDialogs = []checkedDialog{
	{title: "从链接导入", snapshot: snapshot{name: "dialog-subs-import", page: env.Subs, arg: "import-url", prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		settlePhone(tt)
		click(t, tt, i18n.T("高级"))
	}}},
	{title: "从链接导入", snapshot: snapshot{name: "dialog-subs-paste", page: env.Subs, arg: "import-url", prep: func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		tt.SetClipboard("hello")
		settlePhone(tt)
		click(t, tt, i18n.T("粘贴"))
	}}},
	{title: "编辑订阅", snapshot: snapshot{name: "dialog-subs-edit", page: env.Subs, prep: subMenu("备用机场", "编辑…")}},
	{title: "备用机场", snapshot: snapshot{name: "dialog-subs-config", page: env.Subs, prep: subMenu("备用机场", "查看配置")}},
	{title: "订阅链接 #1", snapshot: snapshot{name: "dialog-agg-source-link", page: env.Aggregate, prep: sourceDialog("订阅链接", "#1")}},
	{title: "节点链接 #2", snapshot: snapshot{name: "dialog-agg-source-nodes", page: env.Aggregate, prep: sourceDialog("节点链接", "#2")}},
	{title: "已有订阅 #3", snapshot: snapshot{name: "dialog-agg-source-sub", page: env.Aggregate, prep: sourceDialog("已有订阅", "#3")}},
	{title: "自动处理", snapshot: snapshot{name: "dialog-agg-auto", page: env.Aggregate, prep: aggregateDialog("自动处理")}},
	{title: "批量编辑", snapshot: snapshot{name: "dialog-agg-batch", page: env.Aggregate, prep: aggregateDialog("生成配置", "批量编辑")}},
	{title: "添加自定义分组", snapshot: snapshot{name: "dialog-agg-group", page: env.Aggregate, prep: func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		aggregateDialog("自定义分组", "添加自定义分组")(t, api, s, tt)
		for _, ref := range []string{"netflix", "geoip:us"} {
			click(t, tt, i18n.T("添加规则集"))
			tt.Type(ref)
			click(t, tt, i18n.T("添加"))
			settlePhone(tt)
		}
	}}},
	{title: "规则库", snapshot: snapshot{name: "dialog-agg-library", page: env.Aggregate, prep: func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		aggregateDialog("自定义分流规则", "打开规则库")(t, api, s, tt)
		click(t, tt, i18n.T("搜索规则集"))
		tt.Type("google")
		settlePhone(tt)
		click(t, tt, "geosite:google")
	}}},
	{title: "批量导入规则", snapshot: snapshot{name: "dialog-agg-bulk", page: env.Aggregate, prep: func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		aggregateDialog("自定义分流规则", "批量导入")(t, api, s, tt)
		click(t, tt, i18n.T("规则"))
		tt.Type("example.com")
		pressDialog(t, tt, i18n.T("导入"))
	}}},
	{title: "保存为模板", snapshot: snapshot{name: "dialog-agg-template", page: env.Aggregate, prep: func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		aggregatePrep()(t, api, s, tt)
		if !s.env.Phone {
			click(t, tt, i18n.T("保存为模板"))
			return
		}
		click(t, tt, i18n.T("更多"))
		if err := tt.ChooseMenuItem(i18n.T("保存为模板")); err != nil {
			t.Fatal(err)
		}
	}}},
	{title: "我的模板", snapshot: snapshot{name: "dialog-agg-templates", page: env.Aggregate, prep: func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		for _, name := range []string{"Home", "Office laptop, with a name far too long for its row"} {
			if _, err := api.SaveAggregateTemplate(model.AggregateTemplate{Name: name, Spec: profile.DefaultAggregateSpec()}); err != nil {
				t.Fatal(err)
			}
		}
		aggregatePrep()(t, api, s, tt)
		tallClick(t, tt, i18n.T("我的模板"))
	}}},
}

func init() {
	checkedDialogs = append(checkedDialogs, subsDialogs...)
	for _, d := range subsDialogs {
		snapshots = append(snapshots, d.snapshot)
		phoneSnapshots = append(phoneSnapshots, d.snapshot)
	}
}

// subMenu chooses item in the ⋯ of the subscription called name.
func subMenu(name, item string) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
		t.Helper()
		click(t, tt, i18n.Tf("更多 %s", name))
		if err := tt.ChooseMenuItem(i18n.T(item)); err != nil {
			t.Fatalf("%v: %q", err, tt.Menu())
		}
		tt.CloseMenu()
	}
}

// tallClick clicks texts one after the other in a window as high as the page.
func tallClick(t *testing.T, tt *ui.Tester, texts ...string) {
	t.Helper()
	w, h := windowSize(tt)
	tt.SetSize(int(w), 6000)
	settlePhone(tt)
	for _, text := range texts {
		click(t, tt, text)
		settlePhone(tt)
	}
	tt.SetSize(int(w), int(h))
	settlePhone(tt)
}

// sourceDialog opens the source of a kind large.
func sourceDialog(kind, n string) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		t.Helper()
		aggregatePrep()(t, api, s, tt)
		w, h := windowSize(tt)
		tt.SetSize(int(w), 6000)
		settlePhone(tt)
		click(t, tt, i18n.Tf("更多 %s", i18n.T(kind)+" "+n))
		if err := tt.ChooseMenuItem(i18n.T("展开编辑")); err != nil {
			t.Fatalf("%v: %q", err, tt.Menu())
		}
		tt.CloseMenu()
		tt.SetSize(int(w), int(h))
		settlePhone(tt)
	}
}

// aggregateDialog clicks texts in the advanced mode of the aggregate editor,
// the last of which opens a dialog.
func aggregateDialog(texts ...string) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		t.Helper()
		aggregatePrep()(t, api, s, tt)
		if s.env.Phone {
			click(t, tt, i18n.T("模式"))
			settlePhone(tt)
		}
		click(t, tt, i18n.T("高级模式"))
		for i, text := range texts {
			tallClick(t, tt, i18n.T(text))
			if text == "生成配置" && i < len(texts)-1 && !tt.HasText(i18n.T(texts[i+1])) {
				click(t, tt, i18n.T("配置")) // it went to the preview: there is one column
				settlePhone(tt)
			}
		}
	}
}

// TestPasteErrorBesideButton: what 粘贴 says is wrong shows whole beside it, in
// every form and language, also where it takes two lines.
func TestPasteErrorBesideButton(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, form := range dialogForms {
		for _, lang := range append([]string{i18n.ZH}, translations...) {
			t.Run(form.name+"/"+lang, func(t *testing.T) {
				i18n.SetLang(lang)
				api := fake.NewInstant()
				s := New(api, form.opts)
				t.Cleanup(s.Close)
				tt := newSketchTester(t, s.View, form.w, form.h)
				speak(t, api, lang)
				s.navigate(env.Subs, "import-url")
				tt.SetClipboard("hello")
				settlePhone(tt)
				click(t, tt, i18n.T("粘贴"))
				settlePhone(tt)
				why, ok := tt.Find(i18n.T("剪贴板里没有订阅链接"))
				button, _ := tt.AccessByRole(ui.RoleButton, i18n.T("粘贴"))
				if !ok || why.X+why.W > button.Bounds.X {
					t.Errorf("%+v (%v) runs under the button %+v", why, ok, button.Bounds)
				}
			})
		}
	}
}

// TestImportPlaceholdersWhole: on the narrowest phone, with text at 1.6 times
// its size, the fields of 从链接导入 say whole what they take, in each language.
func TestImportPlaceholdersWhole(t *testing.T) {
	const scale = 1.6
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	mobileLooks(t, func(t *testing.T) {
		for _, lang := range i18n.Languages {
			i18n.SetLang(lang)
			api, s, tt := newPhoneSketch(t)
			speak(t, api, lang)
			tt.SetPreferences(ui.Preferences{TextScale: scale})
			tt.SetSize(360, 780)
			s.navigate(env.Subs, "import-url")
			settlePhone(tt)
			click(t, tt, i18n.T("高级"))
			settlePhone(tt)
			seen := 0
			for _, a := range tt.AccessAll() {
				if a.Role != ui.RoleTextField || a.Placeholder == "" {
					continue
				}
				seen++
				if w := lineWidth(t, a.Placeholder, 17*scale, 400); w > a.Bounds.W {
					t.Errorf("%s: %q is %.0f wide in %.0f", lang, a.Placeholder, w, a.Bounds.W)
				}
			}
			if seen != 3 {
				t.Errorf("%s: %d fields: %q", lang, seen, tt.Texts())
			}
		}
	})
}

// TestSubsDialogsOpen: each of them comes up, on every form.
func TestSubsDialogsOpen(t *testing.T) {
	for _, form := range dialogForms {
		for _, d := range subsDialogs {
			t.Run(form.name+"/"+d.name, func(t *testing.T) {
				api := fake.NewInstant()
				s := New(api, form.opts)
				t.Cleanup(s.Close)
				tt := newSketchTester(t, s.View, form.w, form.h)
				s.navigate(d.page, d.arg)
				settlePhone(tt)
				d.prep(t, api, s, tt)
				pass(tt, time.Second)
				tt.Frame()
				staysInside(t, tt)
			})
		}
	}
}
