//go:build !windows

package rpc

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"time"

	"lanflow/internal/i18n"
)

// Endpoint is the socket path for the data directory: <dataDir>/run/
// lanflow.sock, or $LANFLOW_SOCKET when set (tests, development).
func Endpoint(dataDir string) string {
	if v := os.Getenv("LANFLOW_SOCKET"); v != "" {
		return v
	}
	return defaultEndpoint(dataDir)
}

func defaultEndpoint(dataDir string) string {
	return filepath.Join(dataDir, "run", "lanflow.sock")
}

// FakeEndpoint is the socket of the fake backend (LANFLOW_FAKE=1), apart
// from the one the real service uses.
func FakeEndpoint() string {
	return filepath.Join(os.TempDir(), fmt.Sprintf("lanflow-fake-%d.sock", os.Getuid()))
}

// Listen creates the socket: its directory 0700 and owned by the current
// user, the socket 0600. A socket another process still serves is left
// alone (ErrInUse); a stale one is replaced. Accepted connections from
// another user are closed at once (LOCAL_PEERCRED / SO_PEERCRED).
func Listen(dataDir string) (net.Listener, error) {
	path := Endpoint(dataDir)
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if os.Getenv("LANFLOW_SOCKET") == "" {
		if err := checkRunDir(dir); err != nil {
			return nil, err
		}
	}
	if _, err := os.Lstat(path); err == nil {
		if c, err := net.DialTimeout("unix", path, 500*time.Millisecond); err == nil {
			_ = c.Close()
			return nil, ErrInUse
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = l.Close()
		return nil, err
	}
	return &peerListener{Listener: l}, nil
}

// checkRunDir requires the socket's directory to be a real directory of
// the current user, and makes it private. ($LANFLOW_SOCKET, for tests and
// development, may point anywhere, e.g. /tmp.)
func checkRunDir(dir string) error {
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return fmt.Errorf(i18n.T("本机接口目录不是目录: %s"), dir)
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return fmt.Errorf(i18n.T("本机接口目录不属于当前用户: %s"), dir)
	}
	return os.Chmod(dir, 0o700)
}

func dialAddr(ctx context.Context, addr string) (net.Conn, error) {
	var d net.Dialer
	c, err := d.DialContext(ctx, "unix", addr)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ENOENT) {
			return nil, ErrNotRunning
		}
		return nil, err
	}
	return c, nil
}

// peerUID returns the effective uid of the other end of a unix socket.
func peerUID(conn net.Conn) (int, error) {
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return 0, errors.New(i18n.T("不是 unix 套接字连接"))
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return 0, err
	}
	var uid int
	var uerr error
	if err := raw.Control(func(fd uintptr) { uid, uerr = sockPeerUID(int(fd)) }); err != nil {
		return 0, err
	}
	return uid, uerr
}

// peerProc returns the process at the other end of a unix socket and its
// executable. The pid is the one that connected: a descriptor passed on
// to another process still reports it (see sameExe).
func peerProc(conn net.Conn) (pid int, exe string, err error) {
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return 0, "", errors.New(i18n.T("不是 unix 套接字连接"))
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return 0, "", err
	}
	var perr error
	if err := raw.Control(func(fd uintptr) { pid, perr = sockPeerPID(int(fd)) }); err != nil {
		return 0, "", err
	}
	if perr != nil {
		return 0, "", perr
	}
	exe, err = pidExe(pid)
	return pid, exe, err
}

// uidOverride replaces the uid peers must run as, for tests; -1 = none.
var uidOverride = func() *atomic.Int64 { var v atomic.Int64; v.Store(-1); return &v }()

// currentUID is the uid peers must run as.
func currentUID() int {
	if v := uidOverride.Load(); v >= 0 {
		return int(v)
	}
	return os.Getuid()
}

// verifyClient / verifyServer require the other end to run as the current user.
func verifyClient(conn net.Conn) error { return verifyPeer(conn) }
func verifyServer(conn net.Conn) error { return verifyPeer(conn) }

// verifyPeer requires the other end to run as the current user.
func verifyPeer(conn net.Conn) error {
	uid, err := peerUID(conn)
	if err != nil {
		return fmt.Errorf(i18n.T("无法确认对端身份: %w"), err)
	}
	if uid != currentUID() {
		return fmt.Errorf(i18n.T("对端进程属于用户 %d，不是当前用户 %d"), uid, currentUID())
	}
	return nil
}
