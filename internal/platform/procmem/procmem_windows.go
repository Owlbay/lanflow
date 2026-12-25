//go:build windows

package procmem

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var procGetProcessMemoryInfo = windows.NewLazySystemDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo")

// memoryCounters is PROCESS_MEMORY_COUNTERS of <psapi.h>.
type memoryCounters struct {
	cb, pageFaults                 uint32
	peakWorkingSet, workingSet     uintptr
	peakPagedPool, pagedPool       uintptr
	peakNonPagedPool, nonPagedPool uintptr
	pagefile, peakPagefile         uintptr
}

// self is the working set, which the core reports of itself as well.
func self() int64 {
	if procGetProcessMemoryInfo.Find() != nil {
		return 0
	}
	var m memoryCounters
	m.cb = uint32(unsafe.Sizeof(m))
	if ok, _, _ := procGetProcessMemoryInfo.Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&m)), uintptr(m.cb)); ok == 0 {
		return 0
	}
	return int64(m.workingSet)
}
