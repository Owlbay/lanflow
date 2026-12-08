// Package rules is the 规则 page (docs/design.md §5.6): custom rules, the
// subscription's rules with hit counts, rule providers, and the add / test
// dialogs (§6.7, §6.8).
package rules

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/colwidth"
	"lanflow/internal/view/env"
	"lanflow/internal/view/rules/ruleform"
)

// ruleKey identifies a runtime rule by type and payload without allocating
// a concatenated string key on lookup.
type ruleKey struct {
	typ     string
	payload string
}

// colsKey keys the cached fitted table columns by language and theme font metrics.
type colsKey struct {
	lang     string
	font     string
	fontSize float32
}

// customFilterCache holds the filtered custom rules for a (customGen, query, lang) tuple.
type customFilterCache struct {
	valid bool
	gen   uint64
	query string
	lang  string
	list  []model.CustomRule
	buf   []model.CustomRule // backing buffer when filtered (never aliases customRules)
}

// Page holds page-local UI state.
type Page struct {
	e *env.Env

	query  string
	search ui.Handle // the search field, focused by ⌘F
	filter int       // 0 全部, 1 自定义, 2 订阅
	sort   ui.SortOrder
	table  ui.ListState
	form   ruleform.Form

	// 测试… dialog
	testOpen bool
	testHost string

	// sub caches which subscription rules match the query, in the order
	// shown; see subRows. stale is set when TopicRules fires; subsStale
	// is set when TopicSubs fires.
	sub            subCache
	stale          *env.Stale
	subsStale      *env.Stale
	rules          []model.Rule
	rulesOK        bool
	rulesGen       uint64
	subGen         uint64
	customHits     map[ruleKey]model.Rule
	customHitsGen  uint64
	customRules    []model.CustomRule
	customOK       bool
	customGen      uint64
	customFiltered customFilterCache
	provs          []model.RuleProvider
	provsOK        bool
	subName        string
	subNameOK      bool
	fittedCols     []ui.TableColumn
	fittedColsKey  colsKey
	// customList is the virtual list of a long custom rule list.
	customList ui.ListState
	// phoneList is the one list of the page on a phone (phone.go).
	phoneList ui.ListState

	mu         sync.Mutex // guards the fields below, written by jobs
	testing    bool
	testResult *model.RuleMatch
	testErr    string
}

// New returns the page.
func New(e *env.Env) *Page {
	p := &Page{
		e:         e,
		sort:      ui.SortOrder{Column: "#"},
		stale:     env.Watch(e.API, app.TopicRules),
		subsStale: env.Watch(e.API, app.TopicSubs),
	}
	p.table.Sort = &p.sort
	// The rows move as hit counts change (sorted by 命中) and when the
	// user sorts by another column: the table stays where it is scrolled
	// rather than follow the rule at its top, which would leave the new
	// first row part hidden under the header.
	p.table.KeepOffset = true
	return p
}

// Hidden releases cached runtime rules and filtered index slices when hidden.
func (p *Page) Hidden() {
	p.rules, p.rulesOK = nil, false
	p.customHits, p.customHitsGen = nil, 0
	p.customRules, p.customOK = nil, false
	p.customFiltered = customFilterCache{}
	p.provs, p.provsOK = nil, false
	p.subName, p.subNameOK = "", false
	p.sub = subCache{}
}

func (p *Page) checkRulesStale() {
	if p.stale == nil || p.stale.Take() {
		p.rulesOK = false
		p.customOK = false
		p.provsOK = false
	}
}

func (p *Page) loadRules() []model.Rule {
	p.checkRulesStale()
	if !p.rulesOK {
		p.rules = p.e.API.Rules()
		p.rulesOK = true
		p.rulesGen++
	}
	return p.rules
}

func (p *Page) loadCustomRules() []model.CustomRule {
	p.checkRulesStale()
	if !p.customOK {
		p.customRules = p.e.API.CustomRules()
		p.customOK = true
		p.customGen++
	}
	return p.customRules
}

func (p *Page) loadRuleProviders() []model.RuleProvider {
	p.checkRulesStale()
	if !p.provsOK {
		p.provs = p.e.API.RuleProviders()
		p.provsOK = true
	}
	return p.provs
}

func (p *Page) loadSubName() string {
	stale := p.subsStale == nil || p.subsStale.Take()
	if !p.subNameOK || stale {
		name := ""
		for _, s := range p.e.API.Subscriptions() {
			if s.Current {
				name = s.Name
			}
		}
		p.subName = name
		p.subNameOK = true
	}
	return p.subName
}

func sameRuleSlice(a, b []model.Rule) bool {
	return len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0])
}

// loadCustomHits builds and caches a lookup map of custom runtime rules keyed
// by ruleKey, rebuilt only when p.rulesGen changes.
func (p *Page) loadCustomHits(rules []model.Rule) map[ruleKey]model.Rule {
	fromCache := p.rulesGen != 0 && sameRuleSlice(rules, p.rules)
	if fromCache && p.customHitsGen == p.rulesGen {
		return p.customHits
	}
	if p.customHits != nil {
		clear(p.customHits)
	}
	for i := range rules {
		if rules[i].Custom {
			if p.customHits == nil {
				p.customHits = make(map[ruleKey]model.Rule)
			}
			p.customHits[ruleKey{typ: rules[i].Type, payload: rules[i].Payload}] = rules[i]
		}
	}
	if fromCache {
		p.customHitsGen = p.rulesGen
	} else {
		p.customHitsGen = 0
	}
	return p.customHits
}

func (p *Page) filteredCustomRules(all []model.CustomRule, lq string) []model.CustomRule {
	lang := i18n.Lang()
	cf := &p.customFiltered
	if cf.valid && p.customGen != 0 && cf.gen == p.customGen && cf.query == lq && cf.lang == lang {
		return cf.list
	}
	if lq == "" {
		cf.list = all
	} else {
		buf := cf.buf[:0]
		for _, r := range all {
			if containsFold(r.Type, lq) || containsFold(r.Payload, lq) || containsFold(r.Target, lq) ||
				containsFold(env.RuleTypeName(r.Type), lq) || containsFold(env.TargetName(r.Target), lq) {
				buf = append(buf, r)
			}
		}
		cf.buf = buf
		cf.list = buf
	}
	cf.valid = p.customGen != 0
	cf.gen = p.customGen
	cf.query = lq
	cf.lang = lang
	return cf.list
}

func (p *Page) tableColumns(c *ui.Context, t *ui.Theme) []ui.TableColumn {
	k := colsKey{lang: i18n.Lang(), font: t.Font, fontSize: t.FontSize}
	if p.fittedCols != nil && p.fittedColsKey == k {
		return p.fittedCols
	}
	p.fittedCols = colwidth.Fit(c, env.I18nColumns(columns))
	p.fittedColsKey = k
	return p.fittedCols
}

var columns = []ui.TableColumn{
	{Title: "#", ID: "#", Width: 44, Align: ui.End, Sortable: true},
	{Title: "类型", ID: "type", Width: 130},
	{Title: "内容", ID: "payload", MinWidth: 160},
	{Title: "策略", ID: "policy", Width: 110},
	{Title: "命中", ID: "hits", Width: 70, Align: ui.End, Sortable: true},
	{Title: "最近命中", ID: "at", Width: 90},
	{Title: "", ID: "action", Width: 72, Fixed: true},
}

// View draws the whole content area including the header.
func (p *Page) View(c *ui.Context) {
	e, t := p.e, c.Theme()
	if q, ok := env.TakeQuery(e.Arg(env.Rules)); ok { // the global search
		p.query = q
	}
	st := e.API.Status()
	running := st.Core == model.CoreRunning
	if env.PhoneUI && e.Phone {
		p.phoneView(c, t, running)
		p.form.View(c, e)
		p.testDialog(c, t)
		return
	}
	ui.Column(c).Fill().Children(func() {
		e.Kit.Header(c, i18n.T("规则"), "", func() { p.tools(c, running) })
		if c.Shortcut(ui.Cmd, ui.KeyF) {
			p.search.Focus(c)
		}
		if !running {
			e.Kit.Empty(c, "rules", i18n.T("内核未启动"), i18n.T("启动内核后这里会显示当前生效的规则及命中次数。"), func() {
				ui.PrimaryButton(c, i18n.T("启动内核")).OnClick(func() { e.Run(e.API.StartCore, "") })
			})
			return
		}
		// No page scrolling (docs/design.md §4): the subscription rules
		// table takes the height left and scrolls inside; a long list
		// of custom rules scrolls in its own box.
		rules := p.loadRules()
		ui.Column(c).Grow(1).Padding(4, 24, 20, 24).Gap(20).Clip().Children(func() {
			if p.filter != 2 {
				p.customSection(c, t, rules)
			}
			if p.filter != 1 {
				p.subSection(c, t, rules)
				p.providers(c, t)
			}
		})
	})
	p.form.View(c, e)
	p.testDialog(c, t)
}

func (p *Page) tools(c *ui.Context, running bool) {
	e := p.e
	ui.SearchField(c.Key("search"), &p.query).Placeholder(i18n.T("搜索规则")).Label(i18n.T("搜索规则")).Width(170).Bind(&p.search)
	ui.Segmented(c.Key("filter"), &p.filter, i18n.T("全部"), i18n.T("自定义"), i18n.T("订阅")).Label(i18n.T("规则来源"))
	ui.Button(c, i18n.T("测试…")).Disabled(!running).Tooltip(i18n.T("输入域名或 IP，查看会命中哪条规则")).OnClick(func() {
		p.testOpen = true
	})
	ui.PrimaryButton(c, "").Children(func() {
		e.Kit.Icon(c, "plus", 13)
		ui.Text(c, i18n.T("添加规则"))
	}).OnClick(func() {
		p.form.Open(model.CustomRule{Target: e.API.Proxies().MainGroup})
	})
}

// lowerQuery is the query as matches compares it.
func (p *Page) lowerQuery() string { return strings.ToLower(strings.TrimSpace(p.query)) }

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func asciiLower(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}

// isUnicodeASCIIFold reports whether s[i:] starts with a non-ASCII rune whose
// unicode.ToLower maps to ASCII (U+0130 'İ' -> 'i' or U+212A 'K' -> 'k').
func isUnicodeASCIIFold(s string, i int) bool {
	b := s[i]
	return (b == 0xC4 && i+1 < len(s) && s[i+1] == 0xB0) ||
		(b == 0xE2 && i+2 < len(s) && s[i+1] == 0x84 && s[i+2] == 0xAA)
}

func hasCase(s string) bool {
	for _, r := range s {
		if unicode.SimpleFold(r) != r {
			return true
		}
	}
	return false
}

// containsFold reports whether strings.ToLower(s) contains lowerQuery, where
// lowerQuery is already lowercased. It runs with zero allocations for ASCII
// queries (including against mixed ASCII/CJK haystacks) and uncased Unicode
// queries, with an exact Unicode fallback for cased non-ASCII queries.
func containsFold(s, lowerQuery string) bool {
	n := len(lowerQuery)
	if n == 0 {
		return true
	}
	if isASCII(lowerQuery) {
		if len(s) < n {
			return false
		}
		c0 := lowerQuery[0]
		c0Upper := c0
		if c0 >= 'a' && c0 <= 'z' {
			c0Upper = c0 - ('a' - 'A')
		}
		limit := len(s) - n
		for i := 0; i <= limit; i++ {
			b := s[i]
			if b == c0 || b == c0Upper {
				match := true
				for j := 1; j < n; j++ {
					bj := s[i+j]
					if asciiLower(bj) != lowerQuery[j] {
						if bj >= 0x80 && isUnicodeASCIIFold(s, i+j) {
							return strings.Contains(strings.ToLower(s), lowerQuery)
						}
						match = false
						break
					}
				}
				if match {
					return true
				}
			} else if b >= 0x80 && isUnicodeASCIIFold(s, i) {
				return strings.Contains(strings.ToLower(s), lowerQuery)
			}
		}
		return false
	}
	if strings.Contains(s, lowerQuery) {
		return true
	}
	if !hasCase(lowerQuery) {
		return false
	}
	return strings.Contains(strings.ToLower(s), lowerQuery)
}

// matches reports whether any of parts contains q, a lowerQuery.
func matches(q string, parts ...string) bool {
	if q == "" {
		return true
	}
	for _, s := range parts {
		if containsFold(s, q) {
			return true
		}
	}
	return false
}

// ---- custom rules ----

// bigCustom is the custom rule count from which they show in a virtual
// list.
const bigCustom = 50

func (p *Page) customSection(c *ui.Context, t *ui.Theme, runtime []model.Rule) {
	all := p.loadCustomRules()
	var hits map[ruleKey]model.Rule
	if len(all) > 0 {
		hits = p.loadCustomHits(runtime)
	}
	lq := p.lowerQuery()
	list := p.filteredCustomRules(all, lq)
	q := strings.TrimSpace(p.query)
	// Alone (自定义 filter) the list takes the whole height; next to the
	// subscription rules it takes what its rows need, up to a share of
	// the page that grows with the window, and scrolls inside.
	only := p.filter == 1
	sec := section(c, t, i18n.T("自定义规则"), i18n.T("优先于订阅规则，修改后自动重新加载配置"), func() {
		if len(list) == 0 {
			msg := i18n.T("还没有自定义规则。可点击「添加规则」，或在连接页选中一条连接后添加。")
			if q != "" {
				msg = i18n.T("没有匹配的自定义规则")
			}
			ui.Text(c, msg).TextColor(t.TextMuted).Padding(10, 12)
			return
		}
		minH := float32(min(len(list), 2) * 40)
		if len(list) > bigCustom {
			// Many rules: a virtual list builds only the rows in view.
			p.customList.Key = func(i int) any { return list[i].ID }
			l := ui.List(c.Key("custom"), &p.customList, len(list), func(i int) {
				p.customRow(c, t, list, i, all, hits, q)
			}).Height(float32(len(list)) * 41).Shrink(1).MinHeight(minH).FillWidth().Label(i18n.T("自定义规则"))
			if only {
				l.Grow(1)
			}
			return
		}
		sc := ui.Scroll(c).Shrink(1).MinHeight(minH).Children(func() {
			ui.Column(c).Dividers(1, t.Border).Children(func() { p.customRows(c, t, list, all, hits, q) })
		})
		if only {
			sc.Grow(1)
		}
	})
	if only {
		sec.Grow(1)
	} else {
		sec.MaxHeightPercent(30)
	}
}

// section is Kit.Section that gives way when the page runs out of
// height: the group box clips and its body scrolls inside, so a long
// list never pushes what follows it out of the window.
func section(c *ui.Context, t *ui.Theme, title, note string, body func()) ui.Element {
	col := ui.Column(c).Gap(6).Shrink(1)
	col.Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Baseline).Padding(0, 4).Shrink(0).Children(func() {
			ui.Text(c, title).FontSize(13).FontWeight(600).SingleLine().Shrink(0)
			if note != "" {
				ui.Text(c, note).FontSize(11).TextColor(t.TextMuted).SingleLine().Shrink(1).Tooltip(note)
			}
		})
		ui.Column(c).Shrink(1).Grow(1).Radius(10).Background(t.Surface).Border(1, t.Border).Clip().Children(body)
	})
	return col
}

// customRows draws the custom rules as rows.
func (p *Page) customRows(c *ui.Context, t *ui.Theme, list, all []model.CustomRule, hits map[ruleKey]model.Rule, q string) {
	for i := range list {
		p.customRow(c, t, list, i, all, hits, q)
	}
}

// customRow draws the custom rule list[i].
func (p *Page) customRow(c *ui.Context, t *ui.Theme, list []model.CustomRule, i int, all []model.CustomRule, hits map[ruleKey]model.Rule, q string) {
	e := p.e
	r := list[i]
	rule := r
	first := i == 0 && len(all) > 0 && all[0].ID == r.ID
	h, hasHit := hits[ruleKey{typ: r.Type, payload: r.Payload}]
	ui.Row(c.Key(r.ID)).Gap(10).MinHeight(40).PaddingX(12).Children(func() {
		e.Kit.Tag(c, env.RuleTypeName(rule.Type), "gray")
		env.Highlight(c, rule.Payload, q, t.Text).Font("monospace").Grow(1).Shrink(1).SingleLine().Tooltip(rule.Payload)
		target := "→ " + env.TargetName(rule.Target)
		ui.Text(c, target).TextColor(t.TextMuted).SingleLine().Shrink(1).MaxWidth(220).Tooltip(target)
		hitText := i18n.T("命中 0")
		if hasHit {
			hitText = i18n.Tn(int(h.HitCount), "命中 %s", env.FmtInt(h.HitCount))
			if h.HitCount > 0 {
				hitText += " · " + env.FmtAgo(h.HitAt)
			}
		}
		ui.Text(c, hitText).FontSize(11).TextColor(t.TextMuted).FontFeatures("tnum").Width(130).TextAlign(ui.End)
		ui.Button(c, "⋯").Label(i18n.T("规则操作")).Tooltip(i18n.T("更多")).PopoverMenuButton(func(m *ui.Menu) {
			if m.Item(i18n.T("编辑…")).Chosen() {
				p.form.Open(rule)
			}
			if m.Item(i18n.T("上移")).Disabled(first).Chosen() {
				e.Run(func() error { return e.API.MoveCustomRule(rule.ID, -1) }, "")
			}
			m.Separator()
			if m.Item(i18n.T("删除…")).Danger().Chosen() {
				e.Confirm(i18n.Tf("删除规则「%s」？", ruleform.Describe(rule)), i18n.T("删除后会重新生成配置并让内核重新加载。"), i18n.T("删除"), true, func() {
					e.Run(func() error { return e.API.DeleteCustomRule(rule.ID) }, i18n.T("规则已删除"))
				})
			}
		}, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd})
	})
}

// ---- subscription rules ----

// subCache is which subscription rules match the query, as positions in
// Rules(), for the rules, query and order it was made for. The hit counts
// change every refresh without changing which rules there are, so the
// table reads its rows fresh from Rules() at those positions; the order
// by hits is sorted again only when the counts did change.
type subCache struct {
	n            int    // len(Rules())
	sig          uint64 // of the rules' identities (rulesSig)
	query        string // lowerQuery
	lang         string // TargetName translates 直连 / 拒绝
	total        int    // subscription rules
	match        []int  // matching positions, in the order of Rules()
	indexOrdered bool   // match positions have strictly increasing Rule.Index
	sort         ui.SortOrder
	hits         uint64 // hitsSig the order by hits was made for
	hitsGen      uint64 // rulesGen for which hits was computed
	pos          []int  // match in the order shown
	// scratch slices reused across partitioned hit sorts
	nonZero []int
	zero    []int
}

const (
	fnvOffset64 = 14695981039346656037
	fnvPrime64  = 1099511628211
)

func fnvWriteString(h uint64, s string) uint64 {
	for i := 0; i < len(s); i++ {
		h = (h ^ uint64(s[i])) * fnvPrime64
	}
	return h * fnvPrime64
}

// rulesSig fingerprints which rules there are (not their hit counts).
func rulesSig(rules []model.Rule) uint64 {
	h := uint64(fnvOffset64)
	for i := range rules {
		r := &rules[i]
		h = (h ^ uint64(r.Index)) * fnvPrime64
		if r.Custom {
			h = (h ^ 1) * fnvPrime64
		} else {
			h *= fnvPrime64
		}
		h = fnvWriteString(h, r.Type)
		h = fnvWriteString(h, r.Payload)
		h = fnvWriteString(h, r.Proxy)
	}
	return h
}

// hitsSig folds the hit counts of the rules at pos: it tells when the order by
// hits may have changed.
func hitsSig(rules []model.Rule, pos []int) uint64 {
	h := uint64(fnvOffset64)
	for _, at := range pos {
		h = (h ^ uint64(rules[at].HitCount)) * fnvPrime64
	}
	return h
}

// subRows returns the positions in rules of the subscription rules shown,
// in order, and how many subscription rules there are. The slice is the
// cache's own: it is valid until the next call.
func (p *Page) subRows(rules []model.Rule) (pos []int, total int) {
	sc := &p.sub
	lq := p.lowerQuery()
	lang := i18n.Lang()
	fromCache := p.rulesGen != 0 && sameRuleSlice(rules, p.rules)

	// Which rules there are changes with TopicRules only (p.stale), so
	// the fingerprint over every rule's strings is not taken per build.
	sig := sc.sig
	if sc.match == nil || sc.n != len(rules) || p.subGen != p.rulesGen {
		sig = rulesSig(rules)
		p.subGen = p.rulesGen
	}
	fresh := false
	if sc.match == nil || sc.n != len(rules) || sc.sig != sig || sc.query != lq || sc.lang != lang {
		match := sc.match[:0]
		if match == nil {
			match = []int{}
		}
		*sc = subCache{
			n:            len(rules),
			sig:          sig,
			query:        lq,
			lang:         lang,
			match:        match,
			indexOrdered: true,
			pos:          sc.pos[:0],
			nonZero:      sc.nonZero[:0],
			zero:         sc.zero[:0],
		}
		prevIdx := 0
		for i := range rules {
			r := &rules[i]
			if r.Custom {
				continue
			}
			sc.total++
			if lq == "" || containsFold(r.Type, lq) || containsFold(r.Payload, lq) ||
				containsFold(r.Proxy, lq) || containsFold(env.TargetName(r.Proxy), lq) {
				if len(sc.match) > 0 && r.Index <= prevIdx {
					sc.indexOrdered = false
				}
				prevIdx = r.Index
				sc.match = append(sc.match, i)
			}
		}
		fresh = true
	}
	hits := sc.hits
	if p.sort.Column == "hits" {
		if !fromCache || sc.hitsGen != p.rulesGen {
			hits = hitsSig(rules, sc.match)
			if fromCache {
				sc.hitsGen = p.rulesGen
			} else {
				sc.hitsGen = 0
			}
		}
	}
	if fresh || sc.sort != p.sort || (p.sort.Column == "hits" && sc.hits != hits) {
		sc.sort = p.sort
		if p.sort.Column == "hits" {
			sc.hits = hits
		}
		p.sortSubRows(rules, sc)
	}
	return sc.pos, sc.total
}

func (p *Page) sortSubRows(rules []model.Rule, sc *subCache) {
	n := len(sc.match)
	if cap(sc.pos) < n {
		sc.pos = make([]int, n)
	} else {
		sc.pos = sc.pos[:n]
	}
	if n == 0 {
		return
	}
	// Fast-path: sort by "#" when match is already in strictly ascending Index order.
	if p.sort.Column == "#" && sc.indexOrdered {
		if !p.sort.Descending {
			copy(sc.pos, sc.match)
		} else {
			for i, idx := range sc.match {
				sc.pos[n-1-i] = idx
			}
		}
		return
	}
	// Fast-path: sort by "hits" — partition into nonZero (HitCount > 0) and
	// zero (HitCount == 0). Only nonZero needs sorting, reducing O(N log N)
	// to O(N + K log K) where K << N on large rule sets.
	if p.sort.Column == "hits" && sc.indexOrdered {
		nonZero := sc.nonZero[:0]
		zero := sc.zero[:0]
		hasNeg := false
		for _, idx := range sc.match {
			hc := rules[idx].HitCount
			if hc > 0 {
				nonZero = append(nonZero, idx)
			} else if hc == 0 {
				zero = append(zero, idx)
			} else {
				hasNeg = true
				break
			}
		}
		if !hasNeg {
			sc.nonZero = nonZero
			sc.zero = zero
			desc := p.sort.Descending
			if len(nonZero) > 1 {
				slices.SortStableFunc(nonZero, func(ia, ib int) int {
					a, b := &rules[ia], &rules[ib]
					if desc {
						a, b = b, a
					}
					if c := cmp.Compare(a.HitCount, b.HitCount); c != 0 {
						return c
					}
					return cmp.Compare(a.Index, b.Index)
				})
			}
			if desc {
				// Descending: nonZero first (HitCount desc, Index desc), then zero reversed (Index desc).
				copy(sc.pos, nonZero)
				off := len(nonZero)
				zn := len(zero)
				for i, idx := range zero {
					sc.pos[off+zn-1-i] = idx
				}
			} else {
				// Ascending: zero first (already Index asc), then nonZero (HitCount asc, Index asc).
				copy(sc.pos, zero)
				copy(sc.pos[len(zero):], nonZero)
			}
			return
		}
	}
	// General fallback for unsorted/duplicate Index, negative HitCount, or other columns.
	copy(sc.pos, sc.match)
	s := p.sort
	slices.SortStableFunc(sc.pos, func(ia, ib int) int {
		return ruleCmp(&rules[ia], &rules[ib], s)
	})
}

func (p *Page) subSection(c *ui.Context, t *ui.Theme, rules []model.Rule) {
	rows, total := p.subRows(rules)
	at := func(i int) model.Rule { return rules[rows[i]] }
	subName := p.loadSubName()
	note := i18n.Tf("共 %d 条", total)
	if subName != "" {
		note = subName + " · " + note
	}
	q := strings.TrimSpace(p.query)
	ui.Column(c).Gap(8).Grow(1).Basis(0).MinHeight(200).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Baseline).Children(func() {
			ui.Text(c, i18n.T("订阅规则")).Bold()
			ui.Text(c, "· "+note).FontSize(11).TextColor(t.TextMuted)
		})
		if len(rows) == 0 {
			msg := i18n.T("订阅中没有规则")
			if q != "" {
				msg = i18n.Tf("没有匹配“%s”的规则", q)
			}
			ui.Text(c, msg).TextColor(t.TextMuted).Padding(16).TextAlign(ui.Center)
		} else {
			p.table.Key = func(i int) any { return at(i).Index }
			p.table.Label = func(i int) string { return at(i).Type + " " + at(i).Payload }
			ui.Table(c.Key("table"), &p.table, p.tableColumns(c, t), len(rows), func(row, col int) {
				p.cell(c, t, at(row), col, q)
			}).FillWidth().Grow(1).Radius(8).Border(1, t.Border).Label(i18n.T("订阅规则"))
		}
		ui.Text(c, i18n.T("命中次数自本次内核启动起统计。「停用」只在本次运行有效，重新加载配置后恢复；要长期修改，请使用自定义规则或覆写。")).
			FontSize(11).TextColor(t.TextMuted)
	})
}

func (p *Page) cell(c *ui.Context, t *ui.Theme, r model.Rule, col int, q string) {
	e := p.e
	muted := t.TextMuted
	fade := func(el ui.Element) ui.Element {
		if r.Disabled {
			el.Opacity(0.5)
		}
		return el
	}
	switch columns[col].ID {
	case "#":
		fade(ui.Text(c, fmt.Sprint(r.Index+1)).TextColor(muted).FontFeatures("tnum"))
	case "type":
		fade(env.Highlight(c, r.Type, q, muted).SingleLine().Tooltip(r.Type))
	case "payload":
		ui.Row(c).Gap(6).Children(func() {
			if r.Payload == "" {
				fade(ui.Text(c, "—").TextColor(muted))
			} else {
				fade(env.Highlight(c, r.Payload, q, t.Text).Font("monospace").SingleLine().Shrink(1).Tooltip(r.Payload))
			}
			if r.Size > 0 {
				fade(ui.Text(c, i18n.Tn(r.Size, "%s 条", env.FmtInt(int64(r.Size)))).FontSize(11).TextColor(muted).FontFeatures("tnum").SingleLine().Shrink(0))
			}
			if r.Disabled {
				ui.Box(c).Shrink(0).Children(func() { e.Kit.Tag(c, i18n.T("已临时停用"), "orange") })
			}
		})
	case "policy":
		fade(env.Highlight(c, env.TargetName(r.Proxy), q, t.Text).SingleLine().Tooltip(env.TargetName(r.Proxy)))
	case "hits":
		if r.HitCount == 0 {
			fade(ui.Text(c, "0").TextColor(muted).FontFeatures("tnum"))
		} else {
			fade(ui.Text(c, env.FmtInt(r.HitCount)).FontFeatures("tnum"))
		}
	case "at":
		at := "—"
		if r.HitCount > 0 {
			at = env.FmtAgo(r.HitAt)
		}
		fade(ui.Text(c, at).TextColor(muted).SingleLine())
	case "action":
		label := i18n.T("停用")
		if r.Disabled {
			label = i18n.T("恢复")
		}
		idx, dis := r.Index, !r.Disabled
		ui.Button(c, label).FontSize(12).Padding(2, 8).Tooltip(i18n.T("仅本次运行有效，重新加载配置后恢复")).OnClick(func() {
			e.Run(func() error { return e.API.SetRuleDisabled(idx, dis) }, "")
		})
	}
}

// ruleCmp orders rules by s: by hits or by position.
func ruleCmp(a, b *model.Rule, s ui.SortOrder) int {
	if s.Descending {
		a, b = b, a
	}
	if s.Column == "hits" {
		if c := cmp.Compare(a.HitCount, b.HitCount); c != 0 {
			return c
		}
	}
	return cmp.Compare(a.Index, b.Index)
}

// ruleLess orders rules by s: by hits or by position.
func ruleLess(a, b *model.Rule, s ui.SortOrder) bool {
	return ruleCmp(a, b, s) < 0
}

// ---- rule providers ----

func (p *Page) providers(c *ui.Context, t *ui.Theme) {
	provs := p.loadRuleProviders()
	if len(provs) == 0 {
		return
	}
	// A long list of rule sets scrolls in its own box, up to a share of
	// the height, rather than squeezing the subscription rules above.
	section(c, t, i18n.T("规则集"), i18n.T("订阅引用的 rule-providers，可单独更新"), func() {
		ui.Scroll(c.Key("providers")).Shrink(1).MinHeight(float32(min(len(provs), 2) * 42)).Children(func() {
			ui.Column(c).Dividers(1, t.Border).Children(func() { p.providerRows(c, t, provs) })
		})
	}).MaxHeightPercent(24)
}

// providerRows draws the rule sets, one row each.
func (p *Page) providerRows(c *ui.Context, t *ui.Theme, provs []model.RuleProvider) {
	e := p.e
	{
		for _, pr := range provs {
			pr := pr
			desc := i18n.Tn(pr.Count, "%s · %s 条 · 更新于 %s", behaviorName(pr.Behavior), env.FmtInt(int64(pr.Count)), env.FmtAgo(pr.UpdatedAt))
			e.Kit.Row(c, pr.Name, desc, func() {
				if pr.Updating {
					ui.Row(c).Gap(6).Children(func() {
						ui.Spinner(c)
						ui.Text(c, i18n.T("更新中…")).TextColor(t.TextMuted)
					})
					return
				}
				ui.Button(c, i18n.T("更新")).Disabled(pr.VehicleType != "HTTP").OnClick(func() {
					e.Run(func() error { return e.API.UpdateRuleProvider(pr.Name) }, i18n.Tf("规则集「%s」已更新", pr.Name))
				})
			})
		}
	}
}

func behaviorName(b string) string {
	switch b {
	case "domain":
		return i18n.T("域名")
	case "ipcidr":
		return i18n.T("IP 段")
	case "classical":
		return i18n.T("经典")
	}
	return b
}

// ---- 测试规则 (§6.8) ----

func (p *Page) testDialog(c *ui.Context, t *ui.Theme) {
	if !p.testOpen {
		return
	}
	p.mu.Lock()
	res, errText, testing := p.testResult, p.testErr, p.testing
	p.mu.Unlock()
	ui.Modal(c, &p.testOpen, func() {
		ui.Column(c.Key("test")).Width(520).MaxWidthPercent(90).Gap(12).Children(func() {
			ui.Text(c, i18n.T("测试规则")).FontSize(15).Bold()
			ui.Row(c).Gap(8).Children(func() {
				in := ui.TextInput(c.Key("host"), &p.testHost).Placeholder(i18n.T("域名或 IP，例如 www.google.com")).Font("monospace").Grow(1).AutoFocus().Label(i18n.T("域名或 IP"))
				if in.Submitted() {
					p.runTest()
				}
				label := i18n.T("测试")
				if testing {
					label = i18n.T("测试中…")
				}
				ui.PrimaryButton(c, label).Disabled(testing || strings.TrimSpace(p.testHost) == "").OnClick(p.runTest)
			})
			switch {
			case errText != "":
				ui.Text(c, errText).FontSize(12).TextColor(t.Danger)
			case res != nil:
				p.testResultView(c, t, *res)
			}
			ui.Text(c, i18n.T("测试会经内核实际访问一次该地址，再读取命中的规则。")).FontSize(11).TextColor(t.TextMuted)
			ui.Row(c).Justify(ui.End).Children(func() {
				if ui.Button(c, i18n.T("关闭")).Clicked() {
					p.testOpen = false
				}
			})
		})
	})
}

func (p *Page) testResultView(c *ui.Context, t *ui.Theme, r model.RuleMatch) {
	e := p.e
	ui.Column(c).Gap(6).Padding(12).Radius(8).Background(t.Surface).Border(1, t.Border).Selectable().Children(func() {
		if r.RuleIndex < 0 && r.Rule == "" {
			ui.Text(c, i18n.Tf("%s 未命中任何规则", r.Host)).Bold()
			ui.Text(c, i18n.T("内核没有报告命中的规则，可能是该地址无法访问。")).FontSize(12).TextColor(t.TextMuted)
			return
		}
		src := i18n.T("订阅")
		if r.Custom {
			src = i18n.T("自定义")
		}
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, r.Host).Bold().Font("monospace").SingleLine().Shrink(1).Tooltip(r.Host)
			ui.Text(c, i18n.T("命中")).TextColor(t.TextMuted).SingleLine().Shrink(0)
			ui.Box(c).Shrink(0).Children(func() { e.Kit.Tag(c, src, "gray") })
			if r.RuleIndex >= 0 {
				ui.Text(c, i18n.Tf("规则 #%d", r.RuleIndex+1)).FontFeatures("tnum").SingleLine().Shrink(0)
			}
		})
		ui.Text(c, r.Rule).Font("monospace").FontSize(12)
		chain := []string{env.TargetName(r.Policy)}
		for i, hop := range r.Chain {
			if i == 0 && hop == r.Policy {
				continue
			}
			chain = append(chain, env.TargetName(hop))
		}
		ui.Text(c, i18n.Tf("走向 %s", strings.Join(chain, " › "))).FontSize(12)
	})
}

func (p *Page) runTest() {
	e := p.e
	host := strings.TrimSpace(p.testHost)
	p.mu.Lock()
	if host == "" || p.testing {
		p.mu.Unlock()
		return
	}
	p.testing, p.testErr, p.testResult = true, "", nil
	p.mu.Unlock()
	e.Run(func() error {
		res, err := e.API.TestRule(host)
		p.mu.Lock()
		defer p.mu.Unlock()
		p.testing = false
		if err != nil {
			p.testErr = err.Error()
		} else {
			p.testResult = &res
		}
		return nil
	}, "")
}

// ---- helpers ----

// Topics are the service topics this page's view reads; the shell
// rebuilds it only for these (and its own).
func (p *Page) Topics() []app.Topic {
	return []app.Topic{app.TopicStatus, app.TopicRules, app.TopicProxies, app.TopicSubs}
}
