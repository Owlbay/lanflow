// Package tunnel is the system VPN of a phone, the only way an app takes
// over a phone's traffic: Android's VpnService, iOS's packet tunnel
// extension (NetworkExtension). It stands where the desktop has the system
// proxy and the TUN helper.
//
// The service (internal/app) knows nothing about either system. Each phone
// registers its Tunnel from a file built for it alone (tunnel_android.go,
// tunnel_ios.go), with Register in an init function; the service asks
// Current when it starts the core. Desktops register nothing.
//
// Contract for an implementation:
//   - Runner().Start(spec) brings the VPN up and runs Mihomo on
//     spec.Config, with the VPN's file descriptor as the core's TUN
//     (tun.file-descriptor), and returns once the core is spawned; the
//     service then waits for the controller at ControllerAddress to answer
//     GET /version. It never makes the system ask the user, nor saves
//     anything of the VPN's: while the user has yet to allow the VPN, or
//     another one has its place, it fails with core.ErrVPNMissing. Asking is
//     a step of its own before it (Permission).
//     Runner().Stop takes the VPN down and ends the core. Exited reports a
//     VPN or core that went away without Stop (the user turned it off in
//     the system's settings, another VPN took over, the system ended the
//     extension).
//   - Binary names the Mihomo program when the core runs as a program
//     (Android, from the app's native libraries); it is BuiltinBinary when
//     the core is a library inside the tunnel (iOS, which starts no
//     programs).
//   - Version and Validate stand for `mihomo -v` and `mihomo -t`, which an
//     iOS app cannot run.
//   - ControllerAddress is the unix socket of the core's controller; ""
//     keeps core.ControllerAddress. On iOS it lies in the App Group
//     container the app shares with its extension.
package tunnel

import (
	"context"
	"iter"
	"sync"

	"lanflow/internal/core"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// BuiltinBinary is what Binary returns for a core built into the tunnel.
const BuiltinBinary = "builtin:mihomo"

// ErrNoTunnel means no Tunnel was registered for this build.
var ErrNoTunnel = i18n.Error("此版本没有可用的系统 VPN")

// Tunnel is a phone's system VPN with Mihomo inside.
type Tunnel interface {
	Runner() core.Runner
	Binary() (string, error)
	Version(ctx context.Context) (string, error)
	Validate(ctx context.Context, workDir, config string) error
	ControllerAddress() string
}

// SystemStatus is implemented by a tunnel that may be up without its Runner
// having started it: iOS lets the user turn the VPN on in its settings.
type SystemStatus interface {
	// Up asks the system whether the VPN is up or on its way up or down;
	// false means that it is certainly down.
	Up(ctx context.Context) (bool, error)
}

// LastEnd is implemented by a tunnel that keeps how its VPN ended, which may
// happen while the app is not there to see it.
type LastEnd interface {
	// LastEnd is how the VPN, which is down, ended, as Runner().Exited would
	// have told it, or core.ErrVPNKilled. It is nil when that was told
	// already, or there is nothing to tell.
	LastEnd() error
}

// EndNotices is implemented by a tunnel whose VPN notifies the user itself of
// how it ends, the app being suspended by then.
type EndNotices interface {
	// SetEndNotices says whether it is to, from now on.
	SetEndNotices(on bool)
}

// VPNState is whether the system lets Lanflow start its VPN.
type VPNState uint8

const (
	VPNMissing   VPNState = iota // the user has not allowed it, or removed it since
	VPNReady                     // Runner().Start brings it up
	VPNOff                       // allowed, but another VPN has its place (iOS): EnableVPN
	VPNForbidden                 // the administrator of the device does not allow it
)

// Permission is implemented by a tunnel whose VPN the user has to allow.
type Permission interface {
	// VPNState asks the system. It neither prompts nor saves anything, nor
	// takes the place of another VPN.
	VPNState(ctx context.Context) (VPNState, error)
	// AskVPN has the system ask the user, and returns the answer however long
	// that takes. The prompt cannot be taken back: AskVPN waits on after ctx
	// has ended. It does not start the VPN.
	AskVPN(ctx context.Context) (bool, error)
	// EnableVPN makes a VPN that is VPNOff ready again, for a user who has
	// just asked to connect. In any other state it does nothing.
	EnableVPN(ctx context.Context) error
	// OpenVPNSettings opens what the system settings have about it.
	OpenVPNSettings(ctx context.Context) error
}

// AppProxyOption configures Android per-app VPN routing and WakeLock behavior.
type AppProxyOption struct {
	Mode             string
	Packages         []string
	BypassSystemApps bool
	WakeLock         bool
}

// NotificationStats carries live routing and split-speed data for the VPN
// foreground notification.
type NotificationStats struct {
	Mode        model.Mode
	Node        string
	ShowSpeed   bool
	Up          int64
	Down        int64
	ProxyUp     int64
	ProxyDown   int64
	DirectUp    int64
	DirectDown  int64
	UpHistory   []int64
	DownHistory []int64
}

// ExternalState carries the proxy state, live speeds, and appearance
// preference synced to Android home screen widgets and Quick Settings tiles.
type ExternalState struct {
	Core       model.CoreState
	Mode       model.Mode
	Node       string
	Up         int64
	Down       int64
	Appearance string
}

// AndroidHost is implemented by Android's tunnel to expose per-app proxy
// routing, live notification updates, installed app listing, battery
// management, and widget/tile controls without leaking Android-only imports
// into internal/app.
type AndroidHost interface {
	SetAppProxy(opt AppProxyOption)
	UpdateNotification(st NotificationStats)
	InstalledApps(ctx context.Context) ([]model.InstalledApp, error)
	AppIcon(ctx context.Context, pkg string) ([]byte, error)
	BatteryStatus(ctx context.Context) (model.AndroidBatteryStatus, error)
	RequestIgnoreBatteryOptimizations(ctx context.Context) error
	// ChannelsOff is which kinds of notifications the user has turned off in
	// the system settings.
	ChannelsOff(ctx context.Context) (model.AndroidChannels, error)
	Commands(ctx context.Context) iter.Seq2[string, error]
	UpdateExternalState(st ExternalState)
}

// APKInstaller is implemented by Android's tunnel to launch the system
// package installer for a downloaded APK update.
type APKInstaller interface {
	InstallAPK(ctx context.Context, path string) error
}

// ErrInstallPermission is APKInstaller's when Android does not let Lanflow
// install apps: nothing was done with the APK.
var ErrInstallPermission = i18n.Error("要先允许安装应用")

var (
	mu      sync.Mutex
	current Tunnel
)

// Register makes t the tunnel of this build. A second call replaces the
// first.
func Register(t Tunnel) {
	mu.Lock()
	current = t
	mu.Unlock()
}

// Current returns the registered tunnel, or nil.
func Current() Tunnel {
	mu.Lock()
	defer mu.Unlock()
	return current
}
