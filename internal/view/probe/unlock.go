package probe

import (
	"fmt"
	"strings"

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
		serviceLine("Netflix", i18n.T("能看全部影片还是仅自制剧")),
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
	if len(s.ip.Addresses) > 0 && s.ip.Addresses[0].Place != nil {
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
	}
	return g
}

// reachGroup is 更多服务: only its title line while it is off.
func (s state) reachGroup() group {
	if !s.set.MoreServices {
		name := i18n.T("更多服务")
		return group{id: groupReach, title: name, hint: i18n.T("只看能否连上 GitHub、npm、Docker Hub 等 8 项服务"), summary: i18n.T("未启用"), off: true,
			act: turnOn(name, func(set *model.ProbeSettings) { set.MoreServices = true })}
	}
	g := s.services(groupReach, i18n.T("更多服务"), s.reach, s.hasReach, reachLines())
	if !g.failed {
		g.hint = i18n.T("只看能否连上")
	}
	return g
}

// services is the group of the services in rep, or of lines as long as
// there is no report.
func (s state) services(id, title string, rep model.UnlockReport, has bool, lines []row) group {
	g := group{id: id, title: title + " · " + targetLabel(s.target), summary: i18n.T("未检测"),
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
	usable, unknown := 0, 0
	for _, res := range rep.Results {
		// The checks' names are the app's own: most are brand names, the
		// others have an English entry.
		r := row{id: id + ":" + res.Service, name: i18n.T(res.Service), service: true, millis: res.Millis}
		if id == groupUnlock { // 更多服务 asks no service for a region
			r.region = countryText(res.Region)
		}
		r.dot, r.word = unlockState(res.Status)
		if res.Note != r.word { // Netflix's 仅自制剧 is both
			r.text = res.Note
		}
		switch res.Status {
		case model.UnlockYes, model.UnlockReachable:
			usable++
		case model.UnlockError, model.UnlockPending:
			unknown++
		}
		g.rows = append(g.rows, r)
	}
	if rep.Running {
		g.summary = fmt.Sprintf("%d / %d", rep.Done, len(rep.Results))
		return g
	}
	// What was not measured is no 不可用.
	if unknown == len(rep.Results) {
		g.summary = i18n.T("未测到")
		return g
	}
	parts := []string{i18n.Tf("%d / %d 可用", usable, len(rep.Results))}
	if id == groupReach {
		parts[0] = i18n.Tf("%d / %d 可达", usable, len(rep.Results))
	}
	if unknown > 0 {
		parts = append(parts, i18n.Tf("%d 项未测到", unknown))
	}
	if !rep.CheckedAt.IsZero() {
		parts = append(parts, rep.CheckedAt.Format("15:04:05"))
	}
	g.summary = strings.Join(parts, " · ")
	return g
}

// unlockState is the dot and the word of a service's verdict.
func unlockState(status string) (dot, word string) {
	switch status {
	case model.UnlockYes:
		return "green", i18n.T("可用")
	case model.UnlockReachable:
		return "green", i18n.T("可达")
	case model.UnlockNo:
		return "red", i18n.T("不可用")
	case model.UnlockPartial:
		return "orange", i18n.T("仅自制剧")
	case model.UnlockChallenge:
		return "orange", i18n.T("需要验证")
	case model.UnlockError:
		return "gray", i18n.T("失败")
	}
	return "", i18n.T("检测中…")
}
