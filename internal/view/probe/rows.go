package probe

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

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
)

// group is a part of the page: a title line and its rows.
type group struct {
	id, title string
	hint      string // beside the title
	failed    bool   // hint says why there is no result
	summary   string // at the end of the title line
	running   bool
	blocked   bool // the group cannot be run now
	checked   bool // there is something to report
	at        string
	rows      []row
}

// row is a line of the list, made the same way for the desktop, the phone
// and the report.
type row struct {
	id, name string
	// dot is the Kit.Dot kind; "" while the result is awaited (a spinner).
	dot  string
	word string // the state in a word, "" when text says it
	text string // the conclusion
	hint bool   // text says what the line is about, not a result

	block   bool // the title of an exit address, over the rows about it
	nested  bool // one of the rows under a block
	apart   bool // a line sets the row off from the block above it
	service bool // a service of 服务解锁: a line of columns, no details
	region  string
	millis  int

	detail []kv
	notes  []string
	domain bool  // the details hold the field for the domain to compare
	fix    *link // where in Settings what is wrong can be fixed
	links  []link
}

type kv struct {
	k, v string
	// full: too personal for a report others see; only the complete one
	// has it.
	full bool
}

// link opens a page of the app, or url in the browser.
type link struct {
	text, label string
	page        env.Page
	arg, url    string
}

func (l link) follow(e *env.Env) {
	if l.url != "" {
		_ = mygo.Shell.OpenExternal(l.url)
		return
	}
	e.Navigate(l.page, l.arg)
}

// opens reports whether the row has details.
func (r row) opens() bool {
	return r.domain || len(r.detail) > 0 || len(r.notes) > 0 || len(r.links) > 0
}

// label is the accessible name of a row's line: it stands for the texts in
// the line, so it says all of them.
func (r row) label() string {
	out := r.name
	for _, s := range []string{r.word, r.text} {
		if s != "" {
			out += " · " + s
		}
	}
	return out
}

// idleRow is a line before its first check: what it checks.
func idleRow(id, name, what string) row {
	return row{id: id, name: name, dot: "gray", word: i18n.T("未检测"), text: what, hint: true}
}

// waitingRow is a line whose result is awaited.
func waitingRow(id, name, what string) row {
	return row{id: id, name: name, word: i18n.T("检测中…"), text: what, hint: true}
}

// offRow is a line whose sources are turned off.
func offRow(id, name, what string) row {
	return row{id: id, name: name, dot: "gray", word: i18n.T("未启用"), text: what, hint: true}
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

// ---- the desktop's drawing ----

const (
	rowHeight     = 32 // DESIGN.md §4.3: list row
	serviceHeight = 28 // table row
	dotSlot       = 10
	detailIndent  = 50 // where a row's name starts: 12 + chevron 12 + 8 + dotSlot + 8
)

// nameWidth is the column of the rows' names: the English ones are longer.
func nameWidth() float32 { return byLang(112, 136) }

func byLang(zh, en float32) float32 {
	if i18n.Lang() == i18n.EN {
		return en
	}
	return zh
}

func (p *Page) drawGroup(c *ui.Context, t *ui.Theme, s state, g group, first bool) {
	line := func() { ui.Box(c).Height(1).FillWidth().Shrink(0).Background(t.Border) }
	ui.Column(c.Key(g.id)).Role(ui.RoleGroup).Label(g.title).Children(func() {
		if !first {
			line()
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Height(rowHeight).PaddingX(12).Background(t.Background).Children(func() {
			ui.Text(c, g.title).FontSize(13).FontWeight(600).SingleLine().Shrink(1).Tooltip(g.title)
			hint := ui.Text(c, g.hint).FontSize(11).TextColor(t.TextMuted).SingleLine().Shrink(1).Tooltip(g.hint)
			if g.failed {
				hint.TextColor(env.StatusText(t, t.Danger))
			}
			ui.Spacer(c)
			ui.Text(c, g.summary).FontSize(12).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine().Shrink(0)
			if g.running {
				ui.Box(c).Width(28).Center().Shrink(0).Children(func() { ui.Spinner(c).Size(12, 12).Label(i18n.T("检测中…")) })
				return
			}
			env.Actions(c, func() {
				b := ui.Button(c.Key("again"), "").PaddingX(0).Width(28).Justify(ui.Center).Disabled(g.blocked || s.run.Running).Label(i18n.Tf("只重新检测 %s", g.title)).Tooltip(i18n.T("只重新检测这一组"))
				b.Children(func() { p.e.Kit.Icon(c, "refresh", 13) })
				if b.Clicked() {
					p.runGroup(g.id, s.target)
				}
			})
		})
		line()
		for _, r := range g.rows {
			if r.apart {
				line()
			}
			if r.service {
				p.drawService(c, t, r)
			} else {
				p.drawRow(c, t, r)
			}
		}
	})
}

// drawState draws the dot of a row, or a spinner while its result is awaited.
func (p *Page) drawState(c *ui.Context, r row) {
	ui.Box(c).Size(dotSlot, dotSlot).Center().Shrink(0).Children(func() {
		if r.dot == "" {
			ui.Spinner(c).Size(dotSlot, dotSlot)
			return
		}
		p.e.Kit.Dot(c, r.dot)
	})
}

// drawRow draws a line (chevron, dot, name, state, conclusion) that opens
// its details, with the link to the fix at its end when there is one.
func (p *Page) drawRow(c *ui.Context, t *ui.Theme, r row) {
	line := func(turn float32) { // of the chevron
		ui.Box(c).Size(12, 12).Shrink(0).TextColor(t.TextMuted).Children(func() {
			if r.opens() {
				p.e.Kit.Icon(c, "chevron", 12)
			}
		}).Rotate(turn)
		if r.block {
			ui.Text(c, r.name).FontSize(13).FontWeight(600).FontFeatures("tnum").SingleLine().Shrink(0)
			ui.Text(c, r.text).FontSize(12).TextColor(t.TextMuted).Grow(1).Shrink(1).SingleLine().Tooltip(r.text)
			return
		}
		p.drawState(c, r)
		ui.Text(c, r.name).FontSize(13).FontWeight(500).SingleLine().Width(nameWidth()).Shrink(0)
		if r.word != "" {
			ui.Text(c, r.word).FontSize(12).TextColor(t.TextMuted).SingleLine().Shrink(0)
		}
		tx := ui.Text(c, r.text).FontSize(12).FontFeatures("tnum").Grow(1).Shrink(1).SingleLine().Tooltip(r.text)
		if r.hint {
			tx.TextColor(t.TextMuted)
		}
	}
	ui.Column(c.Key(r.id)).Children(func() {
		var parts ui.CollapsibleParts
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			if r.opens() {
				parts = ui.CollapsibleBase(c.Key("coll"), p.opened(r.id))
				tr := parts.Trigger.Grow(1).Shrink(1).MinWidth(0).Gap(8).PaddingX(12).Height(rowHeight).AlignItems(ui.Center).Label(r.label())
				if tr.Hovered() {
					tr.Background(t.SurfaceHover)
				}
				tr.Children(func() { line(90 * parts.Progress()) })
			} else {
				ui.Row(c).Grow(1).Shrink(1).MinWidth(0).Gap(8).PaddingX(12).Height(rowHeight).AlignItems(ui.Center).Children(func() { line(0) })
			}
			if f := r.fix; f != nil {
				ui.Box(c).Padding(0, 12, 0, 0).Shrink(0).Children(func() { p.e.GoLink(c, f.text, f.label, f.page, f.arg) })
			}
		})
		if !r.opens() {
			return
		}
		parts.Panel(func() {
			ui.Row(c).Padding(2, 12, 10, 0).Children(func() {
				ui.Box(c).Width(detailIndent).Shrink(0)
				ui.Column(c).Gap(6).Grow(1).Shrink(1).MinWidth(0).Children(func() {
					drawConclusion(c, r)
					if r.domain {
						ui.TextInput(c.Key("leakdomain"), &p.leakDomain).Placeholder(i18n.T("附加对比的域名（可选）")).Label(i18n.T("附加对比的域名（可选）")).
							Font("monospace").Width(260).Tooltip(i18n.T("下次检测时与其他域名一起对比三路解析结果"))
					}
					drawDetail(c, t, r, nameWidth())
					for _, l := range r.links {
						b := env.LinkText(c, l.text, l.label).FontSize(12).AlignSelf(ui.Start)
						if b.Clicked() {
							l.follow(p.e)
						}
					}
				})
			})
		})
	})
}

// drawConclusion says the row's text again over its details, whole and to
// be selected: the line may cut it short.
func drawConclusion(c *ui.Context, r row) {
	if r.text != "" && !slices.Contains(r.notes, r.text) {
		ui.Text(c, r.text).FontSize(12).FontFeatures("tnum").Selectable()
	}
}

// drawDetail draws the key-value lines and the remarks of a row, the keys
// in a column keyW wide.
func drawDetail(c *ui.Context, t *ui.Theme, r row, keyW float32) {
	if len(r.detail) > 0 {
		ui.Column(c).Gap(4).Children(func() {
			for _, d := range r.detail {
				ui.Row(c).Gap(8).AlignItems(ui.Start).Children(func() {
					ui.Text(c, d.k).FontSize(12).TextColor(t.TextMuted).Width(keyW).Shrink(0)
					ui.Text(c, d.v).FontSize(12).FontFeatures("tnum").Grow(1).Shrink(1).Basis(0).MinWidth(0).Selectable()
				})
			}
		})
	}
	for _, n := range r.notes {
		ui.Text(c, n).FontSize(12).TextColor(t.TextMuted).Selectable()
	}
}

// drawService draws a service: dot, name, verdict, region, time, note.
func (p *Page) drawService(c *ui.Context, t *ui.Theme, r row) {
	ui.Row(c.Key(r.id)).Gap(8).PaddingX(12).Height(serviceHeight).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Width(12).Shrink(0)
		p.drawState(c, r)
		cell := func(s string, w float32) ui.Element {
			return ui.Text(c, s).FontSize(12).FontFeatures("tnum").TextColor(t.TextMuted).SingleLine().Width(w).Shrink(0)
		}
		ui.Text(c, r.name).FontSize(13).FontWeight(500).SingleLine().Width(nameWidth()).Shrink(0)
		if r.hint {
			ui.Text(c, r.word).FontSize(12).TextColor(t.TextMuted).SingleLine().Shrink(0)
			ui.Text(c, r.text).FontSize(12).TextColor(t.TextMuted).Grow(1).Shrink(1).SingleLine().Tooltip(r.text)
			return
		}
		cell(r.word, byLang(72, 88)).TextColor(t.Text)
		region := cell(r.region, 80)
		if utf8.RuneCountInString(r.region) > 6 { // may be cut
			region.Tooltip(r.region)
		}
		cell(millis(r.millis), 64)
		ui.Text(c, r.text).FontSize(12).TextColor(t.TextMuted).Grow(1).Shrink(1).SingleLine().Tooltip(r.text)
	})
}

// ---- words ----

// list joins names as the language writes a list.
func list(names []string) string { return strings.Join(names, i18n.T("、")) }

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
// the ISO code in English (the geo tables carry no English names).
func countryText(cc string) string {
	if cc == "" {
		return "—"
	}
	if i18n.Lang() == i18n.EN {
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
