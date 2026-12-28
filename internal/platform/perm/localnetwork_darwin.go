//go:build darwin && !ios

package perm

import (
	"context"
	"os/exec"
)

const localNetworkSettings = "x-apple.systempreferences:com.apple.preference.security?Privacy_LocalNetwork"

// addLocalNetwork: macOS 15 asks by itself as the local network is reached,
// and does not tell what the answer was; before it there was nothing to allow.
func addLocalNetwork(m Items) {
	if !asksForLocalNetwork(macOSMajor()) {
		return
	}
	m[LocalNetwork] = settingsItem{query: untold, open: func(ctx context.Context) error {
		return exec.CommandContext(ctx, "/usr/bin/open", localNetworkSettings).Run()
	}}
}

// asksForLocalNetwork reports whether macOS of major version has the
// permission; 0, a version that cannot be read, is taken to have it.
func asksForLocalNetwork(major int) bool { return major == 0 || major >= 15 }
