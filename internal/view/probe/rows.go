package probe

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"lanflow/internal/geo"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// Groups of the page (group.id).
const (
	groupLeak   = "leak"
	groupExit   = "ip"
	groupUnlock = "unlock"
	groupReach  = "reach" // 更多服务
	groupMore   = "more"  // 稳定性与历史
)

// group is a part of the page: a card with a title line and its rows.
type group struct {
	id string
	// title names the exit too, for the report and for screen readers; name
	// is what the card shows.
	title, name string
	hint        string // what the report says under the title
	failed      bool   // hint says why there is no result
	about       string // beside the name, on the page only: what the group is about
	asks        string // the name's tooltip: whom it contacts, other than through the exit
	summary     string // after about
	stale       string // why its results are out of date, for the report; "" = they are not
	warn        bool   // summary says so, in place of the figures
	running     bool
	blocked     bool // the group cannot be run now
	checked     bool // there is something to report
	off         bool // turned off in 检测设置: act turns it on
	single      bool // its lines are run one by one: no ↻
	at          string
	act         *link  // at the end of the title line, in place of ↻
	notice      string // concerns all rows, over them
	rows        []row
}

// aside is what stands beside the name: what went wrong, or else what the
// group is about and how it stands.
func (g group) aside() string {
	if g.failed && !g.warn {
		return g.hint
	}
	return join(g.about, g.summary)
}

// staleWhy is why a result is out of date, "" when it is not or when the next
// one is on its way.
func staleWhy(stale string, running bool) string {
	if running {
		return ""
	}
	return stale
}

func staleText(why string) string { return i18n.Tf("已过期：%s|结果", why) }

// outdate marks g as out of date because of why, "" = it is not.
func (g *group) outdate(why string) {
	if why == "" || !g.checked {
		return
	}
	g.stale, g.about, g.summary, g.warn = why, "", why, true
	for i := range g.rows {
		g.rows[i].outdate()
	}
}

// outdate leaves what r says and takes away that it is a verdict: the mark,
// and the way to put right what may no longer be wrong.
func (r *row) outdate() {
	r.dot, r.old, r.fix = "gray", true, nil
}

// row is a line of the list, made the same way for the desktop, the phone
// and the report.
type row struct {
	id, name string
	// dot is the Kit.Mark kind; "" while the result is awaited (a spinner).
	dot  string
	word string // the state in a word, "" when text says it
	text string // the conclusion
	hint bool   // text says what the line is about, not a result
	// What the page shows in place of word and text (row.line): quiet leaves
	// the word to the mark, brief replaces both where they are long. The
	// report, the details and screen readers have them in full.
	quiet bool
	brief string
	unrun bool // the check did not ask: no result, and none was missed
	old   bool // out of date: still to be read, but no longer a verdict

	block   bool // the title of an exit address, over the rows about it
	nested  bool // one of the rows under a block
	apart   bool // a line sets the row off from the block above it
	service bool // a service of 服务解锁 or 更多服务: a tile
	region  string
	millis  int
	fine    bool   // of a service: 可用 or 可达
	why     string // of a service: the reason, or what else is said of it, under the tiles
	// Of a service: what each of its requests got and what is to be known to
	// read that, its details and the report's; and the exit its website sees.
	evidence      []kv
	evidenceNotes []string
	web           webExit

	detail []kv
	notes  []string
	domain bool  // the details hold the field for the domain to compare
	fix    *link // where in Settings what is wrong can be fixed
	act    *link // what the line can do, a button at its end: 启用, 开始
	links  []link
}

type kv struct {
	k, v string
	// full: too personal for a report others see; only the complete one
	// has it.
	full bool
}

// link opens a page of the app, or url in the browser, or does something
// on this page.
type link struct {
	text, label      string
	short            string // text where there is little room, "" = text
	page             env.Page
	arg, url         string
	do               func(p *Page)
	disabled, danger bool
}

func (l link) follow(p *Page) {
	switch {
	case l.do != nil:
		l.do(p)
	case l.url != "":
		_ = mygo.Shell.OpenExternal(l.url)
	default:
		p.e.Navigate(l.page, l.arg)
	}
}

// turnOn is the 启用 of name, which fn turns on in 检测设置.
func turnOn(name string, fn func(set *model.ProbeSettings)) *link {
	return &link{text: i18n.T("启用"), label: i18n.Tf("启用 %s", name), do: func(p *Page) { p.change(fn) }}
}

// opens reports whether the row has details.
func (r row) opens() bool {
	return r.domain || len(r.detail) > 0 || len(r.notes) > 0 || len(r.links) > 0
}

// label is the accessible name of a row's line: it stands for the texts in
// the line, so it says all of them, and of a service the reason.
func (r row) label() string {
	old := ""
	if r.old {
		old = i18n.T("已过期")
	}
	if !r.service || r.hint {
		return join(r.name, old, r.word, r.text)
	}
	text := r.text
	if text == "" {
		text = r.why
	}
	return join(r.name, old, r.word, r.place(), text)
}

// line is the conclusion as the page shows it.
func (r row) line() string {
	switch {
	case r.brief != "":
		return r.brief
	case r.quiet:
		return r.text
	}
	return join(r.word, r.text)
}

// place is a service's region, "" when it told none.
func (r row) place() string {
	if r.region == "—" {
		return ""
	}
	return r.region
}

// idleRow is a line before its first check: what it checks.
func idleRow(id, name, what string) row {
	return row{id: id, name: name, dot: "gray", word: i18n.T("未检测"), text: what, hint: true, quiet: true}
}

// waitingRow is a line whose result is awaited.
func waitingRow(id, name, what string) row {
	return row{id: id, name: name, word: i18n.T("检测中…"), text: what, hint: true, quiet: true}
}

// offRow is a line whose sources are turned off; on turns them on.
func offRow(id, name, what string, on func(set *model.ProbeSettings)) row {
	return row{id: id, name: name, dot: "gray", word: i18n.T("未启用"), text: what, hint: true, act: turnOn(name, on)}
}

// unknownRow is a line that came to no conclusion because of why.
func unknownRow(id, name, why string) row {
	return row{id: id, name: name, dot: "gray", word: i18n.T("未知"), text: why, hint: true}
}

// opened is whether the details of the row id are shown.
func (p *Page) opened(id string) *bool {
	open := p.open[id]
	if open == nil {
		open = new(bool)
		p.open[id] = open
	}
	return open
}

// ---- words ----

// list joins names as the language writes a list.
func list(names []string) string { return strings.Join(names, i18n.T("、")) }

// join puts parts on one line, leaving out the empty ones.
func join(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), " · ")
}

// clock is the time of day, with the date unless it is today's.
func clock(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	if now := time.Now(); at.YearDay() != now.YearDay() || at.Year() != now.Year() {
		return env.FmtDateTime(at)
	}
	return at.Format("15:04")
}

func millis(ms int) string {
	if ms <= 0 {
		return "—"
	}
	return fmt.Sprintf("%d ms", ms)
}

// yesNo is what a source said of a flag; one it left out is not a no.
func yesNo(v *bool) string {
	switch {
	case v == nil:
		return i18n.T("未提供")
	case *v:
		return i18n.T("是")
	}
	return i18n.T("否")
}

// countryText names a country for the UI: the Chinese name in Chinese,
// the ISO code in the other languages (the geo tables carry only Chinese
// names).
func countryText(cc string) string {
	if cc == "" {
		return "—"
	}
	if i18n.Lang() != i18n.ZH {
		return cc
	}
	if n := geo.CountryName(cc); n != "" {
		return n
	}
	return cc
}

// placeText is the country and, when the place is that precise, the city.
func placeText(pl *model.Place) string {
	switch {
	case pl == nil || pl.Country == "" && pl.City == "":
		return i18n.T("位置未知")
	case pl.Country == "":
		return pl.City
	case pl.City == "" || pl.City == pl.Country || pl.City == geo.CountryName(pl.Country):
		return countryText(pl.Country)
	}
	return countryText(pl.Country) + " " + pl.City
}

func orgText(asn, org string) string {
	return strings.TrimSpace(org + " " + asn)
}
