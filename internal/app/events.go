package app

import (
	"runtime"
	"strings"

	"lanflow/internal/i18n"
)

// The table of what Lanflow tells without being asked
// (specs/notifications/spec.md §2). Every Notice is a row of it: what raises
// one says which row (EventID), and the row says how much it asks of the
// user, where it shows, whether it stays, and what ends it. The window, the
// service process and the messages all read this one table.
//
// Not in it, as nothing is told: the user closing the VPN in the system, a
// new core that is out (设置 › 内核 shows it), one that is downloaded and
// waits for 切换…, and the question before the first close of the window.

// EventID names a row of the table: "<key>.<what>".
type EventID string

// The rows. Those marked with a card in the table (eventRow.waits) are raised
// by nothing yet.
const (
	EvConnRestarting EventID = "conn.restarting"
	EvConnRecovered  EventID = "conn.recovered"
	EvConnUnstable   EventID = "conn.unstable"
	EvConnDown       EventID = "conn.down"
	EvConnStuck      EventID = "conn.proxy-stuck"
	EvVPNDown        EventID = "conn.vpn-down"
	EvVPNTaken       EventID = "conn.vpn-taken"
	EvVPNEnded       EventID = "conn.vpn-ended"

	EvHelperSilent    EventID = "helper.silent"
	EvHelperReinstall EventID = "helper.reinstall"
	EvTUNFailed       EventID = "tun.failed"
	EvProxyLost       EventID = "proxy.lost"
	EvProxyBypass     EventID = "proxy.bypass"
	EvDNSNotSet       EventID = "dns.not-set"
	EvDNSNotRestored  EventID = "dns.not-restored"
	EvPortWait        EventID = "port.waiting"
	EvRollback        EventID = "rollback.done"
	EvApplyPartial    EventID = "apply.partial"
	EvApplyLayer      EventID = "apply.layer"
	EvRecovery        EventID = "recovery.ask"
	EvFixedSwitched   EventID = "fixed.switched"
	EvExitNode        EventID = "ts-exit.conflict"
	EvTailscaleLogin  EventID = "ts-login.needed"
	EvTailscaleWait   EventID = "ts-login.approval"
	EvCoexist         EventID = "coexist.changed"

	EvSubFailed       EventID = "sub.failed"
	EvSubStale        EventID = "sub.stale"
	EvSubInvalid      EventID = "sub-config.invalid"
	EvWiFiSwitched    EventID = "wifi.switched"
	EvWiFiFailed      EventID = "wifi.failed"
	EvChainRemoved    EventID = "chain.removed"
	EvChainBroken     EventID = "chain.broken"
	EvBackupFailed    EventID = "backup.failed"
	EvBackupStale     EventID = "backup.stale"
	EvBackupPaused    EventID = "backup.paused"
	EvSyncPending     EventID = "sync.config.pending"
	EvSyncCopies      EventID = "sync.config.copies"
	EvSyncRefused     EventID = "sync.config.refused"
	EvSyncLoaded      EventID = "sync.config.loaded"
	EvSyncDataConfirm EventID = "sync.data.confirm"
	EvSyncDataFailed  EventID = "sync.data.failed"
	EvSyncDataLoaded  EventID = "sync.data.loaded"

	EvAgentAsks      EventID = "agent.asks"
	EvAgentTimedOut  EventID = "agent.timed-out"
	EvDecryptCrashed EventID = "decrypt.crashed"
	EvDecryptTimeUp  EventID = "decrypt.time-up"
	EvCertExpired    EventID = "cert.expired"
	EvAuthNeeded     EventID = "auth.needed"
	EvHARPartial     EventID = "har.partial"
	EvAppUpdate      EventID = "app-update.available"
	EvCoreUpdated    EventID = "core-update.done"
	EvCoreNotUpdated EventID = "core-update.failed"
	EvSettingsFile   EventID = "settings-file.broken"
	EvVaultLocked    EventID = "vault.locked"
	EvCrashReport    EventID = "crash-report.ask"
	EvServiceAway    EventID = "service.away"
	EvServiceSilent  EventID = "service.silent"
	EvServiceOld     EventID = "service-old.running"
	EvWindowOld      EventID = "service-old.window"
	EvTrayDone       EventID = "tray.done"
	EvTrayFailed     EventID = "tray.failed"
)

// NoticeLevel is how much a notice asks of the user. It decides the icon,
// the colour and how long the notice shows.
type NoticeLevel string

const (
	NoticeProgress  NoticeLevel = "progress"  // 进行中: on its way, until it ends
	NoticeRecord    NoticeLevel = "record"    // 仅记录: as expected, only kept
	NoticeNews      NoticeLevel = "news"      // 消息: Lanflow changed something for the user
	NoticeAttention NoticeLevel = "attention" // 需处理: the user has something to do
	NoticeFailed    NoticeLevel = "failed"    // 失败
	NoticeDecide    NoticeLevel = "decide"    // 需决定: a question
)

// NoticeCategory is the switch of 常规 › 系统通知 that covers a notice. One
// without a category never becomes a system notification.
type NoticeCategory string

const (
	CategoryConn NoticeCategory = "conn"  // 连接中断
	CategorySubs NoticeCategory = "subs"  // 订阅与同步
	CategoryAsks NoticeCategory = "agent" // Agent 请求授权
	NoCategory   NoticeCategory = "none"
)

// NoticeForm is how a notice shows while the window is in front.
type NoticeForm string

const (
	FormNone   NoticeForm = "none"   // nowhere: it is only kept, or a page says it
	FormBadge  NoticeForm = "badge"  // only the number at the bell
	FormPill   NoticeForm = "pill"   // 胶囊
	FormCard   NoticeForm = "card"   // 卡片
	FormDialog NoticeForm = "dialog" // 对话框
)

// NoticeKeep is how the messages keep a notice.
type NoticeKeep string

const (
	RecordNone    NoticeKeep = "none"
	RecordRecent  NoticeKeep = "recent"  // 最近: seven days
	RecordPending NoticeKeep = "pending" // 待处理: until it is resolved
)

// NoticePlace is where in the window a notice leads, and the page that says
// the same already.
type NoticePlace string

const (
	NoPlace         NoticePlace = "none"
	PlaceOverview   NoticePlace = "overview"
	PlaceLogs       NoticePlace = "logs"
	PlaceProxies    NoticePlace = "proxies"
	PlaceSubs       NoticePlace = "subs"
	PlaceCapture    NoticePlace = "capture"
	PlaceSync       NoticePlace = "settings.sync"
	PlaceTUN        NoticePlace = "settings.tun"
	PlaceCores      NoticePlace = "settings.cores"
	PlaceAuth       NoticePlace = "settings.auth"
	PlaceAppUpdate  NoticePlace = "app-update"
	PlaceFeedback   NoticePlace = "feedback"
	PlaceAgentAsks  NoticePlace = "agent"
	PlaceRecovery   NoticePlace = "recovery"
	PlaceDataFolder NoticePlace = "data-folder"
)

// NoticeAction is what a button of a notice does. ActOpen goes to the
// notice's Place, ActDetails shows its Raw; the others run where they are.
// ActRetry does again what the event is about, with the notice's Subject.
type NoticeAction string

const (
	NoAction         NoticeAction = ""
	ActOpen          NoticeAction = "open"
	ActDetails       NoticeAction = "details"
	ActRetry         NoticeAction = "retry"
	ActViewLogs      NoticeAction = "view-logs"
	ActStartCore     NoticeAction = "start-core"
	ActReconnect     NoticeAction = "reconnect" // ActStartCore, as a phone says it
	ActProxyOff      NoticeAction = "proxy-off"
	ActProxyOn       NoticeAction = "proxy-on"
	ActTUNOff        NoticeAction = "tun-off"
	ActReinstall     NoticeAction = "reinstall-helper"
	ActTailscale     NoticeAction = "tailscale-login"
	ActDecryptOn     NoticeAction = "decrypt-on"
	ActRemoveCert    NoticeAction = "remove-cert"
	ActReveal        NoticeAction = "reveal" // the file Subject, in its folder
	ActDeny          NoticeAction = "deny"
	ActRestartServer NoticeAction = "restart-service"
	ActNewWindow     NoticeAction = "open-new-version"
)

// Until is what makes a notice no longer hold. What brings it about calls
// Service.Settle with it, and every notice standing on it is withdrawn.
type Until string

const (
	// UntilNever is a notice nothing takes back: something that happened.
	UntilNever Until = "never"

	UntilReconnected    Until = "reconnected"     // the core runs again, or the restarts were given up
	UntilCalm           Until = "calm"            // an hour without another interruption
	UntilCoreRuns       Until = "core-runs"       // the core, or the VPN, runs again
	UntilProxyFree      Until = "proxy-free"      // the system proxy no longer points at a core that is gone
	UntilHelperAnswers  Until = "helper-answers"  // the helper answers
	UntilHelperFits     Until = "helper-fits"     // the helper was reinstalled, or TUN turned off
	UntilTUNSettled     Until = "tun-settled"     // TUN runs, or was turned off
	UntilProxySettled   Until = "proxy-settled"   // the system proxy points at Lanflow, or the user turned it off
	UntilBypassSet      Until = "bypass-set"      // the bypass list was written
	UntilDNSSet         Until = "dns-set"         // the system DNS was set, or TUN is off
	UntilDNSRestored    Until = "dns-restored"    // the system DNS is no longer a leftover
	UntilPortFree       Until = "port-free"       // the wait for the port is over
	UntilConfigLoaded   Until = "config-loaded"   // a configuration was loaded
	UntilRecovered      Until = "recovered"       // the question about the leftover proxy is answered
	UntilExitNodeClear  Until = "exit-node-clear" // Tailscale's exit node or TUN is off
	UntilLoggedIn       Until = "logged-in"       // the built-in Tailscale is logged in, or off
	UntilApproved       Until = "approved"        // the tailnet's admin approved the device, or it is off
	UntilSubsUpdated    Until = "subs-updated"    // no subscription is failing any more
	UntilSubValid       Until = "sub-valid"       // the subscription (Subject) has content that works
	UntilWiFiSettled    Until = "wifi-settled"    // switched after all, or on another network
	UntilChainsFine     Until = "chains-fine"     // the chains have no problem
	UntilBackedUp       Until = "backed-up"       // a backup was made, or automatic backups are off
	UntilBackupAllowed  Until = "backup-allowed"  // the server was confirmed, or automatic backups are off
	UntilSyncConfirmed  Until = "sync-confirmed"  // no change of the sync file waits
	UntilSyncCopiesGone Until = "sync-copies-gone"
	UntilSyncLoaded     Until = "sync-loaded"    // the sync file was loaded, or sync is off
	UntilDataConfirmed  Until = "data-confirmed" // nothing of the data bundle waits for the user
	UntilDataSynced     Until = "data-synced"
	UntilAnswered       Until = "answered" // the agent's request (Subject) was answered, or timed out
	UntilDecrypting     Until = "decrypting"
	UntilTrustRemoved   Until = "trust-removed"
	UntilAuthorized     Until = "authorized" // the permission (Subject) was given
	UntilAppUpdated     Until = "app-updated"
	UntilCoreUpdated    Until = "core-updated"
	UntilCrashSeen      Until = "crash-seen" // the crash was looked at or dismissed
	UntilServiceBack    Until = "service-back"
	UntilServiceCurrent Until = "service-current"
)

// platform is where a row can happen.
type platform uint8

const (
	anywhere platform = iota
	onlyDesktop
	onlyPhone
)

// eventRow is a row of the table.
type eventRow struct {
	id  EventID
	key string // the notice's Key; one that ends in ":" is followed by the Subject
	on  platform

	category NoticeCategory
	level    NoticeLevel
	form     NoticeForm
	saidOn   []NoticePlace // pages that say the same: it does not show there
	system   bool          // a system notification while the window is not in front
	record   NoticeKeep
	place    NoticePlace     // where a click on the system notification leads
	actions  [2]NoticeAction // as they stand in the row; the last one is the main one
	until    Until

	// waits is the task card that raises the event, for a row nothing raises
	// yet (TestEventTable).
	waits string
}

var eventRows = []eventRow{
	// ---- 2.1 连接 ----
	// Where the overview does not give the reason, it is told there, too
	// (view: Shell.saidHere).
	{id: EvVPNDown, key: "conn", on: onlyPhone, category: CategoryConn, level: NoticeFailed, form: FormCard, saidOn: []NoticePlace{PlaceOverview},
		system: true, record: RecordPending, place: PlaceOverview, actions: [2]NoticeAction{ActReconnect}, until: UntilCoreRuns},
	// tellVPNTaken: iOS says so, on Android vpnTaken finds out.
	{id: EvVPNTaken, key: "conn", on: onlyPhone, category: CategoryConn, level: NoticeAttention, form: FormCard,
		system: true, record: RecordPending, place: PlaceOverview, actions: [2]NoticeAction{ActReconnect}, until: UntilCoreRuns},
	// For a reason that asks nothing of the user, or found only as Lanflow opens
	// (tellVPNEnd).
	{id: EvVPNEnded, key: "conn", on: onlyPhone, category: CategoryConn, level: NoticeRecord, form: FormNone,
		record: RecordRecent, place: NoPlace, until: UntilNever},
	{id: EvConnRestarting, key: "conn", category: CategoryConn, level: NoticeProgress, form: FormPill, saidOn: []NoticePlace{PlaceOverview},
		record: RecordNone, place: NoPlace, until: UntilReconnected},
	{id: EvConnRecovered, key: "conn", category: CategoryConn, level: NoticeRecord, form: FormPill,
		record: RecordRecent, place: NoPlace, until: UntilNever},
	{id: EvConnUnstable, key: "conn", category: CategoryConn, level: NoticeAttention, form: FormCard,
		system: true, record: RecordPending, place: PlaceOverview, actions: [2]NoticeAction{ActViewLogs}, until: UntilCalm},
	{id: EvConnDown, key: "conn", on: onlyDesktop, category: CategoryConn, level: NoticeFailed, form: FormCard, saidOn: []NoticePlace{PlaceOverview},
		system: true, record: RecordPending, place: PlaceOverview, actions: [2]NoticeAction{ActViewLogs, ActStartCore}, until: UntilCoreRuns},
	{id: EvConnStuck, key: "conn", on: onlyDesktop, category: CategoryConn, level: NoticeFailed, form: FormCard,
		system: true, record: RecordPending, place: PlaceOverview, actions: [2]NoticeAction{ActProxyOff}, until: UntilProxyFree},
	{id: EvHelperSilent, key: "helper", on: onlyDesktop, category: CategoryConn, level: NoticeFailed, form: FormCard,
		system: true, record: RecordPending, place: PlaceOverview, actions: [2]NoticeAction{ActViewLogs}, until: UntilHelperAnswers},
	// With TUN off it is neither kept nor a system notification (noteHelper).
	{id: EvHelperReinstall, key: "helper", on: onlyDesktop, category: CategoryConn, level: NoticeAttention, form: FormBadge, saidOn: []NoticePlace{PlaceOverview},
		system: true, record: RecordPending, place: PlaceOverview, actions: [2]NoticeAction{ActReinstall}, until: UntilHelperFits},
	{id: EvTUNFailed, key: "tun", on: onlyDesktop, category: CategoryConn, level: NoticeFailed, form: FormCard,
		system: true, record: RecordPending, place: PlaceTUN, actions: [2]NoticeAction{ActRetry}, until: UntilTUNSettled},
	{id: EvProxyLost, key: "proxy", on: onlyDesktop, category: CategoryConn, level: NoticeAttention, form: FormCard,
		system: true, record: RecordPending, place: PlaceOverview, actions: [2]NoticeAction{ActProxyOn}, until: UntilProxySettled},
	{id: EvProxyBypass, key: "proxy", on: onlyDesktop, category: CategoryConn, level: NoticeFailed, form: FormCard,
		record: RecordRecent, place: PlaceOverview, actions: [2]NoticeAction{ActRetry}, until: UntilBypassSet},
	{id: EvDNSNotRestored, key: "dns", on: onlyDesktop, category: CategoryConn, level: NoticeFailed, form: FormCard,
		system: true, record: RecordPending, place: PlaceOverview, actions: [2]NoticeAction{ActRetry}, until: UntilDNSRestored},
	{id: EvDNSNotSet, key: "dns", on: onlyDesktop, category: CategoryConn, level: NoticeAttention, form: FormCard,
		record: RecordPending, place: PlaceTUN, actions: [2]NoticeAction{ActRetry}, until: UntilDNSSet},
	{id: EvPortWait, key: "port", category: CategoryConn, level: NoticeProgress, form: FormPill, saidOn: []NoticePlace{PlaceOverview},
		record: RecordNone, place: NoPlace, until: UntilPortFree},
	{id: EvRollback, key: "rollback", category: CategoryConn, level: NoticeAttention, form: FormCard,
		record: RecordPending, place: NoPlace, actions: [2]NoticeAction{ActDetails}, until: UntilConfigLoaded},
	{id: EvApplyPartial, key: "apply", category: CategoryConn, level: NoticeAttention, form: FormCard,
		record: RecordRecent, place: NoPlace, actions: [2]NoticeAction{ActDetails}, until: UntilConfigLoaded},
	{id: EvApplyLayer, key: "apply", category: CategoryConn, level: NoticeFailed, form: FormCard,
		record: RecordRecent, place: NoPlace, actions: [2]NoticeAction{ActRetry}, until: UntilConfigLoaded},
	{id: EvRecovery, key: "recovery", on: onlyDesktop, category: CategoryConn, level: NoticeDecide, form: FormDialog,
		system: true, record: RecordPending, place: PlaceRecovery, actions: [2]NoticeAction{ActOpen}, until: UntilRecovered},
	{id: EvFixedSwitched, key: "fixed", category: CategoryConn, level: NoticeNews, form: FormCard,
		record: RecordRecent, place: PlaceProxies, until: UntilNever},
	{id: EvExitNode, key: "ts-exit", category: CategoryConn, level: NoticeAttention, form: FormCard,
		system: true, record: RecordPending, place: PlaceTUN, actions: [2]NoticeAction{ActTUNOff}, until: UntilExitNodeClear},
	{id: EvTailscaleLogin, key: "ts-login", category: CategoryConn, level: NoticeAttention, form: FormCard,
		system: true, record: RecordPending, place: PlaceTUN, actions: [2]NoticeAction{ActTailscale}, until: UntilLoggedIn},
	{id: EvTailscaleWait, key: "ts-login", category: CategoryConn, level: NoticeRecord, form: FormNone, saidOn: []NoticePlace{PlaceTUN},
		record: RecordRecent, place: PlaceTUN, until: UntilApproved},
	{id: EvCoexist, key: "coexist", category: CategoryConn, level: NoticeRecord, form: FormNone,
		record: RecordRecent, place: NoPlace, until: UntilNever},

	// ---- 2.2 订阅与同步 ----
	{id: EvSubFailed, key: "sub", category: CategorySubs, level: NoticeRecord, form: FormNone, saidOn: []NoticePlace{PlaceSubs},
		record: RecordRecent, place: PlaceSubs, actions: [2]NoticeAction{ActRetry}, until: UntilSubsUpdated},
	{id: EvSubStale, key: "sub", category: CategorySubs, level: NoticeFailed, form: FormCard, saidOn: []NoticePlace{PlaceSubs},
		system: true, record: RecordPending, place: PlaceSubs, actions: [2]NoticeAction{ActRetry}, until: UntilSubsUpdated},
	// A dialog when the user just asked for it (invalidNotice).
	{id: EvSubInvalid, key: "sub-config:", category: CategorySubs, level: NoticeAttention, form: FormCard,
		record: RecordPending, place: PlaceSubs, actions: [2]NoticeAction{ActDetails}, until: UntilSubValid},
	{id: EvWiFiSwitched, key: "wifi", category: CategorySubs, level: NoticeNews, form: FormCard,
		record: RecordRecent, place: PlaceSubs, until: UntilNever},
	{id: EvWiFiFailed, key: "wifi", category: CategorySubs, level: NoticeFailed, form: FormCard,
		system: true, record: RecordPending, place: PlaceSubs, actions: [2]NoticeAction{ActRetry}, until: UntilWiFiSettled},
	{id: EvChainRemoved, key: "chain", category: CategorySubs, level: NoticeNews, form: FormCard,
		record: RecordRecent, place: PlaceProxies, until: UntilNever},
	{id: EvChainBroken, key: "chain", category: CategorySubs, level: NoticeAttention, form: FormCard, saidOn: []NoticePlace{PlaceProxies},
		record: RecordPending, place: PlaceProxies, actions: [2]NoticeAction{ActOpen}, until: UntilChainsFine},
	{id: EvBackupFailed, key: "backup", category: CategorySubs, level: NoticeFailed, form: FormCard, saidOn: []NoticePlace{PlaceSync},
		record: RecordRecent, place: PlaceSync, actions: [2]NoticeAction{ActRetry}, until: UntilBackedUp},
	{id: EvBackupStale, key: "backup", category: CategorySubs, level: NoticeFailed, form: FormCard, saidOn: []NoticePlace{PlaceSync},
		system: true, record: RecordPending, place: PlaceSync, actions: [2]NoticeAction{ActRetry}, until: UntilBackedUp},
	{id: EvBackupPaused, key: "backup", category: CategorySubs, level: NoticeAttention, form: FormCard,
		system: true, record: RecordPending, place: PlaceSync, actions: [2]NoticeAction{ActOpen}, until: UntilBackupAllowed},
	{id: EvSyncPending, key: "sync.config", category: CategorySubs, level: NoticeAttention, form: FormCard,
		system: true, record: RecordPending, place: PlaceSync, actions: [2]NoticeAction{ActOpen}, until: UntilSyncConfirmed},
	{id: EvSyncCopies, key: "sync.config", category: CategorySubs, level: NoticeAttention, form: FormCard,
		system: true, record: RecordPending, place: PlaceSync, actions: [2]NoticeAction{ActOpen}, until: UntilSyncCopiesGone},
	{id: EvSyncRefused, key: "sync.config", category: CategorySubs, level: NoticeFailed, form: FormCard,
		record: RecordPending, place: PlaceSync, actions: [2]NoticeAction{ActDetails}, until: UntilSyncLoaded},
	{id: EvSyncLoaded, key: "sync.config", category: CategorySubs, level: NoticeRecord, form: FormNone,
		record: RecordRecent, place: PlaceSync, until: UntilNever},
	{id: EvSyncDataConfirm, key: "sync.data", category: CategorySubs, level: NoticeAttention, form: FormCard,
		system: true, record: RecordPending, place: PlaceSync, actions: [2]NoticeAction{ActOpen}, until: UntilDataConfirmed},
	{id: EvSyncDataFailed, key: "sync.data", category: CategorySubs, level: NoticeFailed, form: FormCard, saidOn: []NoticePlace{PlaceSync},
		record: RecordRecent, place: PlaceSync, actions: [2]NoticeAction{ActRetry}, until: UntilDataSynced},
	{id: EvSyncDataLoaded, key: "sync.data", category: CategorySubs, level: NoticeRecord, form: FormNone,
		record: RecordRecent, place: PlaceSync, until: UntilNever},

	// ---- 2.3 其他 ----
	// Also a card while the window is open but not in front, and the window
	// itself without the permission to notify (§8).
	{id: EvAgentAsks, key: "agent:", on: onlyDesktop, category: CategoryAsks, level: NoticeDecide, form: FormCard,
		system: true, record: RecordPending, place: PlaceAgentAsks, actions: [2]NoticeAction{ActDeny, ActOpen}, until: UntilAnswered,
		waits: "notifications/T07"},
	{id: EvAgentTimedOut, key: "agent:", on: onlyDesktop, category: NoCategory, level: NoticeRecord, form: FormNone,
		record: RecordRecent, place: NoPlace, until: UntilNever, waits: "notifications/T07"},
	{id: EvDecryptCrashed, key: "decrypt", category: NoCategory, level: NoticeFailed, form: FormCard, saidOn: []NoticePlace{PlaceCapture},
		record: RecordRecent, place: PlaceCapture, actions: [2]NoticeAction{ActDecryptOn}, until: UntilDecrypting},
	{id: EvDecryptTimeUp, key: "decrypt", category: NoCategory, level: NoticeRecord, form: FormNone,
		record: RecordRecent, place: PlaceCapture, until: UntilNever},
	{id: EvCertExpired, key: "cert", on: onlyDesktop, category: NoCategory, level: NoticeAttention, form: FormBadge, saidOn: []NoticePlace{PlaceCapture},
		record: RecordPending, place: PlaceCapture, actions: [2]NoticeAction{ActRemoveCert}, until: UntilTrustRemoved},
	{id: EvAuthNeeded, key: "auth", category: NoCategory, level: NoticeAttention, form: FormBadge,
		record: RecordPending, place: PlaceAuth, actions: [2]NoticeAction{ActOpen}, until: UntilAuthorized},
	{id: EvHARPartial, key: "har", category: NoCategory, level: NoticeNews, form: FormCard,
		record: RecordNone, place: NoPlace, actions: [2]NoticeAction{ActReveal}, until: UntilNever},
	{id: EvAppUpdate, key: "app-update", category: NoCategory, level: NoticeNews, form: FormCard,
		record: RecordRecent, place: PlaceAppUpdate, actions: [2]NoticeAction{ActOpen}, until: UntilAppUpdated},
	{id: EvCoreUpdated, key: "core-update", on: onlyDesktop, category: NoCategory, level: NoticeRecord, form: FormNone,
		record: RecordRecent, place: PlaceCores, until: UntilNever},
	{id: EvCoreNotUpdated, key: "core-update", on: onlyDesktop, category: NoCategory, level: NoticeRecord, form: FormNone, saidOn: []NoticePlace{PlaceCores},
		record: RecordRecent, place: PlaceCores, actions: [2]NoticeAction{ActRetry}, until: UntilCoreUpdated},
	// Told at every start until the key can be read (vaultlock.go).
	// permission-on-use/T03c replaces it by EvAuthNeeded.
	{id: EvVaultLocked, key: "vault", category: NoCategory, level: NoticeFailed, form: FormCard,
		record: RecordRecent, place: NoPlace, until: UntilNever},
	{id: EvSettingsFile, key: "settings-file", category: NoCategory, level: NoticeFailed, form: FormCard,
		record: RecordPending, place: PlaceDataFolder, actions: [2]NoticeAction{ActOpen}, until: UntilNever},
	{id: EvCrashReport, key: "crash-report", category: NoCategory, level: NoticeNews, form: FormCard,
		record: RecordRecent, place: PlaceFeedback, actions: [2]NoticeAction{ActOpen}, until: UntilCrashSeen},
	{id: EvServiceAway, key: "service", on: onlyDesktop, category: NoCategory, level: NoticeProgress, form: FormPill,
		record: RecordNone, place: NoPlace, until: UntilServiceBack},
	{id: EvServiceSilent, key: "service", on: onlyDesktop, category: NoCategory, level: NoticeFailed, form: FormCard,
		record: RecordNone, place: NoPlace, actions: [2]NoticeAction{ActRestartServer}, until: UntilServiceBack},
	{id: EvServiceOld, key: "service-old", on: onlyDesktop, category: NoCategory, level: NoticeAttention, form: FormCard,
		record: RecordNone, place: NoPlace, actions: [2]NoticeAction{ActRestartServer}, until: UntilServiceCurrent},
	{id: EvWindowOld, key: "service-old", on: onlyDesktop, category: NoCategory, level: NoticeAttention, form: FormCard,
		record: RecordNone, place: NoPlace, actions: [2]NoticeAction{ActNewWindow}, until: UntilServiceCurrent},
	// On macOS a word beside the icon instead of the notification of a
	// success (§10 Flash).
	{id: EvTrayDone, key: "tray", on: onlyDesktop, category: CategoryConn, level: NoticeRecord, form: FormPill,
		record: RecordNone, place: NoPlace, until: UntilNever, waits: "notifications/T07"},
	{id: EvTrayFailed, key: "tray", on: onlyDesktop, category: CategoryConn, level: NoticeFailed, form: FormCard,
		system: true, record: RecordRecent, place: PlaceOverview, actions: [2]NoticeAction{ActRetry}, until: UntilNever, waits: "notifications/T07"},
}

var eventByID = func() map[EventID]*eventRow {
	m := make(map[EventID]*eventRow, len(eventRows))
	for i := range eventRows {
		m[eventRows[i].id] = &eventRows[i]
	}
	return m
}()

// NewNotice is a notice of the event ev, with everything the table says of
// it. title is what happened, detail what holds now; neither has an error's
// own text in it (Because).
func NewNotice(ev EventID, title, detail string) Notice {
	n := Notice{Event: ev, Title: title, Detail: detail}
	r := eventByID[ev]
	if r == nil { // TestEventTable
		n.Key, n.Level, n.Category, n.Form, n.Record, n.Place = string(ev), NoticeNews, NoCategory, FormCard, RecordNone, NoPlace
		return n
	}
	n.Key, n.Level, n.Category, n.Form, n.System, n.Record, n.Place, n.Actions =
		r.key, r.level, r.category, r.form, r.system, r.record, r.place, r.actions
	return n
}

// About is n about subject: a subscription's ID, a file, an agent's request.
// Notices of one event about different things stand beside each other.
func (n Notice) About(subject string) Notice {
	n.Subject = subject
	if r := eventByID[n.Event]; r != nil && strings.HasSuffix(r.key, ":") {
		n.Key = r.key + subject
	}
	return n
}

// Because keeps what err says for 查看详情. Without a Detail yet, the
// reason in a sentence becomes it, when err is of a kind Reason knows.
func (n Notice) Because(err error) Notice {
	if err == nil {
		return n
	}
	n.Raw = errorText(err)
	if n.Detail == "" {
		n.Detail = Reason(err)
	}
	return n
}

// Until is what ends the notice (UntilNever for one nothing takes back).
func (n Notice) Until() Until {
	if r := eventByID[n.Event]; r != nil {
		return r.until
	}
	return UntilNever
}

// SaidOn reports whether the page at p says the same as n, which then does
// not show there.
func (n Notice) SaidOn(p NoticePlace) bool {
	if r := eventByID[n.Event]; r != nil {
		for _, q := range r.saidOn {
			if q == p {
				return true
			}
		}
	}
	return false
}

// PlaceOf is where a click on the system notification of a key leads. The
// key alone has to say it: a notification may be clicked after a restart,
// when nothing else is left of its notice. So the rows of one key that become
// system notifications lead to one place (TestEventTable).
func PlaceOf(key string) NoticePlace {
	for _, r := range eventRows {
		if r.system && r.runsHere() && (r.key == key || strings.HasSuffix(r.key, ":") && strings.HasPrefix(key, r.key)) {
			return r.place
		}
	}
	return NoPlace
}

func (r *eventRow) runsHere() bool {
	return r.on == anywhere || (r.on == onlyPhone) == onPhone()
}

// Label is the action's button of n ("" for none).
func (n Notice) Label(a NoticeAction) string {
	switch a {
	case ActOpen:
		switch n.Event {
		case EvRecovery, EvAgentAsks:
			return i18n.T("处理…")
		case EvBackupPaused:
			return i18n.T("去确认")
		case EvSyncPending:
			return i18n.T("查看改动")
		case EvSyncCopies:
			return i18n.T("去选择")
		case EvSyncDataConfirm:
			return i18n.T("逐项选择")
		case EvAuthNeeded:
			return i18n.T("打开设置")
		case EvAppUpdate:
			return i18n.T("查看更新内容")
		case EvSettingsFile:
			return i18n.T("打开所在文件夹")
		case EvCrashReport:
			return i18n.T("反馈…")
		}
		return i18n.T("查看")
	case ActDetails:
		if n.Event == EvApplyPartial {
			return i18n.T("查看详情")
		}
		return i18n.T("查看原因")
	case ActRetry:
		return i18n.T("重试")
	case ActViewLogs:
		return i18n.T("查看日志")
	case ActStartCore:
		return i18n.T("重新启动")
	case ActRestartServer:
		if n.Event == EvServiceOld {
			return i18n.T("重启")
		}
		return i18n.T("重新启动")
	case ActNewWindow:
		return i18n.T("打开新版本")
	case ActReconnect:
		return i18n.T("重新连接")
	case ActProxyOff:
		return i18n.T("重试关闭")
	case ActProxyOn:
		return i18n.T("重新打开")
	case ActTUNOff:
		return i18n.T("关闭 TUN")
	case ActReinstall:
		return i18n.T("重新安装")
	case ActTailscale:
		return i18n.T("登录")
	case ActDecryptOn:
		return i18n.T("重新开启")
	case ActRemoveCert:
		return i18n.T("移除…")
	case ActReveal:
		switch runtime.GOOS {
		case "darwin":
			return i18n.T("在访达中显示")
		case "windows":
			return i18n.T("在资源管理器中显示")
		}
		return i18n.T("在文件管理器中显示")
	case ActDeny:
		return i18n.T("拒绝")
	}
	return ""
}
