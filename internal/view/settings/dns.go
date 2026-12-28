package settings

import (
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// dnsForm is the DNS tab's editable copy of model.DNSSettings, with the
// lists as multi-line texts.
type dnsForm struct {
	takeOver         bool
	mode             int // 0 Fake-IP, 1 真实 IP
	ns, pns, direct  string
	policy           []model.KV
	filter           string
	respect, sysHost bool
	hosts            []model.KV
}

// recommendedDNS is what 使用推荐设置 fills in.
var recommendedDNS = model.DNSSettings{
	TakeOver:              true,
	EnhancedMode:          "fake-ip",
	Nameserver:            []string{"https://dns.alidns.com/dns-query", "https://doh.pub/dns-query"},
	ProxyServerNameserver: []string{"https://dns.alidns.com/dns-query"},
	DirectNameserver:      []string{"system"},
	Policy:                []model.KV{{Key: "geosite:cn", Value: "https://dns.alidns.com/dns-query"}, {Key: "geosite:geolocation-!cn", Value: "https://dns.cloudflare.com/dns-query"}},
	FakeIPFilter:          []string{"*.lan", "*.local", "localhost.ptlogin2.qq.com", "time.*.com", "+.msftconnecttest.com", "+.msftncsi.com"},
	RespectRules:          true,
	UseSystemHosts:        true,
}

func dnsFormFrom(d model.DNSSettings) dnsForm {
	f := dnsForm{takeOver: d.TakeOver, ns: joinLines(d.Nameserver), pns: joinLines(d.ProxyServerNameserver), direct: joinLines(d.DirectNameserver),
		filter: joinLines(d.FakeIPFilter), respect: d.RespectRules, sysHost: d.UseSystemHosts}
	if d.EnhancedMode == "redir-host" {
		f.mode = 1
	}
	f.policy = append([]model.KV(nil), d.Policy...)
	f.hosts = append([]model.KV(nil), d.Hosts...)
	return f
}

func (f dnsForm) toSettings() model.DNSSettings {
	d := model.DNSSettings{TakeOver: f.takeOver, EnhancedMode: "fake-ip", Nameserver: lines(f.ns), ProxyServerNameserver: lines(f.pns),
		DirectNameserver: lines(f.direct), FakeIPFilter: lines(f.filter), RespectRules: f.respect, UseSystemHosts: f.sysHost}
	if f.mode == 1 {
		d.EnhancedMode = "redir-host"
	}
	d.Policy = cleanKV(f.policy)
	d.Hosts = cleanKV(f.hosts)
	return d
}

// cleanKV trims pairs and drops those without a key (nil when none).
func cleanKV(kvs []model.KV) []model.KV {
	var out []model.KV
	for _, kv := range kvs {
		k, v := strings.TrimSpace(kv.Key), strings.TrimSpace(kv.Value)
		if k != "" {
			out = append(out, model.KV{Key: k, Value: v})
		}
	}
	return out
}

// canonDNS normalises a settings value so that form round trips compare equal.
func canonDNS(d model.DNSSettings) model.DNSSettings {
	return dnsFormFrom(d).toSettings()
}

func dnsEqual(a, b model.DNSSettings) bool {
	ca, cb := canonDNS(a), canonDNS(b)
	return ca.TakeOver == cb.TakeOver &&
		ca.EnhancedMode == cb.EnhancedMode &&
		ca.RespectRules == cb.RespectRules &&
		ca.UseSystemHosts == cb.UseSystemHosts &&
		slices.Equal(ca.Nameserver, cb.Nameserver) &&
		slices.Equal(ca.ProxyServerNameserver, cb.ProxyServerNameserver) &&
		slices.Equal(ca.DirectNameserver, cb.DirectNameserver) &&
		slices.Equal(ca.Policy, cb.Policy) &&
		slices.Equal(ca.FakeIPFilter, cb.FakeIPFilter) &&
		slices.Equal(ca.Hosts, cb.Hosts)
}

func (p *Page) dnsDirty() bool {
	return p.dnsInit && !dnsEqual(p.dns.toSettings(), p.dnsLoaded)
}

func (p *Page) discardDNS() {
	p.dns = dnsFormFrom(p.dnsLoaded)
	p.dnsSession++
}

func (p *Page) applyDNS() {
	e := p.e
	if p.applying {
		return
	}
	d := p.dns.toSettings()
	e.WithKey(env.KeyWork{Name: "dns", Do: func() error { return e.API.ApplyDNS(d) }, Busy: p.setApplying, Done: func(err error) {
		if err != nil {
			e.Failed(i18n.T("DNS 设置没有生效"), err)
			return
		}
		p.dnsLoaded = d
	}})
}

func (p *Page) setApplying(on bool) { p.applying = on }

// dnsFollowMsg is the banner of 跟随订阅: whose dns section the
// read-only fields show.
func dnsFollowMsg(eff model.EffectiveDNS, subName string) string {
	msg := i18n.Tf("以下内容只读，来自订阅「%s」。", subName)
	switch {
	case eff.Source == model.EffectiveDefault:
		msg = i18n.Tf("订阅「%s」没有 DNS 设置，域名由系统解析。以下内容只读。", subName)
	case !eff.Enabled:
		msg += i18n.T("该订阅没有启用内置 DNS，域名由系统解析。")
	}
	return msg
}

func (p *Page) dnsTab(c *ui.Context, t *ui.Theme) {
	e := p.e
	if env.PhoneUI && e.Phone {
		p.dnsPhone(c, t)
		return
	}
	f := &p.dns
	take := f.takeOver
	ro := !take
	subName := currentSubName(e)
	// In 跟随订阅 mode the fields show the current subscription's dns
	// section (after overrides), not Lanflow's stored draft.
	view := f
	var eff model.EffectiveDNS
	if ro {
		eff = e.API.EffectiveDNS()
		shown := dnsFormFrom(eff.Settings)
		view = &shown
	}
	button := func(label string, onClick func()) {
		env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: label, OnClick: onClick})
	}
	ui.Column(c.Key(p.dnsSession)).Gap(env.Sizes(c).CardGap).Children(func() {
		e.Kit.Section(c, "", "", func() {
			p.sourceRow(c, i18n.T("DNS 设置来源"), &f.takeOver, false)
			// docs/design.md:536: the banner names the subscription whose
			// dns section the read-only fields show.
			p.sectionBanner(c.Key("follow"), !take, "info", dnsFollowMsg(eff, subName), nil)
			if take {
				e.Kit.Row(c, i18n.T("以下设置整体替换订阅中的 DNS 设置"), "", func() {
					button(i18n.T("使用推荐设置"), func() {
						*f = dnsFormFrom(recommendedDNS)
						p.dnsSession++
					})
				})
			}
		})
		e.Kit.Section(c, i18n.T("解析"), "", func() {
			e.Kit.Row(c, i18n.T("模式"), i18n.T("Fake-IP 响应更快；真实 IP 兼容性更好"), func() {
				env.Segment(c, []string{"Fake-IP", i18n.T("真实 IP")}, view.mode, func(i int) { view.mode = i }).Label(i18n.T("模式")).Disabled(ro)
			})
			p.textRow(c, t, i18n.T("上游服务器"), i18n.T("每行一个，支持 DoH（https://）、DoT（tls://）和普通地址"), "dns-ns", &view.ns, 2, ro)
			p.textRow(c, t, i18n.T("节点域名解析"), i18n.T("只用于解析节点服务器地址"), "dns-pns", &view.pns, 2, ro)
			p.textRow(c, t, i18n.T("直连域名解析"), i18n.T("每行一个；system 表示系统 DNS"), "dns-direct", &view.direct, 2, ro)
			p.boundSwitchRow(c, "dns-respect", i18n.T("遵循分流规则"), i18n.T("DNS 请求也按规则走直连或代理"), &view.respect, ro)
		})
		e.Kit.Section(c, i18n.T("按域名指定服务器"), i18n.T("域名或规则集 → 服务器"), func() {
			p.kvRows(c, "dns-policy", &view.policy, i18n.T("geosite:cn 或 +.example.com"), "https://dns.alidns.com/dns-query", ro)
		})
		e.Kit.Section(c, i18n.T("Fake-IP 与 Hosts"), "", func() {
			p.textRow(c, t, i18n.T("Fake-IP 排除"), i18n.T("这些域名始终返回真实 IP，每行一个，+. 表示包含所有子域名"), "dns-filter", &view.filter, 3, ro)
			p.boundSwitchRow(c, "dns-hosts", i18n.T("使用系统 hosts"), "", &view.sysHost, ro)
			desc := i18n.T("未设置")
			if n := len(cleanKV(view.hosts)); n > 0 {
				desc = i18n.Tn(n, "%d 条", n)
			}
			e.Kit.Row(c, i18n.T("自定义 hosts"), desc, func() {
				env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("编辑…"), Disabled: ro, OnClick: func() { p.hosts.start(hostsText(f.hosts)) }})
			})
		})
	})
}

// sourceStacks is the width of a tablet's window up to which sourceRow has
// its choices under the label: beside it, the English ones run over the
// card's padding.
const sourceStacks = 800

// sourceRow chooses whose settings are used: the subscription's, or
// Lanflow's own.
func (p *Page) sourceRow(c *ui.Context, label string, takeOver *bool, disabled bool) {
	sel := 0
	if *takeOver {
		sel = 1
	}
	segment := func() ui.Element {
		return env.Segment(c, []string{i18n.T("跟随订阅"), i18n.T("由 Lanflow 接管")}, sel, func(i int) { *takeOver = i == 1 }).Label(label).Disabled(disabled)
	}
	if w, _ := c.Size(); env.FormOf(c) == env.FormTablet && w <= sourceStacks {
		stackedRow(c, nil, label, "", func() { segment().FillWidth() })
		return
	}
	p.e.Kit.Row(c, label, "", func() { segment() })
}

// dnsPhone is the DNS tab on a phone: list rows — the source and the mode
// as choices, the lists and hosts pushing editors, the per-domain servers
// a row each — edits collecting for the 应用 bar as on a desktop.
func (p *Page) dnsPhone(c *ui.Context, t *ui.Theme) {
	e := p.e
	f := &p.dns
	take := f.takeOver
	ro := !take
	view := f
	var eff model.EffectiveDNS
	if ro {
		eff = e.API.EffectiveDNS()
		shown := dnsFormFrom(eff.Settings)
		view = &shown
	}
	srcOpts := []string{i18n.T("跟随订阅"), i18n.T("由 Lanflow 接管")}
	modeOpts := []string{"Fake-IP", i18n.T("真实 IP")}
	ui.Column(c.Key(p.dnsSession)).Gap(env.Sizes(c).CardGap).Children(func() {
		foot := i18n.T("以下设置整体替换订阅中的 DNS 设置")
		if ro {
			foot = ""
		}
		p.phoneSection(c, "", foot, func() {
			src := srcOpts[0]
			if take {
				src = srcOpts[1]
			}
			p.phoneChoiceRow(c, i18n.T("DNS 设置来源"), "", src, srcOpts, false, func(v string) { f.takeOver = v == srcOpts[1] })
			if take && actionRow(c, i18n.T("使用推荐设置"), false, false).Clicked() {
				*f = dnsFormFrom(recommendedDNS)
				p.dnsSession++
			}
		})
		env.BannerSlot(c.Key("follow"), ro, env.BannerPlace{Gap: env.Sizes(c).CardGap}, "info", dnsFollowMsg(eff, currentSubName(e)), nil)
		e.Kit.Section(c, i18n.T("解析"), "", func() {
			p.phoneChoiceRow(c, i18n.T("模式"), i18n.T("Fake-IP 响应更快；真实 IP 兼容性更好"), modeOpts[view.mode], modeOpts, ro, func(v string) {
				f.mode = 0
				if v == modeOpts[1] {
					f.mode = 1
				}
			})
			p.textRow(c, t, i18n.T("上游服务器"), i18n.T("每行一个，支持 DoH（https://）、DoT（tls://）和普通地址"), "dns-ns", &view.ns, 2, ro)
			p.textRow(c, t, i18n.T("节点域名解析"), i18n.T("只用于解析节点服务器地址"), "dns-pns", &view.pns, 2, ro)
			p.textRow(c, t, i18n.T("直连域名解析"), i18n.T("每行一个；system 表示系统 DNS"), "dns-direct", &view.direct, 2, ro)
			p.phoneSwitchRow(c, "dns-respect", i18n.T("遵循分流规则"), i18n.T("DNS 请求也按规则走直连或代理"), &view.respect, ro)
		})
		p.phoneSection(c, i18n.T("按域名指定服务器"), i18n.T("域名或规则集 → 服务器"), func() {
			p.phoneKVList(c, &view.policy, kvSpec{
				title: i18n.T("按域名指定服务器"), keyLabel: i18n.T("域名或规则集"), valueLabel: i18n.T("服务器"),
				keyHint: i18n.T("geosite:cn 或 +.example.com"), valueHint: "https://dns.alidns.com/dns-query",
				add: i18n.T("添加服务器…"), del: i18n.T("删除此项"),
			}, ro)
		})
		e.Kit.Section(c, i18n.T("Fake-IP 与 Hosts"), "", func() {
			p.textRow(c, t, i18n.T("Fake-IP 排除"), i18n.T("这些域名始终返回真实 IP，每行一个，+. 表示包含所有子域名"), "dns-filter", &view.filter, 3, ro)
			p.phoneSwitchRow(c, "dns-hosts", i18n.T("使用系统 hosts"), "", &view.sysHost, ro)
			n := len(cleanKV(view.hosts))
			value := i18n.T("未设置")
			if n > 0 {
				value = i18n.Tn(n, "%d 条", n)
			}
			if p.navRow(c, i18n.T("自定义 hosts"), "", value) {
				opts := []func(*phoneSub){multiline, placeholderOpt("router.lan 192.168.1.1"), doneOpt(i18n.T("更新"))}
				if ro {
					opts = append(opts, readOnly)
				}
				p.pushEdit(i18n.T("自定义 hosts"), i18n.T("每行一条：域名，空格，IP 或另一个域名。例如 router.lan 192.168.1.1"), hostsText(view.hosts),
					func(v string) error { f.hosts = parseHosts(v); return nil }, opts...)
			}
		})
	})
}

// textRow is a multi-line list field, minLines high at least: MyGo's own
// minimum of 80 would make every empty one four lines high.
func (p *Page) textRow(c *ui.Context, t *ui.Theme, label, desc, key string, text *string, minLines int, ro bool) {
	if env.PhoneUI && p.e.Phone { // how many lines and ›, an editor of them behind it
		if p.navRow(c, label, desc, linesValue(*text)) {
			opts := []func(*phoneSub){multiline}
			if ro {
				opts = append(opts, readOnly)
			}
			p.pushEdit(label, desc, *text, func(v string) error { *text = v; return nil }, opts...)
		}
		return
	}
	stackedRow(c, t, label, desc, func() { linesField(c, key, label, text, "", minLines, 14).ReadOnly(ro) })
}

// kvRows edits a list of key → value pairs.
func (p *Page) kvRows(c *ui.Context, key string, kvs *[]model.KV, keyHint, valueHint string, ro bool) {
	k, z := env.Tokens(c), env.Sizes(c)
	remove, end := -1, float32(12)
	if ro { // no delete button at the end
		end = 16
	}
	for i := range *kvs {
		ui.Row(c.Key(key+"-"+itoa(i))).Gap(8).Padding(8, end, 8, 20).MinHeight(z.SettingRow).AlignItems(ui.Center).Children(func() {
			rowInput(c, "k", &(*kvs)[i].Key, 0, "").Placeholder(keyHint).Font("monospace").Grow(2).Basis(0).MinWidth(0).ReadOnly(ro).Label(i18n.T("域名或规则集"))
			env.Text(c, env.TextBody, "→").TextColor(k.Muted).Shrink(0)
			rowInput(c, "v", &(*kvs)[i].Value, 0, "").Placeholder(valueHint).Font("monospace").Grow(3).Basis(0).MinWidth(0).ReadOnly(ro).Label(i18n.T("服务器"))
			if !ro {
				env.Button(c.Key("del"), env.Btn{Kind: env.Plain, Icon: "trash", IconOnly: true, Label: i18n.T("删除"), OnClick: func() { remove = i }})
			}
		})
	}
	if ro {
		if len(*kvs) == 0 {
			infoRow(c, i18n.T("未设置"), "", "")
		}
		return
	}
	ui.Row(c.Key(key+"-add")).Padding(8, 16, 8, 20).MinHeight(z.SettingRow).AlignItems(ui.Center).Children(func() {
		env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Icon: "plus", Label: i18n.T("添加"), OnClick: func() { *kvs = append(*kvs, model.KV{}) }})
	})
	if remove >= 0 && remove < len(*kvs) {
		*kvs = append((*kvs)[:remove], (*kvs)[remove+1:]...)
	}
}

func (p *Page) hostsDialog(c *ui.Context) {
	linesDialog(c, &p.hosts, i18n.T("自定义 hosts"), i18n.T("自定义 hosts"), i18n.T("每行一条：域名，空格，IP 或另一个域名。例如 router.lan 192.168.1.1"), i18n.T("更新"), func() {
		p.dns.hosts = parseHosts(p.hosts.text)
	}, nil)
}

// currentSubName returns the name of the subscription in use, or "当前订阅".
func currentSubName(e *env.Env) string {
	for _, s := range e.API.Subscriptions() {
		if s.Current {
			return s.Name
		}
	}
	return i18n.T("当前订阅")
}

func itoa(n int) string { return strconv.Itoa(n) }
