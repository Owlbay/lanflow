//go:build (!darwin || ios) && !windows

package autostart

func apply(exe string, on bool) (bool, error) { return xdgApply(exe, on) }
func enabled(exe string) bool                 { return xdgEnabled(exe) }

// The desktops of Linux have no switch of their own for it, and iOS no entry.
func state() (present, off bool) { return false, false }
