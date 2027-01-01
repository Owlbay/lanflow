package tunnel

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"lanflow/internal/core"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/tunnel/android"
)

// Android: Lanflow's VpnService (package android) makes the interface, and
// Mihomo runs as a program, libmihomo.so from the app's native libraries,
// on its descriptor. The core's own connections leave the VPN because the
// service leaves the whole app out of it.
//
// MyGo's build keeps native libraries in the APK, uncompressed, rather than
// extract them at install, and an app may not run programs from its data
// (W^X since Android 10). The core runs from the APK itself: Android's
// dynamic linker, run as a program, loads an executable from a path inside
// an APK ("base.apk!/lib/arm64-v8a/libmihomo.so") as it loads libraries
// from there. Where the library was extracted, it runs from there.

func init() { Register(&androidTunnel{runner: &vpnRunner{exited: make(chan error, 1)}}) }

// coreLibrary is Mihomo's file among the app's native libraries, and
// coreInAPK its path inside the APK.
const (
	coreLibrary = "libmihomo.so"
	coreInAPK   = "lib/arm64-v8a/" + coreLibrary
)

// linker runs an executable that lies inside an APK.
const linker = "/system/bin/linker64"

// command runs the core bin with args: bin is a file, or a path inside the
// APK, "<apk>!/<entry>", which the linker loads.
func command(bin string, args ...string) *exec.Cmd {
	if strings.Contains(bin, "!/") {
		return exec.Command(linker, append([]string{bin}, args...)...)
	}
	return exec.Command(bin, args...)
}

// stagedConfig is the config the core runs on, in its work directory:
// spec.Config made to serve the VPN's descriptor (fdConfig).
const stagedConfig = "android-runtime.yaml"

// tunFD is the descriptor the core finds the VPN at: its first extra file.
const tunFD = 3

var (
	vpnOnce sync.Once
	vpnImpl android.VPN
	vpnErr  error
)

// vpn is the VpnService's module, made at first use: at init the host may
// not be ready to answer.
func vpn() (android.VPN, error) {
	vpnOnce.Do(func() { vpnImpl, vpnErr = android.NewVPN() })
	return vpnImpl, vpnErr
}

type androidTunnel struct{ runner *vpnRunner }

func (t *androidTunnel) Runner() core.Runner { return t.runner }

func (t *androidTunnel) Binary() (string, error) {
	v, err := vpn()
	if err != nil {
		return "", err
	}
	if dir, err := v.NativeLibraryDir(); err == nil {
		if bin := filepath.Join(dir, coreLibrary); fileExists(bin) {
			return bin, nil
		}
	}
	apk, err := v.APKPath()
	if err != nil {
		return "", err
	}
	if !apkHas(apk, coreInAPK) {
		return "", fmt.Errorf("%w: %s!/%s", core.ErrNotFound, apk, coreInAPK)
	}
	return apk + "!/" + coreInAPK, nil
}

var _ Permission = (*androidTunnel)(nil)

// VPNState is never VPNOff: another app's VPN gives way as ours starts.
func (t *androidTunnel) VPNState(ctx context.Context) (VPNState, error) {
	v, err := vpn()
	if err != nil {
		return VPNMissing, err
	}
	st, err := v.Permission(ctx)
	if err != nil {
		return VPNMissing, err
	}
	switch st {
	case "allowed":
		return VPNReady, nil
	case "restricted":
		return VPNForbidden, nil
	}
	return VPNMissing, nil
}

func (t *androidTunnel) AskVPN(ctx context.Context) (bool, error) {
	v, err := vpn()
	if err != nil {
		return false, err
	}
	return v.Prepare(context.WithoutCancel(ctx))
}

func (t *androidTunnel) EnableVPN(context.Context) error { return nil }

func (t *androidTunnel) OpenVPNSettings(ctx context.Context) error {
	v, err := vpn()
	if err != nil {
		return err
	}
	return v.OpenVPNSettings(ctx)
}

func fileExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}

// apkHas reports whether the APK holds name, stored uncompressed (which the
// linker needs to map it).
func apkHas(apk, name string) bool {
	z, err := zip.OpenReader(apk)
	if err != nil {
		return false
	}
	defer z.Close()
	for _, f := range z.File {
		if f.Name == name {
			return f.Method == zip.Store
		}
	}
	return false
}

func withDefaultEnv(env []string, key, val string) []string {
	prefix := key + "="
	for _, e := range env {
		if strings.HasPrefix(e, prefix) {
			return env
		}
	}
	return append(env, prefix+val)
}

const cmdTimeout = 30 * time.Second

// versionRe matches the first line of `mihomo -v`, as core does.
var versionRe = regexp.MustCompile(`(?m)^Mihomo(?: Meta)?\s+(\S+)`)

func (t *androidTunnel) Version(ctx context.Context) (string, error) {
	bin, err := t.Binary()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, cmdTimeout)
	defer cancel()
	out, err := run(ctx, command(bin, "-v"))
	if err != nil {
		return "", fmt.Errorf("mihomo -v: %v: %s", err, strings.TrimSpace(out))
	}
	m := versionRe.FindStringSubmatch(out)
	if m == nil {
		return "", fmt.Errorf("mihomo -v: %q", strings.TrimSpace(out))
	}
	v := m[1]
	if v != "" && v[0] >= '0' && v[0] <= '9' {
		v = "v" + v
	}
	return v, nil
}

func (t *androidTunnel) Validate(ctx context.Context, workDir, config string) error {
	bin, err := t.Binary()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, cmdTimeout)
	defer cancel()
	cmd := command(bin, "-t", "-d", workDir, "-f", config)
	cmd.Dir = workDir
	out, err := run(ctx, cmd)
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return errors.New(validateMessage(out))
}

// run runs cmd until it ends or ctx does, and returns its output.
func run(ctx context.Context, cmd *exec.Cmd) (string, error) {
	var buf strings.Builder
	cmd.Stdout, cmd.Stderr = &buf, &buf
	if err := cmd.Start(); err != nil {
		return "", err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return buf.String(), err
	case <-ctx.Done():
		_ = cmd.Process.Kill()
		<-done
		return buf.String(), ctx.Err()
	}
}

// validateMessage keeps the lines of `mihomo -t` that say what is wrong.
func validateMessage(out string) string {
	var keep []string
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		if strings.Contains(l, "level=error") || strings.Contains(l, "level=fatal") || strings.Contains(l, "failed") || strings.Contains(l, "error") {
			keep = append(keep, strings.TrimSpace(l))
		}
	}
	if len(keep) == 0 {
		return strings.TrimSpace(out)
	}
	return strings.Join(keep, "\n")
}

// ControllerAddress keeps core's: a socket in the app's cache directory
// (TMPDIR, which MyGo's host sets), short enough and the app's alone.
func (t *androidTunnel) ControllerAddress() string { return "" }

// vpnRunner brings the VPN up and runs Mihomo on it. It is also a
// core.ConfigStager: a reload must hand the core the rewritten config, or
// the core would drop the VPN's descriptor.
type vpnRunner struct {
	mu       sync.Mutex
	cmd      *exec.Cmd
	done     chan struct{} // closed when the core has exited
	exited   chan error
	stopping bool
	cancel   context.CancelFunc // ends the watch of the VPN's events
	why      error              // set when the VPN went down under the core
	appProxy AppProxyOption
}

const stopGrace = 5 * time.Second

var (
	errVPNRevoked = i18n.Error("VPN 已被关闭（系统设置或其他 VPN 接管）")
	errVPNEnded   = i18n.Error("系统结束了 VPN 服务")
)

// StageConfig writes spec.Config rewritten for the VPN into spec.WorkDir
// and returns its path.
func (r *vpnRunner) StageConfig(_ context.Context, spec core.Spec) (string, error) {
	path, _, err := stage(spec)
	return path, err
}

var _ core.TUNKeeper = (*vpnRunner)(nil)

// KeepsTUN implements core.TUNKeeper.
func (r *vpnRunner) KeepsTUN(runs, next []byte) bool { return keepsFD(runs, next) }

func stage(spec core.Spec) (string, FDInterface, error) {
	src, err := os.ReadFile(spec.Config)
	if err != nil {
		return "", FDInterface{}, err
	}
	out, iface, err := fdConfig(src, tunFD)
	if err != nil {
		return "", FDInterface{}, err
	}
	path := filepath.Join(spec.WorkDir, stagedConfig)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, out, 0o600); err != nil {
		return "", FDInterface{}, err
	}
	if err := os.Rename(tmp, path); err != nil {
		return "", FDInterface{}, err
	}
	return path, iface, nil
}

func (r *vpnRunner) Start(ctx context.Context, spec core.Spec) (err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.runningLocked() {
		return errors.New(i18n.T("Mihomo 内核已在运行，请先停止"))
	}
	if spec.Bin == "" || !filepath.IsAbs(spec.WorkDir) || !filepath.IsAbs(spec.Config) || spec.Controller == "" || !filepath.IsAbs(spec.LogFile) {
		return fmt.Errorf("invalid core spec: %+v", spec)
	}
	v, err := vpn()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(spec.WorkDir, 0o700); err != nil {
		return err
	}
	config, iface, err := stage(spec)
	if err != nil {
		return err
	}
	ok, err := v.Ready(ctx)
	if err != nil {
		return err
	}
	if !ok {
		return core.ErrVPNMissing
	}

	// Watch the VPN before it is up: an event that came before the watch
	// would be lost.
	wctx, cancel := context.WithCancel(context.Background())
	defer func() {
		if err != nil {
			cancel()
			_ = v.Stop()
		}
	}()
	go r.watch(wctx, v)

	appOpt := r.appProxy
	fd, err := v.Start(ctx, android.Config{
		Session:          "Lanflow",
		MTU:              iface.MTU,
		Address4:         iface.Address4,
		Address6:         iface.Address6,
		DNS:              iface.DNS,
		Exclude:          iface.Exclude,
		AppMode:          appOpt.Mode,
		AppPackages:      append([]string(nil), appOpt.Packages...),
		BypassSystemApps: appOpt.BypassSystemApps,
		WakeLock:         appOpt.WakeLock,
	})
	if err != nil {
		return err
	}
	tun := os.NewFile(uintptr(fd), "tun")
	// The core holds the interface from here on: when it exits, the VPN
	// stops carrying traffic, rather than drop it into nothing.
	defer tun.Close()

	if err := os.MkdirAll(filepath.Dir(spec.Controller), 0o700); err != nil {
		return err
	}
	_ = os.Remove(spec.Controller)
	logf, err := openLog(spec.LogFile)
	if err != nil {
		return err
	}
	cmd := command(spec.Bin, "-d", spec.WorkDir, "-f", config, "-ext-ctl-unix", spec.Controller)
	cmd.Dir = spec.WorkDir
	cmd.Env = withDefaultEnv(append(os.Environ(), spec.Env...), "GOMEMLIMIT", "128MiB")
	cmd.Stdout, cmd.Stderr = logf, logf
	cmd.ExtraFiles = []*os.File{tun} // descriptor 3: tunFD
	if err := cmd.Start(); err != nil {
		_ = logf.Close()
		return fmt.Errorf(i18n.T("无法启动 Mihomo 内核 %s：%v"), spec.Bin, err)
	}
	r.cmd = cmd
	r.stopping = false
	r.why = nil
	r.cancel = cancel
	r.done = make(chan struct{})
	r.exited = make(chan error, 1)
	go r.wait(cmd, logf, spec, v, r.done, r.exited)
	return nil
}

// watch ends the core when the VPN goes down under it.
func (r *vpnRunner) watch(ctx context.Context, v android.VPN) {
	for reason, err := range v.Events(ctx) {
		if err != nil {
			return
		}
		r.mu.Lock()
		cmd := r.cmd
		if cmd == nil || r.stopping {
			r.mu.Unlock()
			continue
		}
		switch reason {
		case "stopped":
			r.why = core.ErrUserStop
		case "revoked":
			r.why = fmt.Errorf("%w: %v", core.ErrVPNRevoked, errVPNRevoked)
		default:
			r.why = errVPNEnded
		}
		r.mu.Unlock()
		_ = cmd.Process.Signal(syscall.SIGINT)
	}
}

func (r *vpnRunner) wait(cmd *exec.Cmd, logf *os.File, spec core.Spec, v android.VPN, done chan struct{}, exited chan error) {
	werr := cmd.Wait()
	_ = logf.Close()
	_ = os.Remove(spec.Controller)

	r.mu.Lock()
	stopping, why, cancel := r.stopping, r.why, r.cancel
	if r.cmd == cmd {
		r.cmd = nil
	}
	close(done)
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if stopping {
		return
	}
	_ = v.Stop()
	if why == nil {
		why = exitError(werr, spec.LogFile)
	}
	exited <- why
}

func exitError(werr error, logFile string) error {
	reason := "exit status 0"
	if werr != nil {
		reason = werr.Error()
	}
	msg := fmt.Sprintf(i18n.T("Mihomo 内核意外退出（%s）"), reason)
	if tail := logTail(logFile, 20); tail != "" {
		msg += i18n.T("，最近日志：\n") + tail
	}
	return errors.New(msg)
}

func (r *vpnRunner) Stop(ctx context.Context) error {
	r.mu.Lock()
	cmd, done := r.cmd, r.done
	r.stopping = true
	r.mu.Unlock()
	if cmd != nil {
		_ = cmd.Process.Signal(syscall.SIGINT)
		t := time.NewTimer(stopGrace)
		defer t.Stop()
		select {
		case <-done:
		case <-t.C:
			_ = cmd.Process.Kill()
			<-done
		case <-ctx.Done():
			_ = cmd.Process.Kill()
			<-done
		}
	}
	if v, err := vpn(); err == nil {
		return v.Stop()
	}
	return nil
}

func (r *vpnRunner) Running() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.runningLocked()
}

func (r *vpnRunner) runningLocked() bool {
	if r.cmd == nil {
		return false
	}
	select {
	case <-r.done:
		return false
	default:
		return true
	}
}

func (r *vpnRunner) Exited() <-chan error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.exited
}

// logMax is the size at which the core's log starts over, keeping the
// previous one as <log>.1.
const logMax = 5 << 20

func openLog(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if fi, err := os.Stat(path); err == nil && fi.Size() > logMax {
		_ = os.Rename(path, path+".1")
	}
	return os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
}

// logTail returns the last n lines of the file.
func logTail(path string, n int) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	const max = 8 << 10
	if fi, err := f.Stat(); err == nil && fi.Size() > max {
		_, _ = f.Seek(-max, io.SeekEnd)
	}
	b, _ := io.ReadAll(f)
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// SetAppProxy records the per-app routing and WakeLock configuration for the
// next VPN start; a changed WakeLock also applies to the VPN running now.
func (t *androidTunnel) SetAppProxy(opt AppProxyOption) {
	t.runner.mu.Lock()
	wakeChanged := t.runner.appProxy.WakeLock != opt.WakeLock
	t.runner.appProxy = AppProxyOption{
		Mode:             opt.Mode,
		Packages:         append([]string(nil), opt.Packages...),
		BypassSystemApps: opt.BypassSystemApps,
		WakeLock:         opt.WakeLock,
	}
	t.runner.mu.Unlock()
	if wakeChanged {
		if v, err := vpn(); err == nil {
			_ = v.SetWakeLock(opt.WakeLock)
		}
	}
}

// UpdateNotification formats split proxy/direct speed stats, 60s speed
// history, and updates the Android foreground notification.
func (t *androidTunnel) UpdateNotification(st NotificationStats) {
	v, err := vpn()
	if err != nil {
		return
	}
	modeLabel := modeName(st.Mode)
	title := modeLabel
	if st.Node != "" && st.Mode != model.ModeDirect {
		title = st.Node + " · " + modeLabel
	}
	ns := android.NotifyStats{
		Title:     title,
		Locked:    i18n.T("VPN 已连接"),
		StopLabel: i18n.T("停止"),
		ModeLabel: i18n.Tf("模式：%s", modeLabel),
	}
	if st.ShowSpeed {
		up := st.Up
		if up == 0 {
			up = st.ProxyUp + st.DirectUp
		}
		down := st.Down
		if down == 0 {
			down = st.ProxyDown + st.DirectDown
		}
		downFmt := "↓ " + fmtSpeed(down)
		upFmt := "↑ " + fmtSpeed(up)
		ns.Text = i18n.Tf("代理 ↑%s ↓%s\n直连 ↑%s ↓%s",
			fmtSpeed(st.ProxyUp), fmtSpeed(st.ProxyDown),
			fmtSpeed(st.DirectUp), fmtSpeed(st.DirectDown))
		ns.Summary = downFmt + " · " + upFmt
		ns.DownSpeed = downFmt
		ns.UpSpeed = upFmt
		ns.ProxyLine = i18n.T("代理") + "  ↓ " + fmtSpeed(st.ProxyDown) + "  ↑ " + fmtSpeed(st.ProxyUp)
		ns.DirectLine = i18n.T("直连") + "  ↓ " + fmtSpeed(st.DirectDown) + "  ↑ " + fmtSpeed(st.DirectUp)
		if len(st.UpHistory) > 0 {
			ns.UpHistory = append([]int64(nil), st.UpHistory...)
		}
		if len(st.DownHistory) > 0 {
			ns.DownHistory = append([]int64(nil), st.DownHistory...)
		}
	}
	_ = v.UpdateNotification(ns)
}

func modeName(m model.Mode) string {
	switch m {
	case model.ModeGlobal:
		return i18n.T("全局")
	case model.ModeDirect:
		return i18n.T("直连")
	default:
		return i18n.T("规则")
	}
}

func fmtSpeed(bps int64) string {
	if bps < 0 {
		bps = 0
	}
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case bps >= gb:
		return fmt.Sprintf("%.1f GB/s", float64(bps)/gb)
	case bps >= mb:
		return fmt.Sprintf("%.1f MB/s", float64(bps)/mb)
	case bps >= kb:
		return fmt.Sprintf("%.0f KB/s", float64(bps)/kb)
	default:
		return fmt.Sprintf("%d B/s", bps)
	}
}

// InstalledApps lists applications installed on Android for per-app proxy setup.
func (t *androidTunnel) InstalledApps(ctx context.Context) ([]model.InstalledApp, error) {
	v, err := vpn()
	if err != nil {
		return nil, err
	}
	apps, err := v.InstalledApps(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]model.InstalledApp, len(apps))
	for i, a := range apps {
		out[i] = model.InstalledApp{
			Package: a.Package,
			Label:   a.Label,
			System:  a.System,
		}
	}
	return out, nil
}

// AppIcon fetches the PNG-encoded launcher icon of an installed Android app.
func (t *androidTunnel) AppIcon(ctx context.Context, pkg string) ([]byte, error) {
	v, err := vpn()
	if err != nil {
		return nil, err
	}
	return v.AppIcon(ctx, pkg)
}

// BatteryStatus queries Android battery optimization, power-save and WakeLock state.
func (t *androidTunnel) BatteryStatus(ctx context.Context) (model.AndroidBatteryStatus, error) {
	v, err := vpn()
	if err != nil {
		return model.AndroidBatteryStatus{}, err
	}
	info, err := v.BatteryInfo(ctx)
	if err != nil {
		return model.AndroidBatteryStatus{}, err
	}
	return model.AndroidBatteryStatus{
		Supported:             true,
		IgnoringOptimizations: info.IgnoringOptimizations,
		PowerSaveMode:         info.PowerSaveMode,
		WakeLockActive:        info.WakeLockActive,
	}, nil
}

var notifications = sync.OnceValues(android.NewNotifications)

// ChannelsOff implements AndroidHost.
func (t *androidTunnel) ChannelsOff(ctx context.Context) (off model.AndroidChannels, err error) {
	n, err := notifications()
	if err != nil {
		return off, err
	}
	ids, err := n.Blocked(ctx)
	return model.AndroidChannels{
		ConnOff:   slices.Contains(ids, android.ChannelConn),
		SubsOff:   slices.Contains(ids, android.ChannelSubs),
		StatusOff: slices.Contains(ids, android.ChannelStatus),
	}, err
}

// RequestIgnoreBatteryOptimizations asks Android to exempt Lanflow from battery optimization.
func (t *androidTunnel) RequestIgnoreBatteryOptimizations(ctx context.Context) error {
	v, err := vpn()
	if err != nil {
		return err
	}
	return v.RequestIgnoreBatteryOptimizations(ctx)
}

// Commands yields control commands sent by Android widgets, Quick Settings tiles,
// or notification actions.
func (t *androidTunnel) Commands(ctx context.Context) iter.Seq2[string, error] {
	return func(yield func(string, error) bool) {
		v, err := vpn()
		if err != nil {
			yield("", err)
			return
		}
		for cmd, err := range v.Commands(ctx) {
			if !yield(cmd, err) {
				return
			}
		}
	}
}

// UpdateExternalState pushes proxy state, live speeds, and appearance to
// Android home screen widgets and Quick Settings tiles.
func (t *androidTunnel) UpdateExternalState(st ExternalState) {
	v, err := vpn()
	if err != nil {
		return
	}
	state := "stopped"
	statusLabel := i18n.T("未连接")
	toggleLabel := i18n.T("连接 VPN")
	switch st.Core {
	case model.CoreRunning:
		state = "running"
		statusLabel = i18n.T("已连接")
		toggleLabel = i18n.T("断开 VPN")
	case model.CoreStarting:
		state = "starting"
		statusLabel = i18n.T("正在连接…")
		toggleLabel = i18n.T("断开 VPN")
	case model.CoreError:
		state = "error"
		statusLabel = i18n.T("连接出错")
	}
	node := st.Node
	if st.Mode == model.ModeDirect {
		node = modeName(model.ModeDirect)
	} else if node == "" {
		node = i18n.T("未选择节点")
	}
	app := st.Appearance
	if app == "" {
		app = "system"
	}
	mode := string(st.Mode)
	if mode == "" {
		mode = string(model.ModeRule)
	}
	_ = v.UpdateWidgetState(android.WidgetState{
		State:       state,
		StatusLabel: statusLabel,
		Mode:        mode,
		ModeLabel:   modeName(st.Mode),
		Node:        node,
		UpSpeed:     fmtSpeed(st.Up),
		DownSpeed:   fmtSpeed(st.Down),
		Appearance:  app,
		Title:       "Lanflow",
		ToggleLabel: toggleLabel,
		IdleHint:    i18n.T("点击按钮开启代理"),
	})
}

// InstallAPK verifies the downloaded APK and launches Android's system package
// installer.
func (t *androidTunnel) InstallAPK(ctx context.Context, path string) error {
	v, err := vpn()
	if err != nil {
		return err
	}
	if err := v.InstallAPK(ctx, path); err != nil {
		return mapInstallAPKError(err)
	}
	return nil
}

func mapInstallAPKError(err error) error {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "ERR_PERMISSION_DENIED"):
		return ErrInstallPermission
	case strings.Contains(msg, "ERR_SIGNATURE_MISMATCH"):
		return i18n.Error("安装包签名与当前版本不一致，无法直接覆盖更新；请先备份设置后卸载重装")
	case strings.Contains(msg, "ERR_PACKAGE_MISMATCH"):
		return i18n.Error("安装包与当前版本包名不一致（如调试版与正式版），无法直接覆盖更新")
	case strings.Contains(msg, "ERR_DOWNGRADE"):
		return i18n.Error("安装包版本号低于当前版本，无法降级安装")
	case strings.Contains(msg, "ERR_INVALID_APK"):
		return i18n.Error("安装包文件无效或已损坏，请重新下载")
	default:
		return err
	}
}
