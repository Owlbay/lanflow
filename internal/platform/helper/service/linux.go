//go:build linux

package service

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"lanflow/internal/platform/helper/protocol"
)

// Install locations on Linux.
const (
	ServiceName = "lanflow-helper.service"
	HelperDir   = "/usr/local/libexec"
	HelperBin   = HelperDir + "/lanflow-helper"
	CoreBin     = HelperDir + "/lanflow-mihomo"
	ConfigDir   = "/etc/lanflow-helper"
	ConfigPath  = ConfigDir + "/config.json"
	UnitPath    = "/etc/systemd/system/" + ServiceName
	StateDir    = "/var/lib/lanflow-helper"
	LogDir      = "/var/log/lanflow-helper"
	LogPath     = LogDir + "/helper.log"
	PidPath     = StateDir + "/core.pid"
	WorkDir     = StateDir + "/work"
)

const socketWait = 30 * time.Second

// linuxInstaller holds external paths and hooks so Install can be unit
// tested in a temp directory with a fake systemctl.
type linuxInstaller struct {
	helperDir, helperBin, coreBin string
	configDir, configPath         string
	stateDir, unitPath            string
	logDir, logPath               string

	euid       func() int
	self       func() (string, error)
	systemctl  func(ctx context.Context, args ...string) error
	chown      func(path string, uid, gid int) error
	labelExec  func(ctx context.Context, path string) error
	waitSocket func(ctx context.Context, d time.Duration) error
}

func systemInstaller() *linuxInstaller {
	return &linuxInstaller{
		helperDir: HelperDir, helperBin: HelperBin, coreBin: CoreBin,
		configDir: ConfigDir, configPath: ConfigPath,
		stateDir: StateDir, unitPath: UnitPath,
		logDir: LogDir, logPath: LogPath,
		euid: os.Geteuid,
		self: func() (string, error) {
			self, err := os.Executable()
			if err != nil {
				return "", err
			}
			if real, err := filepath.EvalSymlinks(self); err == nil {
				self = real
			}
			return self, nil
		},
		systemctl:  systemctl,
		chown:      os.Chown,
		labelExec:  labelSELinuxExec,
		waitSocket: waitForSocket,
	}
}

// Install copies the helper and verified Mihomo binary into HelperDir,
// writes the config and hardened systemd unit, reloads systemd and starts
// lanflow-helper.service. Must run as root.
func Install(ctx context.Context, o InstallOptions, logf Logf) error {
	return systemInstaller().install(ctx, o, logf)
}

func (in *linuxInstaller) install(ctx context.Context, o InstallOptions, logf Logf) (err error) {
	if in.euid() != 0 {
		return errors.New("安装权限组件需要管理员权限")
	}
	if err := o.check(); err != nil {
		return err
	}
	if _, err := parseUID(o.UID); err != nil {
		return err
	}
	dataDir, err := resolveDataDir(o.DataDir, o.UID)
	if err != nil {
		return err
	}
	if err := checkDowngrade(in.configPath, o); err != nil {
		return err
	}
	self, err := in.self()
	if err != nil {
		return err
	}
	for _, d := range []string{in.helperDir, in.configDir, in.stateDir, in.logDir, filepath.Dir(in.unitPath)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	if err := openDir(in.helperDir); err != nil {
		return err
	}

	var files fileSwap
	defer func() {
		if err != nil {
			files.rollback()
		}
	}()
	stage := func(tmp, dst string) error {
		files.add(tmp, dst)
		return in.chown(tmp, 0, 0)
	}
	label := func(path, name string) {
		if in.labelExec == nil {
			return
		}
		if lerr := in.labelExec(ctx, path); lerr != nil {
			logf("selinux label %s: %v", name, lerr)
		}
	}
	if self != in.helperBin {
		logf("copy %s -> %s", self, in.helperBin)
		tmp, _, err := stageFile(self, in.helperDir, 0o755, "")
		if err != nil {
			return fmt.Errorf("复制权限组件失败: %w", err)
		}
		if err := stage(tmp, in.helperBin); err != nil {
			return err
		}
		label(tmp, in.helperBin)
	} else {
		label(in.helperBin, in.helperBin)
	}
	src := filepath.Clean(o.CoreBin)
	logf("copy %s -> %s (sha256 %s)", src, in.coreBin, o.CoreSHA256)
	tmp, sum, err := stageFile(src, in.helperDir, 0o755, o.CoreSHA256)
	if err != nil {
		return fmt.Errorf("复制 Mihomo 内核失败: %w", err)
	}
	if err := stage(tmp, in.coreBin); err != nil {
		return err
	}
	label(tmp, in.coreBin)
	cfg, err := encodeConfig(Config{
		Version:       ConfigVersion,
		Core:          in.coreBin,
		CoreSource:    src,
		SHA256:        sum,
		DataDir:       dataDir,
		UID:           o.UID,
		HelperVersion: o.Version,
	})
	if err != nil {
		return fmt.Errorf("写入配置失败: %w", err)
	}
	for _, f := range []struct {
		data []byte
		dst  string
		what string
	}{
		{cfg, in.configPath, "配置"},
		{[]byte(systemdUnit(in.helperBin)), in.unitPath, "systemd 服务单元"},
	} {
		tmp, err := stageBytes(filepath.Dir(f.dst), f.data, 0o644)
		if err != nil {
			return fmt.Errorf("写入%s失败: %w", f.what, err)
		}
		if err := stage(tmp, f.dst); err != nil {
			return err
		}
	}
	for _, d := range []string{in.helperDir, in.configDir, in.stateDir} {
		if err := in.chown(d, 0, 0); err != nil {
			return err
		}
	}

	_, statErr := os.Lstat(in.unitPath)
	hadService := statErr == nil
	if hadService {
		if serr := in.systemctl(ctx, "stop", ServiceName); serr != nil {
			logf("stop previous service: %v", serr)
		}
	}
	restore := func() {
		files.rollback()
		if hadService {
			_ = in.systemctl(ctx, "daemon-reload")
			if rerr := in.systemctl(ctx, "start", ServiceName); rerr != nil {
				logf("restore previous helper: %v", rerr)
			} else {
				logf("the previous helper runs again")
			}
		}
	}
	if err := files.commit(); err != nil {
		restore()
		return fmt.Errorf("替换权限组件文件失败: %w", err)
	}
	logStart := logSize(in.logPath)
	if err := in.systemctl(ctx, "daemon-reload"); err != nil {
		restore()
		return fmt.Errorf("重载 systemd 失败: %w", err)
	}
	if err := in.systemctl(ctx, "enable", "--now", ServiceName); err != nil {
		restore()
		return fmt.Errorf("启动 systemd 服务失败: %w", err)
	}
	logf("installed; waiting for socket")
	if err := in.waitSocket(ctx, socketWait); err != nil {
		tail := logTail(in.logPath, logStart, 6)
		logf("the new helper did not start: %s", tail)
		_ = in.systemctl(ctx, "stop", ServiceName)
		restore()
		if tail != "" {
			return fmt.Errorf("%w（helper.log: %s）", err, tail)
		}
		return err
	}
	files.finish()
	if c, err := LoadConfig(in.configPath); err == nil {
		in.registry().prune(c, logf)
	}
	return nil
}

// Register adds a core to the installed helper (registry.register). Must run
// as root.
func Register(_ context.Context, o InstallOptions, keep string, logf Logf) error {
	return systemInstaller().register(o, keep, logf)
}

func (in *linuxInstaller) registry() registry {
	return registry{
		configPath: in.configPath,
		coreBin:    in.coreBin,
		own: func(p string) error {
			if err := in.chown(p, 0, 0); err != nil {
				return err
			}
			if filepath.Dir(p) == filepath.Dir(in.coreBin) && in.labelExec != nil {
				_ = in.labelExec(context.Background(), p)
			}
			return nil
		},
	}
}

func (in *linuxInstaller) register(o InstallOptions, keep string, logf Logf) error {
	if in.euid() != 0 {
		return errors.New("登记内核需要管理员权限")
	}
	if _, err := parseUID(o.UID); err != nil {
		return err
	}
	return in.registry().register(o, keep, logf)
}

// Uninstall disables and stops the systemd service, then removes the unit,
// binaries, configuration, state, socket and logs. Must run as root.
func Uninstall(ctx context.Context, logf Logf) error {
	if os.Geteuid() != 0 {
		return errors.New("移除权限组件需要管理员权限")
	}
	if err := systemctl(ctx, "disable", "--now", ServiceName); err != nil {
		logf("disable service: %v", err)
	}
	var firstErr error
	for _, p := range []string{UnitPath, HelperBin, CoreBin, ConfigPath, PidPath, protocol.SocketPath} {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) && firstErr == nil {
			firstErr = err
		}
	}
	systemInstaller().registry().prune(Config{}, logf)
	_ = os.RemoveAll(ConfigDir)
	_ = os.RemoveAll(StateDir)
	_ = os.RemoveAll(LogDir)
	_ = systemctl(ctx, "daemon-reload")
	return firstErr
}

// systemdUnit renders the hardened systemd service unit for lanflow-helper.
func systemdUnit(helperBin string) string {
	return `[Unit]
Description=Lanflow Privileged TUN Helper
After=network-online.target nftables.service iptables.service
Wants=network-online.target

[Service]
Type=simple
ExecStart=` + helperBin + ` run
Restart=on-failure
RestartSec=2
LimitNOFILE=65536
ProtectSystem=full
ProtectControlGroups=yes
RestrictRealtime=yes
LockPersonality=yes

[Install]
WantedBy=multi-user.target
`
}

// labelSELinuxExec labels an installed executable with SELinux type bin_t so
// systemd (init_t) can execute it under Enforcing policy on distributions such
// as Fedora/RHEL where /usr/local/libexec defaults to usr_t. It is a no-op
// when SELinux is not enabled or chcon is unavailable.
func labelSELinuxExec(ctx context.Context, path string) error {
	if _, err := os.Stat("/sys/fs/selinux/enforce"); err != nil {
		return nil
	}
	chcon, err := exec.LookPath("chcon")
	if err != nil {
		return nil
	}
	out, err := exec.CommandContext(ctx, chcon, "-t", "bin_t", path).CombinedOutput()
	if err != nil {
		return fmt.Errorf("chcon -t bin_t %s: %v: %s", path, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func systemctl(ctx context.Context, args ...string) error {
	out, err := exec.CommandContext(ctx, "systemctl", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemctl %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

func waitForSocket(ctx context.Context, d time.Duration) error {
	deadline := time.Now().Add(d)
	for {
		if fi, err := os.Lstat(protocol.SocketPath); err == nil && fi.Mode()&os.ModeSocket != 0 {
			if c, err := net.DialTimeout("unix", protocol.SocketPath, time.Second); err == nil {
				_ = c.Close()
				return nil
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("权限组件已安装但未在 %d 秒内启动，请查看 %s", int(d/time.Second), LogPath)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// Listen removes any stale socket at protocol.SocketPath and listens with
// mode 0666 so the non-root desktop user can connect; Authorizer enforces
// SO_PEERCRED on every accepted connection before any request is read.
func Listen(uid string) (net.Listener, error) {
	if _, err := parseUID(uid); err != nil {
		return nil, err
	}
	_ = os.Remove(protocol.SocketPath)
	old := syscall.Umask(0o177)
	l, err := net.Listen("unix", protocol.SocketPath)
	syscall.Umask(old)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(protocol.SocketPath, 0o666); err != nil {
		_ = l.Close()
		return nil, err
	}
	return l, nil
}

// Authorizer checks the peer's effective uid (SO_PEERCRED): only the
// installing desktop user or root may send commands.
func Authorizer(uid string) func(net.Conn) error {
	return func(conn net.Conn) error {
		peer, err := PeerUID(conn)
		if err != nil {
			return err
		}
		if fmt.Sprint(peer) != uid && peer != 0 {
			return fmt.Errorf("peer uid %d is not the installing user %s", peer, uid)
		}
		return nil
	}
}

// PeerUID returns the peer UID via Linux SO_PEERCRED.
func PeerUID(conn net.Conn) (uint32, error) {
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return 0, errors.New("not a unix socket")
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return 0, err
	}
	var cred *unix.Ucred
	var cerr error
	if err := raw.Control(func(fd uintptr) {
		cred, cerr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	}); err != nil {
		return 0, err
	}
	if cerr != nil {
		return 0, cerr
	}
	return cred.Uid, nil
}

// Run is the systemd service entry point: load config, reap any orphaned
// Mihomo core, listen on protocol.SocketPath, serve until SIGTERM/SIGINT,
// then gracefully stop Mihomo and remove the socket.
func Run(ctx context.Context, version string, logf Logf) error {
	cfg, err := LoadConfig(ConfigPath)
	if err != nil {
		return err
	}
	policy := NewPolicy(cfg)
	policy.Reload = func() (Config, error) { return LoadConfig(ConfigPath) }
	sup := NewSupervisor(policy)
	sup.Logf = logf
	sup.PidFile = PidPath
	sup.WorkDir = WorkDir
	_ = reapOrphan(PidPath, systemInstaller().registry().managed, systemProcs(), logf) // it is logged; the start of a core says what is in its way

	l, err := Listen(cfg.UID)
	if err != nil {
		return fmt.Errorf("监听 %s 失败: %w", protocol.SocketPath, err)
	}
	own, _ := os.Lstat(protocol.SocketPath)
	if ul, ok := l.(*net.UnixListener); ok {
		ul.SetUnlinkOnClose(false)
	}
	ctx, cancel := signal.NotifyContext(ctx, syscall.SIGTERM, syscall.SIGINT)
	defer cancel()
	srv := &protocol.Server{
		Handler:   NewHandler(sup, version),
		Authorize: Authorizer(cfg.UID),
		Logf:      logf,
	}
	logf("lanflow-helper %s listening on %s for uid %s", version, protocol.SocketPath, cfg.UID)
	err = srv.Serve(ctx, l)
	sup.Shutdown()
	removeOwnSocket(protocol.SocketPath, own)
	return err
}

// CleanupLogDir is a no-op on Linux (Uninstall removes LogDir directly).
func CleanupLogDir() {}
