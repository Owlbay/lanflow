package split

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync/atomic"
	"time"

	"lanflow/internal/app/remote"
	"lanflow/internal/i18n"
	"lanflow/internal/platform/helper/protocol"
	"lanflow/internal/rpc"
)

// Start runs exe with args as a process of its own: it outlives the
// caller (a new session on Unix, a detached process on Windows), with the
// caller's environment (LANFLOW_FAKE, LANFLOW_SOCKET) and no terminal.
func Start(exe string, args ...string) (int, error) {
	return start(exe, detachService, args...)
}

func start(exe string, detach func(*exec.Cmd), args ...string) (int, error) {
	cmd := exec.Command(exe, args...)
	cmd.Env = os.Environ()
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, nil, nil
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	pid := cmd.Process.Pid
	go func() { _ = cmd.Wait() }() // reap it should it end while we run
	return pid, nil
}

// StartService starts the service process of exe and returns its pid.
func StartService(exe string, login bool) (int, error) {
	args := []string{ServiceFlag}
	if login {
		args = append(args, LoginFlag)
	}
	return start(exe, detachService, args...)
}

// StartWindow starts a window process of exe that opens open ("" =
// nothing in particular).
func StartWindow(exe, open string) error {
	var args []string
	if open != "" {
		args = append(args, OpenFlag+open)
	}
	_, err := start(exe, detachWindow, args...)
	return err
}

// ReadTimeout bounds every read of the window (on its main thread): a
// service that stops answering shows as empty data, not a frozen window.
const ReadTimeout = 3 * time.Second

// ConnectOptions describe the window's connection to the service.
type ConnectOptions struct {
	DataDir string
	Version string
	// Attach is passed to AttachUI: what an existing window should open
	// when this process turns out to be the second one.
	Attach string
	// Start starts the service process when it is not running.
	Start func() error
	// Wait is how long to wait for a service started here (default 20 s).
	Wait time.Duration
	// Cleanup runs after an older service was ended (and before the new
	// one starts): what the old one left behind, e.g. a core it could not
	// stop (app.StopLeftovers). nil = nothing.
	Cleanup func()
	// Stop bounds ending an older service (StopService); zero takes the
	// defaults.
	Stop StopOptions
	// OnUI, OnState and Hold go to the client (remote.Options.OnUI,
	// remote.Reconnect).
	OnUI    func(rpc.UICommand)
	OnState func(up bool, err error)
	Hold    func() bool
	// OnRefused, unless nil, is told of each attempt to reconnect that the
	// service pid refused, for its protocol version or as another copy of
	// Lanflow. version is its own, "" for one too old to say.
	OnRefused func(pid int, version string)
	// NeedsReplace, when set, checks whether a running service PID should
	// be replaced (e.g. a non-elevated service when the window is elevated).
	NeedsReplace func(pid int) bool
	// KeepOthers: never end a service another executable runs; Connect
	// returns an *OtherCopyError instead (development builds).
	KeepOthers bool

	replaced bool // an older service was replaced already (Connect)
}

// ErrNotSplit: the serving process is a single-process Lanflow (an older
// version, or LANFLOW_SINGLE) and showed its own window.
var ErrNotSplit = i18n.Error("Lanflow 以单进程方式运行，已显示它自己的窗口")

// dial is remote.Dial; tests replace it.
var dial = remote.Dial

// Connect connects the window process to the service, starting the
// service first when it is not running, and attaches as the window. The
// result says Forwarded when another window process exists and was asked
// to show instead: the caller should then exit.
func Connect(ctx context.Context, o ConnectOptions) (*remote.Client, rpc.AttachResult, error) {
	if o.Wait == 0 {
		o.Wait = 20 * time.Second
	}
	// replacing holds the client's reconnect loop while Connect ends an
	// older service: that service going away must not make the loop start
	// a service of its own (Reconnect.Start), which would race the one
	// Connect starts next for the socket, two services starting at once.
	var replacing atomic.Bool
	hold := o.Hold
	ro := remote.Options{DataDir: o.DataDir, Client: rpc.KindUI, Version: o.Version, Cache: true, Incremental: true, OnUI: o.OnUI,
		ReadTimeout: ReadTimeout,
		Reconnect: &remote.Reconnect{
			Start:   o.Start,
			OnState: o.OnState,
			OnFail: func(err error) {
				if e, ok := refused(err); ok && o.OnRefused != nil {
					o.OnRefused(e.PID, e.Version)
				}
			},
			Hold: func() bool { return replacing.Load() || hold != nil && hold() },
			// After a reconnect the window attaches again; a window that
			// another process took over meanwhile is not expected (the
			// service only forwards while this one is attached).
			Ready: func(c *remote.Client, conn *rpc.Conn) error {
				_, err := c.AttachUI(conn, "")
				return err
			},
		}}
	c, err := dial(ctx, ro)
	if errors.Is(err, rpc.ErrNotRunning) && o.Start != nil {
		if err := o.Start(); err != nil {
			return nil, rpc.AttachResult{}, fmt.Errorf(i18n.T("无法启动 Lanflow 后台服务: %w"), err)
		}
		deadline := time.Now().Add(o.Wait)
		for {
			c, err = dial(ctx, ro)
			if err == nil || !errors.Is(err, rpc.ErrNotRunning) || time.Now().After(deadline) {
				break
			}
			select {
			case <-ctx.Done():
				return nil, rpc.AttachResult{}, ctx.Err()
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	if pid, ok := protocolMismatch(err); ok && o.Start != nil && !o.replaced {
		// A service of another protocol version (an update replaced the
		// app while it ran): end it and start ours, once. Should the one
		// started here not match either (the executable on disk is not
		// the version of this window), the handshake error is returned
		// instead of ending and starting services for ever.
		if err := o.replace(pid, nil); err != nil {
			return nil, rpc.AttachResult{}, err
		}
		o.replaced = true
		return Connect(ctx, o)
	}
	if err != nil {
		return nil, rpc.AttachResult{}, err
	}
	if pid, ok := olderService(c, o); ok {
		// The app was updated while the service ran: the window is the
		// new version, the service still the old one. End it and start
		// the new one, once.
		// It is asked to quit as 退出 Lanflow does first: it then restores the
		// system proxy and stops the core (on Windows, Terminate could not
		// let it).
		quit := func() error { return c.QuitService() }
		replacing.Store(true)
		err := o.replace(pid, quit)
		c.Close()
		if err != nil {
			return nil, rpc.AttachResult{}, err
		}
		o.replaced = true
		return Connect(ctx, o)
	}
	if o.NeedsReplace != nil && o.Start != nil && !o.replaced && c.Conn() != nil {
		if pid := c.Conn().Welcome().PID; pid > 0 && pid != os.Getpid() && o.NeedsReplace(pid) {
			quit := func() error { return c.QuitService() }
			replacing.Store(true)
			err := o.replace(pid, quit)
			c.Close()
			if err != nil {
				return nil, rpc.AttachResult{}, err
			}
			o.replaced = true
			return Connect(ctx, o)
		}
	}
	res, err := c.AttachUI(nil, o.Attach)
	if err != nil {
		c.Close()
		var re *rpc.Error
		if errors.As(err, &re) && re.Code == rpc.CodeNoMethod {
			return nil, rpc.AttachResult{}, ErrOldService
		}
		return nil, rpc.AttachResult{}, err
	}
	if res.Forwarded {
		c.Close()
		if !res.Split {
			return nil, res, ErrNotSplit
		}
	}
	return c, res, nil
}

// ErrOldService: a Lanflow from before the split serves the local
// interface (it has the window ops missing); it must be quit first.
var ErrOldService = i18n.Error("另一个旧版本的 Lanflow 正在运行：请先退出它，再打开 Lanflow")

// OldServiceText is ErrOldService for the user, translated.
func OldServiceText() string {
	return i18n.T("另一个旧版本的 Lanflow 正在运行：请先退出它，再打开 Lanflow")
}

// olderService reports the pid of a service older than this window (an
// update replaced the app while it ran), which Connect replaces: only with
// a Start to bring up the new one, and once per Connect.
func olderService(c *remote.Client, o ConnectOptions) (int, bool) {
	if o.Start == nil || o.replaced {
		return 0, false
	}
	conn := c.Conn()
	if conn == nil {
		return 0, false
	}
	w := conn.Welcome()
	if w.PID <= 0 || w.PID == os.Getpid() {
		return 0, false
	}
	if cmp, ok := protocol.CompareVersions(w.Version, o.Version); ok && cmp < 0 {
		return w.PID, true
	}
	return 0, false
}

// protocolMismatch reports a handshake refused for the protocol version,
// with the serving process.
func protocolMismatch(err error) (int, bool) {
	e, ok := refused(err)
	return e.PID, ok
}

func refused(err error) (rpc.ErrorData, bool) {
	var re *rpc.Error
	if errors.As(err, &re) && re.Code == rpc.CodeHandshake && re.Data != nil && re.Data.Kind == "protocol" && re.Data.PID > 0 {
		return *re.Data, true
	}
	return rpc.ErrorData{}, false
}

// Program is an executable file as it was when a process started, which an
// update may replace later.
type Program struct{ file os.FileInfo }

// ThisProgram is the one at exe, called as this process starts.
func ThisProgram(exe string) Program {
	fi, err := os.Stat(exe)
	if err != nil {
		return Program{}
	}
	os.SameFile(fi, fi) // on Windows this looks up now which file it is
	return Program{fi}
}

// OfService is the executable the service pid runs, to open a window of its
// version with; "" when that is unknown or gone. same: it is p's file still, as
// an older version was put in the place of the service's.
func (p Program) OfService(pid int) (exe string, same bool) {
	if pid <= 0 {
		return "", false
	}
	exe, _ = rpc.SameProgram(pid)
	fi, err := os.Stat(exe)
	if err != nil {
		return "", false
	}
	return exe, p.is(fi)
}

func (p Program) is(fi os.FileInfo) bool {
	return p.file != nil && os.SameFile(p.file, fi) && p.file.Size() == fi.Size() && p.file.ModTime().Equal(fi.ModTime())
}

// replace ends the older service pid (StopService, asking it with quit
// first when there is a way to) and cleans up after it.
func (o ConnectOptions) replace(pid int, quit func() error) error {
	if o.KeepOthers {
		if err := otherCopy(pid, nil); err != nil {
			return err
		}
	}
	so := o.Stop
	so.Quit = quit
	if err := StopService(pid, so); err != nil {
		return fmt.Errorf(i18n.T("无法结束旧的 Lanflow 后台服务: %w"), err)
	}
	if o.Cleanup != nil {
		o.Cleanup()
	}
	return nil
}

// NoServiceText says, translated, that the window cannot reach a service
// that runs.
func NoServiceText(err error) string {
	return i18n.Tf("Lanflow 后台服务正在运行，但无法连接（%s）。请在活动监视器或任务管理器中结束 Lanflow 后再打开。", err.Error())
}
