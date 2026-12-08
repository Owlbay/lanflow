//go:build !darwin && !ios && !windows

package app

import "errors"

// detectICloudDir returns "" on platforms without a native iCloud Drive client.
func detectICloudDir(string) string { return "" }

func platformDownloadICloud(string) error { return errors.ErrUnsupported }

func saveSyncDirBookmark(string, string) {}

func restoreSyncDirBookmark(string, string) string { return "" }
