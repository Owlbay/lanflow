package subs

import (
	"errors"
	"fmt"
	"reflect"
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
	"lanflow/internal/view/env/envtest"
)

func TestAggregateEditorCreatePreviewSave(t *testing.T) {
	api := fake.NewInstant()
	e, toasts := testEnv(api)
	p := NewAggregates(e)
	tt := ui.NewTester(p.View, 1200, 1600)
	tt.Frame()
	if !tt.HasText("还没有聚合订阅") {
		t.Fatalf("empty list: %q", tt.Texts())
	}
	// One 新建聚合订阅, the empty state's: none in the title row above it.
	adds := 0
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == "新建聚合订阅" {
			adds++
		}
	}
	if adds != 1 {
		t.Fatalf("%d 新建聚合订阅 buttons in the empty state", adds)
	}
	if err := tt.Click("新建聚合订阅"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !p.agg.open || !tt.HasText("新建聚合订阅") || !tt.HasText("订阅链接") || !tt.HasText("#1") || !tt.HasText("标准版") {
		t.Fatalf("editor not open: %q", tt.Texts())
	}

	// Nothing filled in: saving says what is missing.
	if err := tt.Click("导入 Lanflow"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if p.agg.err == "" || !p.agg.open {
		t.Fatalf("saved an empty source: err %q", p.agg.err)
	}

	// Quick mode: a card of each kind to start with; the empty ones are
	// left out. The kind icons of a new card, a template.
	if len(p.agg.sources) != 3 || aggKinds[p.agg.sources[1].kind] != model.AggSourceYAML || aggKinds[p.agg.sources[2].kind] != model.AggSourceLinks {
		t.Fatalf("starting cards = %+v", p.agg.sources)
	}
	p.agg.sources[0].url = "https://air.example.com/sub"
	p.agg.sources[0].prefix = "A · "
	p.agg.sources[2].links = "trojan://pw@tw.example.com:443?sni=tw.example.com#台湾%2009"
	if err := tt.Click("添加订阅/节点源"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// the new card's choice of kind
	clickAccess(t, tt, ui.RoleMenuButton, "类型", 3)
	tt.Advance(time.Second)
	clickAccess(t, tt, ui.RoleMenuItemCheckBox, "节点链接", 0)
	tt.Frame()
	if aggKinds[p.agg.sources[3].kind] != model.AggSourceLinks {
		t.Fatalf("kind = %d", p.agg.sources[3].kind)
	}
	if spec := p.agg.fullSpec(); len(spec.Sources) != 2 {
		t.Fatalf("empty cards in the spec: %+v", spec.Sources)
	}
	if err := tt.Click("精简版"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if p.agg.spec.Template != "lite" || len(p.agg.spec.Groups) != 7 {
		t.Fatalf("template: %q %d groups", p.agg.spec.Template, len(p.agg.spec.Groups))
	}

	if err := tt.Click("生成配置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	pv := p.agg.preview
	if pv == nil || p.agg.previewErr != "" {
		t.Fatalf("preview: %+v err %q", pv, p.agg.previewErr)
	}
	// six fake nodes minus the 剩余流量 entry, plus the typed link
	if len(pv.Nodes) != 6 || pv.Nodes[0].Name != "A · 香港 01" || pv.Nodes[5].Name != "台湾 09" {
		t.Fatalf("nodes = %+v", pv.Nodes)
	}
	if !tt.HasText("A · 香港 01") || !tt.HasText("🚀 节点选择") || !tt.HasText("✓ 5 节点") {
		t.Fatalf("preview: %q", tt.Texts())
	}
	// Nothing changed since: no stale note.
	tt.Frame()
	if p.agg.previewStale() || tt.HasText("设置改过了，预览可能已过时。") {
		t.Fatalf("stale right after the preview: %+v / %+v", p.agg.previewOf.Sources, p.agg.fullSpec().Sources)
	}
	if err := tt.Click("YAML"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// Advanced mode: a module, a custom rule, node processing.
	if err := tt.Click("高级模式"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	d := &p.agg
	d.setModule("youtube", true)
	if d.groupIndex("youtube") < 0 || d.spec.Template != "" {
		t.Fatal("module not added")
	}
	if msg := d.addRule(model.AggregateRule{Type: model.AggRuleDomainSuffix, Value: "corp.example.com", Target: "youtube"}); msg != "" {
		t.Fatal(msg)
	}
	if msg := d.addRule(model.AggregateRule{Type: model.AggRuleDomainSuffix, Value: "corp.example.com", Target: "youtube"}); msg == "" {
		t.Fatal("a duplicate rule was added")
	}
	views := d.ruleViews()
	if views[0].Key != "DOMAIN-SUFFIX,corp.example.com" || views[len(views)-1].Key != "MATCH" {
		t.Fatalf("rule views = %+v", views)
	}
	d.moveRule(views, 0, 1)
	if d.ruleViews()[1].Key != "DOMAIN-SUFFIX,corp.example.com" {
		t.Fatal("rule not moved")
	}
	d.setModule("youtube", false)
	if d.spec.Rules[0].Target != profile.AggModSelect {
		t.Fatalf("rule target of a removed group = %q", d.spec.Rules[0].Target)
	}
	d.spec.Exclude = "台湾"
	tt.Frame()
	if !tt.HasText("设置改过了，预览可能已过时。") {
		t.Fatalf("no stale note: %q", tt.Texts())
	}

	d.name = "全部节点"
	if err := tt.Click("导入 Lanflow"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if d.open {
		t.Fatalf("editor still open: %q", d.err)
	}
	var sub model.Subscription
	for _, s := range api.Subscriptions() {
		if s.Source == model.SourceAggregate {
			sub = s
		}
	}
	if sub.Name != "全部节点" || sub.Total == 0 {
		t.Fatalf("saved = %+v", sub)
	}
	// The list the editor goes back to shows it: no notification says so too.
	if len(*toasts) != 0 {
		t.Fatalf("toasts %q", *toasts)
	}

	// The list shows it, with what its spec holds.
	tt.Frame()
	tt.Frame()
	// its card, and the picture from its sources to its proxy groups.
	for _, want := range []string{"5 个节点 · 7 个代理组", "air.example.com、节点链接", "刚刚", "来源", "处理", "排除正则", "加前缀", "代理组", "🚀 节点选择", "延迟最低"} {
		if !strings.Contains(strings.Join(tt.Texts(), "\n"), want) {
			t.Fatalf("list without %q: %q", want, tt.Texts())
		}
	}

	// Editing loads the stored spec, on the advanced mode (it has rules).
	if err := tt.Click("编辑 全部节点"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !d.open || d.id != sub.ID || len(d.sources) != 2 || d.sources[1].links == "" || d.spec.Exclude != "台湾" || len(d.spec.Rules) != 1 || d.mode != aggModeAdvanced {
		t.Fatalf("editor state = %+v", d)
	}
	// A source reading another subscription: the choice defaults to the first one.
	d.addSource(model.AggSourceSub)
	tt.Frame()
	spec := d.fullSpec()
	if got := spec.Sources[2].SubID; got != "s1" {
		t.Fatalf("sub source = %q", got)
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if d.open {
		t.Fatal("cancel kept the editor open")
	}
}

func TestAggregateTemplates(t *testing.T) {
	api := fake.NewInstant()
	e, toasts := testEnv(api)
	p := New(e)
	tt := ui.NewTester(p.View, 1200, 1600)
	tt.Frame()
	p.openAggregate(nil)
	tt.Frame()
	d := &p.agg
	d.spec.Rules = []model.AggregateRule{{Type: model.AggRuleDomain, Value: "a.example.com", Target: "DIRECT"}}
	if err := tt.Click("保存为模板"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	d.dlg.tplName = "我的分流"
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	list, _ := api.AggregateTemplates()
	if len(list) != 1 || list[0].Name != "我的分流" || len(list[0].Spec.Sources) != 0 || len(list[0].Spec.Rules) != 1 {
		t.Fatalf("templates = %+v", list)
	}
	if d.spec.Template != "my:"+list[0].ID {
		t.Fatalf("template mark = %q", d.spec.Template)
	}
	d.applyTemplate("full")
	d.spec.Rules = nil
	said := len(*toasts)
	if err := tt.Click("我的模板"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("套用"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(d.spec.Rules) != 1 || d.spec.Template != "my:"+list[0].ID || len(d.sources) != 3 {
		t.Fatalf("applied: %+v", d.spec)
	}
	// The picker names the template in use: applying it says nothing more.
	tt.Frame()
	if len(*toasts) != said || !tt.HasText("当前：我的分流") {
		t.Fatalf("toasts %q, texts %q", (*toasts)[said:], tt.Texts())
	}

	// A template deleted just now is gone for good before another is saved:
	// it would still count toward the most there can be.
	p.deleteTemplate(list[0])
	tt.Frame()
	if err := tt.Click("保存为模板"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	d.dlg.tplName = "另一个"
	press(t, tt, "保存")
	list, _ = api.AggregateTemplates()
	if len(list) != 1 || list[0].Name != "另一个" {
		t.Fatalf("templates = %+v", list)
	}
}

// failingAPI is the fake whose saving of an aggregate subscription fails.
type failingAPI struct{ *fake.Fake }

func (failingAPI) SaveAggregate(model.Subscription, model.AggregateSpec, bool) (model.Subscription, error) {
	return model.Subscription{}, errors.New("写入配置失败")
}

// Any dialog of the editor covers the reason a save failed, which is then said
// in a notification too; the dialog and the editor stay as they are.
func TestAggregateSaveFailsBehindDialog(t *testing.T) {
	for name, open := range map[string]func(d *aggEditor){
		"":       func(*aggEditor) {},
		"source": func(d *aggEditor) { d.dlg.src, d.dlg.srcOpen = 2, true },
		"自动处理":   func(d *aggEditor) { d.dlg.openAuto(d.spec) },
		"批量编辑":   func(d *aggEditor) { d.dlg.openBatch(d.spec) },
		"group":  func(d *aggEditor) { d.dlg.openGroup(d.spec, 0) },
		"规则库":    func(d *aggEditor) { d.dlg.openLib() },
		"批量导入":   func(d *aggEditor) { d.dlg.openBulk() },
		"保存为模板":  func(d *aggEditor) { d.dlg.openSaveTpl("x") },
		"我的模板":   func(d *aggEditor) { d.dlg.myTpl = true },
	} {
		for _, form := range []env.Form{env.FormDesktop, env.FormPhone} {
			e, toasts := testEnv(failingAPI{fake.NewInstant()})
			e.SetForm(form)
			p := NewAggregates(e)
			w, h := 1180, 780
			if form == env.FormPhone {
				w, h = 390, 844
			}
			tt := ui.NewTester(envtest.Themed(form, p.View), w, h)
			p.openAggregate(nil)
			d := &p.agg
			d.sources[2].links = "trojan://pw@tw.example.com:443#台湾"
			open(d)
			tt.Frame()
			var want []string
			if name != "" {
				want = []string{"「聚合订阅」没有保存"}
			}
			if shows := slices.ContainsFunc(tt.AccessAll(), func(a ui.AccessInfo) bool { return a.Role == ui.RoleDialog }); shows != (name != "") {
				t.Fatalf("%q, form %d: a dialog shows: %v", name, form, shows)
			}
			p.saveAggregate()
			tt.Frame()
			if !slices.Equal(*toasts, want) || !d.open || d.err != "写入配置失败" || d.dlg.open() != (name != "") {
				t.Errorf("%q, form %d: notifications %q, want %q; editor open %v, error %q, dialog %v", name, form, *toasts, want, d.open, d.err, d.dlg.open())
			}
		}
	}
}

// A tablet held upright shows one column of the editor at a time, and what
// keeps the form from being saved where it is saved from.
func TestAggregateEditorNarrow(t *testing.T) {
	const w, h = 744, 1100
	e, _ := testEnv(failingAPI{fake.NewInstant()})
	e.SetForm(env.FormTablet)
	p := NewAggregates(e)
	tt := ui.NewTester(envtest.Themed(env.FormTablet, p.View), w, h)
	p.openAggregate(nil)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Frame()
	}
	shown := func(text string) {
		t.Helper()
		r, ok := tt.Find(text)
		if !ok || r.W <= 0 || r.X < 0 || r.X+r.W > w || r.Y < 0 || r.Y+r.H > h {
			t.Fatalf("%q not in the window (%v %+v): %q", text, ok, r, tt.Texts())
		}
	}
	tt.Frame()
	tt.Frame()
	shown("配置生成器")
	if tt.HasText("还没有预览") {
		t.Fatalf("both columns: %q", tt.Texts())
	}
	click("预览")
	shown("还没有预览")
	shown("在「配置」里填好来源，点「生成配置」预览，不会保存。")
	if tt.HasText("配置生成器") {
		t.Fatalf("both columns: %q", tt.Texts())
	}
	// A form that does not pass the check, then one the service turns down.
	click("导入 Lanflow")
	if p.agg.err == "" {
		t.Fatal("saved an empty form")
	}
	shown(p.agg.err)
	click("配置")
	shown("配置生成器")
	p.agg.sources[2].links = "trojan://pw@tw.example.com:443#台湾"
	click("预览")
	click("导入 Lanflow")
	if !p.agg.open || p.agg.err != "写入配置失败" {
		t.Fatalf("open %v, err %q", p.agg.open, p.agg.err)
	}
	shown("写入配置失败")
	// A finger has no grip to drag: ⋯ has 展开编辑.
	click("配置")
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleSplitter {
			t.Fatalf("a grip on a touch window: %+v", a)
		}
	}
}

// The columns of the picture are headed in English by what they hold, not
// by what another page means with the same Chinese word.
func TestAggregateGraphEnglishHeadings(t *testing.T) {
	i18n.SetLang(i18n.EN)
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	api := fake.NewInstant()
	e, _ := testEnv(api)
	spec := profile.DefaultAggregateSpec()
	spec.Sources = []model.AggregateSource{{ID: "a", Kind: model.AggSourceLinks, Links: "trojan://pw@tw.example.com:443#台湾"}}
	spec.Exclude = "x"
	if _, err := api.SaveAggregate(model.Subscription{Name: "all"}, spec, false); err != nil {
		t.Fatal(err)
	}
	p := NewAggregates(e)
	tt := ui.NewTester(p.View, 1200, 900)
	for range 3 {
		tt.Frame()
	}
	texts := tt.Texts()
	for _, want := range []string{"Sources", "Processing", "Proxy Groups"} {
		if !slices.Contains(texts, want) {
			t.Fatalf("no %q: %q", want, texts)
		}
	}
}

func TestAggregateGroupDialog(t *testing.T) {
	api := fake.NewInstant()
	e, _ := testEnv(api)
	p := New(e)
	p.openAggregate(nil)
	d := &p.agg
	d.dlg.openGroup(d.spec, -1)
	d.dlg.gName, d.dlg.gType, d.dlg.gRules = "💼 工作", model.AggTypeSelect, []string{"geosite:slack"}
	if msg := p.saveGroup(); msg != "" {
		t.Fatal(msg)
	}
	g := d.spec.Groups[len(d.spec.Groups)-1]
	if !g.Custom || g.Name != "💼 工作" || g.Rules[0] != "geosite:slack" {
		t.Fatalf("custom group = %+v", g)
	}
	// renaming a catalog group to its own name keeps no override
	i := d.groupIndex("ads")
	d.dlg.openGroup(d.spec, i)
	d.dlg.gType = model.AggTypeDirectFirst
	if msg := p.saveGroup(); msg != "" {
		t.Fatal(msg)
	}
	if g := d.spec.Groups[i]; g.Name != "" || g.Type != model.AggTypeDirectFirst {
		t.Fatalf("ads = %+v", g)
	}
	// a duplicate name is refused
	d.dlg.openGroup(d.spec, -1)
	d.dlg.gName = "💼 工作"
	if msg := p.saveGroup(); msg == "" {
		t.Fatal("a duplicate group name was accepted")
	}
}

func TestSubChoicesSkipSelfAndAggregates(t *testing.T) {
	subs := []model.Subscription{
		{ID: "a", Name: "机场"}, {ID: "b", Name: "机场"}, {ID: "c", Name: "聚合", Source: model.SourceAggregate}, {ID: "d", Name: "自己"},
	}
	got := subChoices(subs, "d")
	if len(got) != 2 || got[0].label != "机场 (a)" || got[1].label != "机场 (b)" {
		t.Fatalf("choices = %+v", got)
	}
	// A name that looks like the label of another.
	got = subChoices(append(subs, model.Subscription{ID: "e", Name: "机场 (b)"}), "d")
	if len(got) != 3 || got[1].label != "机场 (b)" || got[2].label != "机场 (b) (e)" {
		t.Fatalf("choices = %+v", got)
	}
}

// goneAPI is the fake with the app's answer to a source whose subscription
// was deleted, which the fake does not know: the source fails, and saving
// when no other gives nodes.
type goneAPI struct{ *fake.Fake }

func (a goneAPI) SaveAggregate(in model.Subscription, spec model.AggregateSpec, use bool) (model.Subscription, error) {
	var inputs []profile.AggregateInput
	for _, src := range spec.Sources {
		if src.Kind != model.AggSourceSub || slices.ContainsFunc(a.Subscriptions(), func(s model.Subscription) bool { return s.ID == src.SubID }) {
			return a.Fake.SaveAggregate(in, spec, use)
		}
		inputs = append(inputs, profile.AggregateInput{Source: src, Err: errors.New("引用的订阅已被删除")})
	}
	_, _, err := profile.BuildAggregate(spec, inputs, i18n.Tf)
	return model.Subscription{}, err
}

// A source keeps the subscription it was stored with, by its ID, when that
// one is deleted or renamed or another gets its name, before the editor
// opens or under it: nothing counts as changed, and saving neither puts
// another in its place nor drops the source.
func TestAggregateSubSourceKeepsID(t *testing.T) {
	const gone = "引用的订阅已被删除"
	links := model.AggregateSource{Kind: model.AggSourceLinks, Links: "trojan://pw@tw.example.com:443#台湾 09"}
	ref := model.AggregateSource{Kind: model.AggSourceSub, SubID: "s2", Prefix: "B · "}
	for _, tc := range []struct {
		name    string
		sources []model.AggregateSource
		change  func(api *fake.Fake) error
		label   string // what the select shows after it
		fails   bool   // saving does
	}{
		{"deleted", []model.AggregateSource{ref}, func(api *fake.Fake) error { return api.DeleteSubscription("s2") }, "请选择", true},
		{"deleted beside another", []model.AggregateSource{links, ref}, func(api *fake.Fake) error { return api.DeleteSubscription("s2") }, "请选择", false},
		{"renamed", []model.AggregateSource{links, ref}, func(api *fake.Fake) error {
			for _, s := range api.Subscriptions() {
				if s.ID == "s2" {
					s.Name = "换了名字"
					return api.EditSubscription(s)
				}
			}
			return errors.New("no s2")
		}, "换了名字", false},
		{"same name", []model.AggregateSource{links, ref}, func(api *fake.Fake) error {
			_, err := api.ImportSubscriptionURL("https://other.example.com/sub", "备用机场", "", false, false)
			return err
		}, "备用机场 (s2)", false},
	} {
		for _, under := range []bool{false, true} { // the open editor
			t.Run(fmt.Sprintf("%s/open=%v", tc.name, under), func(t *testing.T) {
				api := fake.NewInstant()
				e, _ := testEnv(goneAPI{api})
				p := NewAggregates(e)
				tt := ui.NewTester(p.View, 1200, 1600)
				spec := profile.DefaultAggregateSpec()
				spec.Sources = tc.sources
				sub, err := api.SaveAggregate(model.Subscription{Name: "全部节点"}, spec, false)
				if err != nil {
					t.Fatal(err)
				}
				d := &p.agg
				if under {
					p.openAggregate(&sub)
					tt.Frame()
					if v := access(t, tt, ui.RoleMenuButton, "订阅", 0).Value; v != "备用机场" {
						t.Fatalf("select shows %q", v)
					}
				}
				if err := tc.change(api); err != nil {
					t.Fatal(err)
				}
				if !under {
					p.openAggregate(&sub)
				}
				shows := func(where string, role ui.Role) {
					t.Helper()
					tt.Frame()
					tt.Frame()
					if d.contents() != d.opened {
						t.Fatalf("%s: counts as changed:\n%s\n%s", where, d.opened, d.contents())
					}
					if v := access(t, tt, role, "订阅", 0).Value; v != tc.label {
						t.Fatalf("%s: select shows %q, want %q", where, v, tc.label)
					}
					if deleted := strings.HasPrefix(tc.name, "deleted"); tt.HasText(gone) != deleted {
						t.Fatalf("%s: says it is deleted: %v", where, !deleted)
					}
				}
				shows("card", ui.RoleMenuButton)
				d.openSource(len(d.sources) - 1)
				shows("展开编辑", ui.RolePopUpButton) // a row with a list to search
				d.dlg.srcOpen = false
				tt.Frame()

				if err := tt.Click("保存到 Lanflow"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if tc.fails {
					if !d.open || d.err == "" || len(d.sources) != 1 || d.sources[0].sub != "s2" {
						t.Fatalf("saved: open %v, error %q, sources %+v", d.open, d.err, d.sources)
					}
					shows("after saving", ui.RoleMenuButton)
				} else if d.open || d.err != "" {
					t.Fatalf("not saved: %q", d.err)
				}
				stored, err := api.AggregateSpec(sub.ID)
				if err != nil {
					t.Fatal(err)
				}
				if n := len(stored.Sources); n != len(tc.sources) || stored.Sources[n-1].SubID != "s2" || stored.Sources[n-1].Prefix != "B · " {
					t.Fatalf("stored sources = %+v", stored.Sources)
				}
			})
		}
	}
}

// Choosing a subscription takes the one clicked, of two with one name too;
// the one a new source starts with is saved but is no change by itself.
func TestAggregateSubSourceChoose(t *testing.T) {
	api := fake.NewInstant()
	other, err := api.ImportSubscriptionURL("https://other.example.com/sub", "备用机场", "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	e, _ := testEnv(api)
	p := NewAggregates(e)
	tt := ui.NewTester(p.View, 1200, 1600)
	p.openAggregate(nil)
	d := &p.agg
	d.addSource(model.AggSourceSub)
	tt.Frame()
	src := &d.sources[3]
	if src.sub != "s1" || d.fullSpec().Sources[0].SubID != "s1" || d.contents() != d.opened {
		t.Fatalf("a new source: %q, changed %v", src.sub, d.contents() != d.opened)
	}
	src.prefix = "B · "
	if d.contents() == d.opened {
		t.Fatal("a typed prefix is no change")
	}
	src.prefix = ""
	choose := func(label, id string) {
		t.Helper()
		clickAccess(t, tt, ui.RoleMenuButton, "订阅", 0)
		tt.Advance(time.Second)
		if err := tt.Click(label); err != nil {
			t.Fatalf("%v: %q", err, tt.Texts())
		}
		tt.Frame()
		if src.sub != id || d.contents() == d.opened {
			t.Fatalf("chose %q: %q, changed %v", label, src.sub, d.contents() != d.opened)
		}
	}
	choose(fmt.Sprintf("备用机场 (%s)", other.ID), other.ID)
	choose("备用机场 (s2)", "s2")

	// The chosen one gone, another can be chosen instead.
	if err := api.DeleteSubscription("s2"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if src.sub != "s2" || !tt.HasText("引用的订阅已被删除") {
		t.Fatalf("deleted: %q %q", src.sub, tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleAlert, "引用的订阅已被删除"); !ok {
		t.Error("that it is deleted is no alert")
	}
	choose("备用机场", other.ID)
	if tt.HasText("引用的订阅已被删除") {
		t.Fatal("still says it is deleted")
	}
}

// nodesYAML is a pasted configuration of n nodes.
func nodesYAML(n int) string {
	var b strings.Builder
	b.WriteString("proxies:\n")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "  - {name: 节点 %02d, type: ss, server: 192.0.2.1, port: 443, cipher: aes-128-gcm, password: test}\n", i)
	}
	return b.String()
}

// access finds the nth element named name with role r.
func access(t *testing.T, tt *ui.Tester, r ui.Role, name string, nth int) ui.AccessInfo {
	t.Helper()
	for _, a := range tt.AccessAll() {
		if a.Role == r && a.Name == name {
			if nth == 0 {
				return a
			}
			nth--
		}
	}
	t.Fatalf("no %q", name)
	return ui.AccessInfo{}
}

func clickAccess(t *testing.T, tt *ui.Tester, r ui.Role, name string, nth int) {
	t.Helper()
	b := access(t, tt, r, name, nth).Bounds
	tt.ClickAt(b.X+b.W/2, b.Y+b.H/2)
	tt.Frame()
}

func TestAggregateSourceResize(t *testing.T) {
	api := fake.NewInstant()
	e, _ := testEnv(api)
	p := NewAggregates(e)
	tt := ui.NewTester(p.View, 1200, 1600)
	p.openAggregate(nil)
	d := &p.agg
	d.sources[1].yaml = nodesYAML(40)
	tt.Frame()
	tt.Frame()
	height := func() float32 { return access(t, tt, ui.RoleTextField, "YAML 配置", 0).Bounds.H }
	start := height()
	links := access(t, tt, ui.RoleTextField, "节点链接", 0).Bounds.H
	grip := func() (x, y float32) {
		b := access(t, tt, ui.RoleSplitter, "调整输入框高度", 0).Bounds
		return b.X + b.W/2, b.Y + b.H/2
	}
	drag := func(dy float32) {
		x, y := grip()
		tt.Move(x, y)
		tt.Press(x, y)
		tt.Move(x, y+dy/2)
		tt.Move(x, y+dy)
		tt.Release(x, y+dy)
		tt.Frame()
	}
	drag(200)
	if got := height(); got < start+195 || got > start+205 {
		t.Fatalf("height %v after dragging %v by 200", got, start)
	}
	if got := access(t, tt, ui.RoleTextField, "节点链接", 0).Bounds.H; got != links {
		t.Fatalf("the other source's height changed: %v -> %v", links, got)
	}
	drag(-2000)
	if got := height(); got != aggAreaMin {
		t.Fatalf("smallest height = %v", got)
	}
	// The arrows move it too, and a double click restores it.
	x, y := grip()
	tt.ClickAt(x, y)
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if got := height(); got != aggAreaMin+20 {
		t.Fatalf("height after ↓ = %v", got)
	}
	tt.Advance(2 * time.Second)
	x, y = grip()
	tt.ClickAt(x, y)
	tt.ClickAt(x, y)
	tt.Frame()
	if got := height(); got != start {
		t.Fatalf("height after a double click = %v, want %v", got, start)
	}
}

func TestAggregateSourceLargeEditor(t *testing.T) {
	api := fake.NewInstant()
	e, _ := testEnv(api)
	p := NewAggregates(e)
	tt := ui.NewTester(p.View, 1200, 900)
	p.openAggregate(nil)
	d := &p.agg
	tt.Frame()
	card := access(t, tt, ui.RoleTextField, "YAML 配置", 0).Bounds
	clickAccess(t, tt, ui.RoleMenuButton, "更多 YAML 配置 #2", 0) // the YAML card's ⋯
	tt.Advance(time.Second)
	if err := tt.Click("展开编辑"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !d.dlg.srcOpen || d.dlg.src != 1 {
		t.Fatalf("large editor not open: %+v", d.dlg)
	}
	// Large with nothing in it, inside the window, and larger still. (The
	// dialog is 680 wide, whatever the window is.)
	big := access(t, tt, ui.RoleTextField, "YAML 配置", 0).Bounds
	if big.H < 500 || big.W < card.W*1.1 {
		t.Fatalf("large editor is %v x %v, the card %v x %v", big.W, big.H, card.W, card.H)
	}
	panel := access(t, tt, ui.RoleDialog, "YAML 配置 #2", 0).Bounds
	if panel.Y < 0 || panel.Y+panel.H > 900 || big.Y+big.H > panel.Y+panel.H {
		t.Fatalf("editor %+v, dialog %+v", big, panel)
	}
	// The keyboard is in the editor; what is typed goes to this source.
	tt.Type("proxies: []")
	tt.Frame()
	clickAccess(t, tt, ui.RoleButton, "放大窗口", 0)
	tt.Frame()
	full := access(t, tt, ui.RoleTextField, "YAML 配置", 0).Bounds
	if full.W <= big.W || full.H < big.H {
		t.Fatalf("enlarged to %v x %v from %v x %v", full.W, full.H, big.W, big.H)
	}
	clickAccess(t, tt, ui.RoleButton, "关闭", 0)
	if d.dlg.srcOpen || d.sources[1].yaml != "proxies: []" || d.sources[0].url != "" || d.sources[2].links != "" {
		t.Fatalf("after editing: %+v", d.sources)
	}
	// 节点链接 has a hint below its editor: it fits as well, in a small window too.
	for _, size := range [][2]int{{1000, 640}, {390, 844}} {
		d.dlg.src, d.dlg.srcOpen, d.dlg.srcBig = 2, true, false
		tt.SetSize(size[0], size[1])
		tt.Frame()
		tt.Frame()
		area, panel := access(t, tt, ui.RoleTextField, "节点链接", 0).Bounds, access(t, tt, ui.RoleDialog, "节点链接 #3", 0).Bounds
		if area.H < 120 || panel.Y+panel.H > float32(size[1]) || area.Y+area.H > panel.Y+panel.H {
			t.Fatalf("%v: editor %+v, dialog %+v", size, area, panel)
		}
	}
}

func TestAggregateGraphMembers(t *testing.T) {
	api := fake.NewInstant()
	e, _ := testEnv(api)
	p := NewAggregates(e)
	tt := ui.NewTester(p.View, 1200, 3000)
	p.openAggregate(nil)
	d := &p.agg
	d.sources[1].yaml = nodesYAML(2)
	d.applyTemplate("lite")
	p.previewAggregate()
	tt.Frame()
	tt.Frame()
	if d.preview == nil {
		t.Fatalf("no preview: %q %q", d.err, d.previewErr)
	}
	open := func(name string) {
		t.Helper()
		a, ok := tt.Access(name)
		if !ok {
			t.Fatalf("no %q", name)
		}
		tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
		tt.Advance(time.Second)
		tt.Frame()
	}
	// A group without rules lists its members: groups, policies, nodes.
	open("🚀 节点选择")
	for _, m := range []string{"⚡ 自动选择", "直连", "拒绝", "节点 00", "节点 01"} {
		access(t, tt, ui.RoleRadio, "设为默认："+m, 0)
	}
	if r := access(t, tt, ui.RoleRadio, "设为默认：⚡ 自动选择", 0); !r.Checked {
		t.Fatalf("default = %+v", r)
	}
	clickAccess(t, tt, ui.RoleRadio, "设为默认：节点 01", 0)
	tt.Frame()
	if g := d.spec.Groups[d.groupIndex(profile.AggModSelect)]; g.Default != "node:节点 01" || d.spec.Template != "" {
		t.Fatalf("group = %+v", g)
	}
	if !tt.HasText("默认：节点 01") || !access(t, tt, ui.RoleRadio, "设为默认：节点 01", 0).Checked || !tt.HasText("设置改过了，预览可能已过时。") {
		t.Fatalf("after choosing: %q", tt.Texts())
	}
	clickAccess(t, tt, ui.RoleButton, "移出 拒绝", 0)
	tt.Frame()
	if g := d.spec.Groups[d.groupIndex(profile.AggModSelect)]; len(g.Excluded) != 1 || g.Excluded[0] != "REJECT" {
		t.Fatalf("group = %+v", g)
	}
	access(t, tt, ui.RoleButton, "加回 拒绝", 0)

	// The generated profile has it.
	clickAccess(t, tt, ui.RoleButton, "生成配置", 0)
	tt.Frame()
	var gv model.AggregateGroupView
	for _, v := range d.preview.GroupViews {
		if v.ID == profile.AggModSelect {
			gv = v
		}
	}
	if gv.Default != "节点 01" || gv.Members != 4 || d.previewStale() {
		t.Fatalf("rebuilt: %+v", gv)
	}
	clickAccess(t, tt, ui.RoleButton, "恢复成员", 0)
	tt.Frame()
	if g := d.spec.Groups[d.groupIndex(profile.AggModSelect)]; g.Default != "" || g.Excluded != nil || !tt.HasText("默认：⚡ 自动选择") {
		t.Fatalf("reset: %+v", g)
	}

	// A group that tests by itself has no default to choose, and keeps a member.
	open("🚀 节点选择")
	open("⚡ 自动选择")
	clickAccess(t, tt, ui.RoleButton, "移出 节点 00", 0)
	tt.Frame()
	if g := d.spec.Groups[d.groupIndex(profile.AggModAuto)]; len(g.Excluded) != 1 {
		t.Fatalf("auto: %+v", g)
	}
	if a := access(t, tt, ui.RoleButton, "移出 节点 01", 0); !a.Disabled {
		t.Fatal("the last member can be removed")
	}
	// 编辑分组 from the card.
	clickAccess(t, tt, ui.RoleButton, "编辑分组", 0)
	if !d.dlg.group || d.dlg.gIdx != d.groupIndex(profile.AggModAuto) {
		t.Fatalf("group dialog: %+v", d.dlg)
	}
	d.dlg.group = false

	// Saved and opened again, the choice is still there.
	d.name = "带成员设置"
	d.setDefaultMember(&d.preview.GroupViews[0], "DIRECT")
	p.saveAggregate()
	tt.Frame()
	for _, s := range api.Subscriptions() {
		if s.Source == model.SourceAggregate {
			p.openAggregate(&s)
		}
	}
	tt.Frame()
	if g := d.spec.Groups[d.groupIndex(profile.AggModSelect)]; g.Default != "DIRECT" {
		t.Fatalf("stored group = %+v", g)
	}
}

// A group removed from the settings since the preview, and a relay group,
// list their members but cannot be changed.
func TestAggregateGraphMembersReadOnly(t *testing.T) {
	api := fake.NewInstant()
	e, _ := testEnv(api)
	p := NewAggregates(e)
	tt := ui.NewTester(p.View, 1200, 3000)
	p.openAggregate(nil)
	d := &p.agg
	d.sources[1].yaml = nodesYAML(20)
	d.spec.Relays = []model.AggregateRelay{{Name: "🔗 中转", Relay: "节点 0", Landing: "节点 1"}}
	p.previewAggregate()
	tt.Frame()
	tt.Frame()
	d.groupOpen["🔗 中转"] = true
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if !tt.HasText("中转组的成员由「中转代理组」里的正则决定，请在高级模式中修改。") {
		t.Fatalf("relay: %q", tt.Texts())
	}
	last := &d.preview.GroupViews[len(d.preview.GroupViews)-1]
	if len(last.List) != 10 || last.List[0].Ref != "node:节点 00" {
		t.Fatalf("relay members = %+v", last.List)
	}
	before := d.spec.Clone()
	d.toggleMember(last, "node:节点 00")
	gone := &d.preview.GroupViews[2]
	d.setModule(gone.ID, false)
	before.Groups = d.spec.Clone().Groups
	d.toggleMember(gone, gone.List[0].Ref)
	if before.Template = ""; !reflect.DeepEqual(before, d.spec.Clone()) {
		t.Fatalf("changed: %+v", d.spec)
	}
	// Many members: a search narrows them.
	d.groupOpen["🔗 中转"], d.groupOpen["🚀 节点选择"] = false, true
	d.memberQ["🚀 节点选择"] = "节点 1"
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	n := 0
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleRadio && strings.HasPrefix(a.Name, "设为默认：") {
			n++
		}
	}
	if n != 10 {
		t.Fatalf("%d members after searching", n)
	}
}

// An empty description, or one that only repeats the name, leaves no
// separator behind.
func TestAggregateModuleMeta(t *testing.T) {
	check := func(id string) {
		t.Helper()
		m := *profile.AggModule(id)
		g := model.AggregateGroup{ID: id}
		if got := moduleMeta(m, g); !strings.HasPrefix(got, typeLabel(profile.AggGroupType(g))) {
			t.Errorf("%s: %q", id, got)
		}
	}
	check("auto")
	if got := moduleMeta(*profile.AggModule("netflix"), model.AggregateGroup{ID: "netflix"}); !strings.HasPrefix(got, "Netflix · ") {
		t.Errorf("Chinese netflix: %q", got)
	}
	i18n.SetLang(i18n.EN)
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	check("netflix")
}

// 取消 asks before it throws away unsaved changes, and not without any.
func TestAggregateEditorCancel(t *testing.T) {
	api := fake.NewInstant()
	e, _ := testEnv(api)
	asked := 0
	var ok func()
	e.Confirm = func(title, _, _ string, _ bool, fn func()) {
		if title != "放弃修改？" {
			t.Fatalf("asked %q", title)
		}
		asked, ok = asked+1, fn
	}
	p := NewAggregates(e)
	tt := ui.NewTester(p.View, 1200, 900)
	cancel := func() {
		t.Helper()
		if err := tt.Click("取消"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	p.openAggregate(nil)
	tt.Frame()
	cancel()
	if p.agg.open || asked != 0 {
		t.Fatalf("unchanged: open %v, asked %d", p.agg.open, asked)
	}
	p.openAggregate(nil)
	p.agg.name = "改过"
	tt.Frame()
	cancel()
	if !p.agg.open || asked != 1 {
		t.Fatalf("changed: open %v, asked %d", p.agg.open, asked)
	}
	ok()
	if p.agg.open {
		t.Fatal("still open after 放弃")
	}
}

// Deleting an aggregate subscription from its card can be taken back: the
// card goes at once, the subscription when the time for 撤销 is over.
func TestAggregateDeleteUndo(t *testing.T) {
	api := fake.NewInstant()
	e, _ := testEnv(api)
	p := NewAggregates(e)
	spec := profile.DefaultAggregateSpec()
	spec.Sources = []model.AggregateSource{{ID: "a", Kind: model.AggSourceLinks, Links: "trojan://pw@tw.example.com:443#台湾"}}
	sub, err := api.SaveAggregate(model.Subscription{Name: "要删的"}, spec, false)
	if err != nil {
		t.Fatal(err)
	}
	tpl, err := api.SaveAggregateTemplate(model.AggregateTemplate{Name: "旧模板", Spec: profile.DefaultAggregateSpec()})
	if err != nil {
		t.Fatal(err)
	}
	has := func() bool {
		for _, s := range api.Subscriptions() {
			if s.ID == sub.ID {
				return true
			}
		}
		return false
	}
	tt := ui.NewTester(p.View, 1200, 900)
	tt.Frame()
	clickAccess(t, tt, ui.RoleMenuButton, "更多 要删的", 0)
	tt.Advance(time.Second)
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if tt.HasText("要删的") || !has() {
		t.Fatalf("pending: shown %v, stored %v", tt.HasText("要删的"), has())
	}
	e.FlushUndo()
	if has() {
		t.Fatal("not deleted")
	}

	p.openAggregate(nil)
	tt.Frame()
	tt.Frame()
	if n := len(p.myTemplates()); n != 1 {
		t.Fatalf("templates: %d", n)
	}
	p.deleteTemplate(tpl)
	stored := func() int {
		list, err := api.AggregateTemplates()
		if err != nil {
			t.Fatal(err)
		}
		return len(list)
	}
	if len(p.myTemplates()) != 0 || stored() != 1 {
		t.Fatalf("pending: listed %d, stored %d", len(p.myTemplates()), stored())
	}
	e.FlushUndo()
	if len(p.myTemplates()) != 0 || stored() != 0 {
		t.Fatalf("done: listed %d, stored %d", len(p.myTemplates()), stored())
	}
}

// TestAggregateErrorStays: beside the preview, too, why the form was not saved
// shows wherever the form is scrolled, once.
func TestAggregateErrorStays(t *testing.T) {
	const w, h = 1200, 700
	e, _ := testEnv(failingAPI{fake.NewInstant()})
	p := NewAggregates(e)
	tt := ui.NewTester(envtest.Themed(env.FormDesktop, p.View), w, h)
	p.openAggregate(nil)
	tt.Frame()
	p.agg.sources[2].links = "trojan://pw@tw.example.com:443#台湾"
	top, ok := tt.Find("#1")
	if !ok {
		t.Fatalf("no form: %q", tt.Texts())
	}
	tt.Scroll(200, 400, 0, 5000)
	tt.Frame()
	tt.Frame()
	if now, _ := tt.Find("#1"); now.Y >= top.Y {
		t.Fatalf("the form did not scroll: %+v from %+v", now, top)
	}
	if err := tt.Click("导入 Lanflow"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	shown := 0
	for _, s := range tt.Texts() {
		if s == "写入配置失败" {
			shown++
		}
	}
	r, _ := tt.Find("写入配置失败")
	if p.agg.err != "写入配置失败" || shown != 1 || r.H <= 0 || r.Y < 0 || r.Y+r.H > h {
		t.Fatalf("%q shows %d times, at %+v", p.agg.err, shown, r)
	}
}

// An aggregate subscription made in English keeps its English names while
// the interface changes, and what the editor offers and writes refers to
// the names in the profile.
func TestAggregateEditorLanguage(t *testing.T) {
	i18n.SetLang(i18n.EN)
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	api := fake.NewInstant()
	e, _ := testEnv(api)
	p := NewAggregates(e)
	tt := ui.NewTester(p.View, 1200, 1600)
	p.openAggregate(nil)
	tt.Frame()
	d := &p.agg
	d.name = "All"
	d.sources[2].links = "trojan://pw@hk.example.com:443#HK%20relay\ntrojan://pw@us.example.com:443#US"
	preset := profile.AggRelayPresets(d.spec.Lang)[0]
	preset.Relay, preset.Landing = "relay", "US"
	d.spec.Relays = append(d.spec.Relays, preset)
	// A template saved in Chinese brings its groups, not its language.
	d.applyMyTemplate(model.AggregateTemplate{ID: "t", Spec: model.AggregateSpec{Version: model.AggregateSpecVersion,
		Groups: profile.AggTemplate("full").Groups(), Relays: d.spec.Relays}})

	i18n.SetLang(i18n.ZH) // the interface changes while the editor is open
	check := func(when string) {
		t.Helper()
		p.previewAggregate()
		tt.Frame()
		if d.preview == nil {
			t.Fatalf("%s: no preview: %q", when, d.previewErr)
		}
		if strings.ContainsFunc(d.preview.YAML, func(r rune) bool { return r >= 0x4E00 && r <= 0x9FFF }) {
			t.Fatalf("%s: Chinese in\n%s", when, d.preview.YAML)
		}
		labels, _ := d.targetChoices()
		for _, l := range labels {
			if l != "DIRECT" && l != "REJECT" && !slices.Contains(d.preview.Groups, l) {
				t.Errorf("%s: the target %q is no group of the profile: %q", when, l, d.preview.Groups)
			}
		}
	}
	check("new")

	// Saving a group's dialog unchanged stores no name of its own.
	i := d.groupIndex("telegram")
	d.dlg.openGroup(d.spec, i)
	if d.dlg.gName != "📲 Telegram" {
		t.Fatalf("the dialog names the group %q", d.dlg.gName)
	}
	if msg := p.saveGroup(); msg != "" || d.spec.Groups[i].Name != "" {
		t.Fatalf("%q, group %+v", msg, d.spec.Groups[i])
	}
	// A rule names its group as the profile does, or as the editor lists it.
	d.dlg.openBulk()
	d.dlg.bulkText = "DOMAIN,a.example.com,📲 Telegram\nDOMAIN,b.example.com,📲 电报消息"
	tt.Frame()
	if err := tt.Click("导入"); err != nil {
		t.Fatal(err)
	}
	if len(d.spec.Rules) != 2 || d.spec.Rules[0].Target != "telegram" || d.spec.Rules[1].Target != "telegram" {
		t.Fatalf("rules %+v, %q", d.spec.Rules, d.dlg.bulkMsg)
	}
	check("edited")
	previewed := d.preview.YAML

	p.saveAggregate()
	tt.Frame()
	if d.open {
		t.Fatalf("not saved: %q", d.err)
	}
	subs := api.Subscriptions()
	sub := subs[len(subs)-1]
	p.openAggregate(&sub)
	tt.Frame()
	tt.Frame()
	if d.spec.Lang != i18n.EN {
		t.Fatalf("stored language %q", d.spec.Lang)
	}
	check("reopened")
	if d.preview.YAML != previewed {
		t.Errorf("the saved profile is not the one previewed:\n%s", d.preview.YAML)
	}
}

// TestNewAggregateLang: a new aggregate's names are in Chinese or in English,
// as its spec stores it, by the interface's language as the editor opens and
// not by a later one.
func TestNewAggregateLang(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, c := range []struct{ lang, later, want string }{
		{i18n.ZH, i18n.EN, i18n.ZH}, {i18n.EN, i18n.ZH, i18n.EN}, {i18n.JA, i18n.ZH, i18n.EN}, {i18n.KO, i18n.ZH, i18n.EN},
	} {
		i18n.SetLang(c.lang)
		e, _ := testEnv(fake.NewInstant())
		p := NewAggregates(e)
		p.openAggregate(nil)
		if got := p.agg.spec.Lang; got != c.want {
			t.Errorf("opened in %s: %q, want %q", c.lang, got, c.want)
		}
		i18n.SetLang(c.later)
		if got, want := profile.SettleAggregateLang(p.agg.fullSpec(), nil).Lang, strings.TrimPrefix(c.want, i18n.ZH); got != want {
			t.Errorf("opened in %s, saved in %s: %q, want %q", c.lang, c.later, got, want)
		}
	}
}

// What keeps the form from being built or saved goes once the form is changed:
// a source chosen, or anything else, but not by the IDs a preview gives.
func TestAggregateErrorGoes(t *testing.T) {
	const none = "请至少填写一个来源：订阅链接、YAML 配置、节点链接或已有订阅。"
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		api := failingAPI{fake.NewInstant()}
		e, _ := testEnv(api)
		e.SetForm(form)
		p := NewAggregates(e)
		w, h := 1180, 780
		if form == env.FormPhone {
			w, h = 390, 844
		}
		tt := ui.NewTester(envtest.Themed(form, p.View), w, h)
		p.openAggregate(nil)
		d := &p.agg
		frame := func() { tt.Frame(); tt.Frame() }
		says := func(when, text string, want bool) {
			t.Helper()
			frame()
			if tt.HasText(text) != want {
				t.Errorf("form %d, %s: says %q: %v, want %v (%q)", form, when, text, !want, want, d.err)
			}
		}
		for _, x := range []struct {
			name string
			try  func()
		}{{"built", p.previewAggregate}, {"saved", p.saveAggregate}} {
			x.try()
			says(x.name+" with no source", none, true)
			d.sources[0].kind = slices.Index(aggKinds, model.AggSourceSub) // its first subscription is chosen
			says(x.name+", a source chosen", none, false)
			d.sources[0].kind, d.sources[0].sub, d.sources[0].subAuto = slices.Index(aggKinds, model.AggSourceURL), "", false
		}
		d.sources[2].links = "trojan://pw@tw.example.com:443#台湾"
		d.listenOn, d.listen = true, "80x"
		p.saveAggregate()
		wrong := d.err
		says("a bad port", wrong, true)
		d.listen = "90x" // no better, and another one
		says("another port", wrong, false)
		d.listenOn = false
		p.saveAggregate()
		says("not stored", "写入配置失败", true)
		d.name = "别的名称"
		says("renamed", "写入配置失败", false)
	}
}
