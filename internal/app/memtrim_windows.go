//go:build windows

package app

import (
	"runtime/debug"

	"golang.org/x/sys/windows"
)

var (
	kernel32Mem             = windows.NewLazySystemDLL("kernel32.dll")
	procSetProcessWorkSetSz = kernel32Mem.NewProc("SetProcessWorkingSetSize")
)

// trimProcessMemory returns unused Go heap spans to the OS and asks Windows
// to trim inactive pages from the process working set when entering background.
func trimProcessMemory() {
	debug.FreeOSMemory()
	h := windows.CurrentProcess()
	const trimVal = ^uintptr(0)
	_, _, _ = procSetProcessWorkSetSz.Call(uintptr(h), trimVal, trimVal)
}
