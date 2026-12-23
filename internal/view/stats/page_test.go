package stats

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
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

func indexOf(texts []string, s string) int {
	for i, t := range texts {
		if t == s {
			return i
		}
	}
	return -1
}

// TestPageRendersTotalsChartAndTable: the page over the fake shows the
// five cards, the chart's legend and the device table, sorted biggest
// first with a share for each row.
func TestPageRendersTotalsChartAndTable(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	p := New(e)
	tt := ui.NewTester(p.View, 1200, 760)
	tt.Frame()
	for _, s := range []string{"统计", "上传", "下载", "总计", "请求数", "设备数", "今天（按小时）", "本机", "192.168.1.8", "%"} {
		if !tt.HasText(s) {
			t.Errorf("missing %q; texts: %q", s, tt.Texts())
		}
	}
	st := f.TrafficStats(model.StatsToday)
	if !tt.HasText(env.FmtBytes(st.Totals.Download)) || !tt.HasText("3") {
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
	tt := ui.NewTester(p.View, 1200, 760)
	tt.Frame()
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
	tt := ui.NewTester(p.View, 1200, 760)
	tt.Frame()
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
	if err := tt.Click("重置统计"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(r.confirms) != 1 || r.confirms[0] != "重置统计？" {
		t.Fatalf("no confirmation: %v", r.confirms)
	}
	if len(r.toasts) != 1 || r.toasts[0] != "统计已重置" {
		t.Fatalf("toasts: %v", r.toasts)
	}
	if !tt.HasText("暂无统计数据") || tt.HasText("192.168.1.8") {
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
	tt := ui.NewTester(p.View, 1200, 760)
	tt.Frame()
	if !tt.HasText("Statistics") || !tt.HasText("This Device") || !tt.HasText("Devices") {
		t.Errorf("English texts missing: %q", tt.Texts())
	}
	p.dim = indexOf(dimLabels, "代理|统计")
	tt.Frame()
	if !tt.HasText("Proxy") {
		t.Errorf("segment label should use the context key: %q", tt.Texts())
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
	} {
		i18n.SetLang(c.lang)
		if got := axisLabel(24, 30, at, false); got != c.day {
			t.Errorf("%s: day label %q, want %q", c.lang, got, c.day)
		}
		if got := axisLabel(29, 30, at, false); got != c.today {
			t.Errorf("%s: last label %q, want %q", c.lang, got, c.today)
		}
		if got := axisLabel(25, 30, at, false); got != "" {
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
	tt := ui.NewTester(p.View, 1200, 760)
	tt.Frame()

	// Default metric is traffic bytes: heavy-bytes.com comes first.
	texts := tt.Texts()
	if a, b := indexOf(texts, "heavy-bytes.com"), indexOf(texts, "chatty-api.com"); a < 0 || b < 0 || a > b {
		t.Fatalf("traffic metric ordering wrong: heavy=%d chatty=%d", a, b)
	}
	if !tt.HasText("按流量") || !tt.HasText("按请求数") {
		t.Fatalf("metric toggle missing: %q", texts)
	}

	// Switch to requests metric: chatty-api.com comes first, share uses request ratio, chart peak uses requests.
	if err := tt.Click("按请求数"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if p.metric != metricRequests || p.sort.Column != "req" || !p.sort.Descending {
		t.Fatalf("metric switch state: metric=%d sort=%+v", p.metric, p.sort)
	}
	texts = tt.Texts()
	if a, b := indexOf(texts, "chatty-api.com"), indexOf(texts, "heavy-bytes.com"); a < 0 || b < 0 || a > b {
		t.Fatalf("requests metric ordering wrong: chatty=%d heavy=%d", a, b)
	}
	if !tt.HasText("峰值 500") {
		t.Fatalf("chart peak should switch to requests: %q", texts)
	}
	rows := p.rows(api.st)
	if len(rows) != 2 || rows[0].Key != "chatty-api.com" || rows[0].share < 0.99 {
		t.Fatalf("requests share wrong: %+v", rows)
	}

	// Switch back to traffic bytes.
	if err := tt.Click("按流量"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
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
	tt := ui.NewTester(p.View, 1200, 760)
	tt.Frame()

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

	// Clicking directly on the chart plot selects the clicked bar via PointerPosition + Clicked.
	// Header + cards + chart header + route legend put the plot around y=214..300 -> y=240 lands inside the plot area.
	tt.ClickAt(600, 240)
	tt.Frame()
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
	if p.rng != 0 || p.selectedBar != -1 || !tt.HasText("今天（按小时）") {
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

	// Export popover menu shows CSV and JSON items.
	if err := tt.Click("导出"); err != nil {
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

// TestEnglishCountryNotRepeated: English names a region by its code, which
// is then no detail to repeat, with the flag before it or without.
func TestEnglishCountryNotRepeated(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	e, _ := testEnv(fake.NewInstant())
	p := New(e)
	for _, mac := range []bool{true, false} {
		e.Mac = mac
		i18n.SetLang(i18n.EN)
		if name, detail := p.label(model.StatsCountry, model.StatsBucket{Key: "US"}, ""); !strings.HasSuffix(name, "US") || detail != "" {
			t.Errorf("mac=%v English: %q %q", mac, name, detail)
		}
		i18n.SetLang(i18n.ZH)
		if name, detail := p.label(model.StatsCountry, model.StatsBucket{Key: "US"}, ""); !strings.HasSuffix(name, "美国") || detail != "US" {
			t.Errorf("mac=%v Chinese: %q %q", mac, name, detail)
		}
	}
}

// TestColumnsFitFigures: the traffic figures are whole (padded 10 on each
// side), and all the columns fit the smallest window's table.
func TestColumnsFitFigures(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		i18n.SetLang(lang)
		ui.NewTester(func(c *ui.Context) {
			var sum float32
			for _, col := range fitColumns(c) {
				sum += max(col.Width, col.MinWidth)
				if s := widestFigures[col.ID]; s != "" {
					if w, _ := c.MeasureText(0, ui.Span{Text: s, Features: "tnum"}); w > col.Width-20 {
						t.Errorf("%s: %s: %q takes %v of %v", lang, col.ID, s, w, col.Width-20)
					}
				}
			}
			if sum > 750 {
				t.Errorf("%s: columns take %v of 750", lang, sum)
			}
		}, 750, 600)
	}
}

// TestSearchFitsBesideHostsSwitch: in English at the smallest window the
// search beside 完整主机名 narrows instead of running off the page.
func TestSearchFitsBesideHostsSwitch(t *testing.T) {
	i18n.SetLang(i18n.EN)
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	e, _ := testEnv(fake.NewInstant())
	p := New(e)
	p.dim = indexOf(dimLabels, "域名")
	const w = 800 // the smallest window's 1000 less the sidebar
	tt := ui.NewTester(p.View, w, 680)
	tt.Frame()
	r, ok := tt.Find("Search statistics")
	in, ok2 := tt.Access("Search statistics")
	if !ok || !ok2 {
		t.Fatalf("no search field: %q", tt.Texts())
	}
	// Bounds are as clipped by the pane: a field cut at the page's edge
	// ends with its input, without the padding and the border after it.
	if pad := r.X + r.W - (in.Bounds.X + in.Bounds.W); r.X+r.W > w-24+0.5 || pad < 4 {
		t.Errorf("search field %+v, its input %+v: cut off at the page's edge", r, in.Bounds)
	}
}

// TestChosenRowTextOnAccent: the chosen row's muted texts take the accent's
// text color; the page's gray would vanish on the accent.
func TestChosenRowTextOnAccent(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	p := New(e)
	tt := ui.NewTester(p.View, 1200, 760)
	tt.Frame()
	if err := tt.Click("192.168.1.8"); err != nil {
		t.Fatal(err)
	}
	tt.Move(5, 5)
	tt.Frame()
	if p.selected < 0 {
		t.Fatal("the click chose no row")
	}
	r, _ := tt.Find("192.168.1.8")
	img := tt.Image()
	white := 0
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		for x := 1200 - 24 - 100; x < 1200-24; x++ { // the 最近活动 column
			if c := img.RGBAAt(x, y); c.R > 230 && c.G > 230 && c.B > 230 {
				white++
			}
		}
	}
	if white == 0 {
		t.Error("最近活动 is not in the accent's text color on the chosen row")
	}
}

// TestRuleBucketLabel: a rule bucket is named as the config spells its type.
func TestRuleBucketLabel(t *testing.T) {
	name, detail := (&Page{}).label(model.StatsRule, model.StatsBucket{Key: "GeoSite,youtube"}, "")
	if name != "GEOSITE" || detail != "youtube" {
		t.Errorf("label = %q, %q", name, detail)
	}
}
