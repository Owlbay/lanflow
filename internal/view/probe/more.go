package probe

import (
	"fmt"
	"strings"
	"time"

	"lanflow/internal/i18n"
	"lanflow/internal/ipquality"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// ---- 稳定性与历史 ----

// stabilityRounds is how many rounds 三轮复测 has (app.ProbeStability).
const stabilityRounds = 3

func (s state) moreGroup() group {
	name := i18n.T("稳定性与历史")
	g := group{id: groupMore, title: name + " · " + targetLabel(s.target), name: name, single: true,
		checked: len(s.stable.Samples) > 0 || s.stable.Error != "" || s.history.Samples > 0,
		rows:    []row{s.stabilityRow(), s.historyRow()}}
	// 历史 is of the past anyway: only the line itself is out of date.
	if g.rows[0].old {
		g.summary, g.warn = s.stable.Stale, true
	}
	return g
}

// sameness says whether an address stayed the same, as far as was observed.
type sameness struct {
	valid    int // the observations that got an address
	compared int // those of them compared with an earlier one
	v4, v6   int // different addresses of each family
	changes  int // within a family, and a network
	// Of the direct connection only: how many networks there were, all
	// unknown ones counted as one, and the observations of unknown ones,
	// which are compared with nothing.
	networks, unknown int
}

// text is the fact in words and its dot. An exit with one address of each
// family has not changed. "No change" is said of what was compared only.
func (o sameness) text() (text, dot string) {
	var seen []string
	if o.v4 > 0 {
		seen = append(seen, i18n.Tn(o.v4, "%d 个 IPv4 地址", o.v4))
	}
	if o.v6 > 0 {
		seen = append(seen, i18n.Tn(o.v6, "%d 个 IPv6 地址", o.v6))
	}
	addresses := list(seen)
	switch {
	case o.unknown > 0 && o.networks > 2:
		addresses = i18n.Tf("至少 %d 个网络环境共 %s", o.networks-1, addresses)
	case o.unknown == 0 && o.networks > 1:
		addresses = i18n.Tf("%d 个网络环境共 %s", o.networks, addresses)
	}
	switch {
	case o.changes > 0 && o.networks > 1:
		text, dot = addresses+" · "+i18n.Tn(o.changes, "同一网络内变化 %d 次", o.changes), "orange"
	case o.changes > 0:
		text, dot = addresses+" · "+i18n.Tn(o.changes, "变化 %d 次", o.changes), "orange"
	case o.unknown > 0 && o.unknown == o.valid:
		return addresses + " · " + i18n.T("网络环境未知，无法判断是否变化"), "gray"
	case o.unknown > 0 && (o.v4 > 1 || o.v6 > 1): // they may have come from there
		return addresses + " · " + i18n.Tf("其中 %d 次网络环境未知，无法判断是否变化", o.unknown), "gray"
	case o.compared == 0 && o.networks > 1:
		// Not how many addresses there were: this must fit in the line of the
		// smallest window.
		where := i18n.Tf("%d 个网络环境", o.networks)
		if o.unknown > 0 {
			where = i18n.Tf("%d 次网络环境未知", o.unknown)
		}
		return where + " · " + i18n.T("同一网络、同一地址族的有效观测不足两次，无法比较"), "gray"
	case o.compared == 0:
		return i18n.T("同一地址族的有效观测不足两次，无法比较"), "gray"
	case o.networks > 1:
		text, dot = addresses+" · "+i18n.T("同一网络内没有观察到变化"), "green"
	case o.v4 == 1 && o.v6 == 1:
		return i18n.T("地址未变（IPv4 与 IPv6 各一个）"), "green"
	default:
		return i18n.T("地址未变"), "green"
	}
	if o.unknown > 0 {
		text += " · " + i18n.Tf("其中 %d 次网络环境未知，未参与比较", o.unknown)
	}
	return text, dot
}

func stabilityNote() string {
	return i18n.T("没有测到的一轮不算换过地址，IPv4 与 IPv6 分别比较。")
}

func (s state) stabilityRow() row {
	const id = groupMore + ":stability"
	name, what := i18n.T("三轮复测"), i18n.T("每 15 秒一轮，看出口是否变化")
	rep := s.stable
	sum := ipquality.SumStability(rep.Samples)
	var detail []kv
	for i, m := range rep.Samples {
		v := i18n.T("没有取得出口地址")
		if m.OK {
			v = list(m.IPs) + " · " + millis(m.Millis)
		}
		detail = append(detail, kv{k: i18n.Tf("第 %d 轮", i+1), v: m.At.Format("15:04:05") + " · " + v})
	}
	if rep.Running {
		r := waitingRow(id, name, what)
		r.text = i18n.Tf("已完成 %d / %d 轮，每轮间隔 15 秒", len(rep.Samples), stabilityRounds)
		r.detail, r.notes = detail, []string{stabilityNote()}
		return r
	}

	target := s.target
	act := &link{text: i18n.T("开始|检测"), label: i18n.Tf("开始 %s", name), disabled: s.busy() || !s.reachable(),
		do: func(p *Page) { p.probeStability(target) }}
	r := idleRow(id, name, what)
	if len(rep.Samples) > 0 || rep.Error != "" {
		act.text = i18n.T("重测")
		r = row{id: id, name: name, detail: detail}
		if !rep.CheckedAt.IsZero() {
			r.detail = append(r.detail, kv{k: i18n.T("复测时间"), v: env.FmtDateTime(rep.CheckedAt)})
		}
		switch {
		case sum.Valid > 0:
			fact, dot := sameness{valid: sum.Valid, compared: compared(sum), v4: sum.DistinctIPv4, v6: sum.DistinctIPv6, changes: sum.Changes}.text()
			r.dot = dot
			var parts []string
			if rep.Error != "" { // stopped
				parts = append(parts, rep.Error)
			}
			rounds := i18n.Tn(sum.Valid, "%d 轮有效", sum.Valid)
			if n := len(rep.Samples); n > sum.Valid {
				rounds = i18n.Tf("%d 轮中 %d 轮有效", n, sum.Valid)
			}
			took := millis(sum.MinMillis)
			if sum.MaxMillis != sum.MinMillis {
				took = fmt.Sprintf("%d–%d ms", sum.MinMillis, sum.MaxMillis)
			}
			r.text = strings.Join(append(parts, rounds, fact, took), " · ")
			r.notes = []string{stabilityNote()}
		case len(rep.Samples) == stabilityRounds:
			r.dot, r.word, r.text = "red", i18n.T("未取得"), noAddressWhy(rep.Error)
		default:
			r.dot, r.word, r.text, r.hint = "gray", i18n.T("未知"), rep.Error, true
		}
	}
	if why := staleWhy(rep.Stale, rep.Running); why != "" && (len(rep.Samples) > 0 || rep.Error != "") {
		r.outdate()
		r.notes = append([]string{staleText(why)}, r.notes...)
	}
	r.act = act
	return r
}

// compared is how many of the rounds had an earlier one of the same family.
func compared(sum ipquality.Stability) int {
	first := 0
	if sum.DistinctIPv4 > 0 {
		first++
	}
	if sum.DistinctIPv6 > 0 {
		first++
	}
	return max(0, sum.Valid-first)
}

// historyRow is what is recorded of the exit, also after recording was
// turned off: the records stay until they are cleared or expire.
func (s state) historyRow() row {
	const id = groupMore + ":history"
	name, what := i18n.T("历史"), i18n.T("只记在本机，可随时清除")
	h := s.history
	var r row
	switch {
	case h.Samples == 0 && s.set.History:
		return row{id: id, name: name, dot: "gray", word: i18n.T("暂无记录"), text: i18n.T("每次检测和复测后各记一条"), hint: true, notes: []string{i18n.T("记录保留 30 天，不存 IP 地址。")}}
	case h.Samples == 0:
		return offRow(id, name, what, historyOn)
	}
	// Until now, not until the last record: "in 22 days" is said today.
	days := max(1, int(time.Since(h.First).Hours()/24+0.5))
	if h.Valid == 0 {
		r = row{id: id, name: name, dot: "gray", text: i18n.Tn(days, "%d 天内检测 %s，都没有取得出口地址", days, i18n.Tn(h.Samples, "%d 次|检测", h.Samples)), hint: true}
	} else {
		fact, dot := sameness{valid: h.Valid, compared: h.Compared, v4: h.DistinctIPv4, v6: h.DistinctIPv6,
			changes: h.IPChanges, networks: h.Networks, unknown: h.UnknownNetwork}.text()
		parts := []string{i18n.Tn(days, "%d 天内 %s", days, i18n.Tn(h.Valid, "%d 次有效观测", h.Valid)), fact}
		if h.ASNChanges > 0 {
			parts = append(parts, i18n.Tf("ASN 变化 %d 次", h.ASNChanges))
		}
		if h.KindChanges > 0 {
			parts = append(parts, i18n.Tf("网络类型变化 %d 次", h.KindChanges))
		}
		if h.ASNChanges+h.KindChanges > 0 {
			dot = "orange"
		}
		r = row{id: id, name: name, dot: dot, text: strings.Join(parts, " · ")}
	}
	if !s.set.History {
		r.dot, r.word, r.act = "gray", i18n.T("已停止记录"), turnOn(name, historyOn)
	}
	r.detail = []kv{
		{k: i18n.T("记录时间"), v: env.FmtDateTime(h.First) + " – " + env.FmtDateTime(h.Last)},
	}
	if h.Valid > 0 && h.Valid < h.Samples {
		r.detail = append(r.detail, kv{k: i18n.T("有效观测"), v: fmt.Sprintf("%d / %d", h.Valid, h.Samples)})
	}
	for _, p := range h.Recent {
		r.detail = append(r.detail, kv{k: env.FmtDateTime(p.At), v: pointText(p)})
	}
	r.notes = []string{historyNote()}
	r.links = []link{{text: i18n.T("清除历史…"), danger: true, do: func(p *Page) { p.clearHistory("") }}}
	return r
}

func historyNote() string {
	return i18n.T("列出最近 20 条，记录保留 30 天。不存 IP 地址，编号相同就是同一个地址。变化只在同一地址族、同一网络内比较。")
}

func historyOn(set *model.ProbeSettings) { set.History = true }

// pointText is one record. Neither a missing score nor an unknown type is
// written as one.
func pointText(p model.HistoryPoint) string {
	if !p.OK {
		return i18n.T("没有取得出口地址")
	}
	parts := []string{i18n.Tf("地址 %d（IPv%d）", p.Addr, p.Family)}
	if p.ASN != "" {
		parts = append(parts, p.ASN)
	}
	if p.Country != "" {
		parts = append(parts, countryText(p.Country))
	}
	if p.Kind == model.IPKindConflict {
		parts = append(parts, i18n.T("网络类型不一致"))
	} else if p.Kind != "" {
		parts = append(parts, kindText(p.Kind))
	}
	if p.IPPure != nil {
		parts = append(parts, fmt.Sprintf("IPPure %d", *p.IPPure))
	}
	if p.IPQuery != nil {
		parts = append(parts, fmt.Sprintf("IPQuery %d", *p.IPQuery))
	}
	return strings.Join(parts, " · ")
}
