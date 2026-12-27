// Settings on a phone (docs/phone-ui.md): the sections in a strip that
// scrolls sideways over the one shown, and list rows — the title on the
// left, the value and a chevron on the right, switches kept — whose tap
// pushes an editor (a full-width input) or a list of choices with a check
// mark, in place of a window's inputs and dialogs.

package settings

import (
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// phoneSections is the page under the shell's top bar: what was pushed, or
// the strip of sections and the one shown, or the search and what it finds.
func (p *Page) phoneSections(c *ui.Context, section func()) {
	z := env.Sizes(c)
	if p.sub != nil {
		p.phoneSubView(c)
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyF) {
		p.searching, p.focusSearch = true, true
	}
	if p.searching || p.query != "" {
		ui.Row(c.Key("search")).Padding(0, z.PagePad, 12, z.PagePad).Shrink(0).Children(func() {
			box := env.SearchBox(c, &p.query, i18n.T("搜索设置")).Grow(1).Bind(&p.searchBox)
			if box.Changed() {
				p.scrollTop()
			}
			if p.focusSearch {
				p.searchBox.Focus(c)
				p.focusSearch = false
			}
		})
	}
	if !p.finding() {
		p.sectionStrip(c)
	}
	scroll := p.e.Scroll(c, env.Settings).Grow(1).Basis(0).MinHeight(0)
	if p.hasPending() {
		scroll.Padding(0) // the 应用 bar is what lies over the bar of tabs
	}
	scroll.Children(func() {
		ui.Column(c.Key(p.onScreen)).FillWidth().Padding(0, z.PagePad, 12, z.PagePad).Gap(z.CardGap).Children(section)
	})
	p.pendingBar(c)
}

// sectionStrip is the strip of sections. The one shown last scrolls into
// view.
func (p *Page) sectionStrip(c *ui.Context) {
	k, z := env.Tokens(c), env.Sizes(c)
	view := ui.ScrollHorizontal(c.Key("sections")).Scrollbars(false).Row().FillWidth().Shrink(0).Gap(8).AlignItems(ui.Center).
		Padding(0, z.PagePad, 12, z.PagePad).Role(ui.RoleTabList).Label(i18n.T("设置分栏")).FocusGroup(ui.Horizontal)
	env.HorizontalWheel(view, &p.strip).Children(func() {
		for _, tab := range p.tabsShown() {
			on, name := tab == p.tab, i18n.T(tabNames[tab])
			chip := ui.ButtonBase(c.Key(tabKeys[tab])).MinHeight(z.Control).Padding(4, 20).Shrink(0).Radius(env.RadiusFull).
				Role(ui.RoleTab).Selected(on).Label(name).Background(k.Card).TextColor(k.Text).Cursor(ui.CursorPointer)
			env.Elevate(c, chip, env.ElevButton)
			if on {
				chip.DrawOver(func(pt *ui.Painter, r ui.Rect) { pt.Stroke(r, k.Ring, r.H/2, k.RingWidth) })
			}
			chip.Children(func() { env.Text(c, env.TextControl, name).SingleLine() })
			if on && p.stripTab != tab {
				p.stripTab = tab
				smooth := ui.Smooth
				chip.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollNearest, Inline: ui.ScrollCenter, Animation: &smooth})
			}
			if chip.Clicked() {
				p.requestTab(tab)
			}
		}
	})
}

// scrollTop shows the page from its start.
func (p *Page) scrollTop() {
	if p.e.PhoneScroll != nil {
		p.e.PhoneScroll(env.Settings).Y = 0
	}
}

// PhoneActions is env.PhoneBar: the search, which shows a field under the
// title.
func (p *Page) PhoneActions(c *ui.Context) {
	if env.IconButton(c, p.e.Kit, "search", i18n.T("搜索设置")).Expanded(p.searching).Clicked() {
		if p.searching || p.query != "" {
			p.searching, p.query = false, ""
		} else {
			p.searching, p.focusSearch = true, true
		}
		c.Invalidate() // the bar draws before the page
	}
}

// phoneSub is a page pushed inside a section on a phone: an editor of one
// text, a list of choices, or a page of its own (body).
type phoneSub struct {
	title string
	// The editor: text is edited in place and save gets it on 完成 and on
	// back; an error it returns keeps the page open and shows under the
	// input. multiline edits lines, mono shows monospace, numeric asks
	// for the number keyboard, address for a URL's, readOnly only shows it.
	// done is its button, 完成 unless set.
	text                                        string
	note, placeholder, done                     string
	multiline, mono, numeric, address, readOnly bool
	save                                        func(text string) error
	err                                         string
	// The choices: picking one calls choose and pops the page. More than a menu
	// is for have a search over them.
	options []string
	query   string
	scroll  ui.ScrollState
	value   string
	choose  func(v string)
	// body draws a page of its own (a list of rules, its editor).
	body func(c *ui.Context)
	// back runs as the page pops, before it closes.
	back func()
}

// PhoneSub is env.PhoneStack: the pushed page's title and the section's
// name under it.
func (p *Page) PhoneSub() (string, string, bool) {
	if p.sub == nil {
		return "", "", false
	}
	return p.sub.title, p.TabTitle(), true
}

// PhonePop closes the pushed page; an editor saves what it holds first,
// and stays open when that fails.
func (p *Page) PhonePop() {
	sub := p.sub
	if sub == nil {
		return
	}
	if sub.save != nil && !sub.readOnly {
		if err := sub.save(sub.text); err != nil {
			sub.err = err.Error()
			return
		}
	}
	if sub.back != nil {
		sub.back()
	}
	p.clearAndroidAppIcons()
	p.sub = nil
}

// pushEdit pushes an editor of text; save gets the new text.
func (p *Page) pushEdit(title, note, text string, save func(string) error, opts ...func(*phoneSub)) {
	sub := &phoneSub{title: title, note: note, text: text, save: save}
	for _, o := range opts {
		o(sub)
	}
	p.sub = sub
}

// doneOpt is the editor's button, as in the dialog of a computer it is in place
// of.
func doneOpt(label string) func(*phoneSub) { return func(s *phoneSub) { s.done = label } }

func multiline(s *phoneSub) { s.multiline, s.mono = true, true }
func mono(s *phoneSub)      { s.mono = true }
func numeric(s *phoneSub)   { s.numeric, s.mono = true, false }
func address(s *phoneSub)   { s.address, s.mono = true, true }
func readOnly(s *phoneSub)  { s.readOnly = true }
func placeholderOpt(ph string) func(*phoneSub) {
	return func(s *phoneSub) { s.placeholder = ph }
}

// pushChoice pushes the list of options with value checked.
func (p *Page) pushChoice(title, value string, options []string, choose func(string)) {
	p.sub = &phoneSub{title: title, value: value, options: options, choose: choose}
}

// pushPage pushes a page drawn by body.
func (p *Page) pushPage(title string, body func(c *ui.Context)) {
	p.sub = &phoneSub{title: title, body: body}
}

// phoneSubView draws the pushed page.
func (p *Page) phoneSubView(c *ui.Context) {
	sub, z := p.sub, env.Sizes(c)
	room := env.BarRoom(c)
	shown := sub.options
	if len(shown) > env.MenuMost {
		ui.Row(c.Key("sub-search")).Padding(0, z.PagePad, 12, z.PagePad).Shrink(0).Children(func() {
			if env.SearchBox(c, &sub.query, i18n.T("搜索")).Grow(1).Changed() {
				sub.scroll.Y = 0
			}
		})
		finds := env.Finds(sub.query)
		shown = slices.DeleteFunc(slices.Clone(shown), func(o string) bool { return !finds(o) })
	}
	ui.Scroll(c.Key("sub:" + sub.title)).Grow(1).Basis(0).MinHeight(0).FillWidth().TrackScroll(&sub.scroll).Children(func() {
		ui.Column(c).FillWidth().MinWidth(0).Padding(0, z.PagePad, 12+room, z.PagePad).Gap(z.CardGap).Children(func() {
			switch {
			case sub.body != nil:
				sub.body(c)
			case sub.options != nil && len(shown) == 0:
				env.Text(c, env.TextBody, i18n.T("没有找到匹配的结果")).TextColor(env.Tokens(c).Muted).TextAlign(ui.Center).Padding(24, 0).Role(ui.RoleStatus)
			case sub.options != nil:
				phoneGroup(c, func() {
					for _, o := range shown {
						if phoneCheckRow(c, p.e.Kit, o, o == sub.value) {
							choose := sub.choose
							p.sub = nil
							if o != sub.value && choose != nil {
								choose(o)
							}
						}
					}
				})
			default:
				p.phoneEditor(c, sub)
			}
		})
	})
}

// phoneEditor is the editor of one text: its row, several lines on a card, what is
// wrong with it, the note under it, and its button.
func (p *Page) phoneEditor(c *ui.Context, sub *phoneSub) {
	if sub.multiline {
		env.Card(c).Padding(12).Gap(8).Children(func() {
			linesField(c, "sub-edit", sub.title, &sub.text, sub.err, 8, 24).ReadOnly(sub.readOnly).Placeholder(sub.placeholder)
			if sub.err != "" {
				errorText(c, sub.err)
			}
			if sub.note != "" {
				env.Text(c, env.TextCaption, sub.note).TextColor(env.Tokens(c).Muted).PaddingX(4)
			}
		})
	} else {
		env.RowGroup(c, func() { p.phoneEditorRow(c, sub) }, env.RowGroupOptions{Note: sub.note})
	}
	if !sub.readOnly {
		wideSubmit(c, env.Btn{Kind: env.Primary, Label: valueOr(sub.done, i18n.T("完成")), OnClick: p.PhonePop})
	}
}

func (p *Page) phoneEditorRow(c *ui.Context, sub *phoneSub) {
	in := env.RowInput(c, &sub.text, env.RowInputOptions{Label: sub.title, Placeholder: sub.placeholder, Err: sub.err}).
		Autocorrect(false).Capitalize(ui.CapitalizeNone).ReadOnly(sub.readOnly)
	if sub.mono {
		in.Font("monospace")
	}
	if sub.numeric {
		in.Keyboard(ui.KeyboardNumber).FontFeatures("tnum")
	}
	if sub.address {
		env.AddressKeys(in)
	}
	if in.Changed() {
		sub.err = ""
	}
	if in.Submitted() {
		env.ShowErrors(c)
		p.PhonePop()
	}
}

// textField is a full-width field of a pushed page, for names and
// addresses: nothing corrects what is typed.
func textField(c *ui.Context, key, label string, text *string, placeholder, err string) ui.Element {
	return env.Input(c.Key(key), text, err).Label(label).Placeholder(placeholder).Autocorrect(false).Capitalize(ui.CapitalizeNone)
}

// wideButton is a button as wide as the pushed page.
func wideButton(c *ui.Context, b env.Btn) ui.Element {
	return env.Button(c.Key("wide:"+b.Label), b).FillWidth().Justify(ui.Center)
}

// wideSubmit is a wideButton that submits the page's rows (env.SubmitButton),
// which say once more what is wrong with them.
func wideSubmit(c *ui.Context, b env.Btn) {
	env.SubmitButton(c.Key("wide"), b).FillWidth().Justify(ui.Center)
}

func phoneGroupBox(c *ui.Context) ui.Element {
	return env.Card(c).FillWidth().MinWidth(0).Clip().Dividers(1, env.CardHair(c))
}

// phoneGroup is a card of rows with hairlines between them.
func phoneGroup(c *ui.Context, rows func()) {
	phoneGroupBox(c).Children(rows)
}

// navRow is an env.NavRow; it reports a tap.
func (p *Page) navRow(c *ui.Context, label, desc, value string) bool {
	return env.NavRow(c, p.e.Kit, label, desc, value).Clicked()
}

// actionRow is an env.ActionRow, whose Clicked reports a tap.
func actionRow(c *ui.Context, label string, danger, disabled bool) ui.Element {
	return env.ActionRow(c, label, danger, disabled)
}

// valueText is a value at a row's end.
func valueText(c *ui.Context, value string) ui.Element { return env.RowValue(c, value) }

// valueOr is a value as a row shows it: placeholder when empty.
func valueOr(v, empty string) string {
	if strings.TrimSpace(v) == "" {
		return empty
	}
	return v
}

// linesValue is a list's value as a row shows it: how many lines it has,
// or 未设置.
func linesValue(text string) string {
	n := len(lines(text))
	if n == 0 {
		return i18n.T("未设置")
	}
	return i18n.Tn(n, "%d 条", n)
}

// phoneErr is a field's error message as an editor's error, nil when none.
func phoneErr(msg string) error {
	if msg == "" {
		return nil
	}
	return errors.New(msg)
}

// phonePortRow is 代理端口 on a phone (iOS): the port and ›, its editor behind.
func (p *Page) phonePortRow(c *ui.Context, s model.Settings) {
	if p.navRow(c, i18n.T("代理端口"), i18n.T("HTTP 和 SOCKS5 共用"), strconv.Itoa(s.MixedPort)) {
		p.pushEdit(i18n.T("代理端口"), "1–65535", strconv.Itoa(s.MixedPort), func(v string) error {
			p.port.text = v
			p.portErr = ""
			p.commitPort(p.current())
			return phoneErr(p.portErr)
		}, numeric)
	}
}

// phoneDelayRows are 测速地址 and 测速超时 on a phone.
func (p *Page) phoneDelayRows(c *ui.Context, s model.Settings) {
	// Under its label: at the row's end the address would be cut.
	if p.navRow(c, i18n.T("测速地址"), s.DelayURL, "") {
		p.pushEdit(i18n.T("测速地址"), i18n.T("默认 www.gstatic.com/generate_204"), s.DelayURL, func(v string) error {
			p.delayURL.text, p.delayURLErr = v, ""
			p.commitDelayURL(p.current())
			return phoneErr(p.delayURLErr)
		}, address)
	}
	ms := strconv.Itoa(s.DelayTimeoutMs)
	if p.navRow(c, i18n.T("测速超时"), "", i18n.Tf("%s 毫秒", ms)) {
		p.pushEdit(i18n.T("测速超时"), i18n.Tf("毫秒，%d–%d", minDelayMs, maxDelayMs), ms, func(v string) error {
			p.delayMs.text, p.delayMsErr = v, ""
			p.commitDelayMs(p.current())
			return phoneErr(p.delayMsErr)
		}, numeric)
	}
}

// subNames are the subscriptions' names in order, and the maps between
// names and IDs.
func (p *Page) subNames() ([]string, map[string]string, map[string]string) {
	subs := p.e.API.Subscriptions()
	names := make([]string, 0, len(subs))
	byName, byID := map[string]string{}, map[string]string{}
	for _, sub := range subs {
		names = append(names, sub.Name)
		byName[sub.Name] = sub.ID
		byID[sub.ID] = sub.Name
	}
	return names, byName, byID
}

// phoneWiFiRule edits the rule of ssid: the subscription it switches to,
// and 删除规则.
func (p *Page) phoneWiFiRule(c *ui.Context, ssid string) {
	s := p.current()
	names, byName, byID := p.subNames()
	i := slices.IndexFunc(p.wifiRules(s), func(r model.SSIDRule) bool { return r.SSID == ssid })
	if i < 0 {
		p.sub = nil // deleted
		return
	}
	cur := byID[p.wifiRules(s)[i].SubscriptionID]
	options := append([]string{i18n.T(wifiNoSwitch)}, names...)
	env.RowGroup(c, func() {
		env.RowChoice(c, env.RowChoiceOptions{Label: i18n.T("切换到"), Value: valueOr(cur, options[0]), Options: options, Disabled: p.saving,
			OnPick: func(i int) { p.setWiFiRule(s, ssid, byName[options[i]]) }})
	})
	phoneGroup(c, func() {
		if actionRow(c, i18n.T("删除规则"), true, p.saving).Clicked() {
			p.sub = nil
			p.deleteWiFiRule(ssid)
		}
	})
}

// phoneCheckRow is a row of a list of choices, checked when on; it
// reports a tap.
func phoneCheckRow(c *ui.Context, kit env.Kit, label string, on bool) bool {
	k, z := env.Tokens(c), env.Sizes(c)
	row := ui.ButtonBase(c.Key("check:"+label)).Row().FillWidth().MinWidth(0).MinHeight(z.SettingRow).Padding(8, 16, 8, 20).Gap(12).
		AlignItems(ui.Center).Justify(ui.Start).Label(label).Role(ui.RoleRadio).Checked(on).Cursor(ui.CursorPointer).
		KeepFocus() // the keyboard of the search going would move the row from under the finger
	hoverGround(c, row, 0)
	row.Children(func() {
		env.Text(c, env.TextBodyStrong, label).Grow(1).Shrink(1).MinWidth(0)
		mark := ui.Box(c).Size(z.Icon, z.Icon).Shrink(0)
		if on {
			mark.TextColor(k.Accent).Children(func() { kit.Icon(c, "check", z.Icon) })
		}
	})
	return row.Clicked()
}
