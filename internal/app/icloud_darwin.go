//go:build darwin && !ios

package app

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"lanflow/internal/syncfile"
)

// detectICloudDir locates Lanflow's iCloud Drive sync folder on macOS.
// It prefers ~/Library/Mobile Documents/com~apple~CloudDocs/Lanflow (shared
// with iCloud for Windows and unsigned macOS builds), and falls back to the
// app's ubiquity container (iCloud~com~lanflow~app/Documents) when a signed
// iOS device already created a lanflow.yaml there and CloudDocs has none.
func detectICloudDir(home string) string {
	drive := syncfile.ICloudDrive(home)
	cloudDocsDir := filepath.Join(drive, syncfile.ICloudSubdir)
	containerDir := syncfile.ICloudContainerDir(home)

	hasCloudDocsFile := hasICloudSyncFile(cloudDocsDir)
	hasContainerFile := hasICloudSyncFile(containerDir)

	if hasCloudDocsFile {
		return cloudDocsDir
	}
	if hasContainerFile {
		return containerDir
	}
	if fi, err := os.Stat(drive); err == nil && fi.IsDir() {
		return cloudDocsDir
	}
	if fi, err := os.Stat(containerDir); err == nil && fi.IsDir() {
		return containerDir
	}
	return ""
}

// platformDownloadICloud asks macOS iCloud Drive to download path (brctl; the
// download continues asynchronously after it returns).
func platformDownloadICloud(path string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/bin/brctl", "download", path).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, bytes.TrimSpace(out))
	}
	return nil
}

// platformCoordinatedRead reads a file of the sync folder's data/. A file
// iCloud has evicted (dataless) is not read, which would wait for the
// download: it is errDataPlaceholder, and dataDownloadAll has asked for it.
func platformCoordinatedRead(path string) ([]byte, error) {
	if fi, err := os.Stat(path); err == nil && platformICloudPending(fi) {
		return nil, fmt.Errorf("%w: %s", errDataPlaceholder, filepath.Base(path))
	}
	return defaultCoordinatedRead(path)
}

// platformCoordinatedWrite writes a file of the sync folder's data/
// atomically.
func platformCoordinatedWrite(path string, b []byte) error { return defaultCoordinatedWrite(path, b) }

func saveSyncDirBookmark(string, string) {}

func restoreSyncDirBookmark(string, string) string { return "" }
