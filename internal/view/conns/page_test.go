package conns

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
	"lanflow/internal/view/rules/ruleform"
)

type rec struct {
	toasts, confirms, nav []string
}

func testEnv(f *fake.Fake) (*env.Env, *rec) {
	r := &rec{}
	e := &env.Env{API: f, Kit: env.Basic(), Mac: true,
		Navigate: func(p env.Page, a string) { r.nav = append(r.nav, string(p)+":"+a) },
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

func indexOf(texts []string, s string) int {
	for i, t := range texts {
		if t == s {
			return i
		}
	}
	return -1
}

// shows reports whether the table has the column.
func shows(p *Page, id string) bool {
	return slices.ContainsFunc(p.cols, func(c ui.TableColumn) bool { return c.ID == id })
}

func TestColumnChooser(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 1200, 700)
	if !shows(p, "process") || !tt.HasText("Safari") {
		t.Fatalf("process column missing: %q", tt.Texts())
	}
	if err := tt.RightClick("主机"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("进程"); err != nil {
		t.Fatalf("%v (menu %q)", err, tt.Menu())
	}
	if got := f.Settings().ConnHiddenColumns; len(got) != 1 || got[0] != "process" {
		t.Fatalf("hidden columns saved: %v", got)
	}
	tt.Frame()
	if shows(p, "process") || tt.HasText("Safari") {
		t.Fatalf("hidden column still shown: %q", tt.Texts())
	}
	if len(p.cols) != len(allColumns)-1 {
		t.Fatalf("%d columns shown", len(p.cols))
	}
	// Hiding a second one keeps the first hidden; 显示全部列 brings them back.
	if err := tt.RightClick("主机"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("时长"); err != nil {
		t.Fatal(err)
	}
	if got := f.Settings().ConnHiddenColumns; len(got) != 2 {
		t.Fatalf("hidden columns saved: %v", got)
	}
	if err := tt.RightClick("主机"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("显示全部列"); err != nil {
		t.Fatal(err)
	}
	if got := f.Settings().ConnHiddenColumns; len(got) != 1 || got[0] != columnsChosen {
		t.Fatalf("hidden columns after 显示全部列: %v", got)
	}
	tt.Frame()
	if !shows(p, "process") || !shows(p, "dur") {
		t.Fatalf("columns not restored: %q", tt.Texts())
	}
	if len(r.toasts) != 0 {
		t.Fatalf("unexpected toasts: %q", r.toasts)
	}
}

// TestColumnsFitNarrowPage: a narrow page leaves out 规则, then 进程, then
// 时长, and no more, so that the table does not scroll sideways: at the
// minimum window, beside a tablet's rail (a content 656 wide), in both
// languages. Columns the user chose stay as chosen.
func TestColumnsFitNarrowPage(t *testing.T) {
	defer i18n.SetLang(i18n.Lang())
	shown := func(p *Page) (ids []string) {
		for _, col := range p.cols {
			ids = append(ids, col.ID)
		}
		return ids
	}
	all := []string{"host", "process", "rule", "chain", "down", "up", "total", "dur", "close"}
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		i18n.SetLang(lang)
		for _, tc := range []struct {
			form    env.Form
			w, room float32
			want    []string
		}{
			{env.FormDesktop, 1400, 1140, all},
			{env.FormDesktop, 1060, 800, []string{"host", "process", "chain", "down", "up", "total", "dur", "close"}},
			{env.FormDesktop, 1000, 740, []string{"host", "chain", "down", "up", "total", "dur", "close"}},
			// 1180 less the sidebar: 规则 would leave 主机 a few letters.
			{env.FormTablet, 1180, 918, []string{"host", "process", "chain", "down", "up", "total", "dur", "close"}},
			// 744 less the rail and the page's margins.
			{env.FormTablet, 744, 608, []string{"host", "chain", "down", "up", "total", "close"}},
		} {
			f := fake.NewInstant()
			e, _ := testEnv(f)
			e.Mobile, e.Touch = tc.form == env.FormTablet, tc.form == env.FormTablet
			p := New(e)
			tt := ui.NewTester(envtest.Themed(tc.form, p.View), int(tc.w), 700)
			tt.Frame()
			got := shown(p)
			// English titles and figures may need one more left out.
			ok := slices.Equal(got, tc.want) || lang == i18n.EN && tc.form == env.FormDesktop && tc.w < 1100 && !slices.Contains(got, "rule")
			if !ok {
				t.Errorf("%s %v: columns %v, want %v", lang, tc.w, got, tc.want)
			}
			// 主机 has all it wants, or what the others leave at their least in a
			// font wider than macOS's.
			if host := p.cols[0]; tc.w == 1180 {
				wants := min(hostWidth, tc.room-othersLeast(p))
				if host.MinWidth < wants-0.01 || host.MinWidth < hostLeast {
					t.Errorf("%s %v: 主机 has %v, want %v", lang, tc.w, host.MinWidth, wants)
				}
			}
			if host := p.cols[0]; tc.form == env.FormDesktop && host.MinWidth < hostLeast {
				t.Errorf("%s %v: 主机 has %v, less than %v", lang, tc.w, host.MinWidth, hostLeast)
			}
			if w := colsWidth(p.cols); w > tc.room {
				t.Errorf("%s %v: columns take %v, the table has %v", lang, tc.w, w, tc.room)
			}
			// The user's choice holds, however narrow the page.
			if err := app.EditSettings(f, func(s *model.Settings) { s.ConnHiddenColumns = []string{"up"} }); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			want := slices.DeleteFunc(slices.Clone(all), func(id string) bool { return id == "up" })
			if got := shown(p); !slices.Equal(got, want) {
				t.Errorf("%s %v: columns %v with a choice of the user's, want %v", lang, tc.w, got, want)
			}
		}
	}
}

// othersLeast is what the columns of p shown beside 主机 take on a tablet at
// the least: 进程 with its name, 出口 with the groups.
func othersLeast(p *Page) (sum float32) {
	var process float32
	ui.NewTester(envtest.Themed(env.FormTablet, func(c *ui.Context) { process = processWidth(c) }), 100, 100).Frame()
	for _, col := range p.least {
		switch col.ID {
		case "host":
		case "process":
			sum += max(col.Width, process)
		case "chain":
			sum += max(col.Width, p.exitWant)
		default:
			sum += col.Width
		}
	}
	return sum
}

// TestShowHiddenNarrowColumn: ticking a column a narrow page left out shows
// it, and it stays.
func TestShowHiddenNarrowColumn(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 1060, 700)
	if shows(p, "rule") || !shows(p, "process") {
		t.Fatalf("规则 shows, or 进程 does not, in a narrow window: %q", tt.Texts())
	}
	if err := tt.RightClick("主机"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("规则"); err != nil {
		t.Fatalf("%v (menu %q)", err, tt.Menu())
	}
	tt.Frame()
	if got := f.Settings().ConnHiddenColumns; len(got) != 1 || got[0] != columnsChosen || !shows(p, "rule") {
		t.Fatalf("saved %v, texts %q", got, tt.Texts())
	}
}

// TestCloseFromRow: a row's ⋯ closes its connection; the row goes, without a
// toast, also while the list is paused.
func TestCloseFromRow(t *testing.T) {
	for _, paused := range []bool{false, true} {
		f := fake.NewInstant()
		e, r := testEnv(f)
		p := New(e)
		p.sort = ui.SortOrder{Column: "host"}
		tt := ui.NewTester(p.View, 1200, 700)
		p.paused = paused
		tt.Frame()
		first := p.sorted.rows[0].Host
		if err := tt.Click("更多操作"); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem("断开"); err != nil {
			t.Fatalf("%v (menu %q)", err, tt.Menu())
		}
		tt.Frame()
		if tt.HasText(first) || len(f.Connections()) != 13 || len(r.toasts) != 0 {
			t.Errorf("paused %v: %s still listed, or %d active, toasts %q", paused, first, len(f.Connections()), r.toasts)
		}
	}
}

func TestStoppedOffersStart(t *testing.T) {
	for _, phone := range []bool{false, true} {
		f := fake.NewInstant()
		if err := f.StopCore(); err != nil {
			t.Fatal(err)
		}
		e, r := testEnv(f)
		e.Phone, e.Mobile, e.Touch = phone, phone, phone
		tt := ui.NewTester(New(e).View, 1000, 700)
		if err := tt.Click("启动内核"); err != nil {
			t.Fatalf("phone %v: %v", phone, err)
		}
		if f.Status().Core != model.CoreRunning || len(r.toasts) != 0 {
			t.Fatalf("phone %v: core %v, toasts %q", phone, f.Status().Core, r.toasts)
		}
	}
}

func TestNavigationArgFiltersByRoute(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	arg := "流媒体"
	e.Arg = func(env.Page) string { a := arg; arg = ""; return a }
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 700)
	if p.query != "流媒体" || !tt.HasText("i.ytimg.com:443") || tt.HasText("www.google.com:443") {
		t.Fatalf("query %q texts %q", p.query, tt.Texts())
	}
}

func TestSortByHostAndCloseOne(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 1200, 700)
	if !tt.HasText("活动 14") || !tt.HasText("已关闭 0") {
		t.Fatalf("counts missing: %q", tt.Texts())
	}
	if err := tt.Click("主机"); err != nil {
		t.Fatal(err)
	}
	if p.sort.Column != "host" || p.sort.Descending {
		t.Fatalf("sort after clicking the host header: %+v", p.sort)
	}
	texts := tt.Texts()
	a, b := indexOf(texts, "api.github.com:443"), indexOf(texts, "www.google.com:443")
	if a < 0 || b < 0 || a > b {
		t.Fatalf("rows not sorted by host: api.github at %d, www.google at %d", a, b)
	}
	if err := tt.Click("主机"); err != nil {
		t.Fatal(err)
	}
	if !p.sort.Descending {
		t.Fatalf("second click should reverse the order: %+v", p.sort)
	}

	// Choosing a row opens the detail panel; 断开此连接 closes it.
	if err := tt.Click("slack.com:443"); err != nil {
		t.Fatal(err)
	}
	if p.sel == "" || !tt.HasText("源地址") || !tt.HasText("规则载荷") {
		t.Fatalf("detail panel missing after choosing a row (sel=%q): %q", p.sel, tt.Texts())
	}
	if err := tt.Click("断开此连接"); err != nil {
		t.Fatal(err)
	}
	for _, c := range f.Connections() {
		if c.Host == "slack.com:443" {
			t.Fatal("connection still active after 断开此连接")
		}
	}
	if len(f.ClosedConnections()) != 1 || f.ClosedConnections()[0].Host != "slack.com:443" {
		t.Fatalf("closed list: %+v", f.ClosedConnections())
	}
	if p.sel != "" || tt.HasText("源地址") {
		t.Fatal("detail panel should close with its connection")
	}
	if len(r.toasts) != 0 {
		t.Fatalf("unexpected toasts: %q", r.toasts)
	}

	// The 已关闭 tab shows it.
	if err := tt.Click("已关闭 1"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("slack.com:443") || tt.HasText("www.google.com:443") {
		t.Fatalf("closed tab shows wrong rows: %q", tt.Texts())
	}
}

func TestAddRuleFromConnection(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	p := New(e)
	// The fake's idle connections have no order of their own by speed, and
	// beside the detail the table's scroll bar lies over the last row seen.
	p.sort = ui.SortOrder{Column: "host"}
	tt := ui.NewTester(p.View, 1000, 700)
	if err := tt.Click("rr3---sn-i3b7kn7s.googlevideo.com:443"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("此域名始终走…"); err != nil {
		t.Fatal(err)
	}
	if !p.form.IsOpen() || !tt.HasText("添加规则") {
		t.Fatal("rule dialog did not open")
	}
	if got := p.form.Rule(); got.Type != "DOMAIN-SUFFIX" || got.Payload != "googlevideo.com" || got.Target != "流媒体" {
		t.Fatalf("prefilled rule: %+v", got)
	}
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	rules := f.CustomRules()
	if len(rules) != 3 || rules[0].Payload != "googlevideo.com" || rules[0].Target != "流媒体" {
		t.Fatalf("custom rules after save: %+v", rules)
	}
	if p.form.IsOpen() {
		t.Fatal("dialog should close after saving")
	}
	if len(r.toasts) == 0 || r.toasts[len(r.toasts)-1] != "规则已保存" {
		t.Fatalf("toasts: %q", r.toasts)
	}

	// 此程序始终走… prefills PROCESS-NAME, and is disabled without a process.
	if err := tt.Click("此程序始终走…"); err != nil {
		t.Fatal(err)
	}
	if got := p.form.Rule(); got.Type != "PROCESS-NAME" || got.Payload != "Google Chrome" {
		t.Fatalf("process rule: %+v", got)
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("192.168.1.1:80"); err != nil {
		t.Fatal(err)
	}
	_ = tt.Click("此程序始终走…")
	if p.form.IsOpen() {
		t.Fatal("此程序始终走… should be disabled for a connection without a process")
	}
	if err := tt.Click("此域名始终走…"); err != nil {
		t.Fatal(err)
	}
	if got := p.form.Rule(); got.Type != "IP-CIDR" || got.Payload != "192.168.1.1/32" || got.Target != "节点选择" {
		t.Fatalf("IP rule: %+v", got)
	}
}

func TestSearchPauseAndEmptyStates(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 700)
	if err := tt.Click("搜索连接"); err != nil {
		t.Fatal(err)
	}
	tt.Type("telegram")
	if !tt.HasText("telegram.org:443") || tt.HasText("www.google.com:443") {
		t.Fatalf("search did not filter: %q", tt.Texts())
	}
	tt.Type("zzz")
	if !tt.HasText("没有匹配“telegramzzz”的连接") {
		t.Fatalf("no-match state missing: %q", tt.Texts())
	}
	p.query = ""
	tt.Frame()

	if err := tt.Click("暂停"); err != nil {
		t.Fatal(err)
	}
	if !p.paused || !tt.HasText("继续") {
		t.Fatal("pause did not toggle")
	}
	if err := f.CloseAllConnections(); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("www.google.com:443") {
		t.Fatal("paused view should keep the frozen rows")
	}
	if err := tt.Click("继续"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("暂无活动连接") {
		t.Fatalf("empty state missing: %q", tt.Texts())
	}

	if err := f.StopCore(); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("内核未启动") {
		t.Fatalf("stopped state missing: %q", tt.Texts())
	}
}

// TestCloseAllAsks: 全部断开 is in ⋯, of the list and of the topology, and
// asks first.
func TestCloseAllAsks(t *testing.T) {
	for _, view := range []int{0, 1} {
		f := fake.NewInstant()
		e, r := testEnv(f)
		p := New(e)
		p.view = view
		tt := ui.NewTester(p.View, 1000, 700)
		if err := tt.Click("更多"); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem("全部断开"); err != nil {
			t.Fatalf("view %d: %v (menu %q)", view, err, tt.Menu())
		}
		if len(r.confirms) != 1 || !strings.HasPrefix(r.confirms[0], "断开全部 14 个连接") {
			t.Fatalf("view %d: confirm %q", view, r.confirms)
		}
		if len(f.Connections()) != 0 || len(f.ClosedConnections()) != 14 || len(r.toasts) != 0 {
			t.Fatalf("view %d: %d active, %d closed, toasts %q", view, len(f.Connections()), len(f.ClosedConnections()), r.toasts)
		}
	}
}

// TestProtoFilter: ⋯ lists one protocol, a button says so and lists all
// again, and 断开筛选结果 asks and closes what is listed.
func TestProtoFilter(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 1200, 700)
	choose := func(item string) {
		t.Helper()
		if err := tt.Click("更多"); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem(item); err != nil {
			t.Fatalf("%v (menu %q)", err, tt.Menu())
		}
		tt.Frame()
	}
	choose("仅 UDP")
	if len(p.sorted.rows) != 1 || !tt.HasText("仅 UDP") {
		t.Fatalf("%d rows: %q", len(p.sorted.rows), tt.Texts())
	}
	choose("断开筛选结果")
	if len(r.confirms) != 1 || len(f.Connections()) != 13 || len(r.toasts) != 0 {
		t.Fatalf("confirms %q, %d active, toasts %q", r.confirms, len(f.Connections()), r.toasts)
	}
	if err := tt.Click("仅 UDP"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if p.proto != 0 || len(p.sorted.rows) != 13 {
		t.Fatalf("proto %d, %d rows", p.proto, len(p.sorted.rows))
	}
}

func TestSuffixOf(t *testing.T) {
	cases := map[string]string{
		"www.google.com:443":                    "google.com",
		"rr3---sn-i3b7kn7s.googlevideo.com:443": "googlevideo.com",
		"api.example.co.uk":                     "example.co.uk",
		"a.b.c.com.cn:80":                       "c.com.cn",
		"localhost":                             "localhost",
		"192.168.1.1:80":                        "192.168.1.1",
	}
	for in, want := range cases {
		if got := ruleform.SuffixOf(in); got != want {
			t.Errorf("SuffixOf(%q) = %q, want %q", in, got, want)
		}
	}
	if got := ruleName(model.Connection{Rule: "DomainSuffix"}); got != "DOMAIN-SUFFIX" {
		t.Errorf("ruleName = %q", got)
	}
	if got := ruleName(model.Connection{Rule: "IPCIDR"}); got != "IP-CIDR" {
		t.Errorf("ruleName(IPCIDR) = %q", got)
	}
}

func TestTopologyViewAndClickToList(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 700)
	if err := tt.Click("拓扑"); err != nil {
		t.Fatal(err)
	}
	if p.view != 1 || !tt.HasText("速度") || tt.HasText("www.google.com:443") {
		t.Fatalf("topology view not shown: view=%d texts %q", p.view, tt.Texts())
	}
	g := p.topo.graph
	if g == nil || len(g.Paths) != 14 {
		t.Fatalf("graph not built: %+v", g)
	}
	if _, ok := tt.Find("网络拓扑"); !ok {
		t.Fatalf("topology box not labeled: %q", tt.Texts())
	}
	tt.Frame()
	if len(p.topo.layout.Boxes) != len(g.Nodes) {
		t.Fatalf("layout not kept after painting: %d boxes for %d nodes", len(p.topo.layout.Boxes), len(g.Nodes))
	}
	// Hovering a node bar lights it; clicking it shows its connections in the list.
	var box Box
	for _, b := range p.topo.layout.Boxes {
		if g.Nodes[b.Node].Label == "流媒体" {
			box = b
		}
	}
	if box.W == 0 {
		t.Fatal("no 流媒体 group node")
	}
	tt.Move(box.X+box.W/2, box.Y+box.H/2)
	tt.Frame()
	if p.topo.hover.node != box.Node {
		t.Fatalf("hover node %d, want %d", p.topo.hover.node, box.Node)
	}
	tt.ClickAt(box.X+box.W/2, box.Y+box.H/2)
	if p.view != 0 || p.query != "流媒体" {
		t.Fatalf("click did not switch to the filtered list: view=%d query=%q", p.view, p.query)
	}
	if !tt.HasText("i.ytimg.com:443") || tt.HasText("www.google.com:443") {
		t.Fatalf("list not filtered: %q", tt.Texts())
	}

	// 含已关闭 takes the closed connections in; 流量 weighs by bytes.
	if err := f.CloseConnection("c1"); err != nil {
		t.Fatal(err)
	}
	p.query = ""
	if err := tt.Click("拓扑"); err != nil {
		t.Fatal(err)
	}
	if len(p.topo.graph.Paths) != 13 {
		t.Fatalf("%d paths after closing one", len(p.topo.graph.Paths))
	}
	// 含已关闭 lives in ⋯.
	if err := tt.Click("更多"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("含已关闭"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !p.topo.withClosed || len(p.topo.graph.Paths) != 14 {
		t.Fatalf("closed connections not included: %v, %d paths", p.topo.withClosed, len(p.topo.graph.Paths))
	}
	if err := tt.Click("流量"); err != nil {
		t.Fatal(err)
	}
	if p.topo.byTotal != 1 {
		t.Fatal("流量 not chosen")
	}
	// The search narrows the graph, and an empty match shows the empty state.
	p.query = "zzz"
	tt.Frame()
	if !tt.HasText("没有匹配“zzz”的连接") {
		t.Fatalf("empty state missing: %q", tt.Texts())
	}
}

func TestHaystackFindsSourceAndPayload(t *testing.T) {
	cn := model.Connection{Host: "a.com:443", Rule: "DomainSuffix", RulePayload: "a.com", Chains: []string{"G", "N"}, SourceIP: "10.0.0.2", SourcePort: "4000"}
	h := haystack(cn)
	for _, s := range []string{"DOMAIN-SUFFIX a.com", "10.0.0.2:4000", "G › N"} {
		if !strings.Contains(h, s) {
			t.Errorf("haystack %q lacks %q", h, s)
		}
	}
}

// countConns counts the reads of the two connection lists.
type countConns struct {
	*fake.Fake
	active, closed int
}

func (c *countConns) Connections() []model.Connection { c.active++; return c.Fake.Connections() }
func (c *countConns) ClosedConnections() []model.Connection {
	c.closed++
	return c.Fake.ClosedConnections()
}

// TestReadsListsOnce: the lists are read once for each change of the
// connections, not for each build.
func TestReadsListsOnce(t *testing.T) {
	f := fake.NewInstant()
	api := &countConns{Fake: f}
	e, _ := testEnv(f)
	e.API = api
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 700)
	tt.Frame()
	p.tab = 1
	tt.Frame()
	tt.Frame()
	if api.closed != 1 || api.active != 1 {
		t.Fatalf("read active %d times, closed %d", api.active, api.closed)
	}
}

func TestCaptureReturnFoldingView(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)

	cnLeg := model.Connection{
		ID:                  "leg-1",
		Host:                "api.example.com:443",
		CaptureLeg:          true,
		Chains:              []string{"LANFLOW-MITM-abcd"},
		CaptureReturnChains: []string{"Select", "JP-01"},
	}
	cnRet := model.Connection{
		ID:            "ret-1",
		Host:          "api.example.com:443",
		CaptureReturn: true,
		Chains:        []string{"Select", "JP-01"},
	}
	cnNorm := model.Connection{
		ID:     "norm-1",
		Host:   "plain.example.com:443",
		Chains: []string{"DIRECT"},
	}

	folded := foldCaptureConns([]model.Connection{cnLeg, cnRet, cnNorm})
	if len(folded) != 2 {
		t.Fatalf("expected 2 connections after folding, got %d", len(folded))
	}
	if got := chain(cnLeg); got != "已解密 · 回流经 Select › JP-01" {
		t.Fatalf("chain(cnLeg) = %q", got)
	}
	if got := chain(model.Connection{CaptureLeg: true, Chains: []string{"LANFLOW-MITM-abcd"}}); got != "已解密" {
		t.Fatalf("chain(unresolved leg) = %q", got)
	}
	if got := p.defaultTarget(cnLeg); got != "Select" {
		t.Fatalf("p.defaultTarget(cnLeg) = %q", got)
	}
	if !strings.Contains(haystack(cnLeg), "Select › JP-01") {
		t.Fatalf("haystack missing return chains: %q", haystack(cnLeg))
	}
	topo := topologyCaptureChains(folded)
	if len(topo) != 2 || len(topo[0].Chains) != 2 || topo[0].Chains[0] != "Select" {
		t.Fatalf("topologyCaptureChains = %+v", topo)
	}
}

// TestChosenRowWithoutFocusKeepsMutedText: since mygo 0.11 a table without
// the keyboard focus shows its chosen row in a light gray, not the accent.
// The muted columns then keep their own color: the accent's white text
// would be unreadable on that gray.
func TestChosenRowWithoutFocusKeepsMutedText(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 1400, 700)
	if err := tt.Click("slack.com:443"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("搜索连接"); err != nil { // the focus leaves the table
		t.Fatal(err)
	}
	host, ok := tt.Find("slack.com:443")
	if !ok {
		t.Fatalf("chosen row gone: %q", tt.Texts())
	}
	head, ok := tt.Find("规则")
	if !ok {
		t.Fatalf("rule column header missing: %q", tt.Texts())
	}
	img := tt.Image()
	scale := float32(img.Bounds().Dx()) / 1400
	lum := func(x, y int) float64 {
		c := img.RGBAAt(x, y)
		return (0.2126*float64(c.R) + 0.7152*float64(c.G) + 0.0722*float64(c.B)) / 255
	}
	x0, x1 := int(head.X*scale), int((head.X+90)*scale)
	// The middle half of the row, where its text is: the row's box can be
	// a pixel taller than the gray it paints (Windows), and the white of
	// the next row would count as bright.
	y0, y1 := int((host.Y+host.H/4)*scale), int((host.Y+host.H*3/4)*scale)
	// The row's background: the most common luminance in the rule cell.
	counts := map[int]int{}
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			counts[int(lum(x, y)*100)]++
		}
	}
	bg, most := 0, 0
	for l, n := range counts {
		if n > most {
			bg, most = l, n
		}
	}
	// The muted gray is darker than the row; the accent's white is only
	// some 14 points brighter than SurfacePressed, so the margin is small.
	bright := 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			if int(lum(x, y)*100) > bg+6 {
				bright++
			}
		}
	}
	if bright > 0 {
		t.Fatalf("%d pixels of the chosen, unfocused row's rule cell are brighter than its background (%d%%): text in the accent's white", bright, bg)
	}
}

// TestPausedColorsSurviveHidden: a paused page hidden and shown again holds
// its lists, and the colors of their nodes with them.
func TestPausedColorsSurviveHidden(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 1200, 700)
	color := func() ui.Color {
		key, _, _ := env.CanonicalRoute("东京 03")
		return p.colors[key]
	}
	before := color()
	if before == (ui.Color{}) {
		t.Fatal("no color for 东京 03")
	}
	if err := tt.Click("暂停"); err != nil {
		t.Fatal(err)
	}
	p.Hidden()
	tt.Frame()
	if got := color(); got != before {
		t.Errorf("color %v after hiding, want %v", got, before)
	}
}

// failsAfter closes ok connections, then fails.
type failsAfter struct {
	*fake.Fake
	ok int
}

func (f *failsAfter) CloseConnection(id string) error {
	if f.ok == 0 {
		return errors.New("关不掉")
	}
	f.ok--
	return f.Fake.CloseConnection(id)
}

// TestCloseManyWhilePaused: 全部断开 and 断开筛选结果 take the rows from a
// paused list too; of a batch that fails half way, those closed.
func TestCloseManyWhilePaused(t *testing.T) {
	for _, tc := range []struct {
		name, item  string
		fails       bool
		rows, toast int
	}{
		{name: "all", item: "全部断开", rows: 0},
		{name: "filtered", item: "断开筛选结果", rows: 0},
		{name: "half", item: "断开筛选结果", fails: true, rows: -2, toast: 1},
	} {
		f := fake.NewInstant()
		e, r := testEnv(f)
		if tc.fails {
			e.API = &failsAfter{Fake: f, ok: 2}
		}
		// As in the shell, what follows a job runs between builds.
		var done []func()
		e.RunThen = func(job func() error, then func(error)) {
			err := job()
			done = append(done, func() { then(err) })
		}
		p := New(e)
		tt := ui.NewTester(p.View, 1200, 700)
		p.paused = true
		if tc.item == "断开筛选结果" {
			p.proto = 1
		}
		tt.Frame()
		listed, active := len(p.sorted.rows), len(p.frozen.active)
		if err := tt.Click("更多"); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem(tc.item); err != nil {
			t.Fatal(err)
		}
		if len(done) != 1 {
			t.Fatalf("%s: %d jobs", tc.name, len(done))
		}
		done[0]()
		tt.Frame()
		want, left := 0, 0
		if tc.item == "断开筛选结果" {
			left = active - listed
		}
		if tc.rows < 0 {
			want, left = listed+tc.rows, active+tc.rows
		}
		if len(p.sorted.rows) != want || len(p.frozen.active) != left || len(r.toasts) != tc.toast {
			t.Errorf("%s: %d rows, %d active, toasts %q; want %d, %d", tc.name, len(p.sorted.rows), len(p.frozen.active), r.toasts, want, left)
		}
	}
}

// oldNodes leaves the first connections through nodes no exit names.
type oldNodes struct{ *fake.Fake }

func (o oldNodes) Connections() []model.Connection {
	cs := slices.Clone(o.Fake.Connections())
	for i := range cs[:5] {
		node := "B old"
		if i == 0 {
			node = "A old"
		}
		cs[i].Chains, cs[i].CaptureLeg = []string{"节点选择", node}, false
	}
	return cs
}

// TestSameColorInBothViews: a node has one color in the list and in the
// topology, also one that is no current exit.
func TestSameColorInBothViews(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	e.API = oldNodes{f}
	p := New(e)
	tt := ui.NewTester(p.View, 1200, 700)
	list := p.colors
	p.view = 1
	tt.Frame()
	if p.topo.graph == nil {
		t.Fatal("no graph")
	}
	got := p.topoColors(ui.LightTheme(), p.topo.graph)
	for _, node := range []string{"A old", "B old", "东京 03", "香港 01"} {
		key, _, _ := env.CanonicalRoute(node)
		if got[key] != list[key] || list[key] == (ui.Color{}) {
			t.Errorf("%s: list %v, topology %v", node, list[key], got[key])
		}
	}
}

// TestSortByExit: the 出口 column sorts as it reads, by node, then groups.
func TestSortByExit(t *testing.T) {
	cn := func(id string, chains ...string) model.Connection {
		return model.Connection{ID: id, Chains: chains}
	}
	rows := sortRows([]model.Connection{
		cn("b", "A 组", "乙"), cn("a2", "B 组", "甲"), cn("a1", "A 组", "甲"),
	}, ui.SortOrder{Column: "chain"})
	var ids []string
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	if want := []string{"b", "a1", "a2"}; !slices.Equal(ids, want) {
		t.Errorf("order %v, want %v", ids, want)
	}
}

// TestHostWidensFirst: what a page has beyond the least widths goes to 主机
// before the other texts.
func TestHostWidensFirst(t *testing.T) {
	cols := []ui.TableColumn{{ID: "host", MinWidth: 130}, {ID: "process", Width: 84}}
	widen(cols, hostWidth-130+10)
	if cols[0].MinWidth != hostWidth || cols[1].Width != 94 {
		t.Errorf("host %v, process %v", cols[0].MinWidth, cols[1].Width)
	}
}

// width is how wide s is at a text level of form, its text scaled.
func width(form env.Form, scale float32, level env.TextLevel, s string) (w float32) {
	tt := ui.NewTester(envtest.Themed(form, func(c *ui.Context) { w = textWidth(c, level, s) }), 100, 100)
	tt.SetPreferences(ui.Preferences{TextScale: scale})
	tt.Frame()
	return w
}

// openForm is the page in a window w wide of form.
func openForm(api app.API, f *fake.Fake, form env.Form, w int, scale float32) (*Page, *ui.Tester) {
	e, _ := testEnv(f)
	e.API = api
	e.Mobile, e.Touch = form == env.FormTablet, form == env.FormTablet
	p := New(e)
	tt := ui.NewTester(envtest.Themed(form, p.View), w, 1180)
	tt.SetPreferences(ui.Preferences{TextScale: scale})
	tt.Frame()
	return p, tt
}

// TestExitGroupsWhole: 出口 shows a node's groups whole or not at all, and the
// node whole but where enlarged text leaves a tablet no room. A tablet held
// upright has room for them, unless the font's figures are so wide that 主机
// would be narrower than hostLeast, and the widest speed whole; the columns do
// not follow the names listed.
func TestExitGroupsWhole(t *testing.T) {
	defer i18n.SetLang(i18n.Lang())
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		i18n.SetLang(lang)
		for _, scale := range []float32{1, 1.3, 2} {
			for _, tc := range []struct {
				form   env.Form
				w      int
				groups bool // at the usual text size
			}{{env.FormDesktop, 1180, false}, {env.FormDesktop, 1500, true}, {env.FormTablet, 820, true}, {env.FormTablet, 744, false}} {
				name := fmt.Sprintf("%s %d at %v", lang, tc.w, scale)
				f := fake.NewInstant()
				p, tt := openForm(f, f, tc.form, tc.w, scale)
				groups := tc.groups
				if tc.w == 820 && scale == 1 {
					// 时长 goes for them, so it does not count.
					need := hostLeast + othersLeast(p)
					if i := slices.IndexFunc(p.least, isDuration); i >= 0 {
						need -= p.least[i].Width
					}
					groups = need <= p.colsRoom
				}
				for text, level := range map[string]env.TextLevel{"东京 03": env.TextBodyStrong, "香港 01": env.TextBodyStrong, "节点选择": env.TextCaption, "流媒体": env.TextCaption} {
					r, ok := tt.Find(text)
					if level == env.TextBodyStrong && (tc.w == 744 && scale > 1 || tc.w == 820 && scale == 2) {
						continue
					}
					if want := width(tc.form, scale, level, text); ok && r.W < want-1 {
						t.Errorf("%s: %q is %v wide of %v", name, text, r.W, want)
					}
					if level == env.TextBodyStrong && !ok || level == env.TextCaption && scale == 1 && ok != groups {
						t.Errorf("%s: %q shows: %v", name, text, ok)
					}
				}
				byID := map[string]float32{}
				for _, col := range p.cols {
					byID[col.ID] = max(col.Width, col.MinWidth)
				}
				if tc.w == 820 && scale == 1 && byID["host"] < hostLeast {
					t.Errorf("%s: 主机 has %v", name, byID["host"])
				}
				if want := width(tc.form, scale, env.TextBody, widestFigures["down"]) + 20; byID["down"] < want-1 || byID["up"] < want-1 {
					t.Errorf("%s: the speeds have %v and %v, want %v", name, byID["down"], byID["up"], want)
				}
				if q, _ := openForm(oldNodes{f}, f, tc.form, tc.w, scale); !slices.EqualFunc(p.cols, q.cols, func(a, b ui.TableColumn) bool { return a.Width == b.Width && a.MinWidth == b.MinWidth }) {
					t.Errorf("%s: the columns follow the names", name)
				}
			}
		}
	}
}

// TestExitShowsFoundGroup: a row found by a group that has no room shows the
// group for the node; one whose match shows elsewhere keeps the node.
func TestExitShowsFoundGroup(t *testing.T) {
	for _, tc := range []struct {
		q, shows, not string
	}{{"节点选", "节点选择", "东京 03"}, {"东京", "东京 03", "节点选择"}, {"github", "东京 03", "节点选择"}} {
		for _, w := range []int{1180, 744} {
			form := env.FormDesktop
			if w == 744 {
				form = env.FormTablet
			}
			f := fake.NewInstant()
			p, tt := openForm(f, f, form, w, 1)
			p.query = tc.q
			tt.Frame()
			if len(p.sorted.rows) == 0 || !tt.HasText(tc.shows) || tt.HasText(tc.not) {
				t.Errorf("%q, %d wide: %d rows, %q", tc.q, w, len(p.sorted.rows), tt.Texts())
			}
		}
	}
	// Of long groups, the one found, from the match on.
	ui.NewTester(envtest.Themed(env.FormDesktop, func(c *ui.Context) {
		for q, want := range map[string]string{"b2": "B2", "解锁": "…解锁 Premium"} {
			if got := foundGroup(c, "A › B2 › 流媒体香港新加坡解锁 Premium", q, 100); got != want {
				t.Errorf("%q found %q, want %q", q, got, want)
			}
		}
	}), 100, 100).Frame()
}

// longNode leaves every connection through one node of that name.
type longNode struct {
	*fake.Fake
	name string
}

func (a longNode) Connections() []model.Connection {
	cs := slices.Clone(a.Fake.Connections())
	for i := range cs {
		cs[i].Chains, cs[i].CaptureLeg = []string{"节点选择", a.name}, false
	}
	return cs
}

// TestExitLongNameKeepsNumber: exits too long for 出口 that differ in their last
// figure alone do not look the same.
func TestExitLongNameKeepsNumber(t *testing.T) {
	const long = "新加坡 高级专线 流媒体解锁 原生住宅 低延迟 游戏加速 0"
	for _, tc := range []struct {
		form env.Form
		w    int
	}{{env.FormDesktop, 1180}, {env.FormTablet, 820}, {env.FormTablet, 744}} {
		look := func(name string) []uint8 {
			f := fake.NewInstant()
			p, tt := openForm(longNode{f, name}, f, tc.form, tc.w, 1)
			r, ok := tt.Find(name)
			if want := width(tc.form, 1, env.TextBodyStrong, name); !ok || r.W >= want {
				t.Fatalf("%d wide: %q is not cut: %v of %v", tc.w, name, r.W, want)
			}
			// All of it in its cell, whose content is 20 narrower, after the dot.
			if room := p.cols[slices.IndexFunc(p.cols, isExit)].Width - 20 - dotSize - exitGap; r.W > room+0.5 {
				t.Errorf("%d wide: the name is %v wide in %v", tc.w, r.W, room)
			}
			// The name alone: the dots before the two have colors of their own.
			img := tt.Image()
			var pix []uint8
			for y := int(r.Y); y < int(r.Y+r.H); y++ {
				i := img.PixOffset(int(r.X), y)
				pix = append(pix, img.Pix[i:i+4*int(r.W)]...)
			}
			return pix
		}
		if slices.Equal(look(long+"2"), look(long+"3")) {
			t.Errorf("%d wide: 02 and 03 look the same", tc.w)
		}
	}
}

// TestTopologyNodeKeepsNumber: in the topology a proxy's name too long for its
// column loses its middle.
func TestTopologyNodeKeepsNumber(t *testing.T) {
	const long = "🇸🇬 新加坡 高级专线 流媒体解锁 原生住宅 低延迟 游戏加速 02"
	f := fake.NewInstant()
	p, tt := openForm(longNode{f, long}, f, env.FormDesktop, 1180, 1)
	if err := tt.Click("拓扑"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Image()
	cut := false
	for key, drawn := range p.topo.elide {
		if key.s == long && drawn != long {
			cut = true
			if !strings.HasPrefix(drawn, "🇸🇬") || !strings.HasSuffix(drawn, "02") {
				t.Errorf("the node is %q", drawn)
			}
		}
	}
	if !cut {
		t.Errorf("no node is cut: %v", p.topo.elide)
	}
}

// TestTopologyFiguresWhole: where the connections and the speed do not both
// fit under a node's name, as beside the rail of an iPad mini held upright, the
// speed stands alone, whole; screen readers have the connections.
func TestTopologyFiguresWhole(t *testing.T) {
	for w, both := range map[int]bool{656: false, 1500: true} {
		f := fake.NewInstant()
		p, tt := openForm(f, f, env.FormTablet, w, 1)
		if err := tt.Click("拓扑"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Image()
		alone, together := 0, 0
		for _, n := range p.topo.graph.Nodes {
			full, short := topoSub(n, false)
			drawn := func(s string) bool {
				for key, out := range p.topo.elide {
					if key.s == s && out == s {
						return true
					}
				}
				return false
			}
			measured := false
			for key := range p.topo.elide {
				measured = measured || key.s == full
			}
			switch {
			case drawn(full):
				together++
			case drawn(short):
				alone++
			case measured:
				t.Errorf("%d wide: neither %q nor %q is whole", w, full, short)
			}
		}
		if together+alone == 0 || both != (alone == 0) {
			t.Errorf("%d wide: %d with the connections, %d without", w, together, alone)
		}
		a, _ := tt.Access("网络拓扑")
		if !strings.Contains(a.Description, "东京 03 · ") {
			t.Errorf("read out: %q", a.Description)
		}
	}
}
