package settings

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// snfForm is the 嗅探 tab's editable copy of model.SnifferSettings, minus
// Enable, which applies at once through SaveSettings.
type snfForm struct {
	takeOver                       bool
	http, tls, quic                bool
	httpPorts, tlsPorts, quicPorts string
	override, pureIP               bool
	force, skip, skipAddr          string
}

// The ports' placeholders: what an empty field stands for (app's default
// settings; profile/compose.go).
const (
	snfHTTPHint = "80, 8080-8880"
	snfTLSHint  = "443, 8443" // TLS and QUIC
)

func snfFormFrom(s model.SnifferSettings) snfForm {
	return snfForm{takeOver: s.TakeOver, http: s.HTTP, tls: s.TLS, quic: s.QUIC, httpPorts: s.HTTPPorts, tlsPorts: s.TLSPorts, quicPorts: s.QUICPorts,
		override: s.OverrideDestination, pureIP: s.ParsePureIP, force: joinLines(s.ForceDomain), skip: joinLines(s.SkipDomain), skipAddr: joinLines(s.SkipDstAddress)}
}

// toSettings returns the sniffer settings with enable taken from the saved value.
func (f snfForm) toSettings(enable bool) model.SnifferSettings {
	return model.SnifferSettings{Enable: enable, TakeOver: f.takeOver, HTTP: f.http, TLS: f.tls, QUIC: f.quic,
		HTTPPorts: ports(f.httpPorts), TLSPorts: ports(f.tlsPorts), QUICPorts: ports(f.quicPorts),
		OverrideDestination: f.override, ParsePureIP: f.pureIP, ForceDomain: lines(f.force), SkipDomain: lines(f.skip), SkipDstAddress: lines(f.skipAddr)}
}

// ports normalises "80,8080-8880" to "80, 8080-8880".
func ports(s string) string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, ", ")
}

func canonSnf(s model.SnifferSettings) model.SnifferSettings {
	return snfFormFrom(s).toSettings(s.Enable)
}

func snfEqual(a, b model.SnifferSettings) bool {
	ca, cb := canonSnf(a), canonSnf(b)
	return ca.Enable == cb.Enable &&
		ca.TakeOver == cb.TakeOver &&
		ca.HTTP == cb.HTTP &&
		ca.TLS == cb.TLS &&
		ca.QUIC == cb.QUIC &&
		ca.HTTPPorts == cb.HTTPPorts &&
		ca.TLSPorts == cb.TLSPorts &&
		ca.QUICPorts == cb.QUICPorts &&
		ca.OverrideDestination == cb.OverrideDestination &&
		ca.ParsePureIP == cb.ParsePureIP &&
		slices.Equal(ca.ForceDomain, cb.ForceDomain) &&
		slices.Equal(ca.SkipDomain, cb.SkipDomain) &&
		slices.Equal(ca.SkipDstAddress, cb.SkipDstAddress)
}

func (p *Page) snfDirty() bool {
	return p.snfInit && !snfEqual(p.snf.toSettings(p.snfLoaded.Enable), p.snfLoaded)
}

func (p *Page) discardSniffer() { p.snf = snfFormFrom(p.snfLoaded) }

func (p *Page) applySniffer() {
	e := p.e
	if p.applying {
		return
	}
	s := p.snf.toSettings(p.current().Sniffer.Enable)
	p.applying = true
	e.Then(func() error { return e.API.ApplySniffer(s) }, func(err error) {
		p.applying = false
		if err != nil {
			e.Toast(err.Error(), true)
			return
		}
		p.snfLoaded = s
		e.Toast(i18n.T("嗅探设置已应用"), false)
	})
}

func (p *Page) snifferTab(c *ui.Context, t *ui.Theme, s model.Settings) {
	e := p.e
	if env.PhoneUI && e.Phone {
		p.snifferPhone(c, t, s)
		return
	}
	f := &p.snf
	enabled := s.Sniffer.Enable
	take := f.takeOver
	ro := !take || !enabled
	// In 跟随订阅 mode the fields show the current subscription's sniffer
	// section (after overrides), not Lanflow's stored draft.
	view := f
	var eff model.EffectiveSniffer
	if !take {
		eff = e.API.EffectiveSniffer()
		shown := snfFormFrom(eff.Settings)
		view = &shown
	}
	// Two columns at ≥1100 pt: the switch, source and protocols on the
	// left, the behaviour on the right.
	env.Columns(c, 24, func() {
		e.Kit.Section(c, i18n.T("嗅探"), "", func() {
			p.switchRow(c, i18n.T("启用嗅探"), i18n.T("从 HTTP、TLS、QUIC 流量中读出真实域名，让按域名的规则对直接用 IP 连接的应用也生效。立即生效"), enabled, func(on bool) {
				s.Sniffer.Enable = on
				// Keep the saved value in step with the form's base so the
				// switch alone never counts as an unapplied change.
				p.snfLoaded.Enable = on
				p.save(s, "", nil)
			})
			e.Kit.Row(c, i18n.T("嗅探设置来源"), "", func() {
				src := 0
				if take {
					src = 1
				}
				if ui.Segmented(c.Key("snf-src"), &src, i18n.T("跟随订阅"), i18n.T("由澜流接管")).Label(i18n.T("嗅探设置来源")).Disabled(!enabled).Changed() {
					f.takeOver = src == 1
				}
			})
			if enabled && !take {
				msg := i18n.Tf("正在使用订阅「%s」中的嗅探设置，以下内容只读。如需修改，请切换到「由澜流接管」。", currentSubName(e))
				if eff.Source == model.EffectiveDefault {
					msg = i18n.Tf("订阅「%s」中没有嗅探设置，内核使用 Mihomo 的默认值（不嗅探任何协议）。以下内容只读。如需修改，请切换到「由澜流接管」。", currentSubName(e))
				}
				p.sectionBanner(c, "info", msg, nil)
			}
		})
		e.Kit.Section(c, i18n.T("协议与端口"), "", func() {
			proto := func(name, key, hint string, portsText *string, on *bool) {
				e.Kit.Row(c, name, "", func() {
					ui.Row(c).Gap(10).Children(func() {
						ui.TextInput(c.Key(key+"-ports"), portsText).Font("monospace").FontSize(12).Width(160).ReadOnly(ro).Label(i18n.Tf("%s 端口", name)).Placeholder(hint)
						ui.Switch(c.Key(key+"-on"), on).Label(name).Disabled(ro)
					})
				})
			}
			proto("HTTP", "snf-http", snfHTTPHint, &view.httpPorts, &view.http)
			proto("TLS", "snf-tls", snfTLSHint, &view.tlsPorts, &view.tls)
			proto("QUIC", "snf-quic", snfTLSHint, &view.quicPorts, &view.quic)
		})
	}, func() {
		e.Kit.Section(c, i18n.T("行为"), "", func() {
			e.Kit.Row(c, i18n.T("用嗅探结果覆盖目标地址"), i18n.T("按嗅探到的域名重新解析并连接（override-destination）"), func() {
				ui.Switch(c.Key("snf-override"), &view.override).Label(i18n.T("用嗅探结果覆盖目标地址")).Disabled(ro)
			})
			e.Kit.Row(c, i18n.T("嗅探纯 IP 连接"), i18n.T("对没有域名的连接也尝试嗅探（parse-pure-ip）"), func() {
				ui.Switch(c.Key("snf-pure"), &view.pureIP).Label(i18n.T("嗅探纯 IP 连接")).Disabled(ro)
			})
			p.textRow(c, t, i18n.T("强制嗅探的域名"), i18n.T("每行一个，+. 表示包含所有子域名（force-domain）"), "snf-force", &view.force, 2, ro)
			p.textRow(c, t, i18n.T("跳过嗅探的域名"), i18n.T("每行一个（skip-domain）"), "snf-skip", &view.skip, 2, ro)
			p.textRow(c, t, i18n.T("跳过嗅探的目标地址"), i18n.T("IP 或网段，每行一个（skip-dst-address）"), "snf-skipaddr", &view.skipAddr, 2, ro)
		})
	})
}

// snifferPhone is the 嗅探 tab on a phone: the source a choice, each
// protocol a switch and its ports a row pushing their editor, the lists
// pushing theirs; edits collect for the 应用 bar as on a desktop.
func (p *Page) snifferPhone(c *ui.Context, t *ui.Theme, s model.Settings) {
	e := p.e
	f := &p.snf
	enabled := s.Sniffer.Enable
	take := f.takeOver
	ro := !take || !enabled
	view := f
	var eff model.EffectiveSniffer
	if !take {
		eff = e.API.EffectiveSniffer()
		shown := snfFormFrom(eff.Settings)
		view = &shown
	}
	srcOpts := []string{i18n.T("跟随订阅"), i18n.T("由澜流接管")}
	e.Kit.Section(c, i18n.T("嗅探"), "", func() {
		p.switchRow(c, i18n.T("启用嗅探"), i18n.T("从 HTTP、TLS、QUIC 流量中读出真实域名，让按域名的规则对直接用 IP 连接的应用也生效。立即生效"), enabled, func(on bool) {
			s.Sniffer.Enable = on
			p.snfLoaded.Enable = on
			p.save(s, "", nil)
		})
		src := srcOpts[0]
		if take {
			src = srcOpts[1]
		}
		p.phoneChoiceRow(c, i18n.T("嗅探设置来源"), "", src, srcOpts, !enabled, func(v string) { f.takeOver = v == srcOpts[1] })
	})
	if enabled && !take {
		msg := i18n.Tf("正在使用订阅「%s」中的嗅探设置，以下内容只读。如需修改，请切换到「由澜流接管」。", currentSubName(e))
		if eff.Source == model.EffectiveDefault {
			msg = i18n.Tf("订阅「%s」中没有嗅探设置，内核使用 Mihomo 的默认值（不嗅探任何协议）。以下内容只读。如需修改，请切换到「由澜流接管」。", currentSubName(e))
		}
		e.Kit.Banner(c, "info", msg, nil)
	}
	p.phoneSection(c, i18n.T("协议与端口"), i18n.T("端口用逗号分隔，可写范围，例如 80, 8080-8880"), func() {
		proto := func(name, key, hint string, portsText *string, on *bool) {
			p.phoneSwitchRow(c, key+"-on", name, "", on, ro)
			label := i18n.Tf("%s 端口", name)
			value := valueOr(*portsText, i18n.T("未设置"))
			if p.navRow(c, label, "", value) {
				opts := []func(*phoneSub){mono, placeholderOpt(hint)}
				if ro {
					opts = append(opts, readOnly)
				}
				p.pushEdit(label, i18n.T("端口用逗号分隔，可写范围，例如 80, 8080-8880"), *portsText, func(v string) error { *portsText = v; return nil }, opts...)
			}
		}
		proto("HTTP", "snf-http", snfHTTPHint, &view.httpPorts, &view.http)
		proto("TLS", "snf-tls", snfTLSHint, &view.tlsPorts, &view.tls)
		proto("QUIC", "snf-quic", snfTLSHint, &view.quicPorts, &view.quic)
	})
	e.Kit.Section(c, i18n.T("行为"), "", func() {
		p.phoneSwitchRow(c, "snf-override", i18n.T("用嗅探结果覆盖目标地址"), i18n.T("按嗅探到的域名重新解析并连接（override-destination）"), &view.override, ro)
		p.phoneSwitchRow(c, "snf-pure", i18n.T("嗅探纯 IP 连接"), i18n.T("对没有域名的连接也尝试嗅探（parse-pure-ip）"), &view.pureIP, ro)
		p.textRow(c, t, i18n.T("强制嗅探的域名"), i18n.T("每行一个，+. 表示包含所有子域名（force-domain）"), "snf-force", &view.force, 2, ro)
		p.textRow(c, t, i18n.T("跳过嗅探的域名"), i18n.T("每行一个（skip-domain）"), "snf-skip", &view.skip, 2, ro)
		p.textRow(c, t, i18n.T("跳过嗅探的目标地址"), i18n.T("IP 或网段，每行一个（skip-dst-address）"), "snf-skipaddr", &view.skipAddr, 2, ro)
	})
}
