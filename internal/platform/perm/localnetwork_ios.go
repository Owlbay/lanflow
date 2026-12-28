package perm

import (
	"context"

	"github.com/egoist/mygo"
)

// addLocalNetwork: iOS asks by itself as the local network is reached, and does
// not tell what the answer was.
func addLocalNetwork(m Items) {
	m[LocalNetwork] = settingsItem{query: untold, open: func(context.Context) error { return openAppSettings() }}
}

// openAppSettings opens Lanflow's own page in Settings, the only one iOS lets
// an app open.
func openAppSettings() error { return mygo.Shell.OpenExternal("app-settings:") }
