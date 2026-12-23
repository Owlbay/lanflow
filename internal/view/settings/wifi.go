package settings

import (
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// 按 Wi-Fi 切换订阅 (Settings.SSIDRules, SSIDDefaultSub), in 设置 › 代理:
// one row per rule (the network and the subscription it picks, 删除), a
// row to add one (「使用当前 Wi-Fi」 fills the SSID the 网络 page shows),
// and the subscription for networks without a rule. The service applies
// the rules when the network changes (app/wifi.go).

const wifiNoSwitch = "（不切换）"

func (p *Page) wifiSection(c *ui.Context, s model.Settings) {
	e := p.e
	names, byName, byID := p.subNames()
	nameOf := func(id string) string { return valueOr(byID[id], i18n.T(wifiNoSwitch)) }
	options := append([]string{i18n.T(wifiNoSwitch)}, names...)
	e.Kit.Section(c, i18n.T("按 Wi-Fi 切换订阅"), "", func() {
		for _, r := range p.wifiRules(s) {
			desc := ""
			if byID[r.SubscriptionID] == "" {
				desc = i18n.T("对应的订阅已不存在")
			}
			e.Kit.Row(c, r.SSID, desc, func() {
				selectOf(c, "wifi-sub-"+r.SSID, i18n.T("订阅"), nameOf(r.SubscriptionID), options, func(v string) { p.setWiFiRule(s, r.SSID, byName[v]) })
				env.Button(c.Key("wifi-del-"+r.SSID), env.Btn{Kind: env.Plain, Icon: "trash", IconOnly: true, Label: i18n.T("删除"), Disabled: p.saving,
					OnClick: func() { p.deleteWiFiRule(r.SSID) }})
			})
		}
		p.wifiAddRow(c, s, names, byName)
		p.menuRow(c, i18n.T("其他网络"), i18n.T("没有规则的 Wi-Fi；有线或读不到名称的网络不切换"), nameOf(s.SSIDDefaultSub), options, func(v string) {
			s.SSIDDefaultSub = byName[v]
			p.save(s, "", nil)
		})
	})
}

// wifiAddRow is the form that adds a rule: the current Wi-Fi at hand, its
// name and the subscription.
func (p *Page) wifiAddRow(c *ui.Context, s model.Settings, names []string, byName map[string]string) {
	e := p.e
	cur := strings.TrimSpace(e.API.NetInfo().SSID)
	desc := i18n.Tf("当前 Wi-Fi：%s", cur)
	if cur == "" {
		switch {
		case e.Mac:
			desc = i18n.T("读取当前 Wi-Fi 名称需要定位权限（系统设置 › 隐私与安全性 › 定位服务）")
		case e.Linux:
			desc = i18n.T("当前 Wi-Fi 名称不可用：没有连接 Wi-Fi，或无法从 NetworkManager 读取")
		case e.Mobile:
			desc = ""
		default:
			desc = i18n.T("Windows 11 读取当前 Wi-Fi 名称需要定位权限（设置 › 隐私和安全性 › 位置）")
		}
	}
	add := func() { p.addWiFiRule(s, byName) }
	stackedRow(c.Key("wifi-add-"+strconv.Itoa(p.f2.wifiAdded)), nil, i18n.T("添加规则"), desc, func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
			if cur != "" {
				env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("使用当前 Wi-Fi"), OnClick: func() { p.f2.wifiSSID, p.f2.wifiErr = cur, "" }})
			}
			in := rowInput(c, "wifi-ssid", &p.f2.wifiSSID, 180, p.f2.wifiErr).Placeholder(i18n.T("Wi-Fi 名称（SSID）")).Label(i18n.T("Wi-Fi 名称（SSID）"))
			if in.Changed() {
				p.f2.wifiErr = ""
			}
			if p.f2.wifiSub == "" && len(names) > 0 {
				p.f2.wifiSub = names[0]
			}
			if len(names) > 0 {
				env.Select(c.Key("wifi-add-sub"), i18n.T("订阅"), &p.f2.wifiSub, names)
			}
			env.Button(c.Key("wifi-add"), env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("添加"), Disabled: p.saving || len(names) == 0, OnClick: add})
			if in.Submitted() {
				add()
			}
		})
		if p.f2.wifiErr != "" {
			errorText(c, p.f2.wifiErr)
		}
	})
}

// wifiRules are the rules without those deleted that 撤销 may bring back.
func (p *Page) wifiRules(s model.Settings) []model.SSIDRule {
	return slices.DeleteFunc(slices.Clone(s.SSIDRules), func(r model.SSIDRule) bool { return p.e.Undoing(wifiKey(r.SSID)) })
}

// wifiKey is a rule's name among the deletions 撤销 takes back.
func wifiKey(ssid string) string { return "wifi:" + ssid }

// saveWiFiRules saves rules, made from wifiRules: what was deleted is gone
// for good first.
func (p *Page) saveWiFiRules(s model.Settings, rules []model.SSIDRule) {
	p.e.FlushUndo()
	s.SSIDRules = rules
	p.save(s, "", nil)
}

// setWiFiRule has ssid switch to the subscription id, "" for none.
func (p *Page) setWiFiRule(s model.Settings, ssid, id string) {
	rules := p.wifiRules(s)
	for i := range rules {
		if rules[i].SSID == ssid {
			rules[i].SubscriptionID = id
		}
	}
	p.saveWiFiRules(s, rules)
}

// deleteWiFiRule deletes the rule of ssid, which 撤销 takes back.
func (p *Page) deleteWiFiRule(ssid string) {
	p.e.Undoable(env.Undo{Key: wifiKey(ssid), Title: i18n.Tf("已删除「%s」", ssid), Commit: func() error {
		return app.EditSettings(p.e.API, func(s *model.Settings) {
			s.SSIDRules = slices.DeleteFunc(slices.Clone(s.SSIDRules), func(r model.SSIDRule) bool { return r.SSID == ssid })
		})
	}})
}

// addWiFiRule validates the add form and saves the rule.
func (p *Page) addWiFiRule(s model.Settings, byName map[string]string) {
	ssid := strings.TrimSpace(p.f2.wifiSSID)
	if ssid == "" {
		p.f2.wifiErr = i18n.T("请填写 Wi-Fi 名称。")
		return
	}
	id := byName[p.f2.wifiSub]
	if id == "" {
		p.f2.wifiErr = i18n.T("请选择一个订阅。")
		return
	}
	rules := p.wifiRules(s)
	for _, r := range rules {
		if strings.EqualFold(strings.TrimSpace(r.SSID), ssid) {
			p.f2.wifiErr = i18n.Tf("Wi-Fi「%s」已有规则。", r.SSID)
			return
		}
	}
	p.f2.wifiSSID, p.f2.wifiErr = "", ""
	p.f2.wifiAdded++
	p.saveWiFiRules(s, append(rules, model.SSIDRule{SSID: ssid, SubscriptionID: id}))
}
