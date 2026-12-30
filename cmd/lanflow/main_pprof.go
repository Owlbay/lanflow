package main

import (
	"os"
	"runtime/debug"
	"slices"
)

// Go runtime memory behaviour.
//
// Role-specific soft memory limits and GC targets keep steady-state heap
// footprint balanced between low RSS and low GC CPU overhead:
//   - background service (--service): 64 MiB soft limit, GOGC=40
//   - foreground window / single process: 96 MiB soft limit, GOGC=50
//
// The limits are soft: the process keeps working above them, the collector
// simply runs earlier and scavenges freed spans back to the OS.
// LANFLOW_GOMEMLIMIT=off (or explicit GOMEMLIMIT / GOGC) keeps the runtime's
// defaults, for A/B measurements.
const (
	serviceSoftMemoryLimit = 64 << 20
	windowSoftMemoryLimit  = 96 << 20
)

func init() {
	if os.Getenv("LANFLOW_GOMEMLIMIT") == "off" || os.Getenv("GOMEMLIMIT") != "" || os.Getenv("GOGC") != "" {
		return // the environment rules
	}
	if slices.Contains(os.Args[1:], "--service") {
		debug.SetMemoryLimit(serviceSoftMemoryLimit)
		debug.SetGCPercent(40)
		return
	}
	debug.SetMemoryLimit(windowSoftMemoryLimit)
	debug.SetGCPercent(50)
}
