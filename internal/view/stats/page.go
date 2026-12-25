// Package stats is the 统计 page: the traffic accounted per device, domain,
// process, rule, proxy, destination country and inbound (API.TrafficStats)
// over today, this week, this month or everything: four totals, a bar chart
// over time in the colors of the exits, and one dimension's list.
package stats

import (
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/geo"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/procicon"
	"lanflow/internal/view/rules/ruleform"
)

const (
	metricTraffic  = 0
	metricRequests = 1
)

type statsRowCache struct {
	ok     bool
	gen    uint64
	rng    int
	dim    int
	hosts  bool
	metric int
	query  string
	sort   ui.SortOrder
	lang   string
	lan    string
	rows   []row
}

// Page holds page-local UI state.
type Page struct {
	e *env.Env

	rng            int  // index in rangeKeys
	dim            int  // index in dims
	hosts          bool // the 域名 dimension lists full hosts instead of registrable domains
	metric         int  // 0 = traffic bytes, 1 = requests
	lastMetric     int
	selectedBar    int // clicked bar index in st.Series, -1 = none
	selectedBarRng int // range index selectedBar belongs to

	query       string
	search      ui.Handle
	focusSearch bool // ⌘F scrolled the search into view, which takes the focus
	finding     phoneFind
	sort        ui.SortOrder
	list        ui.ListState // the page scrolls as one list, its rows built as they show
	form        ruleform.Form
	icons       *procicon.Cache // application icons of the 进程 dimension
	dimsScroll  ui.ScrollState
	exits       []model.ExitRoute // API.ExitRoutes, for the colors all pages share

	// data caches TrafficStats and filtered/sorted rows across 60 fps
	// hover/scroll frames until TopicStats/TopicStatus fires or controls change.
	data    *env.Stale
	stCache struct {
		ok  bool
		rng int
		gen uint64
		st  model.TrafficStats
	}
	rowCache statsRowCache
	figures  figureWidths
}

var rangeKeys = []string{model.StatsToday, model.StatsWeek, model.StatsMonth, model.StatsAll}

// rangeLabels name the ranges (i18n keys).
var rangeLabels = []string{"今天", "本周", "本月", "全部"}

// shortRanges are the ranges' names on a phone, shorter in English.
func shortRanges() []string {
	return []string{i18n.T("今天"), i18n.T("本周|短"), i18n.T("本月|短"), i18n.T("全部")}
}

// columns are what the ⋯ orders the list by, besides the metric.
var columns = []struct {
	label string // i18n key
	order ui.SortOrder
}{
	{"按名称排序", ui.SortOrder{Column: "name"}},
	{"按上传排序", ui.SortOrder{Column: "up", Descending: true}},
	{"按下载排序", ui.SortOrder{Column: "down", Descending: true}},
	{"按最近活动排序", ui.SortOrder{Column: "last", Descending: true}},
}

var dims = []model.StatsDimension{model.StatsDevice, model.StatsDomain, model.StatsProcess, model.StatsRule, model.StatsProxy, model.StatsCountry, model.StatsInbound}

// dimLabels name the dimensions (i18n keys), in the order of dims.
var dimLabels = []string{"设备", "域名", "进程", "规则", "出口", "地区", "入站"}

// New returns the page.
func New(e *env.Env) *Page {
	icons := e.ProcIcons
	if icons == nil {
		icons = procicon.New(e.API)
	}
	p := &Page{e: e, selectedBar: -1, sort: ui.SortOrder{Column: "total", Descending: true}, icons: icons,
		data: env.Watch(e.API, app.TopicStats, app.TopicStatus)}
	p.list.KeepOffset = true
	return p
}

// Hidden releases cached traffic snapshots, rows, and page-local process icons.
func (p *Page) Hidden() {
	p.stCache.ok = false
	p.stCache.st = model.TrafficStats{}
	p.rowCache.ok = false
	p.rowCache.rows = nil
	p.figures = figureWidths{} // it holds on to the first of them
	if p.icons != p.e.ProcIcons {
		p.icons.Clear()
	}
}

func (p *Page) loadStats() model.TrafficStats {
	if !p.stCache.ok || p.stCache.rng != p.rng || p.data == nil || p.data.Take() {
		p.stCache.st = p.e.API.TrafficStats(rangeKeys[p.rng])
		p.stCache.rng = p.rng
		p.stCache.ok = true
		p.stCache.gen++
	}
	return p.stCache.st
}

// row is one line of the list: a bucket with its display texts.
type row struct {
	model.StatsBucket
	name, nameLower, detail string
	share                   float64 // of the range's total bytes, 0…1
}

// View draws the page: the header (the shell's on a phone), the ranges, and
// under them everything else as one list that scrolls.
func (p *Page) View(c *ui.Context) {
	e := p.e
	if q, ok := env.TakeQuery(e.Arg(env.Stats)); ok { // the global search
		p.query = q
	}
	st := p.loadStats()
	p.syncMetricSort()
	if p.selectedBarRng != p.rng || p.selectedBar >= len(st.Series) {
		p.selectedBar = -1
	}
	if exits := e.API.ExitRoutes(); len(exits) > 0 {
		p.exits = exits // kept as the core stops, so that no color changes then
	}
	since := ""
	if p.rng == len(rangeKeys)-1 && !st.Since.IsZero() {
		since = i18n.Tf("自 %s 起", env.FmtDate(st.Since))
	}
	phone := env.PhoneUI && e.Phone
	ui.Column(c).Fill().Children(func() {
		if !phone {
			e.Kit.Header(c, i18n.T("统计"), since, func() { p.tools(c, hasData(st)) })
		}
		p.ranges(c, phone, since)
		p.content(c, st, phone)
	})
	p.form.View(c, e)
}

func hasData(st model.TrafficStats) bool {
	return st.Totals.Requests > 0 || st.Totals.Upload+st.Totals.Download > 0
}

// ranges is the choice of the time range, under the title.
func (p *Page) ranges(c *ui.Context, phone bool, since string) {
	s := env.Sizes(c)
	labels := i18n.Options(rangeLabels...)
	if phone {
		labels = shortRanges()
	}
	pick := func(i int) {
		p.rng, p.selectedBar = i, -1
		c.Invalidate()
	}
	ui.Column(c).Gap(4).Padding(0, s.PagePad, s.CardGap, s.PagePad).Shrink(0).AlignItems(ui.Start).Children(func() {
		choice := env.Segment(c, labels, p.rng, pick).Label(i18n.T("时间范围"))
		if phone {
			choice.FillWidth()
		}
		if phone && since != "" {
			env.Num(c, env.TextCaption, since).TextColor(env.Tokens(c).Muted)
		}
	})
}

func (p *Page) syncMetricSort() {
	if p.metric == p.lastMetric {
		return
	}
	p.lastMetric = p.metric
	p.sort = metricSort(p.metric)
}

// metricSort is the list's order unless another is chosen: biggest first.
func metricSort(metric int) ui.SortOrder {
	if metric == metricRequests {
		return ui.SortOrder{Column: "req", Descending: true}
	}
	return ui.SortOrder{Column: "total", Descending: true}
}

// tools are the header's export menu and ⋯.
func (p *Page) tools(c *ui.Context, has bool) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		exp := env.Button(c.Key("export"), env.Btn{Kind: env.Secondary, Icon: "upload", Label: i18n.T("导出…"), Disabled: !has})
		env.Menu(c, exp, p.exportMenu, env.MenuOptions{End: true})
		more := env.Button(c.Key("more"), env.Btn{Kind: env.Secondary, Icon: "more", IconOnly: true, Label: i18n.T("更多")})
		env.Menu(c, more, p.moreMenu, env.MenuOptions{End: true})
	})
}

func (p *Page) exportMenu(m *ui.Menu) {
	if env.Item(m, i18n.T("导出 CSV…")).Chosen() {
		p.exportStats("csv")
	}
	if env.Item(m, i18n.T("导出 JSON…")).Chosen() {
		p.exportStats("json")
	}
}

// moreMenu is the ⋯: what the chart and the shares count, the list's order,
// and the reset.
func (p *Page) moreMenu(m *ui.Menu) {
	for metric, label := range []string{i18n.T("按流量"), i18n.T("按请求数")} {
		if env.Item(m, label).Checked(p.metric == metric).Chosen() {
			p.metric = metric
			p.syncMetricSort()
		}
	}
	m.Separator()
	for _, col := range columns {
		p.sortItem(m, i18n.T(col.label), col.order)
	}
	if env.DeleteItem(m, i18n.T("重置统计")).Chosen() {
		p.reset()
	}
}

// sortItem orders the list by order; chosen again, by the metric.
func (p *Page) sortItem(m *ui.Menu, label string, order ui.SortOrder) {
	on := p.sort.Column == order.Column
	if !env.Item(m, label).Checked(on).Chosen() {
		return
	}
	if on {
		order = metricSort(p.metric)
	}
	p.sort = order
}

func (p *Page) reset() {
	e := p.e
	e.Confirm(i18n.T("重置统计？"), i18n.T("将删除所有已记录的流量统计，且无法恢复。"), i18n.T("重置"), true, func() {
		p.selectedBar = -1
		e.Run(e.API.ResetTrafficStats, "")
	})
}

func (p *Page) exportStats(format string) {
	e := p.e
	rangeKey := rangeKeys[p.rng]
	go exportTrafficStats(e, rangeKey, format)
}

func exportTrafficStats(e *env.Env, rangeKey, format string) {
	ext := "csv"
	filterName := i18n.T("CSV 文件")
	if format == "json" {
		ext = "json"
		filterName = i18n.T("JSON 文件")
	}
	path, err := e.SaveToShow(mygo.SaveDialogOptions{
		Title:       i18n.T("导出流量统计"),
		DefaultPath: fmt.Sprintf("lanflow-stats-%s-%s.%s", rangeKey, time.Now().Format("20060102-1504"), ext),
		Filters:     []mygo.FileFilter{{Name: filterName, Extensions: []string{ext}}},
	})
	if err != nil || path == "" {
		return
	}
	if filepath.Ext(path) == "" {
		path += "." + ext
	}
	e.Run(func() error {
		data, err := e.API.ExportTrafficStats(rangeKey, format)
		if err != nil {
			e.DropTemp(path)
			return err
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			e.DropTemp(path)
			return err
		}
		e.ShowSaved(path)
		return nil
	}, i18n.Tf("已导出到 %s", filepath.Base(path)))
}

func (p *Page) selectBar(idx int) {
	if p.selectedBar == idx && p.selectedBarRng == p.rng {
		p.selectedBar = -1
		return
	}
	p.selectedBar = idx
	p.selectedBarRng = p.rng
}

func barIndexAt(px, width float32, n int) int {
	if n <= 0 || width <= 0 || px < 0 || px >= width {
		return -1
	}
	idx := int(px / (width / float32(n)))
	if idx < 0 {
		return 0
	}
	if idx >= n {
		return n - 1
	}
	return idx
}

func (p *Page) barSummary(s model.StatsPoint, hourly bool) string {
	if p.metric == metricRequests {
		return i18n.Tn(int(s.Requests), "%s · %s 次请求 · ↓ %s ↑ %s", tipTime(s.Time, hourly), env.FmtInt(s.Requests), env.FmtBytes(s.Download), env.FmtBytes(s.Upload))
	}
	return i18n.Tn(int(s.Requests), "%s · ↓ %s ↑ %s · %s 次请求", tipTime(s.Time, hourly), env.FmtBytes(s.Download), env.FmtBytes(s.Upload), env.FmtInt(s.Requests))
}

// axisLabel names bar i of n days: the last, today, and every so many days
// before it.
func axisLabel(i, n, every int, at time.Time) string {
	if i == n-1 {
		return i18n.T("今天")
	}
	if (n-1-i)%every == 0 {
		return axisDay(at)
	}
	return ""
}

// axisDay is a day on the chart's axis, without its year, in the language
// shown as env.FmtDate writes dates: "11-08" in Chinese, "Nov 8" in
// English, "11/08" in Japanese, "11. 8." in Korean.
func axisDay(at time.Time) string {
	switch i18n.Lang() {
	case i18n.EN:
		return at.Format("Jan 2")
	case i18n.JA:
		return at.Format("01/02")
	case i18n.KO:
		return at.Format("1. 2.")
	}
	return at.Format("01-02")
}

// tipTime names a bar in the hover tip.
func tipTime(at time.Time, hourly bool) string {
	if hourly {
		return at.Format("15:00") + "–" + at.Add(time.Hour).Format("15:04")
	}
	return env.FmtDate(at)
}

// activeDim returns the currently displayed stats dimension (expanding 域名
// to StatsHost when 完整主机名 is checked).
func (p *Page) activeDim() model.StatsDimension {
	dim := dims[p.dim]
	if dim == model.StatsDomain && p.hosts {
		return model.StatsHost
	}
	return dim
}

// rowMenu builds a row's context menu. It starts with what the row has no
// room for, which a finger cannot point at.
func (p *Page) rowMenu(c *ui.Context, m *ui.Menu, r row) {
	e := p.e
	env.Item(m, rowDetails(r)).Disabled(true)
	if env.Item(m, i18n.T("复制名称")).Chosen() {
		c.WriteClipboard(r.name)
		e.Toast(i18n.T("已复制"), false)
	}
	connQ, ruleQ, customRule := rowNavTarget(p.activeDim(), r.StatsBucket)
	if connQ == "" && ruleQ == "" && customRule == nil {
		return
	}
	m.Separator()
	if connQ != "" {
		if env.Item(m, i18n.T("在连接页查看")).Chosen() {
			e.Navigate(env.Conns, env.QueryArg(connQ))
		}
	}
	if ruleQ != "" {
		if env.Item(m, i18n.T("在规则页查看")).Chosen() {
			e.Navigate(env.Rules, env.QueryArg(ruleQ))
		}
	}
	if customRule != nil {
		if env.Item(m, i18n.T("添加自定义规则")).Chosen() {
			cr := *customRule
			cr.Target = e.API.Proxies().MainGroup
			p.form.Open(cr)
		}
	}
}

// rowNavTarget derives navigation queries and an optional custom-rule template
// for a stats bucket, skipping empty and StatsOtherKey rows.
func rowNavTarget(dim model.StatsDimension, b model.StatsBucket) (connQuery, ruleQuery string, customRule *model.CustomRule) {
	if b.Key == "" || b.Key == model.StatsOtherKey {
		return "", "", nil
	}
	switch dim {
	case model.StatsDevice:
		return b.Key, "", nil
	case model.StatsDomain:
		host := hostOnly(b.Key)
		cr := model.CustomRule{Type: "DOMAIN-SUFFIX", Payload: ruleform.SuffixOf(host)}
		if isIP(host) {
			cr.Type, cr.Payload = "IP-CIDR", ruleform.CIDROf(host)
		}
		return b.Key, b.Key, &cr
	case model.StatsHost:
		host := hostOnly(b.Key)
		cr := model.CustomRule{Type: "DOMAIN", Payload: host}
		if isIP(host) {
			cr.Type, cr.Payload = "IP-CIDR", ruleform.CIDROf(host)
		}
		return b.Key, b.Key, &cr
	case model.StatsProcess:
		return b.Key, b.Key, &model.CustomRule{Type: "PROCESS-NAME", Payload: b.Key}
	case model.StatsRule:
		rule, payload, _ := strings.Cut(b.Key, ",")
		q := payload
		if q == "" {
			q = rule
		}
		return q, q, nil
	case model.StatsProxy:
		group, node, _ := strings.Cut(b.Key, "/")
		q := node
		if q == "" {
			q = group
		}
		return q, "", nil
	default:
		return "", "", nil
	}
}

func hostOnly(h string) string {
	if i := strings.LastIndex(h, ":"); i > 0 && strings.Count(h, ":") == 1 {
		return h[:i]
	}
	if strings.HasPrefix(h, "[") {
		if j := strings.Index(h, "]"); j > 0 {
			return h[1:j]
		}
	}
	return h
}

func isIP(h string) bool {
	_, err := netip.ParseAddr(strings.Trim(h, "[]"))
	return err == nil
}

// rows maps the chosen dimension's buckets to table rows, filtered by the
// search and sorted.
func (p *Page) rows(st model.TrafficStats) []row {
	p.syncMetricSort()
	lan := p.e.API.Status().LANAddress
	q := strings.ToLower(strings.TrimSpace(p.query))
	lang := i18n.Lang()
	rc := &p.rowCache
	if rc.ok && rc.gen == p.stCache.gen && rc.rng == p.rng && rc.dim == p.dim && rc.hosts == p.hosts &&
		rc.metric == p.metric && rc.query == q && rc.sort == p.sort && rc.lang == lang && rc.lan == lan {
		return rc.rows
	}
	dim := p.activeDim()
	total := st.Totals.Upload + st.Totals.Download
	totalReq := st.Totals.Requests
	rows := make([]row, 0, len(st.Buckets[dim]))
	for _, b := range st.Buckets[dim] {
		r := row{StatsBucket: b}
		r.name, r.detail = p.label(dim, b, lan)
		r.nameLower = strings.ToLower(r.name)
		if p.metric == metricRequests {
			if totalReq > 0 {
				r.share = float64(b.Requests) / float64(totalReq)
			}
		} else if total > 0 {
			r.share = float64(b.Total()) / float64(total)
		}
		if q != "" && !strings.Contains(r.nameLower, q) && !strings.Contains(strings.ToLower(r.detail), q) && !strings.Contains(strings.ToLower(b.Key), q) {
			continue
		}
		rows = append(rows, r)
	}
	sortRows(rows, p.sort)
	*rc = statsRowCache{ok: true, gen: p.stCache.gen, rng: p.rng, dim: p.dim, hosts: p.hosts, metric: p.metric, query: q, sort: p.sort, lang: lang, lan: lan, rows: rows}
	return rows
}

// label names a bucket for the list.
func (p *Page) label(dim model.StatsDimension, b model.StatsBucket, lan string) (name, detail string) {
	if b.Key == model.StatsOtherKey {
		return i18n.T("其他"), ""
	}
	switch dim {
	case model.StatsDevice:
		switch {
		case b.Key == "":
			return i18n.T("未知"), ""
		case isLocal(b.Key) || (lan != "" && b.Key == lan):
			return i18n.T("本机"), b.Key
		}
		return b.Key, ""
	case model.StatsProcess:
		if b.Key == "" {
			return i18n.T("未知进程"), ""
		}
		return b.Key, b.Detail
	case model.StatsRule:
		rule, payload, _ := strings.Cut(b.Key, ",")
		if rule == "" {
			rule = i18n.T("未知")
		}
		return env.RuleTypeLabel(rule), payload
	case model.StatsProxy:
		group, node, _ := strings.Cut(b.Key, "/")
		if b.Key == b.Detail { // a node itself, whose name may have a / in it
			group, node = b.Key, ""
		}
		if group == "" {
			return i18n.T("未知"), ""
		}
		return env.TargetName(group), env.TargetName(node)
	case model.StatsCountry:
		if b.Key == "" {
			return i18n.T("未知"), ""
		}
		name := b.Key
		if i18n.Lang() == i18n.ZH {
			if cn := geo.CountryName(b.Key); cn != "" {
				name = cn
			}
		}
		detail := b.Key
		if name == b.Key {
			detail = "" // the other languages show the code itself
		}
		if f := env.FlagPrefixFor(p.e.Mac, b.Key); f != "" {
			name = f + name
		}
		return name, detail
	case model.StatsHost:
		return b.Key, b.Detail
	}
	if b.Key == "" {
		return i18n.T("未知"), ""
	}
	return b.Key, ""
}

// isLocal reports a loopback source address.
func isLocal(ip string) bool {
	return ip == "127.0.0.1" || ip == "::1" || ip == "localhost" || strings.HasPrefix(ip, "127.")
}

func sortRows(rows []row, s ui.SortOrder) {
	less := func(a, b row) bool {
		switch s.Column {
		case "name":
			return a.nameLower < b.nameLower
		case "req":
			return a.Requests < b.Requests
		case "up":
			return a.Upload < b.Upload
		case "down":
			return a.Download < b.Download
		case "last":
			return a.LastSeen.Before(b.LastSeen)
		default: // "total"
			return a.Total() < b.Total()
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if s.Descending {
			a, b = b, a
		}
		return less(a, b)
	})
}

// Topics are the service topics this page's view reads; the shell
// rebuilds it only for these (and its own).
func (p *Page) Topics() []app.Topic {
	return []app.Topic{app.TopicStatus, app.TopicStats, app.TopicProcIcons, app.TopicExits}
}
