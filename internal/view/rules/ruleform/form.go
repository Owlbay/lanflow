// Package ruleform is the add / edit custom-rule dialog (docs/design.md
// §6.7), shared by the rules page and the connections page ("此域名始终走…").
package ruleform

import (
	"net"
	"net/netip"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// Types are the five custom rule types the dialog offers, in menu order.
var Types = []string{"DOMAIN-SUFFIX", "DOMAIN", "DOMAIN-KEYWORD", "IP-CIDR", "PROCESS-NAME"}

var placeholders = map[string]string{
	"DOMAIN-SUFFIX":  "example.com",
	"DOMAIN":         "www.example.com",
	"DOMAIN-KEYWORD": "google",
	"IP-CIDR":        "192.168.0.0/16",
	"PROCESS-NAME":   "Steam",
}

// Form is the dialog's state; keep one per page.
type Form struct {
	// Shown reports whether the page lists the rule just saved, which then
	// needs no toast. Without it there always is one.
	Shown func(model.CustomRule) bool
	// OnDelete deletes the rule being edited, with a way back. Without it
	// the dialog has no 删除.
	OnDelete func(model.CustomRule)

	open     bool
	rule     model.CustomRule
	orig     model.CustomRule // as the dialog opened
	err      string
	errField bool // err is of 内容, and shows in its row
	saving   bool
	session  int
}

// Open shows the dialog for r: an empty ID adds a new rule, otherwise it
// edits r.
func (f *Form) Open(r model.CustomRule) {
	if r.Type == "" {
		r.Type = Types[0]
	}
	f.rule, f.orig = r, r
	f.err, f.saving, f.open = "", false, true
	f.session++
}

// IsOpen reports whether the dialog shows.
func (f *Form) IsOpen() bool { return f.open }

// Rule returns the rule as currently edited (for tests).
func (f *Form) Rule() model.CustomRule { return f.rule }

// Error returns the validation or save error shown in the dialog.
func (f *Form) Error() string { return f.err }

// View draws the dialog while it is open. Call it once per build.
func (f *Form) View(c *ui.Context, e *env.Env) {
	if !f.open {
		return
	}
	typeNames := make([]string, len(Types))
	for i, ty := range Types {
		typeNames[i] = env.RuleTypeName(ty)
	}
	targets := targetItems(e)
	if f.rule.Target == "" {
		f.rule.Target, f.orig.Target = targets[0].Value, targets[0].Value
	}
	title := i18n.T("添加规则")
	if f.rule.ID != "" {
		title = i18n.T("编辑规则")
	}
	fieldErr, saveErr := "", f.err
	if f.errField {
		fieldErr, saveErr = f.err, ""
	}
	env.Dialog(c, &f.open, env.DialogOptions{
		Title:   title,
		OK:      &env.Btn{Label: i18n.T("保存"), Busy: f.saving, Disabled: strings.TrimSpace(f.rule.Payload) == "", OnClick: func() { f.save(e) }},
		Enter:   true,
		Err:     saveErr,
		Unsaved: f.rule != f.orig,
	}, func() {
		ui.Column(c.Key(f.session)).Gap(12).Shrink(0).Children(func() {
			env.RowGroup(c, func() {
				env.RowChoice(c, env.RowChoiceOptions{Label: i18n.T("类型"), Value: env.RuleTypeName(f.rule.Type), Disabled: f.saving,
					Options: typeNames, OnPick: func(i int) { f.rule.Type, f.err = Types[i], "" }})
				in := env.RowInput(c, &f.rule.Payload, env.RowInputOptions{Label: i18n.T("内容"),
					Placeholder: placeholders[f.rule.Type], Err: fieldErr})
				in.ReadOnly(f.saving)
				if in.Changed() {
					f.err = ""
				}
				env.RowChoice(c, env.RowChoiceOptions{Label: i18n.T("走向"), Value: env.TargetName(f.rule.Target), Disabled: f.saving,
					Pick: &env.PickOptions{Title: i18n.T("走向"), Items: targets, Value: &f.rule.Target}})
			}, env.RowGroupOptions{Note: i18n.T("优先于订阅规则")})
			if f.rule.ID != "" && f.OnDelete != nil {
				env.RowGroup(c, func() {
					env.RowAction(c, env.Btn{Kind: env.Danger, Label: i18n.T("删除"), Disabled: f.saving, OnClick: func() {
						f.open = false
						f.OnDelete(f.orig)
					}})
				})
			}
		})
	}, nil)
}

func (f *Form) save(e *env.Env) {
	if f.saving {
		return
	}
	r, err := app.NormalizeCustomRule(f.rule)
	if err != nil {
		f.err, f.errField = err.Error(), true
		return
	}
	f.err, f.errField = "", false
	session := f.session
	mine := func() bool { return f.open && f.session == session } // else it was closed since
	// A rule deleted that can still be taken back goes first.
	e.FlushUndo()
	e.WithKey(env.KeyWork{Name: "save-rule", Do: func() error {
		saved, err := e.API.SaveCustomRule(r)
		if err == nil {
			r = saved
		}
		return err
	}, Busy: func(on bool) {
		if mine() {
			f.saving = on
		}
	}, Refused: func(err error, again func()) {
		if mine() {
			f.err = e.RefusedText(err) // the dialog's button does it again
		} else {
			e.NoteRefused("save-rule", err, again)
		}
	}, Done: func(err error) {
		switch {
		case err != nil && mine():
			f.err = err.Error() // the dialog stays
		case err != nil:
			e.Failed(i18n.T("规则没有保存"), err)
		default:
			if mine() {
				f.open = false
			}
			if f.Shown == nil || !f.Shown(r) {
				e.Toast(i18n.T("规则已保存"), false)
			}
		}
	}})
}

// Validate checks a rule as saving it does and returns the user-facing
// problem, or "".
func Validate(r model.CustomRule) string {
	if _, err := app.NormalizeCustomRule(r); err != nil {
		return err.Error()
	}
	return ""
}

// SuffixOf returns a DOMAIN-SUFFIX payload for a connection host such as
// "rr3---sn-i3b7kn7s.googlevideo.com:443": the registrable-ish suffix
// ("googlevideo.com"), honouring common second-level public suffixes such
// as "co.uk" and "com.cn". An IP address is returned as is.
func SuffixOf(host string) string {
	h := host
	if i := strings.LastIndex(h, ":"); i > 0 && !strings.Contains(h[i+1:], "]") && strings.Count(h, ":") == 1 {
		h = h[:i]
	}
	h = strings.Trim(h, "[]")
	if net.ParseIP(h) != nil {
		return h
	}
	h = strings.ToLower(strings.TrimSuffix(h, "."))
	parts := strings.Split(h, ".")
	if len(parts) <= 2 {
		return h
	}
	n := 2
	sld := parts[len(parts)-2] + "." + parts[len(parts)-1]
	if len(parts) >= 3 && secondLevel[sld] {
		n = 3
	}
	return strings.Join(parts[len(parts)-n:], ".")
}

// CIDROf returns an IP-CIDR payload for an IP ("1.2.3.4" → "1.2.3.4/32").
func CIDROf(ip string) string {
	a, err := netip.ParseAddr(strings.Trim(ip, "[]"))
	if err != nil {
		return ip
	}
	if a.Is4() {
		return a.String() + "/32"
	}
	return a.String() + "/128"
}

var secondLevel = map[string]bool{
	"co.uk": true, "org.uk": true, "ac.uk": true, "gov.uk": true, "me.uk": true,
	"com.cn": true, "net.cn": true, "org.cn": true, "gov.cn": true, "edu.cn": true,
	"com.hk": true, "org.hk": true, "com.tw": true, "org.tw": true, "com.au": true,
	"co.jp": true, "ne.jp": true, "or.jp": true, "co.kr": true, "com.sg": true,
	"com.br": true, "com.mx": true, "co.nz": true, "co.in": true, "com.tr": true,
}

// targetItems lists the selectable targets (policy groups, 直连, 拒绝).
func targetItems(e *env.Env) (items []env.PickItem) {
	for _, g := range e.API.Proxies().Groups {
		if g.Hidden || g.Name == "GLOBAL" {
			continue
		}
		items = append(items, env.PickItem{Value: g.Name, Label: g.Name})
	}
	for _, v := range []string{"DIRECT", "REJECT"} {
		items = append(items, env.PickItem{Value: v, Label: env.TargetName(v)})
	}
	return items
}
