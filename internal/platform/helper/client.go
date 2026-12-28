package helper

//lint:file-ignore U1000 some of this file is used on other platforms only.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"lanflow/internal/core"
	"lanflow/internal/i18n"
	"lanflow/internal/platform/helper/protocol"
)

// dialHelper connects to the helper endpoint; tests replace it.
var dialHelper protocol.Dialer = platformDial

func newClient() *protocol.Client {
	return &protocol.Client{Dial: func(ctx context.Context) (net.Conn, error) { return dialHelper(ctx) }}
}

// pingTimeout bounds Installed.
const pingTimeout = 3 * time.Second

// ExpectedVersion is the helper version this app requires. It can be set
// at build time (-ldflags "-X lanflow/internal/platform/helper.ExpectedVersion=1.2.3");
// otherwise it is learned from the bundled helper binary (SetBundledHelper,
// or Install's HelperBin). While unknown, or for "dev" builds, only the
// protocol version is compared.
var ExpectedVersion string

var (
	learnedMu      sync.Mutex
	learnedVersion string
)

// Errors returned by Check and Install.
var (
	// ErrNotRunning: nothing answers on the helper endpoint.
	ErrNotRunning = i18n.Error("权限组件未安装或未运行")
	// ErrProtocolMismatch: the helper speaks another protocol version.
	ErrProtocolMismatch = i18n.Error("权限组件协议版本与应用不一致，请重新安装权限组件")
	// ErrVersionMismatch: the helper is another release than the app ships.
	ErrVersionMismatch = i18n.Error("权限组件版本与应用不一致，请重新安装权限组件")
	// ErrCoreMismatch: the helper runs another core than the app's, which an
	// update of the app or of its core file replaced.
	ErrCoreMismatch = i18n.Error("权限组件登记的 Mihomo 内核与当前内核不一致，请重新安装权限组件")
	// ErrDowngrade: Install would replace a newer helper with an older one.
	ErrDowngrade = i18n.Error("已安装的权限组件比 Lanflow 自带的新，请更新 Lanflow，或先卸载权限组件再重新安装")
	// ErrCannotRegister: the helper that runs takes no further core; Install
	// replaces it.
	ErrCannotRegister = i18n.Error("要重新安装权限组件，才能在 TUN 模式中使用这个内核")
)

// VersionError carries both versions; it matches ErrVersionMismatch or
// ErrDowngrade with errors.Is.
type VersionError struct {
	Kind      error
	Installed string
	Bundled   string
}

func (e *VersionError) Error() string {
	return i18n.Tf("%v（已安装 %s，应用自带 %s）", e.Kind, e.Installed, e.Bundled)
}

func (e *VersionError) Unwrap() error { return e.Kind }

func expectedVersion() string {
	if ExpectedVersion != "" {
		return ExpectedVersion
	}
	learnedMu.Lock()
	defer learnedMu.Unlock()
	return learnedVersion
}

// versionTimeout bounds `lanflow-helper version`.
const versionTimeout = 5 * time.Second

// helperVersionOf runs `bin version` (unprivileged) and parses the
// output; tests replace it.
var helperVersionOf = func(ctx context.Context, bin string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, versionTimeout)
	defer cancel()
	out, err := versionCommand(ctx, bin).Output()
	if err != nil {
		return "", err
	}
	v, ok := protocol.ParseVersionLine(string(out))
	if !ok {
		return "", fmt.Errorf(i18n.T("无法识别权限组件版本: %q"), strings.TrimSpace(string(out)))
	}
	return v, nil
}

// learnBundledVersion reads the version of the helper shipped with the
// app and remembers it as the required version.
func learnBundledVersion(ctx context.Context, bin string) (string, error) {
	v, err := helperVersionOf(ctx, bin)
	if err != nil {
		return "", err
	}
	learnedMu.Lock()
	learnedVersion = v
	learnedMu.Unlock()
	return v, nil
}

// ping asks the helper for its identity.
func ping(ctx context.Context) (protocol.Response, error) {
	ctx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	resp, err := newClient().Call(ctx, protocol.Request{Op: protocol.OpPing})
	if err != nil {
		return resp, err
	}
	if !resp.OK {
		return resp, resp.Err()
	}
	return resp, nil
}

// check reports whether the helper answers with this app's protocol and
// (when known and comparable) its version.
func check(ctx context.Context) error {
	_, err := identify(ctx)
	return err
}

// identify is check with what the helper says of itself.
func identify(ctx context.Context) (protocol.Response, error) {
	resp, err := ping(ctx)
	if err != nil {
		if isTransport(err) {
			return resp, fmt.Errorf("%w: %w", ErrNotRunning, err) // keeps a timeout visible (errors.As net.Error)
		}
		// An old helper refuses our request version with an error
		// response.
		return resp, fmt.Errorf("%w: %v", ErrProtocolMismatch, i18n.Foreign(err))
	}
	if resp.Protocol != protocol.Version {
		return resp, fmt.Errorf(i18n.T("%w（权限组件协议 %d，应用协议 %d）"), ErrProtocolMismatch, resp.Protocol, protocol.Version)
	}
	want := expectedVersion()
	if c, ok := protocol.CompareVersions(resp.Version, want); ok && c < 0 {
		return resp, &VersionError{Kind: ErrVersionMismatch, Installed: resp.Version, Bundled: want}
	}
	return resp, nil
}

func installed(ctx context.Context) bool { return check(ctx) == nil }

// reachable reports whether anything answers a ping, whatever its version.
func reachable(ctx context.Context) bool {
	_, err := ping(ctx)
	return err == nil || !isTransport(err)
}

// checkDowngrade learns the bundled helper's version and refuses to
// replace a running helper that is newer.
func checkDowngrade(ctx context.Context, helperBin string) error {
	bundled, verr := learnBundledVersion(ctx, helperBin)
	resp, err := ping(ctx)
	if err != nil && resp.Protocol > protocol.Version {
		return ErrDowngrade // it refuses the request, and names no version of its own
	}
	if verr != nil || err != nil {
		// Nothing to compare; the root installer still checks the recorded
		// version.
		return nil
	}
	if c, ok := protocol.CompareVersions(resp.Version, bundled); ok && c > 0 {
		return &VersionError{Kind: ErrDowngrade, Installed: resp.Version, Bundled: bundled}
	}
	return nil
}

// waitInstalled polls ping until it answers or d elapses.
//
// Like waitUninstalled it does not end with ctx: the user has agreed and it is
// done, whatever has become of who asked.
func waitInstalled(ctx context.Context, d time.Duration) error {
	ctx = context.WithoutCancel(ctx)
	deadline := time.Now().Add(d)
	for {
		if installed(ctx) {
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New(i18n.T("权限组件已安装但没有响应，请稍后重试或重新安装"))
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// uninstallWait is for a helper that still answers after its uninstall: as
// long as one gets to end (service, exitWait and what follows).
const uninstallWait = 30 * time.Second

// waitUninstalled polls until ping stops answering.
func waitUninstalled(ctx context.Context, d time.Duration) error {
	ctx = context.WithoutCancel(ctx)
	deadline := time.Now().Add(d)
	for reachable(ctx) {
		if time.Now().After(deadline) {
			return errors.New(i18n.T("权限组件仍在运行，移除可能未完成"))
		}
		time.Sleep(300 * time.Millisecond)
	}
	return nil
}

// runner is the core.Runner that drives Mihomo through the helper.
type runner struct {
	c            *protocol.Client
	pollInterval time.Duration
	callTimeout  time.Duration
	stall        time.Duration // pollStallLimit when zero (tests shorten it)
	statusWait   time.Duration // one status poll; 3 s when zero
	waitTimeout  time.Duration // OpWait server-side wait; pollWaitTimeout when zero

	mu      sync.Mutex
	running bool
	exited  chan error
	cancel  context.CancelFunc
}

func newRunner() core.Runner {
	return &runner{c: newClient(), pollInterval: time.Second, callTimeout: 30 * time.Second, exited: make(chan error, 1)}
}

func toWire(s core.Spec) *protocol.Spec {
	return &protocol.Spec{Bin: s.Bin, WorkDir: s.WorkDir, Config: s.Config, Controller: s.Controller, LogFile: s.LogFile, Env: s.Env}
}

func (r *runner) withTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, r.callTimeout)
}

// Start asks the helper to spawn Mihomo and begins polling its status.
func (r *runner) Start(ctx context.Context, spec core.Spec) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stopPollingLocked()
	cctx, cancel := r.withTimeout(ctx)
	defer cancel()
	// The same core at another path (the app was moved): the helper knows its
	// own copy by its path.
	if copied := registeredCore(cctx, r.c, spec.Bin); copied != "" {
		spec.Bin = copied
	}
	if _, err := r.c.Call(cctx, protocol.Request{Op: protocol.OpStart, Spec: toWire(spec)}); err != nil {
		return wrapTransport(err)
	}
	r.running = true
	r.exited = make(chan error, 1)
	pctx, pcancel := context.WithCancel(context.Background())
	r.cancel = pcancel
	go r.poll(pctx, r.exited)
	return nil
}

// StageConfig asks the helper to copy spec.Config into its own work
// directory again and returns the copy's path, which is what the running
// core can reload (core.ConfigStager).
func (r *runner) StageConfig(ctx context.Context, spec core.Spec) (string, error) {
	cctx, cancel := r.withTimeout(ctx)
	defer cancel()
	resp, err := r.c.Call(cctx, protocol.Request{Op: protocol.OpStage, Spec: toWire(spec)})
	if err != nil {
		if !isTransport(err) && strings.Contains(err.Error(), unknownOpText) {
			return "", fmt.Errorf("%w: %v", core.ErrStageUnsupported, i18n.Foreign(err))
		}
		return "", wrapTransport(err)
	}
	if resp.ConfigPath == "" {
		return "", errors.New(i18n.T("权限组件没有返回配置路径，请重新安装权限组件"))
	}
	return resp.ConfigPath, nil
}

// unknownOpText is how a helper answers an op it does not have (service.
// NewHandler, unchanged since the first release): the only sign that the
// helper is older than OpStage, since the protocol version is the same.
const unknownOpText = "未知操作"

// Adopt takes over the Mihomo the helper runs already (started for a
// Lanflow service that has since crashed): it only begins polling.
func (r *runner) Adopt(ctx context.Context, spec core.Spec) error {
	running, err := coreRunning(ctx, r.c, spec.WorkDir)
	if err != nil {
		return wrapTransport(err)
	}
	if !running {
		return core.ErrNothingToAdopt
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stopPollingLocked()
	r.running = true
	r.exited = make(chan error, 1)
	pctx, pcancel := context.WithCancel(context.Background())
	r.cancel = pcancel
	go r.poll(pctx, r.exited)
	return nil
}

// Release forgets an adopted core without stopping it.
func (r *runner) Release() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stopPollingLocked()
	r.running = false
}

// coreRunning asks the helper whether it runs Mihomo for workDir. A core
// the helper started for another work directory (another data directory:
// a second install, a test) is not this caller's: taking it over or
// stopping it would end somebody else's proxy. A helper that does not say
// (before 0.1.8) or an empty workDir counts as a match.
func coreRunning(ctx context.Context, c *protocol.Client, workDir string) (bool, error) {
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	resp, err := c.Call(cctx, protocol.Request{Op: protocol.OpStatus})
	if err != nil {
		return false, err
	}
	if !resp.OK {
		return false, resp.Err()
	}
	return resp.Running && sameWorkDir(resp.WorkDir, workDir), nil
}

// sameWorkDir compares the work directory the helper reports with ours;
// the helper's has its symlinks resolved.
func sameWorkDir(reported, ours string) bool {
	if reported == "" || ours == "" {
		return true
	}
	if r, err := filepath.EvalSymlinks(ours); err == nil {
		ours = r
	}
	reported, ours = filepath.Clean(reported), filepath.Clean(ours)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(reported, ours)
	}
	return reported == ours
}

// Stop stops polling (so no spurious Exited is delivered) and asks the
// helper to stop Mihomo.
func (r *runner) Stop(ctx context.Context) error {
	r.mu.Lock()
	r.stopPollingLocked()
	wasRunning := r.running
	r.running = false
	r.mu.Unlock()
	cctx, cancel := r.withTimeout(ctx)
	defer cancel()
	if _, err := r.c.Call(cctx, protocol.Request{Op: protocol.OpStop}); err != nil {
		if !wasRunning && isTransport(err) {
			// Nothing was started through this runner and the helper is
			// not reachable: there is nothing to stop.
			return nil
		}
		return wrapTransport(err)
	}
	return nil
}

func (r *runner) Running() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.running
}

func (r *runner) Exited() <-chan error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.exited
}

func (r *runner) stopPollingLocked() {
	if r.cancel != nil {
		r.cancel()
		r.cancel = nil
	}
}

// pollStallLimit is how long poll waits out a helper that accepts but does
// not answer (a stalled machine: the VM froze ~10 s at a time) before
// reporting the core's state unknown. A helper that refuses connections
// is reported after three polls.
const pollStallLimit = 30 * time.Second

// pollWaitTimeout is how long OpWait asks the helper to block before
// answering with the running status. It is strictly less than
// protocol.Server's 30 s exchange timeout and half of pollStallLimit.
const pollWaitTimeout = 15 * time.Second

// poll monitors the core over a single verified persistent connection and
// reports an exit once on ch: the core exited, or the helper is unreachable
// (three refused polls) or silent for pollStallLimit.
//
// It prefers OpWait so the helper pushes exits promptly without polling; if an
// older helper answers unknownOpText ("未知操作"), poll latches noWait and falls
// back to OpStatus on the same verified connection. On any I/O error, EOF, or
// timeout, the connection is closed immediately so the next tick dials and
// re-verifies a fresh endpoint.
func (r *runner) poll(ctx context.Context, ch chan error) {
	var conn *protocol.Conn
	closeConn := func() {
		if conn != nil {
			_ = conn.Close()
			conn = nil
		}
	}
	defer closeConn()

	sleep := func(d time.Duration) bool {
		if d <= 0 {
			return ctx.Err() == nil
		}
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return false
		case <-t.C:
			return true
		}
	}

	failures := 0
	lastOK := time.Now()
	noWait := false
	nextDelay := r.pollInterval
	for {
		if !sleep(nextDelay) {
			return
		}
		nextDelay = r.pollInterval

		statusWait := r.statusTimeout()
		if conn == nil {
			dctx, dcancel := context.WithTimeout(ctx, statusWait)
			c, err := r.c.DialConn(dctx)
			dcancel()
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				if !r.recordPollError(&failures, lastOK, err, ctx, ch) {
					return
				}
				continue
			}
			conn = c
		}

		var (
			resp  protocol.Response
			err   error
			start = time.Now()
		)
		if !noWait {
			waitDur := r.waitDuration()
			cctx, cancel := context.WithTimeout(ctx, waitDur+statusWait)
			resp, err = conn.Call(cctx, protocol.Request{Op: protocol.OpWait, WaitTimeout: waitDur})
			cancel()
			if ctx.Err() != nil {
				return
			}
			if err != nil && !isTransport(err) && strings.Contains(err.Error(), unknownOpText) {
				noWait = true
				cctx, cancel = context.WithTimeout(ctx, statusWait)
				resp, err = conn.Call(cctx, protocol.Request{Op: protocol.OpStatus})
				cancel()
				if ctx.Err() != nil {
					return
				}
			}
		} else {
			cctx, cancel := context.WithTimeout(ctx, statusWait)
			resp, err = conn.Call(cctx, protocol.Request{Op: protocol.OpStatus})
			cancel()
			if ctx.Err() != nil {
				return
			}
		}

		if err != nil {
			closeConn()
			if !r.recordPollError(&failures, lastOK, err, ctx, ch) {
				return
			}
			continue
		}

		if resp.Running {
			failures = 0
			lastOK = time.Now()
			if !noWait {
				if elapsed := time.Since(start); elapsed >= r.pollInterval {
					nextDelay = 0
				} else {
					nextDelay = r.pollInterval - elapsed
				}
			}
			continue
		}

		var exit error
		if resp.ExitError != "" {
			exit = i18n.Foreign(errors.New(resp.ExitError))
		} else {
			exit = errors.New(i18n.T("Mihomo 已退出"))
		}
		r.reportExit(ctx, ch, exit)
		return
	}
}

func (r *runner) recordPollError(failures *int, lastOK time.Time, err error, ctx context.Context, ch chan error) bool {
	*failures++
	stalled := errors.Is(err, context.DeadlineExceeded) || isTimeoutErr(err)
	if stalled && time.Since(lastOK) < r.stallLimit() || !stalled && *failures < 3 {
		return true
	}
	exit := fmt.Errorf(i18n.T("权限组件无响应，%w: %w"), core.ErrStateUnknown, i18n.Foreign(err))
	r.reportExit(ctx, ch, exit)
	return false
}

func (r *runner) reportExit(ctx context.Context, ch chan error, exit error) {
	r.mu.Lock()
	if ctx.Err() == nil {
		r.running = false
		r.cancel = nil
	}
	r.mu.Unlock()
	if ctx.Err() == nil {
		select {
		case ch <- exit:
		default:
		}
	}
}

func (r *runner) statusTimeout() time.Duration {
	if r.statusWait > 0 {
		return r.statusWait
	}
	return 3 * time.Second
}

func (r *runner) waitDuration() time.Duration {
	if r.waitTimeout > 0 {
		return r.waitTimeout
	}
	d := pollWaitTimeout
	if max := r.stallLimit() / 2; max > 0 && d > max {
		d = max
	}
	return d
}

// wrapTransport turns a connection failure into a user-facing message;
// application errors, which the helper words in Chinese, are translated.
func wrapTransport(err error) error {
	if isTransport(err) {
		return fmt.Errorf(i18n.T("无法连接权限组件，请重新安装权限组件后再启用 TUN 模式（%v）"), err)
	}
	return i18n.Foreign(err)
}

func isTransport(err error) bool {
	if err == nil {
		return false
	}
	var ne net.Error
	var opErr *net.OpError
	return errors.As(err, &opErr) || errors.As(err, &ne) ||
		errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) ||
		errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, net.ErrClosed) || isPlatformTransport(err)
}

func (r *runner) stallLimit() time.Duration {
	if r.stall > 0 {
		return r.stall
	}
	return pollStallLimit
}

// isTimeoutErr reports whether err is a network timeout.
func isTimeoutErr(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// helperOutput is why an elevated command failed. The helper prints its log
// and then "lanflow-helper: <Chinese text>", which is translated; osascript
// puts its own words before all of that and the exit status, " (1)", after it.
// Without that line it is the last one.
func helperOutput(out string) string {
	out = strings.TrimSpace(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(out)) // osascript ends lines with \r
	if at := helperErrorRe.FindAllStringIndex(out, -1); at != nil {
		return i18n.Message(exitStatusRe.ReplaceAllString(out[at[len(at)-1][1]:], ""))
	}
	return strings.TrimSpace(out[strings.LastIndex(out, "\n")+1:])
}

var (
	// helperErrorRe is the begin of that line. The log of the service, quoted in
	// one, may contain the same words.
	helperErrorRe = regexp.MustCompile(`(?m)^(?:\d+:\d+: .*?: )?lanflow-helper: `)
	exitStatusRe  = regexp.MustCompile(` \(-?\d+\)$`)
)
