// Package android is Android's system VPN for Lanflow: a native module of
// MyGo whose Kotlin (kotlin/) runs a VpnService as a foreground service and
// hands the file descriptor of its interface to Go. It also ships the
// Mihomo program, as libmihomo.so among the app's native libraries
// (kotlin/src/main/jniLibs, built by scripts/build-core-android.sh): an
// app may run a program only from its APK or its native library directory,
// never from its data.
//
// Package tunnel (tunnel_android.go) runs Mihomo on that descriptor; this
// package only speaks to the system. Elsewhere than on Android every
// constructor returns errors.ErrUnsupported. See AGENTS.md for how a native
// module is laid out, and docs/phone-android.md.
package android

import (
	"context"
	"iter"
)

// VPN is Lanflow's VpnService.
//
//mygo:native
type VPN interface {
	// Permission says whether the user lets Lanflow set up a VPN: "allowed",
	// "missing", or "restricted" by the administrator of the device. It
	// neither prompts nor ends another app's VPN, which VpnService.prepare
	// does.
	Permission(ctx context.Context) (string, error)
	// Prepare asks the user, the first time, to let Lanflow set up a VPN
	// (VpnService.prepare), and reports whether it may; the app has to be on
	// the screen. The notification permission, without which the VPN runs and
	// its notice does not show, is for Notifications to ask for.
	Prepare(ctx context.Context) (bool, error)
	// Ready reports, right before Start, whether Lanflow may set up its VPN.
	// It does not prompt; another app's VPN ends with it.
	Ready(ctx context.Context) (bool, error)
	// OpenVPNSettings opens the system's list of VPNs.
	OpenVPNSettings(ctx context.Context) error
	// Start brings the VPN up as a foreground service with cfg, and returns
	// the file descriptor of its interface, which the caller then owns and
	// closes. A VPN already up is taken down first.
	Start(ctx context.Context, cfg Config) (int, error)
	// Stop takes the VPN down and ends the foreground service. The
	// interface goes away once every copy of its descriptor is closed.
	Stop() error
	// Events yields why the VPN went down without Stop: "revoked" when
	// the user turned it off or another VPN took over, "destroyed" when
	// the system ended the service.
	Events(ctx context.Context) iter.Seq2[string, error]
	// NativeLibraryDir is the directory the app's native libraries are
	// extracted to at install. MyGo's build leaves them in the APK
	// (extractNativeLibs false), so it is usually empty.
	NativeLibraryDir() (string, error)
	// APKPath is the path of the app's APK, where libmihomo.so lies,
	// uncompressed, at lib/arm64-v8a/.
	APKPath() (string, error)
	// UpdateNotification updates the foreground VPN notification with live
	// split-speed and routing info while the VPN is active.
	UpdateNotification(st NotifyStats) error
	// SetWakeLock takes or drops the partial WakeLock of the running VPN
	// service; without one it does nothing (the next Start says it).
	SetWakeLock(on bool) error
	// InstalledApps lists applications installed on the device (excluding
	// Lanflow itself) for per-app proxy configuration.
	InstalledApps(ctx context.Context) ([]AppInfo, error)
	// AppIcon returns the PNG-encoded launcher icon of pkg (or empty if unavailable).
	AppIcon(ctx context.Context, pkg string) ([]byte, error)
	// BatteryInfo reports current battery optimization, power-save mode,
	// screen state and WakeLock activity.
	BatteryInfo(ctx context.Context) (BatteryInfo, error)
	// RequestIgnoreBatteryOptimizations opens the system prompt or settings
	// to exempt Lanflow from Android battery optimizations.
	RequestIgnoreBatteryOptimizations(ctx context.Context) error
	// Commands yields control commands initiated from Android widgets, Quick
	// Settings tiles, or notification actions ("toggle", "start", "stop",
	// "cycle_mode", "refresh_status"). "connect" is a "start" that lacked the
	// user's permission for the VPN: it comes once the app is on the screen,
	// to ask for it. "vpn_taken" says that another app's VPN came up right
	// after Lanflow's was "revoked" (Events).
	Commands(ctx context.Context) iter.Seq2[string, error]
	// UpdateWidgetState pushes the current proxy state, speed text, localized
	// labels, and appearance preference to home screen widgets and Quick
	// Settings tiles.
	UpdateWidgetState(st WidgetState) error
	// InstallAPK verifies the APK at path (package name, version, signing
	// certificate) and launches Android's system package installer via
	// FileProvider. Without the unknown-app-sources permission it fails with
	// ERR_PERMISSION_DENIED and leaves the app where it is.
	InstallAPK(ctx context.Context, path string) error
	// CanInstallAPK reports whether Lanflow has that permission.
	CanInstallAPK() (bool, error)
	// OpenInstallSettings opens the page of the system settings that gives
	// it.
	OpenInstallSettings() error
	// Notify shows n under the app's own small icon, which mygo.Notification
	// cannot set, and returns once the system has it. It never asks for the
	// permission, which is for Notifications to do: without it, or with the
	// app's notifications turned off, it fails. With the channel turned off
	// the system drops n and says nothing (Notifications.Blocked).
	//
	// A tap opens the app and tells mygo.App.OnNotificationClick n's Key, also
	// when it starts the process.
	Notify(n Notice) error
	// RemoveNotice takes away the notification with key, one of an earlier run
	// too.
	RemoveNotice(key string) error
}

// Notifications is whether Lanflow may show notifications, which the user is
// asked on Android 13 and later. Package perm makes sense of what it tells.
//
//mygo:native
type Notifications interface {
	// Access tells how it stands, without asking.
	Access(ctx context.Context) (NotificationAccess, error)
	// Request has Android ask the user, or waits for the prompt that is still
	// there, and tells whether they answered: not when the Activity that asked
	// is gone for good. It fails while no Activity shows the app.
	Request(ctx context.Context) (bool, error)
	// SetRefused keeps NotificationAccess.Refused.
	SetRefused(ctx context.Context, on bool) error
	// OpenSettings opens the page of Lanflow's notifications in the system
	// settings.
	OpenSettings(ctx context.Context) error
	// Blocked lists the channels (ChannelStatus, ChannelConn, ChannelSubs) that
	// the user turned off in the system settings. It asks for nothing and is
	// quick; the answer changes only there, so ask again as the app comes back
	// to the screen. It does not tell of the switch of all of them, nor of the
	// permission: see Access.
	Blocked(ctx context.Context) ([]string, error)
}

// The channels of Lanflow's notifications, as the system settings list them.
// Android keeps what the user sets for each by its ID, so an ID never changes.
const (
	ChannelStatus = "lanflow.vpn"  // 连接状态: the VPN's own, there while it is up
	ChannelConn   = "lanflow.conn" // 连接中断
	ChannelSubs   = "lanflow.subs" // 订阅与同步
)

// Notice is a notification of something that happened.
type Notice struct {
	Key     string // another one with it takes its place
	Channel string // ChannelConn or ChannelSubs
	Title   string
	Body    string
	// Locked is all of it that a locked screen shows whose user hides what
	// is private: no name of a subscription, a node or a network.
	Locked string
	Silent bool
}

// NotificationAccess is what Android tells of Lanflow's notifications.
type NotificationAccess struct {
	Asks    bool // there is a permission: Android 13 and later
	Granted bool // it is given
	Enabled bool // the switch of the app's notifications in the system settings
	// Rationale is shouldShowRequestPermissionRationale: the user said no
	// once, and Android asks once more.
	Rationale bool
	Refused   bool // as SetRefused left it
}

// Config is the VPN's interface: the addresses Mihomo's TUN expects on it,
// its routes and its DNS server.
type Config struct {
	Session  string   // the name the system shows for the VPN
	MTU      int      // the interface's MTU
	Address4 string   // an IPv4 address with its prefix, as 198.18.0.1/30
	Address6 string   // an IPv6 address with its prefix, or "" for no IPv6
	DNS      []string // the DNS servers apps are given, inside the VPN
	// Exclude are prefixes routed outside the VPN, as 192.168.0.0/16
	// (Android 13 and later; ignored before).
	Exclude []string
	// AppMode is "all", "allowlist", or "blocklist".
	AppMode string
	// AppPackages are package names allowed or disallowed depending on AppMode.
	AppPackages []string
	// BypassSystemApps excludes non-updated system apps in "all" / "blocklist" modes.
	BypassSystemApps bool
	// WakeLock holds a partial WakeLock while the VPN service runs.
	WakeLock bool
}

// AppInfo describes an installed Android application.
type AppInfo struct {
	Package string
	Label   string
	System  bool
}

// NotifyStats carries live status, speed text, and 60s history for the VPN notification.
type NotifyStats struct {
	Title       string
	Text        string // "" for a title alone
	Locked      string // as Notice.Locked
	StopLabel   string // the stop action's text, in the app's language
	ModeLabel   string // the cycle-mode action's text, in the app's language
	Summary     string // collapsed single-line total speeds, e.g. "↓ 2.4 MB/s · ↑ 128 KB/s"
	ProxyLine   string // expanded proxy split line, e.g. "代理  ↓ 2.4 MB/s  ↑ 120 KB/s"
	DirectLine  string // expanded direct split line, e.g. "直连  ↓ 0 B/s  ↑ 8 KB/s"
	DownSpeed   string // expanded total download, e.g. "↓ 2.4 MB/s"
	UpSpeed     string // expanded total upload, e.g. "↑ 128 KB/s"
	UpHistory   []int64
	DownHistory []int64
}

// WidgetState carries the state rendered on Android home screen widgets and
// Quick Settings tiles.
type WidgetState struct {
	State       string // "stopped", "starting", "running", "error"
	StatusLabel string
	Mode        string // "rule", "global", "direct"
	ModeLabel   string
	Node        string
	UpSpeed     string
	DownSpeed   string
	Appearance  string // "system", "light", "dark"
	Title       string
	ToggleLabel string
	IdleHint    string
}

// BatteryInfo describes Android power and optimization state.
type BatteryInfo struct {
	IgnoringOptimizations bool
	PowerSaveMode         bool
	ScreenOn              bool
	WakeLockActive        bool
}
