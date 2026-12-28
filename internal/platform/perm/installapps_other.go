//go:build !android

package perm

// addInstallApps: only Android asks before an app installs one.
func addInstallApps(Items) {}
