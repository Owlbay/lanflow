package conns

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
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

func TestColumnChooser(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 700)
	if !tt.HasText("进程") || !tt.HasText("Safari") {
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
	if tt.HasText("进程") || tt.HasText("Safari") {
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
	if got := f.Settings().ConnHiddenColumns; len(got) != 0 {
		t.Fatalf("hidden columns after 显示全部列: %v", got)
	}
	tt.Frame()
	if !tt.HasText("进程") || !tt.HasText("时长") {
		t.Fatalf("columns not restored: %q", tt.Texts())
	}
	if len(r.toasts) != 0 {
		t.Fatalf("unexpected toasts: %q", r.toasts)
	}
}

// At the minimum window size every column fits beside the sidebar, in both
// languages; a wide window gives them their full widths.
func TestColumnsFitMinimumWindow(t *testing.T) {
	defer i18n.SetLang(i18n.Lang())
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		i18n.SetLang(lang)
		e, _ := testEnv(fake.NewInstant())
		p := New(e)
		tt := ui.NewTester(p.View, 1000, 600)
		if len(p.cols) != len(allColumns) {
			t.Fatalf("%s: %d columns shown", lang, len(p.cols))
		}
		if got := colsWidth(p.cols); got > 1000-sidebarWidth {
			t.Errorf("%s: columns take %v, the page has %v", lang, got, 1000-sidebarWidth)
		}
		// The figures are whole all the same (padded 10 on each side).
		ui.NewTester(func(c *ui.Context) {
			for _, col := range p.cols {
				if s := widestFigures[col.ID]; s != "" {
					if w, _ := c.MeasureText(0, ui.Span{Text: s, Features: "tnum"}); w > col.Width-20 {
						t.Errorf("%s: %s: %q takes %v of %v", lang, col.ID, s, w, col.Width-20)
					}
				}
			}
		}, 1000, 600)
		tt.SetSize(1400, 800)
		tt.Frame()
		if got, want := p.cols[3].Width, allColumns[3].Width; got != want {
			t.Errorf("%s: chain column %v in a wide window, want %v", lang, got, want)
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
		if f.Status().Core != model.CoreRunning || len(r.toasts) != 1 || r.toasts[0] != "内核已启动" {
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
	tt := ui.NewTester(p.View, 1000, 700)
	if !tt.HasText("14 个活动连接") {
		t.Fatalf("subtitle missing: %q", tt.Texts())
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
	if err := tt.Click("已关闭"); err != nil {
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

func TestCloseAllAsks(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	p := New(e)
	// A wide window has the button in the header.
	tt := ui.NewTester(p.View, 1200, 700)
	if err := tt.Click("全部断开"); err != nil {
		t.Fatal(err)
	}
	if len(r.confirms) != 1 || !strings.HasPrefix(r.confirms[0], "断开全部 14 个连接") {
		t.Fatalf("confirm: %q", r.confirms)
	}
	if len(f.Connections()) != 0 || len(f.ClosedConnections()) != 14 {
		t.Fatalf("connections after 全部断开: %d active, %d closed", len(f.Connections()), len(f.ClosedConnections()))
	}
	if len(r.toasts) != 1 || r.toasts[0] != "已断开全部连接" {
		t.Fatalf("toasts: %q", r.toasts)
	}
}

// TestCloseAllInNarrowMenu: a narrow window keeps 全部断开 in the view's
// 「⋯」 menu, of the list and of the topology, and it still asks.
func TestCloseAllInNarrowMenu(t *testing.T) {
	for _, tc := range []struct {
		view int
		menu string
	}{{0, "筛选与导出"}, {1, "拓扑选项"}} {
		f := fake.NewInstant()
		e, r := testEnv(f)
		p := New(e)
		p.view = tc.view
		tt := ui.NewTester(p.View, 1000, 700)
		if tt.HasText("全部断开") {
			t.Fatalf("view %d: 全部断开 still in the narrow header", tc.view)
		}
		if err := tt.Click(tc.menu); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem("全部断开"); err != nil {
			t.Fatalf("view %d: %v (menu %q)", tc.view, err, tt.Menu())
		}
		if len(r.confirms) != 1 || len(f.Connections()) != 0 {
			t.Fatalf("view %d: confirms %q, %d active", tc.view, r.confirms, len(f.Connections()))
		}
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
	if p.view != 1 || !tt.HasText("拓扑选项") || tt.HasText("www.google.com:443") {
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
	// 含已关闭 lives in the 拓扑选项 menu, which keeps the toolbar within
	// the minimum window width.
	if err := tt.Click("拓扑选项"); err != nil {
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

// TestReadsOnlyShownList: the list view reads only the tab it shows.
func TestReadsOnlyShownList(t *testing.T) {
	f := fake.NewInstant()
	api := &countConns{Fake: f}
	e, _ := testEnv(f)
	e.API = api
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 700)
	tt.Frame()
	if api.closed != 0 || api.active == 0 {
		t.Fatalf("活动 tab read active %d, closed %d", api.active, api.closed)
	}
	p.tab = 1
	a := api.active
	tt.Frame()
	if api.active != a || api.closed == 0 {
		t.Fatalf("已关闭 tab read active %d more, closed %d", api.active-a, api.closed)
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
	tt := ui.NewTester(p.View, 1000, 700)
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
	scale := float32(img.Bounds().Dx()) / 1000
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
