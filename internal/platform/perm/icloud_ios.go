package perm

import "context"

// addICloud: an app can read whether iCloud Drive is there (configuration sync
// does), not why not.
func addICloud(m Items) {
	m[ICloud] = settingsItem{query: untold, open: func(context.Context) error { return openAppSettings() }}
}
