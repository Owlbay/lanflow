//go:build windows

package app

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

type winProxyGuard struct {
	mu    sync.Mutex
	event windows.Handle
	seq   atomic.Uint64
}

func newProxyGuard() proxyGuard { return &winProxyGuard{} }

func (g *winProxyGuard) Arm(dataDir string) {
	if testing.Testing() || os.Getenv("LANFLOW_NO_PROXY_GUARD") == "1" || dataDir == "" {
		return
	}
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	if g.event != 0 {
		return
	}
	seq := g.seq.Add(1)
	name := fmt.Sprintf(`Local\LanflowProxyGuard-%d-%d`, os.Getpid(), seq)
	namePtr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return
	}
	ev, err := windows.CreateEvent(nil, 1, 0, namePtr)
	if err != nil || ev == 0 {
		return
	}
	cmd := exec.Command(exe,
		ProxyGuardSubcommand,
		"--pid", strconv.Itoa(os.Getpid()),
		"--data-dir", dataDir,
		"--event", name,
	)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, nil, nil
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS | windows.CREATE_NO_WINDOW,
		HideWindow:    true,
	}
	if err := cmd.Start(); err != nil {
		_ = windows.CloseHandle(ev)
		return
	}
	go func() { _ = cmd.Wait() }()
	g.event = ev
}

func (g *winProxyGuard) Disarm() {
	g.mu.Lock()
	ev := g.event
	g.event = 0
	g.mu.Unlock()
	if ev != 0 {
		_ = windows.SetEvent(ev)
		_ = windows.CloseHandle(ev)
	}
}

// RunProxyGuard waits until either its disarm event is signaled (clean proxy
// release) or the parent service process exits. If the service died while the
// proxy marker still exists and no replacement service took over, it cleans up
// the orphaned Windows system proxy.
func RunProxyGuard(args []string, serviceAlive func(dataDir string) bool) int {
	var pid int
	var dataDir, eventName string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--pid":
			if i+1 < len(args) {
				pid, _ = strconv.Atoi(args[i+1])
				i++
			}
		case "--data-dir":
			if i+1 < len(args) {
				dataDir = args[i+1]
				i++
			}
		case "--event":
			if i+1 < len(args) {
				eventName = args[i+1]
				i++
			}
		}
	}
	if pid <= 0 || dataDir == "" || eventName == "" {
		return 1
	}
	eventPtr, err := windows.UTF16PtrFromString(eventName)
	if err != nil {
		return 1
	}
	hEvent, err := windows.OpenEvent(windows.SYNCHRONIZE, false, eventPtr)
	if err != nil {
		return 0
	}
	defer windows.CloseHandle(hEvent)

	hParent, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		// Parent already exited before we opened it; fall through to cleanup check.
		hParent = 0
	}
	if hParent != 0 {
		defer windows.CloseHandle(hParent)
		ev, _ := windows.WaitForMultipleObjects([]windows.Handle{hEvent, hParent}, false, windows.INFINITE)
		if ev == windows.WAIT_OBJECT_0 {
			return 0
		}
	}

	markerPath := filepath.Join(dataDir, markerFile)
	if _, err := os.Stat(markerPath); err != nil {
		return 0
	}
	// Give a window-triggered replacement service (takeOver) a moment to start
	// and claim the proxy before deciding the service is truly gone.
	time.Sleep(1200 * time.Millisecond)
	if _, err := os.Stat(markerPath); err != nil {
		return 0
	}
	if serviceAlive != nil && serviceAlive(dataDir) {
		return 0
	}
	cleanupLeftoverProxy(dataDir, realSysProxy{})
	return 0
}
