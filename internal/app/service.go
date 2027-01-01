package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"lanflow/internal/seqring"
	"maps"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"lanflow/internal/applog"
	"lanflow/internal/controller"
	"lanflow/internal/core"
	"lanflow/internal/i18n"
	"lanflow/internal/iplist"
	"lanflow/internal/ipquality"
	"lanflow/internal/ipregistry"
	"lanflow/internal/locate"
	"lanflow/internal/model"
	"lanflow/internal/platform/atrust"
	"lanflow/internal/platform/helper"
	"lanflow/internal/platform/perm"
	"lanflow/internal/platform/procmem"
	"lanflow/internal/platform/sysproxy"
	"lanflow/internal/platform/tailscale"
	"lanflow/internal/platform/tunnel"
	"lanflow/internal/profile"
)

// Service is the real implementation of API.
//
// Locking: mu guards every field of state and is never held across I/O
// (process start, controller calls, disk, network). opMu serializes the
// actions that change the core's configuration (start, stop, reload,
// subscription switch) and is held across their I/O; it is never taken
// while mu is held.
type Service struct {
	opt Options
	d   deps

	ctrlAddr string           // controller socket / pipe
	workDir  string           // <DataDir>/core
	runtime  string           // <DataDir>/core/runtime.yaml
	logFile  string           // <LogDir>/mihomo.log
	alog     *applog.Logger   // <LogDir>/lanflow.log (applog.go)
	elog     *applog.ErrorLog // <LogDir>/errors.jsonl (feedback.go)
	pac      pacServer        // PAC file server for the PAC system-proxy mode (pac.go)

	appMem, appMemAt atomic.Int64 // this process's memory and when it was read, in Unix ns (appMemory)

	rootCtx    context.Context
	rootCancel context.CancelFunc
	wg         sync.WaitGroup // background goroutines (schedulers, streams)
	shutdown   sync.Once

	opMu sync.Mutex

	// subNoticeMu keeps settleSubs to one at a time. mu and the notices' lock
	// are taken with it held; it is taken with opMu held, never with mu.
	subNoticeMu sync.Mutex

	// settingsMu serializes settings.json writes with the snapshot they
	// write (persistSettings); taken before mu, never while mu is held.
	settingsMu sync.Mutex

	// refreshMu makes reading the store and caching what was read one step
	// (refreshStore). mu and the store's lock are taken with it held; it is
	// never taken with either.
	refreshMu sync.Mutex

	ruleMaps ruleMaps // rule positions of runtime.yaml and its backup (rulemap.go); guarded by opMu, nil until read

	mu    sync.RWMutex
	state state
	em    *emitter

	// the starts requested since the last CancelStart (startScope; guarded by mu)
	startCtx    context.Context
	startCancel context.CancelFunc
	wish        atomic.Int32                      // what the user last asked of the connection, a wish* (autostart.go)
	openPlace   atomic.Pointer[func(NoticePlace)] // OnOpenPlace; nil: no window yet
	stopping    atomic.Int32                      // StopCore calls not done, which may wait for opMu

	// streams of the running core (guarded by mu)
	streamCtx     context.Context // parent of every stream; nil while stopped
	streamCancel  context.CancelFunc
	trafficCancel context.CancelFunc
	trafficDone   chan struct{} // closed when the current traffic stream returned
	trafficGen    uint64        // bumped on traffic stream start/stop/restart to drop late callbacks
	logsCancel    context.CancelFunc
	logsDone      chan struct{} // closed when the current log stream returned
	connsCancel   context.CancelFunc
	connsDone     chan struct{} // closed when the current connections stream returned
	connsGen      uint64        // bumped on connection stream start/stop to drop late callbacks
	streamWG      sync.WaitGroup
	refreshWake   chan struct{} // wakes refreshLoop immediately on foreground/screen-on
	watchWake     chan struct{} // wakes watchSystem immediately on foreground
	background    atomic.Bool   // the window is out of sight (SetBackground, streams.go)
	screenOff     atomic.Bool   // Android screen is off (LanflowVpnService screen receiver)
	androidLogDim atomic.Bool   // Android screen-off throttled Mihomo log-level to warning
	trimming      atomic.Bool   // a background memory trim is running (SetBackground)
	reconcileMu   sync.Mutex    // serializes stream policy evaluation and changes (reconcileStreams)
	notifyBusy    bool          // an Android notification update is in flight (guarded by mu)
	notifyAgain   bool          // a forced/edge update arrived while one was in flight (guarded by mu)
	lastNotify        time.Time     // last Android notification update (guarded by mu)
	lastTrafficNotify time.Time     // last Android notification update that carried a new /traffic tick (guarded by mu)
	lastNotifyKey     androidNotifyKey
	hasLastNotify bool
	lastExtState  tunnel.ExternalState
	hasExtState   bool

	probeMu    sync.Mutex // debounces the automatic main-exit probe
	autoDelay  autoDelayState
	passive    passiveHealth
	connTrackMu sync.Mutex // guards state.tracker outside Service.mu
	selMu      sync.Mutex // guards selections (selections.go)
	selections map[string]map[string]string
	// selPrev is each group's selection before the current one, per
	// subscription, for this run only: a chain deleted while selected
	// gives the group back its previous member (chains.go).
	selPrev    map[string]map[string]string
	probeTimer *time.Timer

	recheckMu    sync.Mutex // debounces the wake / network-change recheck (watch.go)
	recheckTimer *time.Timer
	nw           *watchState // what the recheck compares and Lanflow's own changes (watch.go)

	probeExitMu probeGate                // one 检测 probe uses the probe group at a time (probe.go)
	pauses      *ipquality.Pauses        // sources of the 检测 page that keep failing (probe_sources.go); its own lock
	registry    *ipregistry.Client       // registration and routing of the 检测 page (probe_depth.go), with its cache
	lists       *iplist.Store            // published network lists of the 检测 page (probe_lists.go); its own locks
	listWork    sync.Mutex               // one relist at a time (probe_lists.go); taken before a run's work lock
	hist        historyState             // records of the 检测 page (probe_history.go); its own lock
	probePublic func(ip netip.Addr) bool // tests let documentation addresses pass for public ones; nil = ipquality.IsPublic

	f2    feat2State                    // Wi-Fi rules and WebDAV backup (feat2state.go); its own lock
	cs    configSyncState               // configuration sync (configsync.go); its own locks
	dbs   dataBundleState               // data bundle sync and .lanflow packs (databundle.go); its own locks
	vault atomic.Pointer[profile.Vault] // optional local at-rest field cipher backed by OS keychain (configsecrets.go)
	// secrets are the passwords sealed with it, nil where the system keeps
	// them itself (localsecrets.go).
	secrets *localSecrets

	// what the vault does not open (vaultlock.go); unlock writes them, the
	// second with opMu held.
	lockedAuth lockedAuth   // guarded by mu
	hadAuth    []string     // RestoreSettings; guarded by mu
	locked     atomic.Bool  // anything at all was unreadable
	vaultErr   error        // why there was no vault at the start; not written afterwards
	rekeying   atomic.Int32 // the calls of keyEntered since the one at work began
	unsealed   atomic.Int32 // model.Unreadable.Backups, as keyEntered saw it last
	// settingsUnread: settings.json is there and could not be read at the
	// start, so the settings are the defaults (writeSettings); settingsMu.
	settingsUnread bool
	// sealedAuth are the entries of Advanced.Authentication as settings.json has
	// had them in this run: one that comes back is the same text (sealAuth).
	// settingsMu.
	sealedAuth []profile.Stored

	// bgMu guards closing against wg.Add: once Shutdown sets closing, no
	// new background goroutine or timer callback joins wg (Add racing Wait).
	bgMu    sync.Mutex
	closing bool

	stats   *statsStore    // 流量统计 (stats.go); its own lock
	cores   coresState     // installed Mihomo versions and release lists (cores.go); its own lock
	started time.Time      // when the service was created
	notes   noticeState    // what is told and what of it stands (notices.go); its own lock
	cuts    connCuts       // interruptions of the last hour (connnotices.go); its own lock
	msgs    *MessageStore  // what was told, for 消息 (messages.go); its own lock
	asked   atomic.Bool    // the operation that holds opMu is the user's (byUser)
	fb      feedbackState  // reports built for 反馈问题 and the automatic report (feedback.go); its own lock
	capst   captureState   // HTTPS 选择性解密 (capture.go); its own locks
	tsb     tsBuiltinState // 内置 Tailscale (tailscale_builtin.go); its own lock
	geoUpd  geoUpdateState // overdue geo database auto-update (geoupdate.go)
	perms   permState      // the system's permissions (perms.go); its own lock

	// Cold-start async gates (P2-1).
	geoReady             chan struct{} // closed once bundled geo files are copied
	helperProbeDone      chan struct{} // closed once bootstrap's helper probe completes (nil if bootstrap not started)
	helperProbeCloseOnce sync.Once
	helperBundledOnce    sync.Once

	// Injectable timing overrides for deterministic unit tests (0 = default constants).
	crashBase         time.Duration
	crashMax          time.Duration
	crashWin          time.Duration
	crashMaxTries     int
	crashHealthyAfter time.Duration
	crashDelayFirst   bool                                   // tests: also delay attempt 0 through afterFunc
	crashBackoffHook  func(attempt int, delay time.Duration) // tests: observe scheduled backoff
	vpnWaitEvery      time.Duration
	vpnWaitFor        time.Duration
	drainWait         time.Duration
	drainPoll         time.Duration
	drainCloseTimeout time.Duration
	probeRoundGap     time.Duration // between two rounds of ProbeStability

	// helperChanging: the helper is being installed or removed, which ends a
	// core it runs (helperperm.go).
	helperChanging atomic.Bool
	// helperMissed: the core was started without TUN for lack of the helper
	// while that was being changed. helperAwaited counts the waits for it to
	// be back; the latest goes on.
	helperMissed  atomic.Bool
	helperAwaited atomic.Int64
	// helperChangeEnds is that constant; tests shorten it.
	helperChangeEnds time.Duration
	// portOursUntil (Unix ns): until then a listener on the proxy port may be
	// the core that ends with its helper (helperWent). Tests shorten
	// helperCoreEnds.
	portOursUntil  atomic.Int64
	helperCoreEnds time.Duration
}

// state is everything the reads return. Every slice/map handed out is copied.
type state struct {
	st       model.Status
	settings model.Settings
	up, down []int64
	histAt   []time.Time // arrival timestamps aligned 1:1 with up/down for exact 60s expiry

	proxies     model.ProxySnapshot
	rawProxy    map[string]controller.Proxy
	testing     map[string]bool
	snapPending bool // delay results wait for flushSnapshot (proxies.go)

	delayTests      *delayTests                 // the delay tests in progress, nil without one (proxies.go)
	cancelledDelays map[string][]cancelledDelay // the core may still record results of these tests, by node (proxies.go)

	// 自动组固定节点不可用回退时已提醒过的固定节点名（按组名去重）。
	// 跨内核启停生命周期故意保留，避免重启后对同一未恢复固定目标重复弹通知；
	// 仅在快照刷新确认恢复、取消固定、更换固定目标或分组消失时释放。
	fixedFallbackNotified map[string]string
	// 各组最近一次回退提醒的固定节点与时间，用于节点反复上下线时的提醒冷却。
	fixedFallbackLast map[string]fixedFallbackStamp

	pprovs    []model.ProxyProvider // proxy-providers, sorted by name (proxies.go)
	pprovsOK  bool                  // the last read of them succeeded
	pprovBusy map[string]string     // provider → "update" | "check" while an action runs

	subs         []model.Subscription
	subsUpdating map[string]bool

	conns   []model.Connection
	connVer *seqring.Versions[model.Connection] // versions of conns for ConnectionsSince (setConnsLocked)
	closed  ring[model.Connection]              // the newest closedRing closed connections
	tracker connTracker

	logs ring[model.LogEntry] // the newest logRing core log lines

	// INNER connections (dialer-proxy hops): their speed now and the
	// bytes of those closed, taken out of the core's counts (streams.go).
	innerUp, innerDown             int64
	innerClosedUp, innerClosedDown int64
	lastTrafficAt                  time.Time // tracks live /traffic stream freshness (cleared on stop/restart)
	lastConnsAt                    time.Time // tracks live /connections snapshot freshness (cleared on stop)
	historyAt                      time.Time     // timestamp of newest slot in up/down history rings
	histCarry                      time.Duration // signed fractional error carried across >=1.5s gaps
	pendingGapZeros                int           // trailing synthetic zero slots eligible for catch-up collapse
	histSeq                        uint64        // bumped whenever non-idle up/down history rings advance
	lastHistPad                    int           // last emitted missing-slot shift count for TrafficHistory cache invalidation
	// Post-idle split rates observed by /connections while /traffic was fresh at 0;
	// restored on the next positive /traffic tick or discarded on the next 0 tick.
	pendingProxyUp, pendingDirectUp     int64
	pendingProxyDown, pendingDirectDown int64
	pendingUpAt, pendingDownAt          time.Time
	zeroUpAt, zeroDownAt                time.Time

	// Every GET /rules takes the next rulesSeq; an answer to one numbered
	// rulesFloor or lower is dropped (refreshRules).
	rulesSeq, rulesFloor uint64

	// rulesVer counts every update to rules or their hit counts, for RulesSince.
	rulesVer uint64
	// rulesFullVer is the rulesVer at which the rule list structure last changed.
	rulesFullVer uint64
	rulesHits    []ruleHitEntry // ring of recent hit-count deltas

	rules        []model.Rule
	rulesAt      time.Time     // when rules were fetched (refreshed on demand, rules.go)
	rulesBusy    chan struct{} // an on-demand refresh runs; closed when it ends
	ruleIDs      ruleIDs       // where the custom rules are in the config the core runs (rulemap.go)
	custom       []model.CustomRule
	manualNodes  []model.ManualNode
	chains       []model.ProxyChain
	unreadable   model.Unreadable // but for Reason and Auth (vaultlock.go)
	chainWarns   []string         // which chains the last committed composition could not use (chains.go)
	chainHints   []string         // what it said of those it could
	provs        []model.RuleProvider
	provUpdating map[string]bool

	exits     map[string]model.ExitInfo // by node
	exitEntry map[string]string         // node → entry IP last analysed
	routes    []model.ExitRoute
	you       *model.EndpointInfo

	net     model.NetInfo
	sites   []model.SiteCheck
	leak    model.LeakResult // 泄漏检查 (leak.go)
	leakGen uint64           // of the leak check in progress; another number voids it
	// leakBasis is what the leak result was measured under (leak_path.go).
	leakBasis  leakBasis
	leakCancel context.CancelFunc // ends the requests of the leak check in progress
	probe      probeState         // 检测 page (probe.go)

	// effective DNS / sniffer sections (effective.go): what the current
	// subscription's config says after the overrides, refreshed with the
	// store caches; Lanflow's own settings take over at read time.
	effDNS model.EffectiveDNS
	effSnf model.EffectiveSniffer

	effKey [sha256.Size]byte // what effDNS / effSnf were parsed from (effective.go)

	geoInfo   model.GeoDataInfo // geo file times (geoinfo.go), re-read when geoInfoAt is stale
	geoInfoAt time.Time

	overrides   model.Overrides
	runtimeHash [32]byte
	// runtimeLayers are the hashes of layersOf in runtime.yaml; nil: as
	// runtimeInputs has them (keystart.go).
	runtimeLayers map[string]string
	hasRuntime    bool
	runtimeDNS    runtimeDNS // the dns keys of runtimeYAML, parsed once per commit (network.go)
	runtimeLines  []model.RuntimeLine
	groupIcons    map[string]string // proxy-group name → icon reference of the runtime config (icons.go)
	dialers       dialerMap         // the dialer-proxy settings of the runtime config (exits.go)
	icons         *iconCache        // decoded / downloaded icons (icons.go), allocated lazily
	procIcons     *procIconCache    // application icons by process path (procicon.go), allocated lazily

	coreBin          string // resolved binary ("" when missing)
	probePort        int
	awaited          string                       // the CoreError with which awaitHelperLocked waits; "" for no wait
	keyHeld          bool                         // the last start was held back for the keychain (keystart.go)
	leftoverUnread   bool                         // whether the system proxy a previous run set is still there could not be read yet (leftoverProxy)
	weSetProxy       bool                         // Lanflow pointed the system proxy at itself
	tunRunner        bool                         // the manager currently uses the helper runner
	oldHelperCore    bool                         // the core is of the helper that is being installed over (goesWithHelper)
	helperInstalled  bool                         // the user has just installed the helper: what follows is not counted as a restart of our own
	rootStoppedAt    time.Time                    // when a helper-run (root) core last went away; see portwait.go
	stray            *strayRun                    // a core of the previous run found at start (takeover.go)
	helperOK         bool                         // helper.Check passed at last check
	helperStale      bool                         // last Check: installed helper of another version/protocol
	helperWhy        string                       // what does not fit about the one that is helperStale
	helperTold       bool                         // that TUN is off for it is told (tellHelperStale)
	helperSlow       bool                         // last Check timed out: the helper may be there but slow to answer
	runningTUN       bool                         // the running config has TUN enabled
	coexist          atrust.Info                  // aTrust found beside Lanflow (coexist.go)
	tailscale        tailscale.Info               // Tailscale found beside Lanflow (tailscale.go)
	tsMisses         int                          // detections in a row that missed Tailscale while its layer is on
	tsNotified       bool                         // the 「检测到 Tailscale」 toast was shown in this run
	lastAutoStart    time.Time                    // updated on auto-restart; clearing resets crashAttempts (e2e compat)
	crashAttempts    int                          // consecutive crash recovery attempts in current window
	crashWindowStart time.Time                    // start of the current crash counting window
	crashGen         uint64                       // bumped on manual Start/Stop/Restart/Shutdown to cancel pending retries
	crashTimer       *time.Timer                  // pending exponential-backoff restart timer
	vpnRevoked       bool                         // the core is down because Android revoked its VPN, and nothing was asked of it since
	autoFail         map[string]autoUpdateFailure // subscription ID → failed auto updates (subs.go)
	autoHeld         map[string]time.Time         // … → the last one whose content waits for the keychain (subs.go)
	youDone          bool                         // You() fetched (or being fetched) for this start
	youBusy          bool                         // a fetchYou loop is running
	youGen           int                          // bumps to stop an older fetchYou loop
	hintDone         bool                         // the system-proxy hint bubble was dismissed or the proxy was turned on once (hintFile)
	hintSaving       bool                         // hintFile write in flight
	androidChannels  model.AndroidChannels        // notifications turned off in Android's settings (notifyset.go)
	androidBattery   model.AndroidBatteryStatus   // Android battery optimization and WakeLock state (android.go)
	appIcons         map[string][]byte            // cached Android app PNG icons (android.go)
}

var _ API = (*Service)(nil)

// NewService wires the real packages and returns a ready service. It does
// not start the core; that happens in the background (auto system proxy,
// or a current subscription exists) once the service is created.
func NewService(o Options) (*Service, error) {
	i18n.SetLang(startLanguage(o)) // what fails before the settings load is shown too
	for _, dir := range []string{o.DataDir, o.LogDir, o.CacheDir, filepath.Join(o.DataDir, "core")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf(i18n.T("无法创建数据目录 %s：%v"), dir, err)
		}
	}
	store, err := profile.Open(o.DataDir)
	if err != nil {
		return nil, fmt.Errorf(i18n.T("无法打开订阅存储：%v"), err)
	}
	addr := core.ControllerAddress()
	runner := core.NewExecRunner()
	var tun tunnel.Tunnel
	if onPhone() {
		tun = tunnel.Current()
		addr = phoneControllerAddress(tun)
		runner = phoneCore{tun}.runner()
	}
	ctrl := controller.New(func(ctx context.Context) (net.Conn, error) { return core.Dial(ctx, addr) })
	mgr := core.NewManager(core.Options{
		Runner: runner,
		Ready: func(ctx context.Context) error {
			_, err := ctrl.Version(ctx)
			return err
		},
	})
	workDir := filepath.Join(o.DataDir, "core")
	loc := locate.New(filepath.Join(o.CacheDir, "exits.json"),
		filepath.Join(workDir, "geoip.metadb"), filepath.Join(workDir, "GeoLite2-ASN.mmdb"))

	d := realDeps(ctrl, mgr, store, loc)
	if onPhone() {
		d = phoneDeps(d, tun)
	}
	s, err := newServiceWith(o, d)
	if err != nil {
		return nil, err
	}
	s.ctrlAddr = addr
	s.resumeNotices(o.Notices)
	s.run()
	return s, nil
}

// startLanguage is the language the settings on disk name, or that of a
// first run when there are none to read.
func startLanguage(o Options) string {
	var set struct{ Language string }
	data, err := os.ReadFile(filepath.Join(o.DataDir, settingsFile))
	if err != nil {
		return i18n.Normalize(o.Language)
	}
	if json.Unmarshal(data, &set) != nil || set.Language == "" {
		return defaultSettings().Language
	}
	return i18n.Normalize(set.Language)
}

// newServiceWith builds a service from explicit dependencies (tests pass
// fakes). It loads settings, resolves the core binary and detects a
// leftover system proxy, but starts no goroutines; see run.
func newServiceWith(o Options, d deps) (*Service, error) {
	if d.now == nil {
		d.now = time.Now
	}
	if d.dial == nil {
		d.dial = (&net.Dialer{}).DialContext
	}
	if d.freePort == nil {
		d.freePort = freeTCPPort
	}
	if d.portInUse == nil {
		d.portInUse = tcpPortInUse
	}
	if d.otherTUN == nil {
		d.otherTUN = func(context.Context) (string, bool) { return "", false }
	}
	if d.appDNS == nil {
		d.appDNS = lookupVia
	}
	if d.wifi == nil {
		d.wifi = func(context.Context) (string, error) { return "", nil }
	}
	if d.perms == nil {
		d.perms = perm.Items{}
	}
	if d.permOps == nil {
		d.permOps = map[PermissionOp]permOp{}
	}
	if d.permGiven == nil {
		d.permGiven = map[Permission]permAfter{}
	}
	if err := os.MkdirAll(o.DataDir, 0o700); err != nil {
		return nil, fmt.Errorf(i18n.T("无法创建数据目录：%v"), err)
	}
	// Without a prompt, and with an answer within seconds: without the key
	// everything else starts all the same (vaultlock.go).
	var secrets *localSecrets
	st, asks := Secrets.(SecretAsker)
	if asks = asks && d.perms[perm.Keychain] == nil; asks {
		secrets = newLocalSecrets(o.DataDir, st)
	}
	hasSealed := sealedOnDisk(o.DataDir, d.store, secrets)
	vault, vaultErr := loadOrCreateLocalVault(Secrets, hasSealed)
	if asks {
		d.perms = maps.Clone(d.perms)
		k := &keychainItem{st: st, hasSealed: hasSealed, vault: vault}
		if vaultErr != nil && keychainAtStart(vaultErr) == "" {
			k.lost = vaultErr
		}
		d.perms[perm.Keychain] = k
		secrets.k = k
	}
	var storeVaultErr error
	if vault != nil {
		if vs, ok := d.store.(interface{ SetVault(*profile.Vault) error }); ok {
			storeVaultErr = vs.SetVault(vault)
		}
	}
	_, statErr := os.Stat(filepath.Join(o.DataDir, settingsFile))
	set, sealedAuth, loadErr := readSettings(o.DataDir, vault)
	if os.IsNotExist(statErr) && o.Language != "" {
		set.Language = i18n.Normalize(o.Language)
	}
	i18n.SetLang(set.Language)
	if os.IsNotExist(statErr) && d.portInUse(set.MixedPort, set.AllowLAN) {
		// First run next to another proxy client that holds 7890: take the
		// next free port instead of silently sharing theirs.
		for p := set.MixedPort + 1; p < set.MixedPort+100; p++ {
			if !d.portInUse(p, set.AllowLAN) {
				set.MixedPort = p
				_ = saveSettingsWithVault(o.DataDir, set, vault)
				break
			}
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	nw := &watchState{}
	noteSelfChanges(&d, nw)
	s := &Service{
		nw:          nw,
		opt:         o,
		d:           d,
		workDir:     filepath.Join(o.DataDir, "core"),
		runtime:     filepath.Join(o.DataDir, "core", "runtime.yaml"),
		logFile:     filepath.Join(o.LogDir, "mihomo.log"),
		rootCtx:     ctx,
		rootCancel:  cancel,
		probeExitMu: newProbeGate(),
		em:          newEmitter(),
		geoUpd:      geoUpdateState{checkCh: make(chan struct{}, 1)},
		refreshWake: make(chan struct{}, 1),
		watchWake:   make(chan struct{}, 1),
	}
	s.addHelper()
	s.pauses = ipquality.NewPauses(func() time.Time { return s.d.now() })
	s.registry = ipregistry.New(ipregistry.Options{
		Dir:    filepath.Join(o.CacheDir, ipIntelDir),
		Now:    func() time.Time { return s.d.now() },
		Public: s.publicAddr,
	})
	s.lists = iplist.New(iplist.Options{Dir: filepath.Join(o.CacheDir, ipIntelDir), Now: func() time.Time { return s.d.now() }})
	s.vault.Store(vault)
	if asks {
		s.secrets, secrets.s = secrets, s
		s.d.permOps = maps.Clone(d.permOps)
		s.d.permOps[perm.MergeKeychain] = permOp{run: s.mergeKeychain,
			needed: func(context.Context) bool { return len(secrets.waiting()) > 0 },
			after:  func(context.Context) error { s.secretsCame(); return nil }}
	}
	if _, ok := d.perms[perm.Keychain].(*keychainItem); ok {
		if d.permGiven[perm.Keychain] == nil {
			s.d.permGiven = maps.Clone(d.permGiven)
			s.d.permGiven[perm.Keychain] = s.keychainGiven
		}
		if st := keychainAtStart(vaultErr); st != "" {
			// Known from the start, so that giving it is a change (permGiven).
			s.perms.states = map[Permission]permSeen{perm.Keychain: {state: st, missing: true}}
		}
	}
	s.lockedAuth = newLockedAuth(sealedAuth, set.Advanced.Authentication)
	var lockedParts profile.Locked
	if ls, ok := d.store.(lockedStore); ok {
		lockedParts = ls.Locked()
	}
	s.locked.Store(len(sealedAuth) > 0 || lockedParts != (profile.Locked{}) || len(secrets.unreadable(vault)) > 0)
	s.vaultErr = vaultErr
	s.initCertificate()
	nw.clock = func() time.Time { return s.d.now() }
	s.alog, _ = applog.Open(o.LogDir) // a failure keeps the log in memory only
	s.alog.OnWrite(func() { s.em.emit(TopicLogs) })
	s.alog.Infof("Lanflow starting (%s/%s), data %s", runtime.GOOS, runtime.GOARCH, o.DataDir)
	s.openMessages()
	if vaultErr != nil {
		s.alog.Warnf("local vault: unavailable (%v); continuing without local encryption", vaultErr)
	}
	if storeVaultErr != nil {
		s.alog.Errorf("local vault: unlock profile store: %v", storeVaultErr)
	}
	s.state = state{
		settings:     set,
		testing:      map[string]bool{},
		subsUpdating: map[string]bool{},
		provUpdating: map[string]bool{},
		exits:        map[string]model.ExitInfo{},
		exitEntry:    map[string]string{},
		logs:         newRing[model.LogEntry](logRing),
		closed:       newRing[model.Connection](closedRing),
		connVer:      newConnVersions(),
		overrides:    model.Overrides{PerSub: map[string]string{}},
	}
	s.state.st = model.Status{Core: model.CoreStopped, Mode: set.Mode, MixedPort: set.MixedPort, AllowLAN: set.AllowLAN}
	s.started = d.now()
	s.state.rootStoppedAt = readRootStopped(o.DataDir, s.started)
	s.openErrorLog()
	if loadErr != nil {
		s.settingsUnread = len(sealedAuth) == 0
		if s.settingsUnread { // else Unreadable says it
			s.Raise(NewNotice(EvSettingsFile, i18n.T("设置文件读不了"), i18n.T("已使用默认设置。")).Because(loadErr))
		}
		s.alog.Errorf("settings file: %v", loadErr)
	}
	if port, err := d.freePort(); err == nil {
		s.state.probePort = port
	}
	if _, err := os.Stat(s.hintPath()); err == nil {
		s.state.hintDone = true
	}
	s.readAsked()
	s.readWiFiSeen()
	s.d.permGiven[perm.Location] = s.wifiGiven
	if d.perms[perm.SyncFolder] == nil {
		d.perms[perm.SyncFolder] = syncFolderItem{s} // syncdenied.go
	}
	s.migrateLegacyCore()
	s.resolveBinaryLocked()
	v := s.readStore()
	s.applyStoreLocked(v)
	s.state.effDNS, s.state.effSnf = s.subscriptionSections(v)
	// A previous run that died: when its core still runs, bootstrap takes
	// it over (takeover.go) and the system proxy and DNS stay as they
	// are; otherwise the leftover system proxy is offered for recovery and
	// the system DNS put back.
	// Decryption processes of a run that did not exit cleanly: nothing
	// adopts them, end them (leftover.go).
	stopAgentLeftovers(o.DataDir, s.alog.Warnf)
	if !s.findStray() {
		s.detectRecovery()
		s.releaseDNS() // a previous run that died with TUN on; set again if TUN starts
	}
	s.stats = newStatsStore(filepath.Join(o.DataDir, "stats"), d.now, s.statsCountry)
	s.stats.logf = s.alog.Errorf
	if err := s.stats.load(); err != nil {
		s.alog.Errorf("traffic statistics: %v", err)
	}
	s.startBundledGeoCopy()
	s.sealAtStart()
	s.keyEntered() // by an earlier run
	return s, nil
}

// startBundledGeoCopy copies bundled geo databases asynchronously so cold
// start is not blocked on disk I/O. prepare() and startLocked() wait on
// s.geoReady before invoking the core.
func (s *Service) startBundledGeoCopy() {
	geoSrc := filepath.Join(s.opt.ResourceDir, "geo")
	if _, err := os.Stat(geoSrc); err != nil {
		ch := make(chan struct{})
		close(ch)
		s.geoReady = ch
		return
	}
	ch := make(chan struct{})
	s.geoReady = ch
	if !s.enterBackground() {
		close(ch)
		return
	}
	go func() {
		defer s.wg.Done()
		defer s.elog.CatchPanic("background")
		defer close(ch)
		_ = os.MkdirAll(s.workDir, 0o700)
		copyBundledGeo(geoSrc, s.workDir)
		s.mu.Lock()
		s.state.geoInfoAt = time.Time{}
		s.mu.Unlock()
	}()
}

// waitGeoReady waits for bundled geo copy to finish (or service shutdown).
func (s *Service) waitGeoReady() error { return s.waitGeoReadyCtx(s.rootCtx) }

// waitGeoReadyCtx is waitGeoReady for a start that can be cancelled.
func (s *Service) waitGeoReadyCtx(ctx context.Context) error {
	if s.startCancelled(ctx) {
		return errStartCancelled
	}
	ch := s.geoReady
	if ch == nil {
		return nil
	}
	select {
	case <-ch:
		return nil
	case <-ctx.Done():
		if s.startCancelled(ctx) {
			return errStartCancelled
		}
		return errors.New(i18n.T("Lanflow 正在退出，内核不再启动。"))
	}
}

// initHelperProbeDone ensures helperProbeDone exists and returns it.
func (s *Service) initHelperProbeDone() chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.helperProbeDone == nil {
		s.helperProbeDone = make(chan struct{})
	}
	return s.helperProbeDone
}

// waitHelperProbe waits for bootstrap's helper probe to finish when one was started.
func (s *Service) waitHelperProbe() {
	s.mu.Lock()
	done := s.helperProbeDone
	s.mu.Unlock()
	if done == nil {
		return
	}
	select {
	case <-done:
	case <-s.rootCtx.Done():
	}
}

// run starts the background work: crash watcher, subscription scheduler,
// sleep/network watcher, one-off startup tasks and the automatic core start.
func (s *Service) run() {
	s.autoDelay.enabled.Store(true)
	s.initHelperProbeDone()
	s.goBackground(s.watchCrashes)
	s.goBackground(s.autoUpdateLoop)
	s.goBackground(s.watchSystem)
	s.goBackground(s.configSyncLoop)
	if s.d.vpnDetect != nil {
		s.goBackground(s.watchCoexist)
	}
	if s.d.tsDetect != nil {
		s.goBackground(s.watchTailscale)
	}
	s.goBackground(s.bootstrap)
	s.goBackground(s.recheckSkipped)
	s.goBackground(func() { s.lookAtPermission(perm.Notifications) }) // NotificationPermission
	if !onAndroid() {
		s.goBackground(s.coreUpdateLoop)
		s.goBackground(s.captureLoop)
	}
	s.goBackground(s.geoAutoUpdateLoop)
	s.goBackground(func() { s.stats.loop(s.rootCtx) })
	s.tellVPNNotices()
	if s.d.android != nil {
		s.goBackground(s.lookAtChannels)
		s.goBackground(s.refreshAndroidBattery)
		s.goBackground(s.watchAndroidCommands)
		s.pushAndroidExternalState()
	}
}

func (s *Service) goBackground(fn func()) {
	if !s.enterBackground() {
		return
	}
	go func() {
		defer s.wg.Done()
		defer s.elog.CatchPanic("background")
		fn()
	}()
}

// enterBackground adds one to wg unless Shutdown is waiting for it; the
// caller must call wg.Done when it returns true.
func (s *Service) enterBackground() bool {
	s.bgMu.Lock()
	defer s.bgMu.Unlock()
	if s.closing {
		return false
	}
	s.wg.Add(1)
	return true
}

// afterFunc is time.AfterFunc whose callback is tracked by wg (Shutdown
// waits for a callback that already started) and skipped once the service
// is shutting down.
func (s *Service) afterFunc(d time.Duration, fn func()) *time.Timer {
	return time.AfterFunc(d, func() {
		if s.rootCtx.Err() != nil || !s.enterBackground() {
			return
		}
		defer s.wg.Done()
		fn()
	})
}

// bootstrap runs once after creation: core version, helper availability,
// network info, then starts the core when appropriate.
func (s *Service) bootstrap() {
	s.wish.Store(wishNone) // what the user asks from here on counts (adoptVPN)
	helperDone := s.initHelperProbeDone()
	s.mu.Lock()
	bin := s.state.coreBin
	set := s.state.settings
	strayTUN := s.state.stray != nil && s.state.stray.tun
	s.mu.Unlock()

	// Run independent startup probes concurrently to minimize cold-start latency.
	var probeWG sync.WaitGroup
	if bin != "" {
		probeWG.Add(1)
		go func() {
			defer probeWG.Done()
			ctx, cancel := s.svcCtx(10 * time.Second)
			v, err := s.d.core.Version(ctx, bin)
			cancel()
			if err == nil {
				s.mu.Lock()
				if s.state.st.CoreVersion == "" {
					s.state.st.CoreVersion = v
				}
				s.mu.Unlock()
				s.em.emit(TopicStatus)
			}
		}()
	}
	if set.TUN || strayTUN {
		probeWG.Add(1)
		go func() {
			defer probeWG.Done()
			defer s.helperProbeCloseOnce.Do(func() { close(helperDone) })
			s.learnBundledHelper()
			s.refreshHelperAtStart()
		}()
	} else {
		// Non-TUN cold start: probe the privileged helper in the background so
		// core startup is not delayed by a slow or absent helper.
		if s.enterBackground() {
			go func() {
				defer s.wg.Done()
				defer s.elog.CatchPanic("background")
				defer s.helperProbeCloseOnce.Do(func() { close(helperDone) })
				s.learnBundledHelper()
				s.refreshHelperAtStart()
			}()
		} else {
			s.helperProbeCloseOnce.Do(func() { close(helperDone) })
		}
	}
	probed := make(chan struct{})
	s.goBackground(func() {
		s.learnBundledVersion()
		<-probed // the version of the core in use
		s.settleWaitingCore()
	})
	probeWG.Wait()
	close(probed)

	if s.takeOver() {
		s.goBackground(func() { _ = s.RefreshNetwork() })
		s.scheduleAutoDelayCheck("foreground")
		return // the previous run's core carries on, or was restarted as it ran
	}
	s.mu.Lock()
	pending := s.state.st.PendingRecovery
	s.mu.Unlock()
	s.goBackground(func() { _ = s.RefreshNetwork() })

	if s.rootCtx.Err() != nil || pending {
		return // the recovery answer decides whether to start
	}
	if !s.mayStartItself(startFirst) {
		if !onPhone() {
			return // it waits for the keychain, and the card says so
		}
		s.RecheckPermissions() // the connection card says whether the system will ask
		s.adoptVPN()
		return
	}
	hasConfig := s.hasConfig()
	switch {
	case set.AutoSystemProxy && hasConfig:
		_ = s.setSystemProxy(true, false)
	case hasConfig:
		_ = s.ensureStarted()
	}
}

// helperStartTries is how often startup asks a helper that times out
// before TUN counts as unavailable (a loaded machine answered a ping in
// over a second, and TUN then stayed off until the next restart).
const helperStartTries = 3

// refreshHelperAtStart is refreshHelper, retried while the helper times
// out rather than being absent.
func (s *Service) refreshHelperAtStart() {
	for i := 0; i < helperStartTries; i++ {
		if s.refreshHelper() {
			return
		}
		s.mu.Lock()
		slow := s.state.helperSlow
		s.mu.Unlock()
		if !slow || i == helperStartTries-1 {
			return
		}
		select {
		case <-s.rootCtx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}

// isSlow reports whether err, of a check of the helper, is that it did not
// answer in time.
func isSlow(err error) bool { return errors.Is(err, context.DeadlineExceeded) || isTimeout(err) }

// isTimeout reports whether err is a network timeout.
func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// refreshHelper re-checks whether the privileged helper is installed, of
// this app's version and with the core in use. A helper left over from
// another release, or from before the core was updated, counts as not
// installed (TUN needs a reinstall, tellHelperStale).
func (s *Service) refreshHelper() bool {
	s.mu.Lock()
	bin := s.state.coreBin
	s.mu.Unlock()
	return s.refreshHelperFor(bin)
}

// refreshHelperFor is refreshHelper with bin as the core in use.
func (s *Service) refreshHelperFor(bin string) bool {
	s.learnBundledHelper()
	s.mu.Lock()
	// A core that the helper runs goes on: what replaced its file matters at
	// the next start, which checks it.
	runs := s.helperCoreUpLocked()
	s.mu.Unlock()
	ctx, cancel := s.svcCtx(5 * time.Second)
	err := s.d.helper.Check(ctx)
	if err == nil && bin != "" && !runs {
		err = s.d.helper.CheckCore(ctx, bin)
	}
	cancel()
	return s.noteHelper(err)
}

// helperTakes asks the helper anew whether it starts bin. It would not after an
// update of the app replaced the core, nor once it is removed: the start then
// goes on without TUN. A slow one counts as before: the start waits for it.
func (s *Service) helperTakes(ctx context.Context, bin string) bool {
	cctx, cancel := s.ctrlCtx(ctx, 5*time.Second)
	defer cancel()
	err := s.d.helper.Check(cctx)
	if err == nil {
		err = s.d.helper.CheckCore(cctx, bin)
	}
	if ctx.Err() != nil || isSlow(err) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.state.helperSlow = s.state.helperSlow || ctx.Err() == nil
		return s.state.helperOK
	}
	return s.noteHelper(err)
}

// noteHelper records the outcome of a check of the helper.
func (s *Service) noteHelper(err error) bool {
	ok := err == nil
	stale := errors.Is(err, helper.ErrVersionMismatch) || errors.Is(err, helper.ErrProtocolMismatch) || errors.Is(err, helper.ErrCoreMismatch)
	s.mu.Lock()
	changed := s.state.helperOK != ok || s.state.helperStale != stale
	s.state.helperOK = ok
	s.state.helperStale = stale
	s.state.helperSlow = isSlow(err)
	s.state.st.TUNAvailable = ok
	s.state.st.HelperReinstall = stale
	if stale {
		s.state.helperWhy = helperStaleText(err)
	}
	s.mu.Unlock()
	s.tellHelperStale()
	if ok {
		s.Settle(UntilHelperFits)
	}
	if ok || stale {
		s.Settle(UntilHelperAnswers)
	}
	if changed {
		s.em.emit(TopicStatus)
		s.lookHeldAgain()
	}
	return ok
}

// tellHelperStale tells the user, once, that TUN is set to be on and is not,
// until the helper is installed anew. With TUN off nothing is missing: it is
// installed along with turning TUN on. Nor is it while TUN goes on with the
// helper of before an update (takeover.go).
func (s *Service) tellHelperStale() {
	s.mu.Lock()
	up := s.state.runningTUN && s.state.st.Core == model.CoreRunning || s.state.stray != nil && s.state.stray.tun
	missing := s.state.helperStale && s.state.settings.TUN && !up
	tell := missing && !s.state.helperTold
	s.state.helperTold = missing
	why := s.state.helperWhy
	s.mu.Unlock()
	if tell {
		n := NewNotice(EvHelperReinstall, i18n.T("TUN 模式未开启"), i18n.T("Lanflow 或内核更换版本后，要重装组件才能用 TUN 模式。需要管理员密码。"))
		n.Raw = why
		s.Raise(n)
	}
}

// helperCoreUpLocked reports whether the helper runs the core, or one of
// before that is about to be taken over; mu must be held.
func (s *Service) helperCoreUpLocked() bool {
	return s.state.tunRunner && s.state.st.Core == model.CoreRunning || s.state.stray != nil && s.state.stray.tun
}

// helperStaleText explains why the helper needs a reinstall.
func helperStaleText(err error) string {
	if errors.Is(err, helper.ErrCoreMismatch) {
		return i18n.T("Mihomo 内核已更新，权限组件登记的还是旧内核，TUN 模式暂不可用。")
	}
	var ve *helper.VersionError
	if errors.As(err, &ve) {
		return i18n.Tf("已安装的权限组件（%s）与 Lanflow 自带的版本（%s）不一致，TUN 模式暂不可用。", ve.Installed, ve.Bundled)
	}
	return i18n.T("已安装的权限组件与这个版本的 Lanflow 不兼容，TUN 模式暂不可用。")
}

// learnBundledHelper tells the helper package which helper version this
// app ships, so Check can spot a helper left over from another release.
// A build without a bundled helper (go run, tests) skips it.
func (s *Service) learnBundledHelper() {
	s.helperBundledOnce.Do(func() {
		bin := s.opt.helperBinary()
		if _, err := os.Stat(bin); err != nil {
			return
		}
		ctx, cancel := s.svcCtx(10 * time.Second)
		defer cancel()
		if err := s.d.helper.SetBundled(ctx, bin); err != nil {
			s.alog.Warnf("read bundled helper version: %v", err)
		}
	})
}

// resolveBinaryLocked finds the core binary and updates Status; call with mu held or before run.
func (s *Service) resolveBinaryLocked() {
	bin, err := s.d.core.FindBinary(s.state.settings.CorePath)
	if err != nil {
		s.state.coreBin = ""
		if s.state.st.Core == model.CoreStopped || s.state.st.Core == model.CoreMissing {
			s.state.st.Core = model.CoreMissing
			s.state.st.CoreError = coreMissingText(s.state.settings.CorePath, err)
		}
		return
	}
	s.state.coreBin = bin
	if s.state.st.Core == model.CoreMissing {
		s.state.st.Core = model.CoreStopped
		s.state.st.CoreError = ""
	}
}

func coreMissingText(custom string, err error) string {
	if custom != "" {
		return fmt.Sprintf(i18n.T("未找到 Mihomo 内核：%s 不存在或不可执行。请在设置 › 内核中重新选择内核文件。"), custom)
	}
	return i18n.T("未找到 Mihomo 内核。请在设置 › 内核中选择内核文件，或重新安装 Lanflow。")
}

// storeView is what the service caches from the store, read in one go
// without mu (the store has its own lock and may wait for a disk write).
type storeView struct {
	subs        []model.Subscription
	cur         model.Subscription
	hasCur      bool
	ovs         []model.Override
	custom      []model.CustomRule
	manualNodes []model.ManualNode
	chains      []model.ProxyChain
	unreadable  model.Unreadable // but for Reason and Auth
}

// readStore reads the store's lists; call without mu.
func (s *Service) readStore() storeView {
	v := storeView{
		subs:        s.d.store.List(),
		ovs:         s.d.store.Overrides(),
		custom:      s.d.store.CustomRules(),
		manualNodes: s.d.store.ManualNodes(),
		chains:      s.d.store.ProxyChains(),
	}
	v.cur, v.hasCur = s.d.store.Current()
	v.unreadable = s.unreadableIn(v)
	return v
}

// applyStoreLocked refreshes the cached subscription list, overrides,
// custom rules and manual nodes from v; call with mu held or before run.
func (s *Service) applyStoreLocked(v storeView) {
	subs, cur, hasCur := v.subs, v.cur, v.hasCur
	for i := range subs {
		subs[i].Current = hasCur && subs[i].ID == cur.ID
		subs[i].Updating = s.state.subsUpdating[subs[i].ID]
		subs[i].NeedsURL = subs[i].Source == urlSubscriptionK && subs[i].URL == ""
		subs[i].LinkLocked = slices.ContainsFunc(v.unreadable.Links, func(it model.UnreadableItem) bool { return it.ID == subs[i].ID })
	}
	s.state.unreadable = v.unreadable
	s.state.subs = subs
	s.state.st.HasSubscriptions = len(subs) > 0 || len(v.manualNodes) > 0
	s.state.st.CurrentSubscription = ""
	if hasCur {
		s.state.st.CurrentSubscription = cur.ID
	}
	s.state.overrides = overridesSnapshot(v.ovs, subs)
	s.state.custom = v.custom
	s.state.manualNodes = v.manualNodes
	s.state.chains = v.chains
}

// refreshStore reloads the store caches and emits. The store and the
// effective dns / sniffer sections (effective.go, cached by content) are
// read first, outside mu; only the assignment happens under it. Calls take
// turns, so that one that read the store earlier does not write its old lists
// over a later one's. Call without mu.
func (s *Service) refreshStore(topics ...Topic) {
	s.refreshMu.Lock()
	v := s.readStore()
	dns, snf := s.subscriptionSections(v)
	s.mu.Lock()
	s.applyStoreLocked(v)
	s.state.effDNS, s.state.effSnf = dns, snf
	s.mu.Unlock()
	s.refreshMu.Unlock() // what follows may refresh again
	s.em.emit(append(topics, TopicStatus)...)
	s.lookHeldAgain()
	s.keyEntered()
}

// detectRecovery checks whether a previous run left the system proxy
// pointing at Lanflow (marker present, proxy at 127.0.0.1:<our port>) and
// queues the "recovery" notice; it reports whether it did. Call without mu.
func (s *Service) detectRecovery() bool {
	port, left, err := s.leftoverProxy()
	if err != nil {
		s.alog.Warnf("read the system proxy, which the previous run may have left on: %v; trying again", err)
	}
	if !left || s.d.mgr.Running() {
		return false
	}
	if _, asked := s.standing(EvRecovery); asked {
		return true
	}
	m, _ := s.readMarker()
	s.mu.Lock()
	s.state.st.PendingRecovery = true
	s.mu.Unlock()
	n := NewNotice(EvRecovery, i18n.T("上次的系统代理没有关闭"), i18n.T("可能打不开网页。"))
	n.Raw = i18n.Tf("系统代理仍指向 127.0.0.1:%d。可以恢复为关闭，或保持开启并启动内核。", port)
	if m.PAC != "" {
		n.Raw = i18n.T("系统代理仍使用 Lanflow 的 PAC 文件。可以恢复为关闭，或保持开启并启动内核。")
	}
	s.Raise(n)
	return true
}

// proxyLook is what the system proxy is now, seen from Lanflow.
type proxyLook struct {
	marker proxyMarker
	marked bool // there is a marker
	port   int  // the one Lanflow pointed the proxy at
	cur    sysproxy.State
	ours   bool // it points at Lanflow
}

// lookAtProxy reads the system proxy. With an error nothing is known of it.
// Call without mu.
func (s *Service) lookAtProxy() (l proxyLook, err error) {
	l.marker, l.marked = s.readMarker()
	if l.port = l.marker.Port; l.port == 0 {
		s.mu.Lock()
		l.port = s.state.settings.MixedPort
		s.mu.Unlock()
	}
	if l.cur, err = s.d.sys.Get(); err != nil {
		return l, err
	}
	l.ours = proxyIsOurs(l.cur, l.marker, l.port) || !l.marked && isLanflowProxy(l.cur, l.port)
	return l, nil
}

// leftoverProxy reports whether the system proxy still points at Lanflow
// as a previous run set it (the marker), with the port; a stale marker is
// removed. When the system proxy cannot be read, the marker stays, with the
// settings it keeps, and recheckStuckProxy looks again. Call without mu.
func (s *Service) leftoverProxy() (port int, left bool, err error) {
	if !s.markerExists() {
		return 0, false, nil
	}
	l, err := s.lookAtProxy()
	s.mu.Lock()
	s.state.leftoverUnread = err != nil
	s.mu.Unlock()
	switch {
	case err != nil:
		return 0, false, err
	case !l.ours: // something else changed the proxy since; our marker is stale
		s.abandonProxy(l.marker, l.port)
		s.Settle(UntilProxyFree)
		return 0, false, nil
	}
	return l.port, true, nil
}

// leftoverUnknown reports whether a previous run may have left the system
// proxy on, which could not be read then and cannot now.
func (s *Service) leftoverUnknown() bool {
	s.mu.Lock()
	unread := s.state.leftoverUnread
	s.mu.Unlock()
	if !unread {
		return false
	}
	_, _, err := s.leftoverProxy()
	return err != nil
}

func isLoopback(host string) bool {
	return host == "127.0.0.1" || host == "localhost" || host == "::1" || host == "[::1]"
}

// copyBundledGeo copies the bundled geodata files into the work dir when
// they are missing or cannot be used, under the names the core knows, so the
// first start needs no download.
func copyBundledGeo(src, dst string) {
	entries, err := os.ReadDir(src)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		target := filepath.Join(dst, coreGeoName(e.Name()))
		if usableGeo(target) {
			continue
		}
		// Earlier versions copied the ASN database under the bundle's name.
		if old := filepath.Join(dst, e.Name()); old != target && usableGeo(old) && os.Rename(old, target) == nil {
			continue
		}
		in, err := os.Open(filepath.Join(src, e.Name()))
		if err != nil {
			continue
		}
		out, err := os.OpenFile(target+".tmp", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			in.Close()
			continue
		}
		_, cerr := io.Copy(out, in)
		in.Close()
		if err := out.Close(); cerr == nil {
			cerr = err
		}
		if cerr != nil {
			os.Remove(target + ".tmp")
			continue
		}
		// Keep the bundle's time, so GeoDataInfo can tell the shipped copy
		// from a download (and show when it was built, not when it was copied).
		if fi, err := e.Info(); err == nil {
			_ = os.Chtimes(target+".tmp", fi.ModTime(), fi.ModTime())
		}
		_ = os.Rename(target+".tmp", target)
	}
}

// ---- reads ----

func visibleGroupCount(groups []model.ProxyGroup) int {
	n := 0
	for _, g := range groups {
		if !g.Hidden && g.Name != "GLOBAL" {
			n++
		}
	}
	return n
}

func (s *Service) Status() model.Status {
	st := s.status()
	st.NeedsKeychain = s.waitsForKey()
	return st
}

func (s *Service) status() model.Status {
	s.mu.RLock()
	needHintSave := s.state.st.SystemProxy && !s.state.hintDone
	if !needHintSave {
		st := s.state.st
		st.ShowProxyHint = st.Core == model.CoreRunning && !st.SystemProxy && !s.state.hintDone
		st.GroupCount = visibleGroupCount(s.state.proxies.Groups)
		st.RuleCount = len(s.state.rules)
		st.OverrideCount = len(s.state.overrides.List)
		st.AuthLocked = len(s.lockedAuth.kept(s.state.settings.Advanced.Authentication)) > 0
		s.mu.RUnlock()
		st.AppPID, st.AppMemory = os.Getpid(), s.appMemory()
		return st
	}
	s.mu.RUnlock()

	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.state.st
	// The first-run bubble (docs/design.md §8.1): shown from the first
	// successful start until the user turns the system proxy on or
	// dismisses it. Turning the proxy on settles it for good.
	if st.SystemProxy && !s.state.hintDone {
		s.state.hintDone = true
		if !s.state.hintSaving {
			s.state.hintSaving = true
			s.goBackground(s.saveHintDone)
		}
	}
	st.ShowProxyHint = st.Core == model.CoreRunning && !st.SystemProxy && !s.state.hintDone
	st.GroupCount = visibleGroupCount(s.state.proxies.Groups)
	st.RuleCount = len(s.state.rules)
	st.OverrideCount = len(s.state.overrides.List)
	st.AppPID, st.AppMemory = os.Getpid(), s.appMemory()
	st.AuthLocked = len(s.lockedAuth.kept(s.state.settings.Advanced.Authentication)) > 0
	return st
}

// appMemoryTTL bounds how often the process's memory is read: Status is
// asked for on every frame.
const appMemoryTTL = time.Second

// appMemory is the memory of this process.
func (s *Service) appMemory() int64 {
	now := time.Now().UnixNano()
	if at := s.appMemAt.Load(); at == 0 || now-at >= int64(appMemoryTTL) {
		s.appMem.Store(procmem.Self())
		s.appMemAt.Store(now)
	}
	return s.appMem.Load()
}

// hintFile exists once the system-proxy hint bubble has served its purpose.
const hintFile = "sysproxy-hint-done"

func (s *Service) hintPath() string { return filepath.Join(s.opt.DataDir, hintFile) }

func (s *Service) saveHintDone() {
	_ = writeFileAtomic(s.hintPath(), []byte("1\n"), 0o600)
	s.mu.Lock()
	s.state.hintSaving = false
	s.mu.Unlock()
}

// DismissProxyHint hides the first-run bubble next to the system proxy
// switch, now and in later runs.
func (s *Service) DismissProxyHint() error {
	s.mu.Lock()
	s.state.hintDone = true
	s.mu.Unlock()
	s.em.emit(TopicStatus)
	if err := writeFileAtomic(s.hintPath(), []byte("1\n"), 0o600); err != nil {
		return fmt.Errorf(i18n.T("记录提示状态失败：%v"), err)
	}
	return nil
}

func (s *Service) TrafficHistory() (up, down []int64) {
	var now time.Time
	if s.d.now != nil {
		now = s.d.now()
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.copyExpiredHistoryLocked(now)
}

func (s *Service) Proxies() model.ProxySnapshot {
	measured := s.d.loc.Countries() // outside mu: the first call reads a file
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := copySnapshot(s.state.proxies)
	for n, info := range s.state.exits { // what the exit map shows goes first
		if cc := measuredCountry(info); cc != "" {
			measured[n] = cc
		}
	}
	for n, cc := range measured {
		if p, ok := out.Proxies[n]; ok {
			p.ExitCountry = cc
			out.Proxies[n] = p
		}
	}
	for i := range out.Groups {
		out.Groups[i].Icon = s.state.groupIcons[out.Groups[i].Name] // icons.go
	}
	hideCaptureProxies(&out) // capture.go
	if t := s.state.delayTests; t != nil {
		out.TestDone, out.TestTotal = t.done, t.total
	}
	out.ProvidersRead = s.state.pprovsOK
	return out
}

func copySnapshot(p model.ProxySnapshot) model.ProxySnapshot {
	out := model.ProxySnapshot{MainGroup: p.MainGroup, Proxies: make(map[string]model.Proxy, len(p.Proxies))}
	out.Groups = make([]model.ProxyGroup, len(p.Groups))
	for i, g := range p.Groups {
		g.All = append([]string(nil), g.All...)
		out.Groups[i] = g
	}
	for k, v := range p.Proxies {
		if len(v.DelayHistory) > 0 {
			v.DelayHistory = append([]int(nil), v.DelayHistory...)
		}
		out.Proxies[k] = v
	}
	return out
}

func (s *Service) Subscriptions() []model.Subscription {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := append([]model.Subscription(nil), s.state.subs...)
	for i := range out {
		out[i].Updating = s.state.subsUpdating[out[i].ID]
	}
	return out
}

func (s *Service) Connections() []model.Connection {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return copyConns(s.state.conns)
}

func (s *Service) ClosedConnections() []model.Connection {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return copyConns(s.state.closed.NewestFirst())
}

func copyConns(in []model.Connection) []model.Connection {
	out := make([]model.Connection, len(in))
	for i, c := range in {
		c.Chains = append([]string(nil), c.Chains...)
		out[i] = c
	}
	return out
}

// ConnectionsSince implements API.ConnectionsSince.
func (s *Service) ConnectionsSince(since uint64) model.ConnDelta {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return connDelta(s.state.connVer, s.state.conns, since)
}

// ClosedConnectionsSince implements API.ClosedConnectionsSince.
func (s *Service) ClosedConnectionsSince(since uint64, limit int) model.ConnPage {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p := s.state.closed.Since(since, limit)
	return model.ConnPage{Items: copyConns(p.Items), Cursor: p.Cursor, Reset: p.Reset, More: p.More}
}

// LogsSince implements API.LogsSince.
func (s *Service) LogsSince(since uint64, limit int) model.LogPage {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p := s.state.logs.Since(since, limit)
	return model.LogPage{Entries: p.Items, Cursor: p.Cursor, Reset: p.Reset, More: p.More}
}

// setConnsLocked replaces the active connections and records what changed
// for ConnectionsSince.
func (s *Service) setConnsLocked(c []model.Connection) {
	if c == nil { // the core stopped: its counts start over
		s.state.innerUp, s.state.innerDown, s.state.innerClosedUp, s.state.innerClosedDown = 0, 0, 0, 0
	}
	s.state.conns = c
	if s.state.connVer == nil {
		s.state.connVer = newConnVersions()
	}
	s.state.connVer.Update(c)
}

func (s *Service) Logs() []model.LogEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state.logs.OldestFirst()
}

func (s *Service) Rules() []model.Rule {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refreshRulesIfStaleLocked() // the fresh list arrives with TopicRules / TopicRuleHits
	return append([]model.Rule(nil), s.state.rules...)
}

func (s *Service) CustomRules() []model.CustomRule {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]model.CustomRule(nil), s.state.custom...)
}

func (s *Service) RuleProviders() []model.RuleProvider {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := append([]model.RuleProvider(nil), s.state.provs...)
	for i := range out {
		out[i].Updating = s.state.provUpdating[out[i].Name]
	}
	return out
}

func (s *Service) ExitRoutes() []model.ExitRoute {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]model.ExitRoute(nil), s.state.routes...)
}

func (s *Service) You() *model.EndpointInfo {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.state.you == nil {
		return nil
	}
	y := *s.state.you
	return &y
}

func (s *Service) NetInfo() model.NetInfo {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n := s.state.net
	n.DNS = append([]string(nil), n.DNS...)
	return n
}

func (s *Service) Sites() []model.SiteCheck {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]model.SiteCheck(nil), s.state.sites...)
}

func (s *Service) Settings() model.Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return copySettings(s.state.settings)
}

func copySettings(in model.Settings) model.Settings {
	out := in
	out.Bypass = append([]string(nil), in.Bypass...)
	out.Sites = append([]model.Site(nil), in.Sites...)
	out.DNS.Nameserver = append([]string(nil), in.DNS.Nameserver...)
	out.DNS.ProxyServerNameserver = append([]string(nil), in.DNS.ProxyServerNameserver...)
	out.DNS.DirectNameserver = append([]string(nil), in.DNS.DirectNameserver...)
	out.DNS.Policy = append([]model.KV(nil), in.DNS.Policy...)
	out.DNS.FakeIPFilter = append([]string(nil), in.DNS.FakeIPFilter...)
	out.DNS.Hosts = append([]model.KV(nil), in.DNS.Hosts...)
	out.Sniffer.ForceDomain = append([]string(nil), in.Sniffer.ForceDomain...)
	out.Sniffer.SkipDomain = append([]string(nil), in.Sniffer.SkipDomain...)
	out.Sniffer.SkipDstAddress = append([]string(nil), in.Sniffer.SkipDstAddress...)
	out.ATrust = in.ATrust.Clone()
	out.Tailscale = in.Tailscale.Clone()
	out.Advanced = in.Advanced.Clone()
	out.UI = copyUIState(in.UI)
	out.ConnHiddenColumns = append([]string(nil), in.ConnHiddenColumns...)
	out.Shortcuts = append([]model.Shortcut(nil), in.Shortcuts...)
	out.SSIDRules = append([]model.SSIDRule(nil), in.SSIDRules...)
	out.AgentGrants = append([]model.AgentGrant(nil), in.AgentGrants...)
	out.Android = in.Android.Clone()
	return out
}

func (s *Service) Overrides() model.Overrides {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := model.Overrides{Global: s.state.overrides.Global, PerSub: make(map[string]string, len(s.state.overrides.PerSub)),
		List: append([]model.Override(nil), s.state.overrides.List...)}
	for k, v := range s.state.overrides.PerSub {
		out.PerSub[k] = v
	}
	return out
}

func (s *Service) ConfigDir() string { return s.opt.DataDir }
func (s *Service) LogDir() string    { return s.opt.LogDir }

func (s *Service) OnChange(fn func(Topic)) (off func()) { return s.em.add(fn) }

// Shutdown restores the system proxy if Lanflow set it, stops the core and
// every background goroutine. Safe to call more than once.
func (s *Service) Shutdown() {
	s.shutdown.Do(func() {
		s.rootCancel()
		s.mu.Lock()
		s.resetCrashRecoveryLocked()
		s.mu.Unlock()
		s.probeMu.Lock()
		if s.probeTimer != nil {
			s.probeTimer.Stop()
		}
		s.probeMu.Unlock()
		s.recheckMu.Lock()
		if s.recheckTimer != nil {
			s.recheckTimer.Stop()
		}
		s.recheckMu.Unlock()

		// In order: no new work (rootCancel above), the system proxy and
		// DNS put back, the decryption process, then the core, and the
		// core's port checked released (docs/service-split.md S3).
		s.opMu.Lock()
		s.stopStreams()
		s.mu.Lock()
		ours := s.state.weSetProxy
		hadCore := s.state.st.Core == model.CoreRunning || s.state.st.Core == model.CoreStarting
		port, lan := s.state.st.MixedPort, s.state.st.AllowLAN
		s.mu.Unlock()
		if ours || !s.leftoverUnknown() && s.markerExists() { // unknown: left to the next run
			if err := s.releaseProxy(); err != nil {
				s.alog.Errorf("quit: restore the system proxy: %v", err)
			}
		}
		s.disarmProxyGuard()
		s.stopPAC()
		s.releaseDNS()
		s.captureShutdown()
		if hadCore {
			drainCtx, drainCancel := context.WithTimeout(context.Background(), s.drainTotalTimeout(true))
			s.drainConnectionsLocked(drainCtx, true)
			drainCancel()
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		if err := s.d.mgr.Stop(ctx); err != nil {
			s.alog.Errorf("quit: stop the core: %v", err)
		} else if hadCore {
			s.noteCoreStopped()
		}
		cancel()
		if hadCore {
			s.ensureCoreGone(port, lan)
		}
		s.mu.Lock()
		s.state.weSetProxy = false
		s.state.st.SystemProxy = false
		s.state.st.Core = model.CoreStopped
		s.mu.Unlock()
		s.opMu.Unlock()
		// The statistics loop made its last flush when rootCtx ended, but
		// the connection stream kept recording until stopStreams above.
		if s.stats != nil {
			_ = s.stats.flushLogged()
		}

		s.bgMu.Lock()
		s.closing = true
		s.bgMu.Unlock()
		s.wg.Wait()
		s.closeHistory()
		_ = s.msgs.Flush() // failures are in the log
		s.alog.Infof("Lanflow exited cleanly (system proxy restored: %v)", ours)
		s.alog.Close()
		s.em.close()
	})
}
