package probe

import (
	"fmt"
	"slices"
	"strings"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// verdict is what the card at the top of the page says: what the exit looks
// like from the outside, and four figures. It is made of the same results as
// the lines below it and says nothing they do not: what is awaited, was not
// measured or belongs to an earlier check is never shown as a conclusion.
type verdict struct {
	country string // whose flag stands before the address, "" = none
	title   string
	address bool   // title is an address
	sub     string // where it is and whose, or what to do
	busy    bool   // the address is awaited
	tags    []tag
	partial string // more is to come by itself, "" when not
	stale   string // the address is from before: why it is out of date, "" when it is not
	cells   []cell // 本机泄漏, IP 风险, 服务解锁, 连接耗时
}

// tag is a fact that affects the use of the exit; kind is that of Kit.Tag.
type tag struct{ text, kind string }

// cell is one figure.
type cell struct {
	name, value, unit string
	kind              string // "orange" or "red" when it needs attention
	note              string // who says so, what else there is, or why there is no figure
	busy              bool   // the figure is awaited
	more              bool   // the note has a remark on all of it: a line more
}

// label is the accessible name of the cell.
func (l cell) label() string {
	value := l.value
	if l.unit != "" {
		value += " " + l.unit
	}
	if l.busy {
		value = ""
	}
	return join(l.name, value, l.note)
}

// noCell has no figure because of why.
func noCell(name, why string) cell { return cell{name: name, value: "—", note: why} }

func busyCell(name, note string) cell {
	if note == "" {
		note = i18n.T("检测中…")
	}
	return cell{name: name, note: note, busy: true}
}

func (s state) verdict() verdict {
	v := s.identity()
	v.cells = []cell{s.leakCell(), s.riskCell(), s.unlockCell(), s.timingCell()}
	return v
}

// identity is the left part: the main address, or why there is none.
func (s state) identity() verdict {
	name := targetLabel(s.target)
	if len(s.ip.Addresses) > 0 {
		a := s.ip.Addresses[0]
		v := verdict{title: a.IP, address: true, sub: join(placeText(a.Place), orgText(a.Local.ASN, a.Local.ISP))}
		if a.Place != nil {
			v.country = a.Place.Country
		}
		if why := s.exitStale(); why != "" {
			v.stale = staleText(why)
			return v
		}
		v.tags = s.tags()
		if len(s.ip.ListsPending) > 0 {
			v.partial = i18n.T("初步结论，名单下载后自动补全")
		}
		return v
	}
	switch {
	case s.ip.Running:
		return verdict{title: i18n.Tf("正在检测 %s", name), sub: i18n.T("正在取得出口地址…"), busy: true}
	case s.hasIP:
		// The report's error starts with the same words as the title.
		why := strings.TrimPrefix(s.ip.Error, i18n.Tf("没有取得出口地址：%s", ""))
		if last := s.ip.LastKnown; last != nil {
			why = i18n.Tf("上次测到 %s（%s），本轮未确认", last.IP, clock(s.ip.LastKnownAt))
		}
		v := verdict{title: i18n.T("本轮没有取得出口地址"), sub: why}
		if why := s.exitStale(); why != "" {
			v.stale = staleText(why)
		}
		return v
	}
	v := verdict{title: i18n.Tf("还没有检测 %s", name)}
	if s.hasUnlock || s.hasReach { // those were, by themselves
		v.title = i18n.Tf("还没有检测 %s 的出口 IP", name)
	}
	services := len(unlockLines())
	if s.set.MoreServices {
		services += len(reachLines())
	}
	switch {
	case s.missing:
		v.sub = i18n.T("选择其他出口后再检测。")
	case !s.reachable():
		v.sub = i18n.T("启动内核后再检测，或选择直连。")
	case !s.coreRunning():
		v.sub = i18n.Tf("点「开始检测」，查出口 IP 和 %d 项服务；本机泄漏需要内核运行。", services)
	default:
		v.sub = i18n.Tf("点「开始检测」，一次查完本机泄漏、出口 IP 和 %d 项服务。", services)
	}
	return v
}

// tags are the facts about the addresses that affect the use of the exit, the
// main address first; what is said of another one only says so. Nothing is
// put there for being fine.
func (s state) tags() (out []tag) {
	add := func(text, kind string) {
		if !slices.ContainsFunc(out, func(t tag) bool { return t.text == text }) {
			out = append(out, tag{text, kind})
		}
	}
	if _, more := several(s.ip.Addresses); more {
		add(i18n.Tf("%d 个出口地址", len(s.ip.Addresses)), "orange")
	}
	if same := s.ip.DirectSame; same != nil && *same {
		add(i18n.T("与直连地址相同"), "orange")
	}
	x := exit{rep: s.ip}
	var main []tag
	for i, a := range s.ip.Addresses {
		ts := x.tagsOf(a)
		if i == 0 {
			main = ts
			for _, t := range ts {
				add(t.text, t.kind)
			}
			continue
		}
		for _, t := range ts {
			if t.kind != "gray" && !slices.Contains(main, t) {
				add(i18n.Tf("其他地址：%s", t.text), t.kind)
			}
		}
	}
	return out
}

func (x exit) tagsOf(a model.ExitAddress) (out []tag) {
	on := func(id string) bool {
		return slices.ContainsFunc(a.Lists, func(h model.ListHit) bool { return h.List == id })
	}
	if on("tor") {
		out = append(out, tag{i18n.T("在 Tor 名单中"), "red"})
	}
	if on("drop") {
		out = append(out, tag{i18n.T("在 Spamhaus DROP 中"), "red"})
	}
	switch a.Kind {
	case model.IPKindDatacenter:
		out = append(out, tag{kindText(a.Kind), "orange"})
	case model.IPKindConflict:
		out = append(out, tag{i18n.T("网络类型不一致"), "orange"})
	case model.IPKindResidential, model.IPKindMobile, model.IPKindISP:
		out = append(out, tag{kindText(a.Kind), "gray"})
	}
	if a.Region == model.RegionDiffer {
		out = append(out, tag{i18n.T("地区不一致"), "orange"})
	}
	var marks []string
	for _, source := range riskSources {
		if f, ok := x.saw(a, source); ok {
			for _, m := range riskMarks(f) {
				if !slices.Contains(marks, m) {
					marks = append(marks, m)
				}
			}
		}
	}
	if len(marks) > 0 {
		out = append(out, tag{i18n.Tf("被标记为 %s", list(marks)), "orange"})
	}
	return out
}

// ---- the figures ----

func (s state) leakCell() cell {
	name := i18n.T("本机泄漏")
	n := s.leakTally()
	switch {
	case !s.coreRunning(): // what there may be is from before
		return noCell(name, i18n.T("需要内核运行"))
	case s.leak.Checking:
		return busyCell(name, "")
	case s.leak.Stale != "" && len(s.leak.Items) > 0:
		return noCell(name, s.leak.Stale)
	case s.leak.Error != "":
		return noCell(name, s.leak.Error)
	case n == leakTally{}:
		return noCell(name, i18n.T("未检测"))
	}
	l := n.cell(name)
	if s.leak.Notice != "" {
		l.note, l.more = join(firstSentence(s.leak.Notice), l.note), true
	}
	return l
}

// firstSentence is what there is room for of a notice that is shown whole
// elsewhere.
func firstSentence(s string) string {
	s, _, _ = strings.Cut(s, i18n.T("。|句间"))
	return strings.TrimSuffix(s, i18n.T("。"))
}

func (n leakTally) cell(name string) cell {
	open := unconfirmed(n.open)
	if bad := n.warn + n.fail; bad > 0 {
		l := cell{name: name, value: fmt.Sprint(bad), unit: i18n.T("项需注意"), kind: "orange", note: open}
		if n.fail > 0 {
			l.kind = "red"
		}
		if n.ok > 0 {
			l.note = join(i18n.Tf("%d 项正常", n.ok), open)
		}
		return l
	}
	if n.ok == 0 {
		return noCell(name, open)
	}
	fine := i18n.Tf("%d 项正常", n.ok)
	if n.open > 0 { // the rest being fine is not the news
		return cell{name: name, value: fmt.Sprint(n.open), unit: i18n.T("项未确认"), note: fine}
	}
	return cell{name: name, value: i18n.T("正常"), note: fine}
}

// riskCell shows the highest score any source gave, never one made of
// several, and under it whose it is and what the others say.
func (s state) riskCell() cell {
	name := i18n.T("IP 风险")
	switch {
	case !s.hasIP:
		return noCell(name, i18n.T("未检测"))
	case s.exitStale() != "":
		return noCell(name, s.exitStale())
	case len(s.ip.Addresses) == 0 && !s.ip.Running:
		return noCell(name, i18n.T("没有出口地址"))
	}
	x := exit{rep: s.ip, set: s.set}
	var marks, scores, bad []string
	top, whose, waiting, off := -1, "", false, 0
	facts := []model.SourceFact{}
	for _, source := range riskSources {
		f, ok := x.fact(source)
		switch {
		case !ok:
		case f.Status == model.SourcePending:
			waiting = true
		case f.Status == model.SourceOff:
			off++
		case f.Status != model.SourceOK:
			bad = append(bad, source+" "+sourceState(f))
		default:
			facts = append(facts, f)
			if m := riskMarks(f); len(m) > 0 {
				marks = append(marks, i18n.Tf("%s 标记为 %s", source, list(m)))
			}
			if f.Score != nil && *f.Score > top {
				top, whose = *f.Score, source
			}
		}
	}
	about := func(f model.SourceFact) string { // which address it is about
		if len(s.ip.Addresses) > 1 && f.IP != s.ip.Addresses[0].IP {
			return i18n.Tf("%s（其他地址）", f.Source)
		}
		return f.Source
	}
	for _, f := range facts {
		switch {
		case f.Source == whose:
			scores = slices.Insert(scores, 0, about(f))
		case f.Score != nil:
			scores = append(scores, fmt.Sprintf("%s\u00a0%d", about(f), *f.Score)) // on one line
		default:
			scores = append(scores, i18n.Tf("%s 未评分", about(f)))
		}
	}
	tor := slices.ContainsFunc(s.ip.Addresses, func(a model.ExitAddress) bool {
		return slices.ContainsFunc(a.Lists, func(h model.ListHit) bool { return h.List == "tor" })
	})
	if tor {
		marks = append([]string{i18n.T("命中 Tor 名单")}, marks...)
	}
	l := noCell(name, "")
	if top >= 0 {
		l.value, l.unit = fmt.Sprint(top), "/ 100"
	}
	l.note = join(append(append(marks, scores...), bad...)...)
	switch {
	case tor || top >= 70:
		l.kind = "red"
	case len(marks) > 0 || top >= 35:
		l.kind = "orange"
	}
	switch {
	case waiting && top < 0 && len(marks) == 0:
		return busyCell(name, "")
	case waiting:
		l.note = join(l.note, i18n.T("其余检测中…"))
	case l.note == "" && off > 0:
		l.note = i18n.T("未启用")
	case l.note == "" && s.ip.Running:
		return busyCell(name, "")
	case l.note == "":
		l.note = i18n.T("没有给出评分")
	}
	return l
}

func (s state) unlockCell() cell {
	name := i18n.T("服务解锁")
	n := tally(s.unlock)
	switch {
	case s.hasUnlock && !s.unlock.Running && s.unlock.Stale != "":
		return noCell(name, s.unlock.Stale)
	case s.unlock.Error != "":
		return noCell(name, s.unlock.Error)
	case s.unlock.Running && n.all > 0:
		return busyCell(name, i18n.Tf("已完成 %d / %d", s.unlock.Done, n.all))
	case s.unlock.Running:
		return busyCell(name, "")
	case !s.hasUnlock || n.all == 0:
		return noCell(name, i18n.T("未检测"))
	case n.open == n.all:
		return noCell(name, i18n.T("未测到"))
	}
	l := cell{name: name, value: fmt.Sprint(n.usable), unit: fmt.Sprintf("/ %d", n.all)}
	var notes []string
	for _, part := range []struct {
		n    int
		text string
	}{{n.no, i18n.T("%d 项不可用")}, {n.partial, i18n.T("%d 项部分可用")}, {n.open, i18n.T("%d 项未确认")}} {
		if part.n > 0 {
			notes = append(notes, strings.ReplaceAll(fmt.Sprintf(part.text, part.n), " ", "\u00a0")) // each on one line
		}
	}
	if l.note = join(notes...); l.note == "" {
		l.note = i18n.T("全部可用")
	}
	if n.usable == 0 && n.no > 0 {
		l.kind = "red"
	}
	return l
}

func (s state) timingCell() cell {
	name := i18n.T("连接耗时")
	if why := s.exitStale(); why != "" {
		return noCell(name, why)
	}
	for _, f := range (exit{rep: s.ip}).main() { // Cloudflare's comes first
		if f.Status == model.SourceOK && f.Timing != nil && f.Timing.Setup > 0 {
			return cell{name: name, value: fmt.Sprint(f.Timing.Setup), unit: "ms", note: i18n.Tf("首字节 %d ms", f.Timing.FirstByte)}
		}
	}
	switch {
	case s.ip.Running:
		return busyCell(name, "")
	case !s.hasIP:
		return noCell(name, i18n.T("未检测"))
	}
	return noCell(name, i18n.T("本轮没有测到"))
}
