package env

import (
	"fmt"
	"strings"
	"time"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// FmtSpeed formats bytes per second: "0 B/s", "12.4 KB/s", "1.23 MB/s".
func FmtSpeed(b int64) string { return FmtBytes(b) + "/s" }

// FmtInt formats a count with thousands separators ("20,119"), for
// request and rule counts beside the tabular figures (docs/design.md §3.2).
func FmtInt(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := fmt.Sprint(n)
	if len(s) > 3 {
		var b []byte
		pre := len(s) % 3
		if pre > 0 {
			b = append(b, s[:pre]...)
		}
		for i := pre; i < len(s); i += 3 {
			if len(b) > 0 {
				b = append(b, ',')
			}
			b = append(b, s[i:i+3]...)
		}
		s = string(b)
	}
	if neg {
		return "-" + s
	}
	return s
}

// FmtBytes formats a size with 1024 steps and one decimal from KB up, at
// every magnitude ("1.0 GB", not "1.02 GB"; docs/design.md §10).
func FmtBytes(b int64) string {
	switch {
	case b < 1024:
		return fmt.Sprintf("%d B", b)
	case b < 1<<20:
		return fmt.Sprintf("%.1f KB", float64(b)/1024)
	case b < 1<<30:
		return fmt.Sprintf("%.1f MB", float64(b)/(1<<20))
	case b < 1<<40:
		return fmt.Sprintf("%.1f GB", float64(b)/(1<<30))
	default:
		return fmt.Sprintf("%.1f TB", float64(b)/(1<<40))
	}
}

// FmtGB formats bytes as GB with one decimal, without unit ("32.5").
func FmtGB(b int64) string { return fmt.Sprintf("%.1f", float64(b)/(1<<30)) }

// FmtDelay formats a delay for plain text.
func FmtDelay(ms int, testing bool) string {
	switch {
	case testing:
		return "…"
	case ms < 0:
		return i18n.T("超时")
	case ms == 0:
		return "—"
	default:
		return fmt.Sprintf("%d ms", ms)
	}
}

// DelayKind returns "green", "orange", "red" or "gray" for a delay.
func DelayKind(ms int) string {
	switch {
	case ms == 0:
		return "gray"
	case ms < 0 || ms > 800:
		return "red"
	case ms > 300:
		return "orange"
	default:
		return "green"
	}
}

// FmtDuration formats a duration as "0:05", "2:13", "1:02:03".
func FmtDuration(d time.Duration) string {
	s := int(d.Seconds())
	h, m, sec := s/3600, s%3600/60, s%60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, sec)
	}
	return fmt.Sprintf("%d:%02d", m, sec)
}

// FmtAgo formats a past time: "刚刚", "5 分钟前", "今天 10:21", "昨天", "2026-11-01"; "—" for zero.
func FmtAgo(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	d := time.Since(t)
	now := time.Now()
	switch {
	case d < time.Minute:
		return i18n.T("刚刚")
	case d < time.Hour:
		return i18n.Tf("%d 分钟前", int(d.Minutes()))
	case t.YearDay() == now.YearDay() && t.Year() == now.Year():
		return i18n.Tf("今天 %s", t.Format("15:04"))
	case sameDay(t, now.AddDate(0, 0, -1)):
		return i18n.T("昨天")
	default:
		return FmtDate(t)
	}
}

// FmtDate formats a date in the language shown: "2026-11-01" in Chinese,
// "Nov 1, 2026" in English, "2026/11/01" in Japanese, "2026. 11. 1." in
// Korean.
func FmtDate(t time.Time) string {
	switch i18n.Lang() {
	case i18n.EN:
		return t.Format("Jan 2, 2006")
	case i18n.JA:
		return t.Format("2006/01/02")
	case i18n.KO:
		return t.Format("2006. 1. 2.")
	}
	return t.Format("2006-01-02")
}

// FmtDateTime is FmtDate with the time of day (24-hour, as everywhere in
// the app): "2026-11-01 10:21", "Nov 1, 2026 10:21".
func FmtDateTime(t time.Time) string {
	return FmtDate(t) + " " + t.Format("15:04")
}

// RuleTypeName returns the localized name of a custom rule type.
func RuleTypeName(t string) string {
	switch t {
	case "DOMAIN-SUFFIX":
		return i18n.T("域名后缀")
	case "DOMAIN":
		return i18n.T("完整域名")
	case "DOMAIN-KEYWORD":
		return i18n.T("域名关键字")
	case "IP-CIDR":
		return i18n.T("IP 段")
	case "PROCESS-NAME":
		return i18n.T("进程名")
	}
	return ""
}

// TargetName shows DIRECT/REJECT in Chinese.
func TargetName(t string) string {
	switch t {
	case "DIRECT":
		return i18n.T("直连")
	case "REJECT":
		return i18n.T("拒绝")
	}
	return t
}

// GroupTypeName returns the localized display name of a proxy group type.
func GroupTypeName(t model.GroupType) string {
	switch t {
	case model.GroupSelect:
		return i18n.T("选择")
	case model.GroupURLTest:
		return i18n.T("自动测速")
	case model.GroupFallback:
		return i18n.T("故障转移")
	case model.GroupLoadBalance:
		return i18n.T("负载均衡")
	case model.GroupRelay:
		return i18n.T("链式代理")
	default:
		return string(t)
	}
}

// ProtoName is how a node's type is written: the core says Vmess and Vless,
// and a configuration has them in small letters. The model's own value stays.
func ProtoName(typ string) string {
	switch strings.ToLower(typ) {
	case "vmess":
		return "VMess"
	case "vless":
		return "VLESS"
	}
	return typ
}

// sameDay reports whether a and b fall on the same calendar day, so that
// "yesterday" also holds across a year boundary.
func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}
