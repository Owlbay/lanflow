package rules

import (
	"net"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/rules/ruleform"
)

// The 测试规则 dialog (docs/design.md §6.8) and the way from its result to
// the rule.

func (p *Page) testDialog(c *ui.Context) {
	if !p.testOpen {
		return
	}
	if p.testOutdated() {
		p.dropTestResult()
	}
	p.mu.Lock()
	res, errText, testing, stale := p.testResult, p.testErr, p.testing, p.testStale
	p.mu.Unlock()
	env.Dialog(c, &p.testOpen, env.DialogOptions{Title: i18n.T("测试规则"), Width: 520}, func() {
		k := env.Tokens(c)
		env.DialogFields(c, 12, func() {
			ui.Row(c).Gap(8).AlignItems(ui.Start).Children(func() {
				ui.Column(c).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
					in := env.Input(c.Key("host"), &p.testHost, "").Placeholder(i18n.T("域名或 IP，例如 www.google.com")).AutoFocus().Label(i18n.T("域名或 IP"))
					if in.Submitted() {
						p.runTest()
					}
				})
				b := env.Btn{Label: i18n.T("测试"), Disabled: testing || strings.TrimSpace(p.testHost) == "", OnClick: p.runTest}
				if testing {
					b.Label, b.Busy = i18n.T("测试中…"), true
				}
				env.SubmitButton(c.Key("test"), b).MinHeight(env.Sizes(c).Field).Shrink(0)
			})
			switch {
			case errText != "":
				env.Text(c, env.TextCaption, errText).TextColor(k.BadText).Role(ui.RoleAlert)
			case res != nil:
				p.testResultView(c, *res)
			case stale:
				env.Text(c, env.TextCaption, i18n.T("规则已变化，请重新测试。")).TextColor(k.Muted)
			}
			env.Text(c, env.TextCaption, i18n.T("测试会实际访问一次该地址。")).TextColor(k.Muted)
		})
	}, func() {
		env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("关闭"), OnClick: func() { p.testOpen = false }})
	})
}

func (p *Page) testResultView(c *ui.Context, r model.RuleMatch) {
	k, s := env.Tokens(c), env.Sizes(c)
	ui.Column(c).Gap(6).Padding(12, 14, 12, 14).Radius(s.FieldRadius).Background(k.Track).AlignItems(ui.Start).Children(func() {
		if r.RuleIndex < 0 && r.Rule == "" {
			env.Text(c, env.TextBodyStrong, i18n.Tf("%s 未命中任何规则", r.Host)).Selectable()
			env.Text(c, env.TextCaption, i18n.T("可能是该地址无法访问。")).TextColor(k.Muted).Selectable()
			p.testQuickAdd(c, r)
			return
		}
		src := i18n.T("订阅")
		if r.Custom {
			src = i18n.T("自定义")
		}
		ui.Row(c).Gap(8).GapY(4).AlignItems(ui.Center).Wrap().FillWidth().Children(func() {
			env.Text(c, env.TextBodyStrong, r.Host).SingleLine().Shrink(1).MinWidth(0).Tooltip(r.Host).Selectable()
			env.Text(c, env.TextBody, i18n.T("命中|动词")).TextColor(k.Muted).SingleLine().Shrink(0)
			env.Text(c, env.TextCaption, src).TextColor(k.Muted).SingleLine().Shrink(0)
			if r.RuleIndex >= 0 {
				label := i18n.Tf("规则 #%d", r.RuleIndex+1)
				link := env.LinkText(c.Key("jump-rule"), label, label).Tooltip(i18n.T("定位到该规则")).Shrink(0)
				if p.e.Touch {
					// Large enough for a finger, on the first line or wrapped
					// to the next: it reaches into the space around the line,
					// below no further than the gap, as what follows is on top.
					link.Padding(16, 8, 12, 8).Margin(-10, 0, -6, -8).MinWidth(env.TouchSize).MinHeight(env.TouchSize)
				}
				if link.Clicked() {
					p.jumpToRule(r)
				}
			}
		})
		// r.Rule is the type, then "," and the payload if there is one.
		typ, payload, hasPayload := strings.Cut(r.Rule, ",")
		rule := env.RuleTypeLabel(typ)
		if hasPayload {
			rule += "," + payload
		}
		env.Text(c, env.TextCaption, rule).Font("monospace").Selectable()
		chain := []string{env.TargetName(r.Policy)}
		for i, hop := range r.Chain {
			if i == 0 && hop == r.Policy {
				continue
			}
			chain = append(chain, env.TargetName(hop))
		}
		env.Text(c, env.TextCaption, i18n.Tf("走向 %s", strings.Join(chain, " › "))).Selectable()
		p.testQuickAdd(c, r)
	})
}

// testQuickAdd offers a custom rule for the address tested.
func (p *Page) testQuickAdd(c *ui.Context, r model.RuleMatch) {
	if strings.TrimSpace(r.Host) == "" {
		return
	}
	env.Button(c.Key("quick-add-rule"), env.Btn{Kind: env.Secondary, Label: i18n.T("添加自定义规则"), OnClick: func() {
		p.testOpen = false
		p.form.Open(p.quickAddRuleFromMatch(r))
	}}).Margin(4, 0, 0, 0)
}

func (p *Page) quickAddRuleFromMatch(r model.RuleMatch) model.CustomRule {
	host := strings.TrimSpace(r.Host)
	typ := "DOMAIN"
	payload := host
	if ip := strings.Trim(host, "[]"); net.ParseIP(ip) != nil {
		typ = "IP-CIDR"
		payload = ruleform.CIDROf(ip)
	}
	target := r.Policy
	if target == "" && p.e != nil {
		target = p.e.API.Proxies().MainGroup
	}
	return model.CustomRule{
		Type:    typ,
		Payload: payload,
		Target:  target,
	}
}

// testOutdated reports whether the rules are not those a test result was
// read against: its numbers would point at other rules.
func (p *Page) testOutdated() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.testResult != nil && p.testSig != 0 && p.testSig != p.sig
}

// dropTestResult clears a result that no longer fits the rules; the dialog
// says so in its place.
func (p *Page) dropTestResult() {
	p.mu.Lock()
	p.testResult, p.testStale = nil, true
	p.mu.Unlock()
}

// testedRule finds the rule of a test result in rules: by its ID when it is
// a custom one, else by its position. It is nil when the rule there is no
// longer the one tested.
func testedRule(rules []model.Rule, r model.RuleMatch) *model.Rule {
	for i := range rules {
		x := &rules[i]
		if x.CustomID != r.CustomID || (r.CustomID == "" && x.Index != r.RuleIndex) {
			continue
		}
		text := x.Type
		if x.Payload != "" {
			text += "," + x.Payload
		}
		if text != r.Rule {
			return nil
		}
		return x
	}
	return nil
}

func (p *Page) jumpToRule(r model.RuleMatch) (int, bool) {
	rules := p.loadRules()
	if p.testOutdated() {
		p.dropTestResult()
		return -1, false
	}
	var custom []model.CustomRule
	if r.CustomID != "" {
		custom = p.loadCustomRules()
	}
	return p.jumpToRuleIn(rules, custom, r)
}

// jumpToRuleIn closes the test dialog, clears any filters that would hide r,
// scrolls the list/table to the matched rule, and marks it for brief
// highlight. When the rule is gone or another one took its place, the dialog
// stays and asks for a new test.
func (p *Page) jumpToRuleIn(rules []model.Rule, custom []model.CustomRule, r model.RuleMatch) (int, bool) {
	if r.RuleIndex < 0 {
		p.testOpen = false
		return -1, false
	}
	target := testedRule(rules, r)
	if target == nil || (r.CustomID != "" && !slices.ContainsFunc(custom, func(cr model.CustomRule) bool { return cr.ID == r.CustomID })) {
		p.dropTestResult()
		return -1, false
	}
	p.testOpen = false
	if r.CustomID != "" {
		if p.filter != showCustom {
			p.filter = showAll
		}
		if h := *target; p.onlyHit && h.HitCount == 0 || p.onlyDisabled && !h.Disabled {
			p.onlyHit, p.onlyDisabled = false, false
		}
		findCustom := func(list []model.CustomRule) int {
			return slices.IndexFunc(list, func(cr model.CustomRule) bool { return cr.ID == r.CustomID })
		}
		list := p.filteredCustomRules(custom, p.lowerQuery())
		if findCustom(list) < 0 {
			p.query = ""
			list = p.filteredCustomRules(custom, "")
		}
		if p.onlyHit || p.onlyDisabled {
			list, _ = p.customRows(rules)
		}
		idx := findCustom(list)
		p.highlightRuleIndex = target.Index
		p.highlightCustomID = r.CustomID
		p.highlightUntil = time.Now().Add(jumpHighlightDuration)
		p.customList.ScrollTo(idx, ui.Center)
		p.pendingPhoneJump = target.Index
		return idx, true
	}

	findRow := func(rows []int) int {
		for i, pos := range rows {
			if rules[pos].Index == r.RuleIndex {
				return i
			}
		}
		return -1
	}
	if p.filter != showSub {
		p.filter = showAll
	}
	rows := p.subRows(rules)
	rowIdx := findRow(rows)
	if rowIdx < 0 {
		p.query = ""
		p.onlyHit = false
		p.onlyDisabled = false
		rows = p.subRows(rules)
		rowIdx = findRow(rows)
	}
	if rowIdx < 0 {
		return -1, false
	}
	p.highlightRuleIndex = r.RuleIndex
	p.highlightCustomID = ""
	p.highlightUntil = time.Now().Add(jumpHighlightDuration)
	p.table.Choose(rowIdx)
	p.table.ScrollTo(rowIdx, ui.Center)
	p.pendingPhoneJump = r.RuleIndex
	return rowIdx, true
}

func (p *Page) isSubHighlightActive() bool {
	if p.highlightRuleIndex < 0 || p.highlightCustomID != "" {
		return false
	}
	if time.Now().After(p.highlightUntil) {
		p.highlightRuleIndex = -1
		return false
	}
	return true
}

func (p *Page) isSubRuleHighlighted(ruleIndex int) bool {
	return p.isSubHighlightActive() && p.highlightRuleIndex == ruleIndex
}

func (p *Page) isCustomHighlighted(id string) bool {
	if p.highlightCustomID == "" || p.highlightCustomID != id {
		return false
	}
	if time.Now().After(p.highlightUntil) {
		p.highlightCustomID = ""
		p.highlightRuleIndex = -1
		return false
	}
	return true
}

func (p *Page) runTest() {
	e := p.e
	host := strings.TrimSpace(p.testHost)
	p.mu.Lock()
	if host == "" || p.testing {
		p.mu.Unlock()
		return
	}
	p.testing, p.testErr, p.testResult, p.testStale = true, "", nil, false
	p.mu.Unlock()
	// The core still has a rule deleted that can be taken back: it would be
	// the one hit, and is not on the page to jump to.
	e.FlushUndo()
	e.Run(func() error {
		var sig uint64
		if rules := e.API.Rules(); len(rules) > 0 {
			sig = rulesSig(rules)
		}
		res, err := e.API.TestRule(host)
		p.mu.Lock()
		defer p.mu.Unlock()
		p.testing = false
		if err != nil {
			p.testErr = err.Error()
		} else {
			p.testResult, p.testSig = &res, sig
		}
		return nil
	}, "")
}
