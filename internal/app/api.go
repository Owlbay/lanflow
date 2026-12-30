// Package app is the service layer between the UI and everything else
// (core process, controller API, profiles, platform integration, geo).
//
// The UI depends only on API and package model; the real implementation is
// Service (service.go) and a fake lives in package app/fake for UI work and
// tests.
package app

import (
	"time"

	"lanflow/internal/model"
)

// Topic names what changed, so views can refresh selectively.
type Topic string

const (
	TopicStatus   Topic = "status"   // Status() structural state changed (core state, switches, mode, ports, subscriptions, helper, counts)
	TopicTraffic  Topic = "traffic"  // TrafficHistory() and live Up/Down speeds got a new sample (every second while running)
	TopicMetrics  Topic = "metrics"  // live runtime metrics in Status() changed (Memory, Connections, TotalUp/TotalDown)
	TopicProxies  Topic = "proxies"  // Proxies() changed (selection, delays, testing flags)
	TopicSubs     Topic = "subs"     // Subscriptions() changed
	TopicConns    Topic = "conns"    // Connections()/ClosedConnections() changed (≈ every second)
	TopicLogs     Topic = "logs"     // new log entries
	TopicRules    Topic = "rules"    // Rules()/CustomRules()/RuleProviders() changed
	TopicRuleHits Topic = "rulehits" // only the hit counts and times in Rules() changed
	TopicExits    Topic = "exits"    // ExitRoutes()/You() changed
	TopicNet      Topic = "net"      // NetInfo()/Sites()/Direct() changed
	TopicSettings Topic = "settings" // Settings()/Overrides() changed
	TopicNotice   Topic = "notice"   // a Notice is available via TakeNotices()

	TopicCoreDownload Topic = "coredl"    // CoreDownload() changed (progress of DownloadCore / InstallCore / UseCore)
	TopicCores        Topic = "cores"     // InstalledCores() changed (a version installed, removed or switched to)
	TopicProbe        Topic = "probe"     // Probe() changed (检测 page: IP 纯净度 / 解锁检测 progress)
	TopicStats        Topic = "stats"     // TrafficStats() changed (new bytes accounted, or a reset)
	TopicProcIcons    Topic = "procicons" // ProcessIcon() has an icon it did not have before
	TopicPerms        Topic = "perms"     // Permissions() changed
)

// Notice is something Lanflow tells without being asked: a row of the table
// in events.go, which NewNotice fills in, with the words of this case. The
// service raises it (notices.go); TakeNotices hands it out.
//
// Notices with the same Key are about the same thing and take one place on
// the screen and one system notification: a later one replaces the earlier.
// What is kept for the user is told apart by Key, Event and Subject (Same).
type Notice struct {
	Event    EventID
	Key      string
	Level    NoticeLevel
	Category NoticeCategory
	// Resolved withdraws the notice Same as this one: it no longer holds.
	// There is nothing to show; only the fields the table gives and the
	// Subject are set.
	Resolved bool

	Title  string // what happened, in one sentence
	Detail string // what holds now, or why; "" when the title says it all
	// Raw is the original text behind it, for 查看详情: an error, or every
	// problem of which Detail has the first.
	Raw string
	// Subject is what it is about: a subscription's ID, a file.
	Subject string
	// Subjects are the subscriptions a notice about several names
	// (EvSubStale), by ID. It is kept with the notice: the next run tells
	// from it whom the user knows of (Options.Notices).
	Subjects []string `json:"subjects,omitempty"`

	Form   NoticeForm  // while the window is in front (see SaidOn)
	System bool        // a system notification while it is not
	Record NoticeKeep  // how the messages keep it
	Place  NoticePlace // where a click on the system notification leads
	// Actions are its buttons as they stand in the row, the main one last.
	Actions [2]NoticeAction

	// Count is how often it happened since Since (1 for the first time): for
	// a notice with an end since that last held, else within the last hour.
	// It is for ×N alone. It does not say whether the notice is new to who
	// takes it: of several since the last TakeNotices only the latest is
	// there, and those of the previous run count on. Same tells.
	Count int
	Since time.Time // when it happened first
	At    time.Time // when it happened now, or was resolved

	// Case tells what reads alike apart, as one change to confirm from the
	// next (ForCase). It is only compared, never shown.
	Case string `json:",omitempty"`
	anew bool   // told whatever was told before (raiseTried)
}

// API is everything the UI may call.
//
// Reads are cheap: they return cached snapshots and never block on I/O, so
// views may call them on every build. Actions may block (network, process
// start, privilege prompts): the UI must call them off the UI thread and
// publish results with Window.Update. Every action returns a user-facing
// error message in the language shown (the error's Error() text is shown
// as is).
type API interface {
	// ---- reads ----
	Status() model.Status
	TrafficHistory() (up, down []int64) // last 60 samples, oldest first, bytes/s
	Proxies() model.ProxySnapshot
	Subscriptions() []model.Subscription
	Connections() []model.Connection       // active
	ClosedConnections() []model.Connection // most recent first, at most 500
	Logs() []model.LogEntry                // at most 1000, oldest first
	// The incremental forms of Connections, ClosedConnections, Logs and
	// AppLogs, for a window in another process (model/page.go): since is
	// the Cursor of the previous answer (0 = everything), limit caps a
	// page (<= 0: no cap).
	ConnectionsSince(since uint64) model.ConnDelta
	ClosedConnectionsSince(since uint64, limit int) model.ConnPage
	LogsSince(since uint64, limit int) model.LogPage
	AppLogsSince(since uint64, limit int) model.LogPage
	Rules() []model.Rule // runtime rules, in the core's order and spelling; custom ones carry CustomID
	RulesSince(since uint64) model.RuleDelta
	CustomRules() []model.CustomRule
	RuleProviders() []model.RuleProvider
	ExitRoutes() []model.ExitRoute // main group first
	You() *model.EndpointInfo      // the user's direct public endpoint, nil until known
	NetInfo() model.NetInfo
	Sites() []model.SiteCheck
	Settings() model.Settings
	Overrides() model.Overrides
	TakeNotices() []Notice // returns and clears pending notices
	ConfigDir() string
	LogDir() string

	// OnChange registers fn, called from any goroutine after state changes.
	// Calls are coalesced; fn must be quick (e.g. schedule Window.Update).
	OnChange(fn func(Topic)) (off func())

	// RetryNotice does again what the standing notice of ev about subject
	// says failed (重试), for those no other action retries: the system DNS,
	// the coexistence layers, the data bundle. nil when it is over; an error
	// a notice told again is Told.
	RetryNotice(ev EventID, subject string) error

	// ---- core & switches ----
	// StartCore starts the core, for a user who asks to connect: on a phone it
	// returns an AuthError, with nothing done, while the VPN has yet to be
	// allowed. So it does while the core needs a password that the keychain
	// does not give before the user allows it (Status.NeedsKeychain).
	StartCore() error
	StopCore() error // also turns the system proxy off if Lanflow set it
	RestartCore() error
	// CancelStart gives up the start or restart of the core in progress and
	// returns at once; without one it does nothing. The StartCore or
	// RestartCore given up returns nil once everything it did is undone:
	// Status() says CoreStopped with no error, and the system proxy Lanflow
	// set is off. A StartCore called after CancelStart is not affected.
	CancelStart() error
	SetSystemProxy(on bool) error // on starts the core first if needed
	// SetTUN requires the helper, installed and of this version, and returns
	// an AuthError without it. Until it returns, Status().TUNChanging says where
	// it takes TUN, and another call returns ErrTUNChanging at once. So does one
	// that turns it on while the helper is being installed or removed, the
	// user's answer included (PermissionStatus.Waiting).
	SetTUN(on bool) error
	TUNHelperInstalled() bool
	// InstallTUNHelper and UninstallTUNHelper change nothing: while there is
	// something to do they return the AuthError that says so. The window does it
	// with RequestPermissions and RunPermissionOp.
	InstallTUNHelper() error
	UninstallTUNHelper() error
	SetMode(m model.Mode) error
	ResolveRecovery(restore bool) error // answer to a "recovery" notice: true = turn system proxy off

	// ---- proxies ----
	SelectProxy(group, name string) error
	UnfixProxy(group string) error
	// TestGroupDelay returns when every node is done, or ErrDelayTestsCancelled
	// when the test ended before that, as the two below. Proxies() shows Testing
	// meanwhile.
	TestGroupDelay(group string) error
	TestProxyDelay(name string) error
	// TestAllDelays returns when every node is done, or ErrDelayTestsCancelled
	// when the test ended before that.
	TestAllDelays() error
	// CancelDelayTests ends every delay test in progress. Results that arrived stay; the
	// other nodes keep the delay they had, not a timeout.
	CancelDelayTests() error
	// SuggestPort returns a mixed port that is free now and is none of the
	// other ports set, searching upwards from the current one plus one. It
	// changes nothing (Status().CoreErrorKind == model.CoreErrorPort).
	SuggestPort() (int, error)
	SetMainGroup(group string) error
	ProxyProviders() []model.ProxyProvider // proxy-providers (代理集合), by name; changes emit TopicProxies
	UpdateProxyProvider(name string) error // re-downloads the provider; ProxyProviders() shows Updating meanwhile
	UpdateAllProxyProviders() error        // re-downloads all updatable proxy providers in bounded parallel
	HealthCheckProvider(name string) error // tests every member; ProxyProviders() shows Checking meanwhile
	// IconData returns the image bytes (PNG/JPEG/SVG…) of a proxy group's
	// icon reference (model.ProxyGroup.Icon: http(s) URL, data: URL or
	// inline SVG). Cheap: a URL not cached yet is fetched in the background
	// (into CacheDir) and TopicProxies fires when it lands; ok is false
	// until then, or for good when it cannot be loaded.
	IconData(ref string) (data []byte, ok bool)

	// ---- UI state ----
	UIState() model.UIState            // remembered presentation state (cheap read)
	SaveUIState(u model.UIState) error // persists it; never touches the core
	// UpdateUIState changes the remembered state under the settings lock
	// (fn gets a private copy) and persists it: the race-free form of
	// UIState + edit + SaveUIState. fn must not block or call the API.
	UpdateUIState(fn func(*model.UIState)) error

	// ---- subscriptions ----
	// ImportSubscriptionURL downloads a subscription, checks and stores it;
	// use switches to it. The first one is always used and starts the core:
	// when that does not start, the subscription is imported all the same
	// and Status has the core's error.
	ImportSubscriptionURL(url, name, userAgent string, viaProxy, use bool) (model.Subscription, error)
	ImportSubscriptionFile(path string, use bool) (model.Subscription, error)
	UpdateSubscription(id string) error
	UpdateAllSubscriptions() error
	UseSubscription(id string) error             // validates before switching; error leaves the old one
	EditSubscription(s model.Subscription) error // name, URL, auto update, UA, via proxy
	DeleteSubscription(id string) error          // refuses the current one
	SubscriptionRaw(id string) (string, error)

	// ---- aggregate subscriptions (docs/aggregate.md) ----
	// AggregateSpec returns how an aggregate subscription is built; it
	// holds the source links (secrets).
	AggregateSpec(id string) (model.AggregateSpec, error)
	// PreviewAggregate downloads the sources and builds the profile
	// without saving it; s gives the download options (User-Agent, via
	// proxy, timeout). It takes as long as the downloads.
	PreviewAggregate(s model.Subscription, spec model.AggregateSpec) (model.AggregatePreview, error)
	// SaveAggregate creates (empty ID) or changes an aggregate
	// subscription: name, auto update, download options and spec. The
	// profile is built and checked with the core before anything is
	// stored; use switches to a new one.
	SaveAggregate(s model.Subscription, spec model.AggregateSpec, use bool) (model.Subscription, error)
	// AggregateTemplates returns the user's aggregate templates (我的模板):
	// groups, rules and node processing without sources.
	AggregateTemplates() ([]model.AggregateTemplate, error)
	// SaveAggregateTemplate adds (empty ID) or replaces a template of the
	// user's own; its sources are dropped.
	SaveAggregateTemplate(t model.AggregateTemplate) (model.AggregateTemplate, error)
	// DeleteAggregateTemplate removes a template of the user's own.
	DeleteAggregateTemplate(id string) error

	// ---- manual nodes ----
	ManualNodes() []model.ManualNode
	SaveManualNode(n model.ManualNode) (model.ManualNode, error)
	DeleteManualNode(id string) error

	// ---- proxy chains (docs/chain-proxy.md) ----
	ProxyChains() []model.ProxyChain
	// SetProxyChains replaces the chain list (empty ID = new) and applies
	// it. A renamed chain takes the custom rules and group selections
	// that pointed at its old name along; groups that had a deleted or
	// disabled chain selected go back to their previous member.
	SetProxyChains(chains []model.ProxyChain) ([]model.ProxyChain, error)

	// ---- connections & logs ----
	CloseConnection(id string) error
	CloseAllConnections() error
	ClearLogs()
	// ProcessIcon returns the icon of the application behind a
	// connection's ProcessPath (model.Connection.ProcessPath) as PNG bytes,
	// nil when none is known: cheap, the icon is drawn in the background
	// (into CacheDir) the first time and TopicProcIcons fires when it lands.
	ProcessIcon(path string) []byte

	// ---- traffic statistics (流量统计) ----
	// TrafficStats is a cheap read of the statistics of one range
	// (model.StatsToday, StatsWeek, StatsMonth or StatsAll): totals, a
	// time series and the buckets of every dimension (TopicStats).
	TrafficStats(rangeKey string) model.TrafficStats
	// ExportTrafficStats exports traffic statistics for rangeKey as CSV or JSON.
	ExportTrafficStats(rangeKey, format string) ([]byte, error)
	// ResetTrafficStats forgets every statistic, on disk too.
	ResetTrafficStats() error

	// ---- rules ----
	// RefreshRules asks for the current hit counts: the service fetches the
	// rules from the core in the background, once at a time, and TopicRules
	// or TopicRuleHits fires when something changed. The rules page calls it
	// while it is shown; it does nothing while the core is stopped.
	RefreshRules()
	SaveCustomRule(r model.CustomRule) (model.CustomRule, error) // empty ID = new, placed first
	DeleteCustomRule(id string) error
	MoveCustomRule(id string, delta int) error // -1 = up
	OptimizeCustomRules() (removed int, err error)
	SetRuleDisabled(index int, disabled bool) error
	TestRule(host string) (model.RuleMatch, error)
	UpdateRuleProvider(name string) error
	UpdateAllRuleProviders() error

	// ---- exits & network ----
	ProbeExits() error // measure all current exits via Cloudflare trace
	RefreshNetwork() error
	// CurrentWiFi reads the name of the Wi-Fi network, "" off Wi-Fi, for the
	// user who is about to add a rule for it: systems count it as the
	// location, so it lacks perm.Location until that is given. Window only.
	// With rules it is in NetInfo as well.
	CurrentWiFi() (string, error)
	TestSites() error
	DNSQuery(name, qtype string) (model.DNSResult, error)
	FlushDNSCache() error
	FlushFakeIPCache() error
	// LookupIP resolves an IP's country (and network) offline from the
	// bundled GeoIP/ASN databases; cheap, safe on the UI thread. Fields
	// stay empty when unknown; Place is nil without a country.
	LookupIP(ip string) model.EndpointInfo
	// DismissProxyHint hides the first-run bubble next to the system proxy
	// switch for good (Status().ShowProxyHint; it also clears when the
	// system proxy is turned on).
	DismissProxyHint() error
	// LeakCheck is a cheap read of the 泄漏检查 state: the items of the last
	// RunLeakCheck and whether one is running (TopicNet).
	LeakCheck() model.LeakResult
	// RunLeakCheck tests whether DNS requests and IPv6 traffic bypass the
	// proxy (docs/design.md §5.7 泄漏检查), on demand only; results land in
	// LeakCheck(). Needs the running core.
	RunLeakCheck() error
	// RunLeakCheckWith is RunLeakCheck with a domain of the user's choice
	// added to the DNS comparison ("" = the test host only).
	RunLeakCheckWith(domain string) error

	// ---- 检测 page (probe.go) ----
	// Probe is a cheap read of the 检测 page state: the 出口 IP, 服务解锁,
	// 更多服务 and 三轮复测 reports by target (a node name or
	// model.ProbeDirect) and the run in progress (TopicProbe).
	Probe() model.ProbeState
	// ProbeAll runs the leak check, the 出口 IP and the 服务解锁 of target in
	// one go and returns at once; one at a time. leakDomain may be "" (see
	// RunLeakCheckWith); the leak check is left out while the core is
	// stopped, 更多服务 unless Settings().Probe.MoreServices. Results land in
	// Probe() and LeakCheck().
	ProbeAll(target, leakDomain string) error
	// StopProbe ends the ProbeAll or ProbeStability in progress, keeping what
	// it has found; without one it does nothing.
	StopProbe() error
	// ProbeStability measures target's exit three times, 15 seconds apart, in
	// the background; not beside ProbeAll. Each round lands in
	// Probe().Stability[target] when it is over, with one that failed kept as
	// such; ipquality.SumStability counts what they saw. The report's Error is
	// set when no round got an address, and when the test was ended early:
	// the rounds it had stay.
	ProbeStability(target string) error
	// ProbeReach checks in the background whether the services of 更多服务 can
	// be reached through target, whatever Settings().Probe.MoreServices says;
	// results arrive one by one in Probe().Reach[target].
	ProbeReach(target string) error
	// ProbeIP measures target's exit in the background and returns at once;
	// the report lands in Probe().IP[target]. Without online it asks only
	// Cloudflare, through the exit, and the local databases. With online more
	// third parties are asked through the same exit: ipify when Cloudflare
	// does not answer; IPQuery and IPPure for their risk scores; Cloudflare
	// over IPv4 and IPv6; and, about the addresses found, the regional
	// internet registries (RDAP; IANA for the list of them), RIPEstat (which
	// is told the network prefix and ASN too) and Cloudflare's DNS (the
	// reverse name). Settings().Probe turns off IPQuery, IPPure, DualStack,
	// and with Registry the registries, RIPEstat and the reverse name. With
	// online the result is also added to the local history when
	// Settings().Probe.History is on.
	ProbeIP(target string, online bool) error
	// ProbeUnlock runs the service unlock checks through target in the
	// background; results arrive one by one in Probe().Unlock[target].
	ProbeUnlock(target string) error
	// ProbeLists is a cheap read of the state of the network lists the exits
	// are compared with, those turned off included (Settings().Probe;
	// TopicProbe).
	ProbeLists() []model.ProbeList
	// UpdateProbeLists downloads the lists named in ids, or all of them when
	// it is empty, in the background; those turned off are left out, and it
	// is an error when none remains. Progress shows in ProbeLists(); once a
	// list has changed, the results in Probe() are compared with it again.
	// Turning a list on downloads it without this call, and ProbeAll
	// refreshes the lists that are due.
	UpdateProbeLists(ids []string) error
	// ProbeHistory is a cheap read of what was recorded of target
	// (TopicProbe; Settings().Probe.History turns recording on). Records stay
	// after it is turned off, for 30 days or until ClearProbeHistory. The
	// address never changed only when Compared is above 0 and DistinctIPv4,
	// DistinctIPv6 and Networks are each at most 1: IPChanges does not count
	// between two networks, nor between IPv4 and IPv6, nor in a network that
	// is unknown.
	ProbeHistory(target string) model.ProbeHistory
	// ClearProbeHistory deletes the records of every exit; a check in
	// progress is not recorded any more.
	ClearProbeHistory() error

	// ---- settings ----
	// EffectiveDNS returns the DNS configuration in force: Settings().DNS
	// when it takes over, else the current subscription's dns section after
	// the overrides (docs/design.md §5.8 跟随订阅). Cheap read (TopicSettings,
	// TopicSubs).
	EffectiveDNS() model.EffectiveDNS
	// EffectiveSniffer is EffectiveDNS for the sniffer section.
	EffectiveSniffer() model.EffectiveSniffer
	// GeoDataInfo reports when the geo database files in the core's work
	// directory last changed, picking up the core's own scheduled updates
	// (docs/design.md:526 外部资源 · 上次更新). Cheap read.
	GeoDataInfo() model.GeoDataInfo
	// SaveSettings replaces every setting with s and applies what changed
	// (reloading the core when needed). Settings stored since s was read
	// are lost: it is for callers that mean the whole of s. A caller that
	// changes a few options uses UpdateSettings (EditSettings).
	SaveSettings(s model.Settings) error
	// UpdateSettings saves the options that differ between base and next,
	// base being the settings the caller read and next what it made of
	// them, and applies them like SaveSettings. Every other option keeps
	// the value stored now (model.MergeSettings), so two callers changing
	// different options never undo each other.
	UpdateSettings(base, next model.Settings) error
	ApplyDNS(d model.DNSSettings) error
	ApplySniffer(s model.SnifferSettings) error
	// SaveOverride sets the type and text of the override entry key (an
	// override ID; "global" and a subscription's ID name the legacy entries,
	// created on demand) after validating the composed config; "" text
	// removes it. typ is model.OverrideYAML (or "") or model.OverrideJS.
	SaveOverride(key, typ, text string) error
	PreviewOverride(key, typ, text string) ([]model.DiffLine, error)

	// ---- override list (model.Override, docs/design.md §6.9) ----
	// OverrideList is the ordered list; cheap read (TopicSettings).
	OverrideList() []model.Override
	// SaveOverrideEntry adds (empty ID) or updates an entry: name, enabled,
	// global, source, URL, type and text. Type is model.OverrideYAML (or "",
	// its default) or model.OverrideJS, and a URL entry without text is
	// downloaded first, the type following what the link serves. When the
	// entry takes part in a subscription's config, that config is validated
	// with the core before anything is stored, and the running core reloads
	// when it is affected.
	SaveOverrideEntry(o model.Override) (model.Override, error)
	DeleteOverrideEntry(id string) error
	MoveOverrideEntry(id string, delta int) error // -1 = up
	// UpdateOverrideEntry re-downloads a URL entry, validates and applies it.
	UpdateOverrideEntry(id string) error
	RuntimeConfig() ([]model.RuntimeLine, error)
	UpdateGeoData() error

	// ---- core versions (cores*.go) ----
	// CoreReleases lists the newest releases of channel
	// (model.CoreChannelStable / CoreChannelAlpha) for this OS/arch, newest
	// first, from GitHub; the list is cached for about an hour unless
	// refresh. Blocks on the network.
	CoreReleases(channel string, refresh bool) ([]model.CoreRelease, error)
	// InstalledCores is a cheap read: the bundled core first, then every
	// installed version, newest first (TopicCores).
	InstalledCores() []model.InstalledCore
	// InstallCore downloads version of channel ("" = the newest) into the
	// data directory and verifies it (mihomo -v, and -t against the
	// current runtime config) without switching to it; progress is
	// published through CoreDownload / TopicCoreDownload.
	InstallCore(channel, version string) error
	// UseCore switches the running core to the installed version ("" =
	// bundled) with a fast stop/start on the same config, controller and
	// ports; the system proxy is left alone. On failure the previous core
	// is restored and started again. With TUN on, a core the helper has not
	// accepted yet needs the user: nothing is changed then, and the AuthError
	// (perm.RegisterCore) says so. The window goes on with SwitchCore.
	UseCore(version string) error
	// SwitchCore is UseCore for what the user clicked just now: the system
	// prompts for the helper to accept the core, while the one in use runs on,
	// and the switch follows. It ends like RunPermissionOp. Window only.
	SwitchCore(version string) error
	// RemoveCore deletes an installed version; the active and the bundled
	// core are refused.
	RemoveCore(version string) error
	// CheckCoreUpdate looks for a newer version in Settings.CoreChannel.
	CheckCoreUpdate() (model.CoreUpdateInfo, error)

	// ---- core download / update ----
	// CoreDownload is a cheap read of the download progress (TopicCoreDownload).
	CoreDownload() model.CoreDownload
	// DownloadCore is InstallCore(stable, version) followed by UseCore:
	// it downloads the official Mihomo release version ("" = the pinned
	// release), verifies it and switches to it. On failure the previous
	// core stays in use.
	DownloadCore(version string) error

	// ---- settings export / import ----
	// ExportSettings writes settings, overrides and custom rules to path as
	// JSON; subscription URLs (which carry tokens) only when includeSubs.
	ExportSettings(path string, includeSubs bool) error
	// ImportSettings validates the file and applies it; the returned summary
	// says what was imported (shown as a toast).
	ImportSettings(path string) (summary string, err error)

	// ---- configuration sync (configsync.go, docs/config-sync.md) ----
	// ConfigSyncStatus is a cheap read of the sync state: the folder, the
	// last load or refusal (with the line), conflict copies and links this
	// machine's keychain lacks (TopicSettings).
	ConfigSyncStatus() model.ConfigSyncStatus
	// LookForICloud looks for iCloud Drive, for the page that offers it:
	// while sync does not use it, ConfigSyncStatus reads none of it.
	LookForICloud()
	// SetConfigSync turns sync on (model.SyncICloud, or model.SyncFolder
	// with dir) or off (model.SyncOff). When the folder already has a
	// different lanflow.yaml, choice picks model.SyncUseFile or
	// model.SyncUseLocal; "" returns ErrConfigSyncChoice and changes nothing.
	SetConfigSync(mode, dir, choice string) error
	// SetConfigSyncAuto turns automatic background sync on (true) or off
	// (false, manual mode: changes are pushed or pulled only by SyncConfigNow).
	SetConfigSyncAuto(auto bool) error
	// SyncConfigNow runs one manual sync immediately: model.SyncDirPush writes
	// this machine's configuration to the sync file, model.SyncDirPull loads
	// the sync file onto this machine, and model.SyncDirBoth ("") syncs in the
	// direction that changed (returning ErrConfigSyncChoice if both changed).
	SyncConfigNow(direction string) (model.ConfigSyncResult, error)
	// ImportConfigFile directly imports a lanflow.yaml file (path "" reads
	// from iCloud Drive when available). When the file's secrets are sealed
	// with a sync passphrase this device does not hold, passphrase unlocks
	// them; "" returns ErrSyncPassphraseRequired so the UI can prompt.
	ImportConfigFile(path, passphrase string) (model.ConfigApplyResult, error)
	// ResolveConfigConflict keeps the conflict copy name (keepCopy: it is
	// loaded and becomes lanflow.yaml) or the current file; the copy not
	// kept moves to <DataDir>/sync-backups.
	ResolveConfigConflict(name string, keepCopy bool) error
	// ApplyConfigFile loads a lanflow.yaml (path absolute; "" = the sync
	// file) the way an external change of the sync file loads: validated
	// with the core, nothing stored on failure, errors with the line.
	// dryRun only returns what would change. The diff shows links as
	// keychain references.
	ApplyConfigFile(path string, dryRun bool) (model.ConfigApplyResult, error)
	// ConfirmSyncFile loads the sync file's pending change after the user has seen it.
	// hash must be ConfigSyncStatus.Pending.Hash; a file changed since is refused (ErrSyncPendingChanged).
	// Window only: an agent confirming it would make the confirmation meaningless.
	ConfirmSyncFile(hash string) (model.ConfigApplyResult, error)
	// SetSyncPassphrase seals the sync file's secrets with passphrase
	// (configseal.go): turns it on, or changes the passphrase (everything
	// sealed again, the file rewritten atomically; other devices are asked
	// for the new one). "" turns it off: the file goes back to keychain
	// references. The derived key, never the passphrase, is kept in this
	// machine's keychain. Window only.
	SetSyncPassphrase(passphrase string) error
	// UnlockSync enters the sync passphrase on this device: the derived
	// key goes into the keychain and the file's secrets are loaded;
	// a wrong one returns syncfile.ErrWrongPassphrase. Window only.
	UnlockSync(passphrase string) error
	// ForgetSyncPassphrase removes the derived key from this machine's
	// keychain; links already here stay.
	ForgetSyncPassphrase() error

	// ---- data bundle (databundle.go, lanflowpack.go; specs/data-bundle-sync) ----
	// DataBundlePlan compares this machine's local file subscriptions,
	// aggregate subscriptions, aggregate templates and (includeContent)
	// link subscriptions' content with the sync folder's data/ and returns
	// the plan. It writes nothing; the plan is valid for 10 minutes.
	// Without an unlocked sync passphrase it returns ErrDataNeedsPassphrase.
	DataBundlePlan(includeContent bool) (model.DataPlan, error)
	// DataBundleApply applies the plan planID with choices (item key →
	// "keepLocal", "useRemote", "keepBoth" or "skip"; items not named take
	// their default). When either side changed since the plan it returns
	// ErrDataPlanStale and writes nothing. What it replaces is backed up
	// in <DataDir>/sync-backups first.
	DataBundleApply(planID string, choices map[string]string) (model.DataApplyResult, error)
	// ExportLanflowPack writes lanflow.yaml and the data items to path as
	// a .lanflow file, sealed with passphrase ("" = plaintext: the window
	// confirms it first); links and credentials only when includeSecrets.
	// Window only.
	ExportLanflowPack(path, passphrase string, includeSecrets bool) error
	// ImportLanflowPackPlan opens the .lanflow file path (passphrase for a
	// sealed one) and returns the plan of importing it. It writes nothing.
	// Window only.
	ImportLanflowPackPlan(path, passphrase string) (model.DataPlan, error)
	// ImportLanflowPackApply applies the import plan planID with choices,
	// then merges its lanflow.yaml as ImportSettings does.
	ImportLanflowPackApply(planID string, choices map[string]string) (model.DataApplyResult, error)

	// ---- aTrust 兼容 (atrustcfg.go) ----
	// ATrustReference is a commented YAML template of the aTrust lists
	// with generic example values, for the user to copy and fill in.
	ATrustReference() string
	// ImportATrustConfig reads path (Lanflow's YAML/JSON, or a JavaScript
	// override script such as atrust-coexist.js), validates
	// and deduplicates the lists and returns them with a summary for the
	// user to review; nothing is saved until SaveSettings.
	ImportATrustConfig(path string) (model.ATrustConfig, string, error)
	// ExportATrustConfig writes Settings().ATrust to path as YAML.
	ExportATrustConfig(path string) error

	// ---- Tailscale 兼容 (tailscale.go) ----
	// TailscaleReport is the Tailscale compatibility at a glance: the switch
	// (Settings.TailscaleCompat), the user's lists (Settings.Tailscale, which
	// PatchSettings changes), what detection found, what the running config
	// sends to Tailscale, and notes on what needs attention.
	TailscaleReport() model.TailscaleReport
	// ---- 内置 Tailscale (tailscale_builtin.go) ----
	// SetTailscaleAuthKey keeps the built-in node's auth key in the
	// keychain ("" removes it) and reloads the core when the node is in its
	// config. A node already logged in ignores it.
	SetTailscaleAuthKey(key string) error
	// TailscaleAuthKeySet reports whether an auth key is stored (cheap).
	TailscaleAuthKeySet() bool
	// LogoutTailscale moves the built-in node to a fresh state directory:
	// it starts again without a login.
	LogoutTailscale() error

	// ---- GitHub download mirror (mirror.go) ----
	// TestMirrors HEAD-requests a GitHub link through every MirrorPresets
	// entry, directly, and returns the round trips (Ms = -1: failed). Blocks.
	TestMirrors() []model.MirrorTest

	// ---- WebDAV backup (backup.go) ----
	WebDAVInfo() model.WebDAVInfo                                        // cheap read: password store, busy, last backup (TopicSettings)
	SetWebDAVPassword(pw string) error                                   // keychain, or the 0600 file fallback; "" removes it
	SetWebDAVBackupPassphrase(passphrase string) error                   // E2E backup encryption passphrase; stores derived key only; "" clears it. Window only.
	HasWebDAVBackupPassphrase() bool                                     // cheap read: whether an E2E WebDAV backup key is stored (TopicSettings)
	TestWebDAV() error                                                   // connects, signs in, creates the remote directory
	BackupNow() error                                                    // uploads lanflow-backup-<time>.enc/.yaml and prunes beyond Keep
	ListBackups() ([]model.WebDAVBackup, error)                          // newest first
	RestoreBackup(name string) (summary string, err error)               // download + decrypt (with stored key) + in-memory import
	RestoreBackupWithPassphrase(name, passphrase string) (string, error) // download + decrypt (with passphrase) + in-memory import. Window only.
	DeleteBackup(name string) error

	// ---- Lanflow's own log & diagnostics ----
	// AppLogs is Lanflow's own run log (actions, notices, errors), at most
	// 1000 entries, oldest first; new entries emit TopicLogs. The file is
	// lanflow.log in LogDir().
	AppLogs() []model.LogEntry
	ClearAppLogs() // the in-memory entries; the file is kept
	// ExportDiagnostics writes a zip with the logs, the runtime config,
	// the settings and the system's network state to path, with servers,
	// credentials and tokens removed.
	ExportDiagnostics(path string) error

	// ---- 反馈问题 (feedback.go, docs/feedback-api.md) ----
	// FeedbackInfo is a cheap read: the endpoint, whether a token is set,
	// how many error records errors.jsonl holds and the previous run's
	// crash until DismissLastCrash (TopicSettings).
	FeedbackInfo() model.FeedbackInfo
	// SetFeedbackToken keeps the endpoint's bearer token in the system
	// keychain (the obfuscated file fallback without one); "" removes it.
	SetFeedbackToken(token string) error
	// DismissLastCrash forgets the previous run's crash (FeedbackInfo).
	DismissLastCrash()
	// BuildFeedback assembles a report for the user to look through: a
	// new ID, the description, the recent error records and, as chosen,
	// the redacted diagnostics bundle and the recent part of lanflow.log.
	// Nothing leaves the machine; the report is kept for SendFeedback and
	// SaveFeedback.
	BuildFeedback(opts model.FeedbackOptions) (model.FeedbackReport, error)
	// SendFeedback posts the report built as id, exactly as previewed, to
	// {Settings.Feedback.Endpoint}/v1/reports, retrying with backoff.
	// Window only: the user confirms what is sent.
	SendFeedback(id string) (model.FeedbackSent, error)
	// SaveFeedback writes the report built as id to path as a zip, for
	// sending by hand.
	SaveFeedback(id, path string) error

	// ---- HTTPS 选择性解密 (capture.go, docs/capture.md) ----
	// CaptureStatus is a cheap read: switch, auto-off time, root
	// certificate state, selection (TopicCapture).
	CaptureStatus() model.CaptureStatus
	// CaptureFlows is a cheap read of the records (no headers or bodies),
	// oldest first; at most 5000.
	CaptureFlows() []model.CaptureFlow
	// CaptureFlowsSince returns the flows changed after (seq, epoch), or a
	// full snapshot when epoch changed or seq == 0.
	CaptureFlowsSince(seq, epoch int64) model.CaptureFlowDelta
	// CaptureFlow fetches one record with headers and bodies from the
	// capture agent.
	CaptureFlow(id int64) (model.CaptureFlowDetail, error)
	// SetCapture turns decryption on (needs a trusted root, a selection and
	// the first-run acknowledgement) or off; off reloads the core and
	// closes the decrypted connections.
	SetCapture(on bool) error
	// ExtendCapture pushes the automatic turn-off 30 minutes further.
	ExtendCapture() error
	// SaveCaptureSettings stores the selection; a running capture follows.
	SaveCaptureSettings(s model.CaptureSettings) error
	// AddCaptureDomain adds a host to the selection (and turns on).
	AddCaptureDomain(host string, enable bool) error
	// AddCaptureApp adds the program behind a connection (and turns on).
	AddCaptureApp(processPath, process string, enable bool) error
	// ClearCaptureFlows forgets the records with an ID up to through, for
	// good: they do not come back when their connection goes on. Newer ones
	// stay; 0 forgets all.
	ClearCaptureFlows(through int64) error
	// SearchCaptureBodies searches captured request/response headers, decoded
	// bodies, and WebSocket text frames on the agent, returning matching IDs.
	SearchCaptureBodies(query string) ([]int64, error)
	// SetCaptureRecording pauses (false) or resumes the request list; paused,
	// decryption relays without decrypting or storing anything.
	SetCaptureRecording(on bool) error
	// ReplayRequest sends a recorded request again, edited or not, through
	// the core's mixed port (or directly) and returns the response.
	ReplayRequest(req model.ReplayRequest) (model.ReplayResult, error)
	// CheckCaptureTarget explains stage by stage whether a host, host:port
	// or URL would be captured, with a stable reason code (model.Capture*).
	CheckCaptureTarget(target string) model.CaptureCheck
	// InstallCACert is an AuthError while the system does not trust the
	// root: RequestPermissions of perm.Certificate makes it if needed and
	// has the user trust it. An error where the system takes no root from
	// a program, and the user installs the exported certificate.
	InstallCACert() error
	// RegenerateCA replaces the root: new root trusted, old one removed.
	// Where the user is asked for that it is an AuthError, and
	// RunPermissionOp does it.
	RegenerateCA() error
	// RemoveCACert turns decryption off and removes the root's trust,
	// key and certificate. Where the user is asked for that it is an
	// AuthError, and RunPermissionOp does it.
	RemoveCACert() error
	// CaptureLeftoverRoots lists SHA-1 hashes of old Lanflow CA roots left
	// in the user's trust store other than the active root.
	CaptureLeftoverRoots() []string
	// RemoveCaptureLeftoverRoots deletes leftover Lanflow CA roots from the
	// user's trust store: an AuthError while there are any, as RemoveCACert.
	RemoveCaptureLeftoverRoots() error
	// ExportCACert writes the root certificate (never the key) as PEM. Where
	// the user has to install it, it makes the root when there is none.
	ExportCACert(path string) error
	// ExportHAR writes the records as HAR 1.2; bodies only with withBodies,
	// credentials masked either way (docs/capture.md §7.4).
	ExportHAR(path string, withBodies bool) error

	// ---- Android VPN, per-app proxy & battery (deps_phone.go / android.go) ----
	// InstalledApps lists applications installed on the device for per-app
	// proxy selection; returns nil on non-Android platforms.
	InstalledApps() ([]model.InstalledApp, error)
	// AppIcon returns the launcher icon PNG bytes for an Android package
	// name, or nil when unavailable.
	AppIcon(pkg string) []byte
	// AndroidBatteryStatus returns the current Android battery optimization,
	// power-save mode and WakeLock status (cheap read, TopicStatus).
	AndroidBatteryStatus() model.AndroidBatteryStatus
	// RequestBatteryUnrestricted asks Android to exempt Lanflow from battery
	// optimizations (system dialog or settings page).
	RequestBatteryUnrestricted() error

	// ---- 消息 (messages.go, specs/notifications/spec.md §6) ----
	// Messages is a cheap read of what was told and kept: 待处理 and 最近. It
	// and the actions on it are for the window only. TopicMessages follows a
	// change alone, so ReadMessages may be called on every one.
	Messages() Messages
	// ReadMessages marks those up to through (Messages().Through) as seen.
	ReadMessages(through uint64) error
	// IgnoreMessage stops showing the pending message id (Message.ID) until
	// it says something else, or what it is about ends and begins anew.
	IgnoreMessage(id uint64) error
	// ClearMessages empties 最近 up to through; 待处理 stays.
	ClearMessages(through uint64) error
	// RestoreMessages takes the last ClearMessages back.
	RestoreMessages() error
	// KeepMessage adds to 最近 what the window tells by itself: a new version,
	// or an action that failed when the window was no longer in front. It is
	// not shown anywhere else.
	KeepMessage(n Notice) error

	// ---- the system's permissions (perms.go, specs/permission-on-use) ----
	// A method that lacks a permission returns an AuthError and prompts for
	// nothing. When the user just clicked for it, the window asks with
	// RequestPermissions (with RunPermissionOp when the error has an Op) and
	// calls the method again. Nothing prompts any more once that window is
	// gone.

	// Permissions is a cheap read of the permissions in use: given, refused,
	// waited for, or missed by something in the background (TopicPerms), and
	// that of a phone's VPN also before it was asked for. They stand as when
	// RecheckPermissions last looked.
	Permissions() []PermissionStatus
	// NotificationPermission is how that of system notifications stood when
	// last looked at, in use or not: no notification is sent unless it is
	// Given, and it is perm.Unknown before the first look (TopicPerms).
	NotificationPermission() PermissionState
	// AndroidChannelsOff is which kinds of notifications the user had turned
	// off in Android's settings when RecheckPermissions last looked
	// (TopicPerms); none on the other systems.
	AndroidChannelsOff() model.AndroidChannels
	// RecheckPermissions has the system asked, in the background and without
	// a prompt, how they stand: when the window comes to the front, and when
	// a page shows them. What waited for one given since is done then.
	RecheckPermissions()
	// RequestPermissions has the system prompt for ids, one after the other,
	// for what the user clicked just now, and returns once they are given,
	// however long that takes. The first that is not ends it: AuthError when
	// refused, ErrAuthCanceled when the prompt was closed or called off.
	// Window only.
	RequestPermissions(ids []Permission) error
	// RunPermissionOp does op, for what the user clicked just now. The system
	// prompts for it though the permission is given, so it waits its turn as
	// RequestPermissions does and ends like it. There is nothing to say of
	// what op is about: the service knows. nil also when there is nothing to
	// do. Window only.
	RunPermissionOp(op PermissionOp) error
	// CancelPermission stops waiting for the user's answer about id and its
	// operations. Where the system cannot take its prompt back, a later answer
	// is only noted. What the user has agreed to already goes on, and who waits
	// for it with it (PermissionStatus.Agreed).
	CancelPermission(id Permission) error
	// OpenPermissionSettings opens the page of id in the system settings.
	OpenPermissionSettings(id Permission) error

	// Unreadable is what is stored here and cannot be decrypted, and why
	// (TopicSettings, TopicSubs, TopicProxies, TopicPerms).
	Unreadable() model.Unreadable
	// NewLocalKey makes a new key in place of the one that is lost, after the
	// user has agreed to what a NewKeyError said, and nothing when there is one.
	// Window only.
	NewLocalKey() error

	// Shutdown restores the system proxy if Lanflow set it and stops the
	// core. Called once when the app quits.
	Shutdown()
}

// EditSettings changes a few settings: fn edits a copy of the current
// ones and only what it changed is saved (API.UpdateSettings), whatever
// else was stored in the meantime. fn must not block or call the API.
func EditSettings(api API, fn func(*model.Settings)) error {
	base := api.Settings()
	next := model.CloneSettings(base)
	fn(&next)
	return api.UpdateSettings(base, next)
}
