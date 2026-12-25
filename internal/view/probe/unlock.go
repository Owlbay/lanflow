package probe

import (
	"fmt"
	"slices"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// ---- 服务解锁, 更多服务 ----

// unlockLines are the services before a check, as the service lists them
// (app.unlockChecks), with what each check finds out.
func unlockLines() []row {
	return []row{
		serviceLine("ChatGPT", i18n.T("所在地区能否使用")),
		serviceLine("Claude", i18n.T("所在地区能否使用")),
		serviceLine("Gemini", i18n.T("所在地区能否使用")),
		serviceLine("Netflix", i18n.T("能看授权片还是只有自制剧")),
		serviceLine("YouTube Premium", i18n.T("所在地区是否提供 Premium")),
		serviceLine("Disney+", i18n.T("所在地区是否开通")),
		serviceLine("TikTok", i18n.T("能否访问，判定为哪个地区")),
		serviceLine("Spotify", i18n.T("所在地区是否开通")),
		serviceLine(i18n.T("Google 搜索"), i18n.T("是否要求人机验证")),
		serviceLine("Bing", i18n.T("国际版还是国内版")),
	}
}

// reachLines are those of 更多服务 (app.reachChecks).
func reachLines() []row {
	return []row{
		serviceLine("GitHub", i18n.T("网站能否连上")),
		serviceLine("GitHub Copilot", i18n.T("接口能否连上")),
		serviceLine("Docker Hub", i18n.T("镜像仓库能否连上")),
		serviceLine("npm", i18n.T("软件源能否连上")),
		serviceLine("PyPI", i18n.T("软件源能否连上")),
		serviceLine("Google AI Studio", i18n.T("网站能否连上，是否跳到地区限制页")),
		serviceLine(i18n.T("Google 接口"), i18n.T("Google 的联网检查能否连上")),
		serviceLine(i18n.T("Apple 联网检查"), i18n.T("Apple 设备用它判断能否上网")),
	}
}

func serviceLine(name, what string) row {
	r := idleRow(name, name, what)
	r.service = true
	return r
}

func (s state) unlockGroup() group {
	g := s.services(groupUnlock, i18n.T("服务解锁"), s.unlock, s.hasUnlock, unlockLines())
	exit := ""
	if s.exitStale() == "" && len(s.ip.Addresses) > 0 && s.ip.Addresses[0].Place != nil {
		exit = s.ip.Addresses[0].Place.Country
	}
	elsewhere := 0
	for _, res := range s.unlock.Results {
		// EU is no country: Google says no more than that.
		if exit != "" && res.Region != "" && res.Region != "EU" && res.Region != exit {
			elsewhere++
		}
	}
	if elsewhere > 0 && !g.failed {
		g.hint = i18n.Tn(elsewhere, "%d 项的判定地区与出口地区不同", elsewhere)
		g.summary = join(g.summary, g.hint)
	}
	g.outdate(staleWhy(s.unlock.Stale, s.unlock.Running))
	return g
}

// reachGroup is 更多服务: only its title line while it is off.
func (s state) reachGroup() group {
	if !s.set.MoreServices {
		name := i18n.T("更多服务")
		about := i18n.T("只看能否连上 GitHub、npm、Docker Hub 等 8 项服务")
		return group{id: groupReach, title: name, name: name, hint: about, about: about, summary: i18n.T("未启用"), off: true,
			act: turnOn(name, func(set *model.ProbeSettings) { set.MoreServices = true })}
	}
	g := s.services(groupReach, i18n.T("更多服务"), s.reach, s.hasReach, reachLines())
	if !g.failed {
		g.hint = i18n.T("只看能否连上")
		g.about = g.hint
	}
	g.outdate(staleWhy(s.reach.Stale, s.reach.Running))
	return g
}

// services is the group of the services in rep, or of lines as long as
// there is no report.
func (s state) services(id, name string, rep model.UnlockReport, has bool, lines []row) group {
	g := group{id: id, title: name + " · " + targetLabel(s.target), name: name, summary: i18n.T("未检测"),
		running: rep.Running, blocked: !s.reachable(), checked: has && (rep.Done > 0 || !rep.Running)}
	if !rep.CheckedAt.IsZero() {
		g.at = rep.CheckedAt.Format(reportTime)
	}
	if rep.Error != "" {
		g.hint, g.failed = rep.Error, true
	}
	if len(rep.Results) == 0 {
		for _, r := range lines {
			if rep.Running {
				r.dot, r.word = "", i18n.T("检测中…")
			}
			r.id = id + ":" + r.id
			g.rows = append(g.rows, r)
		}
		g.checked = g.checked && !g.failed
		return g
	}
	var ip *model.IPReport
	if s.hasIP {
		ip = &s.ip
	}
	webs := webExits(rep, ip)
	for _, res := range rep.Results {
		// The checks' names are the app's own: most are brand names, the
		// others have an English entry.
		r := row{id: id + ":" + res.Service, name: i18n.T(res.Service), service: true, millis: res.Millis}
		if id == groupUnlock { // 更多服务 asks no service for a region
			r.region = countryText(res.Region)
		}
		r.dot, r.word = unlockState(res.Status)
		r.fine = r.dot == "green"
		if res.Note != r.word { // the note may say no more than the verdict
			r.text = res.Note
		}
		if r.why = r.text; r.why == "" {
			r.why = unlockWhy(res.Status)
		}
		r.explain(id, res, webs[res.Service])
		g.rows = append(g.rows, r)
	}
	n := tally(rep)
	switch {
	case rep.Running:
		g.summary = fmt.Sprintf("%d / %d", rep.Done, len(rep.Results))
	case n.open == n.all: // what was not measured is no 不可用
		g.summary = i18n.T("未测到")
	default:
		g.summary = i18n.Tf("%d / %d 可用", n.usable, n.all)
		if id == groupReach {
			g.summary = i18n.Tf("%d / %d 可达", n.usable, n.all)
		}
		g.summary = join(g.summary, unconfirmed(n.open), clock(rep.CheckedAt))
	}
	return g
}

// serviceTally counts verdicts. open are those without one, which are
// neither 可用 nor 不可用.
type serviceTally struct{ all, usable, partial, no, open int }

func tally(rep model.UnlockReport) serviceTally {
	n := serviceTally{all: len(rep.Results)}
	for _, res := range rep.Results {
		switch res.Status {
		case model.UnlockYes, model.UnlockReachable:
			n.usable++
		case model.UnlockPartial:
			n.partial++
		case model.UnlockNo:
			n.no++
		default:
			n.open++
		}
	}
	return n
}

// unlockState is the mark and the word of a service's verdict.
func unlockState(status string) (dot, word string) {
	switch status {
	case model.UnlockPending:
		return "", i18n.T("检测中…")
	case model.UnlockYes:
		return "green", i18n.T("可用")
	case model.UnlockReachable:
		return "green", i18n.T("可达")
	case model.UnlockNo:
		return "red", i18n.T("不可用")
	case model.UnlockPartial:
		return "orange", i18n.T("部分可用")
	case model.UnlockChallenge:
		return "orange", i18n.T("需要验证")
	case model.UnlockLimited:
		return "gray", i18n.T("限流")
	case model.UnlockError:
		return "gray", i18n.T("失败")
	}
	return "gray", i18n.T("无法判断")
}

// unlockWhy is the reason of a verdict that came without one, "" for those
// that need none.
func unlockWhy(status string) string {
	switch status {
	case model.UnlockPending, model.UnlockYes, model.UnlockReachable:
		return ""
	case model.UnlockNo, model.UnlockPartial:
		return i18n.T("服务没有说明原因")
	case model.UnlockChallenge:
		return i18n.T("要先通过人机验证")
	case model.UnlockLimited:
		return i18n.T("访问过于频繁，被服务暂时限制")
	case model.UnlockError:
		return i18n.T("没有收到可用的回应")
	}
	return i18n.T("回应里没有能下结论的内容")
}

// reason is why the services named are not 可用, or with aside what else is
// said of those that are.
type reason struct {
	names []string
	why   string
	aside bool
}

// who names the services; all is how many the group has.
func (r reason) who(all int) string {
	if len(r.names) == all && all > 1 {
		return i18n.Tf("全部 %d 项服务", all)
	}
	return list(r.names)
}

// reasons are those of the services in rows that are not fine, in order, then
// what else is said of those that are, where their tiles do not hold it. The
// services with the same one share it. What is out of date is all aside. Last,
// each by itself, are the websites that see another exit than the usual one.
func reasons(rows []row) (out []reason) {
	add := func(r row, aside bool) {
		at := slices.IndexFunc(out, func(o reason) bool { return o.why == r.why && o.aside == aside })
		if at < 0 {
			out = append(out, reason{why: r.why, aside: aside})
			at = len(out) - 1
		}
		out[at].names = append(out[at].names, r.name)
	}
	said := func(r row) bool { return r.service && !r.hint && r.why != "" }
	for _, r := range rows {
		if said(r) && !r.fine {
			add(r, r.old)
		}
	}
	for _, r := range rows {
		if said(r) && r.fine && !r.noteShort() {
			add(r, true)
		}
	}
	return append(out, webReasons(rows)...)
}
