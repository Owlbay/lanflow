//go:build !ios

package app

// excludeFromBackup: Android leaves its no_backup directory out by itself,
// and elsewhere there is no Options.NoBackupDir.
func excludeFromBackup(string) error { return nil }
