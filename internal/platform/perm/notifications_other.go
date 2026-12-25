//go:build !darwin && !windows && !android

package perm

// addNotifications: a Linux desktop shows them for everybody.
func addNotifications(Items) {}
