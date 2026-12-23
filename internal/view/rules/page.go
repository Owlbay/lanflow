// Package rules is the 规则 page (docs/design.md §5.6): custom rules, the
// subscription's rules with hit counts, rule providers, and the add / test
// dialogs (§6.7, §6.8).
package rules

import (
	"cmp"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/colwidth"
	"lanflow/internal/view/env"
	"lanflow/internal/view/rules/ruleform"
)

// jumpHighlightDuration is how long a jumped-to rule stays highlighted.
const jumpHighlightDuration = 2 * time.Second

// While the page is shown and the core runs, the hit counts are fetched
// every refreshEvery (env.API.RefreshRules); a list read as empty is read
// again after emptyRetry.
const (
	refreshEvery = 10 * time.Second
	emptyRetry   = 3 * time.Second
)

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

	query        string
	search       ui.Handle // the search field, focused by ⌘F
	filter       int       // 0 全部, 1 自定义, 2 订阅
	onlyHit      bool      // quick filter: subscription rules with HitCount > 0
	onlyDisabled bool      // quick filter: temporarily disabled subscription rules
	sort         ui.SortOrder
	table        ui.ListState
	selectedRow  int // row index chosen in the subscription rules table (-1 = none)
	form         ruleform.Form

	// Jump highlight from the test dialog ("规则 #N").
	highlightRuleIndex int
	highlightCustomID  string
	highlightUntil     time.Time
	pendingPhoneJump   int
	pendingCustomJump  string // ID of the row to scroll to in a short custom list

	// 测试… dialog
	testOpen bool
	testHost string
	testSig  uint64 // sig when the test began, 0 = no list was read yet

	// sub caches which subscription rules match the query, in the order
	// shown; see subRows. stale is set when TopicRules fires, hitsStale
	// when TopicRuleHits does (only Rules() changed: it is read again in
	// the background, see rereadRules), subsStale when TopicSubs does.
	sub              subCache
	stale            *env.Stale
	hitsStale        *env.Stale
	subsStale        *env.Stale
	rules            []model.Rule
	rulesOK          bool
	rulesEmpty       bool   // the last read was empty: read again soon
	rereadDue        bool   // read the rules again in the background
	rereading        bool   // such a read is on its way
	readSeq          uint64 // tells a background read that its result is out of date
	rulesGen         uint64
	sig              uint64    // rulesSig(rules), kept while hidden
	refreshAt        time.Time // when to fetch the hit counts next, zero = now
	refreshing       atomic.Bool
	subGen           uint64
	disabledCount    int
	disabledCountGen uint64
	customHits       map[string]model.Rule // by CustomID
	customHitsGen    uint64
	customRules      []model.CustomRule
	customOK         bool
	customGen        uint64
	customFiltered   customFilterCache
	provs            []model.RuleProvider
	provsOK          bool
	subName          string
	subNameOK        bool
	fittedCols       []ui.TableColumn
	fittedColsKey    colsKey
	// customList is the virtual list of a long custom rule list.
	customList ui.ListState
	// phoneList is the one list of the page on a phone (phone.go).
	phoneList ui.ListState

	mu         sync.Mutex // guards the fields below, written by jobs
	testing    bool
	testResult *model.RuleMatch
	testErr    string
	testStale  bool // the result was dropped: the rules changed since
}

// New returns the page.
func New(e *env.Env) *Page {
	p := &Page{
		e:                  e,
		sort:               ui.SortOrder{Column: "#"},
		selectedRow:        -1,
		highlightRuleIndex: -1,
		pendingPhoneJump:   -1,
		stale:              env.Watch(e.API, app.TopicRules),
		hitsStale:          env.Watch(e.API, app.TopicRuleHits),
		subsStale:          env.Watch(e.API, app.TopicSubs),
	}
	p.table.Sort = &p.sort
	p.table.Selected = &p.selectedRow
	// The rows move as hit counts change (sorted by 命中) and when the
	// user sorts by another column: the table stays where it is scrolled
	// rather than follow the rule at its top, which would leave the new
	// first row part hidden under the header.
	p.table.KeepOffset = true
	return p
}

// Hidden releases cached runtime rules and filtered index slices when hidden.
// The hit counts are fetched again as soon as the page shows.
func (p *Page) Hidden() {
	p.forgetRules()
	p.disabledCount, p.disabledCountGen = 0, 0
	p.customHits, p.customHitsGen = nil, 0
	p.customRules, p.customOK = nil, false
	p.customFiltered = customFilterCache{}
	p.provs, p.provsOK = nil, false
	p.subName, p.subNameOK = "", false
	p.sub = subCache{}
	p.highlightRuleIndex, p.highlightCustomID, p.highlightUntil = -1, "", time.Time{}
	p.pendingPhoneJump, p.pendingCustomJump = -1, ""
}

// forgetRules drops the runtime rules, for a page that is hidden or a core
// that stopped; the next liveRules reads and fetches them at once.
func (p *Page) forgetRules() {
	p.rules, p.rulesOK, p.rulesEmpty, p.rereadDue = nil, false, false, false
	p.readSeq++
	p.refreshAt = time.Time{}
}

func (p *Page) checkRulesStale() {
	if p.hitsStale != nil && p.hitsStale.Take() {
		p.rereadDue = true
	}
	if p.stale == nil || p.stale.Take() {
		p.rulesOK = false
		p.customOK = false
		p.provsOK = false
	}
}

// loadRules returns the runtime rules, read here and now when the page has
// none yet or TopicRules fired.
func (p *Page) loadRules() []model.Rule {
	p.checkRulesStale()
	if !p.rulesOK {
		p.rulesOK, p.rereadDue = true, false
		p.readSeq++
		p.setRules(p.e.API.Rules())
	}
	return p.rules
}

// setRules takes over a list that was read. A running core has rules: an
// empty list is a read that failed or came before the first fetch. The last
// list stays until liveRules has it read again.
func (p *Page) setRules(rules []model.Rule) {
	p.rulesEmpty = len(rules) == 0
	if p.rulesEmpty && len(p.rules) > 0 {
		return
	}
	p.rules = rules
	p.rulesGen++
	if !p.rulesEmpty {
		p.sig = rulesSig(rules)
	}
}

// liveRules is loadRules for the page on screen: it keeps the hit counts
// coming while the view is built. The frame it asks for also moves the
// relative times on (「刚刚」, 「1 分钟前」), which on a phone nothing else
// would. No frame is built while the page or the window is out of sight, so
// the fetches stop with it.
func (p *Page) liveRules(c *ui.Context) []model.Rule {
	now := c.Now()
	if !now.Before(p.refreshAt) {
		p.refreshAt = now.Add(refreshEvery)
		if p.rulesEmpty && !p.rereading {
			p.rereadDue = true
		}
		p.fetchHits()
	}
	p.loadRules()
	p.rereadRules()
	if p.rulesEmpty && p.refreshAt.Sub(now) > emptyRetry {
		p.refreshAt = now.Add(emptyRetry)
	}
	c.After(p.refreshAt.Sub(now))
	return p.rules
}

// rereadRules reads the rules again, when that is due, off the UI thread:
// the page does so on its own again and again, and in a window of its own
// process each read waits for the service, up to a timeout when it does not
// answer. The last list shows meanwhile. A result that comes after a newer
// read, or after the page was left, is dropped.
func (p *Page) rereadRules() {
	if !p.rereadDue || p.rereading {
		return
	}
	p.rereadDue, p.rereading = false, true
	api, seq, retry := p.e.API, p.readSeq, p.rulesEmpty
	var rules []model.Rule
	p.e.Then(func() error {
		rules = api.Rules()
		if retry && len(rules) > 0 {
			// What the page read beside the empty list may have failed
			// with it. Reading it here fills the window's cache, so that
			// the UI thread need not wait for it below.
			api.CustomRules()
			api.RuleProviders()
			api.Subscriptions()
		}
		return nil
	}, func(error) {
		p.rereading = false
		if seq != p.readSeq {
			return
		}
		p.setRules(rules)
		if retry && !p.rulesEmpty {
			p.customOK, p.provsOK, p.subNameOK = false, false, false
		}
	})
}

// fetchHits asks the service for the hit counts, off the UI thread: in a
// window of its own process it is a call to the service. What changed comes
// back as TopicRuleHits or TopicRules.
func (p *Page) fetchHits() {
	if !p.refreshing.CompareAndSwap(false, true) {
		return
	}
	p.e.Run(func() error {
		defer p.refreshing.Store(false)
		p.e.API.RefreshRules()
		return nil
	}, "")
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

// loadCustomHits builds and caches a lookup map of the runtime rules made from
// custom rules, keyed by CustomID, rebuilt only when p.rulesGen changes.
func (p *Page) loadCustomHits(rules []model.Rule) map[string]model.Rule {
	fromCache := p.rulesGen != 0 && sameRuleSlice(rules, p.rules)
	if fromCache && p.customHitsGen == p.rulesGen {
		return p.customHits
	}
	if p.customHits != nil {
		clear(p.customHits)
	}
	for i := range rules {
		if id := rules[i].CustomID; id != "" {
			if p.customHits == nil {
				p.customHits = make(map[string]model.Rule)
			}
			p.customHits[id] = rules[i]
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
			if containsFold(r.Type, lq) || containsFold(env.RuleTypeLabel(r.Type), lq) || containsFold(r.Payload, lq) || containsFold(r.Target, lq) ||
				containsFold(env.RuleTypeName(r.Type), lq) || containsFold(env.TargetName(r.Target), lq) ||
				containsFold(app.CoreRulePayload(r), lq) { // as the statistics show it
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

// smallActions is the height of an env.Actions with a small button (12 pt)
// in a table row or a title row: by itself it is as high as a toolbar's
// full-size button and would make the row higher.
const smallActions = 20

var columns = []ui.TableColumn{
	{Title: "#", ID: "#", Width: 44, Align: ui.End, Sortable: true},
	{Title: "类型", ID: "type", Width: 130},
	{Title: "内容", ID: "payload", MinWidth: 160},
	{Title: "策略", ID: "policy", Width: 110},
	{Title: "命中", ID: "hits", Width: 70, Align: ui.End, Sortable: true},
	{Title: "最近命中", ID: "at", Width: 90},
	{Title: "", ID: "action", Width: 84, Align: ui.End, Fixed: true},
}

// View draws the whole content area including the header.
func (p *Page) View(c *ui.Context) {
	e, t := p.e, c.Theme()
	st := e.API.Status()
	running := st.Core == model.CoreRunning
	if a := e.Arg(env.Rules); a != "" {
		if a == "test" {
			if running {
				p.testOpen = true
			}
		} else if q, ok := env.TakeQuery(a); ok { // the global search, the statistics
			// The rule asked for must not be hidden by a filter left on.
			p.query, p.filter, p.onlyHit, p.onlyDisabled = q, 0, false, false
		}
	}
	if !running {
		p.forgetRules()
	}
	if env.PhoneUI && e.Phone {
		p.phoneView(c, t, running)
		p.form.View(c, e)
		p.testDialog(c, t)
		return
	}
	ui.Column(c).Fill().Children(func() {
		e.Kit.Header(c, i18n.T("规则|页"), "", func() { p.tools(c, running) })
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
		rules := p.liveRules(c)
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
	ui.Segmented(c.Key("filter"), &p.filter, i18n.T("全部"), i18n.T("自定义"), i18n.T("订阅")).Label(i18n.T("规则来源")).MarginStart(6)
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

// ---- custom rules ----

// bigCustom is the custom rule count from which they show in a virtual
// list.
const bigCustom = 50

func (p *Page) customSection(c *ui.Context, t *ui.Theme, runtime []model.Rule) {
	all := p.loadCustomRules()
	var hits map[string]model.Rule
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
	sec := section(c, t, i18n.T("自定义规则"), i18n.T("优先于订阅规则，修改后自动重新加载配置"), nil, func() {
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
func section(c *ui.Context, t *ui.Theme, title, note string, right func(), body func()) ui.Element {
	col := ui.Column(c).Gap(6).Shrink(1)
	col.Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(0, 4).Shrink(0).Children(func() {
			ui.Text(c, title).FontSize(13).FontWeight(600).SingleLine().Shrink(0)
			if note != "" {
				ui.Text(c, note).FontSize(11).TextColor(t.TextMuted).SingleLine().Shrink(1).Tooltip(note)
			}
			if right != nil {
				ui.Spacer(c)
				right()
			}
		})
		ui.Column(c).Shrink(1).Grow(1).Radius(10).Background(t.Surface).Border(1, t.Border).Clip().Children(body)
	})
	return col
}

// customRuleBounds reports whether rule is the first or last entry in all
// (accurate even when list is filtered by p.query).
func customRuleBounds(rule model.CustomRule, all []model.CustomRule) (first, last bool) {
	if len(all) == 0 {
		return true, true
	}
	return all[0].ID == rule.ID, all[len(all)-1].ID == rule.ID
}

// customRows draws the custom rules as rows.
func (p *Page) customRows(c *ui.Context, t *ui.Theme, list, all []model.CustomRule, hits map[string]model.Rule, q string) {
	for i := range list {
		p.customRow(c, t, list, i, all, hits, q)
	}
}

// customRow draws the custom rule list[i].
func (p *Page) customRow(c *ui.Context, t *ui.Theme, list []model.CustomRule, i int, all []model.CustomRule, hits map[string]model.Rule, q string) {
	e := p.e
	r := list[i]
	rule := r
	first, last := customRuleBounds(rule, all)
	h, hasHit := hits[r.ID]
	row := ui.Row(c.Key(r.ID)).Gap(10).MinHeight(40).PaddingX(12)
	if p.isCustomHighlighted(rule.ID) {
		row.Background(t.Accent.Alpha(0.12))
	}
	if p.pendingCustomJump != "" && p.pendingCustomJump == rule.ID {
		p.pendingCustomJump = ""
		row.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollCenter})
	}
	row.Children(func() {
		fade := func(el ui.Element) ui.Element {
			if h.Disabled {
				el.Opacity(0.5)
			}
			return el
		}
		fade(ui.Box(c).Shrink(0)).Children(func() { e.Kit.Tag(c, env.RuleTypeName(rule.Type), "gray") })
		fade(env.Highlight(c, rule.Payload, q, t.Text)).Font("monospace").Grow(1).Shrink(1).SingleLine().Tooltip(rule.Payload)
		if h.Disabled {
			ui.Box(c).Shrink(0).Children(func() { e.Kit.Tag(c, i18n.T("已临时停用"), "orange") })
		}
		target := "→ " + env.TargetName(rule.Target)
		fade(ui.Text(c, target)).TextColor(t.TextMuted).SingleLine().Shrink(1).MaxWidth(220).Tooltip(target)
		hitText := i18n.T("命中 0")
		if hasHit {
			hitText = i18n.Tn(int(h.HitCount), "命中 %s", env.FmtInt(h.HitCount))
			if h.HitCount > 0 {
				hitText += " · " + env.FmtAgo(h.HitAt)
			}
		}
		fade(ui.Text(c, hitText)).FontSize(11).TextColor(t.TextMuted).FontFeatures("tnum").Width(130).TextAlign(ui.End)
		env.Actions(c, func() {
			ui.Button(c, "").Label(i18n.T("规则操作")).Tooltip(i18n.T("更多")).Children(func() { e.Kit.Icon(c, "more", 14) }).PopoverMenuButton(func(m *ui.Menu) {
				if m.Item(i18n.T("编辑…")).Chosen() {
					p.form.Open(rule)
				}
				p.restoreItem(m, h)
				if m.Item(i18n.T("上移")).Disabled(first).Chosen() {
					e.Run(func() error { return e.API.MoveCustomRule(rule.ID, -1) }, "")
				}
				if m.Item(i18n.T("下移")).Disabled(last).Chosen() {
					e.Run(func() error { return e.API.MoveCustomRule(rule.ID, +1) }, "")
				}
				m.Separator()
				if m.Item(i18n.T("删除…")).Danger().Chosen() {
					e.Confirm(i18n.Tf("删除规则「%s」？", ruleform.Describe(rule)), i18n.T("删除后会重新生成配置并让内核重新加载。"), i18n.T("删除"), true, func() {
						e.Run(func() error { return e.API.DeleteCustomRule(rule.ID) }, i18n.T("规则已删除"))
					})
				}
			}, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd})
		})
	})
}

// restoreItem is the menu item that turns on a custom rule again which the
// AI assistant or the command line disabled; the page itself does not disable
// custom rules.
func (p *Page) restoreItem(m *ui.Menu, r model.Rule) {
	if r.Disabled && m.Item(i18n.T("恢复")).Chosen() {
		p.e.Run(func() error { return p.e.API.SetRuleDisabled(r.Index, false) }, "")
	}
}

// ---- subscription rules ----

// subCache is which subscription rules match the query and quick filters, as
// positions in Rules(), for the rules, query, filters and order it was made
// for. The hit counts change every refresh without changing which rules there
// are, so the table reads its rows fresh from Rules() at those positions; the
// order by hits is sorted again only when the counts did change.
type subCache struct {
	n            int    // len(Rules())
	sig          uint64 // of the rules' identities (rulesSig)
	query        string // lowerQuery
	lang         string // TargetName translates 直连 / 拒绝
	onlyHit      bool   // filter: HitCount > 0
	onlyDisabled bool   // filter: Disabled
	hitMask      uint64 // fingerprint of (HitCount > 0) when onlyHit is active
	hitMaskGen   uint64 // rulesGen for which hitMask was computed
	disMask      uint64 // fingerprint of Disabled when onlyDisabled is active
	disMaskGen   uint64 // rulesGen for which disMask was computed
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
		h = fnvWriteString(h, r.CustomID)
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

// hitMaskSig fingerprints which subscription rules currently have HitCount > 0.
func hitMaskSig(rules []model.Rule) uint64 {
	h := uint64(fnvOffset64)
	for i := range rules {
		if !rules[i].Custom && rules[i].HitCount > 0 {
			h = (h ^ uint64(i)) * fnvPrime64
		}
	}
	return h
}

// disMaskSig fingerprints which subscription rules are currently disabled.
func disMaskSig(rules []model.Rule) uint64 {
	h := uint64(fnvOffset64)
	for i := range rules {
		if !rules[i].Custom && rules[i].Disabled {
			h = (h ^ uint64(i)) * fnvPrime64
		}
	}
	return h
}

// countDisabledRules returns the number of temporarily disabled rules, custom
// ones included, cached per rulesGen to avoid scanning on every frame.
func (p *Page) countDisabledRules(rules []model.Rule) int {
	fromCache := p.rulesGen != 0 && sameRuleSlice(rules, p.rules)
	if fromCache && p.disabledCountGen == p.rulesGen {
		return p.disabledCount
	}
	n := 0
	for i := range rules {
		if rules[i].Disabled {
			n++
		}
	}
	p.disabledCount = n
	if fromCache {
		p.disabledCountGen = p.rulesGen
	} else {
		p.disabledCountGen = 0
	}
	return n
}

// restoreAllDisabled re-enables every temporarily disabled rule, custom ones
// included.
func (p *Page) restoreAllDisabled() {
	e := p.e
	rules := p.loadRules()
	var indices []int
	for i := range rules {
		if rules[i].Disabled {
			indices = append(indices, rules[i].Index)
		}
	}
	if len(indices) == 0 {
		return
	}
	e.Run(func() error {
		for _, idx := range indices {
			if err := e.API.SetRuleDisabled(idx, false); err != nil {
				return err
			}
		}
		return nil
	}, i18n.Tf("已恢复 %d 条停用规则", len(indices)))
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
		if sig = p.sig; !fromCache || sig == 0 {
			sig = rulesSig(rules)
		}
		p.subGen = p.rulesGen
	}
	hitMask := sc.hitMask
	if p.onlyHit {
		if !fromCache || !sc.onlyHit || sc.hitMaskGen != p.rulesGen {
			hitMask = hitMaskSig(rules)
			if fromCache {
				sc.hitMaskGen = p.rulesGen
			} else {
				sc.hitMaskGen = 0
			}
		}
	}
	disMask := sc.disMask
	if p.onlyDisabled {
		if !fromCache || !sc.onlyDisabled || sc.disMaskGen != p.rulesGen {
			disMask = disMaskSig(rules)
			if fromCache {
				sc.disMaskGen = p.rulesGen
			} else {
				sc.disMaskGen = 0
			}
		}
	}
	fresh := false
	if sc.match == nil || sc.n != len(rules) || sc.sig != sig ||
		sc.query != lq || sc.lang != lang ||
		sc.onlyHit != p.onlyHit || sc.onlyDisabled != p.onlyDisabled ||
		(p.onlyHit && sc.hitMask != hitMask) ||
		(p.onlyDisabled && sc.disMask != disMask) {
		match := sc.match[:0]
		if match == nil {
			match = []int{}
		}
		var hmGen, dmGen uint64
		if p.onlyHit && fromCache {
			hmGen = p.rulesGen
		}
		if p.onlyDisabled && fromCache {
			dmGen = p.rulesGen
		}
		*sc = subCache{
			n:            len(rules),
			sig:          sig,
			query:        lq,
			lang:         lang,
			onlyHit:      p.onlyHit,
			onlyDisabled: p.onlyDisabled,
			hitMask:      hitMask,
			hitMaskGen:   hmGen,
			disMask:      disMask,
			disMaskGen:   dmGen,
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
			if p.onlyHit && r.HitCount <= 0 {
				continue
			}
			if p.onlyDisabled && !r.Disabled {
				continue
			}
			if lq == "" || containsFold(r.Type, lq) || containsFold(env.RuleTypeLabel(r.Type), lq) || containsFold(r.Payload, lq) ||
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
	disabledCount := p.countDisabledRules(rules)
	at := func(i int) model.Rule { return rules[rows[i]] }
	subName := p.loadSubName()
	note := i18n.Tf("共 %d 条", total)
	if subName != "" {
		note = subName + " · " + note
	}
	q := strings.TrimSpace(p.query)
	ui.Column(c).Gap(8).Grow(1).Basis(0).MinHeight(200).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(0, 4).Children(func() {
			ui.Text(c, i18n.T("订阅规则")).FontWeight(600).SingleLine().Shrink(0)
			ui.Text(c, note).FontSize(11).TextColor(t.TextMuted).SingleLine().Shrink(1)
			ui.Spacer(c)
			ui.Toggle(c.Key("only-hit"), &p.onlyHit, i18n.T("已命中")).FontSize(12).Padding(2, 8).Shrink(0)
			ui.Toggle(c.Key("only-disabled"), &p.onlyDisabled, i18n.T("已停用")).FontSize(12).Padding(2, 8).Shrink(0)
			if disabledCount > 0 {
				ui.Button(c.Key("restore-disabled"), i18n.T("恢复全部已停用")).FontSize(12).Padding(2, 8).Shrink(0).OnClick(func() {
					p.restoreAllDisabled()
				})
			}
		})
		if len(rows) == 0 {
			msg := i18n.T("订阅中没有规则")
			if q != "" {
				msg = i18n.Tf("没有匹配“%s”的规则", q)
			} else if p.onlyHit || p.onlyDisabled {
				msg = i18n.T("没有符合筛选条件的规则")
			}
			ui.Text(c, msg).TextColor(t.TextMuted).Padding(16).TextAlign(ui.Center)
		} else {
			p.table.KeepAccent = p.isSubHighlightActive()
			p.table.Key = func(i int) any { return at(i).Index }
			p.table.Label = func(i int) string { return env.RuleTypeLabel(at(i).Type) + " " + at(i).Payload }
			p.table.RowHeight = 28 // DESIGN.md §4.3
			ui.Table(c.Key("table"), &p.table, p.tableColumns(c, t), len(rows), func(row, col int) {
				p.cell(c, t, at(row), col, q)
			}).FillWidth().Grow(1).Radius(8).Border(1, t.Border).Label(i18n.T("订阅规则"))
		}
		ui.Text(c, i18n.T("命中次数自上次加载配置起统计。「停用」只在本次运行有效，重新加载配置后恢复；要长期修改，请使用自定义规则或覆写。")).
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
		typ := env.RuleTypeLabel(r.Type)
		fade(env.Highlight(c, typ, q, muted).SingleLine().Tooltip(typ))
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
		env.Actions(c, func() {
			ui.Button(c, label).FontSize(12).Padding(2, 8).Tooltip(i18n.T("仅本次运行有效，重新加载配置后恢复")).OnClick(func() {
				e.Run(func() error { return e.API.SetRuleDisabled(idx, dis) }, "")
			})
		}).Height(smallActions)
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

func providersUpdateState(provs []model.RuleProvider) (hasUpdatable, anyUpdating bool) {
	for _, pr := range provs {
		if !strings.EqualFold(pr.VehicleType, "Inline") {
			hasUpdatable = true
		}
		if pr.Updating {
			anyUpdating = true
		}
	}
	return hasUpdatable, anyUpdating
}

func (p *Page) providers(c *ui.Context, t *ui.Theme) {
	provs := p.loadRuleProviders()
	if len(provs) == 0 {
		return
	}
	hasUpdatable, anyUpdating := providersUpdateState(provs)
	var right func()
	if hasUpdatable {
		right = func() {
			env.Actions(c, func() {
				ui.Button(c.Key("update-all-providers"), i18n.T("更新全部规则集")).FontSize(12).Padding(2, 8).Disabled(anyUpdating).Shrink(0).OnClick(func() {
					p.e.Run(p.e.API.UpdateAllRuleProviders, i18n.T("全部规则集已更新"))
				})
			}).Height(smallActions)
		}
	}
	// A long list of rule sets scrolls in its own box, up to a share of
	// the height, rather than squeezing the subscription rules above.
	section(c, t, i18n.T("规则集"), i18n.T("订阅引用的 rule-providers，可单独更新"), right, func() {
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
				update := func() {
					ui.Button(c, i18n.T("更新")).Disabled(pr.VehicleType != "HTTP").OnClick(func() {
						e.Run(func() error { return e.API.UpdateRuleProvider(pr.Name) }, i18n.Tf("规则集「%s」已更新", pr.Name))
					})
				}
				if e.Touch { // no pointer to show a frameless button by
					update()
				} else {
					env.Actions(c, update)
				}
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
	if p.testOutdated() {
		p.dropTestResult()
	}
	p.mu.Lock()
	res, errText, testing, stale := p.testResult, p.testErr, p.testing, p.testStale
	p.mu.Unlock()
	width := float32(520)
	if p.e.Phone {
		// Within the narrow screen (the desktop keeps its fixed width).
		width = env.DialogWidth(c, 520)
	}
	env.Modal(c, &p.testOpen, func() {
		ui.Column(c.Key("test")).Width(width).Gap(12).Children(func() {
			ui.Text(c, i18n.T("测试规则")).FontSize(15).FontWeight(600)
			ui.Row(c).Gap(8).Children(func() {
				in := ui.TextInput(c.Key("host"), &p.testHost).Placeholder(i18n.T("域名或 IP，例如 www.google.com")).Font("monospace").Grow(1).AutoFocus().Label(i18n.T("域名或 IP"))
				if p.e.Touch {
					in.MinHeight(env.TouchSize) // as high as the button beside it
				}
				if in.Submitted() {
					p.runTest()
				}
				label := i18n.T("测试")
				if testing {
					label = i18n.T("测试中…")
				}
				env.DialogButton(ui.PrimaryButton(c, label), p.e.Touch).Disabled(testing || strings.TrimSpace(p.testHost) == "").OnClick(p.runTest)
			})
			switch {
			case errText != "":
				ui.Text(c, errText).FontSize(12).TextColor(t.Danger)
			case res != nil:
				p.testResultView(c, t, *res)
			case stale:
				ui.Text(c, i18n.T("规则已变化，请重新测试。")).FontSize(12).TextColor(t.TextMuted)
			}
			ui.Text(c, i18n.T("测试会经内核实际访问一次该地址，再读取命中的规则。")).FontSize(11).TextColor(t.TextMuted)
			ui.Row(c).Justify(ui.End).Children(func() {
				if env.DialogButton(ui.Button(c, i18n.T("关闭")), p.e.Touch).Clicked() {
					p.testOpen = false
				}
			})
		})
	})
}

func (p *Page) testResultView(c *ui.Context, t *ui.Theme, r model.RuleMatch) {
	e := p.e
	ui.Column(c).Gap(6).Padding(12).Radius(8).Background(t.Surface).Border(1, t.Border).Children(func() {
		if r.RuleIndex < 0 && r.Rule == "" {
			ui.Text(c, i18n.Tf("%s 未命中任何规则", r.Host)).FontWeight(500).Selectable()
			ui.Text(c, i18n.T("内核没有报告命中的规则，可能是该地址无法访问。")).FontSize(12).TextColor(t.TextMuted).Selectable()
			p.testQuickAddRow(c, r)
			return
		}
		src := i18n.T("订阅")
		if r.Custom {
			src = i18n.T("自定义")
		}
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, r.Host).FontWeight(500).Font("monospace").SingleLine().Shrink(1).Tooltip(r.Host).Selectable()
			ui.Text(c, i18n.T("命中")).TextColor(t.TextMuted).SingleLine().Shrink(0)
			ui.Box(c).Shrink(0).Children(func() { e.Kit.Tag(c, src, "gray") })
			if r.RuleIndex >= 0 {
				label := i18n.Tf("规则 #%d", r.RuleIndex+1)
				btn := ui.ButtonBase(c.Key("jump-rule")).Padding(2, 6).Radius(6).Cursor(ui.CursorPointer).
					Label(label).Tooltip(i18n.T("定位到该规则")).Shrink(0)
				if btn.Pressed() {
					btn.Background(t.Accent.Alpha(0.18))
				} else if btn.Hovered() {
					btn.Background(t.Accent.Alpha(0.1))
				}
				btn.OnClick(func() { p.jumpToRule(r) }).Children(func() {
					ui.Text(c, label).FontFeatures("tnum").TextColor(t.Accent).SingleLine()
				})
			}
		})
		// r.Rule is the type, then "," and the payload if there is one.
		typ, payload, hasPayload := strings.Cut(r.Rule, ",")
		rule := env.RuleTypeLabel(typ)
		if hasPayload {
			rule += "," + payload
		}
		ui.Text(c, rule).Font("monospace").FontSize(12).Selectable()
		chain := []string{env.TargetName(r.Policy)}
		for i, hop := range r.Chain {
			if i == 0 && hop == r.Policy {
				continue
			}
			chain = append(chain, env.TargetName(hop))
		}
		ui.Text(c, i18n.Tf("走向 %s", strings.Join(chain, " › "))).FontSize(12).Selectable()
		p.testQuickAddRow(c, r)
	})
}

func (p *Page) testQuickAddRow(c *ui.Context, r model.RuleMatch) {
	if strings.TrimSpace(r.Host) == "" {
		return
	}
	ui.Row(c).Gap(8).Padding(4, 0, 0, 0).Children(func() {
		env.DialogButton(ui.Button(c.Key("quick-add-rule"), i18n.T("添加自定义规则")).FontSize(12).Padding(4, 10), p.e.Touch).OnClick(func() {
			p.testOpen = false
			p.form.Open(p.quickAddRuleFromMatch(r))
		})
	})
}

func (p *Page) quickAddRuleFromMatch(r model.RuleMatch) model.CustomRule {
	host := strings.TrimSpace(r.Host)
	typ := "DOMAIN"
	payload := host
	if ip := strings.Trim(host, "[]"); net.ParseIP(ip) != nil {
		typ = "IP-CIDR"
		payload = ruleform.CIDROf(ip)
	}
	target := r.Policy
	if target == "" && p.e != nil {
		target = p.e.API.Proxies().MainGroup
	}
	return model.CustomRule{
		Type:    typ,
		Payload: payload,
		Target:  target,
	}
}

// testOutdated reports whether the rules are not those a test result was
// read against: its numbers would point at other rules.
func (p *Page) testOutdated() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.testResult != nil && p.testSig != 0 && p.testSig != p.sig
}

// dropTestResult clears a result that no longer fits the rules; the dialog
// says so in its place.
func (p *Page) dropTestResult() {
	p.mu.Lock()
	p.testResult, p.testStale = nil, true
	p.mu.Unlock()
}

// testedRule finds the rule of a test result in rules: by its ID when it is
// a custom one, else by its position. It is nil when the rule there is no
// longer the one tested.
func testedRule(rules []model.Rule, r model.RuleMatch) *model.Rule {
	for i := range rules {
		x := &rules[i]
		if x.CustomID != r.CustomID || (r.CustomID == "" && x.Index != r.RuleIndex) {
			continue
		}
		text := x.Type
		if x.Payload != "" {
			text += "," + x.Payload
		}
		if text != r.Rule {
			return nil
		}
		return x
	}
	return nil
}

func (p *Page) jumpToRule(r model.RuleMatch) (int, bool) {
	rules := p.loadRules()
	if p.testOutdated() {
		p.dropTestResult()
		return -1, false
	}
	var custom []model.CustomRule
	if r.CustomID != "" {
		custom = p.loadCustomRules()
	}
	return p.jumpToRuleIn(rules, custom, r)
}

// jumpToRuleIn closes the test dialog, clears any filters that would hide r,
// scrolls the list/table to the matched rule, and marks it for brief
// highlight. When the rule is gone or another one took its place, the dialog
// stays and asks for a new test.
func (p *Page) jumpToRuleIn(rules []model.Rule, custom []model.CustomRule, r model.RuleMatch) (int, bool) {
	if r.RuleIndex < 0 {
		p.testOpen = false
		return -1, false
	}
	target := testedRule(rules, r)
	if target == nil || (r.CustomID != "" && !slices.ContainsFunc(custom, func(cr model.CustomRule) bool { return cr.ID == r.CustomID })) {
		p.dropTestResult()
		return -1, false
	}
	p.testOpen = false
	if r.CustomID != "" {
		if p.filter == 2 {
			p.filter = 0
		}
		findCustom := func(list []model.CustomRule) int {
			return slices.IndexFunc(list, func(cr model.CustomRule) bool { return cr.ID == r.CustomID })
		}
		list := p.filteredCustomRules(custom, p.lowerQuery())
		idx := findCustom(list)
		if idx < 0 {
			p.query = ""
			list = p.filteredCustomRules(custom, "")
			idx = findCustom(list)
		}
		p.highlightRuleIndex = target.Index
		p.highlightCustomID = r.CustomID
		p.highlightUntil = time.Now().Add(jumpHighlightDuration)
		if len(list) > bigCustom {
			p.customList.ScrollTo(idx, ui.Center)
		} else {
			p.pendingCustomJump = r.CustomID
		}
		p.pendingPhoneJump = target.Index
		return idx, true
	}

	findRow := func(rows []int) int {
		for i, pos := range rows {
			if rules[pos].Index == r.RuleIndex {
				return i
			}
		}
		return -1
	}
	if p.filter == 1 {
		p.filter = 0
	}
	rows, _ := p.subRows(rules)
	rowIdx := findRow(rows)
	if rowIdx < 0 {
		p.filter = 0
		p.query = ""
		p.onlyHit = false
		p.onlyDisabled = false
		rows, _ = p.subRows(rules)
		rowIdx = findRow(rows)
	}
	if rowIdx < 0 {
		return -1, false
	}
	p.highlightRuleIndex = r.RuleIndex
	p.highlightCustomID = ""
	p.highlightUntil = time.Now().Add(jumpHighlightDuration)
	p.table.Choose(rowIdx)
	p.table.ScrollTo(rowIdx, ui.Center)
	p.pendingPhoneJump = r.RuleIndex
	return rowIdx, true
}

func (p *Page) isSubHighlightActive() bool {
	if p.highlightRuleIndex < 0 || p.highlightCustomID != "" {
		return false
	}
	if time.Now().After(p.highlightUntil) {
		p.highlightRuleIndex = -1
		return false
	}
	return true
}

func (p *Page) isSubRuleHighlighted(ruleIndex int) bool {
	return p.isSubHighlightActive() && p.highlightRuleIndex == ruleIndex
}

func (p *Page) isCustomHighlighted(id string) bool {
	if p.highlightCustomID == "" || p.highlightCustomID != id {
		return false
	}
	if time.Now().After(p.highlightUntil) {
		p.highlightCustomID = ""
		p.highlightRuleIndex = -1
		return false
	}
	return true
}

func (p *Page) runTest() {
	e := p.e
	host := strings.TrimSpace(p.testHost)
	p.mu.Lock()
	if host == "" || p.testing {
		p.mu.Unlock()
		return
	}
	p.testing, p.testErr, p.testResult, p.testStale = true, "", nil, false
	p.testSig = p.sig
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
	return []app.Topic{app.TopicStatus, app.TopicRules, app.TopicRuleHits, app.TopicProxies, app.TopicSubs}
}
