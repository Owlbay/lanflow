// Package model holds the plain data types shared by the service layer and
// the UI. It has no dependencies and no behaviour: every type here is a
// snapshot value that is safe to copy and read from any goroutine.
//
// The types here are shared by every package: add fields freely, but never
// rename or remove one (settings files and exports depend on them).
package model

import "time"

// CoreState is the lifecycle state of the Mihomo process.
type CoreState string

const (
	CoreStopped  CoreState = "stopped"
	CoreStarting CoreState = "starting"
	CoreRunning  CoreState = "running"
	CoreError    CoreState = "error"   // exited unexpectedly / failed to start
	CoreMissing  CoreState = "missing" // binary not found or not executable
)

// Mode is Mihomo's routing mode.
type Mode string

const (
	ModeRule   Mode = "rule"
	ModeGlobal Mode = "global"
	ModeDirect Mode = "direct"
)

// Status is the top-level runtime state shown in the sidebar, overview and tray.
type Status struct {
	Core      CoreState
	CoreError string // human-readable summary when Core == CoreError / CoreMissing
	// CoreErrorKind says what kind of failure CoreError is while Core ==
	// CoreError: CoreErrorPort, or "" for any other. A missing binary is
	// Core == CoreMissing.
	CoreErrorKind string
	CoreVersion   string // e.g. "v1.19.33"
	StartedAt     time.Time

	SystemProxy bool // the system proxy currently points at Lanflow and Lanflow set it
	TUN         bool // TUN is enabled in the running config
	// TUNChanging is where API.SetTUN is taking TUN, from the call until it
	// returns: "on" or "off", "" when none is under way. The other ways TUN
	// comes or goes (a start of the core, saved settings) do not set it.
	TUNChanging  string
	TUNAvailable bool // the privileged helper is installed and reachable
	// HelperReinstall: a helper is installed but of another version or
	// protocol than this app ships, or with another core than the one in
	// use, so TUN needs a reinstall.
	HelperReinstall bool
	Mode            Mode
	MixedPort       int
	AllowLAN        bool
	LANAddress      string // e.g. "192.168.1.23", empty if unknown
	// AuthLocked: proxy authentication is stored but cannot be decrypted
	// (the keychain did not give the key). With none of it readable the core
	// refuses every client that needs one, rather than letting all in.
	AuthLocked bool
	// NeedsKeychain: the core is stopped because it needs a password that the
	// keychain does not give before the user allows it. StartCore is an
	// AuthError then.
	NeedsKeychain bool

	Up, Down             int64 // current speed, bytes per second
	ProxyUp, ProxyDown   int64 // current proxied traffic speed, bytes per second
	DirectUp, DirectDown int64 // current DIRECT traffic speed, bytes per second
	TotalUp, TotalDown   int64 // since core start, bytes
	Memory               int64 // core memory, bytes
	AppMemory            int64 // memory of the process AppPID, bytes; 0 if unknown
	AppPID               int   // Lanflow's process the service runs in: the window's own, or the one behind it
	Connections          int   // active connections
	GroupCount           int   // visible proxy groups (excluding hidden and GLOBAL)
	RuleCount            int   // active runtime rules
	OverrideCount        int   // configured overrides

	// ChainsBroken is why the running configuration leaves out some of the
	// chains (SetProxyChains), a line for each, "" while all work.
	ChainsBroken string

	CurrentSubscription string // subscription ID in use, "" if none
	HasSubscriptions    bool
	PendingRecovery     bool // a previous run left the system proxy pointing at us
	// ShowProxyHint asks the overview to show the one-time bubble next to
	// the system proxy switch (docs/design.md §8.1 「打开以让系统流量走代理」):
	// the core runs, the system proxy is off and the hint was never dismissed.
	ShowProxyHint bool

	// ATrust is what the aTrust detection found (aTrust 兼容).
	ATrust ATrustState
	// Tailscale is what the Tailscale detection found (Tailscale 兼容).
	Tailscale TailscaleState

	// ImportPhase is where a running subscription import is (docs/design.md
	// §6.1 下载 → 校验 → 完成): "" when none runs, ImportDownloading while
	// the link is fetched, ImportValidating while the core checks the config.
	ImportPhase string

	// SubsUpdatingDone and SubsUpdatingTotal report batch subscription update
	// progress (UpdateAllSubscriptions): both are 0 when no batch runs.
	SubsUpdatingDone  int
	SubsUpdatingTotal int
}

// CoreErrorPort is the Status.CoreErrorKind of a start that failed because
// another program holds the mixed port (API.SuggestPort finds a free one).
const CoreErrorPort = "port"

// Import phases reported in Status.ImportPhase.
const (
	ImportDownloading = "download"
	ImportValidating  = "validate"
)

// Proxy is one outbound (node or group) as Mihomo reports it.
type Proxy struct {
	Name         string
	Type         string // "Shadowsocks", "Vmess", "Selector", "URLTest", "Direct", ...
	UDP          bool
	Delay        int   // ms; 0 = not tested, -1 = timeout / failed
	DelayHistory []int `json:"delayHistory,omitempty"` // recent latency samples (ms, -1 = timeout), newest last
	Testing      bool
	Provider     string // proxy-provider name, "" for inline
	// ExitCountry is the ISO code of the country its exit was last measured
	// in, "" when it never was. Its name may say another.
	ExitCountry string `json:",omitempty"`
}

// GroupType is the normalized group kind.
type GroupType string

const (
	GroupSelect      GroupType = "select"
	GroupURLTest     GroupType = "url-test"
	GroupFallback    GroupType = "fallback"
	GroupLoadBalance GroupType = "load-balance"
	// GroupRelay is kept for older cores only: Mihomo removed the relay
	// group (chains are dialer-proxy now, docs/chain-proxy.md), and
	// nothing Lanflow creates uses it.
	GroupRelay GroupType = "relay"
)

// ProxyGroup is a policy group in config order.
type ProxyGroup struct {
	Name   string
	Type   GroupType
	Now    string   // currently selected member ("" for load-balance)
	Fixed  string   // 非 selector 分组手动固定的节点名，"" 表示未固定（自动选择）
	All    []string // members in order (nodes or other groups)
	Hidden bool
	// Icon is the group's `icon` field from the config: an http(s) URL, a
	// data: URL or inline SVG; "" when the group has none. API.IconData
	// turns it into image bytes.
	Icon string
}

// CanFix 返回该代理组是否支持手动固定节点（Mihomo 原生支持 url-test 与 fallback）。
func (g ProxyGroup) CanFix() bool {
	return g.Type == GroupURLTest || g.Type == GroupFallback
}

// ProxySnapshot is the whole proxy view.
type ProxySnapshot struct {
	Groups    []ProxyGroup     // config order; GLOBAL last (UI shows it only in global mode)
	Proxies   map[string]Proxy // by name, includes groups, DIRECT, REJECT
	MainGroup string           // the user's "main" group (first select group by default)
	// TestDone and TestTotal count the nodes of the delay tests in progress
	// (TestGroupDelay, TestProxyDelay, TestAllDelays), added up while several
	// run: both are 0 when none does.
	TestDone, TestTotal int
	// ProvidersRead reports that API.ProxyProviders is what the core has: its
	// last read succeeded. Without it a node missing from both lists may exist
	// all the same; no provider at all does not tell.
	ProvidersRead bool
}

// Subscription is one imported profile.
type Subscription struct {
	ID              string
	Name            string
	Source          string // "url" or "file"
	URL             string // for Source == "url"
	FilePath        string // original file for Source == "file"
	Current         bool
	Upload          int64 // from subscription-userinfo, bytes; 0 if unknown
	Download        int64
	Total           int64 // 0 = unknown
	Expire          time.Time
	UpdatedAt       time.Time
	LastError       string // last update error, "" if OK
	AutoUpdateHours int    // 0 = off
	UserAgent       string // "" = default
	ViaProxy        bool   // download through the running core
	Updating        bool
	// HomePage is the provider's site from the profile-web-page-url
	// response header, "" when the server sends none.
	HomePage string
	// TimeoutSec is the download timeout in seconds; 0 = the default (30).
	TimeoutSec int
	// Overrides lists the IDs of the overrides (model.Override) this
	// subscription applies, besides the global ones; see API.OverrideList.
	Overrides []string
	// NeedsURL: a URL subscription without its link, which came from
	// lanflow.yaml as a keychain reference this machine's keychain does
	// not have; the user enters the link again (EditSubscription).
	NeedsURL bool
	// LinkLocked: NeedsURL because the link, which is on this machine,
	// cannot be decrypted now (Status.AuthLocked says why); it comes back
	// when Lanflow starts with the key.
	LinkLocked bool
	// SourceProblems: LastError is about sources of an aggregate subscription
	// that failed, while the update itself succeeded. Like LastError it is
	// of this machine (profiles.json only).
	SourceProblems bool `json:",omitempty"`
	// ETag, LastModified and ContentHash (hex SHA-256) are local conditional-GET
	// and skip-reload metadata persisted in profiles.json only (never written
	// to portable lanflow.yaml).
	ETag         string `json:"etag,omitempty"`
	LastModified string `json:"lastModified,omitempty"`
	ContentHash  string `json:"contentHash,omitempty"`
}

// Connection is one tracked connection.
type Connection struct {
	ID                 string
	Host               string // host or IP as requested, with port, e.g. "www.google.com:443"
	DstIP              string
	Network            string // "tcp" / "udp"
	Type               string // inbound type: "HTTP", "Socks5", "Tun", ...
	Process            string // "" if unknown
	ProcessPath        string
	Rule               string   // e.g. "DomainSuffix"
	RulePayload        string   // e.g. "google.com"
	Chains             []string // outermost first as displayed: ["节点选择", "东京 03"]
	SourceIP           string
	SourcePort         string
	RemoteDestination  string // the IP the core actually connected to (proxy server = entry)
	Upload, Download   int64  // totals, bytes
	UpSpeed, DownSpeed int64  // bytes per second (computed from deltas)
	Start              time.Time
	ClosedAt           time.Time // zero for active
	// CaptureLeg marks a leg of HTTPS decryption: the connection to the
	// capture agent or the agent's connection back into the core. The
	// 抓包 page lists the decrypted requests instead.
	CaptureLeg bool `json:",omitempty"`
	// CaptureReturn marks the agent's return leg back into the core
	// (inboundName == lanflow-mitm-up). Its bytes are already counted on
	// the client-to-agent leg.
	CaptureReturn bool `json:",omitempty"`
	// CaptureReturnChains holds the real outbound chain of the paired
	// return leg (e.g. ["节点选择", "东京 03"]), attached to the
	// client-to-agent leg when folded.
	CaptureReturnChains []string `json:",omitempty"`
}

// InnerType is the inbound type of the connection the core opens for a
// dialer-proxy hop (Mihomo's INNER metadata type): the front hop of a
// chain, carrying another connection's traffic.
const InnerType = "Inner"

// IsInner reports whether c is the front hop of a chain (InnerType).
func (c Connection) IsInner() bool { return c.Type == InnerType }

// LogEntry is one core log line.
type LogEntry struct {
	Time    time.Time
	Level   string // "debug", "info", "warning", "error"
	Payload string
}

// Rule is one active rule as Mihomo reports it.
type Rule struct {
	Index    int // 0-based index in the runtime rule list
	Type     string
	Payload  string
	Proxy    string // target policy
	Size     int    // entries for GEOSITE/GEOIP/RULE-SET, -1 if not applicable
	Disabled bool
	HitCount int64
	HitAt    time.Time
	Custom   bool   // came from Lanflow's custom rules (CustomID != "")
	CustomID string // the CustomRule it came from, "" for any other rule
}

// CustomRule is a user rule kept by Lanflow and placed before subscription rules.
type CustomRule struct {
	ID      string
	Type    string // DOMAIN-SUFFIX, DOMAIN, DOMAIN-KEYWORD, IP-CIDR, PROCESS-NAME
	Payload string
	Target  string // group name, "DIRECT" or "REJECT"
}

// RuleProvider is a rule-provider.
type RuleProvider struct {
	Name        string
	Behavior    string // "domain", "ipcidr", "classical"
	Format      string
	Count       int
	VehicleType string // "HTTP", "File", "Inline"
	UpdatedAt   time.Time
	Updating    bool
}

// ProxyProvider is a proxy-provider (代理集合, docs/design.md §5.2).
type ProxyProvider struct {
	Name        string
	VehicleType string   // "HTTP", "File", "Inline", "Compatible"
	Proxies     []string // member node names in provider order
	TestURL     string   // health-check URL ("" = none configured)
	UpdatedAt   time.Time
	// Subscription usage from the provider's subscription-userinfo header;
	// Total == 0 means unknown, Expire.IsZero() means none.
	Upload, Download, Total int64
	Expire                  time.Time
	Updating                bool // re-download in progress
	Checking                bool // health check in progress
}

// DisclaimerVersion is the version of the disclaimer (internal/view/disclaimer).
// Raising it asks every user to agree again.
const DisclaimerVersion = 1

// UIState is small presentation state the UI asks the service to remember
// across restarts (persisted with the settings; never affects the core).
type UIState struct {
	OpenGroups map[string]bool // proxy group name → expanded; absent = default
	ProxyGrid  bool            // the 代理 page shows nodes as a compact grid
	// ProxySort is the 代理 page's node order: "" (subscription order),
	// "delay" or "name".
	ProxySort          string
	ProxyHideTimeout   bool     // the 代理 page hides timed-out nodes
	ProxyProvidersOpen bool     // the 代理 page's 代理集合 section is expanded
	PinnedProxies      []string `json:"pinnedProxies,omitempty"` // favorite/pinned proxy names
	// NetTab is the 网络 page's tab: "overview", "connectivity" or "dns".
	// "" or an unknown key = the first tab.
	NetTab    string
	LogLevel  string // the 日志 page's lowest level shown ("debug"…"error"); "" = default
	LogSource string // the 日志 page's source: "core" or "app"; "" = default
	LogWrap   bool   // the 日志 page breaks long lines instead of cutting them
	// Sizes are the sizes of the panes the user resized, by key (see
	// internal/view/env/pane.go): detail panel widths, split positions.
	// Absent = the pane's default.
	Sizes map[string]float32
	// HapticsOff turns the haptic feedback of phones and tablets off.
	HapticsOff bool
	// GuideDone: the user went through the guide for new users, or skipped it.
	GuideDone bool
	// GuideStarted: the first import has led into the guide. It goes on after a
	// restart until GuideDone.
	GuideStarted bool
	// ProxyGroupSel is the group whose nodes the 代理 page shows, by name;
	// "" or an unknown name = the first one.
	ProxyGroupSel string
	// DisclaimerAccepted is the DisclaimerVersion the user agreed to on this
	// device; 0 = none yet.
	DisclaimerAccepted int
	// NotificationOfferClosed: the user closed the line of 概览 that offers
	// notifications of the system. It is offered nowhere else.
	NotificationOfferClosed bool
	// OverviewOrder stores the user's custom card order on the 概览 page.
	// Empty means the default layout.
	OverviewOrder []string `json:"overviewOrder,omitempty"`
	// ShortcutsConfirmed are, by action, the shortcuts a Wayland desktop
	// confirmed: it asks about one as it is bound, so only these are bound
	// without a click of the user's. The service alone writes it.
	ShortcutsConfirmed map[string]string
	// Theme is how the app looks on this device (设置 › 主题配置).
	Theme Theme
}

// Replace is what a window's save of u does to cur: the window's copy may be
// older than what the service alone writes, which stays.
func (cur *UIState) Replace(u UIState) {
	u.ShortcutsConfirmed = cur.ShortcutsConfirmed
	*cur = u
}

// Theme is what the user chose of the app's look on this device, but for
// light and dark (Settings.Appearance). A zero field is the default.
type Theme struct {
	Accent    string  `json:",omitempty"` // an accent's ID (internal/view/env)
	TextScale float32 `json:",omitempty"` // 0 = as the system asks
	Font      string  `json:",omitempty"` // a font family; "" = the system's
	Logo      string  `json:",omitempty"` // a look of the app's icon (internal/view/applogo)
}

// RuleMatch is the result of testing an address against the rules.
type RuleMatch struct {
	Host      string
	RuleIndex int    // index in runtime rules, -1 if MATCH fallback not reported
	Rule      string // e.g. "DOMAIN-SUFFIX,openai.com"
	Custom    bool   // the rule is a custom one (CustomID != "")
	CustomID  string // the CustomRule that matched, "" for any other rule
	Policy    string // first hop policy (group or DIRECT/REJECT)
	Chain     []string
}

// Place is a geographic place.
type Place struct {
	Country string // ISO 3166-1 alpha-2
	City    string // display name (Chinese); country name when the city is unknown
	Lat     float64
	Lon     float64
}

// LocateSource tells how an exit location was obtained.
type LocateSource string

const (
	LocateProbe   LocateSource = "probe" // measured via Cloudflare trace
	LocateName    LocateSource = "name"  // guessed from the node name, or measured too long ago
	LocateUnknown LocateSource = "unknown"
)

// PathKind classifies the path from the user to the exit.
type PathKind string

const (
	PathUnknown    PathKind = ""
	PathDirect     PathKind = "direct"     // entry and exit in the same place
	PathRelay      PathKind = "relay"      // entry and exit differ: provider-side relay
	PathChain      PathKind = "chain"      // client-side relay / dialer-proxy
	PathSuspicious PathKind = "suspicious" // IP country vs colo or latency mismatch
)

// EndpointInfo describes an IP endpoint.
type EndpointInfo struct {
	IP    string
	Place *Place
	ISP   string // organisation from the ASN database
	ASN   string // e.g. "AS4812"
	// BoundIface is the physical interface (e.g. "en0") the user's own
	// endpoint was measured over, the socket bound to it so a TUN could not
	// capture the request. Empty for anything not measured that way (Own).
	BoundIface string `json:",omitempty"`
	// PastVPN says the same of a phone, where nothing can be bound: the
	// system's VPN did not take the request.
	PastVPN bool `json:",omitempty"`
}

// Own reports whether e was measured as the user's own endpoint, which no
// VPN's exit can be taken for.
func (e *EndpointInfo) Own() bool { return e != nil && (e.BoundIface != "" || e.PastVPN) }

// ExitInfo is where a node really exits.
type ExitInfo struct {
	Node       string
	Place      *Place // nil when unknown
	Source     LocateSource
	Exit       EndpointInfo // exit IP etc. (probe only)
	Colo       string       // Cloudflare colo, e.g. "NRT" (probe only)
	Entry      *EndpointInfo
	Path       PathKind
	PathNote   string // e.g. "名称为台湾，实测出口在香港"
	ChainHops  int    // for PathChain
	MeasuredAt time.Time
}

// ExitRoute is one line on the overview map: a first-level group with traffic.
type ExitRoute struct {
	Group       string
	Node        string // final node after resolving nested groups
	Exit        ExitInfo
	Speed       int64 // bytes/s, up+down of connections through this group
	Connections int
	Main        bool // the main group
}

// PublicIPUnderVPN is NetInfo.PublicIPStatus while the VPN of a phone takes
// Lanflow's own requests, or may: only without it can they tell the address.
const PublicIPUnderVPN = "vpn"

// NetInfo is local network information.
type NetInfo struct {
	Interface string // "Wi-Fi (en0)"
	SSID      string // read only while rules switch by Wi-Fi (Settings.SSIDRules)
	LANIP     string
	Gateway   string
	DNS       []string
	IPv6      string // public IPv6 or "" if none
	// PublicIPStatus is the state of the direct public endpoint lookup that
	// fills You(): "fetching", "ok", "failed" or PublicIPUnderVPN ("" before
	// the first try).
	PublicIPStatus string
	PublicIPError  string // why the last lookup failed, for PublicIPStatus == "failed"
	// WiFiNeedsVPN: iOS does not tell the name of the Wi-Fi network before the
	// first connection, which makes the VPN configuration.
	WiFiNeedsVPN bool `json:",omitempty"`
	// WiFiNeedsPermission: the name takes a permission of this system (the
	// location) that is not given. Unset where it takes none.
	WiFiNeedsPermission bool `json:",omitempty"`
}

// SiteCheck is a connectivity test result.
type SiteCheck struct {
	Name     string
	URL      string
	ViaProxy int // ms; 0 = not tested, -1 = timeout, -2 = testing
	Direct   int
}

// DNSResult is a DNS query result through the core.
type DNSResult struct {
	Name    string
	Type    string
	Answers []string
	Status  string // "NOERROR", "NXDOMAIN", ...
	FakeIP  bool   // AppAnswers (or, without them, Answers) are fake-ip addresses
	// AppAnswers is what applications on this machine get for the same
	// query: through the core's DNS listener when the config has one, or
	// through the system resolver while TUN hijacks DNS. Empty when
	// applications do not resolve through the core (system proxy mode:
	// the proxy receives the host name and resolves it itself).
	AppAnswers   []string
	AppSource    string   // "listener", "system" or ""
	Millis       int64    `json:"millis,omitempty"`       // round-trip lookup latency in ms
	ReverseHosts []string `json:"reverseHosts,omitempty"` // hostnames mapped from a Fake-IP reverse lookup
}

// KV is an ordered key/value pair.
type KV struct{ Key, Value string }

// DNSSettings is the DNS section Lanflow writes when TakeOver is true.
type DNSSettings struct {
	TakeOver              bool
	EnhancedMode          string // "fake-ip" or "redir-host"
	Nameserver            []string
	ProxyServerNameserver []string
	DirectNameserver      []string
	Policy                []KV // nameserver-policy
	FakeIPFilter          []string
	RespectRules          bool
	UseSystemHosts        bool
	Hosts                 []KV
}

// SnifferSettings is the sniffer section Lanflow writes when TakeOver is true.
type SnifferSettings struct {
	Enable              bool // always applied (hot via PATCH /configs sniffing)
	TakeOver            bool
	HTTP, TLS, QUIC     bool
	HTTPPorts           string // "80, 8080-8880"
	TLSPorts            string
	QUICPorts           string
	OverrideDestination bool
	ParsePureIP         bool
	ForceDomain         []string
	SkipDomain          []string
	SkipDstAddress      []string
}

// GeoSettings configures the geo databases (geox-url etc.).
type GeoSettings struct {
	GeoIP, GeoSite, MMDB, ASN string // URLs
	Mode                      string // "db" (geodata-mode false) or "dat"
	AutoUpdate                bool
	IntervalHours             int
	UpdatedAt                 time.Time
}

// GeoDataInfo describes the geo database files in the core's work
// directory (API.GeoDataInfo), so 外部资源 · 上次更新 can show when they
// really changed, whether by 立即更新 or by the core's own auto-update.
type GeoDataInfo struct {
	UpdatedAt time.Time // newest modification time among the files; zero when none exists
	Bundled   bool      // every present file is still the copy shipped with the app
	Files     int       // database files present
}

// Effective-settings sources (EffectiveDNS.Source, EffectiveSniffer.Source).
const (
	EffectiveLanflow      = "lanflow"      // Lanflow's own settings (由 Lanflow 接管)
	EffectiveSubscription = "subscription" // the current subscription's section, after overrides
	EffectiveDefault      = "default"      // no section in the subscription: Mihomo's defaults
)

// EffectiveDNS is the DNS configuration the core runs (API.EffectiveDNS):
// Lanflow's own settings when DNS.TakeOver, else the current subscription's
// dns section (after the overrides) parsed into DNSSettings, or Mihomo's
// defaults when the subscription has none.
type EffectiveDNS struct {
	Settings DNSSettings
	Source   string // EffectiveLanflow, EffectiveSubscription or EffectiveDefault
	// Enabled is dns.enable: Mihomo's built-in resolver is off unless the
	// config turns it on, in which case the core resolves through the system.
	Enabled bool
	Listen  string // dns.listen, "" when the core serves no DNS
	IPv6    bool   // dns.ipv6: whether the resolver answers AAAA queries
}

// EffectiveSniffer is the sniffer configuration the core runs
// (API.EffectiveSniffer); see EffectiveDNS for Source.
type EffectiveSniffer struct {
	Settings SnifferSettings
	Source   string
}

// Leak-check item states (LeakItem.Status).
const (
	LeakOK      = "ok"      // nothing bypasses the proxy
	LeakWarn    = "warn"    // partly covered
	LeakFail    = "fail"    // traffic bypasses the proxy
	LeakSkipped = "skipped" // not applicable (e.g. direct mode)
	LeakUnknown = "unknown" // 未确认: this run could not tell either way
)

// LeakItem is one line of the 泄漏检查 result.
type LeakItem struct {
	Name    string // "DNS" or "IPv6"
	Status  string // LeakOK, LeakWarn, LeakFail, LeakSkipped or LeakUnknown
	Summary string // one sentence: what was found
	Detail  string // what it means and what to do, "" when nothing to add
	// Title is the displayed name when it differs from Name (translated);
	// Rows is the structured part of the detail (checks.go), nil for the
	// prose-only checks.
	Title string
	Rows  []LeakRow
}

// LeakResult is the state of the 泄漏检查 (API.LeakCheck): the items of
// the last run and whether one is in progress.
type LeakResult struct {
	Checking  bool
	Items     []LeakItem
	CheckedAt time.Time // zero before the first run
	Error     string    // why the last run could not finish, "" when it did
	// Notice concerns all items and is shown above them: another program's
	// TUN takes this machine's traffic. "" = nothing to say.
	Notice string
	// Stale says why Items are out of date: the network, the mode, the
	// system proxy or TUN changed since, or the core was restarted. They are
	// then only to look at, no longer to conclude from. "" = up to date.
	Stale string
}

// Site is a connectivity-check target.
type Site struct{ Name, URL string }

// Menu bar speed display (Settings.TraySpeed).
const (
	TraySpeedBoth = "both"
	TraySpeedDown = "down"
	TraySpeedOff  = "off"
)

// What closing the window does (Settings.CloseWindow).
const (
	CloseHides = "tray"
	CloseQuits = "quit"
)

// SetCloseWindow is the user's choice of 关闭窗口时.
func (s *Settings) SetCloseWindow(v string) { s.CloseWindow, s.CloseToTray = v, v != CloseQuits }

// NotifySettings are the switches of 常规 › 系统通知, by app.NoticeCategory.
// They are about the notifications of the system alone, and every one is on
// unless turned off. How things stand on this machine: never synced.
type NotifySettings struct {
	ConnOff  bool `json:",omitempty"` // 连接中断
	SubsOff  bool `json:",omitempty"` // 订阅与同步
	AgentOff bool `json:",omitempty"` // Agent 请求授权
}

// Settings is everything the user can set. Persisted as JSON by the service.
type Settings struct {
	// general
	OpenAtLogin     bool
	RunAsAdmin      bool // no longer used (Windows: start as administrator); kept so that settings and exports of before read the same
	AutoSystemProxy bool // turn on the system proxy after launch
	SilentStart     bool
	// CloseWindow is what closing the window does: CloseHides, CloseQuits, or
	// "" while the user has not chosen, who is asked as the window closes then.
	// CloseToTray only follows it (false = quit), for older versions. Who
	// knows CloseToTray alone, an agent's patch or a file, has it turned into
	// this where it comes in (rpc.applyPatch, app.FileSettings).
	CloseWindow string `json:",omitempty" sync:",omitempty"`
	CloseToTray bool
	Appearance  string // "system", "light", "dark"
	Language    string // "zh", "en", "ja", "ko" (i18n.Languages)

	// proxy
	MixedPort int
	AllowLAN  bool
	Bypass    []string // system proxy bypass list
	TUN       bool     // desired TUN state
	TUNStack  string   // "mixed" (default), "system", "gvisor", "mips"
	TUNSetDNS bool     // while TUN runs, point the system DNS at a resolver the TUN captures (macOS)
	// ATrustCompat keeps Sangfor aTrust's intranet out of Lanflow while
	// aTrust runs (route exclusion, DIRECT rules, proxy bypass); off by default.
	ATrustCompat bool
	ATrust       ATrustConfig // the user's lists for aTrust 兼容 (model/atrust.go)
	// TailscaleCompat keeps the tailnet (100.64.0.0/10, MagicDNS, subnet
	// routes) out of Lanflow's TUN, fake-ip and nodes while Tailscale runs;
	// on by default.
	TailscaleCompat bool
	Tailscale       TailscaleConfig // the user's lists for Tailscale 兼容 (model/tailscale.go)
	// TailscaleBuiltin makes the core itself a node of a tailnet (内置
	// Tailscale, model/tailscale.go); off by default. Its auth key is in
	// the keychain (API.SetTailscaleAuthKey), never here.
	TailscaleBuiltin TailscaleBuiltin
	// CaptureEnabled shows the 抓包 page and its entry points (sidebar,
	// connection menu, tray) and allows HTTPS decryption; off by default.
	// Turning it off also turns decryption off.
	CaptureEnabled bool
	ProbeExits     bool // allow Cloudflare trace probes
	Mode           Mode
	// HideTraySpeed turns off the live up/down speed shown beside the
	// menu bar icon (macOS, docs/design.md §7); shown by default. Kept in
	// step with TraySpeed ("off") for older versions.
	HideTraySpeed bool
	// What the menu bar shows beside the icon (macOS, docs/design.md §7):
	// TraySpeed is TraySpeedBoth (default), TraySpeedDown or TraySpeedOff;
	// TrayGraph draws the last 20 seconds of traffic into the icon;
	// TrayNode shows the main group's current node; TrayMode shows 全局 /
	// 直连 when not in rule mode.
	TraySpeed string
	TrayGraph bool
	TrayNode  bool
	TrayMode  bool
	// GlobalShortcut is the system-wide shortcut that toggles the system
	// proxy, as a MyGo accelerator ("CmdOrCtrl+Shift+S", the default,
	// docs/design.md §9); "" turns it off.
	GlobalShortcut string
	// DisableUpdateCheck stops the daily check for a new version of the
	// app at launch (docs/design.md §9 应用自动更新); checks run by default.
	DisableUpdateCheck bool

	// core
	LogLevel string // "debug", "info", "warning", "error", "silent"
	CorePath string // "" = bundled
	// CoreVersion is the installed Mihomo version in use (model/cores.go:
	// <DataDir>/cores/<version>); "" = the core bundled with the app or
	// the custom file in CorePath. CoreChannel ("stable" / "alpha") is the
	// channel updates are looked for in; CoreAutoCheck looks daily and
	// CoreAutoInstall also installs and switches to what it finds.
	CoreVersion     string `json:",omitempty"`
	CoreChannel     string `json:",omitempty"`
	CoreAutoCheck   bool
	CoreAutoInstall bool   `json:",omitempty"`
	MainGroup       string // "" = first select group
	// DelayURL and DelayTimeoutMs are what every delay test uses (defaults:
	// https://www.gstatic.com/generate_204, 5000 ms; see API.TestGroupDelay).
	DelayURL       string
	DelayTimeoutMs int
	// DisconnectOnSwitch closes the connections going through a group when
	// its selection changes (API.SelectProxy); off by default.
	DisconnectOnSwitch bool

	DNS     DNSSettings
	Sniffer SnifferSettings
	Geo     GeoSettings
	Sites   []Site

	// UI is remembered presentation state (expanded proxy groups, grid
	// view); see API.UIState / API.SaveUIState.
	UI UIState

	// ConnHiddenColumns lists the column IDs the 连接 table hides (chosen by
	// right-clicking its header, docs/design.md §5.4); nil shows every column.
	ConnHiddenColumns []string

	// feat2.go: shortcut actions other than the system proxy (which stays
	// in GlobalShortcut), Wi-Fi subscription rules with the subscription
	// for other networks, the GitHub download mirror prefix ("" = direct)
	// and WebDAV backup.
	Shortcuts      []Shortcut     `json:",omitempty"`
	SSIDRules      []SSIDRule     `json:",omitempty"`
	SSIDDefaultSub string         `json:",omitempty"`
	DownloadMirror string         `json:",omitempty"`
	WebDAV         WebDAVSettings `json:",omitempty"`

	// Advanced holds the core options of 设置 › 高级 (advanced.go); zero
	// values are not written to the config.
	Advanced AdvancedSettings `json:",omitempty"`

	// AgentGrants are the user's answers to agents (MCP clients) asking to
	// change the configuration through the local interface
	// (docs/service-split.md §4); revoked in 设置 › Agent.
	AgentGrants []AgentGrant `json:",omitempty"`

	// Sync is where this machine syncs lanflow.yaml (model/sync.go);
	// machine-local, never in the file itself.
	Sync ConfigSyncSettings `json:",omitempty"`
	// Feedback is where 反馈问题 sends reports (model/feedback.go).
	Feedback FeedbackSettings `json:",omitempty"`
	// Notify is which notifications of the system the user wants; machine-local.
	Notify NotifySettings `json:",omitempty"`
	// Android holds device-local Android VPN, notification and battery settings.
	Android AndroidSettings `json:",omitempty"`
	// Probe is what the 检测 page may ask and keep; machine-local.
	Probe ProbeSettings
}

// ProbeSettings are the choices of 检测设置. They hold on this machine only:
// they are never in the synced file, backups or exports (syncfile.Excluded),
// and agents may not change them. No field is omitempty: a source turned
// off must be stored as false, or the default (true) would come back.
type ProbeSettings struct {
	// Every choice is on by default.

	// Online sources. One that is off is not asked in the next run
	// (SourceOff).
	IPQuery   bool // risk facts from IPQuery
	IPPure    bool // the score of IPPure
	Registry  bool // RDAP and RIPEstat: registration and routing
	DualStack bool // Cloudflare's literal IPv4 and IPv6 addresses

	// Downloaded lists. None is downloaded before the first check.
	NetworkLists bool // published ranges of clouds and CDNs, Tor exits
	AppleRelay   bool // iCloud Private Relay ranges (a large file)
	SpamhausDROP bool

	MoreServices bool // also check the services judged by reachability only
	History      bool // keep results on this machine
}

// AgentGrant is the standing answer for one agent: Allow lets its writes
// through without asking, !Allow refuses them without asking.
type AgentGrant struct {
	Agent string // the MCP client's name, as in "mcp:<name>"
	Allow bool
	At    time.Time
}

// Overrides holds the YAML override texts.
type Overrides struct {
	Global string
	PerSub map[string]string // by subscription ID
	// List is the ordered override list (model/override.go); Global and
	// PerSub are the legacy entries of it (IDs "global" and a subscription's
	// ID), kept for settings files written by older versions.
	List []Override `json:",omitempty"`
}

// DiffLine is one line of an override preview diff.
type DiffLine struct {
	Op   byte // ' ', '+', '-'
	Text string
}

// RuntimeLine is one line of the runtime config with its source layer.
type RuntimeLine struct {
	Text   string
	Source string // "订阅", "订阅覆写", "全局覆写", "自定义规则", "Lanflow 设置", "" = same as previous
}

// CoreDownload is the progress of a core download or update
// (API.DownloadCore), published through TopicCoreDownload.
type CoreDownload struct {
	Active  bool   // a download/update is in progress
	Phase   string // "下载", "校验", "安装", "启动"; "" when idle
	Version string // release being installed, e.g. "v1.19.33"
	Bytes   int64  // bytes received so far
	Total   int64  // archive size, 0 = unknown
	Error   string // last failure, cleared when a new download starts
	Done    string // version installed by the last successful run
}

// SettingsExport is the portable settings file written by
// API.ExportSettings and read by API.ImportSettings. Subscriptions are
// included only when the user asks, because their URLs carry tokens.
type SettingsExport struct {
	App           string                 `json:"app"`    // "lanflow"
	Format        int                    `json:"format"` // 1
	ExportedAt    time.Time              `json:"exportedAt"`
	Settings      *Settings              `json:"settings,omitempty"`
	Overrides     *Overrides             `json:"overrides,omitempty"`
	CustomRules   []CustomRule           `json:"customRules,omitempty"`
	ManualNodes   []ManualNode           `json:"manualNodes,omitempty"`
	ProxyChains   []ProxyChain           `json:"proxyChains,omitempty"`
	Subscriptions []ExportedSubscription `json:"subscriptions,omitempty"`
}

// ExportedSubscription is a URL subscription in a SettingsExport.
type ExportedSubscription struct {
	Name            string `json:"name"`
	URL             string `json:"url"`
	UserAgent       string `json:"userAgent,omitempty"`
	ViaProxy        bool   `json:"viaProxy,omitempty"`
	AutoUpdateHours int    `json:"autoUpdateHours,omitempty"`
}

// ATrustState is a running Sangfor aTrust client found beside Lanflow and
// what the 兼容 mode keeps out of Lanflow. Zero = not running (or the
// setting is off).
type ATrustState struct {
	Running    bool
	Processes  []string
	Interfaces []string // aTrust's tunnel interfaces (macOS)
	CIDRs      []string // intranet ranges sent DIRECT and kept out of the TUN
	Domains    []string // intranet domain suffixes sent DIRECT, never fake-ip
	DNS        []string // aTrust's DNS servers
	Gateways   []string // addresses aTrust's own processes are connected to
	// Applied: the coexistence layer is in the running config (aTrust runs,
	// or the configured lists apply always).
	Applied bool
}
