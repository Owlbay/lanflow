//go:build !darwin && !ios && !windows

package app

import (
	"errors"
	"os"
)

// detectICloudDir returns "" on platforms without a native iCloud Drive client.
func detectICloudDir(string) string { return "" }

func platformDownloadICloud(string) error { return errors.ErrUnsupported }

// platformICloudPending: no cloud client evicts files here.
func platformICloudPending(os.FileInfo) bool { return false }

func saveSyncDirBookmark(string, string) {}

func restoreSyncDirBookmark(string, string) string { return "" }
