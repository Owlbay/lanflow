// Package rules is the 规则 page (docs/design.md §5.6): custom rules, the
// subscription's rules with hit counts, rule providers, and the add / test
// dialogs (§6.7, §6.8).
package rules

import (
	"cmp"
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
	low    bool       // both kinds of rules have no room: the page scrolls
	window [4]float32 // its size, and the top and the bottom of its safe area, as last built

	e *env.Env

	query        string
	filter       int          // showAll …
	onlyHit      bool         // 已命中: rules with HitCount > 0
	onlyDisabled bool         // 已停用: temporarily disabled rules
	sort         ui.SortOrder // by hits, or by "#", the core's order
	sorted       ui.SortOrder // sort as of the last build (cycleSort)
	table        ui.ListState
	selectedRow  int // row index chosen in the subscription rules table (-1 = none)
	form         ruleform.Form

	// Jump highlight from the test dialog ("规则 #N").
	highlightRuleIndex int
	highlightCustomID  string
	highlightUntil     time.Time
	pendingPhoneJump   int

	// 测试地址 dialog
	testOpen bool
	testHost string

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
	customRules      []model.CustomRule // those shown: not the ones being deleted
	customAll        []model.CustomRule
	customKeys       []string        // env.Undo keys of customAll
	customGone       map[string]bool // IDs of those being deleted, nil for none
	customOK         bool
	customGen        uint64
	customFiltered   customFilterCache
	customIssues     []model.CustomRuleIssue
	customIssuesGen  uint64
	optimizing       bool
	provs            []model.RuleProvider
	provsOK          bool
	subName          string
	subNameOK        bool
	customState      []model.CustomRule // backs customRows
	cols             []ui.TableColumn
	colsKey          colsKey
	routes           routes
	customList       ui.ListState
	phone            phoneState

	mu         sync.Mutex // guards the fields below, written by jobs
	testing    bool
	testResult *model.RuleMatch
	testErr    string
	testStale  bool             // the result was dropped: the rules changed since
	testSig    uint64           // rulesSig of the rules tested, 0 = they were not read
	testSaid   *model.RuleMatch // the result a screen reader was told of
}

// New returns the page.
func New(e *env.Env) *Page {
	p := &Page{
		e:                  e,
		sort:               ui.SortOrder{Column: "#"},
		sorted:             ui.SortOrder{Column: "#"},
		selectedRow:        -1,
		highlightRuleIndex: -1,
		pendingPhoneJump:   -1,
		stale:              env.Watch(e.API, app.TopicRules),
		hitsStale:          env.Watch(e.API, app.TopicRuleHits),
		subsStale:          env.Watch(e.API, app.TopicSubs),
	}
	p.routes.stale = env.Watch(e.API, app.TopicProxies, app.TopicExits)
	p.form.OnDelete, p.form.Shown = p.deleteRule, p.listsSaved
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
	p.customRules, p.customAll, p.customKeys, p.customGone, p.customOK = nil, nil, nil, nil, false
	p.customFiltered, p.customState = customFilterCache{}, nil
	p.routes = routes{stale: p.routes.stale}
	p.provs, p.provsOK = nil, false
	p.subName, p.subNameOK = "", false
	p.sub = subCache{}
	p.highlightRuleIndex, p.highlightCustomID, p.highlightUntil = -1, "", time.Time{}
	p.pendingPhoneJump = -1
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

// loadCustomRules returns the custom rules but those being deleted.
func (p *Page) loadCustomRules() []model.CustomRule {
	p.checkRulesStale()
	fresh := !p.customOK
	if fresh {
		p.customAll = p.e.API.CustomRules()
		p.customKeys = p.customKeys[:0]
		for _, r := range p.customAll {
			p.customKeys = append(p.customKeys, ruleKey(r.ID))
		}
		p.customOK = true
	}
	changed, gone := false, 0
	for i, key := range p.customKeys {
		id := p.customAll[i].ID
		on := p.e.Undoing(key)
		if on {
			gone++
		}
		changed = changed || on != p.customGone[id]
	}
	if !fresh && !changed && gone == len(p.customGone) {
		return p.customRules
	}
	p.customGen++
	p.customRules, p.customGone = p.customAll, nil
	p.disabledCountGen = 0
	if gone > 0 {
		p.customGone = make(map[string]bool, gone)
		p.customRules = make([]model.CustomRule, 0, len(p.customAll)-gone)
		for i, r := range p.customAll {
			if p.e.Undoing(p.customKeys[i]) {
				p.customGone[r.ID] = true
			} else {
				p.customRules = append(p.customRules, r)
			}
		}
	}
	return p.customRules
}

// customRows returns the custom rules that the query and the status leave,
// and what the core has for each by ID.
func (p *Page) customRows(rules []model.Rule) (list []model.CustomRule, hits map[string]model.Rule) {
	all := p.loadCustomRules()
	if len(all) == 0 {
		return nil, nil
	}
	hits = p.loadCustomHits(rules)
	list = p.filteredCustomRules(all, p.lowerQuery())
	if !p.onlyHit && !p.onlyDisabled {
		return list, hits
	}
	buf := p.customState[:0]
	for _, r := range list {
		if h := hits[r.ID]; (!p.onlyHit || h.HitCount > 0) && (!p.onlyDisabled || h.Disabled) {
			buf = append(buf, r)
		}
	}
	p.customState = buf
	return buf, hits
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
			if customMatches(r, lq) {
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

// customMatches reports whether the query, in lower case, finds r.
func customMatches(r model.CustomRule, lq string) bool {
	return containsFold(r.Type, lq) || containsFold(env.RuleTypeLabel(r.Type), lq) || containsFold(r.Payload, lq) || containsFold(r.Target, lq) ||
		containsFold(typeName(r.Type), lq) || containsFold(env.TargetName(r.Target), lq) ||
		containsFold(app.CoreRulePayload(r), lq) // as the statistics show it
}

// listsSaved reports whether the page lists r, a custom rule just saved. The
// core has loaded the config anew for it: no rule has hits or is disabled.
func (p *Page) listsSaved(r model.CustomRule) bool {
	return p.e.API.Status().Core == model.CoreRunning && (p.filter == showAll || p.filter == showCustom) &&
		!p.onlyHit && !p.onlyDisabled && customMatches(r, p.lowerQuery())
}

// columns of the tables of rules, as wide as they are at the text size of a
// computer.
var columns = []ui.TableColumn{
	{Title: "内容", ID: "payload", MinWidth: 180, Fixed: true},
	{Title: "类型", ID: "type", Width: 116, Fixed: true},
	{Title: "策略", ID: "policy", Width: 150, Fixed: true},
	{Title: "命中", ID: "hits", Width: 76, Align: ui.End, Sortable: true, Fixed: true},
	{Title: "最近命中", ID: "at", Width: 104, Align: ui.End, Fixed: true},
	{Title: "", ID: "menu", Align: ui.End, Fixed: true},
}

// What the page shows (Page.filter).
const (
	showAll = iota
	showCustom
	showSub
	showSets // the rule sets
)

// View draws the whole content area including the header.
func (p *Page) View(c *ui.Context) {
	e := p.e
	st := e.API.Status()
	running := st.Core == model.CoreRunning
	if a := e.Arg(env.Rules); a != "" {
		if a == "test" {
			if running {
				p.testOpen = true
			}
		} else if q, ok := env.TakeQuery(a); ok { // the global search, the statistics
			// The rule asked for must not be hidden by a filter left on.
			p.query, p.filter, p.onlyHit, p.onlyDisabled = q, showAll, false, false
		}
	}
	if !running {
		p.forgetRules()
	}
	p.cycleSort()
	if left := time.Until(p.highlightUntil); left > 0 {
		c.After(left) // for the highlight to go
	}
	if env.PhoneUI && e.Phone {
		p.phoneView(c, st)
	} else {
		ui.Column(c).Fill().Children(func() {
			e.Kit.Header(c, i18n.T("规则|页"), "", func() { p.tools(c, running) })
			if !running {
				p.stopped(c, st)
				return
			}
			p.content(c, p.liveRules(c))
		})
	}
	p.form.View(c, e)
	p.testDialog(c)
}

// content is the page under its header. It does not scroll
// (docs/design.md §4): the subscription's rules take the height left and
// scroll inside their card, as a long list of custom rules does in its own.
// Where both have no room for the least of theirs, as over the keyboard of a
// tablet on its side, they have that and the page scrolls.
func (p *Page) content(c *ui.Context, rules []model.Rule) {
	s := env.Sizes(c)
	p.loadCustomRules() // for the count of those disabled: what is being deleted is not
	box := ui.Column(c).Grow(1).Basis(0).MinHeight(0)
	w, h := c.Size()
	top, _, bottom, _ := c.SafeArea()
	if at := [4]float32{w, h, top, bottom}; at != p.window {
		p.window = at
		c.Invalidate() // the height is that of the frame before
	}
	room := box.LayoutBounds().H
	p.low = p.filter == showAll && room > 0 && room < p.leastHeight(c, rules)
	box.Children(func() {
		page := ui.Column(c)
		if p.low {
			page = ui.Scroll(c.Key("low"))
		}
		page.Grow(1).Basis(0).MinHeight(0).Padding(0, s.PagePad, s.PagePad, s.PagePad).Gap(16).Clip()
		page.Children(func() { p.sections(c, rules) })
	})
}

// leastHeight is what the page with both kinds of rules needs.
func (p *Page) leastHeight(c *ui.Context, rules []model.Rule) float32 {
	size, _ := env.TextStyle(c, env.TextSection)
	_, title := c.MeasureText(0, ui.Span{Text: i18n.T("自定义规则"), Size: size})
	custom, _ := p.customRows(rules)
	return title + sectionGap + p.leastCustom(c, len(custom)) + pageGap + leastSub + env.Sizes(c).PagePad
}

// leastCustom is the least height of the card with n custom rules.
func (p *Page) leastCustom(c *ui.Context, n int) float32 {
	rowHeight := env.Sizes(c).TableRow * env.TextScale(c)
	return headHeight(c) + 1 + float32(min(max(n, 1), leastRows))*rowHeight
}

func (p *Page) sections(c *ui.Context, rules []model.Rule) {
	if p.filter == showSets {
		p.providers(c)
		return
	}
	if p.filter != showSub {
		p.customSection(c, rules)
	}
	if p.filter != showCustom {
		p.subSection(c, rules)
	}
	p.disabledNote(c, p.countDisabledRules(rules))
}

// stopped is the page while the core does not run.
func (p *Page) stopped(c *ui.Context, st model.Status) {
	e := p.e
	if !st.HasSubscriptions { // nothing to start it with, as in 代理
		e.Kit.Empty(c, "rules", i18n.T("还没有订阅"), "", func() {
			env.Button(c, env.Btn{Kind: env.Secondary, Label: i18n.T("导入订阅"), OnClick: func() { e.Navigate(env.Subs, "import-url") }})
		})
		return
	}
	e.Kit.Empty(c, "rules", i18n.T("内核未启动"), "", func() {
		b := env.Btn{Kind: env.Secondary, Label: i18n.T("启动内核"), OnClick: func() { e.Try(i18n.T("内核没有启动"), func() error { return e.StartCore(nil) }, nil) }}
		if st.Core == model.CoreStarting {
			b.Label, b.Busy, b.OnClick = i18n.T("启动中"), true, nil
		}
		env.Button(c, b)
	})
}

// cycleSort makes the 命中 header go through the most hits first, the fewest
// first and the order the core tries the rules in, where MyGo's goes back
// and forth between the first two.
func (p *Page) cycleSort() {
	was := p.sorted
	if p.sort == was {
		return
	}
	if p.sort.Column == "hits" && !p.sort.Descending && was.Column != "hits" {
		p.sort.Descending = true
	} else if p.sort.Column == "hits" && p.sort.Descending && was.Column == "hits" {
		p.sort = ui.SortOrder{Column: "#"}
	}
	p.sorted = p.sort
}

func (p *Page) tools(c *ui.Context, running bool) {
	env.HeaderTools(c, env.Tools{
		Search:  &env.HeaderSearch{Query: &p.query, Placeholder: i18n.T("搜索规则")},
		Buttons: []env.Btn{p.testButton(running)},
		Primary: p.addButton(),
		Left:    func() { p.filterSegment(c, filterLabels()) },
		Right: func() {
			if p.filter == showSets {
				p.updateAllButton(c)
				return
			}
			env.Menu(c, env.Button(c.Key("status"), env.Btn{Kind: env.Secondary, Chevron: true, Label: p.status()}), p.statusItems, env.MenuOptions{End: true})
		},
	})
}

// filterLabels name what the list shows, in the order of p.filter.
func filterLabels() []string {
	return []string{i18n.T("全部"), i18n.T("自定义"), i18n.T("订阅"), i18n.T("规则集")}
}

// filterSegment is filterLabels to choose from, as short says them.
func (p *Page) filterSegment(c *ui.Context, short []string) ui.Element {
	return env.NamedSegment(c.Key("filter"), short, filterLabels(), p.filter, func(i int) {
		p.filter = i
		c.Invalidate()
	}).Label(i18n.T("规则来源"))
}

func (p *Page) testButton(running bool) env.Btn {
	return env.Btn{Icon: "bolt", Label: i18n.T("测试地址"), Disabled: !running, OnClick: func() { p.testOpen = true }}
}

func (p *Page) addButton() *env.Btn {
	return &env.Btn{Icon: "plus", Label: i18n.T("添加规则"), OnClick: func() {
		p.form.Open(model.CustomRule{Target: p.e.API.Proxies().MainGroup})
	}}
}

// status names the rules listed by their state (onlyHit, onlyDisabled).
func (p *Page) status() string {
	switch {
	case p.onlyDisabled:
		return i18n.T("已停用")
	case p.onlyHit:
		return i18n.T("已命中")
	}
	return i18n.T("全部状态")
}

// statusItems are the menu's items that choose it.
func (p *Page) statusItems(m *ui.Menu) {
	for _, o := range []struct {
		label         string
		hit, disabled bool
	}{{i18n.T("全部状态"), false, false}, {i18n.T("已命中"), true, false}, {i18n.T("已停用"), false, true}} {
		if env.Item(m, o.label).Checked(p.status() == o.label).Chosen() {
			p.onlyHit, p.onlyDisabled = o.hit, o.disabled
		}
	}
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

// ---- the sections ----

// section is a part of the page: while both kinds of rules show, its title
// with a note, over its body.
func (p *Page) section(c *ui.Context, title, note string, body func()) ui.Element {
	return ui.Column(c.Key(title)).Gap(sectionGap).Shrink(1).MinHeight(0).Children(func() {
		if p.filter == showAll {
			sectionTitle(c, title, note)
		}
		body()
	})
}

func sectionTitle(c *ui.Context, title, note string) {
	head := ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(0, 4).Shrink(0)
	if env.TextScale(c) > 1 {
		head.Wrap().GapY(2)
	}
	head.Children(func() {
		env.OneLine(c, env.Text(c, env.TextSection, title)).Shrink(0).MaxWidthPercent(100).Role(ui.RoleHeading).Level(2)
		if note != "" {
			env.OneLine(c, env.Text(c, env.TextCaption, note)).TextColor(env.Tokens(c).Muted).Shrink(1).MinWidth(0).Tooltip(env.Shown(note))
		}
	})
}

// emptyCard is a card that says why there is nothing in it.
func emptyCard(c *ui.Context, msg string) {
	env.Card(c).Padding(20, env.Sizes(c).CardPad).Center().Shrink(0).Children(func() {
		env.Text(c, env.TextBody, msg).TextColor(env.Tokens(c).Muted).TextAlign(ui.Center)
	})
}

const (
	leastRows  = 2   // the least of a list that shows beside another: its header and two rows
	leastSub   = 200 // the least height of the subscription's rules
	sectionGap = 10  // between a section's title and its body
	pageGap    = 16  // between the sections
)

func (p *Page) customIssuesNow() []model.CustomRuleIssue {
	all := p.loadCustomRules()
	if p.customIssuesGen != p.customGen || p.customGen == 0 {
		p.customIssues = app.AnalyzeCustomRules(all)
		p.customIssuesGen = p.customGen
	}
	return p.customIssues
}

func (p *Page) optimizeCustomRules() {
	if p.optimizing {
		return
	}
	p.optimizing = true
	e := p.e
	var removed int
	e.Then(func() (err error) {
		removed, err = e.API.OptimizeCustomRules()
		return err
	}, func(err error) {
		p.optimizing = false
		if err != nil {
			e.Failed(i18n.T("整理自定义规则失败"), err)
			return
		}
		p.customOK = false
		p.customIssuesGen = 0
		if removed > 0 {
			e.Toast(i18n.Tf("已整理自定义规则，移除 %d 条重复规则", removed), false)
		} else {
			e.Toast(i18n.T("已整理自定义规则顺序"), false)
		}
	})
}

func (p *Page) customIssuesBanner(c *ui.Context) {
	issues := p.customIssuesNow()
	env.BannerSlot(c.Key("custom-issues"), len(issues) > 0, env.BannerPlace{Gap: env.Sizes(c).CardGap}, "warn",
		i18n.Tf("发现 %d 条重复或被覆盖的自定义规则，整理后可避免无效匹配。", len(issues)), func() {
			env.Button(c, env.Btn{Kind: env.Secondary, Label: i18n.T("一键整理"), Busy: p.optimizing, OnClick: p.optimizeCustomRules})
		})
}

func (p *Page) customSection(c *ui.Context, rules []model.Rule) {
	list, hits := p.customRows(rules)
	sec := p.section(c, i18n.T("自定义规则"), i18n.T("优先于订阅规则"), func() {
		p.customIssuesBanner(c)
		if len(list) == 0 {
			emptyCard(c, p.noCustom())
			return
		}
		p.customList.Key = func(i int) any { return list[i].ID }
		t := p.ruleTable(c, "custom", &p.customList, len(list), i18n.T("自定义规则"), func(i int) row { return p.customRow(list[i], hits) })
		t.MinHeight(p.leastCustom(c, len(list)))
		if p.low {
			t.Height(p.leastCustom(c, len(list)))
		}
	})
	switch {
	case p.low:
		sec.Shrink(0)
	case p.filter == showAll:
		// Beside the subscription's rules they take what their rows need,
		// up to a share of the page, and scroll inside.
		sec.MaxHeightPercent(40)
	}
}

// noCustom says why no custom rule shows.
func (p *Page) noCustom() string {
	switch {
	case strings.TrimSpace(p.query) != "":
		return i18n.T("没有匹配的自定义规则")
	case p.onlyHit || p.onlyDisabled:
		return i18n.T("没有符合筛选条件的规则")
	}
	return i18n.T("还没有自定义规则。也可以在连接页从一条连接添加。")
}

func (p *Page) subSection(c *ui.Context, rules []model.Rule) {
	rows := p.subRows(rules)
	sec := p.section(c, i18n.T("订阅规则"), p.loadSubName(), func() {
		if len(rows) == 0 {
			emptyCard(c, p.noSub())
			return
		}
		p.table.Key = func(i int) any { return rules[rows[i]].Index }
		p.ruleTable(c, "sub", &p.table, len(rows), i18n.T("订阅规则"), func(i int) row { return p.subRow(rules[rows[i]]) })
	})
	if p.low {
		sec.Shrink(0).Height(leastSub)
		return
	}
	sec.Grow(1).Basis(0).MinHeight(leastSub)
}

// noSub says why no rule of the subscription shows.
func (p *Page) noSub() string {
	switch q := strings.TrimSpace(p.query); {
	case q != "":
		return i18n.Tf("没有匹配“%s”的规则", q)
	case p.onlyHit || p.onlyDisabled:
		return i18n.T("没有符合筛选条件的规则")
	}
	return i18n.T("订阅中没有规则")
}

// disabledNote says, while rules are disabled, until when, and restores
// them.
func (p *Page) disabledNote(c *ui.Context, disabled int) {
	if disabled == 0 {
		return
	}
	row := ui.Row(c.Key("disabled")).Gap(12).GapY(4).AlignItems(ui.Center).Padding(0, 4).Shrink(0)
	if env.FormOf(c) == env.FormPhone {
		row.Wrap()
	}
	row.Children(func() {
		env.Text(c, env.TextCaption, i18n.T("停用的规则在重新加载配置后恢复；要长期停用，请用自定义规则或覆写。")).
			TextColor(env.Tokens(c).Muted).Grow(1).Shrink(1).MinWidth(0)
		env.Button(c, env.Btn{Kind: env.Secondary, Label: i18n.T("恢复全部已停用"), OnClick: p.restoreAllDisabled}).Shrink(0)
	})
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

// shownProviders are the rule sets the query finds.
func (p *Page) shownProviders() []model.RuleProvider {
	provs, lq := p.loadRuleProviders(), p.lowerQuery()
	if lq == "" {
		return provs
	}
	var out []model.RuleProvider
	for _, pr := range provs {
		if containsFold(pr.Name, lq) || containsFold(behaviorName(pr.Behavior), lq) {
			out = append(out, pr)
		}
	}
	return out
}

// noProviders says why no rule set shows.
func (p *Page) noProviders() string {
	if q := strings.TrimSpace(p.query); q != "" {
		return i18n.Tf("没有匹配“%s”的规则集", q)
	}
	return i18n.T("订阅中没有规则集")
}

// updateAllButton updates every rule set there is to update.
func (p *Page) updateAllButton(c *ui.Context) {
	if p.e.API.Status().Core != model.CoreRunning {
		return
	}
	updatable, updating := providersUpdateState(p.loadRuleProviders())
	if updatable {
		env.Button(c.Key("update-all"), env.Btn{Kind: env.Secondary, Icon: "refresh", Label: i18n.T("更新全部规则集"), Busy: updating, Disabled: updating, OnClick: p.updateAll})
	}
}

func (p *Page) updateAll() {
	p.updateSets(p.e.API.UpdateAllRuleProviders, i18n.T("全部规则集已更新"), i18n.T("有规则集没有更新"))
}

// updateSets runs job, and says done if the rule sets, which show when they
// were updated, are out of sight by then; failed is the title of a failure.
func (p *Page) updateSets(job func() error, done, failed string) {
	p.e.Then(job, func(err error) {
		switch {
		case err != nil:
			p.e.Failed(failed, err)
		case p.filter != showSets || p.e.Unseen(env.Rules):
			p.e.Toast(done, false)
		}
	})
}

// providers are the rule sets, in a card that scrolls inside.
func (p *Page) providers(c *ui.Context) {
	provs := p.shownProviders()
	if len(provs) == 0 {
		emptyCard(c, p.noProviders())
		return
	}
	env.Card(c.Key("providers")).Shrink(1).MinHeight(0).Clip().Children(func() {
		ui.Scroll(c).Shrink(1).MinHeight(0).Children(func() {
			ui.Column(c).Dividers(1, env.Tokens(c).Hair).Children(func() {
				for _, pr := range provs {
					p.providerRow(c, pr)
				}
			})
		}).Label(i18n.T("规则集"))
	})
}

// providerRow is a rule set: its name over what is in it, and 更新.
func (p *Page) providerRow(c *ui.Context, pr model.RuleProvider) {
	k, s := env.Tokens(c), env.Sizes(c)
	q := strings.TrimSpace(p.query)
	ui.Row(c.Key(pr.Name)).Gap(12).AlignItems(ui.Center).MinHeight(s.SettingRow).Padding(8, s.CardPad).Children(func() {
		ui.Column(c).Gap(2).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
			env.OneLine(c, highlight(c, env.TextBodyStrong, pr.Name, q, k.Text)).MinWidth(0).Tooltip(env.Shown(pr.Name))
			desc := i18n.Tn(pr.Count, "%s · %s 条 · 更新于 %s", behaviorName(pr.Behavior), env.FmtInt(int64(pr.Count)), env.FmtAgo(pr.UpdatedAt))
			env.Num(c, env.TextCaption, desc).TextColor(k.Muted)
		})
		api, name := p.e.API, pr.Name
		env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("更新"), Busy: pr.Updating, Disabled: pr.Updating || pr.VehicleType != "HTTP", OnClick: func() {
			p.updateSets(func() error { return api.UpdateRuleProvider(name) }, i18n.Tf("规则集「%s」已更新", name), i18n.Tf("「%s」没有更新", name))
		}}).Shrink(0)
	})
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

// ---- which subscription rules ----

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
// ones included but for those being deleted, cached per rulesGen to avoid scanning on every frame.
func (p *Page) countDisabledRules(rules []model.Rule) int {
	fromCache := p.rulesGen != 0 && sameRuleSlice(rules, p.rules)
	if fromCache && p.disabledCountGen == p.rulesGen {
		return p.disabledCount
	}
	n := 0
	for i := range rules {
		if rules[i].Disabled && !p.customGone[rules[i].CustomID] {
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
	e, api := p.e, p.e.API
	e.FlushUndo()
	n := 0
	e.Then(func() error {
		rules, err := readRules(api)
		if err != nil {
			return err
		}
		for _, r := range rules {
			if !r.Disabled {
				continue
			}
			if err := api.SetRuleDisabled(r.Index, false); err != nil {
				return err
			}
			n++
		}
		return nil
	}, func(err error) {
		if err != nil {
			e.Failed(i18n.T("停用的规则没有恢复"), err)
		} else if n > 0 { // most of them out of sight
			e.Toast(i18n.Tf("已恢复 %d 条停用规则", n), false)
		}
	})
}

// subRows returns the positions in rules of the subscription rules shown,
// in order. The slice is the cache's own: it is valid until the next call.
func (p *Page) subRows(rules []model.Rule) []int {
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
			if p.onlyHit && r.HitCount <= 0 {
				continue
			}
			if p.onlyDisabled && !r.Disabled {
				continue
			}
			if lq == "" || containsFold(r.Type, lq) || containsFold(env.RuleTypeLabel(r.Type), lq) || containsFold(r.Payload, lq) ||
				containsFold(r.Proxy, lq) || containsFold(env.TargetName(r.Proxy), lq) || containsFold(typeName(r.Type), lq) {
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
	return sc.pos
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

// Topics are the service topics this page's view reads; the shell
// rebuilds it only for these (and its own).
func (p *Page) Topics() []app.Topic {
	return []app.Topic{app.TopicStatus, app.TopicRules, app.TopicRuleHits, app.TopicProxies, app.TopicExits, app.TopicSubs}
}
