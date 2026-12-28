package stats

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

type rec struct {
	toasts, confirms []string
	navs             []navCall
}

type navCall struct {
	page env.Page
	arg  string
}

func testEnv(f *fake.Fake) (*env.Env, *rec) {
	r := &rec{}
	e := &env.Env{API: f, Kit: env.Basic(), Mac: true,
		Navigate: func(p env.Page, arg string) { r.navs = append(r.navs, navCall{page: p, arg: arg}) },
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

// newTest draws the page as a desktop does, or with its theme and sizes.
func newTest(p *Page, w, h int) *ui.Tester {
	tt := ui.NewTester(envtest.Themed(env.FormDesktop, p.View), w, h)
	tt.Frame()
	return tt
}

// menu chooses an item of the ⋯.
func menu(t *testing.T, tt *ui.Tester, item string) {
	t.Helper()
	if err := tt.Click("更多"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(item); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second) // the menu is gone
	tt.Frame()
}

// plot is the chart's bars, named as their title.
func plot(t *testing.T, tt *ui.Tester, title string) ui.Rect {
	t.Helper()
	a, ok := tt.AccessByRole(ui.RoleGroup, title)
	if !ok {
		t.Fatalf("no chart %q: %q", title, tt.Texts())
	}
	return a.Bounds
}

func indexOf(texts []string, s string) int {
	for i, t := range texts {
		if t == s {
			return i
		}
	}
	return -1
}

// TestPageRendersTotalsChartAndTable: the page over the fake shows the
// four cards, the chart's legend and the device list, sorted biggest
// first with a share for each row.
func TestPageRendersTotalsChartAndTable(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := newTest(p, 1200, 1100)
	for _, s := range []string{"统计", "导出…", "下载", "上传", "请求", "设备", "流量", "直连", "本机", "192.168.1.8"} {
		if !tt.HasText(s) {
			t.Errorf("missing %q; texts: %q", s, tt.Texts())
		}
	}
	st := f.TrafficStats(model.StatsToday)
	n, unit, _ := strings.Cut(env.FmtBytes(st.Totals.Download), " ")
	if !tt.HasText(n) || !tt.HasText(unit) || !tt.HasText("3") || tt.HasText("总计") {
		t.Errorf("totals not shown: %q", tt.Texts())
	}
	texts := tt.Texts()
	if a, b := indexOf(texts, "本机"), indexOf(texts, "192.168.1.8"); a < 0 || b < 0 || a > b {
		t.Errorf("rows should come biggest first: %d %d", a, b)
	}
	// Ascending by name puts 127.0.0.1 (本机) after the LAN addresses.
	p.sort = ui.SortOrder{Column: "name"}
	tt.Frame()
	texts = tt.Texts()
	if a, b := indexOf(texts, "本机"), indexOf(texts, "192.168.1.8"); a < b {
		t.Errorf("name sort not applied: %d %d", a, b)
	}
}

// TestDimensionSwitchAndSearch: the segmented control changes the table's
// dimension, 域名 can show full hosts, and the search filters rows.
func TestDimensionSwitchAndSearch(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := newTest(p, 1200, 1100)
	if err := tt.Click("域名"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("googlevideo.com") || tt.HasText("i.ytimg.com") {
		t.Fatalf("domain dimension: %q", tt.Texts())
	}
	p.hosts = true
	tt.Frame()
	if !tt.HasText("i.ytimg.com") {
		t.Errorf("full hosts not shown: %q", tt.Texts())
	}
	p.hosts = false
	p.query = "git"
	tt.Frame()
	if !tt.HasText("github.com") || tt.HasText("googlevideo.com") {
		t.Errorf("search did not filter: %q", tt.Texts())
	}
	p.query = "nothing-like-this"
	tt.Frame()
	if !tt.HasText("没有匹配“nothing-like-this”的项目") {
		t.Errorf("no empty search state: %q", tt.Texts())
	}
	p.query = ""
	for i, dim := range dims {
		p.dim = i
		tt.Frame()
		if len(tt.Texts()) == 0 {
			t.Errorf("dimension %s rendered nothing", dim)
		}
	}
	if !tt.HasText("Socks5") {
		t.Errorf("inbound dimension: %q", tt.Texts())
	}
	p.dim = indexOf(dimLabels, "地区")
	tt.Frame()
	if !tt.HasText("🇺🇸 美国") || !tt.HasText("未知") {
		t.Errorf("country names: %q", tt.Texts())
	}
}

// TestRangesAndReset: switching the range changes the chart's title and
// the totals; 重置统计 asks first, then empties the page.
func TestRangesAndReset(t *testing.T) {
	f := fake.NewInstant()
	e, r := testEnv(f)
	p := New(e)
	tt := newTest(p, 1200, 1100)
	today := f.TrafficStats(model.StatsToday).Totals.Download
	if err := tt.Click("本月"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if p.rng != 2 || !tt.HasText("最近 30 天") || f.TrafficStats(model.StatsMonth).Totals.Download == today {
		t.Errorf("month range: rng=%d texts %q", p.rng, tt.Texts())
	}
	if err := tt.Click("全部"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "自 20") {
		t.Errorf("全部 should say since when: %q", tt.Texts())
	}
	menu(t, tt, "重置统计")
	if len(r.confirms) != 1 || r.confirms[0] != "重置统计？" {
		t.Fatalf("no confirmation: %v", r.confirms)
	}
	if len(r.toasts) != 0 { // the page shows it
		t.Fatalf("toasts: %v", r.toasts)
	}
	if !tt.HasText("暂无统计数据") || tt.HasText("192.168.1.8") || tt.HasText("请求") {
		t.Errorf("page not empty after the reset: %q", tt.Texts())
	}
}

// TestEnglish: the page in English shows no Chinese apart from data.
func TestEnglish(t *testing.T) {
	i18n.SetLang(i18n.EN)
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := newTest(p, 1200, 1100)
	if !tt.HasText("Statistics") || !tt.HasText("This Device") || !tt.HasText("Devices") || !tt.HasText("Traffic") {
		t.Errorf("English texts missing: %q", tt.Texts())
	}
	p.dim = indexOf(dimLabels, "出口")
	tt.Frame()
	if !tt.HasText("Exit") || tt.HasText("Proxy") {
		t.Errorf("the exits' segment: %q", tt.Texts())
	}
	p.dim = indexOf(dimLabels, "地区")
	tt.Frame()
	if !tt.HasText("🇺🇸 US") {
		t.Errorf("English country label: %q", tt.Texts())
	}
}

// TestAxisDayFollowsLanguage: the chart's day labels are written as the
// language writes dates, like the table's dates.
func TestAxisDayFollowsLanguage(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	at := time.Date(2026, 11, 8, 0, 0, 0, 0, time.Local)
	for _, c := range []struct{ lang, day, today string }{
		{i18n.ZH, "11-08", "今天"},
		{i18n.EN, "Nov 8", "Today"},
		{i18n.JA, "11/08", i18n.In(i18n.JA, "今天")},
		{i18n.KO, "11. 8.", i18n.In(i18n.KO, "今天")},
	} {
		i18n.SetLang(c.lang)
		if got := axisLabel(24, 30, 5, at); got != c.day {
			t.Errorf("%s: day label %q, want %q", c.lang, got, c.day)
		}
		if got := axisLabel(29, 30, 5, at); got != c.today {
			t.Errorf("%s: last label %q, want %q", c.lang, got, c.today)
		}
		if got := axisLabel(25, 30, 5, at); got != "" {
			t.Errorf("%s: a label between the fifth days: %q", c.lang, got)
		}
	}
}

type fixedStatsAPI struct {
	*fake.Fake
	st model.TrafficStats
}

func (a *fixedStatsAPI) TrafficStats(string) model.TrafficStats { return a.st }

func TestMetricToggleTrafficVsRequests(t *testing.T) {
	now := time.Date(2026, 12, 8, 14, 0, 0, 0, time.Local)
	api := &fixedStatsAPI{
		Fake: fake.NewInstant(),
		st: model.TrafficStats{
			Range:  model.StatsToday,
			Hourly: true,
			Totals: model.StatsTotals{Upload: 12 << 20, Download: 100 << 20, Requests: 502, Devices: 1},
			Series: []model.StatsPoint{
				{Time: now.Add(-time.Hour), Upload: 10 << 20, Download: 90 << 20, Requests: 2},
				{Time: now, Upload: 2 << 20, Download: 10 << 20, Requests: 500},
			},
			Buckets: map[model.StatsDimension][]model.StatsBucket{
				model.StatsDomain: {
					{Key: "heavy-bytes.com", Upload: 10 << 20, Download: 100 << 20, Requests: 2, LastSeen: now},
					{Key: "chatty-api.com", Upload: 2 << 10, Download: 10 << 10, Requests: 500, LastSeen: now},
				},
			},
		},
	}
	e, _ := testEnv(api.Fake)
	e.API = api
	p := New(e)
	p.dim = indexOf(dimLabels, "域名")
	tt := newTest(p, 1200, 1100)

	// Default metric is traffic bytes: heavy-bytes.com comes first.
	texts := tt.Texts()
	if a, b := indexOf(texts, "heavy-bytes.com"), indexOf(texts, "chatty-api.com"); a < 0 || b < 0 || a > b {
		t.Fatalf("traffic metric ordering wrong: heavy=%d chatty=%d", a, b)
	}
	// Switch to requests metric: chatty-api.com comes first, share uses request ratio.
	menu(t, tt, "按请求数")
	if p.metric != metricRequests || p.sort.Column != "req" || !p.sort.Descending {
		t.Fatalf("metric switch state: metric=%d sort=%+v", p.metric, p.sort)
	}
	texts = tt.Texts()
	if a, b := indexOf(texts, "chatty-api.com"), indexOf(texts, "heavy-bytes.com"); a < 0 || b < 0 || a > b {
		t.Fatalf("requests metric ordering wrong: chatty=%d heavy=%d", a, b)
	}
	if !tt.HasText("请求") || tt.HasText("流量") {
		t.Fatalf("chart title should switch to requests: %q", texts)
	}
	rows := p.rows(api.st)
	if len(rows) != 2 || rows[0].Key != "chatty-api.com" || rows[0].share < 0.99 {
		t.Fatalf("requests share wrong: %+v", rows)
	}

	// Switch back to traffic bytes.
	menu(t, tt, "按流量")
	if p.metric != metricTraffic || p.sort.Column != "total" {
		t.Fatalf("metric switch back: metric=%d sort=%+v", p.metric, p.sort)
	}
	rows = p.rows(api.st)
	if len(rows) != 2 || rows[0].Key != "heavy-bytes.com" || rows[0].share < 0.9 {
		t.Fatalf("traffic share wrong: %+v", rows)
	}
}

func TestChartBarClickDrillDownAndExportMenu(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := newTest(p, 1200, 1100)

	// Verify barIndexAt bounds handling.
	if got := barIndexAt(-1, 300, 30); got != -1 {
		t.Fatalf("barIndexAt negative: %d", got)
	}
	if got := barIndexAt(300, 300, 30); got != -1 {
		t.Fatalf("barIndexAt >= width: %d", got)
	}
	if got := barIndexAt(0, 300, 30); got != 0 {
		t.Fatalf("barIndexAt 0: %d", got)
	}
	if got := barIndexAt(299, 300, 30); got != 29 {
		t.Fatalf("barIndexAt last: %d", got)
	}

	// Pointing at a bar reads its period; a click keeps it.
	r := plot(t, tt, "流量")
	at := f.TrafficStats(model.StatsToday).Series[3]
	tt.Move(r.X+r.W*3.5/24, r.Y+r.H/2)
	tt.Frame()
	tt.Frame()
	if !tt.HasText(p.barSummary(at, true)) || p.selectedBar != -1 {
		t.Fatalf("pointing did not read the hour: %q", tt.Texts())
	}
	tt.ClickAt(r.X+r.W*3.5/24, r.Y+r.H/2)
	tt.Move(5, 5)
	tt.Frame()
	if !tt.HasText(p.barSummary(at, true)) {
		t.Fatalf("the chosen hour is not read: %q", tt.Texts())
	}
	if p.selectedBar < 0 {
		t.Fatalf("clicking chart plot did not select a bar: selectedBar=%d", p.selectedBar)
	}
	if err := tt.Click("清除选择"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if p.selectedBar != -1 {
		t.Fatalf("清除选择 after plot click did not clear: %d", p.selectedBar)
	}

	// Switch to 本月 and select today's bar (last slot) -> shows summary pill & drill-down link.
	if err := tt.Click("本月"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	monthStats := f.TrafficStats(model.StatsMonth)
	p.selectBar(len(monthStats.Series) - 1)
	tt.Frame()
	if p.selectedBar != len(monthStats.Series)-1 {
		t.Fatalf("selectedBar=%d", p.selectedBar)
	}
	if !tt.HasText("按小时查看今天") {
		t.Fatalf("drill-down link missing for today's bar: %q", tt.Texts())
	}

	// Clicking 按小时查看今天 drills down to 今天 and clears selectedBar.
	if err := tt.Click("按小时查看今天"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if p.rng != 0 || p.selectedBar != -1 || !tt.HasText("流量") {
		t.Fatalf("drill-down did not switch to today: rng=%d selectedBar=%d", p.rng, p.selectedBar)
	}

	// Selecting a bar in 今天 and clicking 清除选择 clears selection; re-clicking toggles off.
	p.selectBar(2)
	tt.Frame()
	if p.selectedBar != 2 {
		t.Fatalf("selectedBar=%d, want 2", p.selectedBar)
	}
	if err := tt.Click("清除选择"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if p.selectedBar != -1 {
		t.Fatalf("清除选择 did not clear selectedBar: %d", p.selectedBar)
	}
	p.selectBar(3)
	p.selectBar(3)
	if p.selectedBar != -1 {
		t.Fatalf("clicking same bar twice should toggle off: %d", p.selectedBar)
	}

	// Export menu shows CSV and JSON items.
	if err := tt.Click("导出…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("导出 CSV…") || !tt.HasText("导出 JSON…") {
		t.Fatalf("export menu items missing: %q", tt.Texts())
	}
}

func TestRowNavTargetAcrossDimensionsAndOtherGuard(t *testing.T) {
	cases := []struct {
		name     string
		dim      model.StatsDimension
		key      string
		wantConn string
		wantRule string
		wantType string
		wantPay  string
	}{
		{"device", model.StatsDevice, "192.168.1.8", "192.168.1.8", "", "", ""},
		{"domain", model.StatsDomain, "googlevideo.com", "googlevideo.com", "googlevideo.com", "DOMAIN-SUFFIX", "googlevideo.com"},
		{"domain-ip", model.StatsDomain, "1.1.1.1", "1.1.1.1", "1.1.1.1", "IP-CIDR", "1.1.1.1/32"},
		{"host", model.StatsHost, "i.ytimg.com", "i.ytimg.com", "i.ytimg.com", "DOMAIN", "i.ytimg.com"},
		{"host-ip", model.StatsHost, "8.8.8.8", "8.8.8.8", "8.8.8.8", "IP-CIDR", "8.8.8.8/32"},
		{"process", model.StatsProcess, "Chrome", "Chrome", "Chrome", "PROCESS-NAME", "Chrome"},
		{"rule-payload", model.StatsRule, "DOMAIN-SUFFIX,github.com", "github.com", "github.com", "", ""},
		{"rule-match", model.StatsRule, "MATCH,", "MATCH", "MATCH", "", ""},
		{"proxy-group-node", model.StatsProxy, "节点选择/东京 03", "东京 03", "", "", ""},
		{"proxy-direct", model.StatsProxy, "DIRECT", "DIRECT", "", "", ""},
		{"country", model.StatsCountry, "US", "", "", "", ""},
		{"inbound", model.StatsInbound, "Socks5", "", "", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			connQ, ruleQ, cr := rowNavTarget(tc.dim, model.StatsBucket{Key: tc.key})
			if connQ != tc.wantConn || ruleQ != tc.wantRule {
				t.Fatalf("got conn=%q rule=%q, want conn=%q rule=%q", connQ, ruleQ, tc.wantConn, tc.wantRule)
			}
			if tc.wantType == "" {
				if cr != nil {
					t.Fatalf("expected nil customRule, got %+v", cr)
				}
			} else {
				if cr == nil || cr.Type != tc.wantType || cr.Payload != tc.wantPay {
					t.Fatalf("customRule=%+v, want Type=%q Payload=%q", cr, tc.wantType, tc.wantPay)
				}
			}
		})
	}

	// StatsOtherKey and empty keys must yield no navigation or rule targets across all dimensions.
	for _, dim := range model.StatsDimensions {
		for _, badKey := range []string{"", model.StatsOtherKey} {
			connQ, ruleQ, cr := rowNavTarget(dim, model.StatsBucket{Key: badKey})
			if connQ != "" || ruleQ != "" || cr != nil {
				t.Fatalf("dim=%s key=%q: expected empty targets, got conn=%q rule=%q cr=%+v", dim, badKey, connQ, ruleQ, cr)
			}
		}
	}
}

// TestCountryCodeNotRepeated: every language but Chinese names a region by
// its code, which is then no detail to repeat, with the flag before it or
// without.
func TestCountryCodeNotRepeated(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	e, _ := testEnv(fake.NewInstant())
	p := New(e)
	for _, mac := range []bool{true, false} {
		e.Mac = mac
		for _, lang := range []string{i18n.EN, i18n.JA, i18n.KO} {
			i18n.SetLang(lang)
			if name, detail := p.label(model.StatsCountry, model.StatsBucket{Key: "US"}, ""); !strings.HasSuffix(name, "US") || detail != "" {
				t.Errorf("mac=%v %s: %q %q", mac, lang, name, detail)
			}
		}
		i18n.SetLang(i18n.ZH)
		if name, detail := p.label(model.StatsCountry, model.StatsBucket{Key: "US"}, ""); !strings.HasSuffix(name, "美国") || detail != "US" {
			t.Errorf("mac=%v Chinese: %q %q", mac, name, detail)
		}
	}
}

// TestMenuSorts: the ⋯ orders the list by what a row has no room for,
// which then shows in the rows; chosen again it goes back to the metric.
func TestMenuSorts(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := newTest(p, 1200, 1100)
	menu(t, tt, "按上传排序")
	up := f.TrafficStats(model.StatsToday).Buckets[model.StatsDevice][0].Upload
	if p.sort.Column != "up" || !tt.HasText("↑ "+env.FmtBytes(up)) {
		t.Fatalf("sort by upload: %+v %q", p.sort, tt.Texts())
	}
	menu(t, tt, "按上传排序")
	if p.sort != (ui.SortOrder{Column: "total", Descending: true}) {
		t.Fatalf("sort not put back: %+v", p.sort)
	}
}

// TestRowMenu: a row's menu, from a secondary click, starts with all its
// figures.
func TestRowMenu(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := newTest(p, 1200, 1100)
	r, ok := tt.Find("192.168.1.8")
	if !ok {
		t.Fatalf("no row: %q", tt.Texts())
	}
	tt.RightClickAt(r.X+2, r.Y+r.H/2)
	tt.Frame()
	details := rowDetails(p.rows(f.TrafficStats(model.StatsToday))[1])
	for _, s := range []string{details, "复制名称", "在连接页查看"} {
		if !tt.HasText(s) {
			t.Errorf("menu lacks %q: %q", s, tt.Texts())
		}
	}
}

// TestSameColorAsOtherPages: an exit has the color the exits' order gives
// it on every page.
func TestSameColorAsOtherPages(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	newTest(p, 1200, 760)
	exits := f.ExitRoutes()
	if len(exits) == 0 || len(p.exits) != len(exits) {
		t.Fatalf("exits not read: %+v", p.exits)
	}
	theme := ui.LightTheme()
	pal := buildRoutePalette(f.TrafficStats(model.StatsToday), model.StatsDevice, theme, false, p.exits)
	want := env.RouteColorsFor(theme, exits)
	for _, en := range pal.entries {
		if col, ok := want[en.key]; ok && en.color != col {
			t.Errorf("%s: %+v, want %+v", en.key, en.color, col)
		}
	}
}

// TestSearchFits: in English at the smallest window the search beside
// 完整主机名 stays on the page.
func TestSearchFits(t *testing.T) {
	i18n.SetLang(i18n.EN)
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	e, _ := testEnv(fake.NewInstant())
	p := New(e)
	p.dim = indexOf(dimLabels, "域名")
	const w = 788 // the smallest window's 1000 less the sidebar
	tt := newTest(p, w, 1000)
	in, ok := tt.Access("Search statistics")
	if !ok || in.Bounds.X+in.Bounds.W > w-24+0.5 {
		t.Errorf("search field %+v: cut off at the page's edge", in.Bounds)
	}
	// It is at the end of the line of the dimensions, as without the check box.
	dim, _ := tt.AccessByRole(ui.RoleRadioGroup, "Dimension")
	if mid := in.Bounds.Y + in.Bounds.H/2; mid < dim.Bounds.Y || mid > dim.Bounds.Y+dim.Bounds.H || in.Bounds.X+in.Bounds.W < w-24-14-0.5 {
		t.Errorf("search field %+v, the dimensions %+v", in.Bounds, dim.Bounds)
	}
	p.dim = indexOf(dimLabels, "地区")
	tt.Frame()
	if in, _ := tt.Access("Search statistics"); in.Bounds.W != 149 { // of 200, without the glass and the sides
		t.Errorf("search field %+v where there is room", in.Bounds)
	}
}

// TestRequestCounts: the requests of a bar and of a row's exits have their
// thousands apart, as elsewhere on the page.
func TestRequestCounts(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	at := model.StatsPoint{Time: time.Date(2026, 1, 2, 0, 0, 0, 0, time.Local), Requests: 1310}
	r := row{share: 1}
	segs := []routeSegment{{label: "香港", val: 1310}}
	for lang, want := range map[string]string{i18n.ZH: "1,310 次请求", i18n.EN: "1,310 requests"} {
		i18n.SetLang(lang)
		for name, got := range map[string]string{
			"traffic":  (&Page{metric: metricTraffic}).barSummary(at, false),
			"requests": (&Page{metric: metricRequests}).barSummary(at, false),
		} {
			if !strings.Contains(got, want) {
				t.Errorf("a bar by %s: %q", name, got)
			}
		}
		if got := shareTooltip(r, segs, 1310, true); strings.Count(got, want) != 2 {
			t.Errorf("exits: %q", got)
		}
	}
	at.Requests = 1
	i18n.SetLang(i18n.EN)
	if got := (&Page{}).barSummary(at, false); !strings.Contains(got, "1 request") || strings.Contains(got, "requests") {
		t.Errorf("one: %q", got)
	}
}

// TestHiddenReleases: out of sight the page holds on to no rows.
func TestHiddenReleases(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	p := New(e)
	newTest(p, 1000, 1000)
	if p.rowCache.rows == nil || p.figures.of.first == nil {
		t.Fatal("no rows: nothing is tested")
	}
	p.Hidden()
	if p.rowCache.rows != nil || p.figures.of.first != nil {
		t.Errorf("held: %d rows, the first %v", len(p.rowCache.rows), p.figures.of.first)
	}
}

// TestRuleBucketLabel: a rule bucket is named as the config spells its type.
func TestRuleBucketLabel(t *testing.T) {
	name, detail := (&Page{}).label(model.StatsRule, model.StatsBucket{Key: "GeoSite,youtube"}, "")
	if name != "GEOSITE" || detail != "youtube" {
		t.Errorf("label = %q, %q", name, detail)
	}
}

// TestProxyBucketLabel: a bucket of the exits is a group and the node behind
// it, or a node alone, whose name is whole with a / in it.
func TestProxyBucketLabel(t *testing.T) {
	const node = "香港 Netflix/ChatGPT 解锁 01"
	for key, want := range map[string][2]string{"流媒体/" + node: {"流媒体", node}, node: {node, ""}} {
		if name, detail := (&Page{}).label(model.StatsProxy, model.StatsBucket{Key: key, Detail: node}, ""); name != want[0] || detail != want[1] {
			t.Errorf("%q is %q, %q, want %q", key, name, detail, want)
		}
	}
}

// sevenExits is statistics through long-named nodes, DIRECT and REJECT, each
// hour by its own two of them, and nothing in the last hours.
type sevenExits struct{ *fake.Fake }

func (a sevenExits) TrafficStats(rangeKey string) model.TrafficStats {
	st := a.Fake.TrafficStats(rangeKey)
	names := []string{"香港 IEPL 专线 01 · 流媒体解锁", "Japan Tokyo Premium BGP 03", "新加坡 原生住宅 IP 02",
		"United States Los Angeles GIA 05", "台湾 家宽 动态 04", "DIRECT", "REJECT"}
	for i := range st.Series {
		pt := &st.Series[i]
		pt.Upload, pt.Download, pt.Requests, pt.Routes = 0, 0, 0, nil
		if i >= len(st.Series)-4 {
			continue
		}
		for j := range 1 + i%2 {
			v := int64(i+1) << 24
			pt.Routes = append(pt.Routes, model.StatsRouteTraffic{Route: names[(i+j)%len(names)], Download: v, Requests: 3})
			pt.Download += v
			pt.Requests += 3
		}
	}
	return st
}

// TestChartStaysPutUnderPointer: reading or keeping a bar, one with traffic
// or an empty one, moves the bars by nothing, so that a bar is read at its
// very top and bottom.
func TestChartStaysPutUnderPointer(t *testing.T) {
	f := fake.NewInstant()
	for _, api := range []app.API{f, sevenExits{f}} {
		for _, w := range []int{968, 1000, 1200} {
			e, _ := testEnv(f)
			e.API = api
			p := New(e)
			tt := newTest(p, w, 1100)
			for _, rng := range []string{"今天", "本月"} {
				if err := tt.Click(rng); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				title := "流量"
				if rng == "本月" {
					title = "最近 30 天"
				}
				st := api.TrafficStats(rangeKeys[p.rng])
				r := plot(t, tt, title)
				count := func(s string) (n int) {
					for _, x := range tt.Texts() {
						if x == s {
							n++
						}
					}
					return n
				}
				for _, i := range []int{3, len(st.Series) - 1} {
					x := r.X + r.W*(float32(i)+0.5)/float32(len(st.Series))
					want := p.barSummary(st.Series[i], st.Hourly)
					for _, y := range []float32{r.Y + 3, r.Y + r.H - 3} {
						tt.Move(5, 5)
						tt.Frame()
						before := count(want)
						tt.Move(x, y)
						for range 3 {
							tt.Frame()
							if now := plot(t, tt, title); now != r {
								t.Fatalf("%d %s: pointing at %d moved the bars from %+v to %+v", w, rng, i, r, now)
							}
						}
						if count(want) != before+1 {
							t.Errorf("%d %s: bar %d is not read at y=%v: %q", w, rng, i, y, tt.Texts())
						}
					}
					tt.ClickAt(x, r.Y+r.H-3)
					tt.Move(5, 5)
					tt.Frame()
					tt.Frame()
					if p.selectedBar != i {
						t.Fatalf("bar %d not kept: %d", i, p.selectedBar)
					}
					if now := plot(t, tt, title); now != r {
						t.Errorf("%d %s: keeping %d moved the bars from %+v to %+v", w, rng, i, r, now)
					}
					p.selectedBar = -1
					tt.Frame()
				}
			}
		}
	}
}

// TestExitColors: a row of the exits is in its exit's color of the legend,
// whether a group chose the node or a rule points at it.
func TestExitColors(t *testing.T) {
	f := fake.NewInstant()
	theme := ui.LightTheme()
	st := f.TrafficStats(model.StatsToday)
	pal := buildRoutePalette(st, model.StatsProxy, theme, false, f.ExitRoutes())
	fixed := env.RouteColorsFor(theme, nil)
	entry := func(node string) ui.Color {
		i := pal.Slot(node)
		if i < 0 {
			t.Fatalf("no entry for %q", node)
		}
		return pal.entries[i].color
	}
	for key, want := range map[string]ui.Color{
		"DIRECT":      fixed["DIRECT"],
		"节点选择/DIRECT": fixed["DIRECT"],
		"REJECT":      fixed["REJECT"],
		"REJECT-DROP": fixed["REJECT"],
		"节点选择/东京 03":  entry("东京 03"),
		"香港 01":       entry("香港 01"), // a rule that points at the node
	} {
		if got, ok := exitColor(theme, &pal, key); !ok || got != want {
			t.Errorf("%q is %v %v, want %v", key, got, ok, want)
		}
	}
	for _, key := range []string{"", model.StatsOtherKey} {
		if _, ok := exitColor(theme, &pal, key); ok {
			t.Errorf("%q has an exit's color", key)
		}
	}

	// The bar of the row of DIRECT is filled with it.
	e, _ := testEnv(f)
	p := New(e)
	p.dim = indexOf(dimLabels, "出口")
	tt := newTest(p, 1000, 1400)
	r, ok := tt.AccessByRole(ui.RoleGroup, "直连")
	if !ok {
		t.Fatalf("no row of DIRECT: %q", tt.Texts())
	}
	// Inside the row's padding of 16 and 12, in the middle of the bar's 6.
	x, y := int(r.Bounds.X)+16+3, int(r.Bounds.Y+r.Bounds.H)-12-3
	got, want := tt.Image().RGBAAt(x, y), fixed["DIRECT"]
	if near := func(a, b uint8) bool { return max(a, b)-min(a, b) <= 2 }; !near(got.R, want.R) || !near(got.G, want.G) || !near(got.B, want.B) {
		t.Errorf("the bar of DIRECT is %v, want %v", got, want)
	}
}

// monthTo is the fake's month with its last day on December 24, so that the
// widths of its days are the same whenever the test runs.
func monthTo(f *fake.Fake) model.TrafficStats {
	st := f.TrafficStats(model.StatsMonth)
	last := time.Date(2026, 12, 24, 0, 0, 0, 0, time.Local)
	st.Series = append([]model.StatsPoint(nil), st.Series...)
	for i := range st.Series {
		st.Series[i].Time = last.AddDate(0, 0, i+1-len(st.Series))
	}
	return st
}

// TestDayNamesApart: the days named under the bars of a phone do not run
// into each other, however large the text.
func TestDayNamesApart(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	series := monthTo(fake.NewInstant()).Series
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		i18n.SetLang(lang)
		for _, w := range []float32{296, 326} { // the bars of a phone 360 and 390 wide
			for _, scale := range []float32{1, 1.3, 1.5, 2} {
				var marks []dayMark
				ui.NewTester(func(c *ui.Context) {
					marks = dayMarks(series, w, func(s string) float32 {
						lw, _ := c.MeasureText(0, ui.Span{Text: s, Size: 11 * scale})
						return lw
					})
				}, 400, 100).Frame()
				if len(marks) < 2 || marks[len(marks)-1].text != i18n.T("今天") || scale == 1 && len(marks) != 6 {
					t.Errorf("%s %v x%v: days %+v", lang, w, scale, marks)
				}
				end := float32(0)
				for i, m := range marks {
					if m.x < end || i > 0 && m.x < end+4 || m.x+m.w > w+0.5 {
						t.Errorf("%s %v x%v: %q runs into its neighbor or the edge: %+v", lang, w, scale, m.text, marks)
					}
					end = m.x + m.w
				}
			}
		}
	}
}

// TestDayNamesDrawnApart: the same in what is drawn. The gaps inside a
// Chinese name are under 6 points, those between two of these days over.
func TestDayNamesDrawnApart(t *testing.T) {
	for _, w := range []int{360, 390} {
		for _, scale := range []float32{1.3, 1.5, 2} {
			f := fake.NewInstant()
			e, _ := testEnv(f)
			st := monthTo(f)
			e.API = &fixedStatsAPI{f, st}
			p := New(e)
			p.rng = 2
			tt := ui.NewTester(envtest.Themed(env.FormPhone, p.View), w, 2400)
			tt.SetPreferences(ui.Preferences{TextScale: scale})
			tt.Frame()
			tt.Frame()
			r := plot(t, tt, "最近 30 天")
			img := tt.Image()
			names, blank := 0, 100
			// The line of names is the plot's last.
			top, bottom := int(r.Y+r.H-11*scale-3), int(r.Y+r.H)
			for x := int(r.X); x < int(r.X+r.W); x++ {
				ink := false
				for y := top; y < bottom; y++ {
					ink = ink || img.RGBAAt(x, y).R < 200
				}
				if !ink {
					blank++
					continue
				}
				if blank >= 6 {
					names++
				}
				blank = 0
			}
			want := 0
			ui.NewTester(func(c *ui.Context) {
				want = len(dayMarks(st.Series, r.W, func(s string) float32 {
					lw, _ := c.MeasureText(0, ui.Span{Text: s, Size: 11 * scale})
					return lw
				}))
			}, 100, 100).Frame()
			if names != want {
				t.Errorf("%d x%v: %d names drawn apart, want %d", w, scale, names, want)
			}
		}
	}
}

// What a row's menu starts with is a text, smaller than what can be chosen.
func TestRowMenuDetails(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	p := New(e)
	r := row{name: "example.com"}
	var body, caption float32 // how wide the details are as an item's label is, and as a text
	m := func(c *ui.Context) {
		wide := func(l env.TextLevel) float32 {
			size, _ := env.TextStyle(c, l)
			w, _ := c.MeasureText(0, ui.Span{Text: rowDetails(r), Size: size})
			return w
		}
		body, caption = wide(env.TextBody), wide(env.TextCaption)
		b := env.Button(c, env.Btn{Label: "行"})
		env.Menu(c, b, func(m *ui.Menu) { p.rowMenu(c, m, r) })
	}
	tt := ui.NewTester(envtest.Themed(env.FormDesktop, m), 600, 500)
	if err := tt.Click("行"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tt.Frame()
	at, ok := tt.Find(rowDetails(r))
	if !ok {
		t.Fatalf("no details: %q", tt.Texts())
	}
	// The width of what is drawn in the row, which its ends have none of.
	img := tt.Image()
	ground := img.RGBAAt(int(at.X)+2, int(at.Y+at.H/2))
	left, right := int(at.X+at.W), int(at.X)
	for x := int(at.X) + 2; x < int(at.X+at.W)-2; x++ {
		for y := int(at.Y) + 2; y < int(at.Y+at.H)-2; y++ {
			if img.RGBAAt(x, y) != ground {
				left, right = min(left, x), max(right, x)
			}
		}
	}
	if drawn := float32(right - left); drawn > (caption+body)/2 || drawn < caption/2 {
		t.Errorf("the details are %v wide, %v as a text, %v at the size of an item", drawn, caption, body)
	}
}
