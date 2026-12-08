//go:build windows

package app

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"

	"lanflow/internal/syncfile"
)

// detectICloudDir locates Lanflow's iCloud Drive folder on Windows when
// iCloud for Windows is installed (%USERPROFILE%\iCloudDrive\Lanflow, or
// the path recorded in the Windows registry).
func detectICloudDir(home string) string {
	for _, drive := range windowsICloudDrives(home) {
		if fi, err := os.Stat(drive); err == nil && fi.IsDir() {
			return filepath.Join(drive, syncfile.ICloudSubdir)
		}
	}
	return ""
}

func windowsICloudDrives(home string) []string {
	var out []string
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		p = filepath.Clean(p)
		for _, prev := range out {
			if strings.EqualFold(prev, p) {
				return
			}
		}
		out = append(out, p)
	}
	if home != "" {
		add(syncfile.ICloudDriveWindows(home))
	}
	if k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Apple Inc.\Internet Services\iCloudDrive`, registry.QUERY_VALUE); err == nil {
		if p, _, err := k.GetStringValue("LocalPath"); err == nil {
			add(p)
		}
		_ = k.Close()
	}
	if k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Explorer\User Shell Folders`, registry.QUERY_VALUE); err == nil {
		// iCloud for Windows (Microsoft Store) registers its shell folder GUID here.
		if p, _, err := k.GetStringValue("{F0D63F85-37EC-4097-B30D-61B4A8917118}"); err == nil {
			add(os.ExpandEnv(p))
		}
		_ = k.Close()
	}
	return out
}

// platformDownloadICloud triggers Windows Cloud Files (iCloud for Windows /
// OneDrive) on-demand hydration by opening the placeholder and reading 1 byte.
func platformDownloadICloud(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var buf [1]byte
	_, err = f.Read(buf[:])
	return err
}

func saveSyncDirBookmark(string, string) {}

func restoreSyncDirBookmark(string, string) string { return "" }
