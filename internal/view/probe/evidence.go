package probe

import (
	"fmt"
	"net/http"
	"net/netip"
	"slices"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// ---- what the verdict of a service rests on ----

// webMatch is how the exit a website sees compares with the usual one, that
// of 出口 IP.
type webMatch int

const (
	webNotCompared webMatch = iota // a report is out of date, on its way or missing
	webSame
	webDiffers
	webOtherRun // differs, but the exit was measured in another run and may have changed since
	webNoFamily // 出口 IP has no address of the same family
)

// webExit is the exit as the website of a service sees it.
type webExit struct {
	ip, country  string
	match        webMatch
	usual, place string // the usual address of the same family and its country, where there is one
}

// webExits compares, by service, the exits the websites in unlock saw with
// the addresses of ip, the report on the same exit; nil = there is none.
func webExits(unlock model.UnlockReport, ip *model.IPReport) map[string]webExit {
	out := map[string]webExit{}
	for _, res := range unlock.Results {
		for _, e := range res.Evidence {
			if e.Kind == model.EvidenceExit && e.IP != "" {
				w := webExit{ip: e.IP, country: e.Country}
				if ip != nil && !unlock.Running && !ip.Running && unlock.Stale == "" && ip.Stale == "" {
					w.compare(ip.Addresses, unlock.Round != 0 && unlock.Round == ip.Round)
				}
				out[res.Service] = w
			}
		}
	}
	return out
}

// compare sets how w compares with addrs, sameRun saying whether they were
// measured in the same run. Only those of its family count: a dual-stack exit
// is reached over IPv4 at one time and over IPv6 at another.
func (w *webExit) compare(addrs []model.ExitAddress, sameRun bool) {
	addrs = slices.DeleteFunc(slices.Clone(addrs), func(a model.ExitAddress) bool { return family(a.IP) != family(w.ip) })
	if len(addrs) == 0 {
		w.match = webNoFamily
		return
	}
	w.usual = addrs[0].IP
	if pl := addrs[0].Place; pl != nil {
		w.place = pl.Country
	}
	switch {
	case slices.ContainsFunc(addrs, func(a model.ExitAddress) bool { return sameIP(a.IP, w.ip) }):
		w.match = webSame
	case sameRun:
		w.match = webDiffers
	default:
		w.match = webOtherRun
	}
}

func sameIP(a, b string) bool {
	x, errX := netip.ParseAddr(a)
	y, errY := netip.ParseAddr(b)
	return errX == nil && errY == nil && x.Unmap() == y.Unmap()
}

// text is the comparison in the details, "" when there is none.
func (w webExit) text() string {
	switch w.match {
	case webSame:
		return i18n.T("与常规出口相同")
	case webDiffers:
		if w.place == "" {
			return i18n.Tf("与常规出口 %s 不同", w.usual)
		}
		return i18n.Tf("与常规出口 %s（%s）不同", w.usual, countryText(w.place))
	case webOtherRun:
		return i18n.Tf("与上次测到的 %s 不同，两组不是同一次检测，出口可能已经变化", w.usual)
	case webNoFamily:
		return i18n.Tf("出口 IP 没有测到 %s 地址，无法比较", family(w.ip))
	}
	return ""
}

// apart says under the tiles that the website sees another exit than the usual
// one, each with its country, where that is known.
func (w webExit) apart() string {
	web, usual := i18n.Tf("网页从 %s 出去", w.ip), i18n.Tf("常规出口是 %s", w.usual)
	if w.country != "" {
		web = i18n.Tf("网页从 %s（%s）出去", w.ip, countryText(w.country))
	}
	if w.place != "" {
		usual = i18n.Tf("常规出口是 %s（%s）", w.usual, countryText(w.place))
	}
	return web + i18n.T("，|句中") + usual
}

// webReasons are what is said under the tiles of the websites that see another
// exit than the usual one. Services that see the same share it.
func webReasons(rows []row) (out []reason) {
	var ips []string
	for _, r := range rows {
		if r.web.match != webDiffers {
			continue
		}
		at := slices.Index(ips, r.web.ip)
		if at < 0 {
			at = len(ips)
			ips = append(ips, r.web.ip)
			out = append(out, reason{why: r.web.apart(), aside: true})
		}
		out[at].names = append(out[at].names, r.name)
	}
	return out
}

// explain gives r what each request of res got, web being the exit its
// website saw, and what is to be known to read it.
func (r *row) explain(group string, res model.UnlockResult, web webExit) {
	r.web = web
	licensed := 0
	for _, e := range res.Evidence {
		name := ""
		switch e.Kind {
		case model.EvidenceWeb:
			name = i18n.T("网页")
		case model.EvidenceAPI:
			name = i18n.T("接口")
		case model.EvidenceApp:
			name = i18n.T("手机 App")
		case model.EvidenceExit:
			name = i18n.T("网页出口")
		case model.EvidenceLicensed:
			licensed++
			name = i18n.Tf("授权片 %d", licensed)
		case model.EvidenceOriginal:
			name = i18n.T("自制剧")
		}
		r.evidence = append(r.evidence, kv{k: name, v: evidenceText(group, e, web)})
	}
	has := func(is func(model.UnlockEvidence) bool) bool { return slices.ContainsFunc(res.Evidence, is) }
	if has(func(e model.UnlockEvidence) bool { return e.Kind == model.EvidenceExit }) {
		r.evidenceNotes = append(r.evidenceNotes, i18n.T("接口没有回显地址，它的出口可能与网页不同。"))
	}
	if has(func(e model.UnlockEvidence) bool {
		return e.Kind == model.EvidenceAPI && e.Status == model.UnlockYes && e.HTTP == http.StatusUnauthorized
	}) {
		r.evidenceNotes = append(r.evidenceNotes, i18n.T("没有登录时，接口正常返回 401。"))
	}
}

// evidenceText is what one request got.
func evidenceText(group string, e model.UnlockEvidence, web webExit) string {
	took, place, colo := "", "", ""
	if e.Millis > 0 {
		took = millis(e.Millis)
	}
	if e.Country != "" {
		place = countryText(e.Country)
	}
	if e.Colo != "" {
		colo = i18n.Tf("%s 机房", e.Colo)
	}
	if e.IP != "" {
		return join(e.IP, place, colo, web.text(), took)
	}
	word, note, status := evidenceWord(group, e), e.Note, ""
	if note == word {
		note = ""
	}
	if e.Retried {
		word = i18n.Tf("重试后%s", word)
	}
	if e.HTTP > 0 {
		status = fmt.Sprintf("HTTP %d", e.HTTP)
	}
	return join(word, note, place, colo, status, took, e.Host)
}

// evidenceWord is the status of e in a word that suits what was asked.
func evidenceWord(group string, e model.UnlockEvidence) string {
	yes, no := "", ""
	switch e.Kind {
	case model.EvidenceWeb:
		yes, no = i18n.T("能打开"), i18n.T("拒绝|依据")
	case model.EvidenceAPI:
		yes, no = i18n.T("放行"), i18n.T("拒绝|依据")
	case model.EvidenceLicensed, model.EvidenceOriginal:
		yes, no = i18n.T("可看"), i18n.T("不可看")
	case model.EvidenceApp:
		if e.Status == "" {
			return i18n.T("没有提示拒绝这个 IP")
		}
	}
	switch {
	case e.Status == model.UnlockReachable && group == groupReach:
		return i18n.T("能连上")
	case (e.Status == model.UnlockYes || e.Status == model.UnlockReachable) && yes != "":
		return yes
	case e.Status == model.UnlockNo && no != "":
		return no
	}
	_, word := unlockState(e.Status)
	return word
}
