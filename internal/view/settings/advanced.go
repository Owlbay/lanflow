package settings

import (
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// The 高级 tab (docs/design.md §5.8 高级栏): Mihomo's remaining
// inbound, system proxy, TUN, DNS and sniffer options, kept out of the
// everyday tabs. Edits collect in advForm and apply with the sticky
// 应用 bar, like DNS and 嗅探: most of them regenerate the config and
// reload the core (the service patches the few it can apply hot). Empty
// fields mean "the core's default", so nothing changes for users who
// never open the tab.

// advForm is the editable copy of model.AdvancedSettings, lists as
// multi-line texts and numbers as text, so the struct stays comparable.
type advForm struct {
	httpPort, socksPort                       string
	lanAllowed, lanDisallowed, auth, skipAuth string
	pacMode, pacDirectCN                      bool
	pacPort                                   string
	tunStrict, tunEIN                         bool
	tunMTU, tunRoute, tunExclude, tunHijack   string
	tunDevice, tunInclude, tunExclIf          string
	tunExclProc                               string
	tunDNSMode                                string
	ipv6, unifiedDelay, tcpConcurrent         bool
	blockQUIC, keepLongConns                  bool
	findProcess                               string
	keepAliveInterval, keepAliveIdle          string
	disableKeepAlive                          bool
	ifaceName, geodataLoader                  string
	disableETag, storeFakeIP                  bool
	globalUA                                  string
	dnsListen                                 string
	dnsPreferH3                               bool
	dnsCache, dnsDefaultNS, dnsFallback       string
	ffGeoIP                                   bool
	ffCode, ffCIDR, ffDomain                  string
	snfNoForceMapping                         bool
}

func optInt(n int) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n)
}

func advFormFrom(a model.AdvancedSettings) advForm {
	return advForm{
		httpPort: optInt(a.HTTPPort), socksPort: optInt(a.SocksPort),
		lanAllowed: joinLines(a.LANAllowedIPs), lanDisallowed: joinLines(a.LANDisallowedIPs),
		auth: joinLines(a.Authentication), skipAuth: joinLines(a.SkipAuthPrefixes),
		pacMode: a.PACMode, pacDirectCN: a.PACDirectCN, pacPort: optInt(a.PACPort),
		tunStrict: a.TUNStrictRoute, tunEIN: a.TUNEndpointIndependentNAT, tunMTU: optInt(a.TUNMTU),
		tunRoute: joinLines(a.TUNRouteAddress), tunExclude: joinLines(a.TUNRouteExcludeAddress), tunHijack: joinLines(a.TUNDNSHijack), tunDNSMode: a.TUNDNSMode,
		tunDevice: a.TUNDevice, tunInclude: joinLines(a.TUNIncludeInterface), tunExclIf: joinLines(a.TUNExcludeInterface),
		tunExclProc: joinLines(a.TUNExcludeProcess),
		ipv6:        a.IPv6, unifiedDelay: a.UnifiedDelay, tcpConcurrent: a.TCPConcurrent,
		blockQUIC: a.BlockQUIC, keepLongConns: a.KeepLongConnsOnSwitch, findProcess: a.FindProcessMode,
		keepAliveInterval: optInt(a.KeepAliveInterval), keepAliveIdle: optInt(a.KeepAliveIdle), disableKeepAlive: a.DisableKeepAlive,
		ifaceName: a.InterfaceName, geodataLoader: a.GeodataLoader, disableETag: a.DisableETag, storeFakeIP: a.StoreFakeIP, globalUA: a.GlobalUA,
		dnsListen: a.DNSListen, dnsPreferH3: a.DNSPreferH3, dnsCache: a.DNSCacheAlgorithm,
		dnsDefaultNS: joinLines(a.DNSDefaultNameserver), dnsFallback: joinLines(a.DNSFallback),
		ffGeoIP: a.DNSFallbackFilter.GeoIP, ffCode: a.DNSFallbackFilter.GeoIPCode,
		ffCIDR: joinLines(a.DNSFallbackFilter.IPCIDR), ffDomain: joinLines(a.DNSFallbackFilter.Domain),
		snfNoForceMapping: a.SnifferNoForceDNSMapping,
	}
}

// toSettings validates the form against mixedPort and returns the
// settings; the error names the first field that is wrong.
func (f advForm) toSettings(mixedPort int) (model.AdvancedSettings, error) {
	var a model.AdvancedSettings
	var err error
	port := func(label, text string) int {
		if err != nil {
			return 0
		}
		text = strings.TrimSpace(text)
		if text == "" {
			return 0
		}
		n, e := strconv.Atoi(text)
		if e != nil || n < 1 || n > 65535 {
			err = fmt.Errorf(i18n.T("%s须为 1–65535 之间的数字，或留空"), label)
			return 0
		}
		if n == mixedPort {
			err = fmt.Errorf(i18n.T("%s不能与代理端口 %d 相同"), label, mixedPort)
			return 0
		}
		return n
	}
	num := func(label, text string, min, max int) int {
		if err != nil {
			return 0
		}
		text = strings.TrimSpace(text)
		if text == "" {
			return 0
		}
		n, e := strconv.Atoi(text)
		if e != nil || n < min || n > max {
			err = fmt.Errorf(i18n.T("%s须为 %d–%d 之间的数字，或留空"), label, min, max)
			return 0
		}
		return n
	}
	cidrList := func(label, text string) []string {
		if err != nil {
			return nil
		}
		ls := lines(text)
		for _, l := range ls {
			if _, e := netip.ParsePrefix(l); e == nil {
				continue
			}
			if _, e := netip.ParseAddr(l); e == nil {
				continue
			}
			err = fmt.Errorf(i18n.T("%s：「%s」不是有效的 IP 或网段"), label, l)
			return nil
		}
		return ls
	}
	a.HTTPPort = port(i18n.T("HTTP 端口"), f.httpPort)
	a.SocksPort = port(i18n.T("SOCKS 端口"), f.socksPort)
	if err == nil && a.HTTPPort != 0 && a.HTTPPort == a.SocksPort {
		err = errors.New(i18n.T("HTTP 端口和 SOCKS 端口不能相同"))
	}
	a.LANAllowedIPs = cidrList(i18n.T("允许的局域网地址"), f.lanAllowed)
	a.LANDisallowedIPs = cidrList(i18n.T("禁止的局域网地址"), f.lanDisallowed)
	a.Authentication = lines(f.auth)
	for _, l := range a.Authentication {
		if u, _, ok := strings.Cut(l, ":"); err == nil && (!ok || strings.TrimSpace(u) == "") {
			err = fmt.Errorf(i18n.T("代理认证：「%s」应写成 用户名:密码"), l)
		}
	}
	a.SkipAuthPrefixes = cidrList(i18n.T("免认证的地址"), f.skipAuth)
	a.PACMode, a.PACDirectCN = f.pacMode, f.pacDirectCN
	a.PACPort = port(i18n.T("PAC 端口"), f.pacPort)
	a.TUNStrictRoute, a.TUNEndpointIndependentNAT = f.tunStrict, f.tunEIN
	a.TUNMTU = num("MTU", f.tunMTU, 576, 65535)
	a.TUNRouteAddress = cidrList(i18n.T("只接管这些网段"), f.tunRoute)
	a.TUNRouteExcludeAddress = cidrList(i18n.T("不接管的网段"), f.tunExclude)
	a.TUNDNSHijack = lines(f.tunHijack)
	a.TUNDNSMode = f.tunDNSMode
	a.TUNDevice = strings.TrimSpace(f.tunDevice)
	a.TUNIncludeInterface, a.TUNExcludeInterface = lines(f.tunInclude), lines(f.tunExclIf)
	a.TUNExcludeProcess = lines(f.tunExclProc)
	for _, proc := range a.TUNExcludeProcess {
		if err == nil && strings.Contains(proc, ",") {
			err = fmt.Errorf(i18n.T("不接管的进程：「%s」不能包含逗号"), proc)
		}
	}
	a.IPv6, a.UnifiedDelay, a.TCPConcurrent = f.ipv6, f.unifiedDelay, f.tcpConcurrent
	a.BlockQUIC, a.KeepLongConnsOnSwitch = f.blockQUIC, f.keepLongConns
	a.FindProcessMode = f.findProcess
	a.KeepAliveInterval = num(i18n.T("TCP 保活间隔"), f.keepAliveInterval, 1, 86400)
	a.KeepAliveIdle = num(i18n.T("TCP 保活空闲"), f.keepAliveIdle, 1, 86400)
	a.DisableKeepAlive = f.disableKeepAlive
	a.InterfaceName = strings.TrimSpace(f.ifaceName)
	a.GeodataLoader = f.geodataLoader
	a.DisableETag, a.StoreFakeIP = f.disableETag, f.storeFakeIP
	a.GlobalUA = strings.TrimSpace(f.globalUA)
	a.DNSListen = strings.TrimSpace(f.dnsListen)
	if err == nil && a.DNSListen != "" {
		if _, e := netip.ParseAddrPort(a.DNSListen); e != nil {
			err = errors.New(i18n.T("DNS 监听地址应写成 IP:端口，例如 127.0.0.1:1053"))
		}
	}
	a.DNSPreferH3, a.DNSCacheAlgorithm = f.dnsPreferH3, f.dnsCache
	a.DNSDefaultNameserver, a.DNSFallback = lines(f.dnsDefaultNS), lines(f.dnsFallback)
	a.DNSFallbackFilter = model.DNSFallbackFilter{GeoIP: f.ffGeoIP, GeoIPCode: strings.ToUpper(strings.TrimSpace(f.ffCode)),
		IPCIDR: cidrList(i18n.T("备用服务器 · 直连网段"), f.ffCIDR), Domain: lines(f.ffDomain)}
	a.SnifferNoForceDNSMapping = f.snfNoForceMapping
	if err != nil {
		return model.AdvancedSettings{}, err
	}
	return a, nil
}

func (p *Page) advDirty() bool { return p.advInit && p.adv != advFormFrom(p.advLoaded) }

func (p *Page) discardAdvanced() { p.adv = advFormFrom(p.advLoaded); p.advSession++ }

// applyAdvanced validates the form and saves it; the service reloads or
// patches the core as each field needs.
func (p *Page) applyAdvanced() {
	e := p.e
	if p.applying {
		return
	}
	s := p.current()
	a, err := p.adv.toSettings(s.MixedPort)
	if err != nil {
		e.Failed(i18n.T("高级设置没有保存"), err)
		return
	}
	// A list the user left alone may be another by now, or readable again.
	typed := p.adv.auth
	kept := typed == joinLines(p.advLoaded.Authentication)
	if kept {
		a.Authentication = s.Advanced.Authentication
	}
	s.Advanced = a
	p.applying = true
	// Through the page's save queue, in order with the other saves.
	p.saveThen(s, func(err error) {
		p.applying = false
		if errors.Is(err, app.ErrAuthCanceled) {
			return // the user is asked first; the form stays
		}
		if err != nil {
			e.Failed(i18n.T("高级设置的更改没有完成"), err)
			return
		}
		p.advLoaded = a
		if auth := joinLines(a.Authentication); kept && p.adv.auth == typed && auth != typed {
			p.adv.auth = auth
			p.advSession++
		}
	})
}

// advancedTab draws the tab: inbound, the system proxy and TUN, then the
// core's behaviour, DNS and the sniffer.
func (p *Page) advancedTab(c *ui.Context, t *ui.Theme, s model.Settings, st model.Status) {
	e := p.e
	f := &p.adv
	// Android's VPN routes through tun0 alone: no inbound ports, process
	// matching, outbound interface or DNS listener to set there. iOS keeps
	// them, as before.
	android := e.Mobile && env.Material()
	auth := func() {
		p.textRow(c, t, i18n.T("代理认证"), i18n.T("每行一个 用户名:密码"), "adv-auth", &f.auth, 2, false)
	}
	authBanner := func() {
		text, act := i18n.T("已保存的代理认证读不到。"), func() { e.KeyButton(c, nil) }
		if u := e.API.Unreadable(); u.ToEnter() {
			text, act = app.UnreadableText(u.Reason)+"\n"+i18n.T("请重新填写代理认证，在此之前使用这些账号的设备和应用连不上代理。"), nil
		}
		p.sectionBanner(c.Key("auth-locked"), st.AuthLocked, "warn", text, act)
	}
	ui.Column(c.Key(p.advSession)).Gap(env.Sizes(c).CardGap).Children(func() {
		e.Kit.Banner(c, "info", i18n.T("留空即使用内核默认值。"), nil)
		if !android {
			e.Kit.Section(c, i18n.T("端口与局域网"), "", func() {
				p.advInput(c, i18n.T("HTTP 端口"), i18n.T("留空则只用代理端口"), "adv-http", &f.httpPort, 84, "")
				p.advInput(c, i18n.T("SOCKS 端口"), "", "adv-socks", &f.socksPort, 84, "")
				if !e.Mobile { // iOS and Android share no proxy with the network
					p.textRow(c, t, i18n.T("允许的局域网地址"), i18n.T("只有这些网段可以使用代理，每行一个"), "adv-lan-allow", &f.lanAllowed, 2, false)
					p.textRow(c, t, i18n.T("禁止的局域网地址"), i18n.T("每行一个网段"), "adv-lan-deny", &f.lanDisallowed, 2, false)
				}
				auth()
				p.textRow(c, t, i18n.T("免认证的地址"), i18n.T("每行一个网段，例如 127.0.0.1/32"), "adv-skip-auth", &f.skipAuth, 2, false)
				authBanner()
				// iOS and Android share no proxy with the network.
				p.sectionBanner(c.Key("lan-auth"), !st.AuthLocked && !e.Mobile && s.AllowLAN && len(lines(f.auth)) == 0, "warn", i18n.T("已允许局域网连接但没有设置代理认证：同一网络里的任何设备都能使用这个代理。"), nil)
			})
		} else if st.AuthLocked { // which came by way of a sync file: entered here, or it is never over
			e.Kit.Section(c.Key("auth-only"), "", "", func() {
				auth()
				authBanner()
			})
		}
		if !e.Mobile { // no system proxy, PAC or TUN of its own on iOS and Android: the system VPN
			p.advSystemProxy(c)
			p.advTUN(c, t, s, st)
		}
		e.Kit.Section(c, i18n.T("内核行为"), "", func() {
			p.boundSwitchRow(c, "adv-ipv6", "IPv6", "", &f.ipv6, false)
			p.boundSwitchRow(c, "adv-unified", i18n.T("统一延迟"), i18n.T("测速结果扣除握手时间，不同协议的节点更可比"), &f.unifiedDelay, false)
			p.boundSwitchRow(c, "adv-tcpc", i18n.T("TCP 并发"), i18n.T("同时连接多个地址，用最快的"), &f.tcpConcurrent, false)
			p.boundSwitchRow(c, "adv-block-quic", i18n.T("阻止海外 QUIC (HTTP/3)"), i18n.T("对非中国大陆及非局域网的 UDP 443 流量返回拒绝，促使浏览器立即回退到 HTTP/2 (TCP)"), &f.blockQUIC, false)
			p.boundSwitchRow(c, "adv-keep-long", i18n.T("保留 SSH 与活跃长连接"), i18n.T("切换节点时保留 SSH、RDP、VNC 及高速非网页长连接"), &f.keepLongConns, false)
			if !android {
				def := i18n.T("默认（总是）") // profile.defaultFindProcess
				if e.Mobile {
					def = i18n.T("默认")
				}
				fpOpts := []string{def, i18n.T("关闭|开关"), i18n.T("严格"), i18n.T("总是")}
				fpVals := []string{"", "off", "strict", "always"}
				p.selectRow(c, i18n.T("进程匹配"), i18n.T("供进程规则和连接页使用；关闭可省资源"), mapName(f.findProcess, fpVals, fpOpts), fpOpts, func(v string) {
					f.findProcess = mapValue(v, fpOpts, fpVals)
				})
			}
			p.advInput(c, i18n.T("TCP 保活间隔"), i18n.T("秒"), "adv-ka-int", &f.keepAliveInterval, 84, "")
			p.advInput(c, i18n.T("TCP 保活空闲"), i18n.T("秒；空闲多久后开始发送保活"), "adv-ka-idle", &f.keepAliveIdle, 84, "")
			p.boundSwitchRow(c, "adv-ka-off", i18n.T("禁用 TCP 保活"), i18n.T("部分网络下可减少无效流量"), &f.disableKeepAlive, false)
			if !android {
				ifaceDesc := i18n.T("例如 en0；留空自动选择")
				switch {
				case e.Mobile: // no interface name a phone's user would know
					ifaceDesc = i18n.T("留空自动选择")
				case e.Linux:
					ifaceDesc = i18n.T("例如 eth0 或 wlan0；留空自动选择")
				case !e.Mac:
					ifaceDesc = i18n.T("例如 WLAN；留空自动选择")
				}
				p.advInput(c, i18n.T("出站网卡"), ifaceDesc, "adv-iface", &f.ifaceName, 160, "")
			}
			glOpts := []string{i18n.T("默认"), i18n.T("省内存"), i18n.T("标准")}
			glVals := []string{"", "memconservative", "standard"}
			p.selectRow(c, i18n.T("地理数据加载"), i18n.T("省内存模式启动更快、占用更少"), mapName(f.geodataLoader, glVals, glOpts), glOpts, func(v string) {
				f.geodataLoader = mapValue(v, glOpts, glVals)
			})
			p.boundSwitchRow(c, "adv-etag", i18n.T("禁用 ETag"), i18n.T("下载规则集和地理数据库时不带 ETag 校验"), &f.disableETag, false)
			p.boundSwitchRow(c, "adv-store-fakeip", i18n.T("保存 Fake-IP 映射"), i18n.T("重启后 Fake-IP 与域名的对应关系不变"), &f.storeFakeIP, false)
			p.advInput(c, i18n.T("下载 User-Agent"), i18n.T("用于下载规则集和地理数据库"), "adv-ua", &f.globalUA, 200, "clash.meta")
		})
		e.Kit.Section(c, i18n.T("DNS 高级"), i18n.T("跟随订阅时也生效"), func() {
			if !android {
				p.advInput(c, i18n.T("本机 DNS 监听"), i18n.T("在本机提供 DNS 服务，例如 127.0.0.1:1053"), "adv-dns-listen", &f.dnsListen, 160, "")
			}
			p.boundSwitchRow(c, "adv-dns-h3", i18n.T("优先 HTTP/3"), i18n.T("DoH 服务器支持时用 HTTP/3 查询"), &f.dnsPreferH3, false)
			caOpts := []string{i18n.T("默认"), "LRU", "ARC"}
			caVals := []string{"", "lru", "arc"}
			p.selectRow(c, i18n.T("缓存算法"), i18n.T("ARC 命中率更高，占用稍多"), mapName(f.dnsCache, caVals, caOpts), caOpts, func(v string) {
				f.dnsCache = mapValue(v, caOpts, caVals)
			})
			p.textRow(c, t, i18n.T("引导服务器"), i18n.T("用来解析其他 DNS 服务器的域名；每行一个，地址里只能用 IP，不能用域名"), "adv-dns-default", &f.dnsDefaultNS, 2, false)
			p.textRow(c, t, i18n.T("备用服务器"), i18n.T("与上游同时查询，命中下面的过滤条件时采用；每行一个"), "adv-dns-fallback", &f.dnsFallback, 2, false)
			if env.PhoneUI && e.Phone { // the switch, and the country's row pushing its editor
				p.phoneSwitchRow(c, "adv-ff-geoip", i18n.T("备用服务器 · 按 GeoIP 过滤"), i18n.T("上游返回的 IP 不属于所填国家时改用备用结果"), &f.ffGeoIP, false)
				if f.ffGeoIP {
					p.advInput(c, i18n.T("GeoIP 国家代码"), i18n.T("两个字母的国家代码，例如 CN"), "adv-ff-code", &f.ffCode, 160, "CN")
				}
			} else {
				e.Kit.Row(c, i18n.T("备用服务器 · 按 GeoIP 过滤"), i18n.T("上游返回的 IP 不属于所填国家时改用备用结果"), func() {
					rowInput(c, "adv-ff-code", &f.ffCode, 72, "").Font("monospace").Placeholder("CN").Label(i18n.T("GeoIP 国家代码")).Disabled(!f.ffGeoIP)
					flip(c, "adv-ff-geoip", i18n.T("备用服务器 · 按 GeoIP 过滤"), &f.ffGeoIP, false)
				})
			}
			p.textRow(c, t, i18n.T("备用服务器 · 直连网段"), i18n.T("上游结果落在这些网段时改用备用结果，每行一个"), "adv-ff-cidr", &f.ffCIDR, 2, false)
			p.textRow(c, t, i18n.T("备用服务器 · 域名"), i18n.T("这些域名总是采用备用结果，每行一个"), "adv-ff-domain", &f.ffDomain, 2, false)
		})
		e.Kit.Section(c, i18n.T("嗅探高级"), "", func() {
			p.boundSwitchRow(c, "adv-snf-fdm", i18n.T("不强制 DNS 映射"), i18n.T("开启后只按端口列表嗅探，不再总是嗅探 Fake-IP 和 DNS 映射到的连接"), &f.snfNoForceMapping, false)
		})
	})
}

// advInput is a settings row with a single-line text field bound to the form.
func (p *Page) advInput(c *ui.Context, label, desc, key string, text *string, width float32, placeholder string) {
	if env.PhoneUI && p.e.Phone { // the value and ›, an editor behind it
		if p.navRow(c, label, desc, valueOr(*text, valueOr(placeholder, i18n.T("默认")))) {
			opts := []func(*phoneSub){mono, placeholderOpt(placeholder)}
			if width <= 100 {
				opts = append(opts, numeric)
			}
			p.pushEdit(label, desc, *text, func(v string) error { *text = strings.TrimSpace(v); return nil }, opts...)
		}
		return
	}
	p.e.Kit.Row(c, label, desc, func() {
		in := rowInput(c, key, text, width, "").Font("monospace").Label(label)
		if width <= 100 {
			in.TextAlign(ui.End).FontFeatures("tnum").Keyboard(ui.KeyboardNumber)
		}
		if placeholder != "" {
			in.Placeholder(placeholder)
		}
	})
}

// advSystemProxy is the 系统代理 section of 高级: PAC.
func (p *Page) advSystemProxy(c *ui.Context) {
	e, f := p.e, &p.adv
	e.Kit.Section(c, i18n.T("系统代理"), "", func() {
		p.boundSwitchRow(c, "adv-pac", i18n.T("PAC 模式"), i18n.T("系统代理改用自动配置脚本"), &f.pacMode, false)
		p.boundSwitchRow(c, "adv-pac-cn", i18n.T("国内域名直连"), i18n.T(".cn 和常见国内网站不经过内核"), &f.pacDirectCN, !f.pacMode)
		p.advInput(c, i18n.T("PAC 端口"), i18n.Tf("PAC 文件的本机端口，留空为 %d", model.PACDefaultPort), "adv-pac-port", &f.pacPort, 84, "")
	})
}

// advTUN is the TUN section of 高级.
func (p *Page) advTUN(c *ui.Context, t *ui.Theme, s model.Settings, st model.Status) {
	e, f := p.e, &p.adv
	note := ""
	if !st.TUN {
		note = i18n.T("仅在 TUN 模式下生效")
	}
	e.Kit.Section(c, "TUN", note, func() {
		p.boundSwitchRow(c, "adv-tun-strict", i18n.T("严格路由"), i18n.T("阻止绕过 TUN 的流量；个别局域网设备可能无法访问"), &f.tunStrict, false)
		p.advInput(c, "MTU", i18n.T("最大传输单元，576–65535"), "adv-tun-mtu", &f.tunMTU, 84, "")
		p.boundSwitchRow(c, "adv-tun-ein", i18n.T("端点无关 NAT"), i18n.T("改善游戏和 P2P 的 NAT 类型"), &f.tunEIN, false)
		p.textRow(c, t, i18n.T("只接管这些网段"), i18n.T("每行一个网段"), "adv-tun-route", &f.tunRoute, 2, false)
		p.textRow(c, t, i18n.T("不接管的网段"), i18n.T("每行一个；与 aTrust 兼容加入的网段合并"), "adv-tun-exclude", &f.tunExclude, 2, false)
		p.textRow(c, t, i18n.T("DNS 劫持"), i18n.T("截获发往这些地址的 DNS 查询，每行一个；留空为 any:53 和 tcp://any:53"), "adv-tun-hijack", &f.tunHijack, 2, false)
		dmOpts := []string{i18n.T("自动"), i18n.T("不接管|DNS 模式"), "Native", "Hijack"}
		dmVals := []string{"", "disabled", "native", "hijack"}
		dmDesc := i18n.T("自动即不接管。Native 把系统 DNS 指向 TUN")
		if !e.Mac {
			dmDesc = i18n.T("自动即 Hijack。Native 把系统 DNS 指向 TUN；Hijack 在开启严格路由时还会拦截发往其他 DNS 的查询")
		}
		p.selectRow(c, i18n.T("DNS 模式"), dmDesc, mapName(f.tunDNSMode, dmVals, dmOpts), dmOpts, func(v string) {
			f.tunDNSMode = mapValue(v, dmOpts, dmVals)
		})
		dnsKind, dnsSays := "info", ""
		switch {
		case f.tunDNSMode == "hijack" && !e.Mac && !f.tunStrict:
			dnsSays = i18n.T("未开启严格路由时，hijack 与 native 效果相同。")
		case f.tunDNSMode == "disabled" && !e.Mac:
			dnsKind, dnsSays = "warn", i18n.T("不接管时 TUN 网卡没有 DNS，系统可能直接使用局域网里的 DNS，绕过 Lanflow。")
		case f.tunDNSMode == "hijack" && e.Mac:
			dnsSays = i18n.T("macOS 上 hijack 与 native 效果相同。")
		}
		p.sectionBanner(c.Key("tun-dns"), dnsSays != "", dnsKind, dnsSays, nil)
		p.sectionBanner(c.Key("tun-set-dns"), e.Mac && s.TUNSetDNS && (f.tunDNSMode == "native" || f.tunDNSMode == "hijack"), "info", i18n.T("「自动设置系统 DNS」也已开启，两者都会把系统 DNS 引到 Lanflow，保留一个即可。"), nil)
		tunDevicePH := "utun1700"
		if !e.Mac {
			tunDevicePH = "Lanflow"
		}
		p.advInput(c, i18n.T("网卡名称"), "", "adv-tun-device", &f.tunDevice, 160, tunDevicePH)
		p.textRow(c, t, i18n.T("只在这些网卡上接管"), i18n.T("每行一个网卡名"), "adv-tun-include", &f.tunInclude, 2, false)
		p.textRow(c, t, i18n.T("不在这些网卡上接管"), i18n.T("每行一个网卡名"), "adv-tun-exclif", &f.tunExclIf, 2, false)
		p.textRow(c, t, i18n.T("不接管的进程"), i18n.T("每行一个进程名或完整路径，例如 WeChat.exe；流量直接连接"), "adv-tun-exclproc", &f.tunExclProc, 2, false)
		p.sectionBanner(c.Key("tun-exclproc"), len(lines(f.tunExclProc)) > 0 && f.findProcess == "off", "warn", i18n.T("进程匹配当前已关闭，「不接管的进程」需要开启进程匹配才能生效。"), nil)
	})
}
