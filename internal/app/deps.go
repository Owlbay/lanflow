package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"time"

	"lanflow/internal/controller"
	"lanflow/internal/core"
	"lanflow/internal/i18n"
	"lanflow/internal/locate"
	"lanflow/internal/model"
	"lanflow/internal/netx"
	"lanflow/internal/platform/atrust"
	"lanflow/internal/platform/helper"
	"lanflow/internal/platform/netinfo"
	"lanflow/internal/platform/perm"
	"lanflow/internal/platform/procicon"
	"lanflow/internal/platform/sysdns"
	"lanflow/internal/platform/sysproxy"
	"lanflow/internal/platform/tailscale"
	"lanflow/internal/platform/tunnel"
	"lanflow/internal/profile"
)

// The Service talks to every other package through the small interfaces
// below, so unit tests can substitute in-memory fakes. The real packages
// satisfy them directly (controller.Client, core.Manager, profile.Store) or
// through the thin adapters at the bottom of this file.

// ctrlClient is the subset of *controller.Client the service uses.
type ctrlClient interface {
	Version(ctx context.Context) (string, error)
	Configs(ctx context.Context) (controller.Configs, error)
	PatchConfigs(ctx context.Context, p controller.ConfigPatch) error
	ReloadConfig(ctx context.Context, path string) error
	UpdateGeo(ctx context.Context) error
	Proxies(ctx context.Context) (map[string]controller.Proxy, error)
	SelectProxy(ctx context.Context, group, name string) error
	UnfixProxy(ctx context.Context, group string) error
	ProxyDelay(ctx context.Context, name, url string, timeout time.Duration) (int, error)
	GroupDelay(ctx context.Context, group, url string, timeout time.Duration) (map[string]int, error)
	Rules(ctx context.Context) ([]controller.Rule, error)
	DisableRules(ctx context.Context, m map[int]bool) error
	RuleProviders(ctx context.Context) (map[string]controller.RuleProvider, error)
	UpdateRuleProvider(ctx context.Context, name string) error
	ProxyProviders(ctx context.Context) (map[string]controller.ProxyProvider, error)
	UpdateProxyProvider(ctx context.Context, name string) error
	HealthCheckProvider(ctx context.Context, name string) error
	Connections(ctx context.Context) (controller.Connections, error)
	CloseConnection(ctx context.Context, id string) error
	CloseAllConnections(ctx context.Context) error
	DNSQuery(ctx context.Context, name, qtype string) (controller.DNSResult, error)
	FlushDNSCache(ctx context.Context) error
	FlushFakeIPCache(ctx context.Context) error
	StreamTraffic(ctx context.Context, fn func(controller.Traffic)) error
	StreamMemory(ctx context.Context, fn func(controller.Memory)) error
	StreamLogs(ctx context.Context, level string, fn func(controller.Log)) error
	StreamConnections(ctx context.Context, interval time.Duration, fn func(controller.Connections)) error
}

// coreManager is the subset of *core.Manager the service uses.
type coreManager interface {
	Start(ctx context.Context, spec core.Spec) error
	// Adopt takes over a core already running for spec through r
	// (takeover.go); on failure the process is left running.
	Adopt(ctx context.Context, spec core.Spec, r core.Runner) error
	Stop(ctx context.Context) error
	SetRunner(r core.Runner)
	Running() bool
	Crashes() <-chan error
}

// coreTools wraps the process-level functions of package core.
type coreTools interface {
	FindBinary(custom string) (string, error)
	Version(ctx context.Context, bin string) (string, error)
	Validate(ctx context.Context, bin, workDir, config string) error
	ExecRunner() core.Runner
	HelperRunner() core.Runner
}

// sysProxy wraps package sysproxy.
type sysProxy interface {
	Set(host string, port int, bypass []string) error
	Clear() error
	SetPAC(url string) error // "" turns PAC off
	Get() (sysproxy.State, error)
	Snapshot() (sysproxy.Saved, error)
	Restore(sysproxy.Saved) error
}

// sysDNS wraps package sysdns.
type sysDNS interface {
	Supported() bool
	Snapshot() (sysdns.Saved, error)
	Set(saved sysdns.Saved, servers []string) error // only the services saved records
	Restore(s sysdns.Saved, ours []string) error
}

// helperAPI wraps package helper.
type helperAPI interface {
	// Check is nil when the helper answers with this app's protocol and
	// version; else it matches helper.ErrNotRunning, ErrProtocolMismatch
	// or ErrVersionMismatch.
	Check(ctx context.Context) error
	// CheckCore is helper.ErrCoreMismatch when the helper would refuse to
	// run bin because it was installed with another core.
	CheckCore(ctx context.Context, bin string) error
	// SetBundled records the helper shipped with the app as the version
	// Check requires.
	SetBundled(ctx context.Context, path string) error
	Install(ctx context.Context, o helper.InstallOptions) error
	// Register has the installed helper accept another core beside the one it
	// runs; helper.ErrCannotRegister, before any prompt, when only Install will
	// do.
	Register(ctx context.Context, o helper.InstallOptions) error
	Uninstall(ctx context.Context) error
}

// locator is the subset of *locate.Locator the service uses.
type locator interface {
	Guess(node string) model.ExitInfo
	// Countries are where nodes were last measured to exit, by node.
	Countries() map[string]string
	Probe(ctx context.Context, sel locate.SelectFunc, probePort int, node string) (model.ExitInfo, error)
	Direct(ctx context.Context) (model.EndpointInfo, error)
	Analyze(info *model.ExitInfo, entryIP string, chainHops int)
	Lookup(ip string) model.EndpointInfo
	// Record caches an exit measured with locate.Trace; an error means only
	// that the cache file was not written.
	Record(node string, tr locate.TraceResult, measuredAt time.Time, rtt time.Duration) (model.ExitInfo, error)
}

// profileStore is the subset of *profile.Store the service uses.
type profileStore interface {
	List() []model.Subscription
	Get(id string) (model.Subscription, bool)
	Current() (model.Subscription, bool)
	SetCurrent(id string) error
	Put(sub model.Subscription) (model.Subscription, error)
	Delete(id string) error
	Content(id string) ([]byte, error)
	SetContent(id string, data []byte) error
	Override(key string) string
	SetOverride(key, typ, text string) error
	Overrides() []model.Override
	GetOverride(id string) (model.Override, bool)
	PutOverride(o model.Override) (model.Override, error)
	DeleteOverride(id string) error
	MoveOverride(id string, delta int) error
	CustomRules() []model.CustomRule
	SetCustomRules(r []model.CustomRule) ([]model.CustomRule, error)
	ManualNodes() []model.ManualNode
	SetManualNodes(nodes []model.ManualNode) ([]model.ManualNode, error)
	ProxyChains() []model.ProxyChain
	SetProxyChains(chains []model.ProxyChain) ([]model.ProxyChain, error)
	AggregateSpec(id string) (model.AggregateSpec, bool)
	SetAggregateSpec(id string, spec model.AggregateSpec) error
	AggregateTemplates() ([]model.AggregateTemplate, error)
	SetAggregateTemplates(list []model.AggregateTemplate) error
}

// composer wraps the package-level functions of package profile.
type composer interface {
	Compose(in profile.Input) (profile.Output, error)
	Diff(a, b []byte) []model.DiffLine
	Fetch(ctx context.Context, client *http.Client, url, userAgent string) (profile.Fetched, error)
	FetchRaw(ctx context.Context, client *http.Client, url, userAgent string) (profile.Fetched, error)
	CheckYAML(data []byte) error
}

// strayCores finds the cores of this data directory that outlived the
// Lanflow that started them (takeover.go): a core in the privileged
// helper (TUN) or an orphaned child named by the PID file.
type strayCores interface {
	Find(ctx context.Context, workDir string) (found, tun bool)
	Stop(ctx context.Context, workDir string, tun bool) error
}

// proxyGuard watches the service process from outside on platforms where
// an abrupt kill leaves the system proxy pointing at a dead loopback port.
type proxyGuard interface {
	Arm(dataDir string)
	Disarm()
}

// deps bundles everything the service depends on.
type deps struct {
	ctrl       ctrlClient
	mgr        coreManager
	core       coreTools
	sys        sysProxy
	dns        sysDNS // nil = unsupported
	helper     helperAPI
	loc        locator
	store      profileStore
	prof       composer
	netinfo    func(ctx context.Context) (model.NetInfo, error)
	httpDirect func(timeout time.Duration) *http.Client
	httpVia    func(port int, timeout time.Duration) *http.Client
	// dial connects from this machine, past the core; nil = net.Dialer.
	dial func(ctx context.Context, network, address string) (net.Conn, error)
	// directProbe returns the client that checks the direct exit: its
	// requests leave from this machine's own public address even while a
	// TUN holds the default route. When it cannot have one it says why; the
	// caller must not fall back to httpDirect, which would measure the
	// proxy's exit.
	directProbe func(ctx context.Context, timeout time.Duration) (*http.Client, error)
	// directNet identifies the network directProbe's requests leave through,
	// by its adapter and gateway: "" when either is not known (nil = never
	// known). For comparing only.
	directNet func(ctx context.Context) string
	freePort  func() (int, error)
	portInUse func(port int, lan bool) bool
	// waitPortFree waits up to timeout for closed TCP sockets that still
	// prevent binding after a privileged core exits. nil = report a busy
	// port immediately.
	waitPortFree func(ctx context.Context, port int, lan bool, timeout time.Duration) error
	// portListening reports whether a program accepts connections on the
	// port on 127.0.0.1 (nil = assume not).
	portListening func(port int) bool
	// portOwner names the program that listens on a port, for the user
	// ("" = unknown; nil = never known).
	portOwner func(port int) string
	otherTUN  func(ctx context.Context) (string, bool)
	// stray finds cores a previous run left (nil = none ever).
	stray strayCores
	// v6Route reads where the IPv6 default route points (the IPv6 leak
	// check, leak.go); nil = unknown.
	v6Route func(ctx context.Context) netinfo.V6Route
	// routeTo asks the routing table which interface leads to an address
	// (the leak check); nil = unknown.
	routeTo func(ctx context.Context, addr netip.Addr) (netinfo.Route, error)
	// localAddrs lists the public addresses of this machine's interfaces
	// (the leak check); nil = none known.
	localAddrs func() []netip.Addr
	// vpnDetect looks for Sangfor aTrust (coexist.go); nil = never found.
	vpnDetect func(ctx context.Context, own func(iface string) bool) atrust.Info
	// tsDetect looks for Tailscale (tailscale.go); nil = never found.
	tsDetect func(ctx context.Context, own func(iface string) bool) tailscale.Info
	// diagCommands describes the system network for 导出诊断信息 (diag.go);
	// nil = systemDiagnostics.
	diagCommands func(ctx context.Context) map[string]string
	now          func() time.Time
	// appDNS resolves name (qtype A/AAAA/CNAME) the way an application
	// would: through the DNS server at server ("host:port"), or the system
	// resolver when server is "". nil = lookupVia (network.go).
	appDNS func(ctx context.Context, server, name, qtype string) ([]string, error)

	// Leak check (leak.go). traceURL is the Cloudflare trace endpoint
	// ("" = locate.TraceURL; tests point it at httptest). httpDirect6
	// returns a direct client that only dials IPv6 (nil = directIPv6Client,
	// built from netx.Direct).
	traceURL    string
	httpDirect6 func(timeout time.Duration) *http.Client
	// stun returns the public address a STUN server sees for a direct UDP
	// socket over IPv4 (the WebRTC check); nil = netx.STUNPublicIPOver on
	// netx.STUNServers. stun6 is the same over IPv6; nil = not asked.
	stun  func(ctx context.Context) (string, error)
	stun6 func(ctx context.Context) (string, error)
	// physicalDNS resolves name's A records at server past any TUN, over
	// the physical interface; nil = no such way.
	physicalDNS func(ctx context.Context, server, name string) ([]string, error)

	// coreDL holds the progress of DownloadCore (coredl.go). It is
	// allocated lazily under Service.mu so no constructor needs changing.
	coreDL *model.CoreDownload

	// fileIcon draws the icon of a file or application bundle as a PNG of
	// px by px pixels (procicon.go); nil = no process icons.
	fileIcon func(path string, px int) ([]byte, error)

	// android exposes Android-only VPN extensions (per-app proxy, live
	// notification updates, battery management); nil elsewhere.
	android tunnel.AndroidHost

	// vpn is what the user has to allow of a phone's VPN (autostart.go); nil =
	// nothing. perms has it too, for asking. vpnUp reports whether the VPN is
	// up, whoever started it (tunnel.SystemStatus); nil = never known.
	vpn   tunnel.Permission
	vpnUp func(ctx context.Context) (bool, error)
	// vpnEnd is tunnel.LastEnd's; nil where the tunnel does not keep it.
	vpnEnd func() error
	// vpnNotices is tunnel.EndNotices'; nil where only the app notifies.
	vpnNotices func(on bool)

	// proxyGuard arms an out-of-process Windows system-proxy cleanup guard
	// while Lanflow owns the system proxy; nil elsewhere or in tests.
	proxyGuard proxyGuard

	// perms are the system's permissions (perms.go); nil = none are needed.
	perms perm.Items
	// permOps are the operations the system prompts for each time.
	permOps map[PermissionOp]permOp
	// permGiven are what follows when a permission that was missing is there
	// (permafter.go).
	permGiven map[Permission]permAfter
	// wifi reads the name of the Wi-Fi network (netinfo.WiFiName; nil = there
	// is none); only wifi.go calls it. wifiNeedsVPN (nil = no) is
	// netinfo.WiFiNeedsVPN.
	wifi         func(ctx context.Context) (string, error)
	wifiNeedsVPN func(ctx context.Context) bool
}

// ---- real adapters ----

type realCore struct{}

func (realCore) FindBinary(custom string) (string, error) { return core.FindBinary(custom) }
func (realCore) Version(ctx context.Context, bin string) (string, error) {
	return core.Version(ctx, bin)
}
func (realCore) Validate(ctx context.Context, bin, workDir, config string) error {
	return core.Validate(ctx, bin, workDir, config)
}
func (realCore) ExecRunner() core.Runner   { return core.NewExecRunner() }
func (realCore) HelperRunner() core.Runner { return helper.NewRunner() }

// realStray asks the helper, then the PID file.
type realStray struct{}

func (realStray) Find(ctx context.Context, workDir string) (bool, bool) {
	if running, err := helper.CoreRunning(ctx, workDir); err == nil && running {
		return true, true
	}
	return core.OrphanRunning(workDir), false
}

func (realStray) Stop(ctx context.Context, workDir string, tun bool) error {
	if tun {
		return helper.NewRunner().Stop(ctx)
	}
	core.StopOrphan(workDir)
	return nil
}

type realSysProxy struct{}

func (realSysProxy) Set(host string, port int, bypass []string) error {
	return sysproxy.Set(host, port, bypass)
}
func (realSysProxy) Clear() error                      { return sysproxy.Clear() }
func (realSysProxy) SetPAC(url string) error           { return sysproxy.SetPAC(url) }
func (realSysProxy) Get() (sysproxy.State, error)      { return sysproxy.Get() }
func (realSysProxy) Snapshot() (sysproxy.Saved, error) { return sysproxy.Snapshot() }
func (realSysProxy) Restore(s sysproxy.Saved) error    { return sysproxy.Restore(s) }

type realSysDNS struct{}

func (realSysDNS) Supported() bool                 { return sysdns.Supported() }
func (realSysDNS) Snapshot() (sysdns.Saved, error) { return sysdns.Snapshot() }
func (realSysDNS) Set(saved sysdns.Saved, servers []string) error {
	return sysdns.Set(saved, servers)
}
func (realSysDNS) Restore(s sysdns.Saved, ours []string) error {
	return sysdns.Restore(s, ours)
}

type realHelper struct{}

func (realHelper) Check(ctx context.Context) error { return helper.Check(ctx) }
func (realHelper) CheckCore(ctx context.Context, bin string) error {
	return helper.CheckCore(ctx, bin)
}
func (realHelper) SetBundled(ctx context.Context, path string) error {
	return helper.SetBundledHelper(ctx, path)
}
func (realHelper) Install(ctx context.Context, o helper.InstallOptions) error {
	return helper.Install(ctx, o)
}
func (realHelper) Register(ctx context.Context, o helper.InstallOptions) error {
	return helper.Register(ctx, o)
}
func (realHelper) Uninstall(ctx context.Context) error { return helper.Uninstall(ctx) }

type realProfile struct{}

func (realProfile) Compose(in profile.Input) (profile.Output, error) { return profile.Compose(in) }
func (realProfile) Diff(a, b []byte) []model.DiffLine                { return profile.Diff(a, b) }
func (realProfile) Fetch(ctx context.Context, client *http.Client, url, userAgent string) (profile.Fetched, error) {
	return profile.Fetch(ctx, client, url, userAgent)
}
func (realProfile) FetchRaw(ctx context.Context, client *http.Client, url, userAgent string) (profile.Fetched, error) {
	return profile.FetchRaw(ctx, client, url, userAgent)
}
func (realProfile) CheckYAML(data []byte) error { return profile.CheckYAML(data) }

// physicalProbe is deps.directProbe on a desktop: a client bound to the
// physical interface.
func physicalProbe(ctx context.Context, timeout time.Duration) (*http.Client, error) {
	c, _, err := netx.PhysicalDirect(ctx, timeout)
	if errors.Is(err, netinfo.ErrNoPhysical) {
		return nil, errors.New(i18n.T("找不到物理网卡，无法实测本机出口"))
	}
	if err != nil {
		return nil, fmt.Errorf(i18n.T("找不到物理网卡，无法实测本机出口：%v"), err)
	}
	return c, nil
}

// physicalNetwork is deps.directNet on a desktop.
func physicalNetwork(ctx context.Context) string {
	ifc, err := netinfo.PhysicalInterface(ctx)
	if err != nil || ifc.Name == "" || !ifc.Gateway.IsValid() {
		return ""
	}
	return ifc.Name + "|" + ifc.Gateway.String()
}

// freeTCPPort asks the kernel for an unused loopback port.
// tcpPortInUse reports whether another program already listens on port
// (on 127.0.0.1, and on all interfaces when lan is set). Mihomo does not
// fail when its mixed port is taken; it just logs, so we must check first.
func tcpPortInUse(port int, lan bool) bool {
	addrs := []string{fmt.Sprintf("127.0.0.1:%d", port)}
	if lan {
		addrs = append(addrs, fmt.Sprintf("0.0.0.0:%d", port))
	}
	for _, a := range addrs {
		l, err := net.Listen("tcp", a)
		if err != nil {
			return true
		}
		l.Close()
	}
	return false
}

func freeTCPPort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// realDeps wires the real packages. The controller client and the manager
// are created by the caller because the manager's readiness check uses the
// client.
func realDeps(ctrl *controller.Client, mgr *core.Manager, store *profile.Store, loc *locate.Locator) deps {
	return deps{
		ctrl:          ctrl,
		mgr:           mgr,
		core:          realCore{},
		sys:           realSysProxy{},
		dns:           realSysDNS{},
		helper:        realHelper{},
		loc:           loc,
		store:         store,
		prof:          realProfile{},
		netinfo:       netinfo.Get,
		wifi:          netinfo.WiFiName,
		wifiNeedsVPN:  netinfo.WiFiNeedsVPN,
		httpDirect:    netx.Direct,
		httpVia:       netx.ViaPort,
		directProbe:   physicalProbe,
		directNet:     physicalNetwork,
		freePort:      freeTCPPort,
		portInUse:     tcpPortInUse,
		waitPortFree:  waitTCPPortFree,
		portListening: tcpPortListening,
		otherTUN:      netinfo.OtherTUN,
		stray:         realStray{},
		portOwner:     portOwner,
		v6Route:       netinfo.IPv6Route,
		routeTo:       netinfo.RouteTo,
		localAddrs:    netinfo.PublicAddrs,
		stun6:         func(ctx context.Context) (string, error) { return realSTUN(ctx, "udp6") },
		physicalDNS:   netx.PhysicalLookup,
		vpnDetect:     atrust.Detect,
		tsDetect:      tailscale.Detect,
		now:           time.Now,
		fileIcon:      procicon.Load,
		proxyGuard:    newProxyGuard(),
		perms:         perm.System(),
	}
}
