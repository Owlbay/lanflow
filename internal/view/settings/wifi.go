package settings

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
)

// 按 Wi-Fi 切换订阅 (Settings.SSIDRules, SSIDDefaultSub), in 设置 › 代理:
// one row per rule (the network and the subscription it picks), 「添加规则…」
// and the subscription for the networks without one. The service applies the
// rules when the network changes (app/wifi.go).
//
// The name of a network takes the location permission on macOS and Windows
// (specs/permission-on-use §2.1): 「添加规则…」 asks for it and fills in the
// name. Refused, the form opens all the same, and says what the rule is worth
// without. Android has none of it (§3.6).

const wifiNoSwitch = "不切换"

// wifiAdd is a press on 添加规则…, and the form it opens.
type wifiAdd struct {
	open, shown bool   // shown: the form was opened once
	busy        bool   // the name is read, or the user asked for the permission
	ssid        string // typed, or the current network's
	sub         string // the name of the subscription
	firstSub    string // which it was to begin with
	cur         string // the current network, "" when it cannot be told
	ssidErr     string
	subErr      string
	unread      bool // the name could not be read, for no lack of the permission
}

func (p *Page) wifiSection(c *ui.Context, s model.Settings) {
	e := p.e
	if !notAndroid.here(e.Mobile) {
		return
	}
	names, byName, byID := p.subNames()
	nameOf := func(id string) string { return valueOr(byID[id], i18n.T(wifiNoSwitch)) }
	options := append([]string{i18n.T(wifiNoSwitch)}, names...)
	note := ""
	if e.Mobile { // iOS suspends it otherwise
		note = i18n.T("打开 Lanflow 时才会切换")
	}
	net := e.API.NetInfo()
	perms := e.PermissionNote(env.PermissionUse{ID: perm.Location, Impact: i18n.T("允许后规则自动生效")})
	off := perms.Missing || perms.Restricted
	rules := p.wifiRules(s)
	section := e.Kit.Section
	if env.PhoneUI && e.Phone { // no room for the note beside the title
		section = phoneBlock
	}
	inactive := func(c *ui.Context) {
		if off {
			env.Tag(c, i18n.T("未生效|Wi-Fi 规则"), "orange")
		}
	}
	section(c, i18n.T("按 Wi-Fi 切换订阅"), note, func() {
		for _, r := range rules {
			desc := ""
			switch {
			case byID[r.SubscriptionID] == "":
				desc = i18n.T("对应的订阅已不存在")
			case !off && sameWiFi(r.SSID, net.SSID):
				desc = i18n.T("当前网络")
			}
			if env.PhoneUI && e.Phone {
				if p.navRow(c, r.SSID, desc, "→ "+nameOf(r.SubscriptionID)) {
					p.pushPage(r.SSID, func(c *ui.Context) { p.phoneWiFiRule(c, r.SSID) })
				}
				continue
			}
			e.Kit.Row(c, r.SSID, desc, func() {
				inactive(c)
				selectOf(c, "wifi-sub-"+r.SSID, i18n.T("订阅"), nameOf(r.SubscriptionID), options, func(v string) { p.setWiFiRule(p.current(), r.SSID, byName[v]) })
				env.Button(c.Key("wifi-del-"+r.SSID), env.Btn{Kind: env.Plain, Icon: "trash", IconOnly: true, Label: i18n.T("删除"), Disabled: p.saving,
					OnClick: func() { p.deleteWiFiRule(r.SSID) }})
			})
		}
		uses := len(rules) > 0 || s.SSIDDefaultSub != ""
		if uses && (off || perms.Tone == env.PermissionBad) {
			e.PermissionRow(c, i18n.T("未允许读取 Wi-Fi 名称"), perms, nil)
		}
		p.wifiAddRow(c, perms, uses, net, names)
		others, def := i18n.T("其他网络"), nameOf(s.SSIDDefaultSub)
		setDefault := func(v string) {
			s := p.current()
			s.SSIDDefaultSub = byName[v]
			p.save(s, "", nil)
		}
		if env.PhoneUI && e.Phone {
			p.selectRow(c, others, "", def, options, setDefault)
			return
		}
		e.Kit.Row(c, others, "", func() {
			if s.SSIDDefaultSub != "" {
				inactive(c)
			}
			selectOf(c, others, others, def, options, setDefault)
		})
	})
}

// wifiAddRow is 添加规则…, which turns while the user is asked for the
// permission, as n tells: a press calls that off. Until there are rules, uses,
// it says what the permission is for.
func (p *Page) wifiAddRow(c *ui.Context, n env.PermissionNote, uses bool, net model.NetInfo, names []string) {
	k, z := env.Tokens(c), env.Sizes(c)
	busy := p.f2.wifi != nil && p.f2.wifi.busy && !p.f2.wifi.open
	desc := ""
	switch {
	case busy && n.Waiting:
		desc = n.Text
	case net.WiFiNeedsVPN:
		desc = i18n.T("先连接一次，才能读取 Wi-Fi 名称")
	case !uses && net.WiFiNeedsPermission:
		desc = p.wifiPurpose()
	}
	label := i18n.T("添加规则…")
	row := ui.ButtonBase(c.Key("wifi-add")).Row().FillWidth().MinWidth(0).MinHeight(z.SettingRow).Padding(8, 16, 8, 20).Gap(12).
		AlignItems(ui.Center).Justify(ui.Start).Label(label).Description(desc).Busy(busy).Disabled(len(names) == 0).Cursor(ui.CursorPointer)
	hoverGround(c, row, 0)
	col := k.AccentText
	if len(names) == 0 {
		col = k.Muted
	}
	row.Children(func() {
		ui.Column(c).Gap(2).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
			env.Text(c, env.TextBodyStrong, label).TextColor(col)
			if desc != "" {
				env.Text(c, env.TextCaption, desc).TextColor(k.Muted)
			}
		})
		if busy {
			env.Spinner(c, z.IconInline, i18n.T("正在处理"))
		}
	})
	if row.Clicked() {
		switch {
		case busy && n.Waiting:
			n.OnTap()
		case !busy:
			p.startWiFiRule(names[0])
		}
	}
}

// wifiPurpose is what the permission is for, where there is one.
func (p *Page) wifiPurpose() string {
	switch {
	case p.e.Mobile || p.e.Linux:
		return ""
	case p.e.Mac:
		return i18n.T("需要读取 Wi-Fi 名称，macOS 把它归在「定位」里。")
	}
	return i18n.T("需要读取 Wi-Fi 名称，Windows 把它归在「位置」里。")
}

// startWiFiRule is a press on 添加规则…: the form opens once the name of the
// network is read, or cannot be.
func (p *Page) startWiFiRule(sub string) {
	d := &wifiAdd{sub: sub, firstSub: sub}
	p.f2.wifi = d
	p.readWiFiName(d)
}

// readWiFiName fills the current network into d and opens it, asking for the
// permission that takes.
func (p *Page) readWiFiName(d *wifiAdd) {
	here := func() bool { return p.f2.wifi == d && p.tab == tabProxy && (d.open || !d.shown) }
	cur := ""
	p.e.WithPermission(env.PermissionWork{
		Name: "wifi-rule",
		Do: func() (err error) {
			cur, err = p.e.API.CurrentWiFi()
			return err
		},
		Done: func(err error) {
			if !here() {
				return
			}
			d.open, d.shown = true, true
			_, refused := app.AuthNeeded(err)
			d.unread = err != nil && !refused
			if err != nil {
				return // wifiUnread says so; the form takes any name
			}
			d.cur = strings.TrimSpace(cur)
			if strings.TrimSpace(d.ssid) == "" {
				d.ssid, d.ssidErr = d.cur, ""
			}
		},
		Busy:     func(on bool) { d.busy = on },
		PageOpen: here,
	})
}

// wifiDialog is the form of 添加规则….
func (p *Page) wifiDialog(c *ui.Context) {
	d := p.f2.wifi
	if d == nil || !d.shown {
		return
	}
	names, byName, _ := p.subNames()
	unsaved := strings.TrimSpace(d.ssid) != d.cur || d.sub != d.firstSub
	env.Dialog(c.Key("wifi-rule"), &d.open, env.DialogOptions{Title: i18n.T("添加规则"), Enter: true, Unsaved: unsaved,
		OK: &env.Btn{Label: i18n.T("添加"), OnClick: func() { p.addWiFiRule(d, byName) }}}, func() {
		about := env.RowGroupOptions{}
		if d.cur != "" && sameWiFi(d.ssid, d.cur) {
			about.Note = i18n.T("当前网络")
		}
		env.RowGroup(c, func() {
			in := env.RowInput(c, &d.ssid, env.RowInputOptions{Label: i18n.T("Wi-Fi 名称"), Placeholder: i18n.T("例如 Home-5G"), Err: d.ssidErr}).
				Autocorrect(false).Capitalize(ui.CapitalizeNone)
			if in.Changed() {
				d.ssidErr = ""
			}
		}, about)
		p.wifiUnread(c, d)
		env.RowGroup(c, func() {
			env.RowChoice(c, env.RowChoiceOptions{Label: i18n.T("切换到"), Value: d.sub, Options: names, Err: d.subErr,
				OnPick: func(i int) { d.sub, d.subErr = names[i], "" }})
		})
	}, nil)
}

// wifiUnread says in the form that the name cannot be read, and what the user
// can do about it.
func (p *Page) wifiUnread(c *ui.Context, d *wifiAdd) {
	unread := i18n.T("读不到 Wi-Fi 名称。规则可以保存，但不会生效。")
	n := p.e.PermissionNote(env.PermissionUse{ID: perm.Location, Impact: unread, Ask: func() { p.readWiFiName(d) }})
	if !n.Missing && !n.Restricted && !n.Waiting && n.Tone != env.PermissionBad {
		if !d.unread {
			return
		}
		n = env.PermissionNote{Text: unread, Tone: env.PermissionWarn}
		if p.e.API.NetInfo().WiFiNeedsVPN { // the rules do apply after that
			n.Text = i18n.T("先连接一次，才能读取 Wi-Fi 名称")
		}
	}
	k, z := env.Tokens(c), env.Sizes(c)
	ui.Row(c.Key("wifi-unread")).Shrink(0).Gap(env.NoteGap).Padding(0, 4).AlignItems(ui.Start).Children(func() {
		if n.Waiting {
			env.Spinner(c, z.IconInline, n.Text)
		} else {
			ui.Box(c).TextColor(k.Warn).Shrink(0).Children(func() { p.e.Kit.Icon(c, "warn", z.IconInline) })
		}
		ui.Column(c).Gap(2).Grow(1).Shrink(1).Basis(0).MinWidth(0).AlignItems(ui.Start).Children(func() {
			env.PermissionLine(c, n)
			if n.Button != "" && n.OnTap != nil {
				if env.LinkText(c, n.Button, n.Button).Clicked() {
					n.OnTap()
				}
			}
		})
	})
}

// sameWiFi reports whether a rule for ssid is for the network cur ("" for
// none), as the service compares them.
func sameWiFi(ssid, cur string) bool {
	cur = strings.TrimSpace(cur)
	return cur != "" && strings.EqualFold(strings.TrimSpace(ssid), cur)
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

// addWiFiRule saves the rule d holds and closes it, or says what is wrong with
// it.
func (p *Page) addWiFiRule(d *wifiAdd, byName map[string]string) {
	s := p.current()
	ssid, id := strings.TrimSpace(d.ssid), byName[d.sub]
	rules := p.wifiRules(s)
	d.ssidErr, d.subErr = "", ""
	if ssid == "" {
		d.ssidErr = i18n.T("请填写 Wi-Fi 名称。")
	}
	if id == "" { // deleted meanwhile
		d.sub, d.subErr = "", i18n.T("请选择一个订阅。")
	}
	for _, r := range rules {
		if sameWiFi(r.SSID, ssid) {
			d.ssidErr = i18n.Tf("Wi-Fi「%s」已有规则。", r.SSID)
		}
	}
	if d.ssidErr != "" || d.subErr != "" {
		return
	}
	d.open = false
	p.saveWiFiRules(s, append(rules, model.SSIDRule{SSID: ssid, SubscriptionID: id}))
}
