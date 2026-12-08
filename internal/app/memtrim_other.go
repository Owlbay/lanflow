//go:build !windows

package app

import "runtime/debug"

// trimProcessMemory returns unused Go heap spans to the OS when entering background.
func trimProcessMemory() {
	debug.FreeOSMemory()
}
