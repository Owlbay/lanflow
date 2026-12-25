//go:build darwin && !ios

package netinfo

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

func wifiNeedsVPN(context.Context) bool { return false }

const coreWLANPath = "/System/Library/Frameworks/CoreWLAN.framework/CoreWLAN"

var loadCoreWLAN = sync.OnceValue(func() error {
	if _, err := purego.Dlopen(coreWLANPath, purego.RTLD_LAZY|purego.RTLD_GLOBAL); err != nil {
		return fmt.Errorf("CoreWLAN: %w", err)
	}
	return nil
})

// wifiName asks CoreWLAN, which goes by the location permission of the app:
// the command line tools (ipconfig, networksetup) hide the name whoever runs
// them. Without the permission it tells no name either, and never prompts.
func wifiName(parent context.Context) (string, error) {
	ctx, cancel := withBudget(parent)
	defer cancel()
	iface := primaryRoute(ctx).Interface
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if iface == "" {
		return "", ErrNoNetwork
	}
	if isTunnelName(iface) {
		return "", ErrNotYet
	}
	if err := loadCoreWLAN(); err != nil {
		return "", err
	}
	runtime.LockOSThread() // the pool belongs to the thread
	defer runtime.UnlockOSThread()
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(objc.RegisterName("new"))
	defer pool.Send(objc.RegisterName("drain"))
	name := objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("stringWithUTF8String:"), iface)
	client := objc.ID(objc.GetClass("CWWiFiClient"))
	ssid := client.
		Send(objc.RegisterName("sharedWiFiClient")).
		Send(objc.RegisterName("interfaceWithName:"), name).
		Send(objc.RegisterName("ssid"))
	if ssid == 0 {
		wifi := client.Send(objc.RegisterName("interfaceNames"))
		if objc.Send[bool](wifi, objc.RegisterName("containsObject:"), name) {
			return "", ErrNotYet
		}
		return "", nil
	}
	p := objc.Send[*byte](ssid, objc.RegisterName("UTF8String"))
	if p == nil {
		return "", errWiFiName
	}
	n := 0
	for *(*byte)(unsafe.Add(unsafe.Pointer(p), n)) != 0 {
		n++
	}
	return strings.Clone(unsafe.String(p, n)), nil
}
