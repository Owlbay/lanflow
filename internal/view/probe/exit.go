package probe

import (
	"cmp"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"

	"lanflow/internal/i18n"
	"lanflow/internal/ipquality"
	"lanflow/internal/locate"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// ---- 出口 IP ----

// ippureURL is the third-party IP risk-score site the 风险 row opens in the
// browser; it is handed to the browser, never requested by a click here.
const ippureURL = "https://ippure.com/"

// oldDatabase is the age from which the local databases are said to be old.
const oldDatabase = 30 * 24 * time.Hour

// The rows of the group (row.id, without the group's).
const (
	rowAddress  = "address"
	rowLast     = "last"
	rowKind     = "kind"
	rowRegion   = "region"
	rowRisk     = "risk"
	rowLists    = "lists"
	rowRegistry = "registry"
	rowStacks   = "stacks"
	rowTiming   = "timing"
	rowSources  = "sources"
)

var exitRows = []string{rowAddress, rowKind, rowRegion, rowRisk, rowLists, rowRegistry, rowStacks, rowTiming, rowSources}

// exitRow is the name of a row and what it checks.
func exitRow(id string) (name, what string) {
	switch id {
	case rowAddress:
		return i18n.T("地址"), i18n.T("网站看到的出口地址和位置")
	case rowKind:
		return i18n.T("网络类型"), i18n.T("地址属于机房、运营商、住宅还是移动网络")
	case rowRegion:
		return i18n.T("地区"), i18n.T("各来源判定的国家是否一致")
	case rowRisk:
		return i18n.T("风险"), i18n.T("第三方评分，以及 VPN、代理、Tor 标记")
	case rowLists:
		return i18n.T("网段名单"), i18n.T("是否在云厂商、CDN、Tor 等公布的名单中")
	case rowRegistry:
		return i18n.T("登记与路由"), i18n.T("登记机构、宣告的网段和 RPKI 授权")
	case rowStacks:
		return i18n.T("双栈"), i18n.T("IPv4 与 IPv6 是否都能使用")
	case rowTiming:
		return i18n.T("连接耗时"), i18n.T("建立连接和收到首字节各用多久")
	case rowSources:
		return i18n.T("数据来源"), i18n.T("每个来源的状态、耗时和看到的地址")
	}
	return "", ""
}

func (s state) exitGroup() group {
	rep := s.ip
	name := i18n.T("出口 IP")
	g := group{id: groupExit, title: name + " · " + targetLabel(s.target), name: name, summary: i18n.T("未检测"),
		running: rep.Running, blocked: !s.reachable(), checked: s.hasIP && (len(rep.Addresses) > 0 || !rep.Running)}
	if !rep.CheckedAt.IsZero() {
		g.at = rep.CheckedAt.Format(reportTime)
	}
	x := exit{rep: rep, set: s.set, lists: s.lists}
	if s.hasIP {
		g.rows = x.rows()
		g.summary = x.summary(g.rows)
	} else {
		for _, id := range exitRows {
			g.rows = append(g.rows, x.blank(id, func(id, name, what string) row {
				if id == rowLists {
					return x.listsReady()
				}
				r := idleRow(id, name, what)
				r.notes = asksOf(id)
				return r
			}))
		}
	}
	for i := range g.rows {
		g.rows[i].id = groupExit + ":" + g.rows[i].id
	}
	g.outdate(s.exitStale())
	return g
}

// asksOf says whom the row id contacts, of those that can be turned on in
// place: the line then opens, for the keyboard to stay at it (passFocus).
func asksOf(id string) []string {
	switch id {
	case rowRegistry:
		return []string{registryAsks()}
	case rowStacks:
		return []string{stacksAsk()}
	}
	return nil
}

// exitStale is why the report on the exit is out of date, "" when it is not.
func (s state) exitStale() string { return staleWhy(s.ip.Stale, s.ip.Running) }

// exit makes the rows of one report.
type exit struct {
	rep   model.IPReport
	set   model.ProbeSettings // what is on now
	lists []model.ProbeList   // the network lists as they are now
}

func (x exit) fact(source string) (model.SourceFact, bool) {
	for _, f := range x.rep.Sources {
		if f.Source == source {
			return f, true
		}
	}
	return model.SourceFact{}, false
}

// pending reports whether an answer of one of the sources is awaited.
func (x exit) pending(sources ...string) bool {
	return x.rep.Running && slices.ContainsFunc(sources, func(s string) bool {
		f, ok := x.fact(s)
		return ok && f.Status == model.SourcePending
	})
}

// off is the row id when what it is about was turned off: in the run, as
// its sources say, or in the settings when they say nothing. What was
// turned on since then shows with the next check.
func (x exit) off(id string) (row, bool) {
	name, what := exitRow(id)
	var sources []string
	on := false
	var turn func(*model.ProbeSettings)
	switch id {
	case rowRisk:
		sources, on = []string{model.SourceIPQuery, model.SourceIPPure}, x.set.IPQuery || x.set.IPPure
		turn = func(set *model.ProbeSettings) { set.IPQuery, set.IPPure = true, true }
	case rowRegistry:
		sources, on = []string{model.SourceRegistry}, x.set.Registry
		turn = func(set *model.ProbeSettings) { set.Registry = true }
	case rowStacks:
		sources, on = []string{model.SourceCloudflare4, model.SourceCloudflare6}, x.set.DualStack
		turn = func(set *model.ProbeSettings) { set.DualStack = true }
	case rowLists:
		return x.listsOff(), !x.set.NetworkLists && !x.set.AppleRelay && !x.set.SpamhausDROP
	default:
		return row{}, false
	}
	known, ran := false, false
	for _, s := range sources {
		if f, ok := x.fact(s); ok {
			known, ran = true, ran || f.Status != model.SourceOff
		}
	}
	switch {
	case ran || !known && on:
		return row{}, false
	case on:
		r := idleRow(id, name, i18n.T("已启用，下次检测时生效"))
		r.unrun, r.notes = true, asksOf(id)
		return r, true
	}
	return offRow(id, name, what, turn), true
}

// blank is the row id without a result: what is off says so, the others
// are made by fn.
func (x exit) blank(id string, fn func(id, name, what string) row) row {
	name, what := exitRow(id)
	r, off := x.off(id)
	if !off {
		r = fn(id, name, what)
	}
	if id == rowRisk {
		r.links = riskLinks()
	}
	return r
}

// asked reports whether f was to be asked in this run.
func asked(f model.SourceFact) bool {
	return f.Status != model.SourceOff && f.Status != model.SourceSkipped
}

// main are the sources that tell an address, as far as they were asked.
func (x exit) main() []model.SourceFact {
	var out []model.SourceFact
	for _, s := range []string{model.SourceCloudflare, model.SourceIpify, model.SourceIPQuery, model.SourceIPPure} {
		if f, ok := x.fact(s); ok && asked(f) {
			out = append(out, f)
		}
	}
	return out
}

// summary is how much of the evidence was found, how many of rows came to no
// conclusion, and when.
func (x exit) summary(rows []row) string {
	out := ""
	if x.rep.Planned > 0 {
		out = i18n.Tf("证据 %d / %d", x.rep.Valid, x.rep.Planned)
	}
	if x.rep.Running {
		return out
	}
	open := 0
	for _, r := range rows { // what is or was off was not asked
		if r.dot == "gray" && !r.unrun && r.act == nil && r.id != rowLast {
			open++
		}
	}
	return join(out, unconfirmed(open), clock(x.rep.CheckedAt))
}

func (x exit) rows() []row {
	addrs, stacks := x.rep.Addresses, x.stacks()
	var out []row
	switch len(addrs) {
	case 0:
		out = x.withoutAddress()
	case 1:
		a := addrs[0]
		name, _ := exitRow(rowAddress)
		out = []row{
			{id: rowAddress, name: name, dot: "green", text: a.IP + " · " + placeText(a.Place), detail: x.addressDetail(a, true)},
			x.kind(a), x.region(a), x.risk(a, true), x.listed(a), x.registry(a),
		}
	default:
		if r, ok := several(addrs); ok {
			out = append(out, r)
		}
		queried := false
		for i, a := range addrs {
			rows := []row{
				{id: rowAddress, name: a.IP, block: true, apart: len(out) > 0, text: strings.Join([]string{family(a.IP), placeText(a.Place), i18n.Tf("%s 看到", list(a.SeenBy))}, " · "), detail: x.addressDetail(a, i == 0)},
				x.kind(a), x.region(a), x.risk(a, false), x.listed(a),
			}
			if a.Registry != nil {
				queried = true
				rows = append(rows, x.registry(a))
			}
			for _, r := range rows {
				if i > 0 { // once is enough
					r.act = nil
				}
				r.id, r.nested = fmt.Sprintf("%s:%d", r.id, i+1), !r.block
				out = append(out, r)
			}
		}
		// What follows is about the exit, not the last address.
		if !queried {
			r := x.registry(addrs[0])
			r.apart = true
			out = append(out, r)
		} else {
			stacks.apart = true
		}
	}
	return append(out, stacks, x.timing(), x.sources())
}

// withoutAddress are the rows about the address while there is none: no
// conclusion is drawn, not even from the address measured last.
func (x exit) withoutAddress() []row {
	// rest are the rows after the address.
	rest := func(fn func(id, name, what string) row) (out []row) {
		for _, id := range []string{rowKind, rowRegion, rowRisk, rowLists, rowRegistry} {
			out = append(out, x.blank(id, fn))
		}
		return out
	}
	name, what := exitRow(rowAddress)
	if x.rep.Running {
		return append([]row{waitingRow(rowAddress, name, what)}, rest(waitingRow)...)
	}
	why := noAddressWhy(x.rep.Error)
	r := row{id: rowAddress, name: name, dot: "red", word: i18n.T("未取得"), text: why}
	if slices.ContainsFunc(x.rep.Sources, func(f model.SourceFact) bool { return f.Status == model.SourceCanceled }) {
		r = unknownRow(rowAddress, name, cmp.Or(why, i18n.T("本轮没有取得出口地址")))
	}
	out := []row{r}
	if last := x.rep.LastKnown; last != nil {
		l := row{id: rowLast, name: i18n.T("上次的地址"), dot: "gray", hint: true,
			text: i18n.Tf("上次测到 %s（%s），本轮未确认", last.IP, env.FmtDateTime(x.rep.LastKnownAt))}
		l.detail = localDetail(last.Local)
		out = append(out, l)
	}
	return append(out, rest(func(id, name, _ string) row {
		return unknownRow(id, name, i18n.T("没有地址，无法判断")) // why is said once, in the first line
	})...)
}

// noAddressWhy is why there is no address, err being the service's words for
// it: they start with what stands beside it already.
func noAddressWhy(err string) string {
	return strings.TrimPrefix(err, i18n.Tf("没有取得出口地址：%s", ""))
}

// several is the remark that sites see different addresses, when there is
// more than one of the same family. One of each is a usual dual stack.
func several(addrs []model.ExitAddress) (row, bool) {
	by := map[string][]string{}
	for _, a := range addrs {
		by[family(a.IP)] = append(by[family(a.IP)], a.IP)
	}
	if len(by["IPv4"]) < 2 && len(by["IPv6"]) < 2 {
		return row{}, false
	}
	name, _ := exitRow(rowAddress)
	r := row{id: "several", name: name, dot: "orange", text: i18n.Tf("观察到 %d 个出口地址", len(addrs)),
		notes: []string{i18n.T("不同网站看到的地址不同，不代表节点会轮换地址。")}}
	for _, f := range []string{"IPv4", "IPv6"} {
		if len(by[f]) > 0 {
			r.detail = append(r.detail, kv{k: f, v: list(by[f])})
		}
	}
	return r, true
}

func family(ip string) string {
	if a, err := netip.ParseAddr(ip); err == nil && a.Unmap().Is4() {
		return "IPv4"
	}
	return "IPv6"
}

// localDetail is what the local databases say of an address.
func localDetail(info model.EndpointInfo) []kv {
	return []kv{
		{k: i18n.T("本地库位置"), v: placeText(info.Place)},
		{k: i18n.T("本地库归属"), v: env.Dash(orgText(info.ASN, info.ISP))},
	}
}

// addressDetail is what is known of where a is. What the report says of
// the path is about the first address.
func (x exit) addressDetail(a model.ExitAddress, first bool) []kv {
	var out []kv
	if len(x.rep.Addresses) == 1 { // of several, the title of each says it
		out = append(out, kv{k: i18n.T("看到它的来源"), v: env.Dash(list(a.SeenBy))})
	}
	if a.Place != nil {
		out = append(out, kv{k: i18n.T("位置"), v: i18n.Tf("%s（来自 %s）", placeText(a.Place), a.PlaceFrom)})
	}
	out = append(out, localDetail(a.Local)...)
	if !first {
		return out
	}
	if x.rep.PathNote != "" {
		out = append(out, kv{k: i18n.T("路径"), v: x.rep.PathNote})
	}
	if same := x.rep.DirectSame; same != nil && *same {
		out = append(out, kv{k: i18n.T("与直连地址"), v: i18n.T("相同：经这个节点访问时，网站看到的仍是本机的公网地址")})
	}
	if len(x.rep.SameExit) > 0 {
		out = append(out, kv{k: i18n.T("同出口节点"), v: list(x.rep.SameExit)})
	}
	return out
}

// saw returns what source said about a, false unless it saw a.
func (x exit) saw(a model.ExitAddress, source string) (model.SourceFact, bool) {
	f, ok := x.fact(source)
	return f, ok && f.Status == model.SourceOK && f.IP == a.IP
}

// ---- 网络类型 ----

func kindText(kind string) string {
	switch kind {
	case model.IPKindDatacenter:
		return i18n.T("机房")
	case model.IPKindResidential:
		return i18n.T("住宅")
	case model.IPKindISP:
		return i18n.T("运营商网络|类型")
	case model.IPKindMobile:
		return i18n.T("移动网络")
	case model.IPKindConflict:
		return i18n.T("来源不一致")
	}
	return i18n.T("未知")
}

func (x exit) kind(a model.ExitAddress) row {
	name, what := exitRow(rowKind)
	org := orgText(a.Local.ASN, a.Local.ISP)
	r := row{id: rowKind, name: name, dot: "green"}
	switch a.Kind {
	case model.IPKindDatacenter, model.IPKindConflict:
		r.dot = "orange"
	case model.IPKindResidential, model.IPKindMobile, model.IPKindISP:
	default:
		if x.pending(model.SourceIPQuery, model.SourceIPPure) {
			return waitingRow(rowKind, name, what)
		}
		r.dot = "gray"
	}
	r.text = kindText(a.Kind)
	if org != "" {
		r.text = org + " · " + r.text
	}

	guess := i18n.T("没有归属信息")
	if org != "" {
		guess = i18n.T("名称看不出类型")
		if k := locate.Kind(a.Local.ASN, a.Local.ISP); k != model.IPKindUnknown {
			guess = kindText(k)
		}
		guess = org + " · " + guess
	}
	r.detail = append(r.detail, kv{k: i18n.T("按 ASN 推测"), v: guess})
	if f, ok := x.saw(a, model.SourceIPQuery); ok {
		r.detail = append(r.detail, kv{k: f.Source, v: flags(flag{i18n.T("机房"), f.Datacenter}, flag{i18n.T("移动网络"), f.Mobile})})
	}
	if f, ok := x.saw(a, model.SourceIPPure); ok {
		r.detail = append(r.detail, kv{k: f.Source, v: flags(flag{i18n.T("住宅"), f.Residential})})
	}
	var cloud []string
	for _, h := range a.Lists {
		if cloudList(h.List) && !slices.Contains(cloud, listName(h.List)) {
			cloud = append(cloud, listName(h.List))
		}
	}
	if len(cloud) > 0 {
		r.detail = append(r.detail, kv{k: i18n.T("官方网段"), v: i18n.Tf("属于 %s 公布的网段", list(cloud))})
	}
	if len(a.Hints) > 0 {
		var hints []string
		for _, h := range a.Hints {
			hints = append(hints, hintText(h))
		}
		r.detail = append(r.detail, kv{k: i18n.T("弱线索"), v: list(hints)})
		r.notes = append(r.notes, i18n.T("弱线索来自名称和反向域名里的字样，不改变结论。"))
	}
	return r
}

type flag struct {
	name  string
	value *bool
}

// flags lists what a source said of each flag.
func flags(fs ...flag) string {
	var out []string
	for _, f := range fs {
		out = append(out, i18n.Tf("%s：%s", f.name, yesNo(f.value)))
	}
	return strings.Join(out, " · ")
}

func hintText(hint string) string {
	switch hint {
	case model.HintEducation:
		return i18n.T("教育网字样")
	case model.HintSatellite:
		return i18n.T("卫星网络字样")
	case model.HintStatic:
		return i18n.T("静态地址字样")
	case model.HintDynamic:
		return i18n.T("动态地址字样")
	}
	return hint
}

// ---- 地区 ----

// countries are the pieces of evidence for the country of a that package
// ipquality compares, each with who said it. Cloudflare's dual-stack
// variants are the same source.
func (x exit) countries(a model.ExitAddress) (out []kv) {
	if a.Local.Place != nil && a.Local.Place.Country != "" {
		out = append(out, kv{k: ipquality.FromGeoIP, v: a.Local.Place.Country})
	}
	for _, s := range []string{model.SourceCloudflare, model.SourceCloudflare4, model.SourceCloudflare6} {
		if f, ok := x.saw(a, s); ok && f.Country != "" {
			out = append(out, kv{k: model.SourceCloudflare, v: f.Country})
			break
		}
	}
	for _, s := range []string{model.SourceIPQuery, model.SourceIPPure} {
		if f, ok := x.saw(a, s); ok && f.Country != "" {
			out = append(out, kv{k: s, v: f.Country})
		}
	}
	return out
}

// oddOne says which source disagrees with all the others, "" when it is not
// one against several.
func oddOne(said []kv) string {
	by := map[string][]string{}
	for _, e := range said {
		by[e.v] = append(by[e.v], e.k)
	}
	if len(by) != 2 || len(said) < 3 {
		return ""
	}
	odd, rest := "", ""
	for cc, who := range by {
		if len(who) == 1 {
			odd = cc
		} else {
			rest = cc
		}
	}
	if odd == "" || rest == "" {
		return ""
	}
	return i18n.Tf("%s 判定为%s，其余 %d 个来源为%s", by[odd][0], countryText(odd), len(by[rest]), countryText(rest))
}

func (x exit) region(a model.ExitAddress) row {
	name, what := exitRow(rowRegion)
	said := x.countries(a)
	r := row{id: rowRegion, name: name}
	switch a.Region {
	case model.RegionMatch:
		r.dot = "green"
		if len(said) > 0 {
			r.text = i18n.Tf("%d 份证据都判定为%s", len(said), countryText(said[0].v))
		}
	case model.RegionDiffer:
		r.dot, r.word = "orange", i18n.T("不一致")
		var parts []string
		for _, e := range said {
			parts = append(parts, e.k+" "+countryText(e.v))
		}
		r.text, r.brief = strings.Join(parts, " · "), oddOne(said)
	default:
		if x.pending(model.SourceIPQuery, model.SourceIPPure) {
			return waitingRow(rowRegion, name, what)
		}
		r = unknownRow(rowRegion, name, i18n.T("说出国家的来源不足两个，无法比较"))
	}
	for _, e := range said {
		v := countryText(e.v)
		if f, ok := x.saw(a, e.k); ok {
			if f.Colo != "" {
				v += " · " + i18n.Tf("%s 机房", f.Colo)
			}
			if f.City != "" && f.City != f.Subdivision {
				v += " · " + f.City
			}
			if f.Subdivision != "" {
				v += " · " + f.Subdivision
			}
			if f.TimeZone != "" {
				v += " · " + f.TimeZone
			}
		}
		r.detail = append(r.detail, kv{k: e.k, v: v})
		if f, ok := x.saw(a, e.k); ok && f.Postal != "" {
			r.detail = append(r.detail, kv{k: i18n.Tf("%s 邮编", e.k), v: f.Postal, full: true})
		}
	}
	return r
}

// ---- 风险 ----

func riskLinks() []link {
	return []link{{text: i18n.T("在浏览器中检查 IP 纯净度"), url: ippureURL}}
}

// riskSources are the sources of scores and marks, in display order.
var riskSources = []string{model.SourceIPPure, model.SourceIPQuery}

// riskMarks are what f marks its address as.
func riskMarks(f model.SourceFact) (out []string) {
	for _, m := range []flag{{"VPN", f.VPN}, {i18n.T("代理|标记"), f.Proxy}, {"Tor", f.Tor}} {
		if m.value != nil && *m.value {
			out = append(out, m.name)
		}
	}
	return out
}

// risk is what the risk sources that saw a said, each for itself: the
// scales differ, so no score is made of them. alone: a is the only
// address, so what became of the other sources belongs here too.
func (x exit) risk(a model.ExitAddress, alone bool) row {
	name, what := exitRow(rowRisk)
	r := row{id: rowRisk, name: name, links: riskLinks()}
	top, marked, waiting := -1, false, false
	var parts []string
	for _, s := range riskSources {
		f, ok := x.fact(s)
		if !ok {
			continue
		}
		if f.Status != model.SourceOK {
			switch {
			case f.Status == model.SourceOff:
			case f.Status == model.SourcePending:
				waiting = true
			case alone:
				parts = append(parts, s+" "+sourceState(f))
			}
			if alone {
				r.detail = append(r.detail, kv{k: s, v: sourceState(f)})
			}
			continue
		}
		if f.IP != a.IP {
			continue
		}
		score := i18n.T("未提供评分")
		if f.Score != nil {
			score = fmt.Sprintf("%d / 100", *f.Score)
			top = max(top, *f.Score)
		}
		parts = append(parts, s+" "+score)
		if marks := riskMarks(f); len(marks) > 0 {
			marked = true
			parts = append(parts, i18n.Tf("%s 标记为 %s", s, list(marks)))
		}
		if f.Score != nil {
			score = i18n.Tf("风险分 %s", score)
		}
		if s == model.SourceIPPure {
			score += " · " + flags(flag{i18n.T("广播 IP"), f.Broadcast})
		} else {
			score += " · " + flags(flag{"VPN", f.VPN}, flag{i18n.T("代理|标记"), f.Proxy}, flag{"Tor", f.Tor})
		}
		r.detail = append(r.detail, kv{k: s, v: score})
	}
	tor := slices.ContainsFunc(a.Lists, func(h model.ListHit) bool { return h.List == "tor" })
	if tor {
		parts = append(parts, i18n.T("命中 Tor 名单"))
	}
	if len(parts) == 0 {
		blank := unknownRow(rowRisk, name, i18n.T("看到这个地址的来源没有给出评分"))
		if waiting {
			blank = waitingRow(rowRisk, name, what)
		} else if r, off := x.off(rowRisk); off {
			blank = r
		}
		blank.links = r.links
		return blank
	}
	if waiting {
		parts = append(parts, i18n.T("其余检测中…"))
	}
	switch {
	case tor || top >= 70:
		r.dot = "red"
	case marked || top >= 35:
		r.dot = "orange"
	case top >= 0:
		r.dot = "green"
	default:
		r.dot = "gray"
	}
	r.text = strings.Join(parts, " · ")
	r.notes = []string{i18n.T("分数越高风险越大；各来源的评分标准不同。")}
	return r
}

// ---- 登记与路由 ----

func (x exit) registry(a model.ExitAddress) row {
	name, what := exitRow(rowRegistry)
	g := a.Registry
	if g == nil {
		if x.pending(model.SourceRegistry, model.SourceRIPEstat, model.SourcePTR) {
			return waitingRow(rowRegistry, name, what)
		}
		if r, off := x.off(rowRegistry); off {
			return r
		}
		return unknownRow(rowRegistry, name, i18n.T("本轮没有查询"))
	}
	r := row{id: rowRegistry, name: name, dot: "green"}
	var parts []string
	switch {
	case g.Prefix != "":
		parts = append(parts, g.Prefix)
	case g.Range != "":
		parts = append(parts, g.Range)
	}
	review, unchecked := false, false
	for _, o := range g.Origins {
		word := rpkiText(o.RPKI, g.RPKIStatus)
		review = review || strings.HasPrefix(o.RPKI, "invalid")
		unchecked = unchecked || o.RPKI == ""
		if len(g.Origins) == 1 {
			parts = append(parts, o.ASN, "RPKI "+word)
		} else {
			parts = append(parts, o.ASN+" RPKI "+word)
		}
	}
	add := func(k, v string) {
		if v != "" {
			r.detail = append(r.detail, kv{k: k, v: v})
		}
	}
	failed := func(k, source, status string) {
		if status == model.SourceOK || status == "" {
			return
		}
		v := x.lookupState(source, status)
		if f, ok := x.fact(source); ok && f.Status == status && f.Detail != "" {
			v += " · " + f.Detail
		}
		add(k, v)
	}
	failed(i18n.T("登记查询"), model.SourceRegistry, g.RDAPStatus)
	add(i18n.T("登记机构"), g.RIR)
	network := cmp.Or(g.Name, g.Handle)
	if g.Name != "" && g.Handle != "" && g.Name != g.Handle {
		network += " · " + g.Handle
	}
	add(i18n.T("网络名称"), network)
	add(i18n.T("登记组织"), g.Org)
	if g.Country != "" {
		add(i18n.T("登记国家"), i18n.Tf("%s（不代表地址所在地）", countryText(g.Country)))
	}
	add(i18n.T("登记网段"), g.Range)
	add(i18n.T("登记日期"), dateText(g.Registered))
	add(i18n.T("更新日期"), dateText(g.Updated))
	failed(i18n.T("路由查询"), model.SourceRIPEstat, g.RoutingStatus)
	add(i18n.T("宣告网段"), g.Prefix)
	for _, o := range g.Origins {
		add(o.ASN, "RPKI "+rpkiDetail(o.RPKI, g.RPKIStatus))
	}
	if len(g.Origins) == 0 && g.RoutingStatus == model.SourceOK && g.RPKIStatus != model.SourceSkipped {
		failed(i18n.T("起源 ASN"), model.SourceRIPEstat, g.RPKIStatus)
	}
	switch {
	case len(g.PTR) > 0:
		add(i18n.T("反向域名"), list(g.PTR))
	case g.PTRStatus == model.SourceOK:
		add(i18n.T("反向域名"), i18n.T("没有设置"))
	default:
		failed(i18n.T("反向域名"), model.SourcePTR, g.PTRStatus)
	}
	if !g.RDAPAt.IsZero() {
		add(i18n.T("登记查询于"), env.FmtDateTime(g.RDAPAt))
	}
	if !g.RoutingAt.IsZero() {
		add(i18n.T("路由查询于"), env.FmtDateTime(g.RoutingAt))
	}
	// What was not answered is no "fine": the row turns green only once
	// both lookups, and the validation of every origin, are there.
	late, bad := x.registryGaps(g)
	switch {
	case len(parts) == 0 && late:
		w := waitingRow(rowRegistry, name, what)
		w.detail = r.detail
		return w
	case len(parts) == 0:
		r.dot, r.word, r.hint = "gray", i18n.T("未知"), true
		parts = []string{i18n.T("登记机构和 RIPEstat 都没有给出结果")}
	default:
		parts = append(parts, bad...)
		switch {
		case review:
			r.dot = "orange"
		case late:
			r.dot = ""
		case len(bad) > 0 || unchecked:
			r.dot = "gray"
		}
		if g.RDAPStatus == model.SourcePending || g.RoutingStatus == model.SourcePending {
			parts = append(parts, i18n.T("其余检测中…"))
		}
	}
	if review {
		r.notes = []string{i18n.T("RPKI 需复核不代表恶意。")}
	}
	if len(g.Origins) > 1 {
		r.notes = append(r.notes, i18n.T("同一网段由多个 ASN 宣告不是异常。"))
	}
	r.text = strings.Join(parts, " · ")
	return r
}

// lookupState says how asking source about one address went. Until when it is
// left alone is known of the source, not of the address.
func (x exit) lookupState(source, status string) string {
	f := model.SourceFact{Source: source, Status: status}
	if status == model.SourceLimited || status == model.SourcePaused {
		if s, ok := x.fact(source); ok {
			f.RetryAt = s.RetryAt
		}
	}
	return sourceState(f)
}

// registryGaps reports what is missing of g: whether an answer is awaited,
// and the lookups that failed.
func (x exit) registryGaps(g *model.Registry) (late bool, bad []string) {
	missing := func(source, status string) {
		switch status {
		case model.SourceOK, "":
		case model.SourcePending:
			late = true
		default:
			bad = append(bad, source+" "+x.lookupState(source, status))
		}
	}
	missing(model.SourceRegistry, g.RDAPStatus)
	missing(model.SourceRIPEstat, g.RoutingStatus)
	// The origins are validated once the routing is known. That there are
	// none to validate the status says, not the list: it is empty too when
	// the source gave no usable one.
	if (g.RoutingStatus == model.SourceOK || g.RoutingStatus == "") && g.RPKIStatus != model.SourceSkipped {
		missing(model.SourceRIPEstat, g.RPKIStatus)
	}
	return late, bad
}

func dateText(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return env.FmtDate(at)
}

// rpkiText is the validation of an origin in a word; status is that of the
// validation, for an origin that got none.
func rpkiText(rpki, status string) string {
	switch rpki {
	case "valid":
		return i18n.T("有效")
	case "invalid_asn", "invalid_length":
		return i18n.T("需复核")
	case "unknown":
		return i18n.T("无授权记录")
	}
	if status == model.SourcePending {
		return i18n.T("检测中…")
	}
	return i18n.T("没有查到")
}

func rpkiDetail(rpki, status string) string {
	switch rpki {
	case "invalid_asn":
		return i18n.T("需复核：授权记录里是别的 ASN")
	case "invalid_length":
		return i18n.T("需复核：网段比授权的更细")
	case "":
		if status != model.SourceOK && status != "" && status != model.SourcePending {
			return rpkiText(rpki, status) + " · " + sourceState(model.SourceFact{Source: model.SourceRIPEstat, Status: status})
		}
	}
	return rpkiText(rpki, status)
}

// ---- 双栈、连接耗时 ----

func (x exit) stacks() row {
	name, what := exitRow(rowStacks)
	f4, ok4 := x.fact(model.SourceCloudflare4)
	f6, ok6 := x.fact(model.SourceCloudflare6)
	switch {
	case !ok4 && !ok6:
		if x.rep.Running {
			return waitingRow(rowStacks, name, what)
		}
		return unknownRow(rowStacks, name, i18n.T("本轮没有检测"))
	case !asked(f4) && !asked(f6):
		if r, off := x.off(rowStacks); off {
			return r
		}
		return unknownRow(rowStacks, name, i18n.T("本轮没有检测"))
	case x.pending(model.SourceCloudflare4) && x.pending(model.SourceCloudflare6):
		return waitingRow(rowStacks, name, what)
	}
	r := row{id: rowStacks, name: name, dot: "gray"}
	var parts []string
	for _, s := range []struct {
		family string
		f      model.SourceFact
	}{{"IPv4", f4}, {"IPv6", f6}} {
		// An address another source saw proves the family as well.
		seen := slices.ContainsFunc(x.rep.Addresses, func(a model.ExitAddress) bool { return family(a.IP) == s.family })
		v := sourceState(s.f)
		if s.f.Status == model.SourceOK {
			v = strings.Join([]string{s.f.IP, millis(s.f.Millis)}, " · ")
		}
		r.detail = append(r.detail, kv{k: s.family, v: v})
		switch {
		case s.f.Status == model.SourceOK || seen:
			r.dot = "green"
			parts = append(parts, i18n.Tf("%s 可用", s.family))
		case s.f.Status == model.SourcePending:
			parts = append(parts, i18n.Tf("%s 检测中…", s.family))
		default:
			parts = append(parts, i18n.Tf("%s 本轮未测到", s.family))
			r.notes = []string{i18n.T("本轮未测到只说明这次没有收到回应，不代表节点不支持。")}
		}
	}
	r.text = strings.Join(parts, " · ")
	return r
}

// timingText is the breakdown of a request. Through a node the parts
// before the first byte cannot be told apart.
func timingText(m *model.Timing) string {
	var parts []string
	if m.ViaNode {
		parts = append(parts, i18n.Tf("建链与握手 %d ms", m.Setup))
	} else {
		parts = append(parts, fmt.Sprintf("TCP %d ms", m.TCP), fmt.Sprintf("TLS %d ms", m.TLS))
	}
	return strings.Join(append(parts, i18n.Tf("首字节 %d ms", m.FirstByte)), " · ")
}

func (x exit) timing() row {
	name, what := exitRow(rowTiming)
	r := row{id: rowTiming, name: name, dot: "green"}
	node := false
	for _, f := range x.main() {
		if f.Status != model.SourceOK || f.Timing == nil {
			continue
		}
		if r.text == "" { // Cloudflare's comes first
			r.text = timingText(f.Timing)
		}
		node = node || f.Timing.ViaNode
		r.detail = append(r.detail, kv{k: f.Source, v: timingText(f.Timing) + " · " + i18n.Tf("共 %d ms", f.Timing.Total)})
	}
	if r.text == "" {
		if x.rep.Running {
			return waitingRow(rowTiming, name, what)
		}
		return unknownRow(rowTiming, name, i18n.T("本轮没有测到"))
	}
	if node {
		r.notes = []string{i18n.T("建链与握手包含连接节点、连接目标和 TLS 握手。")}
	}
	return r
}

// ---- 数据来源 ----

// sourceState says how asking a source went.
func sourceState(f model.SourceFact) string {
	s := ""
	switch f.Status {
	case model.SourcePending:
		return i18n.T("检测中…")
	case model.SourceOK:
		return i18n.T("已返回")
	case model.SourceTimeout:
		s = i18n.T("超时")
	case model.SourceLimited:
		s = i18n.T("限流")
	case model.SourceRefused:
		s = i18n.T("拒绝访问")
	case model.SourceInvalid:
		s = i18n.T("返回的内容无效")
	case model.SourceCanceled:
		s = i18n.T("已停止")
	case model.SourceOff:
		return i18n.T("未启用")
	case model.SourceSkipped:
		return i18n.T("本轮没有检测")
	case model.SourceMismatch:
		s = i18n.T("返回的网段不含所查地址，没有采用")
	case model.SourcePaused:
		s = i18n.T("暂停中")
	default:
		s = i18n.T("连接失败")
	}
	if !f.RetryAt.IsZero() {
		s += i18n.Tf("（%s 后再试）", f.RetryAt.Format("15:04"))
	}
	return s
}

func (x exit) sources() row {
	name, what := exitRow(rowSources)
	r := row{id: rowSources, name: name, dot: "green", detail: x.sourcesDetail(),
		notes: []string{i18n.T("近期成功率只统计本次启动以来最近 20 次请求。")}}
	if x.rep.GeoAt.IsZero() || x.rep.ASNAt.IsZero() {
		r.links = []link{{text: i18n.T("前往设置更新地理数据库"), page: env.Settings, arg: "kernel"}}
	}
	facts := x.main()
	var back, bad []string
	waiting := 0
	for _, f := range facts {
		switch f.Status {
		case model.SourceOK:
			back = append(back, f.Source)
		case model.SourcePending:
			waiting++
		default:
			bad = append(bad, f.Source+" "+sourceState(f))
		}
	}
	// The registries' troubles show here too; an IPv6 not measured or a
	// missing reverse name is an ordinary answer.
	for _, s := range []string{model.SourceRegistry, model.SourceRIPEstat} {
		if f, ok := x.fact(s); ok && asked(f) && f.Status != model.SourceOK && f.Status != model.SourcePending {
			bad = append(bad, s+" "+sourceState(f))
		}
	}
	switch {
	case waiting == len(facts) && waiting > 0:
		w := waitingRow(rowSources, name, what)
		w.detail = r.detail
		return w
	case len(facts) == 0:
		r.dot, r.text, r.hint = "gray", i18n.T("本轮没有访问任何来源"), true
		return r
	case len(bad) == 0 && waiting == 0:
		r.text = i18n.Tf("%s 均已返回", list(back))
		if len(back) == 1 {
			r.text = i18n.Tf("%s 已返回", back[0])
		}
		return r
	}
	parts := bad
	if len(back) > 0 && waiting > 0 {
		parts = append(parts, i18n.Tf("%s 已返回", list(back)))
	}
	if waiting > 0 {
		parts = append(parts, i18n.T("其余检测中…"))
	}
	r.text = strings.Join(parts, " · ")
	switch {
	case len(bad) > 0:
		r.dot = "orange"
	case waiting > 0:
		r.dot = ""
	}
	return r
}

func (x exit) sourcesDetail() []kv {
	var out []kv
	for _, f := range x.rep.Sources {
		var parts []string
		if f.Status != model.SourceOK || f.IP == "" {
			parts = append(parts, sourceState(f))
		}
		if f.IP != "" {
			parts = append(parts, f.IP)
		}
		if f.Detail != "" {
			parts = append(parts, f.Detail)
		}
		if f.Millis > 0 {
			parts = append(parts, millis(f.Millis))
		}
		if f.RecentTotal > 0 && asked(f) {
			parts = append(parts, i18n.Tf("近期 %d / %d 次成功", f.RecentOK, f.RecentTotal))
		}
		out = append(out, kv{k: f.Source, v: strings.Join(parts, " · ")})
	}
	return append(out, kv{k: i18n.T("本地地理库"), v: databaseText(x.rep.GeoAt)}, kv{k: i18n.T("本地 ASN 库"), v: databaseText(x.rep.ASNAt)})
}

func databaseText(at time.Time) string {
	switch {
	case at.IsZero():
		return i18n.T("本地库未安装")
	case time.Since(at) > oldDatabase:
		return i18n.Tf("%s（较旧）", env.FmtDate(at))
	}
	return env.FmtDate(at)
}
