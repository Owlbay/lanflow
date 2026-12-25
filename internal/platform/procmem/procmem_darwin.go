//go:build darwin && !ios

package procmem

import (
	"os"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// rusageInfo is struct rusage_info_v0 of <sys/resource.h>.
type rusageInfo struct {
	uuid                      [16]byte
	userTime, systemTime      uint64
	idleWakeups, intrWakeups  uint64
	pageins, wired, resident  uint64
	footprint                 uint64 // 内存 in Activity Monitor
	startAbstime, exitAbstime uint64
}

// pidRusage is proc_pid_rusage, 0 where it is not found.
var pidRusage = sync.OnceValue(func() uintptr {
	lib, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		return 0
	}
	fn, err := purego.Dlsym(lib, "proc_pid_rusage")
	if err != nil {
		return 0
	}
	return fn
})

func self() int64 {
	fn := pidRusage()
	if fn == 0 {
		return 0
	}
	var info rusageInfo
	const flavorV0 = 0
	if r, _, _ := purego.SyscallN(fn, uintptr(os.Getpid()), flavorV0, uintptr(unsafe.Pointer(&info))); int32(r) != 0 {
		return 0
	}
	return int64(info.footprint)
}
