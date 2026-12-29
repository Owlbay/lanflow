package view

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/view/env"
)

// TestPhoneAggregateTouchTargets: what a finger taps in the aggregate editor
// is at least env.TouchSize high, in both languages.
func TestPhoneAggregateTouchTargets(t *testing.T) { mobileLooks(t, testPhoneAggregateTouchTargets) }

func testPhoneAggregateTouchTargets(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	// iOS checks all shipped languages; Android checks zh and en (the look only
	// changes system bar chrome, not localized text width).
	langs := i18n.Languages
	if strings.HasSuffix(t.Name(), "android") {
		langs = []string{i18n.ZH, i18n.EN}
	}
	for _, lang := range langs {
		i18n.SetLang(lang)
		aggregateTouchTargets(t, lang)
	}
}

// aggregateTouchTargets goes through the aggregate editor on a narrow phone,
// every section open, and its dialogs.
func aggregateTouchTargets(t *testing.T, lang string) {
	t.Helper()
	const width = 360
	api, s, tt := newPhoneSketch(t)
	aggregatePrep()(t, api, s, tt)
	tt.SetSize(width, 9000) // all of the page at once
	left := newChineseChecker(t, lang, append(api.DataStrings(), "自建", "台湾", "日本", "美国")...)
	check := func(where string) {
		t.Helper()
		where = "aggregate " + lang + ": " + where
		pass(tt, time.Second) // what still moves comes to rest first
		tt.Frame()
		checkTouchTargets(t, tt, where)
		for _, a := range tt.AccessAll() {
			if a.Bounds.X < -1 || a.Bounds.X+a.Bounds.W > width+1 {
				t.Errorf("%s: %q runs off the screen: %+v", where, a.Name, a.Bounds)
			}
		}
		if lang != i18n.ZH {
			left.frame(where, tt)
		}
	}
	press := func(label string) {
		t.Helper()
		click(t, tt, label)
		pass(tt, time.Second)
		tt.Frame()
	}
	check("quick")
	press(i18n.T("模式"))
	check("mode choices")
	press(i18n.T("高级模式"))
	press(i18n.T("生成配置"))
	check("preview")
	press(profile.AggGroupName(model.AggregateGroup{ID: profile.AggModSelect}, lang))
	check("preview, a group open")
	press("YAML")
	check("preview, YAML")
	press(i18n.T("配置"))
	for _, title := range []string{"中转代理组", "自定义分流规则", "规则管理", "基础和 DNS 配置", "订阅设置", "自定义分组"} {
		press(i18n.T(title))
	}
	press(i18n.T("添加中转组"))
	if err := tt.ChooseMenuItem(i18n.T("自定义名称")); err != nil {
		t.Fatal(err)
	}
	check("advanced")
	for _, dlg := range []string{"批量编辑", "自动处理", "添加自定义分组", "批量导入"} {
		press(i18n.T(dlg))
		check(dlg)
		press(i18n.T("取消"))
	}
	press(i18n.T("打开规则库"))
	click(t, tt, i18n.T("搜索规则集"))
	tt.Type("netflix") // few enough that the list cuts none
	check("rule library")
	press(i18n.T("关闭"))
	press(i18n.Tf("更多 %s", i18n.T("节点链接")+" #2"))
	if err := tt.ChooseMenuItem(i18n.T("展开编辑")); err != nil {
		t.Fatal(err)
	}
	check("large source editor")
	press(i18n.T("关闭"))
	press(i18n.T("更多"))
	if err := tt.ChooseMenuItem(i18n.T("保存为模板")); err != nil {
		t.Fatal(err)
	}
	check("save as template")
	press(i18n.T("保存"))
	press(i18n.T("模式"))
	press(i18n.T("快捷模式"))
	press(i18n.T("我的模板"))
	check("my templates")
}

// TestPhoneAggregateValues: the value at the end of a row of the aggregate
// editor shows in full, with its arrows beside it, and so does the label.
func TestPhoneAggregateValues(t *testing.T) { mobileLooks(t, testPhoneAggregateValues) }

func testPhoneAggregateValues(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		i18n.SetLang(lang)
		api, s, tt := newPhoneSketch(t)
		aggregatePrep()(t, api, s, tt)
		tt.SetSize(390, 6000) // all of the page at once
		press := func(label string) {
			t.Helper()
			click(t, tt, label)
			settleFrames(tt)
		}
		// shows checks the rows of label, which have these values.
		shows := func(label string, values ...string) {
			t.Helper()
			var got []string
			page := layoutOf(tt)
			for _, row := range page {
				if !row.tap || row.label != label {
					continue
				}
				var texts []*laidOut
				var last *laidOut // the arrows
				for _, e := range page {
					if e.control != row {
						continue
					}
					last = e
					if e.text != "" {
						texts = append(texts, e)
					}
				}
				if len(texts) != 2 {
					t.Fatalf("%s: %q has the texts %v", lang, label, texts)
				}
				name, value := texts[0], texts[1]
				got = append(got, value.text)
				for _, e := range texts {
					var full float32
					ui.NewTester(func(c *ui.Context) {
						full, _ = c.MeasureText(0, ui.Span{Text: e.text, Size: 17, Features: "tnum"})
					}, 100, 100).Frame()
					if e.cut || e.box.W < full-0.5 {
						t.Errorf("%s: %q: %v is cut, want %v wide", lang, label, e, full)
					}
				}
				if name.box.X != row.box.X+16 {
					t.Errorf("%s: %q starts at %v in %v", lang, label, name.box.X, row.box)
				}
				// At the row's end, in its middle, also where the value is under
				// the name.
				if off := last.box.Y + last.box.H/2 - row.box.Y - row.box.H/2; off < -0.5 || off > 0.5 || last.box.X+last.box.W != row.box.X+row.box.W-16 || last.box.X < value.box.X+value.box.W {
					t.Errorf("%s: %q: the arrows %+v is not at the end of %+v, after %v", lang, label, last.box, row.box, value)
				}
			}
			if !slices.Equal(got, values) {
				t.Errorf("%s: %q shows %q, want %q", lang, label, got, values)
			}
		}
		shows(i18n.T("类型"), i18n.T("订阅链接"), i18n.T("节点链接"), i18n.T("已有订阅"))
		press(i18n.T("模式"))
		press(i18n.T("高级模式"))
		press(i18n.T("自定义分流规则"))
		shows(i18n.T("类型"), i18n.T("订阅链接"), i18n.T("节点链接"), i18n.T("已有订阅"))
		kind := i18n.T("规则类型")
		shows(kind, model.AggRuleDomainSuffix)
		// The rows of a card, a field's and a switch's too, start at one place.
		// (The box of a field's label has the row's edge in it: the field is
		// where both texts start.)
		for _, card := range [][]string{{"规则类型", "规则值", "目标代理组"}, {"监听端口", "批量编辑"}} {
			var at []float32
			for _, e := range layoutOf(tt) {
				for _, name := range card {
					if e.text != i18n.T(name) {
						continue
					}
					x := e.box.X
					if in, ok := tt.AccessByRole(ui.RoleTextField, e.text); ok {
						x = in.Bounds.X
					}
					at = append(at, x)
				}
			}
			if len(at) != len(card) || slices.Min(at) != slices.Max(at) {
				t.Errorf("%s: the rows %q start at %v", lang, card, at)
			}
		}
		for _, v := range profile.AggregateRuleTypes() {
			press(kind)
			press(v)
			shows(kind, v)
		}
	}
}

// TestPhoneAggregateMenu: a source's ⋯ moves it, the saved order follows;
// the ⋯ leaves out the moves its place has not; back asks before unsaved
// changes are lost, and only then.
func TestPhoneAggregateMenu(t *testing.T) { mobileLooks(t, testPhoneAggregateMenu) }

func testPhoneAggregateMenu(t *testing.T) {
	api, s, tt := newPhoneSketch(t)
	aggregatePrep()(t, api, s, tt)
	var id string
	for _, sub := range api.Subscriptions() {
		if sub.Source == model.SourceAggregate {
			id = sub.ID
		}
	}
	kinds := func() string {
		t.Helper()
		spec, err := api.AggregateSpec(id)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, src := range spec.Sources {
			out = append(out, src.Kind)
		}
		return strings.Join(out, ",")
	}
	stored := strings.Join([]string{model.AggSourceURL, model.AggSourceLinks, model.AggSourceSub}, ",")
	if got := kinds(); got != stored {
		t.Fatalf("stored sources %s", got)
	}
	ask := i18n.T("放弃修改？")
	settle := func() {
		pass(tt, time.Second)
		tt.Frame()
	}
	menu := func(label string) string {
		t.Helper()
		click(t, tt, i18n.Tf("更多 %s", label))
		return strings.Join(tt.Menu(), "|")
	}
	// Nothing changed, a preview built or not, stored or new: back leaves
	// at once.
	for _, open := range []struct {
		arg   string
		build bool
	}{{id, false}, {id, true}, {"new", false}} {
		s.navigate(env.Aggregate, open.arg)
		settle()
		if open.build {
			click(t, tt, i18n.T("生成配置"))
			settle()
		}
		if !tt.HasText(i18n.T("生成配置")) {
			t.Fatalf("%+v: no editor: %q", open, tt.Texts())
		}
		click(t, tt, i18n.T("返回"))
		settle()
		if tt.HasText(ask) || tt.HasText(i18n.T("生成配置")) {
			t.Fatalf("%+v: back from an unchanged editor: %q", open, tt.Texts())
		}
	}
	s.navigate(env.Aggregate, id)
	settle()

	up, down := i18n.T("上移"), i18n.T("下移")
	if m := menu(i18n.T("订阅链接") + " #1"); strings.Contains(m, up) || !strings.Contains(m, down) || !strings.Contains(m, i18n.T("删除来源")) {
		t.Errorf("first source's menu: %s", m)
	}
	tt.CloseMenu()
	tt.SetSize(390, 3000) // the last card, in the window
	settle()
	if m := menu(i18n.T("已有订阅") + " #3"); !strings.Contains(m, up) || strings.Contains(m, down) {
		t.Errorf("last source's menu: %s", m)
	}
	tt.CloseMenu()
	menu(i18n.T("节点链接") + " #2")
	if err := tt.ChooseMenuItem(up); err != nil {
		t.Fatal(err)
	}
	settle()
	if !tt.HasText(i18n.T("节点链接") + " #1") {
		t.Fatalf("not moved: %q", tt.Texts())
	}

	// Back, by the bar and by Android's key: it asks, 继续编辑 stays.
	for _, back := range []func(){
		func() { click(t, tt, i18n.T("返回")) },
		func() { tt.Key(0, ui.KeyBack) },
	} {
		back()
		settle()
		if !tt.HasText(ask) {
			t.Fatalf("back with unsaved changes did not ask: %q", tt.Texts())
		}
		click(t, tt, i18n.T("继续编辑"))
		settle()
		if tt.HasText(ask) || !tt.HasText(i18n.T("节点链接")+" #1") {
			t.Fatalf("继续编辑 did not keep the editor: %q", tt.Texts())
		}
	}
	if got := kinds(); got != stored {
		t.Fatalf("stored before 保存: %s", got)
	}
	click(t, tt, i18n.T("保存到 Lanflow"))
	settle()
	want := strings.Join([]string{model.AggSourceLinks, model.AggSourceURL, model.AggSourceSub}, ",")
	if got := kinds(); got != want {
		t.Fatalf("saved sources %s, want %s", got, want)
	}

	// 放弃 leaves without storing.
	s.navigate(env.Aggregate, id)
	settle()
	menu(i18n.T("订阅链接") + " #2")
	if err := tt.ChooseMenuItem(up); err != nil {
		t.Fatal(err)
	}
	settle()
	click(t, tt, i18n.T("返回"))
	settle()
	click(t, tt, i18n.T("放弃"))
	settle()
	if tt.HasText(i18n.T("保存到 Lanflow")) || kinds() != want {
		t.Fatalf("放弃: stored %s, shows %q", kinds(), tt.Texts())
	}
}

// TestPhoneAggregateSubSource: a source whose subscription is deleted or
// renamed, or shares its name with a new one, stays the source it was: back
// does not ask, and saving stores the same subscription or says why not.
func TestPhoneAggregateSubSource(t *testing.T) {
	gone := i18n.T("引用的订阅已被删除")
	for _, tc := range []struct {
		name   string
		change func(api *fake.Fake) error
		label  string // of the subscription, after it
	}{
		{"deleted", func(api *fake.Fake) error { return api.DeleteSubscription("s2") }, gone},
		{"renamed", func(api *fake.Fake) error {
			for _, s := range api.Subscriptions() {
				if s.ID == "s2" {
					s.Name = "换了名字"
					return api.EditSubscription(s)
				}
			}
			return errors.New("no s2")
		}, "换了名字"},
		{"same name", func(api *fake.Fake) error {
			_, err := api.ImportSubscriptionURL("https://other.example.com/sub", "备用机场", "", false, false)
			return err
		}, "备用机场 (s2)"},
	} {
		for _, under := range []bool{false, true} { // the open editor
			t.Run(fmt.Sprintf("%s/open=%v", tc.name, under), func(t *testing.T) {
				api, s, tt := newPhoneSketch(t)
				spec := profile.DefaultAggregateSpec()
				spec.Sources = []model.AggregateSource{{Kind: model.AggSourceSub, SubID: "s2", Prefix: "B · "}}
				sub, err := api.SaveAggregate(model.Subscription{Name: "全部节点"}, spec, false)
				if err != nil {
					t.Fatal(err)
				}
				settle := func() {
					pass(tt, time.Second)
					tt.Frame()
				}
				save := i18n.T("保存到 Lanflow")
				open := func() {
					t.Helper()
					s.navigate(env.Aggregate, sub.ID)
					settle()
					if !tt.HasText(save) {
						t.Fatalf("no editor: %q", tt.Texts())
					}
				}
				if under {
					open()
				}
				if err := tc.change(api); err != nil {
					t.Fatal(err)
				}
				if !under {
					open()
				}
				settle()
				if !tt.HasText(tc.label) || tt.HasText(gone) != (tc.name == "deleted") {
					t.Fatalf("the source shows %q", tt.Texts())
				}
				if row, _ := tt.AccessByRole(ui.RolePopUpButton, i18n.T("订阅")); row.Invalid != (tc.name == "deleted") {
					t.Errorf("the row is marked as wrong: %v", row.Invalid)
				}
				click(t, tt, i18n.T("返回"))
				settle()
				if tt.HasText(i18n.T("放弃修改？")) || tt.HasText(save) {
					t.Fatalf("back from an unchanged editor: %q", tt.Texts())
				}

				open()
				click(t, tt, save)
				settle()
				if stays := tt.HasText(save); stays != (tc.name == "deleted") {
					t.Fatalf("保存: the editor stays: %v, %q", stays, tt.Texts())
				}
				stored, err := api.AggregateSpec(sub.ID)
				if err != nil {
					t.Fatal(err)
				}
				if len(stored.Sources) != 1 || stored.Sources[0].SubID != "s2" || stored.Sources[0].Prefix != "B · " {
					t.Fatalf("stored sources = %+v", stored.Sources)
				}
				if tc.name != "deleted" {
					return
				}
				// Still unchanged, and another can be chosen in its place.
				if !tt.HasText(gone) {
					t.Fatalf("after 保存: %q", tt.Texts())
				}
				click(t, tt, i18n.T("订阅"))
				settle()
				click(t, tt, "我的机场")
				settle()
				// 保存's own error may still show: the card's text is all of it.
				if slices.Contains(tt.Texts(), gone) || !tt.HasText("我的机场") {
					t.Fatalf("after choosing: %q", tt.Texts())
				}
				click(t, tt, i18n.T("返回"))
				settle()
				if !tt.HasText(i18n.T("放弃修改？")) {
					t.Fatalf("back after choosing did not ask: %q", tt.Texts())
				}
			})
		}
	}
}
