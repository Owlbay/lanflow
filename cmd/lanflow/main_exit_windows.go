//go:build windows

package main

import (
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	ewWmClose           = 0x0010
	ewWmQuit            = 0x0012
	ewWmQueryEndSession = 0x0011
	ewWmEndSession      = 0x0016
	ewWsOverlapped      = 0x00000000
	ewCtrlCEvent        = 0
	ewCtrlBreakEvent    = 1
	ewCtrlCloseEvent    = 2
	ewCtrlLogoffEvent   = 5
	ewCtrlShutdownEvent = 6
)

var (
	ewUser32                        = windows.NewLazySystemDLL("user32.dll")
	ewKernel32                      = windows.NewLazySystemDLL("kernel32.dll")
	ewProcRegisterClassExW          = ewUser32.NewProc("RegisterClassExW")
	ewProcCreateWindowExW           = ewUser32.NewProc("CreateWindowExW")
	ewProcDestroyWindow             = ewUser32.NewProc("DestroyWindow")
	ewProcDefWindowProcW            = ewUser32.NewProc("DefWindowProcW")
	ewProcGetMessageW               = ewUser32.NewProc("GetMessageW")
	ewProcTranslateMessage          = ewUser32.NewProc("TranslateMessage")
	ewProcDispatchMessageW          = ewUser32.NewProc("DispatchMessageW")
	ewProcPostMessageW              = ewUser32.NewProc("PostMessageW")
	ewProcShutdownBlockReasonCreate = ewUser32.NewProc("ShutdownBlockReasonCreate")
	ewProcShutdownBlockReasonDest   = ewUser32.NewProc("ShutdownBlockReasonDestroy")
	ewProcGetModuleHandleW          = ewKernel32.NewProc("GetModuleHandleW")
	ewProcSetConsoleCtrlHandler     = ewKernel32.NewProc("SetConsoleCtrlHandler")
)

type ewWndClassExW struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

type ewMsg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      struct{ X, Y int32 }
}

// startExitWatcher listens for Windows termination paths that bypass MyGo's
// main window (WM_CLOSE to top-level windows such as taskkill/installers,
// WM_ENDSESSION on shutdown/logoff, and console control events) so the
// system proxy is always restored before the process exits.
func startExitWatcher(onQuit, onSessionEnd func()) (stop func()) {
	var quitOnce sync.Once
	triggerQuit := func() {
		if onQuit != nil {
			quitOnce.Do(func() { go onQuit() })
		}
	}
	var sessionOnce sync.Once
	triggerSessionEnd := func() {
		if onSessionEnd != nil {
			sessionOnce.Do(onSessionEnd)
		}
	}

	ctrlCB := syscall.NewCallback(func(ctrlType uint32) uintptr {
		switch ctrlType {
		case ewCtrlCEvent, ewCtrlBreakEvent:
			triggerQuit()
			return 1
		case ewCtrlCloseEvent, ewCtrlLogoffEvent, ewCtrlShutdownEvent:
			triggerSessionEnd()
			return 1
		default:
			return 0
		}
	})
	if ewProcSetConsoleCtrlHandler.Find() == nil {
		_, _, _ = ewProcSetConsoleCtrlHandler.Call(ctrlCB, 1)
	}

	var hwndVal atomic.Uintptr
	ready := make(chan struct{})
	reasonPtr, _ := windows.UTF16PtrFromString("Restoring system proxy")

	wndProc := syscall.NewCallback(func(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
		switch msg {
		case ewWmClose:
			triggerQuit()
			return 0
		case ewWmQueryEndSession:
			return 1
		case ewWmEndSession:
			if wp != 0 {
				if ewProcShutdownBlockReasonCreate.Find() == nil && reasonPtr != nil {
					_, _, _ = ewProcShutdownBlockReasonCreate.Call(hwnd, uintptr(unsafe.Pointer(reasonPtr)))
				}
				triggerSessionEnd()
				if ewProcShutdownBlockReasonDest.Find() == nil {
					_, _, _ = ewProcShutdownBlockReasonDest.Call(hwnd)
				}
			}
			return 0
		default:
			r, _, _ := ewProcDefWindowProcW.Call(hwnd, uintptr(msg), wp, lp)
			return r
		}
	})

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		hInst, _, _ := ewProcGetModuleHandleW.Call(0)
		className, _ := windows.UTF16PtrFromString("LanflowExitWatcher")
		winTitle, _ := windows.UTF16PtrFromString("LanflowExitWatcher")
		wc := ewWndClassExW{
			Size:      uint32(unsafe.Sizeof(ewWndClassExW{})),
			WndProc:   wndProc,
			Instance:  hInst,
			ClassName: className,
		}
		_, _, _ = ewProcRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		hwnd, _, _ := ewProcCreateWindowExW.Call(
			0,
			uintptr(unsafe.Pointer(className)),
			uintptr(unsafe.Pointer(winTitle)),
			ewWsOverlapped,
			0, 0, 0, 0,
			0, 0, hInst, 0,
		)
		hwndVal.Store(hwnd)
		close(ready)
		if hwnd == 0 {
			return
		}
		var m ewMsg
		for {
			r, _, _ := ewProcGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(r) <= 0 {
				break
			}
			_, _, _ = ewProcTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			_, _, _ = ewProcDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}
		_, _, _ = ewProcDestroyWindow.Call(hwnd)
		// Keep callbacks alive until the message loop finishes.
		runtime.KeepAlive(wndProc)
	}()

	<-ready
	var stopOnce sync.Once
	return func() {
		stopOnce.Do(func() {
			if ewProcSetConsoleCtrlHandler.Find() == nil {
				_, _, _ = ewProcSetConsoleCtrlHandler.Call(ctrlCB, 0)
			}
			if h := hwndVal.Load(); h != 0 {
				_, _, _ = ewProcPostMessageW.Call(h, ewWmQuit, 0, 0)
			}
			runtime.KeepAlive(ctrlCB)
		})
	}
}
