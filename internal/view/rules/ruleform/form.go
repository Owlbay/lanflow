// Package ruleform is the add / edit custom-rule dialog (docs/design.md
// §6.7), shared by the rules page and the connections page ("此域名始终走…").
package ruleform

import (
	"net"
	"net/netip"
	"slices"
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
	typ      string           // Chinese type name bound to the select
	target   string           // Chinese target name bound to the select
	err      string
	errField bool   // err is of 内容, and shows under it
	errShown string // the err drawn last (env.DialogError)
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
	f.typ = env.RuleTypeName(r.Type)
	f.target = env.TargetName(r.Target)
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
	targets, targetNames := targetOptions(e)
	f.typ = env.RuleTypeName(f.rule.Type)
	if i := slices.Index(targets, f.rule.Target); i >= 0 {
		f.target = targetNames[i]
	}
	if f.target == "" || !slices.Contains(targetNames, f.target) {
		f.target = targetNames[0]
	}
	if f.rule.Target == "" {
		f.rule.Target, f.orig.Target = targets[0], targets[0]
	}
	title := i18n.T("添加规则")
	var footer func()
	if f.rule.ID != "" {
		title = i18n.T("编辑规则")
		if f.OnDelete != nil {
			footer = func() {
				del := env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("删除"), Disabled: f.saving})
				if del.TextColor(env.Tokens(c).BadText).Clicked() {
					f.open = false
					f.OnDelete(f.orig)
				}
			}
		}
	}
	env.Dialog(c, &f.open, env.DialogOptions{
		Title: title, Width: 420,
		OK:      &env.Btn{Label: i18n.T("保存"), Busy: f.saving, OnClick: func() { f.save(e) }},
		Unsaved: f.rule != f.orig,
	}, func() {
		ui.Column(c.Key(f.session)).Gap(12).Children(func() {
			field(c, i18n.T("类型"), func() {
				if env.Select(c.Key("type"), i18n.T("类型"), &f.typ, typeNames).Disabled(f.saving).Changed() {
					f.rule.Type = Types[slices.Index(typeNames, f.typ)]
					f.err = ""
				}
			})
			field(c, i18n.T("内容"), func() {
				err := ""
				if f.errField {
					err = f.err
				}
				in := env.Input(c.Key("payload"), &f.rule.Payload, err).Label(i18n.T("内容")).
					Placeholder(placeholders[f.rule.Type]).ReadOnly(f.saving)
				if f.rule.ID == "" {
					in.AutoFocus()
				}
				if in.Submitted() {
					f.save(e)
				}
				if in.Changed() {
					f.err = ""
				}
			})
			field(c, i18n.T("走向"), func() {
				if env.Select(c.Key("target"), i18n.T("走向"), &f.target, targetNames).Disabled(f.saving).Changed() {
					if i := slices.Index(targetNames, f.target); i >= 0 {
						f.rule.Target = targets[i]
					}
				}
			})
			env.Text(c, env.TextCaption, i18n.T("优先于订阅规则")).TextColor(env.Tokens(c).Muted)
			if !f.errField {
				env.DialogError(c, f.err, &f.errShown)
			}
		})
	}, footer)
}

// field is a labelled field of the dialog.
func field(c *ui.Context, label string, fn func()) {
	ui.Column(c.Key(label)).Gap(6).AlignItems(ui.Start).FillWidth().Children(func() {
		env.Text(c, env.TextCaption, label).TextColor(env.Tokens(c).Muted)
		fn()
	})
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
	f.err, f.errField, f.saving = "", false, true
	// A rule deleted that can still be taken back goes first.
	e.FlushUndo()
	e.Then(func() error {
		var err error
		r, err = e.API.SaveCustomRule(r)
		return err
	}, func(err error) {
		f.saving = false
		switch {
		case err != nil:
			f.err = err.Error() // the dialog stays
		default:
			f.open = false
			if f.Shown == nil || !f.Shown(r) {
				e.Toast(i18n.T("规则已保存"), false)
			}
		}
	})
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

// targetOptions lists the selectable targets (policy groups, 直连, 拒绝)
// and their display names.
func targetOptions(e *env.Env) (values, names []string) {
	px := e.API.Proxies()
	for _, g := range px.Groups {
		if g.Hidden || g.Name == "GLOBAL" {
			continue
		}
		values = append(values, g.Name)
		names = append(names, g.Name)
	}
	values = append(values, "DIRECT", "REJECT")
	names = append(names, env.TargetName("DIRECT"), env.TargetName("REJECT"))
	return values, names
}
