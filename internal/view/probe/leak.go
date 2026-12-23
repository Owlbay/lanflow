package probe

import (
	"strings"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// ---- 本机泄漏 ----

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
	g := group{id: groupLeak, title: i18n.T("本机泄漏"), hint: i18n.T("查本机，与所选出口无关"), summary: i18n.T("未检测"),
		running: lk.Checking, blocked: !s.coreRunning(), checked: len(lk.Items) > 0}
	// The hosts of the trace over IPv6, STUN (netx.STUNServers) and the DNS
	// comparison (leakPublicDNS in package app).
	g.asks = i18n.T("由本机直接访问 Cloudflare、Google STUN 和公共 DNS（223.5.5.5），对方可能看到本机公网 IP")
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
	ok, attention := 0, 0
	for _, r := range leakLines() {
		it, has := items[r.id]
		r.domain = r.id == model.LeakItemDNSCmp
		switch {
		case lk.Checking:
			r.dot, r.word = "", i18n.T("检测中…")
		case has:
			r.dot, r.word = leakState(it.Status)
			r.text, r.hint = it.Summary, false
			for _, d := range it.Rows {
				r.detail = append(r.detail, kv{k: d.Label, v: d.Value})
			}
			if it.Detail != "" {
				r.notes = []string{it.Detail}
			}
			if key := leakFix(it, s.st.TUN); key != "" {
				place := env.SettingsPlace(key)
				r.fix = &link{text: i18n.Tf("前往%s", place), label: i18n.Tf("%s：前往%s", r.name, place), page: env.Settings, arg: key}
			}
			switch it.Status {
			case model.LeakOK:
				ok++
			case model.LeakWarn, model.LeakFail:
				attention++
			}
			if !s.coreRunning() { // it was so while the core ran
				r.dot, r.word, r.hint = "gray", i18n.Tf("上次：%s", r.word), true
			}
		}
		r.id = "leak:" + r.id
		g.rows = append(g.rows, r)
	}
	switch {
	case !s.coreRunning():
		g.summary = i18n.T("需要内核运行")
		if g.checked && !lk.Checking && !lk.CheckedAt.IsZero() {
			g.summary += " · " + i18n.Tf("上次检查于 %s", env.FmtDateTime(lk.CheckedAt))
		}
	case lk.Checking:
		g.summary = ""
	case g.checked:
		var parts []string
		if ok > 0 {
			parts = append(parts, i18n.Tf("%d 项正常", ok))
		}
		if attention > 0 {
			parts = append(parts, i18n.Tf("%d 项需注意", attention))
		}
		if !lk.CheckedAt.IsZero() {
			parts = append(parts, lk.CheckedAt.Format("15:04:05"))
		}
		g.summary = strings.Join(parts, " · ")
	}
	return g
}

// leakFix is the Settings tab (settings tabKeys) where what a leak item
// found can be fixed, "" when it is fine or nothing in Lanflow fixes it.
// The DNS items' advice is TUN or 自动设置系统 DNS (both in 设置 › TUN);
// IPv6 needs TUN turned on (TUN), or with TUN already on, its IPv6 and
// route settings (高级). WebRTC is a browser matter beyond TUN: no link.
func leakFix(it model.LeakItem, tun bool) string {
	if it.Status != model.LeakWarn && it.Status != model.LeakFail {
		return ""
	}
	switch it.Name {
	case "DNS", model.LeakItemDNSCmp:
		return "tun"
	case "IPv6":
		if tun {
			return "advanced"
		}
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
