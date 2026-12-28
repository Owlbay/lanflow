//go:build windows

package rpc

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"runtime"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"

	"lanflow/internal/i18n"
)

// Endpoint is the named pipe of the current user,
// \\.\pipe\lanflow-<user SID>, or $LANFLOW_SOCKET when set. dataDir is
// unused on Windows.
func Endpoint(dataDir string) string {
	if v := os.Getenv("LANFLOW_SOCKET"); v != "" {
		return v
	}
	return defaultEndpoint(dataDir)
}

func defaultEndpoint(string) string {
	sid, err := currentSID()
	if err != nil {
		return fmt.Sprintf(`\\.\pipe\lanflow-pid-%d`, os.Getpid())
	}
	return `\\.\pipe\lanflow-` + sid
}

// Listen creates the pipe with a DACL for the current user only. go-winio
// opens the first instance with FILE_FLAG_FIRST_PIPE_INSTANCE, so a name
// another process holds makes Listen fail instead of sharing it. Accepted
// connections whose client process runs as another user are closed.
func Listen(dataDir string) (net.Listener, error) {
	sid, err := currentSID()
	if err != nil {
		return nil, err
	}
	l, err := winio.ListenPipe(Endpoint(dataDir), &winio.PipeConfig{
		SecurityDescriptor: "D:P(D;;GA;;;NU)(A;;GA;;;" + sid + ")",
		InputBufferSize:    64 << 10,
		OutputBufferSize:   64 << 10,
	})
	if err != nil {
		if errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_PIPE_BUSY) {
			return nil, ErrInUse
		}
		return nil, err
	}
	return &peerListener{Listener: l}, nil
}

func dialAddr(ctx context.Context, addr string) (net.Conn, error) {
	c, err := winio.DialPipeContext(ctx, addr)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
			return nil, ErrNotRunning
		}
		return nil, err
	}
	return c, nil
}

func currentSID() (string, error) {
	tu, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}
	return tu.User.Sid.String(), nil
}

var (
	modadvapi32                    = windows.NewLazySystemDLL("advapi32.dll")
	procImpersonateNamedPipeClient = modadvapi32.NewProc("ImpersonateNamedPipeClient")
)

// verifyClient checks the client process on a server-side pipe handle.
// If OpenProcess fails with ERROR_ACCESS_DENIED (for example, a Medium-IL
// service accepting a High-IL client of the same user), it falls back to
// ImpersonateNamedPipeClient to read the client's token user SID.
func verifyClient(conn net.Conn) error {
	fc, ok := conn.(interface{ Fd() uintptr })
	if !ok {
		return errors.New(i18n.T("无法获取管道句柄"))
	}
	h := windows.Handle(fc.Fd())
	var pid uint32
	if err := windows.GetNamedPipeClientProcessId(h, &pid); err != nil {
		return fmt.Errorf(i18n.T("无法获取对端进程: %w"), err)
	}
	want, err := currentSID()
	if err != nil {
		return err
	}
	got, err := processSID(pid)
	if err != nil {
		if !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return fmt.Errorf(i18n.T("无法检查对端进程 %d: %w"), pid, err)
		}
		got, err = impersonatePipeClientSID(h)
		if err != nil {
			return fmt.Errorf(i18n.T("无法检查对端进程 %d: %w"), pid, err)
		}
	}
	if got != want {
		return fmt.Errorf(i18n.T("对端进程 %d 属于 %s，不是当前用户"), pid, got)
	}
	return nil
}

func impersonatePipeClientSID(h windows.Handle) (string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	r, _, err := procImpersonateNamedPipeClient.Call(uintptr(h))
	if r == 0 {
		return "", fmt.Errorf("ImpersonateNamedPipeClient: %w", err)
	}
	defer func() { _ = windows.RevertToSelf() }()
	var tok windows.Token
	if err := windows.OpenThreadToken(windows.CurrentThread(), windows.TOKEN_QUERY, true, &tok); err != nil {
		return "", fmt.Errorf("OpenThreadToken: %w", err)
	}
	defer tok.Close()
	tu, err := tok.GetTokenUser()
	if err != nil {
		return "", err
	}
	return tu.User.Sid.String(), nil
}

// verifyServer checks the server process on a client-side pipe handle. An
// ordinary process may not read the token of an elevated one, also not of the
// same user (a service left elevated by the version before): then, and only
// then, the pipe's owner and the server's program are checked instead.
func verifyServer(conn net.Conn) error {
	err := verifyPipePID(conn, windows.GetNamedPipeServerProcessId)
	var closed *tokenDenied
	if errors.As(err, &closed) {
		return verifyClosedServer(conn, closed.pid)
	}
	return err
}

// tokenDenied is the refusal to open the token of the peer process.
type tokenDenied struct {
	pid uint32
	err error
}

func (e *tokenDenied) Error() string {
	return fmt.Sprintf(i18n.T("无法检查对端进程 %d: %v"), e.pid, e.err)
}

// verifyClosedServer accepts the server pid when the pipe object is owned by
// the current user or Administrators (who owns what an elevated process of
// theirs creates) and pid runs this very program. Whatever cannot be told
// refuses.
func verifyClosedServer(conn net.Conn, pid uint32) error {
	fc, ok := conn.(interface{ Fd() uintptr })
	if !ok {
		return errors.New(i18n.T("无法获取管道句柄"))
	}
	fail := func(err error) error { return fmt.Errorf(i18n.T("无法检查对端进程 %d: %w"), pid, err) }
	sd, err := windows.GetSecurityInfo(windows.Handle(fc.Fd()), windows.SE_KERNEL_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return fail(err)
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return fail(err)
	}
	if owner == nil {
		return fail(windows.ERROR_INVALID_OWNER)
	}
	want, err := currentSID()
	if err != nil {
		return fail(err)
	}
	if owner.String() != want && !owner.IsWellKnown(windows.WinBuiltinAdministratorsSid) {
		return fmt.Errorf(i18n.T("对端进程 %d 属于 %s，不是当前用户"), pid, owner.String())
	}
	exe, err := pidExe(int(pid))
	if err != nil {
		return fail(err)
	}
	if !sameExe(exe, selfExe()) {
		return fmt.Errorf(i18n.T("对端进程 %d 运行的不是本程序：%s"), pid, exe)
	}
	return nil
}

func verifyPipePID(conn net.Conn, getPID func(windows.Handle, *uint32) error) error {
	fc, ok := conn.(interface{ Fd() uintptr })
	if !ok {
		return errors.New(i18n.T("无法获取管道句柄"))
	}
	var pid uint32
	if err := getPID(windows.Handle(fc.Fd()), &pid); err != nil {
		return fmt.Errorf(i18n.T("无法获取对端进程: %w"), err)
	}
	want, err := currentSID()
	if err != nil {
		return err
	}
	got, err := serverSID(pid)
	if err != nil {
		if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return &tokenDenied{pid: pid, err: err}
		}
		return fmt.Errorf(i18n.T("无法检查对端进程 %d: %w"), pid, err)
	}
	if got != want {
		return fmt.Errorf(i18n.T("对端进程 %d 属于 %s，不是当前用户"), pid, got)
	}
	return nil
}

// peerProc returns the client process of a pipe connection the server
// accepted, and its executable.
func peerProc(conn net.Conn) (pid int, exe string, err error) {
	fc, ok := conn.(interface{ Fd() uintptr })
	if !ok {
		return 0, "", errors.New(i18n.T("无法获取管道句柄"))
	}
	var id uint32
	if err := windows.GetNamedPipeClientProcessId(windows.Handle(fc.Fd()), &id); err != nil {
		return 0, "", err
	}
	exe, err = pidExe(int(id))
	return int(id), exe, err
}

// pidExe is the executable of pid.
func pidExe(pid int) (string, error) {
	proc, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(proc)
	buf := make([]uint16, 32768)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(proc, 0, &buf[0], &n); err != nil {
		return "", err
	}
	return windows.UTF16ToString(buf[:n]), nil
}

// startedExe: Windows does not delete the file of a running program.
func startedExe(pid int) (string, error) { return pidExe(pid) }

// FakeEndpoint is the pipe of the fake backend (LANFLOW_FAKE=1), apart
// from the one the real service uses.
func FakeEndpoint() string {
	sid, err := currentSID()
	if err != nil {
		return fmt.Sprintf(`\\.\pipe\lanflow-fake-pid-%d`, os.Getpid())
	}
	return `\\.\pipe\lanflow-fake-` + sid
}

// serverSID is processSID (a variable for tests).
var serverSID = processSID

func processSID(pid uint32) (string, error) {
	proc, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(proc)
	var tok windows.Token
	if err := windows.OpenProcessToken(proc, windows.TOKEN_QUERY, &tok); err != nil {
		return "", err
	}
	defer tok.Close()
	tu, err := tok.GetTokenUser()
	if err != nil {
		return "", err
	}
	return tu.User.Sid.String(), nil
}
