package main

import (
	"os"
	"runtime/debug"
	"slices"
)

// Go runtime memory behaviour.
//
// Role-specific soft memory limits and GC targets keep steady-state heap
// footprint minimal:
//   - background service (--service): 32 MiB soft limit, GOGC=30
//   - foreground window / single process: 64 MiB soft limit, GOGC=40
//
// The limits are soft: the process keeps working above them, the collector
// simply runs earlier and scavenges freed spans back to the OS.
// LANFLOW_GOMEMLIMIT=off (or explicit GOMEMLIMIT / GOGC) keeps the runtime's
// defaults, for A/B measurements.
const (
	serviceSoftMemoryLimit = 32 << 20
	windowSoftMemoryLimit  = 64 << 20
)

func init() {
	if os.Getenv("LANFLOW_GOMEMLIMIT") == "off" || os.Getenv("GOMEMLIMIT") != "" || os.Getenv("GOGC") != "" {
		return // the environment rules
	}
	if slices.Contains(os.Args[1:], "--service") {
		debug.SetMemoryLimit(serviceSoftMemoryLimit)
		debug.SetGCPercent(30)
		return
	}
	debug.SetMemoryLimit(windowSoftMemoryLimit)
	debug.SetGCPercent(40)
}
