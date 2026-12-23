package probe

import (
	"slices"
	"strings"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// ---- 本机泄漏 ----

// leakAsks says whom 本机泄漏 contacts.
func leakAsks() string {
	return i18n.T("本机泄漏由本机直接访问 Cloudflare、Google STUN 和公共 DNS（223.5.5.5），对方可能看到本机公网 IP。")
}

// leakLines are the checks shown, in order. The service's IP 类型 item is
// left out: the 出口 IP group says the same.
func leakLines() []row {
	return []row{
		idleRow("DNS", "DNS", i18n.T("域名查询是否绕过代理")),
		idleRow("IPv6", "IPv6", i18n.T("IPv6 流量是否绕过代理")),
		idleRow(model.LeakItemWebRTC, "WebRTC", i18n.T("浏览器是否会暴露真实 IP")),
		idleRow(model.LeakItemDNSCmp, i18n.T("DNS 对比"), i18n.T("系统、内核与公共 DNS 的结果是否一致")),
	}
}

func (s state) leakGroup() group {
	lk := s.leak
	name := i18n.T("本机泄漏")
	g := group{id: groupLeak, title: name, name: name, hint: i18n.T("查本机，与所选出口无关"), about: i18n.T("与所选出口无关"), summary: i18n.T("未检测"),
		running: lk.Checking, blocked: !s.coreRunning(), checked: len(lk.Items) > 0}
	// The hosts of the trace over IPv6, STUN (netx.STUNServers) and the DNS
	// comparison (leakPublicDNS in package app).
	g.asks = strings.TrimSpace(leakAsks())
	if lk.Error != "" {
		g.hint, g.failed = lk.Error, true
	}
	if !lk.CheckedAt.IsZero() {
		g.at = lk.CheckedAt.Format(reportTime)
	}
	items := map[string]model.LeakItem{}
	for _, it := range lk.Items {
		items[it.Name] = it
	}
	for _, r := range leakLines() {
		it, has := items[r.id]
		r.domain = r.id == model.LeakItemDNSCmp
		switch {
		case lk.Checking:
			r = waitingRow(r.id, r.name, r.text)
			r.domain = r.id == model.LeakItemDNSCmp
		case has:
			r.dot, r.word = leakState(it.Status)
			r.text, r.hint, r.quiet = it.Summary, false, it.Status == model.LeakOK || it.Status == model.LeakWarn
			for _, d := range it.Rows {
				r.detail = append(r.detail, kv{k: d.Label, v: d.Value})
			}
			if it.Detail != "" {
				r.notes = []string{it.Detail}
			}
			if key := leakFix(it, s.st.TUN, s.mobile); key != "" {
				place := env.SettingsPlace(key)
				r.fix = &link{text: i18n.Tf("前往%s", place), short: leakFixShort(key), label: i18n.Tf("%s：前往%s", r.name, place), page: env.Settings, arg: key}
			}
			if !s.coreRunning() || lk.Stale != "" { // it was so then
				r.dot, r.word, r.hint, r.quiet = "gray", i18n.Tf("上次：%s", r.word), true, false
			}
		}
		r.id = "leak:" + r.id
		g.rows = append(g.rows, r)
	}
	switch {
	case !s.coreRunning():
		g.about, g.summary = "", i18n.T("需要内核运行")
		if g.checked && !lk.Checking && !lk.CheckedAt.IsZero() {
			g.summary += " · " + i18n.Tf("上次检查于 %s", clock(lk.CheckedAt))
		}
	case lk.Checking:
		g.summary = ""
	case g.checked: // how many are fine is in the verdict
		g.summary = join(unconfirmed(s.leakTally().open), clock(lk.CheckedAt))
	}
	if !lk.Checking && g.checked {
		g.notice = lk.Notice
	}
	if s.coreRunning() {
		g.outdate(staleWhy(lk.Stale, lk.Checking))
	} else { // that the core must run comes first
		g.stale = staleWhy(lk.Stale, lk.Checking)
	}
	return g
}

// unconfirmed says that n lines came to no conclusion, "" for none.
func unconfirmed(n int) string {
	if n == 0 {
		return ""
	}
	return i18n.Tf("%d 项未确认", n)
}

// leakTally counts the checks shown by what they found.
type leakTally struct{ ok, warn, fail, open int }

func (s state) leakTally() (n leakTally) {
	shown := leakLines()
	for _, it := range s.leak.Items {
		switch {
		case !slices.ContainsFunc(shown, func(r row) bool { return r.id == it.Name }):
		case it.Status == model.LeakOK:
			n.ok++
		case it.Status == model.LeakWarn:
			n.warn++
		case it.Status == model.LeakFail:
			n.fail++
		default:
			n.open++
		}
	}
	return n
}

// leakFixShort is the link to the Settings tab key in a line of the page.
func leakFixShort(key string) string {
	if key == "tun" {
		return i18n.T("TUN 设置")
	}
	return i18n.T("高级设置")
}

// leakFix is the Settings tab (settings tabKeys) where what a leak item
// found can be fixed, "" when it is fine or nothing in Lanflow fixes it.
// The DNS items' advice is TUN or 自动设置系统 DNS (both in 设置 › TUN);
// IPv6 needs TUN turned on (TUN), or with TUN already on, its IPv6 and
// route settings (高级). WebRTC is a browser matter beyond TUN: no link.
// iOS and Android have no 设置 › TUN: their VPN always carries all traffic.
func leakFix(it model.LeakItem, tun, mobile bool) string {
	if it.Status != model.LeakWarn && it.Status != model.LeakFail {
		return ""
	}
	switch {
	case it.Name == "IPv6" && tun:
		return "advanced"
	case mobile:
		return ""
	case it.Name == "IPv6", it.Name == "DNS", it.Name == model.LeakItemDNSCmp:
		return "tun"
	}
	return ""
}

// leakState is the dot and the word of a leak item's status.
func leakState(status string) (dot, word string) {
	switch status {
	case model.LeakOK:
		return "green", i18n.T("正常")
	case model.LeakWarn:
		return "orange", i18n.T("部分")
	case model.LeakFail:
		return "red", i18n.T("泄漏")
	case model.LeakSkipped:
		return "gray", i18n.T("跳过")
	case model.LeakUnknown:
		return "gray", i18n.T("未确认")
	}
	return "gray", i18n.T("未检测")
}
