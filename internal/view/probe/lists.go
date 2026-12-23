package probe

import (
	"slices"
	"strings"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// ---- 网段名单 ----

// listName names a list by its ID (model.ProbeList.ID).
func listName(id string) string {
	switch id {
	case "tor":
		return "Tor"
	case "aws":
		return "AWS"
	case "google":
		return "Google Cloud"
	case "oracle":
		return "Oracle Cloud"
	case "cloudflare":
		return "Cloudflare"
	case "apple":
		return i18n.T("iCloud 专用代理")
	case "drop":
		return "Spamhaus DROP"
	}
	return id
}

func cloudList(id string) bool {
	return id == "aws" || id == "google" || id == "oracle" || id == "cloudflare"
}

// gap is why a list that is on was not compared with an address.
type gap int

const (
	gapLoading gap = iota
	gapFailed
	gapExpired
	gapPartial // some of its files were never obtained
	gapMissing
	gapFamily // it is whole and holds no addresses of that family
	gapOther  // nothing is wrong with the list
	gaps
)

// gapOf is the gap of l for an address of family, "" when there is none yet.
func gapOf(l model.ProbeList, family string) gap {
	switch {
	case l.Updating:
		return gapLoading
	case l.Expired:
		return gapExpired
	case l.Partial:
		return gapPartial
	case l.Error != "":
		return gapFailed
	case l.Entries == 0:
		return gapMissing
	case family == "IPv4" && l.IPv4 == 0, family == "IPv6" && l.IPv6 == 0:
		return gapFamily
	}
	return gapOther
}

// gapTexts says of ls, which were not compared, why, a phrase for each
// reason. family is that of the address, "" when there is none yet: then
// only what is wrong with a list itself is said.
func gapTexts(ls []model.ProbeList, family string) (out []string) {
	by := make([][]string, gaps)
	for _, l := range ls {
		g := gapOf(l, family)
		by[g] = append(by[g], listName(l.ID))
	}
	for g, names := range by {
		if len(names) == 0 {
			continue
		}
		who := list(names)
		if len(names) > 2 {
			who = i18n.Tf("%d 份名单", len(names))
		}
		switch gap(g) {
		case gapLoading:
			out = append(out, i18n.Tf("下载中：%s", who))
		case gapFailed:
			out = append(out, i18n.Tf("更新失败：%s", who))
		case gapExpired:
			out = append(out, i18n.Tf("已过期：%s", who))
		case gapPartial:
			out = append(out, i18n.Tf("下载不完整：%s", who))
		case gapMissing:
			out = append(out, i18n.Tf("未下载：%s", who))
		case gapFamily:
			out = append(out, i18n.Tf("不覆盖 %s：%s", family, who))
		case gapOther:
			if family != "" {
				out = append(out, i18n.Tf("没有比对：%s", who))
			}
		}
	}
	return out
}

func hasGap(ls []model.ProbeList, family string, kinds ...gap) bool {
	return slices.ContainsFunc(ls, func(l model.ProbeList) bool { return slices.Contains(kinds, gapOf(l, family)) })
}

// updatable are the gaps an update of the lists may close.
var updatable = []gap{gapFailed, gapExpired, gapPartial, gapMissing}

// failedText says why the last update of l failed.
func failedText(l model.ProbeList) string {
	return i18n.Tf("更新失败（%s）", sourceState(model.SourceFact{Status: l.Error}))
}

// gapDetail is why l was not compared, in full.
func gapDetail(l model.ProbeList, family string) string {
	var out []string
	switch gapOf(l, family) {
	case gapLoading:
		return i18n.T("下载中…")
	case gapExpired:
		out = append(out, i18n.T("已过期"), i18n.Tf("更新于 %s", env.FmtDate(l.UpdatedAt)))
		if l.Partial {
			out = append(out, i18n.T("下载不完整"))
		}
		if l.Error != "" {
			out = append(out, failedText(l))
		}
	case gapPartial:
		out = append(out, i18n.T("下载不完整"))
		if l.Error != "" {
			out = append(out, failedText(l))
		}
	case gapFailed:
		out = append(out, failedText(l))
	case gapMissing:
		out = append(out, i18n.T("未下载"))
	case gapFamily:
		out = append(out, i18n.Tf("名单里没有 %s 地址", family))
	case gapOther:
		if family == "" {
			return i18n.T("已下载")
		}
	}
	return strings.Join(append(out, i18n.T("没有比对")), " · ")
}

// networksOnly reports whether of l, which does not count as compared with a,
// the networks were: DROP lists ASNs too, and the local database has none
// for a.
func networksOnly(l model.ProbeList, a model.ExitAddress) bool {
	if l.ID != "drop" || a.Local.ASN != "" || l.Entries == 0 {
		return false
	}
	g := gapOf(l, family(a.IP))
	return g == gapOther || g == gapFailed // failed: the copy from before was compared
}

// spamhausNote credits the data of DROP as its publisher asks, "" unless l
// says what to credit.
func spamhausNote(ls []model.ProbeList) string {
	i := slices.IndexFunc(ls, func(l model.ProbeList) bool { return l.ID == "drop" })
	if i < 0 || ls[i].Copyright == "" && ls[i].PublishedAt.IsZero() {
		return i18n.Tf("数据：%s", "The Spamhaus Project")
	}
	parts := []string{"The Spamhaus Project"}
	if at := ls[i].PublishedAt; !at.IsZero() {
		parts = append(parts, env.FmtDate(at))
	}
	if ls[i].Copyright != "" {
		parts = append(parts, ls[i].Copyright)
	}
	return i18n.Tf("数据：%s", strings.Join(parts, " · "))
}

// enabledLists are the lists that are on.
func (x exit) enabledLists() (out []model.ProbeList) {
	for _, l := range x.lists {
		if l.Enabled {
			out = append(out, l)
		}
	}
	return out
}

// listLinks are what the details of 网段名单 offer.
func listLinks(update bool) []link {
	out := []link{{text: i18n.T("在检测设置中选择名单…"), do: (*Page).openSettings}}
	if update {
		out = slices.Insert(out, 0, link{text: i18n.T("立即更新名单"), do: (*Page).updateLists})
	}
	return out
}

// listsReady is 网段名单 while there is no address to compare: what is wrong
// with the lists shows already.
func (x exit) listsReady() row {
	name, what := exitRow(rowLists)
	on := x.enabledLists()
	r := idleRow(rowLists, name, what)
	if said := gapTexts(on, ""); len(said) > 0 {
		r.text = strings.Join(said, " · ")
		for _, l := range on {
			r.detail = append(r.detail, kv{k: listName(l.ID), v: gapDetail(l, "")})
		}
	}
	if hasGap(on, "", gapLoading) {
		r.dot, r.word, r.text = "", "", loadingText(on, "")
		r.notes = []string{i18n.T("下载完成后自动比对，不必重新检测。")}
	}
	r.links = listLinks(hasGap(on, "", updatable...))
	return r
}

// loadingText says that lists are on their way, and what is wrong with the
// others of ls.
func loadingText(ls []model.ProbeList, family string) string {
	rest := slices.DeleteFunc(slices.Clone(ls), func(l model.ProbeList) bool { return gapOf(l, family) == gapLoading })
	return join(append([]string{i18n.T("正在下载，完成后自动比对")}, gapTexts(rest, family)...)...)
}

// listsComing reports whether lists that a was not compared with are being
// downloaded: what is said of a is not all there will be.
func (x exit) listsComing(a model.ExitAddress) bool {
	return slices.ContainsFunc(x.enabledLists(), func(l model.ProbeList) bool {
		return l.Updating && !slices.Contains(a.ListsChecked, l.ID) && !slices.ContainsFunc(a.Lists, func(h model.ListHit) bool { return h.List == l.ID })
	})
}

// firstDownload is about how much the first check downloads, in MB: the
// lists that are on and were never obtained. 0 = nothing.
func firstDownload(ls []model.ProbeList) (mb float64) {
	size := map[string]float64{"network": 3.3, "drop": 0.16, "relay": 12} // the files; what is kept of them is smaller
	for _, l := range ls {
		if l.Enabled && l.Entries == 0 && !l.Updating && l.Error == "" {
			mb += size[l.Group]
			size[l.Group] = 0
		}
	}
	return mb
}

// listed is 网段名单 for the address a: where it is listed, where not, and
// which of the lists that are on could not say.
func (x exit) listed(a model.ExitAddress) row {
	name, _ := exitRow(rowLists)
	on := x.enabledLists()
	if len(a.Lists) == 0 && len(a.ListsChecked) == 0 && len(on) == 0 {
		return x.listsOff()
	}
	r := row{id: rowLists, name: name, dot: "green"}
	hit := map[string]bool{}
	var hits, clear []string
	for _, h := range a.Lists {
		v := []string{}
		switch {
		case h.List == "apple":
			v = append(v, i18n.T("属于已公布的 iCloud 专用代理网段"))
		case h.List == "drop" && h.Prefix == "":
			v = append(v, i18n.T("所属 ASN 在名单中"))
		case h.List == "tor" || h.List == "drop":
			v = append(v, i18n.T("在名单中"))
		default:
			v = append(v, i18n.Tf("属于 %s 公布的网段", listName(h.List)))
		}
		if h.Prefix != "" {
			v = append(v, h.Prefix)
		}
		if len(h.Tags) > 0 {
			v = append(v, list(h.Tags))
		}
		r.detail = append(r.detail, kv{k: listName(h.List), v: strings.Join(v, " · ")})
		if !hit[h.List] {
			hit[h.List] = true
			hits = append(hits, listName(h.List))
		}
		switch {
		case h.List == "tor" || h.List == "drop":
			r.dot = "red"
		case cloudList(h.List) && r.dot != "red":
			r.dot = "orange"
		}
	}
	for _, id := range a.ListsChecked {
		if !hit[id] {
			clear = append(clear, listName(id))
		}
	}
	if len(clear) > 0 {
		r.detail = append(r.detail, kv{k: i18n.T("不在名单中"), v: list(clear)})
		r.notes = append(r.notes, i18n.T("不在名单中只说明这些名单没有收录，不代表地址是住宅或安全。"))
	}
	if hit["drop"] {
		r.notes = append(r.notes, spamhausNote(x.lists))
	}

	fam := family(a.IP)
	var missed []model.ProbeList
	stale, half := false, ""
	for _, l := range on {
		switch {
		case !hit[l.ID] && networksOnly(l, a):
			why := i18n.T("本地库没有它的 ASN，只比对了网段")
			half = i18n.Tf("%s：%s", listName(l.ID), why)
			v := i18n.T("网段不在名单中") + " · " + why
			if l.Error != "" {
				stale = true
				v += " · " + failedText(l) + " · " + i18n.Tf("仍在使用 %s 的版本", env.FmtDate(l.UpdatedAt))
			}
			r.detail = append(r.detail, kv{k: listName(l.ID), v: v})
		case !hit[l.ID] && !slices.Contains(a.ListsChecked, l.ID):
			missed = append(missed, l)
			r.detail = append(r.detail, kv{k: listName(l.ID), v: gapDetail(l, fam)})
		case l.Partial && !l.Updating: // what there is of it was compared
			stale = true
			v := i18n.T("下载不完整") + " · " + i18n.T("只比对了已下载的部分")
			if l.Error != "" {
				v += " · " + failedText(l)
			}
			r.detail = append(r.detail, kv{k: listName(l.ID), v: v})
		case l.Error != "" && !l.Updating: // the copy from before was compared
			stale = true
			r.detail = append(r.detail, kv{k: listName(l.ID), v: failedText(l) + " · " + i18n.Tf("仍在使用 %s 的版本", env.FmtDate(l.UpdatedAt))})
		}
	}
	bad := hasGap(missed, fam, updatable...)
	r.links = listLinks(bad || stale)

	var parts []string
	switch {
	case len(hits) > 0:
		parts = append(parts, i18n.Tf("命中 %s|名单", list(hits)))
	case len(clear) > 3:
		parts = append(parts, i18n.Tf("未命中 %s 等 %d 份名单", list(clear[:3]), len(clear)))
	case len(clear) > 0:
		parts = append(parts, i18n.Tf("未命中 %s", list(clear)))
	}
	if half != "" {
		parts = append(parts, half)
	}
	if len(parts) == 0 && hasGap(missed, fam, gapLoading) {
		r.text = loadingText(missed, fam)
	} else {
		r.text = strings.Join(append(parts, gapTexts(missed, fam)...), " · ")
	}
	if len(hits) > 0 {
		return r
	}
	// Not in what was compared is no "fine" while something is missing.
	switch {
	case hasGap(missed, fam, gapLoading):
		r.dot = ""
	case bad || len(clear) == 0 || half != "" || hasGap(missed, fam, gapOther):
		r.dot = "gray"
	}
	if len(clear) == 0 && half == "" {
		r.hint = true
		if r.dot != "" {
			r.word = i18n.T("没有比对")
		}
	}
	return r
}

// listsOff is 网段名单 with every list off. Turning them on downloads the
// first group, so it says how much and from where.
func (x exit) listsOff() row {
	name, _ := exitRow(rowLists)
	r := offRow(rowLists, name, i18n.T("启用后下载约 3.3 MB 官方网段：Tor、AWS、Google、Oracle、Cloudflare"), func(set *model.ProbeSettings) { set.NetworkLists = true })
	r.brief = join(r.word, i18n.T("启用后下载约 3.3 MB 官方网段：Tor、AWS、Google、Oracle、Cloudflare|行")) // shorter in English
	r.links = listLinks(false)
	return r
}
