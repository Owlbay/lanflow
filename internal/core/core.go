// Package core runs the Mihomo process.
//
// Exported names and signatures are a stable contract; the bodies live in
// this and other files of this package.
//
// Design:
//   - Mihomo is started with `-d <workDir> -f <config>` plus
//     `-ext-ctl-unix <sock>` (macOS/Linux) or `-ext-ctl-pipe <name>`
//     (Windows); no TCP controller port, no secret.
//   - Who launches the process is abstracted by Runner: ExecRunner starts it
//     as the current user (system proxy mode); the platform helper provides a
//     privileged Runner (TUN mode) via package platform/helper. That one
//     runs the core in a work directory of its own on a copy of the config
//     (ConfigStager); spec.WorkDir and spec.Config are then only where it
//     copies from.
//   - Manager owns lifecycle: one start/stop at a time, readiness (GET
//     /version over the controller succeeds), unexpected-exit detection.
package core

import (
	"context"
	"net"
	"time"

	"lanflow/internal/i18n"
)

// ErrNotFound means no usable Mihomo binary was found.
var ErrNotFound = i18n.Error("未找到 Mihomo 内核")

// ErrUserStop reports that the user explicitly stopped the proxy from an
// external surface (such as Android's VPN notification action, Quick Settings
// tile, or home screen widget) rather than an unexpected crash.
var ErrUserStop = i18n.Error("用户已停止代理")

// ErrVPNRevoked reports that the system or another VPN app disconnected the
// active VPN session.
var ErrVPNRevoked = i18n.Error("VPN 已被系统断开")

// ErrVPNTaken reports that another VPN app took the VPN over. Only a tunnel
// that can tell it from the user turning the VPN off reports it.
var ErrVPNTaken = i18n.Error("VPN 被其他应用接管")

// ErrVPNEnded reports that the system ended the VPN for a reason that is
// neither the user's doing nor a failure. It is only kept in the messages.
var ErrVPNEnded = i18n.Error("系统断开了 VPN")

// ErrVPNKilled reports, of a VPN that ran before Lanflow was opened, that its
// process went without a word (tunnel.LastEnd).
var ErrVPNKilled = i18n.Error("VPN 进程意外结束")

// ToldError is an exit that the VPN itself has notified the user of: Lanflow
// does not do that again.
type ToldError struct{ Err error }

func (e *ToldError) Error() string { return e.Err.Error() }
func (e *ToldError) Unwrap() error { return e.Err }

// ErrVPNMissing reports that the VPN was not started because the user has yet
// to allow it, has removed it in the system settings, or has turned to another
// one (tunnel.Permission). Nothing is wrong with the config: trying again
// changes nothing before the user has.
var ErrVPNMissing = i18n.Error("未获得建立 VPN 的许可")

// VPNConfigError is a failure of the system to read or save the VPN's
// configuration, of which Err says no more to the user than that.
type VPNConfigError struct{ Err error }

func (e *VPNConfigError) Error() string { return e.Err.Error() }
func (e *VPNConfigError) Unwrap() error { return e.Err }

// Spec describes one Mihomo run.
type Spec struct {
	Bin        string   // absolute path of the mihomo binary
	WorkDir    string   // -d; holds geodata, cache.db, providers
	Config     string   // -f; absolute path of the runtime config
	Controller string   // unix socket path (darwin/linux) or pipe name like `\\.\pipe\lanflow-<user>` (windows)
	LogFile    string   // stdout+stderr appended here (rotated by the runner at 5 MB, keep 1 old file)
	Env        []string // extra environment, KEY=VALUE
}

// Runner starts and stops one Mihomo process at a time.
type Runner interface {
	Start(ctx context.Context, spec Spec) error // returns once the process is spawned
	Stop(ctx context.Context) error             // graceful (SIGINT / CTRL_BREAK), then kill after 5 s
	Running() bool
	// Exited delivers an error when the process exits without Stop being
	// called. The channel is replaced on every Start; read it after Start.
	Exited() <-chan error
}

// ConfigStager is a Runner whose core does not load spec.Config itself:
// the privileged helper runs Mihomo in a directory of its own, on a copy
// of the config it has checked. Before a hot reload such a runner must be
// asked to copy the config again; the path it returns (inside the core's
// work directory) is the one to give the controller, which refuses any
// file outside that directory.
//
// StageConfig returns ErrStageUnsupported when the helper is one from
// before it had a work directory of its own (0.1.3 and older, still
// running the core the app took over after an upgrade): that core runs on
// spec.Config itself and reloads it as it always did.
type ConfigStager interface {
	StageConfig(ctx context.Context, spec Spec) (path string, err error)
}

// ConfigKeeper is implemented by a Runner whose core runs on a copy of the
// config that outlives Lanflow, and that the system may start on it without
// Lanflow (the iOS tunnel). KeptConfig returns the copy that core runs on,
// with its paths as they were in spec.WorkDir: spec.Config may have become
// another one since. It fails when that copy is not known to be what runs.
type ConfigKeeper interface {
	KeptConfig(spec Spec) ([]byte, error)
}

// ErrStageUnsupported: see ConfigStager.
var ErrStageUnsupported = i18n.Error("权限组件不支持预处理配置")

// NewExecRunner returns a Runner that starts Mihomo as the current user.
func NewExecRunner() Runner { return newExecRunner() }

// FindBinary returns the Mihomo binary to use: custom if non-empty (must be
// an executable file), else the bundled one (inside the app bundle's
// Resources / next to the executable / ./bin during development), else ErrNotFound.
func FindBinary(custom string) (string, error) { return findBinary(custom) }

// Version runs `mihomo -v` and returns the version, e.g. "v1.19.33".
func Version(ctx context.Context, bin string) (string, error) { return version(ctx, bin) }

// Validate runs `mihomo -t -d workDir -f config` and returns nil if the
// config is valid, else an error whose message is the core's explanation
// (trimmed to the relevant lines).
func Validate(ctx context.Context, bin, workDir, config string) error {
	return validate(ctx, bin, workDir, config)
}

// ControllerAddress returns the controller endpoint to use for this user:
// a short unix socket path under os.TempDir (macOS paths must stay < 104
// bytes) or a per-user pipe name on Windows.
func ControllerAddress() string { return controllerAddress() }

// Dial connects to a controller endpoint returned by ControllerAddress
// (unix socket or named pipe). Used by package controller.
func Dial(ctx context.Context, address string) (net.Conn, error) { return dial(ctx, address) }

// TrustWorkDir registers a core work directory whose recorded mihomo.pid
// belongs to a core started by the parent Lanflow service (used by child
// processes such as capture-agent on Windows). No-op on non-Windows.
func TrustWorkDir(workDir string) { trustWorkDir(workDir) }

// Manager owns the core lifecycle.
type Manager struct{ m *manager }

// Options configure a Manager.
type Options struct {
	Runner       Runner
	ReadyTimeout time.Duration // default 15 s
	// Ready is called with the controller address and must return nil once
	// the controller answers (the app passes a controller.Client.Version call).
	Ready func(ctx context.Context) error
}

// NewManager returns a Manager.
func NewManager(o Options) *Manager { return &Manager{newManager(o)} }

// Start starts the core with spec and waits until Ready succeeds. Starting
// while running restarts. Concurrent calls are serialized.
func (m *Manager) Start(ctx context.Context, spec Spec) error { return m.m.start(ctx, spec) }

// Adopt takes over a core already running for spec through r (a Runner
// that is an Adopter: the exec runner finds it by the PID file, the
// helper's runner asks the helper), after checking it answers on
// spec.Controller. On failure the process is left running.
func (m *Manager) Adopt(ctx context.Context, spec Spec, r Runner) error {
	return m.m.adopt(ctx, spec, r)
}

// Stop stops the core; no-op when stopped.
func (m *Manager) Stop(ctx context.Context) error { return m.m.stop(ctx) }

// SetRunner switches runner (exec vs privileged helper) for the next Start.
func (m *Manager) SetRunner(r Runner) { m.m.setRunner(r) }

// Running reports whether the core is running.
func (m *Manager) Running() bool { return m.m.running() }

// Crashes delivers an error each time the running core exits unexpectedly.
func (m *Manager) Crashes() <-chan error { return m.m.crashes() }
