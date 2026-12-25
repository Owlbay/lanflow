//go:build !ios

package autostart

import (
	"runtime"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// Values of SMAppServiceStatus.
const (
	smEnabled          = 1
	smRequiresApproval = 2 // turned off in 登录项
)

// legacyStatus is smLegacyStatus (a variable for tests).
var legacyStatus = smLegacyStatus

var loadServiceManagement = sync.OnceValue(func() error {
	_, err := purego.Dlopen("/System/Library/Frameworks/ServiceManagement.framework/ServiceManagement", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	return err
})

// smLegacyStatus is +[SMAppService statusForLegacyURL:] of the launch agent
// at path; 0 before macOS 13, which tells nothing.
func smLegacyStatus(path string) int {
	if loadServiceManagement() != nil {
		return 0
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(objc.RegisterName("new"))
	defer pool.Send(objc.RegisterName("drain"))
	service := objc.GetClass("SMAppService")
	if service == 0 {
		return 0
	}
	str := objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("stringWithUTF8String:"), path)
	url := objc.ID(objc.GetClass("NSURL")).Send(objc.RegisterName("fileURLWithPath:"), str)
	return objc.Send[int](objc.ID(service), objc.RegisterName("statusForLegacyURL:"), url)
}
