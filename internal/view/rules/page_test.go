package rules

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
	"lanflow/internal/view/rules/ruleform"
)

type rec struct{ toasts, confirms []string }

func testEnv(f *fake.Fake) (*env.Env, *rec) {
	r := &rec{}
	e := &env.Env{API: f, Kit: env.Basic(), Mac: true,
		Navigate: func(env.Page, string) {},
		Arg:      func(env.Page) string { return "" },
		Toast:    func(m string, bad bool) { r.toasts = append(r.toasts, m) },
		Run: func(job func() error, ok string) {
			if err := job(); err != nil {
				r.toasts = append(r.toasts, err.Error())
			} else if ok != "" {
				r.toasts = append(r.toasts, ok)
			}
		},
		Confirm: func(title, body, okLabel string, danger bool, onOK func()) {
			r.confirms = append(r.confirms, title)
			onOK()
		},
		Redraw: func() {},
	}
	return e, r
}

// newTester shows p in a window, on a phone with the buttons it has in the
// shell's top bar.
func newTester(p *Page, w, h int) *ui.Tester {
	if !p.e.Phone {
		return ui.NewTester(envtest.Themed(env.FormDesktop, p.View), w, h)
	}
	return ui.NewTester(envtest.Themed(env.FormPhone, func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			ui.Row(c).Justify(ui.End).Children(func() {
				p.PhoneActions(c)
				b := *p.PhonePrimary()
				b.IconOnly = true
				env.Button(c.Key("primary"), b)
			})
			ui.Column(c).Grow(1).Basis(0).MinHeight(0).Children(func() { p.View(c) })
		})
	}), w, h)
}

// choose opens the menu of the button named and picks an item.
func choose(t *testing.T, tt *ui.Tester, button, item string) {
	t.Helper()
	if err := tt.Click(button); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	if err := tt.ChooseMenuItem(item); err != nil {
		t.Fatalf("%v: %q", err, tt.Menu())
	}
	tt.Frame()
}

// showDisabled lists the disabled rules alone.
func showDisabled(t *testing.T, p *Page, tt *ui.Tester) {
	t.Helper()
	button := "全部状态"
	if p.e.Phone {
		button = "更多"
	}
	choose(t, tt, button, "已停用")
}

// clickRole clicks the center of the element assistive technology knows
// by role and name, for controls whose text also shows elsewhere.
func clickRole(t *testing.T, tt *ui.Tester, role ui.Role, name string) {
	t.Helper()
	info, ok := tt.AccessByRole(role, name)
	if !ok {
		t.Fatalf("no %v named %q", role, name)
	}
	b := info.Bounds
	tt.ClickAt(b.X+b.W/2, b.Y+b.H/2)
}

func TestSectionsAndFilter(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := newTester(p, 1000, 900)
	heading := func(s string) bool {
		_, ok := tt.AccessByRole(ui.RoleHeading, s)
		return ok
	}
	const own, note = "自定义规则", "优先于订阅规则"
	for _, s := range []string{own, note, "openai.com", "域名后缀", "进程名", "订阅规则", "我的机场", "最近命中", "category-ads-all"} {
		if !tt.HasText(s) {
			t.Errorf("missing %q in %q", s, tt.Texts())
		}
	}
	// The titles tell the two apart; alone, the segment says it.
	for _, tc := range []struct {
		pick      string
		has, hasn []string
	}{
		{"自定义", []string{"openai.com"}, []string{"category-ads-all", note}},
		{"订阅", []string{"category-ads-all"}, []string{"openai.com", "我的机场"}},
		{"规则集", []string{"anti-ad", "更新全部规则集"}, []string{"openai.com", "category-ads-all", "全部状态"}},
		{"全部", []string{own, "openai.com", "订阅规则", "category-ads-all"}, []string{"anti-ad"}},
	} {
		if err := tt.Click(tc.pick); err != nil {
			t.Fatal(err)
		}
		for _, s := range tc.has {
			if !slices.Contains(tt.Texts(), s) {
				t.Errorf("%s: no %q in %q", tc.pick, s, tt.Texts())
			}
		}
		if both := tc.pick == "全部"; heading(own) != both || heading("订阅规则") != both {
			t.Errorf("%s: titles %v and %v", tc.pick, heading(own), heading("订阅规则"))
		}
		for _, s := range tc.hasn {
			if slices.Contains(tt.Texts(), s) {
				t.Errorf("%s: %q shows: %q", tc.pick, s, tt.Texts())
			}
		}
	}
	if err := tt.Click("搜索规则"); err != nil {
		t.Fatal(err)
	}
	tt.Type("steam")
	if !tt.HasText("Steam") || tt.HasText("openai.com") || !tt.HasText("没有匹配“steam”的规则") {
		t.Fatalf("search: %q", tt.Texts())
	}
	p.query, p.filter = "ANTI", showSets
	tt.Frame()
	if !hasPart(tt, "anti-ad") {
		t.Fatalf("search the rule sets: %q", tt.Texts())
	}
	p.query = "nothing"
	tt.Frame()
	if !tt.HasText("没有匹配“nothing”的规则集") {
		t.Fatalf("no rule set found: %q", tt.Texts())
	}
}

// TestSortAndDisable: 命中 sorts the subscription's rules by the most hits,
// the fewest, and back in the core's order; a rule's ⋯ disables and restores
// it.
func TestSortAndDisable(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	p.filter = showSub
	tt := newTester(p, 1000, 640)
	for _, want := range []ui.SortOrder{{Column: "hits", Descending: true}, {Column: "hits"}, {Column: "#"}, {Column: "hits", Descending: true}} {
		clickRole(t, tt, ui.RoleColumnHeader, "命中")
		tt.Frame()
		if p.sort != want {
			t.Fatalf("sort: %+v, want %+v", p.sort, want)
		}
	}
	rules := f.Rules()
	pos := p.subRows(p.loadRules())
	first := rules[pos[0]]
	// The hit counts are random: MATCH, which has no payload, may be first.
	// Its button is then named as the page names the row, by the type.
	more := "更多 " + p.subRow(first).name()
	choose(t, tt, more, "停用")
	disabled := 0
	for _, r := range f.Rules() {
		if r.Disabled {
			disabled++
		}
	}
	if disabled != 1 || !f.Rules()[first.Index].Disabled || !tt.HasText("已临时停用") || !tt.HasText("停用的规则在重新加载配置后恢复；要长期停用，请用自定义规则或覆写。") {
		t.Fatalf("disable: %d disabled, texts %q", disabled, tt.Texts())
	}
	choose(t, tt, more, "恢复")
	for _, r := range f.Rules() {
		if r.Disabled {
			t.Fatal("rule still disabled after 恢复")
		}
	}
}

func TestAddRuleValidation(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	p := New(e)
	tt := newTester(p, 1000, 800)
	if err := tt.Click("添加规则"); err != nil {
		t.Fatal(err)
	}
	if !p.form.IsOpen() {
		t.Fatal("dialog did not open")
	}
	saveOff := func(want bool) {
		t.Helper()
		if a, ok := tt.AccessByRole(ui.RoleButton, "保存"); !ok || a.Disabled != want {
			t.Fatalf("保存 with the content %q: %+v (%v), want disabled %v", p.form.Rule().Payload, a, ok, want)
		}
	}
	saveOff(true) // nothing to save yet
	clickRole(t, tt, ui.RoleTextField, "内容")
	tt.Type(" ")
	saveOff(true)
	if tt.Key(0, ui.KeyEnter); !p.form.IsOpen() || p.form.Error() != "" {
		t.Fatalf("Enter with no content: open %v, error %q", p.form.IsOpen(), p.form.Error())
	}
	tt.Key(0, ui.KeyBackspace)
	// IP 段 with a bad value.
	clickRole(t, tt, ui.RoleMenuButton, "类型")
	if err := tt.Click("IP 段"); err != nil {
		t.Fatal(err)
	}
	if p.form.Rule().Type != "IP-CIDR" {
		t.Fatalf("type after select: %+v", p.form.Rule())
	}
	clickRole(t, tt, ui.RoleTextField, "内容")
	tt.Type("10.0.0")
	saveOff(false)
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("IP 段格式不正确") || !p.form.IsOpen() {
		t.Fatalf("bad CIDR should be rejected: %q", tt.Texts())
	}
	clickRole(t, tt, ui.RoleTextField, "内容")
	tt.Key(0, ui.KeyEnd)
	tt.Type(".0/8")
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	if p.form.IsOpen() {
		t.Fatalf("dialog should close after a valid save: %q", p.form.Error())
	}
	rules := f.CustomRules()
	if len(rules) != 3 || rules[0].Type != "IP-CIDR" || rules[0].Payload != "10.0.0.0/8" || rules[0].Target != "节点选择" {
		t.Fatalf("rules after save: %+v", rules)
	}
	if len(r.toasts) != 0 || !tt.HasText("10.0.0.0/8") { // it shows in the list
		t.Fatalf("toasts: %q", r.toasts)
	}
}

func TestValidate(t *testing.T) {
	cases := []struct {
		r    model.CustomRule
		want string
	}{
		{model.CustomRule{Type: "DOMAIN-SUFFIX", Payload: "", Target: "DIRECT"}, "请填写规则内容"},
		{model.CustomRule{Type: "DOMAIN-SUFFIX", Payload: "https://a.com", Target: "DIRECT"}, "域名格式不正确"},
		{model.CustomRule{Type: "DOMAIN-SUFFIX", Payload: "a.com", Target: "DIRECT"}, ""},
		{model.CustomRule{Type: "IP-CIDR", Payload: "1.2.3.4/33", Target: "DIRECT"}, "IP 段格式不正确"},
		{model.CustomRule{Type: "IP-CIDR", Payload: "2001:db8::/32", Target: "DIRECT"}, ""},
		{model.CustomRule{Type: "PROCESS-NAME", Payload: "Steam", Target: "DIRECT"}, ""},
		{model.CustomRule{Type: "DOMAIN-KEYWORD", Payload: "a b", Target: "DIRECT"}, "关键字不能包含空格"},
	}
	for _, c := range cases {
		got := ruleform.Validate(c.r)
		if (c.want == "" && got != "") || (c.want != "" && !strings.HasPrefix(got, c.want)) {
			t.Errorf("Validate(%+v) = %q, want prefix %q", c.r, got, c.want)
		}
	}
}

func TestTestDialogAndMenu(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	p := New(e)
	tt := newTester(p, 1000, 800)
	if err := tt.Click("测试地址"); err != nil {
		t.Fatal(err)
	}
	tt.Type("www.google.com")
	if err := tt.Click("测试"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("DOMAIN-SUFFIX,google.com") || !tt.HasText("走向 节点选择 › 东京 03") || !tt.HasText("规则 #") {
		t.Fatalf("test result: %q", tt.Texts())
	}
	if err := tt.Click("关闭"); err != nil {
		t.Fatal(err)
	}

	// The ⋯ menu of a custom rule edits and deletes it.
	choose(t, tt, "更多 openai.com", "编辑…")
	if !p.form.IsOpen() || p.form.Rule().Payload != "openai.com" || !tt.HasText("编辑规则") {
		t.Fatalf("edit: open=%v rule=%+v", p.form.IsOpen(), p.form.Rule())
	}
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	if p.form.IsOpen() || tt.HasText("openai.com") || len(f.CustomRules()) != 2 {
		t.Fatalf("delete: %q, rules %+v", tt.Texts(), f.CustomRules())
	}
	e.FlushUndo()
	if len(r.confirms) != 0 || len(f.CustomRules()) != 1 || f.CustomRules()[0].Payload != "Steam" {
		t.Fatalf("delete: confirms %q, rules %+v", r.confirms, f.CustomRules())
	}
}

func TestStoppedCore(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	if err := f.StopCore(); err != nil {
		t.Fatal(err)
	}
	tt := newTester(p, 1000, 800)
	if !tt.HasText("内核未启动") || tt.HasText("订阅规则") {
		t.Fatalf("stopped state: %q", tt.Texts())
	}
	if err := tt.Click("启动内核"); err != nil {
		t.Fatal(err)
	}
	if f.Status().Core != model.CoreRunning || !tt.HasText("订阅规则") {
		t.Fatalf("after 启动内核: %v", f.Status().Core)
	}
}

// TestSubRowsCache: the matching rules are kept while the rules stay the
// same, and the rows still carry the latest hit counts.
func TestSubRowsCache(t *testing.T) {
	p := &Page{sort: ui.SortOrder{Column: "#"}}
	rules := []model.Rule{
		{Index: 0, Type: "DOMAIN", Payload: "a.com", Proxy: "DIRECT"},
		{Index: 1, Type: "DOMAIN", Payload: "b.com", Proxy: "节点选择"},
		{Index: 2, Type: "MATCH", Proxy: "节点选择"},
	}
	p.query = "B.COM"
	show := func() []model.Rule {
		pos := p.subRows(rules)
		rows := make([]model.Rule, len(pos))
		for i, at := range pos {
			rows[i] = rules[at]
		}
		return rows
	}
	rows := show()
	if len(rows) != 1 || rows[0].Payload != "b.com" {
		t.Fatalf("rows %+v", rows)
	}
	match := p.sub.match
	rules[1].HitCount = 7
	rows = show()
	if &p.sub.match[0] != &match[0] || rows[0].HitCount != 7 {
		t.Fatalf("cache not reused or hits stale: %+v", rows)
	}
	p.query = ""
	p.sort = ui.SortOrder{Column: "hits", Descending: true}
	rows = show()
	if len(rows) != 3 || rows[0].Index != 1 {
		t.Fatalf("by hits: %+v", rows)
	}
	// The same counts: the order is not made again.
	p.sub.pos[0], p.sub.pos[1] = p.sub.pos[1], p.sub.pos[0]
	if rows = show(); rows[0].Index == 1 {
		t.Fatalf("order by hits sorted again without a change: %+v", rows)
	}
	rules[2].HitCount = 9
	if rows = show(); rows[0].Index != 2 || rows[1].Index != 1 {
		t.Fatalf("by hits not re-sorted: %+v", rows)
	}
	// Back by position, both ways.
	p.sort = ui.SortOrder{Column: "#", Descending: true}
	if rows = show(); rows[0].Index != 2 || rows[2].Index != 0 {
		t.Fatalf("by position, descending: %+v", rows)
	}
}

// hitsAPI serves the fake's rules with hit counts the test sets.
type hitsAPI struct {
	*fake.Fake
	hits map[int]int64
}

func (a *hitsAPI) Rules() []model.Rule {
	rules := a.Fake.Rules()
	for i := range rules {
		rules[i].HitCount = a.hits[rules[i].Index]
	}
	return rules
}

// TestRefreshKeepsTop: sorted by hits and showing its top, the table stays
// at the top when a refresh puts another rule first, rather than follow
// the rule that was first down a row.
func TestRefreshKeepsTop(t *testing.T) {
	f := fake.NewInstant()
	api := &hitsAPI{Fake: f, hits: map[int]int64{}}
	var sub []model.Rule
	for _, r := range f.Rules() {
		if !r.Custom {
			sub = append(sub, r)
		}
	}
	if len(sub) < 3 {
		t.Skip("the fake has too few subscription rules")
	}
	for i, r := range sub {
		api.hits[r.Index] = int64(1000 - i)
	}
	e, _ := testEnv(f)
	e.API = api
	p := New(e)
	p.sort = ui.SortOrder{Column: "hits", Descending: true}
	tt := newTester(p, 1000, 640)
	if first, _ := p.table.Visible(); first != 0 {
		t.Fatalf("starts at row %d", first)
	}
	// Another rule overtakes the first one.
	api.hits[sub[2].Index] = 5000
	tt.Frame()
	tt.Frame()
	pos := p.subRows(api.Rules())
	if api.Rules()[pos[0]].Index != sub[2].Index {
		t.Fatalf("not sorted again: first is #%d", api.Rules()[pos[0]].Index)
	}
	if first, _ := p.table.Visible(); first != 0 {
		t.Fatalf("the table followed the old first rule to row %d", first)
	}
}

// TestPartitionedSortMatchesFullSort verifies that the fast-path "#" and
// partitioned "hits" sorts produce the exact same order as full
// sort.SliceStable(ruleLess) across ascending/descending orders, ties,
// custom rules, sparse indices, and unsorted-index fallbacks.
func TestPartitionedSortMatchesFullSort(t *testing.T) {
	makeDataset := func(name string, rules []model.Rule) {
		t.Helper()
		orders := []ui.SortOrder{
			{Column: "#", Descending: false},
			{Column: "#", Descending: true},
			{Column: "hits", Descending: false},
			{Column: "hits", Descending: true},
		}
		for _, ord := range orders {
			// Reference full sort over subscription rules.
			var want []int
			for i := range rules {
				if !rules[i].Custom {
					want = append(want, i)
				}
			}
			sort.SliceStable(want, func(i, j int) bool {
				return ruleLess(&rules[want[i]], &rules[want[j]], ord)
			})

			p := &Page{sort: ord}
			got := p.subRows(rules)
			if !slices.Equal(got, want) {
				t.Fatalf("%s %+v: mismatch\ngot:  %v\nwant: %v", name, ord, got[:min(len(got), 20)], want[:min(len(want), 20)])
			}
		}
	}

	makeDataset("empty", nil)
	makeDataset("single-zero", []model.Rule{{Index: 0, Type: "MATCH", Proxy: "DIRECT"}})
	makeDataset("single-hit", []model.Rule{{Index: 0, Type: "MATCH", Proxy: "DIRECT", HitCount: 42}})
	makeDataset("all-zero", []model.Rule{
		{Index: 0, Type: "DOMAIN", Payload: "a.com", Proxy: "DIRECT"},
		{Index: 1, Type: "DOMAIN", Payload: "b.com", Proxy: "DIRECT"},
		{Index: 2, Type: "DOMAIN", Payload: "c.com", Proxy: "DIRECT"},
	})
	makeDataset("all-nonzero-ties", []model.Rule{
		{Index: 0, Type: "DOMAIN", Payload: "a.com", Proxy: "DIRECT", HitCount: 10},
		{Index: 1, Type: "DOMAIN", Payload: "b.com", Proxy: "DIRECT", HitCount: 5},
		{Index: 2, Type: "DOMAIN", Payload: "c.com", Proxy: "DIRECT", HitCount: 10},
		{Index: 3, Type: "DOMAIN", Payload: "d.com", Proxy: "DIRECT", HitCount: 5},
	})
	makeDataset("mixed-custom-and-ties", []model.Rule{
		{Index: 0, Type: "DOMAIN", Payload: "custom.com", Proxy: "DIRECT", HitCount: 99, Custom: true},
		{Index: 1, Type: "DOMAIN", Payload: "a.com", Proxy: "DIRECT", HitCount: 0},
		{Index: 2, Type: "DOMAIN", Payload: "b.com", Proxy: "DIRECT", HitCount: 10},
		{Index: 3, Type: "DOMAIN", Payload: "c.com", Proxy: "DIRECT", HitCount: 0},
		{Index: 4, Type: "DOMAIN", Payload: "d.com", Proxy: "DIRECT", HitCount: 10},
		{Index: 5, Type: "DOMAIN", Payload: "e.com", Proxy: "DIRECT", HitCount: 5},
		{Index: 6, Type: "DOMAIN", Payload: "f.com", Proxy: "DIRECT", HitCount: 0},
	})
	makeDataset("unsorted-index-fallback", []model.Rule{
		{Index: 5, Type: "DOMAIN", Payload: "a.com", Proxy: "DIRECT", HitCount: 0},
		{Index: 2, Type: "DOMAIN", Payload: "b.com", Proxy: "DIRECT", HitCount: 7},
		{Index: 8, Type: "DOMAIN", Payload: "c.com", Proxy: "DIRECT", HitCount: 0},
		{Index: 2, Type: "DOMAIN", Payload: "d.com", Proxy: "DIRECT", HitCount: 7},
	})

	// Randomized 2,000 rules (~5% non-zero hits with duplicate hit counts).
	rng := rand.New(rand.NewPCG(42, 99))
	large := make([]model.Rule, 2000)
	for i := range large {
		var hc int64
		if rng.IntN(20) == 0 {
			hc = int64(1 + rng.IntN(15))
		}
		large[i] = model.Rule{
			Index:    i,
			Type:     "DOMAIN-SUFFIX",
			Payload:  fmt.Sprintf("host-%d.example.com", i),
			Proxy:    "DIRECT",
			HitCount: hc,
			Custom:   i < 5,
		}
	}
	makeDataset("large-2000", large)
}

// TestHitsSigAndCustomHitsGatedByRulesGen verifies that neither hitsSig nor
// customHits rescans rules while p.rulesGen is unchanged, and both refresh
// once TopicRules advances p.rulesGen.
func TestHitsSigAndCustomHitsGatedByRulesGen(t *testing.T) {
	f := fake.NewInstant()
	api := &hitsAPI{Fake: f, hits: map[int]int64{}}
	e, _ := testEnv(f)
	e.API = api
	p := New(e)
	p.sort = ui.SortOrder{Column: "hits", Descending: true}

	rules := p.loadRules()
	if p.rulesGen != 1 {
		t.Fatalf("rulesGen=%d want 1", p.rulesGen)
	}
	pos := p.subRows(rules)
	if p.sub.hitsGen != 1 {
		t.Fatalf("hitsGen=%d want 1", p.sub.hitsGen)
	}
	origHitsSig := p.sub.hits
	origFirst := pos[0]

	customHits := p.loadCustomHits(rules)
	if p.customHitsGen != 1 {
		t.Fatalf("customHitsGen=%d want 1", p.customHitsGen)
	}
	var customIdx = -1
	var subIdx = -1
	for i := range rules {
		if rules[i].Custom && customIdx < 0 {
			customIdx = i
		}
		if !rules[i].Custom && i != origFirst && subIdx < 0 {
			subIdx = i
		}
	}
	if customIdx < 0 || subIdx < 0 {
		t.Fatalf("expected both custom and sub rules in fake, got customIdx=%d subIdx=%d", customIdx, subIdx)
	}
	origCustomHit := customHits[rules[customIdx].CustomID].HitCount

	// Mutate p.rules in place without advancing rulesGen: neither hitsSig nor
	// customHits should rescan.
	p.rules[subIdx].HitCount = 999999
	p.rules[customIdx].HitCount = origCustomHit + 777

	pos2 := p.subRows(p.rules)
	if p.sub.hits != origHitsSig || pos2[0] != origFirst {
		t.Fatalf("subRows rescanned hits without rulesGen change: hits=%d (want %d), first=%d (want %d)",
			p.sub.hits, origHitsSig, pos2[0], origFirst)
	}
	customHits2 := p.loadCustomHits(p.rules)
	if got := customHits2[rules[customIdx].CustomID].HitCount; got != origCustomHit {
		t.Fatalf("loadCustomHits rescanned without rulesGen change: got %d want %d", got, origCustomHit)
	}

	// Steady-state calls must allocate 0 bytes.
	if allocs := testing.AllocsPerRun(100, func() {
		_ = p.subRows(p.rules)
		_ = p.loadCustomHits(p.rules)
	}); allocs != 0 {
		t.Fatalf("steady-state subRows + loadCustomHits allocated %.1f times, want 0", allocs)
	}

	// Advancing TopicRules (p.stale.Mark()) refreshes rulesGen, hitsSig, and customHits.
	api.hits[rules[subIdx].Index] = 888888
	api.hits[rules[customIdx].Index] = origCustomHit + 555
	p.stale.Mark()
	rules3 := p.loadRules()
	if p.rulesGen != 2 {
		t.Fatalf("rulesGen=%d want 2", p.rulesGen)
	}
	pos3 := p.subRows(rules3)
	if p.sub.hitsGen != 2 || rules3[pos3[0]].Index != rules[subIdx].Index {
		t.Fatalf("after rulesGen bump: hitsGen=%d firstIdx=%d want %d",
			p.sub.hitsGen, rules3[pos3[0]].Index, rules[subIdx].Index)
	}
	customHits3 := p.loadCustomHits(rules3)
	if p.customHitsGen != 2 {
		t.Fatalf("customHitsGen=%d want 2", p.customHitsGen)
	}
	if got := customHits3[rules[customIdx].CustomID].HitCount; got != origCustomHit+555 {
		t.Fatalf("customHits not refreshed: got %d want %d", got, origCustomHit+555)
	}
}

type countingAPI struct {
	*fake.Fake
	rulesCalls     atomic.Int32
	customCalls    atomic.Int32
	providersCalls atomic.Int32
	subsCalls      atomic.Int32
}

func (a *countingAPI) Rules() []model.Rule {
	a.rulesCalls.Add(1)
	return a.Fake.Rules()
}

func (a *countingAPI) CustomRules() []model.CustomRule {
	a.customCalls.Add(1)
	return a.Fake.CustomRules()
}

func (a *countingAPI) RuleProviders() []model.RuleProvider {
	a.providersCalls.Add(1)
	return a.Fake.RuleProviders()
}

func (a *countingAPI) Subscriptions() []model.Subscription {
	a.subsCalls.Add(1)
	return a.Fake.Subscriptions()
}

// TestPerFrameCachingDesktopAndPhone verifies that repeated frames do not
// re-fetch Rules, CustomRules, RuleProviders, or Subscriptions on either
// desktop or phone layouts.
func TestPerFrameCachingDesktopAndPhone(t *testing.T) {
	for _, phone := range []bool{false, true} {
		name := "desktop"
		if phone {
			name = "phone"
		}
		t.Run(name, func(t *testing.T) {
			f := fake.NewInstant()
			api := &countingAPI{Fake: f}
			e, _ := testEnv(f)
			e.API = api
			e.Phone, e.Mobile, e.Touch = phone, phone, phone
			p := New(e)

			p.filter = showSets
			tt := newTester(p, 400, 700)
			p.filter = showAll
			tt.Frame()
			tt.Frame()
			tt.Frame()

			if got := api.rulesCalls.Load(); got != 1 {
				t.Errorf("Rules() called %d times across 4 frames, want 1", got)
			}
			if got := api.customCalls.Load(); got != 1 {
				t.Errorf("CustomRules() called %d times across 4 frames, want 1", got)
			}
			if got := api.providersCalls.Load(); got != 1 {
				t.Errorf("RuleProviders() called %d times across 4 frames, want 1", got)
			}
			if got := api.subsCalls.Load(); got != 1 {
				t.Errorf("Subscriptions() called %d times across 4 frames, want 1", got)
			}
			if p.rulesGen != 1 {
				t.Errorf("rulesGen=%d, want 1", p.rulesGen)
			}

			// Emitting TopicRules refreshes rules/custom/providers, not subscriptions.
			p.stale.Mark()
			tt.Frame()
			if got := api.rulesCalls.Load(); got != 2 {
				t.Errorf("after TopicRules: Rules()=%d want 2", got)
			}
			if got := api.subsCalls.Load(); got != 1 {
				t.Errorf("after TopicRules: Subscriptions()=%d want 1", got)
			}

			// Emitting TopicSubs refreshes subscriptions, not rules.
			p.subsStale.Mark()
			tt.Frame()
			if got := api.subsCalls.Load(); got != 2 {
				t.Errorf("after TopicSubs: Subscriptions()=%d want 2", got)
			}
			if got := api.rulesCalls.Load(); got != 2 {
				t.Errorf("after TopicSubs: Rules()=%d want 2", got)
			}

			// Hidden() releases caches and next frame reloads cleanly.
			p.Hidden()
			if p.rules != nil || p.customHits != nil || p.customRules != nil || p.provs != nil {
				t.Fatalf("Hidden() did not clear caches")
			}
			tt.Frame()
			if got := api.rulesCalls.Load(); got != 3 {
				t.Errorf("after Hidden+Frame: Rules()=%d want 3", got)
			}
		})
	}
}

func TestContainsFold(t *testing.T) {
	cases := []struct {
		s, q string
	}{
		{"", ""},
		{"abc", ""},
		{"", "a"},
		{"a", "ab"},
		{"DOMAIN-SUFFIX", "suffix"},
		{"DOMAIN-SUFFIX", "domain-suffix"},
		{"DOMAIN-SUFFIX", "DOMAIN"},
		{"www.Google.COM", "google"},
		{"www.Google.COM", "goo.gl"},
		{"192.168.1.0/24", "168.1"},
		{"美国节点 US-01", "us-01"},
		{"美国节点 US-01", "美国"},
		{"美国节点 US-01", "香港"},
		{"节点选择", "google"},
		{"节点选择", "选择"},
		{"DIRECT", "直连"},
		{"Über", "über"},
		{"ÜBER", "ber"},
		{"Москва", "москва"},
		{"Αθήνα", "αθήνα"},
		{"Café", "café"},
		{"İstanbul", "i"},
		{"abİ", "abi"},
		{"İbc", "ibc"},
		{"aİc", "aic"},
		{"Kelvin", "kelvin"},
		{"aK", "ak"},
		{"abK", "abk"},
		{"xK", "ak"},
		{"—", "a"},
		{"→ DIRECT", "direct"},
	}
	for _, tc := range cases {
		lq := strings.ToLower(tc.q)
		want := strings.Contains(strings.ToLower(tc.s), lq)
		got := containsFold(tc.s, lq)
		if got != want {
			t.Errorf("containsFold(%q, %q) = %v, want %v", tc.s, lq, got, want)
		}
	}

	// Verify Unicode table invariants relied upon by containsFold.
	for r := rune(0x80); r <= unicode.MaxRune; r++ {
		if lo := unicode.ToLower(r); lo < 0x80 {
			if r != '\u0130' && r != '\u212A' {
				t.Errorf("unexpected non-ASCII rune %U lowering to ASCII %U", r, lo)
			}
		}
	}
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if lo := unicode.ToLower(r); lo != r {
			if unicode.SimpleFold(lo) == lo {
				t.Errorf("rune %U lowers to %U whose SimpleFold is itself", r, lo)
			}
		}
	}

	// Verify zero allocations on ASCII queries (pure ASCII and mixed CJK haystacks)
	// and uncased CJK queries.
	allocCases := [][2]string{
		{"DOMAIN-SUFFIX", "suffix"},
		{"www.Google.COM", "google"},
		{"www.Google.COM", "missing"},
		{"美国节点 US-01", "us-01"},
		{"节点选择", "google"},
		{"美国节点 US-01", "美国"},
		{"美国节点 US-01", "香港"},
	}
	for _, ac := range allocCases {
		if allocs := testing.AllocsPerRun(100, func() {
			_ = containsFold(ac[0], ac[1])
		}); allocs != 0 {
			t.Errorf("containsFold(%q, %q) allocated %.1f times, want 0", ac[0], ac[1], allocs)
		}
	}
}

func makeBenchRules(n int) []model.Rule {
	types := []string{"DOMAIN-SUFFIX", "DOMAIN", "DOMAIN-KEYWORD", "IP-CIDR", "RULE-SET"}
	proxies := []string{"节点选择", "香港节点 HK-01", "DIRECT", "REJECT", "美国节点 US-02"}
	rules := make([]model.Rule, n)
	for i := range rules {
		var hc int64
		if i%50 == 0 { // 200 non-zero hit rules out of 10,000
			hc = int64((i*37)%1000 + 1)
		}
		rules[i] = model.Rule{
			Index:    i,
			Type:     types[i%len(types)],
			Payload:  fmt.Sprintf("sub%d.Service-%d.Example.COM", i%100, i),
			Proxy:    proxies[i%len(proxies)],
			HitCount: hc,
			Custom:   i < 10,
		}
	}
	return rules
}

func BenchmarkSubRowsFilter10k(b *testing.B) {
	rules := makeBenchRules(10_000)
	p := &Page{sort: ui.SortOrder{Column: "#"}, rules: rules, rulesOK: true, rulesGen: 1}
	queries := []string{"google", "service-99", "example.com", "direct", "hk-01"}
	// Warm up slice capacity.
	p.query = queries[0]
	_ = p.subRows(rules)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		p.query = queries[i%len(queries)]
		_ = p.subRows(rules)
	}
}

func BenchmarkSubRowsHitSort10k(b *testing.B) {
	rules := makeBenchRules(10_000)
	p := &Page{sort: ui.SortOrder{Column: "hits", Descending: true}, rules: rules, rulesOK: true, rulesGen: 1}
	_ = p.subRows(rules)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		p.sort.Descending = i%2 == 0
		_ = p.subRows(rules)
	}
}

func BenchmarkSubRowsCachedFrame10k(b *testing.B) {
	rules := makeBenchRules(10_000)
	p := &Page{sort: ui.SortOrder{Column: "hits", Descending: true}, rules: rules, rulesOK: true, rulesGen: 1}
	_ = p.subRows(rules)
	_ = p.loadCustomHits(rules)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = p.subRows(rules)
		_ = p.loadCustomHits(rules)
	}
}

func BenchmarkContainsFoldASCII(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = containsFold("sub42.Service-9999.Example.COM", "service-9999")
	}
}

func TestSubRowsHitAndDisabledFilters(t *testing.T) {
	rules := []model.Rule{
		{Index: 0, Type: "DOMAIN", Payload: "custom.com", Proxy: "DIRECT", HitCount: 10, Custom: true},
		{Index: 1, Type: "DOMAIN", Payload: "hit-enabled.com", Proxy: "DIRECT", HitCount: 5, Disabled: false},
		{Index: 2, Type: "DOMAIN", Payload: "zero-enabled.com", Proxy: "DIRECT", HitCount: 0, Disabled: false},
		{Index: 3, Type: "DOMAIN", Payload: "hit-disabled.com", Proxy: "DIRECT", HitCount: 2, Disabled: true},
		{Index: 4, Type: "DOMAIN", Payload: "zero-disabled.com", Proxy: "DIRECT", HitCount: 0, Disabled: true},
	}
	p := &Page{sort: ui.SortOrder{Column: "#"}}

	// Hit-only filter.
	p.onlyHit = true
	pos := p.subRows(rules)
	if len(pos) != 2 || rules[pos[0]].Index != 1 || rules[pos[1]].Index != 3 {
		t.Fatalf("onlyHit: pos=%v", pos)
	}
	// Increasing hit count of an already-hit rule keeps hitMask unchanged and reuses match cache.
	matchPtr := &p.sub.match[0]
	rules[1].HitCount = 9
	pos = p.subRows(rules)
	if &p.sub.match[0] != matchPtr || len(pos) != 2 {
		t.Fatalf("onlyHit cache not reused when hit mask unchanged: pos=%v", pos)
	}
	// A zero-hit rule gaining a hit invalidates hitMask and updates results.
	rules[2].HitCount = 1
	pos = p.subRows(rules)
	if len(pos) != 3 || rules[pos[1]].Index != 2 {
		t.Fatalf("onlyHit did not invalidate on new hit: pos=%v", pos)
	}
	rules[2].HitCount = 0

	// Disabled-only filter.
	p.onlyHit = false
	p.onlyDisabled = true
	pos = p.subRows(rules)
	if len(pos) != 2 || rules[pos[0]].Index != 3 || rules[pos[1]].Index != 4 {
		t.Fatalf("onlyDisabled: pos=%v", pos)
	}
	matchPtr = &p.sub.match[0]
	_ = p.subRows(rules)
	if &p.sub.match[0] != matchPtr {
		t.Fatalf("onlyDisabled cache not reused when disabled mask unchanged")
	}
	// Enabling a disabled rule invalidates disMask.
	rules[4].Disabled = false
	pos = p.subRows(rules)
	if len(pos) != 1 || rules[pos[0]].Index != 3 {
		t.Fatalf("onlyDisabled did not invalidate after re-enable: pos=%v", pos)
	}
	rules[4].Disabled = true

	// Combined onlyHit + onlyDisabled.
	p.onlyHit = true
	p.onlyDisabled = true
	pos = p.subRows(rules)
	if len(pos) != 1 || rules[pos[0]].Index != 3 {
		t.Fatalf("onlyHit+onlyDisabled: pos=%v", pos)
	}

	// Steady-state with cached rulesGen must allocate 0 times.
	p.rules = rules
	p.rulesOK = true
	p.rulesGen = 1
	_ = p.subRows(p.rules)
	if allocs := testing.AllocsPerRun(100, func() {
		_ = p.subRows(p.rules)
		_ = p.countDisabledRules(p.rules)
	}); allocs != 0 {
		t.Fatalf("steady-state filtered subRows + countDisabledRules allocated %.1f times, want 0", allocs)
	}
}

func TestQuickFilterUIAndBatchRestore(t *testing.T) {
	for _, phone := range []bool{false, true} {
		name := "desktop"
		if phone {
			name = "phone"
		}
		t.Run(name, func(t *testing.T) {
			f := fake.NewInstant()
			var subIndices []int
			for _, r := range f.Rules() {
				if !r.Custom {
					subIndices = append(subIndices, r.Index)
				}
			}
			if len(subIndices) < 2 {
				t.Fatalf("need at least 2 subscription rules, got %d", len(subIndices))
			}
			if err := f.SetRuleDisabled(subIndices[0], true); err != nil {
				t.Fatal(err)
			}
			if err := f.SetRuleDisabled(subIndices[1], true); err != nil {
				t.Fatal(err)
			}
			e, rec := testEnv(f)
			e.Phone, e.Mobile, e.Touch = phone, phone, phone
			p := New(e)
			w, h := 1000, 800
			if phone {
				w, h = 420, 760
			}
			tt := newTester(p, w, h)
			const note = "停用的规则在重新加载配置后恢复；要长期停用，请用自定义规则或覆写。"
			if !tt.HasText("恢复全部已停用") || !tt.HasText(note) {
				t.Fatalf("missing the restore button: %q", tt.Texts())
			}
			showDisabled(t, p, tt)
			if !p.onlyDisabled || p.onlyHit || !tt.HasText("已停用") || !tt.HasText("没有符合筛选条件的规则") { // of the custom ones
				t.Fatalf("已停用: %v %v %q", p.onlyDisabled, p.onlyHit, tt.Texts())
			}
			if pos := p.subRows(p.rules); len(pos) != 2 {
				t.Fatalf("%d disabled rules of the subscription, want 2", len(pos))
			}
			// Batch restore all disabled rules.
			if err := tt.Click("恢复全部已停用"); err != nil {
				t.Fatal(err)
			}
			for _, r := range f.Rules() {
				if r.Disabled {
					t.Fatalf("rule #%d still disabled after batch restore", r.Index)
				}
			}
			if tt.HasText("恢复全部已停用") || tt.HasText(note) {
				t.Fatalf("batch restore button should hide once 0 disabled rules remain")
			}
			if !tt.HasText("没有符合筛选条件的规则") {
				t.Fatalf("expected filtered empty message, got %q", tt.Texts())
			}
			if len(rec.toasts) == 0 || rec.toasts[len(rec.toasts)-1] != "已恢复 2 条停用规则" {
				t.Fatalf("unexpected toasts: %q", rec.toasts)
			}
		})
	}
}

func TestArgTestAndUpdateAllProviders(t *testing.T) {
	f := fake.NewInstant()
	e, rec := testEnv(f)
	arg := "test"
	e.Arg = func(page env.Page) string {
		if page != env.Rules {
			return ""
		}
		a := arg
		arg = ""
		return a
	}
	p := New(e)
	tt := newTester(p, 1000, 800)
	// Called what the button that opens it is.
	if _, named := tt.AccessByRole(ui.RoleDialog, "测试地址"); !p.testOpen || !named {
		t.Fatalf("e.Arg(env.Rules)==\"test\" did not open test dialog: open=%v texts=%q", p.testOpen, tt.Texts())
	}
	if err := tt.Click("关闭"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("规则集"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("更新全部规则集") {
		t.Fatalf("missing 更新全部规则集 button: %q", tt.Texts())
	}
	before := f.RuleProviders()[0].UpdatedAt
	if err := tt.Click("更新全部规则集"); err != nil {
		t.Fatal(err)
	}
	if !f.RuleProviders()[0].UpdatedAt.After(before) {
		t.Fatalf("UpdateAllRuleProviders did not refresh UpdatedAt")
	}
	if len(rec.toasts) != 0 { // the rows say when
		t.Fatalf("toasts: %q", rec.toasts)
	}

	// Stopped core ignores "test" arg rather than queueing a stale modal.
	if err := f.StopCore(); err != nil {
		t.Fatal(err)
	}
	arg = "test"
	tt.Frame()
	if p.testOpen {
		t.Fatal("test dialog should not open when core is stopped")
	}
}

func TestJumpToRuleLocatesAndClearsFilters(t *testing.T) {
	rules := []model.Rule{
		{Index: 0, Type: "DomainSuffix", Payload: "openai.com", Proxy: "节点选择", Custom: true, CustomID: "c1"},
		{Index: 1, Type: "DomainSuffix", Payload: "google.com", Proxy: "节点选择", HitCount: 0, Disabled: false},
		{Index: 2, Type: "DomainSuffix", Payload: "github.com", Proxy: "节点选择", HitCount: 3, Disabled: true},
		{Index: 3, Type: "Match", Payload: "", Proxy: "DIRECT", HitCount: 10},
	}
	custom := []model.CustomRule{
		{ID: "c1", Type: "DOMAIN-SUFFIX", Payload: "OpenAI.com", Target: "节点选择"},
	}

	selected := -1
	p := &Page{
		sort:               ui.SortOrder{Column: "#"},
		selectedRow:        selected,
		highlightRuleIndex: -1,
		pendingPhoneJump:   -1,
		testOpen:           true,
		filter:             1, // 自定义 only — hides subscription rules
		query:              "nomatch",
		onlyHit:            true,
		onlyDisabled:       true,
	}
	p.table.Selected = &p.selectedRow

	// Jump to subscription rule #1 (index 1, 0 hits, not disabled): must clear all conflicting filters.
	rowIdx, ok := p.jumpToRuleIn(rules, custom, model.RuleMatch{
		Host:      "www.google.com",
		RuleIndex: 1,
		Rule:      "DomainSuffix,google.com",
		Policy:    "节点选择",
	})
	if !ok || rowIdx != 0 {
		t.Fatalf("jumpToRuleIn sub rule: rowIdx=%d ok=%v", rowIdx, ok)
	}
	if p.testOpen {
		t.Fatal("testOpen should be false after jump")
	}
	if p.filter != 0 || p.query != "" || p.onlyHit || p.onlyDisabled {
		t.Fatalf("conflicting filters not cleared: filter=%d query=%q onlyHit=%v onlyDisabled=%v",
			p.filter, p.query, p.onlyHit, p.onlyDisabled)
	}
	if p.selectedRow != 0 || !p.isSubRuleHighlighted(1) {
		t.Fatalf("matched row not selected/highlighted: selectedRow=%d highlight=%d", p.selectedRow, p.highlightRuleIndex)
	}

	// Jump to a rule already visible under active filters keeps non-conflicting filters intact.
	p.onlyHit = true
	p.testOpen = true
	rowIdx, ok = p.jumpToRuleIn(rules, custom, model.RuleMatch{
		Host:      "example.org",
		RuleIndex: 3,
		Rule:      "Match",
		Policy:    "DIRECT",
	})
	if !ok || rowIdx != 1 || !p.onlyHit || p.selectedRow != 1 {
		t.Fatalf("visible jump should preserve non-conflicting filter: rowIdx=%d ok=%v onlyHit=%v sel=%d",
			rowIdx, ok, p.onlyHit, p.selectedRow)
	}

	// Jump to custom rule while filtered to 订阅 only and mismatched query.
	p.filter = 2
	p.query = "nomatch"
	p.testOpen = true
	cIdx, ok := p.jumpToRuleIn(rules, custom, model.RuleMatch{
		Host:      "api.openai.com",
		RuleIndex: 0,
		Rule:      "DomainSuffix,openai.com",
		Custom:    true,
		CustomID:  "c1",
		Policy:    "节点选择",
	})
	if !ok || cIdx != 0 || p.filter != 0 || p.query != "" || !p.isCustomHighlighted("c1") {
		t.Fatalf("jump to custom rule: idx=%d ok=%v filter=%d query=%q hl=%q",
			cIdx, ok, p.filter, p.query, p.highlightCustomID)
	}

	// Negative RuleIndex returns false and closes test dialog.
	p.testOpen = true
	if idx, ok := p.jumpToRuleIn(rules, custom, model.RuleMatch{Host: "bad", RuleIndex: -1}); ok || idx != -1 || p.testOpen {
		t.Fatalf("invalid rule index: idx=%d ok=%v testOpen=%v", idx, ok, p.testOpen)
	}
}

func TestTestResultJumpAndQuickAddUI(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := newTester(p, 1000, 800)

	// Set conflicting filters before opening the test dialog.
	p.filter = 1
	p.query = "steam"
	p.onlyDisabled = true
	tt.Frame()

	if err := tt.Click("测试地址"); err != nil {
		t.Fatal(err)
	}
	tt.Type("www.google.com")
	if err := tt.Click("测试"); err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	res := p.testResult
	p.mu.Unlock()
	if res == nil || res.RuleIndex < 0 {
		t.Fatalf("unexpected test result: %+v", res)
	}
	if !tt.HasText(fmt.Sprintf("规则 #%d", res.RuleIndex+1)) || !tt.HasText("定位到该规则") || !tt.HasText("添加自定义规则") {
		t.Fatalf("missing jump button or quick add button: %q", tt.Texts())
	}

	if err := tt.Click("定位到该规则"); err != nil {
		t.Fatal(err)
	}
	if p.testOpen {
		t.Fatal("test dialog should close on jump")
	}
	if p.filter != 0 || p.query != "" || p.onlyDisabled {
		t.Fatalf("filters should reset on jump: filter=%d query=%q onlyDisabled=%v", p.filter, p.query, p.onlyDisabled)
	}
	if p.selectedRow < 0 || !p.isSubRuleHighlighted(res.RuleIndex) {
		t.Fatalf("row not selected/highlighted after UI jump: selectedRow=%d hl=%d", p.selectedRow, p.highlightRuleIndex)
	}

	// Re-open test dialog and click 添加自定义规则.
	if err := tt.Click("测试地址"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("添加自定义规则"); err != nil {
		t.Fatal(err)
	}
	if p.testOpen {
		t.Fatal("test dialog should close when quick-adding custom rule")
	}
	if !p.form.IsOpen() {
		t.Fatal("rule form should open on quick add")
	}
	got := p.form.Rule()
	if got.Type != "DOMAIN" || got.Payload != "www.google.com" || got.Target != res.Policy {
		t.Fatalf("quick add pre-fill mismatch: %+v (want DOMAIN www.google.com %s)", got, res.Policy)
	}

	// IP host pre-fills IP-CIDR.
	ipRule := p.quickAddRuleFromMatch(model.RuleMatch{Host: "1.1.1.1", Policy: "DIRECT"})
	if ipRule.Type != "IP-CIDR" || ipRule.Payload != "1.1.1.1/32" || ipRule.Target != "DIRECT" {
		t.Fatalf("IP quick add pre-fill mismatch: %+v", ipRule)
	}
}

func TestCustomRuleMoveUpDown(t *testing.T) {
	a := model.CustomRule{ID: "a", Type: "DOMAIN-SUFFIX", Payload: "a.com", Target: "DIRECT"}
	b := model.CustomRule{ID: "b", Type: "DOMAIN-SUFFIX", Payload: "b.com", Target: "DIRECT"}
	c := model.CustomRule{ID: "c", Type: "DOMAIN-SUFFIX", Payload: "c.com", Target: "DIRECT"}

	if first, last := customRuleBounds(a, nil); !first || !last {
		t.Fatalf("empty all: first=%v last=%v, want true,true", first, last)
	}
	if first, last := customRuleBounds(a, []model.CustomRule{a}); !first || !last {
		t.Fatalf("single rule: first=%v last=%v, want true,true", first, last)
	}
	all := []model.CustomRule{a, b, c}
	if first, last := customRuleBounds(a, all); !first || last {
		t.Fatalf("first of 3: first=%v last=%v, want true,false", first, last)
	}
	// Middle item (even when filtered to be the only visible row) can move both up and down.
	if first, last := customRuleBounds(b, all); first || last {
		t.Fatalf("middle of 3: first=%v last=%v, want false,false", first, last)
	}
	if first, last := customRuleBounds(c, all); first || !last {
		t.Fatalf("last of 3: first=%v last=%v, want false,true", first, last)
	}

	// UI test on both desktop and phone: move first rule down, then move it back up.
	for _, phone := range []bool{false, true} {
		name := "desktop"
		if phone {
			name = "phone"
		}
		t.Run(name, func(t *testing.T) {
			f := fake.NewInstant()
			orig := f.CustomRules()
			if len(orig) < 2 {
				t.Fatalf("expected at least 2 custom rules, got %d", len(orig))
			}
			firstID, secondID := orig[0].ID, orig[1].ID
			e, _ := testEnv(f)
			e.Phone, e.Mobile, e.Touch = phone, phone, phone
			p := New(e)
			w, h := 1000, 800
			if phone {
				w, h = 420, 760
			}
			tt := newTester(p, w, h)
			more := "更多 " + orig[0].Payload

			// Also with the others filtered out.
			p.query = orig[0].Payload
			tt.Frame()
			choose(t, tt, more, "下移")
			afterDown := f.CustomRules()
			if afterDown[0].ID != secondID || afterDown[1].ID != firstID {
				t.Fatalf("after 下移: got [%s, %s], want [%s, %s]", afterDown[0].ID, afterDown[1].ID, secondID, firstID)
			}

			// Now orig[0] is last: 下移 is disabled and 上移 restores original order.
			if err := tt.Click(more); err != nil {
				t.Fatal(err)
			}
			if info, ok := tt.AccessByRole(ui.RoleMenuItem, "下移"); !ok || !info.Disabled {
				t.Fatalf("last rule 下移 should be disabled: ok=%v info=%+v", ok, info)
			}
			if err := tt.ChooseMenuItem("上移"); err != nil {
				t.Fatal(err)
			}
			afterUp := f.CustomRules()
			if afterUp[0].ID != firstID || afterUp[1].ID != secondID {
				t.Fatalf("after 上移: got [%s, %s], want [%s, %s]", afterUp[0].ID, afterUp[1].ID, firstID, secondID)
			}
		})
	}
}

// typedAPI serves the rules as the core spells their types.
type typedAPI struct {
	*fake.Fake
	rules []model.Rule
}

func (a *typedAPI) Rules() []model.Rule { return a.rules }

// TestRuleTypeShownAndSearched: the core's rule types are shown as the
// config spells them, on the desktop and the phone, and both spellings find
// them.
func TestRuleTypeShownAndSearched(t *testing.T) {
	f := fake.NewInstant()
	api := &typedAPI{Fake: f, rules: []model.Rule{
		{Index: 0, Type: "GeoSite", Payload: "youtube", Proxy: "DIRECT", Size: -1},
		{Index: 1, Type: "DomainSuffix", Payload: "example.org", Proxy: "DIRECT", Size: -1},
	}}
	for _, phone := range []bool{false, true} {
		e, _ := testEnv(f)
		e.API, e.Phone, e.Mobile, e.Touch = api, phone, phone, phone
		p := New(e)
		tt := newTester(p, 1000, 800)
		if phone {
			tt = newTester(p, 360, 780)
		}
		for _, q := range []string{"geosite", "GeoSite", "DomainSuffix", "domain-suffix"} {
			p.query = q
			if pos := p.subRows(p.loadRules()); len(pos) != 1 {
				t.Errorf("search %q: %d rules, want 1", q, len(pos))
			}
		}
		p.query = ""
		tt.Frame()
		texts := strings.Join(tt.Texts(), "\n")
		if !strings.Contains(texts, "GEOSITE") || strings.Contains(texts, "GeoSite") {
			t.Errorf("phone=%v: type shown as %q", phone, texts)
		}
	}
}

// TestColumnsFitNarrowPage: a narrow table leaves out 最近命中, then 类型,
// and no more, so that it does not scroll sideways, in both languages; on a
// tablet's page 656 wide both go.
func TestColumnsFitNarrowPage(t *testing.T) {
	defer i18n.SetLang(i18n.Lang())
	all := []string{"payload", "type", "policy", "hits", "at", "menu"}
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		i18n.SetLang(lang)
		for _, tc := range []struct {
			form    env.Form
			w, room float32
			hidden  int
		}{
			{env.FormDesktop, 1180, 920, 0},
			{env.FormDesktop, 1000, 740, 0},
			{env.FormDesktop, 880, 620, 1},
			{env.FormTablet, 744, 608, 2},
		} {
			e, _ := testEnv(fake.NewInstant())
			e.Mobile, e.Touch = tc.form == env.FormTablet, tc.form == env.FormTablet
			p := New(e)
			tt := ui.NewTester(envtest.Themed(tc.form, p.View), int(tc.w), 700)
			tt.Frame()
			var ids []string
			var need float32
			for _, col := range p.cols {
				ids = append(ids, col.ID)
				need += max(col.Width, col.MinWidth)
			}
			want := slices.DeleteFunc(slices.Clone(all), func(id string) bool { return slices.Contains(hiddenColumns[:tc.hidden], id) })
			if !slices.Equal(ids, want) || p.colsKey.room != tc.room || need > tc.room {
				t.Errorf("%s %v: columns %v take %v of %v, want %v", lang, tc.w, ids, need, p.colsKey.room, want)
			}
			if tt.HasText(i18n.T("最近命中")) != (tc.hidden < 1) || !tt.HasText(i18n.T("策略")) {
				t.Errorf("%s %v: %q", lang, tc.w, tt.Texts())
			}
		}
	}
}

// TestTypesWhole: the column 类型 has room for every type a rule of the user's
// can have, in each language and the font of any system.
func TestTypesWhole(t *testing.T) {
	defer i18n.SetLang(i18n.Lang())
	for _, lang := range i18n.Languages {
		i18n.SetLang(lang)
		for _, tc := range []struct {
			form env.Form
			w    int
		}{{env.FormDesktop, 1180}, {env.FormDesktop, 880}, {env.FormTablet, 1180}} {
			form := tc.form
			e, _ := testEnv(fake.NewInstant())
			e.Mobile, e.Touch = form == env.FormTablet, form == env.FormTablet
			p := New(e)
			var room float32
			wide := map[string]float32{}
			ui.NewTester(envtest.Themed(form, func(c *ui.Context) {
				p.View(c)
				size, _ := env.TextStyle(c, env.TextBody)
				for _, typ := range append([]string{"RULE-SET"}, ruleform.Types...) {
					wide[typeName(typ)], _ = c.MeasureText(0, ui.Span{Text: typeName(typ), Size: size})
				}
				room = -2 * cellPad(headHeight(c))
			}), tc.w, 820).Frame()
			at := slices.IndexFunc(p.cols, func(col ui.TableColumn) bool { return col.ID == "type" })
			if at < 0 {
				t.Fatalf("%s, form %v, %d: no 类型 in %v", lang, form, tc.w, p.cols)
			}
			room += p.cols[at].Width
			for name, w := range wide {
				if w > room {
					t.Errorf("%s, form %v, %d: %q is %v wide in %v", lang, form, tc.w, name, w, room)
				}
			}
		}
	}
}

// TestRouteColors: a policy's dot has the color of the node it leads to now,
// and follows the contrast as it does the appearance.
func TestRouteColors(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	seen := map[ui.Color]bool{} // DIRECT, in each
	tt := ui.NewTester(envtest.Themed(env.FormDesktop, func(c *ui.Context) {
		var main string
		for _, r := range f.ExitRoutes() {
			if r.Main {
				main = r.Group
			}
		}
		colors := env.RouteColorsFor(c.Theme(), f.ExitRoutes())
		for policy, want := range map[string]ui.Color{main: env.Tokens(c).Main, "DIRECT": colors["DIRECT"], "REJECT": colors["REJECT"], "REJECT-DROP": colors["REJECT"]} {
			if got := p.routeColor(c, policy); got != want {
				t.Errorf("%s is %v, want %v", policy, got, want)
			}
		}
		seen[p.routeColor(c, "DIRECT")] = true
	}), 100, 100)
	tt.SetPreferences(ui.Preferences{HighContrast: true})
	tt.Frame()
	tt.SetDark(true)
	tt.Frame()
	tt.SetPreferences(ui.Preferences{})
	tt.Frame()
	if len(seen) != 4 {
		t.Errorf("DIRECT has had the colors %v, want 4", seen)
	}
}

// A rule saved that the search or the filters leave out is said to be saved:
// nothing on the page shows it.
func TestSavedRuleOutOfSight(t *testing.T) {
	for _, phone := range []bool{false, true} {
		for _, tc := range []struct {
			name  string
			set   func(p *Page)
			shows bool
		}{
			{"all", func(*Page) {}, true},
			{"custom", func(p *Page) { p.filter = showCustom }, true},
			{"found", func(p *Page) { p.query = "EXAMPLE" }, true},
			{"searched", func(p *Page) { p.query = "steam" }, false},
			{"hit", func(p *Page) { p.onlyHit = true }, false},
			{"disabled", func(p *Page) { p.onlyDisabled = true }, false},
			{"subscription", func(p *Page) { p.filter = showSub }, false},
			{"sets", func(p *Page) { p.filter = showSets }, false},
		} {
			f := fake.NewInstant()
			e, r := testEnv(f)
			e.Phone, e.Mobile, e.Touch = phone, phone, phone
			p := New(e)
			w, h := 1000, 800
			if phone {
				w, h = 390, 844
			}
			tt := newTester(p, w, h)
			tt.SetScale(0.1) // fewer pixels to fill, which is slow under the race detector
			tc.set(p)
			p.form.Open(model.CustomRule{Type: "DOMAIN", Payload: "new.example", Target: "DIRECT"})
			tt.Frame()
			tt.Advance(time.Second)
			if err := tt.Click("保存"); err != nil {
				t.Fatal(err)
			}
			tt.Advance(time.Second)
			if p.form.IsOpen() || len(f.CustomRules()) != 3 {
				t.Fatalf("%s, phone %v: not saved: %q", tc.name, phone, p.form.Error())
			}
			if !tc.shows && tc.name != "hit" && tt.HasText("new.example") { // the fake gives a new rule hits, a core does not
				t.Errorf("%s, phone %v: the rule shows", tc.name, phone)
			}
			if tc.shows && !tt.HasText("new.example") || slices.Contains(r.toasts, "规则已保存") == tc.shows {
				t.Errorf("%s, phone %v: toasts %q, page %q", tc.name, phone, r.toasts, tt.Texts())
			}
		}
	}
}

// A screen reader is told each result of a test once: not again as the dialog
// is drawn, closed or opened.
func TestTestResultSaid(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := newTester(p, 1000, 800)
	run := func(host string) []string {
		t.Helper()
		p.testHost = host
		tt.Frame()
		tt.Announcements()
		if err := tt.Click("测试"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Frame()
		return tt.Announcements()
	}
	if err := tt.Click("测试地址"); err != nil {
		t.Fatal(err)
	}
	res, err := f.TestRule("www.google.com")
	if err != nil || res.RuleIndex < 0 {
		t.Fatalf("%+v %v", res, err)
	}
	want := fmt.Sprintf("www.google.com 命中 规则 #%d %s", res.RuleIndex+1, goesTo(res))
	for range 2 { // the same result of another run is said too
		if said := run("www.google.com"); !slices.Equal(said, []string{want}) {
			t.Errorf("said %q, want %q", said, want)
		}
	}
	p.testOpen = false
	tt.Frame()
	p.testOpen = true
	tt.Frame()
	tt.Frame()
	if said := tt.Announcements(); len(said) != 0 {
		t.Errorf("said again: %q", said)
	}
	if got := matchWords(model.RuleMatch{Host: "a.test", RuleIndex: -1}); got != "a.test 未命中任何规则" {
		t.Errorf("a miss is %q", got)
	}
}

// setsFail has no rule set it can update.
type setsFail struct{ *fake.Fake }

func (setsFail) UpdateRuleProvider(string) error { return errors.New("x") }

func (setsFail) UpdateAllRuleProviders() error { return errors.New("x") }

// A failed update says which rule set it was of, or that it was among all.
func TestRuleSetFailureTitles(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	e.API = setsFail{f}
	var said []string
	e.Notify = func(n env.Note) { said = append(said, n.Title) }
	p := New(e)
	p.filter = showSets
	tt := newTester(p, 1100, 900)
	tt.Frame()
	for _, b := range []string{"更新", "更新全部规则集"} {
		if err := tt.Click(b); err != nil {
			t.Fatalf("%v: %q", err, tt.Texts())
		}
		tt.Frame()
	}
	name := ""
	for _, pr := range f.RuleProviders() {
		if pr.VehicleType == "HTTP" {
			name = pr.Name
			break
		}
	}
	if want := []string{"「" + name + "」没有更新", "有规则集没有更新"}; !slices.Equal(said, want) {
		t.Errorf("%q, want %q", said, want)
	}
}

// TestTestButtonIcon: 测试地址, an icon alone on a phone, has that of the
// other tests: 筛选 is something else, and is in ⋯.
func TestTestButtonIcon(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	if b := New(e).testButton(true); b.Icon != "bolt" {
		t.Errorf("icon %q", b.Icon)
	}
}

// TestLowPage: over the keyboard of a tablet on its side both kinds of rules
// have their least height, one under the other, and the page scrolls. With the
// keyboard gone nothing scrolls but the lists.
func TestLowPage(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	e.Mobile, e.Touch = true, true
	p := New(e)
	tt := ui.NewTester(envtest.Themed(env.FormTablet, p.View), 1210, 834)
	settle := func() {
		for range 4 {
			tt.Frame()
			tt.Advance(100 * time.Millisecond)
		}
	}
	// tables are the bounds of the custom rules' and of the subscription's.
	tables := func() (custom, sub ui.Rect) {
		t.Helper()
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleTable && a.Name == i18n.T("自定义规则") {
				custom = a.Bounds
			} else if a.Role == ui.RoleTable && a.Name == i18n.T("订阅规则") {
				sub = a.Bounds
			}
		}
		if custom.H == 0 || sub.H == 0 {
			t.Fatalf("custom rules %+v, the subscription's %+v: %+v", custom, sub, tt.AccessAll())
		}
		return custom, sub
	}
	settle()
	custom, sub := tables()
	for _, keys := range []float32{426, 500} {
		tt.SetInsets(24, 0, keys, 0)
		settle()
		c, s := tables()
		if two := float32(tableHeadTouch + 1 + 2*48); c.H < two || s.Y < c.Y+c.H+sectionGap || s.H < 100 {
			t.Errorf("over %v of keyboard: custom rules %+v, the subscription's %+v", keys, c, s)
		}
		tt.Scroll(600, c.Y+20, 0, 2000)
		settle()
		if _, s := tables(); s.Y+s.H > 834-keys+1 {
			t.Errorf("over %v of keyboard: scrolled to its end the subscription's rules are at %+v", keys, s)
		}
		tt.Scroll(600, c.Y+20, 0, -2000)
	}
	tt.SetInsets(24, 0, 20, 0)
	settle()
	if c, s := tables(); !p.low && c.H != custom.H || p.low || s.H > sub.H {
		t.Errorf("the keyboard gone: %+v and %+v, before %+v and %+v", c, s, custom, sub)
	}
}
