package probe

import (
	"fmt"
	"strings"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// ---- 服务解锁 ----

// unlockLines are the services before a check, as the service lists them
// (app.unlockChecks), with what each check finds out.
func unlockLines() []row {
	line := func(name, what string) row {
		r := idleRow(name, name, what)
		r.service = true
		return r
	}
	return []row{
		line("ChatGPT", i18n.T("所在地区能否使用")),
		line("Claude", i18n.T("所在地区能否使用")),
		line("Gemini", i18n.T("所在地区能否使用")),
		line("Netflix", i18n.T("能看全部影片还是仅自制剧")),
		line("YouTube Premium", i18n.T("所在地区是否提供 Premium")),
		line("Disney+", i18n.T("所在地区是否开通")),
		line("TikTok", i18n.T("能否访问，判定为哪个地区")),
		line("Spotify", i18n.T("所在地区是否开通")),
		line(i18n.T("Google 搜索"), i18n.T("是否要求人机验证")),
		line("Bing", i18n.T("国际版还是国内版")),
	}
}

func (s state) unlockGroup() group {
	rep := s.unlock
	g := group{id: groupUnlock, title: i18n.T("服务解锁") + " · " + targetLabel(s.target), summary: i18n.T("未检测"),
		running: rep.Running, blocked: !s.reachable(), checked: s.hasUnlock && (rep.Done > 0 || !rep.Running)}
	if !rep.CheckedAt.IsZero() {
		g.at = rep.CheckedAt.Format(reportTime)
	}
	if len(rep.Results) == 0 {
		for _, r := range unlockLines() {
			if rep.Running {
				r.dot, r.word = "", i18n.T("检测中…")
			}
			r.id = "unlock:" + r.id
			g.rows = append(g.rows, r)
		}
		if rep.Error != "" {
			g.hint, g.failed, g.checked = rep.Error, true, false
		}
		return g
	}
	exit := ""
	if len(s.ip.Addresses) > 0 && s.ip.Addresses[0].Place != nil {
		exit = s.ip.Addresses[0].Place.Country
	}
	usable, unknown, elsewhere := 0, 0, 0
	for _, res := range rep.Results {
		// The checks' names are the app's own: most are brand names, the
		// others have an English entry.
		r := row{id: "unlock:" + res.Service, name: i18n.T(res.Service), service: true, region: countryText(res.Region), millis: res.Millis}
		r.dot, r.word = unlockState(res.Status)
		if res.Note != r.word { // Netflix's 仅自制剧 is both
			r.text = res.Note
		}
		switch res.Status {
		case model.UnlockYes:
			usable++
		case model.UnlockError, model.UnlockPending:
			unknown++
		}
		// EU is no country: Google says no more than that.
		if exit != "" && res.Region != "" && res.Region != "EU" && res.Region != exit {
			elsewhere++
		}
		g.rows = append(g.rows, r)
	}
	switch {
	case rep.Error != "":
		g.hint, g.failed = rep.Error, true
	case elsewhere > 0:
		g.hint = i18n.Tn(elsewhere, "%d 项的判定地区与出口地区不同", elsewhere)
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
	case model.UnlockNo:
		return "red", i18n.T("不可用")
	case model.UnlockPartial:
		return "orange", i18n.T("仅自制剧")
	case model.UnlockError:
		return "gray", i18n.T("失败")
	}
	return "", i18n.T("检测中…")
}
