package settings

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/hotkey"
)

// The search of 设置, and the settings part of the global one (⌘K,
// view/palette.go): every section and row, by tab. Choosing one opens its
// tab and brings it into view (handleArg's "tab#label", env.Reveal).
//
// Labels and sections are the i18n keys the tabs draw; keywords are
// extra words to match, mostly the config keys the rows set, in neither
// language. TestSearchIndexMatchesTabs keeps the table in step with what
// the tabs draw.

// SearchEntry is one searchable section or row.
type SearchEntry struct {
	Tab      string // tab key (tabKeys)
	TabName  string // shown
	Section  string // shown; "" for a section itself
	Label    string // shown, as the tab draws it
	Match    string // what a query is matched against: both languages and keywords
	Sections bool   // the entry is a section heading
	// Reveal is what the jump brings into view: the label, or for a row the
	// tab draws only in some states its section, or what stands for it.
	Reveal string
}

// Arg is the settings argument that opens the entry (handleArg).
func (e SearchEntry) Arg() string { return e.Tab + "#" + e.Reveal }

type searchRow struct {
	label    string // i18n key
	keywords string
	cond     bool // drawn only in some states: the jump reveals the section, or its first row
	on       platforms
}

// platforms says where a row or a section is; iOS and Android have less of
// the settings than a computer (docs/phone-ui.md「手机上隐藏的项」).
type platforms uint8

const (
	everywhere platforms = iota
	desktopOnly
	mobileOnly
	notAndroid // a computer and iOS
	notIOS     // a computer and Android
	androidOnly
)

// here reports whether what is on p is on this device.
func (p platforms) here(mobile bool) bool {
	switch p {
	case desktopOnly:
		return !mobile
	case mobileOnly:
		return mobile
	case notAndroid:
		return !mobile || !env.Material()
	case notIOS:
		return !mobile || env.Material()
	case androidOnly:
		return mobile && env.Material()
	}
	return true
}

type searchSection struct {
	tab   int
	title string // i18n key; "" = rows only, under the tab
	rows  []searchRow
	on    platforms // of the section and all its rows
}

// first is the first row that is always there, translated: it stands for a
// section without a title.
func (s searchSection) first(mobile bool) string {
	for _, row := range s.rows {
		if row.label != "" && !row.cond && row.on.here(mobile) {
			return i18n.T(row.label)
		}
	}
	return ""
}

var searchSections = []searchSection{
	// 常规
	{tabGeneral, "", []searchRow{
		{label: "开机时启动", keywords: "login autostart", on: desktopOnly},
		{label: "启动后自动开启系统代理", keywords: "system proxy", on: desktopOnly},
		{label: "启动时不显示窗口", keywords: "silent tray", on: desktopOnly},
		{label: "关闭窗口时", keywords: "close tray", on: desktopOnly},
		{label: "语言", keywords: "language english"},
		{label: "触感反馈", keywords: "haptic vibration", on: mobileOnly},
		{label: "新手引导", keywords: "guide tutorial welcome help"},
	}, everywhere},
	{tabGeneral, "系统通知", []searchRow{
		{label: "连接中断", keywords: "notification disconnect"},
		{label: "订阅与同步", keywords: "notification subscription sync", on: notIOS},
		{label: "Agent 请求授权", keywords: "notification mcp", on: desktopOnly},
		{label: "通知栏实时速度", keywords: "notification speed", on: androidOnly},
	}, everywhere},
	{tabGeneral, "", []searchRow{
		{label: "抓包（HTTPS 解密）", keywords: "capture mitm https"},
	}, notAndroid},
	{tabGeneral, "菜单栏显示", []searchRow{
		{label: "实时速度", keywords: "menubar speed"},
		{label: "流量图", keywords: "menubar graph"},
		{label: "当前节点", keywords: "menubar node"},
		{label: "代理模式", keywords: "menubar mode"},
	}, desktopOnly},
	{tabGeneral, "全局快捷键", []searchRow{
		{label: "添加快捷键", keywords: "hotkey shortcut"},
	}, desktopOnly},
	{tabGeneral, "数据", []searchRow{
		{label: "配置文件夹", keywords: "config folder directory", on: desktopOnly},
		{label: "设置文件", keywords: "export import lanflow.yaml"},
		{label: "诊断信息", keywords: "diagnostics zip"},
		{label: "缓存", keywords: "cache"},
	}, everywhere},
	// 主题配置
	{tabTheme, "", []searchRow{
		{label: "外观", keywords: "dark light theme appearance"},
		{label: "主题色", keywords: "accent color theme"},
	}, everywhere},
	{tabTheme, "文字", []searchRow{
		{label: "文字大小", keywords: "text size scale zoom"},
		{label: "字体", keywords: "font family typeface"},
	}, everywhere},
	{tabTheme, "", []searchRow{
		{label: "应用图标", keywords: "logo icon dock"},
	}, desktopOnly},
	// 同步
	{tabSync, "配置同步", []searchRow{
		{label: "同步位置", keywords: "icloud sync"},
		{label: "直接导入", keywords: "icloud import lanflow.yaml", cond: true},
		{label: "自动同步", keywords: "auto manual sync", cond: true},
		{label: "同步文件", keywords: "lanflow.yaml sync", cond: true},
		{label: "用口令加密链接", keywords: "passphrase encrypt", cond: true},
		{label: "同步口令", keywords: "passphrase", cond: true},
	}, everywhere},
	{tabSync, "备份与同步", []searchRow{
		{label: "WebDAV 网盘", keywords: "webdav"},
		{label: "密码", keywords: "webdav password", cond: true},
		{label: "备份", keywords: "backup"},
		{label: "保留份数", keywords: "backup keep", cond: true},
		{label: "自动备份", keywords: "backup auto", cond: true},
	}, everywhere},
	// 代理
	{tabProxy, "", []searchRow{
		{label: "代理端口", keywords: "mixed-port port http socks", on: notAndroid},
		{label: "允许局域网连接", keywords: "allow-lan lan", on: desktopOnly},
		{label: "不走代理的地址", keywords: "bypass skip-proxy", on: desktopOnly},
		{label: "实测节点出口位置", keywords: "exit probe"},
		{label: "阻止海外 QUIC (HTTP/3)", keywords: "quic http3 udp 443"},
	}, everywhere},
	{tabProxy, "延迟测试", []searchRow{
		{label: "测速地址", keywords: "delay url latency"},
		{label: "测速超时", keywords: "delay timeout latency"},
		{label: "切换节点时断开该组的连接", keywords: "close connections switch"},
		{label: "保留 SSH 与活跃长连接", keywords: "ssh rdp vnc keep long connections switch", cond: true},
	}, everywhere},
	{tabProxy, "按 Wi-Fi 切换订阅", []searchRow{
		{label: "其他网络", keywords: "wifi ssid subscription"},
	}, notAndroid},
	// TUN
	{tabTUN, "", []searchRow{
		{label: "TUN 模式（增强模式）", keywords: "tun enhanced"},
		{label: "TUN 协议栈", keywords: "tun stack gvisor system mixed", cond: true},
		{label: "自动设置系统 DNS", keywords: "tun dns", cond: true},
		{label: "aTrust 兼容", keywords: "atrust vpn"},
		{label: "Tailscale 兼容", keywords: "tailscale tailnet magicdns"},
		{label: "内置 Tailscale", keywords: "tailscale tailnet builtin"},
	}, desktopOnly},
	{tabTUN, "", []searchRow{
		{label: "MTU、严格路由与排除网段", keywords: "mtu strict-route"},
	}, desktopOnly},
	// DNS
	{tabDNS, "", []searchRow{
		{label: "DNS 设置来源", keywords: "dns"},
	}, everywhere},
	{tabDNS, "解析", []searchRow{
		{label: "模式", keywords: "enhanced-mode fake-ip redir-host"},
		{label: "上游服务器", keywords: "nameserver doh dot"},
		{label: "节点域名解析", keywords: "proxy-server-nameserver"},
		{label: "直连域名解析", keywords: "direct-nameserver"},
		{label: "遵循分流规则", keywords: "respect-rules"},
	}, everywhere},
	{tabDNS, "按域名指定服务器", []searchRow{
		{label: "", keywords: "nameserver-policy"},
	}, everywhere},
	{tabDNS, "Fake-IP 与 Hosts", []searchRow{
		{label: "Fake-IP 排除", keywords: "fake-ip-filter"},
		{label: "使用系统 hosts", keywords: "use-system-hosts"},
		{label: "自定义 hosts", keywords: "hosts"},
	}, everywhere},
	// 嗅探
	{tabSniffer, "", []searchRow{
		{label: "嗅探设置来源", keywords: "sniffer"},
		{label: "启用嗅探", keywords: "sniffer sniff"},
	}, everywhere},
	{tabSniffer, "协议与端口", nil, everywhere},
	{tabSniffer, "行为", []searchRow{
		{label: "用嗅探结果覆盖目标地址", keywords: "override-destination"},
		{label: "嗅探纯 IP 连接", keywords: "parse-pure-ip"},
		{label: "强制嗅探的域名", keywords: "force-domain"},
		{label: "跳过嗅探的域名", keywords: "skip-domain"},
		{label: "跳过嗅探的目标地址", keywords: "skip-dst-address"},
	}, everywhere},
	// 覆写
	{tabOverride, "覆写列表", nil, everywhere},
	{tabOverride, "订阅使用的覆写", nil, everywhere},
	{tabOverride, "合成结果", []searchRow{
		{label: "运行时配置", keywords: "runtime config yaml"},
	}, everywhere},
	// 内核
	{tabKernel, "内核版本", []searchRow{
		{label: "Mihomo 版本", keywords: "mihomo core version"},
	}, desktopOnly},
	{tabKernel, "内核更新", []searchRow{
		{label: "更新通道", keywords: "alpha channel"},
		{label: "自动安装更新", keywords: "core update"},
	}, desktopOnly},
	{tabKernel, "", []searchRow{
		{label: "内核文件", keywords: "mihomo binary", on: desktopOnly},
		{label: "日志级别", keywords: "log-level"},
	}, everywhere},
	{tabKernel, "外部资源", []searchRow{
		{label: "GeoIP 数据库", keywords: "geox-url"},
		{label: "GeoSite 数据库", keywords: "geox-url"},
		{label: "MMDB 数据库", keywords: "geox-url"},
		{label: "ASN 数据库", keywords: "geox-url"},
		{label: "GEOIP 规则使用", keywords: "geodata-mode mmdb dat"},
		{label: "自动更新", keywords: "geo-auto-update"},
		{label: "上次更新", keywords: "geoip geosite"},
	}, everywhere},
	{tabKernel, "下载镜像", []searchRow{
		{label: "GitHub 镜像", keywords: "mirror github"},
		{label: "镜像测速", keywords: "mirror"},
	}, everywhere},
	// 高级
	{tabAdvanced, "端口与局域网", []searchRow{
		{label: "HTTP 端口", keywords: "port http"},
		{label: "SOCKS 端口", keywords: "socks-port socks"},
		{label: "允许的局域网地址", keywords: "lan-allowed-ips", on: desktopOnly},
		{label: "禁止的局域网地址", keywords: "lan-disallowed-ips", on: desktopOnly},
		{label: "代理认证", keywords: "authentication password"},
		{label: "免认证的地址", keywords: "skip-auth-prefixes"},
	}, notAndroid},
	{tabAdvanced, "系统代理", []searchRow{
		{label: "PAC 模式", keywords: "pac"},
		{label: "国内域名直连", keywords: "pac china"},
		{label: "PAC 端口", keywords: "pac port"},
	}, desktopOnly},
	{tabAdvanced, "TUN", []searchRow{
		{label: "严格路由", keywords: "strict-route"},
		{label: "DNS 模式", keywords: "tun dns-mode"},
		{label: "MTU", keywords: "mtu"},
		{label: "网卡名称", keywords: "tun device"},
		{label: "端点无关 NAT", keywords: "endpoint-independent-nat"},
		{label: "只接管这些网段", keywords: "route-address"},
		{label: "不接管的网段", keywords: "route-exclude-address"},
		{label: "DNS 劫持", keywords: "dns-hijack"},
		{label: "只在这些网卡上接管", keywords: "include-interface"},
		{label: "不在这些网卡上接管", keywords: "exclude-interface"},
		{label: "不接管的进程", keywords: "process bypass exclude app"},
	}, desktopOnly},
	{tabAdvanced, "内核行为", []searchRow{
		{label: "IPv6", keywords: "ipv6 aaaa"},
		{label: "统一延迟", keywords: "unified-delay"},
		{label: "TCP 并发", keywords: "tcp-concurrent"},
		{label: "阻止海外 QUIC (HTTP/3)", keywords: "quic http3 udp 443"},
		{label: "保留 SSH 与活跃长连接", keywords: "ssh rdp vnc keep long connections switch"},
		{label: "进程匹配", keywords: "find-process-mode", on: notAndroid},
		{label: "禁用 TCP 保活", keywords: "disable-keep-alive"},
		{label: "TCP 保活间隔", keywords: "keep-alive-interval"},
		{label: "TCP 保活空闲", keywords: "keep-alive-idle"},
		{label: "出站网卡", keywords: "interface-name", on: notAndroid},
		{label: "下载 User-Agent", keywords: "global-ua"},
		{label: "地理数据加载", keywords: "geodata-loader"},
		{label: "禁用 ETag", keywords: "etag"},
		{label: "保存 Fake-IP 映射", keywords: "store-fake-ip"},
	}, everywhere},
	{tabAdvanced, "DNS 高级", []searchRow{
		{label: "本机 DNS 监听", keywords: "dns listen", on: notAndroid},
		{label: "优先 HTTP/3", keywords: "prefer-h3"},
		{label: "缓存算法", keywords: "cache-algorithm arc lru"},
		{label: "引导服务器", keywords: "default-nameserver"},
		{label: "备用服务器", keywords: "fallback"},
		{label: "备用服务器 · 按 GeoIP 过滤", keywords: "fallback-filter geoip"},
		{label: "备用服务器 · 直连网段", keywords: "fallback-filter ipcidr"},
		{label: "备用服务器 · 域名", keywords: "fallback-filter domain"},
	}, everywhere},
	{tabAdvanced, "嗅探高级", []searchRow{
		{label: "不强制 DNS 映射", keywords: "force-dns-mapping"},
	}, everywhere},
	{tabPermissions, "", nil, everywhere},
	{tabAgent, "Agent 接入", []searchRow{
		{label: "MCP 配置", keywords: "mcp claude agent ctl"},
		{label: "已授权的 agent", keywords: "agent audit consent"},
	}, desktopOnly},
	// 关于
	{tabAbout, "", []searchRow{
		{label: aboutHero, keywords: "about version"},
		{label: "应用更新", keywords: "update upgrade version", on: notIOS},
		{label: "自动检查更新", keywords: "update", cond: true, on: notIOS},
	}, everywhere},
	{tabAbout, "主要功能", nil, everywhere},
	{tabAbout, "", []searchRow{
		{label: "使用文档", keywords: "help docs manual guide"},
		{label: "更新日志", keywords: "changelog release notes"},
		{label: "在 GitHub 上点 Star", keywords: "github star repo"},
		{label: "第三方组件与许可证", keywords: "license open source mihomo gpl"},
		{label: "反馈问题", keywords: "feedback bug report"},
		{label: "反馈上报", keywords: "feedback"},
		{label: "上报地址", keywords: "feedback url", cond: true},
		{label: "访问令牌", keywords: "feedback token", cond: true},
		{label: "出错时自动上报", keywords: "feedback crash", cond: true},
	}, everywhere},
}

// SearchIndexFor returns the searchable sections and rows of the settings, in
// the language shown, tab by tab; mobile leaves out what those of iOS, or of
// Android, have not.
func SearchIndexFor(mobile bool) []SearchEntry {
	tabs := i18n.Options(tabNames...)
	var out []SearchEntry
	add := func(tab int, section, label, reveal, match string, isSection bool) {
		out = append(out, SearchEntry{Tab: tabKeys[tab], TabName: tabs[tab], Section: section, Label: label, Reveal: reveal,
			Match: strings.ToLower(match + " " + i18n.Both(tabNames[tab])), Sections: isSection})
	}
	for _, s := range searchSections {
		if !s.on.here(mobile) {
			continue
		}
		title, stands := "", s.first(mobile)
		if s.title != "" {
			// A row without a label only adds words to its section.
			extra := ""
			for _, row := range s.rows {
				if row.label == "" {
					extra += " " + row.keywords
				}
			}
			title = i18n.T(s.title)
			stands = title
			add(s.tab, "", title, title, i18n.Both(s.title)+extra, true)
		} else if len(out) == 0 || out[len(out)-1].Tab != tabKeys[s.tab] {
			// The tab starts without a title: its own name leads to its start.
			words := ""
			if s.tab == tabPermissions {
				words = permissionWords(mobile)
			}
			add(s.tab, "", tabs[s.tab], stands, words, true)
		}
		for _, row := range s.rows {
			if row.label == "" || !row.on.here(mobile) {
				continue
			}
			label := i18n.T(row.label)
			reveal := label
			// Android has the updates' rows only in a build that updates itself.
			if (row.cond || mobile && row.on == notIOS) && stands != "" {
				reveal = stands
			}
			add(s.tab, title, label, reveal, i18n.Both(row.label)+" "+row.keywords, false)
		}
	}
	if mobile {
		return out
	}
	// One row per global shortcut action (hotkey.go).
	shortcuts := i18n.T("全局快捷键")
	for _, a := range model.ShortcutActions {
		// Only the actions with a key have a row: the jump shows the section.
		add(tabGeneral, shortcuts, hotkey.ActionName(a), shortcuts, hotkey.ActionName(a)+" "+i18n.Both("全局快捷键")+" hotkey shortcut", false)
	}
	return out
}

// openEntry handles "tab#label": the tab, and the label brought into
// view once the tab draws it. opened runs as the tab opens, which it does not
// when the user stays with unapplied changes.
func (p *Page) openEntry(a string, opened func()) bool {
	tab, label, ok := strings.Cut(a, "#")
	if !ok {
		return false
	}
	for i, k := range tabKeys {
		if k == tab {
			p.requestTabThen(i, func() {
				opened()
				if label != "" {
					env.RequestReveal(label)
				}
			})
			return true
		}
	}
	return false
}

// finding reports whether what the search finds shows in place of a section.
func (p *Page) finding() bool { return strings.TrimSpace(p.query) != "" }

// searchResults lists the settings whose name, in either language, or
// keywords have what is typed, by tab. A row opens its tab at the setting.
func (p *Page) searchResults(c *ui.Context) {
	query := strings.ToLower(strings.TrimSpace(p.query))
	var tabs []string // as found, each with its entries
	found := map[string][]SearchEntry{}
	for _, en := range SearchIndexFor(p.e.Mobile) {
		if !strings.Contains(en.Match, query) {
			continue
		}
		if len(found[en.Tab]) == 0 {
			tabs = append(tabs, en.Tab)
		}
		found[en.Tab] = append(found[en.Tab], en)
	}
	if len(tabs) == 0 {
		env.Text(c, env.TextBody, i18n.T("没有匹配的设置")).TextColor(env.Tokens(c).Muted).TextAlign(ui.Center).Padding(24, 0)
		return
	}
	var chosen *SearchEntry
	for _, tab := range tabs {
		p.e.Kit.Section(c, TabTitleOf(tab), "", func() {
			for i, en := range found[tab] {
				if p.navRow(c.Key(i), en.Label, en.Section, "") {
					chosen = &en
				}
			}
		})
	}
	if chosen != nil {
		// Not before all rows are drawn: the next row of that name takes the
		// jump, and it must be the tab's.
		p.openEntry(chosen.Arg(), func() { p.query, p.searching = "", false })
		c.Invalidate()
	}
}
