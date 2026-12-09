package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// ProxyGuardSubcommand is the internal helper subcommand launched on Windows
// while Lanflow owns the system proxy, so an abrupt termination cannot leave
// Windows pointing at a dead loopback proxy.
const ProxyGuardSubcommand = "__proxy-guard"

// cleanupLeftoverProxy clears or restores a system proxy left behind by a
// Lanflow process that died without running Shutdown. Non-Lanflow proxies are
// left untouched, and Restore is verified so a stale snapshot containing
// Lanflow's own loopback proxy is cleared instead.
func cleanupLeftoverProxy(dataDir string, sys sysProxy) {
	if dataDir == "" || sys == nil {
		return
	}
	markerPath := filepath.Join(dataDir, markerFile)
	data, err := os.ReadFile(markerPath)
	if err != nil {
		return
	}
	var m proxyMarker
	if json.Unmarshal(data, &m) != nil || m.Port <= 0 {
		if _, p, ok := strings.Cut(strings.TrimSpace(string(data)), ":"); ok {
			m.Port, _ = strconv.Atoi(p)
		}
	}
	cur, err := sys.Get()
	if err != nil || !proxyIsOurs(cur, m, m.Port) {
		if r, ok := sys.(dialUpReleaser); ok && m.Port > 0 {
			_ = r.ReleaseDialUp(m.Saved, "127.0.0.1", m.Port, m.PAC)
		}
		_ = os.Remove(markerPath)
		return
	}
	if len(m.Saved) > 0 {
		if err := sys.Restore(m.Saved); err == nil {
			after, gerr := sys.Get()
			if gerr != nil || !proxyIsOurs(after, m, m.Port) {
				_ = os.Remove(markerPath)
				return
			}
		}
	}
	if m.PAC != "" {
		if err := sys.SetPAC(""); err == nil {
			_ = os.Remove(markerPath)
		}
		return
	}
	if err := sys.Clear(); err == nil {
		_ = os.Remove(markerPath)
	}
}
